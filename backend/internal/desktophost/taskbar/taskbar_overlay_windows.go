//go:build windows

package taskbar

import (
	"fmt"
	"math"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/desktophost/taskbar/overlay"
)

var (
	activeOverlayMu      sync.Mutex
	activeOverlayMgr     *TaskbarOverlayManager
	overlayCbOnce        sync.Once
	overlayWndProcPtr    uintptr
	sentinelWndProcPtr   uintptr
	overlayWinEventPtr   uintptr
	overlayShellEventPtr uintptr
	msgTaskbarCreated    uint32
)

func initOverlayCallbacks() {
	overlayCbOnce.Do(func() {
		overlayWndProcPtr = syscall.NewCallback(taskbarOverlayWndProc)
		sentinelWndProcPtr = syscall.NewCallback(taskbarSentinelWndProc)
		overlayWinEventPtr = syscall.NewCallback(taskbarWinEventProc)
		overlayShellEventPtr = syscall.NewCallback(taskbarShellEventProc)
		if p, err := syscall.UTF16PtrFromString("TaskbarCreated"); err == nil {
			m, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(p)))
			msgTaskbarCreated = uint32(m)
		}
	})
}

// overlayCallbacks 集中保存受锁保护的外部回调端口。
type overlayCallbacks struct {
	onPlatformSelected func(platform string)
	onConfigChanged    func(contract.TaskbarMonitorConfig)
	onOpenSettings     func()
	quotaMenuProvider  func() contract.TrayContribution
	trayActionHandler  func(actionID string)
	onOpenPopover      func(anchor contract.TaskbarAnchorRect, target contract.TaskbarPopoverTarget)
}

// win32UIThreadState 仅在 Win32 UI 线程内访问的句柄、钩子、交互与 GDI 双缓冲表面状态，确保零竞态、零闪烁。
type win32UIThreadState struct {
	hInst             uintptr
	winVisible        bool
	boundOwnerHwnd    uintptr
	fgEventHook       uintptr
	shellEventHook    uintptr
	shellHookTbHwnd   uintptr
	fullscreenStreak  int
	hovered           bool
	hoverZone         overlay.OverlayHitZone
	trackingLeave     bool
	dragging          bool
	dragStartPt       winPOINT
	dragStartRect     overlay.OverlayRect
	dragMoved         bool
	aiCycleIndex      int
	lastLayout        overlay.OverlayLayoutPlan
	hasPresented      bool
	lastRenderKey     overlayRenderKey
	lastPresentedRect overlay.OverlayRect
	surfaceDC         uintptr
	surfaceBmp        uintptr
	surfaceOld        uintptr
	surfaceBits       unsafe.Pointer
	surfaceW          int
	surfaceH          int
}

// TaskbarOverlayManager 管理无 Explorer 注入的 Win32 内核级 Owner 绑定任务栏监控与 AI 额度条。
type TaskbarOverlayManager struct {
	mu                 sync.Mutex
	headlessSim        bool
	cfgInitialized     bool
	cfg                contract.TaskbarMonitorConfig
	sample             contract.SystemMetricsSample
	quota              contract.TaskbarAIQuotaSnapshot
	preferredPlatform  string
	sentinelHwnd       uintptr
	hwnd               uintptr
	threadRunning      bool
	closing            bool
	visible            bool
	ownerBound         bool
	systemLightTheme   bool
	hiddenByFullscreen bool
	lastRect           overlay.OverlayRect
	lastDPI            int
	overlayCallbacks
	win32UIThreadState
}

func NewTaskbarOverlayManager(headlessSim bool) *TaskbarOverlayManager {
	return &TaskbarOverlayManager{
		headlessSim:        headlessSim,
		cfg:                contract.DefaultTaskbarMonitorConfig(),
		systemLightTheme:   readSystemTaskbarLightTheme(),
		lastDPI:            96,
		win32UIThreadState: win32UIThreadState{hoverZone: overlay.OverlayHitZone{AISlot: -1}},
	}
}

func (m *TaskbarOverlayManager) SetPlatformSelectedCallback(fn func(platform string)) {
	m.mu.Lock()
	m.onPlatformSelected = fn
	m.mu.Unlock()
}

func (m *TaskbarOverlayManager) SetConfigChangedCallback(fn func(contract.TaskbarMonitorConfig)) {
	m.mu.Lock()
	m.onConfigChanged = fn
	m.mu.Unlock()
}

func (m *TaskbarOverlayManager) SetOpenSettingsCallback(fn func()) {
	m.mu.Lock()
	m.onOpenSettings = fn
	m.mu.Unlock()
}

func (m *TaskbarOverlayManager) SetQuotaMenuProvider(fn func() contract.TrayContribution) {
	m.mu.Lock()
	m.quotaMenuProvider = fn
	m.mu.Unlock()
}

func (m *TaskbarOverlayManager) SetTrayActionHandler(fn func(actionID string)) {
	m.mu.Lock()
	m.trayActionHandler = fn
	m.mu.Unlock()
}

func (m *TaskbarOverlayManager) SetOpenPopoverCallback(fn func(anchor contract.TaskbarAnchorRect, target contract.TaskbarPopoverTarget)) {
	m.mu.Lock()
	m.onOpenPopover = fn
	m.mu.Unlock()
}

func (m *TaskbarOverlayManager) State() contract.TaskbarMonitorState {
	m.mu.Lock()
	defer m.mu.Unlock()
	return contract.TaskbarMonitorState{
		Config:             m.cfg,
		Visible:            m.visible,
		Supported:          m.headlessSim || foundation.IsDesktopNativeReady(),
		SystemLightTheme:   m.systemLightTheme,
		HiddenByFullscreen: m.hiddenByFullscreen,
		OwnerBound:         m.ownerBound,
	}
}

func (m *TaskbarOverlayManager) NotifyNativeReady() {
	m.mu.Lock()
	cfg := m.cfg
	running := m.threadRunning
	sentinel := m.sentinelHwnd
	headless := m.headlessSim
	m.mu.Unlock()
	if headless || !foundation.IsDesktopNativeReady() {
		return
	}
	if cfg.Enabled && cfg.AutoStart && !running {
		_, _ = m.ApplyConfig(cfg)
	} else if sentinel != 0 {
		_, _, _ = procPostMessageW.Call(sentinel, ovMsgSync, 0, 0)
	}
}

func (m *TaskbarOverlayManager) ApplyConfig(cfg contract.TaskbarMonitorConfig) (contract.TaskbarMonitorState, error) {
	norm := contract.NormalizeTaskbarMonitorConfig(cfg)
	m.mu.Lock()
	// 仅在已完成首帧配置初始化且用户显式修改了固定 AI 平台列表、且原记忆平台不在新列表内时才重置记忆平台；
	// 冷启动首次 ApplyConfig 严禁冲掉已从 OperationTrace 恢复的 preferredPlatform。
	if m.cfgInitialized && strings.Join(m.cfg.AiPlatforms, ",") != strings.Join(norm.AiPlatforms, ",") {
		if len(norm.AiPlatforms) > 0 && m.preferredPlatform != "" {
			keep := false
			for _, pid := range norm.AiPlatforms {
				if pid == m.preferredPlatform {
					keep = true
					break
				}
			}
			if !keep {
				m.preferredPlatform = ""
			}
		}
	}
	m.cfgInitialized = true
	m.cfg = norm
	m.systemLightTheme = readSystemTaskbarLightTheme()
	if m.headlessSim {
		m.visible = norm.Enabled
		m.hiddenByFullscreen = false
		m.mu.Unlock()
		return m.State(), nil
	}
	if !foundation.IsDesktopNativeReady() {
		m.visible = false
		m.mu.Unlock()
		return m.State(), nil
	}
	needStart := norm.Enabled && !m.threadRunning
	sentinel := m.sentinelHwnd
	m.mu.Unlock()

	if needStart {
		if err := m.startWindowThread(); err != nil {
			return m.State(), err
		}
	} else if sentinel != 0 {
		_, _, _ = procPostMessageW.Call(sentinel, ovMsgSync, 0, 0)
	}
	return m.State(), nil
}

func (m *TaskbarOverlayManager) PushSample(sample contract.SystemMetricsSample) {
	m.mu.Lock()
	m.sample = sample
	sentinel := m.sentinelHwnd
	enabled := m.cfg.Enabled
	headless := m.headlessSim
	m.mu.Unlock()
	if !headless && enabled && sentinel != 0 {
		_, _, _ = procPostMessageW.Call(sentinel, ovMsgSync, 0, 0)
	}
}

func (m *TaskbarOverlayManager) PushAIQuota(snap contract.TaskbarAIQuotaSnapshot) {
	m.mu.Lock()
	m.quota = snap
	sentinel := m.sentinelHwnd
	enabled := m.cfg.Enabled
	headless := m.headlessSim
	m.mu.Unlock()
	if !headless && enabled && sentinel != 0 {
		_, _, _ = procPostMessageW.Call(sentinel, ovMsgSync, 0, 0)
	}
}

func (m *TaskbarOverlayManager) SelectPlatform(platform string) {
	clean := strings.ToLower(strings.TrimSpace(platform))
	m.mu.Lock()
	m.preferredPlatform = clean
	sentinel := m.sentinelHwnd
	enabled := m.cfg.Enabled
	headless := m.headlessSim
	m.mu.Unlock()
	if !headless && enabled && sentinel != 0 {
		_, _, _ = procPostMessageW.Call(sentinel, ovMsgSync, 0, 0)
	}
}

func (m *TaskbarOverlayManager) Close() {
	m.mu.Lock()
	sentinel := m.sentinelHwnd
	m.closing = true
	m.cfg.Enabled = false
	m.visible = false
	m.mu.Unlock()
	if sentinel != 0 {
		_, _, _ = procPostMessageW.Call(sentinel, ovMsgClose, 0, 0)
	}
}

func (m *TaskbarOverlayManager) startWindowThread() error {
	initOverlayCallbacks()
	readyCh := make(chan error, 1)
	m.mu.Lock()
	if m.threadRunning {
		m.mu.Unlock()
		return nil
	}
	m.threadRunning = true
	m.closing = false
	m.mu.Unlock()

	activeOverlayMu.Lock()
	activeOverlayMgr = m
	activeOverlayMu.Unlock()

	go m.runOverlayUIThread(readyCh)
	return <-readyCh
}

func (m *TaskbarOverlayManager) runOverlayUIThread(readyCh chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	sentHwnd, err := m.initOverlayWindowClassesAndSentinel()
	if err != nil {
		m.mu.Lock()
		m.threadRunning = false
		m.mu.Unlock()
		readyCh <- err
		return
	}
	m.mu.Lock()
	m.sentinelHwnd = sentHwnd
	m.mu.Unlock()

	if err := m.ensureOverlayWindowOnUIThread(); err != nil {
		_, _, _ = procDestroyWindow.Call(sentHwnd)
		m.mu.Lock()
		m.sentinelHwnd = 0
		m.threadRunning = false
		m.mu.Unlock()
		readyCh <- err
		return
	}

	fgHook, _, _ := procSetWinEventHook.Call(
		ovEVENT_FOREGROUND, ovEVENT_FOREGROUND, 0, overlayWinEventPtr, 0, 0, ovWINEVENT_FLAGS,
	)
	m.fgEventHook = fgHook

	_, _, _ = procSetTimer.Call(sentHwnd, ovTimerWatchdog, ovWatchdogMs, 0)
	m.syncWindowOnUIThread(true)
	readyCh <- nil

	var msg winMSG
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}

	m.mu.Lock()
	m.sentinelHwnd = 0
	m.hwnd = 0
	m.visible = false
	m.ownerBound = false
	m.threadRunning = false
	m.mu.Unlock()
}

func (m *TaskbarOverlayManager) initOverlayWindowClassesAndSentinel() (uintptr, error) {
	hInst, _, _ := procGetModuleHandleW.Call(0)
	m.hInst = hInst
	cursor, _, _ := procLoadCursorW.Call(0, ovIDC_ARROW)

	sentCls, _ := syscall.UTF16PtrFromString(ovSentinelClassName)
	sentWC := winWNDCLASSEXW{
		CbSize:        uint32(unsafe.Sizeof(winWNDCLASSEXW{})),
		LpfnWndProc:   sentinelWndProcPtr,
		HInstance:     hInst,
		LpszClassName: sentCls,
	}
	_, _, _ = procRegisterClassExW.Call(uintptr(unsafe.Pointer(&sentWC)))

	ovCls, _ := syscall.UTF16PtrFromString(ovClassName)
	ovWC := winWNDCLASSEXW{
		CbSize:        uint32(unsafe.Sizeof(winWNDCLASSEXW{})),
		Style:         ovCS_DBLCLKS,
		LpfnWndProc:   overlayWndProcPtr,
		HInstance:     hInst,
		HCursor:       cursor,
		LpszClassName: ovCls,
	}
	_, _, _ = procRegisterClassExW.Call(uintptr(unsafe.Pointer(&ovWC)))

	sentTitle, _ := syscall.UTF16PtrFromString("MoteHalo Taskbar Sentinel")
	sentHwnd, _, err := procCreateWindowExW.Call(
		ovEX_TOOLWINDOW|ovEX_NOACTIVATE,
		uintptr(unsafe.Pointer(sentCls)),
		uintptr(unsafe.Pointer(sentTitle)),
		ovWS_POPUP,
		0, 0, 1, 1,
		0, 0, hInst, 0,
	)
	if sentHwnd == 0 {
		return 0, fmt.Errorf("%s", i18n.T("taskbar.win.createSentinelFailed", err))
	}
	return sentHwnd, nil
}

func (m *TaskbarOverlayManager) hideOverlayOnUIThread(hwnd uintptr, hiddenByFS bool, light *bool) {
	if m.winVisible {
		_, _, _ = procShowWindow.Call(hwnd, ovSW_HIDE)
		m.winVisible = false
	}
	m.hovered = false
	m.hoverZone = overlay.OverlayHitZone{AISlot: -1}
	m.trackingLeave = false
	m.mu.Lock()
	m.visible = false
	m.hiddenByFullscreen = hiddenByFS
	if light != nil {
		m.systemLightTheme = *light
	}
	m.mu.Unlock()
}

func (m *TaskbarOverlayManager) resolveActiveHoverZone(cfg contract.TaskbarMonitorConfig, plan overlay.OverlayLayoutPlan) overlay.OverlayHitZone {
	if !m.hovered || m.dragging || cfg.ClickThrough || m.hoverZone.Kind == "" {
		return overlay.OverlayHitZone{AISlot: -1}
	}
	switch m.hoverZone.Kind {
	case "net":
		if plan.ShowNet {
			return overlay.OverlayHitZone{Kind: "net", AISlot: -1, Left: plan.NetLeft, Right: plan.NetRight}
		}
	case "perf":
		if plan.ShowCpuRam {
			return overlay.OverlayHitZone{Kind: "perf", AISlot: -1, Left: plan.CpuLeft, Right: plan.CpuRight}
		}
	case "ai":
		if m.hoverZone.AISlot >= 0 && m.hoverZone.AISlot < len(plan.AISlots) {
			slot := plan.AISlots[m.hoverZone.AISlot]
			return overlay.OverlayHitZone{Kind: "ai", AISlot: m.hoverZone.AISlot, Left: slot.Left, Right: slot.Right}
		}
	}
	return overlay.OverlayHitZone{AISlot: -1}
}

func (m *TaskbarOverlayManager) presentAndShowOverlay(
	hwnd, tbHwnd uintptr,
	cfg contract.TaskbarMonitorConfig,
	plan overlay.OverlayLayoutPlan,
	rect overlay.OverlayRect,
	dpi int,
	sample contract.SystemMetricsSample,
	light bool,
) {
	hoverZone := m.resolveActiveHoverZone(cfg, plan)
	hoverVisual := hoverZone.Kind != ""
	renderKey := buildOverlayRenderKey(plan, dpi, cfg, sample, light, hoverVisual, hoverZone)

	needRepaint := !m.hasPresented || renderKey != m.lastRenderKey
	needMoveOnly := !needRepaint && rect != m.lastPresentedRect
	if needRepaint {
		img := overlay.RenderTaskbarOverlayWithZone(plan, dpi, cfg, sample, light, hoverVisual, hoverZone)
		m.presentLayeredBitmap(hwnd, rect, img)
		m.lastRenderKey = renderKey
		m.lastPresentedRect = rect
		m.hasPresented = true
	} else if needMoveOnly {
		moveLayeredWindow(hwnd, rect)
		m.lastPresentedRect = rect
	}

	if !m.winVisible {
		_, _, _ = procShowWindow.Call(hwnd, ovSW_SHOWNOACT)
		m.winVisible = true
		_, _, _ = procSetWindowPos.Call(hwnd, ovHWND_TOPMOST, 0, 0, 0, 0, ovSWP_NOMOVE|ovSWP_NOSIZE|ovSWP_NOACTIVATE|ovSWP_NOOWNERZORD|ovSWP_NOREDRAW)
	} else if cfg.Dock != "floating" && tbHwnd != 0 && !isWindowAbove(hwnd, tbHwnd) {
		_, _, _ = procSetWindowPos.Call(hwnd, ovHWND_TOPMOST, 0, 0, 0, 0, ovSWP_NOMOVE|ovSWP_NOSIZE|ovSWP_NOACTIVATE|ovSWP_NOOWNERZORD|ovSWP_NOREDRAW)
	}
}

func (m *TaskbarOverlayManager) syncWindowOnUIThread(refreshGeometry bool) {
	m.mu.Lock()
	cfg, sample, quota := m.cfg, m.sample, m.quota
	prefPlatform, light, hwnd := m.preferredPlatform, m.systemLightTheme, m.hwnd
	m.mu.Unlock()

	if hwnd == 0 {
		if !cfg.Enabled || m.ensureOverlayWindowOnUIThread() != nil {
			return
		}
		m.mu.Lock()
		hwnd = m.hwnd
		m.mu.Unlock()
	}
	if !cfg.Enabled {
		m.fullscreenStreak = 0
		m.hideOverlayOnUIThread(hwnd, false, nil)
		return
	}

	syncOverlayClickThroughStyle(hwnd, cfg.ClickThrough)
	tbHwnd, tbRect, trayRect, monRect, tbMon, dpi, autoHidden := queryTaskbarGeometry(hwnd)
	if refreshGeometry {
		light = readSystemTaskbarLightTheme()
	}
	m.reconcileOwnerAndShellHook(hwnd, tbHwnd, cfg.Dock)

	if m.updateFullscreenHideState(cfg, hwnd, tbHwnd, tbMon, monRect, refreshGeometry) || (cfg.Dock != "floating" && autoHidden) {
		m.hideOverlayOnUIThread(hwnd, true, &light)
		return
	}

	maxH := 0
	if tbH := tbRect.Height(); tbH > 0 {
		scale := math.Max(1, float64(dpi)/96.0)
		maxH = tbH - int(math.Round(4*scale))
	}
	plan := overlay.ComputeOverlayLayoutPlanWithPlatform(cfg, quota, m.aiCycleIndex, prefPlatform, dpi, maxH)
	m.lastLayout = plan
	rect := m.lastRect
	if !m.dragging || rect.Width() != plan.Width || rect.Height() != plan.Height {
		rect = overlay.ComputeTaskbarOverlayRectWithPlan(cfg, dpi, plan, tbRect, trayRect, monRect)
	}
	m.lastRect = rect
	m.lastDPI = dpi

	m.presentAndShowOverlay(hwnd, tbHwnd, cfg, plan, rect, dpi, sample, light)

	m.mu.Lock()
	m.visible = true
	m.hiddenByFullscreen = false
	m.systemLightTheme = light
	m.mu.Unlock()
}

func syncOverlayClickThroughStyle(hwnd uintptr, clickThrough bool) {
	exStyle, _, _ := procGetWindowLongPtrW.Call(hwnd, ovGWL_EXSTYLE)
	wantEx := exStyle
	if clickThrough {
		wantEx |= ovEX_TRANSPARENT
	} else {
		wantEx &^= ovEX_TRANSPARENT
	}
	if wantEx != exStyle {
		_, _, _ = procSetWindowLongPtrW.Call(hwnd, ovGWL_EXSTYLE, wantEx)
	}
}

func (m *TaskbarOverlayManager) updateFullscreenHideState(
	cfg contract.TaskbarMonitorConfig,
	hwnd, tbHwnd, tbMon uintptr,
	monRect overlay.OverlayRect,
	refreshGeometry bool,
) bool {
	if cfg.HideOnFullscreen && isFullscreenBlockingMonitor(hwnd, tbHwnd, tbMon, monRect) {
		if refreshGeometry || m.fullscreenStreak > 0 {
			m.fullscreenStreak++
		} else {
			m.fullscreenStreak = 1
		}
	} else {
		m.fullscreenStreak = 0
	}
	return m.fullscreenStreak >= 2
}

// AttachSharedTrayController 在 Windows 上为空操作（Windows 使用独立 Win32 任务栏胶囊窗口）。
func (m *TaskbarOverlayManager) AttachSharedTrayController(_ SharedTrayHost) {}
