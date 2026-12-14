package automation

import (
	"context"
	"fmt"
	"sync"
	"time"

	"mote/backend/internal/ai/spi"
	"mote/backend/internal/ai/usage"
)

const (
	resetDueGraceMs        = 20_000
	liveVerifyCooldownMs   = 90_000
)

// LiveQuotaLogPath 返回实时配额推算调试日志 JSONL 文件路径。
func (c *Coordinator) LiveQuotaLogPath() string {
	if c == nil {
		return ""
	}
	if c.liveLog != nil && c.liveLog.LogPath() != "" {
		return c.liveLog.LogPath()
	}
	if c.env == nil {
		return ""
	}
	return usage.ResolveLiveQuotaLogPath(c.env.AppPaths)
}

func (c *Coordinator) isResetAlreadyTriggered(key string, resetAtMs int64) bool {
	c.liveMu.Lock()
	defer c.liveMu.Unlock()
	last, ok := c.resetTriggered[key]
	return ok && last == resetAtMs
}

func (c *Coordinator) markResetTriggered(key string, resetAtMs int64) {
	c.liveMu.Lock()
	c.resetTriggered[key] = resetAtMs
	c.liveMu.Unlock()
}

func (c *Coordinator) canTriggerLiveVerify(key string, nowMs int64) bool {
	c.liveMu.Lock()
	defer c.liveMu.Unlock()
	last, ok := c.preGuardLast[key]
	return !ok || nowMs-last >= liveVerifyCooldownMs
}

func (c *Coordinator) markLiveVerify(key string, nowMs int64) {
	c.liveMu.Lock()
	c.preGuardLast[key] = nowMs
	c.liveMu.Unlock()
}

func (c *Coordinator) processLiveQuotaForPlatform(ctx context.Context, plug spi.PlatformPlugin, lq spi.LiveQuotaCapable, nowMs int64) {
	_ = c.processLiveQuotaForPlatformScoped(ctx, plug, lq, nowMs, false)
}

func (c *Coordinator) processLiveQuotaForPlatformActiveOnly(ctx context.Context, plug spi.PlatformPlugin, lq spi.LiveQuotaCapable, nowMs int64) bool {
	return c.processLiveQuotaForPlatformScoped(ctx, plug, lq, nowMs, true)
}

type liveVerifyDecision struct {
	shouldRefresh       bool
	triggerReason       string
	needsVerifyCooldown bool
	urgentVerify        bool
	resetDueKey         string
	resetDueAt          int64
}

func (c *Coordinator) processLiveQuotaForPlatformScoped(ctx context.Context, plug spi.PlatformPlugin, lq spi.LiveQuotaCapable, nowMs int64, activeOnly bool) bool {
	if c == nil || c.host == nil || c.repo == nil || plug == nil || lq == nil {
		return false
	}
	nowTime := time.UnixMilli(nowMs)
	desc := plug.Descriptor()
	plat := desc.ID
	strat, _ := spi.ResolvePlatformQuotaStrategy(c.repo.GetGlobalSettings(ctx), desc)
	liveEnabled := liveProjectionEnabled(strat, plat)
	autoEnabled := spi.IsPlatformAutoRefreshEnabledForDescriptor(strat, desc)
	accs, err := c.repo.ListAccounts(ctx, plat)
	if err != nil || len(accs) == 0 {
		return false
	}
	activeID := c.repo.GetActiveAccountID(ctx, plat)
	activeAcc, platChanged := c.syncLiveQuotaAccounts(ctx, plug, lq, plat, activeID, accs, liveEnabled, activeOnly, nowMs)
	if platChanged {
		c.host.NotifyPlatformChanged(plat)
		if ub, okU := c.host.(interface{ BroadcastUsageUpdated(string) }); okU {
			ub.BroadcastUsageUpdated(plat)
		}
	}
	if activeAcc == nil {
		return platChanged
	}
	activeProj := plug.ProjectAccount(*activeAcc, nowMs)
	if broken, _ := spi.IsActiveAccountBroken(*activeAcc, activeProj); broken {
		c.EvaluateAutoGuard(ctx, plat)
		return platChanged
	}
	if !activeProj.CanRefresh {
		return platChanged
	}

	var dec liveVerifyDecision
	if liveEnabled {
		handled, preDec := c.handlePreGuardDirectSwitch(ctx, plug, desc, strat, plat, activeID, accs, *activeAcc, autoEnabled, nowTime, nowMs)
		if handled {
			return platChanged
		}
		dec = preDec
	}
	dec = c.fillFallbackLiveVerifyDecision(ctx, plug, lq, strat, plat, *activeAcc, liveEnabled, autoEnabled, nowMs, dec)
	if !dec.shouldRefresh {
		return platChanged
	}
	c.executeLiveVerifyRefresh(ctx, strat, plat, *activeAcc, autoEnabled, nowTime, nowMs, dec)
	return platChanged
}

func (c *Coordinator) syncLiveQuotaAccounts(
	ctx context.Context,
	plug spi.PlatformPlugin,
	lq spi.LiveQuotaCapable,
	plat, activeID string,
	accs []spi.StoredAccount,
	liveEnabled, activeOnly bool,
	nowMs int64,
) (*spi.StoredAccount, bool) {
	var activeAcc *spi.StoredAccount
	platChanged := false
	vc := spi.ResolveCapabilities(plug).LiveQuota.Verify
	for i := range accs {
		a := accs[i]
		if activeOnly && a.ID != activeID {
			continue
		}
		updated, changed := c.projectOrClearAccountLiveQuota(ctx, lq, vc, plat, a, liveEnabled, nowMs)
		if changed {
			a = updated
			platChanged = true
		}
		accs[i] = a
		if a.ID == activeID {
			cp := a
			activeAcc = &cp
		}
	}
	return activeAcc, platChanged
}

func (c *Coordinator) projectOrClearAccountLiveQuota(
	ctx context.Context,
	lq spi.LiveQuotaCapable,
	vc spi.LiveQuotaVerifyCapable,
	plat string,
	a spi.StoredAccount,
	liveEnabled bool,
	nowMs int64,
) (spi.StoredAccount, bool) {
	if liveEnabled {
		updatedQuota, changed := lq.ProjectLiveQuota(ctx, a, nowMs)
		if !changed || len(updatedQuota) == 0 {
			return a, false
		}
		if saved, mErr := c.repo.ApplyAccountMutation(ctx, plat, a.ID, spi.AccountMutation{Quota: updatedQuota}); mErr == nil {
			return saved, true
		}
		a.Quota = updatedQuota
		return a, true
	}
	if vc == nil {
		return a, false
	}
	cleared, changed := vc.ClearLiveQuota(ctx, a)
	if !changed || len(cleared) == 0 {
		return a, false
	}
	if saved, mErr := c.repo.ApplyAccountMutation(ctx, plat, a.ID, spi.AccountMutation{Quota: cleared}); mErr == nil {
		return saved, true
	}
	a.Quota = cleared
	return a, true
}

func (c *Coordinator) handlePreGuardDirectSwitch(
	ctx context.Context,
	plug spi.PlatformPlugin,
	desc spi.PlatformDescriptor,
	strat spi.QuotaRefreshStrategySettings,
	plat, activeID string,
	accs []spi.StoredAccount,
	activeAcc spi.StoredAccount,
	autoEnabled bool,
	nowTime time.Time,
	nowMs int64,
) (bool, liveVerifyDecision) {
	sigCap := spi.ResolveCapabilities(plug).LiveQuota.PreGuard
	if sigCap == nil {
		return false, liveVerifyDecision{}
	}
	pre := sigCap.InspectPreGuardState(ctx, activeAcc, nowMs)
	if pre.InYellowBand && allowsAutomaticRefresh(strat, desc, nowTime) {
		c.prewarmLiveCandidates(ctx, plug, plat, activeID, accs, nowMs)
	}
	if pre.HighConfidenceDirect {
		c.executeHighConfidenceDirectSwitch(ctx, strat, plat, activeAcc, pre, autoEnabled, nowTime, nowMs)
		return true, liveVerifyDecision{}
	}
	if pre.Urgent {
		if _, _, waiting := c.getPendingTurnSwitch(plat); waiting {
			c.clearPendingTurnSwitch(plat)
			c.TriggerSignalAutoSwitch(ctx, plat, spi.NonEmptyOr(pre.Reason, "余量逼近耗尽")+"（紧急提前抢切）", true, false)
			return true, liveVerifyDecision{}
		}
	}
	if pre.Needed && strat.LowQuotaPreGuardVerify {
		return false, liveVerifyDecision{
			shouldRefresh:       true,
			needsVerifyCooldown: true,
			urgentVerify:        pre.Urgent,
			triggerReason:       spi.NonEmptyOr(pre.Reason, "low_quota_preguard"),
		}
	}
	return false, liveVerifyDecision{}
}

func (c *Coordinator) prewarmLiveCandidates(ctx context.Context, plug spi.PlatformPlugin, plat, activeID string, accs []spi.StoredAccount, nowMs int64) {
	insp := c.inspectPlatformAutoGuard(ctx, plug, accs, activeID, nowMs)
	if !insp.Enabled || len(insp.RankedCandidates) == 0 {
		return
	}
	cids := make([]string, len(insp.RankedCandidates))
	for i, cand := range insp.RankedCandidates {
		cids[i] = cand.ID
	}
	c.TriggerStandbyPrewarm(plat, cids, c.loadGuardTunables(ctx, plat).FailQuarantineMinutes)
}

func (c *Coordinator) executeHighConfidenceDirectSwitch(
	ctx context.Context,
	strat spi.QuotaRefreshStrategySettings,
	plat string,
	activeAcc spi.StoredAccount,
	pre spi.PreGuardCheckResult,
	autoEnabled bool,
	nowTime time.Time,
	nowMs int64,
) {
	oldActiveID := activeAcc.ID
	c.liveLog.LogDecision(strat.LocalCalcDebugLog, "direct_switch", plat, oldActiveID, spi.NonEmptyOr(activeAcc.Identity, activeAcc.DisplayName), pre.Reason, 0, 0, 0, nowMs)
	c.TriggerSignalAutoSwitch(ctx, plat, pre.Reason+"（高置信实时直切）", pre.Urgent, false)
	if c.repo.GetActiveAccountID(ctx, plat) != oldActiveID && autoEnabled && !spi.IsTimeInQuietHours(strat, nowTime) {
		c.spawn(func() {
			rCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			_ = c.host.RefreshAccount(spi.WithAutoVerifyRefresh(rCtx), plat, oldActiveID, false)
		})
	}
}

func (c *Coordinator) fillFallbackLiveVerifyDecision(
	ctx context.Context,
	plug spi.PlatformPlugin,
	lq spi.LiveQuotaCapable,
	strat spi.QuotaRefreshStrategySettings,
	plat string,
	activeAcc spi.StoredAccount,
	liveEnabled, autoEnabled bool,
	nowMs int64,
	dec liveVerifyDecision,
) liveVerifyDecision {
	if dec.shouldRefresh {
		return dec
	}
	if autoEnabled && strat.Mode != "local_first" {
		if okSmart, reason := lq.EvaluateSmartRefresh(ctx, activeAcc, nowMs); okSmart {
			dec.shouldRefresh = true
			dec.triggerReason = spi.NonEmptyOr(reason, "smart_refresh")
			return dec
		}
	}
	vc := spi.ResolveCapabilities(plug).LiveQuota.Verify
	if vc == nil {
		return dec
	}
	if strat.ResetDueAutoVerify {
		if winKey, rAt, due := vc.FindResetDueWindow(ctx, activeAcc, nowMs, resetDueGraceMs); due && rAt > 0 {
			rk := plat + ":" + activeAcc.ID + ":" + winKey
			if !c.isResetAlreadyTriggered(rk, rAt) {
				return liveVerifyDecision{
					shouldRefresh:       true,
					needsVerifyCooldown: true,
					resetDueKey:         rk,
					resetDueAt:          rAt,
					triggerReason:       fmt.Sprintf("%s 重置窗口到期核验", winKey),
				}
			}
		}
	}
	if liveEnabled && strat.LowQuotaPreGuardVerify {
		if reason, needed := vc.NeedsLowQuotaPreGuardVerify(ctx, activeAcc, nowMs); needed {
			return liveVerifyDecision{
				shouldRefresh:       true,
				needsVerifyCooldown: true,
				triggerReason:       spi.NonEmptyOr(reason, "low_quota_preguard"),
			}
		}
	}
	return dec
}

func (c *Coordinator) executeLiveVerifyRefresh(
	ctx context.Context,
	strat spi.QuotaRefreshStrategySettings,
	plat string,
	activeAcc spi.StoredAccount,
	autoEnabled bool,
	nowTime time.Time,
	nowMs int64,
	dec liveVerifyDecision,
) {
	acctLabel := spi.NonEmptyOr(activeAcc.Identity, activeAcc.DisplayName)
	if !autoEnabled {
		c.liveLog.LogDecision(strat.LocalCalcDebugLog, "skip", plat, activeAcc.ID, acctLabel, "platform_disabled:"+dec.triggerReason, 0, 0, 0, nowMs)
		return
	}
	if spi.IsTimeInQuietHours(strat, nowTime) {
		c.liveLog.LogDecision(strat.LocalCalcDebugLog, "skip", plat, activeAcc.ID, acctLabel, "quiet_hours:"+dec.triggerReason, 0, 0, 0, nowMs)
		return
	}
	verifyKey := plat + ":" + activeAcc.ID
	if dec.needsVerifyCooldown && !dec.urgentVerify && !c.canTriggerLiveVerify(verifyKey, nowMs) {
		c.liveLog.LogDecision(strat.LocalCalcDebugLog, "skip", plat, activeAcc.ID, acctLabel, "verify_cooldown:"+dec.triggerReason, 0, 0, 0, nowMs)
		return
	}
	if c.env != nil && c.env.RiskGuard != nil {
		if rgOK, rgReason := c.env.RiskGuard.CanForegroundRefreshAccount(plat, activeAcc.ID, nowTime); !rgOK && rgReason != "foreground_cooldown" {
			c.liveLog.LogDecision(strat.LocalCalcDebugLog, "skip", plat, activeAcc.ID, acctLabel, "risk_guard_"+rgReason+":"+dec.triggerReason, 0, 0, 0, nowMs)
			return
		}
	}
	if dec.needsVerifyCooldown {
		c.markLiveVerify(verifyKey, nowMs)
	}
	c.liveLog.LogDecision(strat.LocalCalcDebugLog, "trigger", plat, activeAcc.ID, acctLabel, dec.triggerReason, 0, 0, 0, nowMs)

	refreshCtx := spi.WithQuotaOnlyRefresh(ctx)
	if dec.needsVerifyCooldown {
		refreshCtx = spi.WithAutoVerifyRefresh(refreshCtx)
	}
	if refErr := c.host.RefreshAccount(refreshCtx, plat, activeAcc.ID, false); refErr == nil && dec.resetDueKey != "" {
		c.markResetTriggered(dec.resetDueKey, dec.resetDueAt)
	}
	c.EvaluateAutoGuard(ctx, plat)
}

// RecomputeLiveQuota 同步重算全平台本地实时配额推算（纯本地零网络；关闭推算时回退为远端权威锚点）。
func (c *Coordinator) RecomputeLiveQuota(ctx context.Context, platforms ...string) []string {
	if c == nil || c.host == nil || c.repo == nil {
		return nil
	}
	nowMs := time.Now().UnixMilli()
	settings := c.repo.GetGlobalSettings(ctx)
	type recomputeJob struct {
		plug spi.PlatformPlugin
		lq   spi.LiveQuotaCapable
	}
	var jobs []recomputeJob
	for _, plug := range c.host.AllPlugins() {
		if len(platforms) > 0 && platforms[0] != "" && platforms[0] != plug.Descriptor().ID {
			continue
		}
		if lq := spi.ResolveCapabilities(plug).LiveQuota.Projector; lq != nil {
			jobs = append(jobs, recomputeJob{plug: plug, lq: lq})
		}
	}
	if len(jobs) == 0 {
		return nil
	}

	changedFlags := make([]string, len(jobs))
	runOne := func(idx int, plug spi.PlatformPlugin, lq spi.LiveQuotaCapable) {
		desc := plug.Descriptor()
		plat := desc.ID
		strat, _ := spi.ResolvePlatformQuotaStrategy(settings, desc)
		liveEnabled := liveProjectionEnabled(strat, plat)
		accs, err := c.repo.ListAccounts(ctx, plat)
		if err != nil || len(accs) == 0 {
			return
		}
		platChanged := false
		for _, a := range accs {
			if liveEnabled {
				if updatedQuota, changed := lq.ProjectLiveQuota(ctx, a, nowMs); changed && len(updatedQuota) > 0 {
					_, _ = c.repo.ApplyAccountMutation(ctx, plat, a.ID, spi.AccountMutation{Quota: updatedQuota})
					platChanged = true
				}
			} else if vc := spi.ResolveCapabilities(plug).LiveQuota.Verify; vc != nil {
				if cleared, changed := vc.ClearLiveQuota(ctx, a); changed && len(cleared) > 0 {
					_, _ = c.repo.ApplyAccountMutation(ctx, plat, a.ID, spi.AccountMutation{Quota: cleared})
					platChanged = true
				}
			}
		}
		if platChanged {
			c.host.NotifyPlatformChanged(plat)
			if ub, okU := c.host.(interface{ BroadcastUsageUpdated(string) }); okU {
				ub.BroadcastUsageUpdated(plat)
			}
			changedFlags[idx] = plat
			c.liveLog.LogDecision(strat.LocalCalcDebugLog, "recompute", plat, "", "", "manual_recompute", 0, 0, 0, nowMs)
		}
	}

	if len(jobs) == 1 {
		runOne(0, jobs[0].plug, jobs[0].lq)
	} else {
		var wg sync.WaitGroup
		wg.Add(len(jobs))
		for i, j := range jobs {
			go func(idx int, job recomputeJob) {
				defer wg.Done()
				runOne(idx, job.plug, job.lq)
			}(i, j)
		}
		wg.Wait()
	}

	var changedPlatforms []string
	for _, plat := range changedFlags {
		if plat != "" {
			changedPlatforms = append(changedPlatforms, plat)
		}
	}
	return changedPlatforms
}

