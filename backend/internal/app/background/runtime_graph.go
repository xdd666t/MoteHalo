package background

import (
	"context"
	"fmt"
	"io/fs"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	airuntime "motehalo/backend/internal/ai/runtime"
	"motehalo/backend/internal/app/desktopipc"
	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/foundation"
	netutil "motehalo/backend/internal/core/http"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/logging"
	"motehalo/backend/internal/core/persistence"
	"motehalo/backend/internal/core/platform"
	"motehalo/backend/internal/feature/freebies"
	"motehalo/backend/internal/feature/settings"
	"motehalo/backend/internal/feature/systools"
	"motehalo/backend/internal/feature/updater"
	"motehalo/backend/internal/feature/webdav"
)

type WindowHost interface {
	OpenWindow(targetURL string) error
	MinimizeWindow() error
	MaximizeWindow() error
	CloseWindow() error
	UnloadWindowToBackground() error
	IsWindowAttached() bool
	IsWindowMaximized() bool
}

type Config struct {
	CustomDataRoot        string
	ListenAddr            string
	SessionToken          string
	RequireToken          bool
	StaticFS              fs.FS
	WindowHost            WindowHost
	TaskbarMonitorHost    contract.TaskbarMonitorHost
	TaskbarPopoverHost    contract.TaskbarPopoverHost
	FileUnlockerHost      contract.FileUnlockerWindowHost
	ServiceWindowHost     contract.PlatformUsageWindowHost
	UsageWindowHost       contract.PlatformUsageWindowHost
	OAuthWebViewHost      contract.OAuthWebViewHost
	DesktopUpdateProvider contract.DesktopUpdateProvider
	OnTrayUpdated         func(contract.TrayContribution)
	OnRequestQuit         func()
}

// RuntimeGraph 是 MoteHalo 后端唯一组合根，持有全部核心原语与各业务模块无头运行时。
type RuntimeGraph struct {
	Paths              foundation.AppPaths
	Store              *persistence.Store
	Vault              *persistence.SecretVault
	Logger             *logging.Logger
	HTTPClient         *netutil.Client
	SettingsRuntime    *settings.Runtime
	UpdaterRuntime     *updater.Runtime
	AIRuntime          *airuntime.Runtime
	SysToolsRuntime    *systools.Runtime
	FreebiesRuntime    *freebies.Runtime
	WebdavRuntime      *webdav.Runtime
	RPCServer          *desktopipc.Server
	WindowHost         WindowHost
	TaskbarMonitorHost contract.TaskbarMonitorHost
	TaskbarPopoverHost contract.TaskbarPopoverHost
	FileUnlockerHost   contract.FileUnlockerWindowHost
	ServiceWindowHost  contract.PlatformUsageWindowHost
	UsageWindowHost    contract.PlatformUsageWindowHost
	trayContributors   []contract.TrayContributor
	onTrayUpdated      func(contract.TrayContribution)
	unsubLocale        func()

	uiSyncMu       sync.Mutex
	uiSyncClosed   bool
	uiSyncTimer    *time.Timer
	pendingTaskbar bool
	pendingTray    bool

	shutdownOnce sync.Once
}

func NewRuntimeGraph(cfg Config) (*RuntimeGraph, error) {
	paths, err := foundation.ResolveAppPaths(cfg.CustomDataRoot)
	if err != nil {
		return nil, err
	}
	store, err := persistence.OpenStore(paths.DBPath)
	if err != nil {
		return nil, err
	}
	vault, err := persistence.OpenSecretVault(paths.DataDir)
	if err != nil {
		_ = store.Close()
		return nil, err
	}

	g := &RuntimeGraph{
		Paths:              paths,
		Store:              store,
		Vault:              vault,
		Logger:             logging.NewLogger(1000),
		HTTPClient:         netutil.NewClient(10 * time.Minute),
		WindowHost:         cfg.WindowHost,
		TaskbarMonitorHost: cfg.TaskbarMonitorHost,
		TaskbarPopoverHost: cfg.TaskbarPopoverHost,
		FileUnlockerHost:   cfg.FileUnlockerHost,
		ServiceWindowHost:  cfg.ServiceWindowHost,
		UsageWindowHost:    cfg.UsageWindowHost,
		onTrayUpdated:      cfg.OnTrayUpdated,
	}
	if err = g.initRPCServerAndContracts(cfg); err != nil {
		_ = store.Close()
		return nil, err
	}
	if err = g.initFeatureRuntimes(cfg); err != nil {
		_ = store.Close()
		return nil, err
	}
	g.registerAllRPCModules()
	g.wireTaskbarMonitorCallbacks()

	if err = g.RPCServer.Start(); err != nil {
		_ = g.Shutdown(context.Background())
		return nil, err
	}
	g.AIRuntime.StartBackground()
	g.FreebiesRuntime.StartBackground()
	g.Logger.Info("runtime", "%s", i18n.T("background.runtime.readyLog", foundation.AppVersion(), g.RPCServer.BaseURL()))
	return g, nil
}

func (g *RuntimeGraph) initRPCServerAndContracts(cfg Config) error {
	g.RPCServer = desktopipc.NewServer(desktopipc.ServerConfig{
		ListenAddr:   cfg.ListenAddr,
		DataDir:      g.Paths.DataDir,
		StageDir:     filepath.Join(g.Paths.TempDir, "staged"),
		SessionToken: cfg.SessionToken,
		RequireToken: cfg.RequireToken,
		StaticFS:     cfg.StaticFS,
		OnWake:       func() error { return g.ReattachWebWindow() },
		OnWakeAction: func(act contract.WakeAction) error { return g.HandleWakeAction(act) },
	})
	for _, fc := range WorkshopFeatureContracts() {
		if fc.Trace != nil {
			if err := g.Store.RegisterTraceNamespace(*fc.Trace); err != nil {
				return fmt.Errorf(i18n.T("background.runtime.registerTraceFailed"), fc.ID, err)
			}
		}
		if len(fc.CORSHeaders) > 0 {
			g.RPCServer.AllowCORSHeaders(fc.CORSHeaders...)
		}
	}
	return nil
}

func (g *RuntimeGraph) initFeatureRuntimes(cfg Config) error {
	broadcast := func(topic string, payload any) {
		g.RPCServer.Broadcast(topic, payload)
		needTaskbar := (topic == "ai.overview.updated" || topic == "ai.platform.updated") && g.SysToolsRuntime != nil && g.AIRuntime != nil
		needTray := (topic == "ai.overview.updated" || topic == "ai.platform.updated" || topic == "systools.taskbarState" || topic == "freebies.updated") && g.onTrayUpdated != nil
		if needTaskbar || needTray {
			g.scheduleNativeUISync(needTaskbar, needTray)
		}
	}
	g.SettingsRuntime = settings.NewRuntime(g.Store, g.Paths, broadcast)
	if g.unsubLocale != nil {
		g.unsubLocale()
	}
	g.unsubLocale = i18n.OnLocaleChanged(func(i18n.Locale) {
		g.scheduleNativeUISync(g.SysToolsRuntime != nil && g.AIRuntime != nil, g.onTrayUpdated != nil)
	})
	g.UpdaterRuntime = updater.NewRuntime(foundation.AppVersion(), g.Store, g.Logger, broadcast)
	if cfg.DesktopUpdateProvider != nil {
		g.UpdaterRuntime.SetDesktopUpdateProvider(cfg.DesktopUpdateProvider)
	}
	aiRT, err := airuntime.NewRuntime(g.Paths, g.Store, g.Vault, g.Logger, broadcast, defaultAIPlugins()...)
	if err != nil {
		return fmt.Errorf(i18n.T("background.runtime.initAIFailed"), err)
	}
	g.AIRuntime = aiRT
	if cfg.OAuthWebViewHost != nil {
		g.AIRuntime.SetOAuthWebViewHost(cfg.OAuthWebViewHost)
	}
	g.SysToolsRuntime = systools.NewRuntime(g.Paths, g.Store, g.Logger, broadcast)
	freebiesRT, err := freebies.NewRuntime(freebies.RuntimeDeps{
		Paths: g.Paths, Store: g.Store, Vault: g.Vault, Logger: g.Logger,
		AICheckins:   g.AIRuntime,
		Broadcast:    broadcast,
		NavigateMain: func(route string, subTab string) error { return g.NavigateMainWindow(route, subTab) },
	})
	if err != nil {
		return fmt.Errorf(i18n.T("background.runtime.initFreebiesFailed"), err)
	}
	g.FreebiesRuntime = freebiesRT
	g.trayContributors = []contract.TrayContributor{g.AIRuntime, g.SysToolsRuntime, g.FreebiesRuntime}
	g.WebdavRuntime = webdav.NewRuntime(g.Paths, g.Store, g.Vault, g.Logger, g.newWebdavDataPort(), broadcast)
	return nil
}

func (g *RuntimeGraph) registerAllRPCModules() {
	g.registerCoreRPC()
	g.registerUpdaterRPC()
	g.registerWebdavRPC()
	hidePopover := func() {
		if g.TaskbarPopoverHost != nil {
			g.TaskbarPopoverHost.HidePopover()
		}
	}
	g.AIRuntime.RegisterRPC(g.RPCServer, airuntime.RPCDeps{
		UsageWindowHost:        g.UsageWindowHost,
		TaskbarHost:            g.TaskbarMonitorHost,
		PersistTaskbarPlatform: g.persistTaskbarActivePlatform,
		BaseURL:                g.RPCServer.BaseURL,
		FocusMainWindow: func(platform string) error {
			if clean := strings.TrimSpace(strings.ToLower(platform)); clean != "" {
				return g.NavigateMainWindow(clean, "")
			}
			return g.ReattachWebWindow()
		},
		HidePopover: hidePopover,
	})
	g.SysToolsRuntime.RegisterRPC(g.RPCServer, systools.RPCHostDeps{
		TaskbarHost:        g.TaskbarMonitorHost,
		UnlockerHost:       g.FileUnlockerHost,
		AIQuotaProvider:    func() contract.TaskbarAIQuotaSnapshot { return g.AIRuntime.BuildTaskbarQuotaSnapshot() },
		BaseURL:            g.RPCServer.BaseURL,
		FocusMainWindow:    func() error { return g.ReattachWebWindow() },
		NavigateMainWindow: func(route string, subTab string) error { return g.NavigateMainWindow(route, subTab) },
		HidePopover:        hidePopover,
	})
	g.FreebiesRuntime.RegisterRPC(g.RPCServer)
}

func (g *RuntimeGraph) wireTaskbarMonitorCallbacks() {
	if g.TaskbarMonitorHost == nil {
		return
	}
	g.TaskbarMonitorHost.SetPlatformSelectedCallback(func(platform string) {
		g.persistTaskbarActivePlatform(context.Background(), platform)
		if g.AIRuntime != nil {
			g.AIRuntime.NotifyPopoverPlatform(platform)
		}
	})
	g.TaskbarMonitorHost.SetQuotaMenuProvider(func() contract.TrayContribution {
		return g.AIRuntime.TrayContribution()
	})
	g.TaskbarMonitorHost.SetTrayActionHandler(func(actionID string) {
		_ = g.HandleTrayAction(context.Background(), actionID)
	})
	g.TaskbarMonitorHost.SetOpenPopoverCallback(func(anchor contract.TaskbarAnchorRect, target contract.TaskbarPopoverTarget) {
		norm := contract.NormalizeTaskbarPopoverTarget(target)
		if norm.Kind == "ai" && norm.Platform == "" && g.Store != nil {
			norm.Platform = strings.ToLower(strings.TrimSpace(g.Store.ReadTrace("ai.taskbar_active_platform")))
		}
		payload := map[string]string{"view": norm.ViewName(), "kind": norm.Kind}
		if norm.Platform != "" {
			payload["platform"] = norm.Platform
		}
		g.RPCServer.Broadcast("host.popoverRoute", payload)
		if norm.Kind == "ai" && norm.Platform != "" {
			g.AIRuntime.NotifyPopoverPlatform(norm.Platform)
		}
		if g.TaskbarPopoverHost != nil {
			_ = g.TaskbarPopoverHost.TogglePopover(g.RPCServer.BaseURL(), anchor, norm)
		}
	})
	g.syncTaskbarActivePlatformFromTrace()
}

// NotifyDesktopNativeReady 在桌面宿主（mygo）完成原生与 DPI 初始化后触发，补启任务栏监控条并同步首批 AI 额度。
func (g *RuntimeGraph) NotifyDesktopNativeReady() {
	g.syncTaskbarActivePlatformFromTrace()
	if g.SysToolsRuntime != nil {
		g.SysToolsRuntime.OnDesktopNativeReady()
	}
}

func (g *RuntimeGraph) persistTaskbarActivePlatform(ctx context.Context, platform string) {
	if g == nil || g.Store == nil {
		return
	}
	clean := strings.ToLower(strings.TrimSpace(platform))
	if clean == "" {
		return
	}
	updates := map[string]string{"ai.taskbar_active_platform": clean}
	if _, err := g.Store.WriteTraceBatch(ctx, updates, time.Now().UnixMilli()); err == nil && g.RPCServer != nil {
		g.RPCServer.Broadcast("trace.updated", map[string]any{"updates": updates})
	}
}

func (g *RuntimeGraph) syncTaskbarActivePlatformFromTrace() {
	if g == nil || g.Store == nil {
		return
	}
	saved := strings.ToLower(strings.TrimSpace(g.Store.ReadTrace("ai.taskbar_active_platform")))
	if g.TaskbarMonitorHost != nil {
		g.TaskbarMonitorHost.SelectPlatform(saved)
	}
	if saved != "" && g.AIRuntime != nil {
		g.AIRuntime.NotifyPopoverPlatform(saved)
	}
}

func (g *RuntimeGraph) applyTraceSideEffects(updates map[string]string) {
	if g == nil || len(updates) == 0 {
		return
	}
	g.refreshTrayIfTraceAffected(updates)
	if _, touched := updates["ai.taskbar_active_platform"]; touched {
		g.syncTaskbarActivePlatformFromTrace()
	}
	if rawLocale, touched := updates["settings.locale"]; touched && g.SettingsRuntime != nil {
		g.SettingsRuntime.SyncLocaleFromTrace(context.Background(), rawLocale)
	}
}

func (g *RuntimeGraph) TrayContribution() contract.TrayContribution {
	var merged contract.TrayContribution
	for _, c := range g.trayContributors {
		if c == nil {
			continue
		}
		part := c.TrayContribution()
		merged.TooltipFragments = append(merged.TooltipFragments, part.TooltipFragments...)
		merged.Items = append(merged.Items, part.Items...)
	}
	return merged
}

func (g *RuntimeGraph) refreshTrayIfTraceAffected(updates map[string]string) {
	if len(updates) == 0 {
		return
	}
	var prefixes []string
	for _, c := range g.trayContributors {
		if aware, ok := c.(contract.TraceAwareTrayContributor); ok {
			prefixes = append(prefixes, aware.TrayRefreshTracePrefixes()...)
		}
	}
	if len(prefixes) == 0 {
		return
	}
	for k := range updates {
		for _, prefix := range prefixes {
			if prefix != "" && strings.HasPrefix(k, prefix) {
				if g.onTrayUpdated != nil {
					g.onTrayUpdated(g.TrayContribution())
				}
				if g.SysToolsRuntime != nil && g.AIRuntime != nil {
					g.SysToolsRuntime.NotifyAIQuotaUpdated(g.AIRuntime.BuildTaskbarQuotaSnapshot())
				}
				return
			}
		}
	}
}

func (g *RuntimeGraph) HandleTrayAction(ctx context.Context, actionID string) error {
	for _, c := range g.trayContributors {
		if c == nil {
			continue
		}
		if handled, err := c.HandleTrayAction(ctx, actionID); handled {
			return err
		}
	}
	return nil
}

func (g *RuntimeGraph) WindowStatus() map[string]any {
	attached := false
	maximized := false
	if g.WindowHost != nil {
		attached = g.WindowHost.IsWindowAttached()
		maximized = g.WindowHost.IsWindowMaximized()
	}
	vaultMode := ""
	if g.Vault != nil {
		vaultMode = g.Vault.ProtectionMode()
	}
	isWin := runtime.GOOS == "windows"
	return map[string]any{
		"attached":            attached,
		"maximized":           maximized,
		"nativeReady":         foundation.IsDesktopNativeReady(),
		"appVersion":          foundation.AppVersion(),
		"platformKey":         platform.PlatformKey(),
		"os":                  runtime.GOOS,
		"arch":                runtime.GOARCH,
		"vaultProtectionMode": vaultMode,
		"capabilities": map[string]bool{
			"fileUnlocker":        isWin,
			"contextMenu":         isWin,
			"registryEnvWrite":    isWin,
			"taskbarMonitor":      true,
			"nativeTrafficLights": runtime.GOOS == "darwin",
		},
		"httpBaseUrl":  g.RPCServer.BaseURL(),
		"sessionToken": g.RPCServer.SessionToken(),
	}
}

func (g *RuntimeGraph) ReattachWebWindow() error {
	if g.WindowHost == nil {
		return nil
	}
	if err := g.WindowHost.OpenWindow(g.RPCServer.BaseURL()); err != nil {
		return err
	}
	g.RPCServer.Broadcast("host.windowState", g.WindowStatus())
	g.RPCServer.Broadcast("host.appForeground", map[string]any{"reason": "window_reattach"})
	return nil
}

// NavigateMainWindow 原子持久化目标主路由/子页轨迹、唤起主窗口并广播实时跳转事件（冷启动与热切换均直达）。
func (g *RuntimeGraph) NavigateMainWindow(route string, subTab string) error {
	cleanRoute := strings.TrimSpace(route)
	if cleanRoute == "" {
		cleanRoute = "systools"
	}
	cleanSub := strings.TrimSpace(subTab)

	if g.Store != nil {
		updates := map[string]string{
			"shell.active_route": cleanRoute,
		}
		if cleanRoute == "systools" && cleanSub != "" {
			updates["systools.active_tool"] = cleanSub
		}
		if cleanRoute == "freebies" && cleanSub != "" {
			updates["freebies.active_tool"] = cleanSub
		}
		_, _ = g.Store.WriteTraceBatch(context.Background(), updates, time.Now().UnixMilli())
	}

	if err := g.ReattachWebWindow(); err != nil {
		return err
	}

	payload := map[string]string{"route": cleanRoute}
	if cleanSub != "" {
		payload["subTab"] = cleanSub
	}
	g.RPCServer.Broadcast("host.navigateRoute", payload)
	if cleanRoute == "systools" && cleanSub != "" {
		g.RPCServer.Broadcast("systools.navigateTool", map[string]string{"tool": cleanSub})
	}
	if cleanRoute == "freebies" && cleanSub != "" {
		g.RPCServer.Broadcast("freebies.navigateTool", map[string]string{"tool": cleanSub})
	}
	return nil
}

// HandleWakeAction 处理单实例本地 IPC 传入的定向动作（如右键解除占用、直达系统工具子模块）。
func (g *RuntimeGraph) HandleWakeAction(act contract.WakeAction) error {
	switch strings.TrimSpace(act.Action) {
	case "unlock":
		if g.SysToolsRuntime != nil {
			return g.SysToolsRuntime.OpenUnlockerWindow(act.TargetPath)
		}
	case "open-systools":
		return g.NavigateMainWindow("systools", act.SubTool)
	}
	return g.ReattachWebWindow()
}

// ExecuteElevatedUnlockerJobFile 供 motehalo-desktop 无头按需提权子进程直接执行单次受控任务。
func ExecuteElevatedUnlockerJobFile(jobPath string) error {
	return systools.ExecuteElevatedUnlockerJobFile(jobPath)
}

func (g *RuntimeGraph) UnloadWebToBackground() error {
	if g.WindowHost == nil {
		return nil
	}
	if err := g.WindowHost.UnloadWindowToBackground(); err != nil {
		return err
	}
	g.RPCServer.Broadcast("host.windowState", g.WindowStatus())
	return nil
}

func (g *RuntimeGraph) HasActiveBackgroundWork() bool {
	return false
}

func (g *RuntimeGraph) BuildSmokeSnapshot() map[string]any {
	return map[string]any{
		"version":         foundation.AppVersion(),
		"platformKey":     platform.PlatformKey(),
		"vaultProtection": g.Vault.ProtectionMode(),
		"windowAttached":  g.WindowHost != nil && g.WindowHost.IsWindowAttached(),
		"registeredRPCs":  len(g.RPCServer.RegisteredMethods()),
	}
}

func (g *RuntimeGraph) scheduleNativeUISync(needTaskbar, needTray bool) {
	if g == nil || (!needTaskbar && !needTray) {
		return
	}
	g.uiSyncMu.Lock()
	if g.uiSyncClosed {
		g.uiSyncMu.Unlock()
		return
	}
	if needTaskbar {
		g.pendingTaskbar = true
	}
	if needTray {
		g.pendingTray = true
	}
	if g.uiSyncTimer != nil {
		g.uiSyncTimer.Reset(120 * time.Millisecond)
		g.uiSyncMu.Unlock()
		return
	}
	g.uiSyncTimer = time.AfterFunc(120*time.Millisecond, func() {
		g.uiSyncMu.Lock()
		if g.uiSyncClosed {
			g.uiSyncTimer = nil
			g.pendingTaskbar = false
			g.pendingTray = false
			g.uiSyncMu.Unlock()
			return
		}
		doTaskbar := g.pendingTaskbar
		doTray := g.pendingTray
		g.pendingTaskbar = false
		g.pendingTray = false
		g.uiSyncTimer = nil
		g.uiSyncMu.Unlock()

		if doTaskbar && g.SysToolsRuntime != nil && g.AIRuntime != nil {
			g.SysToolsRuntime.NotifyAIQuotaUpdated(g.AIRuntime.BuildTaskbarQuotaSnapshot())
		}
		if doTray && g.onTrayUpdated != nil {
			g.onTrayUpdated(g.TrayContribution())
		}
	})
	g.uiSyncMu.Unlock()
}

func (g *RuntimeGraph) stopNativeUISync() {
	if g == nil {
		return
	}
	if g.unsubLocale != nil {
		g.unsubLocale()
		g.unsubLocale = nil
	}
	g.uiSyncMu.Lock()
	g.uiSyncClosed = true
	if g.uiSyncTimer != nil {
		g.uiSyncTimer.Stop()
		g.uiSyncTimer = nil
	}
	g.pendingTaskbar = false
	g.pendingTray = false
	g.uiSyncMu.Unlock()
}

func (g *RuntimeGraph) VerifyCatalogAlignment() error {
	if contractErrs := ValidateFeatureContracts(); len(contractErrs) > 0 {
		return fmt.Errorf(i18n.T("background.runtime.contractFailed"), strings.Join(contractErrs, "; "))
	}
	registered := make(map[string]struct{})
	for _, m := range g.RPCServer.RegisteredMethods() {
		registered[m] = struct{}{}
	}
	allSchemas := AllRPCSchemas()
	catalogSet := make(map[string]struct{}, len(allSchemas))
	for _, entry := range allSchemas {
		catalogSet[entry.Method] = struct{}{}
		if _, ok := registered[entry.Method]; !ok {
			return fmt.Errorf(i18n.T("background.runtime.unregisteredMethod"), entry.Method)
		}
	}
	for m := range registered {
		if _, ok := catalogSet[m]; !ok {
			return fmt.Errorf(i18n.T("background.runtime.undeclaredMethod"), m)
		}
	}
	return nil
}
