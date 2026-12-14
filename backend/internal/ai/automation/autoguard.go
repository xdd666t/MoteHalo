package automation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"mote/backend/internal/ai/automation/safety"
	"mote/backend/internal/ai/spi"
)

const (
	autoSwitchCooldownMs       = 30_000
	autoFailQuarantineMs       = 5 * 60 * 1000
	autoDepartedCooldownMs     = 3 * 60 * 1000
	autoRestartUrgentFloorMs   = 25_000
	autoRestartStormWindowMs   = 3 * 60 * 1000
	autoRestartStormMaxCount   = 2
	autoRestartStormCooldownMs = 3 * 60 * 1000
	autoSwitchMaxAttempts      = 5
	resumeRelayWindowMs        = 30 * 60 * 1000
)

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

// EvaluateAutoGuard 评估指定平台的自动切号守卫：
// 支持平台自定义 AutoGuardInspectCapable / AutoGuardCapable，否则走全平台统一的百分比+严格分区隔离+FEFO评估器；
// 统一采用极速重启切号闭环（单步边界极速重启 / 立即极速重启；客户端未运行时静默同步凭据不弹窗）、有序多候选 Failover 与失败候选临时隔离。
func (c *Coordinator) EvaluateAutoGuard(ctx context.Context, platformID string) {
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
	if !insp.Decision.ShouldSwitch {
		return
	}
	c.executeAutoSwitchDecision(ctx, plug, plat, activeID, insp.Decision, nowMs)
}

func (c *Coordinator) inspectPlatformAutoGuard(ctx context.Context, plug spi.PlatformPlugin, accs []spi.StoredAccount, activeID string, nowMs int64) spi.AutoGuardInspection {
	plat := plug.Descriptor().ID
	if inspector := spi.ResolveCapabilities(plug).AutoGuard.Inspect; inspector != nil {
		return inspector.InspectAutoGuard(ctx, accs, activeID, nowMs)
	}
	if custom := spi.ResolveCapabilities(plug).AutoGuard.Guard; custom != nil {
		dec := custom.EvaluateAutoGuard(ctx, accs, activeID, nowMs)
		enabled, _ := extractAutoSwitchGuardSpec(c.repo.GetPlatformSettings(ctx, plat))
		execMode := spi.NormalizeAutoSwitchExecutionMode(dec.ExecutionMode)
		return spi.AutoGuardInspection{
			Enabled:           enabled,
			ExecutionMode:     execMode,
			SelectionStrategy: spi.AutoSwitchStrategyFEFO,
			Decision:          dec,
		}
	}
	var cfg spi.PercentAutoSwitchConfig
	if raw := c.repo.GetPlatformSettings(ctx, plat); len(raw) > 0 {
		var wrapper struct {
			AutoSwitch *spi.PercentAutoSwitchConfig `json:"autoSwitch"`
		}
		if json.Unmarshal(raw, &wrapper) == nil && wrapper.AutoSwitch != nil {
			cfg = *wrapper.AutoSwitch
		}
	}
	projs := make([]spi.AccountProjection, len(accs))
	for i, a := range accs {
		projs[i] = plug.ProjectAccount(a, nowMs)
	}
	return safety.InspectPercentGuardAt(cfg, accs, projs, activeID, nowMs)
}

func (c *Coordinator) loadGuardTunables(ctx context.Context, plat string) spi.PercentAutoSwitchConfig {
	def := spi.DefaultPercentAutoSwitchConfig()
	raw := c.repo.GetPlatformSettings(ctx, plat)
	if len(raw) == 0 {
		return def
	}
	var wrap struct {
		AutoSwitch *spi.PercentAutoSwitchConfig `json:"autoSwitch"`
		Alert      *spi.PercentAutoSwitchConfig `json:"alert"`
	}
	if json.Unmarshal(raw, &wrap) != nil {
		return def
	}
	if wrap.AutoSwitch != nil {
		return *wrap.AutoSwitch
	}
	if wrap.Alert != nil {
		return *wrap.Alert
	}
	return def
}

func (c *Coordinator) executeAutoSwitchDecision(ctx context.Context, plug spi.PlatformPlugin, plat, activeID string, dec spi.AutoSwitchDecision, nowMs int64) {
	if !dec.ShouldSwitch {
		return
	}
	cooldownMs := spi.EffectiveAutoSwitchCooldownMs(dec.CooldownSec)
	if !dec.Urgent && !c.canTriggerAutoSwitch(plat, nowMs, cooldownMs) {
		return
	}
	candidates := collectDecisionCandidates(dec, activeID)
	if len(candidates) == 0 {
		return
	}
	execMode := spi.NormalizeAutoSwitchExecutionMode(dec.ExecutionMode)
	guiRunning, guiKnown := c.isPlatformGUIRunningFresh(ctx, plat)
	autoIdleWriteOnly := guiKnown && !guiRunning
	if !autoIdleWriteOnly && c.blockByRestartGuard(plat, dec, nowMs) {
		return
	}
	if c.deferToTurnBoundary(ctx, plug, plat, execMode, autoIdleWriteOnly, dec, candidates[0], nowMs) {
		return
	}
	c.clearPendingTurnSwitch(plat)

	taskResumer := spi.ResolveCapabilities(plug).AutoGuard.TaskResume
	capturedTask := capturePreSwitchTask(ctx, dec.AutoResumeEnabled, taskResumer, nowMs)
	c.tryAutoSwitchCandidates(ctx, plat, activeID, candidates, dec, autoIdleWriteOnly, cooldownMs, taskResumer, capturedTask, nowMs)
}

func (c *Coordinator) blockByRestartGuard(plat string, dec spi.AutoSwitchDecision, nowMs int64) bool {
	remSec, stormTripped, blocked := c.checkAndTripRestartGuard(plat, nowMs)
	if !blocked {
		return false
	}
	if c.env != nil && c.env.Log != nil {
		if stormTripped {
			c.env.Log.Warn("ai.autoguard", "短时间内已连续自动切号重启 %d 次，触发防风暴熔断冷却 %ds platform=%s reason=%s", autoRestartStormMaxCount, remSec, plat, dec.Reason)
		} else {
			c.env.Log.Info("ai.autoguard", "客户端重启保护冷却中（剩 %ds），暂缓本次自动切号 platform=%s urgent=%v reason=%s", remSec, plat, dec.Urgent, dec.Reason)
		}
	}
	return true
}

func (c *Coordinator) deferToTurnBoundary(
	ctx context.Context,
	plug spi.PlatformPlugin,
	plat, execMode string,
	autoIdleWriteOnly bool,
	dec spi.AutoSwitchDecision,
	firstCandidate string,
	nowMs int64,
) bool {
	if execMode != spi.AutoSwitchExecTurnBoundary || autoIdleWriteOnly || dec.Urgent || dec.ActiveAbnormal || !c.isTurnInProgress(plat, nowMs) {
		return false
	}
	targetTitle := firstCandidate
	if acc, found, _ := c.repo.GetAccount(ctx, plat, firstCandidate); found {
		targetTitle = spi.NonEmptyOr(plug.ProjectAccount(acc, nowMs).Title, acc.Identity)
	}
	c.schedulePendingTurnSwitch(plat, firstCandidate, targetTitle, dec.Reason, nowMs)
	return true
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

func (c *Coordinator) tryAutoSwitchCandidates(
	ctx context.Context,
	plat, activeID string,
	candidates []string,
	dec spi.AutoSwitchDecision,
	autoIdleWriteOnly bool,
	cooldownMs int64,
	taskResumer spi.TaskResumeCapable,
	capturedTask *spi.TaskResumeContext,
	nowMs int64,
) {
	quarantineMs := spi.EffectiveAutoFailQuarantineMs(dec.FailQuarantineMin)
	attempted := 0
	for _, cid := range candidates {
		if attempted >= autoSwitchMaxAttempts {
			break
		}
		if c.isAutoFailQuarantined(plat, cid, nowMs) || c.isAutoDeparted(plat, cid, nowMs) {
			continue
		}
		attempted++
		opts := spi.SwitchOptions{
			Platform:          plat,
			AccountID:         cid,
			Trigger:           "auto",
			AutoReason:        dec.Reason,
			AutoIdleWriteOnly: autoIdleWriteOnly,
		}
		swRes, swErr := c.host.SwitchAccount(ctx, plat, cid, opts)
		if errors.Is(swErr, spi.ErrSwitchStateNotSaved) {
			c.markAutoSwitch(plat, nowMs)
			if c.env != nil && c.env.Log != nil {
				c.env.Log.Warn("ai.autoguard", "自动切号已写入客户端但记录未保存 platform=%s candidate=%s err=%v", plat, cid, swErr)
			}
			return
		}
		if swErr != nil {
			c.markAutoFailQuarantine(plat, cid, nowMs, quarantineMs)
			if c.env != nil && c.env.Log != nil {
				c.env.Log.Warn("ai.autoguard", "自动切号候选失败，尝试下一候选 platform=%s candidate=%s attempt=%d err=%v", plat, cid, attempted, swErr)
			}
			continue
		}
		c.finalizeAutoSwitchSuccess(plat, activeID, cid, attempted, cooldownMs, dec, swRes, taskResumer, capturedTask, nowMs)
		return
	}
	if attempted > 0 && c.env != nil && c.env.Log != nil {
		c.env.Log.Warn("ai.autoguard", "自动切号候选池全部尝试失败 platform=%s attempts=%d reason=%s", plat, attempted, dec.Reason)
	}
}

func (c *Coordinator) finalizeAutoSwitchSuccess(
	plat, activeID, cid string,
	attempted int,
	cooldownMs int64,
	dec spi.AutoSwitchDecision,
	swRes spi.SwitchResult,
	taskResumer spi.TaskResumeCapable,
	capturedTask *spi.TaskResumeContext,
	nowMs int64,
) {
	c.clearAutoFailQuarantine(plat, cid)
	c.clearAutoDeparted(plat, cid)
	if activeID != "" && activeID != cid {
		c.markAutoDeparted(plat, activeID, nowMs, max(cooldownMs, autoDepartedCooldownMs))
	}
	c.markAutoSwitch(plat, nowMs)
	if swRes.Restarted {
		c.recordAutoRestart(plat, nowMs)
	}
	if c.env != nil && c.env.Log != nil {
		c.env.Log.Info("ai.autoguard", "触发自动切号成功 platform=%s candidate=%s attempt=%d restart=%v reason=%s", plat, cid, attempted, swRes.Restarted, dec.Reason)
	}
	if dec.AutoResumeEnabled && taskResumer != nil {
		c.dispatchPostSwitchTaskResume(plat, taskResumer, capturedTask, dec, cid, swRes.AccountLabel, swRes.Restarted, nowMs)
	}
}

func collectDecisionCandidates(dec spi.AutoSwitchDecision, activeID string) []string {
	raw := dec.CandidateIDs
	if len(raw) == 0 && strings.TrimSpace(dec.CandidateID) != "" {
		raw = []string{dec.CandidateID}
	}
	out := make([]string, 0, len(raw))
	seen := make(map[string]struct{}, len(raw))
	for _, id := range raw {
		clean := strings.TrimSpace(id)
		if clean == "" || clean == activeID {
			continue
		}
		if _, dup := seen[clean]; dup {
			continue
		}
		seen[clean] = struct{}{}
		out = append(out, clean)
	}
	return out
}

func (c *Coordinator) canTriggerAutoSwitch(platformID string, nowMs, cooldownMs int64) bool {
	if cooldownMs <= 0 {
		cooldownMs = autoSwitchCooldownMs
	}
	c.autoGuardMu.Lock()
	defer c.autoGuardMu.Unlock()
	last := c.autoSwitchLast[platformID]
	return nowMs-last >= cooldownMs
}

func (c *Coordinator) markAutoSwitch(platformID string, nowMs int64) {
	c.autoGuardMu.Lock()
	c.autoSwitchLast[platformID] = nowMs
	c.autoGuardMu.Unlock()
}

func (c *Coordinator) isAutoFailQuarantined(platformID, accountID string, nowMs int64) bool {
	key := platformID + ":" + accountID
	c.autoGuardMu.Lock()
	defer c.autoGuardMu.Unlock()
	until, ok := c.autoFailUntil[key]
	if !ok {
		return false
	}
	if nowMs >= until {
		delete(c.autoFailUntil, key)
		return false
	}
	return true
}

func (c *Coordinator) markAutoFailQuarantine(platformID, accountID string, nowMs, quarantineMs int64) {
	if quarantineMs <= 0 {
		quarantineMs = autoFailQuarantineMs
	}
	key := platformID + ":" + accountID
	c.autoGuardMu.Lock()
	c.autoFailUntil[key] = nowMs + quarantineMs
	c.autoGuardMu.Unlock()
}

func (c *Coordinator) dispatchPostSwitchTaskResume(
	plat string,
	resumer spi.TaskResumeCapable,
	captured *spi.TaskResumeContext,
	dec spi.AutoSwitchDecision,
	newAccountID, newAccountLabel string,
	clientRestartedGUI bool,
	nowMs int64,
) {
	if captured == nil {
		c.setLastTaskResume(plat, spi.TaskResumeResult{
			Attempted:    false,
			Succeeded:    true,
			Mode:         "skipped",
			Message:      "切号前未检测到正在进行的未完结任务，无需自动续跑",
			ExecutedAtMs: nowMs,
		})
		c.host.NotifyPlatformChanged(plat)
		return
	}
	maxRelays := spi.ClampTaskResumeMaxRelays(dec.AutoResumeMaxRelays)
	relayIdx, allowed := c.consumeResumeRelayBudget(plat, captured.WorkspaceDir, maxRelays, nowMs)
	if !allowed {
		res := spi.TaskResumeResult{
			Attempted:    true,
			Succeeded:    false,
			Mode:         "circuit_open",
			SessionID:    captured.SessionID,
			WorkspaceDir: captured.WorkspaceDir,
			RelayCount:   relayIdx,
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
		Mode:               spi.NormalizeTaskResumeMode(dec.AutoResumeMode),
		Prompt:             dec.AutoResumePrompt,
		IncludeGitStatus:   dec.AutoResumeIncludeGit,
		MaxAutoRelays:      maxRelays,
		RelayIndex:         relayIdx,
		NewAccountID:       newAccountID,
		NewAccountLabel:    newAccountLabel,
		ClientRestartedGUI: clientRestartedGUI,
	}
	runCtx := c.bgCtx
	if runCtx == nil {
		runCtx = context.Background()
	}
	c.spawn(func() {
		if clientRestartedGUI {
			c.waitClientReadyAfterRestart(runCtx, plat)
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

func (c *Coordinator) clearAutoFailQuarantine(platformID, accountID string) {
	key := platformID + ":" + accountID
	c.autoGuardMu.Lock()
	delete(c.autoFailUntil, key)
	c.autoGuardMu.Unlock()
}

// OnManualSwitch 在用户手动切号后清理目标账号的防乒乓/失败隔离，并重置该平台的重启风暴熔断器。
func (c *Coordinator) OnManualSwitch(platformID, accountID string) {
	if c == nil {
		return
	}
	plat := strings.ToLower(strings.TrimSpace(platformID))
	accID := strings.TrimSpace(accountID)
	c.autoGuardMu.Lock()
	if accID != "" {
		key := plat + ":" + accID
		delete(c.autoDepartUntil, key)
		delete(c.autoFailUntil, key)
	}
	delete(c.autoStormUntil, plat)
	delete(c.autoRestartTimes, plat)
	c.autoGuardMu.Unlock()
}

func (c *Coordinator) isAutoDeparted(platformID, accountID string, nowMs int64) bool {
	key := platformID + ":" + accountID
	c.autoGuardMu.Lock()
	defer c.autoGuardMu.Unlock()
	until, ok := c.autoDepartUntil[key]
	if !ok {
		return false
	}
	if nowMs >= until {
		delete(c.autoDepartUntil, key)
		return false
	}
	return true
}

func (c *Coordinator) markAutoDeparted(platformID, accountID string, nowMs, durationMs int64) {
	if durationMs <= 0 {
		durationMs = autoDepartedCooldownMs
	}
	key := platformID + ":" + accountID
	c.autoGuardMu.Lock()
	if c.autoDepartUntil == nil {
		c.autoDepartUntil = make(map[string]int64)
	}
	c.autoDepartUntil[key] = nowMs + durationMs
	c.autoGuardMu.Unlock()
}

func (c *Coordinator) clearAutoDeparted(platformID, accountID string) {
	key := platformID + ":" + accountID
	c.autoGuardMu.Lock()
	delete(c.autoDepartUntil, key)
	c.autoGuardMu.Unlock()
}

func (c *Coordinator) recordAutoRestart(platformID string, nowMs int64) {
	c.autoGuardMu.Lock()
	defer c.autoGuardMu.Unlock()
	if c.autoRestartTimes == nil {
		c.autoRestartTimes = make(map[string][]int64)
	}
	cutoff := nowMs - autoRestartStormWindowMs
	kept := c.autoRestartTimes[platformID][:0]
	for _, ts := range c.autoRestartTimes[platformID] {
		if ts > cutoff {
			kept = append(kept, ts)
		}
	}
	kept = append(kept, nowMs)
	c.autoRestartTimes[platformID] = kept
}

func (c *Coordinator) checkAndTripRestartGuard(platformID string, nowMs int64) (remainingSec int, stormTripped bool, blocked bool) {
	c.autoGuardMu.Lock()
	defer c.autoGuardMu.Unlock()
	if until := c.autoStormUntil[platformID]; until > nowMs {
		return int((until - nowMs + 999) / 1000), false, true
	} else if until > 0 {
		delete(c.autoStormUntil, platformID)
	}
	cutoff := nowMs - autoRestartStormWindowMs
	raw := c.autoRestartTimes[platformID]
	kept := raw[:0]
	for _, ts := range raw {
		if ts > cutoff {
			kept = append(kept, ts)
		}
	}
	if len(kept) == 0 {
		delete(c.autoRestartTimes, platformID)
		return 0, false, false
	}
	c.autoRestartTimes[platformID] = kept
	last := kept[len(kept)-1]
	if rem := autoRestartUrgentFloorMs - (nowMs - last); rem > 0 {
		return int((rem + 999) / 1000), false, true
	}
	if len(kept) >= autoRestartStormMaxCount {
		if c.autoStormUntil == nil {
			c.autoStormUntil = make(map[string]int64)
		}
		c.autoStormUntil[platformID] = nowMs + autoRestartStormCooldownMs
		return int((autoRestartStormCooldownMs + 999) / 1000), true, true
	}
	return 0, false, false
}

func (c *Coordinator) restartGuardRemainingSeconds(platformID string, nowMs int64) (remainingSec int, stormActive bool) {
	c.autoGuardMu.Lock()
	defer c.autoGuardMu.Unlock()
	if until := c.autoStormUntil[platformID]; until > nowMs {
		return int((until - nowMs + 999) / 1000), true
	}
	cutoff := nowMs - autoRestartStormWindowMs
	var last int64
	recentCount := 0
	for _, ts := range c.autoRestartTimes[platformID] {
		if ts > cutoff {
			recentCount++
			if ts > last {
				last = ts
			}
		}
	}
	if last > 0 {
		if rem := autoRestartUrgentFloorMs - (nowMs - last); rem > 0 {
			return int((rem + 999) / 1000), false
		}
	}
	if recentCount >= autoRestartStormMaxCount {
		return int((autoRestartStormCooldownMs + 999) / 1000), true
	}
	return 0, false
}
