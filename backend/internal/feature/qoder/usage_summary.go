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

	"mote/backend/internal/ai/spi"
	"mote/backend/internal/ai/usage"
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

func (p *Plugin) BuildAccountUsageSummary(_ context.Context, acc spi.StoredAccount, events []spi.UsageEvent, rates []spi.PricingRate, pricingMode string, nowMs int64) spi.AccountUsageSummary {
	key := p.UsageAccountKey(acc)
	pl := decodePayload(acc)
	q := decodeQuota(acc)
	tier := spi.NonEmptyOr(pl.PlanType, "FREE")
	var resetAt int64
	remFrac := 1.0
	if q != nil {
		tier = spi.NonEmptyOr(q.PlanTag, tier)
		resetAt = q.ExpiresAt
		if q.HasUsage {
			remFrac = math.Max(0, math.Min(1, float64(q.RemainingPercent)/100.0))
		}
	}
	win := usage.ResolveResetWindow(resetAt, usage.DefaultMonthSpanMs, nowMs, q != nil && q.RemainingPercent >= 100, acc.LastRefreshedAt)
	st := usage.AggregateEventsForAccount(events, key, win.StartMs, nowMs, rates, pricingMode, nil)
	sum := spi.AccountUsageSummary{
		AccountID: acc.ID, AccountKey: key, Email: spi.NonEmptyOr(acc.Identity, pl.DisplayName),
		Tier: strings.ToUpper(tier), WindowStatus: win.Status, WindowStartMs: win.StartMs, WindowResetMs: win.ResetMs,
		RequestCount: st.RequestCount, SuccessCount: st.SuccessCount, ErrorCount: st.ErrorCount,
		TotalTokens: st.TotalTokens, InputTokens: st.InputTokens, CacheReadTokens: st.CacheReadTokens, OutputTokens: st.OutputTokens,
		CacheHitPercent: st.CacheHitPercent, CostUsd: st.CostUsd, ObservedCostUsd: st.CostUsd, EstimatedTotalCostUsd: st.CostUsd,
		CacheSavingsUsd: st.CacheSavingsUsd,
		MetricMode: "usd_budget", PeriodLabel: "周期", SyncStatus: "ready",
		PredictionSource: "prior", PredictionConfidence: "prior",
	}
	if p.calibrator != nil {
		est := p.calibrator.EstimateOnly(usage.QuotaBucketInput{
			HistoryID:   "qoder::" + NormalizeChannel(pl.Channel) + "::" + key,
			Platform:    PlatformID, AccountKey: key, Tier: tier, PricingMode: pricingMode,
			TierPoolKey: qoderTierPoolKey(pl.Channel, tier),
			BucketKey:   "qoder:cycle", PoolKey: "qoder", Period: "monthly",
			Label: "Qoder · 周期套餐折算", RemainingFraction: remFrac, ResetTimeMs: resetAt,
			WindowMs: usage.DefaultMonthSpanMs, PriorBudgetUsd: qoderPriorBudgetUsd(tier),
		}, st.CostUsd, st.TotalTokens, st.RequestCount, st.UnpricedCount, nowMs)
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
	if q != nil && q.UserQuota.Present && q.UserQuota.Total > 0 {
		u, t := q.UserQuota.Used, q.UserQuota.Total
		sum.CreditsUsed, sum.CreditsTotal = &u, &t
	}
	return sum
}

func (p *Plugin) OnQuotaUpdated(ctx context.Context, acc spi.StoredAccount, _ json.RawMessage, _ int64) {
	if p.calibrator == nil || p.scanner == nil {
		return
	}
	q := decodeQuota(acc)
	if q == nil || !q.HasUsage {
		return
	}
	nowMs := time.Now().UnixMilli()
	pl := decodePayload(acc)
	res, _ := p.ScanOrFetchEvents(ctx, spi.UsageScanReq{})
	key := p.UsageAccountKey(acc)
	win := usage.ResolveResetWindow(q.ExpiresAt, usage.DefaultMonthSpanMs, nowMs, q.RemainingPercent >= 100, acc.LastRefreshedAt)
	pricingMode := "standard"
	if p.svc.Store != nil {
		pricingMode = spi.ResolvePlatformPricingMode(p.svc.Store.GetGlobalSettings(ctx), PlatformID)
	}
	st := usage.AggregateEventsForAccount(res.Events, key, win.StartMs, nowMs, p.PricingRates(), pricingMode, nil)
	tier := spi.NonEmptyOr(q.PlanTag, spi.NonEmptyOr(pl.PlanType, "FREE"))
	p.calibrator.ObserveAndEstimate(usage.QuotaBucketInput{
		HistoryID:   "qoder::" + NormalizeChannel(pl.Channel) + "::" + key,
		Platform:    PlatformID, AccountKey: key, Tier: tier, PricingMode: pricingMode,
		TierPoolKey: qoderTierPoolKey(pl.Channel, tier),
		BucketKey:   "qoder:cycle", PoolKey: "qoder", Period: "monthly",
		Label: "Qoder · 周期套餐折算", RemainingFraction: math.Max(0, math.Min(1, float64(q.RemainingPercent)/100.0)),
		ResetTimeMs: q.ExpiresAt, WindowMs: usage.DefaultMonthSpanMs, PriorBudgetUsd: qoderPriorBudgetUsd(tier),
	}, st.CostUsd, st.TotalTokens, st.RequestCount, st.UnpricedCount, nowMs)
}

func (p *Plugin) ProbeLocalUsageSources(ctx context.Context) spi.UsageSourceProbe {
	probe := spi.UsageSourceProbe{SourceLabel: "Qoder 会话库与 CLI JSONL"}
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
		in := usage.QuotaBucketInput{
			HistoryID:         "qoder::" + NormalizeChannel(pl.Channel) + "::" + key,
			Platform:          PlatformID,
			AccountKey:        key,
			Tier:              tier,
			PricingMode:       pricingMode,
			TierPoolKey:       qoderTierPoolKey(pl.Channel, tier),
			BucketKey:         "qoder:cycle",
			PoolKey:           "qoder",
			Period:            "monthly",
			Label:             "Qoder · 周期套餐折算",
			RemainingFraction: math.Max(0, math.Min(1, float64(q.RemainingPercent)/100.0)),
			ResetTimeMs:       q.ExpiresAt,
			WindowMs:          usage.DefaultMonthSpanMs,
			PriorBudgetUsd:    qoderPriorBudgetUsd(tier),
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

func (p *Plugin) CreditsLedger(_ context.Context, _ string) []spi.CreditsDeltaEntry { return nil }
func (p *Plugin) SmartRefreshTelemetry() *spi.SmartRefreshStatus                    { return nil }
