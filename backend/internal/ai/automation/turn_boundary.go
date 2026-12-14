package automation

import (
	"context"
	"strings"
	"time"

	"mote/backend/internal/ai/spi"
)

const (
	turnBoundaryMaxWaitDuration = 8 * time.Second
	clientReadyPollMaxWait      = 4 * time.Second
	clientReadyPollInterval     = 150 * time.Millisecond
)

type pendingTurnSwitch struct {
	platformID  string
	targetID    string
	targetTitle string
	reason      string
	createdAtMs int64
	deadlineMs  int64
	timer       *time.Timer
}

// TriggerImmediateGuardCheck 在用户开启自动切号或调高阈值后立刻异步评估一次，解决「保存后干等下轮刷新」问题。
func (c *Coordinator) TriggerImmediateGuardCheck(platformID string) {
	if c == nil || c.host == nil || c.repo == nil {
		return
	}
	plat := strings.ToLower(strings.TrimSpace(platformID))
	if plat == "" {
		return
	}
	runCtx := c.bgCtx
	if runCtx == nil {
		runCtx = context.Background()
	}
	c.spawn(func() {
		ctx, cancel := context.WithTimeout(runCtx, 20*time.Second)
		defer cancel()
		plug, ok := c.host.Plugin(plat)
		if !ok || plug.Descriptor().AutoSwitchUnsupported {
			return
		}
		// 若为实时推算平台，先立即刷新一次本地推算与预检（含黄区预热 / 高置信直切），再做守卫评估。
		if lq := spi.ResolveCapabilities(plug).LiveQuota.Projector; lq != nil {
			c.processLiveQuotaForPlatform(ctx, plug, lq, time.Now().UnixMilli())
		}
		c.EvaluateAutoGuard(ctx, plat)
	})
}

// TriggerSignalAutoSwitch 响应高置信实时推算直切或本地 429/401 信号，走与常规守卫一致的候选排序、隔离、冷却与回合边界执行器。
func (c *Coordinator) TriggerSignalAutoSwitch(ctx context.Context, platformID, reason string, urgent, activeAbnormal bool) {
	if c == nil || c.host == nil || c.repo == nil {
		return
	}
	plat := strings.ToLower(strings.TrimSpace(platformID))
	plug, ok := c.host.Plugin(plat)
	if !ok || plug.Descriptor().AutoSwitchUnsupported {
		return
	}
	accs, err := c.repo.ListAccounts(ctx, plat)
	if err != nil || len(accs) < 2 {
		return
	}
	activeID := c.repo.GetActiveAccountID(ctx, plat)
	if activeID == "" {
		return
	}
	nowMs := time.Now().UnixMilli()
	insp := c.inspectPlatformAutoGuard(ctx, plug, accs, activeID, nowMs)
	if !insp.Enabled || len(insp.RankedCandidates) == 0 {
		return
	}
	dec := insp.Decision
	if !dec.ShouldSwitch {
		ids := make([]string, len(insp.RankedCandidates))
		for i, cand := range insp.RankedCandidates {
			ids[i] = cand.ID
		}
		tunables := c.loadGuardTunables(ctx, plat)
		dec = spi.AutoSwitchDecision{
			ShouldSwitch:         true,
			CandidateID:          ids[0],
			CandidateIDs:         ids,
			Reason:               reason,
			ExecutionMode:        insp.ExecutionMode,
			Urgent:               urgent && (activeAbnormal || spi.EffectiveUrgentBypass(tunables.UrgentBypassCooldown)),
			ActiveAbnormal:       activeAbnormal,
			CooldownSec:          tunables.CooldownSeconds,
			FailQuarantineMin:    tunables.FailQuarantineMinutes,
			AutoResumeEnabled:    spi.EffectiveTaskResumeEnabled(tunables.AutoResumeEnabled),
			AutoResumeMode:       spi.NormalizeTaskResumeMode(tunables.AutoResumeMode),
			AutoResumePrompt:     tunables.AutoResumePrompt,
			AutoResumeMaxRelays:  spi.ClampTaskResumeMaxRelays(tunables.AutoResumeMaxRelays),
			AutoResumeIncludeGit: spi.EffectiveTaskResumeIncludeGit(tunables.AutoResumeIncludeGit),
		}
	} else {
		if urgent {
			tunables := c.loadGuardTunables(ctx, plat)
			if activeAbnormal || spi.EffectiveUrgentBypass(tunables.UrgentBypassCooldown) {
				dec.Urgent = true
			}
		}
		if activeAbnormal {
			dec.ActiveAbnormal = true
		}
		if reason != "" {
			dec.Reason = reason
		}
	}
	c.executeAutoSwitchDecision(ctx, plug, plat, activeID, dec, nowMs)
}

func (c *Coordinator) schedulePendingTurnSwitch(plat, targetID, targetTitle, reason string, nowMs int64) {
	c.turnMu.Lock()
	if existing, ok := c.pendingTurns[plat]; ok && existing != nil {
		existing.targetID = targetID
		existing.targetTitle = targetTitle
		existing.reason = reason
		c.turnMu.Unlock()
		return
	}
	deadlineMs := nowMs + turnBoundaryMaxWaitDuration.Milliseconds()
	pt := &pendingTurnSwitch{
		platformID:  plat,
		targetID:    targetID,
		targetTitle: targetTitle,
		reason:      reason,
		createdAtMs: nowMs,
		deadlineMs:  deadlineMs,
	}
	pt.timer = time.AfterFunc(turnBoundaryMaxWaitDuration, func() {
		runCtx := c.bgCtx
		if runCtx == nil {
			runCtx = context.Background()
		}
		c.releasePendingTurnSwitch(runCtx, plat, "等待回合边界超时，自动执行切换")
	})
	c.pendingTurns[plat] = pt
	c.turnMu.Unlock()

	if c.env != nil && c.env.Log != nil {
		c.env.Log.Info("ai.autoguard", "检测到活跃回合进行中，已挂起至本轮结束安全切号 platform=%s target=%s maxWait=%s", plat, targetTitle, turnBoundaryMaxWaitDuration)
	}
	c.host.NotifyPlatformChanged(plat)
}

func (c *Coordinator) clearPendingTurnSwitch(plat string) bool {
	c.turnMu.Lock()
	pt, ok := c.pendingTurns[plat]
	if ok {
		delete(c.pendingTurns, plat)
		if pt != nil && pt.timer != nil {
			pt.timer.Stop()
		}
	}
	c.turnMu.Unlock()
	return ok
}

func (c *Coordinator) getPendingTurnSwitch(plat string) (targetTitle string, waitSec int, active bool) {
	c.turnMu.Lock()
	pt := c.pendingTurns[plat]
	c.turnMu.Unlock()
	if pt == nil {
		return "", 0, false
	}
	rem := int((pt.deadlineMs - time.Now().UnixMilli() + 999) / 1000)
	if rem < 0 {
		rem = 0
	}
	return pt.targetTitle, rem, true
}

func (c *Coordinator) releasePendingTurnSwitch(ctx context.Context, plat, triggerNote string) {
	c.turnMu.Lock()
	pt, ok := c.pendingTurns[plat]
	if ok {
		delete(c.pendingTurns, plat)
		if pt != nil && pt.timer != nil {
			pt.timer.Stop()
		}
	}
	c.turnMu.Unlock()
	if !ok || pt == nil {
		return
	}
	// 标记当前不再处于回合中，随后立即触发正式切号。
	c.watchMu.Lock()
	c.turnActiveUntil[plat] = 0
	c.watchMu.Unlock()
	reason := pt.reason
	if triggerNote != "" {
		reason = reason + "（" + triggerNote + "）"
	}
	c.TriggerSignalAutoSwitch(ctx, plat, reason, false, false)
}

type freshClientRunningChecker interface {
	IsPlatformClientRunningFresh(ctx context.Context, platformID string) bool
}

func (c *Coordinator) isPlatformGUIRunningFresh(ctx context.Context, plat string) (running bool, known bool) {
	if c == nil || c.host == nil {
		return true, false
	}
	if fresh, ok := c.host.(freshClientRunningChecker); ok {
		return fresh.IsPlatformClientRunningFresh(ctx, plat), true
	}
	checker, ok := c.host.(clientRunningChecker)
	if !ok {
		return true, false
	}
	return checker.IsPlatformClientRunning(ctx, plat), true
}

// waitClientReadyAfterRestart 用无缓存真实进程探测替代 30s 脏缓存与盲等，客户端一旦拉起立刻放行续跑闭环。
func (c *Coordinator) waitClientReadyAfterRestart(ctx context.Context, plat string) {
	_, hasFresh := c.host.(freshClientRunningChecker)
	_, hasCached := c.host.(clientRunningChecker)
	if !hasFresh && !hasCached {
		select {
		case <-ctx.Done():
		case <-time.After(600 * time.Millisecond):
		}
		return
	}
	deadline := time.Now().Add(clientReadyPollMaxWait)
	for time.Now().Before(deadline) {
		if running, _ := c.isPlatformGUIRunningFresh(ctx, plat); running {
			// 给新拉起的进程 250ms 完成本地凭据/IPC 初始化
			select {
			case <-ctx.Done():
			case <-time.After(250 * time.Millisecond):
			}
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(clientReadyPollInterval):
		}
	}
}
