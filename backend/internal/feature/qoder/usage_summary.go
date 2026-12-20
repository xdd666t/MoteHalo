package qoder

import (
	"context"
	"encoding/json"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/usage"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/feature/qoder/codec"
)

func qoderPriorBudgetUsd(planTag string) float64 {
	p := strings.ToUpper(strings.TrimSpace(planTag))
	switch {
	case strings.Contains(p, "ULTRA") || strings.Contains(p, "MAX"):
		return 150.0
	case strings.Contains(p, "ENTERPRISE") || strings.Contains(p, "TEAM"):
		return 120.0
	case strings.Contains(p, "PRO"):
		return 60.0
	default:
		return 15.0
	}
}

func qoderTierPoolKey(channel, tier string) string {
	t := strings.ToUpper(strings.TrimSpace(tier))
	if t == "" {
		t = "FREE"
	}
	return PlatformID + "::" + NormalizeChannel(channel) + "::" + t + "::monthly"
}

func qoderBucketInput(ch, key, tier, pricingMode string, remFrac, usedCr, totCr float64, resetAt int64) usage.QuotaBucketInput {
	return usage.QuotaBucketInput{
		HistoryID: "qoder::" + NormalizeChannel(ch) + "::" + key, Platform: PlatformID, AccountKey: key, Tier: tier,
		PricingMode: pricingMode, TierPoolKey: qoderTierPoolKey(ch, tier), BucketKey: "qoder:cycle", PoolKey: "qoder",
		Period: "monthly", Label: i18n.T("qoder.bucketCycleEstimate"), RemainingFraction: remFrac, CreditsUsed: usedCr, CreditsTotal: totCr,
		ResetTimeMs: resetAt, WindowMs: usage.DefaultMonthSpanMs, PriorBudgetUsd: qoderPriorBudgetUsd(tier),
	}
}

func qoderResolveCycleCredits(q *Quota, ledger *usage.CreditsLedger, key string, win usage.DateWindow, st usage.WindowAggregateStats, nowMs int64) (usedCr, totCr, remFrac, rawUsed, rawTot float64, hasLedger bool) {
	var ledgerDelta float64
	var ledgerFirstTs int64
	if ledger != nil {
		ledgerDelta, ledgerFirstTs, hasLedger = ledger.WindowStats(key, win.StartMs, nowMs)
	}
	usedCr, totCr, remFrac, rawUsed, rawTot = codec.ResolveCycleCredits(q, ledgerDelta, ledgerFirstTs, hasLedger, st.RequestCount > 0 || st.CostUsd > 0, st.FirstEventMs, nowMs)
	return usedCr, totCr, remFrac, rawUsed, rawTot, hasLedger
}

func (p *Plugin) BuildAccountUsageSummary(_ context.Context, acc spi.StoredAccount, events []spi.UsageEvent, rates []spi.PricingRate, pricingMode string, nowMs int64) spi.AccountUsageSummary {
	key, pl, q := p.UsageAccountKey(acc), decodePayload(acc), decodeQuota(acc)
	tier := spi.NonEmptyOr(pl.PlanType, "FREE")
	var resetMs int64
	if q != nil {
		tier, resetMs = spi.NonEmptyOr(q.PlanTag, tier), q.ExpiresAt
	}
	win := usage.ResolveResetWindow(resetMs, usage.DefaultMonthSpanMs, nowMs, q != nil && q.RemainingPercent >= 100, acc.LastRefreshedAt)
	st := usage.AggregateEventsForAccount(events, key, win.StartMs, nowMs, rates, pricingMode, nil)
	usedCr, totCr, remFrac, rawUsed, rawTot, hasLedger := qoderResolveCycleCredits(q, p.ledger, key, win, st, nowMs)
	if p.ledger != nil && !hasLedger && rawTot > 0 {
		p.ledger.EnsureBaseline(usage.CreditSnapshotInput{
			Platform: PlatformID, AccountID: acc.ID, AccountKey: key, AccountLabel: spi.NonEmptyOr(acc.Identity, pl.DisplayName),
			CreditsUsed: rawUsed, CreditsTotal: rawTot, RemainingPercent: int(math.Round(remFrac * 100)), ResetAtMs: resetMs,
		}, nowMs)
	}
	sum := spi.AccountUsageSummary{
		AccountID: acc.ID, AccountKey: key, Email: spi.NonEmptyOr(acc.Identity, pl.DisplayName),
		Tier: strings.ToUpper(tier), WindowStatus: win.Status, WindowStartMs: win.StartMs, WindowResetMs: win.ResetMs,
		RequestCount: st.RequestCount, SuccessCount: st.SuccessCount, ErrorCount: st.ErrorCount,
		TotalTokens: st.TotalTokens, InputTokens: st.InputTokens, CacheReadTokens: st.CacheReadTokens, OutputTokens: st.OutputTokens,
		CacheHitPercent: st.CacheHitPercent, CostUsd: st.CostUsd, ObservedCostUsd: st.CostUsd, EstimatedTotalCostUsd: st.CostUsd,
		CacheSavingsUsd: st.CacheSavingsUsd, MetricMode: "usd_budget", PeriodLabel: i18n.T("qoder.labelCycle"), SyncStatus: "ready",
		PredictionSource: "prior", PredictionConfidence: "prior",
	}
	if p.calibrator != nil {
		in := qoderBucketInput(pl.Channel, key, tier, pricingMode, remFrac, usedCr, totCr, resetMs)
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
		u, t := math.Round(usedCr*100)/100, math.Round(totCr*100)/100
		sum.CreditsUsed, sum.CreditsTotal = &u, &t
		if p.ledger != nil {
			if burn, days, ok := p.ledger.BurnStats(key, u, math.Max(0, t-u), resetMs, nowMs); ok {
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
	q := decodeQuota(acc)
	if q == nil || !q.HasUsage {
		return
	}
	nowMs, pl, key := time.Now().UnixMilli(), decodePayload(acc), p.UsageAccountKey(acc)
	win := usage.ResolveResetWindow(q.ExpiresAt, usage.DefaultMonthSpanMs, nowMs, q.RemainingPercent >= 100, acc.LastRefreshedAt)
	_, _, initRemFrac, rawUsed, rawTot, _ := qoderResolveCycleCredits(q, nil, key, win, usage.WindowAggregateStats{}, nowMs)
	if rawTot > 0 && p.ledger != nil {
		p.ledger.Observe(usage.CreditSnapshotInput{
			Platform: PlatformID, AccountID: acc.ID, AccountKey: key, AccountLabel: spi.NonEmptyOr(acc.Identity, pl.DisplayName),
			CreditsUsed: rawUsed, CreditsTotal: rawTot, RemainingPercent: int(math.Round(initRemFrac * 100)), ResetAtMs: q.ExpiresAt,
		}, nowMs)
	}
	if p.calibrator == nil || p.scanner == nil {
		return
	}
	res, _ := p.ScanOrFetchEvents(ctx, spi.UsageScanReq{})
	pricingMode := "standard"
	if p.svc.Store != nil {
		pricingMode = spi.ResolvePlatformPricingMode(p.svc.Store.GetGlobalSettings(ctx), PlatformID)
	}
	st := usage.AggregateEventsForAccount(res.Events, key, win.StartMs, nowMs, p.PricingRates(), pricingMode, nil)
	tier := spi.NonEmptyOr(q.PlanTag, spi.NonEmptyOr(pl.PlanType, "FREE"))
	usedCr, totCr, remFrac, _, _, _ := qoderResolveCycleCredits(q, p.ledger, key, win, st, nowMs)
	p.calibrator.ObserveAndEstimate(qoderBucketInput(pl.Channel, key, tier, pricingMode, remFrac, usedCr, totCr, q.ExpiresAt), st.CostUsd, st.TotalTokens, st.RequestCount, st.UnpricedCount, nowMs)
}

func (p *Plugin) ProbeLocalUsageSources(ctx context.Context) spi.UsageSourceProbe {
	probe := spi.UsageSourceProbe{SourceLabel: i18n.T("qoder.probeSourceLabel")}
	if p.svc.Host == nil {
		return probe
	}
	for _, src := range p.usageSources() {
		if src.DBPath != "" {
			if st, err := os.Stat(src.DBPath); err == nil && !st.IsDir() {
				probe.CandidateFiles++
				probe.HasLocalData = true
				probe.TotalBytes += st.Size()
				if ms := st.ModTime().UnixMilli(); ms > probe.NewestFileMs {
					probe.NewestFileMs = ms
				}
			}
		}
		if src.CLIDir != "" {
			_ = filepath.WalkDir(src.CLIDir, func(path string, d fs.DirEntry, err error) error {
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
	}
	return probe
}

func (p *Plugin) ReconstructHistoricalAttribution(_ context.Context, accs []spi.StoredAccount, activeID string, _ []spi.UsageEvent) spi.UsageAttributionReport {
	var rep spi.UsageAttributionReport
	if activeID == "" || p.svc.Events == nil || p.svc.Host == nil {
		return rep
	}
	nowMs := time.Now().UnixMilli()
	for _, a := range accs {
		if a.ID != activeID {
			continue
		}
		ch := NormalizeChannel(decodePayload(a).Channel)
		key := p.UsageAccountKey(a)
		authDir := p.cliDir(ch)
		if st, err := os.Stat(authDir); err == nil {
			if ms := st.ModTime().UnixMilli(); ms > 0 && ms <= nowMs {
				rep.CredMtimeAnchors = 1
				p.svc.Events.RecordUsageTimelineHints(ch, []spi.UsageTimelineHint{
					{AccountKey: key, SinceMs: ms, Source: "cred_mtime"},
				})
			}
		}
		break
	}
	return rep
}

func (p *Plugin) RebuildUsageCalibration(_ context.Context, accs []spi.StoredAccount, events []spi.UsageEvent, rates []spi.PricingRate, pricingMode string, nowMs int64) int {
	if p.calibrator == nil {
		return 0
	}
	calibrated := 0
	for _, acc := range accs {
		q := decodeQuota(acc)
		if q == nil || !q.HasUsage {
			continue
		}
		pl := decodePayload(acc)
		key := p.UsageAccountKey(acc)
		tier := spi.NonEmptyOr(q.PlanTag, spi.NonEmptyOr(pl.PlanType, "FREE"))
		win := usage.ResolveResetWindow(q.ExpiresAt, usage.DefaultMonthSpanMs, nowMs, q.RemainingPercent >= 100, acc.LastRefreshedAt)
		curSt := usage.AggregateEventsForAccount(events, key, win.StartMs, nowMs, rates, pricingMode, nil)
		usedCr, totCr, remFrac, _, _, _ := qoderResolveCycleCredits(q, p.ledger, key, win, curSt, nowMs)
		in := qoderBucketInput(pl.Channel, key, tier, pricingMode, remFrac, usedCr, totCr, q.ExpiresAt)
		est := p.calibrator.ReevaluateCycleCheckpoints(in, func(sMs, eMs int64) (float64, int64, int, int) {
			st := usage.AggregateEventsForAccount(events, key, sMs, eMs, rates, pricingMode, nil)
			return st.CostUsd, st.TotalTokens, st.RequestCount, st.UnpricedCount
		}, nowMs)
		if est.Source == "calibrated" || est.Source == "ewma" || est.Source == "tier_pool" || est.Source == "credit_rate" {
			calibrated++
		}
	}
	return calibrated
}

func (p *Plugin) ExportUsageCalibrationBundle() spi.PortableCalibrationBundle {
	if p.calibrator == nil {
		return spi.PortableCalibrationBundle{}
	}
	return p.calibrator.ExportPortableBundle(PlatformID)
}

func (p *Plugin) ImportUsageCalibrationBundle(bundle spi.PortableCalibrationBundle, mode string) int {
	if p.calibrator == nil {
		return 0
	}
	return p.calibrator.ImportPortableBundle(bundle, mode)
}

func (p *Plugin) GetWeeklyBudgetHistory(accountKey string) spi.WeeklyBudgetHistoryResult {
	if p.calibrator == nil {
		return spi.WeeklyBudgetHistoryResult{Platform: PlatformID, AccountKey: spi.NonEmptyOr(accountKey, "all")}
	}
	return p.calibrator.GetWeeklyBudgetHistory(PlatformID, accountKey)
}

func (p *Plugin) ResetAccountCalibration(accountKey string) int {
	if p.calibrator == nil {
		return 0
	}
	return p.calibrator.ResetAccountCalibration(PlatformID, accountKey)
}

func (p *Plugin) CreditsLedger(_ context.Context, accountKey string) []spi.CreditsDeltaEntry {
	if p.ledger == nil {
		return nil
	}
	return p.ledger.Query(accountKey, 0, 0)
}
func (p *Plugin) SmartRefreshTelemetry() *spi.SmartRefreshStatus                    { return nil }
