package cursor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"motehalo/backend/internal/ai/oauth"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

const (
	cursorDefaultWebBase = "https://cursor.com"
	cursorDefaultAPIBase = "https://api2.cursor.sh"
	cursorOAuthClientID  = "KbZUR41cY7W6zRSdpSUJ7I7mLYBKOCmB"
	cursorOAuthTimeout   = 5 * time.Minute
	cursorPollInterval   = 2 * time.Second
)

type pendingOAuth struct {
	LoginID         string
	UUID            string
	CodeVerifier    string
	ReauthAccountID string
	ExpiresAt       int64
}

func (p *Plugin) StartOAuth(_ context.Context, req spi.StartOAuthReq) (spi.OAuthSessionView, error) {
	verifier := oauth.RandomBase64URL(32)
	challenge := oauth.PKCEChallenge(verifier)
	loginUUID := spi.RandomUUIDv4()
	authURL := fmt.Sprintf("%s/loginDeepControl?challenge=%s&uuid=%s&mode=login", p.webBase(), challenge, loginUUID)
	expiresAt := time.Now().Add(cursorOAuthTimeout).UnixMilli()

	pending := &pendingOAuth{
		LoginID: loginUUID, UUID: loginUUID, CodeVerifier: verifier,
		ReauthAccountID: strings.TrimSpace(req.ReauthAccountID), ExpiresAt: expiresAt,
	}
	view := spi.OAuthSessionView{
		LoginID: loginUUID, Platform: PlatformID, Mode: "browser", Status: "pending",
		AuthURL: authURL, ExpiresAt: expiresAt,
	}
	oauthCtx := p.svc.OAuth.Begin(p.svc.Events.BackgroundContext(), view)
	p.oauthMu.Lock()
	p.pending = pending
	p.oauthMu.Unlock()

	p.svc.Events.BackgroundWG().Add(1)
	go func() {
		defer p.svc.Events.BackgroundWG().Done()
		p.pollOAuthLoop(oauthCtx, pending)
	}()
	return view, nil
}

func (p *Plugin) SubmitOAuthCallback(_ context.Context, _, _ string) error {
	return errors.New(i18n.T("cursor.deepLinkNoManual"))
}

func (p *Plugin) ClearPendingOAuth() {
	p.oauthMu.Lock()
	p.pending = nil
	p.oauthMu.Unlock()
}

func (p *Plugin) pollOAuthLoop(ctx context.Context, pending *pendingOAuth) {
	reqBody, _ := json.Marshal(map[string]string{"uuid": pending.UUID, "verifier": pending.CodeVerifier})
	endpoint := p.apiBase() + "/auth/poll"
	delay := cursorPollInterval

	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		if time.Now().UnixMilli() > pending.ExpiresAt {
			p.svc.OAuth.Finish(pending.LoginID, "failed", i18n.T("cursor.oauthExpired"))
			return
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(reqBody))
		if err != nil {
			continue
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Content-Type", "application/json")
		resp, err := p.svc.Host.HTTPClient().Do(req)
		if err != nil {
			delay = cursorPollInterval * 2
			continue
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		_ = resp.Body.Close()

		if resp.StatusCode == http.StatusNotFound {
			delay = cursorPollInterval
			continue
		}
		if resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests {
			delay = cursorPollInterval * 2
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			p.svc.OAuth.Finish(pending.LoginID, "failed", i18n.T("cursor.oauthPollFailed", resp.StatusCode))
			return
		}
		in, parseErr := parsePollResponse(raw)
		if parseErr != nil {
			p.svc.OAuth.Finish(pending.LoginID, "failed", parseErr.Error())
			return
		}
		cmd := p.buildUpsertCmd(in, pending.ReauthAccountID)
		cmd.SetActive = true
		acc, _, upErr := p.svc.Store.UpsertAccount(ctx, cmd)
		if upErr != nil {
			p.svc.OAuth.Finish(pending.LoginID, "failed", upErr.Error())
			return
		}
		_ = p.svc.Events.TriggerRefreshAccount(ctx, PlatformID, acc.ID, true)
		p.svc.OAuth.Finish(pending.LoginID, "completed", "")
		p.svc.Events.NotifyPlatformChanged(PlatformID)
		return
	}
}

// parsePollResponse 严格阻断 DPoP 设备绑定会话（token_type=DPoP 或 session_rt_ 前缀）。
func parsePollResponse(raw []byte) (upsertInput, error) {
	var parsed struct {
		AccessToken     string `json:"accessToken"`
		AccessTokenAlt  string `json:"access_token"`
		RefreshToken    string `json:"refreshToken"`
		RefreshTokenAlt string `json:"refresh_token"`
		AuthID          string `json:"authId"`
		AuthIDAlt       string `json:"auth_id"`
		TokenType       string `json:"tokenType"`
		TokenTypeAlt    string `json:"token_type"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return upsertInput{}, fmt.Errorf("%s: %w", i18n.T("cursor.parseOAuthRespFailed"), err)
	}
	tokType := spi.NonEmptyOr(parsed.TokenType, parsed.TokenTypeAlt)
	rt := spi.NonEmptyOr(parsed.RefreshToken, parsed.RefreshTokenAlt)
	if strings.EqualFold(tokType, "DPoP") || strings.HasPrefix(rt, "session_rt_") {
		return upsertInput{}, errors.New(i18n.T("cursor.oauthDeviceBound"))
	}
	at := spi.NonEmptyOr(parsed.AccessToken, parsed.AccessTokenAlt)
	if at == "" || rt == "" {
		return upsertInput{}, errors.New(i18n.T("cursor.oauthMissingTokens"))
	}
	authID := spi.NonEmptyOr(parsed.AuthID, parsed.AuthIDAlt)
	email := ""
	if strings.Contains(authID, "@") {
		email = strings.ToLower(authID)
	}
	return upsertInput{
		Email:        spi.NonEmptyOr(email, "unknown@cursor.local"),
		AuthID:       spi.NonEmptyOr(authID, extractAuthIDFromJWT(at)),
		AccessToken:  at,
		RefreshToken: rt,
		AuthRaw:      map[string]any{"accessToken": at, "refreshToken": rt, "authId": authID},
	}, nil
}
