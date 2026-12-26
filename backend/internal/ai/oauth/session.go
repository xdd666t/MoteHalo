package oauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

const ExternalOAuthClientsFileName = "oauth_clients.json"

// SessionManager 统一托管单活动 OAuth 授权会话（零平台硬编码）。
type SessionManager struct {
	mu          sync.Mutex
	session     *spi.OAuthSessionView
	cancel      context.CancelFunc
	pending     map[string]any
	onBroadcast func(platform string)
}

var _ spi.OAuthServices = (*SessionManager)(nil)

func NewSessionManager(onBroadcast func(platform string)) *SessionManager {
	return &SessionManager{
		pending:     make(map[string]any),
		onBroadcast: onBroadcast,
	}
}

func (m *SessionManager) Begin(parentCtx context.Context, view spi.OAuthSessionView) context.Context {
	m.mu.Lock()
	if m.cancel != nil {
		m.cancel()
	}
	ctx, cancel := context.WithCancel(parentCtx)
	m.cancel = cancel
	cp := view
	m.session = &cp
	plat := cp.Platform
	m.mu.Unlock()
	if m.onBroadcast != nil {
		m.onBroadcast(plat)
	}
	return ctx
}

func (m *SessionManager) Finish(loginID, status, errMsg string) {
	m.FinishWithNotice(loginID, status, errMsg, "", "", "")
}

func (m *SessionManager) FinishWithNotice(loginID, status, errMsg, warning, validationURL, callbackHint string) {
	m.mu.Lock()
	var plat string
	if m.session != nil && m.session.LoginID == loginID {
		plat = m.session.Platform
		m.session.Status = status
		m.session.Error = errMsg
		m.session.Warning = warning
		m.session.ValidationURL = validationURL
		if callbackHint != "" || status == "completed" {
			m.session.CallbackHint = callbackHint
		}
		if status == "completed" {
			for k := range m.pending {
				delete(m.pending, k)
			}
		}
	}
	m.mu.Unlock()
	if m.onBroadcast != nil {
		m.onBroadcast(plat)
	}
}

func (m *SessionManager) Cancel(loginID string) string {
	m.mu.Lock()
	var plat string
	if m.session != nil && (loginID == "" || m.session.LoginID == loginID) {
		plat = m.session.Platform
		if m.cancel != nil {
			m.cancel()
			m.cancel = nil
		}
		m.session = nil
		for k := range m.pending {
			delete(m.pending, k)
		}
	}
	m.mu.Unlock()
	if m.onBroadcast != nil {
		m.onBroadcast(plat)
	}
	return plat
}

func (m *SessionManager) Snapshot() *spi.OAuthSessionView {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.session == nil {
		return nil
	}
	cp := *m.session
	return &cp
}

func (m *SessionManager) SetPending(platform string, state any) {
	m.mu.Lock()
	if state == nil {
		delete(m.pending, platform)
	} else {
		m.pending[platform] = state
	}
	m.mu.Unlock()
}

func (m *SessionManager) GetPending(platform string) any {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.pending[platform]
}

func (m *SessionManager) Update(loginID string, fn func(s *spi.OAuthSessionView)) {
	m.mu.Lock()
	updated := false
	var plat string
	if m.session != nil && m.session.LoginID == loginID {
		fn(m.session)
		plat = m.session.Platform
		updated = true
	}
	m.mu.Unlock()
	if updated && m.onBroadcast != nil {
		m.onBroadcast(plat)
	}
}

func (m *SessionManager) IsActive(loginID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.session != nil && m.session.LoginID == loginID
}

// ReadExternalOAuthClientsSection 从数据目录 oauth_clients.json 读取指定平台的外部覆盖配置。
func ReadExternalOAuthClientsSection(dataDir, section string, dst any) bool {
	if strings.TrimSpace(dataDir) == "" || strings.TrimSpace(section) == "" {
		return false
	}
	raw, err := os.ReadFile(filepath.Join(dataDir, ExternalOAuthClientsFileName))
	if err != nil || len(raw) == 0 {
		return false
	}
	var doc map[string]json.RawMessage
	if json.Unmarshal(raw, &doc) != nil {
		return false
	}
	secRaw, ok := doc[strings.ToLower(strings.TrimSpace(section))]
	if !ok || len(secRaw) == 0 {
		return false
	}
	return json.Unmarshal(secRaw, dst) == nil
}

// SpawnLoopbackServer 在本机 127.0.0.1 绑定 OAuth 回调端口并返回实际端口。
func SpawnLoopbackServer(
	ctx context.Context,
	preferredPorts []int,
	callbackPath string,
	onCallback func(q url.Values) (ok bool, msg string),
) (int, error) {
	var ln net.Listener
	var err error
	for _, port := range preferredPorts {
		ln, err = net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
		if err == nil {
			break
		}
	}
	if ln == nil {
		ln, err = net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return 0, fmt.Errorf("%s", i18n.T("ai.oauth.loopbackListenErr", i18n.Vars{"err": err}))
		}
	}
	actualPort := ln.Addr().(*net.TCPAddr).Port
	mux := http.NewServeMux()
	var once sync.Once
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	mux.HandleFunc(callbackPath, func(w http.ResponseWriter, req *http.Request) {
		ok, msg := onCallback(req.URL.Query())
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if ok {
			_, _ = w.Write([]byte("<!doctype html><html><meta charset='utf-8'><body style='font-family:system-ui;padding:32px;text-align:center'><h2>" + html.EscapeString(i18n.T("ai.oauth.authSuccessTitle")) + "</h2><p>" + html.EscapeString(msg) + "</p><p>" + html.EscapeString(i18n.T("ai.oauth.authCloseHint")) + "</p></body></html>"))
		} else {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte("<!doctype html><html><meta charset='utf-8'><body style='font-family:system-ui;padding:32px;text-align:center'><h2>" + html.EscapeString(i18n.T("ai.oauth.authFailedTitle")) + "</h2><p>" + html.EscapeString(msg) + "</p></body></html>"))
		}
		once.Do(func() {
			go func() {
				time.Sleep(800 * time.Millisecond)
				_ = srv.Shutdown(context.Background())
			}()
		})
	})
	go func() {
		<-ctx.Done()
		_ = srv.Shutdown(context.Background())
	}()
	go func() {
		_ = srv.Serve(ln)
	}()
	return actualPort, nil
}

func SpawnLoopbackListener(
	wg *sync.WaitGroup,
	ctx context.Context,
	listener net.Listener,
	callbackPath string,
	handler func(reqURL *url.URL) (string, error),
) {
	mux := http.NewServeMux()
	var once sync.Once
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	mux.HandleFunc(callbackPath, func(w http.ResponseWriter, req *http.Request) {
		label, err := handler(req.URL)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = fmt.Fprintf(w, "<!doctype html><html><meta charset='utf-8'><body style='font-family:system-ui;padding:40px;text-align:center'><h2>%s</h2><p>%s</p></body></html>", html.EscapeString(i18n.T("ai.oauth.authFailedTitle")), html.EscapeString(err.Error()))
		} else {
			_, _ = fmt.Fprintf(w, "<!doctype html><html><meta charset='utf-8'><body style='font-family:system-ui;padding:40px;text-align:center'><h2>%s</h2><p>%s</p></body></html>", html.EscapeString(i18n.T("ai.oauth.authSuccessTitle")), html.EscapeString(i18n.T("ai.oauth.authImportedHint", i18n.Vars{"label": label})))
		}
		once.Do(func() {
			go func() {
				time.Sleep(300 * time.Millisecond)
				_ = srv.Close()
			}()
		})
	})
	if wg != nil {
		wg.Add(1)
	}
	go func() {
		if wg != nil {
			defer wg.Done()
		}
		go func() {
			select {
			case <-ctx.Done():
				_ = srv.Close()
			case <-time.After(5 * time.Minute):
				_ = srv.Close()
			}
		}()
		_ = srv.Serve(listener)
	}()
}

func DecodeJWTPayload(jwt string) map[string]any {
	parts := strings.Split(strings.TrimSpace(jwt), ".")
	if len(parts) < 2 {
		return nil
	}
	seg := parts[1]
	switch len(seg) % 4 {
	case 2:
		seg += "=="
	case 3:
		seg += "="
	}
	raw, err := base64.URLEncoding.DecodeString(seg)
	if err != nil {
		return nil
	}
	var out map[string]any
	if json.Unmarshal(raw, &out) != nil {
		return nil
	}
	return out
}

func RandomBase64URL(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func PKCEChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func FirstString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func ExtractJSONErrorCode(body []byte) string {
	var doc map[string]any
	if json.Unmarshal(body, &doc) != nil {
		return ""
	}
	if errObj, ok := doc["error"].(map[string]any); ok {
		if code := FirstString(errObj, "code", "type", "status", "message"); code != "" {
			return code
		}
	}
	return FirstString(doc, "error", "error_code", "code")
}

func ParseIntervalSeconds(v any, fallback int) int {
	switch val := v.(type) {
	case float64:
		if val >= 1 {
			return int(val)
		}
	case string:
		var n int
		if _, err := fmt.Sscanf(strings.TrimSpace(val), "%d", &n); err == nil && n >= 1 {
			return n
		}
	}
	return fallback
}

func ParseISO8601Ms(raw string) int64 {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05Z"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UnixMilli()
		}
	}
	return 0
}
