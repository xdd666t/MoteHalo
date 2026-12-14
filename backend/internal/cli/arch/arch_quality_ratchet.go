package arch

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const (
	defaultMaxGoFuncLines       = 100
	defaultMaxWebComponentLines = 400
	qualityBaselineFileName     = ".arch-quality-baseline.json"
)

type qualityBaselineConfig struct {
	MaxGoFuncLines             int                  `json:"maxGoFuncLines"`
	MaxWebComponentLines       int                  `json:"maxWebComponentLines"`
	MaxWebFuncLines            int                  `json:"maxWebFuncLines,omitempty"`
	MaxPkgFiles                int                  `json:"maxPkgFiles,omitempty"`
	MaxPkgLines                int                  `json:"maxPkgLines,omitempty"`
	GoFuncLineAllowances       map[string]int       `json:"goFuncLineAllowances"`
	WebComponentLineAllowances map[string]int       `json:"webComponentLineAllowances"`
	WebFuncLineAllowances      map[string]int       `json:"webFuncLineAllowances,omitempty"`
	WebAsUnknownAllowances     map[string]int       `json:"webAsUnknownAllowances"`
	PkgBudgetAllowances        map[string]pkgBudget `json:"pkgBudgetAllowances,omitempty"`
}

var (
	tsAsUnknownAsRe    = regexp.MustCompile(`\bas\s+unknown\s+as\b`)
	tsxComponentDeclRe = regexp.MustCompile(`^(?:export\s+(?:default\s+)?)?(?:async\s+)?(?:function\s+([A-Z][A-Za-z0-9_]*)\s*(?:<[^>]*>)?\s*\(|const\s+([A-Z][A-Za-z0-9_]*)\s*(?::[^=]+)?=\s*(?:React\.(?:memo|forwardRef)\s*\()?(?:async\s*)?\()`)
)

func loadQualityBaseline(repoRoot string) (qualityBaselineConfig, bool) {
	cfg := qualityBaselineConfig{
		MaxGoFuncLines:             defaultMaxGoFuncLines,
		MaxWebComponentLines:       defaultMaxWebComponentLines,
		GoFuncLineAllowances:       map[string]int{},
		WebComponentLineAllowances: map[string]int{},
		WebAsUnknownAllowances:     map[string]int{},
	}
	raw, err := os.ReadFile(filepath.Join(repoRoot, qualityBaselineFileName))
	if err != nil {
		return cfg, false
	}
	if err = json.Unmarshal(raw, &cfg); err != nil {
		return cfg, false
	}
	if cfg.MaxGoFuncLines <= 0 {
		cfg.MaxGoFuncLines = defaultMaxGoFuncLines
	}
	if cfg.MaxWebComponentLines <= 0 {
		cfg.MaxWebComponentLines = defaultMaxWebComponentLines
	}
	if cfg.GoFuncLineAllowances == nil {
		cfg.GoFuncLineAllowances = map[string]int{}
	}
	if cfg.WebComponentLineAllowances == nil {
		cfg.WebComponentLineAllowances = map[string]int{}
	}
	if cfg.WebFuncLineAllowances == nil {
		cfg.WebFuncLineAllowances = map[string]int{}
	}
	if cfg.WebAsUnknownAllowances == nil {
		cfg.WebAsUnknownAllowances = map[string]int{}
	}
	if cfg.PkgBudgetAllowances == nil {
		cfg.PkgBudgetAllowances = map[string]pkgBudget{}
	}
	return cfg, true
}

func formatGoFuncKey(slashRel string, decl *ast.FuncDecl) string {
	name := decl.Name.Name
	if decl.Recv != nil && len(decl.Recv.List) > 0 {
		recvType := formatGoExprType(decl.Recv.List[0].Type)
		if recvType != "" {
			return fmt.Sprintf("%s::(%s).%s", slashRel, recvType, name)
		}
	}
	return fmt.Sprintf("%s::%s", slashRel, name)
}

func formatGoExprType(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.StarExpr:
		return "*" + formatGoExprType(t.X)
	case *ast.IndexExpr:
		return formatGoExprType(t.X)
	case *ast.IndexListExpr:
		return formatGoExprType(t.X)
	default:
		return ""
	}
}

func scanGoLongFunctions(backendRoot string, maxLines int) map[string]int {
	found := make(map[string]int)
	fset := token.NewFileSet()
	_ = filepath.WalkDir(backendRoot, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == "vendor" || name == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		raw, readErr := os.ReadFile(p)
		if readErr != nil {
			return nil
		}
		file, parseErr := parser.ParseFile(fset, p, raw, 0)
		if parseErr != nil {
			return nil
		}
		rel, _ := filepath.Rel(backendRoot, p)
		slashRel := filepath.ToSlash(rel)
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			startLine := fset.Position(fn.Pos()).Line
			endLine := fset.Position(fn.End()).Line
			lines := endLine - startLine + 1
			if lines > maxLines {
				found[formatGoFuncKey(slashRel, fn)] = lines
			}
		}
		return nil
	})
	return found
}

func scanTSXLongComponents(src string, maxLines int) map[string]int {
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	found := make(map[string]int)
	for i := 0; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" || strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "/*") {
			continue
		}
		m := tsxComponentDeclRe.FindStringSubmatch(lines[i])
		if m == nil {
			continue
		}
		name := m[1]
		if name == "" {
			name = m[2]
		}
		endIdx := findBalancedBlockEnd(lines, i)
		if endIdx <= i {
			continue
		}
		span := endIdx - i + 1
		if span > maxLines {
			if prev := found[name]; span > prev {
				found[name] = span
			}
		}
		i = endIdx
	}
	return found
}

func findBalancedBlockEnd(lines []string, startIdx int) int {
	braceDepth := 0
	parenDepth := 0
	seenParen := false
	paramsClosed := false
	bodyOpened := false
	inBlockComment := false
	for i := startIdx; i < len(lines); i++ {
		line := lines[i]
		inSingle := false
		inDouble := false
		inBacktick := false
		escaped := false
		for j := 0; j < len(line); j++ {
			ch := line[j]
			if inBlockComment {
				if ch == '*' && j+1 < len(line) && line[j+1] == '/' {
					inBlockComment = false
					j++
				}
				continue
			}
			if inSingle || inDouble || inBacktick {
				if escaped {
					escaped = false
					continue
				}
				if ch == '\\' {
					escaped = true
					continue
				}
				if (inSingle && ch == '\'') || (inDouble && ch == '"') || (inBacktick && ch == '`') {
					inSingle, inDouble, inBacktick = false, false, false
				}
				continue
			}
			if ch == '/' && j+1 < len(line) {
				if line[j+1] == '/' {
					break
				}
				if line[j+1] == '*' {
					inBlockComment = true
					j++
					continue
				}
			}
			switch ch {
			case '\'':
				inSingle = true
			case '"':
				inDouble = true
			case '`':
				inBacktick = true
			case '(':
				if !bodyOpened {
					parenDepth++
					seenParen = true
				}
			case ')':
				if !bodyOpened && parenDepth > 0 {
					parenDepth--
					if seenParen && parenDepth == 0 {
						paramsClosed = true
					}
				}
			case '{':
				if bodyOpened {
					braceDepth++
				} else if paramsClosed && parenDepth == 0 {
					bodyOpened = true
					braceDepth = 1
				}
			case '}':
				if bodyOpened {
					braceDepth--
					if braceDepth == 0 {
						return i
					}
				}
			}
		}
	}
	return startIdx
}

func scanWebQualityMetrics(webPackagesRoot string, maxComponentLines int) (longComponents map[string]int, asUnknownCounts map[string]int) {
	longComponents = make(map[string]int)
	asUnknownCounts = make(map[string]int)
	_ = filepath.WalkDir(webPackagesRoot, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if name == "node_modules" || name == "dist" || name == ".tsbuild" || name == "coverage" || name == "__tests__" || name == "generated" {
				return filepath.SkipDir
			}
			return nil
		}
		if !(strings.HasSuffix(p, ".ts") || strings.HasSuffix(p, ".tsx")) || strings.HasSuffix(p, ".d.ts") {
			return nil
		}
		if strings.HasSuffix(p, ".test.ts") || strings.HasSuffix(p, ".test.tsx") || strings.HasSuffix(p, ".spec.ts") || strings.HasSuffix(p, ".spec.tsx") {
			return nil
		}
		raw, readErr := os.ReadFile(p)
		if readErr != nil {
			return nil
		}
		rel, _ := filepath.Rel(webPackagesRoot, p)
		slashRel := "web/packages/" + filepath.ToSlash(rel)
		stripped := stripTSComments(string(raw))
		if cnt := len(tsAsUnknownAsRe.FindAllStringIndex(stripped, -1)); cnt > 0 {
			asUnknownCounts[slashRel] = cnt
		}
		if strings.HasSuffix(p, ".tsx") {
			for compName, span := range scanTSXLongComponents(string(raw), maxComponentLines) {
				longComponents[slashRel+"::"+compName] = span
			}
		}
		return nil
	})
	return longComponents, asUnknownCounts
}

func scanWebQualityAll(repoRoot string, maxComponentLines, maxFuncLines int) (longComponents, longFuncs, asUnknownCounts map[string]int) {
	if report, ok := scanWebQualityViaTSAST(repoRoot, maxComponentLines, maxFuncLines); ok {
		return report.Components, report.Functions, report.AsUnknown
	}
	comps, casts := scanWebQualityMetrics(filepath.Join(repoRoot, "web", "packages"), maxComponentLines)
	return comps, map[string]int{}, casts
}

// SnapshotQualityBaseline 生成当前仓库的精确五维质量棘轮基线（供初始化或收紧基线使用）。
func SnapshotQualityBaseline(repoRoot string) qualityBaselineConfig {
	goLong := scanGoLongFunctions(filepath.Join(repoRoot, "backend"), defaultMaxGoFuncLines)
	webComps, webFuncs, webCasts := scanWebQualityAll(repoRoot, defaultMaxWebComponentLines, defaultMaxWebFuncLines)
	pkgBudgets := scanPackageBudgets(repoRoot, defaultMaxPkgFiles, defaultMaxPkgLines)
	return qualityBaselineConfig{
		MaxGoFuncLines:             defaultMaxGoFuncLines,
		MaxWebComponentLines:       defaultMaxWebComponentLines,
		MaxWebFuncLines:            defaultMaxWebFuncLines,
		MaxPkgFiles:                defaultMaxPkgFiles,
		MaxPkgLines:                defaultMaxPkgLines,
		GoFuncLineAllowances:       goLong,
		WebComponentLineAllowances: webComps,
		WebFuncLineAllowances:      webFuncs,
		WebAsUnknownAllowances:     webCasts,
		PkgBudgetAllowances:        pkgBudgets,
	}
}

// checkQualityRatchets 执行 Go 超长函数、Web 巨型组件、Web 超长函数/Hook、`as unknown as` 与包/目录体量五项只减不增真棘轮校验。
func checkQualityRatchets(repoRoot string) []string {
	cfg, ok := loadQualityBaseline(repoRoot)
	if !ok {
		return nil
	}
	var errs []string

	goLong := scanGoLongFunctions(filepath.Join(repoRoot, "backend"), cfg.MaxGoFuncLines)
	for key, lines := range goLong {
		limit := cfg.MaxGoFuncLines
		if allow, exists := cfg.GoFuncLineAllowances[key]; exists && allow > limit {
			limit = allow
		}
		if lines > limit {
			errs = append(errs, fmt.Sprintf("Go 函数长度棘轮阻断 (%d > %d): %s", lines, limit, key))
		}
	}

	effectiveWebFuncMax := cfg.MaxWebFuncLines
	if effectiveWebFuncMax <= 0 {
		effectiveWebFuncMax = defaultMaxWebFuncLines
	}
	webComps, webFuncs, webCasts := scanWebQualityAll(repoRoot, cfg.MaxWebComponentLines, effectiveWebFuncMax)
	for key, lines := range webComps {
		limit := cfg.MaxWebComponentLines
		if allow, exists := cfg.WebComponentLineAllowances[key]; exists && allow > limit {
			limit = allow
		}
		if lines > limit {
			errs = append(errs, fmt.Sprintf("Web 组件长度棘轮阻断 (%d > %d): %s", lines, limit, key))
		}
	}

	if cfg.MaxWebFuncLines > 0 {
		for key, lines := range webFuncs {
			limit := cfg.MaxWebFuncLines
			if allow, exists := cfg.WebFuncLineAllowances[key]; exists && allow > limit {
				limit = allow
			}
			if lines > limit {
				errs = append(errs, fmt.Sprintf("Web 函数/Hook 长度棘轮阻断 (%d > %d): %s", lines, limit, key))
			}
		}
	}

	for key, cnt := range webCasts {
		limit := cfg.WebAsUnknownAllowances[key]
		if cnt > limit {
			errs = append(errs, fmt.Sprintf("Web `as unknown as` 棘轮阻断 (%d > %d): %s", cnt, limit, key))
		}
	}

	if cfg.MaxPkgFiles > 0 || cfg.MaxPkgLines > 0 {
		maxFiles := cfg.MaxPkgFiles
		if maxFiles <= 0 {
			maxFiles = defaultMaxPkgFiles
		}
		maxLines := cfg.MaxPkgLines
		if maxLines <= 0 {
			maxLines = defaultMaxPkgLines
		}
		pkgBudgets := scanPackageBudgets(repoRoot, maxFiles, maxLines)
		for dir, cur := range pkgBudgets {
			allow, existed := cfg.PkgBudgetAllowances[dir]
			if !existed {
				errs = append(errs, fmt.Sprintf("包/目录体量棘轮阻断 (%d文件/%d行 > %d文件/%d行): %s", cur.Files, cur.Lines, maxFiles, maxLines, dir))
				continue
			}
			fileLimit := maxFiles
			if allow.Files > fileLimit {
				fileLimit = allow.Files
			}
			lineLimit := maxLines
			if allow.Lines > lineLimit {
				lineLimit = allow.Lines
			}
			if cur.Files > fileLimit || cur.Lines > lineLimit {
				errs = append(errs, fmt.Sprintf("包/目录体量棘轮阻断 (%d文件/%d行 > 存量上限 %d文件/%d行): %s", cur.Files, cur.Lines, fileLimit, lineLimit, dir))
			}
		}
	}

	sort.Strings(errs)
	return errs
}

func tightenMap(existing, current map[string]int) map[string]int {
	out := make(map[string]int, len(current))
	for k, curVal := range current {
		if curVal <= 0 {
			continue
		}
		prevVal, ok := existing[k]
		if !ok {
			continue
		}
		if prevVal < curVal {
			out[k] = prevVal
		} else {
			out[k] = curVal
		}
	}
	return out
}

// RunTightenQualityRatchet 初始化或单向收紧 .arch-quality-baseline.json（只允许减少豁免，绝不放宽）。
func RunTightenQualityRatchet(repoRoot string) int {
	current := SnapshotQualityBaseline(repoRoot)
	next := current
	if existing, ok := loadQualityBaseline(repoRoot); ok {
		maxWebFuncs := existing.MaxWebFuncLines
		webFuncAllowances := tightenMap(existing.WebFuncLineAllowances, current.WebFuncLineAllowances)
		if maxWebFuncs <= 0 {
			maxWebFuncs = current.MaxWebFuncLines
			webFuncAllowances = current.WebFuncLineAllowances
		}
		maxPkgFiles := existing.MaxPkgFiles
		maxPkgLines := existing.MaxPkgLines
		pkgAllowances := tightenPkgBudgetMap(existing.PkgBudgetAllowances, current.PkgBudgetAllowances)
		if maxPkgFiles <= 0 && maxPkgLines <= 0 {
			maxPkgFiles = current.MaxPkgFiles
			maxPkgLines = current.MaxPkgLines
			pkgAllowances = current.PkgBudgetAllowances
		}
		next = qualityBaselineConfig{
			MaxGoFuncLines:             existing.MaxGoFuncLines,
			MaxWebComponentLines:       existing.MaxWebComponentLines,
			MaxWebFuncLines:            maxWebFuncs,
			MaxPkgFiles:                maxPkgFiles,
			MaxPkgLines:                maxPkgLines,
			GoFuncLineAllowances:       tightenMap(existing.GoFuncLineAllowances, current.GoFuncLineAllowances),
			WebComponentLineAllowances: tightenMap(existing.WebComponentLineAllowances, current.WebComponentLineAllowances),
			WebFuncLineAllowances:      webFuncAllowances,
			WebAsUnknownAllowances:     tightenMap(existing.WebAsUnknownAllowances, current.WebAsUnknownAllowances),
			PkgBudgetAllowances:        pkgAllowances,
		}
	}
	raw, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "[arch tighten-ratchet] 序列化基线失败: %v\n", err)
		return 1
	}
	raw = append(raw, '\n')
	outPath := filepath.Join(repoRoot, qualityBaselineFileName)
	if err := os.WriteFile(outPath, raw, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "[arch tighten-ratchet] 写入基线失败: %v\n", err)
		return 1
	}
	fmt.Printf(
		"[arch tighten-ratchet] 已更新 %s: Go超长函数=%d, Web巨型组件=%d, Web超长函数=%d, Web as-unknown-as文件=%d, 超限目录/包=%d\n",
		qualityBaselineFileName,
		len(next.GoFuncLineAllowances),
		len(next.WebComponentLineAllowances),
		len(next.WebFuncLineAllowances),
		len(next.WebAsUnknownAllowances),
		len(next.PkgBudgetAllowances),
	)
	return 0
}

