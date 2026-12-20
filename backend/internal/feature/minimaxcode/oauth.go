package minimaxcode

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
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

type pendingOAuth struct {
	LoginID         string
	Region          string
	PollField       string
	PollValue       string
	CodeVerifier    string
	Interval        time.Duration
	ExpiresAt       int64
	ReauthAccountID string
}

func (p *Plugin) httpClient() *http.Client {
	if p.svc.Host != nil && p.svc.Host.HTTPClient() != nil {
		return p.svc.Host.HTTPClient()
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func generatePKCE() (verifier, challenge string, err error) {
	buf := make([]byte, 32)
	if _, err = rand.Read(buf); err != nil {
		return "", "", err
	}
	verifier = base64.RawURLEncoding.EncodeToString(buf)
	sum := sha256.Sum256([]byte(verifier))
	challenge = base64.RawURLEncoding.EncodeToString(sum[:])
	return verifier, challenge, nil
}

func accountIDFromSeed(seed string) string {
	sum := md5.Sum([]byte(strings.ToLower(strings.TrimSpace(seed))))
	return "minimax_code_" + hex.EncodeToString(sum[:])
}

func parseDeviceAuthResponse(body map[string]any, nowMs int64) (pollField, pollVal, userCode, verifyURI string, interval time.Duration, expiresAtMs int64, err error) {
	userCode = hostenv.FirstString(body, "user_code", "userCode")
	deviceCode := hostenv.FirstString(body, "device_code", "deviceCode")
	verifyURI = hostenv.FirstString(body, "verification_uri_complete", "verification_uri", "verification_url")
	if verifyURI == "" {
		return "", "", "", "", 0, 0, errors.New(i18n.T("minimaxcode.deviceAuthMissingURL"))
	}
	usesUserCode := false
	if deviceCode != "" {
		pollField, pollVal = "device_code", deviceCode
	} else if userCode != "" {
		pollField, pollVal = "user_code", userCode
		usesUserCode = true
	} else {
		return "", "", "", "", 0, 0, errors.New(i18n.T("minimaxcode.deviceAuthMissingCodes"))
	}

	interval = 5 * time.Second
	if rawInt, ok := hostenv.JSONInt64Field(body, "interval"); ok && rawInt > 0 {
		if (usesUserCode && rawInt >= 500) || rawInt >= 1000 {
			interval = time.Duration(rawInt) * time.Millisecond
		} else {
			interval = time.Duration(rawInt) * time.Second
		}
	}
	if interval < 1500*time.Millisecond {
		interval = 1500 * time.Millisecond
	}

	if expIn, ok := hostenv.JSONInt64Field(body, "expires_in"); ok && expIn > 0 {
		expiresAtMs = nowMs + expIn*1000
	} else if expiredIn, ok := hostenv.JSONInt64Field(body, "expired_in"); ok && expiredIn > 0 {
		if expiredIn > 100_000_000_000 {
			if expiredIn <= nowMs {
				return "", "", "", "", 0, 0, errors.New(i18n.T("minimaxcode.deviceCodeExpired"))
			}
			expiresAtMs = expiredIn
		} else {
			expiresAtMs = nowMs + expiredIn*1000
		}
	} else {
		expiresAtMs = nowMs + int64(10*time.Minute/time.Millisecond)
	}
	return pollField, pollVal, userCode, verifyURI, interval, expiresAtMs, nil
}

func (p *Plugin) StartOAuth(ctx context.Context, req spi.StartOAuthReq) (spi.OAuthSessionView, error) {
	var extra map[string]any
	if len(req.Extra) > 0 {
		_ = json.Unmarshal(req.Extra, &extra)
	}
	region := NormalizeRegion(hostenv.FirstString(extra, "region", "partitionKey", "channel", "variant"))
	if req.ReauthAccountID != "" && p.svc.Store != nil {
		if acc, ok, _ := p.svc.Store.GetAccount(ctx, req.ReauthAccountID); ok {
			region = decodePayload(acc).Region
		}
	}

	verifier, challenge, err := generatePKCE()
	if err != nil {
		return spi.OAuthSessionView{}, err
	}
	form := url.Values{}
	form.Set("client_id", oauthClientID)
	form.Set("scope", oauthScope)
	form.Set("audience", oauthAudience)
	form.Set("code_challenge", challenge)
	form.Set("code_challenge_method", "S256")

	endpoint := p.accountOrigin(region) + "/oauth2/device/code"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return spi.OAuthSessionView{}, err
	}
	httpReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	httpReq.Header.Set("User-Agent", minimaxCodeUA)

	resp, err := p.httpClient().Do(httpReq)
	if err != nil {
		return spi.OAuthSessionView{}, fmt.Errorf("%s: %w", i18n.T("minimaxcode.reqDeviceAuthFailed"), err)
	}
	defer resp.Body.Close()
	rawBody, _ := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return spi.OAuthSessionView{}, fmt.Errorf("%s", i18n.T("minimaxcode.reqDeviceAuthHTTP", resp.StatusCode))
	}
	var body map[string]any
	if err := json.Unmarshal(rawBody, &body); err != nil {
		return spi.OAuthSessionView{}, fmt.Errorf("%s: %w", i18n.T("minimaxcode.parseDeviceAuthFailed"), err)
	}
	pollField, pollVal, userCode, verifyURI, interval, expiresAtMs, err := parseDeviceAuthResponse(body, time.Now().UnixMilli())
	if err != nil {
		return spi.OAuthSessionView{}, err
	}

	loginID := "mm_oauth_" + spi.RandomHex(6)
	view := spi.OAuthSessionView{
		Platform:        PlatformID,
		Mode:            "device",
		LoginID:         loginID,
		AuthURL:         verifyURI,
		UserCode:        userCode,
		CallbackHint:    i18n.T("minimaxcode.browserPrompt", regionDisplayName(region)),
		ReauthAccountID: strings.TrimSpace(req.ReauthAccountID),
		Status:          "pending",
		ExpiresAt:       expiresAtMs,
	}
	pend := &pendingOAuth{
		LoginID:         loginID,
		Region:          region,
		PollField:       pollField,
		PollValue:       pollVal,
		CodeVerifier:    verifier,
		Interval:        interval,
		ExpiresAt:       expiresAtMs,
		ReauthAccountID: strings.TrimSpace(req.ReauthAccountID),
	}
	p.oauthMu.Lock()
	p.pending = pend
	p.oauthMu.Unlock()

	if p.svc.OAuth != nil && p.svc.Events != nil {
		sessCtx := p.svc.OAuth.Begin(p.svc.Events.BackgroundContext(), view)
		p.svc.Events.BackgroundWG().Add(1)
		go func() {
			defer p.svc.Events.BackgroundWG().Done()
			p.pollDeviceToken(sessCtx, pend)
		}()
	}
	return view, nil
}

func (p *Plugin) ClearPendingOAuth() {
	p.oauthMu.Lock()
	p.pending = nil
	p.oauthMu.Unlock()
}

func classifyPollResponse(statusCode int, body map[string]any) (state string, errMsg string) {
	statusField := strings.ToLower(hostenv.FirstString(body, "status"))
	errField := strings.ToLower(hostenv.FirstString(body, "error"))
	if statusField == "pending" || errField == "authorization_pending" {
		return "waiting", ""
	}
	if statusField == "slow_down" || errField == "slow_down" {
		return "slow_down", ""
	}
	if statusField == "denied" || errField == "access_denied" {
		return "error", i18n.T("minimaxcode.authDenied")
	}
	if statusField == "expired" || errField == "expired_token" {
		return "error", i18n.T("minimaxcode.deviceCodeExpired")
	}
	if statusField == "failed" || statusField == "error" || statusField == "cancelled" || statusField == "canceled" {
		return "error", i18n.T("minimaxcode.deviceAuthAbortedPrefix") + statusField + ")"
	}
	if errField != "" {
		return "error", i18n.T("minimaxcode.authFailedPrefix") + errField
	}
	if statusCode >= 200 && statusCode < 300 && hostenv.FirstString(body, "access_token") != "" {
		return "granted", ""
	}
	if statusCode == http.StatusUnauthorized || statusCode == http.StatusForbidden {
		return "error", i18n.T("minimaxcode.authFailedHTTP", statusCode)
	}
	return "waiting", ""
}

func (p *Plugin) pollDeviceToken(ctx context.Context, pend *pendingOAuth) {
	interval := pend.Interval
	endpoint := p.accountOrigin(pend.Region) + "/oauth2/token"
	for {
		if time.Now().UnixMilli() > pend.ExpiresAt {
			p.ClearPendingOAuth()
			p.svc.OAuth.Finish(pend.LoginID, "expired", i18n.T("minimaxcode.deviceAuthTimeout"))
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
		form.Set("grant_type", deviceCodeGrantType)
		form.Set(pend.PollField, pend.PollValue)
		form.Set("client_id", oauthClientID)
		form.Set("code_verifier", pend.CodeVerifier)

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
		if err != nil {
			continue
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("User-Agent", minimaxCodeUA)
		resp, err := p.httpClient().Do(req)
		if err != nil {
			continue
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
		resp.Body.Close()
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		state, errMsg := classifyPollResponse(resp.StatusCode, body)
		switch state {
		case "slow_down":
			interval += 5 * time.Second
		case "error":
			p.ClearPendingOAuth()
			p.svc.OAuth.Finish(pend.LoginID, "failed", errMsg)
			return
		case "granted":
			if err := p.completeTokenLogin(ctx, pend.Region, pend.ReauthAccountID, body); err != nil {
				p.ClearPendingOAuth()
				p.svc.OAuth.Finish(pend.LoginID, "failed", err.Error())
				return
			}
			p.ClearPendingOAuth()
			p.svc.OAuth.Finish(pend.LoginID, "completed", "")
			p.svc.Events.NotifyPlatformChanged(PlatformID)
			return
		}
	}
}

func (p *Plugin) completeTokenLogin(ctx context.Context, region, reauthID string, tokenBody map[string]any) error {
	accessTok := hostenv.FirstString(tokenBody, "access_token", "accessToken")
	if accessTok == "" {
		return errors.New(i18n.T("minimaxcode.tokenMissingAccessToken"))
	}
	refreshTok := hostenv.FirstString(tokenBody, "refresh_token", "refreshToken")
	tokenType := spi.NonEmptyOr(hostenv.FirstString(tokenBody, "token_type", "tokenType"), "Bearer")
	var expiresAt int64
	if expIn, ok := hostenv.JSONInt64Field(tokenBody, "expires_in"); ok && expIn > 0 {
		expiresAt = time.Now().UnixMilli() + expIn*1000
	} else if expAt, ok := hostenv.JSONInt64Field(tokenBody, "expires_at", "expiresAtMs"); ok && expAt > 0 {
		expiresAt = expAt
	}

	uid, nickname, email, _ := p.fetchUserInfo(ctx, accessTok, region)
	identity := spi.NonEmptyOr(email, spi.NonEmptyOr(nickname, spi.NonEmptyOr(uid, region+"_minimax")))
	pl := Payload{
		Region:    NormalizeRegion(region),
		Email:     email,
		UID:       uid,
		Nickname:  nickname,
		TokenType: tokenType,
		ExpiresAt: expiresAt,
	}
	var quotaRaw json.RawMessage
	if q, err := p.fetchQuota(ctx, accessTok, region); err == nil {
		pl.PlanType = spi.NonEmptyOr(q.Plan, pl.PlanType)
		quotaRaw = hostenv.MustMarshalJSON(q)
	}
	if chk, err := p.fetchCheckinStatus(ctx, accessTok, region); err == nil {
		pl.Checkin = &chk
	}
	accID := reauthID
	if accID == "" {
		accID = accountIDFromSeed(pl.Region + ":" + spi.NonEmptyOr(uid, identity))
	}
	cmd := spi.UpsertAccountCmd{
		ID:                accID,
		Platform:          PlatformID,
		PartitionKey:      pl.Region,
		Identity:          identity,
		DisplayName:       spi.NonEmptyOr(nickname, identity),
		CredentialsSealed: p.sealCredentials(Credentials{AccessToken: accessTok, RefreshToken: refreshTok}),
		Payload:           hostenv.MustMarshalJSON(pl),
		Quota:             quotaRaw,
		LastRefreshedAt:   time.Now().UnixMilli(),
		SetActive:         reauthID == "",
	}
	_, _, err := p.svc.Store.UpsertAccount(ctx, cmd)
	return err
}

func (p *Plugin) SubmitOAuthCallback(ctx context.Context, loginID, callbackInput string) error {
	raw := strings.TrimSpace(callbackInput)
	if raw == "" {
		return errors.New(i18n.T("minimaxcode.pasteTokenPrompt"))
	}
	region := PartitionCN
	reauthID := ""
	p.oauthMu.Lock()
	if p.pending != nil && (loginID == "" || p.pending.LoginID == loginID) {
		region = p.pending.Region
		reauthID = p.pending.ReauthAccountID
	}
	p.oauthMu.Unlock()

	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err == nil && hostenv.FirstString(m, "access_token", "accessToken") != "" {
		if r := hostenv.FirstString(m, "region", "partitionKey"); r != "" {
			region = NormalizeRegion(r)
		}
		if err := p.completeTokenLogin(ctx, region, reauthID, m); err != nil {
			return err
		}
	} else {
		if err := p.completeTokenLogin(ctx, region, reauthID, map[string]any{"access_token": raw}); err != nil {
			return err
		}
	}
	p.ClearPendingOAuth()
	if p.svc.OAuth != nil && loginID != "" {
		p.svc.OAuth.Finish(loginID, "completed", "")
	}
	if p.svc.Events != nil {
		p.svc.Events.NotifyPlatformChanged(PlatformID)
	}
	return nil
}

func (p *Plugin) refreshAccessToken(ctx context.Context, refreshToken, region string) (accessTok, newRefresh string, expiresAtMs int64, err error) {
	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", refreshToken)
	form.Set("client_id", oauthClientID)
	form.Set("scope", oauthScope)
	form.Set("audience", oauthAudience)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.accountOrigin(region)+"/oauth2/token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", "", 0, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", minimaxCodeUA)
	resp, err := p.httpClient().Do(req)
	if err != nil {
		return "", "", 0, fmt.Errorf("%s: %w", i18n.T("minimaxcode.refreshTokenFailed"), err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	var body map[string]any
	parseErr := json.Unmarshal(raw, &body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		detail := hostenv.FirstString(body, "error_description", "error", "message")
		if detail == "" {
			detail = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return "", "", 0, fmt.Errorf("%s", i18n.T("minimaxcode.refreshTokenHTTP", resp.StatusCode, detail))
	}
	if parseErr != nil {
		return "", "", 0, fmt.Errorf("%s: %w", i18n.T("minimaxcode.parseRefreshFailed"), parseErr)
	}
	if errCode := hostenv.FirstString(body, "error"); errCode != "" {
		return "", "", 0, fmt.Errorf("%s", i18n.T("minimaxcode.refreshTokenFailedMsg", errCode))
	}
	accessTok = hostenv.FirstString(body, "access_token")
	if accessTok == "" {
		return "", "", 0, errors.New(i18n.T("minimaxcode.refreshMissingAccessToken"))
	}
	newRefresh = hostenv.FirstString(body, "refresh_token")
	if expIn, ok := hostenv.JSONInt64Field(body, "expires_in"); ok && expIn > 0 {
		expiresAtMs = time.Now().UnixMilli() + expIn*1000
	}
	return accessTok, newRefresh, expiresAtMs, nil
}
