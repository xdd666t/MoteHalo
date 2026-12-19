package runtime

import (
	"context"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/ai/automation"
	"motehalo/backend/internal/ai/fingerprint"
	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/instances"
	"motehalo/backend/internal/ai/oauth"
	"motehalo/backend/internal/ai/proxy"
	"motehalo/backend/internal/ai/runtime/accountdetail"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/store"
	"motehalo/backend/internal/ai/transfer"
	"motehalo/backend/internal/ai/tray"
	"motehalo/backend/internal/ai/usage"
	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/logging"
	"motehalo/backend/internal/core/persistence"
)

const reconcileCacheTTL = 8 * time.Second

type cachedClientState struct {
	status    spi.ClientStatus
	matchedID string
	at        time.Time
}

type reconcileFlightCall struct {
	done      chan struct{}
	status    spi.ClientStatus
	matchedID string
}

// ProbeAllProxiesTaskID 是“全部检测代理”的固定可终止任务标识（ai.cancelTask 传入）。
const ProbeAllProxiesTaskID = "probe_all_proxies"

// Runtime 是 AI 平台微内核运行时：聚合全部平台无关基础设施与动态注册的 spi.PlatformPlugin，严格遵循零平台硬编码。
type Runtime struct {
	Repo        *store.Repository
	Env         *hostenv.Env
	OAuth       *oauth.SessionManager
	Proxy       *proxy.Service
	Fingerprint *fingerprint.Service
	Instances   *instances.Service
	Transfer    *transfer.Service
	Automation  *automation.Coordinator
	Usage       *usage.Engine
	Tray        *tray.Service
	Tasks       hostenv.TaskRegistry

	mu             sync.RWMutex
	plugins        []spi.PlatformPlugin
	pluginByID     map[string]spi.PlatformPlugin
	reconcileCache map[string]cachedClientState

	reconcileFlightMu sync.Mutex
	reconcileFlight   map[string]*reconcileFlightCall
	fastOvCache       fastOverviewCache

	overviewDebounceMu sync.Mutex
	overviewTimer      *time.Timer

	silentRecoveryMu    sync.Mutex
	silentRecoveryTimer *time.Timer
	silentRecoveryScope string

	taskbarMu       sync.RWMutex
	taskbarObserver func(contract.TaskbarAIQuotaSnapshot)

	bgMu      sync.Mutex
	bgStarted bool
	bgClosed  bool
	bgCtx     context.Context
	bgCancel  context.CancelFunc
	bgWG      sync.WaitGroup
}

var (
	_ contract.TrayContributor           = (*Runtime)(nil)
	_ contract.TraceAwareTrayContributor = (*Runtime)(nil)
)

func NewRuntime(
	paths foundation.AppPaths,
	ps *persistence.Store,
	vault *persistence.SecretVault,
	logger *logging.Logger,
	onBroadcast func(topic string, payload any),
	plugins ...spi.PlatformPlugin,
) (*Runtime, error) {
	home, _ := os.UserHomeDir()
	appData, localApp := hostenv.ResolveOSUserDataDirs(home, false)
	return newRuntimeInternal(paths, ps, vault, logger, onBroadcast, home, appData, localApp, false, hostenv.OSCredentialStore{}, hostenv.OSClientLauncher{}, plugins)
}

// NewRuntimeWithHome 构造严格宿主机隔离的运行时，专供单测与沙盒验证使用。
func NewRuntimeWithHome(
	home string,
	paths foundation.AppPaths,
	ps *persistence.Store,
	vault *persistence.SecretVault,
	logger *logging.Logger,
	onBroadcast func(topic string, payload any),
	plugins ...spi.PlatformPlugin,
) (*Runtime, error) {
	appData, localApp := hostenv.ResolveOSUserDataDirs(home, true)
	return newRuntimeInternal(paths, ps, vault, logger, onBroadcast, home, appData, localApp, true, hostenv.NewMemoryCredentialStore(), hostenv.NoopClientLauncher{}, plugins)
}

func newRuntimeInternal(
	paths foundation.AppPaths,
	ps *persistence.Store,
	vault *persistence.SecretVault,
	logger *logging.Logger,
	onBroadcast func(topic string, payload any),
	home, appData, localApp string,
	isolated bool,
	credStore spi.CredentialStore,
	launcher spi.ClientLauncher,
	plugins []spi.PlatformPlugin,
) (*Runtime, error) {
	var catalog []spi.PlatformDescriptor
	for _, plugin := range plugins {
		if plugin != nil {
			catalog = append(catalog, plugin.Descriptor())
		}
	}
	repo, err := store.NewRepository(ps, logger, catalog...)
	if err != nil {
		return nil, err
	}
	bgCtx, bgCancel := context.WithCancel(context.Background())

	rt := &Runtime{
		Repo:            repo,
		pluginByID:      make(map[string]spi.PlatformPlugin),
		reconcileCache:  make(map[string]cachedClientState),
		reconcileFlight: make(map[string]*reconcileFlightCall),
		bgCtx:           bgCtx,
		bgCancel:        bgCancel,
	}

	env := &hostenv.Env{
		AppPaths:      paths,
		Home:          home,
		AppData:       appData,
		LocalApp:      localApp,
		Isolated:      isolated,
		CredStore:     credStore,
		ProcLauncher:  launcher,
		SecretVault:   vault,
		Log:           logger,
		OnBroadcast:   onBroadcast,
		RefreshFlight: hostenv.NewAccountRefreshFlight(),
		RiskGuard:     hostenv.NewRiskGuardState(),
	}
	pool := proxy.NewTransportPool()
	rt.Proxy = proxy.NewService(repo, env, pool, proxy.NewBridgeManager())
	env.Client = &http.Client{
		Timeout:   25 * time.Second,
		Transport: &proxy.AccountProxyRoundTripper{Fallback: http.DefaultTransport, Pool: pool},
	}
	rt.Env = env
	rt.OAuth = oauth.NewSessionManager(func(platform string) {
		if platform != "" {
			rt.BroadcastPlatform(platform)
		}
		rt.BroadcastOverview()
	})
	rt.Fingerprint = fingerprint.NewService(repo, func(platformID string) []string {
		if p, ok := rt.Plugin(platformID); ok {
			if ic := spi.ResolveCapabilities(p).Instances.Lifecycle; ic != nil {
				return ic.HostDataRoots()
			}
		}
		return nil
	})
	rt.Instances = instances.NewService(repo, env, rt.Proxy, rt.Fingerprint, rt)
	rt.Transfer = transfer.NewService(repo, env, rt, bgCtx, &rt.bgWG)
	rt.Automation = automation.NewCoordinator(repo, env, rt, bgCtx, &rt.bgWG)
	rt.Usage = usage.NewEngine(repo, env, rt)
	rt.Tray = tray.NewService(repo, rt)

	rt.RegisterPlugins(plugins...)
	return rt, nil
}

// SetOAuthWebViewHost 注入内置隔离 OAuth 拦截窗口宿主端口（由桌面壳在启动时装配，可为空）。
func (r *Runtime) SetOAuthWebViewHost(host contract.OAuthWebViewHost) {
	if r != nil && r.Env != nil {
		r.Env.SetOAuthWebViewHost(host)
	}
}

// RegisterPlugins 按 Descriptor().Order 注册并初始化所有 AI 平台插件。
func (r *Runtime) RegisterPlugins(plugins ...spi.PlatformPlugin) {
	r.mu.Lock()
	for _, p := range plugins {
		if p == nil {
			continue
		}
		id := strings.ToLower(strings.TrimSpace(p.Descriptor().ID))
		if id == "" {
			continue
		}
		if _, dup := r.pluginByID[id]; dup {
			continue
		}
		r.pluginByID[id] = p
		r.plugins = append(r.plugins, p)
	}
	sort.SliceStable(r.plugins, func(i, j int) bool {
		oi, oj := r.plugins[i].Descriptor().Order, r.plugins[j].Descriptor().Order
		if oi != oj {
			return oi < oj
		}
		return r.plugins[i].Descriptor().ID < r.plugins[j].Descriptor().ID
	})
	registered := append([]spi.PlatformPlugin(nil), r.plugins...)
	r.mu.Unlock()

	for _, p := range registered {
		id := strings.ToLower(strings.TrimSpace(p.Descriptor().ID))
		p.Init(spi.RuntimeServices{
			Store:        r.Repo.ForPlatform(id),
			Host:         r.Env,
			OAuth:        r.OAuth,
			Proxy:        r.Proxy,
			SwitchSafety: r.Automation.Safety,
			Events:       r,
			Peers:        r,
		})
		r.bootstrapUsageTimelineForPlugin(p)
		accountdetail.SeedPlatformBaselines(context.Background(), r.Repo, p)
	}
}

func (r *Runtime) bootstrapUsageTimelineForPlugin(p spi.PlatformPlugin) {
	if r == nil || r.Usage == nil || r.Usage.Timeline == nil || r.Repo == nil {
		return
	}
	uc := spi.ResolveCapabilities(p).Usage.Core
	ok := uc != nil
	if !ok {
		return
	}
	ctx := context.Background()
	plat := strings.ToLower(strings.TrimSpace(p.Descriptor().ID))
	accs, err := r.Repo.ListAccounts(ctx, plat)
	if err != nil {
		return
	}
	accByID := make(map[string]spi.StoredAccount, len(accs))
	scopes := make(map[string]*usage.ScopeBootstrap)
	getScope := func(sc, part string) *usage.ScopeBootstrap {
		if sb := scopes[sc]; sb != nil {
			return sb
		}
		sb := &usage.ScopeBootstrap{Partition: part, AccountKeys: make(map[string]bool)}
		scopes[sc] = sb
		return sb
	}
	activeID := r.Repo.GetActiveAccountID(ctx, plat)
	for _, a := range accs {
		accByID[a.ID] = a
		part := resolveAccountTimelinePartition(p, a)
		sc := spi.UsageTimelineScope(plat, part)
		sb := getScope(sc, part)
		sb.KnownCount++
		key := strings.ToLower(strings.TrimSpace(uc.UsageAccountKey(a)))
		if key != "" {
			sb.AccountKeys[key] = true
		}
		if a.ID == activeID {
			sb.ActiveKey = key
		}
	}
	history, _ := r.Repo.ListSwitchHistory(ctx, plat)
	for _, h := range history {
		if h.CreatedAt <= 0 {
			continue
		}
		sc, part, key := plat, "", strings.ToLower(strings.TrimSpace(h.AccountLabel))
		if a, exists := accByID[h.AccountID]; exists {
			part = resolveAccountTimelinePartition(p, a)
			sc = spi.UsageTimelineScope(plat, part)
			key = uc.UsageAccountKey(a)
		}
		if key != "" {
			sb := getScope(sc, part)
			sb.History = append(sb.History, usage.TimelineEntry{AccountKey: key, SinceMs: h.CreatedAt})
		}
	}
	if len(scopes) == 0 {
		getScope(plat, "")
	}
	platIsPart := false
	for _, spec := range p.Descriptor().Partitions {
		if strings.EqualFold(strings.TrimSpace(spec.Key), plat) {
			platIsPart = true
			break
		}
	}
	r.Usage.Timeline.BootstrapPlatform(plat, platIsPart, scopes)
}

func (r *Runtime) StartBackground() {
	if r == nil {
		return
	}
	r.bgMu.Lock()
	if r.bgClosed {
		r.bgMu.Unlock()
		return
	}
	r.bgStarted = true
	r.bgMu.Unlock()
	r.Automation.StartAll()
	r.Transfer.StartAutoBackupLoop()
	r.ScheduleSilentUsageRecovery("all", 1500*time.Millisecond)
	for _, plugin := range r.AllPlugins() {
		if lc := spi.ResolveCapabilities(plugin).Meta.Lifecycle; lc != nil {
			r.spawnBg(lc.OnRuntimeStart)
		}
	}
}

func (r *Runtime) Close() { r.CloseWithContext(context.Background()) }

// CloseWithContext 取消全部 AI 后台循环、关闭代理池与本地代理桥，并在 ctx 期限内有界等待后台协程退出。
func (r *Runtime) CloseWithContext(ctx context.Context) {
	if r == nil {
		return
	}
	r.overviewDebounceMu.Lock()
	if r.overviewTimer != nil {
		r.overviewTimer.Stop()
		r.overviewTimer = nil
	}
	r.overviewDebounceMu.Unlock()
	r.stopSilentUsageRecoveryTimer()
	r.bgMu.Lock()
	r.bgClosed = true
	cancel := r.bgCancel
	r.bgMu.Unlock()
	if cancel != nil {
		cancel()
	}
	if r.Proxy != nil {
		r.Proxy.InvalidatePool()
		if r.Proxy.Bridges != nil {
			r.Proxy.Bridges.StopAll()
		}
	}
	done := make(chan struct{})
	go func() { r.bgWG.Wait(); close(done) }()
	if ctx == nil {
		<-done
	} else {
		select {
		case <-done:
		case <-ctx.Done():
		}
	}
	if r.Automation != nil && r.Automation.Safety != nil {
		r.Automation.Safety.WaitPending()
	}
	for _, plugin := range r.AllPlugins() {
		caps := spi.ResolveCapabilities(plugin)
		if caps.Meta.Lifecycle != nil {
			caps.Meta.Lifecycle.OnRuntimeClose()
		}
		if caps.Usage.Calibration != nil {
			caps.Usage.Calibration.FlushUsageCalibration()
		}
	}
	if r.Usage != nil {
		r.Usage.Close()
	}
	if r.Repo != nil {
		_ = r.Repo.Close()
	}
}

func (r *Runtime) spawnBg(fn func(ctx context.Context)) {
	if r == nil || fn == nil {
		return
	}
	r.bgMu.Lock()
	if r.bgClosed || r.bgCtx == nil {
		r.bgMu.Unlock()
		return
	}
	ctx := r.bgCtx
	r.bgWG.Add(1)
	r.bgMu.Unlock()
	go func() {
		defer r.bgWG.Done()
		fn(ctx)
	}()
}

func (r *Runtime) AllPlugins() []spi.PlatformPlugin {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]spi.PlatformPlugin(nil), r.plugins...)
}

func (r *Runtime) Plugin(platformID string) (spi.PlatformPlugin, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.pluginByID[strings.ToLower(strings.TrimSpace(platformID))]
	return p, ok
}

// --- spi.EventServices / instances.PluginResolver 实现 ---

func (r *Runtime) NotifyChanged(platformID string) { r.NotifyPlatformChanged(platformID) }
func (r *Runtime) TriggerRefreshAccount(ctx context.Context, platformID, accountID string, force bool) error {
	return r.RefreshAccount(ctx, platformID, accountID, force)
}

func (r *Runtime) QuotaStrategiesRestored(ctx context.Context) {
	r.Automation.WakeAll()
	r.Automation.RecomputeLiveQuota(ctx)
	for _, plugin := range r.AllPlugins() {
		r.BroadcastUsageUpdated(plugin.Descriptor().ID)
	}
}

func (r *Runtime) NotifyPlatformChanged(platformID string) {
	r.BroadcastPlatform(platformID)
	r.ScheduleOverviewBroadcast()
	r.ScheduleSilentUsageRecovery(platformID, 800*time.Millisecond)
}

// ScheduleOverviewBroadcast 将短时间内连续触发的全局总览广播合并为 1 次异步推送，避免同步阻塞写操作 RPC。
func (r *Runtime) ScheduleOverviewBroadcast() {
	if r == nil {
		return
	}
	r.bgMu.Lock()
	closed := r.bgClosed
	r.bgMu.Unlock()
	if closed {
		return
	}
	r.overviewDebounceMu.Lock()
	if r.overviewTimer != nil {
		r.overviewTimer.Reset(100 * time.Millisecond)
		r.overviewDebounceMu.Unlock()
		return
	}
	r.overviewTimer = time.AfterFunc(100*time.Millisecond, func() {
		r.overviewDebounceMu.Lock()
		r.overviewTimer = nil
		r.overviewDebounceMu.Unlock()
		r.spawnBg(func(ctx context.Context) {
			if ctx.Err() != nil {
				return
			}
			r.BroadcastOverview()
		})
	})
	r.overviewDebounceMu.Unlock()
}

// NotifyAndReturnPlatformSnapshot 单次构建平台快照并广播，同时异步防抖触发全局总览刷新，消灭双次快照构建。
func (r *Runtime) NotifyAndReturnPlatformSnapshot(ctx context.Context, platformID string) (spi.PlatformSnapshot, error) {
	snap, err := r.BuildPlatformSnapshot(ctx, platformID)
	if err != nil {
		return spi.PlatformSnapshot{}, err
	}
	if r.Env != nil {
		r.Env.Broadcast("ai.platform.updated", snap)
	}
	r.ScheduleOverviewBroadcast()
	r.ScheduleSilentUsageRecovery(platformID, 800*time.Millisecond)
	return snap, nil
}

func (r *Runtime) InvalidateReconcileCache() {
	r.mu.Lock()
	r.reconcileCache = make(map[string]cachedClientState)
	r.mu.Unlock()
	r.fastOvCache.bumpReconcile()
	hostenv.InvalidateDesktopAppCache()
}

// WithAccountProxy 供后台调度器（如 TokenKeeper）在执行平台请求前绑定账号专属代理。
func (r *Runtime) WithAccountProxy(ctx context.Context, platformID, accountID string) context.Context {
	if r == nil || r.Proxy == nil {
		return ctx
	}
	return r.Proxy.WithAccountProxy(ctx, platformID, accountID)
}

func (r *Runtime) BackgroundContext() context.Context { return r.bgCtx }
func (r *Runtime) BackgroundWG() *sync.WaitGroup      { return &r.bgWG }

// RegisterCancelableTask 实现 spi.EventServices：派生可由 ai.cancelTask 终止的子上下文。
func (r *Runtime) RegisterCancelableTask(parent context.Context, taskID string) (context.Context, func()) {
	return r.Tasks.Register(parent, taskID)
}

// CancelTask 终止任意类型的可终止后台任务（批量刷新 / 签到 / 代理检测 / 用量扫描）。
func (r *Runtime) CancelTask(taskID string) bool {
	cancelled := r.Automation.CancelRefresh(taskID)
	if r.Tasks.Cancel(taskID) {
		cancelled = true
	}
	if r.Usage != nil && r.Usage.CancelTask(taskID) {
		cancelled = true
	}
	return cancelled
}

var _ spi.PeerAccountCatalog = (*Runtime)(nil)

func (r *Runtime) ListPlatformAccounts(ctx context.Context, platformID string) ([]spi.StoredAccount, error) {
	if r == nil || r.Repo == nil { return nil, nil }
	return r.Repo.ListAccounts(ctx, strings.ToLower(strings.TrimSpace(platformID)))
}
func (r *Runtime) GetPlatformAccount(ctx context.Context, platformID, accountID string) (spi.StoredAccount, bool, error) {
	if r == nil || r.Repo == nil { return spi.StoredAccount{}, false, nil }
	return r.Repo.GetAccount(ctx, strings.ToLower(strings.TrimSpace(platformID)), strings.TrimSpace(accountID))
}
func (r *Runtime) ProjectPlatformAccount(platformID string, acc spi.StoredAccount, nowMs int64) (spi.AccountProjection, bool) {
	p, ok := r.Plugin(platformID)
	if !ok || p == nil { return spi.AccountProjection{}, false }
	return p.ProjectAccount(acc, nowMs), true
}
