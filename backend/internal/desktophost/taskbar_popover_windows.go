//go:build windows

package desktophost

import (
	"math"
	"syscall"
	"unsafe"

	"github.com/egoist/mygo"

	"mote/backend/internal/core/contract"
	"mote/backend/internal/desktophost/taskbar"
)

type popWinRect struct {
	Left, Top, Right, Bottom int32
}

type popMonitorInfo struct {
	CbSize    uint32
	RcMonitor popWinRect
	RcWork    popWinRect
	DwFlags   uint32
}

var (
	popUser32             = syscall.NewLazyDLL("user32.dll")
	popDwmapi             = syscall.NewLazyDLL("dwmapi.dll")
	procPopMonitorFromPt  = popUser32.NewProc("MonitorFromPoint")
	procPopGetMonitorInfo = popUser32.NewProc("GetMonitorInfoW")
	procPopSetWindowPos   = popUser32.NewProc("SetWindowPos")
	procPopGetForeground  = popUser32.NewProc("GetForegroundWindow")
	procPopGetAncestor    = popUser32.NewProc("GetAncestor")
	procPopDwmSetAttr     = popDwmapi.NewProc("DwmSetWindowAttribute")
)

const (
	popGA_ROOT                = 2
	popDWMWA_CORNER_PREF      = 33
	popDWMWCP_ROUND           = 2
	popSWP_SHOWWINDOW         = 0x0040
	popHWND_TOPMOST           = ^uintptr(0)
	popMONITOR_DEFAULTTONEAR  = 2
)

func positionTaskbarPopoverNative(win *mygo.Window, anchor contract.TaskbarAnchorRect, logicalW, logicalH int) {
	if win == nil {
		return
	}
	hwnd := win.NativeHandle()
	if hwnd == 0 {
		return
	}
	// 启用 Win11 原生圆角窗口阴影
	pref := uint32(popDWMWCP_ROUND)
	_, _, _ = procPopDwmSetAttr.Call(hwnd, popDWMWA_CORNER_PREF, uintptr(unsafe.Pointer(&pref)), unsafe.Sizeof(pref))

	dpi := anchor.DPI
	if dpi <= 0 {
		dpi = 96
	}
	scale := float64(dpi) / 96.0
	w := int(math.Round(float64(logicalW) * scale))
	h := int(math.Round(float64(logicalH) * scale))
	gap := int(math.Round(8.0 * scale))
	margin := int(math.Round(10.0 * scale))

	anchorCenterX := (anchor.Left + anchor.Right) / 2
	if anchorCenterX == 0 && anchor.Top == 0 {
		return
	}

	// 获取锚点所在显示器工作区
	work := taskbar.OverlayRect{Left: 0, Top: 0, Right: 1920, Bottom: 1032}
	ptPacked := uintptr(uint32(anchorCenterX)) | (uintptr(uint32(anchor.Top)) << 32)
	if hMon, _, _ := procPopMonitorFromPt.Call(ptPacked, popMONITOR_DEFAULTTONEAR); hMon != 0 {
		mi := popMonitorInfo{CbSize: uint32(unsafe.Sizeof(popMonitorInfo{}))}
		if ok, _, _ := procPopGetMonitorInfo.Call(hMon, uintptr(unsafe.Pointer(&mi))); ok != 0 {
			work = taskbar.OverlayRect{
				Left:   int(mi.RcWork.Left),
				Top:    int(mi.RcWork.Top),
				Right:  int(mi.RcWork.Right),
				Bottom: int(mi.RcWork.Bottom),
			}
		}
	}

	x := anchorCenterX - w/2
	if x < work.Left+margin {
		x = work.Left + margin
	}
	if x+w > work.Right-margin {
		x = work.Right - margin - w
	}

	y := anchor.Top - h - gap
	if y < work.Top+margin {
		// 若上方空间不足（例如顶部任务栏），改弹到下方
		y = anchor.Bottom + gap
	}
	if y+h > work.Bottom-margin {
		y = work.Bottom - margin - h
	}
	if y < work.Top+margin {
		y = work.Top + margin
	}

	_, _, _ = procPopSetWindowPos.Call(
		hwnd,
		popHWND_TOPMOST,
		uintptr(int32(x)),
		uintptr(int32(y)),
		uintptr(int32(w)),
		uintptr(int32(h)),
		popSWP_SHOWWINDOW,
	)
}

func isPopoverWindowFocused(win *mygo.Window) bool {
	if win == nil {
		return false
	}
	popoverHwnd := win.NativeHandle()
	if popoverHwnd == 0 {
		return false
	}
	fg, _, _ := procPopGetForeground.Call()
	if fg == 0 {
		return false
	}
	if fg == popoverHwnd {
		return true
	}
	root, _, _ := procPopGetAncestor.Call(fg, popGA_ROOT)
	return root == popoverHwnd
}
