package arch

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const (
	defaultMaxWebFuncLines = 150
	defaultMaxPkgFiles     = 12
	defaultMaxPkgLines     = 3000
	lineBaselineFileName   = ".arch-line-baseline.json"
)

type pkgBudget struct {
	Files int `json:"files"`
	Lines int `json:"lines"`
}

type tsASTQualityReport struct {
	Components map[string]int `json:"components"`
	Functions  map[string]int `json:"functions"`
	AsUnknown  map[string]int `json:"asUnknown"`
}

func scanWebQualityViaTSAST(repoRoot string, maxComponentLines, maxFuncLines int) (tsASTQualityReport, bool) {
	scriptPath := filepath.Join(repoRoot, "web", "scripts", "check-ts-quality.mjs")
	tsPkgPath := filepath.Join(repoRoot, "web", "node_modules", "typescript", "package.json")
	if _, err := os.Stat(scriptPath); err != nil {
		return tsASTQualityReport{}, false
	}
	if _, err := os.Stat(tsPkgPath); err != nil {
		return tsASTQualityReport{}, false
	}
	cmd := exec.Command(
		"node",
		scriptPath,
		"--max-component-lines", strconv.Itoa(maxComponentLines),
		"--max-func-lines", strconv.Itoa(maxFuncLines),
	)
	cmd.Dir = repoRoot
	out, err := cmd.Output()
	if err != nil {
		return tsASTQualityReport{}, false
	}
	var report tsASTQualityReport
	if err := json.Unmarshal(out, &report); err != nil {
		return tsASTQualityReport{}, false
	}
	if report.Components == nil {
		report.Components = map[string]int{}
	}
	if report.Functions == nil {
		report.Functions = map[string]int{}
	}
	if report.AsUnknown == nil {
		report.AsUnknown = map[string]int{}
	}
	return report, true
}

// scanPackageBudgets 统计 backend/internal 与 web/packages 各直接目录的生产文件数与总行数，
// 返回超过 maxFiles 或 maxLines 的目录集合（自动跳过测试、生成物、构建缓存）。
func scanPackageBudgets(repoRoot string, maxFiles, maxLines int) map[string]pkgBudget {
	totals := make(map[string]pkgBudget)

	walkTree := func(absRoot string, isGo bool) {
		if _, err := os.Stat(absRoot); err != nil {
			return
		}
		_ = filepath.WalkDir(absRoot, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				name := d.Name()
				if name == ".git" || name == "node_modules" || name == "dist" || name == ".tsbuild" ||
					name == "coverage" || name == "__tests__" || name == "generated" ||
					name == "vendor" || name == "testdata" {
					return filepath.SkipDir
				}
				return nil
			}
			name := d.Name()
			if isGo {
				if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
					return nil
				}
			} else {
				if !(strings.HasSuffix(name, ".ts") || strings.HasSuffix(name, ".tsx")) || strings.HasSuffix(name, ".d.ts") {
					return nil
				}
				if strings.HasSuffix(name, ".test.ts") || strings.HasSuffix(name, ".test.tsx") ||
					strings.HasSuffix(name, ".spec.ts") || strings.HasSuffix(name, ".spec.tsx") {
					return nil
				}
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
			cur.Lines += countPhysicalLines(raw)
			totals[key] = cur
			return nil
		})
	}

	walkTree(filepath.Join(repoRoot, "backend", "internal"), true)
	walkTree(filepath.Join(repoRoot, "web", "packages"), false)

	exceeded := make(map[string]pkgBudget)
	for dir, b := range totals {
		if b.Files > maxFiles || b.Lines > maxLines {
			exceeded[dir] = b
		}
	}
	return exceeded
}

func tightenPkgBudgetMap(existing, current map[string]pkgBudget) map[string]pkgBudget {
	out := make(map[string]pkgBudget, len(current))
	for dir, cur := range current {
		if prev, ok := existing[dir]; ok {
			next := cur
			if prev.Files > 0 && prev.Files < next.Files {
				next.Files = prev.Files
			}
			if prev.Lines > 0 && prev.Lines < next.Lines {
				next.Lines = prev.Lines
			}
			out[dir] = next
		} else {
			out[dir] = cur
		}
	}
	return out
}

func compareIntMapMonotonic(label string, baseMap, curMap map[string]int) []string {
	var errs []string
	for k, curVal := range curMap {
		baseVal, existed := baseMap[k]
		if !existed {
			errs = append(errs, fmt.Sprintf("%s 禁止新增存量豁免项: %s (%d)", label, k, curVal))
			continue
		}
		if curVal > baseVal {
			errs = append(errs, fmt.Sprintf("%s 禁止调大存量额度 (%d -> %d): %s", label, baseVal, curVal, k))
		}
	}
	return errs
}

func compareLineBaselineMonotonic(baseRaw, curRaw []byte) ([]string, error) {
	var baseCfg, curCfg lineBaselineConfig
	if err := json.Unmarshal(baseRaw, &baseCfg); err != nil {
		return nil, fmt.Errorf("解析基准 %s 失败: %w", lineBaselineFileName, err)
	}
	if err := json.Unmarshal(curRaw, &curCfg); err != nil {
		return nil, fmt.Errorf("解析当前 %s 失败: %w", lineBaselineFileName, err)
	}
	var errs []string
	if baseCfg.MaxWebLines > 0 && curCfg.MaxWebLines > baseCfg.MaxWebLines {
		errs = append(errs, fmt.Sprintf("%s 禁止放宽 maxWebLines (%d -> %d)", lineBaselineFileName, baseCfg.MaxWebLines, curCfg.MaxWebLines))
	}
	errs = append(errs, compareIntMapMonotonic(lineBaselineFileName+".legacyAllowances", baseCfg.LegacyAllowances, curCfg.LegacyAllowances)...)
	sort.Strings(errs)
	return errs, nil
}

func compareQualityBaselineMonotonic(baseRaw, curRaw []byte) ([]string, error) {
	var baseCfg, curCfg qualityBaselineConfig
	if err := json.Unmarshal(baseRaw, &baseCfg); err != nil {
		return nil, fmt.Errorf("解析基准 %s 失败: %w", qualityBaselineFileName, err)
	}
	if err := json.Unmarshal(curRaw, &curCfg); err != nil {
		return nil, fmt.Errorf("解析当前 %s 失败: %w", qualityBaselineFileName, err)
	}
	var errs []string

	if baseCfg.MaxGoFuncLines > 0 {
		if curCfg.MaxGoFuncLines > baseCfg.MaxGoFuncLines {
			errs = append(errs, fmt.Sprintf("%s 禁止放宽 maxGoFuncLines (%d -> %d)", qualityBaselineFileName, baseCfg.MaxGoFuncLines, curCfg.MaxGoFuncLines))
		}
		errs = append(errs, compareIntMapMonotonic(qualityBaselineFileName+".goFuncLineAllowances", baseCfg.GoFuncLineAllowances, curCfg.GoFuncLineAllowances)...)
	}
	if baseCfg.MaxWebComponentLines > 0 {
		if curCfg.MaxWebComponentLines > baseCfg.MaxWebComponentLines {
			errs = append(errs, fmt.Sprintf("%s 禁止放宽 maxWebComponentLines (%d -> %d)", qualityBaselineFileName, baseCfg.MaxWebComponentLines, curCfg.MaxWebComponentLines))
		}
		errs = append(errs, compareIntMapMonotonic(qualityBaselineFileName+".webComponentLineAllowances", baseCfg.WebComponentLineAllowances, curCfg.WebComponentLineAllowances)...)
		errs = append(errs, compareIntMapMonotonic(qualityBaselineFileName+".webAsUnknownAllowances", baseCfg.WebAsUnknownAllowances, curCfg.WebAsUnknownAllowances)...)
	}
	if baseCfg.MaxWebFuncLines > 0 {
		if curCfg.MaxWebFuncLines > baseCfg.MaxWebFuncLines {
			errs = append(errs, fmt.Sprintf("%s 禁止放宽 maxWebFuncLines (%d -> %d)", qualityBaselineFileName, baseCfg.MaxWebFuncLines, curCfg.MaxWebFuncLines))
		}
		errs = append(errs, compareIntMapMonotonic(qualityBaselineFileName+".webFuncLineAllowances", baseCfg.WebFuncLineAllowances, curCfg.WebFuncLineAllowances)...)
	}
	if baseCfg.MaxPkgFiles > 0 || baseCfg.MaxPkgLines > 0 {
		if baseCfg.MaxPkgFiles > 0 && curCfg.MaxPkgFiles > baseCfg.MaxPkgFiles {
			errs = append(errs, fmt.Sprintf("%s 禁止放宽 maxPkgFiles (%d -> %d)", qualityBaselineFileName, baseCfg.MaxPkgFiles, curCfg.MaxPkgFiles))
		}
		if baseCfg.MaxPkgLines > 0 && curCfg.MaxPkgLines > baseCfg.MaxPkgLines {
			errs = append(errs, fmt.Sprintf("%s 禁止放宽 maxPkgLines (%d -> %d)", qualityBaselineFileName, baseCfg.MaxPkgLines, curCfg.MaxPkgLines))
		}
		for dir, curB := range curCfg.PkgBudgetAllowances {
			baseB, existed := baseCfg.PkgBudgetAllowances[dir]
			if !existed {
				errs = append(errs, fmt.Sprintf("%s.pkgBudgetAllowances 禁止新增存量豁免目录: %s (%d文件/%d行)", qualityBaselineFileName, dir, curB.Files, curB.Lines))
				continue
			}
			if curB.Files > baseB.Files {
				errs = append(errs, fmt.Sprintf("%s.pkgBudgetAllowances 禁止调大目录文件数额度 (%d -> %d): %s", qualityBaselineFileName, baseB.Files, curB.Files, dir))
			}
			if curB.Lines > baseB.Lines {
				errs = append(errs, fmt.Sprintf("%s.pkgBudgetAllowances 禁止调大目录行数额度 (%d -> %d): %s", qualityBaselineFileName, baseB.Lines, curB.Lines, dir))
			}
		}
	}

	sort.Strings(errs)
	return errs, nil
}

func readGitFileAtRef(repoRoot, ref, relPath string) ([]byte, bool, error) {
	cmd := exec.Command("git", "show", fmt.Sprintf("%s:%s", ref, relPath))
	cmd.Dir = repoRoot
	out, err := cmd.Output()
	if err != nil {
		// 文件在基准 commit 尚不存在（首次引入基线）时视为不适用
		if exitErr, ok := err.(*exec.ExitError); ok {
			stderr := string(exitErr.Stderr)
			if strings.Contains(stderr, "does not exist") || strings.Contains(stderr, "exists on disk, but not in") {
				return nil, false, nil
			}
			return nil, false, fmt.Errorf("git show %s:%s 失败: %s", ref, relPath, strings.TrimSpace(stderr))
		}
		return nil, false, err
	}
	return out, true, nil
}

// CheckRatchetMonotonic 对比 git baseRef 与当前工作树，拦截任何基线阈值放宽或豁免项膨胀。
func CheckRatchetMonotonic(repoRoot, baseRef string) ([]string, error) {
	if strings.TrimSpace(baseRef) == "" {
		baseRef = "origin/main"
	}
	var errs []string

	if baseRaw, exists, err := readGitFileAtRef(repoRoot, baseRef, lineBaselineFileName); err != nil {
		return nil, err
	} else if exists {
		curRaw, readErr := os.ReadFile(filepath.Join(repoRoot, lineBaselineFileName))
		if readErr != nil {
			errs = append(errs, fmt.Sprintf("禁止删除 %s", lineBaselineFileName))
		} else {
			v, cmpErr := compareLineBaselineMonotonic(baseRaw, curRaw)
			if cmpErr != nil {
				return nil, cmpErr
			}
			errs = append(errs, v...)
		}
	}

	if baseRaw, exists, err := readGitFileAtRef(repoRoot, baseRef, qualityBaselineFileName); err != nil {
		return nil, err
	} else if exists {
		curRaw, readErr := os.ReadFile(filepath.Join(repoRoot, qualityBaselineFileName))
		if readErr != nil {
			errs = append(errs, fmt.Sprintf("禁止删除 %s", qualityBaselineFileName))
		} else {
			v, cmpErr := compareQualityBaselineMonotonic(baseRaw, curRaw)
			if cmpErr != nil {
				return nil, cmpErr
			}
			errs = append(errs, v...)
		}
	}

	sort.Strings(errs)
	return errs, nil
}

// RunCheckRatchetMonotonic 执行基线反放水校验 CLI 入口。
func RunCheckRatchetMonotonic(repoRoot, baseRef string) int {
	if strings.TrimSpace(baseRef) == "" {
		baseRef = "origin/main"
	}
	errs, err := CheckRatchetMonotonic(repoRoot, baseRef)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[arch check-ratchet-monotonic] 执行失败: %v\n", err)
		return 1
	}
	if len(errs) > 0 {
		fmt.Fprintf(os.Stderr, "[arch check-ratchet-monotonic --base %s] 检测到基线放宽/偷加豁免:\n", baseRef)
		for _, e := range errs {
			fmt.Fprintf(os.Stderr, "  - %s\n", e)
		}
		return 1
	}
	fmt.Printf("[arch check-ratchet-monotonic --base %s] 行数与质量棘轮基线严格单调收敛，未发现放宽。\n", baseRef)
	return 0
}
