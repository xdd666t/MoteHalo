package automation

import (
	"context"
	"strings"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

const resumeRelayWindowMs = 30 * 60 * 1000

type resumeRelayCounter struct {
	count         int
	windowStartMs int64
}

// LastTaskResume 返回指定平台最近一次切号后任务自动续跑的执行记录（内存态，零 I/O）。
func (c *Coordinator) LastTaskResume(platformID string) *spi.TaskResumeResult {
	if c == nil {
		return nil
	}
	plat := strings.ToLower(strings.TrimSpace(platformID))
	c.taskResumeMu.Lock()
	res, ok := c.lastTaskResume[plat]
	c.taskResumeMu.Unlock()
	if !ok {
		return nil
	}
	cp := res
	return &cp
}

func (c *Coordinator) setLastTaskResume(platformID string, res spi.TaskResumeResult) {
	if c == nil {
		return
	}
	plat := strings.ToLower(strings.TrimSpace(platformID))
	c.taskResumeMu.Lock()
	if c.lastTaskResume == nil {
		c.lastTaskResume = make(map[string]spi.TaskResumeResult)
	}
	c.lastTaskResume[plat] = res
	c.taskResumeMu.Unlock()
}

func (c *Coordinator) consumeResumeRelayBudget(platformID, workspaceDir string, maxRelays int, nowMs int64) (relayIndex int, allowed bool) {
	key := strings.ToLower(strings.TrimSpace(platformID)) + "|" + strings.ToLower(strings.TrimSpace(workspaceDir))
	c.taskResumeMu.Lock()
	defer c.taskResumeMu.Unlock()
	if c.resumeRelayTrack == nil {
		c.resumeRelayTrack = make(map[string]resumeRelayCounter)
	}
	cur := c.resumeRelayTrack[key]
	if cur.windowStartMs == 0 || nowMs-cur.windowStartMs > resumeRelayWindowMs {
		cur = resumeRelayCounter{count: 0, windowStartMs: nowMs}
	}
	if cur.count >= maxRelays {
		return cur.count, false
	}
	cur.count++
	c.resumeRelayTrack[key] = cur
	return cur.count, true
}

func capturePreSwitchTask(ctx context.Context, enabled bool, taskResumer spi.TaskResumeCapable, nowMs int64) *spi.TaskResumeContext {
	if !enabled || taskResumer == nil {
		return nil
	}
	if captured, hasActive := taskResumer.CaptureActiveTaskContext(ctx, nowMs); hasActive && captured != nil {
		return captured
	}
	return nil
}

func (c *Coordinator) dispatchPostSwitchTaskResume(
	plat string,
	resumer spi.TaskResumeCapable,
	captured *spi.TaskResumeContext,
	dec spi.AutoSwitchDecision,
	newAccountID, newAccountLabel string,
	clientRestartedGUI bool, epoch uint64,
	nowMs int64,
) {
	if captured == nil {
		c.setLastTaskResume(plat, spi.TaskResumeResult{
			Attempted: false, Succeeded: true, Mode: "skipped",
			Message: i18n.T("ai.automation.resumeNoActiveTask"), ExecutedAtMs: nowMs,
		})
		c.host.NotifyPlatformChanged(plat)
		return
	}
	maxRelays := spi.ClampTaskResumeMaxRelays(dec.AutoResumeMaxRelays)
	relayIdx, allowed := c.consumeResumeRelayBudget(plat, captured.WorkspaceDir, maxRelays, nowMs)
	if !allowed {
		res := spi.TaskResumeResult{
			Attempted: true, Succeeded: false, Mode: "circuit_open",
			SessionID: captured.SessionID, WorkspaceDir: captured.WorkspaceDir, RelayCount: relayIdx,
			Message:      i18n.T("ai.automation.resumeCircuitOpen", i18n.Vars{"count": relayIdx, "max": maxRelays}),
			ExecutedAtMs: nowMs,
		}
		c.setLastTaskResume(plat, res)
		if c.env != nil && c.env.Log != nil {
			c.env.Log.Warn("ai.autoguard", "%s", i18n.T("ai.automation.resumeCircuitLog", i18n.Vars{"plat": plat, "count": relayIdx, "max": maxRelays}))
		}
		c.host.NotifyPlatformChanged(plat)
		return
	}

	opts := spi.TaskResumeOptions{
		Mode: spi.NormalizeTaskResumeMode(dec.AutoResumeMode), Prompt: dec.AutoResumePrompt,
		IncludeGitStatus: dec.AutoResumeIncludeGit, MaxAutoRelays: maxRelays, RelayIndex: relayIdx,
		NewAccountID: newAccountID, NewAccountLabel: newAccountLabel, ClientRestartedGUI: clientRestartedGUI,
	}
	runCtx := c.bgCtx
	if runCtx == nil {
		runCtx = context.Background()
	}
	c.spawn(func() {
		if runCtx.Err() != nil || !c.guard.Current(plat, epoch) {
			return
		}
		latest, ok := resumer.CaptureActiveTaskContext(runCtx, time.Now().UnixMilli())
		if !ok || latest == nil || latest.SessionID != captured.SessionID || latest.LastUserGoal != captured.LastUserGoal {
			return
		}
		if !c.guard.Current(plat, epoch) || !c.loadGuardTunables(runCtx, plat).AutoSwitchEnabled {
			return
		}
		res := resumer.ResumeInterruptedTask(runCtx, captured, opts)
		res.RelayCount = relayIdx
		if res.ExecutedAtMs == 0 {
			res.ExecutedAtMs = time.Now().UnixMilli()
		}
		c.setLastTaskResume(plat, res)
		if c.env != nil && c.env.Log != nil {
			if res.Succeeded {
				c.env.Log.Info("ai.autoguard", "%s", i18n.T("ai.automation.resumeTriggeredLog", i18n.Vars{"plat": plat, "mode": res.Mode, "count": relayIdx, "max": maxRelays, "msg": res.Message}))
			} else {
				c.env.Log.Warn("ai.autoguard", "%s", i18n.T("ai.automation.resumeFailedLog", i18n.Vars{"plat": plat, "mode": res.Mode, "err": res.Error}))
			}
		}
		c.host.NotifyPlatformChanged(plat)
	})
}
