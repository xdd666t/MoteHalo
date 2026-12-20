//go:build !windows

package desktophost

import (
	"os"
	"path/filepath"
	"runtime"

	"github.com/egoist/mygo"

	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/i18n"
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
			Detail:         i18n.T("desktophost.startup.enabled"),
		}
	}
	return foundation.StartupStatus{
		State:          foundation.StartupStateDisabled,
		Enabled:        false,
		CurrentExePath: curExe,
		Detail:         i18n.T("desktophost.startup.disabled"),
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
