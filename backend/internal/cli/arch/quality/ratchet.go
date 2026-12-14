package quality

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"mote/backend/internal/cli/arch/report"
)

const (
	DefaultMaxGoFuncLines       = 100
	DefaultMaxWebComponentLines = 400
	DefaultMaxWebFuncLines      = 150
	DefaultMaxGoNesting         = 4
	DefaultMaxWebNesting        = 4
	DefaultMaxWebLines          = 800
	QualityBaselineFileName     = ".arch-quality-baseline.json"
	LineBaselineFileName        = ".arch-line-baseline.json"
)

// LineBaselineConfig 表示前端单文件行数棘轮基线。
type LineBaselineConfig struct {
	MaxWebLines      int            `json:"maxWebLines"`
	LegacyAllowances map[string]int `json:"legacyAllowances"`
}

// QualityBaselineConfig 表示全仓多维质量棘轮基线。
type QualityBaselineConfig struct {
	MaxGoFuncLines             int                  `json:"maxGoFuncLines"`
	MaxWebComponentLines       int                  `json:"maxWebComponentLines"`
	MaxWebFuncLines            int                  `json:"maxWebFuncLines,omitempty"`
	MaxGoNesting               int                  `json:"maxGoNesting,omitempty"`
	MaxWebNesting              int                  `json:"maxWebNesting,omitempty"`
	MaxPkgFiles                int                  `json:"maxPkgFiles,omitempty"`
	MaxPkgLines                int                  `json:"maxPkgLines,omitempty"`
	GoFuncLineAllowances       map[string]int       `json:"goFuncLineAllowances"`
	GoNestingAllowances        map[string]int       `json:"goNestingAllowances,omitempty"`
	WebComponentLineAllowances map[string]int       `json:"webComponentLineAllowances"`
	WebFuncLineAllowances      map[string]int       `json:"webFuncLineAllowances,omitempty"`
	WebNestingAllowances       map[string]int       `json:"webNestingAllowances,omitempty"`
	WebAsUnknownAllowances     map[string]int       `json:"webAsUnknownAllowances"`
	PkgBudgetAllowances        map[string]PkgBudget `json:"pkgBudgetAllowances,omitempty"`
}

func LoadLineBaseline(repoRoot string) (LineBaselineConfig, bool) {
	cfg := LineBaselineConfig{
		MaxWebLines:      DefaultMaxWebLines,
		LegacyAllowances: map[string]int{},
	}
	raw, err := os.ReadFile(filepath.Join(repoRoot, LineBaselineFileName))
	if err != nil {
		return cfg, false
	}
	if err = json.Unmarshal(raw, &cfg); err != nil {
		return cfg, false
	}
	if cfg.MaxWebLines <= 0 {
		cfg.MaxWebLines = DefaultMaxWebLines
	}
	if cfg.LegacyAllowances == nil {
		cfg.LegacyAllowances = map[string]int{}
	}
	return cfg, true
}

func LoadQualityBaseline(repoRoot string) (QualityBaselineConfig, bool) {
	cfg := QualityBaselineConfig{
		MaxGoFuncLines:             DefaultMaxGoFuncLines,
		MaxWebComponentLines:       DefaultMaxWebComponentLines,
		GoFuncLineAllowances:       map[string]int{},
		GoNestingAllowances:        map[string]int{},
		WebComponentLineAllowances: map[string]int{},
		WebFuncLineAllowances:      map[string]int{},
		WebNestingAllowances:       map[string]int{},
		WebAsUnknownAllowances:     map[string]int{},
		PkgBudgetAllowances:        map[string]PkgBudget{},
	}
	raw, err := os.ReadFile(filepath.Join(repoRoot, QualityBaselineFileName))
	if err != nil {
		return cfg, false
	}
	if err = json.Unmarshal(raw, &cfg); err != nil {
		return cfg, false
	}
	normalizeQualityBaseline(&cfg)
	return cfg, true
}

func normalizeQualityBaseline(cfg *QualityBaselineConfig) {
	if cfg.MaxGoFuncLines <= 0 {
		cfg.MaxGoFuncLines = DefaultMaxGoFuncLines
	}
	if cfg.MaxWebComponentLines <= 0 {
		cfg.MaxWebComponentLines = DefaultMaxWebComponentLines
	}
	if cfg.GoFuncLineAllowances == nil {
		cfg.GoFuncLineAllowances = map[string]int{}
	}
	if cfg.GoNestingAllowances == nil {
		cfg.GoNestingAllowances = map[string]int{}
	}
	if cfg.WebComponentLineAllowances == nil {
		cfg.WebComponentLineAllowances = map[string]int{}
	}
	if cfg.WebFuncLineAllowances == nil {
		cfg.WebFuncLineAllowances = map[string]int{}
	}
	if cfg.WebNestingAllowances == nil {
		cfg.WebNestingAllowances = map[string]int{}
	}
	if cfg.WebAsUnknownAllowances == nil {
		cfg.WebAsUnknownAllowances = map[string]int{}
	}
	if cfg.PkgBudgetAllowances == nil {
		cfg.PkgBudgetAllowances = map[string]PkgBudget{}
	}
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

// CheckQualityRatchets 执行 Go/Web 函数长度、组件长度、控制流嵌套深度、类型逃逸、运行时循环依赖与包体量全维度校验。
func CheckQualityRatchets(repoRoot string) []report.Violation {
	cfg, ok := LoadQualityBaseline(repoRoot)
	if !ok {
		return nil
	}
	var out []report.Violation
	out = append(out, checkGoQualityRatchets(repoRoot, cfg)...)
	out = append(out, checkWebQualityRatchets(repoRoot, cfg)...)
	out = append(out, checkPkgBudgetRatchets(repoRoot, cfg)...)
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

func checkGoQualityRatchets(repoRoot string, cfg QualityBaselineConfig) []report.Violation {
	maxNest := cfg.MaxGoNesting
	if maxNest <= 0 {
		maxNest = DefaultMaxGoNesting
	}
	scan := ScanGoQuality(filepath.Join(repoRoot, "backend"), cfg.MaxGoFuncLines, maxNest)
	var out []report.Violation
	for key, lines := range scan.LongFuncs {
		limit := effectiveLimit(cfg.MaxGoFuncLines, cfg.GoFuncLineAllowances, key)
		if lines > limit {
			out = append(out, report.Violation{
				Rule:        "go-func-lines",
				Location:    formatLoc(key, scan.Locations[key], "backend/"),
				Message:     fmt.Sprintf("Go 函数长度棘轮阻断 (%d > %d): %s", lines, limit, key),
				Remediation: "按子职责拆出内聚私有辅助函数（<= 100 行）；禁止机械拆 step1/step2 或手动放宽 .arch-quality-baseline.json。",
			})
		}
	}
	if cfg.MaxGoNesting > 0 {
		for key, depth := range scan.DeepNesting {
			limit := effectiveLimit(cfg.MaxGoNesting, cfg.GoNestingAllowances, key)
			if depth > limit {
				out = append(out, report.Violation{
					Rule:        "go-nesting-depth",
					Location:    formatLoc(key, scan.Locations[key], "backend/"),
					Message:     fmt.Sprintf("Go 控制流深嵌套棘轮阻断 (%d层 > %d层): %s", depth, limit, key),
					Remediation: "优先用早返回（Guard Clauses）、表驱动分发或独立纯函数拉平控制流（<= 4 层），禁止在旧函数内继续叠加嵌套补丁。",
				})
			}
		}
	}
	return out
}

func checkWebQualityRatchets(repoRoot string, cfg QualityBaselineConfig) []report.Violation {
	maxFunc := cfg.MaxWebFuncLines
	if maxFunc <= 0 {
		maxFunc = DefaultMaxWebFuncLines
	}
	maxNest := cfg.MaxWebNesting
	if maxNest <= 0 {
		maxNest = DefaultMaxWebNesting
	}
	tsRep, err := ScanWebQuality(repoRoot, cfg.MaxWebComponentLines, maxFunc, maxNest)
	if err != nil {
		return []report.Violation{{
			Rule:        "web-ast-unavailable",
			Location:    "web/scripts/check-ts-quality.mjs",
			Message:     err.Error(),
			Remediation: "确认本机 Node.js 可用并已执行 `pnpm --dir web install`，禁止静默跳过 TypeScript AST 门禁。",
		}}
	}
	var out []report.Violation
	out = append(out, checkWebLengthAndNesting(cfg, tsRep)...)
	out = append(out, checkWebEscapesAndCycles(cfg, tsRep)...)
	return out
}

func checkWebLengthAndNesting(cfg QualityBaselineConfig, tsRep TSQualityReport) []report.Violation {
	var out []report.Violation
	for key, lines := range tsRep.Components {
		limit := effectiveLimit(cfg.MaxWebComponentLines, cfg.WebComponentLineAllowances, key)
		if lines > limit {
			out = append(out, report.Violation{
				Rule:        "web-component-lines",
				Location:    formatLoc(key, tsRep.Locations[key], ""),
				Message:     fmt.Sprintf("Web 组件长度棘轮阻断 (%d > %d): %s", lines, limit, key),
				Remediation: "将纯逻辑下沉至自定义 Hook/领域模块、将子区块拆成独立展示组件（<= 400 行），禁止调大基线。",
			})
		}
	}
	if cfg.MaxWebFuncLines > 0 {
		for key, lines := range tsRep.Functions {
			limit := effectiveLimit(cfg.MaxWebFuncLines, cfg.WebFuncLineAllowances, key)
			if lines > limit {
				out = append(out, report.Violation{
					Rule:        "web-func-lines",
					Location:    formatLoc(key, tsRep.Locations[key], ""),
					Message:     fmt.Sprintf("Web 函数/Hook 长度棘轮阻断 (%d > %d): %s", lines, limit, key),
					Remediation: "拆出职责清晰的纯函数或子 Hook（<= 150 行），避免在单一 Controller/Store 工厂里堆积所有分支。",
				})
			}
		}
	}
	if cfg.MaxWebNesting > 0 {
		for key, depth := range tsRep.Nesting {
			limit := effectiveLimit(cfg.MaxWebNesting, cfg.WebNestingAllowances, key)
			if depth > limit {
				out = append(out, report.Violation{
					Rule:        "web-nesting-depth",
					Location:    formatLoc(key, tsRep.Locations[key], ""),
					Message:     fmt.Sprintf("Web 控制流深嵌套棘轮阻断 (%d层 > %d层): %s", depth, limit, key),
					Remediation: "先用早返回、表驱动映射或提取纯判定辅助函数拉平控制流（<= 4 层），再落新分支。",
				})
			}
		}
	}
	return out
}

func checkWebEscapesAndCycles(cfg QualityBaselineConfig, tsRep TSQualityReport) []report.Violation {
	var out []report.Violation
	for file, cnt := range tsRep.AsUnknown {
		limit := cfg.WebAsUnknownAllowances[file]
		if cnt > limit {
			out = append(out, report.Violation{
				Rule:        "web-no-as-unknown",
				Location:    formatLoc(file, tsRep.Locations["asUnknown::"+file], ""),
				Message:     fmt.Sprintf("Web `as unknown as` 棘轮阻断 (%d > %d): %s", cnt, limit, file),
				Remediation: "使用类型守卫（Type Guard）、泛型契约或修正接口定义替代 `as unknown as` 强转。",
			})
		}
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

func checkPkgBudgetRatchets(repoRoot string, cfg QualityBaselineConfig) []report.Violation {
	if cfg.MaxPkgFiles <= 0 && cfg.MaxPkgLines <= 0 {
		return nil
	}
	maxFiles := cfg.MaxPkgFiles
	if maxFiles <= 0 {
		maxFiles = DefaultMaxPkgFiles
	}
	maxLines := cfg.MaxPkgLines
	if maxLines <= 0 {
		maxLines = DefaultMaxPkgLines
	}
	var out []report.Violation
	for dir, cur := range ScanPackageBudgets(repoRoot, maxFiles, maxLines) {
		allow, existed := cfg.PkgBudgetAllowances[dir]
		if !existed {
			out = append(out, report.Violation{
				Rule:        "pkg-budget",
				Location:    dir,
				Message:     fmt.Sprintf("包/目录体量棘轮阻断 (%d文件/%d行 > %d文件/%d行): %s", cur.Files, cur.Lines, maxFiles, maxLines, dir),
				Remediation: "按内聚子域拆分为子目录/子包（每目录 <= 12 文件且 <= 3000 行），禁止在同目录继续横向堆叠文件。",
			})
			continue
		}
		fileLimit := maxInt(maxFiles, allow.Files)
		lineLimit := maxInt(maxLines, allow.Lines)
		if cur.Files > fileLimit || cur.Lines > lineLimit {
			out = append(out, report.Violation{
				Rule:        "pkg-budget",
				Location:    dir,
				Message:     fmt.Sprintf("包/目录体量棘轮阻断 (%d文件/%d行 > 存量上限 %d文件/%d行): %s", cur.Files, cur.Lines, fileLimit, lineLimit, dir),
				Remediation: "存量超限目录仅允许净减（delta <= 0）；新代码请落入独立子包或先拆解旧模块后再执行 `arch tighten-ratchet`。",
			})
		}
	}
	return out
}

func effectiveLimit(base int, allowances map[string]int, key string) int {
	limit := base
	if allow, ok := allowances[key]; ok && allow > limit {
		limit = allow
	}
	return limit
}

func maxInt(a, b int) int {
	if b > a {
		return b
	}
	return a
}

func tightenIntMap(existing, current map[string]int) map[string]int {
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

// SnapshotQualityBaseline 生成当前仓库全维度质量基线快照（供初始化或首次引入新维度时使用）。
func SnapshotQualityBaseline(repoRoot string) (QualityBaselineConfig, error) {
	goScan := ScanGoQuality(filepath.Join(repoRoot, "backend"), DefaultMaxGoFuncLines, DefaultMaxGoNesting)
	tsRep, err := ScanWebQuality(repoRoot, DefaultMaxWebComponentLines, DefaultMaxWebFuncLines, DefaultMaxWebNesting)
	if err != nil {
		return QualityBaselineConfig{}, err
	}
	pkgBudgets := ScanPackageBudgets(repoRoot, DefaultMaxPkgFiles, DefaultMaxPkgLines)
	return QualityBaselineConfig{
		MaxGoFuncLines:             DefaultMaxGoFuncLines,
		MaxWebComponentLines:       DefaultMaxWebComponentLines,
		MaxWebFuncLines:            DefaultMaxWebFuncLines,
		MaxGoNesting:               DefaultMaxGoNesting,
		MaxWebNesting:              DefaultMaxWebNesting,
		MaxPkgFiles:                DefaultMaxPkgFiles,
		MaxPkgLines:                DefaultMaxPkgLines,
		GoFuncLineAllowances:       goScan.LongFuncs,
		GoNestingAllowances:        goScan.DeepNesting,
		WebComponentLineAllowances: tsRep.Components,
		WebFuncLineAllowances:      tsRep.Functions,
		WebNestingAllowances:       tsRep.Nesting,
		WebAsUnknownAllowances:     tsRep.AsUnknown,
		PkgBudgetAllowances:        pkgBudgets,
	}, nil
}

// TightenAllRatchets 单向收紧 .arch-quality-baseline.json 与 .arch-line-baseline.json（只减不增，绝不将新越线项写入豁免）。
func TightenAllRatchets(repoRoot string) (QualityBaselineConfig, int, error) {
	current, err := SnapshotQualityBaseline(repoRoot)
	if err != nil {
		return QualityBaselineConfig{}, 0, err
	}
	next := current
	if existing, ok := LoadQualityBaseline(repoRoot); ok {
		next = mergeTightenedQualityBaseline(existing, current)
	}
	if err := writeJSONBaseline(filepath.Join(repoRoot, QualityBaselineFileName), next); err != nil {
		return QualityBaselineConfig{}, 0, err
	}
	remainingLegacyWeb, err := tightenLineBaseline(repoRoot)
	if err != nil {
		return QualityBaselineConfig{}, 0, err
	}
	return next, remainingLegacyWeb, nil
}

func mergeTightenedQualityBaseline(existing, current QualityBaselineConfig) QualityBaselineConfig {
	next := QualityBaselineConfig{
		MaxGoFuncLines:             existing.MaxGoFuncLines,
		MaxWebComponentLines:       existing.MaxWebComponentLines,
		MaxWebFuncLines:            existing.MaxWebFuncLines,
		MaxGoNesting:               existing.MaxGoNesting,
		MaxWebNesting:              existing.MaxWebNesting,
		MaxPkgFiles:                existing.MaxPkgFiles,
		MaxPkgLines:                existing.MaxPkgLines,
		GoFuncLineAllowances:       tightenIntMap(existing.GoFuncLineAllowances, current.GoFuncLineAllowances),
		GoNestingAllowances:        tightenIntMap(existing.GoNestingAllowances, current.GoNestingAllowances),
		WebComponentLineAllowances: tightenIntMap(existing.WebComponentLineAllowances, current.WebComponentLineAllowances),
		WebFuncLineAllowances:      tightenIntMap(existing.WebFuncLineAllowances, current.WebFuncLineAllowances),
		WebNestingAllowances:       tightenIntMap(existing.WebNestingAllowances, current.WebNestingAllowances),
		WebAsUnknownAllowances:     tightenIntMap(existing.WebAsUnknownAllowances, current.WebAsUnknownAllowances),
		PkgBudgetAllowances:        TightenPkgBudgetMap(existing.PkgBudgetAllowances, current.PkgBudgetAllowances),
	}
	if existing.MaxWebFuncLines <= 0 {
		next.MaxWebFuncLines = current.MaxWebFuncLines
		next.WebFuncLineAllowances = current.WebFuncLineAllowances
	}
	if existing.MaxGoNesting <= 0 {
		next.MaxGoNesting = current.MaxGoNesting
		next.GoNestingAllowances = current.GoNestingAllowances
	}
	if existing.MaxWebNesting <= 0 {
		next.MaxWebNesting = current.MaxWebNesting
		next.WebNestingAllowances = current.WebNestingAllowances
	}
	if existing.MaxPkgFiles <= 0 && existing.MaxPkgLines <= 0 {
		next.MaxPkgFiles = current.MaxPkgFiles
		next.MaxPkgLines = current.MaxPkgLines
		next.PkgBudgetAllowances = current.PkgBudgetAllowances
	}
	return next
}

func tightenLineBaseline(repoRoot string) (int, error) {
	existing, ok := LoadLineBaseline(repoRoot)
	if !ok {
		return 0, nil
	}
	current := scanWebLongFiles(repoRoot, existing.MaxWebLines)
	next := LineBaselineConfig{
		MaxWebLines:      existing.MaxWebLines,
		LegacyAllowances: tightenIntMap(existing.LegacyAllowances, current),
	}
	if err := writeJSONBaseline(filepath.Join(repoRoot, LineBaselineFileName), next); err != nil {
		return 0, err
	}
	return len(next.LegacyAllowances), nil
}

func scanWebLongFiles(repoRoot string, maxLines int) map[string]int {
	found := make(map[string]int)
	packagesRoot := filepath.Join(repoRoot, "web", "packages")
	if _, err := os.Stat(packagesRoot); err != nil {
		return found
	}
	_ = filepath.WalkDir(packagesRoot, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			switch d.Name() {
			case ".tsbuild", "dist", "node_modules", "__tests__", "generated":
				return filepath.SkipDir
			}
			return nil
		}
		if !isProdBudgetFile(d.Name(), false) {
			return nil
		}
		slashFull := filepath.ToSlash(p)
		if strings.HasSuffix(slashFull, "/RpcContractMap.ts") || strings.HasSuffix(slashFull, "/OperationTraceKeys.ts") {
			return nil
		}
		raw, readErr := os.ReadFile(p)
		if readErr != nil {
			return nil
		}
		lines := report.CountPhysicalLines(raw)
		if lines > maxLines {
			rel, _ := filepath.Rel(repoRoot, p)
			found[filepath.ToSlash(rel)] = lines
		}
		return nil
	})
	return found
}

func writeJSONBaseline(outPath string, payload any) error {
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化基线失败: %w", err)
	}
	raw = append(raw, '\n')
	if err := os.WriteFile(outPath, raw, 0o644); err != nil {
		return fmt.Errorf("写入基线 %s 失败: %w", filepath.Base(outPath), err)
	}
	return nil
}
