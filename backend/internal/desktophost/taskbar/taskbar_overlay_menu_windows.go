//go:build windows

package taskbar

import (
	"syscall"
	"unsafe"

	"mote/backend/internal/core/contract"
)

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

	dynamicActions := make(map[uintptr]string)
	nextDynID := uintptr(menuDynamicActionBase)

	addItem := func(target uintptr, id uintptr, label string, checked bool) {
		flags := uintptr(ovMF_STRING)
		if checked {
			flags |= ovMF_CHECKED
		}
		ptr, _ := syscall.UTF16PtrFromString(label)
		_, _, _ = procAppendMenuW.Call(target, flags, id, uintptr(unsafe.Pointer(ptr)))
	}
	addSep := func(target uintptr) {
		_, _, _ = procAppendMenuW.Call(target, ovMF_SEPARATOR, 0, 0)
	}

	// 1. 顶部：AI 账号零延迟原生快捷切号菜单（复用 AI 微内核 TrayContribution）
	if menuProvider != nil {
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
					addSep(subH)
					continue
				}
				cmdID := nextDynID
				nextDynID++
				if child.ActionID != "" {
					dynamicActions[cmdID] = child.ActionID
				}
				addItem(subH, cmdID, child.Label, child.Checked)
			}
			ptr, _ := syscall.UTF16PtrFromString(group.Label)
			_, _, _ = procAppendMenuW.Call(hMenu, ovMF_POPUP, subH, uintptr(unsafe.Pointer(ptr)))
			addedAI = true
		}
		if addedAI {
			addSep(hMenu)
		}
	}

	// 2. 显示模块自由勾选
	addItem(hMenu, menuToggleNet, "显示：实时网速", cfg.EffectiveShowNet())
	addItem(hMenu, menuToggleCpuRam, "显示：CPU & 内存（极简）", cfg.EffectiveShowCpuRam())
	addItem(hMenu, menuToggleAiQuota, "显示：AI 额度仪表", cfg.EffectiveShowAiQuota())
	addSep(hMenu)

	// 3. 外观与 AI 密度
	addItem(hMenu, menuSurfaceSeamless, "材质：原生无缝融合", cfg.EffectiveSurface() == "seamless")
	addItem(hMenu, menuSurfaceGlass, "材质：通透微玻璃", cfg.EffectiveSurface() == "glass")
	addItem(hMenu, menuAiModeCompact, "额度样式：超紧凑微点", cfg.AiQuotaMode == "compact")
	addItem(hMenu, menuAiModeRing, "额度样式：微圆环仪表", cfg.AiQuotaMode == "ring")
	addSep(hMenu)

	// 4. 停靠与锁定
	addItem(hMenu, menuDockLeft, "停靠：任务栏左下角", cfg.Dock == "left")
	addItem(hMenu, menuDockTrayLeft, "停靠：系统托盘左侧", cfg.Dock == "tray-left")
	addItem(hMenu, menuDockFloating, "停靠：桌面自由悬浮", cfg.Dock == "floating")
	addSep(hMenu)
	addItem(hMenu, menuToggleLock, "锁定位置（防误拖）", cfg.Locked)
	addItem(hMenu, menuToggleClickThrough, "鼠标穿透", cfg.ClickThrough)
	addSep(hMenu)
	addItem(hMenu, menuOpenSettings, "打开「系统工具」设置...", false)
	addItem(hMenu, menuHideOverlay, "隐藏任务栏监控条", false)

	var pt winPOINT
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	_, _, _ = procSetForegroundWindow.Call(hwnd)
	cmd, _, _ := procTrackPopupMenuEx.Call(
		hMenu,
		ovTPM_RETURNCMD|ovTPM_RIGHTBTN,
		uintptr(pt.X),
		uintptr(pt.Y),
		hwnd,
		0,
	)
	_, _, _ = procPostMessageW.Call(hwnd, ovWM_NULL, 0, 0)

	m.hovered = false
	m.hoverZone = OverlayHitZone{AISlot: -1}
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

	changed := true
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
		changed = false
	}
	if !changed {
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
