package revproxy

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/logging"
	"mote/backend/internal/core/persistence"
	"mote/backend/internal/core/process"
	"mote/backend/internal/feature/codex/proto"
	"mote/backend/internal/feature/codex/revproxy/meter"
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
	obs            *meter.Observer
	internalPort   int
	startedAtMs    int64
	lastError      string
	engineState    EngineInfo
	syncedAuthRefs map[string]syncedAuthRef
	mgmtRuntime    map[string]mgmtAuthRuntime
	usageIndexes   map[string]string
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
		if in.BoundOAuthAccountID != nil {
			c.BoundOAuthAccountID = strings.TrimSpace(*in.BoundOAuthAccountID)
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
			boundPL, boundCreds, boundLabel, _ := m.resolveBoundOAuthForApply(ctx, next.BoundOAuthAccountID)
			_, _ = m.deps.ApplyProxyConfigToCodex(ctx, ApplyProxyRequest{
				BaseURL:           m.BaseURL(),
				APIKey:            m.PlainAPIKey(),
				BoundOAuthPayload: boundPL,
				BoundOAuthCreds:   boundCreds,
				BoundOAuthLabel:   boundLabel,
				AutoRestart:       false,
				SyncWSL:           next.SyncWSL,
			})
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
	obs, err := meter.StartObserver(cfg.Port, upstream, apiKey, m.deps.EstimateModelCost, m.handleObservedRequest)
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
	m.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	m.bgWG.Wait()
	m.mu.Lock()
	m.mgmtRuntime = make(map[string]mgmtAuthRuntime)
	m.usageIndexes = nil
	m.mu.Unlock()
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
observability:
  usage:
    usage-statistics-enabled: true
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

func (m *Manager) MergeUsage(events []spi.UsageEvent, manual map[string]string) []spi.UsageEvent {
	return m.store.log.MergeEvents(events, manual)
}

func (m *Manager) handleObservedRequest(rec RequestLogRecord) {
	m.attribute(&rec, "", "", rec.AccountLabel)
	m.commitUsage([]RequestLogRecord{rec}, false)
}

// 路由以引擎文件名或索引为准；仅当标签唯一时才用邮箱匹配。未知来源不落盘。
func (m *Manager) attribute(rec *RequestLogRecord, file, index, source string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec.AccountLabel = ""
	ref, found := m.syncedAuthRefs[file]
	if !found && index != "" {
		ref, found = m.syncedAuthRefs[m.usageIndexes[index]]
	}
	if !found && source != "" {
		for name, candidate := range m.syncedAuthRefs {
			if !strings.EqualFold(name, source) && !strings.EqualFold(candidate.AccountLabel, source) {
				continue
			}
			if found {
				return
			}
			ref, found = candidate, true
		}
	}
	if found {
		rec.AccountID, rec.AccountLabel = ref.AccountID, ref.AccountLabel
	}
}

func (m *Manager) commitUsage(records []RequestLogRecord, engine bool) {
	changed, err := m.store.log.Merge(records, engine)
	if err != nil {
		m.appendProcessLogLine("保存反代用量失败: " + err.Error())
		return
	}
	if !changed {
		return
	}
	m.usageChanged()
}

func (m *Manager) usageChanged() {
	if m.deps.InvalidateUsage != nil {
		m.deps.InvalidateUsage()
	}
	m.emitUpdated()
	if m.deps.Svc.Events != nil {
		m.deps.Svc.Events.BroadcastUsageUpdated(proto.PlatformID)
	}
}

func (m *Manager) pollUsage(ctx context.Context, port int, key string) {
	items, err := meter.PopUsage(ctx, port, key)
	if err != nil {
		if ctx.Err() == nil {
			m.appendProcessLogLine("读取引擎用量失败: " + err.Error())
		}
		return
	}
	records := make([]RequestLogRecord, 0, len(items))
	for _, item := range items {
		rec, ok := item.Record(m.deps.EstimateModelCost)
		if !ok {
			continue
		}
		m.attribute(&rec, item.AuthID, item.AuthIndex, item.Source)
		records = append(records, rec)
	}
	if len(records) > 0 {
		m.commitUsage(records, true)
	}
}

func (m *Manager) pollLoop(ctx context.Context, internalPort int, mgmtKey string) {
	defer m.bgWG.Done()
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	usageTick := time.NewTicker(2 * time.Second)
	defer usageTick.Stop()
	day := time.Now().YearDay()
	m.pollManagementAuthFiles(ctx, internalPort, mgmtKey)
	for {
		select {
		case <-ctx.Done():
			// 停机前消费最后一批已结束的长连接轮次。
			drain, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
			m.pollUsage(drain, internalPort, mgmtKey)
			cancel()
			return
		case <-usageTick.C:
			m.pollUsage(ctx, internalPort, mgmtKey)
		case now := <-ticker.C:
			if now.YearDay() != day {
				day = now.YearDay()
				m.emitUpdated()
			}
			m.pollManagementAuthFiles(ctx, internalPort, mgmtKey)
			m.syncBackRotatedTokens(ctx)
		}
	}
}

func (m *Manager) pollManagementAuthFiles(ctx context.Context, internalPort int, mgmtKey string) {
	files, err := meter.FetchAuthFiles(ctx, internalPort, mgmtKey)
	if err != nil {
		return
	}
	indexes := make(map[string]string, len(files))
	next := make(map[string]mgmtAuthRuntime, len(files))
	m.mu.Lock()
	for _, f := range files {
		if ref, ok := m.syncedAuthRefs[f.Name]; ok {
			if f.Index != "" {
				indexes[f.Index] = f.Name
			}
			next[ref.AccountID] = mgmtAuthRuntime{
				StatusDetail: strings.TrimSpace(f.StatusMessage),
				Unavailable:  f.Unavailable || strings.EqualFold(f.Status, "error"),
			}
		}
	}
	changed := !maps.Equal(m.mgmtRuntime, next)
	m.mgmtRuntime = next
	m.usageIndexes = indexes
	m.mu.Unlock()
	if changed {
		m.emitUpdated()
	}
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
