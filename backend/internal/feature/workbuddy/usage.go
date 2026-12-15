package workbuddy

import (
	"context"
	"encoding/json"
	"math"
	"path/filepath"
	"strings"
	"time"

	"mote/backend/internal/ai/spi"
	"mote/backend/internal/ai/usage"
	"mote/backend/internal/feature/workbuddy/codec"
	"mote/backend/internal/feature/workbuddy/session"
)

func (p *Plugin) UsageCapabilities() spi.UsageCapabilities {
	return session.DefaultUsageCapabilities()
}

func (p *Plugin) PricingRates() []spi.PricingRate {
	return usage.MergePricingRates(session.DefaultPricingRates(), usage.DefaultStandardLLMRates())
}

func (p *Plugin) UsageAccountKey(acc spi.StoredAccount) string {
	pl := decodePayload(acc)
	return strings.ToLower(strings.TrimSpace(spi.NonEmptyOr(acc.Identity, spi.NonEmptyOr(pl.Nickname, pl.UID))))
}

func (p *Plugin) wbSourceDirs() (jsonlDirs, logDirs []string) {
	if p.svc.Host == nil {
		return nil, nil
	}
	return session.DefaultSourceDirs(p.svc.Host.HomeDir(), p.svc.Host.AppDataDir())
}

func (p *Plugin) wbBoundInstanceRoots(ctx context.Context) []session.BoundUsageRoot {
	if p.svc.Store == nil {
		return nil
	}
	insts, err := p.svc.Store.ListInstances(ctx)
	if err != nil || len(insts) == 0 {
		return nil
	}
	accs, _ := p.svc.Store.ListAccounts(ctx)
	accKeyByID := make(map[string]string, len(accs))
	for _, a := range accs {
		if k := p.UsageAccountKey(a); k != "" {
			accKeyByID[a.ID] = k
		}
	}
	seen := make(map[string]bool)
	var out []session.BoundUsageRoot
	for _, inst := range insts {
		prof := strings.TrimSpace(inst.ProfileDir)
		if prof == "" {
			continue
		}
		cl := filepath.Clean(prof)
		if lk := strings.ToLower(cl); seen[lk] {
			continue
		} else {
			seen[lk] = true
		}
		out = append(out, session.BoundUsageRoot{
			JSONLDirs:  []string{filepath.Join(cl, ".workbuddy", "projects"), filepath.Join(cl, ".workbuddy-ai", "projects")},
			LogDirs:    []string{filepath.Join(cl, ".workbuddy", "logs"), filepath.Join(cl, ".workbuddy-ai", "logs")},
			AccountKey: accKeyByID[strings.TrimSpace(inst.BindAccountID)],
		})
	}
	return out
}

func (p *Plugin) ScanOrFetchEvents(ctx context.Context, req spi.UsageScanReq) (spi.UsageScanResult, error) {
	if p.scanner == nil || p.svc.Host == nil {
		return spi.UsageScanResult{SyncStatus: "ok"}, nil
	}
	jsonlDirs, logDirs := p.wbSourceDirs()
	events, found := p.scanner.ScanWithBoundRoots(jsonlDirs, logDirs, p.wbBoundInstanceRoots(ctx), req.ForceReparseAll || req.BypassThrottle)
	singleFallback := ""
	if p.svc.Store != nil {
		if accs, err := p.svc.Store.ListAccounts(ctx); err == nil && len(accs) == 1 {
			singleFallback = p.UsageAccountKey(accs[0])
		}
	}
	var manualMap map[string]string
	var lookupTimeline func(int64) string
	if p.svc.Events != nil {
		manualMap, lookupTimeline = p.svc.Events.ListManualAttributions(PlatformID), p.svc.Events.LookupUsageTimelineBatch(PlatformID)
	}
	for i := range events {
		if events[i].AccountEmail != "" {
			continue
		}
		if manual := manualMap[events[i].ConversationID]; manual != "" {
			events[i].AccountEmail = manual
		} else if lookupTimeline != nil && lookupTimeline(events[i].TimestampMs) != "" {
			events[i].AccountEmail = lookupTimeline(events[i].TimestampMs)
		} else if singleFallback != "" {
			events[i].AccountEmail = singleFallback
		}
	}
	return spi.UsageScanResult{Events: events, FoundLocal: found, SyncStatus: "ok"}, nil
}

var (
	workBuddyPriorBudgetUsd = session.PriorBudgetUsd
	workBuddyTierPoolKey    = session.TierPoolKey
)

func wbLedgerPackages(pkgs []codec.RawCreditPkg) []usage.CreditPackageSnapshot {
	if len(pkgs) == 0 {
		return nil
	}
	out := make([]usage.CreditPackageSnapshot, len(pkgs))
	for i, pk := range pkgs {
		out[i] = usage.CreditPackageSnapshot{ID: pk.ID, Used: pk.Used, Total: pk.Total}
	}
	return out
}

func wbResolveCycleCredits(raw codec.RawCreditSnapshot, ledger *usage.CreditsLedger, key string, win usage.DateWindow, st usage.WindowAggregateStats, nowMs int64) (usedCr, totCr, remFrac float64, remPct int, hasLedger bool) {
	var ledgerDelta float64
	var ledgerFirstTs int64
	if ledger != nil {
		ledgerDelta, ledgerFirstTs, hasLedger = ledger.WindowStats(key, win.StartMs, nowMs)
	}
	usedCr, totCr, remFrac, remPct = codec.ResolveCycleCredits(raw, ledgerDelta, ledgerFirstTs, hasLedger, st.RequestCount > 0 || st.CostUsd > 0, st.FirstEventMs)
	return usedCr, totCr, remFrac, remPct, hasLedger
}

func wbLedgerInput(acc spi.StoredAccount, pl Payload, key string, raw codec.RawCreditSnapshot, usedCr, totCr float64, remPct int) usage.CreditSnapshotInput {
	return usage.CreditSnapshotInput{
		Platform: PlatformID, AccountID: acc.ID, AccountKey: key,
		AccountLabel: spi.NonEmptyOr(pl.Nickname, spi.NonEmptyOr(acc.Identity, pl.UID)),
		CreditsUsed: usedCr, CreditsTotal: totCr, RemainingPercent: remPct, ResetAtMs: raw.ResetAt, Packages: wbLedgerPackages(raw.Pkgs),
	}
}

func wbBucketInput(key, tier, pricingMode string, remFrac, usedCr, totCr float64, resetAt int64) usage.QuotaBucketInput {
	return usage.QuotaBucketInput{
		HistoryID: "workbuddy::" + key + "::cycle", Platform: PlatformID, AccountKey: key, Tier: tier, PricingMode: pricingMode,
		TierPoolKey: workBuddyTierPoolKey(tier), BucketKey: "workbuddy:cycle", PoolKey: "workbuddy", Period: "monthly",
		Label: "WorkBuddy · 积分包折算", RemainingFraction: remFrac, CreditsUsed: usedCr, CreditsTotal: totCr,
		ResetTimeMs: resetAt, WindowMs: usage.DefaultMonthSpanMs, PriorBudgetUsd: workBuddyPriorBudgetUsd(tier),
	}
}

func (p *Plugin) BuildAccountUsageSummary(_ context.Context, acc spi.StoredAccount, events []spi.UsageEvent, rates []spi.PricingRate, pricingMode string, nowMs int64) spi.AccountUsageSummary {
	key, pl, q := p.UsageAccountKey(acc), decodePayload(acc), decodeQuota(acc)
	tier := "FREE"
	if q != nil {
		tier = spi.NonEmptyOr(q.PlanBadge, tier)
	}
	raw := codec.ExtractRawCredits(q, nowMs)
	win := usage.ResolveResetWindow(raw.ResetAt, usage.DefaultMonthSpanMs, nowMs, raw.RawUsedCr <= 0, acc.LastRefreshedAt)
	st := usage.AggregateEventsForAccount(events, key, win.StartMs, nowMs, rates, pricingMode, nil)
	usedCr, totCr, remFrac, remPct, hasLedger := wbResolveCycleCredits(raw, p.ledger, key, win, st, nowMs)
	if p.ledger != nil && !hasLedger && raw.LeftCr+raw.RawUsedCr > 0 {
		p.ledger.EnsureBaseline(wbLedgerInput(acc, pl, key, raw, usedCr, totCr, remPct), nowMs)
	}
	syncStatus, syncHint := "ready", ""
	if !(p.scanner != nil && p.scanner.HasFoundLocal()) && st.TotalTokens == 0 {
		syncStatus, syncHint = "no_local_logs", "未在本机检测到含 usage 的 WorkBuddy JSONL 会话日志，当前展示积分包已耗汇总"
	}
	sum := spi.AccountUsageSummary{
		AccountID: acc.ID, AccountKey: key, Email: spi.NonEmptyOr(pl.Nickname, spi.NonEmptyOr(acc.Identity, pl.UID)),
		Tier: strings.ToUpper(tier), WindowStatus: win.Status, WindowStartMs: win.StartMs, WindowResetMs: win.ResetMs,
		RequestCount: st.RequestCount, SuccessCount: st.SuccessCount, ErrorCount: st.ErrorCount,
		TotalTokens: st.TotalTokens, InputTokens: st.InputTokens, CacheReadTokens: st.CacheReadTokens, OutputTokens: st.OutputTokens,
		CacheHitPercent: st.CacheHitPercent, CostUsd: st.CostUsd, ObservedCostUsd: st.CostUsd, EstimatedTotalCostUsd: st.CostUsd,
		CacheSavingsUsd: st.CacheSavingsUsd, MetricMode: "usd_budget", PeriodLabel: "周期",
		SyncStatus: syncStatus, SyncHint: syncHint, PredictionSource: "prior", PredictionConfidence: "prior",
	}
	if p.calibrator != nil {
		in := wbBucketInput(key, tier, pricingMode, remFrac, usedCr, totCr, raw.ResetAt)
		if totCr > 0 && usedCr > 0 && st.CostUsd > 0 && st.RequestCount >= 6 && st.UnpricedCount == 0 {
			p.calibrator.EnsureCreditRateSeeded(in, st.CostUsd, st.TotalTokens, st.RequestCount, st.UnpricedCount, nowMs)
		}
		est := p.calibrator.EstimateOnly(in, st.CostUsd, st.TotalTokens, st.RequestCount, st.UnpricedCount, nowMs)
		sum.PredictedWeeklyUsd, sum.RemainingWeeklyUsd = est.PredictedTotalUsd, est.RemainingUsd
		sum.PredictionSource, sum.PredictionConfidence = est.Source, est.Confidence
		sum.UsdPer100Credits, sum.CreditRateSource = est.UsdPer100Credits, est.CreditRateSource
		sum.CalibrationNote, sum.Buckets = usage.FormatBucketCalibrationNote(est), []spi.BucketEstimate{est}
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
		if p.ledger != nil {
			if burn, days, ok := p.ledger.BurnStats(key, u, math.Max(0, tot-u), raw.ResetAt, nowMs); ok {
				sum.DailyBurnCredits = &burn
				if days > 0 {
					sum.EstDaysLeft = &days
				}
			}
		}
	}
	return sum
}

func (p *Plugin) OnQuotaUpdated(ctx context.Context, acc spi.StoredAccount, _ json.RawMessage, _ int64) {
	if p.calibrator == nil && p.ledger == nil {
		return
	}
	nowMs := time.Now().UnixMilli()
	q := decodeQuota(acc)
	raw := codec.ExtractRawCredits(q, nowMs)
	if raw.LeftCr+raw.RawUsedCr <= 0 {
		return
	}
	pl, key := decodePayload(acc), p.UsageAccountKey(acc)
	if p.ledger != nil {
		rawTot := raw.LeftCr + raw.RawUsedCr
		rawPct := 100
		if rawTot > 0 {
			rawPct = int(math.Round(math.Max(0, math.Min(1, raw.LeftCr/rawTot)) * 100))
		}
		p.ledger.Observe(wbLedgerInput(acc, pl, key, raw, raw.RawUsedCr, rawTot, rawPct), nowMs)
	}
	if p.calibrator == nil || p.scanner == nil || p.svc.Host == nil {
		return
	}
	res, _ := p.ScanOrFetchEvents(ctx, spi.UsageScanReq{})
	win := usage.ResolveResetWindow(raw.ResetAt, usage.DefaultMonthSpanMs, nowMs, raw.RawUsedCr <= 0, acc.LastRefreshedAt)
	pricingMode := "standard"
	if p.svc.Store != nil {
		pricingMode = spi.ResolvePlatformPricingMode(p.svc.Store.GetGlobalSettings(ctx), PlatformID)
	}
	st := usage.AggregateEventsForAccount(res.Events, key, win.StartMs, nowMs, p.PricingRates(), pricingMode, nil)
	usedCr, totCr, remFrac, _, _ := wbResolveCycleCredits(raw, p.ledger, key, win, st, nowMs)
	if totCr <= 0 {
		return
	}
	p.calibrator.ObserveAndEstimate(wbBucketInput(key, q.PlanBadge, pricingMode, remFrac, usedCr, totCr, raw.ResetAt), st.CostUsd, st.TotalTokens, st.RequestCount, st.UnpricedCount, nowMs)
}

func (p *Plugin) ProbeLocalUsageSources(ctx context.Context) spi.UsageSourceProbe {
	jsonlDirs, _ := p.wbSourceDirs()
	for _, b := range p.wbBoundInstanceRoots(ctx) {
		jsonlDirs = append(jsonlDirs, b.JSONLDirs...)
	}
	return session.ProbeLocalUsageDirs(ctx, jsonlDirs)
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
		raw := codec.ExtractRawCredits(q, nowMs)
		if raw.LeftCr+raw.RawUsedCr <= 0 {
			continue
		}
		key := p.UsageAccountKey(acc)
		win := usage.ResolveResetWindow(raw.ResetAt, usage.DefaultMonthSpanMs, nowMs, raw.RawUsedCr <= 0, acc.LastRefreshedAt)
		st := usage.AggregateEventsForAccount(events, key, win.StartMs, nowMs, rates, pricingMode, nil)
		usedCr, totCr, remFrac, _, _ := wbResolveCycleCredits(raw, p.ledger, key, win, st, nowMs)
		if totCr <= 0 {
			continue
		}
		in := wbBucketInput(key, q.PlanBadge, pricingMode, remFrac, usedCr, totCr, raw.ResetAt)
		est := p.calibrator.ReevaluateCycleCheckpoints(in, func(sMs, eMs int64) (float64, int64, int, int) {
			cur := usage.AggregateEventsForAccount(events, key, sMs, eMs, rates, pricingMode, nil)
			return cur.CostUsd, cur.TotalTokens, cur.RequestCount, cur.UnpricedCount
		}, nowMs)
		if est.Source == "calibrated" || est.Source == "ewma" || est.Source == "tier_pool" || est.Source == "credit_rate" {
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
func (p *Plugin) CreditsLedger(_ context.Context, accountKey string) []spi.CreditsDeltaEntry {
	if p.ledger == nil {
		return nil
	}
	return p.ledger.Query(accountKey, 0, 0)
}
func (p *Plugin) SmartRefreshTelemetry() *spi.SmartRefreshStatus                    { return nil }
