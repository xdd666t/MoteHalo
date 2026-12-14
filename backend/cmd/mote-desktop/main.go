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
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"

	"mote/backend/internal/app/background"
	"mote/backend/internal/app/desktopipc"
	"mote/backend/internal/core/contract"
	"mote/backend/internal/core/foundation"
	"mote/backend/internal/core/platform"
	"mote/backend/internal/desktophost"
	"mote/backend/internal/desktophost/taskbar"
)

func main() {
	platform.ApplyProcessRuntimeHygiene()
	var (
		listenAddr         = flag.String("addr", "127.0.0.1:18180", "本地无头 IPC 监听地址")
		dataRoot           = flag.String("data-dir", "", "自定义本地数据目录")
		staticDir          = flag.String("static-dir", "", "前端静态产物目录 (web/dist)")
		noWindow           = flag.Bool("no-window", false, "仅无头后台启动（不挂载 WebView）")
		silent             = flag.Bool("silent", false, "静默后台自启进入托盘")
		startup            = flag.Bool("startup", false, "开机自启静默拉起")
		smokeVerify        = flag.Bool("smoke-verify", false, "执行启动->卸载WebView->健康核对->优雅退出的打包自检")
		devOpenIPC         = flag.Bool("dev-no-token", false, "本地浏览器开发联调模式（免会话 Token）")
		unlockTarget       = flag.String("unlock", "", "直接打开独立文件解除占用弹窗并扫描指定路径")
		elevatedUnlockerOp = flag.String("elevated-unlocker-op", "", "按需单次 UAC 提权执行受控解锁任务文件后立即退出")
	)
	flag.Parse()

	if *elevatedUnlockerOp != "" {
		if err := background.ExecuteElevatedUnlockerJobFile(*elevatedUnlockerOp); err != nil {
			fmt.Fprintf(os.Stderr, "执行按需提权解锁任务失败: %v\n", err)
			os.Exit(1)
		}
		return
	}

	debug.SetGCPercent(50)
	debug.SetMemoryLimit(256 * 1024 * 1024)

	app := mygo.App
	app.SetName("Mote")
	app.SetVersion(foundation.AppVersion())

	wasOpenedAtLogin := app.WasOpenedAtLogin()
	explicitSilent := *silent || *startup || *noWindow || desktophost.HasSilentLaunchArg(os.Args[1:])
	launchUnlockerOnly := *unlockTarget != ""

	paths, err := foundation.ResolveAppPaths(*dataRoot)
	if err != nil {
		fmt.Fprintf(os.Stderr, "初始化 Mote 本地目录失败: %v\n", err)
		os.Exit(1)
	}

	if !*smokeVerify && !*noWindow {
		if launchUnlockerOnly {
			if desktopipc.TryWakeWithAction(paths.DataDir, contract.WakeAction{
				Action:     "unlock",
				TargetPath: *unlockTarget,
			}) || !app.RequestSingleInstanceLock() {
				return
			}
		} else if explicitSilent || wasOpenedAtLogin {
			if desktopipc.IsInstanceAlive(paths.DataDir) || !app.RequestSingleInstanceLock() {
				return
			}
		} else {
			if desktopipc.TryWakeInstance(paths.DataDir) || !app.RequestSingleInstanceLock() {
				return
			}
		}
	}

	if !*smokeVerify {
		desktophost.CleanupStaleUpdateDirs()
	}
	desktophost.InstallDesktopNetworkHooks()

	wvManager := desktophost.NewWebViewManager(paths.RuntimeDir, *noWindow || *smokeVerify)
	taskbarMgr := taskbar.NewTaskbarOverlayManager(*noWindow || *smokeVerify)
	taskbarPopoverMgr := desktophost.NewTaskbarPopoverManager(*noWindow || *smokeVerify)
	unlockerWinMgr := desktophost.NewUnlockerWindowManager(*noWindow || *smokeVerify)
	usageWinMgr := desktophost.NewUsageWindowManager(*noWindow || *smokeVerify)
	oauthWinMgr := desktophost.NewOAuthWebViewManager(*noWindow || *smokeVerify)
	var trayCtrl atomic.Pointer[desktophost.TrayController]
	var exitCoord atomic.Pointer[desktophost.ExitCoordinator]
	const gracefulExitTimeout = 2 * time.Second
	pinnedStaticFS, staticErr := resolveStaticFS(*staticDir)
	if staticErr != nil && !(*noWindow || *smokeVerify) {
		fmt.Fprintf(os.Stderr, "未找到前端构建产物: %v\n", staticErr)
		os.Exit(1)
	}
	var staticFS fs.FS
	if pinnedStaticFS != nil {
		staticFS = pinnedStaticFS
	}

	sessionToken := desktopipc.GenerateSessionToken()
	graph, err := background.NewRuntimeGraph(background.Config{
		CustomDataRoot:      *dataRoot,
		ListenAddr:          *listenAddr,
		SessionToken:        sessionToken,
		RequireToken:        !*smokeVerify && !*devOpenIPC,
		StaticFS:            staticFS,
		WindowHost:          wvManager,
		TaskbarMonitorHost:  taskbarMgr,
		TaskbarPopoverHost:  taskbarPopoverMgr,
		FileUnlockerHost:   unlockerWinMgr,
		UsageWindowHost:    usageWinMgr,
		OAuthWebViewHost:   oauthWinMgr,
		OnTrayUpdated: func(contrib contract.TrayContribution) {
			if tc := trayCtrl.Load(); tc != nil {
				tc.ScheduleUpdate(contrib)
			}
		},
		OnRequestQuit: func() {
			if ec := exitCoord.Load(); ec != nil {
				go ec.BeginExit(gracefulExitTimeout)
				return
			}
			app.Quit()
		},
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "启动 Mote 运行时失败: %v\n", err)
		os.Exit(1)
	}
	if !*smokeVerify {
		var beforeUpdateInstall func()
		if pinnedStaticFS != nil {
			beforeUpdateInstall = func() {
				_ = pinnedStaticFS.Freeze()
			}
		}
		graph.UpdaterRuntime.SetDesktopUpdateProvider(desktophost.NewMyGoUpdateProvider(func() string {
			return graph.SettingsRuntime.Snapshot().Settings.Behavior.DownloadMirrorPrefix
		}, beforeUpdateInstall))
	}

	if *noWindow && !*smokeVerify {
		fmt.Printf("Mote Headless Backend running at %s (PID=%d)\n", graph.RPCServer.BaseURL(), os.Getpid())
		select {}
	}

	wvManager.SetWindowStateChangedCallback(func() {
		graph.RPCServer.Broadcast("host.windowState", graph.WindowStatus())
	})

	embeddedReady, unsubMyGo := desktophost.BindMyGoIPC(graph.RPCServer, staticFS)
	defer unsubMyGo()
	coordinator := desktophost.NewExitCoordinator(desktophost.ExitHooks{
		CloseTray: func() {
			if tc := trayCtrl.Load(); tc != nil {
				tc.Close()
			}
		},
		CloseTaskbar: taskbarMgr.Close,
		CloseWindows: func() {
			_ = wvManager.UnloadWindowToBackground()
			taskbarPopoverMgr.ClosePopover()
			unlockerWinMgr.CloseUnlocker()
			usageWinMgr.CloseUsageWindow()
			oauthWinMgr.CloseAll()
		},
		UnsubscribeIPC: unsubMyGo,
		ShutdownBackend: func(ctx context.Context) {
			_ = graph.Shutdown(ctx)
		},
		QuitLoop: app.Quit,
	})
	exitCoord.Store(coordinator)
	wvManager.SetUseEmbeddedFrontend(embeddedReady)
	taskbarPopoverMgr.SetUseEmbeddedFrontend(embeddedReady)
	taskbarPopoverMgr.SetVisibilityChangedCallback(func(visible bool) {
		graph.RPCServer.Broadcast("host.popoverVisibility", map[string]any{"visible": visible})
	})
	unlockerWinMgr.SetUseEmbeddedFrontend(embeddedReady)
	unlockerWinMgr.SetTargetUpdatedCallback(graph.SysToolsRuntime.NotifyUnlockerTarget)
	usageWinMgr.SetUseEmbeddedFrontend(embeddedReady)
	usageWinMgr.SetTargetUpdatedCallback(graph.AIRuntime.NotifyUsageWindowTarget)

	wvManager.SetCloseHandler(func() error {
		closeToTray := graph.SettingsRuntime.Snapshot().Settings.Behavior.CloseToTray
		action := desktophost.DecideWindowCloseAction(closeToTray, graph.HasActiveBackgroundWork())
		if action == desktophost.CloseActionExitAll {
			go coordinator.BeginExit(gracefulExitTimeout)
			return nil
		}
		return graph.UnloadWebToBackground()
	})

	runSmokeVerify := func() {
		_ = graph.UnloadWebToBackground()
		raw, _ := json.Marshal(graph.BuildSmokeSnapshot())
		fmt.Printf("MOTE_SMOKE_OK %s\n", string(raw))
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = graph.Shutdown(ctx)
	}

	if *smokeVerify && shouldBypassDesktopLoopForSmokeVerify(runtime.GOOS, os.Getenv("DISPLAY"), os.Getenv("WAYLAND_DISPLAY")) {
		runSmokeVerify()
		return
	}

	app.OnSecondInstance(func(args []string, _ string) {
		if target := extractUnlockArg(args); target != "" {
			_ = graph.SysToolsRuntime.OpenUnlockerWindow(target)
			return
		}
		if desktophost.ShouldStartSilently(false, false, false, true, args) {
			return
		}
		_ = graph.ReattachWebWindow()
	})
	app.OnOpenURL(func(rawURL string) {
		trimmed := strings.TrimSpace(rawURL)
		if trimmed == "" {
			return
		}
		_ = graph.ReattachWebWindow()
		graph.RPCServer.Broadcast("host.openURL", map[string]any{"url": trimmed})
	})
	app.OnWindowAllClosed(func() {})

	app.WhenReady(func() {
		if *smokeVerify {
			runSmokeVerify()
			app.Quit()
			return
		}

		desktophost.ConfigureMacOSAppMenu()
		_ = app.Dock.SetIcon(foundation.BuildAppIconPNG(256))
		app.OnActivate(func(hasVisibleWindows bool) {
			if !hasVisibleWindows {
				_ = graph.ReattachWebWindow()
			}
		})
		trayCallbacks := desktophost.TrayCallbacks{
			OnShowWindow: func() { _ = graph.ReattachWebWindow() },
			OnFeatureAction: func(actionID string) {
				_ = graph.HandleTrayAction(context.Background(), actionID)
			},
			OnCheckUpdate: func() {
				_ = graph.ReattachWebWindow()
				_, _ = graph.UpdaterRuntime.CheckAndPrepareUpdate(context.Background(), true)
			},
			OnExitApp: func() {
				coordinator.BeginExit(gracefulExitTimeout)
			},
		}
		tc := desktophost.NewTrayController(nil, trayCallbacks)
		trayCtrl.Store(tc)
		taskbarMgr.AttachSharedTrayController(tc)
		tc.ScheduleUpdate(graph.TrayContribution())
		desktophost.StartSystemTrayWithRetry(tc, trayCallbacks, wasOpenedAtLogin || explicitSilent)
		graph.NotifyDesktopNativeReady()
		settingsSnap := graph.SettingsRuntime.ReconcileStartupOnLaunch(context.Background())
		desktophost.ApplyMacOSDockVisibility(settingsSnap.Settings.Behavior.HideDockIcon)
		graph.SettingsRuntime.SetOnHideDockIconChanged(desktophost.ApplyMacOSDockVisibility)
		silentStart := desktophost.ShouldStartSilently(
			explicitSilent,
			*noWindow,
			wasOpenedAtLogin,
			settingsSnap.Settings.Behavior.StartMinimizedToTray,
			os.Args[1:],
		)

		if launchUnlockerOnly {
			_ = graph.UnloadWebToBackground()
			_ = graph.SysToolsRuntime.OpenUnlockerWindow(*unlockTarget)
		} else if !silentStart {
			_ = wvManager.OpenWindow(graph.RPCServer.BaseURL())
		} else {
			_ = graph.UnloadWebToBackground()
		}
	})

	app.OnWillQuit(func(_ *mygo.QuitEvent) {
		coordinator.OnWillQuit(gracefulExitTimeout)
	})

	if err = app.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Mote 运行时异常退出: %v\n", err)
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
	candidates = append(candidates, "/opt/mote/web-dist", "web/dist", "../web/dist")
	return candidates
}

func resolveStaticFS(customDir string) (*desktophost.PinnedStaticFS, error) {
	exePath, _ := os.Executable()
	candidates := staticFSCandidates(customDir, exePath)
	for _, dir := range candidates {
		indexPath := filepath.Join(dir, "index.html")
		if info, err := os.Stat(indexPath); err == nil && !info.IsDir() {
			return desktophost.NewPinnedStaticFS(dir), nil
		}
	}
	return nil, fmt.Errorf("未找到 index.html，已检查: %v", candidates)
}
