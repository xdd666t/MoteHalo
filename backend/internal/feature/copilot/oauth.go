package copilot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

type pendingOAuth struct {
	LoginID         string
	DeviceCode      string
	IntervalSec     int
	ReauthAccountID string
	ExpiresAt       int64
}

type deviceCodeResp struct {
	DeviceCode      string `json:"device_code"`
	UserCode        string `json:"user_code"`
	VerificationURI string `json:"verification_uri"`
	ExpiresIn       int64  `json:"expires_in"`
	Interval        int    `json:"interval"`
	Error           string `json:"error"`
	ErrorDesc       string `json:"error_description"`
}

type deviceTokenResp struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	Scope       string `json:"scope"`
	Error       string `json:"error"`
	ErrorDesc   string `json:"error_description"`
}

// StartOAuth 发起 GitHub 官方 RFC 8628 Device Flow（零 client_secret 硬编码）。
func (p *Plugin) StartOAuth(ctx context.Context, req spi.StartOAuthReq) (spi.OAuthSessionView, error) {
	form := url.Values{}
	form.Set("client_id", p.deviceClientID())
	form.Set("scope", "read:user user:email")

	endpoint := p.oauthBase() + "/login/device/code"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return spi.OAuthSessionView{}, err
	}
	httpReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("User-Agent", copilotUserAgent)

	resp, err := p.httpClient(ctx).Do(httpReq)
	if err != nil {
		return spi.OAuthSessionView{}, fmt.Errorf("%s: %w", i18n.T("copilot.reqDeviceCodeFailed"), err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return spi.OAuthSessionView{}, fmt.Errorf("%s", i18n.T("copilot.deviceCodeHTTP", resp.StatusCode))
	}
	var dc deviceCodeResp
	if err = json.Unmarshal(body, &dc); err != nil {
		return spi.OAuthSessionView{}, fmt.Errorf("%s: %w", i18n.T("copilot.parseDeviceCodeFailed"), err)
	}
	if dc.Error != "" {
		return spi.OAuthSessionView{}, errors.New(spi.NonEmptyOr(dc.ErrorDesc, dc.Error))
	}
	if strings.TrimSpace(dc.DeviceCode) == "" || strings.TrimSpace(dc.UserCode) == "" {
		return spi.OAuthSessionView{}, errors.New(i18n.T("copilot.deviceCodeMissing"))
	}

	expiresIn := dc.ExpiresIn
	if expiresIn <= 0 {
		expiresIn = 900
	}
	interval := dc.Interval
	if interval <= 0 {
		interval = 5
	}
	loginID := "ghcp_oauth_" + spi.RandomHex(6)
	expiresAt := time.Now().Add(time.Duration(expiresIn) * time.Second).UnixMilli()
	verifyURL := spi.NonEmptyOr(strings.TrimSpace(dc.VerificationURI), "https://github.com/login/device")

	view := spi.OAuthSessionView{
		Platform:        PlatformID,
		Mode:            "device",
		LoginID:         loginID,
		AuthURL:         verifyURL,
		UserCode:        strings.TrimSpace(dc.UserCode),
		CallbackHint:    i18n.T("copilot.browserPrompt"),
		ReauthAccountID: strings.TrimSpace(req.ReauthAccountID),
		Status:          "pending",
		ExpiresAt:       expiresAt,
	}
	sessCtx := p.svc.OAuth.Begin(p.svc.Events.BackgroundContext(), view)
	pend := &pendingOAuth{
		LoginID:         loginID,
		DeviceCode:      strings.TrimSpace(dc.DeviceCode),
		IntervalSec:     interval,
		ReauthAccountID: strings.TrimSpace(req.ReauthAccountID),
		ExpiresAt:       expiresAt,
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

func (p *Plugin) pollDeviceToken(ctx context.Context, pend *pendingOAuth) {
	interval := time.Duration(pend.IntervalSec) * time.Second
	if interval < 50*time.Millisecond {
		interval = 50 * time.Millisecond
	}
	endpoint := p.oauthBase() + "/login/oauth/access_token"
	for {
		if time.Now().UnixMilli() >= pend.ExpiresAt {
			p.svc.OAuth.Finish(pend.LoginID, "failed", i18n.T("copilot.deviceCodeTimeout"))
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
		if !p.svc.OAuth.IsActive(pend.LoginID) {
			return
		}

		form := url.Values{}
		form.Set("client_id", p.deviceClientID())
		form.Set("device_code", pend.DeviceCode)
		form.Set("grant_type", "urn:ietf:params:oauth:grant-type:device_code")

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
		if err != nil {
			continue
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", copilotUserAgent)

		resp, err := p.httpClient(ctx).Do(req)
		if err != nil {
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
		resp.Body.Close()

		var tr deviceTokenResp
		if json.Unmarshal(body, &tr) != nil {
			continue
		}
		if tok := strings.TrimSpace(tr.AccessToken); tok != "" {
			if err := p.completeWithGitHubToken(ctx, pend.LoginID, tok, tr.TokenType, tr.Scope, pend.ReauthAccountID); err != nil {
				p.svc.OAuth.Finish(pend.LoginID, "failed", err.Error())
				return
			}
			p.svc.OAuth.Finish(pend.LoginID, "completed", "")
			p.svc.Events.NotifyPlatformChanged(PlatformID)
			return
		}
		switch strings.ToLower(strings.TrimSpace(tr.Error)) {
		case "", "authorization_pending":
			continue
		case "slow_down":
			interval += 5 * time.Second
			continue
		case "expired_token":
			p.svc.OAuth.Finish(pend.LoginID, "failed", i18n.T("copilot.deviceCodeExpired"))
			return
		case "access_denied":
			p.svc.OAuth.Finish(pend.LoginID, "failed", i18n.T("copilot.authCancelled"))
			return
		default:
			p.svc.OAuth.Finish(pend.LoginID, "failed", spi.NonEmptyOr(tr.ErrorDesc, tr.Error))
			return
		}
	}
}

func (p *Plugin) completeWithGitHubToken(ctx context.Context, loginID, accessToken, tokenType, scope, reauthID string) error {
	cmd, err := p.buildUpsertFromGitHubToken(ctx, accessToken, tokenType, scope)
	if err != nil {
		return err
	}
	if reauthID != "" {
		cmd.ID = reauthID
	}
	if _, _, err = p.svc.Store.UpsertAccount(ctx, cmd); err != nil {
		return err
	}
	p.oauthMu.Lock()
	if p.pending != nil && p.pending.LoginID == loginID {
		p.pending = nil
	}
	p.oauthMu.Unlock()
	return nil
}

// SubmitOAuthCallback 允许用户直接粘贴 GitHub OAuth Token 完成当前登录会话。
func (p *Plugin) SubmitOAuthCallback(ctx context.Context, loginID, callbackURL string) error {
	tok := strings.TrimSpace(callbackURL)
	if tok == "" {
		return errors.New(i18n.T("copilot.enterValidToken"))
	}
	reauthID := ""
	p.oauthMu.Lock()
	if p.pending != nil && (loginID == "" || p.pending.LoginID == loginID) {
		loginID = p.pending.LoginID
		reauthID = p.pending.ReauthAccountID
	}
	p.oauthMu.Unlock()
	if err := p.completeWithGitHubToken(ctx, loginID, tok, "bearer", "", reauthID); err != nil {
		return err
	}
	if loginID != "" {
		p.svc.OAuth.Finish(loginID, "completed", "")
	}
	p.svc.Events.NotifyPlatformChanged(PlatformID)
	return nil
}

func (p *Plugin) ClearPendingOAuth() {
	p.oauthMu.Lock()
	p.pending = nil
	p.oauthMu.Unlock()
}
