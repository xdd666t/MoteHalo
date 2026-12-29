package pkgupgrade

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/process"
)

const (
	// CodexCLICustomPathKey 是 GlobalAISettings.CustomClientPaths 中保存 Codex CLI 自定义路径的键名。
	CodexCLICustomPathKey = "codex_cli"
	// LatestCacheTTL 是远端版本检查缓存时间。
	LatestCacheTTL = 5 * time.Minute
	// UpgradeLimit 是包管理器升级最大时长。
	UpgradeLimit = 10 * time.Minute
)

// Plan 描述检测到的系统全局 Codex CLI 包管理器升级计划。
type Plan struct {
	Source  string
	Tool    string
	Display string
	Args    []string
}

// JobMeta 描述最近一次或进行中的安装/升级任务的方式与是否支持托管直装回退。
type JobMeta struct {
	Method             string
	CanFallbackManaged bool
}

// Runner 抽象命令执行函数（便于单测注入桩）。
type Runner func(ctx context.Context, binary string, args []string, workDir string, extraEnv, removeEnv []string) (process.CaptureResult, error)

// ResolveBestPlan 从候选来源列表中择优生成包管理器原地升级计划。
func ResolveBestPlan(ctx context.Context, sources []string, runner Runner, hasCustomRunner bool) *Plan {
	best := ""
	for _, src := range sources {
		if !IsPackageManagedSource(src) {
			continue
		}
		if best == "" || SourcePriority(src) > SourcePriority(best) {
			best = src
		}
	}
	if best == "" {
		return nil
	}
	return BuildPlan(ctx, best, runner, hasCustomRunner)
}

// IsPackageManagedSource 判断候选来源是否支持经包管理器原地升级。
func IsPackageManagedSource(src string) bool {
	switch src {
	case "npm", "npm_native", "pnpm", "homebrew", "scoop", "bun", "volta":
		return true
	default:
		return false
	}
}

// SourcePriority 返回包管理器来源升级优先级。
func SourcePriority(src string) int {
	switch src {
	case "npm_native", "npm":
		return 60
	case "homebrew":
		return 55
	case "pnpm":
		return 50
	case "scoop":
		return 45
	case "volta":
		return 40
	case "bun":
		return 35
	default:
		return 0
	}
}

// BuildPlan 根据候选来源与 PATH 查找结果构建包管理器升级命令。
func BuildPlan(ctx context.Context, src string, runner Runner, hasCustomRunner bool) *Plan {
	tool := src
	if src == "npm_native" {
		tool = "npm"
	} else if src == "homebrew" {
		tool = "brew"
	}
	toolPath := FindToolOnPATH(tool)
	if toolPath == "" && !hasCustomRunner {
		return nil
	}
	if toolPath == "" {
		toolPath = tool
	}
	switch tool {
	case "npm":
		return &Plan{Source: src, Tool: toolPath, Display: "npm install -g @openai/codex@latest", Args: []string{"install", "-g", "@openai/codex@latest"}}
	case "pnpm":
		return &Plan{Source: src, Tool: toolPath, Display: "pnpm add -g @openai/codex@latest", Args: []string{"add", "-g", "@openai/codex@latest"}}
	case "brew":
		if isBrewCaskCodex(ctx, toolPath, runner) {
			return &Plan{Source: src, Tool: toolPath, Display: "brew upgrade --cask codex", Args: []string{"upgrade", "--cask", "codex"}}
		}
		return &Plan{Source: src, Tool: toolPath, Display: "brew upgrade codex", Args: []string{"upgrade", "codex"}}
	case "scoop":
		return &Plan{Source: src, Tool: toolPath, Display: "scoop update codex", Args: []string{"update", "codex"}}
	case "bun":
		return &Plan{Source: src, Tool: toolPath, Display: "bun add -g @openai/codex@latest", Args: []string{"add", "-g", "@openai/codex@latest"}}
	case "volta":
		return &Plan{Source: src, Tool: toolPath, Display: "volta install @openai/codex@latest", Args: []string{"install", "@openai/codex@latest"}}
	default:
		return nil
	}
}

func isBrewCaskCodex(ctx context.Context, brewPath string, runner Runner) bool {
	if runner == nil {
		return false
	}
	pCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	res, err := runner(pCtx, brewPath, []string{"list", "--cask", "codex"}, "", []string{"NO_COLOR=1"}, nil)
	return err == nil && res.ExitCode == 0
}

// FindToolOnPATH 在系统 PATH 中定位可执行文件或 Windows 脚本垫片。
func FindToolOnPATH(name string) string {
	names := []string{name}
	if runtime.GOOS == "windows" {
		names = []string{name + ".cmd", name + ".exe", name + ".bat", name}
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			continue
		}
		for _, candidate := range names {
			full := filepath.Join(dir, candidate)
			if hostenv.FileExistsRegular(full) {
				return full
			}
		}
	}
	return ""
}

// Execute 执行包管理器升级命令并兼容 Windows .cmd/.bat 垫片。
func Execute(ctx context.Context, plan Plan, customRunner Runner) (process.CaptureResult, error) {
	if customRunner != nil {
		return customRunner(ctx, plan.Tool, plan.Args, "", []string{"NO_COLOR=1", "CI=1"}, nil)
	}
	execBin, execArgs := plan.Tool, plan.Args
	if runtime.GOOS == "windows" {
		low := strings.ToLower(execBin)
		if strings.HasSuffix(low, ".cmd") || strings.HasSuffix(low, ".bat") {
			comspec := spi.NonEmptyOr(strings.TrimSpace(os.Getenv("COMSPEC")), "cmd.exe")
			execArgs = append([]string{"/d", "/c", execBin}, execArgs...)
			execBin = comspec
		}
	}
	return process.RunCaptured(ctx, process.CaptureOptions{
		Name: "codex-cli-pkg-upgrade", Executable: execBin, Args: execArgs,
		ExtraEnv: []string{"NO_COLOR=1", "CI=1"}, MaxOutputBytes: 256 * 1024,
	})
}

// ConciseError 提取命令输出中最后一行有效错误摘要。
func ConciseError(res process.CaptureResult, err error) string {
	raw := strings.TrimSpace(string(res.Stderr))
	if raw == "" {
		raw = strings.TrimSpace(string(res.Stdout))
	}
	if raw == "" && err != nil {
		raw = strings.TrimSpace(err.Error())
	}
	if raw == "" {
		return "exit error"
	}
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line != "" {
			if len(line) > 220 {
				return line[:220] + "..."
			}
			return line
		}
	}
	return "exit error"
}
