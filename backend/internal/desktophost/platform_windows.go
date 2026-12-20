//go:build windows

package desktophost

import (
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows/registry"

	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/desktophost/taskbar/overlay"
)

const (
	winStartupRunKey         = `Software\Microsoft\Windows\CurrentVersion\Run`
	winStartupApprovedKey    = `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`
	winStartupAppID          = "io.github.xdd666t.motehalo"
	legacyWinStartupAppID    = "io.github.xdd666t.mote"
	winStartupLoginArg       = "--mygo-opened-at-login"
	popGA_ROOT               = 2
	popDWMWA_CORNER_PREF     = 33
	popDWMWCP_ROUND          = 2
	popSWP_SHOWWINDOW        = 0x0040
	popHWND_TOPMOST          = ^uintptr(0)
	popMONITOR_DEFAULTTONEAR = 2
	fgSWRestore              = 9
	fgHWNDTopmost            = ^uintptr(0) // -1
	fgSWPNoSize              = 0x0001
	fgSWPNoMove              = 0x0002
	fgSWPShowWindow          = 0x0040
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
	popUser32                      = syscall.NewLazyDLL("user32.dll")
	popDwmapi                      = syscall.NewLazyDLL("dwmapi.dll")
	fgKernel32                     = syscall.NewLazyDLL("kernel32.dll")
	procPopMonitorFromPt           = popUser32.NewProc("MonitorFromPoint")
	procPopGetMonitorInfo          = popUser32.NewProc("GetMonitorInfoW")
	procPopSetWindowPos            = popUser32.NewProc("SetWindowPos")
	procPopGetForeground           = popUser32.NewProc("GetForegroundWindow")
	procPopGetAncestor             = popUser32.NewProc("GetAncestor")
	procPopDwmSetAttr              = popDwmapi.NewProc("DwmSetWindowAttribute")
	procTrayFindWindow             = popUser32.NewProc("FindWindowW")
	procTrayFindChild              = popUser32.NewProc("FindWindowExW")
	procFgIsIconic                 = popUser32.NewProc("IsIconic")
	procFgShowWindow               = popUser32.NewProc("ShowWindow")
	procFgBringWindowToTop         = popUser32.NewProc("BringWindowToTop")
	procFgSetForegroundWindow      = popUser32.NewProc("SetForegroundWindow")
	procFgGetWindowThreadProcessId = popUser32.NewProc("GetWindowThreadProcessId")
	procFgAttachThreadInput        = popUser32.NewProc("AttachThreadInput")
	procFgGetCurrentThreadId       = fgKernel32.NewProc("GetCurrentThreadId")
)

func inspectOpenAtLoginNative() foundation.StartupStatus {
	curExe := resolveCurrentExecutablePath()
	for _, name := range startupRegistryValueNames() {
		cmd, ok := readHKCUStringValue(winStartupRunKey, name)
		if !ok || strings.TrimSpace(cmd) == "" {
			continue
		}
		regPath := extractExePathFromRunCommand(cmd)
		if isStartupBlockedInApproved(name) {
			return foundation.StartupStatus{
				State:          foundation.StartupStateBlockedBySystem,
				Enabled:        false,
				RegisteredPath: regPath,
				CurrentExePath: curExe,
				Detail:         i18n.T("desktophost.startup.blocked"),
			}
		}
		expected := buildExpectedRunCommand(curExe)
		if expected == "" || !strings.EqualFold(strings.TrimSpace(cmd), expected) {
			return foundation.StartupStatus{
				State:          foundation.StartupStateStalePath,
				Enabled:        false,
				RegisteredPath: regPath,
				CurrentExePath: curExe,
				Detail:         i18n.T("desktophost.startup.stale"),
			}
		}
		return foundation.StartupStatus{
			State:          foundation.StartupStateEnabled,
			Enabled:        true,
			RegisteredPath: regPath,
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

func startupRegistryValueNames() []string {
	primary := winStartupAppID
	if !mygo.App.IsPackaged() {
		if appName := strings.TrimSpace(mygo.App.Name()); appName != "" {
			return []string{appName, winStartupAppID, legacyWinStartupAppID}
		}
	}
	names := []string{primary}
	if appName := strings.TrimSpace(mygo.App.Name()); appName != "" && !strings.EqualFold(appName, primary) {
		names = append(names, appName)
	}
	names = append(names, legacyWinStartupAppID)
	return names
}

func resolveCurrentExecutablePath() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if realPath, err := filepath.EvalSymlinks(exe); err == nil {
		exe = realPath
	}
	return filepath.Clean(exe)
}

func buildExpectedRunCommand(exe string) string {
	clean := strings.TrimSpace(exe)
	if clean == "" {
		return ""
	}
	return `"` + clean + `" ` + winStartupLoginArg
}

func extractExePathFromRunCommand(cmd string) string {
	trimmed := strings.TrimSpace(cmd)
	if trimmed == "" {
		return ""
	}
	if strings.HasPrefix(trimmed, `"`) {
		rest := trimmed[1:]
		if end := strings.Index(rest, `"`); end > 0 {
			return filepath.Clean(strings.TrimSpace(rest[:end]))
		}
	}
	if idx := strings.Index(trimmed, " "); idx > 0 {
		return filepath.Clean(strings.TrimSpace(trimmed[:idx]))
	}
	return filepath.Clean(trimmed)
}

func readHKCUStringValue(subkey, name string) (string, bool) {
	k, err := registry.OpenKey(registry.CURRENT_USER, subkey, registry.QUERY_VALUE)
	if err != nil {
		return "", false
	}
	defer k.Close()
	val, _, err := k.GetStringValue(name)
	if err != nil {
		return "", false
	}
	return val, true
}

func isStartupBlockedInApproved(name string) bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, winStartupApprovedKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	raw, _, err := k.GetBinaryValue(name)
	if err != nil || len(raw) == 0 {
		return false
	}
	// Windows StartupApproved 首字节奇数表示在任务管理器中被禁用（0x03/0x07 等），偶数（0x02）表示启用。
	return raw[0]&1 == 1
}

func positionTaskbarPopoverNative(win *mygo.Window, anchor contract.TaskbarAnchorRect, logicalW, logicalH int) {
	if win == nil {
		return
	}
	hwnd := win.NativeHandle()
	if hwnd == 0 {
		return
	}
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

	work := overlay.OverlayRect{Left: 0, Top: 0, Right: 1920, Bottom: 1032}
	ptPacked := uintptr(uint32(anchorCenterX)) | (uintptr(uint32(anchor.Top)) << 32)
	if hMon, _, _ := procPopMonitorFromPt.Call(ptPacked, popMONITOR_DEFAULTTONEAR); hMon != 0 {
		mi := popMonitorInfo{CbSize: uint32(unsafe.Sizeof(popMonitorInfo{}))}
		if ok, _, _ := procPopGetMonitorInfo.Call(hMon, uintptr(unsafe.Pointer(&mi))); ok != 0 {
			work = overlay.OverlayRect{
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

// IsShellTrayReady 检测 Windows 任务栏与系统托盘通知区是否已完成初始化，避免登录早期 NIM_ADD 静默丢失图标。
func IsShellTrayReady() bool {
	tbCls, err := syscall.UTF16PtrFromString("Shell_TrayWnd")
	if err != nil {
		return true
	}
	tbHwnd, _, _ := procTrayFindWindow.Call(uintptr(unsafe.Pointer(tbCls)), 0)
	if tbHwnd == 0 {
		return false
	}
	notifyCls, err := syscall.UTF16PtrFromString("TrayNotifyWnd")
	if err != nil {
		return true
	}
	notifyHwnd, _, _ := procTrayFindChild.Call(tbHwnd, 0, uintptr(unsafe.Pointer(notifyCls)), 0)
	return notifyHwnd != 0
}

func applyUsageWindowCorners(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	pref := uint32(popDWMWCP_ROUND)
	_, _, _ = procPopDwmSetAttr.Call(hwnd, popDWMWA_CORNER_PREF, uintptr(unsafe.Pointer(&pref)), unsafe.Sizeof(pref))
}

// bringWindowToFront 确保窗口在 Windows 下解除最小化、应用 TOPMOST 层级，并尽可能突破后台进程前台激活锁聚焦到最前。
func bringWindowToFront(hwnd uintptr, alwaysOnTop bool) {
	if hwnd == 0 {
		return
	}
	if iconic, _, _ := procFgIsIconic.Call(hwnd); iconic != 0 {
		_, _, _ = procFgShowWindow.Call(hwnd, fgSWRestore)
	}
	if alwaysOnTop {
		_, _, _ = procPopSetWindowPos.Call(hwnd, fgHWNDTopmost, 0, 0, 0, 0, fgSWPNoMove|fgSWPNoSize|fgSWPShowWindow)
	}
	_, _, _ = procFgBringWindowToTop.Call(hwnd)
	_, _, _ = procFgSetForegroundWindow.Call(hwnd)

	fg, _, _ := procPopGetForeground.Call()
	if fg == hwnd {
		return
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	curTid, _, _ := procFgGetCurrentThreadId.Call()
	var fgTid uintptr
	if fg != 0 {
		fgTid, _, _ = procFgGetWindowThreadProcessId.Call(fg, 0)
	}
	winTid, _, _ := procFgGetWindowThreadProcessId.Call(hwnd, 0)

	attachedFg := false
	if fgTid != 0 && fgTid != curTid {
		if r, _, _ := procFgAttachThreadInput.Call(curTid, fgTid, 1); r != 0 {
			attachedFg = true
			defer func() {
				_, _, _ = procFgAttachThreadInput.Call(curTid, fgTid, 0)
			}()
		}
	}
	if winTid != 0 && winTid != curTid && winTid != fgTid {
		if r, _, _ := procFgAttachThreadInput.Call(curTid, winTid, 1); r != 0 {
			defer func() {
				_, _, _ = procFgAttachThreadInput.Call(curTid, winTid, 0)
			}()
		}
	}

	if alwaysOnTop {
		_, _, _ = procPopSetWindowPos.Call(hwnd, fgHWNDTopmost, 0, 0, 0, 0, fgSWPNoMove|fgSWPNoSize|fgSWPShowWindow)
	}
	if attachedFg || winTid != 0 {
		_, _, _ = procFgBringWindowToTop.Call(hwnd)
		_, _, _ = procFgSetForegroundWindow.Call(hwnd)
	}
}
