package zed

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

type pendingOAuth struct {
	LoginID         string
	Port            int
	PrivateKey      *rsa.PrivateKey
	ReauthAccountID string
	ExpiresAt       int64
	Server          *http.Server
	Listener        net.Listener
}

func zedCallbackSuccessHTML() string {
	return `<!doctype html><html><head><meta charset="utf-8"><title>` + i18n.T("zed.htmlTitle") + `</title></head>` +
		`<body style="font-family:sans-serif;background:#0f172a;color:#e2e8f0;padding:36px;text-align:center;">` +
		`<h2 style="color:#22c55e;">` + i18n.T("zed.htmlHeading") + `</h2>` +
		`<p>` + i18n.T("zed.htmlBody") + `</p>` +
		`<script>setTimeout(function(){window.close();},1200);</script></body></html>`
}

func decodeURLSafeBase64(raw string) ([]byte, error) {
	s := strings.TrimSpace(raw)
	if b, err := base64.RawURLEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	if b, err := base64.URLEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return base64.StdEncoding.DecodeString(s)
}

func decryptAccessToken(priv *rsa.PrivateKey, encryptedB64 string) (string, error) {
	if priv == nil {
		return "", errors.New(i18n.T("zed.missingRSAPrivateKey"))
	}
	ciphertext, err := decodeURLSafeBase64(encryptedB64)
	if err != nil {
		return "", fmt.Errorf("%s: %w", i18n.T("zed.parseBase64Failed"), err)
	}
	plain, err := rsa.DecryptOAEP(sha256.New(), rand.Reader, priv, ciphertext, nil)
	if err != nil {
		plain, err = rsa.DecryptPKCS1v15(rand.Reader, priv, ciphertext) //nolint:staticcheck // Zed OAuth protocol fallback compatibility
		if err != nil {
			return "", fmt.Errorf("%s: %w", i18n.T("zed.decryptTokenFailed"), err)
		}
	}
	tok := strings.TrimSpace(string(plain))
	if tok == "" {
		return "", errors.New(i18n.T("zed.decryptedTokenEmpty"))
	}
	return tok, nil
}

// StartOAuth 启动 Zed 官方原生 RSA-2048 回环 OAuth 登录。
func (p *Plugin) StartOAuth(_ context.Context, req spi.StartOAuthReq) (spi.OAuthSessionView, error) {
	p.ClearPendingOAuth()

	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return spi.OAuthSessionView{}, fmt.Errorf("%s: %w", i18n.T("zed.genRSAKeyFailed"), err)
	}
	pubB64 := base64.RawURLEncoding.EncodeToString(x509.MarshalPKCS1PublicKey(&priv.PublicKey))

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return spi.OAuthSessionView{}, fmt.Errorf("%s: %w", i18n.T("zed.listenCallbackFailed"), err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	loginID := "zed_oauth_" + spi.RandomHex(6)
	expiresAt := time.Now().Add(10 * time.Minute).UnixMilli()
	authURL := fmt.Sprintf("%s/native_app_signin?native_app_port=%d&native_app_public_key=%s", p.signInBase(), port, pubB64)

	view := spi.OAuthSessionView{
		Platform:        PlatformID,
		Mode:            "browser",
		LoginID:         loginID,
		AuthURL:         authURL,
		CallbackHint:    i18n.T("zed.browserPrompt", port),
		ReauthAccountID: strings.TrimSpace(req.ReauthAccountID),
		Status:          "pending",
		ExpiresAt:       expiresAt,
	}
	sessCtx := p.svc.OAuth.Begin(p.svc.Events.BackgroundContext(), view)

	mux := http.NewServeMux()
	pend := &pendingOAuth{
		LoginID:         loginID,
		Port:            port,
		PrivateKey:      priv,
		ReauthAccountID: strings.TrimSpace(req.ReauthAccountID),
		ExpiresAt:       expiresAt,
		Listener:        ln,
	}
	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	pend.Server = srv
	mux.HandleFunc("/", p.newZedOAuthCallbackHandler(sessCtx, pend))

	p.oauthMu.Lock()
	p.pending = pend
	p.oauthMu.Unlock()

	p.startZedOAuthWorkers(sessCtx, loginID, srv, ln)
	return view, nil
}

func (p *Plugin) newZedOAuthCallbackHandler(sessCtx context.Context, pend *pendingOAuth) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if errCode := strings.TrimSpace(q.Get("error")); errCode != "" {
			msg := i18n.T("zed.authFailedPrefix") + errCode
			if desc := strings.TrimSpace(q.Get("error_description")); desc != "" {
				msg += " (" + desc + ")"
			}
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(msg))
			p.svc.OAuth.Finish(pend.LoginID, "failed", msg)
			go p.ClearPendingOAuth()
			return
		}
		userID := strings.TrimSpace(q.Get("user_id"))
		encTok := strings.TrimSpace(q.Get("access_token"))
		if userID == "" || encTok == "" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(i18n.T("zed.callbackMissingParams")))
			return
		}
		if err := p.completeOAuthCredentials(sessCtx, pend, userID, encTok); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(err.Error()))
			p.svc.OAuth.Finish(pend.LoginID, "failed", err.Error())
			go p.ClearPendingOAuth()
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(zedCallbackSuccessHTML()))
		go p.ClearPendingOAuth()
	}
}

func (p *Plugin) startZedOAuthWorkers(sessCtx context.Context, loginID string, srv *http.Server, ln net.Listener) {
	p.svc.Events.BackgroundWG().Add(1)
	go func() {
		defer p.svc.Events.BackgroundWG().Done()
		_ = srv.Serve(ln)
	}()

	p.svc.Events.BackgroundWG().Add(1)
	go func() {
		defer p.svc.Events.BackgroundWG().Done()
		timer := time.NewTimer(10 * time.Minute)
		defer timer.Stop()
		select {
		case <-sessCtx.Done():
			p.closePendingIfMatch(loginID)
		case <-timer.C:
			p.svc.OAuth.Finish(loginID, "expired", i18n.T("zed.loginTimeout"))
			p.closePendingIfMatch(loginID)
		}
	}()
}

func (p *Plugin) closePendingIfMatch(loginID string) {
	p.oauthMu.Lock()
	if p.pending == nil || (loginID != "" && p.pending.LoginID != loginID) {
		p.oauthMu.Unlock()
		return
	}
	pend := p.pending
	p.pending = nil
	p.oauthMu.Unlock()
	if pend.Server != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = pend.Server.Shutdown(ctx)
		cancel()
	}
	if pend.Listener != nil {
		_ = pend.Listener.Close()
	}
}

func (p *Plugin) ClearPendingOAuth() {
	p.closePendingIfMatch("")
}

func (p *Plugin) completeOAuthCredentials(ctx context.Context, pend *pendingOAuth, userID, encryptedToken string) error {
	accessToken, err := decryptAccessToken(pend.PrivateKey, encryptedToken)
	if err != nil {
		return err
	}
	cmd, err := p.buildUpsertFromCredentials(ctx, userID, accessToken, pend.ReauthAccountID)
	if err != nil {
		return err
	}
	if _, _, err = p.svc.Store.UpsertAccount(ctx, cmd); err != nil {
		return err
	}
	p.svc.OAuth.Finish(pend.LoginID, "completed", "")
	p.svc.Events.NotifyPlatformChanged(PlatformID)
	return nil
}

// SubmitOAuthCallback 允许在自动回环不可达时手动粘贴 127.0.0.1 回调链接完成 RSA 解密登录。
func (p *Plugin) SubmitOAuthCallback(ctx context.Context, loginID, callbackURL string) error {
	raw := strings.TrimSpace(callbackURL)
	if raw == "" {
		return errors.New(i18n.T("zed.emptyCallbackURL"))
	}
	p.oauthMu.Lock()
	pend := p.pending
	p.oauthMu.Unlock()
	if pend == nil || (loginID != "" && pend.LoginID != loginID) {
		return errors.New(i18n.T("zed.noActiveSession"))
	}
	if time.Now().UnixMilli() > pend.ExpiresAt {
		p.ClearPendingOAuth()
		return errors.New(i18n.T("zed.sessionTimeout"))
	}

	normalized := raw
	if !strings.HasPrefix(normalized, "http://") && !strings.HasPrefix(normalized, "https://") {
		if strings.HasPrefix(normalized, "?") {
			normalized = fmt.Sprintf("http://127.0.0.1:%d/%s", pend.Port, normalized)
		} else {
			normalized = fmt.Sprintf("http://127.0.0.1:%d/%s", pend.Port, strings.TrimPrefix(normalized, "/"))
		}
	}
	parsed, err := url.Parse(normalized)
	if err != nil {
		return fmt.Errorf("%s: %w", i18n.T("zed.parseCallbackFailed"), err)
	}
	host := strings.ToLower(parsed.Hostname())
	if host != "127.0.0.1" && host != "localhost" {
		return errors.New(i18n.T("zed.callbackHostInvalid"))
	}
	if portStr := parsed.Port(); portStr != "" {
		if gotPort, convErr := strconv.Atoi(portStr); convErr != nil || gotPort != pend.Port {
			return fmt.Errorf("%s", i18n.T("zed.callbackPortMismatch", pend.Port))
		}
	}
	q := parsed.Query()
	if errCode := strings.TrimSpace(q.Get("error")); errCode != "" {
		return fmt.Errorf("%s", i18n.T("zed.authFailedFmt", errCode))
	}
	userID := strings.TrimSpace(q.Get("user_id"))
	encTok := strings.TrimSpace(q.Get("access_token"))
	if userID == "" || encTok == "" {
		return errors.New(i18n.T("zed.callbackMissingQueryParams"))
	}
	if err = p.completeOAuthCredentials(ctx, pend, userID, encTok); err != nil {
		return err
	}
	p.ClearPendingOAuth()
	return nil
}
