//go:build windows

package taskbar

import (
	"syscall"
	"unsafe"

	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/desktophost/taskbar/overlay"
)

func appendMenuString(target uintptr, id uintptr, label string, checked bool) {
	flags := uintptr(ovMF_STRING)
	if checked {
		flags |= ovMF_CHECKED
	}
	ptr, _ := syscall.UTF16PtrFromString(label)
	_, _, _ = procAppendMenuW.Call(target, flags, id, uintptr(unsafe.Pointer(ptr)))
}

func appendMenuSeparator(target uintptr) {
	_, _, _ = procAppendMenuW.Call(target, ovMF_SEPARATOR, 0, 0)
}

func appendAIQuotaSubmenus(hMenu uintptr, menuProvider func() contract.TrayContribution) map[uintptr]string {
	dynamicActions := make(map[uintptr]string)
	if menuProvider == nil {
		return dynamicActions
	}
	nextDynID := uintptr(menuDynamicActionBase)
	contrib := menuProvider()
	addedAI := false
	for _, group := range contrib.Items {
		if len(group.Submenu) == 0 {
			continue
		}
		subH, _, _ := procCreatePopupMenu.Call()
		if subH == 0 {
			continue
		}
		for _, child := range group.Submenu {
			if child.Separator {
				appendMenuSeparator(subH)
				continue
			}
			cmdID := nextDynID
			nextDynID++
			if child.ActionID != "" {
				dynamicActions[cmdID] = child.ActionID
			}
			appendMenuString(subH, cmdID, child.Label, child.Checked)
		}
		ptr, _ := syscall.UTF16PtrFromString(group.Label)
		_, _, _ = procAppendMenuW.Call(hMenu, ovMF_POPUP, subH, uintptr(unsafe.Pointer(ptr)))
		addedAI = true
	}
	if addedAI {
		appendMenuSeparator(hMenu)
	}
	return dynamicActions
}

func populateStandardOverlayMenu(hMenu uintptr, cfg contract.TaskbarMonitorConfig) {
	appendMenuString(hMenu, menuToggleNet, i18n.T("taskbar.win.showNet"), cfg.EffectiveShowNet())
	appendMenuString(hMenu, menuToggleCpuRam, i18n.T("taskbar.win.showCpuRam"), cfg.EffectiveShowCpuRam())
	appendMenuString(hMenu, menuToggleAiQuota, i18n.T("taskbar.win.showAiQuota"), cfg.EffectiveShowAiQuota())
	appendMenuSeparator(hMenu)

	appendMenuString(hMenu, menuSurfaceSeamless, i18n.T("taskbar.win.surfaceSeamless"), cfg.EffectiveSurface() == "seamless")
	appendMenuString(hMenu, menuSurfaceGlass, i18n.T("taskbar.win.surfaceGlass"), cfg.EffectiveSurface() == "glass")
	appendMenuString(hMenu, menuAiModeCompact, i18n.T("taskbar.win.aiModeCompact"), cfg.AiQuotaMode == "compact")
	appendMenuString(hMenu, menuAiModeRing, i18n.T("taskbar.win.aiModeRing"), cfg.AiQuotaMode == "ring")
	appendMenuSeparator(hMenu)

	appendMenuString(hMenu, menuDockLeft, i18n.T("taskbar.win.dockLeft"), cfg.Dock == "left")
	appendMenuString(hMenu, menuDockTrayLeft, i18n.T("taskbar.win.dockTrayLeft"), cfg.Dock == "tray-left")
	appendMenuString(hMenu, menuDockFloating, i18n.T("taskbar.win.dockFloating"), cfg.Dock == "floating")
	appendMenuSeparator(hMenu)

	appendMenuString(hMenu, menuToggleLock, i18n.T("taskbar.win.lock"), cfg.Locked)
	appendMenuString(hMenu, menuToggleClickThrough, i18n.T("taskbar.win.clickThrough"), cfg.ClickThrough)
	appendMenuSeparator(hMenu)
	appendMenuString(hMenu, menuOpenSettings, i18n.T("taskbar.win.openSettings"), false)
	appendMenuString(hMenu, menuHideOverlay, i18n.T("taskbar.win.hideOverlay"), false)
}

func applyOverlayMenuConfigCommand(cfg *contract.TaskbarMonitorConfig, cmd uintptr) bool {
	switch cmd {
	case menuToggleNet:
		cfg.ShowNet = contract.BoolPtr(!cfg.EffectiveShowNet())
	case menuToggleCpuRam:
		cfg.ShowCpuRam = contract.BoolPtr(!cfg.EffectiveShowCpuRam())
	case menuToggleAiQuota:
		cfg.ShowAiQuota = contract.BoolPtr(!cfg.EffectiveShowAiQuota())
	case menuSurfaceSeamless:
		cfg.Surface = "seamless"
	case menuSurfaceGlass:
		cfg.Surface = "glass"
	case menuAiModeRing:
		cfg.AiQuotaMode = "ring"
	case menuAiModeCompact:
		cfg.AiQuotaMode = "compact"
	case menuDockLeft:
		cfg.Dock = "left"
	case menuDockTrayLeft:
		cfg.Dock = "tray-left"
	case menuDockFloating:
		cfg.Dock = "floating"
	case menuToggleLock:
		cfg.Locked = !cfg.Locked
	case menuToggleClickThrough:
		cfg.ClickThrough = !cfg.ClickThrough
	case menuHideOverlay:
		cfg.Enabled = false
	default:
		return false
	}
	return true
}

func (m *TaskbarOverlayManager) showContextMenu(hwnd uintptr) {
	m.mu.Lock()
	cfg := contract.NormalizeTaskbarMonitorConfig(m.cfg)
	menuProvider := m.quotaMenuProvider
	actionHandler := m.trayActionHandler
	m.mu.Unlock()

	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return
	}
	defer procDestroyMenu.Call(hMenu)

	dynamicActions := appendAIQuotaSubmenus(hMenu, menuProvider)
	populateStandardOverlayMenu(hMenu, cfg)

	var pt winPOINT
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	_, _, _ = procSetForegroundWindow.Call(hwnd)
	cmd, _, _ := procTrackPopupMenuEx.Call(hMenu, ovTPM_RETURNCMD|ovTPM_RIGHTBTN, uintptr(pt.X), uintptr(pt.Y), hwnd, 0)
	_, _, _ = procPostMessageW.Call(hwnd, ovWM_NULL, 0, 0)

	m.hovered = false
	m.hoverZone = overlay.OverlayHitZone{AISlot: -1}
	m.trackingLeave = false

	if cmd == 0 {
		m.syncWindowOnUIThread(false)
		return
	}
	if actionID, ok := dynamicActions[cmd]; ok {
		m.syncWindowOnUIThread(false)
		if actionHandler != nil && actionID != "" {
			go actionHandler(actionID)
		}
		return
	}
	if cmd == menuOpenSettings {
		m.syncWindowOnUIThread(false)
		m.triggerOpenSettings()
		return
	}
	if !applyOverlayMenuConfigCommand(&cfg, cmd) {
		m.syncWindowOnUIThread(false)
		return
	}
	cfg = contract.NormalizeTaskbarMonitorConfig(cfg)
	m.mu.Lock()
	m.cfg = cfg
	cb := m.onConfigChanged
	m.mu.Unlock()
	m.syncWindowOnUIThread(true)
	if cb != nil {
		go cb(cfg)
	}
}
