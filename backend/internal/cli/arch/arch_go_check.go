package arch

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"motehalo/backend/internal/cli/arch/report"
	"motehalo/backend/internal/core/i18n"
)

const maxGoLines = 600

var forbiddenCorePersistenceTokens = []string{
	`"aihub.`,
	`"ai.`,
	`"codex.`,
	`"antigravity.`,
}

var forbiddenAntigravityRevProxyTokens = []string{
	"revproxy",
	"cliproxy",
	"reverse_proxy",
	"reverseproxy",
}

func checkAntigravityNoRevProxy(slashRel string, raw []byte) []string {
	if !strings.HasPrefix(slashRel, "feature/antigravity/") {
		return nil
	}
	lower := strings.ToLower(string(raw))
	var errs []string
	for _, tok := range forbiddenAntigravityRevProxyTokens {
		if strings.Contains(lower, tok) {
			errs = append(errs, i18n.T("cliArch.go.antigravityRevProxyForbidden", slashRel, tok))
		}
	}
	return errs
}

// checkGoBoundariesAndLineCaps 执行后端 Go 全矩阵单向 DAG 边界、行数上限、core 纯净度与零平台硬编码泄露校验。
func checkGoBoundariesAndLineCaps(internalRoot string) []string {
	var errs []string
	fset := token.NewFileSet()
	_ = filepath.WalkDir(internalRoot, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") {
			return nil
		}
		rel, _ := filepath.Rel(internalRoot, p)
		slashRel := filepath.ToSlash(rel)
		isTest := strings.HasSuffix(slashRel, "_test.go")

		raw, readErr := os.ReadFile(p)
		if readErr != nil {
			return nil
		}
		if !isTest {
			errs = append(errs, checkAntigravityNoRevProxy(slashRel, raw)...)
			lines := report.CountPhysicalLines(raw)
			if lines > maxGoLines {
				errs = append(errs, i18n.T("cliArch.go.fileLinesExceeded", lines, maxGoLines, slashRel))
			}
			if strings.HasPrefix(slashRel, "ai/") && !strings.HasPrefix(slashRel, "ai/spi/") {
				if strings.Contains(string(raw), "Capable)") && strings.Contains(string(raw), ".(spi.") {
					errs = append(errs, i18n.T("cliArch.go.rawSpiAssertion", slashRel))
				}
			}
			if strings.HasPrefix(slashRel, "core/persistence/") && slashRel != "core/persistence/operation_trace.go" {
				text := string(raw)
				for _, tok := range forbiddenCorePersistenceTokens {
					if strings.Contains(text, tok) {
						errs = append(errs, i18n.T("cliArch.go.corePersistenceHardcoded", slashRel, tok))
					}
				}
			}
		}

		needZeroLeak := !isTest && isGoZeroPlatformLeakZone(slashRel)
		parseMode := parser.ImportsOnly
		if needZeroLeak {
			parseMode = 0
		}
		astFile, parseErr := parser.ParseFile(fset, p, raw, parseMode)
		if parseErr != nil {
			errs = append(errs, i18n.T("cliArch.go.parseGoFailed", slashRel, parseErr))
			return nil
		}
		for _, imp := range astFile.Imports {
			impPath := strings.Trim(imp.Path.Value, `"`)
			errs = append(errs, validateGoImport(slashRel, impPath, isTest)...)
		}
		if needZeroLeak {
			errs = append(errs, checkGoZeroPlatformLeak(slashRel, astFile)...)
		}
		return nil
	})
	return errs
}

func isGoZeroPlatformLeakZone(slashRel string) bool {
	return strings.HasPrefix(slashRel, "ai/") ||
		strings.HasPrefix(slashRel, "feature/webdav/") ||
		strings.HasPrefix(slashRel, "desktophost/")
}

func matchesPlatformStringLiteral(val string) (string, bool) {
	lower := strings.ToLower(strings.TrimSpace(val))
	if lower == "" {
		return "", false
	}
	for _, pid := range activePlatformManifest("").aiPlatformIDsAll {
		if lower == pid ||
			strings.HasPrefix(lower, pid+".") ||
			strings.HasPrefix(lower, pid+":") ||
			strings.HasPrefix(lower, pid+"_") ||
			strings.HasPrefix(lower, "/"+pid) ||
			strings.Contains(lower, "feature/"+pid) {
			return pid, true
		}
	}
	return "", false
}

func splitIdentWords(name string) []string {
	var words []string
	var cur []rune
	runes := []rune(name)
	flush := func() {
		if len(cur) > 0 {
			words = append(words, strings.ToLower(string(cur)))
			cur = cur[:0]
		}
	}
	for i, r := range runes {
		if r == '_' || r == '-' || r == '.' || r == '/' || r == ':' {
			flush()
			continue
		}
		isUpper := r >= 'A' && r <= 'Z'
		prevLower := i > 0 && runes[i-1] >= 'a' && runes[i-1] <= 'z'
		nextLower := i+1 < len(runes) && runes[i+1] >= 'a' && runes[i+1] <= 'z'
		if isUpper && len(cur) > 0 && (prevLower || nextLower) {
			flush()
		}
		cur = append(cur, r)
	}
	flush()
	return words
}

func matchesUnambiguousPlatformIdent(name string) (string, bool) {
	for _, w := range splitIdentWords(name) {
		for _, pid := range activePlatformManifest("").aiPlatformUnambiguousIDs {
			if w == pid {
				return pid, true
			}
		}
	}
	return "", false
}

// checkGoZeroPlatformLeak 静态 AST 门禁：阻断任何具体 AI 平台 ID 泄露进共享微内核、WebDAV 或桌面壳层。
func checkGoZeroPlatformLeak(slashRel string, file *ast.File) []string {
	var errs []string
	reported := make(map[string]bool)
	record := func(kind, detail string) {
		key := kind + ":" + detail
		if reported[key] {
			return
		}
		reported[key] = true
		errs = append(errs, i18n.T("cliArch.go.zeroPlatformLeak", kind, slashRel, detail))
	}

	ast.Inspect(file, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.ImportSpec:
			return false
		case *ast.BasicLit:
			if node.Kind == token.STRING {
				if unquoted, err := strconv.Unquote(node.Value); err == nil {
					if pid, hit := matchesPlatformStringLiteral(unquoted); hit {
						record("literal", fmt.Sprintf("%s=%q", pid, unquoted))
					}
				}
			}
		case *ast.Ident:
			if pid, hit := matchesUnambiguousPlatformIdent(node.Name); hit {
				record("ident", fmt.Sprintf("%s in %s", pid, node.Name))
			}
		}
		return true
	})
	return errs
}

const aiCoreImportPrefix = "motehalo/backend/internal/ai/"

var aiCoreSubpkgAllowed = map[string]map[string]bool{
	"spi":         {},
	"hostenv":     {"spi": true},
	"platformkit": {"spi": true, "hostenv": true},
	"store":       {"spi": true, "hostenv": true},
	"oauth":       {"spi": true, "hostenv": true, "store": true},
	"proxy":       {"spi": true, "hostenv": true, "store": true},
	"fingerprint": {"spi": true, "hostenv": true, "store": true},
	"usage":       {"spi": true, "hostenv": true, "store": true},
	"instances":   {"spi": true, "hostenv": true, "store": true, "proxy": true, "fingerprint": true},
	"transfer":    {"spi": true, "hostenv": true, "store": true},
	"tray":        {"spi": true, "hostenv": true, "store": true},
	"automation":  {"spi": true, "hostenv": true, "store": true, "usage": true},
	"runtime": {
		"spi": true, "hostenv": true, "store": true,
		"oauth": true, "proxy": true, "fingerprint": true,
		"instances": true, "transfer": true, "tray": true,
		"automation": true, "usage": true,
	},
}

var featureAllowedAICoreSubpkgs = map[string]bool{
	"spi":         true,
	"hostenv":     true,
	"platformkit": true,
	"oauth":       true,
	"proxy":       true,
	"fingerprint": true,
	"usage":       true,
}

func validateGoImport(slashRel, impPath string, isTest bool) []string {
	var errs []string

	if strings.HasPrefix(impPath, "motehalo/backend/internal/feature/aihub") {
		errs = append(errs, i18n.T("cliArch.go.legacyAihubForbidden", slashRel, impPath))
		return errs
	}

	switch {
	case strings.HasPrefix(slashRel, "core/"):
		if strings.HasPrefix(impPath, aiCoreImportPrefix) ||
			strings.Contains(impPath, "motehalo/backend/internal/feature/") ||
			strings.Contains(impPath, "motehalo/backend/internal/app/") ||
			strings.Contains(impPath, "motehalo/backend/internal/desktophost") ||
			impPath == "github.com/egoist/mygo" {
			errs = append(errs, i18n.T("cliArch.go.coreNoUpward", slashRel, impPath))
		}

	case strings.HasPrefix(slashRel, "ai/"):
		srcSub := strings.Split(strings.TrimPrefix(slashRel, "ai/"), "/")[0]
		if impPath == "github.com/egoist/mygo" || strings.Contains(impPath, "motehalo/backend/internal/desktophost") {
			errs = append(errs, i18n.T("cliArch.go.aiNoDesktopGUI", slashRel, impPath))
		}
		if strings.HasPrefix(impPath, "motehalo/backend/internal/app/") {
			errs = append(errs, i18n.T("cliArch.go.aiNoAppLayer", slashRel, impPath))
		}
		if strings.HasPrefix(impPath, "motehalo/backend/internal/feature/") {
			errs = append(errs, i18n.T("cliArch.go.aiNoFeatureLayer", slashRel, impPath))
		}
		if impPath == "os/exec" && !isTest {
			errs = append(errs, i18n.T("cliArch.go.aiNoRawExec", slashRel))
		}
		if strings.HasPrefix(impPath, aiCoreImportPrefix) {
			dstSub := strings.Split(strings.TrimPrefix(impPath, aiCoreImportPrefix), "/")[0]
			if dstSub != srcSub {
				if allowSet, known := aiCoreSubpkgAllowed[srcSub]; known && !allowSet[dstSub] {
					errs = append(errs, i18n.T("cliArch.go.aiDagViolation", slashRel, srcSub, impPath, dstSub))
				}
			}
		}

	case strings.HasPrefix(slashRel, "feature/"):
		parts := strings.Split(slashRel, "/")
		selfFeature := parts[1]
		if impPath == "github.com/egoist/mygo" || strings.Contains(impPath, "motehalo/backend/internal/desktophost") {
			errs = append(errs, i18n.T("cliArch.go.featureNoDesktopGUI", slashRel, impPath))
		}
		if strings.HasPrefix(impPath, "motehalo/backend/internal/app/") {
			errs = append(errs, i18n.T("cliArch.go.featureNoAppLayer", slashRel, impPath))
		}
		if impPath == "os/exec" && !isTest {
			errs = append(errs, i18n.T("cliArch.go.featureNoRawExec", slashRel))
		}
		if strings.HasPrefix(impPath, "motehalo/backend/internal/feature/") {
			targetFeat := strings.Split(strings.TrimPrefix(impPath, "motehalo/backend/internal/feature/"), "/")[0]
			if targetFeat != selfFeature {
				errs = append(errs, i18n.T("cliArch.go.featureNoCrossImport", slashRel, impPath))
			}
		}
		if !isTest && strings.HasPrefix(impPath, aiCoreImportPrefix) {
			dstSub := strings.Split(strings.TrimPrefix(impPath, aiCoreImportPrefix), "/")[0]
			if !featureAllowedAICoreSubpkgs[dstSub] {
				errs = append(errs, i18n.T("cliArch.go.featureNoRestrictedAI", dstSub, slashRel, impPath))
			}
		}

	case strings.HasPrefix(slashRel, "app/desktopipc/"):
		if strings.HasPrefix(impPath, "motehalo/backend/internal/feature/") ||
			strings.HasPrefix(impPath, aiCoreImportPrefix) ||
			strings.HasPrefix(impPath, "motehalo/backend/internal/desktophost") ||
			impPath == "github.com/egoist/mygo" {
			errs = append(errs, i18n.T("cliArch.go.desktopipcBoundary", slashRel, impPath))
		}

	case strings.HasPrefix(slashRel, "app/background/"):
		if strings.HasPrefix(impPath, "motehalo/backend/internal/desktophost") || impPath == "github.com/egoist/mygo" {
			errs = append(errs, i18n.T("cliArch.go.backgroundBoundary", slashRel, impPath))
		}

	case strings.HasPrefix(slashRel, "desktophost/"):
		if strings.HasPrefix(impPath, "motehalo/backend/internal/feature/") || strings.HasPrefix(impPath, aiCoreImportPrefix) {
			errs = append(errs, i18n.T("cliArch.go.desktophostBoundary", slashRel, impPath))
		}
		if strings.HasPrefix(slashRel, "desktophost/taskbar/") && impPath == "motehalo/backend/internal/desktophost" {
			errs = append(errs, i18n.T("cliArch.go.taskbarNoUpward", slashRel, impPath))
		}

	case strings.HasPrefix(slashRel, "cli/"):
		srcSub := strings.Split(strings.TrimPrefix(slashRel, "cli/"), "/")[0]
		if (srcSub == "cliutil" || srcSub == "usercmd" || srcSub == "mcp" || srcSub == "arch") &&
			strings.HasPrefix(impPath, "motehalo/backend/internal/cli/release") {
			errs = append(errs, i18n.T("cliArch.go.cliNoRelease", srcSub, slashRel, impPath))
		}
		if (srcSub == "usercmd" || srcSub == "mcp") && strings.HasPrefix(impPath, "motehalo/backend/internal/cli/arch") {
			errs = append(errs, i18n.T("cliArch.go.cliNoArch", srcSub, slashRel, impPath))
		}
	}

	return errs
}
