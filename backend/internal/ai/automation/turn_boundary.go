package automation

import (
	"context"
	"fmt"
	"strings"
	"time"

	"mote/backend/internal/ai/automation/safety"
	"mote/backend/internal/ai/spi"
)

const (
	turnBoundaryMaxWaitDuration = 5 * time.Minute
	turnBoundaryPollInterval    = 3 * time.Second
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
		Kind: "deferred", Reason: "检测到活跃回合进行中，等待本轮结束再安全重启", TargetTitle: targetTitle, AtMs: nowMs,
	})
	c.emitAutoSwitchDebug(ctx, plat, safety.AutoSwitchDebugRecord{
		Event: "turn_defer", TargetID: targetID, TargetLabel: targetTitle, Reason: reason,
		Detail: fmt.Sprintf("最长等待 %s，超时将暂缓不强杀", turnBoundaryMaxWaitDuration),
	})
	if c.env != nil && c.env.Log != nil {
		c.env.Log.Info("ai.autoguard", "检测到活跃回合进行中，已挂起等待本轮结束再安全切号 platform=%s target=%s maxWait=%s", plat, targetTitle, turnBoundaryMaxWaitDuration)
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
		c.releasePendingTurnSwitch(runCtx, plat, "会话已静默，放行安全切号")
		return
	}
	if nowMs >= pt.deadlineMs {
		delete(c.pendingTurns, plat)
		if pt.timer != nil {
			pt.timer.Stop()
		}
		targetTitle := pt.targetTitle
		c.turnMu.Unlock()
		msg := "等待本轮生成结束超过 5 分钟，已暂缓本次自动切号以免打断对话"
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
	c.watchMu.Lock()
	c.turnActiveUntil[plat] = 0
	c.watchMu.Unlock()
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
