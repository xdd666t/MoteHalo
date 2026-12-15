package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"time"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/oauth"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/logging"
	"mote/backend/internal/feature/codex/proto"
)

type usageResponse struct {
	PlanType              string                    `json:"plan_type"`
	RateLimit             *rateLimitInfo            `json:"rate_limit"`
	CodeReviewRateLimit   *rateLimitInfo            `json:"code_review_rate_limit"`
	RateLimitResetCredits *proto.ResetCreditSummary `json:"rate_limit_reset_credits"`
}

type rateLimitInfo struct {
	PrimaryWindow   *windowInfo `json:"primary_window"`
	SecondaryWindow *windowInfo `json:"secondary_window"`
}

type windowInfo struct {
	UsedPercent        *float64 `json:"used_percent"`
	LimitWindowSeconds *int64   `json:"limit_window_seconds"`
	ResetAfterSeconds  *int64   `json:"reset_after_seconds"`
	ResetAt            *int64   `json:"reset_at"`
}

type usageFetchResult struct {
	quota      *Quota
	planType   string
	respUserID string
	statusCode int
	retryAfter time.Duration
}

type refreshFlowState struct {
	acc           spi.StoredAccount
	pl            Payload
	creds         Credentials
	credsDirty    bool
	officialUsing bool
}

func (p *Plugin) RefreshAccount(ctx context.Context, acc spi.StoredAccount, force bool) (spi.AccountMutation, error) {
	if p.svc.Proxy != nil {
		ctx = p.svc.Proxy.WithAccountProxy(ctx, PlatformID, acc.ID)
	}
	pl := proto.DecodePayload(acc)
	if pl.AuthMode == "apikey" {
		return spi.AccountMutation{}, nil
	}
	if synced, changed := p.syncAccountFromLocalAuthority(ctx, acc); changed {
		acc = synced
		pl = proto.DecodePayload(acc)
	}
	st := &refreshFlowState{
		acc:           acc,
		pl:            pl,
		creds:         p.openCredentials(acc),
		officialUsing: p.isUsedByRunningClient(acc, pl),
	}
	if mismatchMsg := proto.CheckCredentialIdentityMismatch(st.acc, st.pl, st.creds); mismatchMsg != "" {
		p.recordAuthError(ctx, st.acc, st.pl, mismatchMsg, true, false)
		return spi.AccountMutation{
			Payload:        hostenv.MustMarshalJSON(st.pl),
			QuotaError:     &mismatchMsg,
			RequiresReauth: hostenv.BoolPtr(true),
			ReauthReason:   &mismatchMsg,
		}, proto.IdentityMismatchError{Message: mismatchMsg}
	}
	if err := p.ensureFreshAccessTokenBeforeUsage(ctx, st); err != nil {
		return spi.AccountMutation{}, err
	}

	accountHeader := spi.NonEmptyOr(st.pl.AccountID, ExtractIdentity(st.creds.IDToken, st.creds.AccessToken).AccountID)
	res, err := p.fetchUsage(ctx, st.pl, st.creds.AccessToken, accountHeader)
	if errors.Is(err, proto.ErrDeviceRestricted) {
		return p.deviceRestrictedMutation(st), err
	}
	if err != nil && res.statusCode == http.StatusUnauthorized && st.creds.RefreshToken != "" {
		var retMut *spi.AccountMutation
		res, retMut, err = p.handleUnauthorizedUsageRetry(ctx, st, accountHeader)
		if retMut != nil {
			return *retMut, err
		}
		accountHeader = spi.NonEmptyOr(st.pl.AccountID, ExtractIdentity(st.creds.IDToken, st.creds.AccessToken).AccountID)
	}
	if errors.Is(err, proto.ErrDeviceRestricted) {
		return p.deviceRestrictedMutation(st), err
	}
	if err != nil {
		return p.handleUsageFetchFailure(ctx, st, res.statusCode, res.retryAfter, err), err
	}
	return p.finalizeRefreshedAccount(ctx, st, res.quota, res.planType, res.respUserID, accountHeader, force), nil
}

func (p *Plugin) ensureFreshAccessTokenBeforeUsage(ctx context.Context, st *refreshFlowState) error {
	if (st.creds.AccessToken != "" && !proto.IsJWTExpired(st.creds.AccessToken)) || st.creds.RefreshToken == "" || st.officialUsing {
		return nil
	}
	origCreds := st.creds
	refreshed, errCode, err := p.refreshToken(ctx, st.creds.RefreshToken, st.creds.IDToken, st.creds.AccessToken)
	if err == nil {
		st.creds.AccessToken, st.creds.RefreshToken, st.creds.IDToken = refreshed.AccessToken, refreshed.RefreshToken, refreshed.IDToken
		st.acc, st.pl, st.creds, _ = p.persistRotatedCredentialsIfCurrent(ctx, st.acc, origCreds, st.pl, st.creds, time.Now().Unix())
		p.writeBackLocalAuthIfMatchingAndIdle(ctx, st.acc, origCreds, st.pl, st.creds)
		st.credsDirty = true
		return nil
	}
	class, reauth, revoked, friendly := proto.ClassifyAuthError(errCode, err.Error())
	if class == proto.AuthErrReused {
		if synced, changed := p.syncAccountFromLocalAuthority(ctx, st.acc); changed {
			st.acc, st.pl, st.creds = synced, proto.DecodePayload(synced), p.openCredentials(synced)
			return nil
		}
	}
	canReuseAT := st.creds.AccessToken != "" && !proto.IsJWTExpired(st.creds.AccessToken) && class != proto.AuthErrRevoked
	if !canReuseAT && (reauth || class == proto.AuthErrReused || st.creds.AccessToken == "") {
		p.recordAuthError(ctx, st.acc, st.pl, logging.RedactSecrets(friendly), reauth, revoked)
		return err
	}
	return nil
}

func (p *Plugin) handleUnauthorizedUsageRetry(
	ctx context.Context,
	st *refreshFlowState,
	accountHeader string,
) (usageFetchResult, *spi.AccountMutation, error) {
	if synced, changed := p.syncAccountFromLocalAuthority(ctx, st.acc); changed {
		st.acc, st.pl, st.creds = synced, proto.DecodePayload(synced), p.openCredentials(synced)
		res, err := p.fetchUsage(ctx, st.pl, st.creds.AccessToken, accountHeader)
		if err == nil || res.statusCode != http.StatusUnauthorized {
			return res, nil, err
		}
	}
	if st.officialUsing {
		msg := "官方 Codex 客户端正在使用该账号且令牌暂未续期 (HTTP 401)，请等待官方客户端自动刷新后再试"
		mut := spi.AccountMutation{QuotaError: &msg, TouchedRefreshed: true}
		return usageFetchResult{statusCode: http.StatusUnauthorized}, &mut, errors.New(msg)
	}
	origCreds := st.creds
	refreshed, errCode, refErr := p.refreshToken(ctx, st.creds.RefreshToken, st.creds.IDToken, st.creds.AccessToken)
	if refErr != nil {
		return p.handleUnauthorizedRefreshError(ctx, st, errCode, refErr)
	}
	st.creds.AccessToken, st.creds.RefreshToken, st.creds.IDToken = refreshed.AccessToken, refreshed.RefreshToken, refreshed.IDToken
	st.acc, st.pl, st.creds, _ = p.persistRotatedCredentialsIfCurrent(ctx, st.acc, origCreds, st.pl, st.creds, time.Now().Unix())
	p.writeBackLocalAuthIfMatchingAndIdle(ctx, st.acc, origCreds, st.pl, st.creds)
	st.credsDirty = true
	nextHeader := spi.NonEmptyOr(st.pl.AccountID, ExtractIdentity(st.creds.IDToken, st.creds.AccessToken).AccountID)
	res, err := p.fetchUsage(ctx, st.pl, st.creds.AccessToken, nextHeader)
	return res, nil, err
}

func (p *Plugin) handleUnauthorizedRefreshError(
	ctx context.Context,
	st *refreshFlowState,
	errCode string,
	refErr error,
) (usageFetchResult, *spi.AccountMutation, error) {
	class, reauth, revoked, friendly := proto.ClassifyAuthError(errCode, refErr.Error())
	if class == proto.AuthErrReused {
		if synced, changed := p.syncAccountFromLocalAuthority(ctx, st.acc); changed {
			st.acc, st.pl, st.creds = synced, proto.DecodePayload(synced), p.openCredentials(synced)
			header := spi.NonEmptyOr(st.pl.AccountID, ExtractIdentity(st.creds.IDToken, st.creds.AccessToken).AccountID)
			res, err := p.fetchUsage(ctx, st.pl, st.creds.AccessToken, header)
			return res, nil, err
		}
	}
	p.recordAuthError(ctx, st.acc, st.pl, logging.RedactSecrets(friendly), reauth, revoked)
	empty := spi.AccountMutation{}
	return usageFetchResult{}, &empty, refErr
}

func (p *Plugin) deviceRestrictedMutation(st *refreshFlowState) spi.AccountMutation {
	st.pl.DeviceRestricted = true
	st.pl.DeviceRestrictedReason = codexDeviceLimitMsg
	mut := spi.AccountMutation{Payload: hostenv.MustMarshalJSON(st.pl), QuotaError: hostenv.StrPtr(codexDeviceLimitMsg)}
	if st.credsDirty {
		sealed := p.sealCredentials(st.creds)
		mut.CredentialsSealed = &sealed
	}
	return mut
}

func (p *Plugin) handleUsageFetchFailure(ctx context.Context, st *refreshFlowState, statusCode int, retryAfter time.Duration, err error) spi.AccountMutation {
	if statusCode == http.StatusTooManyRequests && p.svc.Host != nil {
		p.svc.Host.RecordRateLimit(PlatformID, st.acc.ID, retryAfter, "codex_429", true)
	}
	_, reauth, revoked, friendly := proto.ClassifyAuthError("", err.Error())
	if errors.Is(err, proto.ErrIdentityMismatch) {
		reauth = true
	}
	if revoked {
		st.pl.TokenRevoked = true
	}
	redacted := logging.RedactSecrets(friendly)
	p.recordAuthError(ctx, st.acc, st.pl, redacted, reauth, revoked)
	mut := spi.AccountMutation{Payload: hostenv.MustMarshalJSON(st.pl), QuotaError: hostenv.StrPtr(redacted)}
	if reauth {
		mut.RequiresReauth = hostenv.BoolPtr(true)
		mut.ReauthReason = hostenv.StrPtr(redacted)
	}
	if st.credsDirty {
		sealed := p.sealCredentials(st.creds)
		mut.CredentialsSealed = &sealed
	}
	return mut
}

func (p *Plugin) finalizeRefreshedAccount(ctx context.Context, st *refreshFlowState, quota *Quota, planType, respUserID, accountHeader string, force bool) spi.AccountMutation {
	nowMs := time.Now().UnixMilli()
	tokenIdent := ExtractIdentity(st.creds.IDToken, st.creds.AccessToken)
	var meta accountCheckMeta
	isAutoVerify := spi.IsAutoVerifyRefresh(ctx)
	shouldCheck := !isAutoVerify && (st.pl.PlanType == "" || st.pl.SubscriptionActiveUntil == "" || force || (nowMs-st.pl.LastAccountCheckAt >= codexAccountCheckTTL.Milliseconds()))
	if isAutoVerify && st.pl.PlanType == "" {
		shouldCheck = true
	}
	if shouldCheck {
		meta = p.fetchAccountCheck(ctx, st.creds.AccessToken, accountHeader, st.pl.OrganizationID)
		if !meta.FreeWithoutActiveSub {
			subAccID := spi.NonEmptyOr(meta.AccountID, accountHeader)
			sub := p.fetchSubscriptions(ctx, st.creds.AccessToken, subAccID)
			meta.SubscriptionActiveUntil = spi.NonEmptyOr(sub.SubscriptionActiveUntil, meta.SubscriptionActiveUntil)
			meta.PlanType = spi.NonEmptyOr(meta.PlanType, sub.PlanType)
		}
		st.pl.LastAccountCheckAt = nowMs
	}
	if p.svc.Host != nil {
		p.svc.Host.ClearAccountBackoff(PlatformID, st.acc.ID)
	}
	st.pl.AccountID = spi.NonEmptyOr(st.pl.AccountID, spi.NonEmptyOr(meta.AccountID, tokenIdent.AccountID))
	if proto.IsCanonicalChatGPTUserID(tokenIdent.UserID) {
		st.pl.UserID = tokenIdent.UserID
	} else if proto.IsCanonicalChatGPTUserID(respUserID) {
		st.pl.UserID = respUserID
	} else {
		st.pl.UserID = spi.NonEmptyOr(tokenIdent.UserID, st.pl.UserID)
	}
	st.pl.OrganizationID = spi.NonEmptyOr(tokenIdent.OrganizationID, st.pl.OrganizationID)
	st.pl.PlanType = spi.NonEmptyOr(spi.NonEmptyOr(strings.TrimSpace(planType), meta.PlanType), st.pl.PlanType)
	if meta.FreeWithoutActiveSub {
		st.pl.SubscriptionActiveUntil = ""
	} else {
		st.pl.SubscriptionActiveUntil = spi.NonEmptyOr(meta.SubscriptionActiveUntil, spi.NonEmptyOr(st.pl.SubscriptionActiveUntil, tokenIdent.SubscriptionActiveUntil))
	}
	st.pl.AccountName = spi.NonEmptyOr(meta.AccountName, st.pl.AccountName)
	st.pl.AccountStructure = spi.NonEmptyOr(meta.AccountStructure, st.pl.AccountStructure)
	st.pl.TokenRevoked = false
	st.pl.DeviceRestricted = false
	st.pl.DeviceRestrictedReason = ""

	mut := spi.AccountMutation{
		Payload: hostenv.MustMarshalJSON(st.pl), Quota: hostenv.MustMarshalJSON(quota),
		QuotaError: hostenv.StrPtr(""), RequiresReauth: hostenv.BoolPtr(false),
		ReauthReason: hostenv.StrPtr(""), TouchedRefreshed: true,
	}
	if st.credsDirty {
		sealed := p.sealCredentials(st.creds)
		mut.CredentialsSealed = &sealed
	}
	return mut
}

func (p *Plugin) recordAuthError(ctx context.Context, acc spi.StoredAccount, pl Payload, msg string, reauth, revoked bool) {
	if p.svc.Store == nil {
		return
	}
	if revoked {
		pl.TokenRevoked = true
	}
	mut := spi.AccountMutation{QuotaError: &msg, Payload: hostenv.MustMarshalJSON(pl)}
	if reauth {
		mut.RequiresReauth = hostenv.BoolPtr(true)
		mut.ReauthReason = &msg
	}
	_, _ = p.svc.Store.ApplyAccountMutation(ctx, acc.ID, mut)
}

func (p *Plugin) isUsedByRunningClient(acc spi.StoredAccount, pl Payload) bool {
	if p.svc.Host == nil || !p.svc.Host.Launcher().IsAnyMatchingRunning(proto.ProcessNames(), proto.MacAppPathFilters()) {
		return false
	}
	raw, err := p.readLocalAuthRaw()
	if err != nil {
		return false
	}
	return proto.RawMatchesAccount(raw, acc, pl, p.openCredentials(acc))
}

func (p *Plugin) fetchUsage(ctx context.Context, pl Payload, accessToken, chatgptAccountID string) (usageFetchResult, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.UsageURL, nil)
	if err != nil {
		return usageFetchResult{}, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")
	p.applyAuthHeaders(ctx, req)
	if chatgptAccountID != "" {
		req.Header.Set("ChatGPT-Account-Id", chatgptAccountID)
	}
	resp, err := p.svc.Host.HTTPClient().Do(req)
	if err != nil {
		return usageFetchResult{}, fmt.Errorf("查询 Codex 配额网络失败: %w", err)
	}
	defer resp.Body.Close()
	retryAfter := hostenv.ParseRetryAfterDuration(resp.Header)
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if proto.IsDeviceLimitMessage(body) {
			return usageFetchResult{statusCode: resp.StatusCode, retryAfter: retryAfter}, proto.ErrDeviceRestricted
		}
		if code := oauth.ExtractJSONErrorCode(body); code != "" {
			return usageFetchResult{statusCode: resp.StatusCode, retryAfter: retryAfter}, fmt.Errorf("Codex 配额接口返回 HTTP %d (%s)", resp.StatusCode, code)
		}
		return usageFetchResult{statusCode: resp.StatusCode, retryAfter: retryAfter}, fmt.Errorf("Codex 配额接口返回 HTTP %d", resp.StatusCode)
	}
	var respUID string
	var rawMap map[string]any
	if json.Unmarshal(body, &rawMap) == nil {
		if respAccID := hostenv.FirstString(rawMap, "account_id"); respAccID != "" && pl.AccountID != "" && !strings.EqualFold(respAccID, pl.AccountID) {
			return usageFetchResult{statusCode: resp.StatusCode}, proto.IdentityMismatchError{Message: "Codex 配额响应 account_id 与目标账号不匹配，请重新 OAuth 授权"}
		}
		respUID = hostenv.FirstString(rawMap, "user_id")
		if proto.UserIDsConflict(respUID, pl.UserID) {
			return usageFetchResult{statusCode: resp.StatusCode}, proto.IdentityMismatchError{Message: "Codex 配额响应 user_id 与目标账号不匹配，请重新 OAuth 授权"}
		}
	}
	var ur usageResponse
	if err = json.Unmarshal(body, &ur); err != nil {
		return usageFetchResult{statusCode: resp.StatusCode}, fmt.Errorf("解析 Codex 配额响应失败: %w", err)
	}
	return usageFetchResult{
		quota:      normalizeQuota(&ur),
		planType:   ur.PlanType,
		respUserID: respUID,
		statusCode: resp.StatusCode,
	}, nil
}

func normalizeQuota(ur *usageResponse) *Quota {
	q := &Quota{HourlyPercentage: 100, WeeklyPercentage: 100, UpdatedAt: time.Now().UnixMilli()}
	if ur == nil {
		return q
	}
	if credits := ur.RateLimitResetCredits; credits != nil {
		q.ResetCreditsAvailable, q.ResetCredits = credits.Available()
	}
	if ur.CodeReviewRateLimit != nil && ur.CodeReviewRateLimit.PrimaryWindow != nil {
		if pct, ok := remainingPct(ur.CodeReviewRateLimit.PrimaryWindow); ok {
			q.CodeReviewPresent = true
			q.CodeReviewPercentage = pct
		}
	}
	if ur.RateLimit == nil {
		return q
	}
	if w := ur.RateLimit.PrimaryWindow; w != nil {
		if pct, ok := remainingPct(w); ok {
			q.HourlyPresent, q.HourlyPercentage = true, pct
			q.HourlyResetAt, q.HourlyWindowMinutes = resetAtMs(w), windowMins(w)
		}
	}
	if w := ur.RateLimit.SecondaryWindow; w != nil {
		if pct, ok := remainingPct(w); ok {
			q.WeeklyPresent, q.WeeklyPercentage = true, pct
			q.WeeklyUsedPercent = math.Min(100, *w.UsedPercent)
			q.WeeklyResetAt, q.WeeklyWindowMinutes = resetAtMs(w), windowMins(w)
		}
	}
	return q
}

func remainingPct(w *windowInfo) (int, bool) {
	if w == nil || w.UsedPercent == nil || math.IsNaN(*w.UsedPercent) || math.IsInf(*w.UsedPercent, 0) || *w.UsedPercent < 0 {
		return 0, false
	}
	if *w.UsedPercent == 0 {
		return 100, true
	}
	if *w.UsedPercent >= 100 {
		return 0, true
	}
	return hostenv.ClampQuotaInt(int(math.Ceil(100.0 - *w.UsedPercent))), true
}

func windowMins(w *windowInfo) int64 {
	if w == nil || w.LimitWindowSeconds == nil || *w.LimitWindowSeconds <= 0 {
		return 0
	}
	return (*w.LimitWindowSeconds + 59) / 60
}

func resetAtMs(w *windowInfo) int64 {
	if w == nil {
		return 0
	}
	if w.ResetAt != nil && *w.ResetAt > 0 {
		if *w.ResetAt < 100_000_000_000 {
			return *w.ResetAt * 1000
		}
		return *w.ResetAt
	}
	if w.ResetAfterSeconds != nil && *w.ResetAfterSeconds >= 0 {
		return (time.Now().Unix() + *w.ResetAfterSeconds) * 1000
	}
	return 0
}
