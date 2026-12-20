package desktophost

import (
	"errors"
	"net/url"
	"strings"
	"sync"

	"github.com/egoist/mygo"

	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/i18n"
)

// OAuthWebViewManager 管理内置隔离 OAuth 授权拦截窗口：
// 使用独立临时 Session 加载授权页，并在导航命中声明的自定义回调协议时拦截并回传给调用方。
type OAuthWebViewManager struct {
	mu          sync.Mutex
	headlessSim bool
	windows     map[string]*mygo.Window
}

var _ contract.OAuthWebViewHost = (*OAuthWebViewManager)(nil)

func NewOAuthWebViewManager(headlessSim bool) *OAuthWebViewManager {
	return &OAuthWebViewManager{
		headlessSim: headlessSim,
		windows:     make(map[string]*mygo.Window),
	}
}

func validateOAuthWindowRequest(req contract.OAuthWebViewRequest) (string, string, map[string]struct{}, error) {
	loginID := strings.TrimSpace(req.LoginID)
	if loginID == "" {
		return "", "", nil, errors.New(i18n.T("desktophost.errors.oauthMissingLoginId"))
	}
	rawURL := strings.TrimSpace(req.AuthURL)
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed == nil {
		return "", "", nil, errors.New(i18n.T("desktophost.errors.oauthInvalidUrl"))
	}
	scheme := strings.ToLower(strings.TrimSpace(parsed.Scheme))
	if scheme != "https" && scheme != "http" {
		return "", "", nil, errors.New(i18n.T("desktophost.errors.oauthHttpOnly"))
	}
	if strings.TrimSpace(parsed.Host) == "" {
		return "", "", nil, errors.New(i18n.T("desktophost.errors.oauthMissingHost"))
	}
	schemes := make(map[string]struct{}, len(req.CallbackSchemes))
	for _, s := range req.CallbackSchemes {
		norm := strings.ToLower(strings.TrimSpace(strings.TrimSuffix(s, ":")))
		if norm != "" && norm != "http" && norm != "https" {
			schemes[norm] = struct{}{}
		}
	}
	return loginID, rawURL, schemes, nil
}

func matchOAuthCallbackScheme(rawURL string, schemes map[string]struct{}) bool {
	if len(schemes) == 0 {
		return false
	}
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed == nil {
		return false
	}
	_, ok := schemes[strings.ToLower(strings.TrimSpace(parsed.Scheme))]
	return ok
}

func (m *OAuthWebViewManager) OpenOAuthWindow(req contract.OAuthWebViewRequest) error {
	loginID, authURL, schemes, err := validateOAuthWindowRequest(req)
	if err != nil {
		return err
	}
	m.CloseOAuthWindow(loginID)

	m.mu.Lock()
	headless := m.headlessSim
	m.mu.Unlock()
	if headless {
		return nil
	}

	opts, title := buildOAuthWindowOptions(req)
	win := mygo.NewWindow(opts)
	registerActiveDesktopWindow(win)
	m.wireOAuthWindowEvents(win, loginID, authURL, title, schemes, req)

	m.mu.Lock()
	m.windows[loginID] = win
	m.mu.Unlock()

	win.Show()
	win.Focus()
	return nil
}

func buildOAuthWindowOptions(req contract.OAuthWebViewRequest) (mygo.WindowOptions, string) {
	width, height := req.Width, req.Height
	if width <= 0 {
		width = 520
	}
	if height <= 0 {
		height = 740
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = i18n.T("desktophost.window.oauthDefault")
	}
	var sess *mygo.Session
	if req.Incognito {
		sess = mygo.NewEphemeralSession()
	}
	return mygo.WindowOptions{
		Title:           title,
		Width:           width,
		Height:          height,
		MinWidth:        420,
		MinHeight:       540,
		BackgroundColor: "light-dark(#f7f8fc, #0e121b)",
		Page:            mygo.PageOptions{Session: sess},
	}, title
}

func (m *OAuthWebViewManager) wireOAuthWindowEvents(
	win *mygo.Window,
	loginID, authURL, title string,
	schemes map[string]struct{},
	req contract.OAuthWebViewRequest,
) {
	var (
		interceptOnce sync.Once
		interceptedMu sync.Mutex
		intercepted   bool
	)
	handleIntercept := func(cbURL string) {
		interceptOnce.Do(func() {
			interceptedMu.Lock()
			intercepted = true
			interceptedMu.Unlock()
			if req.OnCallbackIntercept != nil {
				go req.OnCallbackIntercept(cbURL)
			}
			m.CloseOAuthWindow(loginID)
		})
	}
	if pg := win.Page(); pg != nil {
		pg.OnWillNavigate(func(e *mygo.NavigateEvent) {
			if e != nil && matchOAuthCallbackScheme(e.URL, schemes) {
				e.PreventDefault()
				handleIntercept(e.URL)
			}
		})
		pg.SetWindowOpenHandler(func(openReq mygo.WindowOpenRequest) *mygo.WindowOptions {
			if matchOAuthCallbackScheme(openReq.URL, schemes) {
				handleIntercept(openReq.URL)
				return nil
			}
			if isHTTPOrHTTPSURL(openReq.URL) {
				return &mygo.WindowOptions{Title: title, Width: 500, Height: 680, MinWidth: 400, MinHeight: 500}
			}
			return nil
		})
		_ = pg.LoadURL(authURL)
	}
	win.OnClosed(func() {
		m.mu.Lock()
		if cur, ok := m.windows[loginID]; ok && cur == win {
			delete(m.windows, loginID)
		}
		m.mu.Unlock()
		interceptedMu.Lock()
		wasIntercepted := intercepted
		interceptedMu.Unlock()
		if !wasIntercepted && req.OnClosed != nil {
			go req.OnClosed()
		}
	})
}

func isHTTPOrHTTPSURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u == nil {
		return false
	}
	sc := strings.ToLower(strings.TrimSpace(u.Scheme))
	return sc == "http" || sc == "https"
}

func (m *OAuthWebViewManager) CloseOAuthWindow(loginID string) {
	id := strings.TrimSpace(loginID)
	if id == "" {
		return
	}
	m.mu.Lock()
	win := m.windows[id]
	delete(m.windows, id)
	headless := m.headlessSim
	m.mu.Unlock()
	if !headless && win != nil && !win.IsDestroyed() {
		win.Close()
	}
}

func (m *OAuthWebViewManager) CloseAll() {
	m.mu.Lock()
	list := make([]*mygo.Window, 0, len(m.windows))
	for id, win := range m.windows {
		list = append(list, win)
		delete(m.windows, id)
	}
	headless := m.headlessSim
	m.mu.Unlock()
	if headless {
		return
	}
	for _, win := range list {
		if win != nil && !win.IsDestroyed() {
			win.Close()
		}
	}
}
