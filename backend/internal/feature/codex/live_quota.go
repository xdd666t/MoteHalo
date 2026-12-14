package codex

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/ai/usage"
)

const (
	codexFiveHoursMs = 5 * 60 * 60 * 1000
	codexSevenDaysMs = 7 * 24 * 60 * 60 * 1000
)

func codexRemoteAnchorPct(pct int, remotePtr *int, live *spi.LiveQuotaWindowMeta) int {
	if remotePtr != nil {
		return hostenv.ClampQuotaInt(*remotePtr)
	}
	if live != nil && live.Projected && !live.AnchorFromReset {
		return hostenv.ClampQuotaInt(live.AnchorPercentage)
	}
	return hostenv.ClampQuotaInt(pct)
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

func (p *Plugin) ShouldAutoRefreshAccount(ctx context.Context, acc spi.StoredAccount, force bool) bool {
	pl := decodePayload(acc)
	if pl.AuthMode == "apikey" || pl.DeviceRestricted || pl.TokenRevoked {
		return false
	}
	if !force {
		if acc.RequiresReauth || acc.Status == "banned" || acc.Status == "disabled" {
			return false
		}
		cfg := p.loadSettings(ctx)
		if len(cfg.RefreshPlanFilter) > 0 {
			pt := strings.ToUpper(strings.TrimSpace(spi.NonEmptyOr(pl.PlanType, "FREE")))
			matched := false
			for _, allow := range cfg.RefreshPlanFilter {
				if allow == pt {
					matched = true
					break
				}
			}
			if !matched {
				return false
			}
		}
	}
	return true
}

func (p *Plugin) ResolveActiveQuotaCycle(_ context.Context, acc spi.StoredAccount, nowMs int64) (int64, int64, int64, bool) {
	q := decodeQuota(acc)
	if q == nil || !q.WeeklyPresent || q.WeeklyResetAt <= 0 {
		return 0, 0, 0, false
	}
	winMs := int64(codexSevenDaysMs)
	if q.WeeklyWindowMinutes > 0 {
		winMs = q.WeeklyWindowMinutes * 60 * 1000
	}
	startMs := q.WeeklyResetAt - winMs
	if startMs <= 0 || startMs >= nowMs {
		startMs = nowMs - winMs
	}
	return startMs, nowMs, q.WeeklyResetAt, true
}

func resolveCodexCrossWindow(cal *usage.QuotaCalibrator, key, tier, pricingMode, period string) (float64, string) {
	if cal == nil {
		return 0, ""
	}
	pairKey := codexTierPoolKey(tier, "pair")
	if strings.EqualFold(period, "5h") {
		if bud, src, ok := cal.ResolveCrossWindowBudgetScoped("codex:7d:"+key, tier, pricingMode, codexTierPoolKey(tier, "weekly"), pairKey, true); ok {
			return bud, src
		}
		return 0, ""
	}
	if bud, src, ok := cal.ResolveCrossWindowBudgetScoped("codex:5h:"+key, tier, pricingMode, codexTierPoolKey(tier, "5h"), pairKey, false); ok {
		return bud, src
	}
	return 0, ""
}

func (p *Plugin) OnQuotaUpdated(ctx context.Context, acc spi.StoredAccount, prevQuotaRaw json.RawMessage, prevAnchorMs int64) {
	pl := decodePayload(acc)
	q := decodeQuota(acc)
	if q == nil || p.calibrator == nil || pl.AuthMode == "apikey" {
		return
	}
	nowMs := time.Now().UnixMilli()
	obsAtMs := q.UpdatedAt
	if obsAtMs <= 0 || obsAtMs > nowMs {
		obsAtMs = nowMs
	}
	strat, pricingMode := p.strategyAndPricing(ctx)
	res, err := p.ScanOrFetchEvents(ctx, spi.UsageScanReq{PricingMode: pricingMode})
	if err != nil {
		return
	}
	key := p.UsageAccountKey(acc)
	rates := usage.MergePricingRates(p.PricingRates(), usage.DefaultStandardLLMRates())
	matchAcc := func(ev spi.UsageEvent) bool { return strings.EqualFold(ev.AccountEmail, key) }

	var prevQ *Quota
	if len(prevQuotaRaw) > 0 {
		if decoded, ok := hostenv.UnmarshalJSON[Quota](prevQuotaRaw); ok {
			prevQ = &decoded
			if prevAnchorMs <= 0 {
				prevAnchorMs = prevQ.UpdatedAt
			}
		}
	}
	tier := spi.NonEmptyOr(pl.PlanType, "FREE")

	observe := func(bucketKey, period, label string, nextPct int, nextReset, winMins, defWinMs int64, prevPresent bool, prevPct int, prevRemote *int, prevLive *spi.LiveQuotaWindowMeta, prevReset int64) (float64, bool) {
		winMs := defWinMs
		if winMins > 0 {
			winMs = winMins * 60 * 1000
		}
		cycStart := obsAtMs - winMs
		if nextReset > obsAtMs {
			cycStart = nextReset - winMs
		}
		cost, toks, reqs, unp := usage.SumEventsWindow(res.Events, matchAcc, nil, cycStart, obsAtMs, rates, pricingMode)
		histTrunc := usage.HasUnattributedEventsWindow(res.Events, nil, cycStart, obsAtMs)
		prior := codexPriorBudgetUsd(tier, period)
		nextFrac := usage.ClampFloat(float64(nextPct)/100.0, 0, 1)
		if bucketKey == "7d" {
			nextFrac = 1 - q.weeklyUsed()/100
		}

		suppressed := false
		realDrop := 0.0
		isReset := false
		if prevPresent && prevAnchorMs > 0 {
			prevAnchorPct := codexRemoteAnchorPct(prevPct, prevRemote, prevLive)
			prevAnchorFrac := float64(prevAnchorPct) / 100.0
			if bucketKey == "7d" {
				prevAnchorFrac = 1 - prevQ.weeklyUsed()/100
			}
			prevProjFrac := usage.ClampFloat(float64(prevPct)/100.0, 0, 1)
			effAnchor := prevAnchorMs
			if strat.CrossResetVirtualAnchor && prevReset > 0 && obsAtMs >= prevReset && prevAnchorMs < prevReset {
				effAnchor = prevReset
			}
			dCost, _, dReqs, dUnp := usage.SumEventsWindow(res.Events, matchAcc, nil, effAnchor, obsAtMs, rates, pricingMode)
			kind, corrPct, blockMem := usage.ClassifyReconcileOutcome(prevAnchorFrac, prevProjFrac, nextFrac, prevReset, nextReset, dReqs)
			realDrop = prevAnchorFrac - nextFrac
			isReset = kind == "reset_aligned"
			p.setReconcile(acc.ID+"::"+bucketKey, usage.LiveReconcileRecord{
				AtMs: nowMs, CorrectionDeltaPct: corrPct, Kind: kind,
			})
			suppressed = strat.RemoteGapAntiPollution && blockMem
			budUsd, budSrc := prior, "prior"
			if prevLive != nil && prevLive.BudgetUsd > 0 {
				budUsd, budSrc = prevLive.BudgetUsd, prevLive.BudgetSource
			}
			p.liveLog.LogReconcile(strat.LocalCalcDebugLog, PlatformID, acc.ID, key, tier, bucketKey, pricingMode, strat.BudgetSourceMode,
				prevAnchorPct, prevAnchorFrac, prevAnchorMs, nextReset, nowMs, prevProjFrac, nextFrac, hostenv.ClampQuotaInt(nextPct),
				dCost, dReqs, dUnp, budUsd, budSrc, kind, corrPct, suppressed)
		}

		var extraCPs []usage.QuotaCheckpointInput
		var firstEv int64
		if bucketKey == "7d" {
			extraCPs, firstEv = p.codexWeeklyStreamCheckpoints(q, key, res.Events, cycStart, obsAtMs, rates, pricingMode)
		} else {
			firstEv = codexFirstEventInWindow(res.Events, key, cycStart, obsAtMs)
		}
		in := p.buildCodexBucketInput(q, key, tier, pricingMode, bucketKey, period, label, nextFrac, nextReset, winMs, histTrunc, firstEv, extraCPs)
		p.calibrator.ObserveAndEstimateWithOpts(in, cost, toks, reqs, unp, obsAtMs, suppressed)
		return realDrop, isReset
	}

	var drop5h, drop7d float64
	var reset5h, reset7d bool
	if q.HourlyPresent {
		var pp int
		var pr *int
		var plive *spi.LiveQuotaWindowMeta
		var pres int64
		prevPres := prevQ != nil && prevQ.HourlyPresent
		if prevPres {
			pp, pr, plive, pres = prevQ.HourlyPercentage, prevQ.HourlyRemotePercentage, prevQ.HourlyLive, prevQ.HourlyResetAt
		}
		drop5h, reset5h = observe("5h", "5h", "5 小时窗口", q.HourlyPercentage, q.HourlyResetAt, q.HourlyWindowMinutes, codexFiveHoursMs, prevPres, pp, pr, plive, pres)
	}
	if q.WeeklyPresent {
		var pp int
		var pr *int
		var plive *spi.LiveQuotaWindowMeta
		var pres int64
		prevPres := prevQ != nil && prevQ.WeeklyPresent
		if prevPres {
			pp, pr, plive, pres = prevQ.WeeklyPercentage, prevQ.WeeklyRemotePercentage, prevQ.WeeklyLive, prevQ.WeeklyResetAt
		}
		drop7d, reset7d = observe("7d", "weekly", "7 天窗口", q.WeeklyPercentage, q.WeeklyResetAt, q.WeeklyWindowMinutes, codexSevenDaysMs, prevPres, pp, pr, plive, pres)
	}
	if q.HourlyPresent && q.WeeklyPresent && !reset5h && !reset7d && drop5h >= 0.01 && drop7d >= 0.002 {
		p.calibrator.RecordWindowPairRatio(codexTierPoolKey(tier, "pair"), drop5h, drop7d, obsAtMs)
	}
	if prevQ != nil && (prevQ.HourlyPresent || prevQ.WeeklyPresent) {
		prevH := codexRemoteAnchorPct(prevQ.HourlyPercentage, prevQ.HourlyRemotePercentage, prevQ.HourlyLive)
		prevW := codexRemoteAnchorPct(prevQ.WeeklyPercentage, prevQ.WeeklyRemotePercentage, prevQ.WeeklyLive)
		changedRemote := (q.HourlyPresent && prevQ.HourlyPresent && prevH != q.HourlyPercentage) ||
			(q.WeeklyPresent && prevQ.WeeklyPresent && prevW != q.WeeklyPercentage)
		p.smartMu.Lock()
		if changedRemote {
			p.smartStatus.DriftMultiplier = 1.0
		} else {
			switch {
			case p.smartStatus.DriftMultiplier < 1.4:
				p.smartStatus.DriftMultiplier = 1.5
			case p.smartStatus.DriftMultiplier < 1.9:
				p.smartStatus.DriftMultiplier = 2.0
			default:
				p.smartStatus.DriftMultiplier = 3.0
			}
		}
		p.smartMu.Unlock()
	}
}

func (p *Plugin) ProjectLiveQuota(ctx context.Context, acc spi.StoredAccount, nowMs int64) (json.RawMessage, bool) {
	pl := decodePayload(acc)
	q := decodeQuota(acc)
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

	strat, pricingMode := p.strategyAndPricing(ctx)
	idx, matcher, err := p.getLiveQuotaIndex(ctx, pricingMode)
	if err != nil {
		return nil, false
	}
	wm := codexProjWatermark{
		indexEpoch:  p.liveCache.epoch.Load(),
		evSig:       idx.Sig,
		anchorAt:    anchorAt,
		quotaHash:   hashCodexBytes(acc.Quota),
		pricingMode: pricingMode,
		budgetMode:  strat.BudgetSourceMode,
		floorClamp:  strat.FloorClampPct,
		crossReset:  strat.CrossResetVirtualAnchor,
	}
	if p.shouldSkipLiveProjection(acc.ID, wm, nowMs) {
		return nil, false
	}
	key := p.UsageAccountKey(acc)
	mine := idx.ByAccountDESC[normalizeCodexAccountKey(key)]
	tier := spi.NonEmptyOr(pl.PlanType, "FREE")
	changed := false
	var nextResetAt int64
	if q.HourlyPresent && q.HourlyResetAt > nowMs {
		nextResetAt = q.HourlyResetAt
	}
	if q.WeeklyPresent && q.WeeklyResetAt > nowMs && (nextResetAt == 0 || q.WeeklyResetAt < nextResetAt) {
		nextResetAt = q.WeeklyResetAt
	}

	projectOne := func(bucketKey, period, label string, pct *int, remotePtr **int, live **spi.LiveQuotaWindowMeta, resetAt, winMins, defWinMs int64) {
		winMs := defWinMs
		if winMins > 0 {
			winMs = winMins * 60 * 1000
		}
		rPct := codexRemoteAnchorPct(*pct, *remotePtr, *live)
		if *remotePtr == nil {
			cp := rPct
			*remotePtr = &cp
		}
		rFrac := float64(rPct) / 100.0
		readingAt := anchorAt
		if bucketKey == "7d" {
			var used float64
			readingAt, used = p.weeklyReading(q, key, mine, anchorAt, nowMs)
			rFrac = 1 - used/100
			rPct = 100 - int(used)
		}
		anchorFromReset := strat.CrossResetVirtualAnchor && resetAt > 0 && nowMs >= resetAt && anchorAt < resetAt
		cycStart := readingAt - winMs
		if resetAt > readingAt {
			cycStart = resetAt - winMs
		}
		var cycCost float64
		var cycTok int64
		var cycReqs, cycUnp int
		var histTrunc bool
		budgetMode := strat.BudgetSourceMode
		if anchorFromReset {
			if strings.EqualFold(strings.TrimSpace(budgetMode), "auto") || strings.TrimSpace(budgetMode) == "" {
				budgetMode = "ewma_prior"
			}
			cycStart = resetAt
		} else {
			cycCost, cycTok, cycReqs, cycUnp = usage.SumEventsWindowDESC(mine, nil, nil, cycStart, readingAt, matcher, pricingMode)
			histTrunc = usage.HasUnattributedEventsWindowDESC(idx.UnattributedDESC, nil, cycStart, readingAt)
		}
		var extraCPs []usage.QuotaCheckpointInput
		var firstEv int64
		if !anchorFromReset {
			if bucketKey == "7d" {
				extraCPs, firstEv = p.codexWeeklyStreamCheckpoints(q, key, mine, cycStart, readingAt, usage.MergePricingRates(p.PricingRates(), usage.DefaultStandardLLMRates()), pricingMode)
			} else {
				firstEv = codexFirstEventInWindow(mine, key, cycStart, readingAt)
			}
		}
		in := p.buildCodexBucketInput(q, key, tier, pricingMode, bucketKey, period, label, rFrac, resetAt, winMs, histTrunc, firstEv, extraCPs)
		budUsd, budSrc, budConf := p.calibrator.ResolveBudgetForMode(in, cycCost, cycTok, cycReqs, cycUnp, readingAt, budgetMode)

		effAnchor := readingAt
		var estResetAt int64
		if anchorFromReset {
			effAnchor, estResetAt = usage.ResolveCrossResetWindowDESC(
				mine,
				nil,
				resetAt,
				winMs,
				nowMs,
				period == "weekly",
			)
		}
		dCost, _, dReqs, dUnp := usage.SumEventsWindowDESC(mine, nil, nil, effAnchor, nowMs, matcher, pricingMode)
		lastRec := p.lastReconcile(acc.ID + "::" + bucketKey)

		projPct, projFrac, meta := usage.ProjectWindowQuota(
			rFrac, rPct, readingAt, resetAt, nowMs,
			dCost, dReqs, dUnp, budUsd, budSrc, budConf, lastRec,
			strat.FloorClampPct, strat.CrossResetVirtualAnchor,
		)
		if estResetAt > nowMs {
			meta.EstimatedResetAtMs = estResetAt
			if nextResetAt == 0 || estResetAt < nextResetAt {
				nextResetAt = estResetAt
			}
		}

		if readingAt > anchorAt {
			meta.Projected = true
		}
		prevLive := *live
		meaningful := prevLive == nil && (meta.Projected || meta.AnchorFromReset)
		if prevLive != nil {
			meaningful = *pct != projPct ||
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
		if !meaningful {
			return
		}
		*pct = projPct
		metaCopy := meta
		*live = &metaCopy
		changed = true

		p.liveLog.LogProjection(strat.LocalCalcDebugLog, PlatformID, acc.ID, key, tier, bucketKey, pricingMode, strat.BudgetSourceMode,
			readingAt, resetAt, nowMs, cycCost, cycReqs, cycTok, projPct, projFrac, strat.FloorClampPct, meta)
	}

	if q.HourlyPresent {
		projectOne("5h", "5h", "5 小时窗口", &q.HourlyPercentage, &q.HourlyRemotePercentage, &q.HourlyLive, q.HourlyResetAt, q.HourlyWindowMinutes, codexFiveHoursMs)
	}
	if q.WeeklyPresent {
		projectOne("7d", "weekly", "7 天窗口", &q.WeeklyPercentage, &q.WeeklyRemotePercentage, &q.WeeklyLive, q.WeeklyResetAt, q.WeeklyWindowMinutes, codexSevenDaysMs)
	}
	if !changed {
		p.recordLiveProjection(acc.ID, wm, nextResetAt)
		return nil, false
	}
	out := hostenv.MustMarshalJSON(q)
	wm.quotaHash = hashCodexBytes(out)
	p.recordLiveProjection(acc.ID, wm, nextResetAt)
	return out, true
}

func (p *Plugin) ClearLiveQuota(_ context.Context, acc spi.StoredAccount) (json.RawMessage, bool) {
	q := decodeQuota(acc)
	if q == nil {
		return nil, false
	}
	changed := false
	if q.HourlyLive != nil || q.HourlyRemotePercentage != nil {
		q.HourlyPercentage = codexRemoteAnchorPct(q.HourlyPercentage, q.HourlyRemotePercentage, q.HourlyLive)
		q.HourlyLive = nil
		q.HourlyRemotePercentage = nil
		changed = true
	}
	if q.WeeklyLive != nil || q.WeeklyRemotePercentage != nil {
		q.WeeklyPercentage = codexRemoteAnchorPct(q.WeeklyPercentage, q.WeeklyRemotePercentage, q.WeeklyLive)
		q.WeeklyLive = nil
		q.WeeklyRemotePercentage = nil
		changed = true
	}
	if !changed {
		return nil, false
	}
	return hostenv.MustMarshalJSON(q), true
}

func (p *Plugin) FindResetDueWindow(_ context.Context, acc spi.StoredAccount, nowMs int64, graceMs int64) (string, int64, bool) {
	pl := decodePayload(acc)
	q := decodeQuota(acc)
	if pl.AuthMode == "apikey" || q == nil {
		return "", 0, false
	}
	if q.HourlyPresent {
		rPct := codexRemoteAnchorPct(q.HourlyPercentage, q.HourlyRemotePercentage, q.HourlyLive)
		if rPct < 100 && q.HourlyResetAt > 0 && nowMs >= q.HourlyResetAt+graceMs {
			return "codex:5h", q.HourlyResetAt, true
		}
	}
	if q.WeeklyPresent {
		rPct := codexRemoteAnchorPct(q.WeeklyPercentage, q.WeeklyRemotePercentage, q.WeeklyLive)
		if rPct < 100 && q.WeeklyResetAt > 0 && nowMs >= q.WeeklyResetAt+graceMs {
			return "codex:weekly", q.WeeklyResetAt, true
		}
	}
	return "", 0, false
}

func (p *Plugin) NeedsLowQuotaPreGuardVerify(ctx context.Context, acc spi.StoredAccount, _ int64) (string, bool) {
	pl := decodePayload(acc)
	q := decodeQuota(acc)
	if pl.AuthMode == "apikey" || q == nil {
		return "", false
	}
	cfg := p.loadSettings(ctx).AutoSwitch
	if !cfg.AutoSwitchEnabled && !cfg.AlertEnabled {
		return "", false
	}
	if q.HourlyPresent && q.HourlyLive != nil && q.HourlyLive.Projected && cfg.PrimaryThreshold > 0 {
		rPct := codexRemoteAnchorPct(q.HourlyPercentage, q.HourlyRemotePercentage, q.HourlyLive)
		if rPct > cfg.PrimaryThreshold && q.HourlyPercentage <= cfg.PrimaryThreshold {
			return fmt.Sprintf("Codex 5h 估算余量 %d%% ≤ 自动切号阈值 %d%%，触发远端核验", q.HourlyPercentage, cfg.PrimaryThreshold), true
		}
	}
	if q.WeeklyPresent && q.WeeklyLive != nil && q.WeeklyLive.Projected && cfg.SecondaryThreshold > 0 {
		rPct := codexRemoteAnchorPct(q.WeeklyPercentage, q.WeeklyRemotePercentage, q.WeeklyLive)
		if rPct > cfg.SecondaryThreshold && q.WeeklyPercentage <= cfg.SecondaryThreshold {
			return fmt.Sprintf("Codex 7d 估算余量 %d%% ≤ 自动切号阈值 %d%%，触发远端核验", q.WeeklyPercentage, cfg.SecondaryThreshold), true
		}
	}
	return "", false
}

func (p *Plugin) EvaluateSmartRefresh(ctx context.Context, acc spi.StoredAccount, nowMs int64) (bool, string) {
	pl := decodePayload(acc)
	q := decodeQuota(acc)
	cfg := p.loadSettings(ctx).SmartRefresh
	if !cfg.Enabled || pl.AuthMode == "apikey" || q == nil {
		return false, ""
	}
	p.smartMu.Lock()
	defer p.smartMu.Unlock()

	cutoff := nowMs - 3600*1000
	kept := p.smartHistory[:0]
	for _, ts := range p.smartHistory {
		if ts > cutoff {
			kept = append(kept, ts)
		}
	}
	p.smartHistory = kept
	cooldownSec := max(MinCodexSmartRefreshCooldownSec, cfg.MinCooldownSeconds)

	st := &p.smartStatus
	st.Enabled = true
	st.Profile = "custom"
	st.ActiveAccountID = acc.ID
	st.ActiveEmail = acc.Identity
	st.Tier = spi.NonEmptyOr(pl.PlanType, "FREE")
	st.ActivePool = "codex"
	st.Threshold5hPct = cfg.Drop5hPct
	st.ThresholdWeeklyPct = cfg.DropWeeklyPct
	st.HourlyRefreshesUsed = len(kept)
	st.HourlyRefreshesMax = cfg.MaxHourlyRefreshes
	st.LastCheckAtMs = nowMs
	if st.DriftMultiplier <= 0 {
		st.DriftMultiplier = 1.0
	}
	st.EstDrop5hPct = 0
	st.EstDropWeeklyPct = 0
	st.Budget5hUsd = 0
	st.BudgetWeeklyUsd = 0
	st.DeltaCostUsd = 0
	st.DeltaRequests = 0
	if q.HourlyLive != nil {
		st.EstDrop5hPct = q.HourlyLive.EstimatedDropPct
		st.Budget5hUsd = q.HourlyLive.BudgetUsd
		st.DeltaCostUsd = q.HourlyLive.DeltaCostUsd
		st.DeltaRequests = q.HourlyLive.DeltaRequests
	}
	if q.WeeklyLive != nil {
		st.EstDropWeeklyPct = q.WeeklyLive.EstimatedDropPct
		st.BudgetWeeklyUsd = q.WeeklyLive.BudgetUsd
	}

	if len(kept) >= cfg.MaxHourlyRefreshes {
		st.LastSkipReason = "hourly_cap"
		return false, ""
	}
	effectiveCooldownSec := int(float64(cooldownSec) * st.DriftMultiplier)
	if effectiveCooldownSec < cooldownSec {
		effectiveCooldownSec = cooldownSec
	}
	if st.LastTriggeredAtMs > 0 && nowMs-st.LastTriggeredAtMs < int64(effectiveCooldownSec)*1000 {
		st.CooldownRemainingS = int((int64(effectiveCooldownSec)*1000 - (nowMs - st.LastTriggeredAtMs)) / 1000)
		st.LastSkipReason = "cooldown"
		return false, ""
	}
	st.CooldownRemainingS = 0

	if q.HourlyPresent && q.HourlyLive != nil && q.HourlyLive.Projected && q.HourlyLive.EstimatedDropPct >= cfg.Drop5hPct {
		reason := fmt.Sprintf("Codex 5h 估算消耗 %.1f%% (>= %.1f%%)", q.HourlyLive.EstimatedDropPct, cfg.Drop5hPct)
		st.LastTriggeredAtMs = nowMs
		st.LastTriggerReason = reason
		st.LastSkipReason = ""
		p.smartHistory = append(p.smartHistory, nowMs)
		return true, reason
	}
	if q.WeeklyPresent && q.WeeklyLive != nil && q.WeeklyLive.Projected && q.WeeklyLive.EstimatedDropPct >= cfg.DropWeeklyPct {
		reason := fmt.Sprintf("Codex 周额度估算消耗 %.1f%% (>= %.1f%%)", q.WeeklyLive.EstimatedDropPct, cfg.DropWeeklyPct)
		st.LastTriggeredAtMs = nowMs
		st.LastTriggerReason = reason
		st.LastSkipReason = ""
		p.smartHistory = append(p.smartHistory, nowMs)
		return true, reason
	}
	return false, ""
}

func (p *Plugin) SmartRefreshTelemetry() *spi.SmartRefreshStatus {
	p.smartMu.Lock()
	cp := p.smartStatus
	p.smartMu.Unlock()
	if !cp.Enabled && cp.LastCheckAtMs == 0 {
		return nil
	}
	return &cp
}
