package antigravity

import (
	"context"
	"math"
	"net/http"
	"strings"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/ai/usage"
)

const (
	agFiveHoursMs = 5 * 60 * 60 * 1000
	agSevenDaysMs = 7 * 24 * 60 * 60 * 1000
)

func (p *Plugin) UsageCapabilities() spi.UsageCapabilities {
	return spi.UsageCapabilities{
		Platform: PlatformID, Mode: "token_full", SourceKind: "local", SourceLabel: "Antigravity 会话库 (.db)",
		HasCacheMetrics: true, HasLatencyMetrics: true, HasErrorEvents: true, HasBucketPrediction: true,
		HasPricingTable: true, HasSmartRefresh: true, CanManualSync: true,
		DataSourceHint: "只读快照解析 ~/.gemini/antigravity/conversations/*.db（含 WAL）中的全量 Token、延迟与配额桶推算",
	}
}

func (p *Plugin) PricingRates() []spi.PricingRate {
	return usage.MergePricingRates(p.pricing.Rates(), usage.DefaultStandardLLMRates())
}

func (p *Plugin) RefreshPricing(ctx context.Context, client *http.Client) ([]spi.PricingRate, error) {
	if p.pricing == nil {
		return p.PricingRates(), nil
	}
	rates, err := p.pricing.Refresh(ctx, client)
	return usage.MergePricingRates(rates, usage.DefaultStandardLLMRates()), err
}

func (p *Plugin) PricingMeta() (checkedAt, source, status string) {
	return p.pricing.Meta()
}

func (p *Plugin) ResolvePricingModelKey(ev spi.UsageEvent) string {
	return resolveAGPricingKey(ev)
}

func (p *Plugin) UsageAccountKey(acc spi.StoredAccount) string {
	return strings.ToLower(strings.TrimSpace(acc.Identity))
}

func (p *Plugin) ScanOrFetchEvents(ctx context.Context, req spi.UsageScanReq) (spi.UsageScanResult, error) {
	if p.scanner == nil {
		return spi.UsageScanResult{SyncStatus: "ok"}, nil
	}
	events, found := p.scanner.ScanWithBoundDirs(ctx, req.BypassThrottle, req.ForceReparseAll, p.boundInstanceScanDirs(ctx))
	p.attribution(ctx).apply(events, false)
	return spi.UsageScanResult{Events: events, FoundLocal: found, SyncStatus: "ok"}, nil
}

type agAttribution struct {
	manual   map[string]string
	timeline func(int64) string
	fallback string
}

func (p *Plugin) attribution(ctx context.Context) agAttribution {
	var a agAttribution
	if p.svc.Store != nil {
		if accs, err := p.svc.Store.ListAccounts(ctx); err == nil && len(accs) == 1 {
			a.fallback = p.UsageAccountKey(accs[0])
		}
	}
	if p.svc.Events != nil {
		a.manual = p.svc.Events.ListManualAttributions(PlatformID)
		a.timeline = p.svc.Events.LookupUsageTimelineBatch(PlatformID)
	}
	return a
}

func (a agAttribution) atTime(ts int64) string {
	if a.timeline != nil {
		if key := a.timeline(ts); key != "" {
			return key
		}
	}
	return a.fallback
}

type agTimelineCheck struct {
	timestamp int64
	key       string
}

func (a agAttribution) apply(events []spi.UsageEvent, trackTimeline bool) []agTimelineCheck {
	var rows []agTimelineCheck
	for i := range events {
		ev := &events[i]
		if ev.AccountEmail != "" {
			continue
		}
		if key := a.manual[ev.ConversationID]; key != "" {
			ev.AccountEmail = key
			continue
		}
		ev.AccountEmail = a.atTime(ev.TimestampMs)
		if trackTimeline {
			rows = append(rows, agTimelineCheck{timestamp: ev.TimestampMs, key: ev.AccountEmail})
		}
	}
	return rows
}

func priorTierBudgetUsd(tier, period, pool string) float64 {
	norm := normalizeSubscriptionTier(tier)
	isWeekly := strings.EqualFold(period, "weekly")
	isClaude := strings.EqualFold(strings.TrimSpace(pool), "claude")
	switch norm {
	case "ULTRA LITE":
		if isClaude {
			if isWeekly {
				return 300
			}
			return 75
		}
		if isWeekly {
			return 600
		}
		return 150
	case "ULTRA":
		if isClaude {
			if isWeekly {
				return 1200
			}
			return 300
		}
		if isWeekly {
			return 2400
		}
		return 600
	case "PRO":
		if isClaude {
			if isWeekly {
				return 60
			}
			return 15
		}
		if isWeekly {
			return 120
		}
		return 30
	default:
		if isClaude {
			if isWeekly {
				return 15
			}
			return 4
		}
		if isWeekly {
			return 30
		}
		return 8
	}
}

func bucketPoolKey(group, key string) string {
	c := strings.ToLower(group + " " + key)
	if strings.Contains(c, "claude") || strings.Contains(c, "gpt") || strings.Contains(c, "3p") {
		return "claude"
	}
	if strings.Contains(c, "gemini") || strings.Contains(c, "carbon") {
		return "gemini"
	}
	return ""
}

func eventPoolKey(model string) string {
	l := strings.ToLower(strings.TrimSpace(model))
	if strings.Contains(l, "claude") || strings.Contains(l, "gpt") {
		return "claude"
	}
	if strings.Contains(l, "gemini") || strings.Contains(l, "orchestrator") {
		return "gemini"
	}
	return ""
}

func bucketFraction(b QuotaBucket) float64 {
	if b.RemainingFraction != nil {
		return math.Max(0, math.Min(1, *b.RemainingFraction))
	}
	return float64(hostenv.ClampQuotaInt(b.Percentage)) / 100.0
}

func (p *Plugin) BuildAccountUsageSummary(_ context.Context, acc spi.StoredAccount, events []spi.UsageEvent, rates []spi.PricingRate, pricingMode string, nowMs int64) spi.AccountUsageSummary {
	key := p.UsageAccountKey(acc)
	q := decodeQuota(acc)
	tier := "FREE"
	var weeklyResetAt int64
	isFull := false
	if q != nil {
		if q.SubscriptionTier != "" {
			tier = q.SubscriptionTier
		}
		isFull = true
		for _, b := range q.Buckets {
			if strings.EqualFold(b.Period, "weekly") || strings.Contains(strings.ToLower(b.Key), "weekly") {
				if b.ResetAt > 0 && (weeklyResetAt == 0 || b.ResetAt < weeklyResetAt) {
					weeklyResetAt = b.ResetAt
				}
				if bucketFraction(b) < 1.0 {
					isFull = false
				}
			}
		}
	}
	win := usage.ResolveResetWindow(weeklyResetAt, agSevenDaysMs, nowMs, isFull, acc.LastRefreshedAt)
	st := usage.AggregateEventsForAccount(events, key, win.StartMs, nowMs, rates, pricingMode, resolveAGPricingKey)
	sum := spi.AccountUsageSummary{
		AccountID: acc.ID, AccountKey: key, Email: acc.Identity, Tier: tier,
		WindowStatus: win.Status, WindowStartMs: win.StartMs, WindowResetMs: win.ResetMs,
		RequestCount: st.RequestCount, SuccessCount: st.SuccessCount, ErrorCount: st.ErrorCount,
		TotalTokens: st.TotalTokens, InputTokens: st.InputTokens, CacheReadTokens: st.CacheReadTokens, OutputTokens: st.OutputTokens,
		CacheHitPercent: st.CacheHitPercent, CostUsd: st.CostUsd, ObservedCostUsd: st.CostUsd, EstimatedTotalCostUsd: st.CostUsd,
		CacheSavingsUsd: st.CacheSavingsUsd,
		MetricMode:      "usd_budget", PeriodLabel: "周额", SyncStatus: "ready",
	}
	var filtered []spi.UsageEvent
	for _, ev := range events {
		if strings.EqualFold(ev.AccountEmail, key) && ev.TimestampMs >= win.StartMs {
			filtered = append(filtered, ev)
		}
	}

	if q != nil && p.calibrator != nil {
		anchorAt := q.UpdatedAt
		if anchorAt <= 0 || anchorAt > nowMs {
			anchorAt = acc.LastRefreshedAt
		}
		if anchorAt <= 0 || anchorAt > nowMs {
			anchorAt = nowMs
		}
		var weeklyBuckets, fiveHBuckets []spi.BucketEstimate
		for _, b := range q.Buckets {
			pool := bucketPoolKey(b.Group, b.Key)
			if pool == "" {
				continue
			}
			period := normalizeBucketPeriod(b)
			winMs := int64(agFiveHoursMs)
			if period == "weekly" {
				winMs = agSevenDaysMs
			}
			cycStart := anchorAt - winMs
			if b.ResetAt > anchorAt {
				cycStart = b.ResetAt - winMs
			}
			obsCost, obsTok, obsReqs, unp := p.measurePoolWindow(filtered, pool, cycStart, anchorAt, rates, pricingMode)
			firstEv := agFirstPoolEventMs(filtered, pool, cycStart, anchorAt)
			histTrunc := usage.HasUnattributedEventsWindow(events, func(ev spi.UsageEvent) bool {
				return eventPoolKey(ev.Model) == pool
			}, cycStart, anchorAt)
			_, rFrac := remoteBucketAnchor(b)
			normTier := normalizeSubscriptionTier(tier)
			crossBud, crossSrc := resolveAGCrossWindow(p.calibrator, key, normTier, pricingMode, pool, period)
			est := p.calibrator.EstimateOnly(usage.QuotaBucketInput{
				HistoryID: key + "::" + b.Key, Platform: PlatformID, AccountKey: key,
				Tier: normTier, PricingMode: pricingMode, TierPoolKey: agTierPoolKey(tier, period, pool),
				BucketKey: b.Key, PoolKey: pool, Period: period, Label: b.Label,
				RemainingFraction: rFrac, ResetTimeMs: b.ResetAt, WindowMs: winMs,
				PriorBudgetUsd: priorTierBudgetUsd(tier, period, pool), HistoryTruncated: histTrunc,
				FirstLocalEventMs: firstEv, CrossCheckBudgetUsd: crossBud, CrossCheckSource: crossSrc,
			}, obsCost, obsTok, obsReqs, unp, anchorAt)
			nowCost, nowTok, nowReqs := obsCost, obsTok, obsReqs
			if anchorAt < nowMs {
				nowStart := nowMs - winMs
				if b.ResetAt > nowMs {
					nowStart = b.ResetAt - winMs
				}
				nowCost, nowTok, nowReqs, _ = p.measurePoolWindow(filtered, pool, nowStart, nowMs, rates, pricingMode)
				usage.ApplyPostAnchorSpend(&est, nowCost, nowTok, nowReqs, obsCost)
			}
			if period == "weekly" && b.ResetAt > nowMs && (nowCost > 0 || nowReqs > 0) {
				p.calibrator.RecordLocalCycleSummary(PlatformID, key, b.Key, pricingMode, b.ResetAt, nowCost, nowTok, nowReqs, firstEv, nowMs, nowMs)
			}
			est.Live = b.Live
			if b.Live != nil && b.Live.Projected && anchorAt >= nowMs {
				est.RemainingFraction = bucketFraction(b)
				est.RemainingUsd = math.Round(est.PredictedTotalUsd*est.RemainingFraction*100) / 100
			}
			sum.Buckets = append(sum.Buckets, est)
			if period == "weekly" {
				weeklyBuckets = append(weeklyBuckets, est)
			} else if period == "5h" {
				fiveHBuckets = append(fiveHBuckets, est)
			}
		}
		applyAGPoolSummary(&sum, st.CostUsd, weeklyBuckets, fiveHBuckets)
	}
	return sum
}

func agSourceRank(src string) int {
	switch src {
	case "official":
		return 5
	case "calibrated":
		return 4
	case "ewma":
		return 3
	case "cross_window":
		return 2
	case "tier_pool":
		return 1
	default:
		return 0
	}
}

func agPoolDisplayName(pool string) string {
	switch strings.ToLower(strings.TrimSpace(pool)) {
	case "claude":
		return "Claude"
	case "gemini":
		return "Gemini"
	default:
		return strings.ToUpper(strings.TrimSpace(pool))
	}
}

func agBucketIsActive(b spi.BucketEstimate) bool {
	return (1.0-b.RemainingFraction) >= 0.005 || b.ObservedRequests > 0 || b.ObservedCostUsd > 0 || b.EstimatedGapCostUsd > 0
}

// applyAGPoolSummary 保证账号卡片底栏的分子与分母严格同源：
// 单池活跃时仅展示该活跃池（严禁被未使用的 100% 池先验用 max 覆盖）；双池均活跃时合并双池总额；
// 全部空闲时优先展示已有实测记忆的池（同级优先主池 Gemini）。
func applyAGPoolSummary(sum *spi.AccountUsageSummary, observedWeeklyUsd float64, weeklyBuckets, fiveHBuckets []spi.BucketEstimate) {
	if len(weeklyBuckets) > 0 {
		var active []spi.BucketEstimate
		for _, b := range weeklyBuckets {
			if agBucketIsActive(b) {
				active = append(active, b)
			}
		}
		if len(active) == 1 {
			b := active[0]
			sum.PredictedWeeklyUsd = b.PredictedTotalUsd
			sum.RemainingWeeklyUsd = b.RemainingUsd
			sum.PredictionSource = b.Source
			sum.PredictionConfidence = b.Confidence
			sum.TotalCleanDeltaFrac = b.TotalCleanDeltaFrac
			sum.CalibratedCycleCount = b.CalibratedCycleCount
			sum.BudgetScopeLabel = agPoolDisplayName(b.PoolKey) + " 周额"
			sum.CalibrationNote = usage.FormatBucketCalibrationNote(b)
			sum.SyncedOtherCostUsd = b.SyncedOtherCostUsd
			sum.SyncedDeviceCount = b.SyncedDeviceCount
			sum.EstimatedGapCostUsd = b.EstimatedGapCostUsd
			sum.HasRemoteGap = b.HasRemoteGap || b.EstimatedGapCostUsd > 0
		} else if len(active) > 1 {
			var totalPred, totalRem, totalGap, totalSynced, maxCleanDelta float64
			var maxDevs, maxCycles int
			var scopes []string
			primary := active[0]
			for _, b := range active {
				totalPred += b.PredictedTotalUsd
				totalRem += b.RemainingUsd
				totalGap += b.EstimatedGapCostUsd
				totalSynced += b.SyncedOtherCostUsd
				if b.SyncedDeviceCount > maxDevs {
					maxDevs = b.SyncedDeviceCount
				}
				if b.TotalCleanDeltaFrac > maxCleanDelta {
					maxCleanDelta = b.TotalCleanDeltaFrac
				}
				if b.CalibratedCycleCount > maxCycles {
					maxCycles = b.CalibratedCycleCount
				}
				if b.HasRemoteGap || b.EstimatedGapCostUsd > 0 {
					sum.HasRemoteGap = true
				}
				scopes = append(scopes, agPoolDisplayName(b.PoolKey))
				if agSourceRank(b.Source) > agSourceRank(primary.Source) ||
					(agSourceRank(b.Source) == agSourceRank(primary.Source) && (b.ObservedCostUsd+b.SyncedOtherCostUsd+b.EstimatedGapCostUsd) > (primary.ObservedCostUsd+primary.SyncedOtherCostUsd+primary.EstimatedGapCostUsd)) {
					primary = b
				}
			}
			sum.PredictedWeeklyUsd = math.Round(totalPred*100) / 100
			sum.RemainingWeeklyUsd = math.Round(totalRem*100) / 100
			sum.SyncedOtherCostUsd = math.Round(totalSynced*100) / 100
			sum.SyncedDeviceCount = maxDevs
			sum.EstimatedGapCostUsd = math.Round(totalGap*100) / 100
			sum.TotalCleanDeltaFrac = maxCleanDelta
			sum.CalibratedCycleCount = maxCycles
			sum.PredictionSource = primary.Source
			sum.PredictionConfidence = primary.Confidence
			sum.BudgetScopeLabel = strings.Join(scopes, " + ") + " 周额"
			sum.CalibrationNote = usage.FormatBucketCalibrationNote(primary)
		} else {
			chosen := weeklyBuckets[0]
			for _, b := range weeklyBuckets[1:] {
				rb, rc := agSourceRank(b.Source), agSourceRank(chosen.Source)
				if rb > rc || (rb == rc && b.PoolKey == "gemini" && chosen.PoolKey != "gemini") {
					chosen = b
				}
			}
			sum.PredictedWeeklyUsd = chosen.PredictedTotalUsd
			sum.RemainingWeeklyUsd = chosen.RemainingUsd
			sum.PredictionSource = chosen.Source
			sum.PredictionConfidence = chosen.Confidence
			sum.TotalCleanDeltaFrac = chosen.TotalCleanDeltaFrac
			sum.CalibratedCycleCount = chosen.CalibratedCycleCount
			sum.BudgetScopeLabel = agPoolDisplayName(chosen.PoolKey) + " 周额"
			sum.CalibrationNote = usage.FormatBucketCalibrationNote(chosen)
		}
		if sum.EstimatedGapCostUsd > 0 || sum.SyncedOtherCostUsd > 0 {
			sum.EstimatedTotalCostUsd = math.Round((observedWeeklyUsd+sum.SyncedOtherCostUsd+sum.EstimatedGapCostUsd)*100) / 100
			if sum.EstimatedTotalCostUsd > 0 && sum.EstimatedGapCostUsd > 0 {
				sum.GapRatioPct = math.Round((sum.EstimatedGapCostUsd/sum.EstimatedTotalCostUsd*100)*10) / 10
			}
		}
		if sum.PredictionSource == "prior" || sum.PredictedWeeklyUsd <= 0 {
			sum.MetricMode, sum.PeriodLabel = "usd_spent_only", "本周消费"
		}
	}

	if len(fiveHBuckets) > 0 {
		chosen := fiveHBuckets[0]
		for _, b := range fiveHBuckets[1:] {
			actB, actC := agBucketIsActive(b), agBucketIsActive(chosen)
			if actB && !actC {
				chosen = b
				continue
			}
			if actB == actC {
				rb, rc := agSourceRank(b.Source), agSourceRank(chosen.Source)
				if rb > rc || (rb == rc && b.PoolKey == "gemini" && chosen.PoolKey != "gemini") {
					chosen = b
				}
			}
		}
		sum.Predicted5hUsd = chosen.PredictedTotalUsd
	}
}

func agFirstPoolEventMs(events []spi.UsageEvent, pool string, startMs, endMs int64) int64 {
	var first int64
	for _, ev := range events {
		if ev.TimestampMs <= startMs || (endMs > 0 && ev.TimestampMs > endMs) || eventPoolKey(ev.Model) != pool {
			continue
		}
		if ev.InputTokens+ev.CacheReadTokens+ev.OutputTokens <= 0 {
			continue
		}
		if first == 0 || ev.TimestampMs < first {
			first = ev.TimestampMs
		}
	}
	return first
}

func (p *Plugin) measurePoolWindow(events []spi.UsageEvent, pool string, startMs, endMs int64, rates []spi.PricingRate, mode string) (cost float64, tok int64, reqs, unp int) {
	if len(events) == 0 {
		return 0, 0, 0, 0
	}
	matcher := usage.NewRateMatcher(rates)
	for _, ev := range events {
		if ev.TimestampMs <= startMs || ev.TimestampMs > endMs || eventPoolKey(ev.Model) != pool {
			continue
		}
		if c, ok := usage.EstimateEventCostWithMatcher(ev, resolveAGPricingKey(ev), matcher, mode); ok {
			cost += c
		} else {
			unp++
		}
		tok += ev.InputTokens + ev.CacheReadTokens + ev.OutputTokens
		reqs++
	}
	return
}

func (p *Plugin) CreditsLedger(_ context.Context, _ string) []spi.CreditsDeltaEntry { return nil }

func (p *Plugin) SmartRefreshTelemetry() *spi.SmartRefreshStatus {
	if p.scanner == nil {
		return nil
	}
	p.scanner.smartMu.Lock()
	cp := p.scanner.smartStatus
	p.scanner.smartMu.Unlock()
	return &cp
}
