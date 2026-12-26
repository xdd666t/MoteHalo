package telemetry

import (
	"context"
	"encoding/json"
	"math"
	"sort"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/usage"
	"motehalo/backend/internal/feature/antigravity/proto"
)

func (e *Engine) ResolveEventModelGroup(model string) string { return proto.EventPoolKey(model) }

func (e *Engine) ShouldAutoRefreshAccount(ctx context.Context, acc spi.StoredAccount, force bool) bool {
	if e.deps.ShouldAllowAutoRef != nil {
		return e.deps.ShouldAllowAutoRef(ctx, acc, force)
	}
	return true
}

func (e *Engine) ResolveActiveQuotaCycle(_ context.Context, acc spi.StoredAccount, nowMs int64) (int64, int64, int64, bool) {
	q := proto.DecodeQuota(acc)
	if q == nil || len(q.Buckets) == 0 {
		return 0, 0, 0, false
	}
	var bestReset int64
	for _, b := range q.Buckets {
		if proto.NormalizeBucketPeriod(b) == "weekly" && b.ResetAt > nowMs && (bestReset == 0 || b.ResetAt < bestReset) {
			bestReset = b.ResetAt
		}
	}
	if bestReset == 0 {
		for _, b := range q.Buckets {
			if proto.NormalizeBucketPeriod(b) == "weekly" && b.ResetAt > bestReset {
				bestReset = b.ResetAt
			}
		}
	}
	if bestReset <= 0 {
		return 0, 0, 0, false
	}
	startMs := bestReset - agSevenDaysMs
	if startMs <= 0 || startMs >= nowMs {
		startMs = nowMs - agSevenDaysMs
	}
	return startMs, nowMs, bestReset, true
}

func (e *Engine) lastReconcile(key string) *usage.LiveReconcileRecord {
	e.reconcileMu.RLock()
	rec, ok := e.reconciles[key]
	e.reconcileMu.RUnlock()
	if !ok {
		return nil
	}
	cp := rec
	return &cp
}

func (e *Engine) setReconcile(key string, rec usage.LiveReconcileRecord) {
	e.reconcileMu.Lock()
	if e.reconciles == nil {
		e.reconciles = make(map[string]usage.LiveReconcileRecord)
	}
	e.reconciles[key] = rec
	e.reconcileMu.Unlock()
}

func (e *Engine) strategyAndPricing(ctx context.Context) (spi.QuotaRefreshStrategySettings, string) {
	gs := spi.DefaultGlobalAISettings()
	if e.deps.Svc.Store != nil {
		gs = e.deps.Svc.Store.GetGlobalSettings(ctx)
	}
	var desc spi.PlatformDescriptor
	if e.deps.Descriptor != nil {
		desc = e.deps.Descriptor()
	}
	return spi.ResolvePlatformQuotaStrategy(gs, desc)
}

func agPairRatioKey(tier, pool string) string {
	t := proto.NormalizeSubscriptionTier(tier)
	if t == "" {
		t = "FREE"
	}
	return proto.PlatformID + "::" + t + "::" + strings.ToLower(strings.TrimSpace(pool))
}

func resolveAGCrossWindow(cal *usage.QuotaCalibrator, key, tier, pricingMode, pool, period string) usage.CrossWindowRef {
	if cal == nil || pool == "" {
		return usage.CrossWindowRef{}
	}
	pairKey := agPairRatioKey(tier, pool)
	if period == "5h" {
		if ref, ok := cal.ResolveCrossWindowRefScoped(key+"::"+pool+":weekly", tier, pricingMode, agTierPoolKey(tier, "weekly", pool), pairKey, true); ok {
			return ref
		}
		return usage.CrossWindowRef{}
	}
	if ref, ok := cal.ResolveCrossWindowRefScoped(key+"::"+pool+":5h", tier, pricingMode, agTierPoolKey(tier, "5h", pool), pairKey, false); ok {
		return ref
	}
	return usage.CrossWindowRef{}
}

type poolDropPair struct {
	drop5h, dropWk   float64
	reset5h, resetWk bool
	dirty            bool
}

func (e *Engine) OnQuotaUpdated(ctx context.Context, acc spi.StoredAccount, prevQuotaRaw json.RawMessage, prevAnchorMs int64) {
	q := proto.DecodeQuota(acc)
	if q == nil || e.Calibrator == nil || e.Scanner == nil {
		return
	}
	defer e.InvalidateCalibration()
	nowMs := time.Now().UnixMilli()
	obsAtMs := resolveAnchorMs(q.UpdatedAt, nowMs, nowMs)
	strat, pricingMode := e.strategyAndPricing(ctx)
	res, _ := e.ScanOrFetchEvents(ctx, spi.UsageScanReq{BypassThrottle: true, PricingMode: pricingMode})
	key := e.UsageAccountKey(acc)
	rates := e.PricingRates()

	prevByKey, effPrevAnchor, hasPrevQ := decodePrevQuotaBuckets(prevQuotaRaw, prevAnchorMs)
	mine := filterAccountEventsSince(res.Events, key, 0)
	tier := spi.NonEmptyOr(q.SubscriptionTier, "FREE")
	anyAnchorChanged := !hasPrevQ
	poolDrops := make(map[string]*poolDropPair)

	for _, b := range q.Buckets {
		if e.observeUpdatedBucket(acc.ID, key, tier, b, prevByKey, effPrevAnchor, obsAtMs, nowMs, strat, pricingMode, mine, res.Events, rates, poolDrops) {
			anyAnchorChanged = true
		}
	}
	for pool, pd := range poolDrops {
		if !pd.dirty && !pd.reset5h && !pd.resetWk && pd.drop5h >= 0.01 && pd.dropWk >= 0.002 {
			e.Calibrator.RecordWindowPairRatio(agPairRatioKey(tier, pool), pd.drop5h, pd.dropWk, obsAtMs)
		}
	}
	e.Scanner.UpdateSmartDrift(anyAnchorChanged)
}

func decodePrevQuotaBuckets(prevQuotaRaw json.RawMessage, prevAnchorMs int64) (map[string]proto.QuotaBucket, int64, bool) {
	prevByKey := make(map[string]proto.QuotaBucket)
	if len(prevQuotaRaw) == 0 {
		return prevByKey, prevAnchorMs, false
	}
	decoded, ok := hostenv.UnmarshalJSON[proto.Quota](prevQuotaRaw)
	if !ok {
		return prevByKey, prevAnchorMs, false
	}
	for _, pb := range decoded.Buckets {
		prevByKey[pb.Key] = pb
	}
	if prevAnchorMs <= 0 {
		prevAnchorMs = decoded.UpdatedAt
	}
	return prevByKey, prevAnchorMs, true
}

func (e *Engine) observeUpdatedBucket(
	accID, key, tier string,
	b proto.QuotaBucket,
	prevByKey map[string]proto.QuotaBucket,
	prevAnchorMs, obsAtMs, nowMs int64,
	strat spi.QuotaRefreshStrategySettings,
	pricingMode string,
	mine, allEvents []spi.UsageEvent,
	rates []spi.PricingRate,
	poolDrops map[string]*poolDropPair,
) bool {
	pool := proto.BucketPoolKey(b.Group, b.Key)
	if pool == "" {
		return false
	}
	period := proto.NormalizeBucketPeriod(b)
	winMs := bucketWindowMs(period)
	cycStart := resolveCycleStart(b.ResetAt, obsAtMs, winMs)
	obsCost, obsTok, obsReqs, unp := measurePoolWindow(mine, pool, cycStart, obsAtMs, rates, pricingMode)
	histTrunc := usage.HasUnattributedEventsWindow(allEvents, func(ev spi.UsageEvent) bool {
		return proto.EventPoolKey(ev.Model) == pool
	}, cycStart, obsAtMs)
	nextPct, nextFrac := proto.RemoteBucketAnchor(b)

	anchorChanged := true
	prevB, hadPrev := prevByKey[b.Key]
	if hadPrev {
		prevPct, _ := proto.RemoteBucketAnchor(prevB)
		anchorChanged = prevPct != nextPct
	}
	normTier := proto.NormalizeSubscriptionTier(tier)
	cross := resolveAGCrossWindow(e.Calibrator, key, normTier, pricingMode, pool, period)
	in := usage.QuotaBucketInput{
		HistoryID: key + "::" + b.Key, Platform: proto.PlatformID, AccountKey: key,
		Tier: normTier, PricingMode: pricingMode, TierPoolKey: agTierPoolKey(tier, period, pool),
		BucketKey: b.Key, PoolKey: pool, Period: period, Label: b.Label,
		RemainingFraction: nextFrac, ResetTimeMs: b.ResetAt, WindowMs: winMs, FixedCadence: period == "weekly",
		PriorBudgetUsd: priorTierBudgetUsd(tier, period, pool), HistoryTruncated: histTrunc,
		FirstLocalEventMs: agFirstPoolEventMs(mine, pool, cycStart, obsAtMs),
		CrossCheckBudgetUsd: cross.BudgetUsd, CrossCheckSource: cross.Source,
		CrossCheckWeight: cross.Weight, CrossCheckAccountOwned: cross.AccountOwned,
	}
	driftDirty := e.deps.Svc.Events != nil && e.deps.Svc.Events.HasUsageDriftInWindow(proto.PlatformID, cycStart, obsAtMs)
	suppressed := driftDirty
	if hadPrev && prevAnchorMs > 0 {
		if e.reconcilePrevBucket(accID, key, tier, pool, period, b, prevB, nextPct, nextFrac, prevAnchorMs, obsAtMs, nowMs, strat, pricingMode, in.PriorBudgetUsd, mine, rates, poolDrops) {
			suppressed = true
		}
	}
	if driftDirty {
		if pd := poolDrops[pool]; pd != nil {
			pd.dirty = true
		}
	}
	e.Calibrator.ObserveAndEstimateWithOpts(in, obsCost, obsTok, obsReqs, unp, obsAtMs, suppressed)
	return anchorChanged
}

func (e *Engine) reconcilePrevBucket(
	accID, key, tier, pool, period string,
	b, prevB proto.QuotaBucket,
	nextPct int, nextFrac float64,
	prevAnchorMs, obsAtMs, nowMs int64,
	strat spi.QuotaRefreshStrategySettings,
	pricingMode string, priorBudget float64,
	mine []spi.UsageEvent, rates []spi.PricingRate,
	poolDrops map[string]*poolDropPair,
) bool {
	prevAnchorPct, prevAnchorFrac := proto.RemoteBucketAnchor(prevB)
	prevProjFrac := proto.BucketFraction(prevB)
	effAnchorAt := prevAnchorMs
	if strat.CrossResetVirtualAnchor && prevB.ResetAt > 0 && obsAtMs >= prevB.ResetAt && prevAnchorMs < prevB.ResetAt {
		mineDESC := usage.EnsureSortedDESC(mine)
		effAnchorAt, _ = usage.ResolveCrossResetWindowDESCByBillingTime(mineDESC, func(ev spi.UsageEvent) bool {
			return proto.EventPoolKey(ev.Model) == pool
		}, prevB.ResetAt, bucketWindowMs(period), obsAtMs, period == "weekly")
	}
	dCost, _, dReqs, dUnp := measurePoolWindow(mine, pool, effAnchorAt, obsAtMs, rates, pricingMode)
	kind, corrPct, blockMem := usage.ClassifyReconcileOutcome(prevAnchorFrac, prevProjFrac, nextFrac, prevB.ResetAt, b.ResetAt, dReqs)
	pd := poolDrops[pool]
	if pd == nil {
		pd = &poolDropPair{}
		poolDrops[pool] = pd
	}
	if period == "5h" {
		pd.drop5h, pd.reset5h = prevAnchorFrac-nextFrac, kind == "reset_aligned"
	} else {
		pd.dropWk, pd.resetWk = prevAnchorFrac-nextFrac, kind == "reset_aligned"
	}
	e.setReconcile(accID+"::"+b.Key, usage.LiveReconcileRecord{AtMs: nowMs, CorrectionDeltaPct: corrPct, Kind: kind})
	suppressed := strat.RemoteGapAntiPollution && blockMem
	budUsd, budSrc := priorBudget, "prior"
	if prevB.Live != nil && prevB.Live.BudgetUsd > 0 {
		budUsd, budSrc = prevB.Live.BudgetUsd, prevB.Live.BudgetSource
	}
	inflight := countInflightAt(mine, pool, prevAnchorMs)
	e.LiveLog.LogReconcile(strat.LocalCalcDebugLog, proto.PlatformID, accID, key, tier, b.Key, pricingMode, strat.BudgetSourceMode,
		prevAnchorPct, prevAnchorFrac, prevAnchorMs, b.ResetAt, nowMs, prevProjFrac, nextFrac, nextPct,
		dCost, dReqs, dUnp, budUsd, budSrc, kind, corrPct, suppressed, inflight)
	return suppressed
}

func (e *Engine) ProjectLiveQuota(ctx context.Context, acc spi.StoredAccount, nowMs int64) (json.RawMessage, bool) {
	if acc.RequiresReauth || strings.EqualFold(acc.Status, "disabled") || strings.EqualFold(acc.Status, "banned") {
		return nil, false
	}
	q := proto.DecodeQuota(acc)
	if q == nil || len(q.Buckets) == 0 || q.IsForbidden || e.Scanner == nil {
		return nil, false
	}
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	anchorAt := q.UpdatedAt
	if anchorAt <= 0 {
		anchorAt = acc.LastRefreshedAt
	}
	if anchorAt <= 0 {
		return nil, false
	}

	strat, pricingMode := e.strategyAndPricing(ctx)
	idx, matcher, epoch := e.getLiveQuotaIndex(ctx)
	key := e.UsageAccountKey(acc)
	wm := agProjWatermark{
		indexEpoch: epoch, accountKey: key, anchorAt: anchorAt, quota: string(acc.Quota),
		pricingMode: pricingMode, budgetMode: strat.BudgetSourceMode,
		floorClamp: strat.FloorClampPct, crossReset: strat.CrossResetVirtualAnchor,
	}
	if e.shouldSkipLiveProjection(acc.ID, wm, nowMs) {
		return nil, false
	}

	mine := idx.byAccount[key]
	tier := spi.NonEmptyOr(q.SubscriptionTier, "FREE")
	validUntil := nextFutureEventTs(mine, nowMs)
	changed := false
	for i := range q.Buckets {
		b := &q.Buckets[i]
		if b.ResetAt > nowMs && (validUntil == 0 || b.ResetAt < validUntil) {
			validUntil = b.ResetAt
		}
		if bChanged, estReset := e.projectSingleBucket(acc.ID, key, tier, b, mine, idx.unattributed, matcher, strat, pricingMode, anchorAt, nowMs); bChanged {
			changed = true
			if estReset > nowMs && (validUntil == 0 || estReset < validUntil) {
				validUntil = estReset
			}
		} else if estReset > nowMs && (validUntil == 0 || estReset < validUntil) {
			validUntil = estReset
		}
	}
	if !changed {
		e.recordLiveProjection(acc.ID, wm, nowMs, validUntil)
		return nil, false
	}
	out := hostenv.MustMarshalJSON(q)
	wm.quota = string(out)
	e.recordLiveProjection(acc.ID, wm, nowMs, validUntil)
	return out, true
}

func nextFutureEventTs(mine []spi.UsageEvent, nowMs int64) int64 {
	if n := sort.Search(len(mine), func(i int) bool { return mine[i].TimestampMs <= nowMs }); n > 0 {
		return mine[n-1].TimestampMs
	}
	return 0
}

func (e *Engine) projectSingleBucket(
	accID, key, tier string,
	b *proto.QuotaBucket,
	mine, unattributed []spi.UsageEvent,
	matcher *usage.RateMatcher,
	strat spi.QuotaRefreshStrategySettings,
	pricingMode string,
	anchorAt, nowMs int64,
) (bool, int64) {
	pool := proto.BucketPoolKey(b.Group, b.Key)
	if pool == "" {
		return false, 0
	}
	period := proto.NormalizeBucketPeriod(*b)
	winMs := bucketWindowMs(period)
	rPct, rFrac := proto.RemoteBucketAnchor(*b)
	if b.RemotePercentage == nil {
		pctCopy, fracCopy := rPct, rFrac
		b.RemotePercentage, b.RemoteFraction = &pctCopy, &fracCopy
	}

	idleRollingReset := strat.CrossResetVirtualAnchor && proto.IsIdleRollingResetAnchor(*b, anchorAt, winMs)
	anchorFromReset := strat.CrossResetVirtualAnchor && b.ResetAt > 0 && nowMs >= b.ResetAt && anchorAt < b.ResetAt
	budUsd, budSrc, budConf, cycCost, cycTok, cycReqs := e.resolveLiveBucketBudget(key, tier, pool, period, b, rFrac, mine, unattributed, matcher, strat.BudgetSourceMode, pricingMode, anchorAt, winMs, anchorFromReset || idleRollingReset)

	effAnchorAt := anchorAt
	var estResetAt int64
	matchPool := func(ev spi.UsageEvent) bool { return proto.EventPoolKey(ev.Model) == pool }
	if idleRollingReset {
		// 官方满额未开窗时返回的 resetAt 仅是查询时刻+窗口时长占位；改从远端基准时刻起按首笔本地消费推算真实滚动重置点。
		effAnchorAt, estResetAt = usage.ResolveCrossResetWindowDESCByBillingTime(mine, matchPool, anchorAt, winMs, nowMs, false)
	} else if anchorFromReset {
		effAnchorAt, estResetAt = usage.ResolveCrossResetWindowDESCByBillingTime(mine, matchPool, b.ResetAt, winMs, nowMs, period == "weekly")
	}
	dCost, _, dReqs, dUnp := measurePoolWindowDESC(mine, pool, effAnchorAt, nowMs, matcher, pricingMode)
	projPct, projFrac, meta := usage.ProjectWindowQuota(
		rFrac, rPct, anchorAt, b.ResetAt, nowMs,
		dCost, dReqs, dUnp, budUsd, budSrc, budConf, e.lastReconcile(accID+"::"+b.Key),
		strat.FloorClampPct, strat.CrossResetVirtualAnchor,
	)
	if estResetAt > nowMs {
		meta.EstimatedResetAtMs = estResetAt
	} else if idleRollingReset {
		meta.ResetUnstarted = true
	}
	if !isLiveProjectionMeaningful(b, projPct, meta) {
		return false, estResetAt
	}
	b.Percentage = projPct
	fCopy := projFrac
	b.RemainingFraction = &fCopy
	b.Exhausted = rPct <= 0 && !meta.AnchorFromReset
	metaCopy := meta
	b.Live = &metaCopy
	e.LiveLog.LogProjection(strat.LocalCalcDebugLog, proto.PlatformID, accID, key, tier, b.Key, pricingMode, strat.BudgetSourceMode,
		anchorAt, b.ResetAt, nowMs, cycCost, cycReqs, cycTok, projPct, projFrac, strat.FloorClampPct, meta)
	return true, estResetAt
}

func (e *Engine) resolveLiveBucketBudget(
	key, tier, pool, period string,
	b *proto.QuotaBucket, rFrac float64,
	mine, unattributed []spi.UsageEvent,
	matcher *usage.RateMatcher,
	budgetMode, pricingMode string,
	anchorAt, winMs int64,
	anchorFromReset bool,
) (budUsd float64, budSrc string, budConf string, cycCost float64, cycTok int64, cycReqs int) {
	cycStart := resolveCycleStart(b.ResetAt, anchorAt, winMs)
	var cycUnp int
	var histTrunc bool
	var firstEv int64
	if anchorFromReset {
		if strings.EqualFold(strings.TrimSpace(budgetMode), "auto") || strings.TrimSpace(budgetMode) == "" {
			budgetMode = "ewma_prior"
		}
	} else {
		cycCost, cycTok, cycReqs, cycUnp = measurePoolWindowDESC(mine, pool, cycStart, anchorAt, matcher, pricingMode)
		histTrunc = usage.HasUnattributedEventsWindowDESC(unattributed, func(ev spi.UsageEvent) bool {
			return proto.EventPoolKey(ev.Model) == pool
		}, cycStart, anchorAt)
		firstEv = agFirstPoolEventMs(mine, pool, cycStart, anchorAt)
	}
	normTier := proto.NormalizeSubscriptionTier(tier)
	cross := resolveAGCrossWindow(e.Calibrator, key, normTier, pricingMode, pool, period)
	in := usage.QuotaBucketInput{
		HistoryID: key + "::" + b.Key, Platform: proto.PlatformID, AccountKey: key,
		Tier: normTier, PricingMode: pricingMode, TierPoolKey: agTierPoolKey(tier, period, pool),
		BucketKey: b.Key, PoolKey: pool, Period: period, Label: b.Label,
		RemainingFraction: rFrac, ResetTimeMs: b.ResetAt, WindowMs: winMs, FixedCadence: period == "weekly",
		PriorBudgetUsd: priorTierBudgetUsd(tier, period, pool), HistoryTruncated: histTrunc,
		FirstLocalEventMs: firstEv,
		CrossCheckBudgetUsd: cross.BudgetUsd, CrossCheckSource: cross.Source,
		CrossCheckWeight: cross.Weight, CrossCheckAccountOwned: cross.AccountOwned,
	}
	budUsd, budSrc, budConf = e.Calibrator.ResolveBudgetForMode(in, cycCost, cycTok, cycReqs, cycUnp, anchorAt, budgetMode)
	return budUsd, budSrc, budConf, cycCost, cycTok, cycReqs
}

func isLiveProjectionMeaningful(b *proto.QuotaBucket, projPct int, meta spi.LiveQuotaWindowMeta) bool {
	prevLive := b.Live
	if prevLive == nil {
		return meta.Projected || meta.AnchorFromReset || meta.ResetUnstarted
	}
	return b.Percentage != projPct ||
		prevLive.Projected != meta.Projected ||
		prevLive.AnchorFromReset != meta.AnchorFromReset ||
		prevLive.ResetUnstarted != meta.ResetUnstarted ||
		prevLive.EstimatedResetAtMs != meta.EstimatedResetAtMs ||
		prevLive.FloorClamped != meta.FloorClamped ||
		prevLive.DeltaRequests != meta.DeltaRequests ||
		math.Abs(prevLive.DeltaCostUsd-meta.DeltaCostUsd) >= 0.05 ||
		prevLive.BudgetSource != meta.BudgetSource ||
		math.Abs(prevLive.BudgetUsd-meta.BudgetUsd) >= 0.5
}

func (e *Engine) ClearLiveQuota(_ context.Context, acc spi.StoredAccount) (json.RawMessage, bool) {
	q := proto.DecodeQuota(acc)
	if q == nil || len(q.Buckets) == 0 {
		return nil, false
	}
	changed := false
	for i := range q.Buckets {
		b := &q.Buckets[i]
		if b.Live == nil && b.RemotePercentage == nil {
			continue
		}
		rPct, rFrac := proto.RemoteBucketAnchor(*b)
		b.Percentage = rPct
		fCopy := rFrac
		b.RemainingFraction = &fCopy
		b.Exhausted = rPct <= 0
		b.Live, b.RemotePercentage, b.RemoteFraction = nil, nil, nil
		changed = true
	}
	if !changed {
		return nil, false
	}
	return hostenv.MustMarshalJSON(q), true
}

func (e *Engine) FindResetDueWindow(ctx context.Context, acc spi.StoredAccount, nowMs int64, graceMs int64) (string, int64, bool) {
	if strategy, _ := e.strategyAndPricing(ctx); !strategy.ResetDueAutoVerify {
		return "", 0, false
	}
	q := proto.DecodeQuota(acc)
	if q == nil || q.IsForbidden || len(q.Buckets) == 0 {
		return "", 0, false
	}
	for _, b := range q.Buckets {
		rPct, _ := proto.RemoteBucketAnchor(b)
		if rPct < 100 && b.ResetAt > 0 && nowMs >= b.ResetAt+graceMs {
			return b.Key, b.ResetAt, true
		}
	}
	return "", 0, false
}

func (e *Engine) NeedsLowQuotaPreGuardVerify(_ context.Context, _ spi.StoredAccount, _ int64) (string, bool) {
	return "", false
}

func (e *Engine) EvaluateSmartRefresh(ctx context.Context, acc spi.StoredAccount, nowMs int64) (bool, string) {
	var cfg proto.SmartRefreshSettings
	if e.deps.LoadSettings != nil {
		cfg = e.deps.LoadSettings(ctx).SmartRefresh
	}
	if !cfg.Enabled || e.Scanner == nil {
		return false, ""
	}
	q := proto.DecodeQuota(acc)
	if q == nil || len(q.Buckets) == 0 {
		return false, ""
	}
	var triggered bool
	var reason string
	e.Scanner.WithSmartState(func(st *spi.SmartRefreshStatus, history *[]int64) {
		triggered, reason = evaluateSmartRefreshLocked(st, history, cfg, acc, q, nowMs)
	})
	return triggered, reason
}

func evaluateSmartRefreshLocked(st *spi.SmartRefreshStatus, history *[]int64, cfg proto.SmartRefreshSettings, acc spi.StoredAccount, q *proto.Quota, nowMs int64) (bool, string) {
	cutoff := nowMs - 3600*1000
	kept := (*history)[:0]
	for _, ts := range *history {
		if ts > cutoff {
			kept = append(kept, ts)
		}
	}
	*history = kept
	base5h, baseWeekly := proto.TierSmartRefreshThresholds(cfg, q.SubscriptionTier)
	cooldownSec := max(proto.MinSmartRefreshCooldownSec, cfg.MinCooldownSeconds)
	st.Enabled, st.Profile, st.ActiveAccountID, st.ActiveEmail, st.Tier = true, cfg.Profile, acc.ID, acc.Identity, q.SubscriptionTier
	st.Threshold5hPct, st.ThresholdWeeklyPct = base5h, baseWeekly
	st.HourlyRefreshesUsed, st.HourlyRefreshesMax, st.LastCheckAtMs = len(kept), cfg.MaxHourlyRefreshes, nowMs
	if st.DriftMultiplier <= 0 {
		st.DriftMultiplier = 1.0
	}
	populateSmartRefreshBucketStats(st, q.Buckets)
	if len(kept) >= cfg.MaxHourlyRefreshes {
		st.LastSkipReason = "hourly_cap"
		return false, ""
	}
	effCoolMs := int64(float64(cooldownSec*1000) * st.DriftMultiplier)
	if st.LastTriggeredAtMs > 0 && nowMs-st.LastTriggeredAtMs < effCoolMs {
		st.CooldownRemainingS = int((effCoolMs - (nowMs - st.LastTriggeredAtMs)) / 1000)
		st.LastSkipReason = "cooldown"
		return false, ""
	}
	st.CooldownRemainingS = 0
	return matchSmartRefreshTrigger(st, history, cfg, q.Buckets, base5h, baseWeekly, nowMs)
}

func populateSmartRefreshBucketStats(st *spi.SmartRefreshStatus, buckets []proto.QuotaBucket) {
	st.EstDrop5hPct, st.EstDropWeeklyPct, st.DeltaCostUsd, st.DeltaRequests = 0, 0, 0, 0
	for _, b := range buckets {
		if b.Live == nil {
			continue
		}
		if proto.NormalizeBucketPeriod(b) == "5h" {
			st.Budget5hUsd = b.Live.BudgetUsd
			if b.Live.EstimatedDropPct > st.EstDrop5hPct {
				st.EstDrop5hPct, st.DeltaCostUsd, st.DeltaRequests = b.Live.EstimatedDropPct, b.Live.DeltaCostUsd, b.Live.DeltaRequests
				st.ActivePool = proto.BucketPoolKey(b.Group, b.Key)
			}
		} else {
			st.BudgetWeeklyUsd = b.Live.BudgetUsd
			if b.Live.EstimatedDropPct > st.EstDropWeeklyPct {
				st.EstDropWeeklyPct = b.Live.EstimatedDropPct
			}
		}
	}
}

func matchSmartRefreshTrigger(st *spi.SmartRefreshStatus, history *[]int64, cfg proto.SmartRefreshSettings, buckets []proto.QuotaBucket, base5h, baseWeekly float64, nowMs int64) (bool, string) {
	for _, b := range buckets {
		if b.Live == nil || !b.Live.Projected {
			continue
		}
		th5h, thW := base5h, baseWeekly
		if cfg.LowQuotaAccelerate && proto.BucketFraction(b) <= 0.20 {
			th5h = math.Max(2.0, th5h*0.5)
			thW = math.Max(1.0, thW*0.5)
		}
		period := proto.NormalizeBucketPeriod(b)
		if period == "5h" && b.Live.EstimatedDropPct >= th5h {
			st.Threshold5hPct, st.EstDrop5hPct, st.LastTriggeredAtMs, st.LastTriggerReason, st.LastSkipReason = th5h, b.Live.EstimatedDropPct, nowMs, "5h_drop_threshold", ""
			*history = append(*history, nowMs)
			return true, "5h_drop_threshold"
		}
		if period == "weekly" && b.Live.EstimatedDropPct >= thW {
			st.ThresholdWeeklyPct, st.EstDropWeeklyPct, st.LastTriggeredAtMs, st.LastTriggerReason, st.LastSkipReason = thW, b.Live.EstimatedDropPct, nowMs, "weekly_drop_threshold", ""
			*history = append(*history, nowMs)
			return true, "weekly_drop_threshold"
		}
	}
	return false, ""
}
