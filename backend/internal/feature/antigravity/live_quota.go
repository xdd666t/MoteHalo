package antigravity

import (
	"context"
	"encoding/json"
	"math"
	"sort"
	"strings"
	"time"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/ai/usage"
)

func (p *Plugin) ResolveEventModelGroup(model string) string {
	return eventPoolKey(model)
}

func (p *Plugin) ShouldAutoRefreshAccount(ctx context.Context, acc spi.StoredAccount, force bool) bool {
	return p.shouldAllowAGAutoRefresh(ctx, acc, force)
}

func (p *Plugin) ResolveActiveQuotaCycle(_ context.Context, acc spi.StoredAccount, nowMs int64) (int64, int64, int64, bool) {
	q := decodeQuota(acc)
	if q == nil || len(q.Buckets) == 0 {
		return 0, 0, 0, false
	}
	var bestReset int64
	for _, b := range q.Buckets {
		if normalizeBucketPeriod(b) != "weekly" || b.ResetAt <= 0 {
			continue
		}
		if b.ResetAt > nowMs && (bestReset == 0 || b.ResetAt < bestReset) {
			bestReset = b.ResetAt
		}
	}
	if bestReset == 0 {
		for _, b := range q.Buckets {
			if normalizeBucketPeriod(b) == "weekly" && b.ResetAt > bestReset {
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

func normalizeBucketPeriod(b QuotaBucket) string {
	p := strings.ToLower(strings.TrimSpace(b.Period))
	if p == "weekly" || p == "5h" {
		return p
	}
	if strings.Contains(strings.ToLower(b.Key), "weekly") {
		return "weekly"
	}
	return "5h"
}

func remoteBucketAnchor(b QuotaBucket) (int, float64) {
	if b.RemotePercentage != nil {
		pct := hostenv.ClampQuotaInt(*b.RemotePercentage)
		frac := float64(pct) / 100.0
		if b.RemoteFraction != nil {
			frac = usage.ClampFloat(*b.RemoteFraction, 0, 1)
		}
		return pct, frac
	}
	if b.Live != nil && b.Live.Projected && !b.Live.AnchorFromReset {
		return hostenv.ClampQuotaInt(b.Live.AnchorPercentage), usage.ClampFloat(b.Live.AnchorFraction, 0, 1)
	}
	return hostenv.ClampQuotaInt(b.Percentage), bucketFraction(b)
}

func (p *Plugin) lastReconcile(key string) *usage.LiveReconcileRecord {
	p.reconcileMu.RLock()
	rec, ok := p.reconciles[key]
	p.reconcileMu.RUnlock()
	if !ok {
		return nil
	}
	cp := rec
	return &cp
}

func (p *Plugin) setReconcile(key string, rec usage.LiveReconcileRecord) {
	p.reconcileMu.Lock()
	if p.reconciles == nil {
		p.reconciles = make(map[string]usage.LiveReconcileRecord)
	}
	p.reconciles[key] = rec
	p.reconcileMu.Unlock()
}

func (p *Plugin) strategyAndPricing(ctx context.Context) (spi.QuotaRefreshStrategySettings, string) {
	gs := spi.DefaultGlobalAISettings()
	if p.svc.Store != nil {
		gs = p.svc.Store.GetGlobalSettings(ctx)
	}
	return spi.ResolvePlatformQuotaStrategy(gs, p.Descriptor())
}

func agPairRatioKey(tier, pool string) string {
	t := normalizeSubscriptionTier(tier)
	if t == "" {
		t = "FREE"
	}
	return PlatformID + "::" + t + "::" + strings.ToLower(strings.TrimSpace(pool))
}

func resolveAGCrossWindow(cal *usage.QuotaCalibrator, key, tier, pricingMode, pool, period string) (float64, string) {
	if cal == nil || pool == "" {
		return 0, ""
	}
	pairKey := agPairRatioKey(tier, pool)
	if period == "5h" {
		if bud, src, ok := cal.ResolveCrossWindowBudgetScoped(key+"::"+pool+":weekly", tier, pricingMode, agTierPoolKey(tier, "weekly", pool), pairKey, true); ok {
			return bud, src
		}
		return 0, ""
	}
	if bud, src, ok := cal.ResolveCrossWindowBudgetScoped(key+"::"+pool+":5h", tier, pricingMode, agTierPoolKey(tier, "5h", pool), pairKey, false); ok {
		return bud, src
	}
	return 0, ""
}

func (p *Plugin) OnQuotaUpdated(ctx context.Context, acc spi.StoredAccount, prevQuotaRaw json.RawMessage, prevAnchorMs int64) {
	q := decodeQuota(acc)
	if q == nil || p.calibrator == nil || p.scanner == nil {
		return
	}
	defer p.invalidateCalibration()
	nowMs := time.Now().UnixMilli()
	obsAtMs := q.UpdatedAt
	if obsAtMs <= 0 || obsAtMs > nowMs {
		obsAtMs = nowMs
	}
	strat, pricingMode := p.strategyAndPricing(ctx)
	res, _ := p.ScanOrFetchEvents(ctx, spi.UsageScanReq{BypassThrottle: false, PricingMode: pricingMode})
	key := p.UsageAccountKey(acc)
	rates := p.PricingRates()

	var prevQ *Quota
	if len(prevQuotaRaw) > 0 {
		if decoded, ok := hostenv.UnmarshalJSON[Quota](prevQuotaRaw); ok {
			prevQ = &decoded
		}
	}
	prevByKey := make(map[string]QuotaBucket)
	if prevQ != nil {
		for _, pb := range prevQ.Buckets {
			prevByKey[pb.Key] = pb
		}
		if prevAnchorMs <= 0 {
			prevAnchorMs = prevQ.UpdatedAt
		}
	}

	var mine []spi.UsageEvent
	for _, ev := range res.Events {
		if strings.EqualFold(ev.AccountEmail, key) {
			mine = append(mine, ev)
		}
	}

	tier := spi.NonEmptyOr(q.SubscriptionTier, "FREE")
	anyAnchorChanged := prevQ == nil
	type poolDropPair struct {
		drop5h, dropWk   float64
		reset5h, resetWk bool
	}
	poolDrops := make(map[string]*poolDropPair)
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
		cycStart := obsAtMs - winMs
		if b.ResetAt > obsAtMs {
			cycStart = b.ResetAt - winMs
		}
		obsCost, obsTok, obsReqs, unp := p.measurePoolWindow(mine, pool, cycStart, obsAtMs, rates, pricingMode)
		histTrunc := usage.HasUnattributedEventsWindow(res.Events, func(ev spi.UsageEvent) bool {
			return eventPoolKey(ev.Model) == pool
		}, cycStart, obsAtMs)
		nextPct, nextFrac := remoteBucketAnchor(b)
		if prevB, hadPrev := prevByKey[b.Key]; hadPrev {
			prevPct, _ := remoteBucketAnchor(prevB)
			if prevPct != nextPct {
				anyAnchorChanged = true
			}
		} else {
			anyAnchorChanged = true
		}
		normTier := normalizeSubscriptionTier(tier)
		firstEv := agFirstPoolEventMs(mine, pool, cycStart, obsAtMs)
		crossBud, crossSrc := resolveAGCrossWindow(p.calibrator, key, normTier, pricingMode, pool, period)
		in := usage.QuotaBucketInput{
			HistoryID: key + "::" + b.Key, Platform: PlatformID, AccountKey: key,
			Tier: normTier, PricingMode: pricingMode, TierPoolKey: agTierPoolKey(tier, period, pool),
			BucketKey: b.Key, PoolKey: pool, Period: period, Label: b.Label,
			RemainingFraction: nextFrac, ResetTimeMs: b.ResetAt, WindowMs: winMs,
			PriorBudgetUsd: priorTierBudgetUsd(tier, period, pool), HistoryTruncated: histTrunc,
			FirstLocalEventMs: firstEv, CrossCheckBudgetUsd: crossBud, CrossCheckSource: crossSrc,
		}

		suppressed := false
		if prevB, hadPrev := prevByKey[b.Key]; hadPrev && prevAnchorMs > 0 {
			prevAnchorPct, prevAnchorFrac := remoteBucketAnchor(prevB)
			prevProjFrac := bucketFraction(prevB)
			effAnchorAt := prevAnchorMs
			if strat.CrossResetVirtualAnchor && prevB.ResetAt > 0 && obsAtMs >= prevB.ResetAt && prevAnchorMs < prevB.ResetAt {
				effAnchorAt = prevB.ResetAt
			}
			dCost, _, dReqs, dUnp := p.measurePoolWindow(mine, pool, effAnchorAt, obsAtMs, rates, pricingMode)
			kind, corrPct, blockMem := usage.ClassifyReconcileOutcome(prevAnchorFrac, prevProjFrac, nextFrac, prevB.ResetAt, b.ResetAt, dReqs)
			pd := poolDrops[pool]
			if pd == nil {
				pd = &poolDropPair{}
				poolDrops[pool] = pd
			}
			if period == "5h" {
				pd.drop5h = prevAnchorFrac - nextFrac
				pd.reset5h = kind == "reset_aligned"
			} else {
				pd.dropWk = prevAnchorFrac - nextFrac
				pd.resetWk = kind == "reset_aligned"
			}
			p.setReconcile(acc.ID+"::"+b.Key, usage.LiveReconcileRecord{
				AtMs: nowMs, CorrectionDeltaPct: corrPct, Kind: kind,
			})
			suppressed = strat.RemoteGapAntiPollution && blockMem
			budUsd, budSrc := in.PriorBudgetUsd, "prior"
			if prevB.Live != nil && prevB.Live.BudgetUsd > 0 {
				budUsd = prevB.Live.BudgetUsd
				budSrc = prevB.Live.BudgetSource
			}
			p.liveLog.LogReconcile(strat.LocalCalcDebugLog, PlatformID, acc.ID, key, tier, b.Key, pricingMode, strat.BudgetSourceMode,
				prevAnchorPct, prevAnchorFrac, prevAnchorMs, b.ResetAt, nowMs, prevProjFrac, nextFrac, nextPct,
				dCost, dReqs, dUnp, budUsd, budSrc, kind, corrPct, suppressed)
		}

		p.calibrator.ObserveAndEstimateWithOpts(in, obsCost, obsTok, obsReqs, unp, obsAtMs, suppressed)
	}
	for pool, pd := range poolDrops {
		if !pd.reset5h && !pd.resetWk && pd.drop5h >= 0.01 && pd.dropWk >= 0.002 {
			p.calibrator.RecordWindowPairRatio(agPairRatioKey(tier, pool), pd.drop5h, pd.dropWk, obsAtMs)
		}
	}
	p.scanner.smartMu.Lock()
	if anyAnchorChanged {
		p.scanner.smartStatus.DriftMultiplier = 1.0
	} else {
		cur := p.scanner.smartStatus.DriftMultiplier
		switch {
		case cur < 1.5:
			p.scanner.smartStatus.DriftMultiplier = 1.5
		case cur < 2.0:
			p.scanner.smartStatus.DriftMultiplier = 2.0
		default:
			p.scanner.smartStatus.DriftMultiplier = 3.0
		}
	}
	p.scanner.smartMu.Unlock()
}

func (p *Plugin) ProjectLiveQuota(ctx context.Context, acc spi.StoredAccount, nowMs int64) (json.RawMessage, bool) {
	q := decodeQuota(acc)
	if q == nil || len(q.Buckets) == 0 || q.IsForbidden || p.scanner == nil {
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

	strat, pricingMode := p.strategyAndPricing(ctx)
	idx, matcher, epoch := p.getLiveQuotaIndex(ctx)
	key := p.UsageAccountKey(acc)
	wm := agProjWatermark{
		indexEpoch:  epoch,
		accountKey:  key,
		anchorAt:    anchorAt,
		quota:       string(acc.Quota),
		pricingMode: pricingMode,
		budgetMode:  strat.BudgetSourceMode,
		floorClamp:  strat.FloorClampPct,
		crossReset:  strat.CrossResetVirtualAnchor,
	}
	if p.shouldSkipLiveProjection(acc.ID, wm, nowMs) {
		return nil, false
	}

	mine := idx.byAccount[key]

	tier := spi.NonEmptyOr(q.SubscriptionTier, "FREE")
	changed := false
	var validUntil int64
	// 本机时钟漂移时，未来记录进入统计窗口也需要重新投影。
	if n := sort.Search(len(mine), func(i int) bool { return mine[i].TimestampMs <= nowMs }); n > 0 {
		validUntil = mine[n-1].TimestampMs
	}
	for i := range q.Buckets {
		b := &q.Buckets[i]
		if b.ResetAt > nowMs && (validUntil == 0 || b.ResetAt < validUntil) {
			validUntil = b.ResetAt
		}
		pool := bucketPoolKey(b.Group, b.Key)
		if pool == "" {
			continue
		}
		period := normalizeBucketPeriod(*b)
		winMs := int64(agFiveHoursMs)
		if period == "weekly" {
			winMs = agSevenDaysMs
		}
		rPct, rFrac := remoteBucketAnchor(*b)
		if b.RemotePercentage == nil {
			pctCopy, fracCopy := rPct, rFrac
			b.RemotePercentage = &pctCopy
			b.RemoteFraction = &fracCopy
		}

		weeklyBlocked := period == "5h" && isGroupWeeklyActiveExhausted(q, normalizeAGGroupKey(*b), nowMs)
		anchorFromReset := !weeklyBlocked && strat.CrossResetVirtualAnchor && b.ResetAt > 0 && nowMs >= b.ResetAt && anchorAt < b.ResetAt
		cycStart := anchorAt - winMs
		if b.ResetAt > anchorAt {
			cycStart = b.ResetAt - winMs
		}
		var cycCost float64
		var cycTok int64
		var cycReqs, cycUnp int
		var histTrunc bool
		budgetMode := strat.BudgetSourceMode
		if anchorFromReset {
			// 跨过 ResetAt 虚拟 100% 起点时，旧 rFrac 属于上一周期，预算走历史记忆/先验，禁止混算新周期消费。
			if strings.EqualFold(strings.TrimSpace(budgetMode), "auto") || strings.TrimSpace(budgetMode) == "" {
				budgetMode = "ewma_prior"
			}
			cycStart = b.ResetAt
		} else {
			// 周期实测必须严格截止到 anchorAt，与远端锚点 rFrac 时间对齐，禁止把锚点后增量消费混入预算反推。
			cycCost, cycTok, cycReqs, cycUnp = p.measurePoolWindowDESC(mine, pool, cycStart, anchorAt, matcher, pricingMode)
			histTrunc = usage.HasUnattributedEventsWindowDESC(idx.unattributed, func(ev spi.UsageEvent) bool {
				return eventPoolKey(ev.Model) == pool
			}, cycStart, anchorAt)
		}
		normTier := normalizeSubscriptionTier(tier)
		var firstEv int64
		if !anchorFromReset {
			firstEv = agFirstPoolEventMs(mine, pool, cycStart, anchorAt)
		}
		crossBud, crossSrc := resolveAGCrossWindow(p.calibrator, key, normTier, pricingMode, pool, period)
		in := usage.QuotaBucketInput{
			HistoryID: key + "::" + b.Key, Platform: PlatformID, AccountKey: key,
			Tier: normTier, PricingMode: pricingMode, TierPoolKey: agTierPoolKey(tier, period, pool),
			BucketKey: b.Key, PoolKey: pool, Period: period, Label: b.Label,
			RemainingFraction: rFrac, ResetTimeMs: b.ResetAt, WindowMs: winMs,
			PriorBudgetUsd: priorTierBudgetUsd(tier, period, pool), HistoryTruncated: histTrunc,
			FirstLocalEventMs: firstEv, CrossCheckBudgetUsd: crossBud, CrossCheckSource: crossSrc,
		}
		budUsd, budSrc, budConf := p.calibrator.ResolveBudgetForMode(in, cycCost, cycTok, cycReqs, cycUnp, anchorAt, budgetMode)

		effAnchorAt := anchorAt
		var estResetAt int64
		if anchorFromReset {
			effAnchorAt, estResetAt = usage.ResolveCrossResetWindowDESC(
				mine,
				func(ev spi.UsageEvent) bool { return eventPoolKey(ev.Model) == pool },
				b.ResetAt,
				winMs,
				nowMs,
				period == "weekly",
			)
		}
		dCost, _, dReqs, dUnp := p.measurePoolWindowDESC(mine, pool, effAnchorAt, nowMs, matcher, pricingMode)
		lastRec := p.lastReconcile(acc.ID + "::" + b.Key)

		projPct, projFrac, meta := usage.ProjectWindowQuota(
			rFrac, rPct, anchorAt, b.ResetAt, nowMs,
			dCost, dReqs, dUnp, budUsd, budSrc, budConf, lastRec,
			strat.FloorClampPct, strat.CrossResetVirtualAnchor,
		)
		if estResetAt > nowMs {
			meta.EstimatedResetAtMs = estResetAt
			if validUntil == 0 || estResetAt < validUntil {
				validUntil = estResetAt
			}
		}

		prevLive := b.Live
		meaningful := prevLive == nil && (meta.Projected || meta.AnchorFromReset)
		if prevLive != nil {
			meaningful = b.Percentage != projPct ||
				prevLive.Projected != meta.Projected ||
				prevLive.AnchorFromReset != meta.AnchorFromReset ||
				prevLive.EstimatedResetAtMs != meta.EstimatedResetAtMs ||
				prevLive.FloorClamped != meta.FloorClamped ||
				prevLive.DeltaRequests != meta.DeltaRequests ||
				math.Abs(prevLive.DeltaCostUsd-meta.DeltaCostUsd) >= 0.05 ||
				prevLive.BudgetSource != meta.BudgetSource ||
				math.Abs(prevLive.BudgetUsd-meta.BudgetUsd) >= 0.5
		}
		if !meaningful {
			continue
		}

		b.Percentage = projPct
		fCopy := projFrac
		b.RemainingFraction = &fCopy
		b.Exhausted = rPct <= 0 && !meta.AnchorFromReset
		metaCopy := meta
		b.Live = &metaCopy
		changed = true

		p.liveLog.LogProjection(strat.LocalCalcDebugLog, PlatformID, acc.ID, key, tier, b.Key, pricingMode, strat.BudgetSourceMode,
			anchorAt, b.ResetAt, nowMs, cycCost, cycReqs, cycTok, projPct, projFrac, strat.FloorClampPct, meta)
	}
	if !changed {
		p.recordLiveProjection(acc.ID, wm, nowMs, validUntil)
		return nil, false
	}
	out := hostenv.MustMarshalJSON(q)
	wm.quota = string(out)
	p.recordLiveProjection(acc.ID, wm, nowMs, validUntil)
	return out, true
}

func (p *Plugin) ClearLiveQuota(_ context.Context, acc spi.StoredAccount) (json.RawMessage, bool) {
	q := decodeQuota(acc)
	if q == nil || len(q.Buckets) == 0 {
		return nil, false
	}
	changed := false
	for i := range q.Buckets {
		b := &q.Buckets[i]
		if b.Live == nil && b.RemotePercentage == nil {
			continue
		}
		rPct, rFrac := remoteBucketAnchor(*b)
		b.Percentage = rPct
		fCopy := rFrac
		b.RemainingFraction = &fCopy
		b.Exhausted = rPct <= 0
		b.Live = nil
		b.RemotePercentage = nil
		b.RemoteFraction = nil
		changed = true
	}
	if !changed {
		return nil, false
	}
	return hostenv.MustMarshalJSON(q), true
}

func (p *Plugin) FindResetDueWindow(ctx context.Context, acc spi.StoredAccount, nowMs int64, graceMs int64) (string, int64, bool) {
	if strategy, _ := p.strategyAndPricing(ctx); !strategy.ResetDueAutoVerify {
		return "", 0, false
	}
	q := decodeQuota(acc)
	if q == nil || q.IsForbidden || len(q.Buckets) == 0 {
		return "", 0, false
	}
	for _, b := range q.Buckets {
		rPct, _ := remoteBucketAnchor(b)
		if rPct < 100 && b.ResetAt > 0 && nowMs >= b.ResetAt+graceMs {
			return b.Key, b.ResetAt, true
		}
	}
	return "", 0, false
}

func (p *Plugin) NeedsLowQuotaPreGuardVerify(_ context.Context, _ spi.StoredAccount, _ int64) (string, bool) {
	return "", false
}

func (p *Plugin) EvaluateSmartRefresh(ctx context.Context, acc spi.StoredAccount, nowMs int64) (bool, string) {
	cfg := p.loadSettings(ctx).SmartRefresh
	if !cfg.Enabled || p.scanner == nil {
		return false, ""
	}
	q := decodeQuota(acc)
	if q == nil || len(q.Buckets) == 0 {
		return false, ""
	}
	p.scanner.smartMu.Lock()
	defer p.scanner.smartMu.Unlock()
	cutoff := nowMs - 3600*1000
	kept := p.scanner.smartHistory[:0]
	for _, ts := range p.scanner.smartHistory {
		if ts > cutoff {
			kept = append(kept, ts)
		}
	}
	p.scanner.smartHistory = kept
	base5h, baseWeekly := TierSmartRefreshThresholds(cfg, q.SubscriptionTier)
	cooldownSec := max(MinSmartRefreshCooldownSec, cfg.MinCooldownSeconds)
	st := &p.scanner.smartStatus
	st.Enabled, st.Profile, st.ActiveAccountID, st.ActiveEmail, st.Tier = true, cfg.Profile, acc.ID, acc.Identity, q.SubscriptionTier
	st.Threshold5hPct, st.ThresholdWeeklyPct = base5h, baseWeekly
	st.HourlyRefreshesUsed, st.HourlyRefreshesMax, st.LastCheckAtMs = len(kept), cfg.MaxHourlyRefreshes, nowMs
	if st.DriftMultiplier <= 0 {
		st.DriftMultiplier = 1.0
	}
	st.EstDrop5hPct = 0
	st.EstDropWeeklyPct = 0
	st.DeltaCostUsd = 0
	st.DeltaRequests = 0

	for _, b := range q.Buckets {
		if b.Live == nil {
			continue
		}
		if normalizeBucketPeriod(b) == "5h" {
			st.Budget5hUsd = b.Live.BudgetUsd
			if b.Live.EstimatedDropPct > st.EstDrop5hPct {
				st.EstDrop5hPct = b.Live.EstimatedDropPct
				st.DeltaCostUsd = b.Live.DeltaCostUsd
				st.DeltaRequests = b.Live.DeltaRequests
				st.ActivePool = bucketPoolKey(b.Group, b.Key)
			}
		} else {
			st.BudgetWeeklyUsd = b.Live.BudgetUsd
			if b.Live.EstimatedDropPct > st.EstDropWeeklyPct {
				st.EstDropWeeklyPct = b.Live.EstimatedDropPct
			}
		}
	}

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
	for _, b := range q.Buckets {
		if b.Live == nil || !b.Live.Projected {
			continue
		}
		th5h, thW := base5h, baseWeekly
		if cfg.LowQuotaAccelerate && bucketFraction(b) <= 0.20 {
			th5h = math.Max(2.0, th5h*0.5)
			thW = math.Max(1.0, thW*0.5)
		}
		period := normalizeBucketPeriod(b)
		if period == "5h" && b.Live.EstimatedDropPct >= th5h {
			st.Threshold5hPct, st.EstDrop5hPct, st.LastTriggeredAtMs, st.LastTriggerReason, st.LastSkipReason = th5h, b.Live.EstimatedDropPct, nowMs, "5h_drop_threshold", ""
			p.scanner.smartHistory = append(p.scanner.smartHistory, nowMs)
			return true, "5h_drop_threshold"
		}
		if period == "weekly" && b.Live.EstimatedDropPct >= thW {
			st.ThresholdWeeklyPct, st.EstDropWeeklyPct, st.LastTriggeredAtMs, st.LastTriggerReason, st.LastSkipReason = thW, b.Live.EstimatedDropPct, nowMs, "weekly_drop_threshold", ""
			p.scanner.smartHistory = append(p.scanner.smartHistory, nowMs)
			return true, "weekly_drop_threshold"
		}
	}
	return false, ""
}
