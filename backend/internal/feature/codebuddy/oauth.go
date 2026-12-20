package codebuddy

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
	"motehalo/backend/internal/core/i18n"
)

type pendingOAuth struct {
	LoginID         string
	Partition       string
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

func setCodeBuddyNoAuthHeaders(req *http.Request) {
	req.Header.Set("User-Agent", codebuddyBrowserUA)
	req.Header.Set("X-No-Authorization", "true")
	req.Header.Set("X-No-User-Id", "true")
	req.Header.Set("X-No-Enterprise-Id", "true")
	req.Header.Set("X-No-Department-Info", "true")
}

func parseTokenExpiryMs(data map[string]any) int64 {
	if v, ok := hostenv.JSONInt64Field(data, "expiresAt", "expires_at"); ok && v > 0 {
		if v < 100_000_000_000 {
			return v * 1000
		}
		return v
	}
	if sec, ok := hostenv.JSONInt64Field(data, "expiresIn", "expires_in"); ok && sec > 0 {
		return time.Now().UnixMilli() + sec*1000
	}
	return 0
}

func (p *Plugin) StartOAuth(ctx context.Context, req spi.StartOAuthReq) (spi.OAuthSessionView, error) {
	var extra map[string]any
	if len(req.Extra) > 0 {
		_ = json.Unmarshal(req.Extra, &extra)
	}
	partition := NormalizePartition(hostenv.FirstString(extra, "channel", "variant", "partitionKey"))
	if req.ReauthAccountID != "" && p.svc.Store != nil {
		if acc, ok, _ := p.svc.Store.GetAccount(ctx, req.ReauthAccountID); ok {
			partition = decodePayload(acc).Partition
		}
	}
	if strings.EqualFold(strings.TrimSpace(req.Mode), "wxide_qr") || strings.EqualFold(hostenv.FirstString(extra, "authMethod", "mode"), "wxide_qr") {
		return p.startWxIDEOAuth(ctx, req)
	}
	spec := specForPartition(partition)
	base := p.apiBase(partition)

	endpoint := base + codebuddyAPIPrefix + "/auth/state?platform=ide"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader([]byte("{}")))
	if err != nil {
		return spi.OAuthSessionView{}, err
	}
	setCodeBuddyNoAuthHeaders(httpReq)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := p.httpClient().Do(httpReq)
	if err != nil {
		return spi.OAuthSessionView{}, fmt.Errorf("%s: %w", i18n.T("codebuddy.requestAuthStateFailed", spec.DisplayName), err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	var parsed map[string]any
	if err = json.Unmarshal(body, &parsed); err != nil {
		return spi.OAuthSessionView{}, fmt.Errorf("%s: %w", i18n.T("codebuddy.parseAuthStateFailed", spec.DisplayName), err)
	}
	data, _ := parsed["data"].(map[string]any)
	state := hostenv.FirstString(data, "state")
	if state == "" {
		return spi.OAuthSessionView{}, errors.New(i18n.T("codebuddy.authStateMissingState", spec.DisplayName))
	}
	authURL := hostenv.FirstString(data, "authUrl", "auth_url", "url")
	if authURL == "" {
		authURL = base + "/login?state=" + url.QueryEscape(state)
	} else if u, uErr := url.Parse(authURL); uErr == nil {
		q := u.Query()
		q.Set("loginSessionId", "motehalo-"+spi.RandomHex(8))
		u.RawQuery = q.Encode()
		authURL = u.String()
	}

	loginID := "cb_oauth_" + spi.RandomHex(6)
	expiresAt := time.Now().Add(10 * time.Minute).UnixMilli()
	view := spi.OAuthSessionView{
		Platform:        PlatformID,
		Mode:            "browser",
		LoginID:         loginID,
		AuthURL:         authURL,
		CallbackHint:    i18n.T("codebuddy.oauthCallbackHint", spec.DisplayName),
		ReauthAccountID: strings.TrimSpace(req.ReauthAccountID),
		Status:          "pending",
		ExpiresAt:       expiresAt,
	}
	sessCtx := p.svc.OAuth.Begin(p.svc.Events.BackgroundContext(), view)
	pend := &pendingOAuth{
		LoginID:         loginID,
		Partition:       partition,
		State:           state,
		ReauthAccountID: strings.TrimSpace(req.ReauthAccountID),
		ExpiresAt:       expiresAt,
	}
	p.oauthMu.Lock()
	p.pending = pend
	p.oauthMu.Unlock()

	p.svc.Events.BackgroundWG().Add(1)
	go func() {
		defer p.svc.Events.BackgroundWG().Done()
		p.pollAuthToken(sessCtx, pend)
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
		return errors.New(i18n.T("codebuddy.pasteTokenOrJSON"))
	}
	partition := PartitionCN
	p.oauthMu.Lock()
	if p.pending != nil && (loginID == "" || p.pending.LoginID == loginID) {
		partition = p.pending.Partition
	}
	p.oauthMu.Unlock()

	added, updated, err := p.ImportTokens(ctx, raw, partition)
	if err != nil {
		return err
	}
	if added+updated == 0 {
		return errors.New(i18n.T("codebuddy.parseAccountFromInputFailed"))
	}
	p.ClearPendingOAuth()
	if loginID != "" {
		p.svc.OAuth.Finish(loginID, "completed", "")
	}
	p.svc.Events.NotifyPlatformChanged(PlatformID)
	return nil
}

func (p *Plugin) pollAuthToken(ctx context.Context, pend *pendingOAuth) {
	base := p.apiBase(pend.Partition)
	ticker := time.NewTicker(1500 * time.Millisecond)
	defer ticker.Stop()
	for {
		if time.Now().UnixMilli() >= pend.ExpiresAt {
			p.svc.OAuth.Finish(pend.LoginID, "expired", i18n.T("codebuddy.oauthTimedOut"))
			p.ClearPendingOAuth()
			return
		}
		select {
		case <-ctx.Done():
			p.ClearPendingOAuth()
			return
		case <-ticker.C:
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+codebuddyAPIPrefix+"/auth/token?state="+url.QueryEscape(pend.State), nil)
		if err != nil {
			continue
		}
		setCodeBuddyNoAuthHeaders(req)
		resp, err := p.httpClient().Do(req)
		if err != nil {
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
		_ = resp.Body.Close()

		var parsed map[string]any
		if json.Unmarshal(body, &parsed) != nil {
			continue
		}
		code, _ := hostenv.JSONInt64Field(parsed, "code")
		if code != 0 && code != 200 {
			continue
		}
		data, _ := parsed["data"].(map[string]any)
		accessToken := hostenv.FirstString(data, "accessToken", "access_token")
		if accessToken == "" {
			continue
		}

		refreshToken := hostenv.FirstString(data, "refreshToken", "refresh_token")
		domain := hostenv.FirstString(data, "domain")
		tokenType := spi.NonEmptyOr(hostenv.FirstString(data, "tokenType", "token_type"), "Bearer")
		expiresAt := parseTokenExpiryMs(data)

		pl, _ := p.fetchLoginAccount(ctx, pend.Partition, accessToken, pend.State, domain)
		pl.Partition = pend.Partition
		pl.Domain = domain
		pl.TokenType = tokenType
		pl.ExpiresAt = expiresAt

		creds := Credentials{AccessToken: accessToken, RefreshToken: refreshToken}
		var quotaRaw json.RawMessage
		if q, qErr := p.fetchQuota(ctx, pl, creds.AccessToken); qErr == nil {
			pl.PlanType = spi.NonEmptyOr(q.Plan, pl.PlanType)
			quotaRaw = hostenv.MustMarshalJSON(q)
		}
		identity := spi.NonEmptyOr(pl.Email, spi.NonEmptyOr(pl.Nickname, pl.UID))
		if identity == "" {
			identity = "cb_" + spi.RandomHex(4)
		}
		_, _, err = p.svc.Store.UpsertAccount(ctx, spi.UpsertAccountCmd{
			ID:                pend.ReauthAccountID,
			Platform:          PlatformID,
			PartitionKey:      pend.Partition,
			Identity:          identity,
			DisplayName:       spi.NonEmptyOr(pl.Nickname, identity),
			CredentialsSealed: p.sealCredentials(creds),
			Payload:           hostenv.MustMarshalJSON(pl),
			Quota:             quotaRaw,
			LastRefreshedAt:   time.Now().UnixMilli(),
		})
		if err != nil {
			p.svc.OAuth.Finish(pend.LoginID, "failed", err.Error())
		} else {
			p.svc.OAuth.Finish(pend.LoginID, "completed", "")
			p.svc.Events.NotifyPlatformChanged(PlatformID)
		}
		p.ClearPendingOAuth()
		return
	}
}

func (p *Plugin) fetchLoginAccount(ctx context.Context, partition, accessToken, state, domain string) (Payload, error) {
	base := p.apiBase(partition)
	endpoint := base + codebuddyAPIPrefix + "/login/account"
	if state != "" {
		endpoint += "?state=" + url.QueryEscape(state)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return Payload{Partition: partition}, err
	}
	req.Header.Set("User-Agent", codebuddyBrowserUA)
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("X-No-User-Id", "true")
	req.Header.Set("X-No-Enterprise-Id", "true")
	req.Header.Set("X-No-Department-Info", "true")
	if domain != "" {
		req.Header.Set("X-Domain", domain)
	}
	resp, err := p.httpClient().Do(req)
	if err != nil {
		return Payload{Partition: partition}, err
	}
	defer resp.Body.Close()
	var parsed map[string]any
	if err = json.NewDecoder(io.LimitReader(resp.Body, 256*1024)).Decode(&parsed); err != nil {
		return Payload{Partition: partition}, err
	}
	data, _ := parsed["data"].(map[string]any)
	return Payload{
		Partition:      partition,
		UID:            hostenv.FirstString(data, "uid"),
		Nickname:       hostenv.FirstString(data, "nickname"),
		Email:          hostenv.FirstString(data, "email"),
		EnterpriseID:   hostenv.FirstString(data, "enterpriseId"),
		EnterpriseName: hostenv.FirstString(data, "enterpriseName"),
	}, nil
}

func (p *Plugin) fetchAccountsByToken(ctx context.Context, partition, accessToken string) (Payload, error) {
	base := p.apiBase(partition)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+codebuddyAPIPrefix+"/accounts", nil)
	if err != nil {
		return Payload{Partition: partition}, err
	}
	req.Header.Set("User-Agent", codebuddyBrowserUA)
	req.Header.Set("Authorization", "Bearer "+accessToken)
	resp, err := p.httpClient().Do(req)
	if err != nil {
		return Payload{Partition: partition}, err
	}
	defer resp.Body.Close()
	var parsed map[string]any
	if err = json.NewDecoder(io.LimitReader(resp.Body, 256*1024)).Decode(&parsed); err != nil {
		return Payload{Partition: partition}, err
	}
	data, _ := parsed["data"].(map[string]any)
	arr, _ := data["accounts"].([]any)
	var chosen map[string]any
	for _, el := range arr {
		m, ok := el.(map[string]any)
		if !ok {
			continue
		}
		if chosen == nil {
			chosen = m
		}
		if b, _ := m["lastLogin"].(bool); b {
			chosen = m
			break
		}
	}
	if chosen == nil {
		return Payload{Partition: partition}, nil
	}
	return Payload{
		Partition:      partition,
		UID:            hostenv.FirstString(chosen, "uid"),
		Nickname:       hostenv.FirstString(chosen, "nickname"),
		Email:          hostenv.FirstString(chosen, "email"),
		EnterpriseID:   hostenv.FirstString(chosen, "enterpriseId"),
		EnterpriseName: hostenv.FirstString(chosen, "enterpriseName"),
	}, nil
}

func (p *Plugin) refreshAccessToken(ctx context.Context, partition, accessToken, refreshToken, domain string) (string, string, int64, string, error) {
	if strings.TrimSpace(refreshToken) == "" {
		return "", "", 0, "", errors.New(i18n.T("codebuddy.missingRefreshToken"))
	}
	base := p.apiBase(partition)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+codebuddyAPIPrefix+"/auth/token/refresh", nil)
	if err != nil {
		return "", "", 0, "", err
	}
	req.Header.Set("User-Agent", codebuddyBrowserUA)
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("X-Refresh-Token", refreshToken)
	req.Header.Set("X-Auth-Refresh-Source", "ide-main")
	if domain != "" {
		req.Header.Set("X-Domain", domain)
	}
	resp, err := p.httpClient().Do(req)
	if err != nil {
		return "", "", 0, "", err
	}
	defer resp.Body.Close()
	var parsed map[string]any
	if err = json.NewDecoder(io.LimitReader(resp.Body, 256*1024)).Decode(&parsed); err != nil {
		return "", "", 0, "", err
	}
	code, _ := hostenv.JSONInt64Field(parsed, "code")
	if code != 0 && code != 200 {
		return "", "", 0, "", errors.New(i18n.T("codebuddy.refreshTokenFailed", code))
	}
	data, _ := parsed["data"].(map[string]any)
	newAT := hostenv.FirstString(data, "accessToken", "access_token")
	if newAT == "" {
		return "", "", 0, "", errors.New(i18n.T("codebuddy.refreshTokenMissingAccessToken"))
	}
	return newAT, hostenv.FirstString(data, "refreshToken", "refresh_token"), parseTokenExpiryMs(data), hostenv.FirstString(data, "domain"), nil
}
