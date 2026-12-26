package automation

import (
	"context"
	"strings"
	"time"

	"motehalo/backend/internal/ai/automation/safety"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

const (
	turnBoundaryMaxWaitDuration = 5 * time.Minute
	turnBoundaryPollInterval    = 3 * time.Second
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
	c.guard.Invalidate(plat)
	c.clearPendingTurnSwitch(plat)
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
		if lq := spi.ResolveCapabilities(plug).LiveQuota.Projector; lq != nil {
			c.processLiveQuotaForPlatform(ctx, plug, lq, time.Now().UnixMilli())
		}
		c.EvaluateAutoGuard(ctx, plat)
	})
}

func (c *Coordinator) schedulePendingTurnSwitch(ctx context.Context, plat, targetID, targetTitle, reason string, nowMs int64) {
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
	pt.timer = time.AfterFunc(turnBoundaryPollInterval, func() {
		c.pollPendingTurnSwitch(plat)
	})
	c.pendingTurns[plat] = pt
	c.turnMu.Unlock()

	c.recordAutoSwitchEvent(plat, spi.AutoSwitchEventSummary{
		Kind: "deferred", Reason: i18n.T("ai.automation.turnDeferReason"), TargetTitle: targetTitle, AtMs: nowMs,
	})
	c.emitAutoSwitchDebug(ctx, plat, safety.AutoSwitchDebugRecord{
		Event: "turn_defer", TargetID: targetID, TargetLabel: targetTitle, Reason: reason,
		Detail: i18n.T("ai.automation.turnDeferDetail", i18n.Vars{"wait": turnBoundaryMaxWaitDuration}),
	})
	if c.env != nil && c.env.Log != nil {
		c.env.Log.Info("ai.autoguard", "%s", i18n.T("ai.automation.turnDeferLog", i18n.Vars{"plat": plat, "target": targetTitle, "wait": turnBoundaryMaxWaitDuration}))
	}
	c.host.NotifyPlatformChanged(plat)
}

func (c *Coordinator) pollPendingTurnSwitch(plat string) {
	runCtx := c.bgCtx
	if runCtx == nil {
		runCtx = context.Background()
	}
	if runCtx.Err() != nil {
		c.clearPendingTurnSwitch(plat)
		return
	}
	nowMs := time.Now().UnixMilli()
	c.turnMu.Lock()
	pt, ok := c.pendingTurns[plat]
	if !ok || pt == nil {
		c.turnMu.Unlock()
		return
	}
	if !c.isTurnInProgress(plat, nowMs) {
		c.turnMu.Unlock()
		c.releasePendingTurnSwitch(runCtx, plat, i18n.T("ai.automation.turnEndedConfirm"))
		return
	}
	if nowMs >= pt.deadlineMs {
		delete(c.pendingTurns, plat)
		pt.timer = nil
		targetTitle := pt.targetTitle
		c.turnMu.Unlock()
		msg := i18n.T("ai.automation.turnTimeoutMsg")
		c.recordAutoSwitchEvent(plat, spi.AutoSwitchEventSummary{
			Kind: "deferred", Reason: msg, TargetTitle: targetTitle, AtMs: nowMs,
		})
		c.emitAutoSwitchDebug(runCtx, plat, safety.AutoSwitchDebugRecord{
			Event: "turn_timeout", TargetLabel: targetTitle, Reason: msg,
		})
		if c.env != nil && c.env.Log != nil {
			c.env.Log.Info("ai.autoguard", "%s platform=%s target=%s", msg, plat, targetTitle)
		}
		c.host.NotifyPlatformChanged(plat)
		return
	}
	pt.timer = time.AfterFunc(turnBoundaryPollInterval, func() {
		c.pollPendingTurnSwitch(plat)
	})
	c.turnMu.Unlock()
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
	defer c.turnMu.Unlock()
	pt := c.pendingTurns[plat]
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

	c.emitAutoSwitchDebug(ctx, plat, safety.AutoSwitchDebugRecord{
		Event: "turn_release", TargetID: pt.targetID, TargetLabel: pt.targetTitle, Reason: pt.reason, Detail: triggerNote,
	})
	c.EvaluateAutoGuard(ctx, plat)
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
