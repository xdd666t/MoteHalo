package revproxy

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/feature/codex/proto"
	"motehalo/backend/internal/feature/codex/revproxy/gateway"
)

func (m *Manager) emitProgressPhase(taskID, phase, label, detail string) {
	if m.deps.Svc.SwitchSafety != nil && strings.TrimSpace(taskID) != "" {
		m.deps.Svc.SwitchSafety.EmitPhase(taskID, phase, label, detail)
	}
}

func (m *Manager) resolveBoundOAuthForApply(ctx context.Context, boundID string) (*proto.Payload, *proto.Credentials, string, error) {
	id := strings.TrimSpace(boundID)
	if id == "" {
		return nil, nil, "", nil
	}
	if m.deps.ResolveBoundOAuth == nil {
		return nil, nil, "", nil
	}
	pl, creds, label, err := m.deps.ResolveBoundOAuth(ctx, id)
	if err != nil {
		return nil, nil, "", err
	}
	return &pl, &creds, label, nil
}

// SwitchAndStart 启动反代、同步白名单号池、将本机 Codex 指向本地反代并按需拉起 Codex。
func (m *Manager) SwitchAndStart(ctx context.Context, launchCodex bool) (StatusSnapshot, error) {
	return m.SwitchAndStartWithTask(ctx, launchCodex, "")
}

// SwitchAndStartWithTask 支持携带自定义 taskID 接入完整切号进度弹窗闭环。
func (m *Manager) SwitchAndStartWithTask(ctx context.Context, launchCodex bool, taskID string) (StatusSnapshot, error) {
	m.op.Lock()
	defer m.op.Unlock()
	cfg := m.store.GetConfig(m.deps.Svc.Host)
	if err := m.validateStart(cfg); err != nil {
		return m.StatusSnapshot(ctx), err
	}
	autoRestart := launchCodex || cfg.AutoRestartCodex
	opID := strings.TrimSpace(taskID)
	if opID == "" {
		opID = generateRandomSecret("revproxy_start_", 6)
	}
	progressLabel := ProviderName
	if m.deps.Svc.SwitchSafety != nil {
		m.deps.Svc.SwitchSafety.BeginCustomSwitchProgress(opID, proto.PlatformID, VirtualActiveID, progressLabel, "manual", gateway.BuildStartProxySteps(autoRestart))
	}
	var (
		finalErr  error
		finalMsg  = i18n.T("codex.flowSwitchedIn")
		finalWarn string
	)
	defer func() {
		if m.deps.Svc.SwitchSafety != nil {
			msg := finalMsg
			if finalErr != nil {
				msg = finalErr.Error()
			}
			m.deps.Svc.SwitchSafety.FinishCustomSwitchProgress(opID, proto.PlatformID, VirtualActiveID, progressLabel, "manual", msg, finalWarn, finalErr)
		}
	}()

	boundPL, boundCreds, boundLabel, err := m.resolveBoundOAuthForApply(ctx, cfg.BoundOAuthAccountID)
	if err != nil {
		finalErr = fmt.Errorf("%s: %w", i18n.T("codex.flowBoundOAuthErr"), err)
		return m.StatusSnapshot(ctx), finalErr
	}
	if boundLabel != "" {
		progressLabel = i18n.T("codex.flowPoolPrefix", boundLabel)
	}

	prevNormal := m.resolvePreviousNormalAccountID(ctx)

	m.emitProgressPhase(opID, "start_proxy", progressLabel, i18n.T("codex.flowSyncPoolStart"))
	wasRunning := m.IsRunning()
	if !wasRunning {
		if err := m.startRuntimeLocked(ctx, true); err != nil {
			m.recordLastError(err.Error())
			finalErr = err
			return m.StatusSnapshot(ctx), finalErr
		}
	}
	var applyRes ApplyProxyResult
	if m.deps.ApplyProxyConfigToCodex != nil {
		applyReq := ApplyProxyRequest{
			TaskID:            opID,
			BaseURL:           m.BaseURL(),
			APIKey:            m.PlainAPIKey(),
			BoundOAuthPayload: boundPL,
			BoundOAuthCreds:   boundCreds,
			BoundOAuthLabel:   boundLabel,
			AutoRestart:       autoRestart,
			SyncWSL:           cfg.SyncWSL,
		}
		applyRes, err = m.deps.ApplyProxyConfigToCodex(ctx, applyReq)
		if err != nil {
			err = m.undoSwitch(ctx, applyRes, wasRunning || cfg.ActiveMode, err)
			m.recordLastError(err.Error())
			finalErr = fmt.Errorf("%s: %w", i18n.T("codex.flowWriteLocalProxyFailed"), err)
			return m.StatusSnapshot(ctx), finalErr
		}
		finalWarn = applyRes.RestartWarn
	}

	m.emitProgressPhase(opID, "verify", progressLabel, i18n.T("codex.flowVerifyReady"))
	nextCfg, err := m.store.MutateConfig(m.deps.Svc.Host, func(c *Config) error {
		c.ActiveMode = true
		c.Resume = true
		if prevNormal != "" {
			c.LastNormalAccountID = prevNormal
		}
		if !cfg.ActiveMode && applyRes.SnapshotID != "" {
			c.PreSwitchSnapshotID = applyRes.SnapshotID
		}
		return nil
	})
	finalErr = err
	if finalErr != nil {
		finalErr = m.undoSwitch(ctx, applyRes, wasRunning || cfg.ActiveMode, finalErr)
		return m.StatusSnapshot(ctx), finalErr
	}
	if wasRunning {
		_, _, _ = m.syncWhitelistAuthFiles(ctx, nextCfg)
	}
	if launchCodex {
		finalMsg = i18n.T("codex.flowSwitchedAndLaunched")
	}
	m.notifyAllChanged()
	return m.StatusSnapshot(ctx), nil
}

// Stop 停止反代进程，并按需将本机 Codex 恢复回官方直连配置。
func (m *Manager) Stop(ctx context.Context, restoreCodex bool) (StatusSnapshot, error) {
	return m.StopWithTask(ctx, restoreCodex, "", true)
}

// StopWithTask 支持携带自定义 taskID 接入完整进度弹窗闭环。
func (m *Manager) StopWithTask(ctx context.Context, restoreCodex bool, taskID string, all bool) (StatusSnapshot, error) {
	m.op.Lock()
	defer m.op.Unlock()
	cfg := m.store.GetConfig(m.deps.Svc.Host)
	shouldTrack := restoreCodex && cfg.ActiveMode && m.deps.Svc.SwitchSafety != nil
	opID := strings.TrimSpace(taskID)
	if shouldTrack && opID == "" {
		opID = generateRandomSecret("revproxy_stop_", 6)
	}
	progressLabel := i18n.T("codex.flowRestoreLabel")
	if shouldTrack {
		m.deps.Svc.SwitchSafety.BeginCustomSwitchProgress(opID, proto.PlatformID, VirtualActiveID, progressLabel, "manual", gateway.BuildStopProxySteps(cfg.AutoRestartCodex))
	}
	var (
		finalErr  error
		finalMsg  = i18n.T("codex.flowStoppedAndRestored")
		finalWarn string
	)
	defer func() {
		if shouldTrack {
			msg := finalMsg
			if finalErr != nil {
				msg = finalErr.Error()
			}
			m.deps.Svc.SwitchSafety.FinishCustomSwitchProgress(opID, proto.PlatformID, VirtualActiveID, progressLabel, "manual", msg, finalWarn, finalErr)
		}
	}()

	m.syncBackRotatedTokens(ctx)
	if cfg.ActiveMode {
		if !restoreCodex || m.deps.RestoreCodexOfficial == nil {
			return m.StatusSnapshot(ctx), errors.New(i18n.T("codex.flowRestoreFirst"))
		}
		req := RestoreOfficialRequest{TaskID: opID, LastNormalAccountID: cfg.LastNormalAccountID, BoundOAuthAccountID: cfg.BoundOAuthAccountID, PreSwitchSnapshotID: cfg.PreSwitchSnapshotID, AutoRestart: cfg.AutoRestartCodex, SyncWSL: cfg.SyncWSL}
		finalWarn, finalErr = m.deps.RestoreCodexOfficial(context.WithValue(ctx, restoringKey{}, true), req)
		if finalErr == nil && m.deps.CodexHomeDir != nil && IsLocalConfigPointingToProxy(m, m.deps.CodexHomeDir()) {
			finalErr = errors.New(i18n.T("codex.flowStillPointingProxy"))
		}
		if finalErr != nil {
			m.recordLastError(finalErr.Error())
			return m.StatusSnapshot(ctx), finalErr
		}
	}
	keep := !all && cfg.ActiveMode && keepService(cfg) && m.IsRunning()
	if keep {
		finalMsg = i18n.T("codex.flowRestoredKeepOthers")
	}
	nextCfg, err := m.store.MutateConfig(m.deps.Svc.Host, func(c *Config) error {
		c.ActiveMode = false
		c.Resume = keep
		c.Independent = keep && cfg.Independent
		return nil
	})
	finalErr = err
	if finalErr != nil {
		return m.StatusSnapshot(ctx), finalErr
	}
	if keep {
		_, _, _ = m.syncWhitelistAuthFiles(ctx, nextCfg)
	} else {
		finalErr = m.stopProcessesOnly()
		if finalErr != nil {
			return m.StatusSnapshot(ctx), finalErr
		}
	}
	m.recordLastError(finalWarn)
	m.emitProgressPhase(opID, "verify", progressLabel, finalMsg)
	m.notifyAllChanged()
	return m.StatusSnapshot(ctx), nil
}

// BindOAuthAccount 绑定或解绑反代网关的 OAuth 登录身份；若反代当前正接管本机 Codex，立即热写入并按设置重启。
func (m *Manager) BindOAuthAccount(ctx context.Context, accountID, taskID string) (StatusSnapshot, error) {
	m.op.Lock()
	defer m.op.Unlock()
	id := strings.TrimSpace(accountID)
	cfg := m.store.GetConfig(m.deps.Svc.Host)
	if id == "" && cfg.ActiveMode {
		return m.StatusSnapshot(ctx), errors.New(i18n.T("codex.flowCannotUnbindActive"))
	}

	var (
		boundPL    *proto.Payload
		boundCreds *proto.Credentials
		boundLabel string
		err        error
	)
	if id != "" {
		boundPL, boundCreds, boundLabel, err = m.resolveBoundOAuthForApply(ctx, id)
		if err != nil {
			return m.StatusSnapshot(ctx), err
		}
	}

	next, err := m.store.MutateConfig(m.deps.Svc.Host, func(c *Config) error {
		c.BoundOAuthAccountID = id
		return nil
	})
	if err != nil {
		return m.StatusSnapshot(ctx), err
	}

	if next.ActiveMode && m.IsRunning() && m.deps.ApplyProxyConfigToCodex != nil && id != "" {
		if err := m.hotApplyBoundOAuth(ctx, next, boundPL, boundCreds, boundLabel, taskID); err != nil {
			err = errors.Join(err, m.restoreConfig(cfg))
			return m.StatusSnapshot(ctx), err
		}
		_, _, _ = m.syncWhitelistAuthFiles(ctx, next)
	} else if m.IsRunning() {
		_, _, _ = m.syncWhitelistAuthFiles(ctx, next)
	}
	m.notifyAllChanged()
	return m.StatusSnapshot(ctx), nil
}

func (m *Manager) hotApplyBoundOAuth(
	ctx context.Context,
	cfg Config,
	boundPL *proto.Payload,
	boundCreds *proto.Credentials,
	boundLabel, taskID string,
) error {
	opID := strings.TrimSpace(taskID)
	if opID == "" {
		opID = generateRandomSecret("revproxy_rebind_", 6)
	}
	progressLabel := spi.NonEmptyOr(boundLabel, ProviderName)
	if m.deps.Svc.SwitchSafety != nil {
		m.deps.Svc.SwitchSafety.BeginCustomSwitchProgress(opID, proto.PlatformID, VirtualActiveID, progressLabel, "manual", gateway.BuildRebindOAuthSteps(cfg.AutoRestartCodex))
	}
	var (
		finalErr  error
		finalWarn string
	)
	defer func() {
		if m.deps.Svc.SwitchSafety != nil {
			msg := i18n.T("codex.flowUpdatedOAuthBind")
			if finalErr != nil {
				msg = finalErr.Error()
			}
			m.deps.Svc.SwitchSafety.FinishCustomSwitchProgress(opID, proto.PlatformID, VirtualActiveID, progressLabel, "manual", msg, finalWarn, finalErr)
		}
	}()
	applyRes, err := m.deps.ApplyProxyConfigToCodex(ctx, ApplyProxyRequest{
		TaskID:            opID,
		BaseURL:           m.BaseURL(),
		APIKey:            m.PlainAPIKey(),
		BoundOAuthPayload: boundPL,
		BoundOAuthCreds:   boundCreds,
		BoundOAuthLabel:   boundLabel,
		AutoRestart:       cfg.AutoRestartCodex,
		SyncWSL:           cfg.SyncWSL,
	})
	if err != nil {
		m.recordLastError(err.Error())
		finalErr = fmt.Errorf("%s: %w", i18n.T("codex.flowHotUpdateBindFailed"), err)
		return finalErr
	}
	finalWarn = applyRes.RestartWarn
	m.emitProgressPhase(opID, "verify", progressLabel, i18n.T("codex.flowVerifyNewBind"))
	return nil
}

func (m *Manager) resolvePreviousNormalAccountID(ctx context.Context) string {
	if m.deps.Svc.Store == nil {
		return ""
	}
	prevNormal := strings.TrimSpace(m.deps.Svc.Store.GetActiveAccountID(ctx))
	if prevNormal == VirtualActiveID {
		return ""
	}
	return prevNormal
}

func (m *Manager) recordLastError(msg string) {
	m.mu.Lock()
	m.lastError = msg
	m.mu.Unlock()
	m.emitUpdated()
}

func (m *Manager) validateStart(cfg Config) error {
	if cfg.PoolPolicy.Mode != "auto" && len(cfg.WhitelistAccountIDs) == 0 {
		return errors.New(i18n.T("codex.flowSelectPoolAccount"))
	}
	m.mu.Lock()
	eng := m.inspectEngineLocked(cfg)
	m.mu.Unlock()
	if !eng.Installed {
		return errors.New(i18n.T("codex.flowInstallEngineFirst"))
	}
	if m.deps.ResolveBoundOAuth != nil && strings.TrimSpace(cfg.BoundOAuthAccountID) == "" {
		return errors.New(i18n.T("codex.flowBindOAuthFirst"))
	}

	return nil
}
