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

	"motehalo/backend/internal/cli/arch/quality"
	"motehalo/backend/internal/cli/arch/report"
	"motehalo/backend/internal/core/i18n"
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

// QualityGateSummary 汇总当前零豁免质量硬门禁各维度的实时越线数。
type QualityGateSummary struct {
	GoLongFuncs    int `json:"goLongFuncs"`
	GoDeepNesting  int `json:"goDeepNesting"`
	WebLongComps   int `json:"webLongComponents"`
	WebLongFuncs   int `json:"webLongFuncs"`
	WebDeepNesting int `json:"webDeepNesting"`
	WebAsUnknown   int `json:"webAsUnknown"`
	OverBudgetPkgs int `json:"overBudgetPkgs"`
}

// Summary 为体检报告顶层摘要。
type Summary struct {
	GitAvailable       bool               `json:"gitAvailable"`
	ProdFileCount      int                `json:"prodFileCount"`
	ProdLines          int                `json:"prodLines"`
	HotspotCount       int                `json:"hotspotCount"`
	OverBudgetPkgCount int                `json:"overBudgetPkgCount"`
	DumpingGroundCount int                `json:"dumpingGroundCount"`
	WebCycleCount      int                `json:"webCycleCount"`
	HardNestingCount   int                `json:"hardNestingCount"`
	QualityGates       QualityGateSummary `json:"qualityGates"`
}

// Report 为 `motehalo-cli arch audit` 的只读诊断报告。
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
	gateSummary := QualityGateSummary{
		GoLongFuncs:    len(goScan.LongFuncs),
		GoDeepNesting:  len(goScan.DeepNesting),
		WebLongComps:   len(tsRep.Components),
		WebLongFuncs:   len(tsRep.Functions),
		WebDeepNesting: len(tsRep.Nesting),
		WebAsUnknown:   len(tsRep.AsUnknown),
		OverBudgetPkgs: len(pkgViolations),
	}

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
			QualityGates:       gateSummary,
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

func printHumanReport(rep Report) {
	s := rep.Summary
	win := i18n.T("cliArch.audit.gitUnavailable")
	if s.GitAvailable {
		win = i18n.T("cliArch.audit.recentDays", rep.Options.Days)
	}
	fmt.Println(i18n.T("cliArch.audit.title"))
	fmt.Print(i18n.T("cliArch.audit.sourceSummary", s.ProdFileCount, s.ProdLines, win))
	fmt.Print(i18n.T("cliArch.audit.riskSummary",
		s.HotspotCount, s.OverBudgetPkgCount, s.DumpingGroundCount, s.WebCycleCount, s.HardNestingCount))
	g := s.QualityGates
	fmt.Print(i18n.T("cliArch.audit.gateSummary",
		g.GoLongFuncs, g.GoDeepNesting, g.WebLongComps, g.WebLongFuncs, g.WebDeepNesting, g.WebAsUnknown, g.OverBudgetPkgs))

	if len(rep.Hotspots) > 0 {
		fmt.Print(i18n.T("cliArch.audit.hotspotsHeader", len(rep.Hotspots)))
		for _, h := range rep.Hotspots {
			nestTag := ""
			if h.MaxNesting > 0 {
				nestTag = i18n.T("cliArch.audit.nestingSuffix", h.MaxNesting)
			}
			fmt.Print(i18n.T("cliArch.audit.hotspotRow", h.RiskScore, h.Churn, h.Lines, nestTag, h.Path))
		}
	}
	if len(rep.DumpingGrounds) > 0 {
		fmt.Println(i18n.T("cliArch.audit.dumpDirsHeader"))
		for _, dg := range rep.DumpingGrounds {
			fmt.Print(i18n.T("cliArch.audit.dirRow", dg.Files, dg.Lines, dg.Dir))
		}
	}
	if len(rep.PkgViolations) > 0 {
		limit := len(rep.PkgViolations)
		if limit > rep.Options.Top {
			limit = rep.Options.Top
		}
		fmt.Print(i18n.T("cliArch.audit.bloatedDirsHeader", limit, len(rep.PkgViolations)))
		for _, p := range rep.PkgViolations[:limit] {
			fmt.Print(i18n.T("cliArch.audit.dirRow", p.Files, p.Lines, p.Dir))
		}
	}
	if len(rep.WebCycles) > 0 {
		fmt.Print(i18n.T("cliArch.audit.webCyclesHeader", len(rep.WebCycles)))
		for _, c := range rep.WebCycles {
			fmt.Printf("  - %s:%d  %s\n", c.EntryFile, c.Line, strings.Join(c.Nodes, " -> "))
		}
	}
	if len(rep.DeepNesting) > 0 {
		fmt.Print(i18n.T("cliArch.audit.deepNestingHeader", len(rep.DeepNesting)))
		for _, n := range rep.DeepNesting {
			fmt.Print(i18n.T("cliArch.audit.deepNestingRow", n.Depth, n.Lines, n.File, n.Line, n.Name))
		}
	}
	fmt.Println(i18n.T("cliArch.audit.gardenerHeader"))
	fmt.Println(i18n.T("cliArch.audit.gardenerTip1"))
	fmt.Println(i18n.T("cliArch.audit.gardenerTip2"))
}
