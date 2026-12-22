package telemetry

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/usage"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/feature/codex/proto"
)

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
	return spi.ResolvePlatformQuotaStrategy(gs, e.deps.Descriptor())
}

func (e *Engine) ShouldAutoRefreshAccount(ctx context.Context, acc spi.StoredAccount, force bool) bool {
	pl := proto.DecodePayload(acc)
	if pl.AuthMode == "apikey" || pl.DeviceRestricted || pl.TokenRevoked {
		return false
	}
	if force {
		return true
	}
	if acc.RequiresReauth || acc.Status == "banned" || acc.Status == "disabled" {
		return false
	}
	cfg := e.deps.LoadSettings(ctx)
	if len(cfg.RefreshPlanFilter) == 0 {
		return true
	}
	pt := strings.ToUpper(strings.TrimSpace(spi.NonEmptyOr(pl.PlanType, "FREE")))
	for _, allow := range cfg.RefreshPlanFilter {
		if allow == pt {
			return true
		}
	}
	return false
}

func (e *Engine) ResolveActiveQuotaCycle(_ context.Context, acc spi.StoredAccount, nowMs int64) (int64, int64, int64, bool) {
	q := proto.DecodeQuota(acc)
	if q == nil || !q.WeeklyPresent || q.WeeklyResetAt <= 0 {
		return 0, 0, 0, false
	}
	winMs := int64(proto.SevenDaysMs)
	if q.WeeklyWindowMinutes > 0 {
		winMs = q.WeeklyWindowMinutes * 60 * 1000
	}
	startMs := q.WeeklyResetAt - winMs
	if startMs <= 0 || startMs >= nowMs {
		startMs = nowMs - winMs
	}
	return startMs, nowMs, q.WeeklyResetAt, true
}

func resolveCodexCrossWindow(cal *usage.QuotaCalibrator, key, legacyKey, tier, pricingMode, period string) usage.CrossWindowRef {
	if cal == nil {
		return usage.CrossWindowRef{}
	}
	pairKey := CodexTierPoolKey(tier, "pair")
	if strings.EqualFold(period, "5h") {
		legacy7d := ""
		if legacyKey != "" {
			legacy7d = "codex:7d:" + legacyKey
		}
		if ref, ok := cal.ResolveCrossWindowRefScopedWithLegacy("codex:7d:"+key, legacy7d, tier, pricingMode, CodexTierPoolKey(tier, "weekly"), pairKey, true); ok {
			return ref
		}
		return usage.CrossWindowRef{}
	}
	legacy5h := ""
	if legacyKey != "" {
		legacy5h = "codex:5h:" + legacyKey
	}
	if ref, ok := cal.ResolveCrossWindowRefScopedWithLegacy("codex:5h:"+key, legacy5h, tier, pricingMode, CodexTierPoolKey(tier, "5h"), pairKey, false); ok {
		return ref
	}
	return usage.CrossWindowRef{}
}

type observeWindowSpec struct {
	bucketKey   string
	period      string
	label       string
	nextPct     int
	nextReset   int64
	winMins     int64
	defWinMs    int64
	prevPresent bool
	prevPct     int
	prevRemote  *int
	prevLive    *spi.LiveQuotaWindowMeta
	prevReset   int64
}

func (e *Engine) OnQuotaUpdated(ctx context.Context, acc spi.StoredAccount, prevQuotaRaw json.RawMessage, prevAnchorMs int64) {
	pl := proto.DecodePayload(acc)
	q := proto.DecodeQuota(acc)
	if q == nil || e.Calibrator == nil || pl.AuthMode == "apikey" {
		return
	}
	nowMs := time.Now().UnixMilli()
	obsAtMs := q.UpdatedAt
	if obsAtMs <= 0 || obsAtMs > nowMs {
		obsAtMs = nowMs
	}
	strat, pricingMode := e.strategyAndPricing(ctx)
	res, err := e.ScanOrFetchEvents(ctx, spi.UsageScanReq{PricingMode: pricingMode})
	if err != nil {
		return
	}
	prevQ, prevAnchorMs := decodePrevQuota(prevQuotaRaw, prevAnchorMs)
	e.refreshAccountKeyCache(ctx)
	key := e.UsageAccountKey(acc)
	tier := spi.NonEmptyOr(pl.PlanType, "FREE")
	rates := usage.MergePricingRates(e.PricingRates(), usage.DefaultStandardLLMRates())

	var drop5h, drop7d float64
	var reset5h, reset7d bool
	if q.HourlyPresent {
		spec := buildHourlyObserveSpec(q, prevQ)
		drop5h, reset5h = e.observeQuotaWindow(acc.ID, key, tier, pricingMode, strat, q, prevQ, res.Events, rates, obsAtMs, nowMs, prevAnchorMs, spec)
	}
	if q.WeeklyPresent {
		spec := buildWeeklyObserveSpec(q, prevQ)
		drop7d, reset7d = e.observeQuotaWindow(acc.ID, key, tier, pricingMode, strat, q, prevQ, res.Events, rates, obsAtMs, nowMs, prevAnchorMs, spec)
	}
	if q.HourlyPresent && q.WeeklyPresent && !reset5h && !reset7d && drop5h >= 0.01 && drop7d >= 0.002 {
		e.Calibrator.RecordWindowPairRatio(CodexTierPoolKey(tier, "pair"), drop5h, drop7d, obsAtMs)
	}
	e.updateSmartRefreshDrift(q, prevQ)
}

func decodePrevQuota(prevQuotaRaw json.RawMessage, prevAnchorMs int64) (*proto.Quota, int64) {
	if len(prevQuotaRaw) == 0 {
		return nil, prevAnchorMs
	}
	decoded, ok := hostenv.UnmarshalJSON[proto.Quota](prevQuotaRaw)
	if !ok {
		return nil, prevAnchorMs
	}
	if prevAnchorMs <= 0 {
		prevAnchorMs = decoded.UpdatedAt
	}
	return &decoded, prevAnchorMs
}

func buildHourlyObserveSpec(q, prevQ *proto.Quota) observeWindowSpec {
	spec := observeWindowSpec{
		bucketKey: "5h", period: "5h", label: i18n.T("codex.usageLabel5h"),
		nextPct: q.HourlyPercentage, nextReset: q.HourlyResetAt,
		winMins: q.HourlyWindowMinutes, defWinMs: proto.FiveHoursMs,
	}
	if prevQ != nil && prevQ.HourlyPresent {
		spec.prevPresent = true
		spec.prevPct, spec.prevRemote, spec.prevLive, spec.prevReset = prevQ.HourlyPercentage, prevQ.HourlyRemotePercentage, prevQ.HourlyLive, prevQ.HourlyResetAt
	}
	return spec
}

func buildWeeklyObserveSpec(q, prevQ *proto.Quota) observeWindowSpec {
	spec := observeWindowSpec{
		bucketKey: "7d", period: "weekly", label: i18n.T("codex.usageLabel7d"),
		nextPct: q.WeeklyPercentage, nextReset: q.WeeklyResetAt,
		winMins: q.WeeklyWindowMinutes, defWinMs: proto.SevenDaysMs,
	}
	if prevQ != nil && prevQ.WeeklyPresent {
		spec.prevPresent = true
		spec.prevPct, spec.prevRemote, spec.prevLive, spec.prevReset = prevQ.WeeklyPercentage, prevQ.WeeklyRemotePercentage, prevQ.WeeklyLive, prevQ.WeeklyResetAt
	}
	return spec
}

func (e *Engine) observeQuotaWindow(
	accID, key, tier, pricingMode string,
	strat spi.QuotaRefreshStrategySettings,
	q, prevQ *proto.Quota,
	events []spi.UsageEvent,
	rates []spi.PricingRate,
	obsAtMs, nowMs, prevAnchorMs int64,
	spec observeWindowSpec,
) (float64, bool) {
	winMs := spec.defWinMs
	if spec.winMins > 0 {
		winMs = spec.winMins * 60 * 1000
	}
	cycStart := obsAtMs - winMs
	if spec.nextReset > obsAtMs {
		cycStart = spec.nextReset - winMs
	}
	matchAcc := func(ev spi.UsageEvent) bool { return strings.EqualFold(ev.AccountEmail, key) }
	cost, toks, reqs, unp := usage.SumEventsWindow(events, matchAcc, nil, cycStart, obsAtMs, rates, pricingMode)
	histTrunc := usage.HasUnattributedEventsWindow(events, nil, cycStart, obsAtMs)
	nextFrac := usage.ClampFloat(float64(spec.nextPct)/100.0, 0, 1)
	if spec.bucketKey == "7d" {
		nextFrac = 1 - q.WeeklyUsed()/100
	}

	realDrop, isReset, suppressed := e.reconcileObservedWindow(accID, key, tier, pricingMode, strat, prevQ, events, matchAcc, rates, obsAtMs, nowMs, prevAnchorMs, nextFrac, spec)

	var extraCPs []usage.QuotaCheckpointInput
	var firstEv int64
	if spec.bucketKey == "7d" {
		extraCPs, firstEv = e.codexWeeklyStreamCheckpoints(q, key, events, cycStart, obsAtMs, rates, pricingMode)
	} else {
		firstEv = codexFirstEventInWindow(events, key, cycStart, obsAtMs)
	}
	in := e.buildCodexBucketInput(q, key, tier, pricingMode, spec.bucketKey, spec.period, spec.label, nextFrac, spec.nextReset, winMs, histTrunc, firstEv, extraCPs)
	e.Calibrator.ObserveAndEstimateWithOpts(in, cost, toks, reqs, unp, obsAtMs, suppressed)
	return realDrop, isReset
}

func (e *Engine) reconcileObservedWindow(
	accID, key, tier, pricingMode string,
	strat spi.QuotaRefreshStrategySettings,
	prevQ *proto.Quota,
	events []spi.UsageEvent,
	matchAcc func(spi.UsageEvent) bool,
	rates []spi.PricingRate,
	obsAtMs, nowMs, prevAnchorMs int64,
	nextFrac float64,
	spec observeWindowSpec,
) (realDrop float64, isReset bool, suppressed bool) {
	if !spec.prevPresent || prevAnchorMs <= 0 {
		return 0, false, false
	}
	prevAnchorPct := proto.RemoteAnchorPct(spec.prevPct, spec.prevRemote, spec.prevLive)
	prevAnchorFrac := float64(prevAnchorPct) / 100.0
	if spec.bucketKey == "7d" && prevQ != nil {
		prevAnchorFrac = 1 - prevQ.WeeklyUsed()/100
	}
	prevProjFrac := usage.ClampFloat(float64(spec.prevPct)/100.0, 0, 1)
	effAnchor := prevAnchorMs
	if strat.CrossResetVirtualAnchor && spec.prevReset > 0 && obsAtMs >= spec.prevReset && prevAnchorMs < spec.prevReset {
		winMs := resolveWindowSpanMs(spec.winMins, spec.defWinMs)
		eventsDESC := usage.EnsureSortedDESC(events)
		effAnchor, _ = usage.ResolveCrossResetWindowDESC(eventsDESC, matchAcc, spec.prevReset, winMs, obsAtMs, spec.period == "weekly")
	}
	dCost, _, dReqs, dUnp := usage.SumEventsWindow(events, matchAcc, nil, effAnchor, obsAtMs, rates, pricingMode)
	kind, corrPct, blockMem := usage.ClassifyReconcileOutcome(prevAnchorFrac, prevProjFrac, nextFrac, spec.prevReset, spec.nextReset, dReqs)
	e.setReconcile(accID+"::"+spec.bucketKey, usage.LiveReconcileRecord{AtMs: nowMs, CorrectionDeltaPct: corrPct, Kind: kind})
	suppressed = strat.RemoteGapAntiPollution && blockMem
	budUsd, budSrc := CodexPriorBudgetUsd(tier, spec.period), "prior"
	if spec.prevLive != nil && spec.prevLive.BudgetUsd > 0 {
		budUsd, budSrc = spec.prevLive.BudgetUsd, spec.prevLive.BudgetSource
	}
	e.LiveLog.LogReconcile(strat.LocalCalcDebugLog, proto.PlatformID, accID, key, tier, spec.bucketKey, pricingMode, strat.BudgetSourceMode,
		prevAnchorPct, prevAnchorFrac, prevAnchorMs, spec.nextReset, nowMs, prevProjFrac, nextFrac, hostenv.ClampQuotaInt(spec.nextPct),
		dCost, dReqs, dUnp, budUsd, budSrc, kind, corrPct, suppressed)
	return prevAnchorFrac - nextFrac, kind == "reset_aligned", suppressed
}

type projectWindowInput struct {
	bucketKey string
	period    string
	label     string
	pct       *int
	remotePtr **int
	live      **spi.LiveQuotaWindowMeta
	resetAt   int64
	winMins   int64
	defWinMs  int64
}

func (e *Engine) ProjectLiveQuota(ctx context.Context, acc spi.StoredAccount, nowMs int64) (json.RawMessage, bool) {
	pl := proto.DecodePayload(acc)
	q := proto.DecodeQuota(acc)
	if pl.AuthMode == "apikey" || q == nil || (!q.HourlyPresent && !q.WeeklyPresent) {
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
	idx, matcher, err := e.getLiveQuotaIndex(ctx, pricingMode)
	if err != nil {
		return nil, false
	}
	e.refreshAccountKeyCache(ctx)
	key := e.UsageAccountKey(acc)
	wm := projWatermark{
		indexEpoch: e.liveCache.epoch.Load(), evSig: idx.Sig, accountKey: key, anchorAt: anchorAt,
		quotaHash: hashCodexBytes(acc.Quota), pricingMode: pricingMode,
		budgetMode: strat.BudgetSourceMode, floorClamp: strat.FloorClampPct, crossReset: strat.CrossResetVirtualAnchor,
	}
	if e.shouldSkipLiveProjection(acc.ID, wm, nowMs) {
		return nil, false
	}
	mine := idx.ByAccountDESC[normalizeCodexAccountKey(key)]
	tier := spi.NonEmptyOr(pl.PlanType, "FREE")
	nextResetAt := initialNextResetAt(q, nowMs)
	changed := false
	if q.HourlyPresent {
		winIn := projectWindowInput{"5h", "5h", i18n.T("codex.usageLabel5h"), &q.HourlyPercentage, &q.HourlyRemotePercentage, &q.HourlyLive, q.HourlyResetAt, q.HourlyWindowMinutes, proto.FiveHoursMs}
		if e.projectQuotaWindow(acc.ID, key, tier, pricingMode, strat, q, idx, mine, matcher, anchorAt, nowMs, &nextResetAt, winIn) {
			changed = true
		}
	}
	if q.WeeklyPresent {
		winIn := projectWindowInput{"7d", "weekly", i18n.T("codex.usageLabel7d"), &q.WeeklyPercentage, &q.WeeklyRemotePercentage, &q.WeeklyLive, q.WeeklyResetAt, q.WeeklyWindowMinutes, proto.SevenDaysMs}
		if e.projectQuotaWindow(acc.ID, key, tier, pricingMode, strat, q, idx, mine, matcher, anchorAt, nowMs, &nextResetAt, winIn) {
			changed = true
		}
	}
	if !changed {
		e.recordLiveProjection(acc.ID, wm, nextResetAt)
		return nil, false
	}
	out := hostenv.MustMarshalJSON(q)
	wm.quotaHash = hashCodexBytes(out)
	e.recordLiveProjection(acc.ID, wm, nextResetAt)
	return out, true
}

func initialNextResetAt(q *proto.Quota, nowMs int64) int64 {
	var nextResetAt int64
	if q.HourlyPresent && q.HourlyResetAt > nowMs {
		nextResetAt = q.HourlyResetAt
	}
	if q.WeeklyPresent && q.WeeklyResetAt > nowMs && (nextResetAt == 0 || q.WeeklyResetAt < nextResetAt) {
		nextResetAt = q.WeeklyResetAt
	}
	return nextResetAt
}

func (e *Engine) projectQuotaWindow(
	accID, key, tier, pricingMode string,
	strat spi.QuotaRefreshStrategySettings,
	q *proto.Quota,
	idx *usage.EventIndex,
	mine []spi.UsageEvent,
	matcher *usage.RateMatcher,
	anchorAt, nowMs int64,
	nextResetAt *int64,
	w projectWindowInput,
) bool {
	winMs := w.defWinMs
	if w.winMins > 0 {
		winMs = w.winMins * 60 * 1000
	}
	rPct := proto.RemoteAnchorPct(*w.pct, *w.remotePtr, *w.live)
	if *w.remotePtr == nil {
		cp := rPct
		*w.remotePtr = &cp
	}
	rFrac := float64(rPct) / 100.0
	readingAt := anchorAt
	if w.bucketKey == "7d" {
		var used float64
		readingAt, used = e.weeklyReading(q, key, mine, anchorAt, nowMs)
		rFrac = 1 - used/100
		rPct = hostenv.ClampQuotaInt(int(math.Round(100 - used)))
	}
	anchorFromReset := strat.CrossResetVirtualAnchor && w.resetAt > 0 && nowMs >= w.resetAt && anchorAt < w.resetAt
	cycCost, cycTok, cycReqs, budUsd, budSrc, budConf := e.resolveWindowBudget(q, key, tier, pricingMode, strat, idx, mine, matcher, w, rFrac, readingAt, winMs, anchorFromReset)

	effAnchor := readingAt
	var estResetAt int64
	if anchorFromReset {
		effAnchor, estResetAt = usage.ResolveCrossResetWindowDESC(mine, nil, w.resetAt, winMs, nowMs, w.period == "weekly")
	}
	dCost, _, dReqs, dUnp := usage.SumEventsWindowDESC(mine, nil, nil, effAnchor, nowMs, matcher, pricingMode)
	lastRec := e.lastReconcile(accID + "::" + w.bucketKey)
	projPct, projFrac, meta := usage.ProjectWindowQuota(
		rFrac, rPct, readingAt, w.resetAt, nowMs,
		dCost, dReqs, dUnp, budUsd, budSrc, budConf, lastRec,
		strat.FloorClampPct, strat.CrossResetVirtualAnchor,
	)
	if estResetAt > nowMs {
		meta.EstimatedResetAtMs = estResetAt
		if *nextResetAt == 0 || estResetAt < *nextResetAt {
			*nextResetAt = estResetAt
		}
	}
	if readingAt > anchorAt {
		meta.Projected = true
	}
	if !isMeaningfulLiveDelta(*w.live, *w.pct, projPct, meta) {
		return false
	}
	*w.pct = projPct
	metaCopy := meta
	*w.live = &metaCopy
	e.LiveLog.LogProjection(strat.LocalCalcDebugLog, proto.PlatformID, accID, key, tier, w.bucketKey, pricingMode, strat.BudgetSourceMode,
		readingAt, w.resetAt, nowMs, cycCost, cycReqs, cycTok, projPct, projFrac, strat.FloorClampPct, meta)
	return true
}

func (e *Engine) resolveWindowBudget(
	q *proto.Quota,
	key, tier, pricingMode string,
	strat spi.QuotaRefreshStrategySettings,
	idx *usage.EventIndex,
	mine []spi.UsageEvent,
	matcher *usage.RateMatcher,
	w projectWindowInput,
	rFrac float64,
	readingAt, winMs int64,
	anchorFromReset bool,
) (cycCost float64, cycTok int64, cycReqs int, budUsd float64, budSrc, budConf string) {
	cycStart := readingAt - winMs
	if w.resetAt > readingAt {
		cycStart = w.resetAt - winMs
	}
	var cycUnp int
	var histTrunc bool
	budgetMode := strat.BudgetSourceMode
	if anchorFromReset {
		if strings.EqualFold(strings.TrimSpace(budgetMode), "auto") || strings.TrimSpace(budgetMode) == "" {
			budgetMode = "ewma_prior"
		}
		cycStart = w.resetAt
	} else {
		cycCost, cycTok, cycReqs, cycUnp = usage.SumEventsWindowDESC(mine, nil, nil, cycStart, readingAt, matcher, pricingMode)
		histTrunc = usage.HasUnattributedEventsWindowDESC(idx.UnattributedDESC, nil, cycStart, readingAt)
	}
	var extraCPs []usage.QuotaCheckpointInput
	var firstEv int64
	if !anchorFromReset {
		if w.bucketKey == "7d" {
			extraCPs, firstEv = e.codexWeeklyStreamCheckpoints(q, key, mine, cycStart, readingAt, usage.MergePricingRates(e.PricingRates(), usage.DefaultStandardLLMRates()), pricingMode)
		} else {
			firstEv = codexFirstEventInWindow(mine, key, cycStart, readingAt)
		}
	}
	in := e.buildCodexBucketInput(q, key, tier, pricingMode, w.bucketKey, w.period, w.label, rFrac, w.resetAt, winMs, histTrunc, firstEv, extraCPs)
	budUsd, budSrc, budConf = e.Calibrator.ResolveBudgetForMode(in, cycCost, cycTok, cycReqs, cycUnp, readingAt, budgetMode)
	return cycCost, cycTok, cycReqs, budUsd, budSrc, budConf
}

func isMeaningfulLiveDelta(prevLive *spi.LiveQuotaWindowMeta, curPct, projPct int, meta spi.LiveQuotaWindowMeta) bool {
	if prevLive == nil {
		return meta.Projected || meta.AnchorFromReset
	}
	return curPct != projPct ||
		prevLive.AnchorAtMs != meta.AnchorAtMs ||
		prevLive.Projected != meta.Projected ||
		prevLive.AnchorFromReset != meta.AnchorFromReset ||
		prevLive.EstimatedResetAtMs != meta.EstimatedResetAtMs ||
		prevLive.FloorClamped != meta.FloorClamped ||
		prevLive.DeltaRequests != meta.DeltaRequests ||
		math.Abs(prevLive.DeltaCostUsd-meta.DeltaCostUsd) >= 0.05 ||
		prevLive.BudgetSource != meta.BudgetSource ||
		math.Abs(prevLive.BudgetUsd-meta.BudgetUsd) >= 0.5
}

func (e *Engine) ClearLiveQuota(_ context.Context, acc spi.StoredAccount) (json.RawMessage, bool) {
	q := proto.DecodeQuota(acc)
	if q == nil {
		return nil, false
	}
	changed := false
	if q.HourlyLive != nil || q.HourlyRemotePercentage != nil {
		q.HourlyPercentage = proto.RemoteAnchorPct(q.HourlyPercentage, q.HourlyRemotePercentage, q.HourlyLive)
		q.HourlyLive = nil
		q.HourlyRemotePercentage = nil
		changed = true
	}
	if q.WeeklyLive != nil || q.WeeklyRemotePercentage != nil {
		q.WeeklyPercentage = proto.RemoteAnchorPct(q.WeeklyPercentage, q.WeeklyRemotePercentage, q.WeeklyLive)
		q.WeeklyLive = nil
		q.WeeklyRemotePercentage = nil
		changed = true
	}
	if !changed {
		return nil, false
	}
	return hostenv.MustMarshalJSON(q), true
}

func (e *Engine) FindResetDueWindow(_ context.Context, acc spi.StoredAccount, nowMs int64, graceMs int64) (string, int64, bool) {
	pl := proto.DecodePayload(acc)
	q := proto.DecodeQuota(acc)
	if pl.AuthMode == "apikey" || q == nil {
		return "", 0, false
	}
	if q.HourlyPresent {
		rPct := proto.RemoteAnchorPct(q.HourlyPercentage, q.HourlyRemotePercentage, q.HourlyLive)
		if rPct < 100 && q.HourlyResetAt > 0 && nowMs >= q.HourlyResetAt+graceMs {
			return "codex:5h", q.HourlyResetAt, true
		}
	}
	if q.WeeklyPresent {
		rPct := proto.RemoteAnchorPct(q.WeeklyPercentage, q.WeeklyRemotePercentage, q.WeeklyLive)
		if rPct < 100 && q.WeeklyResetAt > 0 && nowMs >= q.WeeklyResetAt+graceMs {
			return "codex:weekly", q.WeeklyResetAt, true
		}
	}
	return "", 0, false
}

func (e *Engine) NeedsLowQuotaPreGuardVerify(ctx context.Context, acc spi.StoredAccount, _ int64) (string, bool) {
	pl := proto.DecodePayload(acc)
	q := proto.DecodeQuota(acc)
	if pl.AuthMode == "apikey" || q == nil {
		return "", false
	}
	cfg := e.deps.LoadSettings(ctx).AutoSwitch
	if !cfg.AutoSwitchEnabled && !cfg.AlertEnabled {
		return "", false
	}
	if q.HourlyPresent && q.HourlyLive != nil && q.HourlyLive.Projected && cfg.PrimaryThreshold > 0 {
		rPct := proto.RemoteAnchorPct(q.HourlyPercentage, q.HourlyRemotePercentage, q.HourlyLive)
		if rPct > cfg.PrimaryThreshold && q.HourlyPercentage <= cfg.PrimaryThreshold {
			return i18n.T("codex.liveVerify5h", q.HourlyPercentage, cfg.PrimaryThreshold), true
		}
	}
	if q.WeeklyPresent && q.WeeklyLive != nil && q.WeeklyLive.Projected && cfg.SecondaryThreshold > 0 {
		rPct := proto.RemoteAnchorPct(q.WeeklyPercentage, q.WeeklyRemotePercentage, q.WeeklyLive)
		if rPct > cfg.SecondaryThreshold && q.WeeklyPercentage <= cfg.SecondaryThreshold {
			return i18n.T("codex.liveVerify7d", q.WeeklyPercentage, cfg.SecondaryThreshold), true
		}
	}
	return "", false
}
