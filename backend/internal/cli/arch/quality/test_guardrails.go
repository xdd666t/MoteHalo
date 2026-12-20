package quality

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"motehalo/backend/internal/cli/arch/report"
	"motehalo/backend/internal/cli/cliutil"
	"motehalo/backend/internal/core/i18n"
)

var (
	tsTestCaseRe     = regexp.MustCompile(`\b(?:it|test)\s*\(`)
	tsExpectRe       = regexp.MustCompile(`\bexpect\s*\(`)
	tsRenderCallRe   = regexp.MustCompile(`\brender\s*\(`)
	tsRTLImportRe    = regexp.MustCompile(`@testing-library/react`)
	tsDOMQueryRe     = regexp.MustCompile(`\b(?:screen\.|fireEvent\.|userEvent\.|getBy[A-Z]|queryBy[A-Z]|findBy[A-Z]|getAllBy[A-Z]|queryAllBy[A-Z]|findAllBy[A-Z]|container\.querySelector)`)
	goTestAssertMeth = map[string]bool{
		"Fatal": true, "Fatalf": true, "Error": true, "Errorf": true, "Fail": true, "FailNow": true,
	}
)

// CheckTestQualityGuardrails 执行全仓反敷衍测试静态门禁：
// 1. Go internal/{core,ai,feature,app}/* 与 desktophost{,/taskbar} 禁止零测试包与无断言空测试函数；
// 2. Web packages/{core,app,ai}/*、domain 与 feature/*-ui 禁止无断言测试，且 feature/*-ui 必须含真实 RTL render() + DOM 断言与 >= 2 用例。
func CheckTestQualityGuardrails(repoRoot string) []report.Violation {
	var out []report.Violation
	out = append(out, checkGoTestQuality(filepath.Join(repoRoot, "backend", "internal"))...)
	out = append(out, checkWebTestQuality(filepath.Join(repoRoot, "web", "packages"))...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Location != out[j].Location {
			return out[i].Location < out[j].Location
		}
		return out[i].Message < out[j].Message
	})
	return out
}

func checkGoTestQuality(internalRoot string) []report.Violation {
	var out []report.Violation
	for _, parent := range []string{"core", "ai", "feature", "app"} {
		parentDir := filepath.Join(internalRoot, parent)
		entries, err := os.ReadDir(parentDir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			pkgDir := filepath.Join(parentDir, entry.Name())
			relPkg := filepath.ToSlash(filepath.Join(parent, entry.Name()))
			out = append(out, checkGoPackageTests(pkgDir, relPkg)...)
		}
	}
	for _, direct := range []string{"desktophost", "desktophost/taskbar"} {
		pkgDir := filepath.Join(internalRoot, filepath.FromSlash(direct))
		if cliutil.DirExists(pkgDir) {
			out = append(out, checkGoPackageTests(pkgDir, direct)...)
		}
	}
	return out
}

type goTestFuncRef struct {
	name string
	file string
	line int
}

func checkGoPackageTests(pkgDir, relPkg string) []report.Violation {
	entries, err := os.ReadDir(pkgDir)
	if err != nil {
		return nil
	}
	var prodFiles, testFiles []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") {
			continue
		}
		full := filepath.Join(pkgDir, e.Name())
		if strings.HasSuffix(e.Name(), "_test.go") {
			testFiles = append(testFiles, full)
		} else {
			prodFiles = append(prodFiles, full)
		}
	}
	if len(prodFiles) == 0 {
		return nil
	}
	if len(testFiles) == 0 {
		return []report.Violation{{
			Rule:        "go-test-coverage",
			Location:    "backend/internal/" + relPkg,
			Message:     i18n.T("cliArch.quality.goZeroTest", relPkg),
			Remediation: i18n.T("cliArch.quality.goZeroTestFix"),
		}}
	}
	return inspectGoTestAssertions(relPkg, testFiles)
}

func inspectGoTestAssertions(relPkg string, testFiles []string) []report.Violation {
	fset := token.NewFileSet()
	directAssert := make(map[string]bool)
	callGraph := make(map[string][]string)
	var testFuncs []goTestFuncRef
	var out []report.Violation

	for _, tf := range testFiles {
		astFile, parseErr := parser.ParseFile(fset, tf, nil, 0)
		if parseErr != nil {
			out = append(out, report.Violation{
				Rule:        "go-test-parse",
				Location:    fmt.Sprintf("backend/internal/%s/%s", relPkg, filepath.Base(tf)),
				Message:     i18n.T("cliArch.quality.goTestParseErr", relPkg, filepath.Base(tf), parseErr),
				Remediation: i18n.T("cliArch.quality.goTestParseErrFix"),
			})
			continue
		}
		for _, decl := range astFile.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil || fn.Name == nil {
				continue
			}
			fnName := fn.Name.Name
			if fn.Recv == nil && isGoTestFunc(fn) {
				testFuncs = append(testFuncs, goTestFuncRef{
					name: fnName,
					file: filepath.Base(tf),
					line: fset.Position(fn.Pos()).Line,
				})
			}
			hasAssert, callees := inspectGoFuncAssertions(fn.Body)
			if hasAssert {
				directAssert[fnName] = true
			}
			callGraph[fnName] = append(callGraph[fnName], callees...)
		}
	}

	if len(testFuncs) == 0 {
		return append(out, report.Violation{
			Rule:        "go-test-empty",
			Location:    "backend/internal/" + relPkg,
			Message:     i18n.T("cliArch.quality.goEmptyTestPkg", relPkg),
			Remediation: i18n.T("cliArch.quality.goEmptyTestPkgFix"),
		})
	}
	for _, tf := range testFuncs {
		if !funcReachesAssertion(tf.name, directAssert, callGraph, make(map[string]bool)) {
			out = append(out, report.Violation{
				Rule:        "go-test-hollow",
				Location:    fmt.Sprintf("backend/internal/%s/%s:%d", relPkg, tf.file, tf.line),
				Message:     i18n.T("cliArch.quality.goNoAssertTest", relPkg, tf.file, tf.name),
				Remediation: i18n.T("cliArch.quality.goNoAssertTestFix"),
			})
		}
	}
	return out
}

func isGoTestFunc(fn *ast.FuncDecl) bool {
	if !strings.HasPrefix(fn.Name.Name, "Test") || fn.Name.Name == "TestMain" || strings.Contains(fn.Name.Name, "HelperProcess") {
		return false
	}
	if fn.Type.Params == nil || len(fn.Type.Params.List) != 1 {
		return false
	}
	star, ok := fn.Type.Params.List[0].Type.(*ast.StarExpr)
	if !ok {
		return false
	}
	sel, ok := star.X.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "T"
}

func inspectGoFuncAssertions(body *ast.BlockStmt) (bool, []string) {
	hasAssert := false
	var callees []string
	ast.Inspect(body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		switch fun := call.Fun.(type) {
		case *ast.SelectorExpr:
			if goTestAssertMeth[fun.Sel.Name] {
				hasAssert = true
			} else {
				callees = append(callees, fun.Sel.Name)
			}
		case *ast.Ident:
			callees = append(callees, fun.Name)
		}
		return true
	})
	return hasAssert, callees
}

func funcReachesAssertion(name string, direct map[string]bool, graph map[string][]string, visited map[string]bool) bool {
	if direct[name] {
		return true
	}
	if visited[name] {
		return false
	}
	visited[name] = true
	for _, callee := range graph[name] {
		if funcReachesAssertion(callee, direct, graph, visited) {
			return true
		}
	}
	return false
}

func checkWebTestQuality(packagesRoot string) []report.Violation {
	var out []report.Violation
	for _, group := range []struct {
		dir         string
		onlyUISuf   bool
		isFeatureUI bool
	}{
		{"feature", true, true},
		{"ai", false, false},
		{"core", false, false},
		{"app", false, false},
	} {
		groupDir := filepath.Join(packagesRoot, group.dir)
		entries, err := os.ReadDir(groupDir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			if group.onlyUISuf && !strings.HasSuffix(e.Name(), "-ui") {
				continue
			}
			out = append(out, checkSingleWebPkgTests(filepath.Join(groupDir, e.Name()), group.dir+"/"+e.Name(), group.isFeatureUI)...)
		}
	}
	domainDir := filepath.Join(packagesRoot, "domain")
	if cliutil.DirExists(domainDir) {
		out = append(out, checkSingleWebPkgTests(domainDir, "domain", false)...)
	}
	return out
}

func checkSingleWebPkgTests(pkgDir, relPkg string, isFeatureUI bool) []report.Violation {
	srcDir := filepath.Join(pkgDir, "src")
	if !cliutil.DirExists(srcDir) {
		return nil
	}
	hasProdTS, hasProdTSX, testFiles := collectWebPkgFiles(srcDir)
	if !hasProdTS {
		return nil
	}
	loc := "web/packages/" + relPkg
	if len(testFiles) == 0 {
		return []report.Violation{{
			Rule:        "web-test-missing",
			Location:    loc,
			Message:     i18n.T("cliArch.quality.webZeroTest", relPkg),
			Remediation: i18n.T("cliArch.quality.webZeroTestFix"),
		}}
	}
	return inspectWebTestFiles(loc, relPkg, isFeatureUI && hasProdTSX, testFiles)
}

func collectWebPkgFiles(srcDir string) (hasProdTS, hasProdTSX bool, testFiles []string) {
	_ = filepath.WalkDir(srcDir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if d.Name() == "generated" || d.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		slash := filepath.ToSlash(p)
		if strings.HasSuffix(slash, ".test.ts") || strings.HasSuffix(slash, ".test.tsx") {
			testFiles = append(testFiles, p)
			return nil
		}
		if strings.HasSuffix(slash, ".tsx") {
			hasProdTSX, hasProdTS = true, true
		} else if strings.HasSuffix(slash, ".ts") {
			hasProdTS = true
		}
		return nil
	})
	return hasProdTS, hasProdTSX, testFiles
}

func inspectWebTestFiles(loc, relPkg string, requireRTL bool, testFiles []string) []report.Violation {
	totalCases, totalExpects := 0, 0
	hasRTLRender, hasDOMQuery := false, false
	for _, tf := range testFiles {
		raw, err := os.ReadFile(tf)
		if err != nil {
			continue
		}
		stripped := report.StripTSComments(string(raw))
		totalCases += len(tsTestCaseRe.FindAllStringIndex(stripped, -1))
		totalExpects += len(tsExpectRe.FindAllStringIndex(stripped, -1))
		if tsRTLImportRe.MatchString(stripped) && tsRenderCallRe.MatchString(stripped) {
			hasRTLRender = true
		}
		if tsDOMQueryRe.MatchString(stripped) {
			hasDOMQuery = true
		}
	}
	if totalExpects == 0 || totalCases == 0 {
		return []report.Violation{{
			Rule:        "web-test-hollow",
			Location:    loc,
			Message:     i18n.T("cliArch.quality.webNoAssert", relPkg),
			Remediation: i18n.T("cliArch.quality.webNoAssertFix"),
		}}
	}
	if !requireRTL {
		return nil
	}
	var out []report.Violation
	if !hasRTLRender {
		out = append(out, report.Violation{
			Rule:        "web-test-rtl",
			Location:    loc,
			Message:     i18n.T("cliArch.quality.webNoRender", relPkg),
			Remediation: i18n.T("cliArch.quality.webNoRenderFix"),
		})
	}
	if !hasDOMQuery {
		out = append(out, report.Violation{
			Rule:        "web-test-dom",
			Location:    loc,
			Message:     i18n.T("cliArch.quality.webNoDomAssert", relPkg),
			Remediation: i18n.T("cliArch.quality.webNoDomAssertFix"),
		})
	}
	if totalCases < 2 {
		out = append(out, report.Violation{
			Rule:        "web-test-thin",
			Location:    loc,
			Message:     i18n.T("cliArch.quality.webThinTest", relPkg, totalCases),
			Remediation: i18n.T("cliArch.quality.webThinTestFix"),
		})
	}
	return out
}
