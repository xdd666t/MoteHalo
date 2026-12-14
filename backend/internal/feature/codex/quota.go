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
)

var errDeviceRestricted = errors.New(codexDeviceLimitMsg)

type usageResponse struct {
	PlanType              string              `json:"plan_type"`
	RateLimit             *rateLimitInfo      `json:"rate_limit"`
	CodeReviewRateLimit   *rateLimitInfo      `json:"code_review_rate_limit"`
	RateLimitResetCredits *resetCreditSummary `json:"rate_limit_reset_credits"`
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

func isDeviceLimitMessage(body []byte) bool {
	low := strings.ToLower(string(body))
	return strings.Contains(low, "device limit") || strings.Contains(low, "maximum number of devices") || strings.Contains(low, "too many devices")
}

func (p *Plugin) RefreshAccount(ctx context.Context, acc spi.StoredAccount, force bool) (spi.AccountMutation, error) {
	if p.svc.Proxy != nil {
		ctx = p.svc.Proxy.WithAccountProxy(ctx, PlatformID, acc.ID)
	}
	pl := decodePayload(acc)
	if pl.AuthMode == "apikey" {
		return spi.AccountMutation{}, nil
	}
	if synced, changed := p.syncAccountFromLocalAuthority(ctx, acc); changed {
		acc = synced
		pl = decodePayload(acc)
	}
	officialUsing := p.isUsedByRunningClient(acc, pl)
	creds := p.openCredentials(acc)
	credsDirty := false

	if (creds.AccessToken == "" || isJWTExpired(creds.AccessToken)) && creds.RefreshToken != "" && !officialUsing {
		origCreds := creds
		refreshed, errCode, err := p.refreshToken(ctx, creds.RefreshToken, creds.IDToken, creds.AccessToken)
		if err != nil {
			class, reauth, revoked, friendly := classifyAuthError(errCode, err.Error())
			if class == authErrReused {
				if synced, changed := p.syncAccountFromLocalAuthority(ctx, acc); changed {
					acc = synced
					pl = decodePayload(acc)
					creds = p.openCredentials(acc)
					err = nil
				}
			}
			if err != nil {
				canReuseAT := creds.AccessToken != "" && !isJWTExpired(creds.AccessToken) && class != authErrRevoked
				if !canReuseAT && (reauth || class == authErrReused || creds.AccessToken == "") {
					p.recordAuthError(ctx, acc, pl, logging.RedactSecrets(friendly), reauth, revoked)
					return spi.AccountMutation{}, err
				}
			}
		} else {
			creds.AccessToken, creds.RefreshToken, creds.IDToken = refreshed.AccessToken, refreshed.RefreshToken, refreshed.IDToken
			acc, pl, creds, _ = p.persistRotatedCredentialsIfCurrent(ctx, acc, origCreds, pl, creds, time.Now().Unix())
			p.writeBackLocalAuthIfMatchingAndIdle(ctx, acc, origCreds, pl, creds)
			credsDirty = true
		}
	}

	accountHeader := spi.NonEmptyOr(pl.AccountID, ExtractIdentity(creds.IDToken, creds.AccessToken).AccountID)
	quota, planType, statusCode, retryAfter, err := p.fetchUsage(ctx, pl, creds.AccessToken, accountHeader)
	if errors.Is(err, errDeviceRestricted) {
		pl.DeviceRestricted = true
		pl.DeviceRestrictedReason = codexDeviceLimitMsg
		mut := spi.AccountMutation{Payload: hostenv.MustMarshalJSON(pl), QuotaError: hostenv.StrPtr(codexDeviceLimitMsg)}
		if credsDirty {
			sealed := p.sealCredentials(creds)
			mut.CredentialsSealed = &sealed
		}
		return mut, err
	}
	if err != nil && statusCode == http.StatusUnauthorized && creds.RefreshToken != "" {
		if synced, changed := p.syncAccountFromLocalAuthority(ctx, acc); changed {
			acc = synced
			pl = decodePayload(acc)
			creds = p.openCredentials(acc)
			quota, planType, statusCode, retryAfter, err = p.fetchUsage(ctx, pl, creds.AccessToken, accountHeader)
		}
		if err != nil && statusCode == http.StatusUnauthorized && !officialUsing {
			origCreds := creds
			refreshed, errCode, refErr := p.refreshToken(ctx, creds.RefreshToken, creds.IDToken, creds.AccessToken)
			if refErr != nil {
				class, reauth, revoked, friendly := classifyAuthError(errCode, refErr.Error())
				if class == authErrReused {
					if synced, changed := p.syncAccountFromLocalAuthority(ctx, acc); changed {
						acc = synced
						pl = decodePayload(acc)
						creds = p.openCredentials(acc)
						accountHeader = spi.NonEmptyOr(pl.AccountID, ExtractIdentity(creds.IDToken, creds.AccessToken).AccountID)
						quota, planType, statusCode, retryAfter, err = p.fetchUsage(ctx, pl, creds.AccessToken, accountHeader)
						refErr = nil
					}
				}
				if refErr != nil {
					p.recordAuthError(ctx, acc, pl, logging.RedactSecrets(friendly), reauth, revoked)
					return spi.AccountMutation{}, refErr
				}
			} else {
				creds.AccessToken, creds.RefreshToken, creds.IDToken = refreshed.AccessToken, refreshed.RefreshToken, refreshed.IDToken
				acc, pl, creds, _ = p.persistRotatedCredentialsIfCurrent(ctx, acc, origCreds, pl, creds, time.Now().Unix())
				p.writeBackLocalAuthIfMatchingAndIdle(ctx, acc, origCreds, pl, creds)
				credsDirty = true
				accountHeader = spi.NonEmptyOr(pl.AccountID, ExtractIdentity(creds.IDToken, creds.AccessToken).AccountID)
				quota, planType, statusCode, retryAfter, err = p.fetchUsage(ctx, pl, creds.AccessToken, accountHeader)
			}
		} else if err != nil && statusCode == http.StatusUnauthorized && officialUsing {
			msg := "官方 Codex 客户端正在使用该账号且令牌暂未续期 (HTTP 401)，请等待官方客户端自动刷新后再试"
			return spi.AccountMutation{QuotaError: &msg, TouchedRefreshed: true}, errors.New(msg)
		}
	}

	if errors.Is(err, errDeviceRestricted) {
		pl.DeviceRestricted = true
		pl.DeviceRestrictedReason = codexDeviceLimitMsg
		mut := spi.AccountMutation{Payload: hostenv.MustMarshalJSON(pl), QuotaError: hostenv.StrPtr(codexDeviceLimitMsg)}
		if credsDirty {
			sealed := p.sealCredentials(creds)
			mut.CredentialsSealed = &sealed
		}
		return mut, err
	}
	if err != nil {
		if statusCode == http.StatusTooManyRequests && p.svc.Host != nil {
			p.svc.Host.RecordRateLimit(PlatformID, acc.ID, retryAfter, "codex_429", true)
		}
		_, reauth, revoked, friendly := classifyAuthError("", err.Error())
		if statusCode == http.StatusUnauthorized && !reauth && creds.RefreshToken == "" {
			reauth = true
		}
		p.recordAuthError(ctx, acc, pl, logging.RedactSecrets(friendly), reauth, revoked)
		mut := spi.AccountMutation{Payload: hostenv.MustMarshalJSON(pl), QuotaError: hostenv.StrPtr(logging.RedactSecrets(friendly))}
		if credsDirty {
			sealed := p.sealCredentials(creds)
			mut.CredentialsSealed = &sealed
		}
		return mut, err
	}

	nowMs := time.Now().UnixMilli()
	tokenIdent := ExtractIdentity(creds.IDToken, creds.AccessToken)
	var meta accountCheckMeta
	isAutoVerify := spi.IsAutoVerifyRefresh(ctx)
	shouldCheck := !isAutoVerify && (pl.PlanType == "" || pl.SubscriptionActiveUntil == "" || force || (nowMs-pl.LastAccountCheckAt >= codexAccountCheckTTL.Milliseconds()))
	if isAutoVerify && pl.PlanType == "" {
		shouldCheck = true
	}
	if shouldCheck {
		meta = p.fetchAccountCheck(ctx, creds.AccessToken, accountHeader, pl.OrganizationID)
		if !meta.FreeWithoutActiveSub {
			subAccID := spi.NonEmptyOr(meta.AccountID, accountHeader)
			sub := p.fetchSubscriptions(ctx, creds.AccessToken, subAccID)
			// 优先采用工作区 subscriptions 真实到期时间；失败时回退 accounts/check 权益到期时间
			meta.SubscriptionActiveUntil = spi.NonEmptyOr(sub.SubscriptionActiveUntil, meta.SubscriptionActiveUntil)
			meta.PlanType = spi.NonEmptyOr(meta.PlanType, sub.PlanType)
		}
		pl.LastAccountCheckAt = nowMs
	}
	if p.svc.Host != nil {
		p.svc.Host.ClearAccountBackoff(PlatformID, acc.ID)
	}
	pl.AccountID = spi.NonEmptyOr(pl.AccountID, spi.NonEmptyOr(meta.AccountID, tokenIdent.AccountID))
	pl.UserID = spi.NonEmptyOr(tokenIdent.UserID, pl.UserID)
	pl.OrganizationID = spi.NonEmptyOr(tokenIdent.OrganizationID, pl.OrganizationID)
	pl.PlanType = spi.NonEmptyOr(spi.NonEmptyOr(strings.TrimSpace(planType), meta.PlanType), pl.PlanType)
	if meta.FreeWithoutActiveSub {
		pl.SubscriptionActiveUntil = ""
	} else {
		pl.SubscriptionActiveUntil = spi.NonEmptyOr(meta.SubscriptionActiveUntil, spi.NonEmptyOr(pl.SubscriptionActiveUntil, tokenIdent.SubscriptionActiveUntil))
	}
	pl.AccountName = spi.NonEmptyOr(meta.AccountName, pl.AccountName)
	pl.AccountStructure = spi.NonEmptyOr(meta.AccountStructure, pl.AccountStructure)
	pl.TokenRevoked = false
	pl.DeviceRestricted = false
	pl.DeviceRestrictedReason = ""

	mut := spi.AccountMutation{
		Payload:          hostenv.MustMarshalJSON(pl),
		Quota:            hostenv.MustMarshalJSON(quota),
		QuotaError:       hostenv.StrPtr(""),
		RequiresReauth:   hostenv.BoolPtr(false),
		ReauthReason:     hostenv.StrPtr(""),
		TouchedRefreshed: true,
	}
	if credsDirty {
		sealed := p.sealCredentials(creds)
		mut.CredentialsSealed = &sealed
	}
	return mut, nil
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
	if p.svc.Host == nil || !p.svc.Host.Launcher().IsAnyMatchingRunning(codexProcessNames(), codexMacAppPathFilters()) {
		return false
	}
	raw, err := p.readLocalAuthRaw()
	if err != nil {
		return false
	}
	return rawMatchesAccount(raw, acc, pl, p.openCredentials(acc))
}

func (p *Plugin) fetchUsage(ctx context.Context, pl Payload, accessToken, chatgptAccountID string) (*Quota, string, int, time.Duration, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.UsageURL, nil)
	if err != nil {
		return nil, "", 0, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")
	p.applyAuthHeaders(ctx, req)
	if chatgptAccountID != "" {
		req.Header.Set("ChatGPT-Account-Id", chatgptAccountID)
	}
	resp, err := p.svc.Host.HTTPClient().Do(req)
	if err != nil {
		return nil, "", 0, 0, fmt.Errorf("查询 Codex 配额网络失败: %w", err)
	}
	defer resp.Body.Close()
	retryAfter := hostenv.ParseRetryAfterDuration(resp.Header)
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if isDeviceLimitMessage(body) {
			return nil, "", resp.StatusCode, retryAfter, errDeviceRestricted
		}
		if code := oauth.ExtractJSONErrorCode(body); code != "" {
			return nil, "", resp.StatusCode, retryAfter, fmt.Errorf("Codex 配额接口返回 HTTP %d (%s)", resp.StatusCode, code)
		}
		return nil, "", resp.StatusCode, retryAfter, fmt.Errorf("Codex 配额接口返回 HTTP %d", resp.StatusCode)
	}
	var rawMap map[string]any
	if json.Unmarshal(body, &rawMap) == nil {
		if respAccID := hostenv.FirstString(rawMap, "account_id"); respAccID != "" && pl.AccountID != "" && !strings.EqualFold(respAccID, pl.AccountID) {
			return nil, "", resp.StatusCode, 0, errors.New("Codex 配额响应 account_id 与目标账号不匹配")
		}
		if respUID := hostenv.FirstString(rawMap, "user_id"); respUID != "" && pl.UserID != "" && !strings.EqualFold(respUID, pl.UserID) {
			return nil, "", resp.StatusCode, 0, errors.New("Codex 配额响应 user_id 与目标账号不匹配")
		}
	}
	var ur usageResponse
	if err = json.Unmarshal(body, &ur); err != nil {
		return nil, "", resp.StatusCode, 0, fmt.Errorf("解析 Codex 配额响应失败: %w", err)
	}
	return normalizeQuota(&ur), ur.PlanType, resp.StatusCode, 0, nil
}

func normalizeQuota(ur *usageResponse) *Quota {
	q := &Quota{HourlyPercentage: 100, WeeklyPercentage: 100, UpdatedAt: time.Now().UnixMilli()}
	if ur == nil {
		return q
	}
	if credits := ur.RateLimitResetCredits; credits != nil {
		q.ResetCreditsAvailable, q.ResetCredits = credits.available()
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
			q.HourlyPresent = true
			q.HourlyPercentage = pct
			q.HourlyResetAt = resetAtMs(w)
			q.HourlyWindowMinutes = windowMins(w)
		}
	}
	if w := ur.RateLimit.SecondaryWindow; w != nil {
		if pct, ok := remainingPct(w); ok {
			q.WeeklyPresent = true
			q.WeeklyPercentage = pct
			q.WeeklyUsedPercent = math.Min(100, *w.UsedPercent)
			q.WeeklyResetAt = resetAtMs(w)
			q.WeeklyWindowMinutes = windowMins(w)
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
