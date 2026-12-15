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
	autoSwitchMaxAttempts       = 5
	candidateFreshVerifyTTLMs   = 60 * 1000
	candidateVerifyTimeout      = 12 * time.Second
	postSwitchReconcileSettleMs = 2_000
)

// AutoSwitchDebugLogPath 返回自动切号排障 JSONL 日志文件路径。
func (c *Coordinator) AutoSwitchDebugLogPath() string {
	if c == nil {
		return ""
	}
	if c.switchLog != nil && c.switchLog.LogPath() != "" {
		return c.switchLog.LogPath()
	}
	if c.env == nil {
		return ""
	}
	return safety.ResolveAutoSwitchDebugLogPath(c.env.AppPaths)
}

func (c *Coordinator) emitAutoSwitchDebug(ctx context.Context, plat string, rec safety.AutoSwitchDebugRecord) {
	if c == nil || c.switchLog == nil {
		return
	}
	if !c.loadGuardTunables(ctx, plat).DebugLogEnabled {
		return
	}
	rec.Platform = plat
	c.switchLog.Emit(true, rec)
}

func (c *Coordinator) recordAutoSwitchEvent(plat string, ev spi.AutoSwitchEventSummary) {
	if c == nil || c.guard == nil {
		return
	}
	c.guard.RecordEvent(plat, ev)
}

// EvaluateAutoGuard 评估指定平台的自动切号守卫（严格以远端权威配额/状态为依据，平台级原子互斥防止并发双切）：
// 支持平台自定义 AutoGuardInspectCapable / AutoGuardCapable，否则走通用百分比守卫；
// 停启客户端前先实时验活目标候选号，切后检测凭据回弹，异常时触发指数退避熔断。
func (c *Coordinator) EvaluateAutoGuard(ctx context.Context, platformID string) {
	if c == nil || c.host == nil || c.repo == nil || c.guard == nil {
		return
	}
	plat := strings.ToLower(strings.TrimSpace(platformID))
	plug, ok := c.host.Plugin(plat)
	if !ok || plug.Descriptor().AutoSwitchUnsupported {
		return
	}
	if !c.guard.TryBeginSwitch(plat) {
		c.emitAutoSwitchDebug(ctx, plat, safety.AutoSwitchDebugRecord{
			Event:  "evaluate",
			Detail: "跳过：同平台已有自动切号流程在途",
		})
		return
	}
	defer c.guard.EndSwitch(plat)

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
	if !dec.Urgent && !c.guard.CanTriggerCooldown(plat, nowMs, cooldownMs) {
		remSec := c.guard.CooldownRemainingSeconds(plat, nowMs, cooldownMs)
		c.emitAutoSwitchDebug(ctx, plat, safety.AutoSwitchDebugRecord{
			Event: "blocked_cooldown", ActiveID: activeID, CooldownSec: remSec, Reason: dec.Reason,
		})
		return
	}
	candidates := collectDecisionCandidates(dec, activeID)
	if len(candidates) == 0 {
		return
	}
	execMode := spi.NormalizeAutoSwitchExecutionMode(dec.ExecutionMode)
	guiRunning, guiKnown := c.isPlatformGUIRunningFresh(ctx, plat)
	autoIdleWriteOnly := guiKnown && !guiRunning
	if !autoIdleWriteOnly && c.blockByRestartGuard(ctx, plat, activeID, dec, nowMs) {
		return
	}
	if c.deferToTurnBoundary(ctx, plug, plat, execMode, autoIdleWriteOnly, dec, candidates[0], nowMs) {
		return
	}
	c.clearPendingTurnSwitch(plat)

	taskResumer := spi.ResolveCapabilities(plug).AutoGuard.TaskResume
	capturedTask := capturePreSwitchTask(ctx, dec.AutoResumeEnabled, taskResumer, nowMs)
	c.tryAutoSwitchCandidates(ctx, plug, plat, activeID, candidates, dec, autoIdleWriteOnly, guiRunning, cooldownMs, taskResumer, capturedTask, nowMs)
}

func (c *Coordinator) blockByRestartGuard(ctx context.Context, plat, activeID string, dec spi.AutoSwitchDecision, nowMs int64) bool {
	remSec, level, stormReason, justTripped, blocked := c.guard.CheckAndTripRestartGuard(plat, nowMs)
	if !blocked {
		return false
	}
	evKind := "blocked"
	logEvent := "blocked_storm"
	if justTripped {
		evKind = "storm_tripped"
		logEvent = "storm_tripped"
	}
	detail := fmt.Sprintf("%s（退避剩余 %ds）", stormReason, remSec)
	c.recordAutoSwitchEvent(plat, spi.AutoSwitchEventSummary{
		Kind: evKind, Reason: stormReason, Detail: detail, AtMs: nowMs,
	})
	c.emitAutoSwitchDebug(ctx, plat, safety.AutoSwitchDebugRecord{
		Event: logEvent, ActiveID: activeID, Urgent: dec.Urgent,
		StormLevel: level, CooldownSec: remSec, Reason: dec.Reason, Detail: detail,
	})
	if c.env != nil && c.env.Log != nil {
		if justTripped {
			c.env.Log.Warn("ai.autoguard", "触发防重启风暴指数退避熔断 level=%d cooldown=%ds platform=%s reason=%s", level, remSec, plat, stormReason)
		} else {
			c.env.Log.Info("ai.autoguard", "重启保护/熔断冷却中（剩 %ds），暂缓本次自动切号 platform=%s urgent=%v reason=%s", remSec, plat, dec.Urgent, dec.Reason)
		}
	}
	c.host.NotifyPlatformChanged(plat)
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
	if execMode != spi.AutoSwitchExecTurnBoundary || autoIdleWriteOnly || dec.ActiveAbnormal || !c.isTurnInProgress(plat, nowMs) {
		return false
	}
	targetTitle := firstCandidate
	if acc, found, _ := c.repo.GetAccount(ctx, plat, firstCandidate); found {
		targetTitle = spi.NonEmptyOr(plug.ProjectAccount(acc, nowMs).Title, acc.Identity)
	}
	c.schedulePendingTurnSwitch(ctx, plat, firstCandidate, targetTitle, dec.Reason, nowMs)
	return true
}

func (c *Coordinator) tryAutoSwitchCandidates(
	ctx context.Context,
	plug spi.PlatformPlugin,
	plat, activeID string,
	candidates []string,
	dec spi.AutoSwitchDecision,
	autoIdleWriteOnly, guiRunning bool,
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
		if c.guard.IsFailQuarantined(plat, cid, nowMs) || c.guard.IsDeparted(plat, cid, nowMs) {
			continue
		}
		attempted++
		verifiedMetric, candTitle, okVerify, verifyErr := c.verifyCandidateBeforeSwitch(ctx, plug, plat, activeID, cid, nowMs)
		if !okVerify {
			c.guard.MarkFailQuarantine(plat, cid, nowMs, quarantineMs)
			detail := fmt.Sprintf("候选账号 %s 切前远端验活未通过（%s），已隔离并顺位检验下一候选", candTitle, verifyErr)
			c.recordAutoSwitchEvent(plat, spi.AutoSwitchEventSummary{
				Kind: "verify_failed", Reason: "切前候选验活未通过", Detail: detail, TargetTitle: candTitle, AtMs: nowMs,
			})
			c.emitAutoSwitchDebug(ctx, plat, safety.AutoSwitchDebugRecord{
				Event: "candidate_verify_fail", ActiveID: activeID, TargetID: cid, TargetLabel: candTitle,
				ExecutionMode: dec.ExecutionMode, GUIRunning: &guiRunning, Reason: dec.Reason, Error: verifyErr,
			})
			continue
		}
		autoReason := dec.Reason
		if verifiedMetric != "" {
			autoReason = fmt.Sprintf("%s；目标号验活通过（%s）", dec.Reason, verifiedMetric)
		}
		c.emitAutoSwitchDebug(ctx, plat, safety.AutoSwitchDebugRecord{
			Event: "switch_start", ActiveID: activeID, TargetID: cid, TargetLabel: candTitle,
			ExecutionMode: dec.ExecutionMode, GUIRunning: &guiRunning, Urgent: dec.Urgent, Reason: autoReason,
		})
		opts := spi.SwitchOptions{
			Platform:          plat,
			AccountID:         cid,
			Trigger:           "auto",
			AutoReason:        autoReason,
			AutoIdleWriteOnly: autoIdleWriteOnly,
		}
		swRes, swErr := c.host.SwitchAccount(ctx, plat, cid, opts)
		if errors.Is(swErr, spi.ErrSwitchStateNotSaved) {
			c.guard.MarkAutoSwitch(plat, nowMs)
			c.emitAutoSwitchDebug(ctx, plat, safety.AutoSwitchDebugRecord{
				Event: "switch_fail", ActiveID: activeID, TargetID: cid, TargetLabel: candTitle, Error: swErr.Error(),
			})
			if c.env != nil && c.env.Log != nil {
				c.env.Log.Warn("ai.autoguard", "自动切号已写入客户端但记录未保存 platform=%s candidate=%s err=%v", plat, cid, swErr)
			}
			return
		}
		if swErr != nil {
			c.guard.MarkFailQuarantine(plat, cid, nowMs, quarantineMs)
			c.recordAutoSwitchEvent(plat, spi.AutoSwitchEventSummary{
				Kind: "blocked", Reason: "切号执行失败，已隔离候选", Detail: swErr.Error(), TargetTitle: candTitle, AtMs: nowMs,
			})
			c.emitAutoSwitchDebug(ctx, plat, safety.AutoSwitchDebugRecord{
				Event: "switch_fail", ActiveID: activeID, TargetID: cid, TargetLabel: candTitle, Error: swErr.Error(),
			})
			if c.env != nil && c.env.Log != nil {
				c.env.Log.Warn("ai.autoguard", "自动切号候选失败，尝试下一候选 platform=%s candidate=%s attempt=%d err=%v", plat, cid, attempted, swErr)
			}
			continue
		}
		c.finalizeAutoSwitchSuccess(ctx, plat, activeID, cid, attempted, cooldownMs, dec, autoReason, swRes, taskResumer, capturedTask, nowMs)
		return
	}
	if attempted > 0 {
		c.host.NotifyPlatformChanged(plat)
		if c.env != nil && c.env.Log != nil {
			c.env.Log.Warn("ai.autoguard", "自动切号候选池全部验活/切换失败 platform=%s attempts=%d reason=%s", plat, attempted, dec.Reason)
		}
	}
}

// verifyCandidateBeforeSwitch 在真正停启客户端前对目标候选号执行实时远端核验（避免切到陈旧缓存或重置后假 100% 账号）。
func (c *Coordinator) verifyCandidateBeforeSwitch(
	ctx context.Context,
	plug spi.PlatformPlugin,
	plat, activeID, cid string,
	nowMs int64,
) (metric, title string, ok bool, failReason string) {
	acc, found, err := c.repo.GetAccount(ctx, plat, cid)
	if err != nil || !found {
		return "", cid, false, "候选账号不存在"
	}
	proj := plug.ProjectAccount(acc, nowMs)
	title = spi.NonEmptyOr(proj.Title, acc.Identity)
	needsRefresh := proj.CanRefresh && (acc.LastRefreshedAt <= 0 ||
		nowMs-acc.LastRefreshedAt > candidateFreshVerifyTTLMs ||
		(proj.ResetAtMs > 0 && nowMs >= proj.ResetAtMs && acc.LastRefreshedAt < proj.ResetAtMs))
	if needsRefresh {
		vCtx, cancel := context.WithTimeout(ctx, candidateVerifyTimeout)
		refErr := c.host.RefreshAccount(spi.WithAutoVerifyRefresh(vCtx), plat, cid, false)
		cancel()
		if refErr != nil {
			return "", title, false, "远端配额核验失败: " + refErr.Error()
		}
	}
	accs, lErr := c.repo.ListAccounts(ctx, plat)
	if lErr != nil {
		return "", title, false, "重新读取账号列表失败"
	}
	insp := c.inspectPlatformAutoGuard(ctx, plug, accs, activeID, nowMs)
	for _, cand := range insp.RankedCandidates {
		if cand.ID == cid {
			c.emitAutoSwitchDebug(ctx, plat, safety.AutoSwitchDebugRecord{
				Event: "candidate_verify_ok", ActiveID: activeID, TargetID: cid, TargetLabel: cand.Title,
				Detail: "实测可用指标: " + cand.PrimaryMetric,
			})
			return cand.PrimaryMetric, cand.Title, true, ""
		}
	}
	for _, sk := range insp.Skipped {
		if sk.ID == cid {
			return "", title, false, spi.NonEmptyOr(sk.Detail, sk.Reason)
		}
	}
	return "", title, false, "核验后实测余量不再满足切入条件"
}

func (c *Coordinator) finalizeAutoSwitchSuccess(
	ctx context.Context,
	plat, activeID, cid string,
	attempted int,
	cooldownMs int64,
	dec spi.AutoSwitchDecision,
	autoReason string,
	swRes spi.SwitchResult,
	taskResumer spi.TaskResumeCapable,
	capturedTask *spi.TaskResumeContext,
	nowMs int64,
) {
	c.guard.ClearFailQuarantine(plat, cid)
	c.guard.ClearDeparted(plat, cid)
	if activeID != "" && activeID != cid {
		c.guard.MarkDeparted(plat, activeID, nowMs, max(cooldownMs, safety.AutoDepartedDefaultCooldownMs))
	}
	c.guard.MarkAutoSwitch(plat, nowMs)
	if swRes.Restarted {
		c.guard.RecordAutoRestart(plat, nowMs)
	}
	restarted := swRes.Restarted
	c.recordAutoSwitchEvent(plat, spi.AutoSwitchEventSummary{
		Kind: "switched", Reason: autoReason, TargetTitle: swRes.AccountLabel, AtMs: nowMs,
	})
	c.emitAutoSwitchDebug(ctx, plat, safety.AutoSwitchDebugRecord{
		Event: "switch_ok", ActiveID: activeID, TargetID: cid, TargetLabel: swRes.AccountLabel,
		ExecutionMode: dec.ExecutionMode, Restarted: &restarted, Reason: autoReason,
	})
	if c.env != nil && c.env.Log != nil {
		c.env.Log.Info("ai.autoguard", "触发自动切号成功 platform=%s candidate=%s attempt=%d restart=%v reason=%s", plat, cid, attempted, swRes.Restarted, autoReason)
	}
	c.host.NotifyPlatformChanged(plat)
	if swRes.Restarted && activeID != "" && activeID != cid {
		c.schedulePostSwitchBounceCheck(plat, activeID, cid, swRes.AccountLabel)
	}
	if dec.AutoResumeEnabled && taskResumer != nil {
		c.dispatchPostSwitchTaskResume(plat, taskResumer, capturedTask, dec, cid, swRes.AccountLabel, swRes.Restarted, nowMs)
	}
}

func (c *Coordinator) schedulePostSwitchBounceCheck(plat, oldActiveID, targetID, targetLabel string) {
	if c == nil || c.bgCtx == nil || c.bgCtx.Err() != nil {
		return
	}
	c.spawn(func() {
		c.waitClientReadyAfterRestart(c.bgCtx, plat)
		select {
		case <-c.bgCtx.Done():
			return
		case <-time.After(postSwitchReconcileSettleMs * time.Millisecond):
		}
		vCtx, cancel := context.WithTimeout(c.bgCtx, 8*time.Second)
		defer cancel()
		c.host.ReconcilePlatform(vCtx, plat)
		curActive := c.repo.GetActiveAccountID(vCtx, plat)
		if curActive == oldActiveID {
			nowMs := time.Now().UnixMilli()
			reason := "切号重启后客户端凭据被回写为旧账号，已触发指数退避熔断防止循环重启"
			remSec, lvl := c.guard.TripStorm(plat, reason, nowMs)
			c.recordAutoSwitchEvent(plat, spi.AutoSwitchEventSummary{
				Kind: "storm_tripped", Reason: reason, Detail: fmt.Sprintf("退避冷却 %ds（第 %d 档）", remSec, lvl), TargetTitle: targetLabel, AtMs: nowMs,
			})
			c.emitAutoSwitchDebug(vCtx, plat, safety.AutoSwitchDebugRecord{
				Event: "post_reconcile_bounce", ActiveID: curActive, TargetID: targetID, TargetLabel: targetLabel,
				StormLevel: lvl, CooldownSec: remSec, Reason: reason,
			})
			if c.env != nil && c.env.Log != nil {
				c.env.Log.Warn("ai.autoguard", "检测到切后凭据回弹至旧账号 platform=%s old=%s target=%s stormLevel=%d cooldown=%ds", plat, oldActiveID, targetID, lvl, remSec)
			}
			c.host.NotifyPlatformChanged(plat)
			return
		}
		c.emitAutoSwitchDebug(vCtx, plat, safety.AutoSwitchDebugRecord{
			Event: "post_reconcile_ok", ActiveID: curActive, TargetID: targetID, TargetLabel: targetLabel,
		})
	})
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

// OnManualSwitch 在用户手动切号后清理目标账号的防乒乓/失败隔离，并重置该平台的重启风暴熔断器与挂起回合。
func (c *Coordinator) OnManualSwitch(platformID, accountID string) {
	if c == nil || c.guard == nil {
		return
	}
	plat := strings.ToLower(strings.TrimSpace(platformID))
	c.clearPendingTurnSwitch(plat)
	c.guard.ResetPlatform(plat, accountID)
}

// ResetAutoSwitchGuard 手动解除指定平台的熔断退避、候选隔离与挂起回合状态。
func (c *Coordinator) ResetAutoSwitchGuard(ctx context.Context, platformID string) {
	if c == nil || c.guard == nil {
		return
	}
	plat := strings.ToLower(strings.TrimSpace(platformID))
	c.clearPendingTurnSwitch(plat)
	c.guard.ResetPlatform(plat, "")
	nowMs := time.Now().UnixMilli()
	c.recordAutoSwitchEvent(plat, spi.AutoSwitchEventSummary{
		Kind: "switched", Reason: "已手动解除熔断并重置候选隔离", AtMs: nowMs,
	})
	c.emitAutoSwitchDebug(ctx, plat, safety.AutoSwitchDebugRecord{
		Event: "guard_reset", Reason: "用户手动解除熔断与候选隔离",
	})
	if c.host != nil {
		c.host.NotifyPlatformChanged(plat)
	}
}
