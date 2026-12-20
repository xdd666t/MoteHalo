package kiro

import (
	"bytes"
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
)

const (
	kiroPortalSignInURL     = "https://app.kiro.dev/signin"
	kiroDefaultAuthBase     = "https://prod.us-east-1.auth.desktop.kiro.dev"
	kiroDefaultBuilderStart = "https://view.awsapps.com/start"
	kiroOAuthTimeout        = 10 * time.Minute
)

var kiroCallbackPortCandidates = []int{3128, 4649, 6588, 8008, 9091, 49153, 50153, 51153, 52153, 53153}

type pendingOAuth struct {
	LoginID         string
	Flow            string // "social" | "idc"
	StateToken      string
	CodeVerifier    string
	CallbackURL     string
	Provider        string
	Region          string
	StartURL        string
	ClientID        string
	ClientSecret    string
	ClientIDHash    string
	DeviceCode      string
	IntervalSeconds int
	ReauthAccountID string
	ExpiresAt       int64
}

func (p *Plugin) authBase() string {
	if p.AuthBaseURL != "" {
		return strings.TrimRight(p.AuthBaseURL, "/")
	}
	return kiroDefaultAuthBase
}

func (p *Plugin) oidcBase(region string) string {
	if p.OIDCBaseURL != "" {
		return strings.TrimRight(p.OIDCBaseURL, "/")
	}
	return fmt.Sprintf("https://oidc.%s.amazonaws.com", normalizeRegion(region))
}

func normalizeRegion(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" || len(s) > 32 || !strings.Contains(s, "-") {
		return "us-east-1"
	}
	return s
}

func (p *Plugin) StartOAuth(ctx context.Context, req spi.StartOAuthReq) (spi.OAuthSessionView, error) {
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" || mode == "social" || mode == "browser" {
		return p.startSocialOAuth(req.ReauthAccountID)
	}
	var ex struct {
		StartURL string `json:"startUrl"`
		Region   string `json:"region"`
	}
	if len(req.Extra) > 0 {
		_ = json.Unmarshal(req.Extra, &ex)
	}
	return p.startIDCOAuth(ctx, mode, ex.StartURL, ex.Region, req.ReauthAccountID)
}

func (p *Plugin) ClearPendingOAuth() {
	p.oauthMu.Lock()
	p.pending = nil
	p.oauthMu.Unlock()
}

func (p *Plugin) startSocialOAuth(reauthAccountID string) (spi.OAuthSessionView, error) {
	var ln net.Listener
	var err error
	for _, port := range kiroCallbackPortCandidates {
		ln, err = net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
		if err == nil {
			break
		}
	}
	if ln == nil {
		ln, err = net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return spi.OAuthSessionView{}, fmt.Errorf("%s: %w", i18n.T("kiro.listenCallbackFailed"), err)
		}
	}
	port := ln.Addr().(*net.TCPAddr).Port
	callbackURL := fmt.Sprintf("http://localhost:%d", port)
	loginID := "kr_oauth_" + spi.RandomHex(6)
	stateTok := oauth.RandomBase64URL(24)
	verifier := oauth.RandomBase64URL(32)
	challenge := oauth.PKCEChallenge(verifier)

	authURL := fmt.Sprintf("%s?state=%s&code_challenge=%s&code_challenge_method=S256&redirect_uri=%s&redirect_from=KiroIDE",
		kiroPortalSignInURL, url.QueryEscape(stateTok), url.QueryEscape(challenge), url.QueryEscape(callbackURL),
	)
	expiresAt := time.Now().Add(kiroOAuthTimeout).UnixMilli()
	pending := &pendingOAuth{
		LoginID: loginID, Flow: "social", StateToken: stateTok, CodeVerifier: verifier,
		CallbackURL: callbackURL, ReauthAccountID: strings.TrimSpace(reauthAccountID), ExpiresAt: expiresAt,
	}
	view := spi.OAuthSessionView{
		LoginID: loginID, Platform: PlatformID, Mode: "social", Status: "pending",
		AuthURL: authURL, CallbackHint: callbackURL, ExpiresAt: expiresAt,
	}
	oauthCtx := p.svc.OAuth.Begin(p.svc.Events.BackgroundContext(), view)
	p.oauthMu.Lock()
	p.pending = pending
	p.oauthMu.Unlock()

	oauth.SpawnLoopbackListener(p.svc.Events.BackgroundWG(), oauthCtx, ln, "/", func(reqURL *url.URL) (string, error) {
		return p.completeSocialCallback(oauthCtx, pending, reqURL)
	})
	return view, nil
}

func (p *Plugin) SubmitOAuthCallback(ctx context.Context, loginID, rawCallback string) error {
	p.oauthMu.Lock()
	pending := p.pending
	p.oauthMu.Unlock()
	if pending == nil || pending.Flow != "social" || (loginID != "" && pending.LoginID != loginID) {
		return errors.New(i18n.T("kiro.noActiveSocialSession"))
	}
	u, err := url.Parse(strings.TrimSpace(rawCallback))
	if err != nil {
		return fmt.Errorf("%s: %w", i18n.T("kiro.invalidCallbackURL"), err)
	}
	_, err = p.completeSocialCallback(ctx, pending, u)
	return err
}

func (p *Plugin) completeSocialCallback(ctx context.Context, pending *pendingOAuth, reqURL *url.URL) (string, error) {
	q := reqURL.Query()
	if errMsg := strings.TrimSpace(q.Get("error_description")); errMsg != "" {
		p.svc.OAuth.Finish(pending.LoginID, "failed", errMsg)
		return "", errors.New(errMsg)
	}
	code := strings.TrimSpace(q.Get("code"))
	if code == "" {
		err := errors.New(i18n.T("kiro.callbackMissingCode"))
		p.svc.OAuth.Finish(pending.LoginID, "failed", err.Error())
		return "", err
	}
	if st := strings.TrimSpace(q.Get("state")); st != "" && st != pending.StateToken {
		err := errors.New(i18n.T("kiro.callbackStateMismatch"))
		p.svc.OAuth.Finish(pending.LoginID, "failed", err.Error())
		return "", err
	}
	provider := "Social"
	switch strings.ToLower(strings.TrimSpace(q.Get("login_option"))) {
	case "google":
		provider = "Google"
	case "github":
		provider = "Github"
	}

	body, _ := json.Marshal(map[string]any{
		"code": code, "code_verifier": pending.CodeVerifier, "redirect_uri": pending.CallbackURL,
	})
	tokObj, _, err := hostenv.PostJSONSimple(ctx, p.svc.Host.HTTPClient(), p.authBase()+"/oauth/token", body, nil)
	if err != nil {
		p.svc.OAuth.Finish(pending.LoginID, "failed", err.Error())
		return "", err
	}
	accessTok := hostenv.FirstString(tokObj, "accessToken", "access_token")
	refreshTok := hostenv.FirstString(tokObj, "refreshToken", "refresh_token")
	if accessTok == "" {
		err := errors.New(i18n.T("kiro.tokenMissingAccessToken"))
		p.svc.OAuth.Finish(pending.LoginID, "failed", err.Error())
		return "", err
	}
	expiresAt := hostenv.ParseTimestampMs(tokObj["expiresAt"])
	if expiresAt == 0 {
		if sec, ok := hostenv.AnyFloat(tokObj["expiresIn"]); ok && sec > 0 {
			expiresAt = time.Now().Add(time.Duration(sec) * time.Second).UnixMilli()
		}
	}
	tokObj["authMethod"] = "social"
	tokObj["provider"] = provider

	cmd := p.buildUpsertCmd(upsertInput{
		Email: "unknown@kiro.local", LoginProvider: provider, AuthMethod: "social",
		IDCRegion: "us-east-1", TokenType: "Bearer", ExpiresAt: expiresAt,
		AccessToken: accessTok, RefreshToken: refreshTok, AuthRaw: tokObj,
	}, pending.ReauthAccountID)
	cmd.SetActive = true
	acc, _, err := p.svc.Store.UpsertAccount(ctx, cmd)
	if err != nil {
		p.svc.OAuth.Finish(pending.LoginID, "failed", err.Error())
		return "", err
	}
	_ = p.svc.Events.TriggerRefreshAccount(ctx, PlatformID, acc.ID, true)
	updated, _, _ := p.svc.Store.GetAccount(ctx, acc.ID)
	label := spi.NonEmptyOr(updated.Identity, acc.ID)
	p.svc.OAuth.Finish(pending.LoginID, "completed", "")
	p.svc.Events.NotifyPlatformChanged(PlatformID)
	return label, nil
}

func (p *Plugin) startIDCOAuth(ctx context.Context, mode, rawStartURL, rawRegion, reauthAccountID string) (spi.OAuthSessionView, error) {
	provider := "BuilderId"
	startURL := kiroDefaultBuilderStart
	if mode == "enterprise" || mode == "internal" {
		provider = "Enterprise"
		u := strings.TrimSpace(rawStartURL)
		parsed, err := url.Parse(u)
		host := strings.ToLower(strings.TrimSpace(parsed.Hostname()))
		validHost := host != "" && (p.OIDCBaseURL != "" || host == "awsapps.com" || strings.HasSuffix(host, ".awsapps.com"))
		if err != nil || !strings.EqualFold(parsed.Scheme, "https") || !validHost {
			return spi.OAuthSessionView{}, errors.New(i18n.T("kiro.invalidIdCStartURL"))
		}
		startURL = u
	}
	region := normalizeRegion(rawRegion)
	oidcBase := p.oidcBase(region)
	clientIDHash := computeClientIDHash(startURL)

	regBody, _ := json.Marshal(map[string]any{
		"clientName": "MoteHalo Kiro Client",
		"clientType": "public",
		"scopes": []string{
			"codewhisperer:completions", "codewhisperer:analysis", "codewhisperer:conversations",
			"codewhisperer:transformations", "codewhisperer:taskassist",
		},
		"grantTypes": []string{"urn:ietf:params:oauth:grant-type:device_code", "refresh_token"},
		"issuerUrl":  startURL,
	})
	regResp, _, err := hostenv.PostJSONSimple(ctx, p.svc.Host.HTTPClient(), oidcBase+"/client/register", regBody, nil)
	if err != nil {
		return spi.OAuthSessionView{}, fmt.Errorf("%s: %w", i18n.T("kiro.registerOIDCFailed"), err)
	}
	clientID := hostenv.FirstString(regResp, "clientId")
	clientSecret := hostenv.FirstString(regResp, "clientSecret")
	if clientID == "" || clientSecret == "" {
		return spi.OAuthSessionView{}, errors.New(i18n.T("kiro.registerOIDCMissingCred"))
	}

	devBody, _ := json.Marshal(map[string]any{"clientId": clientID, "clientSecret": clientSecret, "startUrl": startURL})
	devResp, _, err := hostenv.PostJSONSimple(ctx, p.svc.Host.HTTPClient(), oidcBase+"/device_authorization", devBody, nil)
	if err != nil {
		return spi.OAuthSessionView{}, fmt.Errorf("%s: %w", i18n.T("kiro.startDeviceAuthFailed"), err)
	}
	deviceCode := hostenv.FirstString(devResp, "deviceCode")
	userCode := hostenv.FirstString(devResp, "userCode")
	verifyComplete := spi.NonEmptyOr(hostenv.FirstString(devResp, "verificationUriComplete"), hostenv.FirstString(devResp, "verificationUri"))
	if deviceCode == "" || userCode == "" {
		return spi.OAuthSessionView{}, errors.New(i18n.T("kiro.deviceAuthMissingCode"))
	}
	expiresIn := oauth.ParseIntervalSeconds(devResp["expiresIn"], 600)
	interval := oauth.ParseIntervalSeconds(devResp["interval"], 5)
	loginID := "kr_idc_" + spi.RandomHex(6)
	expiresAt := time.Now().Add(time.Duration(expiresIn) * time.Second).UnixMilli()

	pending := &pendingOAuth{
		LoginID: loginID, Flow: "idc", Provider: provider, Region: region, StartURL: startURL,
		ClientID: clientID, ClientSecret: clientSecret, ClientIDHash: clientIDHash,
		DeviceCode: deviceCode, IntervalSeconds: interval, ReauthAccountID: strings.TrimSpace(reauthAccountID),
		ExpiresAt: expiresAt,
	}
	view := spi.OAuthSessionView{
		LoginID: loginID, Platform: PlatformID, Mode: strings.ToLower(provider), Status: "pending",
		AuthURL: verifyComplete, UserCode: userCode, ExpiresAt: expiresAt,
	}
	oauthCtx := p.svc.OAuth.Begin(p.svc.Events.BackgroundContext(), view)
	p.oauthMu.Lock()
	p.pending = pending
	p.oauthMu.Unlock()

	p.svc.Events.BackgroundWG().Add(1)
	go func() {
		defer p.svc.Events.BackgroundWG().Done()
		p.pollIDCLoop(oauthCtx, pending)
	}()
	return view, nil
}

func (p *Plugin) pollIDCLoop(ctx context.Context, pending *pendingOAuth) {
	delay := time.Duration(pending.IntervalSeconds) * time.Second
	if delay < time.Second {
		delay = 2 * time.Second
	}
	oidcBase := p.oidcBase(pending.Region)
	ticker := time.NewTicker(delay)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if time.Now().UnixMilli() > pending.ExpiresAt {
				p.svc.OAuth.Finish(pending.LoginID, "failed", i18n.T("kiro.deviceAuthTimeout"))
				return
			}
			body, _ := json.Marshal(map[string]any{
				"clientId": pending.ClientID, "clientSecret": pending.ClientSecret,
				"deviceCode": pending.DeviceCode, "grantType": "urn:ietf:params:oauth:grant-type:device_code",
			})
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, oidcBase+"/token", bytes.NewReader(body))
			if err != nil {
				continue
			}
			req.Header.Set("Content-Type", "application/json")
			resp, err := p.svc.Host.HTTPClient().Do(req)
			if err != nil {
				continue
			}
			raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusBadRequest {
				errCode := oauth.ExtractJSONErrorCode(raw)
				if errCode == "authorization_pending" || errCode == "slow_down" {
					continue
				}
				p.svc.OAuth.Finish(pending.LoginID, "failed", i18n.T("kiro.deviceAuthFailedPrefix")+spi.NonEmptyOr(errCode, string(raw)))
				return
			}
			if resp.StatusCode < 200 || resp.StatusCode >= 300 {
				continue
			}
			var tokObj map[string]any
			if json.Unmarshal(raw, &tokObj) != nil {
				continue
			}
			accessTok := hostenv.FirstString(tokObj, "accessToken", "access_token")
			refreshTok := hostenv.FirstString(tokObj, "refreshToken", "refresh_token")
			if accessTok == "" {
				continue
			}
			var expiresAt int64
			if sec, ok := hostenv.AnyFloat(tokObj["expiresIn"]); ok && sec > 0 {
				expiresAt = time.Now().Add(time.Duration(sec) * time.Second).UnixMilli()
			}
			tokObj["authMethod"], tokObj["provider"] = "IdC", pending.Provider
			tokObj["region"], tokObj["startUrl"], tokObj["clientIdHash"] = pending.Region, pending.StartURL, pending.ClientIDHash

			cmd := p.buildUpsertCmd(upsertInput{
				Email: "unknown@kiro.local", LoginProvider: pending.Provider, AuthMethod: "IdC",
				IDCRegion: pending.Region, IssuerURL: pending.StartURL, ClientID: pending.ClientID,
				ClientIDHash: pending.ClientIDHash, TokenType: "Bearer", ExpiresAt: expiresAt,
				AccessToken: accessTok, RefreshToken: refreshTok, ClientSecret: pending.ClientSecret, AuthRaw: tokObj,
			}, pending.ReauthAccountID)
			cmd.SetActive = true
			acc, _, err := p.svc.Store.UpsertAccount(ctx, cmd)
			if err != nil {
				p.svc.OAuth.Finish(pending.LoginID, "failed", err.Error())
				return
			}
			_ = p.svc.Events.TriggerRefreshAccount(ctx, PlatformID, acc.ID, true)
			p.svc.OAuth.Finish(pending.LoginID, "completed", "")
			p.svc.Events.NotifyPlatformChanged(PlatformID)
			return
		}
	}
}
