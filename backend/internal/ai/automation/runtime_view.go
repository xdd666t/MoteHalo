package automation

import (
	"context"
	"fmt"
	"strings"
	"time"

	"motehalo/backend/internal/ai/spi"
)

// BuildAutoSwitchRuntimeView 输出后端单一真相源的自动切号运行态视图（含真实排位、预热状态、隔离/冷却倒计时、监测模式与 ETA），
// 彻底取代前端 230 行易失真的模拟排位逻辑。
func (c *Coordinator) BuildAutoSwitchRuntimeView(
	ctx context.Context,
	platformID string,
	accs []spi.StoredAccount,
	activeID string,
	nowMs int64,
) *spi.AutoSwitchRuntimeView {
	if c == nil || c.host == nil {
		return nil
	}
	plat := strings.ToLower(strings.TrimSpace(platformID))
	plug, ok := c.host.Plugin(plat)
	if !ok {
		return nil
	}
	if plug.Descriptor().AutoSwitchUnsupported {
		return &spi.AutoSwitchRuntimeView{Enabled: false, State: "unsupported"}
	}
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}

	insp := c.inspectPlatformAutoGuard(ctx, plug, accs, activeID, nowMs)
	detectionMode := "adaptive_poll"
	if c.isRealtimeWatcherActive(plat) {
		detectionMode = "realtime_watcher"
	}
	view := &spi.AutoSwitchRuntimeView{
		Enabled:           insp.Enabled,
		DetectionMode:     detectionMode,
		ExecutionMode:     insp.ExecutionMode,
		SelectionStrategy: insp.SelectionStrategy,
		ActiveAccountID:   activeID,
		TriggerHint:       insp.TriggerHint,
		LastSignalAgeMs:   c.lastLocalSignalAgeMs(plat, nowMs),
	}

	c.populateRuntimeViewActive(ctx, plug, accs, activeID, nowMs, view)
	c.populateRuntimeViewCandidates(plat, insp, nowMs, view)
	c.populateRuntimeViewTimers(ctx, plat, nowMs, view)
	view.State = deriveAutoSwitchRuntimeState(view)
	view.TurnAware = spi.ResolveCapabilities(plug).LiveQuota.ActivityWatch != nil
	view.CredentialsOnly = plug.Descriptor().CredentialsOnly
	x, phase, _ := c.guard.Status(plat)
	view.Attempt = x.Attempt
	view.GuardDetail = x.Detail
	if view.Enabled {
		strat, _ := spi.ResolvePlatformQuotaStrategy(c.repo.GetGlobalSettings(ctx), plug.Descriptor())
		switch {
		case x.Paused:
			view.State = "paused"
		case phase != "":
			view.State = phase
		case x.Attempt > 0:
			view.State = "retry_wait"
			view.CooldownRemainingSec = max(view.CooldownRemainingSec, int((x.RetryAt-nowMs+999)/1000))
		case !allowsAutomaticRefresh(strat, plug.Descriptor(), time.UnixMilli(nowMs)):
			view.State = "refresh_blocked"
			view.GuardDetail = "自动刷新已关闭或处于静默时段，暂时无法远端核验"
		}
	}
	return view
}

func (c *Coordinator) populateRuntimeViewActive(
	ctx context.Context,
	plug spi.PlatformPlugin,
	accs []spi.StoredAccount,
	activeID string,
	nowMs int64,
	view *spi.AutoSwitchRuntimeView,
) {
	var activeAcc *spi.StoredAccount
	for i := range accs {
		if accs[i].ID == activeID {
			activeAcc = &accs[i]
			p := plug.ProjectAccount(accs[i], nowMs)
			view.ActiveTitle = spi.NonEmptyOr(p.Title, accs[i].Identity)
			view.ActiveMetric = p.PrimaryMetric
			view.ActiveHealth = p.Health
			break
		}
	}
	if activeAcc == nil {
		return
	}
	if sigCap := spi.ResolveCapabilities(plug).LiveQuota.PreGuard; sigCap != nil {
		pre := sigCap.InspectPreGuardState(ctx, *activeAcc, nowMs)
		view.BurnRatePctPerMin = pre.BurnRatePctPerMin
		view.EtaSeconds = pre.EtaSeconds
	}
}

func (c *Coordinator) populateRuntimeViewCandidates(
	plat string,
	insp spi.AutoGuardInspection,
	nowMs int64,
	view *spi.AutoSwitchRuntimeView,
) {
	skipped := make([]spi.AutoSwitchSkippedAccount, 0, len(insp.Skipped)+2)
	skipped = append(skipped, insp.Skipped...)

	readyCands := make([]spi.AutoSwitchCandidateView, 0, len(insp.RankedCandidates))
	for _, cand := range insp.RankedCandidates {
		if remMin, quarantined := c.guard.QuarantineRemainingMinutes(plat, cand.ID, nowMs); quarantined {
			skipped = append(skipped, spi.AutoSwitchSkippedAccount{
				ID: cand.ID, Title: cand.Title, Reason: "quarantined",
				Detail: fmt.Sprintf("此前切换或验活失败临时隔离中（剩约 %d 分钟）", remMin),
			})
			continue
		}
		if remMin, departed := c.guard.DepartedRemainingMinutes(plat, cand.ID, nowMs); departed {
			skipped = append(skipped, spi.AutoSwitchSkippedAccount{
				ID: cand.ID, Title: cand.Title, Reason: "quarantined",
				Detail: fmt.Sprintf("刚从此账号切出，防乒乓冷却中（剩约 %d 分钟）", remMin),
			})
			continue
		}
		if warmed, atMs := c.getPrewarmInfo(plat, cand.ID, nowMs); warmed {
			cand.Prewarmed = true
			cand.WarmedAtMs = atMs
		}
		readyCands = append(readyCands, cand)
	}
	view.Candidates = readyCands
	view.Skipped = skipped

	for _, sk := range skipped {
		switch sk.Reason {
		case "quarantined":
			view.QuarantinedCount++
		case "abnormal":
			view.AbnormalCount++
		case "low_quota":
			view.LowQuotaCount++
		default:
			view.OutOfScopeCount++
		}
	}
}

func (c *Coordinator) populateRuntimeViewTimers(ctx context.Context, plat string, nowMs int64, view *spi.AutoSwitchRuntimeView) {
	tunables := c.loadGuardTunables(ctx, plat)
	view.DebugLogEnabled = tunables.DebugLogEnabled
	view.DebugLogPath = c.AutoSwitchDebugLogPath()
	cdMs := spi.EffectiveAutoSwitchCooldownMs(tunables.CooldownSeconds)
	view.CooldownRemainingSec = c.guard.CooldownRemainingSeconds(plat, nowMs, cdMs)
	if guardRem, stormActive, stormLevel, stormReason := c.guard.RestartGuardStatus(plat, nowMs); guardRem > 0 {
		if guardRem > view.CooldownRemainingSec {
			view.CooldownRemainingSec = guardRem
		}
		view.StormActive = stormActive
		view.StormLevel = stormLevel
		view.StormReason = stormReason
	}
	view.LastEvent = c.guard.LastEvent(plat)
	if targetTitle, waitSec, waiting := c.getPendingTurnSwitch(plat); waiting {
		view.PendingTargetTitle = targetTitle
		view.PendingTurnWaitSec = waitSec
	}
}

func deriveAutoSwitchRuntimeState(view *spi.AutoSwitchRuntimeView) string {
	switch {
	case !view.Enabled:
		return "disabled"
	case view.StormActive:
		return "storm_cooldown"
	case view.PendingTargetTitle != "":
		return "waiting_turn_end"
	case len(view.Candidates) == 0:
		return "no_candidate"
	case view.CooldownRemainingSec > 0:
		return "cooldown"
	case len(view.Candidates) > 0 && view.Candidates[0].Prewarmed:
		return "prewarming"
	default:
		return "monitoring"
	}
}

// DryRunAutoSwitch 只读演练当前平台的自动切号判定，不写盘、不切号、不改变冷却与隔离状态。
func (c *Coordinator) DryRunAutoSwitch(ctx context.Context, platformID string) (spi.AutoSwitchDryRunResult, error) {
	nowMs := time.Now().UnixMilli()
	plat := strings.ToLower(strings.TrimSpace(platformID))
	res := spi.AutoSwitchDryRunResult{
		Platform:      plat,
		PlannedAction: "none",
		EvaluatedAtMs: nowMs,
	}
	if c == nil || c.host == nil || c.repo == nil {
		return res, fmt.Errorf("自动切号调度器未就绪")
	}
	plug, ok := c.host.Plugin(plat)
	if !ok {
		return res, fmt.Errorf("未注册的 AI 平台: %s", plat)
	}
	if plug.Descriptor().AutoSwitchUnsupported {
		res.BlockedReason = "该平台不支持按配额自动切号"
		return res, nil
	}

	accs, err := c.repo.ListAccounts(ctx, plat)
	if err != nil {
		return res, err
	}
	activeID := c.repo.GetActiveAccountID(ctx, plat)
	view := c.BuildAutoSwitchRuntimeView(ctx, plat, accs, activeID, nowMs)
	insp := c.inspectPlatformAutoGuard(ctx, plug, accs, activeID, nowMs)

	guiRunning, guiKnown := c.isPlatformGUIRunningFresh(ctx, plat)
	res.Enabled = view.Enabled
	res.ClientRunning = guiRunning && guiKnown
	res.DetectionMode = view.DetectionMode
	res.CandidateCount = len(view.Candidates)
	if len(view.Candidates) > 0 {
		first := view.Candidates[0]
		res.NextCandidate = &first
	}
	if !view.Enabled {
		res.BlockedReason = "自动切号总开关尚未开启"
		return res, nil
	}
	if len(view.Candidates) == 0 {
		res.BlockedReason = "当前没有符合条件的健康候补账号"
		return res, nil
	}

	switch view.State {
	case "paused", "retry_wait", "refresh_blocked", "verifying", "switching", "confirming":
		res.BlockedReason = spi.NonEmptyOr(view.GuardDetail, "当前已有切号任务")
		return res, nil
	}
	dec := insp.Decision
	if dec.ShouldSwitch {
		res.WouldTriggerNow = true
		res.TriggerReason = dec.Reason
		res.Urgent = dec.Urgent
		res.BlockedReason = c.resolveDryRunBlockedReason(plat, dec, view.CooldownRemainingSec, nowMs)
	}
	if res.WouldTriggerNow && res.BlockedReason == "" {
		res.PlannedAction = resolveDryRunPlannedAction(insp.ExecutionMode, view.TurnAware && c.isTurnInProgress(plat, nowMs), guiKnown, guiRunning)
		res.TriggerReason += "（执行前将重新核验当前账号和候选）"
	} else {
		res.WouldTriggerNow = false
	}
	return res, nil
}

func (c *Coordinator) resolveDryRunBlockedReason(
	plat string,
	dec spi.AutoSwitchDecision,
	cooldownRemainingSec int,
	nowMs int64,
) string {
	if guardRem, stormActive, stormLevel, stormReason := c.guard.RestartGuardStatus(plat, nowMs); guardRem > 0 {
		if stormActive {
			return fmt.Sprintf("指数退避熔断中（第 %d 档，还剩 %ds · %s）", stormLevel, guardRem, stormReason)
		}
		return fmt.Sprintf("客户端刚重启过，防连切保护中（还剩 %ds）", guardRem)
	}
	if !dec.Urgent && cooldownRemainingSec > 0 {
		return fmt.Sprintf("冷却中（还剩 %ds，归零时将自动旁路）", cooldownRemainingSec)
	}
	return ""
}

func resolveDryRunPlannedAction(executionMode string, waiting, guiKnown, guiRunning bool) string {
	execMode := spi.NormalizeAutoSwitchExecutionMode(executionMode)
	switch {
	case guiKnown && !guiRunning:
		return "sync_idle_credentials"
	case execMode == spi.AutoSwitchExecTurnBoundary && waiting:
		return "turn_boundary_wait"
	default:
		return "immediate_restart"
	}
}
