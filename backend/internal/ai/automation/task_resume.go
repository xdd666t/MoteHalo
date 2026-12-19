package automation

import (
	"context"
	"fmt"
	"strings"
	"time"

	"motehalo/backend/internal/ai/spi"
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
			Message: "切号前未检测到正在进行的未完结任务，无需自动续跑", ExecutedAtMs: nowMs,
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
			Message:      fmt.Sprintf("30 分钟内已连续自动续跑 %d/%d 次，触发安全熔断以防止死循环耗尽号池", relayIdx, maxRelays),
			ExecutedAtMs: nowMs,
		}
		c.setLastTaskResume(plat, res)
		if c.env != nil && c.env.Log != nil {
			c.env.Log.Warn("ai.autoguard", "自动续跑触发熔断 platform=%s relays=%d/%d", plat, relayIdx, maxRelays)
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
				c.env.Log.Info("ai.autoguard", "切号后任务自动续跑已触发 platform=%s mode=%s relay=%d/%d msg=%s", plat, res.Mode, relayIdx, maxRelays, res.Message)
			} else {
				c.env.Log.Warn("ai.autoguard", "切号后任务自动续跑失败 platform=%s mode=%s err=%s", plat, res.Mode, res.Error)
			}
		}
		c.host.NotifyPlatformChanged(plat)
	})
}
