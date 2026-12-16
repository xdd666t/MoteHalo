package revproxy

import (
	"context"
	"errors"
	"fmt"
	"maps"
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
	"mote/backend/internal/feature/codex/revproxy/gateway"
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

	op             sync.Mutex
	meterError     string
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
	if (!cfg.ActiveMode && !cfg.Resume) || len(cfg.WhitelistAccountIDs) == 0 {
		return
	}
	m.mu.Lock()
	eng := m.inspectEngineLocked(cfg)
	m.mu.Unlock()
	if !eng.Installed {
		m.recordLastError("引擎缺失，请重新安装")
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
	if err := m.store.log.Close(); err != nil {
		m.appendProcessLogLine("关闭用量数据库失败: " + err.Error())
	}
}

// OnSwitchToNormalAccount 在普通账号写入成功后按其他客户端需求保留网关。
func (m *Manager) OnSwitchToNormalAccount(nextAccountID string) error {
	m.op.Lock()
	defer m.op.Unlock()
	cfg := m.store.GetConfig(m.deps.Svc.Host)
	resume := keepService(cfg) && m.IsRunning()
	_, err := m.store.MutateConfig(m.deps.Svc.Host, func(c *Config) error {
		c.ActiveMode = false
		c.Resume = resume
		if strings.TrimSpace(nextAccountID) != "" {
			c.LastNormalAccountID = strings.TrimSpace(nextAccountID)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if !resume {
		if err := m.stopProcessesOnly(); err != nil {
			m.recordLastError(err.Error())
		}
	}
	m.emitUpdated()
	return nil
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
	m.op.Lock()
	defer m.op.Unlock()
	prev := m.store.GetConfig(m.deps.Svc.Host)
	next, err := m.store.MutateConfig(m.deps.Svc.Host, func(c *Config) error {
		if in.Port != nil {
			if *in.Port < 1024 || *in.Port > 65535 {
				return errors.New("监听端口必须在 1024 - 65535 之间")
			}
			c.Port = *in.Port
		}
		if in.Options != nil {
			if err := in.Options.Validate(); err != nil {
				return err
			}
			c.Options = *in.Options
		}
		if in.RoutingStrategy != nil {
			if *in.RoutingStrategy != "weighted-round-robin" && *in.RoutingStrategy != StrategyFillFirst && *in.RoutingStrategy != StrategyRoundRobin {
				return errors.New("未知路由策略")
			}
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
	if m.IsRunning() && (needRestart || in.Options != nil) {
		if err := m.applyRestart(ctx, prev, next, in.Force); err != nil {
			return m.StatusSnapshot(ctx), err
		}
	}
	m.emitUpdated()
	return m.StatusSnapshot(ctx), nil
}

// UpdateWhitelist 更新白名单账号列表，运行中时即时热同步到 CLIProxyAPI auth-dir。
func (m *Manager) UpdateWhitelist(ctx context.Context, accountIDs []string) (StatusSnapshot, error) {
	m.op.Lock()
	defer m.op.Unlock()
	prev := m.store.GetConfig(m.deps.Svc.Host)
	next, err := m.store.MutateConfig(m.deps.Svc.Host, func(c *Config) error {
		c.WhitelistAccountIDs = append([]string(nil), accountIDs...)
		return nil
	})
	if err != nil {
		return m.StatusSnapshot(ctx), err
	}
	if m.IsRunning() {
		_, n, e := m.syncWhitelistAuthFiles(ctx, next)
		if e != nil || n == 0 {
			if e == nil {
				e = errors.New("运行期间至少保留一个可用账号")
			}
			restore := m.restoreConfig(prev)
			_, _, syncErr := m.syncWhitelistAuthFiles(context.WithoutCancel(ctx), prev)
			return m.StatusSnapshot(ctx), errors.Join(e, restore, syncErr)
		}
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

	internalPort, err := gateway.FreeLoopbackPort()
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

	if err := gateway.WaitInternalReady(ctx, internalPort, mp); err != nil {
		_ = mp.Stop(2 * time.Second)
		return err
	}

	if err := gateway.AwaitModels(ctx, internalPort, apiKey); err != nil {
		_ = mp.Stop(2 * time.Second)
		return err
	}
	upstream := fmt.Sprintf("http://127.0.0.1:%d", internalPort)
	obs, err := meter.StartObserver(cfg.Port, upstream, apiKey, m.deps.EstimateModelCost, m.handleObservedRequest)
	if err != nil {
		_ = mp.Stop(2 * time.Second)
		return err
	}

	obs.Watch(m.clientKeys(cfg), m.emitActivity)
	bgCtx, cancel := context.WithCancel(context.Background())
	m.mu.Lock()
	m.proc = mp
	m.obs = obs
	m.internalPort = internalPort
	m.startedAtMs = time.Now().UnixMilli()
	m.lastError = ""
	m.meterError = ""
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
	cfg := m.store.GetConfig(m.deps.Svc.Host)
	keys := []string{apiKey}
	for _, v := range m.clientKeys(cfg) {
		keys = append(keys, v)
	}
	m.mu.Lock()
	eng := m.inspectEngineLocked(cfg)
	m.mu.Unlock()
	advanced := supportsAdvanced(eng)
	if !advanced && strategy == "weighted-round-robin" {
		return "", errors.New("此引擎不支持加权轮询，请先升级")
	}
	yamlText := gateway.YAML(internalPort, keys, mgmtKey, strategy, globalProxyURL, authDir, cfg.Options, advanced)
	cfgPath := filepath.Join(root, "cliproxy.config.yaml")
	if err := persistence.AtomicWriteFile(cfgPath, []byte(yamlText), 0o600); err != nil {
		return "", err
	}
	return cfgPath, nil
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
		if ctx.Err() != nil {
			return
		}
		files = nil
	}
	indexes := make(map[string]string, len(files))
	next := make(map[string]mgmtAuthRuntime, len(files))
	m.mu.Lock()
	for _, f := range files {
		if ref, ok := m.syncedAuthRefs[f.Name]; ok {
			if f.Index != "" {
				indexes[f.Index] = f.Name
			}
			detail, until, cooling := f.Health()
			unavailable := f.Unavailable || cooling || detail == "需重新登录" || strings.EqualFold(f.Status, "error") || strings.EqualFold(f.Status, "disabled")
			next[ref.AccountID] = mgmtAuthRuntime{Cooling: cooling, CooldownUntil: until, StatusDetail: detail, Unavailable: unavailable, Unknown: !unavailable && !strings.EqualFold(f.Status, "active")}
		}
	}
	changed := !maps.Equal(m.mgmtRuntime, next)
	m.mgmtRuntime = next
	m.usageIndexes = indexes
	m.mu.Unlock()
	if changed {
		m.notifyAllChanged()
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
