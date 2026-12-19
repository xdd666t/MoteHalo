//go:build !windows

package desktophost

import (
	"os"
	"path/filepath"
	"runtime"

	"github.com/egoist/mygo"

	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/desktophost/taskbar/overlay"
)

func inspectOpenAtLoginNative() foundation.StartupStatus {
	curExe := ""
	if exe, err := os.Executable(); err == nil {
		if realPath, err := filepath.EvalSymlinks(exe); err == nil {
			exe = realPath
		}
		curExe = filepath.Clean(exe)
	}
	if mygo.App.OpenAtLogin() {
		return foundation.StartupStatus{
			State:          foundation.StartupStateEnabled,
			Enabled:        true,
			RegisteredPath: curExe,
			CurrentExePath: curExe,
			Detail:         "已生效，系统登录后自动启动当前程序",
		}
	}
	return foundation.StartupStatus{
		State:          foundation.StartupStateDisabled,
		Enabled:        false,
		CurrentExePath: curExe,
		Detail:         "未启用开机自启",
	}
}

func positionTaskbarPopoverNative(win *mygo.Window, anchor contract.TaskbarAnchorRect, logicalW, logicalH int) {
	if win == nil || win.IsDestroyed() {
		return
	}
	work := mygo.Screen.PrimaryDisplay().WorkArea
	x, y := overlay.ComputeUnixPopoverPosition(work.X, work.Y, work.Width, work.Height, anchor, logicalW, logicalH, runtime.GOOS == "darwin")
	win.SetPosition(x, y)
}

func isPopoverWindowFocused(win *mygo.Window) bool {
	if win == nil || win.IsDestroyed() {
		return false
	}
	return win.IsFocused()
}

// IsShellTrayReady 在非 Windows 平台默认就绪。
func IsShellTrayReady() bool {
	return true
}

func applyUsageWindowCorners(_ uintptr) {}

func bringWindowToFront(_ uintptr, _ bool) {}
