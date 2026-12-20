package antigravity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/oauth"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/logging"
)

const (
	envOAuthClientID     = "MOTEHALO_ANTIGRAVITY_OAUTH_CLIENT_ID"
	envOAuthClientSecret = "MOTEHALO_ANTIGRAVITY_OAUTH_CLIENT_SECRET"
	googleAuthURL        = "https://accounts.google.com/o/oauth2/v2/auth"
	tokenSkewSeconds     = 120
	discoveryCacheDocKey = "oauth_discovery_v1"
)

type pendingOAuth struct {
	LoginID, State, RedirectURI, ReauthAccountID string
	ExpiresAt                                    int64
}

type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	ExpiresIn    int64  `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
	IDToken      string `json:"id_token"`
	Scope        string `json:"scope"`
}

type userInfo struct {
	Email      string `json:"email"`
	Name       string `json:"name"`
	GivenName  string `json:"given_name"`
	FamilyName string `json:"family_name"`
}

func (u userInfo) displayName() string {
	return spi.NonEmptyOr(strings.TrimSpace(u.Name), strings.TrimSpace(u.GivenName+" "+u.FamilyName))
}

type oauthCandidates struct {
	ClientID   string
	ClientIDs  []string
	Secrets    []string
	Verified   bool
	SourcePath string
	SourceSize int64
	SourceMod  int64
}

func (c oauthCandidates) candidateClientIDs() []string {
	if len(c.ClientIDs) > 0 {
		return c.ClientIDs
	}
	if strings.TrimSpace(c.ClientID) != "" {
		return []string{c.ClientID}
	}
	return nil
}

func (p *Plugin) StartOAuth(ctx context.Context, req spi.StartOAuthReq) (spi.OAuthSessionView, error) {
	cand, err := p.resolveOAuthCandidates(ctx)
	if err != nil {
		return spi.OAuthSessionView{}, err
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return spi.OAuthSessionView{}, fmt.Errorf("%s: %w", i18n.T("antigravity.listenOAuthPortFailed"), err)
	}
	addr := listener.Addr().(*net.TCPAddr)
	redirectURI := fmt.Sprintf("http://127.0.0.1:%d/oauth/callback", addr.Port)
	loginID := "ag_oauth_" + spi.RandomHex(6)
	state := oauth.RandomBase64URL(24)

	scopes := strings.Join([]string{
		"openid",
		"https://www.googleapis.com/auth/cloud-platform",
		"https://www.googleapis.com/auth/userinfo.email",
		"https://www.googleapis.com/auth/userinfo.profile",
		"https://www.googleapis.com/auth/cclog",
		"https://www.googleapis.com/auth/experimentsandconfigs",
		agRequiredScope,
	}, " ")
	q := url.Values{}
	q.Set("client_id", cand.ClientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("response_type", "code")
	q.Set("scope", scopes)
	q.Set("access_type", "offline")
	q.Set("prompt", "consent")
	q.Set("include_granted_scopes", "true")
	q.Set("state", state)

	expiresAt := time.Now().Add(5 * time.Minute).UnixMilli()
	view := spi.OAuthSessionView{
		Platform: PlatformID, Mode: "browser", LoginID: loginID, AuthURL: googleAuthURL + "?" + q.Encode(),
		CallbackHint:    i18n.T("antigravity.oauthBrowserHint"),
		ReauthAccountID: strings.TrimSpace(req.ReauthAccountID), Status: "pending", ExpiresAt: expiresAt,
	}
	sessCtx := p.svc.OAuth.Begin(p.svc.Events.BackgroundContext(), view)
	p.oauthMu.Lock()
	p.pending = &pendingOAuth{LoginID: loginID, State: state, RedirectURI: redirectURI, ReauthAccountID: strings.TrimSpace(req.ReauthAccountID), ExpiresAt: expiresAt}
	p.oauthMu.Unlock()
	oauth.SpawnLoopbackListener(p.svc.Events.BackgroundWG(), sessCtx, listener, "/oauth/callback", func(reqURL *url.URL) (string, error) {
		return p.handleCallbackQuery(sessCtx, loginID, reqURL.Query())
	})
	return view, nil
}

func (p *Plugin) SubmitOAuthCallback(ctx context.Context, loginID, callbackURL string) error {
	parsed, err := url.Parse(strings.TrimSpace(callbackURL))
	if err != nil {
		return fmt.Errorf("%s: %w", i18n.T("antigravity.invalidCallbackURL"), err)
	}
	_, err = p.handleCallbackQuery(ctx, loginID, parsed.Query())
	return err
}

func (p *Plugin) ClearPendingOAuth() {
	p.oauthMu.Lock()
	p.pending = nil
	p.oauthMu.Unlock()
}

func (p *Plugin) handleCallbackQuery(ctx context.Context, loginID string, q url.Values) (string, error) {
	if errParam := strings.TrimSpace(q.Get("error")); errParam != "" {
		msg := i18n.T("antigravity.oauthCancelledOrDeniedPrefix") + errParam
		p.svc.OAuth.Finish(loginID, "failed", msg)
		return "", errors.New(msg)
	}
	code, gotState := strings.TrimSpace(q.Get("code")), strings.TrimSpace(q.Get("state"))
	if code == "" || gotState == "" {
		return "", errors.New(i18n.T("antigravity.callbackMissingCodeState"))
	}
	p.oauthMu.Lock()
	pending := p.pending
	p.oauthMu.Unlock()
	if pending == nil || pending.LoginID != loginID || gotState != pending.State {
		return "", errors.New(i18n.T("antigravity.invalidOAuthState"))
	}
	tok, err := p.exchangeCode(ctx, code, pending.RedirectURI)
	if err != nil {
		p.svc.OAuth.Finish(loginID, "failed", logging.RedactSecrets(err.Error()))
		return "", err
	}
	ui, err := p.fetchUserInfo(ctx, tok.AccessToken)
	if err != nil {
		p.svc.OAuth.Finish(loginID, "failed", logging.RedactSecrets(err.Error()))
		return "", err
	}
	acc, _, err := p.svc.Store.UpsertAccount(ctx, p.buildOAuthUpsertCmd(ui.Email, ui.displayName(), tok, pending.ReauthAccountID))
	if err != nil {
		p.svc.OAuth.Finish(loginID, "failed", logging.RedactSecrets(err.Error()))
		return "", err
	}
	refErr := p.svc.Events.TriggerRefreshAccount(ctx, PlatformID, acc.ID, true)
	after, _, _ := p.svc.Store.GetAccount(ctx, acc.ID)
	afterPl := decodePayload(after)
	warn := ""
	if afterPl.ErrorReason == "VALIDATION_REQUIRED" {
		warn = i18n.T("antigravity.oauthValidationRequired")
	} else if refErr != nil {
		warn = i18n.T("antigravity.oauthRefreshWarnPrefix") + logging.RedactSecrets(refErr.Error())
	}
	p.svc.OAuth.FinishWithNotice(loginID, "completed", "", warn, afterPl.ValidationURL, i18n.T("antigravity.oauthCompletedNotice", acc.Identity))
	return acc.Identity, nil
}

func (p *Plugin) exchangeCode(ctx context.Context, code, redirectURI string) (tokenResponse, error) {
	cand, err := p.resolveOAuthCandidates(ctx)
	if err != nil {
		return tokenResponse{}, err
	}
	var lastErr error
	for _, cid := range cand.candidateClientIDs() {
		for _, sec := range cand.Secrets {
			out, retryable, reqErr := p.exchangeCodeOnce(ctx, cid, sec, code, redirectURI)
			if reqErr == nil {
				p.lockVerifiedSecret(ctx, cid, sec, cand.SourcePath, cand.SourceSize, cand.SourceMod)
				return out, nil
			}
			lastErr = reqErr
			if !retryable {
				return tokenResponse{}, reqErr
			}
		}
	}
	return tokenResponse{}, lastErr
}

func (p *Plugin) exchangeCodeOnce(ctx context.Context, cid, sec, code, redirectURI string) (tokenResponse, bool, error) {
	form := url.Values{}
	form.Set("client_id", cid)
	form.Set("client_secret", sec)
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)
	form.Set("grant_type", "authorization_code")
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, p.TokenURL, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, doErr := p.svc.Host.HTTPClient().Do(req)
	if doErr != nil {
		return tokenResponse{}, false, doErr
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 128*1024))
	resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		var out tokenResponse
		if json.Unmarshal(body, &out) == nil && out.AccessToken != "" {
			return out, false, nil
		}
	}
	errCode := strings.ToLower(oauth.ExtractJSONErrorCode(body))
	retryable := errCode == "" || errCode == "invalid_client" || errCode == "unauthorized_client"
	return tokenResponse{}, retryable, errors.New(i18n.T("antigravity.googleTokenExchangeHTTP", resp.StatusCode))
}

func (p *Plugin) refreshToken(ctx context.Context, refreshTok string) (tokenResponse, string, error) {
	cand, err := p.resolveOAuthCandidates(ctx)
	if err != nil {
		return tokenResponse{}, "missing_oauth_config", err
	}
	var lastCode string
	var lastErr error
	for _, cid := range cand.candidateClientIDs() {
		for _, sec := range cand.Secrets {
			out, code, retryable, reqErr := p.refreshTokenOnce(ctx, cid, sec, refreshTok)
			if reqErr == nil {
				if !cand.Verified {
					p.lockVerifiedSecret(ctx, cid, sec, cand.SourcePath, cand.SourceSize, cand.SourceMod)
				}
				return out, "", nil
			}
			lastCode, lastErr = code, reqErr
			if !retryable {
				return tokenResponse{}, code, reqErr
			}
		}
	}
	return tokenResponse{}, lastCode, lastErr
}

func (p *Plugin) refreshTokenOnce(ctx context.Context, cid, sec, refreshTok string) (tokenResponse, string, bool, error) {
	form := url.Values{}
	form.Set("client_id", cid)
	form.Set("client_secret", sec)
	form.Set("refresh_token", refreshTok)
	form.Set("grant_type", "refresh_token")
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, p.TokenURL, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, doErr := p.svc.Host.HTTPClient().Do(req)
	if doErr != nil {
		return tokenResponse{}, "transport", false, doErr
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 128*1024))
	resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		var out tokenResponse
		if json.Unmarshal(body, &out) == nil && out.AccessToken != "" {
			out.RefreshToken = spi.NonEmptyOr(strings.TrimSpace(out.RefreshToken), refreshTok)
			return out, "", false, nil
		}
	}
	code := strings.ToLower(oauth.ExtractJSONErrorCode(body))
	retryable := code == "invalid_client" || code == "unauthorized_client"
	return tokenResponse{}, code, retryable, errors.New(i18n.T("antigravity.googleTokenRefreshHTTP", resp.StatusCode, code))
}

func (p *Plugin) ensureFreshToken(ctx context.Context, acc spi.StoredAccount, pl Payload, creds Credentials) (string, string, string, int64, error) {
	if creds.AccessToken != "" && pl.TokenExpirySec > time.Now().Unix()+tokenSkewSeconds {
		return creds.AccessToken, creds.RefreshToken, creds.IDToken, pl.TokenExpirySec, nil
	}
	if creds.RefreshToken == "" {
		return "", "", "", 0, errors.New(i18n.T("antigravity.missingValidRefreshToken"))
	}
	tok, _, err := p.refreshToken(ctx, creds.RefreshToken)
	if err != nil {
		return "", "", "", 0, err
	}
	expSec := time.Now().Unix() + tok.ExpiresIn
	if tok.ExpiresIn <= 0 {
		expSec = time.Now().Unix() + 3600
	}
	creds.AccessToken = tok.AccessToken
	creds.RefreshToken = spi.NonEmptyOr(tok.RefreshToken, creds.RefreshToken)
	creds.IDToken = spi.NonEmptyOr(tok.IDToken, creds.IDToken)
	pl.TokenExpirySec = expSec
	sealed := p.sealCredentials(creds)
	_, _ = p.svc.Store.ApplyAccountMutation(ctx, acc.ID, spi.AccountMutation{
		CredentialsSealed: &sealed, Payload: hostenv.MustMarshalJSON(pl),
	})
	return creds.AccessToken, creds.RefreshToken, creds.IDToken, expSec, nil
}

func (p *Plugin) fetchUserInfo(ctx context.Context, accessToken string) (userInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.UserURL, nil)
	if err != nil {
		return userInfo{}, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	resp, err := p.svc.Host.HTTPClient().Do(req)
	if err != nil {
		return userInfo{}, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return userInfo{}, errors.New(i18n.T("antigravity.fetchUserInfoHTTP", resp.StatusCode))
	}
	var ui userInfo
	if err = json.Unmarshal(body, &ui); err != nil || strings.TrimSpace(ui.Email) == "" {
		return userInfo{}, errors.New(i18n.T("antigravity.userInfoMissingEmail"))
	}
	return ui, nil
}
