package quality

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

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

// CompareLineBaselineMonotonic 对比 .arch-line-baseline.json 的基准与当前内容，拦截放宽或新增豁免。
func CompareLineBaselineMonotonic(baseRaw, curRaw []byte) ([]string, error) {
	var baseCfg, curCfg LineBaselineConfig
	if err := json.Unmarshal(baseRaw, &baseCfg); err != nil {
		return nil, fmt.Errorf("解析基准 %s 失败: %w", LineBaselineFileName, err)
	}
	if err := json.Unmarshal(curRaw, &curCfg); err != nil {
		return nil, fmt.Errorf("解析当前 %s 失败: %w", LineBaselineFileName, err)
	}
	var errs []string
	if baseCfg.MaxWebLines > 0 && curCfg.MaxWebLines > baseCfg.MaxWebLines {
		errs = append(errs, fmt.Sprintf("%s 禁止放宽 maxWebLines (%d -> %d)", LineBaselineFileName, baseCfg.MaxWebLines, curCfg.MaxWebLines))
	}
	errs = append(errs, compareIntMapMonotonic(LineBaselineFileName+".legacyAllowances", baseCfg.LegacyAllowances, curCfg.LegacyAllowances)...)
	sort.Strings(errs)
	return errs, nil
}

// CompareQualityBaselineMonotonic 对比 .arch-quality-baseline.json 的基准与当前内容，拦截所有维度的放宽或新增豁免。
func CompareQualityBaselineMonotonic(baseRaw, curRaw []byte) ([]string, error) {
	var baseCfg, curCfg QualityBaselineConfig
	if err := json.Unmarshal(baseRaw, &baseCfg); err != nil {
		return nil, fmt.Errorf("解析基准 %s 失败: %w", QualityBaselineFileName, err)
	}
	if err := json.Unmarshal(curRaw, &curCfg); err != nil {
		return nil, fmt.Errorf("解析当前 %s 失败: %w", QualityBaselineFileName, err)
	}
	var errs []string
	errs = append(errs, compareScalarAndMapDimension("maxGoFuncLines", "goFuncLineAllowances", baseCfg.MaxGoFuncLines, curCfg.MaxGoFuncLines, baseCfg.GoFuncLineAllowances, curCfg.GoFuncLineAllowances)...)
	errs = append(errs, compareScalarAndMapDimension("maxGoNesting", "goNestingAllowances", baseCfg.MaxGoNesting, curCfg.MaxGoNesting, baseCfg.GoNestingAllowances, curCfg.GoNestingAllowances)...)
	errs = append(errs, compareScalarAndMapDimension("maxWebComponentLines", "webComponentLineAllowances", baseCfg.MaxWebComponentLines, curCfg.MaxWebComponentLines, baseCfg.WebComponentLineAllowances, curCfg.WebComponentLineAllowances)...)
	if baseCfg.MaxWebComponentLines > 0 {
		errs = append(errs, compareIntMapMonotonic(QualityBaselineFileName+".webAsUnknownAllowances", baseCfg.WebAsUnknownAllowances, curCfg.WebAsUnknownAllowances)...)
	}
	errs = append(errs, compareScalarAndMapDimension("maxWebFuncLines", "webFuncLineAllowances", baseCfg.MaxWebFuncLines, curCfg.MaxWebFuncLines, baseCfg.WebFuncLineAllowances, curCfg.WebFuncLineAllowances)...)
	errs = append(errs, compareScalarAndMapDimension("maxWebNesting", "webNestingAllowances", baseCfg.MaxWebNesting, curCfg.MaxWebNesting, baseCfg.WebNestingAllowances, curCfg.WebNestingAllowances)...)
	errs = append(errs, comparePkgBudgetDimension(baseCfg, curCfg)...)
	sort.Strings(errs)
	return errs, nil
}

func compareScalarAndMapDimension(maxField, mapField string, baseMax, curMax int, baseMap, curMap map[string]int) []string {
	if baseMax <= 0 {
		return nil
	}
	var errs []string
	if curMax > baseMax {
		errs = append(errs, fmt.Sprintf("%s 禁止放宽 %s (%d -> %d)", QualityBaselineFileName, maxField, baseMax, curMax))
	}
	errs = append(errs, compareIntMapMonotonic(QualityBaselineFileName+"."+mapField, baseMap, curMap)...)
	return errs
}

func comparePkgBudgetDimension(baseCfg, curCfg QualityBaselineConfig) []string {
	if baseCfg.MaxPkgFiles <= 0 && baseCfg.MaxPkgLines <= 0 {
		return nil
	}
	var errs []string
	if baseCfg.MaxPkgFiles > 0 && curCfg.MaxPkgFiles > baseCfg.MaxPkgFiles {
		errs = append(errs, fmt.Sprintf("%s 禁止放宽 maxPkgFiles (%d -> %d)", QualityBaselineFileName, baseCfg.MaxPkgFiles, curCfg.MaxPkgFiles))
	}
	if baseCfg.MaxPkgLines > 0 && curCfg.MaxPkgLines > baseCfg.MaxPkgLines {
		errs = append(errs, fmt.Sprintf("%s 禁止放宽 maxPkgLines (%d -> %d)", QualityBaselineFileName, baseCfg.MaxPkgLines, curCfg.MaxPkgLines))
	}
	for dir, curB := range curCfg.PkgBudgetAllowances {
		baseB, existed := baseCfg.PkgBudgetAllowances[dir]
		if !existed {
			errs = append(errs, fmt.Sprintf("%s.pkgBudgetAllowances 禁止新增存量豁免目录: %s (%d文件/%d行)", QualityBaselineFileName, dir, curB.Files, curB.Lines))
			continue
		}
		if curB.Files > baseB.Files {
			errs = append(errs, fmt.Sprintf("%s.pkgBudgetAllowances 禁止调大目录文件数额度 (%d -> %d): %s", QualityBaselineFileName, baseB.Files, curB.Files, dir))
		}
		if curB.Lines > baseB.Lines {
			errs = append(errs, fmt.Sprintf("%s.pkgBudgetAllowances 禁止调大目录行数额度 (%d -> %d): %s", QualityBaselineFileName, baseB.Lines, curB.Lines, dir))
		}
	}
	return errs
}

func readGitFileAtRef(repoRoot, ref, relPath string) ([]byte, bool, error) {
	cmd := exec.Command("git", "show", fmt.Sprintf("%s:%s", ref, relPath))
	cmd.Dir = repoRoot
	out, err := cmd.Output()
	if err != nil {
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
	if v, err := checkSingleBaselineFile(repoRoot, baseRef, LineBaselineFileName, CompareLineBaselineMonotonic); err != nil {
		return nil, err
	} else {
		errs = append(errs, v...)
	}
	if v, err := checkSingleBaselineFile(repoRoot, baseRef, QualityBaselineFileName, CompareQualityBaselineMonotonic); err != nil {
		return nil, err
	} else {
		errs = append(errs, v...)
	}
	sort.Strings(errs)
	return errs, nil
}

func checkSingleBaselineFile(repoRoot, baseRef, fileName string, cmp func([]byte, []byte) ([]string, error)) ([]string, error) {
	baseRaw, exists, err := readGitFileAtRef(repoRoot, baseRef, fileName)
	if err != nil || !exists {
		return nil, err
	}
	curRaw, readErr := os.ReadFile(filepath.Join(repoRoot, fileName))
	if readErr != nil {
		return []string{fmt.Sprintf("禁止删除 %s", fileName)}, nil
	}
	return cmp(baseRaw, curRaw)
}
