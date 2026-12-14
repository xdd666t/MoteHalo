package workbuddy

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/ai/usage"
	"mote/backend/internal/core/persistence"
)

var (
	reWBLogTS    = regexp.MustCompile(`(20\d{2}-\d{2}-\d{2}[T ]\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:?\d{2})?)`)
	reWBLogModel = regexp.MustCompile(`(?i)(?:model["'=:\s]+)([a-z0-9._-]+)`)
)

type wbFileCacheEntry struct {
	Stamp  string           `json:"stamp"`
	Events []spi.UsageEvent `json:"events"`
}

type wbUsageScanner struct {
	mu       sync.Mutex
	ioMu     sync.Mutex
	cacheDir string
	loaded   bool
	files    map[string]wbFileCacheEntry
	lastScan int64
	cached   []spi.UsageEvent
	found    bool
}

func newWBUsageScanner(cacheDir string) *wbUsageScanner {
	return &wbUsageScanner{cacheDir: cacheDir, files: map[string]wbFileCacheEntry{}}
}

func (p *Plugin) UsageCapabilities() spi.UsageCapabilities {
	return spi.UsageCapabilities{
		Platform: PlatformID, Mode: "token_full", SourceKind: "local", SourceLabel: "WorkBuddy 本地 JSONL 与日志",
		HasCacheMetrics: true, HasLatencyMetrics: true, HasErrorEvents: true, HasBucketPrediction: true,
		HasPricingTable: true, CanManualSync: true,
		DataSourceHint: "增量解析 ~/.workbuddy/projects/**/*.jsonl 与本地 429 限频日志",
	}
}

func (p *Plugin) PricingRates() []spi.PricingRate { return usage.DefaultStandardLLMRates() }

func (p *Plugin) UsageAccountKey(acc spi.StoredAccount) string {
	pl := decodePayload(acc)
	return strings.ToLower(strings.TrimSpace(spi.NonEmptyOr(acc.Identity, spi.NonEmptyOr(pl.Nickname, pl.UID))))
}

func (p *Plugin) wbSourceDirs() (jsonlDirs, logDirs []string) {
	if p.svc.Host == nil {
		return nil, nil
	}
	home, appData := p.svc.Host.HomeDir(), p.svc.Host.AppDataDir()
	return []string{
			filepath.Join(home, ".workbuddy", "projects"),
			filepath.Join(home, ".workbuddy-ai", "projects"),
			filepath.Join(home, ".codebuddy", "projects"),
		}, []string{
			filepath.Join(home, ".workbuddy", "logs"),
			filepath.Join(home, ".workbuddy-ai", "logs"),
			filepath.Join(appData, "WorkBuddy", "logs"),
		}
}

func (p *Plugin) ScanOrFetchEvents(ctx context.Context, req spi.UsageScanReq) (spi.UsageScanResult, error) {
	if p.scanner == nil || p.svc.Host == nil {
		return spi.UsageScanResult{SyncStatus: "ok"}, nil
	}
	jsonlDirs, logDirs := p.wbSourceDirs()
	events, found := p.scanner.scan(jsonlDirs, logDirs, req.ForceReparseAll || req.BypassThrottle)
	singleFallback := ""
	if p.svc.Store != nil {
		if accs, err := p.svc.Store.ListAccounts(ctx); err == nil && len(accs) == 1 {
			singleFallback = p.UsageAccountKey(accs[0])
		}
	}
	var manualMap map[string]string
	var lookupTimeline func(int64) string
	if p.svc.Events != nil {
		manualMap = p.svc.Events.ListManualAttributions(PlatformID)
		lookupTimeline = p.svc.Events.LookupUsageTimelineBatch(PlatformID)
	}
	for i := range events {
		if events[i].AccountEmail == "" {
			if len(manualMap) > 0 {
				if manual := manualMap[events[i].ConversationID]; manual != "" {
					events[i].AccountEmail = manual
				}
			}
			if events[i].AccountEmail == "" && lookupTimeline != nil {
				events[i].AccountEmail = lookupTimeline(events[i].TimestampMs)
			}
			if events[i].AccountEmail == "" && singleFallback != "" {
				events[i].AccountEmail = singleFallback
			}
		}
	}
	return spi.UsageScanResult{Events: events, FoundLocal: found, SyncStatus: "ok"}, nil
}

func (s *wbUsageScanner) scan(jsonlDirs, logDirs []string, force bool) ([]spi.UsageEvent, bool) {
	s.mu.Lock()
	if !s.loaded && s.cacheDir != "" {
		s.loaded = true
		if raw, err := os.ReadFile(filepath.Join(s.cacheDir, "wb_usage_cache_v1.json")); err == nil {
			_ = json.Unmarshal(raw, &s.files)
		}
	}
	nowMs := time.Now().UnixMilli()
	if !force && s.lastScan > 0 && nowMs-s.lastScan < 15000 && s.cached != nil {
		cp := append([]spi.UsageEvent(nil), s.cached...)
		f := s.found
		s.mu.Unlock()
		return cp, f
	}
	s.mu.Unlock()

	type wbCand struct {
		path  string
		key   string
		stamp string
		isLog bool
	}
	cands := make([]wbCand, 0, 32)
	active := map[string]bool{}
	found := false
	walk := func(dirs []string, isLog bool) {
		for _, dir := range dirs {
			_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return nil
				}
				low := strings.ToLower(d.Name())
				if isLog && !strings.HasSuffix(low, ".log") && !strings.HasSuffix(low, ".txt") {
					return nil
				}
				if !isLog && !strings.HasSuffix(low, ".jsonl") {
					return nil
				}
				if !isLog {
					found = true
				}
				key := strings.ToLower(filepath.ToSlash(path))
				if isLog {
					key = "log:" + key
				}
				active[key] = true
				st, sErr := d.Info()
				if sErr != nil {
					return nil
				}
				stamp := fmt.Sprintf("%d:%d", st.ModTime().UnixMilli(), st.Size())
				cands = append(cands, wbCand{path: path, key: key, stamp: stamp, isLog: isLog})
				return nil
			})
		}
	}
	walk(jsonlDirs, false)
	walk(logDirs, true)

	s.mu.Lock()
	cachedHits := make(map[string][]spi.UsageEvent, len(cands))
	toParse := make([]wbCand, 0, 8)
	for _, c := range cands {
		if ent, ok := s.files[c.key]; !force && ok && ent.Stamp == c.stamp {
			cachedHits[c.key] = ent.Events
		} else {
			toParse = append(toParse, c)
		}
	}
	s.mu.Unlock()

	parsed := make([][]spi.UsageEvent, len(toParse))
	if len(toParse) > 0 {
		workers := min(len(toParse), max(2, min(runtime.NumCPU(), 6)))
		ch := make(chan int, len(toParse))
		for i := range toParse {
			ch <- i
		}
		close(ch)
		var wg sync.WaitGroup
		wg.Add(workers)
		for w := 0; w < workers; w++ {
			go func() {
				defer wg.Done()
				for i := range ch {
					if toParse[i].isLog {
						parsed[i] = parseWBRateLimitLog(toParse[i].path)
					} else {
						parsed[i] = parseWBJSONL(toParse[i].path)
					}
				}
			}()
		}
		wg.Wait()
	}

	s.mu.Lock()
	changed := len(toParse) > 0
	for i, c := range toParse {
		s.files[c.key] = wbFileCacheEntry{Stamp: c.stamp, Events: parsed[i]}
		cachedHits[c.key] = parsed[i]
	}
	for k := range s.files {
		if !active[k] {
			delete(s.files, k)
			changed = true
		}
	}
	unique := map[string]spi.UsageEvent{}
	for _, c := range cands {
		for _, ev := range cachedHits[c.key] {
			unique[ev.ID] = ev
		}
	}
	all := make([]spi.UsageEvent, 0, len(unique))
	for _, ev := range unique {
		all = append(all, ev)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].TimestampMs > all[j].TimestampMs })
	var snap map[string]wbFileCacheEntry
	if changed && s.cacheDir != "" {
		snap = make(map[string]wbFileCacheEntry, len(s.files))
		for k, v := range s.files {
			snap[k] = v
		}
	}
	s.cached, s.found, s.lastScan = all, found, nowMs
	s.mu.Unlock()

	if snap != nil {
		s.ioMu.Lock()
		_ = os.MkdirAll(s.cacheDir, 0o700)
		if b, err := json.Marshal(snap); err == nil {
			_ = persistence.AtomicWriteFile(filepath.Join(s.cacheDir, "wb_usage_cache_v1.json"), b, 0o600)
		}
		s.ioMu.Unlock()
	}
	return append([]spi.UsageEvent(nil), all...), found
}

func parseWBJSONL(path string) []spi.UsageEvent {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	convID := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	proj := filepath.Base(filepath.Dir(path))
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	var out []spi.UsageEvent
	seen := map[string]bool{}
	lineNo := 0
	for sc.Scan() {
		lineNo++
		trimmed := bytes.TrimSpace(sc.Bytes())
		if len(trimmed) == 0 || trimmed[0] != '{' {
			continue
		}
		var doc map[string]any
		if json.Unmarshal(trimmed, &doc) != nil {
			continue
		}
		u, _ := doc["usage"].(map[string]any)
		if u == nil {
			if msg, ok := doc["message"].(map[string]any); ok {
				u, _ = msg["usage"].(map[string]any)
			}
		}
		if u == nil {
			continue
		}
		inRaw, _ := parseJSONFloat(u, "input_tokens", "prompt_tokens")
		cRead, _ := parseJSONFloat(u, "cache_read_input_tokens", "cached_tokens")
		cCreate, _ := parseJSONFloat(u, "cache_creation_input_tokens")
		outRaw, _ := parseJSONFloat(u, "output_tokens", "completion_tokens")
		inTok, crTok, outTok := max(int64(0), int64(inRaw+cCreate)), max(int64(0), int64(cRead)), max(int64(0), int64(outRaw))
		if inTok == 0 && crTok == 0 && outTok == 0 {
			continue
		}
		msgID := hostenv.FirstString(doc, "requestId", "uuid")
		if msg, ok := doc["message"].(map[string]any); ok {
			msgID = spi.NonEmptyOr(hostenv.FirstString(msg, "id"), msgID)
		}
		if msgID != "" {
			if seen[msgID] {
				continue
			}
			seen[msgID] = true
		}
		tsMs := hostenv.ParseTimestampMs(doc["timestamp"])
		if tsMs <= 0 {
			tsMs = time.Now().UnixMilli()
		}
		modelName := hostenv.FirstString(doc, "model", "modelId")
		if msg, ok := doc["message"].(map[string]any); ok {
			modelName = spi.NonEmptyOr(hostenv.FirstString(msg, "model"), modelName)
		}
		var hitPct *float64
		if tot := inTok + crTok; tot > 0 {
			v := math.Round((float64(crTok)/float64(tot)*100)*10) / 10
			hitPct = &v
		}
		out = append(out, spi.UsageEvent{
			ID: fmt.Sprintf("wb:%s:%s", convID, spi.NonEmptyOr(msgID, strconv.Itoa(lineNo))),
			ConversationID: convID, StepIndex: lineNo, ProjectName: proj, TimestampMs: tsMs,
			Model: spi.NonEmptyOr(modelName, "auto"), InputTokens: inTok, CacheReadTokens: crTok, OutputTokens: outTok,
			CacheHitPercent: hitPct, Status: "success",
		})
	}
	return out
}

func parseWBRateLimitLog(path string) []spi.UsageEvent {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	if len(raw) > 2*1024*1024 {
		raw = raw[len(raw)-2*1024*1024:]
	}
	var out []spi.UsageEvent
	base := filepath.Base(path)
	for i, line := range strings.Split(string(raw), "\n") {
		low := strings.ToLower(line)
		if !strings.Contains(low, "429") && !strings.Contains(low, "rate limit") && !strings.Contains(low, "too many requests") {
			continue
		}
		m := reWBLogTS.FindStringSubmatch(line)
		if len(m) != 2 {
			continue
		}
		tsMs := parseWBDateMs(m[1])
		if tsMs <= 0 {
			continue
		}
		modelName := "workbuddy"
		if mm := reWBLogModel.FindStringSubmatch(line); len(mm) == 2 {
			modelName = mm[1]
		}
		msg := strings.TrimSpace(line)
		if len(msg) > 260 {
			msg = msg[:260] + "..."
		}
		out = append(out, spi.UsageEvent{
			ID: fmt.Sprintf("wb:log:%s:%d:%d", base, tsMs, i+1), ConversationID: "log:" + base,
			StepIndex: i + 1, TimestampMs: tsMs, Model: modelName, Kind: "rate_limit", Status: "error", Error: msg,
		})
	}
	return out
}

func workBuddyPriorBudgetUsd(planBadge string) float64 {
	p := strings.ToUpper(strings.TrimSpace(planBadge))
	switch {
	case strings.Contains(p, "ENTERPRISE") || strings.Contains(p, "FLAGSHIP"):
		return 120.0
	case strings.Contains(p, "PRO"):
		return 45.0
	default:
		return 15.0
	}
}

func workBuddyTierPoolKey(planBadge string) string {
	t := strings.ToUpper(strings.TrimSpace(planBadge))
	if t == "" {
		t = "FREE"
	}
	return PlatformID + "::" + t + "::monthly"
}

func (p *Plugin) BuildAccountUsageSummary(_ context.Context, acc spi.StoredAccount, events []spi.UsageEvent, rates []spi.PricingRate, pricingMode string, nowMs int64) spi.AccountUsageSummary {
	key := p.UsageAccountKey(acc)
	pl := decodePayload(acc)
	q := decodeQuota(acc)
	tier := "FREE"
	var usedCr, totCr float64
	var resetAt int64
	if q != nil {
		tier = spi.NonEmptyOr(q.PlanBadge, tier)
		resetAt = q.NextExpiryAt
		for _, g := range q.Groups {
			if !g.Unlimited {
				usedCr += g.Used
				totCr += g.Total
			}
		}
	}
	remFrac := 1.0
	if totCr > 0 {
		remFrac = math.Max(0, math.Min(1, (totCr-usedCr)/totCr))
	}
	win := usage.ResolveResetWindow(resetAt, usage.DefaultMonthSpanMs, nowMs, remFrac >= 0.999, acc.LastRefreshedAt)
	st := usage.AggregateEventsForAccount(events, key, win.StartMs, nowMs, rates, pricingMode, nil)
	foundJSONL := false
	if p.scanner != nil {
		p.scanner.mu.Lock()
		foundJSONL = p.scanner.found
		p.scanner.mu.Unlock()
	}
	syncStatus, syncHint := "ready", ""
	if !foundJSONL && st.TotalTokens == 0 {
		syncStatus = "no_local_logs"
		syncHint = "未在本机检测到含 usage 的 WorkBuddy JSONL 会话日志，当前展示积分包已耗汇总"
	}
	sum := spi.AccountUsageSummary{
		AccountID: acc.ID, AccountKey: key, Email: spi.NonEmptyOr(pl.Nickname, spi.NonEmptyOr(acc.Identity, pl.UID)),
		Tier: strings.ToUpper(tier), WindowStatus: win.Status, WindowStartMs: win.StartMs, WindowResetMs: win.ResetMs,
		RequestCount: st.RequestCount, SuccessCount: st.SuccessCount, ErrorCount: st.ErrorCount,
		TotalTokens: st.TotalTokens, InputTokens: st.InputTokens, CacheReadTokens: st.CacheReadTokens, OutputTokens: st.OutputTokens,
		CacheHitPercent: st.CacheHitPercent, CostUsd: st.CostUsd, ObservedCostUsd: st.CostUsd, EstimatedTotalCostUsd: st.CostUsd,
		CacheSavingsUsd: st.CacheSavingsUsd,
		MetricMode: "usd_budget", PeriodLabel: "周期", SyncStatus: syncStatus, SyncHint: syncHint,
		PredictionSource: "prior", PredictionConfidence: "prior",
	}
	if p.calibrator != nil {
		in := usage.QuotaBucketInput{
			HistoryID: "workbuddy::" + key + "::cycle", Platform: PlatformID, AccountKey: key, Tier: tier, PricingMode: pricingMode,
			TierPoolKey: workBuddyTierPoolKey(tier), BucketKey: "workbuddy:cycle", PoolKey: "workbuddy",
			Period: "monthly", Label: "WorkBuddy · 积分包折算", RemainingFraction: remFrac,
			ResetTimeMs: resetAt, WindowMs: usage.DefaultMonthSpanMs, PriorBudgetUsd: workBuddyPriorBudgetUsd(tier),
		}
		est := p.calibrator.EstimateOnly(in, st.CostUsd, st.TotalTokens, st.RequestCount, st.UnpricedCount, nowMs)
		sum.PredictedWeeklyUsd, sum.RemainingWeeklyUsd = est.PredictedTotalUsd, est.RemainingUsd
		sum.PredictionSource, sum.PredictionConfidence = est.Source, est.Confidence
		sum.Buckets = []spi.BucketEstimate{est}
		if est.EstimatedGapCostUsd > 0 {
			sum.EstimatedGapCostUsd = est.EstimatedGapCostUsd
			sum.EstimatedTotalCostUsd = math.Round((st.CostUsd+est.EstimatedGapCostUsd)*100) / 100
			if sum.EstimatedTotalCostUsd > 0 {
				sum.GapRatioPct = math.Round((est.EstimatedGapCostUsd/sum.EstimatedTotalCostUsd*100)*10) / 10
			}
		}
		sum.HasRemoteGap = est.HasRemoteGap || est.EstimatedGapCostUsd > 0
	}
	if totCr > 0 {
		u, tot := math.Round(usedCr*100)/100, math.Round(totCr*100)/100
		sum.CreditsUsed, sum.CreditsTotal = &u, &tot
	}
	return sum
}

func (p *Plugin) OnQuotaUpdated(ctx context.Context, acc spi.StoredAccount, _ json.RawMessage, _ int64) {
	if p.calibrator == nil || p.scanner == nil || p.svc.Host == nil {
		return
	}
	q := decodeQuota(acc)
	if q == nil {
		return
	}
	var usedCr, totCr float64
	for _, g := range q.Groups {
		if !g.Unlimited {
			usedCr += g.Used
			totCr += g.Total
		}
	}
	if totCr <= 0 {
		return
	}
	nowMs := time.Now().UnixMilli()
	res, _ := p.ScanOrFetchEvents(ctx, spi.UsageScanReq{})
	key := p.UsageAccountKey(acc)
	remFrac := math.Max(0, math.Min(1, (totCr-usedCr)/totCr))
	win := usage.ResolveResetWindow(q.NextExpiryAt, usage.DefaultMonthSpanMs, nowMs, remFrac >= 0.999, acc.LastRefreshedAt)
	pricingMode := "standard"
	if p.svc.Store != nil {
		pricingMode = spi.ResolvePlatformPricingMode(p.svc.Store.GetGlobalSettings(ctx), PlatformID)
	}
	st := usage.AggregateEventsForAccount(res.Events, key, win.StartMs, nowMs, p.PricingRates(), pricingMode, nil)
	p.calibrator.ObserveAndEstimate(usage.QuotaBucketInput{
		HistoryID: "workbuddy::" + key + "::cycle", Platform: PlatformID, AccountKey: key, Tier: q.PlanBadge, PricingMode: pricingMode,
		TierPoolKey: workBuddyTierPoolKey(q.PlanBadge), BucketKey: "workbuddy:cycle", PoolKey: "workbuddy",
		Period: "monthly", Label: "WorkBuddy · 积分包折算", RemainingFraction: remFrac,
		ResetTimeMs: q.NextExpiryAt, WindowMs: usage.DefaultMonthSpanMs, PriorBudgetUsd: workBuddyPriorBudgetUsd(q.PlanBadge),
	}, st.CostUsd, st.TotalTokens, st.RequestCount, st.UnpricedCount, nowMs)
}

func (p *Plugin) ProbeLocalUsageSources(ctx context.Context) spi.UsageSourceProbe {
	probe := spi.UsageSourceProbe{SourceLabel: "WorkBuddy 本地 JSONL"}
	jsonlDirs, _ := p.wbSourceDirs()
	for _, dir := range jsonlDirs {
		_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if ctx != nil && ctx.Err() != nil {
				return fs.SkipAll
			}
			if err != nil || d.IsDir() || !strings.HasSuffix(strings.ToLower(d.Name()), ".jsonl") {
				return nil
			}
			probe.CandidateFiles++
			probe.HasLocalData = true
			if info, iErr := d.Info(); iErr == nil {
				probe.TotalBytes += info.Size()
				if ms := info.ModTime().UnixMilli(); ms > probe.NewestFileMs {
					probe.NewestFileMs = ms
				}
			}
			return nil
		})
	}
	return probe
}

func (p *Plugin) ReconstructHistoricalAttribution(_ context.Context, _ []spi.StoredAccount, _ string, _ []spi.UsageEvent) spi.UsageAttributionReport {
	return spi.UsageAttributionReport{}
}

func (p *Plugin) RebuildUsageCalibration(_ context.Context, accs []spi.StoredAccount, events []spi.UsageEvent, rates []spi.PricingRate, pricingMode string, nowMs int64) int {
	if p.calibrator == nil {
		return 0
	}
	calibrated := 0
	for _, acc := range accs {
		q := decodeQuota(acc)
		if q == nil {
			continue
		}
		var usedCr, totCr float64
		for _, g := range q.Groups {
			if !g.Unlimited {
				usedCr += g.Used
				totCr += g.Total
			}
		}
		if totCr <= 0 {
			continue
		}
		key := p.UsageAccountKey(acc)
		remFrac := math.Max(0, math.Min(1, (totCr-usedCr)/totCr))
		in := usage.QuotaBucketInput{
			HistoryID: "workbuddy::" + key + "::cycle", Platform: PlatformID, AccountKey: key, Tier: q.PlanBadge, PricingMode: pricingMode,
			TierPoolKey: workBuddyTierPoolKey(q.PlanBadge), BucketKey: "workbuddy:cycle", PoolKey: "workbuddy", Period: "monthly",
			Label: "WorkBuddy · 积分包折算", RemainingFraction: remFrac, ResetTimeMs: q.NextExpiryAt, WindowMs: usage.DefaultMonthSpanMs,
			PriorBudgetUsd: workBuddyPriorBudgetUsd(q.PlanBadge),
		}
		est := p.calibrator.ReevaluateCycleCheckpoints(in, func(sMs, eMs int64) (float64, int64, int, int) {
			st := usage.AggregateEventsForAccount(events, key, sMs, eMs, rates, pricingMode, nil)
			return st.CostUsd, st.TotalTokens, st.RequestCount, st.UnpricedCount
		}, nowMs)
		if est.Source == "calibrated" || est.Source == "ewma" || est.Source == "tier_pool" {
			calibrated++
		}
	}
	return calibrated
}

func (p *Plugin) ExportUsageCalibrationBundle() spi.PortableCalibrationBundle {
	if p.calibrator == nil { return spi.PortableCalibrationBundle{} }
	return p.calibrator.ExportPortableBundle(PlatformID)
}
func (p *Plugin) ImportUsageCalibrationBundle(b spi.PortableCalibrationBundle, mode string) int {
	if p.calibrator == nil { return 0 }
	return p.calibrator.ImportPortableBundle(b, mode)
}
func (p *Plugin) GetWeeklyBudgetHistory(k string) spi.WeeklyBudgetHistoryResult {
	if p.calibrator == nil { return spi.WeeklyBudgetHistoryResult{Platform: PlatformID, AccountKey: spi.NonEmptyOr(k, "all")} }
	return p.calibrator.GetWeeklyBudgetHistory(PlatformID, k)
}
func (p *Plugin) ResetAccountCalibration(k string) int {
	if p.calibrator == nil { return 0 }
	return p.calibrator.ResetAccountCalibration(PlatformID, k)
}
func (p *Plugin) CreditsLedger(_ context.Context, _ string) []spi.CreditsDeltaEntry { return nil }
func (p *Plugin) SmartRefreshTelemetry() *spi.SmartRefreshStatus                    { return nil }
