package desktophost

import (
	"net/url"
	"strings"
	"sync"

	"github.com/egoist/mygo"

	"motehalo/backend/internal/core/i18n"
)

// UnlockerWindowManager 管理独立精巧的文件解除占用弹窗（/?view=file-unlocker）。
// 小窗打开即常驻置顶，并在唤醒或复用时主动提升到系统前台，避免被主窗口或资源管理器遮挡。
type UnlockerWindowManager struct {
	mu                  sync.Mutex
	win                 *mygo.Window
	headlessSim         bool
	useEmbeddedFrontend bool
	onTargetUpdated     func(targetPath string)
}

func NewUnlockerWindowManager(headlessSim bool) *UnlockerWindowManager {
	return &UnlockerWindowManager{headlessSim: headlessSim}
}

func (m *UnlockerWindowManager) SetUseEmbeddedFrontend(enabled bool) {
	m.mu.Lock()
	m.useEmbeddedFrontend = enabled
	m.mu.Unlock()
}

func (m *UnlockerWindowManager) SetTargetUpdatedCallback(fn func(targetPath string)) {
	m.mu.Lock()
	m.onTargetUpdated = fn
	m.mu.Unlock()
}

func (m *UnlockerWindowManager) OpenUnlocker(baseURL string, targetPath string) error {
	cleanTarget := strings.TrimSpace(targetPath)
	m.mu.Lock()
	if m.headlessSim {
		cb := m.onTargetUpdated
		m.mu.Unlock()
		if cb != nil && cleanTarget != "" {
			cb(cleanTarget)
		}
		return nil
	}

	if m.win != nil && !m.win.IsDestroyed() {
		win := m.win
		cb := m.onTargetUpdated
		m.mu.Unlock()
		if cb != nil && cleanTarget != "" {
			cb(cleanTarget)
		}
		presentUnlockerWindow(win)
		return nil
	}

	opts := buildUnlockerWindowOptions(baseURL, cleanTarget, m.useEmbeddedFrontend)
	win := mygo.NewWindow(opts)
	registerActiveDesktopWindow(win)
	win.SetAlwaysOnTop(true)
	win.OnReadyToShow(func() {
		presentUnlockerWindow(win)
	})
	win.OnClosed(func() {
		m.mu.Lock()
		if m.win == win {
			m.win = nil
		}
		m.mu.Unlock()
	})
	m.win = win
	m.mu.Unlock()
	return nil
}

func (m *UnlockerWindowManager) CloseUnlocker() {
	m.mu.Lock()
	win := m.win
	m.win = nil
	headless := m.headlessSim
	m.mu.Unlock()
	if !headless && win != nil && !win.IsDestroyed() {
		win.Close()
	}
}

func buildUnlockerWindowOptions(baseURL string, cleanTarget string, useEmbeddedFrontend bool) mygo.WindowOptions {
	query := "view=file-unlocker"
	if cleanTarget != "" {
		query += "&target=" + url.QueryEscape(cleanTarget)
	}
	loadURL := strings.TrimRight(baseURL, "/") + "/?" + query
	if useEmbeddedFrontend {
		loadURL = "/?" + query
	}
	return mygo.WindowOptions{
		Title:           i18n.T("desktophost.window.unlocker"),
		URL:             loadURL,
		Width:           590,
		Height:          480,
		MinWidth:        500,
		MinHeight:       400,
		MaxWidth:        900,
		MaxHeight:       760,
		Frameless:       true,
		Hidden:          true,
		AlwaysOnTop:     true,
		DisableMaximize: true,
		StateKey:        "motehalo_systools_file_unlocker",
		BackgroundColor: "light-dark(#f7f8fc, #0e121b)",
		Page: mygo.PageOptions{
			TrustedOrigins: trustedLocalOrigins(baseURL),
		},
	}
}

func presentUnlockerWindow(win *mygo.Window) {
	if win == nil || win.IsDestroyed() {
		return
	}
	win.SetAlwaysOnTop(true)
	win.Show()
	win.Focus()
	mygo.RunOnMain(func() {
		if win.IsDestroyed() {
			return
		}
		bringWindowToFront(win.NativeHandle(), true)
	})
}
