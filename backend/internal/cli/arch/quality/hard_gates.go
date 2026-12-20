package quality

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"motehalo/backend/internal/cli/arch/report"
	"motehalo/backend/internal/core/i18n"
)

const (
	DefaultMaxGoFuncLines       = 100
	DefaultMaxWebComponentLines = 400
	DefaultMaxWebFuncLines      = 150
	DefaultMaxGoNesting         = 4
	DefaultMaxWebNesting        = 4
	DefaultMaxWebLines          = 800
)

// Thresholds 定义全仓零豁免质量硬上限阈值。
type Thresholds struct {
	MaxGoFuncLines       int
	MaxGoNesting         int
	MaxWebComponentLines int
	MaxWebFuncLines      int
	MaxWebNesting        int
	MaxPkgFiles          int
	MaxPkgLines          int
}

// DefaultThresholds 返回全仓默认零豁免硬上限阈值。
func DefaultThresholds() Thresholds {
	return Thresholds{
		MaxGoFuncLines:       DefaultMaxGoFuncLines,
		MaxGoNesting:         DefaultMaxGoNesting,
		MaxWebComponentLines: DefaultMaxWebComponentLines,
		MaxWebFuncLines:      DefaultMaxWebFuncLines,
		MaxWebNesting:        DefaultMaxWebNesting,
		MaxPkgFiles:          DefaultMaxPkgFiles,
		MaxPkgLines:          DefaultMaxPkgLines,
	}
}

func normalizeThresholds(t Thresholds) Thresholds {
	if t.MaxGoFuncLines <= 0 {
		t.MaxGoFuncLines = DefaultMaxGoFuncLines
	}
	if t.MaxGoNesting <= 0 {
		t.MaxGoNesting = DefaultMaxGoNesting
	}
	if t.MaxWebComponentLines <= 0 {
		t.MaxWebComponentLines = DefaultMaxWebComponentLines
	}
	if t.MaxWebFuncLines <= 0 {
		t.MaxWebFuncLines = DefaultMaxWebFuncLines
	}
	if t.MaxWebNesting <= 0 {
		t.MaxWebNesting = DefaultMaxWebNesting
	}
	if t.MaxPkgFiles <= 0 {
		t.MaxPkgFiles = DefaultMaxPkgFiles
	}
	if t.MaxPkgLines <= 0 {
		t.MaxPkgLines = DefaultMaxPkgLines
	}
	return t
}

func formatLoc(key string, line int, prefix string) string {
	file := key
	if idx := strings.Index(key, "::"); idx >= 0 {
		file = key[:idx]
	}
	if prefix != "" && !strings.HasPrefix(file, prefix) {
		file = prefix + file
	}
	if line > 0 {
		return fmt.Sprintf("%s:%d", file, line)
	}
	return file
}

// CheckQualityGates 执行全仓零豁免硬门禁：Go/Web 函数长度、组件长度、控制流嵌套深度、类型逃逸、运行时循环依赖与包体量校验。
func CheckQualityGates(repoRoot string) []report.Violation {
	return CheckQualityGatesWithThresholds(repoRoot, DefaultThresholds())
}

// CheckQualityGatesWithThresholds 使用指定硬上限阈值执行零豁免质量门禁校验。
func CheckQualityGatesWithThresholds(repoRoot string, t Thresholds) []report.Violation {
	t = normalizeThresholds(t)
	var out []report.Violation
	out = append(out, checkGoQualityGates(repoRoot, t)...)
	out = append(out, checkWebQualityGates(repoRoot, t)...)
	out = append(out, checkPkgBudgetGates(repoRoot, t)...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Rule != out[j].Rule {
			return out[i].Rule < out[j].Rule
		}
		if out[i].Location != out[j].Location {
			return out[i].Location < out[j].Location
		}
		return out[i].Message < out[j].Message
	})
	return out
}

func checkGoQualityGates(repoRoot string, t Thresholds) []report.Violation {
	scan := ScanGoQuality(filepath.Join(repoRoot, "backend"), t.MaxGoFuncLines, t.MaxGoNesting)
	var out []report.Violation
	for key, lines := range scan.LongFuncs {
		out = append(out, report.Violation{
			Rule:        "go-func-lines",
			Location:    formatLoc(key, scan.Locations[key], "backend/"),
			Message:     i18n.T("cliArch.quality.goFuncLen", lines, t.MaxGoFuncLines, key),
			Remediation: i18n.T("cliArch.quality.goFuncLenFix"),
		})
	}
	for key, depth := range scan.DeepNesting {
		out = append(out, report.Violation{
			Rule:        "go-nesting-depth",
			Location:    formatLoc(key, scan.Locations[key], "backend/"),
			Message:     i18n.T("cliArch.quality.goNesting", depth, t.MaxGoNesting, key),
			Remediation: i18n.T("cliArch.quality.goNestingFix"),
		})
	}
	return out
}

func checkWebQualityGates(repoRoot string, t Thresholds) []report.Violation {
	tsRep, err := ScanWebQuality(repoRoot, t.MaxWebComponentLines, t.MaxWebFuncLines, t.MaxWebNesting)
	if err != nil {
		return []report.Violation{{
			Rule:        "web-ast-unavailable",
			Location:    "web/scripts/check-ts-quality.mjs",
			Message:     err.Error(),
			Remediation: i18n.T("cliArch.quality.webScanFix"),
		}}
	}
	var out []report.Violation
	out = append(out, checkWebLengthAndNesting(t, tsRep)...)
	out = append(out, checkWebEscapesAndCycles(tsRep)...)
	return out
}

func checkWebLengthAndNesting(t Thresholds, tsRep TSQualityReport) []report.Violation {
	var out []report.Violation
	for key, lines := range tsRep.Components {
		out = append(out, report.Violation{
			Rule:        "web-component-lines",
			Location:    formatLoc(key, tsRep.Locations[key], ""),
			Message:     i18n.T("cliArch.quality.webCompLen", lines, t.MaxWebComponentLines, key),
			Remediation: i18n.T("cliArch.quality.webCompLenFix"),
		})
	}
	for key, lines := range tsRep.Functions {
		out = append(out, report.Violation{
			Rule:        "web-func-lines",
			Location:    formatLoc(key, tsRep.Locations[key], ""),
			Message:     i18n.T("cliArch.quality.webFuncLen", lines, t.MaxWebFuncLines, key),
			Remediation: i18n.T("cliArch.quality.webFuncLenFix"),
		})
	}
	for key, depth := range tsRep.Nesting {
		out = append(out, report.Violation{
			Rule:        "web-nesting-depth",
			Location:    formatLoc(key, tsRep.Locations[key], ""),
			Message:     i18n.T("cliArch.quality.webNesting", depth, t.MaxWebNesting, key),
			Remediation: i18n.T("cliArch.quality.webNestingFix"),
		})
	}
	return out
}

func checkWebEscapesAndCycles(tsRep TSQualityReport) []report.Violation {
	var out []report.Violation
	for file, cnt := range tsRep.AsUnknown {
		out = append(out, report.Violation{
			Rule:        "web-no-as-unknown",
			Location:    formatLoc(file, tsRep.Locations["asUnknown::"+file], ""),
			Message:     i18n.T("cliArch.quality.webAsUnknown", cnt, file),
			Remediation: i18n.T("cliArch.quality.webAsUnknownFix"),
		})
	}
	for file, cnt := range tsRep.AsAny {
		out = append(out, report.Violation{
			Rule:        "web-no-as-any",
			Location:    formatLoc(file, tsRep.Locations["asAny::"+file], ""),
			Message:     i18n.T("cliArch.quality.webAsAny", cnt, file),
			Remediation: i18n.T("cliArch.quality.webAsAnyFix"),
		})
	}
	for _, hit := range tsRep.TSSuppress {
		out = append(out, report.Violation{
			Rule:        "web-no-ts-suppress",
			Location:    fmt.Sprintf("%s:%d", hit.File, hit.Line),
			Message:     i18n.T("cliArch.quality.webTsSuppress", hit.Directive, hit.File),
			Remediation: i18n.T("cliArch.quality.webTsSuppressFix"),
		})
	}
	for _, hit := range tsRep.I18nHardcoded {
		out = append(out, report.Violation{
			Rule:        "web-i18n-hardcoded",
			Location:    fmt.Sprintf("%s:%d", hit.File, hit.Line),
			Message:     i18n.T("cliArch.i18n.hardcodedWebAST", hit.File, hit.Line, hit.Text),
			Remediation: i18n.T("cliArch.i18n.hardcodedWebFix"),
		})
	}
	for _, cyc := range tsRep.Cycles {
		out = append(out, report.Violation{
			Rule:        "web-import-cycle",
			Location:    fmt.Sprintf("%s:%d", cyc.EntryFile, cyc.Line),
			Message:     i18n.T("cliArch.quality.webCycle", strings.Join(cyc.Nodes, " -> ")),
			Remediation: i18n.T("cliArch.quality.webCycleFix"),
		})
	}
	return out
}

func checkPkgBudgetGates(repoRoot string, t Thresholds) []report.Violation {
	var out []report.Violation
	for dir, cur := range ScanPackageBudgets(repoRoot, t.MaxPkgFiles, t.MaxPkgLines) {
		out = append(out, report.Violation{
			Rule:        "pkg-budget",
			Location:    dir,
			Message:     i18n.T("cliArch.quality.dirSize", cur.Files, cur.Lines, t.MaxPkgFiles, t.MaxPkgLines, dir),
			Remediation: i18n.T("cliArch.quality.dirSizeFix"),
		})
	}
	return out
}
