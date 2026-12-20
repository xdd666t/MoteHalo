package arch

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"motehalo/backend/internal/core/i18n"
)

var i18nIgnoreReasonRe = regexp.MustCompile(`@i18n-ignore:\s*\S`)

func containsHanOrCJKPunct(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
		switch r {
		case '，', '。', '！', '？', '；', '：', '（', '）', '【', '】', '、':
			return true
		}
	}
	return false
}

func isI18nExemptPath(slashRel string) bool {
	if strings.Contains(slashRel, "/locales/") ||
		strings.Contains(slashRel, "/src/generated/") ||
		strings.Contains(slashRel, "/__tests__/") ||
		strings.HasSuffix(slashRel, "_test.go") ||
		strings.HasSuffix(slashRel, ".test.ts") ||
		strings.HasSuffix(slashRel, ".test.tsx") ||
		strings.HasSuffix(slashRel, ".spec.ts") ||
		strings.HasSuffix(slashRel, ".spec.tsx") ||
		strings.HasSuffix(slashRel, ".d.ts") {
		return true
	}
	return false
}

func lineHasI18nIgnore(lines []string, line1Based int) bool {
	if line1Based < 1 || line1Based > len(lines) {
		return false
	}
	if i18nIgnoreReasonRe.MatchString(lines[line1Based-1]) {
		return true
	}
	if line1Based >= 2 && i18nIgnoreReasonRe.MatchString(lines[line1Based-2]) {
		return true
	}
	return false
}

// checkI18nHardcodedChinese 无条件扫描全仓 Go（backend/internal + backend/cmd）硬编码中文/全角标点，并校验双端词典配对与 Go JSON 词典一致性。
// Web TS/TSX 源码由 check-ts-quality.mjs 的真实 TypeScript Compiler AST 扫描并经 quality/hard_gates.go 阻断。
func checkI18nHardcodedChinese(repoRoot string) []string {
	backendRoot := filepath.Join(repoRoot, "backend")
	var errs []string
	errs = append(errs, scanGoHardcodedChinese(backendRoot, filepath.Join(backendRoot, "internal"))...)
	errs = append(errs, scanGoHardcodedChinese(backendRoot, filepath.Join(backendRoot, "cmd"))...)
	errs = append(errs, checkGoLocaleJSONParity(backendRoot)...)
	errs = append(errs, checkWebLocalePairPresence(filepath.Join(repoRoot, "web", "packages"))...)
	sort.Strings(errs)
	return errs
}

func checkGoLocaleJSONParity(backendRoot string) []string {
	var errs []string
	for _, sub := range []string{"internal", "cmd"} {
		scanRoot := filepath.Join(backendRoot, sub)
		_ = filepath.WalkDir(scanRoot, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || d.Name() != "zh-CN.json" {
				return nil
			}
			slash := filepath.ToSlash(p)
			if !strings.Contains(slash, "/locales/") {
				return nil
			}
			enPath := filepath.Join(filepath.Dir(p), "en-US.json")
			relZh, _ := filepath.Rel(backendRoot, p)
			if _, statErr := os.Stat(enPath); statErr != nil {
				errs = append(errs, i18n.T("cliArch.i18n.missingLocalePair", "backend/"+filepath.ToSlash(relZh), "en-US.json"))
				return nil
			}
			zhData, readZhErr := os.ReadFile(p)
			enData, readEnErr := os.ReadFile(enPath)
			if readZhErr != nil || readEnErr != nil {
				errs = append(errs, i18n.T("cliArch.i18n.localeParseFailed", "backend/"+filepath.ToSlash(relZh), firstNonNilErr(readZhErr, readEnErr)))
				return nil
			}
			ns := filepath.ToSlash(filepath.Dir(relZh))
			issues, auditErr := i18n.AuditNamespaceJSON(ns, zhData, enData)
			if auditErr != nil {
				errs = append(errs, i18n.T("cliArch.i18n.localeParseFailed", "backend/"+filepath.ToSlash(relZh), auditErr))
				return nil
			}
			for _, iss := range issues {
				errs = append(errs, i18n.T("cliArch.i18n.localeParity", "backend/"+ns, iss.String()))
			}
			return nil
		})
	}
	return errs
}

func checkWebLocalePairPresence(packagesRoot string) []string {
	var errs []string
	_ = filepath.WalkDir(packagesRoot, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			switch d.Name() {
			case ".tsbuild", "dist", "node_modules", "__tests__", "generated":
				return filepath.SkipDir
			}
			return nil
		}
		name := d.Name()
		if !strings.HasSuffix(name, "zh-CN.ts") {
			return nil
		}
		slash := filepath.ToSlash(p)
		if !strings.Contains(slash, "/locales/") {
			return nil
		}
		enName := strings.TrimSuffix(name, "zh-CN.ts") + "en-US.ts"
		enPath := filepath.Join(filepath.Dir(p), enName)
		if _, statErr := os.Stat(enPath); statErr != nil {
			rel, _ := filepath.Rel(packagesRoot, p)
			errs = append(errs, i18n.T("cliArch.i18n.missingLocalePair", "web/packages/"+filepath.ToSlash(rel), enName))
		}
		return nil
	})
	return errs
}

func firstNonNilErr(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

func scanGoHardcodedChinese(backendRoot, scanRoot string) []string {
	var errs []string
	fset := token.NewFileSet()
	_ = filepath.WalkDir(scanRoot, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") {
			return nil
		}
		rel, _ := filepath.Rel(backendRoot, p)
		slashRel := filepath.ToSlash(rel)
		if isI18nExemptPath(slashRel) {
			return nil
		}
		raw, readErr := os.ReadFile(p)
		if readErr != nil {
			return nil
		}
		errs = append(errs, inspectGoFileHardcodedChinese(fset, slashRel, raw)...)
		return nil
	})
	return errs
}

func inspectGoFileHardcodedChinese(fset *token.FileSet, slashRel string, raw []byte) []string {
	file, err := parser.ParseFile(fset, slashRel, raw, 0)
	if err != nil {
		return nil
	}
	lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	var errs []string
	ast.Inspect(file, func(n ast.Node) bool {
		lit, ok := n.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		val, unqErr := strconv.Unquote(lit.Value)
		if unqErr != nil || !containsHanOrCJKPunct(val) {
			return true
		}
		ln := fset.Position(lit.Pos()).Line
		if lineHasI18nIgnore(lines, ln) {
			return true
		}
		errs = append(errs, i18n.T("cliArch.i18n.hardcodedGo", slashRel, ln, truncatePreview(val)))
		return true
	})
	return errs
}

func truncatePreview(s string) string {
	r := []rune(strings.ReplaceAll(s, "\n", " "))
	if len(r) <= 32 {
		return string(r)
	}
	return string(r[:32]) + "…"
}
