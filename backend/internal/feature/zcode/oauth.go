package zcode

import (
	"bytes"
	"context"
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
	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/i18n"
)

type pendingOAuth struct {
	LoginID         string
	Provider        string
	State           string
	ReauthAccountID string
	ExpiresAt       int64
}

func (p *Plugin) httpClient() *http.Client {
	if p.svc.Host != nil && p.svc.Host.HTTPClient() != nil {
		return p.svc.Host.HTTPClient()
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func (p *Plugin) buildAuthorizeURL(provider, state string) string {
	provider = NormalizeProvider(provider)
	if provider == PartitionBigModel {
		q := url.Values{}
		q.Set("redirect", desktopOAuthRedirectURI)
		q.Set("appId", "zcode")
		q.Set("state", state)
		return p.bigModelBase() + "/login?" + q.Encode()
	}
	q := url.Values{}
	q.Set("redirect_uri", desktopOAuthRedirectURI)
	q.Set("response_type", "code")
	q.Set("client_id", defaultZaiOAuthClientID)
	q.Set("state", state)
	return p.zaiChatBase() + "/api/oauth/authorize?" + q.Encode()
}

func (p *Plugin) isAllowedZCodeOAuthURL(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u == nil {
		return false
	}
	sc := strings.ToLower(strings.TrimSpace(u.Scheme))
	if sc != "https" && sc != "http" {
		return false
	}
	allowedBases := []string{p.bigModelBase(), p.zaiChatBase()}
	matchedBase := false
	for _, base := range allowedBases {
		bu, bErr := url.Parse(strings.TrimSpace(base))
		if bErr == nil && bu != nil &&
			strings.EqualFold(u.Scheme, bu.Scheme) &&
			strings.EqualFold(u.Host, bu.Host) {
			matchedBase = true
			break
		}
	}
	if !matchedBase {
		return false
	}
	return u.Path == "/login" || u.Path == "/api/oauth/authorize"
}

func isZCodeCallbackURL(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u == nil {
		return false
	}
	if !strings.EqualFold(u.Scheme, "zcode") {
		return false
	}
	host := strings.ToLower(strings.TrimSpace(u.Host))
	if host == "oauth" || host == "zai-auth" {
		return true
	}
	q := u.Query()
	return strings.TrimSpace(q.Get("code")) != "" || strings.TrimSpace(q.Get("authCode")) != "" || strings.TrimSpace(q.Get("error")) != ""
}

func (p *Plugin) StartOAuth(_ context.Context, req spi.StartOAuthReq) (spi.OAuthSessionView, error) {
	var extra map[string]any
	if len(req.Extra) > 0 {
		_ = json.Unmarshal(req.Extra, &extra)
	}
	provider := NormalizeProvider(hostenv.FirstString(extra, "provider", "partitionKey", "channel", "variant"))
	loginID := "zcode_" + spi.RandomHex(8)
	state := spi.RandomHex(16)
	authURL := p.buildAuthorizeURL(provider, state)
	expMs := time.Now().Add(10 * time.Minute).UnixMilli()

	// 先关闭可能残留的上一次内置授权窗口，再挂载新会话
	p.ClearPendingOAuth()
	p.oauthMu.Lock()
	p.pending = &pendingOAuth{
		LoginID:         loginID,
		Provider:        provider,
		State:           state,
		ReauthAccountID: strings.TrimSpace(req.ReauthAccountID),
		ExpiresAt:       expMs,
	}
	p.oauthMu.Unlock()

	wvHost, wantBuiltin := p.resolveZCodeBuiltinHost(req.Mode, extra, authURL)
	manualHint := i18n.T("zcode.browserPrompt", providerDisplayName(provider))
	view := buildZCodeOAuthView(provider, loginID, authURL, strings.TrimSpace(req.ReauthAccountID), manualHint, expMs, wantBuiltin)

	bgCtx := context.Background()
	if p.svc.Events != nil && p.svc.Events.BackgroundContext() != nil {
		bgCtx = p.svc.Events.BackgroundContext()
	}
	if p.svc.OAuth != nil {
		bgCtx = p.svc.OAuth.Begin(bgCtx, view)
	}
	if wantBuiltin {
		p.openBuiltinZCodeOAuthWindow(bgCtx, wvHost, provider, loginID, authURL, manualHint, &view)
	}
	return view, nil
}

func (p *Plugin) resolveZCodeBuiltinHost(mode string, extra map[string]any, authURL string) (contract.OAuthWebViewHost, bool) {
	useBuiltin := !strings.EqualFold(strings.TrimSpace(mode), "external")
	if v, ok := extra["useBuiltinWindow"].(bool); ok {
		useBuiltin = v
	}
	var wvHost contract.OAuthWebViewHost
	if useBuiltin && p.svc.Host != nil {
		wvHost = p.svc.Host.OAuthWebView()
	}
	return wvHost, wvHost != nil && p.isAllowedZCodeOAuthURL(authURL)
}

func buildZCodeOAuthView(provider, loginID, authURL, reauthAccountID, manualHint string, expMs int64, wantBuiltin bool) spi.OAuthSessionView {
	view := spi.OAuthSessionView{
		Platform:        PlatformID,
		Mode:            "callback",
		LoginID:         loginID,
		AuthURL:         authURL,
		CallbackHint:    manualHint,
		ReauthAccountID: reauthAccountID,
		Status:          "pending",
		ExpiresAt:       expMs,
	}
	if wantBuiltin {
		view.Mode = "webview"
		view.BuiltinWindow = true
		view.CallbackHint = i18n.T("zcode.webviewPrompt", providerDisplayName(provider))
	}
	return view
}

func (p *Plugin) openBuiltinZCodeOAuthWindow(bgCtx context.Context, wvHost contract.OAuthWebViewHost, provider, loginID, authURL, manualHint string, view *spi.OAuthSessionView) {
	openErr := wvHost.OpenOAuthWindow(contract.OAuthWebViewRequest{
		LoginID:         loginID,
		Title:           i18n.T("zcode.webviewTitle", providerDisplayName(provider)),
		AuthURL:         authURL,
		CallbackSchemes: []string{"zcode"},
		Width:           520,
		Height:          740,
		Incognito:       true,
		OnCallbackIntercept: func(cbURL string) {
			if !isZCodeCallbackURL(cbURL) {
				return
			}
			callCtx, cancel := context.WithTimeout(bgCtx, 45*time.Second)
			defer cancel()
			if err := p.SubmitOAuthCallback(callCtx, loginID, cbURL); err != nil {
				p.ClearPendingOAuth()
				if p.svc.OAuth != nil {
					p.svc.OAuth.Finish(loginID, "failed", err.Error())
				}
			}
		},
		OnClosed: func() {
			p.oauthMu.Lock()
			stillPending := p.pending != nil && p.pending.LoginID == loginID
			if stillPending {
				p.pending = nil
			}
			p.oauthMu.Unlock()
			if stillPending && p.svc.OAuth != nil {
				p.svc.OAuth.Finish(loginID, "cancelled", i18n.T("zcode.webviewClosed"))
			}
		},
	})
	if openErr == nil {
		return
	}
	view.Mode = "callback"
	view.BuiltinWindow = false
	view.CallbackHint = manualHint
	if p.svc.OAuth != nil {
		p.svc.OAuth.Update(loginID, func(s *spi.OAuthSessionView) {
			s.Mode = "callback"
			s.BuiltinWindow = false
			s.CallbackHint = manualHint
		})
	}
}

func parseZCodeCallbackInput(raw string) (code, state string, err error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", "", errors.New(i18n.T("zcode.pasteCallbackPrompt"))
	}
	if strings.Contains(trimmed, "://") || strings.Contains(trimmed, "?") || strings.Contains(trimmed, "code=") || strings.Contains(trimmed, "authCode=") {
		parseTarget := trimmed
		if !strings.Contains(parseTarget, "://") {
			parseTarget = oauthCallbackSchemeURL + "?" + strings.TrimPrefix(parseTarget, "?")
		}
		u, uErr := url.Parse(parseTarget)
		if uErr != nil {
			return "", "", fmt.Errorf("%s: %w", i18n.T("zcode.parseCallbackFailed"), uErr)
		}
		q := u.Query()
		if errMsg := strings.TrimSpace(q.Get("error")); errMsg != "" {
			return "", "", errors.New(i18n.T("zcode.authDenied", errMsg))
		}
		code = strings.TrimSpace(q.Get("code"))
		if code == "" {
			code = strings.TrimSpace(q.Get("authCode"))
		}
		state = strings.TrimSpace(q.Get("state"))
		if code == "" {
			return "", "", errors.New(i18n.T("zcode.callbackMissingCode"))
		}
		return code, state, nil
	}
	return trimmed, "", nil
}

func (p *Plugin) SubmitOAuthCallback(ctx context.Context, loginID, callbackURL string) error {
	p.oauthMu.Lock()
	sess := p.pending
	p.oauthMu.Unlock()
	if sess == nil {
		return errors.New(i18n.T("zcode.noActiveSession"))
	}
	if strings.TrimSpace(loginID) != "" && sess.LoginID != strings.TrimSpace(loginID) {
		return errors.New(i18n.T("zcode.sessionIDMismatch"))
	}
	if time.Now().UnixMilli() > sess.ExpiresAt {
		p.ClearPendingOAuth()
		return errors.New(i18n.T("zcode.sessionExpiredRestart"))
	}
	code, cbState, err := parseZCodeCallbackInput(callbackURL)
	if err != nil {
		return err
	}
	if cbState != "" && sess.State != "" && cbState != sess.State {
		return errors.New(i18n.T("zcode.callbackStateMismatch"))
	}
	useState := cbState
	if useState == "" {
		useState = sess.State
	}

	creds, pl, err := p.exchangeOAuthCode(ctx, sess.Provider, code, useState)
	if err != nil {
		return err
	}
	var quotaRaw json.RawMessage
	if q, qErr := p.fetchQuota(ctx, pl, creds); qErr == nil {
		pl.PlanType = spi.NonEmptyOr(q.Plan, pl.PlanType)
		quotaRaw = hostenv.MustMarshalJSON(q)
	}
	identity := spi.NonEmptyOr(pl.Email, spi.NonEmptyOr(pl.DisplayName, spi.NonEmptyOr(pl.UserID, sess.Provider+"_oauth")))
	accID := sess.ReauthAccountID
	if accID == "" {
		accID = zcodeAccountID(sess.Provider, pl.UserID, identity)
	}
	cmd := spi.UpsertAccountCmd{
		ID:                accID,
		Platform:          PlatformID,
		PartitionKey:      sess.Provider,
		Identity:          identity,
		DisplayName:       spi.NonEmptyOr(pl.DisplayName, identity),
		CredentialsSealed: p.sealCredentials(creds),
		Payload:           hostenv.MustMarshalJSON(pl),
		Quota:             quotaRaw,
		LastRefreshedAt:   time.Now().UnixMilli(),
		SetActive:         sess.ReauthAccountID == "",
	}
	_, _, err = p.svc.Store.UpsertAccount(ctx, cmd)
	if err != nil {
		return err
	}
	p.ClearPendingOAuth()
	if p.svc.OAuth != nil {
		p.svc.OAuth.Finish(sess.LoginID, "completed", "")
	}
	if p.svc.Events != nil {
		p.svc.Events.NotifyPlatformChanged(PlatformID)
	}
	return nil
}

func (p *Plugin) ClearPendingOAuth() {
	p.oauthMu.Lock()
	var prevID string
	if p.pending != nil {
		prevID = p.pending.LoginID
		p.pending = nil
	}
	p.oauthMu.Unlock()
	if prevID != "" && p.svc.Host != nil {
		if wv := p.svc.Host.OAuthWebView(); wv != nil {
			wv.CloseOAuthWindow(prevID)
		}
	}
}

func (p *Plugin) exchangeOAuthCode(ctx context.Context, provider, code, state string) (Credentials, Payload, error) {
	provider = NormalizeProvider(provider)
	reqBody, _ := json.Marshal(map[string]any{
		"provider":     provider,
		"code":         code,
		"redirect_uri": desktopOAuthRedirectURI,
		"state":        state,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.zcodeBase()+"/api/v1/oauth/token", bytes.NewReader(reqBody))
	if err != nil {
		return Credentials{}, Payload{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "ZCode/"+defaultAppVersion)

	resp, err := p.httpClient().Do(req)
	if err != nil {
		return Credentials{}, Payload{}, fmt.Errorf("%s: %w", i18n.T("zcode.exchangeTokenFailed"), err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Credentials{}, Payload{}, errors.New(i18n.T("zcode.exchangeTokenHTTP", resp.StatusCode))
	}

	var root map[string]any
	if err := json.Unmarshal(body, &root); err != nil {
		return Credentials{}, Payload{}, fmt.Errorf("%s: %w", i18n.T("zcode.parseOAuthRespFailed"), err)
	}
	if codeVal, ok := hostenv.JSONInt64Field(root, "code"); ok && codeVal != 0 {
		return Credentials{}, Payload{}, errors.New(i18n.T("zcode.exchangeOAuthFailed", spi.NonEmptyOr(hostenv.FirstString(root, "msg", "message"), i18n.T("zcode.upstreamNonZero"))))
	}
	data, _ := root["data"].(map[string]any)
	if data == nil {
		return Credentials{}, Payload{}, errors.New(i18n.T("zcode.oauthRespMissingData"))
	}
	zcodeJWT := hostenv.FirstString(data, "token", "zcode_jwt_token")
	if zcodeJWT == "" {
		return Credentials{}, Payload{}, errors.New(i18n.T("zcode.oauthRespMissingJWT"))
	}

	provMap, _ := data[provider].(map[string]any)
	accessTok := spi.NonEmptyOr(
		hostenv.FirstString(provMap, "access_token", "accessToken"),
		hostenv.FirstString(data, "access_token", "accessToken"),
	)
	refreshTok := spi.NonEmptyOr(
		hostenv.FirstString(provMap, "refresh_token", "refreshToken"),
		hostenv.FirstString(data, "refresh_token", "refreshToken"),
	)
	if accessTok == "" {
		return Credentials{}, Payload{}, errors.New(i18n.T("zcode.oauthRespMissingAccessToken", providerDisplayName(provider)))
	}

	pl := Payload{
		Provider: provider,
		AuthMode: AuthModeOAuth,
	}
	if provider == PartitionZai {
		if inlineUser, ok := data["user"].(map[string]any); ok {
			applyUserInfoMap(&pl, inlineUser)
		}
		bizTok, bizErr := p.exchangeZaiBusinessToken(ctx, accessTok)
		if bizErr != nil || strings.TrimSpace(bizTok) == "" {
			if bizErr != nil {
				return Credentials{}, Payload{}, fmt.Errorf("%s: %w", i18n.T("zcode.zaiExchangeFailed"), bizErr)
			}
			return Credentials{}, Payload{}, errors.New(i18n.T("zcode.zaiExchangeMissingToken"))
		}
		accessTok = bizTok
		if info, err := p.fetchZaiUserInfo(ctx, accessTok); err == nil && info != nil {
			applyUserInfoMap(&pl, info)
		}
	} else {
		if info, err := p.fetchBigModelUserInfo(ctx, accessTok); err == nil && info != nil {
			applyUserInfoMap(&pl, info)
		}
	}
	if pl.UserID == "" {
		pl.UserID = extractJWTSubject(zcodeJWT)
	}
	return Credentials{
		AccessToken:   accessTok,
		RefreshToken:  refreshTok,
		ZCodeJWTToken: zcodeJWT,
	}, pl, nil
}

func (p *Plugin) exchangeZaiBusinessToken(ctx context.Context, oauthAccess string) (string, error) {
	reqBody, _ := json.Marshal(map[string]string{"token": oauthAccess})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.zaiAPIBase()+"/api/auth/z/login", bytes.NewReader(reqBody))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.httpClient().Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var root map[string]any
	if err := json.NewDecoder(io.LimitReader(resp.Body, 512<<10)).Decode(&root); err != nil {
		return "", err
	}
	if codeVal, hasCode := hostenv.JSONInt64Field(root, "code"); hasCode && codeVal != 0 && codeVal != 200 {
		return "", errors.New(spi.NonEmptyOr(hostenv.FirstString(root, "msg", "message"), i18n.T("zcode.zaiExchangeFailed")))
	}
	if successVal, hasSuccess := root["success"].(bool); hasSuccess && !successVal {
		return "", errors.New(spi.NonEmptyOr(hostenv.FirstString(root, "msg", "message"), i18n.T("zcode.zaiExchangeFailed")))
	}
	if data, ok := root["data"].(map[string]any); ok {
		if tok := hostenv.FirstString(data, "access_token", "accessToken", "token"); tok != "" {
			return tok, nil
		}
	}
	if tok := hostenv.FirstString(root, "access_token", "accessToken"); tok != "" {
		return tok, nil
	}
	return "", errors.New(i18n.T("zcode.zaiExchangeMissingToken"))
}

func (p *Plugin) fetchZaiUserInfo(ctx context.Context, accessTok string) (map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.zaiChatBase()+"/api/oauth/userinfo", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+accessTok)
	resp, err := p.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var out map[string]any
	if err := json.NewDecoder(io.LimitReader(resp.Body, 512<<10)).Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

func (p *Plugin) fetchBigModelUserInfo(ctx context.Context, accessTok string) (map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.bigModelOpenBase()+"/api/biz/customer/getCustomerInfo", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", accessTok)
	resp, err := p.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var root map[string]any
	if err := json.NewDecoder(io.LimitReader(resp.Body, 512<<10)).Decode(&root); err != nil {
		return nil, err
	}
	if data, ok := root["data"].(map[string]any); ok {
		return data, nil
	}
	return root, nil
}

func applyUserInfoMap(pl *Payload, info map[string]any) {
	if info == nil {
		return
	}
	pl.UserInfoRaw = info
	if uid := hostenv.FirstString(info, "id", "user_id", "userId", "sub", "customerId"); uid != "" {
		pl.UserID = uid
	}
	if email := hostenv.FirstString(info, "email", "mail"); email != "" {
		pl.Email = email
	}
	if name := hostenv.FirstString(info, "displayName", "name", "username", "nickName", "customerName"); name != "" {
		pl.DisplayName = name
	}
	if avatar := hostenv.FirstString(info, "avatar", "avatarUrl", "picture"); avatar != "" {
		pl.AvatarURL = avatar
	}
}
