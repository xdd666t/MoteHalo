package quality

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"motehalo/backend/internal/cli/arch/report"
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
			Message:     fmt.Sprintf("Go 函数长度超硬上限 (%d > %d): %s", lines, t.MaxGoFuncLines, key),
			Remediation: "按子职责拆出内聚私有辅助函数（<= 100 行），禁止机械拆 step1/step2。",
		})
	}
	for key, depth := range scan.DeepNesting {
		out = append(out, report.Violation{
			Rule:        "go-nesting-depth",
			Location:    formatLoc(key, scan.Locations[key], "backend/"),
			Message:     fmt.Sprintf("Go 控制流深嵌套超硬上限 (%d层 > %d层): %s", depth, t.MaxGoNesting, key),
			Remediation: "优先用早返回（Guard Clauses）、表驱动分发或独立纯函数拉平控制流（<= 4 层）。",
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
			Remediation: "确认本机 Node.js 可用并已执行 `pnpm --dir web install`，禁止静默跳过 TypeScript AST 门禁。",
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
			Message:     fmt.Sprintf("Web 组件长度超硬上限 (%d > %d): %s", lines, t.MaxWebComponentLines, key),
			Remediation: "将纯逻辑下沉至自定义 Hook/领域模块、将子区块拆成独立展示组件（<= 400 行）。",
		})
	}
	for key, lines := range tsRep.Functions {
		out = append(out, report.Violation{
			Rule:        "web-func-lines",
			Location:    formatLoc(key, tsRep.Locations[key], ""),
			Message:     fmt.Sprintf("Web 函数/Hook 长度超硬上限 (%d > %d): %s", lines, t.MaxWebFuncLines, key),
			Remediation: "拆出职责清晰的纯函数或子 Hook（<= 150 行），避免在单一 Controller/Store 工厂里堆积所有分支。",
		})
	}
	for key, depth := range tsRep.Nesting {
		out = append(out, report.Violation{
			Rule:        "web-nesting-depth",
			Location:    formatLoc(key, tsRep.Locations[key], ""),
			Message:     fmt.Sprintf("Web 控制流深嵌套超硬上限 (%d层 > %d层): %s", depth, t.MaxWebNesting, key),
			Remediation: "使用早返回、表驱动映射或提取纯判定辅助函数拉平控制流（<= 4 层）。",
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
			Message:     fmt.Sprintf("Web 生产代码禁止 `as unknown as` 类型逃逸 (%d 处): %s", cnt, file),
			Remediation: "使用类型守卫（Type Guard）、泛型契约或修正接口定义替代 `as unknown as` 强转。",
		})
	}
	for file, cnt := range tsRep.AsAny {
		out = append(out, report.Violation{
			Rule:        "web-no-as-any",
			Location:    formatLoc(file, tsRep.Locations["asAny::"+file], ""),
			Message:     fmt.Sprintf("Web 生产代码禁止 `as any` 类型逃逸 (%d 处): %s", cnt, file),
			Remediation: "改为精确接口类型、泛型参数或 `unknown` + 运行时类型守卫，禁止使用 `as any`。",
		})
	}
	for _, hit := range tsRep.TSSuppress {
		out = append(out, report.Violation{
			Rule:        "web-no-ts-suppress",
			Location:    fmt.Sprintf("%s:%d", hit.File, hit.Line),
			Message:     fmt.Sprintf("Web 生产代码禁止 TypeScript 抑制注释 (%s): %s", hit.Directive, hit.File),
			Remediation: "根治类型错误而非使用 `@ts-ignore`/`@ts-nocheck`/`@ts-expect-error` 压制编译器。",
		})
	}
	for _, cyc := range tsRep.Cycles {
		out = append(out, report.Violation{
			Rule:        "web-import-cycle",
			Location:    fmt.Sprintf("%s:%d", cyc.EntryFile, cyc.Line),
			Message:     fmt.Sprintf("检测到 Web 文件级运行时循环依赖: %s", strings.Join(cyc.Nodes, " -> ")),
			Remediation: "将共享类型/常量抽到独立叶模块、改为单向依赖，或将纯类型引用显式标注为 `import type`。",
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
			Message:     fmt.Sprintf("包/目录体量超硬上限 (%d文件/%d行 > %d文件/%d行): %s", cur.Files, cur.Lines, t.MaxPkgFiles, t.MaxPkgLines, dir),
			Remediation: "按内聚子域拆分为子目录/子包（每目录 <= 12 文件且 <= 3000 行），禁止在同目录继续横向堆叠文件。",
		})
	}
	return out
}
