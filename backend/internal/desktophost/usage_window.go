package desktophost

import (
	"net/url"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"

	"github.com/egoist/mygo"

	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/i18n"
)

// UsageWindowManager 管理独立 AI 用量统计原生弹窗（/?view=platform-usage）。
// 主窗口与任务栏快捷切号浮层均可直接拉起或复用该窗口；关窗时自动回收 WebView 内存。
type UsageWindowManager struct {
	mu                  sync.Mutex
	service             bool
	win                 *mygo.Window
	headlessSim         bool
	useEmbeddedFrontend bool
	onTargetUpdated     func(target contract.PlatformUsageWindowTarget)
}

func NewUsageWindowManager(headlessSim bool) *UsageWindowManager {
	return &UsageWindowManager{headlessSim: headlessSim}
}

// NewServiceWindowManager 使用独立窗口、尺寸和事件通道，避免干扰用量窗口。
func NewServiceWindowManager(headless bool) *UsageWindowManager {
	return &UsageWindowManager{headlessSim: headless, service: true}
}

func (m *UsageWindowManager) SetUseEmbeddedFrontend(enabled bool) {
	m.mu.Lock()
	m.useEmbeddedFrontend = enabled
	m.mu.Unlock()
}

func (m *UsageWindowManager) SetTargetUpdatedCallback(fn func(target contract.PlatformUsageWindowTarget)) {
	m.mu.Lock()
	m.onTargetUpdated = fn
	m.mu.Unlock()
}

func normalizeUsageWindowTarget(target contract.PlatformUsageWindowTarget) contract.PlatformUsageWindowTarget {
	platform := strings.ToLower(strings.TrimSpace(target.Platform))
	accountKey := strings.TrimSpace(target.AccountKey)
	tab := strings.ToLower(strings.TrimSpace(target.Tab))
	return contract.PlatformUsageWindowTarget{
		Platform:   platform,
		AccountKey: accountKey,
		Tab:        tab,
	}
}

func (m *UsageWindowManager) OpenUsageWindow(baseURL string, rawTarget contract.PlatformUsageWindowTarget) (bool, error) {
	target := normalizeUsageWindowTarget(rawTarget)
	m.mu.Lock()
	if m.headlessSim {
		cb := m.onTargetUpdated
		m.mu.Unlock()
		if cb != nil {
			cb(target)
		}
		return false, nil
	}

	if m.win != nil && !m.win.IsDestroyed() {
		win := m.win
		cb := m.onTargetUpdated
		m.mu.Unlock()
		if cb != nil {
			cb(target)
		}
		presentUsageWindow(win)
		return true, nil
	}

	opts := buildUsageWindowOptions(baseURL, target, m.useEmbeddedFrontend, m.service)
	iconPNG := usageWindowIconPNG()
	win := mygo.NewWindow(opts)
	registerActiveDesktopWindow(win)
	_ = win.SetIcon(iconPNG)
	win.OnReadyToShow(func() {
		_ = win.SetIcon(iconPNG)
		presentUsageWindow(win)
	})
	win.OnClosed(func() {
		m.mu.Lock()
		wasCurrent := m.win == win
		if wasCurrent {
			m.win = nil
		}
		m.mu.Unlock()
		if wasCurrent {
			runtime.GC()
			debug.FreeOSMemory()
		}
	})
	m.win = win
	m.mu.Unlock()
	return true, nil
}

func (m *UsageWindowManager) CloseUsageWindow() {
	m.mu.Lock()
	win := m.win
	m.win = nil
	headless := m.headlessSim
	m.mu.Unlock()
	if !headless && win != nil && !win.IsDestroyed() {
		win.Close()
	}
}

func (m *UsageWindowManager) MinimizeUsageWindow() {
	m.mu.Lock()
	win := m.win
	headless := m.headlessSim
	m.mu.Unlock()
	if !headless && win != nil && !win.IsDestroyed() {
		win.Minimize()
	}
}

func (m *UsageWindowManager) MaximizeUsageWindow() {
	m.mu.Lock()
	win := m.win
	headless := m.headlessSim
	m.mu.Unlock()
	if !headless && win != nil && !win.IsDestroyed() {
		win.ToggleMaximize()
	}
}

func usageWindowIconPNG() []byte {
	iconOnce.Do(func() {
		cachedIcon256 = foundation.BuildAppIconPNG(256)
	})
	return append([]byte(nil), cachedIcon256...)
}

func buildUsageWindowOptions(baseURL string, target contract.PlatformUsageWindowTarget, useEmbeddedFrontend, service bool) mygo.WindowOptions {
	clean := normalizeUsageWindowTarget(target)
	params := url.Values{}
	params.Set("view", "platform-usage")
	params.Set("platform", clean.Platform)
	if clean.AccountKey != "" {
		params.Set("account", clean.AccountKey)
	}
	if clean.Tab != "" {
		params.Set("tab", clean.Tab)
	}
	title, key := i18n.T("desktophost.window.usage"), "motehalo_aihub_platform_usage"
	width, height, minWidth := 1080, 740, 820
	if service {
		params.Set("view", "platform-service")
		title, key = i18n.T("desktophost.window.service"), "motehalo_platform_service"
		width, height, minWidth = 1160, 780, 560
	}
	query := params.Encode()
	loadURL := strings.TrimRight(baseURL, "/") + "/?" + query
	if useEmbeddedFrontend {
		loadURL = "/?" + query
	}
	return mygo.WindowOptions{
		Title:           title,
		URL:             loadURL,
		Width:           width,
		Height:          height,
		MinWidth:        minWidth,
		MinHeight:       560,
		Frameless:       true,
		Hidden:          true,
		AlwaysOnTop:     false,
		DisableMaximize: false,
		StateKey:        key,
		BackgroundColor: "light-dark(#f7f8fc, #0e121b)",
		Page: mygo.PageOptions{
			TrustedOrigins: trustedLocalOrigins(baseURL),
		},
	}
}

func presentUsageWindow(win *mygo.Window) {
	if win == nil || win.IsDestroyed() {
		return
	}
	win.Show()
	win.Focus()
	mygo.RunOnMain(func() {
		if win.IsDestroyed() {
			return
		}
		hwnd := win.NativeHandle()
		applyUsageWindowCorners(hwnd)
		bringWindowToFront(hwnd, false)
	})
}
