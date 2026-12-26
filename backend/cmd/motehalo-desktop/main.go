package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"

	"motehalo/backend/internal/app/background"
	"motehalo/backend/internal/app/desktopipc"
	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/platform"
	"motehalo/backend/internal/desktophost"
	"motehalo/backend/internal/desktophost/legacyhandoff"
	_ "motehalo/backend/internal/desktophost/locales"
	"motehalo/backend/internal/desktophost/staticfs"
	"motehalo/backend/internal/desktophost/taskbar"
	desktopupdater "motehalo/backend/internal/desktophost/updater"
)

type desktopFlags struct {
	listenAddr         string
	dataRoot           string
	staticDir          string
	noWindow           bool
	silent             bool
	startup            bool
	smokeVerify        bool
	devOpenIPC         bool
	unlockTarget       string
	elevatedUnlockerOp string
	applyStagedUpdate  string
}

type desktopHosts struct {
	wv       *desktophost.WebViewManager
	taskbar  *taskbar.TaskbarOverlayManager
	popover  *desktophost.TaskbarPopoverManager
	unlocker *desktophost.UnlockerWindowManager
	service  *desktophost.UsageWindowManager
	usage    *desktophost.UsageWindowManager
	oauth    *desktophost.OAuthWebViewManager
}

func parseDesktopFlags() desktopFlags {
	var f desktopFlags
	flag.StringVar(&f.listenAddr, "addr", "127.0.0.1:18180", i18n.T("desktophost.desktopBin.flagAddr"))
	flag.StringVar(&f.dataRoot, "data-dir", "", i18n.T("desktophost.desktopBin.flagDataDir"))
	flag.StringVar(&f.staticDir, "static-dir", "", i18n.T("desktophost.desktopBin.flagStaticDir"))
	flag.BoolVar(&f.noWindow, "no-window", false, i18n.T("desktophost.desktopBin.flagNoWindow"))
	flag.BoolVar(&f.silent, "silent", false, i18n.T("desktophost.desktopBin.flagSilent"))
	flag.BoolVar(&f.startup, "startup", false, i18n.T("desktophost.desktopBin.flagStartup"))
	flag.BoolVar(&f.smokeVerify, "smoke-verify", false, i18n.T("desktophost.desktopBin.flagSmokeVerify"))
	flag.BoolVar(&f.devOpenIPC, "dev-no-token", false, i18n.T("desktophost.desktopBin.flagDevNoToken"))
	flag.StringVar(&f.unlockTarget, "unlock", "", i18n.T("desktophost.desktopBin.flagUnlock"))
	flag.StringVar(&f.elevatedUnlockerOp, "elevated-unlocker-op", "", i18n.T("desktophost.desktopBin.flagElevatedUnlockerOp"))
	flag.StringVar(&f.applyStagedUpdate, "apply-staged-update", "", i18n.T("desktophost.desktopBin.flagApplyStagedUpdate"))
	flag.Parse()
	return f
}

func acquireSingleInstanceOrWake(app *mygo.Application, dataDir string, flags desktopFlags, explicitSilent, wasOpenedAtLogin bool) bool {
	if flags.smokeVerify || flags.noWindow {
		return true
	}
	if flags.unlockTarget != "" {
		if desktopipc.TryWakeWithAction(dataDir, contract.WakeAction{Action: "unlock", TargetPath: flags.unlockTarget}) {
			return false
		}
		return app.RequestSingleInstanceLock()
	}
	if explicitSilent || wasOpenedAtLogin {
		if desktopipc.IsInstanceAlive(dataDir) {
			return false
		}
		return app.RequestSingleInstanceLock()
	}
	if desktopipc.TryWakeInstance(dataDir) {
		return false
	}
	return app.RequestSingleInstanceLock()
}

func newDesktopHosts(runtimeDir string, headless bool) desktopHosts {
	return desktopHosts{
		wv:       desktophost.NewWebViewManager(runtimeDir, headless),
		taskbar:  taskbar.NewTaskbarOverlayManager(headless),
		popover:  desktophost.NewTaskbarPopoverManager(headless),
		unlocker: desktophost.NewUnlockerWindowManager(headless),
		service:  desktophost.NewServiceWindowManager(headless),
		usage:    desktophost.NewUsageWindowManager(headless),
		oauth:    desktophost.NewOAuthWebViewManager(headless),
	}
}

func wireDesktopLifecycle(
	app *mygo.Application,
	graph *background.RuntimeGraph,
	hosts desktopHosts,
	trayCtrl *atomic.Pointer[desktophost.TrayController],
	exitCoord *atomic.Pointer[desktophost.ExitCoordinator],
	embeddedReady bool,
	unsubMyGo func(),
	gracefulExitTimeout time.Duration,
) *desktophost.ExitCoordinator {
	hosts.wv.SetWindowStateChangedCallback(func() {
		graph.RPCServer.Broadcast("host.windowState", graph.WindowStatus())
	})
	coordinator := desktophost.NewExitCoordinator(desktophost.ExitHooks{
		CloseTray: func() {
			if tc := trayCtrl.Load(); tc != nil {
				tc.Close()
			}
		},
		CloseTaskbar: hosts.taskbar.Close,
		CloseWindows: func() {
			_ = hosts.wv.UnloadWindowToBackground()
			hosts.popover.ClosePopover()
			hosts.unlocker.CloseUnlocker()
			hosts.service.CloseUsageWindow()
			hosts.usage.CloseUsageWindow()
			hosts.oauth.CloseAll()
		},
		UnsubscribeIPC:  unsubMyGo,
		ShutdownBackend: func(ctx context.Context) { _ = graph.Shutdown(ctx) },
		QuitLoop:        app.Quit,
	})
	exitCoord.Store(coordinator)
	hosts.wv.SetUseEmbeddedFrontend(embeddedReady)
	hosts.popover.SetUseEmbeddedFrontend(embeddedReady)
	hosts.popover.SetVisibilityChangedCallback(func(visible bool) {
		graph.RPCServer.Broadcast("host.popoverVisibility", map[string]any{"visible": visible})
	})
	hosts.unlocker.SetUseEmbeddedFrontend(embeddedReady)
	hosts.unlocker.SetTargetUpdatedCallback(graph.SysToolsRuntime.NotifyUnlockerTarget)
	hosts.service.SetUseEmbeddedFrontend(embeddedReady)
	hosts.usage.SetUseEmbeddedFrontend(embeddedReady)
	hosts.usage.SetTargetUpdatedCallback(graph.AIRuntime.NotifyUsageWindowTarget)
	hosts.wv.SetCloseHandler(func() error {
		closeToTray := graph.SettingsRuntime.Snapshot().Settings.Behavior.CloseToTray
		if desktophost.DecideWindowCloseAction(closeToTray, graph.HasActiveBackgroundWork()) == desktophost.CloseActionExitAll {
			go coordinator.BeginExit(gracefulExitTimeout)
			return nil
		}
		return graph.UnloadWebToBackground()
	})
	return coordinator
}

func handleDesktopAppReady(
	app *mygo.Application,
	graph *background.RuntimeGraph,
	hosts desktopHosts,
	coordinator *desktophost.ExitCoordinator,
	trayCtrl *atomic.Pointer[desktophost.TrayController],
	flags desktopFlags,
	explicitSilent, wasOpenedAtLogin bool,
	gracefulExitTimeout time.Duration,
) {
	desktophost.ConfigureMacOSAppMenu()
	_ = app.Dock.SetIcon(foundation.BuildAppIconPNG(256))
	app.OnActivate(func(hasVisibleWindows bool) {
		if !hasVisibleWindows {
			_ = graph.ReattachWebWindow()
		}
	})
	trayCallbacks := desktophost.TrayCallbacks{
		OnShowWindow:    func() { _ = graph.ReattachWebWindow() },
		OnFeatureAction: func(actionID string) { graph.DispatchTrayAction(context.Background(), actionID) },
		OnCheckUpdate: func() {
			_ = graph.ReattachWebWindow()
			_, _ = graph.UpdaterRuntime.CheckAndPrepareUpdate(context.Background(), true)
		},
		OnExitApp: func() { coordinator.BeginExit(gracefulExitTimeout) },
	}
	tc := desktophost.NewTrayController(nil, trayCallbacks)
	trayCtrl.Store(tc)
	hosts.taskbar.AttachSharedTrayController(tc)
	tc.ScheduleUpdate(graph.TrayContribution())
	desktophost.StartSystemTrayWithRetry(tc, trayCallbacks, wasOpenedAtLogin || explicitSilent)
	graph.NotifyDesktopNativeReady()
	settingsSnap := graph.SettingsRuntime.ReconcileStartupOnLaunch(context.Background())
	desktophost.ApplyMacOSDockVisibility(settingsSnap.Settings.Behavior.HideDockIcon)
	graph.SettingsRuntime.SetOnHideDockIconChanged(desktophost.ApplyMacOSDockVisibility)
	silentStart := desktophost.ShouldStartSilently(
		explicitSilent, flags.noWindow, wasOpenedAtLogin,
		settingsSnap.Settings.Behavior.StartMinimizedToTray, os.Args[1:],
	)
	if flags.unlockTarget != "" {
		_ = graph.UnloadWebToBackground()
		_ = graph.SysToolsRuntime.OpenUnlockerWindow(flags.unlockTarget)
	} else if !silentStart {
		_ = hosts.wv.OpenWindow(graph.RPCServer.BaseURL())
	} else {
		_ = graph.UnloadWebToBackground()
	}
}

func buildRuntimeGraph(
	app *mygo.Application,
	flags desktopFlags,
	staticFS fs.FS,
	pinnedStaticFS *staticfs.PinnedStaticFS,
	hosts desktopHosts,
	trayCtrl *atomic.Pointer[desktophost.TrayController],
	exitCoord *atomic.Pointer[desktophost.ExitCoordinator],
	gracefulExitTimeout time.Duration,
	requestQuit func(),
) (*background.RuntimeGraph, error) {
	var graphRef atomic.Pointer[background.RuntimeGraph]
	var desktopUpdateProvider contract.DesktopUpdateProvider
	if !flags.smokeVerify {
		var beforeUpdateInstall func()
		if pinnedStaticFS != nil {
			beforeUpdateInstall = func() { _ = pinnedStaticFS.Freeze() }
		}
		desktopUpdateProvider = desktopupdater.NewMyGoUpdateProviderWithQuit(func() string {
			if g := graphRef.Load(); g != nil && g.SettingsRuntime != nil {
				return g.SettingsRuntime.Snapshot().Settings.Behavior.DownloadMirrorPrefix
			}
			return ""
		}, requestQuit, beforeUpdateInstall)
	}
	graph, err := background.NewRuntimeGraph(background.Config{
		CustomDataRoot:        flags.dataRoot,
		ListenAddr:            flags.listenAddr,
		SessionToken:          desktopipc.GenerateSessionToken(),
		RequireToken:          !flags.smokeVerify && !flags.devOpenIPC,
		StaticFS:              staticFS,
		WindowHost:            hosts.wv,
		TaskbarMonitorHost:    hosts.taskbar,
		TaskbarPopoverHost:    hosts.popover,
		FileUnlockerHost:      hosts.unlocker,
		ServiceWindowHost:     hosts.service,
		UsageWindowHost:       hosts.usage,
		OAuthWebViewHost:      hosts.oauth,
		DesktopUpdateProvider: desktopUpdateProvider,
		OnDesktopNotify: func(title, body string, isError bool) {
			if !mygo.NotificationsSupported() {
				return
			}
			n := mygo.NewNotification(mygo.NotificationOptions{
				ID:     "motehalo_tray_action",
				Title:  title,
				Body:   body,
				Silent: !isError,
			})
			if nErr := n.Show(); nErr != nil {
				if g := graphRef.Load(); g != nil && g.Logger != nil {
					g.Logger.Warn("tray", "desktop notification failed: %v", nErr)
				}
			}
		},
		OnTrayUpdated: func(contrib contract.TrayContribution) {
			if tc := trayCtrl.Load(); tc != nil {
				tc.ScheduleUpdate(contrib)
			}
		},
		OnRequestQuit: requestQuit,
	})
	if err != nil {
		return nil, err
	}
	graphRef.Store(graph)
	return graph, nil
}

func registerDesktopAppCallbacks(
	app *mygo.Application,
	graph *background.RuntimeGraph,
	hosts desktopHosts,
	coordinator *desktophost.ExitCoordinator,
	trayCtrl *atomic.Pointer[desktophost.TrayController],
	flags desktopFlags,
	explicitSilent, wasOpenedAtLogin bool,
	gracefulExitTimeout time.Duration,
	runSmokeVerify func(),
) {
	app.OnSecondInstance(func(args []string, _ string) {
		if target := extractUnlockArg(args); target != "" {
			_ = graph.SysToolsRuntime.OpenUnlockerWindow(target)
			return
		}
		if !desktophost.ShouldStartSilently(false, false, false, true, args) {
			_ = graph.ReattachWebWindow()
		}
	})
	app.OnOpenURL(func(rawURL string) {
		if trimmed := strings.TrimSpace(rawURL); trimmed != "" {
			_ = graph.ReattachWebWindow()
			graph.RPCServer.Broadcast("host.openURL", map[string]any{"url": trimmed})
		}
	})
	app.OnWindowAllClosed(func() {})
	app.WhenReady(func() {
		if flags.smokeVerify {
			runSmokeVerify()
			app.Quit()
			return
		}
		handleDesktopAppReady(app, graph, hosts, coordinator, trayCtrl, flags, explicitSilent, wasOpenedAtLogin, gracefulExitTimeout)
	})
	app.OnWillQuit(func(_ *mygo.QuitEvent) { coordinator.OnWillQuit(gracefulExitTimeout) })
}

func dispatchHelperMode(flags desktopFlags) bool {
	if flags.applyStagedUpdate != "" {
		if err := desktopupdater.ExecuteStagedUpdateJobFile(flags.applyStagedUpdate); err != nil {
			fmt.Fprint(os.Stderr, i18n.T("desktophost.desktopBin.stagedUpdateFailed", err))
			os.Exit(1)
		}
		return true
	}
	if flags.elevatedUnlockerOp != "" {
		if err := background.ExecuteElevatedUnlockerJobFile(flags.elevatedUnlockerOp); err != nil {
			fmt.Fprint(os.Stderr, i18n.T("desktophost.desktopBin.elevatedUnlockerFailed", err))
			os.Exit(1)
		}
		return true
	}
	return false
}

func resolvePathsAndAcquireLock(app *mygo.Application, flags desktopFlags, explicitSilent, wasOpenedAtLogin bool) (foundation.AppPaths, bool) {
	if !flags.smokeVerify && !flags.noWindow {
		legacyhandoff.PrepareBeforeDataInit(flags.dataRoot)
	}
	paths, err := foundation.ResolveAppPaths(flags.dataRoot)
	if err != nil {
		fmt.Fprint(os.Stderr, i18n.T("desktophost.desktopBin.initDataDirFailed", err))
		os.Exit(1)
	}
	if !acquireSingleInstanceOrWake(app, paths.DataDir, flags, explicitSilent, wasOpenedAtLogin) {
		return foundation.AppPaths{}, false
	}
	if !flags.smokeVerify && !flags.noWindow {
		legacyhandoff.FinalizeAfterLock()
	}
	return paths, true
}

func main() {
	platform.ApplyProcessRuntimeHygiene()
	if loc, ok := i18n.ParseLocale(os.Getenv("MOTEHALO_LANG")); ok {
		i18n.SetLocale(loc)
	}
	flags := parseDesktopFlags()
	if dispatchHelperMode(flags) {
		return
	}
	debug.SetGCPercent(50)
	debug.SetMemoryLimit(256 * 1024 * 1024)

	app := mygo.App
	app.SetName("MoteHalo")
	app.SetVersion(foundation.AppVersion())

	wasOpenedAtLogin := app.WasOpenedAtLogin()
	explicitSilent := flags.silent || flags.startup || flags.noWindow || desktophost.HasSilentLaunchArg(os.Args[1:])
	paths, ok := resolvePathsAndAcquireLock(app, flags, explicitSilent, wasOpenedAtLogin)
	if !ok {
		return
	}
	if !flags.smokeVerify {
		desktopupdater.CleanupStaleUpdateDirs()
	}
	desktopupdater.InstallDesktopNetworkHooks()

	headless := flags.noWindow || flags.smokeVerify
	hosts := newDesktopHosts(paths.RuntimeDir, headless)
	var trayCtrl atomic.Pointer[desktophost.TrayController]
	var exitCoord atomic.Pointer[desktophost.ExitCoordinator]
	const gracefulExitTimeout = 2 * time.Second
	pinnedStaticFS, staticErr := resolveStaticFS(flags.staticDir)
	if staticErr != nil && !headless {
		fmt.Fprint(os.Stderr, i18n.T("desktophost.desktopBin.staticBuildMissing", staticErr))
		os.Exit(1)
	}
	var staticFS fs.FS
	if pinnedStaticFS != nil {
		staticFS = pinnedStaticFS
	}

	headlessQuitCh := make(chan struct{})
	var headlessQuitOnce sync.Once
	requestQuit := func() {
		if flags.noWindow && !flags.smokeVerify {
			headlessQuitOnce.Do(func() { close(headlessQuitCh) })
			return
		}
		if ec := exitCoord.Load(); ec != nil {
			go ec.BeginExit(gracefulExitTimeout)
			return
		}
		app.Quit()
	}

	graph, err := buildRuntimeGraph(app, flags, staticFS, pinnedStaticFS, hosts, &trayCtrl, &exitCoord, gracefulExitTimeout, requestQuit)
	if err != nil {
		fmt.Fprint(os.Stderr, i18n.T("desktophost.desktopBin.startRuntimeFailed", err))
		os.Exit(1)
	}
	if flags.noWindow && !flags.smokeVerify {
		fmt.Printf("MoteHalo Headless Backend running at %s (PID=%d)\n", graph.RPCServer.BaseURL(), os.Getpid())
		<-headlessQuitCh
		ctx, cancel := context.WithTimeout(context.Background(), gracefulExitTimeout)
		defer cancel()
		_ = graph.Shutdown(ctx)
		return
	}

	embeddedReady, unsubMyGo := desktophost.BindMyGoIPC(graph.RPCServer, staticFS)
	defer unsubMyGo()
	coordinator := wireDesktopLifecycle(app, graph, hosts, &trayCtrl, &exitCoord, embeddedReady, unsubMyGo, gracefulExitTimeout)
	runSmokeVerify := func() {
		_ = graph.UnloadWebToBackground()
		raw, _ := json.Marshal(graph.BuildSmokeSnapshot())
		fmt.Printf("MOTEHALO_SMOKE_OK %s\n", string(raw))
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = graph.Shutdown(ctx)
	}
	if flags.smokeVerify && shouldBypassDesktopLoopForSmokeVerify(runtime.GOOS, os.Getenv("DISPLAY"), os.Getenv("WAYLAND_DISPLAY")) {
		runSmokeVerify()
		return
	}
	registerDesktopAppCallbacks(app, graph, hosts, coordinator, &trayCtrl, flags, explicitSilent, wasOpenedAtLogin, gracefulExitTimeout, runSmokeVerify)
	if err = app.Run(); err != nil {
		fmt.Fprint(os.Stderr, i18n.T("desktophost.desktopBin.runtimeExitedAbnormal", err))
		os.Exit(1)
	}
}

func shouldBypassDesktopLoopForSmokeVerify(goos, display, waylandDisplay string) bool {
	if goos != "linux" {
		return false
	}
	return strings.TrimSpace(display) == "" && strings.TrimSpace(waylandDisplay) == ""
}

func extractUnlockArg(args []string) string {
	for i := 0; i < len(args); i++ {
		if args[i] == "--unlock" && i+1 < len(args) {
			return args[i+1]
		}
		if len(args[i]) > len("--unlock=") && args[i][:len("--unlock=")] == "--unlock=" {
			return args[i][len("--unlock="):]
		}
	}
	return ""
}

func staticFSCandidates(customDir, exePath string) []string {
	candidates := []string{}
	if customDir != "" {
		candidates = append(candidates, customDir)
	}
	if exePath != "" {
		exeDir := filepath.Dir(exePath)
		candidates = append(candidates,
			filepath.Join(exeDir, "web-dist"),
			filepath.Join(exeDir, "..", "Resources", "web-dist"),
			filepath.Join(exeDir, "..", "web", "dist"),
		)
	}
	candidates = append(candidates, "/opt/motehalo/web-dist", "web/dist", "../web/dist")
	return candidates
}

func resolveStaticFS(customDir string) (*staticfs.PinnedStaticFS, error) {
	exePath, _ := os.Executable()
	candidates := staticFSCandidates(customDir, exePath)
	for _, dir := range candidates {
		indexPath := filepath.Join(dir, "index.html")
		if info, err := os.Stat(indexPath); err == nil && !info.IsDir() {
			return staticfs.NewPinnedStaticFS(dir), nil
		}
	}
	return nil, fmt.Errorf("%s", i18n.T("desktophost.desktopBin.indexHTMLNotFound", candidates))
}
