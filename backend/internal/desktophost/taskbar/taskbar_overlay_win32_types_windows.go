//go:build windows

package taskbar

import "syscall"

var (
	ovUser32   = syscall.NewLazyDLL("user32.dll")
	ovGdi32    = syscall.NewLazyDLL("gdi32.dll")
	ovShell32  = syscall.NewLazyDLL("shell32.dll")
	ovKernel32 = syscall.NewLazyDLL("kernel32.dll")
	ovDwmapi   = syscall.NewLazyDLL("dwmapi.dll")

	procRegisterClassExW             = ovUser32.NewProc("RegisterClassExW")
	procCreateWindowExW              = ovUser32.NewProc("CreateWindowExW")
	procDestroyWindow                = ovUser32.NewProc("DestroyWindow")
	procDefWindowProcW               = ovUser32.NewProc("DefWindowProcW")
	procGetMessageW                  = ovUser32.NewProc("GetMessageW")
	procTranslateMessage             = ovUser32.NewProc("TranslateMessage")
	procDispatchMessageW             = ovUser32.NewProc("DispatchMessageW")
	procPostMessageW                 = ovUser32.NewProc("PostMessageW")
	procPostQuitMessage              = ovUser32.NewProc("PostQuitMessage")
	procShowWindow                   = ovUser32.NewProc("ShowWindow")
	procSetWindowPos                 = ovUser32.NewProc("SetWindowPos")
	procUpdateLayeredWindow          = ovUser32.NewProc("UpdateLayeredWindow")
	procGetWindowLongPtrW            = ovUser32.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtrW            = ovUser32.NewProc("SetWindowLongPtrW")
	procFindWindowW                  = ovUser32.NewProc("FindWindowW")
	procFindWindowExW                = ovUser32.NewProc("FindWindowExW")
	procGetWindow                    = ovUser32.NewProc("GetWindow")
	procGetWindowRect                = ovUser32.NewProc("GetWindowRect")
	procGetWindowThreadProcessId     = ovUser32.NewProc("GetWindowThreadProcessId")
	procIsWindow                     = ovUser32.NewProc("IsWindow")
	procIsWindowVisible              = ovUser32.NewProc("IsWindowVisible")
	procIsIconic                     = ovUser32.NewProc("IsIconic")
	procGetForegroundWindow          = ovUser32.NewProc("GetForegroundWindow")
	procGetClassNameW                = ovUser32.NewProc("GetClassNameW")
	procMonitorFromWindow            = ovUser32.NewProc("MonitorFromWindow")
	procGetMonitorInfoW              = ovUser32.NewProc("GetMonitorInfoW")
	procGetDpiForWindow              = ovUser32.NewProc("GetDpiForWindow")
	procSetTimer                     = ovUser32.NewProc("SetTimer")
	procKillTimer                    = ovUser32.NewProc("KillTimer")
	procGetDC                        = ovUser32.NewProc("GetDC")
	procReleaseDC                    = ovUser32.NewProc("ReleaseDC")
	procGetCursorPos                 = ovUser32.NewProc("GetCursorPos")
	procSetCapture                   = ovUser32.NewProc("SetCapture")
	procReleaseCapture               = ovUser32.NewProc("ReleaseCapture")
	procSetForegroundWindow          = ovUser32.NewProc("SetForegroundWindow")
	procCreatePopupMenu              = ovUser32.NewProc("CreatePopupMenu")
	procAppendMenuW                  = ovUser32.NewProc("AppendMenuW")
	procTrackPopupMenuEx             = ovUser32.NewProc("TrackPopupMenuEx")
	procDestroyMenu                  = ovUser32.NewProc("DestroyMenu")
	procLoadCursorW                  = ovUser32.NewProc("LoadCursorW")
	procTrackMouseEvent              = ovUser32.NewProc("TrackMouseEvent")
	procSetWinEventHook              = ovUser32.NewProc("SetWinEventHook")
	procUnhookWinEvent               = ovUser32.NewProc("UnhookWinEvent")
	procRegisterWindowMessageW       = ovUser32.NewProc("RegisterWindowMessageW")
	procGetModuleHandleW             = ovKernel32.NewProc("GetModuleHandleW")
	procCreateCompatibleDC           = ovGdi32.NewProc("CreateCompatibleDC")
	procDeleteDC                     = ovGdi32.NewProc("DeleteDC")
	procCreateDIBSection             = ovGdi32.NewProc("CreateDIBSection")
	procSelectObject                 = ovGdi32.NewProc("SelectObject")
	procDeleteObject                 = ovGdi32.NewProc("DeleteObject")
	procSHAppBarMessage              = ovShell32.NewProc("SHAppBarMessage")
	procSHQueryUserNotificationState = ovShell32.NewProc("SHQueryUserNotificationState")
	procDwmGetWindowAttribute        = ovDwmapi.NewProc("DwmGetWindowAttribute")
)

const (
	ovClassName             = "MoteHaloTaskbarNetSpeedOverlay"
	ovSentinelClassName     = "MoteHaloTaskbarOverlaySentinel"
	ovMsgSync               = 0x0400 + 41 // WM_USER + 41
	ovMsgClose              = 0x0400 + 42
	ovTimerWatchdog         = 1
	ovTimerZOrderKick       = 2
	ovTimerRebind           = 3
	ovTimerShellSync        = 4
	ovWatchdogMs            = 500
	ovZOrderKickMs          = 35
	ovRebindMs              = 500
	ovShellSyncMs           = 20
	ovWS_POPUP              = 0x80000000
	ovEX_TOPMOST            = 0x00000008
	ovEX_TRANSPARENT        = 0x00000020
	ovEX_TOOLWINDOW         = 0x00000080
	ovEX_LAYERED            = 0x00080000
	ovEX_NOACTIVATE         = 0x08000000
	ovGWLP_HWNDPARENT       = ^uintptr(7)  // -8 (Owner handle for top-level WS_POPUP)
	ovGWL_EXSTYLE           = ^uintptr(19) // -20
	ovGW_HWNDPREV           = 3
	ovGW_OWNER              = 4
	ovSW_HIDE               = 0
	ovSW_SHOWNOACT          = 4
	ovHWND_TOPMOST          = ^uintptr(0) // -1
	ovSWP_NOSIZE            = 0x0001
	ovSWP_NOMOVE            = 0x0002
	ovSWP_NOZORDER          = 0x0004
	ovSWP_NOREDRAW          = 0x0008
	ovSWP_NOACTIVATE        = 0x0010
	ovSWP_NOOWNERZORD       = 0x0200
	ovULW_ALPHA             = 0x00000002
	ovWM_DESTROY            = 0x0002
	ovWM_ERASEBKGND         = 0x0014
	ovWM_SETTINGCHG         = 0x001A
	ovWM_MOUSEACT           = 0x0021
	ovWM_WINDOWPOSCHANGING  = 0x0046
	ovWM_TIMER              = 0x0113
	ovWM_MOUSEMOVE          = 0x0200
	ovWM_LBUTTONDOWN        = 0x0201
	ovWM_LBUTTONUP          = 0x0202
	ovWM_LBUTTONDBL         = 0x0203
	ovWM_RBUTTONUP          = 0x0205
	ovWM_MOUSEWHEEL         = 0x020A
	ovWM_MOUSELEAVE         = 0x02A3
	ovWM_DPICHANGED         = 0x02E0
	ovWM_NULL               = 0x0000
	ovMA_NOACTIVATE         = 3
	ovMF_STRING             = 0x0000
	ovMF_CHECKED            = 0x0008
	ovMF_POPUP              = 0x0010
	ovMF_SEPARATOR          = 0x0800
	ovTPM_RETURNCMD         = 0x0100
	ovTPM_RIGHTBTN          = 0x0002
	ovIDC_ARROW             = 32512
	ovIDC_HAND              = 32649
	ovABM_GETSTATE          = 0x00000004
	ovABS_AUTOHIDE          = 0x00000001
	ovMON_NEAREST           = 2
	ovCS_DBLCLKS            = 0x0008
	ovTME_LEAVE             = 0x00000002
	ovEVENT_FOREGROUND      = 0x0003
	ovEVENT_OBJECT_REORDER  = 0x8004
	ovEVENT_OBJECT_LOCATION = 0x800B
	ovWINEVENT_FLAGS        = 0x0002 // WINEVENT_OUTOFCONTEXT | WINEVENT_SKIPOWNPROCESS
	ovDWMWA_CLOAKED         = 14
)

const (
	menuToggleNet = 1001 + iota
	menuToggleCpuRam
	menuToggleAiQuota
	menuSurfaceSeamless
	menuSurfaceGlass
	menuAiModeRing
	menuAiModeCompact
	menuDockLeft
	menuDockTrayLeft
	menuDockFloating
	menuToggleLock
	menuToggleClickThrough
	menuOpenSettings
	menuHideOverlay
	menuDynamicActionBase = 2000
)

type winPOINT struct{ X, Y int32 }
type winSIZE struct{ CX, CY int32 }
type winRECT struct{ Left, Top, Right, Bottom int32 }

type winWINDOWPOS struct {
	Hwnd            uintptr
	HwndInsertAfter uintptr
	X               int32
	Y               int32
	Cx              int32
	Cy              int32
	Flags           uint32
}

type winWNDCLASSEXW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type winMSG struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      winPOINT
}

type winBITMAPINFOHEADER struct {
	BiSize          uint32
	BiWidth         int32
	BiHeight        int32
	BiPlanes        uint16
	BiBitCount      uint16
	BiCompression   uint32
	BiSizeImage     uint32
	BiXPelsPerMeter int32
	BiYPelsPerMeter int32
	BiClrUsed       uint32
	BiClrImportant  uint32
}

type winBITMAPINFO struct {
	BmiHeader winBITMAPINFOHEADER
	BmiColors [1]uint32
}

type winBLENDFUNCTION struct {
	BlendOp             byte
	BlendFlags          byte
	SourceConstantAlpha byte
	AlphaFormat         byte
}

type winMONITORINFO struct {
	CbSize    uint32
	RcMonitor winRECT
	RcWork    winRECT
	DwFlags   uint32
}

type winAPPBARDATA struct {
	CbSize           uint32
	HWnd             uintptr
	UCallbackMessage uint32
	UEdge            uint32
	Rc               winRECT
	LParam           uintptr
}

type winTRACKMOUSEEVENT struct {
	CbSize      uint32
	DwFlags     uint32
	HwndTrack   uintptr
	DwHoverTime uint32
}

type overlayRenderKey struct {
	w, h        int
	dpi         int
	surface     string
	dock        string
	theme       string
	unit        string
	showNet     bool
	showCpuRam  bool
	showAiQuota bool
	aiMode      string
	light       bool
	hovered     bool
	hoverKind   string
	hoverAISlot int
	clickThru   bool
	upVal       string
	upUnit      string
	downVal     string
	downUnit    string
	cpuPct      int
	memPct      int
	aiSig       string
}
