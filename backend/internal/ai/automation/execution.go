package automation

import (
	"context"
	"slices"
	"time"

	"motehalo/backend/internal/ai/automation/safety"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/logging"
)

type guardEpochKey struct{}
type guardOperationKey struct{}

func (c *Coordinator) withGuardEpoch(ctx context.Context, p string) context.Context {
	_, _, epoch := c.guard.Status(p)
	return context.WithValue(context.WithValue(ctx, guardOperationKey{}, "sw_"+spi.RandomHex(8)), guardEpochKey{}, epoch)
}
func (c *Coordinator) blocked(p, reason string) {
	c.recordAutoSwitchEvent(p, spi.AutoSwitchEventSummary{Kind: "blocked", Reason: reason, AtMs: time.Now().UnixMilli()})
}
func (c *Coordinator) guardReady(ctx context.Context, plug spi.PlatformPlugin, p string) bool {
	x, _, _ := c.guard.Status(p)
	now := time.Now().UnixMilli()
	if ctx.Err() != nil || x.Paused || x.Pending || x.RetryAt > now {
		return false
	}
	if on, _ := extractAutoSwitchGuardSpec(c.repo.GetPlatformSettings(ctx, p)); !on {
		c.clearPendingTurnSwitch(p)
		return false
	}
	if x.Attempt == 0 {
		return true
	}
	// An interrupted operation may already have changed the client. Never replay it blindly.
	c.guard.Schedule(p, now+60_000)
	mu := c.env.LockForPlatformSwitch(p)
	mu.Lock()
	defer mu.Unlock()
	epoch, _ := ctx.Value(guardEpochKey{}).(uint64)
	if !c.guard.Current(p, epoch) {
		return false
	}
	accs, err := c.repo.ListAccounts(ctx, p)
	if err != nil {
		return false
	}
	active := c.repo.GetActiveAccountID(ctx, p)
	st, id := plug.ReconcileClient(ctx, accs, active)
	if st.ProbeError != nil {
		c.blocked(p, i18n.T("ai.automation.execClientUnknown"))
		return false
	}
	if st.DiskMatched && id == x.Target {
		if x.Restart && !safety.ClientRunning(st, id) {
			c.blocked(p, i18n.T("ai.automation.execWaitClientStart"))
			return false
		}
		if err := c.Safety.Recheck(ctx, plug, id, x.Restart); err != nil {
			c.blocked(p, i18n.T("ai.automation.execTargetUnstable"))
			return false
		}
		if c.repo.RecordAccountSwitch(ctx, p, id) == nil {
			c.guard.MarkAutoSwitch(p, now)
			c.guard.MarkDeparted(p, x.Source, now, safety.AutoDepartedDefaultCooldownMs)
			c.guard.Finish(p, "", now)
			c.recordAutoSwitchEvent(p, spi.AutoSwitchEventSummary{Kind: "switched", Reason: i18n.T("ai.automation.execRecheckConfirmed"), AtMs: now})
		}
		return false
	}
	if active != x.Source || (st.DiskMatched && id != x.Source) {
		c.guard.Finish(p, "", now)
		return false
	}
	if !st.DiskMatched && st.Running {
		c.blocked(p, i18n.T("ai.automation.execRunningUnknown"))
		return false
	}
	return true
}

func (c *Coordinator) guardRefreshAllowed(ctx context.Context, p, id string) bool {
	plug, ok := c.host.Plugin(p)
	if !ok || plug.Descriptor().AutoSwitchUnsupported || ctx.Err() != nil {
		return false
	}
	now := time.Now()
	s, _ := spi.ResolvePlatformQuotaStrategy(c.repo.GetGlobalSettings(ctx), plug.Descriptor())
	if !allowsAutomaticRefresh(s, plug.Descriptor(), now) {
		c.blocked(p, i18n.T("ai.automation.execRefreshBlocked"))
		c.guard.Schedule(p, now.UnixMilli()+60_000)
		return false
	}
	if c.env != nil && c.env.RiskGuard != nil {
		if ok, reason := c.env.RiskGuard.CanForegroundRefreshAccount(p, id, now); !ok && reason != "foreground_cooldown" {
			c.blocked(p, i18n.T("ai.automation.execRateLimitBackoff"))
			c.guard.Schedule(p, now.UnixMilli()+60_000)
			return false
		}
	}
	return true
}
func (c *Coordinator) afterGuardRefresh(ctx context.Context, p, id string, err error) {
	if ctx.Err() != nil || id != c.repo.GetActiveAccountID(ctx, p) {
		return
	}
	if err != nil {
		a, found, _ := c.repo.GetAccount(ctx, p, id)
		if !found || (!a.RequiresReauth && a.Status != "disabled" && a.Status != "banned") {
			c.blocked(p, i18n.T("ai.automation.execVerifyFailedKeep"))
			c.host.NotifyPlatformChanged(p)
			return
		}
	}
	c.EvaluateAutoGuard(ctx, p)
}

func quotaFresh(a spi.StoredAccount, proj spi.AccountProjection, now int64) bool {
	if a.QuotaError != "" || a.LastRefreshedAt <= 0 || a.LastRefreshedAt > now || now-a.LastRefreshedAt > candidateFreshVerifyTTLMs {
		return false
	}
	expired := func(reset int64) bool { return reset > 0 && reset <= now }
	if expired(proj.ResetAtMs) {
		return false
	}
	for _, chip := range proj.QuotaChips {
		if expired(chip.ResetAtMs) || chip.Live != nil && chip.Live.AnchorFromReset {
			return false
		}
	}
	return true
}
func (c *Coordinator) verifyGuardQuota(ctx context.Context, plug spi.PlatformPlugin, id string, now int64) bool {
	p := plug.Descriptor().ID
	a, found, err := c.repo.GetAccount(ctx, p, id)
	if err != nil || !found || !c.guardRefreshAllowed(ctx, p, id) {
		return false
	}
	proj := plug.ProjectAccount(a, now)
	if quotaFresh(a, proj, now) {
		return true
	}
	if !proj.CanRefresh {
		return false
	}
	vctx, cancel := context.WithTimeout(ctx, candidateVerifyTimeout)
	defer cancel()
	if err := c.host.RefreshAccount(spi.WithAutoVerifyRefresh(spi.WithQuotaOnlyRefresh(vctx)), p, id, false); err != nil {
		c.blocked(p, i18n.T("ai.automation.execVerifyFailedAbort"))
		return false
	}
	a, found, err = c.repo.GetAccount(ctx, p, id)
	ts := time.Now().UnixMilli()
	return err == nil && found && quotaFresh(a, plug.ProjectAccount(a, ts), ts)
}

func (c *Coordinator) decisionStillValid(ctx context.Context, plug spi.PlatformPlugin, source, target string, dec spi.AutoSwitchDecision, now int64) bool {
	p := plug.Descriptor().ID
	if ctx.Err() != nil || source != c.repo.GetActiveAccountID(ctx, p) {
		return false
	}
	accounts, err := c.repo.ListAccounts(ctx, p)
	if err != nil {
		return false
	}
	fresh := c.inspectPlatformAutoGuard(ctx, plug, accounts, source, now)
	d := fresh.Decision
	if !fresh.Enabled || !d.ShouldSwitch || d.ExecutionMode != dec.ExecutionMode || d.ActiveAbnormal != dec.ActiveAbnormal ||
		!slices.Contains(collectDecisionCandidates(d, source), target) {
		return false
	}
	for _, a := range accounts {
		if a.ID != target && (a.ID != source || d.ActiveAbnormal) {
			continue
		}
		if !quotaFresh(a, plug.ProjectAccount(a, now), now) || !c.guardRefreshAllowed(ctx, p, a.ID) {
			return false
		}
	}
	return !c.guard.IsFailQuarantined(p, target, now) && !c.guard.IsDeparted(p, target, now)
}

// commitAutoSwitch serializes the final decision, durable reservation and the complete client operation.
func (c *Coordinator) commitAutoSwitch(ctx context.Context, plug spi.PlatformPlugin, p, source, target string, dec spi.AutoSwitchDecision, reason string, idle bool, now int64) (spi.SwitchResult, func(), bool) {
	mu := c.env.LockForPlatformSwitch(p)
	mu.Lock()
	ok := false
	defer func() {
		if !ok {
			mu.Unlock()
		}
	}()
	epoch, hasEpoch := ctx.Value(guardEpochKey{}).(uint64)
	if !hasEpoch {
		_, _, epoch = c.guard.Status(p)
	}
	running, known := c.isPlatformGUIRunningFresh(ctx, p)
	ts := time.Now().UnixMilli()
	if !known || running == idle || !c.guard.Current(p, epoch) || !c.decisionStillValid(ctx, plug, source, target, dec, ts) {
		c.blocked(p, i18n.T("ai.automation.execStaleDecision"))
		return spi.SwitchResult{}, nil, false
	}
	if c.deferToTurnBoundary(ctx, plug, p, dec.ExecutionMode, idle, dec, target, ts) {
		return spi.SwitchResult{}, nil, false
	}
	n, reserved := c.guard.Reserve(p, source, target, epoch, !idle, max(now, ts))
	if !reserved {
		return spi.SwitchResult{}, nil, false
	}
	c.guard.Phase(p, "switching")
	c.host.NotifyPlatformChanged(p)
	op, _ := ctx.Value(guardOperationKey{}).(string)
	if op == "" {
		op = "sw_" + spi.RandomHex(8)
	}
	opts := spi.SwitchOptions{Platform: p, AccountID: target, Trigger: "auto", AutoReason: reason, AutoIdleWriteOnly: idle, Attempt: n, OperationID: op}
	c.emitAutoSwitchDebug(ctx, p, safety.AutoSwitchDebugRecord{Event: "switch_start", OperationID: op, ActiveID: source, TargetID: target, Reason: reason})
	res, err := c.host.SwitchAccountLocked(ctx, p, target, opts)
	if err != nil {
		detail := logging.RedactSecrets(err.Error())
		c.guard.Finish(p, detail, time.Now().UnixMilli())
		c.blocked(p, i18n.T("ai.automation.execAttemptUnconfirmed", i18n.Vars{"attempt": n, "detail": detail}))
		c.emitAutoSwitchDebug(ctx, p, safety.AutoSwitchDebugRecord{Event: "switch_fail", OperationID: op, Error: detail, DurationMs: time.Now().UnixMilli() - ts})
		return res, nil, false
	}
	ok = true
	return res, mu.Unlock, true
}

func (c *Coordinator) Confirming(p string) {
	c.guard.Phase(p, "confirming")
	c.host.NotifyPlatformChanged(p)
}

func (c *Coordinator) ManualFailed(plat, id string) { c.guard.ManualResult(plat, id, false) }

func (c *Coordinator) HoldReconcile(plat, id string, st spi.ClientStatus) bool {
	return c.guard.HoldReconcile(plat, id, safety.ClientRunning(st, id))
}
