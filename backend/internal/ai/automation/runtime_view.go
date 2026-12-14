package automation

import (
	"context"
	"fmt"
	"strings"
	"time"

	"mote/backend/internal/ai/spi"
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
		if remMin, quarantined := c.quarantineRemainingMinutes(plat, cand.ID, nowMs); quarantined {
			skipped = append(skipped, spi.AutoSwitchSkippedAccount{
				ID: cand.ID, Title: cand.Title, Reason: "quarantined",
				Detail: fmt.Sprintf("此前切换失败临时隔离中（剩约 %d 分钟）", remMin),
			})
			continue
		}
		if remMin, departed := c.departedRemainingMinutes(plat, cand.ID, nowMs); departed {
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
	cdMs := spi.EffectiveAutoSwitchCooldownMs(tunables.CooldownSeconds)
	view.CooldownRemainingSec = c.cooldownRemainingSeconds(plat, nowMs, cdMs)
	if guardRem, _ := c.restartGuardRemainingSeconds(plat, nowMs); guardRem > view.CooldownRemainingSec {
		view.CooldownRemainingSec = guardRem
	}
	if targetTitle, waitSec, waiting := c.getPendingTurnSwitch(plat); waiting {
		view.PendingTargetTitle = targetTitle
		view.PendingTurnWaitSec = waitSec
	}
}

func deriveAutoSwitchRuntimeState(view *spi.AutoSwitchRuntimeView) string {
	switch {
	case !view.Enabled:
		return "disabled"
	case view.PendingTurnWaitSec > 0:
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

	dec := resolveDryRunDecision(ctx, plug, accs, activeID, insp, nowMs)
	if dec.ShouldSwitch {
		res.WouldTriggerNow = true
		res.TriggerReason = dec.Reason
		res.Urgent = dec.Urgent
		res.BlockedReason = c.resolveDryRunBlockedReason(plat, dec, view.CooldownRemainingSec, guiKnown, guiRunning, nowMs)
	}
	res.PlannedAction = resolveDryRunPlannedAction(insp.ExecutionMode, dec, guiKnown, guiRunning)
	return res, nil
}

func resolveDryRunDecision(
	ctx context.Context,
	plug spi.PlatformPlugin,
	accs []spi.StoredAccount,
	activeID string,
	insp spi.AutoGuardInspection,
	nowMs int64,
) spi.AutoSwitchDecision {
	dec := insp.Decision
	if dec.ShouldSwitch {
		return dec
	}
	sigCap := spi.ResolveCapabilities(plug).LiveQuota.PreGuard
	if sigCap == nil {
		return dec
	}
	for i := range accs {
		if accs[i].ID != activeID {
			continue
		}
		pre := sigCap.InspectPreGuardState(ctx, accs[i], nowMs)
		if pre.HighConfidenceDirect || pre.Needed {
			dec.ShouldSwitch = true
			dec.Reason = pre.Reason
			dec.Urgent = pre.Urgent
			dec.ExecutionMode = insp.ExecutionMode
		}
		break
	}
	return dec
}

func (c *Coordinator) resolveDryRunBlockedReason(
	plat string,
	dec spi.AutoSwitchDecision,
	cooldownRemainingSec int,
	guiKnown, guiRunning bool,
	nowMs int64,
) string {
	if !(guiKnown && !guiRunning) {
		if guardRem, stormActive := c.restartGuardRemainingSeconds(plat, nowMs); guardRem > 0 {
			if stormActive {
				return fmt.Sprintf("短时高频重启熔断保护中（还剩 %ds，防止频繁强杀客户端）", guardRem)
			}
			return fmt.Sprintf("客户端刚重启过，防连切保护中（还剩 %ds）", guardRem)
		}
	}
	if !dec.Urgent && cooldownRemainingSec > 0 {
		return fmt.Sprintf("冷却中（还剩 %ds，归零时将自动旁路）", cooldownRemainingSec)
	}
	return ""
}

func resolveDryRunPlannedAction(executionMode string, dec spi.AutoSwitchDecision, guiKnown, guiRunning bool) string {
	execMode := spi.NormalizeAutoSwitchExecutionMode(executionMode)
	switch {
	case guiKnown && !guiRunning:
		return "sync_idle_credentials"
	case execMode == spi.AutoSwitchExecTurnBoundary && !dec.Urgent && !dec.ActiveAbnormal:
		return "turn_boundary_wait"
	default:
		return "immediate_restart"
	}
}

func (c *Coordinator) quarantineRemainingMinutes(plat, accountID string, nowMs int64) (int, bool) {
	key := plat + ":" + accountID
	c.autoGuardMu.Lock()
	until, ok := c.autoFailUntil[key]
	if ok && nowMs >= until {
		delete(c.autoFailUntil, key)
		ok = false
	}
	c.autoGuardMu.Unlock()
	if !ok {
		return 0, false
	}
	mins := int((until - nowMs + 59_999) / 60_000)
	if mins < 1 {
		mins = 1
	}
	return mins, true
}

func (c *Coordinator) departedRemainingMinutes(plat, accountID string, nowMs int64) (int, bool) {
	key := plat + ":" + accountID
	c.autoGuardMu.Lock()
	until, ok := c.autoDepartUntil[key]
	if ok && nowMs >= until {
		delete(c.autoDepartUntil, key)
		ok = false
	}
	c.autoGuardMu.Unlock()
	if !ok {
		return 0, false
	}
	mins := int((until - nowMs + 59_999) / 60_000)
	if mins < 1 {
		mins = 1
	}
	return mins, true
}

func (c *Coordinator) cooldownRemainingSeconds(plat string, nowMs, cooldownMs int64) int {
	if cooldownMs <= 0 {
		cooldownMs = autoSwitchCooldownMs
	}
	c.autoGuardMu.Lock()
	last := c.autoSwitchLast[plat]
	c.autoGuardMu.Unlock()
	if last <= 0 {
		return 0
	}
	remMs := cooldownMs - (nowMs - last)
	if remMs <= 0 {
		return 0
	}
	return int((remMs + 999) / 1000)
}
