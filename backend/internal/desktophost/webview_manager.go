package desktophost

import (
	"net/url"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"

	"github.com/egoist/mygo"

	"motehalo/backend/internal/core/foundation"
)

// WebViewManager 基于 egoist/mygo 管理无边框桌面窗口，关窗时销毁 WebView 释放百兆内存并保活 Go 后台。
type WebViewManager struct {
	mu                  sync.Mutex
	openMu              sync.Mutex
	runtimeDir          string
	win                 *mygo.Window
	attached            bool
	maximized           bool
	headlessSim         bool
	useEmbeddedFrontend bool
	closeHandler        func() error
	onStateChanged      func()
	toggleHook          func(*mygo.Window)
}

func NewWebViewManager(runtimeDir string, headlessSim bool) *WebViewManager {
	return &WebViewManager{
		runtimeDir:  runtimeDir,
		headlessSim: headlessSim,
	}
}

func (m *WebViewManager) SetCloseHandler(fn func() error) {
	m.mu.Lock()
	m.closeHandler = fn
	m.mu.Unlock()
}

func (m *WebViewManager) SetWindowStateChangedCallback(fn func()) {
	m.mu.Lock()
	m.onStateChanged = fn
	m.mu.Unlock()
}

func (m *WebViewManager) notifyStateIfCurrent(win *mygo.Window) {
	m.mu.Lock()
	var onChanged func()
	if m.win == win && (win == nil || !win.IsDestroyed()) {
		onChanged = m.onStateChanged
	}
	m.mu.Unlock()
	if onChanged != nil {
		// 异步脱离 Win32 WM_SIZE/WindowProc 调用栈触发状态广播，避免主线程重入或锁反转卡死界面
		go onChanged()
	}
}

func (m *WebViewManager) SetUseEmbeddedFrontend(enabled bool) {
	m.mu.Lock()
	m.useEmbeddedFrontend = enabled
	m.mu.Unlock()
}

var (
	iconOnce      sync.Once
	cachedIcon256 []byte
)

func (m *WebViewManager) windowIconPNG() []byte {
	iconOnce.Do(func() {
		cachedIcon256 = foundation.BuildAppIconPNG(256)
	})
	return append([]byte(nil), cachedIcon256...)
}

func trustedLocalOrigins(targetURL string) []string {
	origins := []string{"http://127.0.0.1", "http://localhost"}
	if parsed, err := url.Parse(strings.TrimSpace(targetURL)); err == nil && parsed.Scheme != "" && parsed.Host != "" {
		origins = append(origins, strings.ToLower(parsed.Scheme+"://"+parsed.Host))
	}
	return origins
}

func (m *WebViewManager) OpenWindow(targetURL string) error {
	m.openMu.Lock()
	defer m.openMu.Unlock()

	m.mu.Lock()
	if m.headlessSim {
		m.attached = true
		m.mu.Unlock()
		return nil
	}
	existing := m.win
	alreadyAttached := m.attached
	m.mu.Unlock()

	if alreadyAttached && existing != nil && !existing.IsDestroyed() {
		_ = existing.SetIcon(m.windowIconPNG())
		if existing.IsMinimized() {
			existing.Restore()
		}
		existing.Show()
		existing.Focus()
		return nil
	}

	loadURL := targetURL
	if m.useEmbeddedFrontend {
		loadURL = "/"
	}
	opts := mygo.WindowOptions{
		Title:           "MoteHalo",
		URL:             loadURL,
		Width:           1280,
		Height:          820,
		MinWidth:        800,
		MinHeight:       640,
		Frameless:       runtime.GOOS != "darwin",
		Hidden:          true,
		StateKey:        "motehalo_main_window",
		BackgroundColor: "light-dark(#f7f8fc, #0e121b)",
		Page: mygo.PageOptions{
			TrustedOrigins: trustedLocalOrigins(targetURL),
		},
	}
	if runtime.GOOS == "darwin" {
		opts.TitleBarStyle = mygo.TitleBarHiddenInset
	}

	iconPNG := m.windowIconPNG()
	win := mygo.NewWindow(opts)
	m.mu.Lock()
	m.win = win
	m.attached = true
	m.mu.Unlock()

	registerActiveDesktopWindow(win)
	_ = win.SetIcon(iconPNG)
	m.wireMainWindowEvents(win, iconPNG)
	return nil
}

func (m *WebViewManager) wireMainWindowEvents(win *mygo.Window, iconPNG []byte) {
	win.OnReadyToShow(func() {
		m.mu.Lock()
		current := m.win == win && m.attached
		m.mu.Unlock()
		if !current || win.IsDestroyed() {
			return
		}
		_ = win.SetIcon(iconPNG)
		win.Show()
		win.Focus()
		m.notifyStateIfCurrent(win)
	})
	win.OnMaximize(func() { m.notifyStateIfCurrent(win) })
	win.OnUnmaximize(func() { m.notifyStateIfCurrent(win) })
	win.OnRestore(func() { m.notifyStateIfCurrent(win) })
	win.OnClosed(func() {
		m.handleMainWindowClosed(win)
	})
}

func (m *WebViewManager) handleMainWindowClosed(win *mygo.Window) {
	m.mu.Lock()
	wasCurrent := m.win == win
	var handler func() error
	var onChanged func()
	if wasCurrent {
		m.win = nil
		m.attached = false
		handler = m.closeHandler
		onChanged = m.onStateChanged
	}
	m.mu.Unlock()
	if !wasCurrent {
		return
	}
	runtime.GC()
	debug.FreeOSMemory()
	if handler != nil {
		go func() { _ = handler() }()
		return
	}
	if onChanged != nil {
		onChanged()
	}
}

func (m *WebViewManager) MinimizeWindow() error {
	m.mu.Lock()
	headless := m.headlessSim
	win := m.win
	m.mu.Unlock()
	if !headless && win != nil && !win.IsDestroyed() {
		win.Minimize()
	}
	return nil
}

func (m *WebViewManager) MaximizeWindow() error {
	m.mu.Lock()
	if m.headlessSim {
		m.maximized = !m.maximized
		onChanged := m.onStateChanged
		m.mu.Unlock()
		if onChanged != nil {
			onChanged()
		}
		return nil
	}
	win := m.win
	hook := m.toggleHook
	m.mu.Unlock()

	if hook != nil {
		hook(win)
		return nil
	}
	if win != nil && !win.IsDestroyed() {
		win.ToggleMaximize()
	}
	return nil
}

func (m *WebViewManager) IsWindowMaximized() bool {
	m.mu.Lock()
	if m.headlessSim {
		maximized := m.maximized
		m.mu.Unlock()
		return maximized
	}
	win := m.win
	m.mu.Unlock()
	if win != nil && !win.IsDestroyed() {
		return win.IsMaximized()
	}
	return false
}

func (m *WebViewManager) CloseWindow() error {
	m.mu.Lock()
	handler := m.closeHandler
	m.mu.Unlock()
	if handler != nil {
		return handler()
	}
	return m.UnloadWindowToBackground()
}

func (m *WebViewManager) UnloadWindowToBackground() error {
	m.openMu.Lock()
	defer m.openMu.Unlock()
	m.mu.Lock()
	m.attached = false
	if m.headlessSim {
		m.mu.Unlock()
		return nil
	}
	winToClose := m.win
	m.win = nil
	m.mu.Unlock()

	if winToClose != nil && !winToClose.IsDestroyed() {
		winToClose.Close()
	}
	return nil
}

func (m *WebViewManager) IsWindowAttached() bool {
	m.mu.Lock()
	headless := m.headlessSim
	attached := m.attached
	win := m.win
	m.mu.Unlock()
	if headless {
		return attached
	}
	return attached && win != nil && !win.IsDestroyed()
}
