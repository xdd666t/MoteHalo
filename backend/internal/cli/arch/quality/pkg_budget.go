package quality

import (
	"os"
	"path/filepath"
	"strings"

	"mote/backend/internal/cli/arch/report"
)

const (
	DefaultMaxPkgFiles = 12
	DefaultMaxPkgLines = 3000
)

// PkgBudget 描述单个源码目录的直接生产文件数与物理总行数。
type PkgBudget struct {
	Files int `json:"files"`
	Lines int `json:"lines"`
}

// ScanAllDirectoryBudgets 统计 backend/internal 与 web/packages 所有直接目录的生产文件数与总行数。
func ScanAllDirectoryBudgets(repoRoot string) map[string]PkgBudget {
	totals := make(map[string]PkgBudget)
	walkBudgetTree(repoRoot, filepath.Join(repoRoot, "backend", "internal"), true, totals)
	walkBudgetTree(repoRoot, filepath.Join(repoRoot, "web", "packages"), false, totals)
	return totals
}

func walkBudgetTree(repoRoot, absRoot string, isGo bool, totals map[string]PkgBudget) {
	if _, err := os.Stat(absRoot); err != nil {
		return
	}
	_ = filepath.WalkDir(absRoot, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules", "dist", ".tsbuild", "coverage", "__tests__", "generated", "vendor", "testdata":
				return filepath.SkipDir
			}
			return nil
		}
		if !isProdBudgetFile(d.Name(), isGo) {
			return nil
		}
		raw, readErr := os.ReadFile(p)
		if readErr != nil {
			return nil
		}
		dirRel, relErr := filepath.Rel(repoRoot, filepath.Dir(p))
		if relErr != nil {
			return nil
		}
		key := filepath.ToSlash(dirRel)
		cur := totals[key]
		cur.Files++
		cur.Lines += report.CountPhysicalLines(raw)
		totals[key] = cur
		return nil
	})
}

func isProdBudgetFile(name string, isGo bool) bool {
	if isGo {
		return strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go")
	}
	if !(strings.HasSuffix(name, ".ts") || strings.HasSuffix(name, ".tsx")) || strings.HasSuffix(name, ".d.ts") {
		return false
	}
	return !strings.HasSuffix(name, ".test.ts") && !strings.HasSuffix(name, ".test.tsx") &&
		!strings.HasSuffix(name, ".spec.ts") && !strings.HasSuffix(name, ".spec.tsx")
}

// ScanPackageBudgets 返回超过 maxFiles 或 maxLines 的直接目录集合。
func ScanPackageBudgets(repoRoot string, maxFiles, maxLines int) map[string]PkgBudget {
	totals := ScanAllDirectoryBudgets(repoRoot)
	exceeded := make(map[string]PkgBudget)
	for dir, b := range totals {
		if b.Files > maxFiles || b.Lines > maxLines {
			exceeded[dir] = b
		}
	}
	return exceeded
}

// TightenPkgBudgetMap 严格单向收紧目录预算豁免表：仅取既有豁免项与当前值的最小值，
// 绝不把新越线目录悄悄加入豁免表。
func TightenPkgBudgetMap(existing, current map[string]PkgBudget) map[string]PkgBudget {
	out := make(map[string]PkgBudget, len(current))
	for dir, cur := range current {
		prev, ok := existing[dir]
		if !ok {
			continue
		}
		next := cur
		if prev.Files > 0 && prev.Files < next.Files {
			next.Files = prev.Files
		}
		if prev.Lines > 0 && prev.Lines < next.Lines {
			next.Lines = prev.Lines
		}
		out[dir] = next
	}
	return out
}
