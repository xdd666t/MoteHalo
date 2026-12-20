package windsurf

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

const (
	devinBrowserUA      = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/147.0.0.0 Safari/537.36"
	devinSecChUA        = `"Google Chrome";v="147", "Not.A/Brand";v="8", "Chromium";v="147"`
	devinConnectUA      = "connect-go/1.18.1 (go1.26.1)"
	devinAuthCodeWebURL = "https://app.devin.ai/auth/windsurf/show-auth-code"
)

type pendingOAuth struct {
	LoginID         string
	ReauthAccountID string
	ExpiresAt       int64
}

type devinFullRefresh struct {
	IDEToken           string
	SessionToken       string
	Auth1Token         string
	AccountID          string
	OrgID              string
	UserStatusProtoB64 string
}

func (p *Plugin) httpClient() *http.Client {
	if p.svc.Host != nil && p.svc.Host.HTTPClient() != nil {
		return p.svc.Host.HTTPClient()
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func (p *Plugin) StartOAuth(_ context.Context, req spi.StartOAuthReq) (spi.OAuthSessionView, error) {
	loginID := "ws_oauth_" + spi.RandomHex(6)
	expiresAt := time.Now().Add(10 * time.Minute).UnixMilli()
	u, _ := url.Parse(devinAuthCodeWebURL)
	q := u.Query()
	q.Set("prompt", "select_account")
	q.Set("state", spi.RandomUUIDv4())
	q.Set("intent", "windsurf")
	q.Set("workflow", "")
	q.Set("from", "redirect")
	u.RawQuery = q.Encode()
	authURL := u.String()
	view := spi.OAuthSessionView{
		Platform:        PlatformID,
		Mode:            "browser",
		LoginID:         loginID,
		AuthURL:         authURL,
		CallbackHint:    i18n.T("windsurf.browserPrompt"),
		ReauthAccountID: strings.TrimSpace(req.ReauthAccountID),
		Status:          "pending",
		ExpiresAt:       expiresAt,
	}
	_ = p.svc.OAuth.Begin(p.svc.Events.BackgroundContext(), view)
	p.oauthMu.Lock()
	p.pending = &pendingOAuth{LoginID: loginID, ReauthAccountID: strings.TrimSpace(req.ReauthAccountID), ExpiresAt: expiresAt}
	p.oauthMu.Unlock()
	return view, nil
}

func (p *Plugin) ClearPendingOAuth() {
	p.oauthMu.Lock()
	p.pending = nil
	p.oauthMu.Unlock()
}

func (p *Plugin) SubmitOAuthCallback(ctx context.Context, loginID, callbackInput string) error {
	raw := strings.TrimSpace(callbackInput)
	if raw == "" {
		return errors.New(i18n.T("windsurf.pastePrompt"))
	}
	reauthID := ""
	p.oauthMu.Lock()
	if p.pending != nil && (loginID == "" || p.pending.LoginID == loginID) {
		loginID = p.pending.LoginID
		reauthID = p.pending.ReauthAccountID
	}
	p.oauthMu.Unlock()

	var cmd spi.UpsertAccountCmd
	var err error
	switch {
	case strings.HasPrefix(raw, "auth1_"):
		cmd, err = p.buildUpsertFromAuth1(ctx, "", raw)
	case strings.HasPrefix(raw, "devin-session-token$"):
		cmd, err = p.buildUpsertFromSessionToken(ctx, "", raw, "", "")
	case strings.HasPrefix(raw, "sk-ws-"):
		cmd, err = p.buildUpsertFromFirebaseKey(ctx, "", raw, "")
	default:
		code := raw
		if u, parseErr := url.Parse(raw); parseErr == nil {
			if c := strings.TrimSpace(u.Query().Get("code")); c != "" {
				code = c
			}
		}
		cmd, err = p.exchangeDevinDesktopCode(ctx, code)
	}
	if err != nil {
		return err
	}
	if reauthID != "" {
		cmd.ID = reauthID
	}
	if _, _, err = p.svc.Store.UpsertAccount(ctx, cmd); err != nil {
		return err
	}
	p.ClearPendingOAuth()
	if loginID != "" {
		p.svc.OAuth.Finish(loginID, "completed", "")
	}
	p.svc.Events.NotifyPlatformChanged(PlatformID)
	return nil
}

// LoginDevinPassword 执行 Windsurf Devin Auth (2026-04+) 官方邮密登录并刷新完整凭据链。
func (p *Plugin) LoginDevinPassword(ctx context.Context, email, password string) (string, error) {
	email = strings.TrimSpace(email)
	if email == "" || password == "" {
		return "", errors.New(i18n.T("windsurf.emptyEmailPassword"))
	}
	reqBody, _ := json.Marshal(map[string]any{
		"email":    email,
		"password": password,
		"product":  "Windsurf",
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.webBase()+"/_devin-auth/password/login", bytes.NewReader(reqBody))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")
	req.Header.Set("Origin", p.webBase())
	req.Header.Set("Referer", p.webBase()+"/account/login")
	req.Header.Set("User-Agent", devinBrowserUA)
	req.Header.Set("Sec-Fetch-Dest", "empty")
	req.Header.Set("Sec-Fetch-Mode", "cors")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.Header.Set("sec-ch-ua", devinSecChUA)
	req.Header.Set("sec-ch-ua-mobile", "?0")
	req.Header.Set("sec-ch-ua-platform", `"Windows"`)

	resp, err := p.httpClient().Do(req)
	if err != nil {
		return "", fmt.Errorf("%s: %w", i18n.T("windsurf.devinLoginReqFailed"), err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if resp.StatusCode == http.StatusNotFound {
		return "", errors.New(i18n.T("windsurf.emailNotRegistered"))
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return "", errors.New(i18n.T("windsurf.wrongEmailPassword"))
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return "", errors.New(i18n.T("windsurf.rateLimited429"))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("%s", i18n.T("windsurf.devinLoginFailed", resp.StatusCode))
	}
	var parsed struct {
		Token string `json:"token"`
		Email string `json:"email"`
	}
	if err = json.Unmarshal(body, &parsed); err != nil || !strings.HasPrefix(parsed.Token, "auth1_") {
		return "", errors.New(i18n.T("windsurf.devinMissingAuth1"))
	}
	cmd, err := p.buildUpsertFromAuth1(ctx, spi.NonEmptyOr(parsed.Email, email), parsed.Token)
	if err != nil {
		return "", err
	}
	acc, _, err := p.svc.Store.UpsertAccount(ctx, cmd)
	if err != nil {
		return "", err
	}
	return acc.ID, nil
}

func (p *Plugin) exchangeDevinDesktopCode(ctx context.Context, code string) (spi.UpsertAccountCmd, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return spi.UpsertAccountCmd{}, errors.New(i18n.T("windsurf.emptyAuthCode"))
	}
	base := p.legacyServerBase("")
	exch, err := p.connectJSONPost(ctx, base+"/exa.seat_management_pb.SeatManagementService/ExchangeDevinCode", map[string]any{"code": code}, "")
	if err != nil {
		return spi.UpsertAccountCmd{}, fmt.Errorf("%s: %w", i18n.T("windsurf.exchangeCodeFailed"), err)
	}
	sessTok := hostenv.FirstString(exch, "sessionToken", "session_token")
	if !strings.HasPrefix(sessTok, "devin-session-token$") {
		return spi.UpsertAccountCmd{}, errors.New(i18n.T("windsurf.exchangeMissingSession"))
	}
	acctID := hostenv.FirstString(exch, "accountId", "account_id")
	orgID := hostenv.FirstString(exch, "primaryOrgId", "primary_org_id")
	ident, _ := p.connectJSONPost(ctx, base+"/exa.seat_management_pb.SeatManagementService/GetCurrentUserName", map[string]any{}, sessTok)
	name := hostenv.FirstString(ident, "name", "email")
	return p.buildUpsertFromSessionToken(ctx, name, sessTok, acctID, orgID)
}

func (p *Plugin) fullRefreshFromAuth1(ctx context.Context, auth1 string) (devinFullRefresh, error) {
	delay := p.RetryDelay
	if delay <= 0 {
		delay = 500 * time.Millisecond
	}
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		res, retryable, err := p.fullRefreshFromAuth1Once(ctx, auth1)
		if err == nil {
			return res, nil
		}
		lastErr = err
		if !retryable || attempt == 2 {
			return devinFullRefresh{}, err
		}
		timer := time.NewTimer(delay * time.Duration(attempt+1))
		select {
		case <-ctx.Done():
			timer.Stop()
			return devinFullRefresh{}, ctx.Err()
		case <-timer.C:
		}
	}
	return devinFullRefresh{}, lastErr
}

func (p *Plugin) fullRefreshFromAuth1Once(ctx context.Context, auth1 string) (devinFullRefresh, bool, error) {
	sessTok, auth1Back, acctID, orgID, retryable, err := p.postWindsurfPostAuth(ctx, auth1)
	if err != nil {
		return devinFullRefresh{}, retryable, err
	}
	ott, retryable, err := p.fetchWindsurfOneTimeToken(ctx, sessTok, auth1Back, acctID, orgID)
	if err != nil {
		return devinFullRefresh{}, retryable, err
	}
	ideToken, retryable, err := p.registerWindsurfUser(ctx, ott)
	if err != nil {
		return devinFullRefresh{}, retryable, err
	}
	protoB64 := p.fetchWindsurfCurrentUserProto(ctx, sessTok, auth1Back, acctID, orgID)

	return devinFullRefresh{
		IDEToken:           ideToken,
		SessionToken:       sessTok,
		Auth1Token:         auth1Back,
		AccountID:          acctID,
		OrgID:              orgID,
		UserStatusProtoB64: protoB64,
	}, false, nil
}

func (p *Plugin) postWindsurfPostAuth(ctx context.Context, auth1 string) (sessTok, auth1Back, acctID, orgID string, retryable bool, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.webBase()+"/_backend/exa.seat_management_pb.SeatManagementService/WindsurfPostAuth", bytes.NewReader(encodeProtoStringField(1, auth1)))
	if err != nil {
		return "", "", "", "", false, err
	}
	req.Header.Set("Content-Type", "application/proto")
	req.Header.Set("connect-protocol-version", "1")
	req.Header.Set("Accept", "application/proto")
	req.Header.Set("Origin", p.webBase())
	req.Header.Set("x-devin-auth1-token", auth1)
	req.Header.Set("User-Agent", devinBrowserUA)

	resp, err := p.httpClient().Do(req)
	if err != nil {
		return "", "", "", "", true, fmt.Errorf("%s: %w", i18n.T("windsurf.postAuthFailed"), err)
	}
	paBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return "", "", "", "", false, errors.New(i18n.T("windsurf.reauthAuth1Expired"))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", "", "", resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500, fmt.Errorf("%s", i18n.T("windsurf.postAuthHTTP", resp.StatusCode))
	}
	sessTok, ok := protoFirstString(paBytes, 1)
	if !ok || !strings.HasPrefix(sessTok, "devin-session-token$") {
		return "", "", "", "", false, errors.New(i18n.T("windsurf.postAuthMissingToken"))
	}
	auth1Back, ok = protoFirstString(paBytes, 3)
	if !ok || auth1Back == "" {
		auth1Back = auth1
	}
	acctID, _ = protoFirstString(paBytes, 4)
	orgID, _ = protoFirstString(paBytes, 5)
	return sessTok, auth1Back, acctID, orgID, false, nil
}

func (p *Plugin) fetchWindsurfOneTimeToken(ctx context.Context, sessTok, auth1Back, acctID, orgID string) (string, bool, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, p.webBase()+"/_backend/exa.seat_management_pb.SeatManagementService/GetOneTimeAuthToken", bytes.NewReader(encodeProtoStringField(1, sessTok)))
	p.applyDevinSessionHeaders(req, sessTok, auth1Back, acctID, orgID)
	req.Header.Set("Origin", p.webBase())
	req.Header.Set("Referer", p.webBase()+"/editor/auth-success")

	resp, err := p.httpClient().Do(req)
	if err != nil {
		return "", true, fmt.Errorf("%s: %w", i18n.T("windsurf.getOttFailed"), err)
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return "", false, fmt.Errorf("%s", i18n.T("windsurf.reauthOttHTTP", resp.StatusCode))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500, fmt.Errorf("%s", i18n.T("windsurf.getOttHTTP", resp.StatusCode))
	}
	ott, ok := protoFirstString(body, 1)
	if !ok || !strings.HasPrefix(ott, "ott$") {
		return "", false, errors.New(i18n.T("windsurf.getOttMissing"))
	}
	return ott, false, nil
}

func (p *Plugin) registerWindsurfUser(ctx context.Context, ott string) (string, bool, error) {
	// RegisterUser must use connect-go UA without x-devin-* headers.
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, p.registerBase()+"/exa.seat_management_pb.SeatManagementService/RegisterUser", bytes.NewReader(encodeProtoStringField(1, ott)))
	req.Header.Set("Content-Type", "application/proto")
	req.Header.Set("connect-protocol-version", "1")
	req.Header.Set("User-Agent", devinConnectUA)
	resp, err := p.httpClient().Do(req)
	if err != nil {
		return "", true, fmt.Errorf("%s: %w", i18n.T("windsurf.registerUserFailed"), err)
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500, fmt.Errorf("%s", i18n.T("windsurf.registerUserHTTP", resp.StatusCode))
	}
	ideToken, ok := extractASCIIPrefixedToken(body, "devin-session-token$")
	if !ok {
		return "", false, errors.New(i18n.T("windsurf.registerUserMissingIDEToken"))
	}
	return ideToken, false, nil
}

func (p *Plugin) fetchWindsurfCurrentUserProto(ctx context.Context, sessTok, auth1Back, acctID, orgID string) string {
	cuBody := append(encodeProtoStringField(1, sessTok), 0x10, 0x01, 0x20, 0x01)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, p.webBase()+"/_backend/exa.seat_management_pb.SeatManagementService/GetCurrentUser", bytes.NewReader(cuBody))
	p.applyDevinSessionHeaders(req, sessTok, auth1Back, acctID, orgID)
	resp, err := p.httpClient().Do(req)
	if err != nil {
		return ""
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || len(body) == 0 {
		return ""
	}
	return base64.StdEncoding.EncodeToString(body)
}

func (p *Plugin) applyDevinSessionHeaders(req *http.Request, sessTok, auth1Back, acctID, orgID string) {
	req.Header.Set("Content-Type", "application/proto")
	req.Header.Set("connect-protocol-version", "1")
	req.Header.Set("Accept", "application/proto")
	req.Header.Set("x-auth-token", sessTok)
	req.Header.Set("x-devin-session-token", sessTok)
	req.Header.Set("x-devin-account-id", acctID)
	req.Header.Set("x-devin-primary-org-id", orgID)
	req.Header.Set("x-devin-auth1-token", auth1Back)
	req.Header.Set("User-Agent", devinBrowserUA)
}
