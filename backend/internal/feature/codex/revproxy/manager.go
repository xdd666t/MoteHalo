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

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/logging"
	"motehalo/backend/internal/core/persistence"
	"motehalo/backend/internal/core/process"
	_ "motehalo/backend/internal/feature/codex/locales"
	"motehalo/backend/internal/feature/codex/proto"
	"motehalo/backend/internal/feature/codex/revproxy/gateway"
	"motehalo/backend/internal/feature/codex/revproxy/meter"
	"motehalo/backend/internal/feature/codex/revproxy/policy"
	"motehalo/backend/internal/feature/codex/revproxy/probe"
)

const (
	maxRecentProcessLogLines = 80
	pollInterval             = 12 * time.Second
)

// Manager 统一管理 Codex 平台 CLIProxyAPI Sidecar 进程、观测回环网关、白名单同步与实时指标。
type Manager struct {
	deps     Deps
	store    *revproxyStore
	guard    *policy.Guard
	watchdog *gateway.WatchdogTracker

	op             sync.Mutex
	meterError     string
	mu             sync.Mutex
	stopping       bool
	proc           *process.ManagedProcess
	obs            *meter.Observer
	internalPort   int
	startedAtMs    int64
	lastError      string
	engineState    EngineInfo
	syncedAuthRefs map[string]syncedAuthRef
	mgmtRuntime    map[string]mgmtAuthRuntime
	probeCache     map[string]probe.AccountProbeResult
	usageIndexes   map[string]string
	procLogs       []string
	lastHotSync    time.Time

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
		guard:          policy.NewGuard(),
		watchdog:       gateway.NewWatchdogTracker(),
		syncedAuthRefs: make(map[string]syncedAuthRef),
		mgmtRuntime:    make(map[string]mgmtAuthRuntime),
		probeCache:     make(map[string]probe.AccountProbeResult),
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

// AutoRestoreOnStart 在 MoteHalo 冷启动时恢复上次激活的反代进程（若引擎与号池就绪）。
func (m *Manager) AutoRestoreOnStart(ctx context.Context) {
	cfg := m.store.GetConfig(m.deps.Svc.Host)
	if (!cfg.ActiveMode && !cfg.Resume) || (cfg.PoolPolicy.Mode != "auto" && len(cfg.WhitelistAccountIDs) == 0) {
		return
	}
	m.mu.Lock()
	eng := m.inspectEngineLocked(cfg)
	m.mu.Unlock()
	if !eng.Installed {
		m.recordLastError(i18n.T("codex.mgrEngineMissing"))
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
		m.appendProcessLogLine(i18n.T("codex.mgrCloseUsageDBFailed", err.Error()))
	}
}

// OnSwitchToNormalAccount 在普通账号写入成功后按其他客户端需求保留网关。
func (m *Manager) OnSwitchToNormalAccount(nextAccountID string) error {
	m.op.Lock()
	defer m.op.Unlock()
	cfg := m.store.GetConfig(m.deps.Svc.Host)
	resume := keepService(cfg) && m.IsRunning()
	next, err := m.store.MutateConfig(m.deps.Svc.Host, func(c *Config) error {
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
	if resume {
		_, _, _ = m.syncWhitelistAuthFiles(context.Background(), next)
	} else if err := m.stopProcessesOnly(); err != nil {
		m.recordLastError(err.Error())
	}
	m.emitUpdated()
	return nil
}

// SyncPoolAuthFiles 在反代运行中按最新本机凭据归属热同步号池文件。
func (m *Manager) SyncPoolAuthFiles(ctx context.Context) {
	if !m.IsRunning() {
		return
	}
	_, _, _ = m.syncWhitelistAuthFiles(ctx, m.store.GetConfig(m.deps.Svc.Host))
}

// OpenCodex 直接拉起本机 Codex 客户端。
func (m *Manager) OpenCodex(ctx context.Context) error {
	if m.deps.LaunchCodexClient == nil {
		return errors.New(i18n.T("codex.mgrNoLaunchCap"))
	}
	return m.deps.LaunchCodexClient(ctx)
}

// UpdateConfig 更新端口、路由策略、配额保护、模型改写、自动号池或重生成本地 API Key。
func (m *Manager) UpdateConfig(ctx context.Context, in UpdateConfigInput) (StatusSnapshot, error) {
	m.op.Lock()
	defer m.op.Unlock()
	prev := m.store.GetConfig(m.deps.Svc.Host)
	next, err := m.mutateConfigInput(in)
	if err != nil {
		return m.StatusSnapshot(ctx), err
	}
	m.refreshPolicyGuard(next)
	if m.IsRunning() {
		if err := m.applyLiveConfigChange(ctx, prev, next, in); err != nil {
			return m.StatusSnapshot(ctx), err
		}
	}
	m.emitUpdated()
	return m.StatusSnapshot(ctx), nil
}

func (m *Manager) mutateConfigInput(in UpdateConfigInput) (Config, error) {
	return m.store.MutateConfig(m.deps.Svc.Host, func(c *Config) error {
		if in.Port != nil {
			if *in.Port < 1024 || *in.Port > 65535 {
				return errors.New(i18n.T("codex.mgrPortRange"))
			}
			c.Port = *in.Port
		}
		if in.Options != nil {
			if err := in.Options.Validate(); err != nil {
				return err
			}
			c.Options = *in.Options
		}
		if in.PoolPolicy != nil {
			c.PoolPolicy = gateway.NormalizePoolPolicy(*in.PoolPolicy)
		}
		if in.RoutingStrategy != nil {
			if *in.RoutingStrategy != "weighted-round-robin" && *in.RoutingStrategy != StrategyFillFirst && *in.RoutingStrategy != StrategyRoundRobin {
				return errors.New(i18n.T("codex.mgrUnknownStrategy"))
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
			c.APIKeySealed = sealWithHost(m.deps.Svc.Host, generateRandomSecret("sk-motehalo-codex-", 20))
		}
		return nil
	})
}

func (m *Manager) applyLiveConfigChange(ctx context.Context, prev, next Config, in UpdateConfigInput) error {
	needEngineReload := prev.Port != next.Port ||
		prev.RoutingStrategy != next.RoutingStrategy ||
		prev.CustomBinaryPath != next.CustomBinaryPath ||
		in.RegenerateAPIKey ||
		yamlOptionsChanged(prev.Options, next.Options)
	if needEngineReload {
		return m.applyRestart(ctx, prev, next, in.Force)
	}
	if in.PoolPolicy != nil || authOptionsChanged(prev.Options, next.Options) {
		_, n, err := m.syncWhitelistAuthFiles(ctx, next)
		if err != nil || n == 0 {
			if err == nil {
				err = errors.New(i18n.T("codex.mgrKeepOneAccount"))
			}
			restore := m.restoreConfig(prev)
			m.refreshPolicyGuard(prev)
			_, _, syncErr := m.syncWhitelistAuthFiles(context.WithoutCancel(ctx), prev)
			return errors.Join(err, restore, syncErr)
		}
	}
	return nil
}

func yamlOptionsChanged(a, b gateway.Options) bool {
	return a.Affinity != b.Affinity || a.Minutes != b.Minutes || a.Inherit != b.Inherit ||
		a.Retries != b.Retries || a.Wait != b.Wait || a.SSE != b.SSE || a.KeepAlive != b.KeepAlive || a.TLS != b.TLS
}

func authOptionsChanged(a, b gateway.Options) bool {
	return a.QuotaAware != b.QuotaAware || a.LowQuotaThreshold != b.LowQuotaThreshold ||
		a.HardProtectLowQuota != b.HardProtectLowQuota || a.UpstreamWebSockets != b.UpstreamWebSockets ||
		!maps.Equal(a.Weights, b.Weights) || !maps.Equal(a.Priorities, b.Priorities)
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
				e = errors.New(i18n.T("codex.mgrKeepOneAccount"))
			}
			restore := m.restoreConfig(prev)
			_, _, syncErr := m.syncWhitelistAuthFiles(context.WithoutCancel(ctx), prev)
			return m.StatusSnapshot(ctx), errors.Join(e, restore, syncErr)
		}
	}
	m.notifyAllChanged()
	return m.StatusSnapshot(ctx), nil
}

// startRuntimeLockedWrap 优先采用蓝绿热切：外部 Observer 端口不变时零断流替换内部 CLIProxyAPI 引擎。
func (m *Manager) startRuntimeLockedWrap(ctx context.Context) error {
	return m.startRuntimeLocked(ctx, false)
}

func (m *Manager) startRuntimeLocked(ctx context.Context, activatingBound bool) error {
	cfg := m.store.GetConfig(m.deps.Svc.Host)
	m.mu.Lock()
	eng := m.inspectEngineLocked(cfg)
	prevObs, prevProc, prevCancel := m.obs, m.proc, m.bgCancel
	m.mu.Unlock()
	if !eng.Installed {
		return errors.New(i18n.T("codex.mgrBinNotReady"))
	}
	if _, count, err := m.syncWhitelistAuthFilesWithOptions(ctx, cfg, activatingBound); err != nil {
		return fmt.Errorf("%s: %w", i18n.T("codex.mgrSyncPoolFailed"), err)
	} else if count == 0 {
		return errors.New(i18n.T("codex.mgrNoHealthyOAuthInPool"))
	}

	apiKey := openWithHost(m.deps.Svc.Host, cfg.APIKeySealed)
	mgmtKey := openWithHost(m.deps.Svc.Host, cfg.MgmtKeySealed)
	mp, internalPort, err := m.spawnInternalEngine(ctx, cfg, eng.BinaryPath, apiKey, mgmtKey)
	if err != nil {
		return err
	}
	obs, reuseObs, err := m.attachOrSwapObserver(cfg, prevObs, internalPort, apiKey)
	if err != nil {
		_ = mp.Stop(2 * time.Second)
		return err
	}

	bgCtx, cancel := context.WithCancel(context.Background())
	m.mu.Lock()
	m.stopping, m.proc, m.obs, m.internalPort = false, mp, obs, internalPort
	if !reuseObs || m.startedAtMs == 0 {
		m.startedAtMs = time.Now().UnixMilli()
	}
	m.lastError, m.meterError, m.bgCancel = "", "", cancel
	m.mu.Unlock()
	m.watchdog.ResetCircuit()

	if prevCancel != nil {
		prevCancel()
		m.bgWG.Wait()
	}
	if prevProc != nil && prevProc != mp {
		go func(old *process.ManagedProcess) { _ = old.Stop(3 * time.Second) }(prevProc)
	}
	m.bgWG.Add(1)
	go m.pollLoop(bgCtx, internalPort, mgmtKey)
	return nil
}

func (m *Manager) spawnInternalEngine(ctx context.Context, cfg Config, binPath, apiKey, mgmtKey string) (*process.ManagedProcess, int, error) {
	internalPort, err := gateway.FreeLoopbackPort()
	if err != nil {
		return nil, 0, fmt.Errorf("%s: %w", i18n.T("codex.mgrAllocLoopbackFailed"), err)
	}
	cfgPath, err := m.writeCLIProxyConfigYAML(internalPort, apiKey, mgmtKey, cfg.RoutingStrategy, m.resolveEffectiveProxyURL(""))
	if err != nil {
		return nil, 0, fmt.Errorf("%s: %w", i18n.T("codex.mgrGenConfigFailed"), err)
	}
	var mp *process.ManagedProcess
	mp, err = process.StartProcess(process.StartOptions{
		Name: "codex-cliproxyapi", Executable: binPath, Args: []string{"--config", cfgPath},
		WorkDir: m.store.RootDir(), OnLine: m.appendProcessLogLine,
		OnExit: func(code int, exitErr error) { m.handleProcessExit(mp, code, exitErr) },
	})
	if err != nil {
		return nil, 0, fmt.Errorf("%s: %w", i18n.T("codex.mgrStartEngineFailed"), err)
	}
	if err := gateway.WaitInternalReady(ctx, internalPort, mp); err != nil {
		_ = mp.Stop(2 * time.Second)
		return nil, 0, err
	}
	if err := gateway.AwaitModels(ctx, internalPort, apiKey); err != nil {
		_ = mp.Stop(2 * time.Second)
		return nil, 0, err
	}
	return mp, internalPort, nil
}

func (m *Manager) attachOrSwapObserver(cfg Config, prevObs *meter.Observer, internalPort int, apiKey string) (*meter.Observer, bool, error) {
	upstream := fmt.Sprintf("http://127.0.0.1:%d", internalPort)
	m.refreshPolicyGuard(cfg)
	if prevObs != nil && prevObs.Port() == cfg.Port {
		if err := prevObs.SwapUpstream(upstream); err != nil {
			return nil, false, err
		}
		m.watchdog.RecordBlueGreenReload()
		prevObs.Watch(m.clientKeys(cfg), m.emitActivity)
		return prevObs, true, nil
	}
	m.seedGuardSpend()
	if prevObs != nil {
		shCtx, shCancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = prevObs.Close(shCtx)
		shCancel()
	}
	obs, err := meter.StartObserver(cfg.Port, upstream, apiKey, m.deps.EstimateModelCost, m.handleObservedRequest)
	if err != nil {
		return nil, false, err
	}
	obs.SetPolicy(m.guard)
	obs.Watch(m.clientKeys(cfg), m.emitActivity)
	return obs, false, nil
}

func (m *Manager) stopProcessesOnly() error {
	m.mu.Lock()
	m.stopping = true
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
	apiKey, mgmtKey, err := gateway.ValidateEngineKeys(apiKey, mgmtKey)
	if err != nil {
		return "", err
	}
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
		return "", errors.New(i18n.T("codex.mgrWeightedUnsupported"))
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

func (m *Manager) MergeUsage(events []spi.UsageEvent, manual map[string]string, resolveKey func(accountID, accountLabel string) string) []spi.UsageEvent {
	return m.store.log.MergeEvents(events, manual, resolveKey)
}

func (m *Manager) handleObservedRequest(rec RequestLogRecord) {
	m.attribute(&rec, "", "", rec.AccountLabel)
	m.commitUsage([]RequestLogRecord{rec}, false)
}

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
		m.appendProcessLogLine(i18n.T("codex.mgrSaveUsageFailed", err.Error()))
		return
	}
	if !changed {
		return
	}
	now := time.Now()
	for _, r := range records {
		if r.Outcome == "ok" && r.ClientID != "" {
			m.guard.RecordUsage(r.ClientID, r.TotalTokens, r.EstimatedCostUSD, now)
		}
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

func (m *Manager) emitUpdated() {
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
