//go:build windows

package wininspect

import (
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	swShow    = 5
	swRestore = 9
	gwOwner   = 4
	wmClose   = 0x0010
)

var (
	user32DLL                    = windows.NewLazySystemDLL("user32.dll")
	procEnumWindows              = user32DLL.NewProc("EnumWindows")
	procGetWindowThreadProcessID = user32DLL.NewProc("GetWindowThreadProcessId")
	procIsWindowVisible          = user32DLL.NewProc("IsWindowVisible")
	procGetWindow                = user32DLL.NewProc("GetWindow")
	procIsIconic                 = user32DLL.NewProc("IsIconic")
	procShowWindow               = user32DLL.NewProc("ShowWindow")
	procBringWindowToTop         = user32DLL.NewProc("BringWindowToTop")
	procSetForegroundWindow      = user32DLL.NewProc("SetForegroundWindow")
	procGetForegroundWindow      = user32DLL.NewProc("GetForegroundWindow")
	procIsWindow                 = user32DLL.NewProc("IsWindow")
	procPostMessageW             = user32DLL.NewProc("PostMessageW")
	procGetWindowTextLengthW     = user32DLL.NewProc("GetWindowTextLengthW")
	procGetClassNameW            = user32DLL.NewProc("GetClassNameW")

	focusWindowMu           sync.Mutex
	focusWindowPIDs         map[uint32]struct{}
	focusWindowPrimaryHWND  uintptr
	focusWindowFallbackHWND uintptr
	focusEnumCallback       = syscall.NewCallback(focusEnumWindowsProc)

	closeWindowMu           sync.Mutex
	closeWindowPIDs         map[uint32]struct{}
	closeWindowIncludeHiddn bool
	closeWindowSent         int
	closeEnumCallback       = syscall.NewCallback(closeEnumWindowsProc)
)

func closeEnumWindowsProc(hwnd uintptr, _ uintptr) uintptr {
	var pid uint32
	_, _, _ = procGetWindowThreadProcessID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if _, ok := closeWindowPIDs[pid]; !ok {
		return 1
	}
	owner, _, _ := procGetWindow.Call(hwnd, uintptr(gwOwner))
	if owner != 0 {
		return 1
	}
	vis, _, _ := procIsWindowVisible.Call(hwnd)
	if vis == 0 && (!closeWindowIncludeHiddn || !isGracefulHiddenMainWindow(hwnd)) {
		return 1
	}
	_, _, _ = procPostMessageW.Call(hwnd, wmClose, 0, 0)
	closeWindowSent++
	return 1
}

func isGracefulHiddenMainWindow(hwnd uintptr) bool {
	titleLen, _, _ := procGetWindowTextLengthW.Call(hwnd)
	if titleLen > 0 {
		return true
	}
	var cls [64]uint16
	n, _, _ := procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&cls[0])), uintptr(len(cls)))
	if n == 0 {
		return false
	}
	return strings.HasPrefix(windows.UTF16ToString(cls[:n]), "Chrome_WidgetWin_")
}

// PostCloseToPIDs 向指定 PID 集合的顶层无主窗口投递 WM_CLOSE（支持托盘隐藏主窗回退）。
func PostCloseToPIDs(pids []uint32, includeHidden bool) int {
	if len(pids) == 0 {
		return 0
	}
	set := make(map[uint32]struct{}, len(pids))
	for _, p := range pids {
		set[p] = struct{}{}
	}
	closeWindowMu.Lock()
	closeWindowPIDs = set
	closeWindowIncludeHiddn = includeHidden
	closeWindowSent = 0
	_, _, _ = procEnumWindows.Call(closeEnumCallback, 0)
	sent := closeWindowSent
	closeWindowPIDs = nil
	closeWindowIncludeHiddn = false
	closeWindowMu.Unlock()
	return sent
}

// CaptureForegroundWindow 捕获当前前台焦点窗口句柄与所属 PID。
func CaptureForegroundWindow() (uintptr, uint32) {
	hwnd, _, _ := procGetForegroundWindow.Call()
	if hwnd == 0 {
		return 0, 0
	}
	var pid uint32
	_, _, _ = procGetWindowThreadProcessID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	return hwnd, pid
}

// RestoreForegroundWindow 若目标句柄仍有效且可见，则温和归还前台焦点。
func RestoreForegroundWindow(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	valid, _, _ := procIsWindow.Call(hwnd)
	if valid == 0 {
		return false
	}
	vis, _, _ := procIsWindowVisible.Call(hwnd)
	if vis == 0 {
		return false
	}
	r1, _, _ := procSetForegroundWindow.Call(hwnd)
	return r1 != 0
}

func focusEnumWindowsProc(hwnd uintptr, _ uintptr) uintptr {
	var winPID uint32
	_, _, _ = procGetWindowThreadProcessID.Call(hwnd, uintptr(unsafe.Pointer(&winPID)))
	if _, ok := focusWindowPIDs[winPID]; !ok {
		return 1
	}
	vis, _, _ := procIsWindowVisible.Call(hwnd)
	if vis == 0 {
		return 1
	}
	owner, _, _ := procGetWindow.Call(hwnd, uintptr(gwOwner))
	if owner == 0 && focusWindowPrimaryHWND == 0 {
		focusWindowPrimaryHWND = hwnd
		return 0
	}
	if focusWindowFallbackHWND == 0 {
		focusWindowFallbackHWND = hwnd
	}
	return 1
}

// FocusWindowByPIDSet 将目标 PID 集合的可见顶层窗口置前聚焦。
func FocusWindowByPIDSet(tree map[uint32]struct{}) bool {
	if len(tree) == 0 {
		return false
	}
	focusWindowMu.Lock()
	focusWindowPIDs = tree
	focusWindowPrimaryHWND = 0
	focusWindowFallbackHWND = 0
	_, _, _ = procEnumWindows.Call(focusEnumCallback, 0)
	target := focusWindowPrimaryHWND
	if target == 0 {
		target = focusWindowFallbackHWND
	}
	focusWindowPIDs = nil
	focusWindowMu.Unlock()
	if target == 0 {
		return false
	}
	iconic, _, _ := procIsIconic.Call(target)
	if iconic != 0 {
		_, _, _ = procShowWindow.Call(target, uintptr(swRestore))
	} else {
		_, _, _ = procShowWindow.Call(target, uintptr(swShow))
	}
	_, _, _ = procBringWindowToTop.Call(target)
	_, _, _ = procSetForegroundWindow.Call(target)
	return true
}
