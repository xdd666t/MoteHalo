//go:build !windows

package desktophost

import (
	"runtime"

	"github.com/egoist/mygo"

	"mote/backend/internal/core/contract"
	"mote/backend/internal/desktophost/taskbar"
)

func positionTaskbarPopoverNative(win *mygo.Window, anchor contract.TaskbarAnchorRect, logicalW, logicalH int) {
	if win == nil || win.IsDestroyed() {
		return
	}
	work := mygo.Screen.PrimaryDisplay().WorkArea
	x, y := taskbar.ComputeUnixPopoverPosition(work.X, work.Y, work.Width, work.Height, anchor, logicalW, logicalH, runtime.GOOS == "darwin")
	win.SetPosition(x, y)
}

func isPopoverWindowFocused(win *mygo.Window) bool {
	if win == nil || win.IsDestroyed() {
		return false
	}
	return win.IsFocused()
}
