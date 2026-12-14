package audit

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"mote/backend/internal/cli/arch/quality"
	"mote/backend/internal/cli/arch/report"
)

// Options 控制原生只读架构热点体检的扫描窗口与展示数量。
type Options struct {
	Days       int  `json:"days"`
	MaxCommits int  `json:"maxCommits"`
	Top        int  `json:"top"`
	JSON       bool `json:"json"`
}

// Hotspot 描述 Git 高频变更 × 体量 × 深嵌套的综合风险热点文件。
type Hotspot struct {
	Path             string  `json:"path"`
	Lines            int     `json:"lines"`
	Churn            int     `json:"churn"`
	MaxNesting       int     `json:"maxNesting"`
	HardNestingCount int     `json:"hardNestingCount"`
	RiskScore        float64 `json:"riskScore"`
}

// DirStat 描述目录体量（用于膨胀包与垃圾袋目录诊断）。
type DirStat struct {
	Dir   string `json:"dir"`
	Files int    `json:"files"`
	Lines int    `json:"lines"`
}

// BaselineDebtSummary 汇总当前棘轮基线中尚待清零的存量技术债数量。
type BaselineDebtSummary struct {
	GoLongFuncs     int `json:"goLongFuncs"`
	GoDeepNesting   int `json:"goDeepNesting"`
	WebLongComps    int `json:"webLongComponents"`
	WebLongFuncs    int `json:"webLongFuncs"`
	WebDeepNesting  int `json:"webDeepNesting"`
	WebAsUnknown    int `json:"webAsUnknown"`
	OverBudgetPkgs  int `json:"overBudgetPkgs"`
	WebLegacyFiles  int `json:"webLegacyFiles"`
}

// Summary 为体检报告顶层摘要。
type Summary struct {
	GitAvailable       bool                `json:"gitAvailable"`
	ProdFileCount      int                 `json:"prodFileCount"`
	ProdLines          int                 `json:"prodLines"`
	HotspotCount       int                 `json:"hotspotCount"`
	OverBudgetPkgCount int                 `json:"overBudgetPkgCount"`
	DumpingGroundCount int                 `json:"dumpingGroundCount"`
	WebCycleCount      int                 `json:"webCycleCount"`
	HardNestingCount   int                 `json:"hardNestingCount"`
	BaselineDebt       BaselineDebtSummary `json:"baselineDebt"`
}

// Report 为 `mote-cli arch audit` 的只读诊断报告。
type Report struct {
	Options        Options                  `json:"options"`
	Summary        Summary                  `json:"summary"`
	Hotspots       []Hotspot                `json:"hotspots"`
	DumpingGrounds []DirStat                `json:"dumpingGrounds"`
	PkgViolations  []DirStat                `json:"pkgViolations"`
	WebCycles      []quality.WebImportCycle `json:"webCycles"`
	DeepNesting    []quality.NestingEntry   `json:"deepNesting"`
}

var dumpingGroundNames = map[string]bool{
	"utils": true, "util": true, "helpers": true, "helper": true, "common": true, "misc": true,
}

func normalizeOptions(opts Options) Options {
	if opts.Days <= 0 {
		opts.Days = 90
	}
	if opts.MaxCommits <= 0 {
		opts.MaxCommits = 400
	}
	if opts.Top <= 0 {
		opts.Top = 10
	}
	return opts
}

// Analyze 执行纯只读双栈架构热点、深嵌套、循环依赖、垃圾袋目录与基线债诊断。
func Analyze(repoRoot string, opts Options) Report {
	opts = normalizeOptions(opts)
	prodFiles, totalLines := collectProdFileLines(repoRoot)
	gitOK, churnByRel := collectGitChurn(repoRoot, opts.Days, opts.MaxCommits)

	goScan := quality.ScanGoQuality(filepath.Join(repoRoot, "backend"), quality.DefaultMaxGoFuncLines, quality.DefaultMaxGoNesting)
	tsRep, tsErr := quality.ScanWebQuality(repoRoot, quality.DefaultMaxWebComponentLines, quality.DefaultMaxWebFuncLines, quality.DefaultMaxWebNesting)
	if tsErr != nil {
		tsRep = quality.TSQualityReport{}
	}

	allNesting := mergeNestingWatch(goScan.NestingWatch, tsRep.NestingWatch)
	hardNestCount := len(goScan.DeepNesting) + len(tsRep.Nesting)
	hotspots := buildHotspots(prodFiles, allNesting, churnByRel, opts.Top)
	allBudgets := quality.ScanAllDirectoryBudgets(repoRoot)
	pkgViolations, dumpingGrounds := classifyDirectoryRisks(allBudgets)
	debt := loadBaselineDebtSummary(repoRoot)

	topNest := allNesting
	if len(topNest) > opts.Top {
		topNest = topNest[:opts.Top]
	}
	return Report{
		Options: opts,
		Summary: Summary{
			GitAvailable:       gitOK,
			ProdFileCount:      len(prodFiles),
			ProdLines:          totalLines,
			HotspotCount:       len(hotspots),
			OverBudgetPkgCount: len(pkgViolations),
			DumpingGroundCount: len(dumpingGrounds),
			WebCycleCount:      len(tsRep.Cycles),
			HardNestingCount:   hardNestCount,
			BaselineDebt:       debt,
		},
		Hotspots:       hotspots,
		DumpingGrounds: dumpingGrounds,
		PkgViolations:  pkgViolations,
		WebCycles:      tsRep.Cycles,
		DeepNesting:    topNest,
	}
}

// RunAudit 运行原生只读体检并输出人类摘要或 JSON（纯诊断模式，始终返回 0）。
func RunAudit(repoRoot string, opts Options) int {
	rep := Analyze(repoRoot, opts)
	if rep.Options.JSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(rep)
		return 0
	}
	printHumanReport(rep)
	return 0
}

func collectProdFileLines(repoRoot string) (map[string]int, int) {
	files := make(map[string]int)
	total := 0
	walk := func(subRoot string, isGo bool) {
		abs := filepath.Join(repoRoot, filepath.FromSlash(subRoot))
		if _, err := os.Stat(abs); err != nil {
			return
		}
		_ = filepath.WalkDir(abs, func(p string, d os.DirEntry, err error) error {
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
			if !isAuditProdFile(d.Name(), isGo) {
				return nil
			}
			raw, readErr := os.ReadFile(p)
			if readErr != nil {
				return nil
			}
			rel, relErr := filepath.Rel(repoRoot, p)
			if relErr != nil {
				return nil
			}
			lines := report.CountPhysicalLines(raw)
			files[filepath.ToSlash(rel)] = lines
			total += lines
			return nil
		})
	}
	walk("backend/internal", true)
	walk("backend/cmd", true)
	walk("web/packages", false)
	return files, total
}

func isAuditProdFile(name string, isGo bool) bool {
	if isGo {
		return strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go")
	}
	if !(strings.HasSuffix(name, ".ts") || strings.HasSuffix(name, ".tsx")) || strings.HasSuffix(name, ".d.ts") {
		return false
	}
	return !strings.HasSuffix(name, ".test.ts") && !strings.HasSuffix(name, ".test.tsx") &&
		!strings.HasSuffix(name, ".spec.ts") && !strings.HasSuffix(name, ".spec.tsx")
}

func collectGitChurn(repoRoot string, days, maxCommits int) (bool, map[string]int) {
	cmd := exec.Command("git", "log", fmt.Sprintf("--since=%d.days", days), "-n", fmt.Sprintf("%d", maxCommits), "--name-only", "--pretty=format:")
	cmd.Dir = repoRoot
	out, err := cmd.Output()
	if err != nil {
		return false, map[string]int{}
	}
	churn := make(map[string]int)
	for _, rawLine := range strings.Split(string(out), "\n") {
		line := strings.TrimSpace(strings.ReplaceAll(rawLine, "\\", "/"))
		if line != "" {
			churn[line]++
		}
	}
	return true, churn
}

func mergeNestingWatch(goList, webList []quality.NestingEntry) []quality.NestingEntry {
	merged := make([]quality.NestingEntry, 0, len(goList)+len(webList))
	merged = append(merged, goList...)
	merged = append(merged, webList...)
	sort.Slice(merged, func(i, j int) bool {
		if merged[i].Depth != merged[j].Depth {
			return merged[i].Depth > merged[j].Depth
		}
		if merged[i].Lines != merged[j].Lines {
			return merged[i].Lines > merged[j].Lines
		}
		return merged[i].Key < merged[j].Key
	})
	return merged
}

func buildHotspots(prodFiles map[string]int, nesting []quality.NestingEntry, churn map[string]int, top int) []Hotspot {
	type nestInfo struct {
		maxDepth  int
		hardCount int
	}
	nestByFile := make(map[string]nestInfo)
	for _, n := range nesting {
		cur := nestByFile[n.File]
		if n.Depth > cur.maxDepth {
			cur.maxDepth = n.Depth
		}
		if n.Depth > quality.DefaultMaxGoNesting {
			cur.hardCount++
		}
		nestByFile[n.File] = cur
	}
	var out []Hotspot
	for rel, lines := range prodFiles {
		c := churn[rel]
		ni := nestByFile[rel]
		if c < 2 && lines <= 450 && ni.hardCount == 0 {
			continue
		}
		sizeFactor := math.Max(1, math.Ceil(float64(lines)/100.0))
		churnFactor := math.Max(1, float64(c))
		score := math.Round(churnFactor*sizeFactor*(1.0+float64(ni.hardCount)*0.5)*10.0) / 10.0
		out = append(out, Hotspot{
			Path:             rel,
			Lines:            lines,
			Churn:            c,
			MaxNesting:       ni.maxDepth,
			HardNestingCount: ni.hardCount,
			RiskScore:        score,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].RiskScore != out[j].RiskScore {
			return out[i].RiskScore > out[j].RiskScore
		}
		if out[i].Lines != out[j].Lines {
			return out[i].Lines > out[j].Lines
		}
		return out[i].Path < out[j].Path
	})
	if len(out) > top {
		out = out[:top]
	}
	return out
}

func classifyDirectoryRisks(all map[string]quality.PkgBudget) (pkgViolations, dumpingGrounds []DirStat) {
	for dir, b := range all {
		if b.Files > quality.DefaultMaxPkgFiles || b.Lines > quality.DefaultMaxPkgLines {
			pkgViolations = append(pkgViolations, DirStat{Dir: dir, Files: b.Files, Lines: b.Lines})
		}
		base := strings.ToLower(filepath.Base(dir))
		if dumpingGroundNames[base] && (b.Files >= 5 || b.Lines >= 600) {
			dumpingGrounds = append(dumpingGrounds, DirStat{Dir: dir, Files: b.Files, Lines: b.Lines})
		}
	}
	sortDirStats := func(list []DirStat) {
		sort.Slice(list, func(i, j int) bool {
			if list[i].Lines != list[j].Lines {
				return list[i].Lines > list[j].Lines
			}
			if list[i].Files != list[j].Files {
				return list[i].Files > list[j].Files
			}
			return list[i].Dir < list[j].Dir
		})
	}
	sortDirStats(pkgViolations)
	sortDirStats(dumpingGrounds)
	return pkgViolations, dumpingGrounds
}

func loadBaselineDebtSummary(repoRoot string) BaselineDebtSummary {
	var s BaselineDebtSummary
	if q, ok := quality.LoadQualityBaseline(repoRoot); ok {
		s.GoLongFuncs = len(q.GoFuncLineAllowances)
		s.GoDeepNesting = len(q.GoNestingAllowances)
		s.WebLongComps = len(q.WebComponentLineAllowances)
		s.WebLongFuncs = len(q.WebFuncLineAllowances)
		s.WebDeepNesting = len(q.WebNestingAllowances)
		s.WebAsUnknown = len(q.WebAsUnknownAllowances)
		s.OverBudgetPkgs = len(q.PkgBudgetAllowances)
	}
	if l, ok := quality.LoadLineBaseline(repoRoot); ok {
		s.WebLegacyFiles = len(l.LegacyAllowances)
	}
	return s
}

func printHumanReport(rep Report) {
	s := rep.Summary
	win := "不可用（降级静态画像）"
	if s.GitAvailable {
		win = fmt.Sprintf("近 %d 天", rep.Options.Days)
	}
	fmt.Println("=== Mote 原生架构热点与腐化体检报告（只读诊断） ===")
	fmt.Printf("生产源码: %d 文件 (%d 行) | Git 窗口: %s\n", s.ProdFileCount, s.ProdLines, win)
	fmt.Printf("风险摘要: 热点 %d | 膨胀包 %d | 垃圾袋目录 %d | Web循环依赖 %d | 深嵌套(>4层) %d\n",
		s.HotspotCount, s.OverBudgetPkgCount, s.DumpingGroundCount, s.WebCycleCount, s.HardNestingCount)
	d := s.BaselineDebt
	fmt.Printf("基线存量债: Go长函数=%d | Go深嵌套=%d | Web长组件=%d | Web长函数=%d | Web深嵌套=%d | Web强转=%d | 超限目录=%d | Web超限文件=%d\n",
		d.GoLongFuncs, d.GoDeepNesting, d.WebLongComps, d.WebLongFuncs, d.WebDeepNesting, d.WebAsUnknown, d.OverBudgetPkgs, d.WebLegacyFiles)

	if len(rep.Hotspots) > 0 {
		fmt.Printf("\n[高变更 × 高体量风险热点 Top %d]\n", len(rep.Hotspots))
		for _, h := range rep.Hotspots {
			nestTag := ""
			if h.MaxNesting > 0 {
				nestTag = fmt.Sprintf(" | 嵌套 %d 层", h.MaxNesting)
			}
			fmt.Printf("  - 风险分 %5.1f | 变更 %2d 次 | %4d 行%s  %s\n", h.RiskScore, h.Churn, h.Lines, nestTag, h.Path)
		}
	}
	if len(rep.DumpingGrounds) > 0 {
		fmt.Println("\n[疑似垃圾袋目录 (utils/helpers/common)]")
		for _, dg := range rep.DumpingGrounds {
			fmt.Printf("  - %3d 文件 | %5d 行  %s\n", dg.Files, dg.Lines, dg.Dir)
		}
	}
	if len(rep.PkgViolations) > 0 {
		limit := len(rep.PkgViolations)
		if limit > rep.Options.Top {
			limit = rep.Options.Top
		}
		fmt.Printf("\n[膨胀目录/包 Top %d / 共 %d]\n", limit, len(rep.PkgViolations))
		for _, p := range rep.PkgViolations[:limit] {
			fmt.Printf("  - %3d 文件 | %5d 行  %s\n", p.Files, p.Lines, p.Dir)
		}
	}
	if len(rep.WebCycles) > 0 {
		fmt.Printf("\n[Web 文件级运行时循环依赖 (%d 组)]\n", len(rep.WebCycles))
		for _, c := range rep.WebCycles {
			fmt.Printf("  - %s:%d  %s\n", c.EntryFile, c.Line, strings.Join(c.Nodes, " -> "))
		}
	}
	if len(rep.DeepNesting) > 0 {
		fmt.Printf("\n[高控制流嵌套函数 Top %d (>=4层)]\n", len(rep.DeepNesting))
		for _, n := range rep.DeepNesting {
			fmt.Printf("  - %2d 层 (%3d 行)  %s:%d  (%s)\n", n.Depth, n.Lines, n.File, n.Line, n.Name)
		}
	}
	fmt.Println("\n[园丁清淤建议]")
	fmt.Println("  1. 优先聚焦 Top 3 高风险热点，逐域做「深浅模块与删除测试」诊断；")
	fmt.Println("  2. 拆解完成后立即执行 `go -C backend run ./cmd/mote-cli arch tighten-ratchet` 焊死清债成果。")
}
