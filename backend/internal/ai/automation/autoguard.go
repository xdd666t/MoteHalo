package automation

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"motehalo/backend/internal/ai/automation/safety"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

const (
	autoSwitchMaxAttempts     = 5
	candidateFreshVerifyTTLMs = 60 * 1000
	candidateVerifyTimeout    = 12 * time.Second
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
	if rec.OperationID == "" {
		rec.OperationID, _ = ctx.Value(guardOperationKey{}).(string)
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
			Detail: i18n.T("ai.automation.guardInFlightSkip"),
		})
		return
	}
	defer func() { c.guard.EndSwitch(plat); c.host.NotifyPlatformChanged(plat) }()
	ctx = c.withGuardEpoch(ctx, plat)
	if !c.guardReady(ctx, plug, plat) {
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
	x, _, epoch := c.guard.Status(plat)
	if x.Attempt > 0 {
		current, found, e := c.repo.GetAccount(ctx, plat, activeID)
		if !found || e != nil {
			return
		}
		if broken, _ := spi.IsActiveAccountBroken(current); !broken && !c.verifyGuardQuota(ctx, plug, activeID, time.Now().UnixMilli()) {
			return
		}
		accs, err = c.repo.ListAccounts(ctx, plat)
		if err != nil || !c.guard.Current(plat, epoch) {
			return
		}
	}
	nowMs := time.Now().UnixMilli()
	insp := c.inspectPlatformAutoGuard(ctx, plug, accs, activeID, nowMs)
	if !insp.Enabled || !insp.Decision.ShouldSwitch {
		if x.Attempt > 0 && insp.ActiveHealthy && c.guard.Current(plat, epoch) {
			c.guard.Finish(plat, "", nowMs)
		}
		c.clearPendingTurnSwitch(plat)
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
	if dec.Urgent {
		cooldownMs = safety.AutoRestartUrgentFloorMs
	}
	if !c.guard.CanTriggerCooldown(plat, nowMs, cooldownMs) {
		remSec := c.guard.CooldownRemainingSeconds(plat, nowMs, cooldownMs)
		c.guard.Schedule(plat, nowMs+int64(remSec)*1000)
		c.emitAutoSwitchDebug(ctx, plat, safety.AutoSwitchDebugRecord{
			Event: "blocked_cooldown", ActiveID: activeID, CooldownSec: remSec, Reason: dec.Reason,
		})
		return
	}
	candidates := collectDecisionCandidates(dec, activeID)
	if len(candidates) == 0 {
		return
	}
	guiRunning, guiKnown := c.isPlatformGUIRunningFresh(ctx, plat)
	autoIdleWriteOnly := guiKnown && !guiRunning
	if c.blockByRestartGuard(ctx, plat, activeID, dec, nowMs) {
		return
	}
	c.guard.Phase(plat, "verifying")
	c.host.NotifyPlatformChanged(plat)
	if !dec.ActiveAbnormal && !c.verifyGuardQuota(ctx, plug, activeID, nowMs) {
		return
	}
	taskResumer := spi.ResolveCapabilities(plug).AutoGuard.TaskResume
	capturedTask := capturePreSwitchTask(ctx, dec.AutoResumeEnabled, taskResumer, nowMs)
	c.tryAutoSwitchCandidates(ctx, plug, plat, activeID, candidates, dec, autoIdleWriteOnly, guiRunning, cooldownMs, taskResumer, capturedTask, nowMs)
}

func (c *Coordinator) blockByRestartGuard(ctx context.Context, plat, activeID string, dec spi.AutoSwitchDecision, nowMs int64) bool {
	remSec, level, stormReason, justTripped, blocked := c.guard.CheckAndTripRestartGuard(plat, nowMs)
	if !blocked {
		return false
	}
	c.guard.Schedule(plat, nowMs+int64(remSec)*1000)
	evKind := "blocked"
	logEvent := "blocked_storm"
	if justTripped {
		evKind = "storm_tripped"
		logEvent = "storm_tripped"
	}
	detail := i18n.T("ai.automation.guardStormDetail", i18n.Vars{"reason": stormReason, "sec": remSec})
	c.recordAutoSwitchEvent(plat, spi.AutoSwitchEventSummary{
		Kind: evKind, Reason: stormReason, Detail: detail, AtMs: nowMs,
	})
	c.emitAutoSwitchDebug(ctx, plat, safety.AutoSwitchDebugRecord{
		Event: logEvent, ActiveID: activeID, Urgent: dec.Urgent,
		StormLevel: level, CooldownSec: remSec, Reason: dec.Reason, Detail: detail,
	})
	if c.env != nil && c.env.Log != nil {
		if justTripped {
			c.env.Log.Warn("ai.autoguard", "%s", i18n.T("ai.automation.guardStormTrippedLog", i18n.Vars{"level": level, "sec": remSec, "plat": plat, "reason": stormReason}))
		} else {
			c.env.Log.Info("ai.autoguard", "%s", i18n.T("ai.automation.guardStormCooldownLog", i18n.Vars{"sec": remSec, "plat": plat, "urgent": dec.Urgent, "reason": dec.Reason}))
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
	if execMode != spi.AutoSwitchExecTurnBoundary || autoIdleWriteOnly || !c.isTurnInProgress(plat, nowMs) {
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
		epoch, hasEpoch := ctx.Value(guardEpochKey{}).(uint64)
		if hasEpoch && !c.guard.Current(plat, epoch) {
			return
		}
		if !c.guardRefreshAllowed(ctx, plat, cid) {
			continue
		}
		attempted++
		verifyStart := time.Now()
		verifiedMetric, candTitle, okVerify, verifyErr := c.verifyCandidateBeforeSwitch(ctx, plug, plat, activeID, cid, nowMs)
		if ctx.Err() != nil || hasEpoch && !c.guard.Current(plat, epoch) {
			return
		}
		if !okVerify {
			c.guard.MarkFailQuarantine(plat, cid, nowMs, quarantineMs)
			detail := i18n.T("ai.automation.guardCandVerifyFailDetail", i18n.Vars{"title": candTitle, "err": verifyErr})
			c.recordAutoSwitchEvent(plat, spi.AutoSwitchEventSummary{
				Kind: "verify_failed", Reason: i18n.T("ai.automation.guardCandVerifyFailReason"), Detail: detail, TargetTitle: candTitle, AtMs: nowMs,
			})
			c.emitAutoSwitchDebug(ctx, plat, safety.AutoSwitchDebugRecord{
				Event: "candidate_verify_fail", DurationMs: time.Since(verifyStart).Milliseconds(), ActiveID: activeID, TargetID: cid, TargetLabel: candTitle,
				ExecutionMode: dec.ExecutionMode, GUIRunning: &guiRunning, Reason: dec.Reason, Error: verifyErr,
			})
			continue
		}
		autoReason := dec.Reason
		if verifiedMetric != "" {
			autoReason = i18n.T("ai.automation.guardCandVerifiedReason", i18n.Vars{"reason": dec.Reason, "metric": verifiedMetric})
		}
		if c.deferToTurnBoundary(ctx, plug, plat, spi.NormalizeAutoSwitchExecutionMode(dec.ExecutionMode), autoIdleWriteOnly, dec, cid, nowMs) {
			return
		}
		c.clearPendingTurnSwitch(plat)
		started := time.Now()
		swRes, unlock, ok := c.commitAutoSwitch(ctx, plug, plat, activeID, cid, dec, autoReason, autoIdleWriteOnly, nowMs)
		if !ok {
			return
		}
		defer unlock()
		c.finalizeAutoSwitchSuccess(ctx, plat, activeID, cid, attempted, cooldownMs, dec, autoReason, swRes, taskResumer, capturedTask, time.Since(started).Milliseconds(), max(nowMs, time.Now().UnixMilli()))
		return
	}
	if attempted > 0 {
		c.host.NotifyPlatformChanged(plat)
		if c.env != nil && c.env.Log != nil {
			c.env.Log.Warn("ai.autoguard", "%s", i18n.T("ai.automation.guardAllCandidatesFailLog", i18n.Vars{"plat": plat, "attempts": attempted, "reason": dec.Reason}))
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
	start := time.Now()
	acc, found, err := c.repo.GetAccount(ctx, plat, cid)
	if err != nil || !found {
		return "", cid, false, i18n.T("ai.automation.guardCandNotFound")
	}
	proj := plug.ProjectAccount(acc, nowMs)
	title = spi.NonEmptyOr(proj.Title, acc.Identity)
	if !c.verifyGuardQuota(ctx, plug, cid, nowMs) {
		return "", title, false, i18n.T("ai.automation.guardCandQuotaFail")
	}
	accs, lErr := c.repo.ListAccounts(ctx, plat)
	if lErr != nil {
		return "", title, false, i18n.T("ai.automation.guardCandReloadFail")
	}
	insp := c.inspectPlatformAutoGuard(ctx, plug, accs, activeID, nowMs)
	for _, cand := range insp.RankedCandidates {
		if cand.ID == cid {
			c.emitAutoSwitchDebug(ctx, plat, safety.AutoSwitchDebugRecord{
				Event: "candidate_verify_ok", DurationMs: time.Since(start).Milliseconds(), ActiveID: activeID, TargetID: cid, TargetLabel: cand.Title,
				Detail: i18n.T("ai.automation.guardCandVerifyDetail", i18n.Vars{"metric": cand.PrimaryMetric}),
			})
			return cand.PrimaryMetric, cand.Title, true, ""
		}
	}
	for _, sk := range insp.Skipped {
		if sk.ID == cid {
			return "", title, false, spi.NonEmptyOr(sk.Detail, sk.Reason)
		}
	}
	return "", title, false, i18n.T("ai.automation.guardCandInsufficient")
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
	durationMs, nowMs int64,
) {
	c.guard.ClearFailQuarantine(plat, cid)
	c.guard.ClearDeparted(plat, cid)
	if activeID != "" && activeID != cid {
		c.guard.MarkDeparted(plat, activeID, nowMs, max(cooldownMs, safety.AutoDepartedDefaultCooldownMs))
	}
	c.guard.MarkAutoSwitch(plat, nowMs)
	if !c.guard.Finish(plat, "", nowMs) {
		return
	}
	restarted := swRes.Restarted
	c.recordAutoSwitchEvent(plat, spi.AutoSwitchEventSummary{
		Kind: "switched", Reason: autoReason, TargetTitle: swRes.AccountLabel, AtMs: nowMs,
	})
	c.emitAutoSwitchDebug(ctx, plat, safety.AutoSwitchDebugRecord{
		Event: "switch_ok", OperationID: swRes.OperationID, DurationMs: durationMs, ActiveID: activeID, TargetID: cid, TargetLabel: swRes.AccountLabel,
		ExecutionMode: dec.ExecutionMode, Restarted: &restarted, Reason: autoReason,
	})
	if c.env != nil && c.env.Log != nil {
		c.env.Log.Info("ai.autoguard", "%s", i18n.T("ai.automation.guardSwitchOKLog", i18n.Vars{"plat": plat, "cid": cid, "attempt": attempted, "restart": swRes.Restarted, "reason": autoReason}))
	}
	c.host.NotifyPlatformChanged(plat)
	if epoch, _ := ctx.Value(guardEpochKey{}).(uint64); dec.AutoResumeEnabled && taskResumer != nil && c.guard.Current(plat, epoch) {
		c.dispatchPostSwitchTaskResume(plat, taskResumer, capturedTask, dec, cid, swRes.AccountLabel, swRes.Restarted, epoch, nowMs)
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

// BeginManual invalidates older decisions before waiting for the shared platform lock.
func (c *Coordinator) BeginManual(plat string) func() {
	done := c.guard.BeginManual(plat)
	c.clearPendingTurnSwitch(plat)
	return done
}

func (c *Coordinator) OnManualSwitch(plat, id string) {
	c.clearPendingTurnSwitch(plat)
	c.guard.ClearDeparted(plat, id)
	c.guard.ClearFailQuarantine(plat, id)
	c.guard.ManualResult(plat, id, true)
}

// ResetAutoSwitchGuard 手动解除指定平台的熔断退避、候选隔离与挂起回合状态。
func (c *Coordinator) ResetAutoSwitchGuard(ctx context.Context, platformID string) error {
	if c == nil || c.guard == nil {
		return fmt.Errorf("%s", i18n.T("ai.automation.guardResetErr"))
	}
	plat := strings.ToLower(strings.TrimSpace(platformID))
	c.clearPendingTurnSwitch(plat)
	if !c.guard.ResetPlatform(plat) {
		return fmt.Errorf("%s", i18n.T("ai.automation.guardResetErr"))
	}
	nowMs := time.Now().UnixMilli()
	c.recordAutoSwitchEvent(plat, spi.AutoSwitchEventSummary{
		Kind: "reset", Reason: i18n.T("ai.automation.guardResetReason"), AtMs: nowMs,
	})
	c.emitAutoSwitchDebug(ctx, plat, safety.AutoSwitchDebugRecord{
		Event: "guard_reset", Reason: i18n.T("ai.automation.guardResetLog"),
	})
	if c.host != nil {
		c.host.NotifyPlatformChanged(plat)
	}
	return nil
}
