package arch

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"motehalo/backend/internal/cli/arch/quality"
	"motehalo/backend/internal/cli/arch/report"
	"motehalo/backend/internal/cli/cliutil"
	"motehalo/backend/internal/core/i18n"
)

var (
	tsFromImportRe    = regexp.MustCompile(`(?m)(?:import|export)\s+(?:type\s+)?(?:[\s\S]*?)\s+from\s+["']([^"']+)["']`)
	tsSideEffectImpRe = regexp.MustCompile(`(?m)^\s*import\s+["']([^"']+)["']`)
	tsDynamicImpRe    = regexp.MustCompile(`(?:import|require)\(\s*["']([^"']+)["']\s*\)`)
	tsBackendCallRe   = regexp.MustCompile(`backend\.(?:call|subscribe)\(\s*["']([a-z0-9_]+)\.[a-zA-Z0-9_]+["']`)
	twContentBlockRe  = regexp.MustCompile(`(?s)content\s*:\s*\[([^\]]*)\]`)
	twStringLiteralRe = regexp.MustCompile(`["']([^"']+)["']`)
	twBraceGroupRe    = regexp.MustCompile(`\{([^}]+)\}`)
	tsQuotedLitRe     = regexp.MustCompile(`(?:"([^"\\]*)"|'([^'\\]*)'|` + "`([^`\\\\]*)`" + `)`)
)

var sharedPlatformRPCPrefixes = map[string]bool{
	"host":        true,
	"trace":       true,
	"diagnostics": true,
}

type packageManifestJSON struct {
	Name             string            `json:"name"`
	Exports          any               `json:"exports"`
	Dependencies     map[string]string `json:"dependencies"`
	PeerDependencies map[string]string `json:"peerDependencies"`
}

func loadPackageDeclaredDeps(pkgRoot string, cache map[string]map[string]bool) (map[string]bool, bool) {
	if cached, ok := cache[pkgRoot]; ok {
		return cached, true
	}
	raw, err := os.ReadFile(filepath.Join(pkgRoot, "package.json"))
	if err != nil {
		return nil, false
	}
	var manifest packageManifestJSON
	if json.Unmarshal(raw, &manifest) != nil {
		return nil, false
	}
	declared := make(map[string]bool, len(manifest.Dependencies)+len(manifest.PeerDependencies))
	for k := range manifest.Dependencies {
		declared[k] = true
	}
	for k := range manifest.PeerDependencies {
		declared[k] = true
	}
	if manifest.Exports == nil {
		return nil, false
	}
	cache[pkgRoot] = declared
	return declared, true
}

func specifierToPackageName(spec string) string {
	clean := spec
	if idx := strings.IndexByte(clean, '?'); idx >= 0 {
		clean = clean[:idx]
	}
	if clean == "" || strings.HasPrefix(clean, ".") || strings.HasPrefix(clean, "node:") {
		return ""
	}
	if strings.HasPrefix(clean, "@") {
		parts := strings.Split(clean, "/")
		if len(parts) >= 2 {
			return parts[0] + "/" + parts[1]
		}
		return clean
	}
	if idx := strings.IndexByte(clean, '/'); idx >= 0 {
		return clean[:idx]
	}
	return clean
}

func isAllowedWorkshopRPCPrefix(allowed []string, prefix string) bool {
	for _, p := range allowed {
		if p == prefix {
			return true
		}
	}
	return false
}

func isWebZeroPlatformLeakZone(layer, pkgName string) bool {
	return layer == "ai" ||
		layer == "domain" ||
		(layer == "feature" && pkgName == "ai-overview-ui")
}

// checkWebZeroPlatformLeak 静态门禁：阻断具体 AI 平台 ID 泄露进共享 @motehalo/ai-*、ai-overview-ui 或 domain。
func checkWebZeroPlatformLeak(slashRel, stripped string) []string {
	var errs []string
	reported := make(map[string]bool)
	record := func(kind, detail string) {
		key := kind + ":" + detail
		if reported[key] {
			return
		}
		reported[key] = true
		errs = append(errs, i18n.T("cliArch.web.zeroPlatformLeak", kind, slashRel, detail))
	}

	// 1. 字符串字面量检查（精确拦截平台 ID 及其 RPC/路由前缀，放行 Tailwind cursor-pointer 等 CSS 类）
	for _, m := range tsQuotedLitRe.FindAllStringSubmatch(stripped, -1) {
		lit := m[1]
		if lit == "" {
			lit = m[2]
		}
		if lit == "" {
			lit = m[3]
		}
		if pid, hit := matchesPlatformStringLiteral(lit); hit {
			record("literal", fmt.Sprintf("%s=%q", pid, lit))
		}
	}

	// 2. 标识符与源码中的无歧义平台名检查
	for _, tok := range activePlatformManifest("").tsUnambigPlatRe.FindAllString(stripped, -1) {
		if pid, hit := matchesUnambiguousPlatformIdent(tok); hit {
			record("ident", fmt.Sprintf("%s in %s", pid, tok))
		}
	}

	return errs
}

type webBoundaryCheckState struct {
	repoRoot           string
	packagesRoot       string
	depCache           map[string]map[string]bool
	twPatterns         []*regexp.Regexp
	missingTailwindPkg map[string]bool
}

// checkWebBoundaries 执行前端全矩阵依赖隔离、公开出口、相对路径防越狱、跨模块 RPC 禁调、零平台泄露与 800 行硬上限检查。
func checkWebBoundaries(repoRoot, packagesRoot string) []string {
	if !cliutil.FileExists(filepath.Join(packagesRoot, "desktop-app", "package.json")) {
		return nil
	}
	st := &webBoundaryCheckState{
		repoRoot:           repoRoot,
		packagesRoot:       packagesRoot,
		depCache:           make(map[string]map[string]bool),
		twPatterns:         loadTailwindContentPatterns(repoRoot),
		missingTailwindPkg: make(map[string]bool),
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
		slashFull := filepath.ToSlash(p)
		if strings.Contains(slashFull, "/__tests__/") || strings.HasSuffix(slashFull, ".test.ts") || strings.HasSuffix(slashFull, ".test.tsx") {
			return nil
		}
		errs = append(errs, st.checkFile(p)...)
		return nil
	})
	return errs
}

func (st *webBoundaryCheckState) checkFile(p string) []string {
	rel, _ := filepath.Rel(st.packagesRoot, p)
	slashRel := filepath.ToSlash(rel)
	repoRel, _ := filepath.Rel(st.repoRoot, p)
	repoSlashRel := filepath.ToSlash(repoRel)

	raw, readErr := os.ReadFile(p)
	if readErr != nil {
		return nil
	}
	var errs []string
	if !strings.Contains(slashRel, "/src/generated/") && !strings.HasSuffix(slashRel, "/RpcContractMap.ts") && !strings.HasSuffix(slashRel, "/OperationTraceKeys.ts") {
		lines := report.CountPhysicalLines(raw)
		if lines > quality.DefaultMaxWebLines {
			errs = append(errs, i18n.T("cliArch.web.fileLinesExceeded", lines, quality.DefaultMaxWebLines, repoSlashRel))
		}
	}
	if strings.HasPrefix(slashRel, "domain/") && strings.HasSuffix(slashRel, ".tsx") {
		errs = append(errs, i18n.T("cliArch.web.domainNoTsx", slashRel))
	}

	pkgRoot, layer, pkgName := classifyWebPackage(st.packagesRoot, slashRel)
	if len(st.twPatterns) > 0 && strings.HasSuffix(slashRel, ".tsx") {
		webRel := "./packages/" + slashRel
		if !matchesAnyTailwindPattern(st.twPatterns, webRel) {
			pkgKey := layer + "/" + pkgName
			if layer == pkgName {
				pkgKey = pkgName
			}
			if !st.missingTailwindPkg[pkgKey] {
				st.missingTailwindPkg[pkgKey] = true
				errs = append(errs, i18n.T("cliArch.web.tailwindMissing", pkgKey, webRel))
			}
		}
	}
	stripped := report.StripTSComments(string(raw))
	declaredDeps, enforceDeps := loadPackageDeclaredDeps(pkgRoot, st.depCache)
	for _, spec := range extractTSSpecifiers(stripped) {
		errs = append(errs, validateWebSpecifier(p, pkgRoot, slashRel, layer, pkgName, spec)...)
		if enforceDeps {
			if depPkg := specifierToPackageName(spec); depPkg != "" && !declaredDeps[depPkg] {
				errs = append(errs, i18n.T("cliArch.web.ghostDep", layer, pkgName, depPkg, slashRel))
			}
		}
	}
	errs = append(errs, checkWebRPCCallIsolation(st.repoRoot, slashRel, layer, pkgName, stripped)...)
	if isWebZeroPlatformLeakZone(layer, pkgName) && !strings.Contains(slashRel, "/src/generated/") {
		errs = append(errs, checkWebZeroPlatformLeak(slashRel, stripped)...)
	}
	errs = append(errs, checkWebBrowserStorageGuard(slashRel, stripped)...)
	errs = append(errs, checkWebOperationTraceHygiene(slashRel, layer, string(raw))...)
	errs = append(errs, checkWebAntigravityNoRevProxy(slashRel, pkgName, stripped)...)
	return errs
}

var forbiddenWebAntigravityRevProxyTokens = []string{
	"revproxy",
	"cliproxy",
	"renderleadinggridcard",
	"renderpopoverleadingentry",
}

func checkWebAntigravityNoRevProxy(slashRel, pkgName, stripped string) []string {
	if pkgName != "antigravity-ui" {
		return nil
	}
	lower := strings.ToLower(stripped)
	var errs []string
	for _, tok := range forbiddenWebAntigravityRevProxyTokens {
		if strings.Contains(lower, tok) {
			errs = append(errs, i18n.T("cliArch.web.antigravityRevProxyForbidden", slashRel, tok))
		}
	}
	return errs
}

func checkWebRPCCallIsolation(repoRoot, slashRel, layer, pkgName, stripped string) []string {
	var errs []string
	if layer == "feature" {
		if allowedPrefixes, isWorkshop := activePlatformManifest(repoRoot).autonomousWorkshopRPCPrefx[pkgName]; isWorkshop {
			for _, m := range tsBackendCallRe.FindAllStringSubmatch(stripped, -1) {
				if !isAllowedWorkshopRPCPrefix(allowedPrefixes, m[1]) && !sharedPlatformRPCPrefixes[m[1]] {
					errs = append(errs, i18n.T("cliArch.web.featureCrossRpc", pkgName, m[1], slashRel))
				}
			}
		}
	} else if layer == "ai" {
		for _, m := range tsBackendCallRe.FindAllStringSubmatch(stripped, -1) {
			if m[1] != "ai" && !sharedPlatformRPCPrefixes[m[1]] {
				errs = append(errs, i18n.T("cliArch.web.aiCrossRpc", pkgName, m[1], slashRel))
			}
		}
	}
	return errs
}

func loadTailwindContentPatterns(repoRoot string) []*regexp.Regexp {
	raw, err := os.ReadFile(filepath.Join(repoRoot, "web", "tailwind.config.ts"))
	if err != nil {
		return nil
	}
	block := twContentBlockRe.FindStringSubmatch(string(raw))
	if len(block) < 2 {
		return nil
	}
	var out []*regexp.Regexp
	for _, m := range twStringLiteralRe.FindAllStringSubmatch(block[1], -1) {
		for _, expanded := range expandTailwindBraces(strings.TrimSpace(m[1])) {
			if re := compileTailwindGlob(expanded); re != nil {
				out = append(out, re)
			}
		}
	}
	return out
}

func expandTailwindBraces(pattern string) []string {
	loc := twBraceGroupRe.FindStringSubmatchIndex(pattern)
	if loc == nil {
		return []string{pattern}
	}
	prefix := pattern[:loc[0]]
	suffix := pattern[loc[1]:]
	alts := strings.Split(pattern[loc[2]:loc[3]], ",")
	var out []string
	for _, alt := range alts {
		out = append(out, expandTailwindBraces(prefix+strings.TrimSpace(alt)+suffix)...)
	}
	return out
}

func compileTailwindGlob(glob string) *regexp.Regexp {
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(glob); i++ {
		if strings.HasPrefix(glob[i:], "**/") {
			b.WriteString("(?:.*/)?")
			i += 2
			continue
		}
		if strings.HasPrefix(glob[i:], "**") {
			b.WriteString(".*")
			i++
			continue
		}
		if glob[i] == '*' {
			b.WriteString("[^/]*")
			continue
		}
		b.WriteString(regexp.QuoteMeta(glob[i : i+1]))
	}
	b.WriteString("$")
	re, err := regexp.Compile(b.String())
	if err != nil {
		return nil
	}
	return re
}

func matchesAnyTailwindPattern(patterns []*regexp.Regexp, relPath string) bool {
	for _, re := range patterns {
		if re.MatchString(relPath) {
			return true
		}
	}
	return false
}

func classifyWebPackage(packagesRoot, slashRel string) (pkgRoot, layer, pkgName string) {
	parts := strings.Split(slashRel, "/")
	if len(parts) >= 2 && (parts[0] == "core" || parts[0] == "app" || parts[0] == "feature" || parts[0] == "ai") {
		return filepath.Join(packagesRoot, parts[0], parts[1]), parts[0], parts[1]
	}
	if len(parts) >= 1 {
		return filepath.Join(packagesRoot, parts[0]), parts[0], parts[0]
	}
	return packagesRoot, "", ""
}

func extractTSSpecifiers(src string) []string {
	seen := make(map[string]struct{})
	var out []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" {
			return
		}
		if _, ok := seen[s]; ok {
			return
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	for _, m := range tsFromImportRe.FindAllStringSubmatch(src, -1) {
		add(m[1])
	}
	for _, m := range tsSideEffectImpRe.FindAllStringSubmatch(src, -1) {
		add(m[1])
	}
	for _, m := range tsDynamicImpRe.FindAllStringSubmatch(src, -1) {
		add(m[1])
	}
	return out
}

func validateWebSpecifier(filePath, pkgRoot, slashRel, layer, pkgName, spec string) []string {
	var errs []string

	// A. 相对路径导入严禁越狱跳出所属包根目录
	if strings.HasPrefix(spec, ".") {
		resolved := filepath.Clean(filepath.Join(filepath.Dir(filePath), filepath.FromSlash(spec)))
		relToPkg, err := filepath.Rel(pkgRoot, resolved)
		if err != nil || relToPkg == ".." || strings.HasPrefix(relToPkg, ".."+string(os.PathSeparator)) {
			errs = append(errs, i18n.T("cliArch.web.noRelativeEscape", slashRel, spec))
		}
		return errs
	}

	// A1. 渲染层生产代码严禁导入 node:* 原生模块
	if strings.HasPrefix(spec, "node:") {
		errs = append(errs, i18n.T("cliArch.web.noNodeBuiltin", slashRel, spec))
		return errs
	}

	// B. 全仓禁止深层穿透 @motehalo/<pkg>/<subpath>
	if strings.HasPrefix(spec, "@motehalo/") {
		rest := strings.TrimPrefix(spec, "@motehalo/")
		if strings.Contains(rest, "/") {
			errs = append(errs, i18n.T("cliArch.web.noDeepImport", slashRel, spec))
			return errs
		}
	}

	// B1. 全仓禁止回流已清退的 @motehalo/aihub-* 包
	if strings.HasPrefix(spec, "@motehalo/aihub-") {
		errs = append(errs, i18n.T("cliArch.web.legacyAihub", slashRel, spec))
		return errs
	}

	// B2. 全仓禁止回流已清退的 fe-smart-dialog 依赖
	if spec == "fe-smart-dialog" || strings.HasPrefix(spec, "fe-smart-dialog/") {
		errs = append(errs, i18n.T("cliArch.web.legacySmartDialog", slashRel, spec))
		return errs
	}

	// B3. 仅 @motehalo/core-design-system 允许直连 @radix-ui/* 与 sonner，上层须经设计系统消费
	if !(layer == "core" && pkgName == "design-system") && (strings.HasPrefix(spec, "@radix-ui/") || spec == "sonner" || strings.HasPrefix(spec, "sonner/")) {
		if layer != "domain" {
			errs = append(errs, i18n.T("cliArch.web.designSystemBoundary", slashRel, spec))
			return errs
		}
	}

	// B5. 仅 @motehalo/core-i18n 允许直连 i18next / react-i18next，上层须经 @motehalo/core-i18n 消费
	if !(layer == "core" && pkgName == "i18n") &&
		(spec == "i18next" || strings.HasPrefix(spec, "i18next/") || spec == "react-i18next" || strings.HasPrefix(spec, "react-i18next/")) {
		errs = append(errs, i18n.T("cliArch.web.i18nBoundary", slashRel, spec))
		return errs
	}

	// B4. 严禁非 AI 体系层直接导入 @motehalo/ai-*（desktop-app 组合根仅允许导入 @motehalo/ai-sdk 完成插件注册）
	if strings.HasPrefix(spec, "@motehalo/ai-") &&
		layer != "ai" &&
		!(layer == "feature" && activePlatformManifest("").aiSidebarFeaturePackages[pkgName]) &&
		!(layer == "desktop-app" && spec == "@motehalo/ai-sdk") {
		errs = append(errs, i18n.T("cliArch.web.aiKernelBoundary", slashRel, spec))
		return errs
	}

	// C. 分层单向 DAG 矩阵检查
	return append(errs, validateWebLayerMatrix(slashRel, layer, pkgName, spec)...)
}

func validateWebLayerMatrix(slashRel, layer, pkgName, spec string) []string {
	var errs []string
	switch layer {
	case "core":
		if strings.HasPrefix(spec, "@motehalo/app-") ||
			spec == "@motehalo/domain" ||
			strings.HasPrefix(spec, "@motehalo/feature-") ||
			spec == "@motehalo/desktop-app" {
			errs = append(errs, i18n.T("cliArch.web.coreNoUpward", slashRel, spec))
		}

	case "app":
		if pkgName == "desktop-ipc" {
			if spec == "@motehalo/app-shell" || spec == "@motehalo/domain" || strings.HasPrefix(spec, "@motehalo/feature-") || spec == "@motehalo/desktop-app" {
				errs = append(errs, i18n.T("cliArch.web.desktopIpcNoUpward", slashRel, spec))
			}
		} else if pkgName == "shell" {
			if strings.HasPrefix(spec, "@motehalo/feature-") || spec == "@motehalo/desktop-app" {
				errs = append(errs, i18n.T("cliArch.web.shellBoundary", slashRel, spec))
			}
		}

	case "domain":
		if spec == "react" ||
			spec == "react-dom" ||
			strings.HasPrefix(spec, "react/") ||
			strings.HasPrefix(spec, "react-dom/") ||
			spec == "fe-smart-dialog" ||
			strings.HasPrefix(spec, "fe-smart-dialog/") ||
			spec == "sonner" ||
			strings.HasPrefix(spec, "sonner/") ||
			strings.HasPrefix(spec, "@radix-ui/") ||
			spec == "@tanstack/react-query" ||
			strings.HasPrefix(spec, "@tanstack/react-query/") {
			errs = append(errs, i18n.T("cliArch.web.domainNoUI", slashRel, spec))
		}
		if spec == "@motehalo/app-shell" || strings.HasPrefix(spec, "@motehalo/feature-") || spec == "@motehalo/desktop-app" {
			errs = append(errs, i18n.T("cliArch.web.domainNoUpward", slashRel, spec))
		}

	case "ai":
		if spec == "@motehalo/app-shell" || spec == "@motehalo/desktop-app" || strings.HasPrefix(spec, "@motehalo/feature-") {
			errs = append(errs, i18n.T("cliArch.web.aiNoUpward", slashRel, spec))
		}
		if strings.HasPrefix(spec, "@motehalo/ai-") {
			targetSub := strings.TrimPrefix(spec, "@motehalo/ai-")
			if targetSub != pkgName {
				allowed := map[string]map[string]bool{
					"sdk":       {},
					"usage":     {"sdk": true},
					"workbench": {"sdk": true, "usage": true},
				}
				if allowSet, known := allowed[pkgName]; known && !allowSet[targetSub] {
					errs = append(errs, i18n.T("cliArch.web.aiDagViolation", slashRel, spec))
				}
			}
		}

	case "feature":
		if spec == "@motehalo/app-shell" || spec == "@motehalo/desktop-app" {
			errs = append(errs, i18n.T("cliArch.web.featureNoShell", slashRel, spec))
		}
		if strings.HasPrefix(spec, "@motehalo/feature-") {
			targetPkg := strings.TrimPrefix(spec, "@motehalo/feature-")
			if targetPkg != pkgName {
				errs = append(errs, i18n.T("cliArch.web.featureNoCross", slashRel, spec))
			}
		}
	}

	return errs
}
