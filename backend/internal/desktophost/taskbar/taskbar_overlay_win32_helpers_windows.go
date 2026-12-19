//go:build windows

package taskbar

import (
	"fmt"
	"image"
	"math"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows/registry"

	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/desktophost/taskbar/overlay"
)

func buildOverlayRenderKey(
	plan overlay.OverlayLayoutPlan,
	dpi int,
	cfg contract.TaskbarMonitorConfig,
	sample contract.SystemMetricsSample,
	light, hovered bool,
	hoverZone overlay.OverlayHitZone,
) overlayRenderKey {
	upVal, upUnit := overlay.FormatCompactSpeedParts(sample.UploadBps, cfg.Unit)
	downVal, downUnit := overlay.FormatCompactSpeedParts(sample.DownloadBps, cfg.Unit)
	var sb strings.Builder
	for _, s := range plan.AISlots {
		fmt.Fprintf(&sb, "%s:%s:%d:%s:%s:%d:%s:%v|", s.Quota.Platform, s.Quota.PrimaryLabel, s.Quota.PrimaryPct, s.Quota.PrimaryText, s.Quota.SecondaryLabel, s.Quota.SecondaryPct, s.Quota.SecondaryText, s.Quota.HasAlert)
	}
	return overlayRenderKey{
		w:           plan.Width,
		h:           plan.Height,
		dpi:         dpi,
		surface:     cfg.EffectiveSurface(),
		dock:        cfg.Dock,
		theme:       cfg.Theme,
		unit:        cfg.Unit,
		showNet:     plan.ShowNet,
		showCpuRam:  plan.ShowCpuRam,
		showAiQuota: len(plan.AISlots) > 0,
		aiMode:      cfg.AiQuotaMode,
		light:       light,
		hovered:     hovered,
		hoverKind:   hoverZone.Kind,
		hoverAISlot: hoverZone.AISlot,
		clickThru:   cfg.ClickThrough,
		upVal:       upVal,
		upUnit:      upUnit,
		downVal:     downVal,
		downUnit:    downUnit,
		cpuPct:      int(math.Round(overlay.ClampPercent(sample.CPUPercent))),
		memPct:      int(math.Round(overlay.ClampPercent(sample.MemPercent))),
		aiSig:       sb.String(),
	}
}

func (m *TaskbarOverlayManager) releaseSurface() {
	if m.surfaceDC != 0 {
		if m.surfaceOld != 0 {
			_, _, _ = procSelectObject.Call(m.surfaceDC, m.surfaceOld)
			m.surfaceOld = 0
		}
		if m.surfaceBmp != 0 {
			_, _, _ = procDeleteObject.Call(m.surfaceBmp)
			m.surfaceBmp = 0
		}
		_, _, _ = procDeleteDC.Call(m.surfaceDC)
		m.surfaceDC = 0
	}
	m.surfaceBits = nil
	m.surfaceW = 0
	m.surfaceH = 0
}

func (m *TaskbarOverlayManager) ensureSurface(screenDC uintptr, w, h int) bool {
	if m.surfaceDC != 0 && m.surfaceBmp != 0 && m.surfaceBits != nil && m.surfaceW == w && m.surfaceH == h {
		return true
	}
	m.releaseSurface()

	memDC, _, _ := procCreateCompatibleDC.Call(screenDC)
	if memDC == 0 {
		return false
	}
	bmi := winBITMAPINFO{
		BmiHeader: winBITMAPINFOHEADER{
			BiSize:        uint32(unsafe.Sizeof(winBITMAPINFOHEADER{})),
			BiWidth:       int32(w),
			BiHeight:      -int32(h), // top-down DIB
			BiPlanes:      1,
			BiBitCount:    32,
			BiCompression: 0, // BI_RGB
		},
	}
	var bits unsafe.Pointer
	hBmp, _, _ := procCreateDIBSection.Call(
		memDC,
		uintptr(unsafe.Pointer(&bmi)),
		0,
		uintptr(unsafe.Pointer(&bits)),
		0,
		0,
	)
	if hBmp == 0 || bits == nil {
		_, _, _ = procDeleteDC.Call(memDC)
		return false
	}
	oldObj, _, _ := procSelectObject.Call(memDC, hBmp)
	m.surfaceDC = memDC
	m.surfaceBmp = hBmp
	m.surfaceOld = oldObj
	m.surfaceBits = bits
	m.surfaceW = w
	m.surfaceH = h
	return true
}

func (m *TaskbarOverlayManager) presentLayeredBitmap(hwnd uintptr, rect overlay.OverlayRect, img *image.RGBA) {
	w := rect.Width()
	h := rect.Height()
	if w <= 0 || h <= 0 || img == nil {
		return
	}

	screenDC, _, _ := procGetDC.Call(0)
	if screenDC == 0 {
		return
	}
	defer procReleaseDC.Call(0, screenDC)

	if !m.ensureSurface(screenDC, w, h) {
		return
	}

	dst := unsafe.Slice((*byte)(m.surfaceBits), w*h*4)
	overlay.RGBAToPremultipliedBGRA(img, dst)

	dstPt := winPOINT{X: int32(rect.Left), Y: int32(rect.Top)}
	srcPt := winPOINT{X: 0, Y: 0}
	sz := winSIZE{CX: int32(w), CY: int32(h)}
	blend := winBLENDFUNCTION{
		BlendOp:             0, // AC_SRC_OVER
		BlendFlags:          0,
		SourceConstantAlpha: 255,
		AlphaFormat:         1, // AC_SRC_ALPHA
	}

	_, _, _ = procUpdateLayeredWindow.Call(
		hwnd,
		screenDC,
		uintptr(unsafe.Pointer(&dstPt)),
		uintptr(unsafe.Pointer(&sz)),
		m.surfaceDC,
		uintptr(unsafe.Pointer(&srcPt)),
		0,
		uintptr(unsafe.Pointer(&blend)),
		ovULW_ALPHA,
	)
}

func moveLayeredWindow(hwnd uintptr, rect overlay.OverlayRect) {
	dstPt := winPOINT{X: int32(rect.Left), Y: int32(rect.Top)}
	_, _, _ = procUpdateLayeredWindow.Call(
		hwnd,
		0,
		uintptr(unsafe.Pointer(&dstPt)),
		0,
		0,
		0,
		0,
		0,
		0,
	)
}

func isWindowAbove(targetHwnd, refHwnd uintptr) bool {
	if targetHwnd == 0 || refHwnd == 0 {
		return false
	}
	cur := refHwnd
	for i := 0; i < 512; i++ {
		prev, _, _ := procGetWindow.Call(cur, ovGW_HWNDPREV)
		if prev == 0 {
			return false
		}
		if prev == targetHwnd {
			return true
		}
		cur = prev
	}
	return false
}

func queryTaskbarGeometry(overlayHwnd uintptr) (tbHwnd uintptr, tbRect, trayRect, monRect overlay.OverlayRect, tbMon uintptr, dpi int, autoHidden bool) {
	dpi = 96
	tbCls, _ := syscall.UTF16PtrFromString("Shell_TrayWnd")
	tbHwnd, _, _ = procFindWindowW.Call(uintptr(unsafe.Pointer(tbCls)), 0)
	if tbHwnd != 0 {
		var r winRECT
		_, _, _ = procGetWindowRect.Call(tbHwnd, uintptr(unsafe.Pointer(&r)))
		tbRect = overlay.OverlayRect{Left: int(r.Left), Top: int(r.Top), Right: int(r.Right), Bottom: int(r.Bottom)}

		trayCls, _ := syscall.UTF16PtrFromString("TrayNotifyWnd")
		trayHwnd, _, _ := procFindWindowExW.Call(tbHwnd, 0, uintptr(unsafe.Pointer(trayCls)), 0)
		if trayHwnd != 0 {
			var tr winRECT
			_, _, _ = procGetWindowRect.Call(trayHwnd, uintptr(unsafe.Pointer(&tr)))
			trayRect = overlay.OverlayRect{Left: int(tr.Left), Top: int(tr.Top), Right: int(tr.Right), Bottom: int(tr.Bottom)}
		}

		if d, _, _ := procGetDpiForWindow.Call(tbHwnd); d >= 96 && d <= 480 {
			dpi = int(d)
		}
		tbMon, _, _ = procMonitorFromWindow.Call(tbHwnd, ovMON_NEAREST)
		if tbMon != 0 {
			mi := winMONITORINFO{CbSize: uint32(unsafe.Sizeof(winMONITORINFO{}))}
			if ok, _, _ := procGetMonitorInfoW.Call(tbMon, uintptr(unsafe.Pointer(&mi))); ok != 0 {
				monRect = overlay.OverlayRect{
					Left:   int(mi.RcMonitor.Left),
					Top:    int(mi.RcMonitor.Top),
					Right:  int(mi.RcMonitor.Right),
					Bottom: int(mi.RcMonitor.Bottom),
				}
			}
		}
	} else if overlayHwnd != 0 {
		if d, _, _ := procGetDpiForWindow.Call(overlayHwnd); d >= 96 && d <= 480 {
			dpi = int(d)
		}
	}

	if monRect.Width() == 0 {
		monRect = overlay.OverlayRect{Left: 0, Top: 0, Right: 1920, Bottom: 1080}
	}
	if tbRect.Width() == 0 {
		tbRect = overlay.OverlayRect{Left: monRect.Left, Top: monRect.Bottom - 48, Right: monRect.Right, Bottom: monRect.Bottom}
	}

	abd := winAPPBARDATA{CbSize: uint32(unsafe.Sizeof(winAPPBARDATA{})), HWnd: tbHwnd}
	state, _, _ := procSHAppBarMessage.Call(ovABM_GETSTATE, uintptr(unsafe.Pointer(&abd)))
	if (state & ovABS_AUTOHIDE) != 0 {
		if tbRect.Height() <= 4 || tbRect.Top >= monRect.Bottom-4 {
			autoHidden = true
		}
	}
	return tbHwnd, tbRect, trayRect, monRect, tbMon, dpi, autoHidden
}

func isWindowCloaked(hwnd uintptr) bool {
	var cloaked uint32
	hr, _, _ := procDwmGetWindowAttribute.Call(
		hwnd,
		ovDWMWA_CLOAKED,
		uintptr(unsafe.Pointer(&cloaked)),
		unsafe.Sizeof(cloaked),
	)
	return hr == 0 && cloaked != 0
}

func isFullscreenBlockingMonitor(overlayHwnd, tbHwnd, tbMon uintptr, monRect overlay.OverlayRect) bool {
	fg, _, _ := procGetForegroundWindow.Call()
	if fg == 0 || fg == overlayHwnd || fg == tbHwnd {
		return false
	}
	if vis, _, _ := procIsWindowVisible.Call(fg); vis == 0 {
		return false
	}
	if iconic, _, _ := procIsIconic.Call(fg); iconic != 0 {
		return false
	}
	if isWindowCloaked(fg) {
		return false
	}

	cls := getWindowClassName(fg)
	switch cls {
	case "Progman", "WorkerW", "Shell_TrayWnd", "Shell_SecondaryTrayWnd",
		"NotifyIconOverflowWindow", "Windows.UI.Core.CoreWindow",
		"XamlExplorerHostIslandWindow", "TopLevelWindowForOverflowXamlIsland",
		"TaskListThumbnailWnd", "MultitaskingViewFrame", "Shell_InputSwitchTopLevelWindow":
		return false
	}

	if tbMon != 0 {
		fgMon, _, _ := procMonitorFromWindow.Call(fg, ovMON_NEAREST)
		if fgMon != 0 && fgMon != tbMon {
			return false
		}
	}

	var state uint32
	if hr, _, _ := procSHQueryUserNotificationState.Call(uintptr(unsafe.Pointer(&state))); hr == 0 {
		if state == 3 || state == 4 {
			return true
		}
	}

	var r winRECT
	if ok, _, _ := procGetWindowRect.Call(fg, uintptr(unsafe.Pointer(&r))); ok == 0 {
		return false
	}
	return int(r.Left) <= monRect.Left+2 &&
		int(r.Top) <= monRect.Top+2 &&
		int(r.Right) >= monRect.Right-2 &&
		int(r.Bottom) >= monRect.Bottom-2
}

func getWindowClassName(hwnd uintptr) string {
	buf := make([]uint16, 128)
	n, _, _ := procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:n])
}

func readSystemTaskbarLightTheme() bool {
	key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if err != nil {
		return true
	}
	defer key.Close()
	val, _, err := key.GetIntegerValue("SystemUsesLightTheme")
	if err != nil {
		return true
	}
	return val != 0
}

func (m *TaskbarOverlayManager) ensureMouseLeaveTracked(hwnd uintptr) {
	if m.trackingLeave {
		return
	}
	tme := winTRACKMOUSEEVENT{
		CbSize:    uint32(unsafe.Sizeof(winTRACKMOUSEEVENT{})),
		DwFlags:   ovTME_LEAVE,
		HwndTrack: hwnd,
	}
	if ok, _, _ := procTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tme))); ok != 0 {
		m.trackingLeave = true
	}
}

func (m *TaskbarOverlayManager) handleMouseLeave(_ uintptr) {
	m.trackingLeave = false
	if m.hovered || m.hoverZone.Kind != "" {
		m.hovered = false
		m.hoverZone = overlay.OverlayHitZone{AISlot: -1}
		if !m.dragging {
			m.syncWindowOnUIThread(false)
		}
	}
}

func (m *TaskbarOverlayManager) handleMouseDown(hwnd uintptr) {
	var pt winPOINT
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	m.dragging = true
	m.dragMoved = false
	m.dragStartPt = pt
	m.dragStartRect = m.lastRect
	_, _, _ = procSetCapture.Call(hwnd)
}

func (m *TaskbarOverlayManager) handleMouseMove(hwnd uintptr) {
	m.ensureMouseLeaveTracked(hwnd)
	var pt winPOINT
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))

	localX := int(pt.X) - m.lastRect.Left
	zone := m.lastLayout.HitTestZone(localX)
	if !m.hovered || m.hoverZone.Kind != zone.Kind || m.hoverZone.AISlot != zone.AISlot {
		m.hovered = true
		m.hoverZone = zone
		if !m.dragging {
			m.syncWindowOnUIThread(false)
		}
	}
	if !m.dragging {
		return
	}

	m.mu.Lock()
	locked := m.cfg.Locked
	dock := m.cfg.Dock
	m.mu.Unlock()
	if locked {
		return
	}

	dx := int(pt.X - m.dragStartPt.X)
	dy := int(pt.Y - m.dragStartPt.Y)
	if dx*dx+dy*dy >= 9 {
		m.dragMoved = true
	}
	if !m.dragMoved {
		return
	}

	next := m.dragStartRect
	if dock == "floating" {
		next.Left += dx
		next.Right += dx
		next.Top += dy
		next.Bottom += dy
	} else {
		next.Left += dx
		next.Right += dx
	}
	m.lastRect = next
	m.lastPresentedRect = next
	moveLayeredWindow(hwnd, next)
}

func (m *TaskbarOverlayManager) handleMouseUp(hwnd uintptr) {
	if !m.dragging {
		return
	}
	_, _, _ = procReleaseCapture.Call()
	m.dragging = false
	if !m.dragMoved {
		// 纯单击：三区各自命中（网速 / CPU&RAM / AI 额度槽）均在对应分区正上方弹出专属浮窗
		var pt winPOINT
		_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
		localX := int(pt.X) - m.lastRect.Left
		zone := m.lastLayout.HitTestZone(localX)
		if zone.Kind != "" {
			anchor := contract.TaskbarAnchorRect{
				Left:   m.lastRect.Left + zone.Left,
				Top:    m.lastRect.Top,
				Right:  m.lastRect.Left + zone.Right,
				Bottom: m.lastRect.Bottom,
				DPI:    m.lastDPI,
			}
			target := contract.TaskbarPopoverTarget{Kind: zone.Kind}
			if zone.Kind == "ai" && zone.AISlot >= 0 && zone.AISlot < len(m.lastLayout.AISlots) {
				target.Platform = m.lastLayout.AISlots[zone.AISlot].Quota.Platform
			}
			m.triggerOpenPopover(anchor, target)
		}
		return
	}

	_, tbRect, trayRect, _, _, dpi, _ := queryTaskbarGeometry(hwnd)
	scale := float64(dpi) / 96.0
	if scale <= 0 {
		scale = 1
	}

	m.mu.Lock()
	cfg := m.cfg
	switch cfg.Dock {
	case "floating":
		cfg.FloatX = m.lastRect.Left
		cfg.FloatY = m.lastRect.Top
	case "tray-left":
		if trayRect.Left > m.lastRect.Right {
			cfg.OffsetX = int(math.Round(float64(trayRect.Left-m.lastRect.Right) / scale))
		}
	default:
		if m.lastRect.Left >= tbRect.Left {
			cfg.OffsetX = int(math.Round(float64(m.lastRect.Left-tbRect.Left) / scale))
		}
	}
	cfg = contract.NormalizeTaskbarMonitorConfig(cfg)
	m.cfg = cfg
	cb := m.onConfigChanged
	m.mu.Unlock()

	if cb != nil {
		go cb(cfg)
	}
}

func (m *TaskbarOverlayManager) handleDoubleClick(_ uintptr) {
	var pt winPOINT
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	localX := int(pt.X) - m.lastRect.Left
	if m.lastLayout.HitTestZone(localX).Kind != "" {
		return
	}
	m.triggerOpenSettings()
}

func (m *TaskbarOverlayManager) handleMouseWheel(_ uintptr, wParam uintptr) {
	delta := int16(wParam >> 16)
	if delta == 0 {
		return
	}
	m.mu.Lock()
	platforms := m.quota.Platforms
	pinned := len(m.cfg.AiPlatforms)
	pref := m.preferredPlatform
	m.mu.Unlock()
	if len(platforms) <= 1 || pinned > 0 || len(m.lastLayout.AISlots) == 0 {
		return
	}
	// 若之前通过弹层锁定了某平台，从该平台当前位置平滑向前后滚动
	if pref != "" {
		for idx, p := range platforms {
			if p.Platform == pref {
				m.aiCycleIndex = idx
				break
			}
		}
		m.mu.Lock()
		m.preferredPlatform = ""
		m.mu.Unlock()
	}
	if delta > 0 {
		m.aiCycleIndex--
	} else {
		m.aiCycleIndex++
	}
	n := len(platforms)
	idx := m.aiCycleIndex % n
	if idx < 0 {
		idx += n
	}
	nextPlat := strings.ToLower(strings.TrimSpace(platforms[idx].Platform))
	m.mu.Lock()
	m.preferredPlatform = nextPlat
	cb := m.onPlatformSelected
	m.mu.Unlock()
	m.syncWindowOnUIThread(false)
	if cb != nil && nextPlat != "" {
		go cb(nextPlat)
	}
}

func (m *TaskbarOverlayManager) triggerOpenSettings() {
	m.mu.Lock()
	cb := m.onOpenSettings
	m.mu.Unlock()
	if cb != nil {
		go cb()
	}
}

func (m *TaskbarOverlayManager) triggerOpenPopover(anchor contract.TaskbarAnchorRect, target contract.TaskbarPopoverTarget) {
	m.mu.Lock()
	cb := m.onOpenPopover
	m.mu.Unlock()
	if cb != nil {
		go cb(anchor, target)
	}
}
