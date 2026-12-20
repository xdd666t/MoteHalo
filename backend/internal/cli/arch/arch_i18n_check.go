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

	"motehalo/backend/internal/cli/arch/report"
	"motehalo/backend/internal/core/i18n"
)

var (
	tsStringOrJSXHanRe = regexp.MustCompile(`(?:"([^"\\\n]*)"|'([^'\\\n]*)'|` + "`([^`\\\\]*)`" + `|>([^<>{}]*))`)
)

func containsHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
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
	if strings.Contains(lines[line1Based-1], "@i18n-ignore") {
		return true
	}
	if line1Based >= 2 && strings.Contains(lines[line1Based-2], "@i18n-ignore") {
		return true
	}
	return false
}

// checkI18nHardcodedChinese 无条件扫描全仓 Go（backend/internal + backend/cmd）与 Web（web/packages）生产代码中的未抽离中文硬编码字面量。
func checkI18nHardcodedChinese(repoRoot string) []string {
	backendRoot := filepath.Join(repoRoot, "backend")
	var errs []string
	errs = append(errs, scanGoHardcodedChinese(backendRoot, filepath.Join(backendRoot, "internal"))...)
	errs = append(errs, scanGoHardcodedChinese(backendRoot, filepath.Join(backendRoot, "cmd"))...)
	errs = append(errs, scanWebHardcodedChinese(filepath.Join(repoRoot, "web", "packages"))...)
	sort.Strings(errs)
	return errs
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
		if unqErr != nil || !containsHan(val) {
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

func scanWebHardcodedChinese(packagesRoot string) []string {
	var errs []string
	_ = filepath.WalkDir(packagesRoot, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			switch d.Name() {
			case ".tsbuild", "dist", "node_modules", "__tests__", "generated", "locales":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".ts") && !strings.HasSuffix(p, ".tsx") {
			return nil
		}
		rel, _ := filepath.Rel(packagesRoot, p)
		slashRel := filepath.ToSlash(rel)
		if isI18nExemptPath(slashRel) {
			return nil
		}
		raw, readErr := os.ReadFile(p)
		if readErr != nil {
			return nil
		}
		errs = append(errs, inspectWebFileHardcodedChinese(slashRel, string(raw))...)
		return nil
	})
	return errs
}

func inspectWebFileHardcodedChinese(slashRel, src string) []string {
	stripped := report.StripTSComments(src)
	rawLines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	strippedLines := strings.Split(strings.ReplaceAll(stripped, "\r\n", "\n"), "\n")
	var errs []string
	for idx, line := range strippedLines {
		if lineHasI18nIgnore(rawLines, idx+1) {
			continue
		}
		for _, m := range tsStringOrJSXHanRe.FindAllStringSubmatch(line, -1) {
			lit := m[1]
			if lit == "" {
				lit = m[2]
			}
			if lit == "" {
				lit = m[3]
			}
			if lit == "" {
				lit = m[4]
			}
			if containsHan(lit) {
				errs = append(errs, i18n.T("cliArch.i18n.hardcodedWeb", slashRel, idx+1, truncatePreview(strings.TrimSpace(lit))))
				break
			}
		}
	}
	return errs
}

func truncatePreview(s string) string {
	r := []rune(strings.ReplaceAll(s, "\n", " "))
	if len(r) <= 32 {
		return string(r)
	}
	return string(r[:32]) + "…"
}
