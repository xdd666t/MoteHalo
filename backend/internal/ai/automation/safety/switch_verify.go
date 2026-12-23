package safety

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/logging"
	"motehalo/backend/internal/core/process"
)

// VerifyTimings 控制切号后客户端确认阶段的轮询与稳定窗口（仅在隔离测试环境或显式覆盖时缩短）。
type VerifyTimings struct {
	Deadline           time.Duration
	StableWindow       time.Duration
	PollInterval       time.Duration
	StablePollInterval time.Duration
}

// SetVerifyTimingsForTest 覆盖确认阶段超时与轮询间隔（仅用于隔离测试确定性加速，零生产副作用）。
func (s *SwitchSafety) SetVerifyTimingsForTest(t VerifyTimings) {
	if s == nil {
		return
	}
	s.verifyTimingMu.Lock()
	cp := t
	s.verifyTiming = &cp
	s.verifyTimingMu.Unlock()
}

func (s *SwitchSafety) effectiveVerifyTimings() VerifyTimings {
	if s != nil {
		s.verifyTimingMu.RLock()
		custom := s.verifyTiming
		s.verifyTimingMu.RUnlock()
		if custom != nil {
			return *custom
		}
		if s.env != nil && s.env.IsolatedHost() {
			return VerifyTimings{
				Deadline:           3 * time.Second,
				StableWindow:       60 * time.Millisecond,
				PollInterval:       10 * time.Millisecond,
				StablePollInterval: 15 * time.Millisecond,
			}
		}
	}
	return VerifyTimings{
		Deadline:           9 * time.Second,
		StableWindow:       2 * time.Second,
		PollInterval:       250 * time.Millisecond,
		StablePollInterval: time.Second,
	}
}

func ClientRunning(st spi.ClientStatus, id string) bool {
	return clientRunningForTarget(st, "", id)
}

func clientRunningForTarget(st spi.ClientStatus, targetID, id string) bool {
	wantTarget := strings.ToLower(strings.TrimSpace(targetID))
	if wantTarget != "" && wantTarget != "cli" {
		for _, target := range st.Targets {
			if strings.EqualFold(strings.TrimSpace(target.ID), wantTarget) {
				return target.Running
			}
		}
	}
	matchedGUI := false
	for _, target := range st.Targets {
		if strings.EqualFold(strings.TrimSpace(target.ID), "cli") {
			continue
		}
		if id != "" && target.ActiveAccountID == id {
			matchedGUI = true
			if target.Running {
				return true
			}
		}
	}
	if matchedGUI {
		return false
	}
	return st.Running
}

// Always bypass both caches. A plugin may echo the preferred ID when no credential matched.
func (r *SwitchSafety) probeSwitch(ctx context.Context, plug spi.PlatformPlugin, preferred string) (spi.ClientStatus, string, error) {
	accs, err := r.repo.ListAccounts(ctx, plug.Descriptor().ID)
	if err != nil {
		return spi.ClientStatus{}, "", err
	}
	process.InvalidateProcessSnapshotCache()
	st, id := plug.ReconcileClient(ctx, accs, preferred)
	if st.ProbeError != nil {
		return st, "", st.ProbeError
	}
	if !st.DiskMatched {
		id = ""
	}
	return st, id, ctx.Err()
}

func (r *SwitchSafety) checkSwitchSource(ctx context.Context, plug spi.PlatformPlugin, plat string, opts spi.SwitchOptions) error {
	active := r.repo.GetActiveAccountID(ctx, plat)
	st, id, err := r.probeSwitch(ctx, plug, active)
	if err != nil {
		return err
	}
	if id != "" && id != active {
		return errors.New(i18n.T("ai.automation.verifySourceChanged"))
	}
	if !plug.Descriptor().CredentialsOnly && ClientRunning(st, active) == opts.AutoIdleWriteOnly {
		return errors.New(i18n.T("ai.automation.verifyRunningChanged"))
	}
	if id == "" && (st.Running || st.CredentialPath != "" && st.Detected) {
		return errors.New(i18n.T("ai.automation.verifyCredsUnverified"))
	}
	return nil
}

func (r *SwitchSafety) recoverFailedWrite(ctx context.Context, plug spi.PlatformPlugin, a spi.StoredAccount, res spi.SwitchResult, cause error) error {
	if !res.RollbackSafe || res.SnapshotID == "" {
		return cause
	}
	st, id, err := r.probeSwitch(ctx, plug, a.ID)
	old := r.repo.GetActiveAccountID(ctx, a.Platform)
	if err != nil || st.Running || (id != "" && id != a.ID && id != old) {
		return fmt.Errorf("%s", i18n.T("ai.automation.verifyWriteFailedStateChanged", i18n.Vars{"err": cause}))
	}
	if _, err = r.RollbackSnapshot(ctx, res.SnapshotID); err != nil {
		return fmt.Errorf("%s", i18n.T("ai.automation.verifyWriteFailedRollbackErr", i18n.Vars{"rollbackErr": err, "err": cause}))
	}
	return fmt.Errorf("%s", i18n.T("ai.automation.verifyWriteFailedRolledBack", i18n.Vars{"err": cause}))
}

func finishNonGUISwitch(res *spi.SwitchResult, cliTarget, restart bool) {
	if cliTarget && restart {
		res.ClientReady = true
		res.Message = i18n.T("ai.automation.verifyCLIRestarted")
		return
	}
	if cliTarget {
		res.Message = i18n.T("ai.automation.verifyCLIOK")
		return
	}
	res.Message = i18n.T("ai.automation.verifyNoRestart")
}

func (r *SwitchSafety) confirmSwitch(ctx context.Context, plug spi.PlatformPlugin, a spi.StoredAccount, opts spi.SwitchOptions, res *spi.SwitchResult) error {
	if res.AccountID != a.ID {
		return errors.New(i18n.T("ai.automation.verifyMismatch"))
	}
	if res.EnvOnly {
		res.Message = res.WrittenTarget
		return nil
	}
	cliTarget := strings.EqualFold(strings.TrimSpace(opts.Target), "cli")
	restart := opts.ShouldRestartClient() && !plug.Descriptor().CredentialsOnly
	if restart && !res.Restarted {
		return errors.New(i18n.T("ai.automation.verifyStartFailed", i18n.Vars{"hint": spi.NonEmptyOr(res.RestartWarn, i18n.T("ai.automation.verifyCheckPathHint"))}))
	}
	if cliTarget && res.CredentialsVerified {
		finishNonGUISwitch(res, true, restart)
		return nil
	}
	needGUIRunning := restart && !cliTarget
	vt := r.effectiveVerifyTimings()
	deadline := time.Now().Add(vt.Deadline)
	var stable time.Time
	for {
		st, id, err := r.probeSwitch(ctx, plug, a.ID)
		if err != nil {
			return fmt.Errorf("%s", i18n.T("ai.automation.verifyProbeErr", i18n.Vars{"err": err}))
		}
		if id != "" && id != a.ID {
			res.CredentialsVerified = false
			return errors.New(i18n.T("ai.automation.verifyRebound"))
		}
		if id == "" || needGUIRunning && !clientRunningForTarget(st, opts.Target, a.ID) {
			if !needGUIRunning || time.Now().After(deadline) || !stable.IsZero() {
				res.CredentialsVerified = id == a.ID
				return errors.New(i18n.T("ai.automation.verifyUnconfirmed"))
			}
		} else {
			res.CredentialsVerified = true
			if !needGUIRunning {
				finishNonGUISwitch(res, cliTarget, restart)
				return nil
			}
			if stable.IsZero() {
				stable = time.Now()
			}
			if time.Since(stable) >= vt.StableWindow {
				res.ClientReady = true
				res.Message = i18n.T("ai.automation.verifyRestarted")
				return nil
			}
		}
		delay := vt.PollInterval
		if !stable.IsZero() {
			delay = vt.StablePollInterval
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
	}
}

func (r *SwitchSafety) saveSwitchOutcome(ctx context.Context, a spi.StoredAccount, opts spi.SwitchOptions, res spi.SwitchResult, err error) error {
	outcome := res.Message
	if err != nil {
		stage := i18n.T("ai.automation.stageClientOp")
		if res.RollbackSafe {
			stage = i18n.T("ai.automation.stageWriteCreds")
		} else if res.AccountID != "" {
			stage = i18n.T("ai.automation.stageVerifyTarget")
			if opts.ShouldRestartClient() && !res.Restarted && !res.EnvOnly {
				stage = i18n.T("ai.automation.stageLaunchClient")
			}
		}
		if errors.Is(err, spi.ErrSwitchStateNotSaved) {
			stage = i18n.T("ai.automation.stageRecordResult")
		}
		outcome = i18n.T("ai.automation.outcomeUnconfirmed", i18n.Vars{"stage": stage, "err": logging.RedactSecrets(err.Error())})
	}
	if opts.Attempt > 0 {
		outcome = i18n.T("ai.automation.outcomeAttemptPrefix", i18n.Vars{"attempt": opts.Attempt, "outcome": outcome})
	}
	label := spi.NonEmptyOr(res.AccountLabel, spi.NonEmptyOr(a.DisplayName, a.Identity))
	entry := spi.SwitchHistoryEntry{ID: opts.OperationID, Platform: a.Platform, AccountID: a.ID, AccountLabel: label,
		Trigger: opts.Trigger, Reason: strings.TrimSpace(opts.AutoReason), Outcome: outcome, WrittenTarget: res.WrittenTarget, SnapshotID: res.SnapshotID, CreatedAt: time.Now().UnixMilli()}
	ref := ""
	if entry.SnapshotID != "" {
		ref = "disk:" + entry.SnapshotID
	}
	if e := r.repo.AppendSwitchHistory(ctx, entry, ref); e != nil {
		if err != nil {
			return errors.Join(err, e)
		}
		return fmt.Errorf("%w: %s", spi.ErrSwitchStateNotSaved, i18n.T("ai.automation.saveHistoryErr", i18n.Vars{"err": e}))
	}
	return err
}

func (r *SwitchSafety) Execute(ctx context.Context, plug spi.PlatformPlugin, accountID string, opts spi.SwitchOptions, confirming func(string)) (spi.SwitchResult, error) {
	plat := plug.Descriptor().ID
	if ctx.Err() != nil {
		return spi.SwitchResult{}, ctx.Err()
	}
	if opts.OperationID == "" {
		opts.OperationID = "sw_" + spi.RandomHex(8)
	}

	acc, found, err := r.repo.GetAccount(ctx, plat, accountID)
	if err != nil {
		return spi.SwitchResult{}, err
	}
	if !found {
		return spi.SwitchResult{}, errors.New(i18n.T("ai.automation.targetAccountMissing"))
	}
	opts.Platform = plat
	opts.AccountID = acc.ID
	if opts.Trigger == "" {
		opts.Trigger = "manual"
	}

	if opts.Trigger == "auto" {
		if err := r.checkSwitchSource(ctx, plug, plat, opts); err != nil {
			return spi.SwitchResult{OperationID: opts.OperationID}, r.saveSwitchOutcome(ctx, acc, opts, spi.SwitchResult{}, err)
		}
	}
	acctLabel := spi.NonEmptyOr(acc.Identity, spi.NonEmptyOr(acc.DisplayName, acc.ID))
	expectRestart := opts.ShouldRestartClient() && !plug.Descriptor().CredentialsOnly && !strings.EqualFold(strings.TrimSpace(opts.Target), "cli")
	r.beginSwitchProgress(opts.OperationID, plat, acc.ID, acctLabel, opts.Trigger, expectRestart)

	res, err := plug.SwitchAccount(ctx, acc, opts)
	res.OperationID = opts.OperationID
	commitCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 18*time.Second)
	defer cancel()

	if err != nil {
		err = r.recoverFailedWrite(commitCtx, plug, acc, res, err)
	} else {
		if opts.Trigger == "auto" {
			confirming(plat)
		}
		r.EmitPhase(opts.OperationID, "verify", spi.NonEmptyOr(res.AccountLabel, acctLabel), i18n.T("ai.automation.verifyingClientDetail"))
		err = r.confirmSwitch(commitCtx, plug, acc, opts, &res)
	}
	if err == nil {
		if e := r.repo.RecordAccountSwitch(commitCtx, plat, acc.ID); e != nil {
			err = fmt.Errorf("%w: %w", spi.ErrSwitchStateNotSaved, e)
		}
	}
	err = r.saveSwitchOutcome(commitCtx, acc, opts, res, err)
	if err != nil {
		res.Message = logging.RedactSecrets(err.Error())
	}
	r.finishSwitchProgress(opts.OperationID, plat, acc.ID, spi.NonEmptyOr(res.AccountLabel, acctLabel), opts.Trigger, res.Message, res.RestartWarn, err)
	return res, err
}

// Recheck requires the same evidence after an interrupted or failed attempt.
func (r *SwitchSafety) Recheck(ctx context.Context, plug spi.PlatformPlugin, id string, restart bool) error {
	return r.confirmSwitch(ctx, plug, spi.StoredAccount{ID: id}, spi.SwitchOptions{AutoIdleWriteOnly: !restart}, &spi.SwitchResult{AccountID: id, Restarted: restart})
}
