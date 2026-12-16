package revproxy

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"mote/backend/internal/ai/spi"
	"mote/backend/internal/feature/codex/proto"
)

func buildStartProxySteps(expectRestart bool) []spi.SwitchProgressStep {
	rest := "pending"
	if !expectRestart {
		rest = "skipped"
	}
	return []spi.SwitchProgressStep{
		{Key: "prepare", Title: "校验号池与 OAuth 绑定", Status: "running", Detail: "正在校验白名单号池与绑定 OAuth 登录身份"},
		{Key: "start_proxy", Title: "启动本地反代网关", Status: "pending"},
		{Key: "stop_client", Title: "优雅退出 Codex 客户端", Status: rest},
		{Key: "write_creds", Title: "写入反代路由与 OAuth 身份", Status: "pending"},
		{Key: "cooldown", Title: "自然冷却等待", Status: rest},
		{Key: "launch_client", Title: "模拟桌面启动", Status: rest},
		{Key: "verify", Title: "核验反代状态就绪", Status: "pending"},
	}
}

func buildStopProxySteps(expectRestart bool) []spi.SwitchProgressStep {
	rest := "pending"
	if !expectRestart {
		rest = "skipped"
	}
	return []spi.SwitchProgressStep{
		{Key: "stop_proxy", Title: "停止本地反代网关", Status: "running", Detail: "正在回写轮转凭据并关闭本地反代进程"},
		{Key: "stop_client", Title: "优雅退出 Codex 客户端", Status: rest},
		{Key: "write_creds", Title: "恢复官方直连配置", Status: "pending"},
		{Key: "cooldown", Title: "自然冷却等待", Status: rest},
		{Key: "launch_client", Title: "模拟桌面启动", Status: rest},
		{Key: "verify", Title: "核验官方直连就绪", Status: "pending"},
	}
}

func buildRebindOAuthSteps(expectRestart bool) []spi.SwitchProgressStep {
	rest := "pending"
	if !expectRestart {
		rest = "skipped"
	}
	return []spi.SwitchProgressStep{
		{Key: "prepare", Title: "校验新绑定 OAuth 账号", Status: "running", Detail: "正在校验并刷新目标 OAuth 凭据"},
		{Key: "stop_client", Title: "优雅退出 Codex 客户端", Status: rest},
		{Key: "write_creds", Title: "热写入 OAuth 登录身份", Status: "pending"},
		{Key: "cooldown", Title: "自然冷却等待", Status: rest},
		{Key: "launch_client", Title: "模拟桌面启动", Status: rest},
		{Key: "verify", Title: "核验反代绑定就绪", Status: "pending"},
	}
}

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
		m.deps.Svc.SwitchSafety.BeginCustomSwitchProgress(opID, proto.PlatformID, VirtualActiveID, progressLabel, "manual", buildStartProxySteps(autoRestart))
	}
	var (
		finalErr  error
		finalMsg  = "已切入 Codex 反代池"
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
		finalErr = fmt.Errorf("绑定 OAuth 账号不可用: %w", err)
		return m.StatusSnapshot(ctx), finalErr
	}
	if boundLabel != "" {
		progressLabel = "Codex 反代池 · " + boundLabel
	}

	prevNormal := m.resolvePreviousNormalAccountID(ctx)

	m.emitProgressPhase(opID, "start_proxy", progressLabel, "正在同步白名单号池并拉起 CLIProxyAPI 回环网关")
	wasRunning := m.IsRunning()
	if !wasRunning {
		if err := m.startRuntimeLockedWrap(ctx); err != nil {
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
			finalErr = fmt.Errorf("写入本机 Codex 反代配置失败: %w", err)
			return m.StatusSnapshot(ctx), finalErr
		}
		finalWarn = applyRes.RestartWarn
	}

	m.emitProgressPhase(opID, "verify", progressLabel, "正在核验本地反代端口与状态就绪")
	_, finalErr = m.store.MutateConfig(m.deps.Svc.Host, func(c *Config) error {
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
	if finalErr != nil {
		finalErr = m.undoSwitch(ctx, applyRes, wasRunning || cfg.ActiveMode, finalErr)
		return m.StatusSnapshot(ctx), finalErr
	}
	if launchCodex {
		finalMsg = "已切入 Codex 反代池并启动客户端"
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
	progressLabel := "恢复 Codex 官方直连"
	if shouldTrack {
		m.deps.Svc.SwitchSafety.BeginCustomSwitchProgress(opID, proto.PlatformID, VirtualActiveID, progressLabel, "manual", buildStopProxySteps(cfg.AutoRestartCodex))
	}
	var (
		finalErr  error
		finalMsg  = "已停止反代并恢复官方直连"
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
			return m.StatusSnapshot(ctx), errors.New("请先恢复直连")
		}
		req := RestoreOfficialRequest{TaskID: opID, LastNormalAccountID: cfg.LastNormalAccountID, BoundOAuthAccountID: cfg.BoundOAuthAccountID, PreSwitchSnapshotID: cfg.PreSwitchSnapshotID, AutoRestart: cfg.AutoRestartCodex, SyncWSL: cfg.SyncWSL}
		finalWarn, finalErr = m.deps.RestoreCodexOfficial(context.WithValue(ctx, restoringKey{}, true), req)
		if finalErr == nil && m.deps.CodexHomeDir != nil && IsLocalConfigPointingToProxy(m, m.deps.CodexHomeDir()) {
			finalErr = errors.New("本机仍指向反代，已保留服务")
		}
		if finalErr != nil {
			m.recordLastError(finalErr.Error())
			return m.StatusSnapshot(ctx), finalErr
		}
	}
	keep := !all && cfg.ActiveMode && keepService(cfg) && m.IsRunning()
	if keep {
		finalMsg = "已恢复直连，其他客户端服务继续运行"
	}
	_, finalErr = m.store.MutateConfig(m.deps.Svc.Host, func(c *Config) error {
		c.ActiveMode = false
		c.Resume = keep
		c.Independent = keep && cfg.Independent
		return nil
	})
	if finalErr != nil {
		return m.StatusSnapshot(ctx), finalErr
	}
	if !keep {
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
		return m.StatusSnapshot(ctx), errors.New("反代正在接管本机 Codex，无法解除 OAuth 绑定；请直接更换其他 OAuth 账号或先停止反代")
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
		m.deps.Svc.SwitchSafety.BeginCustomSwitchProgress(opID, proto.PlatformID, VirtualActiveID, progressLabel, "manual", buildRebindOAuthSteps(cfg.AutoRestartCodex))
	}
	var (
		finalErr  error
		finalWarn string
	)
	defer func() {
		if m.deps.Svc.SwitchSafety != nil {
			msg := "已更新反代 OAuth 绑定"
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
		finalErr = fmt.Errorf("热更新反代 OAuth 绑定失败: %w", err)
		return finalErr
	}
	finalWarn = applyRes.RestartWarn
	m.emitProgressPhase(opID, "verify", progressLabel, "正在核验新的 OAuth 绑定已写入")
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
	if len(cfg.WhitelistAccountIDs) == 0 {
		return errors.New("请先在「白名单号池」勾选至少 1 个健康的 Codex OAuth 账号")
	}
	m.mu.Lock()
	eng := m.inspectEngineLocked(cfg)
	m.mu.Unlock()
	if !eng.Installed {
		return errors.New("尚未安装 CLIProxyAPI 引擎，请先在「网关与引擎」一键下载或指定本地路径")
	}
	if m.deps.ResolveBoundOAuth != nil && strings.TrimSpace(cfg.BoundOAuthAccountID) == "" {
		return errors.New("请先为反代网关绑定 1 个健康的 Codex OAuth 账号后再启动")
	}

	return nil
}
