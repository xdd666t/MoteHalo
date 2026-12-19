package arch

import (
	"motehalo/backend/internal/cli/cliutil"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// CheckScopeBoundaries 校验当前工作区（及可选 base 分支差集）的全部变更文件是否严格落在指定模块边界内。
// 多 AI 并行开发时通过 `motehalo-cli arch check --scope <feature>` 物理阻断越界修改其他模块或共享底座。
func CheckScopeBoundaries(repoRoot, scope, baseRef string) []string {
	scope = strings.TrimSpace(scope)
	if scope == "" {
		return nil
	}
	changed, err := listGitChangedPaths(repoRoot, baseRef)
	if err != nil {
		return []string{"读取 Git 变更列表失败（无法校验 --scope " + scope + "）: " + err.Error()}
	}
	return CheckScopeForPaths(scope, changed)
}

// CheckScopeForPaths 是纯路径集合校验函数，便于单元测试直接验证多 AI 越界拦截场景。
func CheckScopeForPaths(scope string, changedPaths []string) []string {
	scope = strings.TrimSpace(scope)
	if scope == "" {
		return nil
	}

	var errs []string
	for _, raw := range changedPaths {
		p := filepath.ToSlash(strings.TrimSpace(raw))
		if p == "" {
			continue
		}
		if !isPathAllowedForScope(scope, p) {
			errs = append(errs, fmt.Sprintf("越界改动 [--scope %s]: 禁止修改非所属模块文件 %s", scope, p))
		}
	}
	sort.Strings(errs)
	return errs
}

func isPathAllowedForScope(scope, slashPath string) bool {
	if scope == "platform" {
		// platform 维护底座与壳层，禁止顺手改独立业务模块或 AI 微内核内部实现
		if strings.HasPrefix(slashPath, "backend/internal/ai/") ||
			strings.HasPrefix(slashPath, "web/packages/ai/") ||
			strings.HasPrefix(slashPath, "web/packages/feature/ai-overview-ui/") {
			return false
		}
		for id := range activePlatformManifest("").autonomousWorkshopIDs {
			if strings.HasPrefix(slashPath, "backend/internal/feature/"+id+"/") ||
				strings.HasPrefix(slashPath, "web/packages/feature/"+id+"-ui/") {
				return false
			}
		}
		return true
	}

	if scope == "ai-core" {
		return strings.HasPrefix(slashPath, "backend/internal/ai/") ||
			strings.HasPrefix(slashPath, "web/packages/ai/")
	}

	if scope == "ai-overview" {
		return strings.HasPrefix(slashPath, "web/packages/feature/ai-overview-ui/")
	}

	backendPrefix := "backend/internal/feature/" + scope + "/"
	frontendPrefix := "web/packages/feature/" + scope + "-ui/"
	return strings.HasPrefix(slashPath, backendPrefix) || strings.HasPrefix(slashPath, frontendPrefix)
}

func listGitChangedPaths(repoRoot, baseRef string) ([]string, error) {
	seen := make(map[string]struct{})
	addLine := func(p string) {
		p = strings.TrimSpace(strings.Trim(p, `"`))
		if p != "" {
			seen[filepath.ToSlash(p)] = struct{}{}
		}
	}

	// 1. 当前工作区已修改 / 暂存 / 未跟踪文件
	statusCmd := exec.Command("git", "-C", repoRoot, "status", "--porcelain", "-uall")
	out, err := statusCmd.Output()
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n") {
		if len(line) < 4 {
			continue
		}
		entry := strings.TrimSpace(line[3:])
		if idx := strings.Index(entry, " -> "); idx >= 0 {
			addLine(entry[:idx])
			addLine(entry[idx+4:])
		} else {
			addLine(entry)
		}
	}

	// 2. 若提供 --base <ref>，合并该分支相对基线的全部提交变更
	if strings.TrimSpace(baseRef) != "" {
		diffCmd := exec.Command("git", "-C", repoRoot, "diff", "--name-only", strings.TrimSpace(baseRef)+"...HEAD")
		diffOut, diffErr := diffCmd.Output()
		if diffErr != nil {
			return nil, fmt.Errorf("git diff --base %s 失败: %w", baseRef, diffErr)
		}
		for _, line := range strings.Split(strings.ReplaceAll(string(diffOut), "\r\n", "\n"), "\n") {
			addLine(line)
		}
	}

	result := make([]string, 0, len(seen))
	for p := range seen {
		result = append(result, p)
	}
	sort.Strings(result)
	return result, nil
}

// RunTestFeature 执行单个功能模块（含独立 AI 平台、ai-core、ai-overview）的快速隔离闭环校验。
func RunTestFeature(repoRoot, featureID string) int {
	featureID = strings.TrimSpace(featureID)
	if featureID == "" {
		fmt.Fprintln(os.Stderr, "[arch test-feature] 缺少模块 ID，示例: motehalo-cli arch test-feature codex 或 ai-core")
		return 2
	}

	if featureID == "ai-core" {
		return runTestAICoreScope(repoRoot)
	}

	backendDir := filepath.Join(repoRoot, "backend", "internal", "feature", featureID)
	frontendDir := filepath.Join(repoRoot, "web", "packages", "feature", featureID+"-ui")
	if !cliutil.DirExists(backendDir) && !cliutil.DirExists(frontendDir) {
		fmt.Fprintf(os.Stderr, "[arch test-feature] 未找到模块 %q 的后端或前端包目录\n", featureID)
		return 2
	}

	if cliutil.DirExists(backendDir) {
		fmt.Printf("[arch test-feature:%s] 1/3 运行 Go 模块竞态单测...\n", featureID)
		cmd := exec.Command("go", "-C", filepath.Join(repoRoot, "backend"), "test", "-race", "-count=1", "./internal/feature/"+featureID+"/...")
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			fmt.Fprintf(os.Stderr, "[arch test-feature:%s] Go 单测失败: %v\n", featureID, err)
			return 1
		}
	}

	if cliutil.DirExists(filepath.Join(frontendDir, "src", "__tests__")) {
		fmt.Printf("[arch test-feature:%s] 2/3 运行前端模块 Vitest 单测...\n", featureID)
		cmd := exec.Command("pnpm", "--dir", filepath.Join(repoRoot, "web"), "exec", "vitest", "run", "packages/feature/"+featureID+"-ui")
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			fmt.Fprintf(os.Stderr, "[arch test-feature:%s] 前端单测失败: %v\n", featureID, err)
			return 1
		}
	} else if cliutil.DirExists(filepath.Join(frontendDir, "src")) {
		fmt.Fprintf(os.Stderr, "[arch test-feature:%s] 前端模块 %s 缺少 src/__tests__ 测试目录，禁止静默跳过 Vitest\n", featureID, frontendDir)
		return 1
	}

	fmt.Printf("[arch test-feature:%s] 3/3 执行架构边界与 --scope %s 越界门禁...\n", featureID, featureID)
	return RunArchCheckWithOptions(repoRoot, ArchCheckOptions{Scope: featureID})
}

func runTestAICoreScope(repoRoot string) int {
	fmt.Println("[arch test-feature:ai-core] 1/3 运行 Go AI 微内核竞态单测...")
	goCmd := exec.Command("go", "-C", filepath.Join(repoRoot, "backend"), "test", "-race", "-count=1", "./internal/ai/...")
	goCmd.Stdout = os.Stdout
	goCmd.Stderr = os.Stderr
	if err := goCmd.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "[arch test-feature:ai-core] Go 单测失败: %v\n", err)
		return 1
	}

	fmt.Println("[arch test-feature:ai-core] 2/3 运行前端 AI 内核包 Vitest 单测...")
	webCmd := exec.Command("pnpm", "--dir", filepath.Join(repoRoot, "web"), "exec", "vitest", "run", "packages/ai")
	webCmd.Stdout = os.Stdout
	webCmd.Stderr = os.Stderr
	if err := webCmd.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "[arch test-feature:ai-core] 前端单测失败: %v\n", err)
		return 1
	}

	fmt.Println("[arch test-feature:ai-core] 3/3 执行架构边界与 --scope ai-core 越界门禁...")
	return RunArchCheckWithOptions(repoRoot, ArchCheckOptions{Scope: "ai-core"})
}
