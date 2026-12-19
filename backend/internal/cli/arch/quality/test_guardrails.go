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
			Message:     fmt.Sprintf("反敷衍测试门禁 [Go 零覆盖黑洞]: %s 缺少 *_test.go 单元测试文件", relPkg),
			Remediation: "为该包补充带真实断言（Error/Errorf/Fatal/Fatalf）的单元测试文件 *_test.go。",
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
				Message:     fmt.Sprintf("解析 Go 测试文件失败 (%s/%s): %v", relPkg, filepath.Base(tf), parseErr),
				Remediation: "修复测试文件语法错误。",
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
			Message:     fmt.Sprintf("反敷衍测试门禁 [Go 空测试包]: %s 的 *_test.go 未包含任何 Test* 函数", relPkg),
			Remediation: "至少编写 1 个覆盖核心行为与边界条件的 Test*(t *testing.T) 测试函数。",
		})
	}
	for _, tf := range testFuncs {
		if !funcReachesAssertion(tf.name, directAssert, callGraph, make(map[string]bool)) {
			out = append(out, report.Violation{
				Rule:        "go-test-hollow",
				Location:    fmt.Sprintf("backend/internal/%s/%s:%d", relPkg, tf.file, tf.line),
				Message:     fmt.Sprintf("反敷衍测试门禁 [Go 无断言空测试]: %s/%s 的 %s 缺少实际失败断言 (Fatal/Error/Fail)", relPkg, tf.file, tf.name),
				Remediation: "在测试或其辅助函数内加入对输出/状态的显式失败断言（t.Fatalf / t.Errorf），禁止只跑不验。",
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
			Message:     fmt.Sprintf("反敷衍测试门禁 [Web 缺失测试]: %s 缺少 __tests__/*.test.tsx 测试文件", relPkg),
			Remediation: "在 src/__tests__/ 下补充真实 Vitest 单测（UI 功能包需包含 @testing-library/react render() 与 DOM 断言）。",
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
			Message:     fmt.Sprintf("反敷衍测试门禁 [Web 无断言测试]: %s 的测试未包含有效 it()/expect() 断言", relPkg),
			Remediation: "为每个测试用例补充明确的 expect(...) 行为断言，禁止空壳用例。",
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
			Message:     fmt.Sprintf("反敷衍测试门禁 [Web 空壳元数据测试]: %s 包含 React 组件但测试从未调用 @testing-library/react render()", relPkg),
			Remediation: "使用 @testing-library/react 的 render() 真实渲染核心组件，禁止仅测静态元数据敷衍过检。",
		})
	}
	if !hasDOMQuery {
		out = append(out, report.Violation{
			Rule:        "web-test-dom",
			Location:    loc,
			Message:     fmt.Sprintf("反敷衍测试门禁 [Web 缺少 DOM/交互断言]: %s 的组件测试缺少 screen/getBy/fireEvent 等真实 DOM 校验", relPkg),
			Remediation: "使用 screen.getBy*/queryBy* 与 fireEvent/userEvent 校验关键 DOM 渲染与交互状态变化。",
		})
	}
	if totalCases < 2 {
		out = append(out, report.Violation{
			Rule:        "web-test-thin",
			Location:    loc,
			Message:     fmt.Sprintf("反敷衍测试门禁 [Web 单薄敷衍测试]: %s 仅有 %d 个用例（要求 >= 2 个覆盖核心展示与交互/异常分支）", relPkg, totalCases),
			Remediation: "至少补充 2 个独立 it() 用例覆盖正常展示与交互/空态或异常分支。",
		})
	}
	return out
}
