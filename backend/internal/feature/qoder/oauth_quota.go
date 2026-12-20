package qoder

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
	"motehalo/backend/internal/ai/oauth"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

const (
	qoderDevicePollPath      = "/api/v1/deviceToken/poll"
	qoderDeviceRefreshPath   = "/api/v1/deviceToken/refresh"
	qoderUserInfoPath        = "/api/v1/userinfo"
	qoderUserStatusPath      = "/api/v3/user/status"
	qoderDataPolicyPath      = "/api/v2/config/getDataPolicy"
	qoderUserPlanPath        = "/api/v2/user/plan"
	qoderCreditUsagePath     = "/sash/api/v2/me/usage"
	qoderOAuthTimeout    = 10 * time.Minute
	qoderRenewalWindowMs = 3 * 24 * 60 * 60 * 1000
)

var errQoderUnauthorized = errors.New("QODER_OPENAPI_UNAUTHORIZED")

type pendingOAuth struct {
	LoginID         string
	Channel         string
	Nonce           string
	Verifier        string
	OpenAPIBase     string
	ReauthAccountID string
	ExpiresAt       int64
}

type pollTokenResp struct {
	Token                 string `json:"token"`
	RefreshToken          string `json:"refresh_token"`
	RefreshTokenAlt       string `json:"refreshToken"`
	UserID                string `json:"user_id"`
	UserIDAlt             string `json:"userId"`
	ExpiresAt             string `json:"expires_at"`
	ExpiresAtAlt          string `json:"expiresAt"`
	RefreshTokenExpiresAt string `json:"refresh_token_expires_at"`
}

func (p *Plugin) StartOAuth(_ context.Context, req spi.StartOAuthReq) (spi.OAuthSessionView, error) {
	chHint := req.Mode
	if len(req.Extra) > 0 {
		var ex struct {
			Channel string `json:"channel"`
		}
		if json.Unmarshal(req.Extra, &ex) == nil && strings.TrimSpace(ex.Channel) != "" {
			chHint = ex.Channel
		}
	}
	ch := NormalizeChannel(chHint)
	loginID := "qd_oauth_" + spi.RandomHex(6)
	nonce := spi.RandomHex(16)
	verifier := oauth.RandomBase64URL(32)
	challenge := oauth.PKCEChallenge(verifier)
	authURL := buildSignInURL(ch, nonce, challenge)
	openapiBase := p.openAPIBase(ch)
	expiresAt := time.Now().Add(qoderOAuthTimeout).UnixMilli()

	pending := &pendingOAuth{
		LoginID: loginID, Channel: ch, Nonce: nonce, Verifier: verifier,
		OpenAPIBase: openapiBase, ReauthAccountID: strings.TrimSpace(req.ReauthAccountID),
		ExpiresAt: expiresAt,
	}
	view := spi.OAuthSessionView{
		LoginID: loginID, Platform: PlatformID, Mode: ch, Status: "pending",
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
	return errors.New(i18n.T("qoder.devicePollingOAuth"))
}

func (p *Plugin) ClearPendingOAuth() {
	p.oauthMu.Lock()
	p.pending = nil
	p.oauthMu.Unlock()
}

func (p *Plugin) pollOAuthLoop(ctx context.Context, pending *pendingOAuth) {
	ticker := time.NewTicker(1500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if time.Now().UnixMilli() > pending.ExpiresAt {
				p.svc.OAuth.Finish(pending.LoginID, "failed", i18n.T("qoder.oauthTimeout"))
				return
			}
			tok, done, err := p.pollDeviceTokenOnce(ctx, pending)
			if err != nil || !done {
				continue
			}
			if cErr := p.finalizeOAuth(ctx, pending, tok); cErr != nil {
				p.svc.OAuth.Finish(pending.LoginID, "failed", cErr.Error())
				return
			}
			p.svc.OAuth.Finish(pending.LoginID, "completed", "")
			return
		}
	}
}

func (p *Plugin) pollDeviceTokenOnce(ctx context.Context, pending *pendingOAuth) (pollTokenResp, bool, error) {
	u, err := url.Parse(strings.TrimRight(pending.OpenAPIBase, "/") + qoderDevicePollPath)
	if err != nil {
		return pollTokenResp{}, false, err
	}
	q := u.Query()
	q.Set("nonce", pending.Nonce)
	q.Set("verifier", pending.Verifier)
	q.Set("challenge_method", "S256")
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return pollTokenResp{}, false, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := p.svc.Host.HTTPClient().Do(req)
	if err != nil {
		return pollTokenResp{}, false, err
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	_ = resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return pollTokenResp{}, false, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return pollTokenResp{}, false, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var parsed pollTokenResp
	if err := json.Unmarshal(body, &parsed); err != nil {
		return pollTokenResp{}, false, err
	}
	if strings.TrimSpace(parsed.Token) == "" {
		return pollTokenResp{}, false, nil
	}
	return parsed, true, nil
}

func (p *Plugin) finalizeOAuth(ctx context.Context, pending *pendingOAuth, tok pollTokenResp) error {
	accessTok := strings.TrimSpace(tok.Token)
	refreshTok := spi.NonEmptyOr(tok.RefreshToken, tok.RefreshTokenAlt)
	expiresAt := parseQoderMillis(spi.NonEmptyOr(tok.ExpiresAt, tok.ExpiresAtAlt))

	userInfo, _ := p.fetchJSON(ctx, pending.OpenAPIBase, qoderUserInfoPath, accessTok, true)
	userStatus, statusErr := p.fetchJSON(ctx, pending.OpenAPIBase, qoderUserStatusPath, accessTok, true)
	if statusErr != nil && userInfo == nil {
		return statusErr
	}
	_, _ = p.fetchJSON(ctx, pending.OpenAPIBase, qoderDataPolicyPath+"?requestId="+spi.RandomUUIDv4(), accessTok, true)
	userPlan, _ := p.fetchJSON(ctx, pending.OpenAPIBase, qoderUserPlanPath, accessTok, true)
	creditUsage, _ := p.fetchJSON(ctx, pending.OpenAPIBase, qoderCreditUsagePath, accessTok, false)

	merged := map[string]any{}
	for k, v := range userInfo {
		merged[k] = v
	}
	for k, v := range userStatus {
		merged[k] = v
	}
	spec := specForChannel(pending.Channel)
	merged["token"] = accessTok
	if refreshTok != "" {
		merged["refreshToken"] = refreshTok
	}
	if expiresAt > 0 {
		merged["expireTime"] = fmt.Sprintf("%d", expiresAt)
	}
	merged["login_source"] = spec.Marker

	uid := spi.NonEmptyOr(hostenv.FirstString(merged, "id", "user_id"), spi.NonEmptyOr(tok.UserID, tok.UserIDAlt))
	email := spi.NonEmptyOr(hostenv.FirstString(merged, "email"), "unknown@qoder.local")
	name := hostenv.FirstString(merged, "name", "nickname")

	cmd, err := p.buildUpsertCmd(upsertInput{
		Email: strings.ToLower(strings.TrimSpace(email)), UserID: uid, DisplayName: name,
		Channel: pending.Channel, ExpiresAt: expiresAt, AccessToken: accessTok, RefreshToken: refreshTok,
		UserInfoRaw: merged, UserPlanRaw: userPlan, CreditUsageRaw: creditUsage,
	}, pending.ReauthAccountID)
	if err != nil {
		return err
	}
	cmd.SetActive = true
	if _, _, err := p.svc.Store.UpsertAccount(ctx, cmd); err != nil {
		return err
	}
	p.svc.Events.InvalidateReconcileCache()
	p.svc.Events.NotifyPlatformChanged(PlatformID)
	return nil
}

// --- Quota Refresh ---

func (p *Plugin) RefreshAccount(ctx context.Context, acc spi.StoredAccount, _ bool) (spi.AccountMutation, error) {
	if p.svc.Proxy != nil {
		ctx = p.svc.Proxy.WithAccountProxy(ctx, PlatformID, acc.ID)
	}
	pl := decodePayload(acc)
	ch := pl.Channel
	spec := specForChannel(ch)
	endpoint := p.openAPIBase(ch)
	creds := p.openCredentials(acc)
	accessTok := strings.TrimSpace(creds.AccessToken)
	refreshTok := strings.TrimSpace(creds.RefreshToken)

	if accessTok == "" {
		reason := i18n.T("qoder.missingAccessTokenRelogin")
		return spi.AccountMutation{
			RequiresReauth: hostenv.BoolPtr(true), ReauthReason: &reason, QuotaError: &reason, TouchedRefreshed: true,
		}, errors.New(reason)
	}

	var reauthMut *spi.AccountMutation
	var err error
	accessTok, refreshTok, reauthMut, err = p.proactiveRenewToken(ctx, acc.ID, endpoint, accessTok, refreshTok, &pl, &creds)
	if reauthMut != nil {
		return *reauthMut, err
	}

	userStatus, accessTok, refreshTok, failMut, err := p.fetchUserStatusWithRenew(ctx, acc.ID, endpoint, accessTok, refreshTok, &pl, &creds)
	if failMut != nil {
		return *failMut, err
	}
	if banned, banReason := classifyQoderUserStatus(userStatus); banned {
		pl.StatusReason = banReason
		return spi.AccountMutation{Status: hostenv.StrPtr("banned"), Payload: hostenv.MustMarshalJSON(pl), QuotaError: &banReason, TouchedRefreshed: true}, errors.New(banReason)
	}
	pl.StatusReason = ""

	if stUID := hostenv.FirstString(userStatus, "id", "user_id"); stUID != "" && pl.UserID != "" && !strings.EqualFold(stUID, pl.UserID) {
		return spi.AccountMutation{}, errors.New(i18n.T("qoder.accountMismatch", pl.UserID, stUID))
	}
	_, _ = p.fetchJSON(ctx, endpoint, qoderDataPolicyPath+"?requestId="+spi.RandomUUIDv4(), accessTok, true)
	userPlan, _ := p.fetchJSON(ctx, endpoint, qoderUserPlanPath, accessTok, true)
	creditUsage, usageErr := p.fetchJSON(ctx, endpoint, qoderCreditUsagePath, accessTok, false)

	if err := validateChannelMarker(userStatus, userPlan, ch); err != nil {
		return spi.AccountMutation{}, err
	}
	return p.buildRefreshMutation(acc.ID, spec, &pl, &creds, userStatus, userPlan, creditUsage, accessTok, refreshTok, usageErr)
}

func (p *Plugin) applyRenewedTokens(ctx context.Context, accID, newAT, newRT string, newExp int64, pl *Payload, creds *Credentials) (string, string) {
	creds.AccessToken = newAT
	refreshTok := strings.TrimSpace(creds.RefreshToken)
	if newRT != "" {
		refreshTok = newRT
		creds.RefreshToken = newRT
	}
	if newExp > 0 {
		pl.ExpiresAt = newExp
	}
	sealed := p.sealCredentials(*creds)
	_, _ = p.svc.Store.ApplyAccountMutation(ctx, accID, spi.AccountMutation{
		CredentialsSealed: &sealed, Payload: hostenv.MustMarshalJSON(pl),
	})
	return newAT, refreshTok
}

func (p *Plugin) proactiveRenewToken(ctx context.Context, accID, endpoint, accessTok, refreshTok string, pl *Payload, creds *Credentials) (string, string, *spi.AccountMutation, error) {
	if refreshTok == "" || (pl.ExpiresAt > 0 && pl.ExpiresAt-time.Now().UnixMilli() > qoderRenewalWindowMs) {
		return accessTok, refreshTok, nil, nil
	}
	newAT, newRT, newExp, err := p.renewDeviceToken(ctx, endpoint, accessTok, refreshTok)
	if err == nil && newAT != "" {
		at, rt := p.applyRenewedTokens(ctx, accID, newAT, newRT, newExp, pl, creds)
		return at, rt, nil, nil
	}
	if err != nil && strings.Contains(err.Error(), "QODER_REAUTH_REQUIRED") {
		reason := i18n.T("qoder.refreshTokenInvalid")
		mut := spi.AccountMutation{
			RequiresReauth: hostenv.BoolPtr(true), ReauthReason: &reason, QuotaError: &reason, TouchedRefreshed: true,
		}
		return accessTok, refreshTok, &mut, errors.New(reason)
	}
	return accessTok, refreshTok, nil, nil
}

func (p *Plugin) fetchUserStatusWithRenew(ctx context.Context, accID, endpoint, accessTok, refreshTok string, pl *Payload, creds *Credentials) (map[string]any, string, string, *spi.AccountMutation, error) {
	userStatus, err := p.fetchJSON(ctx, endpoint, qoderUserStatusPath, accessTok, true)
	if errors.Is(err, errQoderUnauthorized) && refreshTok != "" {
		newAT, newRT, newExp, rErr := p.renewDeviceToken(ctx, endpoint, accessTok, refreshTok)
		if rErr != nil {
			errStr := rErr.Error()
			if strings.Contains(errStr, "QODER_REAUTH_REQUIRED") {
				reason := i18n.T("qoder.authExpiredRelogin")
				mut := spi.AccountMutation{RequiresReauth: hostenv.BoolPtr(true), ReauthReason: &reason, QuotaError: &errStr, TouchedRefreshed: true}
				return nil, accessTok, refreshTok, &mut, rErr
			}
			mut := spi.AccountMutation{QuotaError: &errStr, TouchedRefreshed: true}
			return nil, accessTok, refreshTok, &mut, rErr
		}
		accessTok, refreshTok = p.applyRenewedTokens(ctx, accID, newAT, newRT, newExp, pl, creds)
		userStatus, err = p.fetchJSON(ctx, endpoint, qoderUserStatusPath, accessTok, true)
	}
	if err != nil {
		errStr := err.Error()
		if strings.Contains(errStr, "HTTP 429") && p.svc.Host != nil {
			p.svc.Host.RecordRateLimit(PlatformID, accID, 0, "qoder_429", true)
		}
		if errors.Is(err, errQoderUnauthorized) {
			reason := i18n.T("qoder.authExpiredRelogin")
			mut := spi.AccountMutation{RequiresReauth: hostenv.BoolPtr(true), ReauthReason: &reason, QuotaError: &errStr, TouchedRefreshed: true}
			return nil, accessTok, refreshTok, &mut, err
		}
		mut := spi.AccountMutation{QuotaError: &errStr, TouchedRefreshed: true}
		return nil, accessTok, refreshTok, &mut, err
	}
	return userStatus, accessTok, refreshTok, nil, nil
}

func (p *Plugin) buildRefreshMutation(accID string, spec channelSpec, pl *Payload, creds *Credentials, userStatus, userPlan, creditUsage map[string]any, accessTok, refreshTok string, usageErr error) (spi.AccountMutation, error) {
	info := hostenv.DeepCloneJSONMap(creds.UserInfoRaw)
	if info == nil {
		info = map[string]any{}
	}
	for k, v := range userStatus {
		info[k] = v
	}
	info["token"] = accessTok
	if refreshTok != "" {
		info["refreshToken"] = refreshTok
	}
	info["login_source"] = spec.Marker

	var idPtr, dnPtr *string
	if uid := hostenv.FirstString(info, "id", "user_id"); uid != "" {
		pl.UserID = uid
	}
	if em := hostenv.FirstString(info, "email"); em != "" {
		low := strings.ToLower(em)
		idPtr = &low
	}
	if nm := hostenv.FirstString(info, "name", "nickname"); nm != "" {
		pl.DisplayName = nm
		dnPtr = &nm
	}
	creds.UserInfoRaw = info
	if userPlan != nil {
		creds.UserPlanRaw = userPlan
	}
	if creditUsage != nil {
		creds.CreditUsageRaw = creditUsage
	}
	q := parseQoderQuota(info, userPlan, creditUsage, pl.PlanType)
	if q != nil && q.PlanTag != "" && q.PlanTag != "UNKNOWN" {
		pl.PlanType = q.PlanTag
	}
	qErr := ""
	var quotaRaw json.RawMessage
	if usageErr != nil {
		qErr = usageErr.Error()
		if strings.Contains(qErr, "HTTP 429") && p.svc.Host != nil {
			p.svc.Host.RecordRateLimit(PlatformID, accID, 0, "qoder_429", true)
		}
	} else {
		quotaRaw = hostenv.MustMarshalJSON(q)
		if p.svc.Host != nil {
			p.svc.Host.ClearAccountBackoff(PlatformID, accID)
		}
	}
	sealed := p.sealCredentials(*creds)
	return spi.AccountMutation{
		Identity: idPtr, DisplayName: dnPtr, Status: hostenv.StrPtr("active"),
		Payload: hostenv.MustMarshalJSON(pl), Quota: quotaRaw, QuotaError: &qErr,
		RequiresReauth: hostenv.BoolPtr(false), ReauthReason: hostenv.StrPtr(""),
		TouchedRefreshed: true, CredentialsSealed: &sealed,
	}, usageErr
}

func (p *Plugin) renewDeviceToken(ctx context.Context, endpoint, accessTok, refreshTok string) (string, string, int64, error) {
	body, _ := json.Marshal(map[string]string{"refresh_token": refreshTok})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(endpoint, "/")+qoderDeviceRefreshPath, bytes.NewReader(body))
	if err != nil {
		return "", "", 0, err
	}
	req.Header.Set("Authorization", "Bearer "+accessTok)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.svc.Host.HTTPClient().Do(req)
	if err != nil {
		return "", "", 0, err
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	_ = resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return "", "", 0, errors.New("QODER_REAUTH_REQUIRED")
	}
	if resp.StatusCode == http.StatusBadRequest {
		txt := string(raw)
		if strings.Contains(txt, "invalid refresh_token") || strings.Contains(txt, "invalid_grant") {
			return "", "", 0, errors.New("QODER_REAUTH_REQUIRED")
		}
		return "", "", 0, errors.New("QODER_RENEWAL_FAILED: HTTP 400")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", 0, fmt.Errorf("QODER_RENEWAL_FAILED: HTTP %d", resp.StatusCode)
	}
	var parsed struct {
		DeviceToken  string `json:"device_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresAt    string `json:"expires_at"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || strings.TrimSpace(parsed.DeviceToken) == "" {
		return "", "", 0, errors.New("QODER_RENEWAL_FAILED")
	}
	return strings.TrimSpace(parsed.DeviceToken), strings.TrimSpace(parsed.RefreshToken), parseQoderMillis(parsed.ExpiresAt), nil
}

func (p *Plugin) fetchJSON(ctx context.Context, endpoint, path, accessTok string, includeClientType bool) (map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(endpoint, "/")+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+accessTok)
	req.Header.Set("Accept", "application/json")
	if includeClientType {
		req.Header.Set("Cosy-ClientType", "0")
	}
	resp, err := p.svc.Host.HTTPClient().Do(req)
	if err != nil {
		return nil, err
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	_ = resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return nil, errQoderUnauthorized
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("Qoder OpenAPI (%s) HTTP %d", path, resp.StatusCode)
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, err
	}
	return obj, nil
}
