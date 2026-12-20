//go:build windows

package taskbar

import (
	"fmt"
	"syscall"
	"unsafe"

	"motehalo/backend/internal/core/i18n"
)

func (m *TaskbarOverlayManager) ensureOverlayWindowOnUIThread() error {
	m.mu.Lock()
	cur := m.hwnd
	dock := m.cfg.Dock
	m.mu.Unlock()
	if cur != 0 {
		if ok, _, _ := procIsWindow.Call(cur); ok != 0 {
			return nil
		}
	}

	var owner uintptr
	if dock != "floating" {
		tbCls, _ := syscall.UTF16PtrFromString("Shell_TrayWnd")
		owner, _, _ = procFindWindowW.Call(uintptr(unsafe.Pointer(tbCls)), 0)
	}

	ovCls, _ := syscall.UTF16PtrFromString(ovClassName)
	title, _ := syscall.UTF16PtrFromString("MoteHalo Taskbar Monitor")
	exStyle := uintptr(ovEX_TOPMOST | ovEX_TOOLWINDOW | ovEX_NOACTIVATE | ovEX_LAYERED)
	hwnd, _, err := procCreateWindowExW.Call(
		exStyle,
		uintptr(unsafe.Pointer(ovCls)),
		uintptr(unsafe.Pointer(title)),
		ovWS_POPUP,
		0, 0, 220, 38,
		owner, 0, m.hInst, 0,
	)
	if hwnd == 0 && owner != 0 {
		// 若跨权限 UIPI 拒绝直接带 Owner 创建，立即无 Owner 回退创建
		hwnd, _, err = procCreateWindowExW.Call(
			exStyle,
			uintptr(unsafe.Pointer(ovCls)),
			uintptr(unsafe.Pointer(title)),
			ovWS_POPUP,
			0, 0, 220, 38,
			0, 0, m.hInst, 0,
		)
	}
	if hwnd == 0 {
		return fmt.Errorf("%s", i18n.T("taskbar.win.createOverlayFailed", err))
	}

	actualOwner, _, _ := procGetWindow.Call(hwnd, ovGW_OWNER)
	bound := owner != 0 && actualOwner == owner
	m.boundOwnerHwnd = actualOwner
	m.winVisible = false
	m.hasPresented = false
	m.mu.Lock()
	m.hwnd = hwnd
	m.ownerBound = bound
	m.mu.Unlock()
	return nil
}

func (m *TaskbarOverlayManager) reconcileOwnerAndShellHook(hwnd, tbHwnd uintptr, dock string) {
	wantOwner := uintptr(0)
	if dock != "floating" {
		wantOwner = tbHwnd
	}
	if wantOwner != m.boundOwnerHwnd {
		_, _, _ = procSetWindowLongPtrW.Call(hwnd, ovGWLP_HWNDPARENT, wantOwner)
		actualOwner, _, _ := procGetWindow.Call(hwnd, ovGW_OWNER)
		m.boundOwnerHwnd = actualOwner
		bound := wantOwner != 0 && actualOwner == wantOwner
		m.mu.Lock()
		m.ownerBound = bound
		m.mu.Unlock()
	}

	if tbHwnd != 0 && tbHwnd != m.shellHookTbHwnd {
		if m.shellEventHook != 0 {
			_, _, _ = procUnhookWinEvent.Call(m.shellEventHook)
			m.shellEventHook = 0
		}
		var tbPid uint32
		tbTid, _, _ := procGetWindowThreadProcessId.Call(tbHwnd, uintptr(unsafe.Pointer(&tbPid)))
		if tbPid != 0 && tbTid != 0 {
			hook, _, _ := procSetWinEventHook.Call(
				ovEVENT_OBJECT_REORDER,
				ovEVENT_OBJECT_LOCATION,
				0,
				overlayShellEventPtr,
				uintptr(tbPid),
				tbTid,
				ovWINEVENT_FLAGS,
			)
			m.shellEventHook = hook
			m.shellHookTbHwnd = tbHwnd
		}
	}
}

func (m *TaskbarOverlayManager) ensureZOrderAboveTaskbar(hwnd uintptr) {
	m.mu.Lock()
	dock := m.cfg.Dock
	m.mu.Unlock()
	if dock == "floating" {
		return
	}
	tbCls, _ := syscall.UTF16PtrFromString("Shell_TrayWnd")
	tbHwnd, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(tbCls)), 0)
	if tbHwnd != 0 && !isWindowAbove(hwnd, tbHwnd) {
		_, _, _ = procSetWindowPos.Call(
			hwnd,
			ovHWND_TOPMOST,
			0, 0, 0, 0,
			ovSWP_NOMOVE|ovSWP_NOSIZE|ovSWP_NOACTIVATE|ovSWP_NOOWNERZORD|ovSWP_NOREDRAW,
		)
	}
}

func taskbarWinEventProc(_, _, _, _, _, _, _ uintptr) uintptr {
	activeOverlayMu.Lock()
	mgr := activeOverlayMgr
	activeOverlayMu.Unlock()
	if mgr == nil || !mgr.winVisible {
		return 0
	}
	mgr.mu.Lock()
	hwnd := mgr.hwnd
	sentinel := mgr.sentinelHwnd
	enabled := mgr.cfg.Enabled
	ownerBound := mgr.ownerBound
	mgr.mu.Unlock()
	if hwnd != 0 && enabled && !ownerBound {
		mgr.ensureZOrderAboveTaskbar(hwnd)
		if sentinel != 0 {
			_, _, _ = procSetTimer.Call(sentinel, ovTimerZOrderKick, ovZOrderKickMs, 0)
		}
	}
	return 0
}

func taskbarShellEventProc(_, _, eventHwnd, _, _, _, _ uintptr) uintptr {
	activeOverlayMu.Lock()
	mgr := activeOverlayMgr
	activeOverlayMu.Unlock()
	if mgr == nil || !mgr.winVisible {
		return 0
	}
	if eventHwnd != 0 && mgr.shellHookTbHwnd != 0 && eventHwnd != mgr.shellHookTbHwnd {
		return 0
	}
	mgr.mu.Lock()
	sentinel := mgr.sentinelHwnd
	mgr.mu.Unlock()
	if sentinel != 0 {
		_, _, _ = procSetTimer.Call(sentinel, ovTimerShellSync, ovShellSyncMs, 0)
	}
	return 0
}

func taskbarSentinelWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	activeOverlayMu.Lock()
	mgr := activeOverlayMgr
	activeOverlayMu.Unlock()
	if mgr == nil {
		r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
		return r
	}

	if msgTaskbarCreated != 0 && msg == msgTaskbarCreated {
		mgr.shellHookTbHwnd = 0
		mgr.boundOwnerHwnd = 0
		mgr.hasPresented = false
		_ = mgr.ensureOverlayWindowOnUIThread()
		mgr.syncWindowOnUIThread(true)
		return 0
	}

	switch msg {
	case ovMsgSync:
		mgr.syncWindowOnUIThread(false)
		return 0
	case ovMsgClose:
		_, _, _ = procKillTimer.Call(hwnd, ovTimerWatchdog)
		_, _, _ = procKillTimer.Call(hwnd, ovTimerZOrderKick)
		_, _, _ = procKillTimer.Call(hwnd, ovTimerRebind)
		_, _, _ = procKillTimer.Call(hwnd, ovTimerShellSync)
		mgr.mu.Lock()
		ov := mgr.hwnd
		mgr.mu.Unlock()
		if ov != 0 {
			_, _, _ = procDestroyWindow.Call(ov)
		}
		_, _, _ = procDestroyWindow.Call(hwnd)
		return 0
	case ovWM_TIMER:
		switch wParam {
		case ovTimerWatchdog:
			mgr.syncWindowOnUIThread(true)
		case ovTimerZOrderKick:
			_, _, _ = procKillTimer.Call(hwnd, ovTimerZOrderKick)
			mgr.mu.Lock()
			ov := mgr.hwnd
			mgr.mu.Unlock()
			if ov != 0 && mgr.winVisible {
				mgr.ensureZOrderAboveTaskbar(ov)
			}
		case ovTimerShellSync:
			_, _, _ = procKillTimer.Call(hwnd, ovTimerShellSync)
			mgr.syncWindowOnUIThread(true)
		case ovTimerRebind:
			if mgr.ensureOverlayWindowOnUIThread() == nil {
				_, _, _ = procKillTimer.Call(hwnd, ovTimerRebind)
				mgr.syncWindowOnUIThread(true)
			}
		}
		return 0
	case ovWM_SETTINGCHG:
		mgr.mu.Lock()
		mgr.systemLightTheme = readSystemTaskbarLightTheme()
		mgr.mu.Unlock()
		mgr.syncWindowOnUIThread(true)
		return 0
	case ovWM_DESTROY:
		if mgr.fgEventHook != 0 {
			_, _, _ = procUnhookWinEvent.Call(mgr.fgEventHook)
			mgr.fgEventHook = 0
		}
		if mgr.shellEventHook != 0 {
			_, _, _ = procUnhookWinEvent.Call(mgr.shellEventHook)
			mgr.shellEventHook = 0
		}
		mgr.releaseSurface()
		_, _, _ = procPostQuitMessage.Call(0)
		return 0
	}

	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}

func taskbarOverlayWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	activeOverlayMu.Lock()
	mgr := activeOverlayMgr
	activeOverlayMu.Unlock()
	if mgr == nil {
		r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
		return r
	}

	switch msg {
	case ovWM_ERASEBKGND:
		return 1
	case ovWM_MOUSEACT:
		return ovMA_NOACTIVATE
	case ovWM_WINDOWPOSCHANGING:
		mgr.mu.Lock()
		ownerBound := mgr.ownerBound
		dock := mgr.cfg.Dock
		mgr.mu.Unlock()
		if mgr.winVisible && !ownerBound && dock != "floating" && lParam != 0 {
			wp := (*winWINDOWPOS)(unsafe.Pointer(lParam)) //nolint:govet // Win32 WM_WINDOWPOSCHANGING passes C WINDOWPOS* via lParam
			if (wp.Flags & ovSWP_NOZORDER) == 0 {
				wp.HwndInsertAfter = ovHWND_TOPMOST
			}
		}
		return 0
	case ovWM_SETTINGCHG, ovWM_DPICHANGED:
		mgr.mu.Lock()
		mgr.systemLightTheme = readSystemTaskbarLightTheme()
		mgr.mu.Unlock()
		mgr.syncWindowOnUIThread(true)
		return 0
	case ovWM_LBUTTONDOWN:
		mgr.handleMouseDown(hwnd)
		return 0
	case ovWM_MOUSEMOVE:
		mgr.handleMouseMove(hwnd)
		return 0
	case ovWM_MOUSELEAVE:
		mgr.handleMouseLeave(hwnd)
		return 0
	case ovWM_LBUTTONUP:
		mgr.handleMouseUp(hwnd)
		return 0
	case ovWM_LBUTTONDBL:
		mgr.handleDoubleClick(hwnd)
		return 0
	case ovWM_MOUSEWHEEL:
		mgr.handleMouseWheel(hwnd, wParam)
		return 0
	case ovWM_RBUTTONUP:
		mgr.showContextMenu(hwnd)
		return 0
	case ovWM_DESTROY:
		mgr.releaseSurface()
		mgr.winVisible = false
		mgr.hasPresented = false
		mgr.boundOwnerHwnd = 0
		mgr.mu.Lock()
		if mgr.hwnd == hwnd {
			mgr.hwnd = 0
		}
		closing := mgr.closing
		sentinel := mgr.sentinelHwnd
		enabled := mgr.cfg.Enabled
		mgr.ownerBound = false
		mgr.mu.Unlock()
		if !closing && enabled && sentinel != 0 {
			_, _, _ = procSetTimer.Call(sentinel, ovTimerRebind, ovRebindMs, 0)
		}
		return 0
	}

	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}
