package telemetry

import (
	"context"
	"math"
	"net/http"
	"path/filepath"
	"strings"
	"sync"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/usage"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/feature/antigravity/convdb"
	_ "motehalo/backend/internal/feature/antigravity/locales"
	"motehalo/backend/internal/feature/antigravity/proto"
)

const (
	agFiveHoursMs = 5 * 60 * 60 * 1000
	agSevenDaysMs = 7 * 24 * 60 * 60 * 1000
	SevenDaysMs   = agSevenDaysMs
)

type Deps struct {
	Svc                spi.RuntimeServices
	Descriptor         func() spi.PlatformDescriptor
	LoadSettings       func(ctx context.Context) proto.Settings
	ShouldAllowAutoRef func(ctx context.Context, acc spi.StoredAccount, force bool) bool
	StateDBPaths       func() []string
}

type Engine struct {
	deps       Deps
	Scanner    *convdb.Scanner
	Pricing    *convdb.PricingStore
	Calibrator *usage.QuotaCalibrator
	LiveLog    *usage.LiveQuotaDebugLogger

	reconcileMu sync.RWMutex
	reconciles  map[string]usage.LiveReconcileRecord
	liveCache   liveQuotaCache
}

func NewEngine(deps Deps) *Engine {
	e := &Engine{
		deps:       deps,
		reconciles: make(map[string]usage.LiveReconcileRecord),
	}
	home, dataDir, isolated := "", "", true
	if deps.Svc.Host != nil {
		home = deps.Svc.Host.HomeDir()
		dataDir = deps.Svc.Host.Paths().DataDir
		isolated = deps.Svc.Host.IsolatedHost()
		e.LiveLog = usage.NewLiveQuotaDebugLogger(deps.Svc.Host.Paths(), deps.Svc.Host.Logger())
	}
	cacheDir := ""
	if dataDir != "" {
		cacheDir = filepath.Join(dataDir, "ai_usage", proto.PlatformID)
	}
	e.Scanner = convdb.NewScanner(home, cacheDir, isolated)
	e.Calibrator = usage.NewQuotaCalibrator(cacheDir)
	e.Pricing = convdb.NewPricingStore(cacheDir)
	return e
}

func (e *Engine) UsageCapabilities() spi.UsageCapabilities {
	return spi.UsageCapabilities{
		Platform: proto.PlatformID, Mode: "token_full", SourceKind: "local", SourceLabel: i18n.T("antigravity.usageSourceLabel"),
		HasCacheMetrics: true, HasLatencyMetrics: true, HasErrorEvents: true, HasBucketPrediction: true,
		HasPricingTable: true, HasSmartRefresh: true, CanManualSync: true,
		DataSourceHint: i18n.T("antigravity.usageSourceHint"),
	}
}

func (e *Engine) PricingRates() []spi.PricingRate {
	return usage.MergePricingRates(e.Pricing.Rates(), usage.DefaultStandardLLMRates())
}

func (e *Engine) RefreshPricing(ctx context.Context, client *http.Client) ([]spi.PricingRate, error) {
	if e.Pricing == nil {
		return e.PricingRates(), nil
	}
	rates, err := e.Pricing.Refresh(ctx, client)
	return usage.MergePricingRates(rates, usage.DefaultStandardLLMRates()), err
}

func (e *Engine) PricingMeta() (checkedAt, source, status string) { return e.Pricing.Meta() }

func (e *Engine) ResolvePricingModelKey(ev spi.UsageEvent) string { return convdb.ResolvePricingKey(ev) }

func (e *Engine) UsageAccountKey(acc spi.StoredAccount) string {
	return strings.ToLower(strings.TrimSpace(acc.Identity))
}

func (e *Engine) ScanOrFetchEvents(ctx context.Context, req spi.UsageScanReq) (spi.UsageScanResult, error) {
	if e.Scanner == nil {
		return spi.UsageScanResult{SyncStatus: "ok"}, nil
	}
	events, found := e.Scanner.ScanWithBoundDirs(ctx, req.BypassThrottle, req.ForceReparseAll, e.boundInstanceScanDirs(ctx))
	e.attribution(ctx).apply(events, false)
	return spi.UsageScanResult{Events: events, FoundLocal: found, SyncStatus: "ok"}, nil
}

type agAttribution struct {
	manual      map[string]string
	timeline    func(int64) string
	cliTimeline func(int64) string
	fallback    string
}

func (e *Engine) attribution(ctx context.Context) agAttribution {
	var a agAttribution
	if e.deps.Svc.Store != nil {
		if accs, err := e.deps.Svc.Store.ListAccounts(ctx); err == nil && len(accs) == 1 {
			a.fallback = e.UsageAccountKey(accs[0])
		}
	}
	if e.deps.Svc.Events != nil {
		a.manual = e.deps.Svc.Events.ListManualAttributions(proto.PlatformID)
		a.timeline = e.deps.Svc.Events.LookupUsageTimelineBatch(proto.PlatformID)
		a.cliTimeline = e.deps.Svc.Events.LookupUsageTimelineBatch(proto.PlatformID + ":cli")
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

func (a agAttribution) atTimeForScope(ts int64, sourceScope string) string {
	if sourceScope == "cli" && a.cliTimeline != nil {
		if key := a.cliTimeline(ts); key != "" {
			return key
		}
	}
	return a.atTime(ts)
}

type agTimelineCheck struct {
	timestamp int64
	scope     string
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
		ev.AccountEmail = a.atTimeForScope(ev.TimestampMs, ev.SourceScope)
		if trackTimeline {
			rows = append(rows, agTimelineCheck{timestamp: ev.TimestampMs, scope: ev.SourceScope, key: ev.AccountEmail})
		}
	}
	return rows
}

func priorTierBudgetUsd(tier, period, pool string) float64 {
	isWeekly := strings.EqualFold(period, "weekly")
	isClaude := strings.EqualFold(strings.TrimSpace(pool), "claude")
	pick := func(c5h, cWk, g5h, gWk float64) float64 {
		if isClaude {
			if isWeekly {
				return cWk
			}
			return c5h
		}
		if isWeekly {
			return gWk
		}
		return g5h
	}
	switch proto.NormalizeSubscriptionTier(tier) {
	case "ULTRA LITE":
		return pick(75, 300, 150, 600)
	case "ULTRA":
		return pick(300, 1200, 600, 2400)
	case "PRO":
		return pick(15, 60, 30, 120)
	default:
		return pick(4, 15, 8, 30)
	}
}

func (e *Engine) BuildAccountUsageSummary(_ context.Context, acc spi.StoredAccount, events []spi.UsageEvent, rates []spi.PricingRate, pricingMode string, nowMs int64) spi.AccountUsageSummary {
	key := e.UsageAccountKey(acc)
	q := proto.DecodeQuota(acc)
	tier, weeklyResetAt, isFull := resolveWeeklyWindowMeta(q)
	win := usage.ResolveResetWindow(weeklyResetAt, agSevenDaysMs, nowMs, isFull, acc.LastRefreshedAt)
	st := usage.AggregateEventsForAccount(events, key, win.StartMs, nowMs, rates, pricingMode, convdb.ResolvePricingKey)
	sum := spi.AccountUsageSummary{
		AccountID: acc.ID, AccountKey: key, Email: acc.Identity, Tier: tier,
		WindowStatus: win.Status, WindowStartMs: win.StartMs, WindowResetMs: win.ResetMs,
		RequestCount: st.RequestCount, SuccessCount: st.SuccessCount, ErrorCount: st.ErrorCount,
		TotalTokens: st.TotalTokens, InputTokens: st.InputTokens, CacheReadTokens: st.CacheReadTokens, OutputTokens: st.OutputTokens,
		CacheHitPercent: st.CacheHitPercent, CostUsd: st.CostUsd, ObservedCostUsd: st.CostUsd, EstimatedTotalCostUsd: st.CostUsd,
		CacheSavingsUsd: st.CacheSavingsUsd, MetricMode: "usd_budget", PeriodLabel: i18n.T("antigravity.labelWeeklyQuota"), SyncStatus: "ready",
	}
	if q == nil || e.Calibrator == nil {
		return sum
	}
	filtered := filterAccountEventsSince(events, key, win.StartMs)
	weeklyBuckets, fiveHBuckets := e.estimateAccountBuckets(acc, q, key, tier, events, filtered, rates, pricingMode, nowMs, &sum)
	applyAGPoolSummary(&sum, st.CostUsd, weeklyBuckets, fiveHBuckets)
	return sum
}

func resolveWeeklyWindowMeta(q *proto.Quota) (tier string, weeklyResetAt int64, isFull bool) {
	tier = "FREE"
	if q == nil {
		return tier, 0, false
	}
	if q.SubscriptionTier != "" {
		tier = q.SubscriptionTier
	}
	isFull = true
	for _, b := range q.Buckets {
		if !strings.EqualFold(b.Period, "weekly") && !strings.Contains(strings.ToLower(b.Key), "weekly") {
			continue
		}
		if b.ResetAt > 0 && (weeklyResetAt == 0 || b.ResetAt < weeklyResetAt) {
			weeklyResetAt = b.ResetAt
		}
		if proto.BucketFraction(b) < 1.0 {
			isFull = false
		}
	}
	return tier, weeklyResetAt, isFull
}

func filterAccountEventsSince(events []spi.UsageEvent, key string, startMs int64) []spi.UsageEvent {
	var filtered []spi.UsageEvent
	for _, ev := range events {
		if strings.EqualFold(ev.AccountEmail, key) && ev.TimestampMs >= startMs {
			filtered = append(filtered, ev)
		}
	}
	return filtered
}

func (e *Engine) estimateAccountBuckets(acc spi.StoredAccount, q *proto.Quota, key, tier string, allEvents, filtered []spi.UsageEvent, rates []spi.PricingRate, pricingMode string, nowMs int64, sum *spi.AccountUsageSummary) (weeklyBuckets, fiveHBuckets []spi.BucketEstimate) {
	anchorAt := resolveAnchorMs(q.UpdatedAt, acc.LastRefreshedAt, nowMs)
	normTier := proto.NormalizeSubscriptionTier(tier)
	for _, b := range q.Buckets {
		pool := proto.BucketPoolKey(b.Group, b.Key)
		if pool == "" {
			continue
		}
		est, period := e.estimateSingleSummaryBucket(b, key, tier, normTier, pool, allEvents, filtered, rates, pricingMode, anchorAt, nowMs)
		sum.Buckets = append(sum.Buckets, est)
		if period == "weekly" {
			weeklyBuckets = append(weeklyBuckets, est)
		} else if period == "5h" {
			fiveHBuckets = append(fiveHBuckets, est)
		}
	}
	return weeklyBuckets, fiveHBuckets
}

func resolveAnchorMs(updatedAt, lastRefreshedAt, nowMs int64) int64 {
	if updatedAt > 0 && updatedAt <= nowMs {
		return updatedAt
	}
	if lastRefreshedAt > 0 && lastRefreshedAt <= nowMs {
		return lastRefreshedAt
	}
	return nowMs
}

func (e *Engine) estimateSingleSummaryBucket(b proto.QuotaBucket, key, tier, normTier, pool string, allEvents, filtered []spi.UsageEvent, rates []spi.PricingRate, pricingMode string, anchorAt, nowMs int64) (spi.BucketEstimate, string) {
	period := proto.NormalizeBucketPeriod(b)
	winMs := bucketWindowMs(period)
	cycStart := resolveCycleStart(b.ResetAt, anchorAt, winMs)
	obsCost, obsTok, obsReqs, unp := measurePoolWindow(filtered, pool, cycStart, anchorAt, rates, pricingMode)
	firstEv := agFirstPoolEventMs(filtered, pool, cycStart, anchorAt)
	histTrunc := usage.HasUnattributedEventsWindow(allEvents, func(ev spi.UsageEvent) bool {
		return proto.EventPoolKey(ev.Model) == pool
	}, cycStart, anchorAt)
	_, rFrac := proto.RemoteBucketAnchor(b)
	cross := resolveAGCrossWindow(e.Calibrator, key, normTier, pricingMode, pool, period)
	est := e.Calibrator.EstimateOnly(usage.QuotaBucketInput{
		HistoryID: key + "::" + b.Key, Platform: proto.PlatformID, AccountKey: key,
		Tier: normTier, PricingMode: pricingMode, TierPoolKey: agTierPoolKey(tier, period, pool),
		BucketKey: b.Key, PoolKey: pool, Period: period, Label: b.Label,
		RemainingFraction: rFrac, ResetTimeMs: b.ResetAt, WindowMs: winMs, FixedCadence: period == "weekly",
		PriorBudgetUsd: priorTierBudgetUsd(tier, period, pool), HistoryTruncated: histTrunc,
		FirstLocalEventMs: firstEv,
		CrossCheckBudgetUsd: cross.BudgetUsd, CrossCheckSource: cross.Source,
		CrossCheckWeight: cross.Weight, CrossCheckAccountOwned: cross.AccountOwned,
	}, obsCost, obsTok, obsReqs, unp, anchorAt)
	nowCost, nowReqs, postSpend := applyAGSummaryPostAnchor(b, period, pool, winMs, filtered, rates, pricingMode, anchorAt, nowMs, obsCost, obsTok, obsReqs, &est)
	if period == "weekly" && b.ResetAt > nowMs && (nowCost > 0 || nowReqs > 0) {
		e.Calibrator.RecordLocalCycleSummary(proto.PlatformID, key, b.Key, pricingMode, b.ResetAt, nowCost, est.ObservedTokens, nowReqs, firstEv, nowMs, nowMs)
	}
	est.Live = b.Live
	if b.Live != nil && b.Live.Projected && b.Live.DeltaCostUsd+0.01 >= postSpend {
		est.RemainingFraction = proto.BucketFraction(b)
		est.RemainingUsd = math.Round(est.PredictedTotalUsd*est.RemainingFraction*100) / 100
	}
	return est, period
}

func applyAGSummaryPostAnchor(
	b proto.QuotaBucket,
	period, pool string,
	winMs int64,
	filtered []spi.UsageEvent,
	rates []spi.PricingRate,
	pricingMode string,
	anchorAt, nowMs int64,
	obsCost float64, obsTok int64, obsReqs int,
	est *spi.BucketEstimate,
) (float64, int, float64) {
	if anchorAt >= nowMs {
		return obsCost, obsReqs, 0
	}
	isIdle := proto.IsIdleRollingResetAnchor(b, anchorAt, winMs)
	if isIdle || (b.ResetAt > 0 && nowMs >= b.ResetAt && anchorAt < b.ResetAt) {
		baseReset, isWeekly := b.ResetAt, period == "weekly"
		if isIdle {
			baseReset, isWeekly = anchorAt, false
		}
		filteredDESC := usage.EnsureSortedDESC(filtered)
		effStart, _ := usage.ResolveCrossResetWindowDESCByBillingTime(filteredDESC, func(ev spi.UsageEvent) bool {
			return proto.EventPoolKey(ev.Model) == pool
		}, baseReset, winMs, nowMs, isWeekly)
		nowCost, nowTok, nowReqs, _ := measurePoolWindow(filtered, pool, effStart, nowMs, rates, pricingMode)
		est.RemainingFraction = 1.0
		est.RemainingUsd = est.PredictedTotalUsd
		est.EstimatedGapCostUsd = 0
		est.GapFraction = 0
		est.HasRemoteGap = false
		usage.ApplyPostAnchorSpend(est, nowCost, nowTok, nowReqs, 0)
		return nowCost, nowReqs, math.Max(0, nowCost)
	}
	nowStart := resolveCycleStart(b.ResetAt, nowMs, winMs)
	nowCost, nowTok, nowReqs, _ := measurePoolWindow(filtered, pool, nowStart, nowMs, rates, pricingMode)
	usage.ApplyPostAnchorSpend(est, nowCost, nowTok, nowReqs, obsCost)
	return nowCost, nowReqs, math.Max(0, nowCost-obsCost)
}

func bucketWindowMs(period string) int64 {
	if period == "weekly" {
		return agSevenDaysMs
	}
	return agFiveHoursMs
}

func resolveCycleStart(resetAt, refMs, winMs int64) int64 {
	if resetAt > refMs {
		return resetAt - winMs
	}
	return refMs - winMs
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

func applyAGPoolSummary(sum *spi.AccountUsageSummary, observedWeeklyUsd float64, weeklyBuckets, fiveHBuckets []spi.BucketEstimate) {
	if len(weeklyBuckets) > 0 {
		applyWeeklyPoolSummary(sum, observedWeeklyUsd, weeklyBuckets)
	}
	if len(fiveHBuckets) > 0 {
		applyFiveHPoolSummary(sum, fiveHBuckets)
	}
}

func applyWeeklyPoolSummary(sum *spi.AccountUsageSummary, observedWeeklyUsd float64, weeklyBuckets []spi.BucketEstimate) {
	var active []spi.BucketEstimate
	for _, b := range weeklyBuckets {
		if agBucketIsActive(b) {
			active = append(active, b)
		}
	}
	switch len(active) {
	case 1:
		applySingleWeeklyBucket(sum, active[0], true)
	case 0:
		chosen := pickPreferredWeeklyBucket(weeklyBuckets)
		applySingleWeeklyBucket(sum, chosen, false)
	default:
		applyMultiWeeklyBuckets(sum, active)
	}
	if sum.EstimatedGapCostUsd > 0 || sum.SyncedOtherCostUsd > 0 {
		sum.EstimatedTotalCostUsd = math.Round((observedWeeklyUsd+sum.SyncedOtherCostUsd+sum.EstimatedGapCostUsd)*100) / 100
		if sum.EstimatedTotalCostUsd > 0 && sum.EstimatedGapCostUsd > 0 {
			sum.GapRatioPct = math.Round((sum.EstimatedGapCostUsd/sum.EstimatedTotalCostUsd*100)*10) / 10
		}
	}
	if sum.PredictionSource == "prior" || sum.PredictedWeeklyUsd <= 0 {
		sum.MetricMode, sum.PeriodLabel = "usd_spent_only", i18n.T("antigravity.labelThisWeekSpend")
	}
}

func applySingleWeeklyBucket(sum *spi.AccountUsageSummary, b spi.BucketEstimate, includeSync bool) {
	sum.PredictedWeeklyUsd = b.PredictedTotalUsd
	sum.RemainingWeeklyUsd = b.RemainingUsd
	sum.PredictionSource = b.Source
	sum.PredictionConfidence = b.Confidence
	sum.TotalCleanDeltaFrac = b.TotalCleanDeltaFrac
	sum.CalibratedCycleCount = b.CalibratedCycleCount
	sum.BudgetScopeLabel = agPoolDisplayName(b.PoolKey) + i18n.T("antigravity.weeklyQuotaSuffix")
	sum.CalibrationNote = usage.FormatBucketCalibrationNote(b)
	if includeSync {
		sum.SyncedOtherCostUsd = b.SyncedOtherCostUsd
		sum.SyncedDeviceCount = b.SyncedDeviceCount
		sum.EstimatedGapCostUsd = b.EstimatedGapCostUsd
		sum.HasRemoteGap = b.HasRemoteGap || b.EstimatedGapCostUsd > 0
	}
}

func applyMultiWeeklyBuckets(sum *spi.AccountUsageSummary, active []spi.BucketEstimate) {
	var totalPred, totalRem, totalGap, totalSynced, maxCleanDelta float64
	var maxDevs, maxCycles int
	var scopes []string
	primary := active[0]
	for _, b := range active {
		totalPred += b.PredictedTotalUsd
		totalRem += b.RemainingUsd
		totalGap += b.EstimatedGapCostUsd
		totalSynced += b.SyncedOtherCostUsd
		maxDevs = max(maxDevs, b.SyncedDeviceCount)
		maxCleanDelta = math.Max(maxCleanDelta, b.TotalCleanDeltaFrac)
		maxCycles = max(maxCycles, b.CalibratedCycleCount)
		if b.HasRemoteGap || b.EstimatedGapCostUsd > 0 {
			sum.HasRemoteGap = true
		}
		scopes = append(scopes, agPoolDisplayName(b.PoolKey))
		if isHigherPriorityActiveBucket(b, primary) {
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
	sum.BudgetScopeLabel = strings.Join(scopes, " + ") + i18n.T("antigravity.weeklyQuotaSuffix")
	sum.CalibrationNote = usage.FormatBucketCalibrationNote(primary)
}

func isHigherPriorityActiveBucket(cand, cur spi.BucketEstimate) bool {
	rc, rp := agSourceRank(cand.Source), agSourceRank(cur.Source)
	if rc != rp {
		return rc > rp
	}
	return (cand.ObservedCostUsd + cand.SyncedOtherCostUsd + cand.EstimatedGapCostUsd) >
		(cur.ObservedCostUsd + cur.SyncedOtherCostUsd + cur.EstimatedGapCostUsd)
}

func pickPreferredWeeklyBucket(buckets []spi.BucketEstimate) spi.BucketEstimate {
	chosen := buckets[0]
	for _, b := range buckets[1:] {
		rb, rc := agSourceRank(b.Source), agSourceRank(chosen.Source)
		if rb > rc || (rb == rc && b.PoolKey == "gemini" && chosen.PoolKey != "gemini") {
			chosen = b
		}
	}
	return chosen
}

func applyFiveHPoolSummary(sum *spi.AccountUsageSummary, fiveHBuckets []spi.BucketEstimate) {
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

func agFirstPoolEventMs(events []spi.UsageEvent, pool string, startMs, endMs int64) int64 {
	var first int64
	for _, ev := range events {
		billTs := usage.EventBillingTimestampMs(ev)
		if billTs <= startMs || (endMs > 0 && billTs > endMs) || proto.EventPoolKey(ev.Model) != pool {
			continue
		}
		if ev.InputTokens+ev.CacheReadTokens+ev.OutputTokens <= 0 {
			continue
		}
		effTs := ev.TimestampMs
		if effTs < startMs {
			effTs = startMs
		}
		if first == 0 || effTs < first {
			first = effTs
		}
	}
	return first
}

func measurePoolWindow(events []spi.UsageEvent, pool string, startMs, endMs int64, rates []spi.PricingRate, mode string) (cost float64, tok int64, reqs, unp int) {
	if len(events) == 0 {
		return 0, 0, 0, 0
	}
	matcher := usage.NewRateMatcher(rates)
	for _, ev := range events {
		billTs := usage.EventBillingTimestampMs(ev)
		if billTs <= startMs || billTs > endMs || proto.EventPoolKey(ev.Model) != pool {
			continue
		}
		if c, ok := usage.EstimateEventCostWithMatcher(ev, convdb.ResolvePricingKey(ev), matcher, mode); ok {
			cost += c
		} else {
			unp++
		}
		tok += ev.InputTokens + ev.CacheReadTokens + ev.OutputTokens
		reqs++
	}
	return
}

func (e *Engine) CreditsLedger(_ context.Context, _ string) []spi.CreditsDeltaEntry { return nil }

func (e *Engine) SmartRefreshTelemetry() *spi.SmartRefreshStatus {
	return e.Scanner.SmartRefreshSnapshot()
}
