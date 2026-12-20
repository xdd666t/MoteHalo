package desktophost

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/i18n"
	_ "motehalo/backend/internal/desktophost/locales"
)

const (
	CloseActionUnloadToTray = "unload_to_tray"
	CloseActionExitAll      = "exit_all"
)

func DecideWindowCloseAction(closeToTray bool, hasActiveBackgroundWork bool) string {
	if hasActiveBackgroundWork || closeToTray {
		return CloseActionUnloadToTray
	}
	return CloseActionExitAll
}

func HasSilentLaunchArg(args []string) bool {
	for _, a := range args {
		low := strings.ToLower(strings.TrimSpace(a))
		if low == "--silent" || low == "--startup" || low == "--minimized" || low == "--background" {
			return true
		}
	}
	return false
}

func ShouldStartSilently(flagSilent, noWindow, openedAtLogin, startMinimizedToTray bool, args []string) bool {
	if flagSilent || noWindow || HasSilentLaunchArg(args) {
		return true
	}
	if openedAtLogin {
		return startMinimizedToTray
	}
	return false
}

type TrayCallbacks struct {
	OnShowWindow    func()
	OnFeatureAction func(actionID string)
	OnCheckUpdate   func()
	OnExitApp       func()
}

// ExitHooks 定义完整退出链路的可测试分层动作。
// 约定先立即销毁系统托盘与任务栏监控条（让视觉图标零延迟消失），再卸载窗口并有界收敛后台运行时，最后退出消息循环。
type ExitHooks struct {
	CloseTray       func()
	CloseTaskbar    func()
	CloseWindows    func()
	UnsubscribeIPC  func()
	ShutdownBackend func(ctx context.Context)
	QuitLoop        func()
}

// ExitCoordinator 统一协调托盘菜单退出、关窗退出、运行时主动退出与系统 OnWillQuit，
// 保证“视觉立退 -> 后台有界收敛 -> 消息循环退出”严格有序且全链路幂等。
type ExitCoordinator struct {
	hooks       ExitHooks
	uiOnce      sync.Once
	backendOnce sync.Once
	exitOnce    sync.Once
}

func NewExitCoordinator(hooks ExitHooks) *ExitCoordinator {
	return &ExitCoordinator{hooks: hooks}
}

// TeardownUI 立即移除托盘图标、任务栏监控条并关闭所有宿主窗口（幂等，仅执行一次）。
func (c *ExitCoordinator) TeardownUI() {
	if c == nil {
		return
	}
	c.uiOnce.Do(func() {
		if c.hooks.CloseTray != nil {
			c.hooks.CloseTray()
		}
		if c.hooks.CloseTaskbar != nil {
			c.hooks.CloseTaskbar()
		}
		if c.hooks.CloseWindows != nil {
			c.hooks.CloseWindows()
		}
		if c.hooks.UnsubscribeIPC != nil {
			c.hooks.UnsubscribeIPC()
		}
	})
}

// ShutdownBackend 在严格时间上限内收敛全部后台运行时与本地持久化资源（幂等，仅执行一次）。
func (c *ExitCoordinator) ShutdownBackend(timeout time.Duration) {
	if c == nil {
		return
	}
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	c.backendOnce.Do(func() {
		if c.hooks.ShutdownBackend == nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		c.hooks.ShutdownBackend(ctx)
	})
}

// BeginExit 由用户点击“彻底退出”或主动退出路径触发：先立即卸载视觉入口，再有界停机，最后结束主事件循环。
func (c *ExitCoordinator) BeginExit(timeout time.Duration) {
	if c == nil {
		return
	}
	c.exitOnce.Do(func() {
		c.TeardownUI()
		c.ShutdownBackend(timeout)
		if c.hooks.QuitLoop != nil {
			c.hooks.QuitLoop()
		}
	})
}

// OnWillQuit 挂载至 mygo.App.OnWillQuit；若已走过 BeginExit 则自动零耗时跳过，否则补齐完整退出收尾。
func (c *ExitCoordinator) OnWillQuit(timeout time.Duration) {
	if c == nil {
		return
	}
	c.TeardownUI()
	c.ShutdownBackend(timeout)
}

func SetupSystemTray(cb TrayCallbacks) (*mygo.Tray, error) {
	if !foundation.IsDesktopNativeReady() {
		return nil, nil
	}
	menu := mygo.NewMenu(BuildTrayMenuItems(nil, cb))

	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID:      "motehalo_tray",
		Icon:    foundation.BuildAppIconPNG(64),
		Title:   "MoteHalo",
		ToolTip: i18n.T("desktophost.tray.defaultTooltip"),
		Menu:    menu,
	})
	if err != nil {
		return nil, err
	}
	tray.OnClick(func() {
		if cb.OnShowWindow != nil {
			go cb.OnShowWindow()
		}
	})
	return tray, nil
}

// StartSystemTrayWithRetry 同步挂载托盘；若处于 Windows 登录早期通知区尚未就绪或首次挂载失败，则在后台有界重试补挂。
func StartSystemTrayWithRetry(ctrl *TrayController, cb TrayCallbacks, earlyBoot bool) {
	if ctrl == nil || !foundation.IsDesktopNativeReady() {
		return
	}
	routed := cb
	routed.OnShowWindow = ctrl.HandleLeftClick
	if !earlyBoot || IsShellTrayReady() {
		if tray, err := SetupSystemTray(routed); err == nil && tray != nil {
			ctrl.AttachTray(tray)
			return
		}
	}
	ctrl.StartAttachRetry(func() (*mygo.Tray, error) {
		if !IsShellTrayReady() {
			return nil, nil
		}
		return SetupSystemTray(routed)
	}, []time.Duration{
		250 * time.Millisecond,
		500 * time.Millisecond,
		1 * time.Second,
		2 * time.Second,
		4 * time.Second,
		5 * time.Second,
	})
}
