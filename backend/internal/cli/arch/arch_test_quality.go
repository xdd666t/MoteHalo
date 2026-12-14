package arch

import (
	"mote/backend/internal/cli/cliutil"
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

// checkTestQualityGuardrails 执行反敷衍测试静态门禁：
// 1. Go internal/ai/* 与 internal/feature/* 禁止零测试包、无断言空测试函数；
// 2. Web feature/*-ui 禁止无真实 render() / 无 DOM 断言的元数据空壳测试，禁止低于 2 个用例的敷衍单测。
func checkTestQualityGuardrails(repoRoot string) []string {
	var errs []string
	errs = append(errs, checkGoTestQuality(filepath.Join(repoRoot, "backend", "internal"))...)
	errs = append(errs, checkWebFeatureTestQuality(filepath.Join(repoRoot, "web", "packages"))...)
	sort.Strings(errs)
	return errs
}

func checkGoTestQuality(internalRoot string) []string {
	var errs []string
	for _, parent := range []string{"ai", "feature"} {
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
			errs = append(errs, checkGoPackageTests(pkgDir, relPkg)...)
		}
	}
	return errs
}

func checkGoPackageTests(pkgDir, relPkg string) []string {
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
		return []string{fmt.Sprintf("反敷衍测试门禁 [Go 零覆盖黑洞]: %s 缺少 *_test.go 单元测试文件", relPkg)}
	}

	fset := token.NewFileSet()
	directAssert := make(map[string]bool)
	callGraph := make(map[string][]string)
	var testFuncs []struct {
		name string
		file string
	}

	var errs []string
	for _, tf := range testFiles {
		astFile, parseErr := parser.ParseFile(fset, tf, nil, 0)
		if parseErr != nil {
			errs = append(errs, fmt.Sprintf("解析 Go 测试文件失败 (%s/%s): %v", relPkg, filepath.Base(tf), parseErr))
			continue
		}
		for _, decl := range astFile.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil || fn.Name == nil {
				continue
			}
			fnName := fn.Name.Name
			if fn.Recv == nil && isGoTestFunc(fn) {
				testFuncs = append(testFuncs, struct {
					name string
					file string
				}{name: fnName, file: filepath.Base(tf)})
			}
			hasAssert, callees := inspectGoFuncAssertions(fn.Body)
			if hasAssert {
				directAssert[fnName] = true
			}
			callGraph[fnName] = append(callGraph[fnName], callees...)
		}
	}

	if len(testFuncs) == 0 {
		errs = append(errs, fmt.Sprintf("反敷衍测试门禁 [Go 空测试包]: %s 的 *_test.go 未包含任何 Test* 函数", relPkg))
		return errs
	}

	for _, tf := range testFuncs {
		if !funcReachesAssertion(tf.name, directAssert, callGraph, make(map[string]bool)) {
			errs = append(errs, fmt.Sprintf("反敷衍测试门禁 [Go 无断言空测试]: %s/%s 的 %s 缺少实际失败断言 (Fatal/Error/Fail)", relPkg, tf.file, tf.name))
		}
	}
	return errs
}

func isGoTestFunc(fn *ast.FuncDecl) bool {
	if !strings.HasPrefix(fn.Name.Name, "Test") || fn.Name.Name == "TestMain" {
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

func checkWebFeatureTestQuality(packagesRoot string) []string {
	var errs []string
	// 1. 检查所有 feature/*-ui 功能包
	featRoot := filepath.Join(packagesRoot, "feature")
	if entries, err := os.ReadDir(featRoot); err == nil {
		for _, e := range entries {
			if !e.IsDir() || !strings.HasSuffix(e.Name(), "-ui") {
				continue
			}
			pkgDir := filepath.Join(featRoot, e.Name())
			errs = append(errs, checkSingleWebPkgTests(pkgDir, "feature/"+e.Name(), true)...)
		}
	}
	// 2. 检查所有 ai/* 共享包
	aiRoot := filepath.Join(packagesRoot, "ai")
	if entries, err := os.ReadDir(aiRoot); err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			pkgDir := filepath.Join(aiRoot, e.Name())
			errs = append(errs, checkSingleWebPkgTests(pkgDir, "ai/"+e.Name(), false)...)
		}
	}
	return errs
}

func checkSingleWebPkgTests(pkgDir, relPkg string, isFeatureUI bool) []string {
	srcDir := filepath.Join(pkgDir, "src")
	if !cliutil.DirExists(srcDir) {
		return nil
	}
	hasProdTSX := false
	hasProdTS := false
	var testFiles []string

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
			hasProdTSX = true
			hasProdTS = true
		} else if strings.HasSuffix(slash, ".ts") {
			hasProdTS = true
		}
		return nil
	})

	if !hasProdTS {
		return nil
	}
	if len(testFiles) == 0 {
		return []string{fmt.Sprintf("反敷衍测试门禁 [Web 缺失测试]: %s 缺少 __tests__/*.test.tsx 测试文件", relPkg)}
	}

	totalCases := 0
	totalExpects := 0
	hasRTLRender := false
	hasDOMQuery := false

	for _, tf := range testFiles {
		raw, err := os.ReadFile(tf)
		if err != nil {
			continue
		}
		stripped := stripTSComments(string(raw))
		totalCases += len(tsTestCaseRe.FindAllStringIndex(stripped, -1))
		totalExpects += len(tsExpectRe.FindAllStringIndex(stripped, -1))
		if tsRTLImportRe.MatchString(stripped) && tsRenderCallRe.MatchString(stripped) {
			hasRTLRender = true
		}
		if tsDOMQueryRe.MatchString(stripped) {
			hasDOMQuery = true
		}
	}

	var errs []string
	if totalExpects == 0 || totalCases == 0 {
		errs = append(errs, fmt.Sprintf("反敷衍测试门禁 [Web 无断言测试]: %s 的测试未包含有效 it()/expect() 断言", relPkg))
		return errs
	}
	if isFeatureUI && hasProdTSX {
		if !hasRTLRender {
			errs = append(errs, fmt.Sprintf("反敷衍测试门禁 [Web 空壳元数据测试]: %s 包含 React 组件但测试从未调用 @testing-library/react render()", relPkg))
		}
		if !hasDOMQuery {
			errs = append(errs, fmt.Sprintf("反敷衍测试门禁 [Web 缺少 DOM/交互断言]: %s 的组件测试缺少 screen/getBy/fireEvent 等真实 DOM 校验", relPkg))
		}
		if totalCases < 2 {
			errs = append(errs, fmt.Sprintf("反敷衍测试门禁 [Web 单薄敷衍测试]: %s 仅有 %d 个用例（要求 >= 2 个覆盖核心展示与交互/异常分支）", relPkg, totalCases))
		}
	}
	return errs
}
