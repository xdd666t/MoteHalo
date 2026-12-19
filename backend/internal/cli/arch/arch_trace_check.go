package arch

import (
	"motehalo/backend/internal/cli/cliutil"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"motehalo/backend/internal/app/background"
	"motehalo/backend/internal/cli/arch/report"
	"motehalo/backend/internal/core/persistence"
)

var (
	tsBrowserStorageRe = regexp.MustCompile(`\b(localStorage|sessionStorage)\b`)
	tsEphemeralHookRe  = regexp.MustCompile(
		`const\s+\[\s*(activeTab|subTab|selectedTab|activeTool|sortBy|viewMode|levelFilter|logFilter|hideIgnored|restoreMode|activePlatform|selectedPlatform|filter)\b[^=\n]*=\s*useState\b`,
	)
	tsTraceLiteralCallRe = regexp.MustCompile(
		`(?:traceManager\s*\??\.\s*(?:get|set)|useTrace(?:State|String|Bool|Number)(?:<[^>]+>)?)\s*\(\s*["']([a-z0-9_]+\.[a-z0-9_-]+)["']`,
	)
)

// browserStorageAllowlist 仅放行 OperationTrace 本地镜像与 SQLite 写穿缓存两处基础设施，禁止业务代码野用浏览器存储。
var browserStorageAllowlist = map[string]bool{
	"core/persistence/src/index.ts": true,
	"ai/usage/src/usagePrefs.ts":    true,
}

func isMachineLocalPathTraceKey(key string) bool {
	lower := strings.ToLower(strings.TrimSpace(key))
	return strings.HasSuffix(lower, "_dir") ||
		strings.HasSuffix(lower, "_path") ||
		strings.HasSuffix(lower, "_paths") ||
		strings.HasSuffix(lower, "_workdir")
}

func isMachineLocalPathTracePrefix(prefix string) bool {
	trimmed := strings.TrimRight(strings.ToLower(strings.TrimSpace(prefix)), "_")
	return isMachineLocalPathTraceKey(trimmed)
}

// checkWebBrowserStorageGuard 阻断绕过 OperationTrace 直接访问 localStorage / sessionStorage 的行为。
func checkWebBrowserStorageGuard(slashRel, stripped string) []string {
	if browserStorageAllowlist[slashRel] {
		return nil
	}
	var errs []string
	seen := make(map[string]bool)
	for _, m := range tsBrowserStorageRe.FindAllStringSubmatch(stripped, -1) {
		kind := m[1]
		if seen[kind] {
			continue
		}
		seen[kind] = true
		errs = append(errs, fmt.Sprintf("禁止绕过 OperationTrace 直接读写浏览器 %s（无法持久化进 SQLite 与备份还原）: %s", kind, slashRel))
	}
	return errs
}

// checkWebOperationTraceHygiene 阻断在 feature/ai/app 页面中用裸 useState 承载常见可持久交互态（须显式标注 // @ephemeral-state: <原因> 才放行）。
func checkWebOperationTraceHygiene(slashRel, layer, rawText string) []string {
	if layer != "feature" && layer != "ai" && layer != "app" {
		return nil
	}
	if strings.Contains(slashRel, "/src/generated/") {
		return nil
	}
	lines := strings.Split(strings.ReplaceAll(rawText, "\r\n", "\n"), "\n")
	var errs []string
	for idx, line := range lines {
		m := tsEphemeralHookRe.FindStringSubmatch(line)
		if len(m) < 2 {
			continue
		}
		prevLine := ""
		if idx > 0 {
			prevLine = lines[idx-1]
		}
		if strings.Contains(line, "@ephemeral-state:") || strings.Contains(prevLine, "@ephemeral-state:") {
			continue
		}
		errs = append(errs, fmt.Sprintf(
			"疑似未持久化交互态使用裸 useState (%s): %s:%d — 请改用 OperationTrace (useTraceState/useTraceString/useTraceBool)，若确属纯瞬态请加 // @ephemeral-state: <原因>",
			m[1], slashRel, idx+1,
		))
	}
	return errs
}

// checkNonPortablePathTraceKeys 强制所有本机路径类 OperationTrace 键列入 NonPortableKeys，严禁跨机同步本机路径。
func checkNonPortablePathTraceKeys() []string {
	var errs []string
	coreNonPortable := make(map[string]bool, len(persistence.CoreNonPortableTraceKeys))
	for _, k := range persistence.CoreNonPortableTraceKeys {
		coreNonPortable[k] = true
	}
	for k := range persistence.DefaultOperationTraceValues {
		if isMachineLocalPathTraceKey(k) && !coreNonPortable[k] {
			errs = append(errs, fmt.Sprintf("本机路径类核心 OperationTrace 键 %q 必须列入 CoreNonPortableTraceKeys（严禁跨机同步本机磁盘路径）", k))
		}
	}
	for _, fc := range background.WorkshopFeatureContracts() {
		if fc.Trace == nil {
			continue
		}
		nonPortable := make(map[string]bool, len(fc.Trace.NonPortableKeys))
		for _, k := range fc.Trace.NonPortableKeys {
			nonPortable[k] = true
		}
		for k := range fc.Trace.Defaults {
			if isMachineLocalPathTraceKey(k) && !nonPortable[k] {
				errs = append(errs, fmt.Sprintf("模块 %s 的本机路径类 OperationTrace 键 %q 必须列入 NonPortableKeys（严禁跨机同步本机磁盘路径）", fc.ID, k))
			}
		}
		nonPortablePfx := make(map[string]bool, len(fc.Trace.NonPortablePrefixes))
		for _, pfx := range fc.Trace.NonPortablePrefixes {
			nonPortablePfx[pfx] = true
		}
		for _, pfx := range fc.Trace.DynamicPrefixes {
			if isMachineLocalPathTracePrefix(pfx) && !nonPortablePfx[pfx] {
				errs = append(errs, fmt.Sprintf("模块 %s 的本机路径类动态 OperationTrace 前缀 %q 必须列入 NonPortablePrefixes（严禁跨机同步本机磁盘路径）", fc.ID, pfx))
			}
		}
	}
	return errs
}

// checkOperationTraceUsageAndCoverage 校验前端字面量 Trace 键均已在 Go 权威表声明，且 Go 声明的每个静态键均有真实消费（零僵尸键）。
func checkOperationTraceUsageAndCoverage(repoRoot string) []string {
	allStatic := background.AllTraceDefaults()
	var dynPrefixes []string
	for _, fc := range background.WorkshopFeatureContracts() {
		if fc.Trace != nil {
			dynPrefixes = append(dynPrefixes, fc.Trace.DynamicPrefixes...)
		}
	}

	isDeclared := func(k string) bool {
		if _, ok := allStatic[k]; ok {
			return true
		}
		for _, dp := range dynPrefixes {
			if strings.HasPrefix(k, dp) && len(k) > len(dp) {
				return true
			}
		}
		return false
	}

	used := make(map[string]bool, len(allStatic))
	camelToKey := make(map[string]string, len(allStatic))
	for k := range allStatic {
		camelToKey[traceKeyToCamel(k)] = k
	}

	errs := scanWebTraceKeyUsage(filepath.Join(repoRoot, "web", "packages"), allStatic, camelToKey, isDeclared, used)
	scanBackendTraceKeyUsage(filepath.Join(repoRoot, "backend", "internal"), allStatic, used)

	for _, k := range sortedMapKeys(allStatic) {
		if !used[k] {
			errs = append(errs, fmt.Sprintf("检测到未消费的僵尸 OperationTrace 键 %q：请接入真实读写消费或物理删除该废弃键", k))
		}
	}
	return errs
}

func scanWebTraceKeyUsage(
	packagesRoot string,
	allStatic map[string]string,
	camelToKey map[string]string,
	isDeclared func(string) bool,
	used map[string]bool,
) []string {
	if !cliutil.FileExists(filepath.Join(packagesRoot, "desktop-app", "package.json")) {
		return nil
	}
	var errs []string
	_ = filepath.WalkDir(packagesRoot, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			switch d.Name() {
			case ".tsbuild", "dist", "node_modules":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".ts") && !strings.HasSuffix(p, ".tsx") {
			return nil
		}
		slash := filepath.ToSlash(p)
		if strings.Contains(slash, "/__tests__/") || strings.HasSuffix(slash, ".test.ts") || strings.HasSuffix(slash, ".test.tsx") ||
			strings.Contains(slash, "/src/generated/") || strings.HasSuffix(slash, "/OperationTraceKeys.ts") {
			return nil
		}
		raw, readErr := os.ReadFile(p)
		if readErr != nil {
			return nil
		}
		stripped := report.StripTSComments(string(raw))
		rel, _ := filepath.Rel(packagesRoot, p)
		slashRel := filepath.ToSlash(rel)
		for _, m := range tsTraceLiteralCallRe.FindAllStringSubmatch(stripped, -1) {
			if !isDeclared(m[1]) {
				errs = append(errs, fmt.Sprintf("前端引用了未在 Go 注册的 OperationTrace 键 %q（后端将静默丢弃）: %s", m[1], slashRel))
			}
		}
		for k := range allStatic {
			if !used[k] && (strings.Contains(stripped, `"`+k+`"`) || strings.Contains(stripped, `'`+k+`'`)) {
				used[k] = true
			}
		}
		for camel, k := range camelToKey {
			if !used[k] && strings.Contains(stripped, "."+camel) {
				used[k] = true
			}
		}
		return nil
	})
	return errs
}

func scanBackendTraceKeyUsage(backendInternal string, allStatic map[string]string, used map[string]bool) {
	_ = filepath.WalkDir(backendInternal, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		rel, _ := filepath.Rel(backendInternal, p)
		slashRel := filepath.ToSlash(rel)
		if strings.HasPrefix(slashRel, "cli/") ||
			slashRel == "core/persistence/operation_trace.go" ||
			slashRel == "ai/runtime/rpc_contract.go" ||
			strings.HasSuffix(slashRel, "/rpc_module.go") ||
			strings.HasSuffix(slashRel, "/plugin.go") {
			return nil
		}
		raw, readErr := os.ReadFile(p)
		if readErr != nil {
			return nil
		}
		text := string(raw)
		for k := range allStatic {
			if !used[k] && strings.Contains(text, `"`+k+`"`) {
				used[k] = true
			}
		}
		return nil
	})
}
