package quality

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// NestingEntry 描述单个高嵌套函数的位置、行数与最大控制流深度（供门禁与 audit 复用）。
type NestingEntry struct {
	Key   string `json:"key"`
	File  string `json:"file"`
	Name  string `json:"name"`
	Line  int    `json:"line"`
	Lines int    `json:"lines"`
	Depth int    `json:"depth"`
}

// GoScanResult 汇总后端 Go 源码的 AST 函数长度与控制流嵌套深度扫描结果。
type GoScanResult struct {
	LongFuncs    map[string]int
	DeepNesting  map[string]int
	Locations    map[string]int
	NestingWatch []NestingEntry
}

func formatGoFuncKey(slashRel string, decl *ast.FuncDecl) string {
	name := decl.Name.Name
	if decl.Recv != nil && len(decl.Recv.List) > 0 {
		if recvType := formatGoExprType(decl.Recv.List[0].Type); recvType != "" {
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

// MeasureGoMaxNesting 基于真实 go/ast 计算单个函数体的最大控制流嵌套深度：
// if / for / range / switch / type switch / select 各计 +1 层，else if 链与同级 if 共用层级。
func MeasureGoMaxNesting(body *ast.BlockStmt) int {
	if body == nil {
		return 0
	}
	maxDepth := 0
	walkGoStmtList(body.List, 0, &maxDepth)
	return maxDepth
}

func walkGoStmtList(stmts []ast.Stmt, depth int, maxDepth *int) {
	for _, s := range stmts {
		walkGoStmt(s, depth, maxDepth)
	}
}

func walkGoStmt(stmt ast.Stmt, depth int, maxDepth *int) {
	if stmt == nil {
		return
	}
	switch s := stmt.(type) {
	case *ast.BlockStmt:
		walkGoStmtList(s.List, depth, maxDepth)
	case *ast.IfStmt:
		next := depth + 1
		if next > *maxDepth {
			*maxDepth = next
		}
		walkGoExprClosures(s.Cond, depth, maxDepth)
		walkGoStmt(s.Body, next, maxDepth)
		if s.Else != nil {
			if _, isElseIf := s.Else.(*ast.IfStmt); isElseIf {
				walkGoStmt(s.Else, depth, maxDepth)
			} else {
				walkGoStmt(s.Else, next, maxDepth)
			}
		}
	case *ast.ForStmt:
		enterGoControlBlock(s.Body, depth, maxDepth)
	case *ast.RangeStmt:
		enterGoControlBlock(s.Body, depth, maxDepth)
	case *ast.SwitchStmt:
		enterGoControlBlock(s.Body, depth, maxDepth)
	case *ast.TypeSwitchStmt:
		enterGoControlBlock(s.Body, depth, maxDepth)
	case *ast.SelectStmt:
		enterGoControlBlock(s.Body, depth, maxDepth)
	case *ast.CaseClause:
		walkGoStmtList(s.Body, depth, maxDepth)
	case *ast.CommClause:
		walkGoStmtList(s.Body, depth, maxDepth)
	case *ast.LabeledStmt:
		walkGoStmt(s.Stmt, depth, maxDepth)
	case *ast.GoStmt:
		walkGoExprClosures(s.Call, depth, maxDepth)
	case *ast.DeferStmt:
		walkGoExprClosures(s.Call, depth, maxDepth)
	default:
		walkGoNodeClosures(stmt, depth, maxDepth)
	}
}

func enterGoControlBlock(body *ast.BlockStmt, depth int, maxDepth *int) {
	next := depth + 1
	if next > *maxDepth {
		*maxDepth = next
	}
	if body != nil {
		walkGoStmtList(body.List, next, maxDepth)
	}
}

func walkGoExprClosures(expr ast.Expr, depth int, maxDepth *int) {
	if expr == nil {
		return
	}
	walkGoNodeClosures(expr, depth, maxDepth)
}

func walkGoNodeClosures(node ast.Node, depth int, maxDepth *int) {
	ast.Inspect(node, func(n ast.Node) bool {
		lit, ok := n.(*ast.FuncLit)
		if !ok || lit.Body == nil {
			return true
		}
		walkGoStmtList(lit.Body.List, depth, maxDepth)
		return false
	})
}

// ScanGoQuality 扫描 backendRoot 下全部非测试 Go 源码，返回超长函数、深嵌套函数及精确行号。
func ScanGoQuality(backendRoot string, maxFuncLines, maxNesting int) GoScanResult {
	res := GoScanResult{
		LongFuncs:   make(map[string]int),
		DeepNesting: make(map[string]int),
		Locations:   make(map[string]int),
	}
	if _, err := os.Stat(backendRoot); err != nil {
		return res
	}
	fset := token.NewFileSet()
	_ = filepath.WalkDir(backendRoot, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if name := d.Name(); name == ".git" || name == "vendor" || name == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		scanSingleGoFile(fset, backendRoot, p, maxFuncLines, maxNesting, &res)
		return nil
	})
	sort.Slice(res.NestingWatch, func(i, j int) bool {
		if res.NestingWatch[i].Depth != res.NestingWatch[j].Depth {
			return res.NestingWatch[i].Depth > res.NestingWatch[j].Depth
		}
		if res.NestingWatch[i].Lines != res.NestingWatch[j].Lines {
			return res.NestingWatch[i].Lines > res.NestingWatch[j].Lines
		}
		return res.NestingWatch[i].Key < res.NestingWatch[j].Key
	})
	return res
}

func scanSingleGoFile(fset *token.FileSet, backendRoot, absPath string, maxFuncLines, maxNesting int, res *GoScanResult) {
	raw, err := os.ReadFile(absPath)
	if err != nil {
		return
	}
	file, err := parser.ParseFile(fset, absPath, raw, 0)
	if err != nil {
		return
	}
	rel, _ := filepath.Rel(backendRoot, absPath)
	slashRel := filepath.ToSlash(rel)
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		startLine := fset.Position(fn.Pos()).Line
		endLine := fset.Position(fn.End()).Line
		lines := endLine - startLine + 1
		key := formatGoFuncKey(slashRel, fn)
		if lines > maxFuncLines {
			res.LongFuncs[key] = lines
			res.Locations[key] = startLine
		}
		depth := MeasureGoMaxNesting(fn.Body)
		if depth > maxNesting {
			res.DeepNesting[key] = depth
			res.Locations[key] = startLine
		}
		if depth >= 4 {
			res.NestingWatch = append(res.NestingWatch, NestingEntry{
				Key:   "backend/" + key,
				File:  "backend/" + slashRel,
				Name:  fn.Name.Name,
				Line:  startLine,
				Lines: lines,
				Depth: depth,
			})
		}
	}
}
