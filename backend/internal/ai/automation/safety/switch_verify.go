package safety

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/logging"
	"motehalo/backend/internal/core/process"
)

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
		return errors.New("客户端当前账号已变化，取消自动切换")
	}
	if !plug.Descriptor().CredentialsOnly && ClientRunning(st, active) == opts.AutoIdleWriteOnly {
		return errors.New("客户端运行状态已变化，取消自动切换")
	}
	if id == "" && (st.Running || st.CredentialPath != "" && st.Detected) {
		return errors.New("客户端当前凭据无法核实，已停止自动操作")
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
		return fmt.Errorf("写入失败，客户端状态变化，未覆盖现有凭据: %w", cause)
	}
	if _, err = r.RollbackSnapshot(ctx, res.SnapshotID); err != nil {
		return fmt.Errorf("写入失败且恢复快照失败（%v）: %w", err, cause)
	}
	return fmt.Errorf("写入失败，已恢复切前快照: %w", cause)
}

func finishNonGUISwitch(res *spi.SwitchResult, cliTarget, restart bool) {
	if cliTarget && restart {
		res.ClientReady = true
		res.Message = "已核对 CLI 凭据，终端已启动"
		return
	}
	if cliTarget {
		res.Message = "已核对 CLI 凭据"
		return
	}
	res.Message = "已核对目标凭据，未重启客户端"
}

func (r *SwitchSafety) confirmSwitch(ctx context.Context, plug spi.PlatformPlugin, a spi.StoredAccount, opts spi.SwitchOptions, res *spi.SwitchResult) error {
	if res.AccountID != a.ID {
		return errors.New("切换返回的账号与目标不一致")
	}
	if res.EnvOnly {
		res.Message = res.WrittenTarget
		return nil
	}
	cliTarget := strings.EqualFold(strings.TrimSpace(opts.Target), "cli")
	restart := opts.ShouldRestartClient() && !plug.Descriptor().CredentialsOnly
	if restart && !res.Restarted {
		return errors.New("凭据已写入，但客户端未能启动：" + spi.NonEmptyOr(res.RestartWarn, "请检查启动路径"))
	}
	if cliTarget && res.CredentialsVerified {
		finishNonGUISwitch(res, true, restart)
		return nil
	}
	needGUIRunning := restart && !cliTarget
	deadline := time.Now().Add(9 * time.Second)
	var stable time.Time
	for {
		st, id, err := r.probeSwitch(ctx, plug, a.ID)
		if err != nil {
			return fmt.Errorf("核验目标凭据失败: %w", err)
		}
		if id != "" && id != a.ID {
			res.CredentialsVerified = false
			return errors.New("凭据回弹或实际账号与目标不符")
		}
		if id == "" || needGUIRunning && !clientRunningForTarget(st, opts.Target, a.ID) {
			if !needGUIRunning || time.Now().After(deadline) || !stable.IsZero() {
				res.CredentialsVerified = id == a.ID
				return errors.New("未能确认目标凭据或客户端稳定运行")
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
			if time.Since(stable) >= 2*time.Second {
				res.ClientReady = true
				res.Message = "已核对目标凭据，客户端已重新启动"
				return nil
			}
		}
		delay := 250 * time.Millisecond
		if !stable.IsZero() {
			delay = time.Second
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
		stage := "客户端操作"
		if res.RollbackSafe {
			stage = "写入凭据"
		} else if res.AccountID != "" {
			stage = "核验目标"
			if opts.ShouldRestartClient() && !res.Restarted && !res.EnvOnly {
				stage = "启动客户端"
			}
		}
		if errors.Is(err, spi.ErrSwitchStateNotSaved) {
			stage = "记录结果"
		}
		outcome = "切换未确认 · " + stage + " · " + logging.RedactSecrets(err.Error())
	}
	if opts.Attempt > 0 {
		outcome = fmt.Sprintf("第 %d 次 · %s", opts.Attempt, outcome)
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
		return fmt.Errorf("%w: 保存历史失败: %w", spi.ErrSwitchStateNotSaved, e)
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
		return spi.SwitchResult{}, errors.New("目标账号不存在")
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
		r.EmitPhase(opts.OperationID, "verify", spi.NonEmptyOr(res.AccountLabel, acctLabel), "正在核验目标凭据与客户端运行稳态")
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
