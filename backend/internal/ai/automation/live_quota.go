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
	var activeAcc *spi.StoredAccount
	platChanged := false

	for i := range accs {
		a := accs[i]
		if activeOnly && a.ID != activeID {
			continue
		}
		if liveEnabled {
			if updatedQuota, changed := lq.ProjectLiveQuota(ctx, a, nowMs); changed && len(updatedQuota) > 0 {
				if saved, mErr := c.repo.ApplyAccountMutation(ctx, plat, a.ID, spi.AccountMutation{Quota: updatedQuota}); mErr == nil {
					a = saved
				} else {
					a.Quota = updatedQuota
				}
				platChanged = true
			}
		} else if vc := spi.ResolveCapabilities(plug).LiveQuota.Verify; vc != nil {
			if cleared, changed := vc.ClearLiveQuota(ctx, a); changed && len(cleared) > 0 {
				if saved, mErr := c.repo.ApplyAccountMutation(ctx, plat, a.ID, spi.AccountMutation{Quota: cleared}); mErr == nil {
					a = saved
				} else {
					a.Quota = cleared
				}
				platChanged = true
			}
		}
		accs[i] = a
		if a.ID == activeID {
			cp := a
			activeAcc = &cp
		}
	}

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
	// 修复 B6：活跃号进入异常/失效/封禁态时，直接评估自动故障接管，不再直接 return 放弃。
	if broken, _ := spi.IsActiveAccountBroken(*activeAcc, activeProj); broken {
		c.EvaluateAutoGuard(ctx, plat)
		return platChanged
	}
	if !activeProj.CanRefresh {
		return platChanged
	}

	shouldRefresh := false
	triggerReason := ""
	needsVerifyCooldown := false
	urgentVerify := false
	resetDueKey := ""
	resetDueAt := int64(0)

	// 精细预检：黄区备用号预热 + 高置信红区 0-RTT 直切 + 归零绕过 90s 核验冷却。
	if liveEnabled {
		if sigCap := spi.ResolveCapabilities(plug).LiveQuota.PreGuard; sigCap != nil {
			pre := sigCap.InspectPreGuardState(ctx, *activeAcc, nowMs)
			if pre.InYellowBand && allowsAutomaticRefresh(strat, desc, nowTime) {
				insp := c.inspectPlatformAutoGuard(ctx, plug, accs, activeID, nowMs)
				if insp.Enabled && len(insp.RankedCandidates) > 0 {
					cids := make([]string, len(insp.RankedCandidates))
					for i, cand := range insp.RankedCandidates {
						cids[i] = cand.ID
					}
					c.TriggerStandbyPrewarm(plat, cids, c.loadGuardTunables(ctx, plat).FailQuarantineMinutes)
				}
			}
			if pre.HighConfidenceDirect {
				oldActiveID := activeAcc.ID
				c.liveLog.LogDecision(strat.LocalCalcDebugLog, "direct_switch", plat, oldActiveID, spi.NonEmptyOr(activeAcc.Identity, activeAcc.DisplayName), pre.Reason, 0, 0, 0, nowMs)
				c.TriggerSignalAutoSwitch(ctx, plat, pre.Reason+"（高置信实时直切）", pre.Urgent, false)
				// 切号后异步核验旧号最终余额入库，不阻塞新号接管关键路径。
				if c.repo.GetActiveAccountID(ctx, plat) != oldActiveID && autoEnabled && !spi.IsTimeInQuietHours(strat, nowTime) {
					c.spawn(func() {
						rCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
						defer cancel()
						_ = c.host.RefreshAccount(spi.WithAutoVerifyRefresh(rCtx), plat, oldActiveID, false)
					})
				}
				return platChanged
			}
			// 若正处于单步边界挂起态但实时推算已触及紧急下限（如 rawRem <= 5% 或 ETA <= 90s），立即抢占切号避免撞 0% 断续跑。
			if pre.Urgent {
				if _, _, waiting := c.getPendingTurnSwitch(plat); waiting {
					c.clearPendingTurnSwitch(plat)
					c.TriggerSignalAutoSwitch(ctx, plat, spi.NonEmptyOr(pre.Reason, "余量逼近耗尽")+"（紧急提前抢切）", true, false)
					return platChanged
				}
			}
			if pre.Needed && strat.LowQuotaPreGuardVerify {
				shouldRefresh = true
				needsVerifyCooldown = true
				urgentVerify = pre.Urgent
				triggerReason = spi.NonEmptyOr(pre.Reason, "low_quota_preguard")
			}
		}
	}

	if !shouldRefresh && autoEnabled && strat.Mode != "local_first" {
		if okSmart, reason := lq.EvaluateSmartRefresh(ctx, *activeAcc, nowMs); okSmart {
			shouldRefresh = true
			triggerReason = spi.NonEmptyOr(reason, "smart_refresh")
		}
	}
	if !shouldRefresh && strat.ResetDueAutoVerify {
		if vc := spi.ResolveCapabilities(plug).LiveQuota.Verify; vc != nil {
			if winKey, rAt, due := vc.FindResetDueWindow(ctx, *activeAcc, nowMs, resetDueGraceMs); due && rAt > 0 {
				rk := plat + ":" + activeAcc.ID + ":" + winKey
				if !c.isResetAlreadyTriggered(rk, rAt) {
					shouldRefresh = true
					needsVerifyCooldown = true
					resetDueKey = rk
					resetDueAt = rAt
					triggerReason = fmt.Sprintf("%s 重置窗口到期核验", winKey)
				}
			}
		}
	}
	if !shouldRefresh && liveEnabled && strat.LowQuotaPreGuardVerify {
		if vc := spi.ResolveCapabilities(plug).LiveQuota.Verify; vc != nil {
			if reason, needed := vc.NeedsLowQuotaPreGuardVerify(ctx, *activeAcc, nowMs); needed {
				shouldRefresh = true
				needsVerifyCooldown = true
				triggerReason = spi.NonEmptyOr(reason, "low_quota_preguard")
			}
		}
	}
	if !shouldRefresh {
		return platChanged
	}

	acctLabel := spi.NonEmptyOr(activeAcc.Identity, activeAcc.DisplayName)
	if !autoEnabled {
		c.liveLog.LogDecision(strat.LocalCalcDebugLog, "skip", plat, activeAcc.ID, acctLabel, "platform_disabled:"+triggerReason, 0, 0, 0, nowMs)
		return platChanged
	}
	if spi.IsTimeInQuietHours(strat, nowTime) {
		c.liveLog.LogDecision(strat.LocalCalcDebugLog, "skip", plat, activeAcc.ID, acctLabel, "quiet_hours:"+triggerReason, 0, 0, 0, nowMs)
		return platChanged
	}
	verifyKey := plat + ":" + activeAcc.ID
	// 修复 B5：配额归零/紧急核验旁路 90s 核验冷却，杜绝被卡死在 0%。
	if needsVerifyCooldown && !urgentVerify && !c.canTriggerLiveVerify(verifyKey, nowMs) {
		c.liveLog.LogDecision(strat.LocalCalcDebugLog, "skip", plat, activeAcc.ID, acctLabel, "verify_cooldown:"+triggerReason, 0, 0, 0, nowMs)
		return platChanged
	}
	if c.env != nil && c.env.RiskGuard != nil {
		if rgOK, rgReason := c.env.RiskGuard.CanForegroundRefreshAccount(plat, activeAcc.ID, nowTime); !rgOK && rgReason != "foreground_cooldown" {
			c.liveLog.LogDecision(strat.LocalCalcDebugLog, "skip", plat, activeAcc.ID, acctLabel, "risk_guard_"+rgReason+":"+triggerReason, 0, 0, 0, nowMs)
			return platChanged
		}
	}

	if needsVerifyCooldown {
		c.markLiveVerify(verifyKey, nowMs)
	}
	c.liveLog.LogDecision(strat.LocalCalcDebugLog, "trigger", plat, activeAcc.ID, acctLabel, triggerReason, 0, 0, 0, nowMs)

	refreshCtx := spi.WithQuotaOnlyRefresh(ctx)
	if needsVerifyCooldown {
		refreshCtx = spi.WithAutoVerifyRefresh(refreshCtx)
	}
	if refErr := c.host.RefreshAccount(refreshCtx, plat, activeAcc.ID, false); refErr == nil {
		if resetDueKey != "" {
			c.markResetTriggered(resetDueKey, resetDueAt)
		}
	}
	// 无论刷新成功还是触发 401/403 异常，统一跑守卫评估。
	c.EvaluateAutoGuard(ctx, plat)
	return platChanged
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

