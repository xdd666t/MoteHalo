package grok

import (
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

const deviceGrantType = "urn:ietf:params:oauth:grant-type:device_code"

type pendingOAuth struct {
	LoginID          string
	DeviceCode       string
	TokenEndpoint    string
	UserinfoEndpoint string
	IntervalSec      int
	ReauthAccountID  string
	ExpiresAt        int64
}

type oidcDiscoveryResp struct {
	DeviceAuthEndpoint string `json:"device_authorization_endpoint"`
	TokenEndpoint      string `json:"token_endpoint"`
	UserinfoEndpoint   string `json:"userinfo_endpoint"`
}

type oidcDeviceResp struct {
	DeviceCode              string `json:"device_code"`
	UserCode                string `json:"user_code"`
	VerificationURI         string `json:"verification_uri"`
	VerificationURIComplete string `json:"verification_uri_complete"`
	ExpiresIn               int64  `json:"expires_in"`
	Interval                int    `json:"interval"`
}

type oidcTokenResp struct {
	AccessToken      string `json:"access_token"`
	RefreshToken     string `json:"refresh_token"`
	IDToken          string `json:"id_token"`
	TokenType        string `json:"token_type"`
	ExpiresIn        int64  `json:"expires_in"`
	Error            string `json:"error"`
	ErrorDescription string `json:"error_description"`
}

func (p *Plugin) httpClient(ctx context.Context) *http.Client {
	if p.svc.Host != nil && p.svc.Host.HTTPClient() != nil {
		return p.svc.Host.HTTPClient()
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func isAllowedXAIEndpoint(rawURL, issuerOverride string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Hostname() == "" {
		return false
	}
	if issuerOverride != "" && issuerOverride != defaultOIDCIssuer {
		return strings.EqualFold(u.Scheme, "http") || strings.EqualFold(u.Scheme, "https")
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return h == "x.ai" || strings.HasSuffix(h, ".x.ai")
}

func (p *Plugin) discoverOIDC(ctx context.Context) (oidcDiscoveryResp, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.oidcIssuer()+"/.well-known/openid-configuration", nil)
	if err != nil {
		return oidcDiscoveryResp{}, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := p.httpClient(ctx).Do(req)
	if err != nil {
		return oidcDiscoveryResp{}, fmt.Errorf("%s: %w", i18n.T("grok.oidcDiscoveryReqFailed"), err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return oidcDiscoveryResp{}, fmt.Errorf("%s", i18n.T("grok.oidcDiscoveryHTTP", resp.StatusCode))
	}
	var out oidcDiscoveryResp
	if err = json.Unmarshal(body, &out); err != nil {
		return oidcDiscoveryResp{}, fmt.Errorf("%s: %w", i18n.T("grok.oidcDiscoveryParseFailed"), err)
	}
	if strings.TrimSpace(out.DeviceAuthEndpoint) == "" || strings.TrimSpace(out.TokenEndpoint) == "" {
		return oidcDiscoveryResp{}, errors.New(i18n.T("grok.oidcDiscoveryMissingEndpoints"))
	}
	if !isAllowedXAIEndpoint(out.DeviceAuthEndpoint, p.OIDCIssuerURL) || !isAllowedXAIEndpoint(out.TokenEndpoint, p.OIDCIssuerURL) {
		return oidcDiscoveryResp{}, errors.New(i18n.T("grok.oidcDiscoveryUntrustedDomain"))
	}
	if strings.TrimSpace(out.UserinfoEndpoint) != "" && !isAllowedXAIEndpoint(out.UserinfoEndpoint, p.OIDCIssuerURL) {
		out.UserinfoEndpoint = ""
	}
	return out, nil
}

func decodeJWTClaims(token string) map[string]any {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) < 2 {
		return nil
	}
	b, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		b, err = base64.URLEncoding.DecodeString(parts[1])
		if err != nil {
			return nil
		}
	}
	var m map[string]any
	if err = json.Unmarshal(b, &m); err != nil {
		return nil
	}
	return m
}

func mergeClaims(primary, fallback map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range fallback {
		out[k] = v
	}
	for k, v := range primary {
		out[k] = v
	}
	return out
}

func (p *Plugin) fetchUserinfo(ctx context.Context, endpoint, accessToken string) map[string]any {
	if strings.TrimSpace(endpoint) == "" || strings.TrimSpace(accessToken) == "" {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")
	resp, err := p.httpClient(ctx).Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil
	}
	var m map[string]any
	_ = json.NewDecoder(io.LimitReader(resp.Body, 128*1024)).Decode(&m)
	return m
}

// StartOAuth 发起 xAI OIDC Device Authorization Grant（RFC 8628）。
func (p *Plugin) StartOAuth(ctx context.Context, req spi.StartOAuthReq) (spi.OAuthSessionView, error) {
	disc, err := p.discoverOIDC(ctx)
	if err != nil {
		return spi.OAuthSessionView{}, err
	}
	form := url.Values{}
	form.Set("client_id", defaultOIDCClientID)
	form.Set("scope", defaultOIDCScope)

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, disc.DeviceAuthEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return spi.OAuthSessionView{}, err
	}
	httpReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	httpReq.Header.Set("Accept", "application/json")

	resp, err := p.httpClient(ctx).Do(httpReq)
	if err != nil {
		return spi.OAuthSessionView{}, fmt.Errorf("%s: %w", i18n.T("grok.deviceAuthReqFailed"), err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return spi.OAuthSessionView{}, fmt.Errorf("%s", i18n.T("grok.deviceAuthHTTP", resp.StatusCode))
	}
	var dc oidcDeviceResp
	if err = json.Unmarshal(body, &dc); err != nil {
		return spi.OAuthSessionView{}, fmt.Errorf("%s: %w", i18n.T("grok.deviceAuthParseFailed"), err)
	}
	if strings.TrimSpace(dc.DeviceCode) == "" || strings.TrimSpace(dc.UserCode) == "" {
		return spi.OAuthSessionView{}, errors.New(i18n.T("grok.deviceAuthMissingCodes"))
	}

	expiresIn := dc.ExpiresIn
	if expiresIn <= 0 || expiresIn > 1800 {
		expiresIn = 900
	}
	interval := dc.Interval
	if interval < 5 {
		interval = 5
	}
	authURL := strings.TrimSpace(dc.VerificationURIComplete)
	if authURL == "" {
		authURL = strings.TrimSpace(dc.VerificationURI)
		if u, uErr := url.Parse(authURL); uErr == nil {
			q := u.Query()
			q.Set("user_code", strings.TrimSpace(dc.UserCode))
			u.RawQuery = q.Encode()
			authURL = u.String()
		}
	}

	loginID := "grok_oauth_" + spi.RandomHex(6)
	expiresAt := time.Now().Add(time.Duration(expiresIn) * time.Second).UnixMilli()
	view := spi.OAuthSessionView{
		Platform:        PlatformID,
		Mode:            "device",
		LoginID:         loginID,
		AuthURL:         authURL,
		UserCode:        strings.TrimSpace(dc.UserCode),
		CallbackHint:    i18n.T("grok.browserPrompt"),
		ReauthAccountID: strings.TrimSpace(req.ReauthAccountID),
		Status:          "pending",
		ExpiresAt:       expiresAt,
	}
	sessCtx := p.svc.OAuth.Begin(p.svc.Events.BackgroundContext(), view)
	pend := &pendingOAuth{
		LoginID:          loginID,
		DeviceCode:       strings.TrimSpace(dc.DeviceCode),
		TokenEndpoint:    strings.TrimSpace(disc.TokenEndpoint),
		UserinfoEndpoint: strings.TrimSpace(disc.UserinfoEndpoint),
		IntervalSec:      interval,
		ReauthAccountID:  strings.TrimSpace(req.ReauthAccountID),
		ExpiresAt:        expiresAt,
	}
	p.oauthMu.Lock()
	p.pending = pend
	p.oauthMu.Unlock()

	p.svc.Events.BackgroundWG().Add(1)
	go func() {
		defer p.svc.Events.BackgroundWG().Done()
		p.pollDeviceToken(sessCtx, pend)
	}()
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
		return errors.New(i18n.T("grok.pasteAuthPrompt"))
	}
	added, updated, err := p.ImportTokens(ctx, raw)
	if err != nil {
		return err
	}
	if added+updated == 0 {
		return errors.New(i18n.T("grok.parseAccountFailed"))
	}
	p.ClearPendingOAuth()
	if loginID != "" {
		p.svc.OAuth.Finish(loginID, "completed", "")
	}
	p.svc.Events.NotifyPlatformChanged(PlatformID)
	return nil
}

func (p *Plugin) pollDeviceToken(ctx context.Context, pend *pendingOAuth) {
	interval := time.Duration(pend.IntervalSec) * time.Second
	if interval < time.Second {
		interval = 5 * time.Second
	}
	transportErrs := 0
	for {
		if time.Now().UnixMilli() >= pend.ExpiresAt {
			p.svc.OAuth.Finish(pend.LoginID, "expired", i18n.T("grok.deviceAuthTimeout"))
			p.ClearPendingOAuth()
			return
		}
		select {
		case <-ctx.Done():
			p.ClearPendingOAuth()
			return
		case <-time.After(interval):
		}

		form := url.Values{}
		form.Set("grant_type", deviceGrantType)
		form.Set("device_code", pend.DeviceCode)
		form.Set("client_id", defaultOIDCClientID)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, pend.TokenEndpoint, strings.NewReader(form.Encode()))
		if err != nil {
			p.svc.OAuth.Finish(pend.LoginID, "failed", err.Error())
			p.ClearPendingOAuth()
			return
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Accept", "application/json")
		resp, err := p.httpClient(ctx).Do(req)
		if err != nil {
			transportErrs++
			if transportErrs >= 3 {
				p.svc.OAuth.Finish(pend.LoginID, "failed", i18n.T("grok.pollTokenFailedPrefix")+err.Error())
				p.ClearPendingOAuth()
				return
			}
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
		_ = resp.Body.Close()

		var tr oidcTokenResp
		_ = json.Unmarshal(body, &tr)
		if resp.StatusCode >= 200 && resp.StatusCode < 300 && strings.TrimSpace(tr.AccessToken) != "" {
			if err := p.completeDeviceToken(ctx, pend, tr); err != nil {
				p.svc.OAuth.Finish(pend.LoginID, "failed", err.Error())
			} else {
				p.svc.OAuth.Finish(pend.LoginID, "completed", "")
				p.svc.Events.NotifyPlatformChanged(PlatformID)
			}
			p.ClearPendingOAuth()
			return
		}

		switch tr.Error {
		case "authorization_pending":
			transportErrs = 0
		case "slow_down":
			transportErrs = 0
			interval += 5 * time.Second
		case "access_denied":
			p.svc.OAuth.Finish(pend.LoginID, "failed", i18n.T("grok.authDenied"))
			p.ClearPendingOAuth()
			return
		case "expired_token":
			p.svc.OAuth.Finish(pend.LoginID, "expired", i18n.T("grok.deviceCodeExpired"))
			p.ClearPendingOAuth()
			return
		default:
			msg := spi.NonEmptyOr(tr.ErrorDescription, tr.Error)
			if msg == "" {
				msg = i18n.T("grok.oauthHTTP", resp.StatusCode)
			}
			p.svc.OAuth.Finish(pend.LoginID, "failed", msg)
			p.ClearPendingOAuth()
			return
		}
	}
}

func (p *Plugin) completeDeviceToken(ctx context.Context, pend *pendingOAuth, tr oidcTokenResp) error {
	idClaims := decodeJWTClaims(tr.IDToken)
	accessClaims := decodeJWTClaims(tr.AccessToken)
	userinfo := p.fetchUserinfo(ctx, pend.UserinfoEndpoint, tr.AccessToken)
	claims := mergeClaims(userinfo, mergeClaims(idClaims, accessClaims))

	email := spi.NonEmptyOr(hostenv.FirstString(claims, "email", "preferred_username"), "unknown@grok.local")
	principalID := hostenv.FirstString(claims, "principal_id", "sub")
	userID := spi.NonEmptyOr(hostenv.FirstString(claims, "user_id", "uid"), principalID)
	optOut := true
	if v, ok := claims["coding_data_retention_opt_out"].(bool); ok {
		optOut = v
	}
	var expiresAt int64
	if tr.ExpiresIn > 0 {
		expiresAt = time.Now().Unix() + tr.ExpiresIn
	}
	pl := Payload{
		Email:                     email,
		AuthMode:                  AuthModeOAuth,
		FirstName:                 hostenv.FirstString(claims, "first_name", "given_name"),
		LastName:                  hostenv.FirstString(claims, "last_name", "family_name"),
		UserID:                    userID,
		PrincipalID:               principalID,
		PrincipalType:             spi.NonEmptyOr(hostenv.FirstString(claims, "principal_type"), "User"),
		TeamID:                    hostenv.FirstString(claims, "team_id"),
		OIDCIssuer:                p.oidcIssuer(),
		OIDCClientID:              defaultOIDCClientID,
		TokenEndpoint:             pend.TokenEndpoint,
		ExpiresAt:                 expiresAt,
		CodingDataRetentionOptOut: &optOut,
	}
	creds := Credentials{
		AccessToken:  strings.TrimSpace(tr.AccessToken),
		RefreshToken: strings.TrimSpace(tr.RefreshToken),
		IDToken:      strings.TrimSpace(tr.IDToken),
		TokenType:    spi.NonEmptyOr(strings.TrimSpace(tr.TokenType), "Bearer"),
	}

	var quotaRaw json.RawMessage
	if q, qErr := p.fetchQuotaBundle(ctx, pl, creds.AccessToken); qErr == nil {
		pl.PlanType = spi.NonEmptyOr(q.Plan, pl.PlanType)
		quotaRaw = hostenv.MustMarshalJSON(q)
	}
	_, _, err := p.svc.Store.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID:                pend.ReauthAccountID,
		Platform:          PlatformID,
		Identity:          email,
		DisplayName:       email,
		CredentialsSealed: p.sealCredentials(creds),
		Payload:           hostenv.MustMarshalJSON(pl),
		Quota:             quotaRaw,
		LastRefreshedAt:   time.Now().UnixMilli(),
	})
	return err
}

func (p *Plugin) refreshOIDCToken(ctx context.Context, refreshToken, tokenEndpoint, clientID string) (oidcTokenResp, error) {
	if strings.TrimSpace(refreshToken) == "" {
		return oidcTokenResp{}, errors.New(i18n.T("grok.missingRefreshToken"))
	}
	ep := spi.NonEmptyOr(strings.TrimSpace(tokenEndpoint), p.oidcIssuer()+"/oauth2/token")
	cid := spi.NonEmptyOr(strings.TrimSpace(clientID), defaultOIDCClientID)
	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("client_id", cid)
	form.Set("refresh_token", strings.TrimSpace(refreshToken))

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ep, strings.NewReader(form.Encode()))
	if err != nil {
		return oidcTokenResp{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	resp, err := p.httpClient(ctx).Do(req)
	if err != nil {
		return oidcTokenResp{}, fmt.Errorf("%s: %w", i18n.T("grok.refreshOIDCFailed"), err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	var tr oidcTokenResp
	_ = json.Unmarshal(body, &tr)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || strings.TrimSpace(tr.AccessToken) == "" {
		msg := spi.NonEmptyOr(tr.ErrorDescription, tr.Error)
		if msg == "" {
			msg = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return oidcTokenResp{}, fmt.Errorf("%s", i18n.T("grok.refreshTokenFailed", msg))
	}
	return tr, nil
}
