package revproxy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"mote/backend/internal/core/logging"
	"mote/backend/internal/core/persistence"
	"mote/backend/internal/core/process"
	"mote/backend/internal/feature/codex/proto"
)

const (
	maxRecentProcessLogLines = 80
	pollInterval             = 12 * time.Second
)

// Manager 统一管理 Codex 平台 CLIProxyAPI Sidecar 进程、观测回环网关、白名单同步与实时指标。
type Manager struct {
	deps  Deps
	store *revproxyStore

	mu             sync.Mutex
	proc           *process.ManagedProcess
	obs            *observerServer
	internalPort   int
	startedAtMs    int64
	lastError      string
	engineState    EngineInfo
	syncedAuthRefs map[string]syncedAuthRef
	mgmtRuntime    map[string]mgmtAuthRuntime
	procLogs       []string

	bgCancel context.CancelFunc
	bgWG     sync.WaitGroup
}

func NewManager(deps Deps) *Manager {
	dataDir := ""
	if deps.Svc.Host != nil {
		dataDir = deps.Svc.Host.Paths().DataDir
	}
	return &Manager{
		deps:           deps,
		store:          newStore(dataDir),
		syncedAuthRefs: make(map[string]syncedAuthRef),
		mgmtRuntime:    make(map[string]mgmtAuthRuntime),
	}
}

func (m *Manager) UpdateDeps(deps Deps) {
	m.mu.Lock()
	m.deps = deps
	if m.store.RootDir() == "" && deps.Svc.Host != nil {
		m.store = newStore(deps.Svc.Host.Paths().DataDir)
	}
	m.mu.Unlock()
}

func (m *Manager) IsRunning() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.obs != nil && m.proc != nil && m.proc.IsRunning()
}

func (m *Manager) IsActiveMode() bool {
	return m.store.GetConfig(m.deps.Svc.Host).ActiveMode
}

func (m *Manager) BaseURL() string {
	cfg := m.store.GetConfig(m.deps.Svc.Host)
	return fmt.Sprintf("http://127.0.0.1:%d/v1", cfg.Port)
}

func (m *Manager) PlainAPIKey() string {
	cfg := m.store.GetConfig(m.deps.Svc.Host)
	return openWithHost(m.deps.Svc.Host, cfg.APIKeySealed)
}

// AutoRestoreOnStart 在 Mote 冷启动时恢复上次激活的反代进程（若引擎与白名单就绪）。
func (m *Manager) AutoRestoreOnStart(ctx context.Context) {
	cfg := m.store.GetConfig(m.deps.Svc.Host)
	if !cfg.ActiveMode || len(cfg.WhitelistAccountIDs) == 0 {
		return
	}
	m.mu.Lock()
	eng := m.inspectEngineLocked(cfg)
	m.mu.Unlock()
	if !eng.Installed {
		return
	}
	if err := m.startRuntimeLockedWrap(ctx); err != nil {
		m.mu.Lock()
		m.lastError = err.Error()
		m.mu.Unlock()
		m.emitUpdated()
	}
}

// Close 在应用优雅关停时同步回写已轮转 Token 并清理 Sidecar 进程树与后台轮询。
func (m *Manager) Close() {
	m.syncBackRotatedTokens(context.Background())
	_ = m.stopProcessesOnly()
}

// OnSwitchToNormalAccount 在用户切换到任意普通 Codex 单号卡时停止反代并回写轮转 Token。
func (m *Manager) OnSwitchToNormalAccount(ctx context.Context, nextAccountID string) {
	m.syncBackRotatedTokens(ctx)
	_ = m.stopProcessesOnly()
	_, _ = m.store.MutateConfig(m.deps.Svc.Host, func(c *Config) error {
		c.ActiveMode = false
		if strings.TrimSpace(nextAccountID) != "" {
			c.LastNormalAccountID = strings.TrimSpace(nextAccountID)
		}
		return nil
	})
	m.emitUpdated()
}

// SwitchAndStart 启动反代、同步白名单号池、将本机 Codex 指向本地反代并按需拉起 Codex。
func (m *Manager) SwitchAndStart(ctx context.Context, launchCodex bool) (StatusSnapshot, error) {
	cfg := m.store.GetConfig(m.deps.Svc.Host)
	if len(cfg.WhitelistAccountIDs) == 0 {
		return m.StatusSnapshot(ctx), errors.New("请先在「白名单号池」勾选至少 1 个健康的 Codex OAuth 账号")
	}
	m.mu.Lock()
	eng := m.inspectEngineLocked(cfg)
	m.mu.Unlock()
	if !eng.Installed {
		return m.StatusSnapshot(ctx), errors.New("尚未安装 CLIProxyAPI 引擎，请先在「网关与引擎」一键下载或指定本地路径")
	}

	prevNormal := ""
	if m.deps.Svc.Store != nil {
		prevNormal = strings.TrimSpace(m.deps.Svc.Store.GetActiveAccountID(ctx))
		if prevNormal == VirtualActiveID {
			prevNormal = ""
		}
	}

	if err := m.startRuntimeLockedWrap(ctx); err != nil {
		m.mu.Lock()
		m.lastError = err.Error()
		m.mu.Unlock()
		m.emitUpdated()
		return m.StatusSnapshot(ctx), err
	}

	baseURL := m.BaseURL()
	apiKey := m.PlainAPIKey()
	if m.deps.ApplyProxyConfigToCodex != nil {
		autoRestart := launchCodex || cfg.AutoRestartCodex
		if err := m.deps.ApplyProxyConfigToCodex(ctx, baseURL, apiKey, autoRestart, cfg.SyncWSL); err != nil {
			_ = m.stopProcessesOnly()
			m.mu.Lock()
			m.lastError = err.Error()
			m.mu.Unlock()
			m.emitUpdated()
			return m.StatusSnapshot(ctx), fmt.Errorf("写入本机 Codex 反代配置失败: %w", err)
		}
	}

	_, _ = m.store.MutateConfig(m.deps.Svc.Host, func(c *Config) error {
		c.ActiveMode = true
		if prevNormal != "" {
			c.LastNormalAccountID = prevNormal
		}
		return nil
	})
	m.notifyAllChanged()
	return m.StatusSnapshot(ctx), nil
}

// Stop 停止反代进程，并按需将本机 Codex 恢复回官方直连配置。
func (m *Manager) Stop(ctx context.Context, restoreCodex bool) (StatusSnapshot, error) {
	cfg := m.store.GetConfig(m.deps.Svc.Host)
	m.syncBackRotatedTokens(ctx)
	_ = m.stopProcessesOnly()

	_, _ = m.store.MutateConfig(m.deps.Svc.Host, func(c *Config) error {
		c.ActiveMode = false
		return nil
	})
	if restoreCodex && cfg.ActiveMode && m.deps.RestoreCodexOfficial != nil {
		if err := m.deps.RestoreCodexOfficial(ctx, cfg.LastNormalAccountID, cfg.AutoRestartCodex, cfg.SyncWSL); err != nil {
			m.mu.Lock()
			m.lastError = "反代已停止，但恢复官方配置遇到警告: " + err.Error()
			m.mu.Unlock()
		}
	}
	m.notifyAllChanged()
	return m.StatusSnapshot(ctx), nil
}

// OpenCodex 直接拉起本机 Codex 客户端。
func (m *Manager) OpenCodex(ctx context.Context) error {
	if m.deps.LaunchCodexClient == nil {
		return errors.New("未注册 Codex 客户端启动能力")
	}
	return m.deps.LaunchCodexClient(ctx)
}

// UpdateConfig 更新端口、路由策略、WSL/自动重启开关、本地二进制路径或重生成本地 API Key。
func (m *Manager) UpdateConfig(ctx context.Context, in UpdateConfigInput) (StatusSnapshot, error) {
	prev := m.store.GetConfig(m.deps.Svc.Host)
	next, err := m.store.MutateConfig(m.deps.Svc.Host, func(c *Config) error {
		if in.Port != nil {
			if *in.Port < 1024 || *in.Port > 65535 {
				return errors.New("监听端口必须在 1024 - 65535 之间")
			}
			c.Port = *in.Port
		}
		if in.RoutingStrategy != nil {
			c.RoutingStrategy = *in.RoutingStrategy
		}
		if in.AutoRestartCodex != nil {
			c.AutoRestartCodex = *in.AutoRestartCodex
		}
		if in.SyncWSL != nil {
			c.SyncWSL = *in.SyncWSL
		}
		if in.CustomBinaryPath != nil {
			c.CustomBinaryPath = strings.TrimSpace(*in.CustomBinaryPath)
		}
		if in.RegenerateAPIKey {
			c.APIKeySealed = sealWithHost(m.deps.Svc.Host, generateRandomSecret("sk-mote-codex-", 20))
		}
		return nil
	})
	if err != nil {
		return m.StatusSnapshot(ctx), err
	}

	needRestart := prev.Port != next.Port ||
		prev.RoutingStrategy != next.RoutingStrategy ||
		prev.CustomBinaryPath != next.CustomBinaryPath ||
		in.RegenerateAPIKey
	if m.IsRunning() && needRestart {
		if err := m.startRuntimeLockedWrap(ctx); err != nil {
			m.mu.Lock()
			m.lastError = err.Error()
			m.mu.Unlock()
			m.emitUpdated()
			return m.StatusSnapshot(ctx), err
		}
		if next.ActiveMode && m.deps.ApplyProxyConfigToCodex != nil && (prev.Port != next.Port || in.RegenerateAPIKey) {
			_ = m.deps.ApplyProxyConfigToCodex(ctx, m.BaseURL(), m.PlainAPIKey(), false, next.SyncWSL)
		}
	}
	m.emitUpdated()
	return m.StatusSnapshot(ctx), nil
}

// UpdateWhitelist 更新白名单账号列表，运行中时即时热同步到 CLIProxyAPI auth-dir。
func (m *Manager) UpdateWhitelist(ctx context.Context, accountIDs []string) (StatusSnapshot, error) {
	next, err := m.store.MutateConfig(m.deps.Svc.Host, func(c *Config) error {
		c.WhitelistAccountIDs = append([]string(nil), accountIDs...)
		return nil
	})
	if err != nil {
		return m.StatusSnapshot(ctx), err
	}
	if m.IsRunning() {
		_, _, _ = m.syncWhitelistAuthFiles(ctx, next)
	}
	m.notifyAllChanged()
	return m.StatusSnapshot(ctx), nil
}

func (m *Manager) startRuntimeLockedWrap(ctx context.Context) error {
	cfg := m.store.GetConfig(m.deps.Svc.Host)
	m.mu.Lock()
	eng := m.inspectEngineLocked(cfg)
	m.mu.Unlock()
	if !eng.Installed {
		return errors.New("CLIProxyAPI 可执行文件未就绪")
	}

	_, count, err := m.syncWhitelistAuthFiles(ctx, cfg)
	if err != nil {
		return fmt.Errorf("同步白名单号池失败: %w", err)
	}
	if count == 0 {
		return errors.New("白名单内没有可用的健康 Codex OAuth 账号")
	}

	_ = m.stopProcessesOnly()

	internalPort, err := allocFreeLoopbackPort()
	if err != nil {
		return fmt.Errorf("分配内部回环端口失败: %w", err)
	}
	apiKey := openWithHost(m.deps.Svc.Host, cfg.APIKeySealed)
	mgmtKey := openWithHost(m.deps.Svc.Host, cfg.MgmtKeySealed)
	globalProxyURL := m.resolveEffectiveProxyURL("")
	cfgPath, err := m.writeCLIProxyConfigYAML(internalPort, apiKey, mgmtKey, cfg.RoutingStrategy, globalProxyURL)
	if err != nil {
		return fmt.Errorf("生成 CLIProxyAPI 配置失败: %w", err)
	}

	mp, err := process.StartProcess(process.StartOptions{
		Name:       "codex-cliproxyapi",
		Executable: eng.BinaryPath,
		Args:       []string{"--config", cfgPath},
		WorkDir:    m.store.RootDir(),
		OnLine:     m.appendProcessLogLine,
		OnExit: func(code int, exitErr error) {
			m.mu.Lock()
			if m.proc != nil && !m.proc.IsRunning() && exitErr != nil {
				m.lastError = fmt.Sprintf("CLIProxyAPI 进程退出 (code=%d)", code)
			}
			m.mu.Unlock()
			m.emitUpdated()
		},
	})
	if err != nil {
		return fmt.Errorf("启动 CLIProxyAPI 失败: %w", err)
	}

	if err := m.waitInternalReady(ctx, internalPort, mp); err != nil {
		_ = mp.Stop(2 * time.Second)
		return err
	}

	upstream := fmt.Sprintf("http://127.0.0.1:%d", internalPort)
	obs, err := startObserverServer(cfg.Port, upstream, apiKey, m.deps.EstimateModelCost, m.handleObservedRequest)
	if err != nil {
		_ = mp.Stop(2 * time.Second)
		return err
	}

	bgCtx, cancel := context.WithCancel(context.Background())
	m.mu.Lock()
	m.proc = mp
	m.obs = obs
	m.internalPort = internalPort
	m.startedAtMs = time.Now().UnixMilli()
	m.lastError = ""
	m.bgCancel = cancel
	m.mu.Unlock()

	m.bgWG.Add(1)
	go m.pollLoop(bgCtx, internalPort, mgmtKey)
	return nil
}

func (m *Manager) stopProcessesOnly() error {
	m.mu.Lock()
	cancel := m.bgCancel
	m.bgCancel = nil
	obs := m.obs
	m.obs = nil
	mp := m.proc
	m.proc = nil
	m.startedAtMs = 0
	m.internalPort = 0
	m.mgmtRuntime = make(map[string]mgmtAuthRuntime)
	m.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	m.bgWG.Wait()
	if obs != nil {
		shCtx, shCancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = obs.Close(shCtx)
		shCancel()
	}
	if mp != nil {
		return mp.Stop(3 * time.Second)
	}
	return nil
}

func allocFreeLoopbackPort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port, nil
}

func (m *Manager) resolveEffectiveProxyURL(accountID string) string {
	if m.deps.Svc.Proxy == nil {
		return ""
	}
	spec := m.deps.Svc.Proxy.ResolveEffectiveForAccount(proto.PlatformID, accountID)
	switch spec.Mode {
	case "direct":
		return "direct"
	case "custom":
		return strings.TrimSpace(spec.RawURL())
	default:
		return ""
	}
}

func (m *Manager) writeCLIProxyConfigYAML(internalPort int, apiKey, mgmtKey, strategy, globalProxyURL string) (string, error) {
	root := m.store.RootDir()
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", err
	}
	authDir := filepath.ToSlash(authDirForRoot(root))
	yamlText := fmt.Sprintf(`config-version: 8
server:
  host: "127.0.0.1"
  port: %d
  commercial-mode: false
management:
  allow-remote: false
  secret-key: %q
  disable-control-panel: true
access:
  api-keys:
    - %q
requests:
  proxy-url: %q
routing:
  strategy: %q
  retry:
    request-retry: 3
    max-retry-interval: 20
oauth:
  auth-dir: %q
`, internalPort, mgmtKey, apiKey, globalProxyURL, strategy, authDir)
	cfgPath := filepath.Join(root, "cliproxy.config.yaml")
	if err := persistence.AtomicWriteFile(cfgPath, []byte(yamlText), 0o600); err != nil {
		return "", err
	}
	return cfgPath, nil
}

func (m *Manager) waitInternalReady(ctx context.Context, port int, mp *process.ManagedProcess) error {
	deadline := time.Now().Add(8 * time.Second)
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !mp.IsRunning() {
			return fmt.Errorf("CLIProxyAPI 启动后立即退出: %s", logging.RedactSecrets(mp.RecentLogs()))
		}
		conn, err := net.DialTimeout("tcp", addr, 250*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return nil
		}
		time.Sleep(150 * time.Millisecond)
	}
	return errors.New("等待 CLIProxyAPI 启动就绪超时")
}

func (m *Manager) appendProcessLogLine(line string) {
	clean := logging.RedactSecrets(strings.TrimSpace(line))
	if clean == "" {
		return
	}
	m.mu.Lock()
	m.procLogs = append(m.procLogs, clean)
	if len(m.procLogs) > maxRecentProcessLogLines {
		m.procLogs = append([]string(nil), m.procLogs[len(m.procLogs)-maxRecentProcessLogLines:]...)
	}
	m.mu.Unlock()
}

func (m *Manager) handleObservedRequest(rec RequestLogRecord) {
	if rec.AccountLabel != "" {
		m.mu.Lock()
		for fname, ref := range m.syncedAuthRefs {
			if strings.EqualFold(fname, rec.AccountLabel) || strings.EqualFold(ref.AccountLabel, rec.AccountLabel) {
				rec.AccountID = ref.AccountID
				rec.AccountLabel = ref.AccountLabel
				break
			}
		}
		m.mu.Unlock()
	}
	m.store.AppendLog(m.deps.Svc.Host, rec)
	m.emitUpdated()
}

func (m *Manager) pollLoop(ctx context.Context, internalPort int, mgmtKey string) {
	defer m.bgWG.Done()
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.pollManagementAuthFiles(ctx, internalPort, mgmtKey)
			m.syncBackRotatedTokens(ctx)
		}
	}
}

func (m *Manager) pollManagementAuthFiles(ctx context.Context, internalPort int, mgmtKey string) {
	url := fmt.Sprintf("http://127.0.0.1:%d/v0/management/auth-files", internalPort)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return
	}
	req.Header.Set("Authorization", "Bearer "+mgmtKey)
	resp, err := (&http.Client{Timeout: 3 * time.Second}).Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return
	}
	var payload struct {
		Files []struct {
			Name          string `json:"name"`
			Status        string `json:"status"`
			StatusMessage string `json:"status_message"`
			Unavailable   bool   `json:"unavailable"`
		} `json:"files"`
	}
	if json.Unmarshal(raw, &payload) != nil {
		return
	}
	next := make(map[string]mgmtAuthRuntime, len(payload.Files))
	m.mu.Lock()
	for _, f := range payload.Files {
		if ref, ok := m.syncedAuthRefs[f.Name]; ok {
			next[ref.AccountID] = mgmtAuthRuntime{
				StatusDetail: strings.TrimSpace(f.StatusMessage),
				Unavailable:  f.Unavailable || strings.EqualFold(f.Status, "error"),
			}
		}
	}
	m.mgmtRuntime = next
	m.mu.Unlock()
}

func (m *Manager) emitUpdated() {
	// 轻量防抖通知事件，前端收到后刷新反代快照；全局平台变更由调用方按需触发
	type broadcaster interface {
		Broadcast(topic string, payload any)
	}
	if b, ok := m.deps.Svc.Host.(broadcaster); ok {
		b.Broadcast("codex.revproxy.updated", map[string]any{
			"updatedAtMs": time.Now().UnixMilli(),
			"running":     m.IsRunning(),
			"activeMode":  m.IsActiveMode(),
		})
	}
}

func (m *Manager) notifyAllChanged() {
	m.emitUpdated()
	if m.deps.Svc.Events != nil {
		m.deps.Svc.Events.InvalidateReconcileCache()
		m.deps.Svc.Events.NotifyPlatformChanged("codex")
	}
}
