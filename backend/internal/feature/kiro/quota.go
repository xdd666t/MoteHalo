package kiro

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
)

// parseProfileARNRegion 从 arn:<partition>:<service>:<region>:... 提取 AWS Region。
func parseProfileARNRegion(profileARN string) string {
	parts := strings.Split(strings.TrimSpace(profileARN), ":")
	if len(parts) < 4 || !strings.EqualFold(strings.TrimSpace(parts[0]), "arn") {
		return ""
	}
	region := strings.TrimSpace(parts[3])
	if region == "" {
		return ""
	}
	return normalizeRegion(region)
}

func (p *Plugin) mgmtURL(region, profileARN string) string {
	base := strings.TrimRight(p.MgmtBaseURL, "/")
	if base == "" {
		effectiveRegion := spi.NonEmptyOr(parseProfileARNRegion(profileARN), normalizeRegion(region))
		base = fmt.Sprintf("https://management.%s.kiro.dev", effectiveRegion)
	}
	u, _ := url.Parse(base + "/Get-Usage-Limits")
	q := u.Query()
	q.Set("origin", "AI_EDITOR")
	q.Set("isEmailRequired", "true")
	if strings.TrimSpace(profileARN) != "" {
		q.Set("profileArn", strings.TrimSpace(profileARN))
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func usageTokenTypeHeader(authMethod string) string {
	switch strings.TrimSpace(authMethod) {
	case "IdC":
		return "SSO_OIDC"
	case "external_idp":
		return "EXTERNAL_IDP"
	case "machine_token":
		return "KIRO_MACHINE_TOKEN"
	case "api_key":
		return "API_KEY"
	default:
		return ""
	}
}

func (p *Plugin) RefreshAccount(ctx context.Context, acc spi.StoredAccount, _ bool) (spi.AccountMutation, error) {
	if p.svc.Proxy != nil {
		ctx = p.svc.Proxy.WithAccountProxy(ctx, PlatformID, acc.ID)
	}
	pl := decodePayload(acc)
	creds := p.openCredentials(acc)
	accessTok := strings.TrimSpace(creds.AccessToken)
	refreshTok := strings.TrimSpace(creds.RefreshToken)
	clientSecret := strings.TrimSpace(creds.ClientSecret)

	credsChanged := false
	didRefresh := false
	if refreshTok != "" && (accessTok == "" || pl.ExpiresAt <= 0 || pl.ExpiresAt-time.Now().UnixMilli() <= 5*60*1000) {
		newAT, newRT, newExp, permAuth, refErr := p.refreshTokenByChannel(ctx, pl, creds, refreshTok, clientSecret)
		if refErr != nil {
			errStr := refErr.Error()
			mut := spi.AccountMutation{QuotaError: &errStr, TouchedRefreshed: true}
			if permAuth {
				mut.RequiresReauth = hostenv.BoolPtr(true)
				mut.ReauthReason = &errStr
			}
			return mut, refErr
		}
		didRefresh = true
		if newAT != "" {
			accessTok, creds.AccessToken = newAT, newAT
		}
		if newRT != "" {
			refreshTok, creds.RefreshToken = newRT, newRT
		}
		if newExp > 0 {
			pl.ExpiresAt = newExp
		}
		sealed := p.sealCredentials(creds)
		_, _ = p.svc.Store.ApplyAccountMutation(ctx, acc.ID, spi.AccountMutation{
			CredentialsSealed: &sealed, Payload: hostenv.MustMarshalJSON(pl),
		})
	}

	if accessTok == "" {
		return spi.AccountMutation{TouchedRefreshed: true}, errors.New("Kiro 账号缺少 accessToken")
	}

	profileARN := spi.NonEmptyOr(
		hostenv.FirstString(creds.ProfileRaw, "arn", "profileArn"),
		hostenv.FirstString(creds.AuthRaw, "profileArn", "profile_arn", "arn"),
	)
	fetchUsage := func(tok string) (int, []byte, error) {
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, p.mgmtURL(pl.IDCRegion, profileARN), nil)
		if reqErr != nil {
			return 0, nil, reqErr
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Accept", "application/json")
		if tt := usageTokenTypeHeader(pl.AuthMethod); tt != "" {
			req.Header.Set("TokenType", tt)
		}
		resp, doErr := p.svc.Host.HTTPClient().Do(req)
		if doErr != nil {
			return 0, nil, doErr
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		_ = resp.Body.Close()
		return resp.StatusCode, body, nil
	}

	statusCode, raw, err := fetchUsage(accessTok)
	if err != nil {
		errStr := err.Error()
		return spi.AccountMutation{QuotaError: &errStr, TouchedRefreshed: true}, err
	}

	if statusCode == http.StatusUnauthorized && refreshTok != "" && !didRefresh {
		newAT, newRT, newExp, permAuth, refErr := p.refreshTokenByChannel(ctx, pl, creds, refreshTok, clientSecret)
		if refErr != nil {
			errStr := refErr.Error()
			mut := spi.AccountMutation{QuotaError: &errStr, TouchedRefreshed: true}
			if permAuth {
				mut.RequiresReauth = hostenv.BoolPtr(true)
				mut.ReauthReason = &errStr
			}
			return mut, refErr
		}
		if newAT != "" {
			accessTok, creds.AccessToken = newAT, newAT
		}
		if newRT != "" {
			creds.RefreshToken = newRT
		}
		if newExp > 0 {
			pl.ExpiresAt = newExp
		}
		sealed := p.sealCredentials(creds)
		_, _ = p.svc.Store.ApplyAccountMutation(ctx, acc.ID, spi.AccountMutation{
			CredentialsSealed: &sealed, Payload: hostenv.MustMarshalJSON(pl),
		})
		statusCode, raw, err = fetchUsage(accessTok)
		if err != nil {
			errStr := err.Error()
			return spi.AccountMutation{QuotaError: &errStr, TouchedRefreshed: true}, err
		}
	}

	if statusCode == http.StatusForbidden {
		var errDoc map[string]any
		_ = json.Unmarshal(raw, &errDoc)
		structuredReason := hostenv.FirstString(errDoc, "reason", "errorCode", "code")
		bodyStr := string(raw)
		if strings.EqualFold(structuredReason, "TemporarilySuspended") || strings.EqualFold(structuredReason, "TEMPORARILY_SUSPENDED") ||
			strings.Contains(bodyStr, "TemporarilySuspended") || strings.Contains(strings.ToLower(bodyStr), "suspended") || strings.Contains(strings.ToLower(bodyStr), "banned") {
			reason := "账号已被官方封禁/暂停 (TemporarilySuspended)"
			pl.StatusReason = reason
			return spi.AccountMutation{
				Status: hostenv.StrPtr("banned"), Payload: hostenv.MustMarshalJSON(pl), QuotaError: &reason, TouchedRefreshed: true,
			}, errors.New(reason)
		}
	}
	if statusCode == http.StatusUnauthorized {
		reason := "Kiro 授权已过期 (HTTP 401)"
		return spi.AccountMutation{
			RequiresReauth: hostenv.BoolPtr(true), ReauthReason: &reason, QuotaError: &reason, TouchedRefreshed: true,
		}, errors.New(reason)
	}
	if statusCode < 200 || statusCode >= 300 {
		if statusCode == http.StatusTooManyRequests && p.svc.Host != nil {
			p.svc.Host.RecordRateLimit(PlatformID, acc.ID, 0, "kiro_429", true)
		}
		msg := fmt.Sprintf("Kiro Get-Usage-Limits 失败 (HTTP %d)", statusCode)
		return spi.AccountMutation{QuotaError: &msg, TouchedRefreshed: true}, errors.New(msg)
	}
	if p.svc.Host != nil {
		p.svc.Host.ClearAccountBackoff(PlatformID, acc.ID)
	}

	var usageObj map[string]any
	if err := json.Unmarshal(raw, &usageObj); err != nil {
		return spi.AccountMutation{}, err
	}
	var idPtr, dnPtr *string
	if em := hostenv.ExtractNestedString(usageObj, []string{"userInfo", "email"}, []string{"email"}); em != "" {
		low := strings.ToLower(em)
		idPtr = &low
		if acc.DisplayName == "" || strings.EqualFold(acc.DisplayName, "unknown@kiro.local") {
			dnPtr = &low
		}
	}
	if uid := hostenv.ExtractNestedString(usageObj, []string{"userInfo", "userId"}, []string{"userId"}); uid != "" {
		pl.UserID = uid
	}
	creds.UsageRaw = usageObj
	credsChanged = true

	pl.StatusReason = ""
	q := parseKiroQuota(usageObj)
	mut := spi.AccountMutation{
		Identity:         idPtr,
		DisplayName:      dnPtr,
		Status:           hostenv.StrPtr("active"),
		Payload:          hostenv.MustMarshalJSON(pl),
		Quota:            hostenv.MustMarshalJSON(q),
		QuotaError:       hostenv.StrPtr(""),
		RequiresReauth:   hostenv.BoolPtr(false),
		ReauthReason:     hostenv.StrPtr(""),
		TouchedRefreshed: true,
	}
	if credsChanged {
		sealed := p.sealCredentials(creds)
		mut.CredentialsSealed = &sealed
	}
	return mut, nil
}

func isKiroPermanentAuthError(status int, err error) bool {
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return true
	}
	if err == nil {
		return false
	}
	low := strings.ToLower(err.Error())
	for _, kw := range []string{"invalid_grant", "unauthorized_client", "invalid_client", "access_denied", "expired_token", "revoked", "invalid refresh token"} {
		if strings.Contains(low, kw) {
			return true
		}
	}
	return false
}

func isAllowedExternalIDPTokenEndpoint(endpoint, authBaseOverride string) bool {
	u, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil || u.Hostname() == "" {
		return false
	}
	if authBaseOverride != "" && authBaseOverride != kiroDefaultAuthBase {
		return true
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "login.microsoftonline.com" || strings.HasSuffix(host, ".microsoftonline.com")
}

func (p *Plugin) refreshTokenByChannel(ctx context.Context, pl Payload, creds Credentials, refreshTok, clientSecret string) (string, string, int64, bool, error) {
	authMethod := strings.TrimSpace(pl.AuthMethod)
	if strings.EqualFold(authMethod, "external_idp") {
		clientID := spi.NonEmptyOr(pl.ClientID, hostenv.FirstString(creds.AuthRaw, "clientId", "client_id"))
		if clientID == "" {
			return "", "", 0, true, errors.New("Kiro External IdP 账号缺少 clientId，请重新登录")
		}
		endpoint := hostenv.FirstString(creds.AuthRaw, "tokenEndpoint", "token_endpoint")
		if endpoint == "" {
			if issuer := spi.NonEmptyOr(pl.IssuerURL, hostenv.FirstString(creds.AuthRaw, "issuerUrl", "issuer_url")); issuer != "" {
				trimmed := strings.TrimRight(strings.TrimSuffix(strings.TrimRight(issuer, "/"), "/v2.0"), "/")
				if strings.HasSuffix(trimmed, "/oauth2") {
					endpoint = trimmed + "/v2.0/token"
				} else {
					endpoint = trimmed + "/oauth2/v2.0/token"
				}
			}
		}
		if endpoint == "" || !isAllowedExternalIDPTokenEndpoint(endpoint, p.AuthBaseURL) {
			return "", "", 0, true, errors.New("Kiro External IdP tokenEndpoint 无效")
		}
		form := url.Values{
			"client_id":     {clientID},
			"grant_type":    {"refresh_token"},
			"refresh_token": {refreshTok},
		}
		if scope := spi.NonEmptyOr(pl.Scopes, hostenv.FirstString(creds.AuthRaw, "scopes", "scope")); scope != "" {
			form.Set("scope", scope)
		}
		if clientSecret != "" {
			form.Set("client_secret", clientSecret)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
		if err != nil {
			return "", "", 0, false, err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Accept", "application/json")
		resp, err := p.svc.Host.HTTPClient().Do(req)
		if err != nil {
			return "", "", 0, false, fmt.Errorf("Kiro External IdP Token 刷新失败: %w", err)
		}
		bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		_ = resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			apiErr := fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(bodyBytes)))
			return "", "", 0, isKiroPermanentAuthError(resp.StatusCode, apiErr), fmt.Errorf("Kiro External IdP Token 刷新失败: %w", apiErr)
		}
		var doc map[string]any
		if err := json.Unmarshal(bodyBytes, &doc); err != nil {
			return "", "", 0, false, err
		}
		at := hostenv.FirstString(doc, "access_token", "accessToken")
		rt := hostenv.FirstString(doc, "refresh_token", "refreshToken")
		var exp int64
		if sec, ok := hostenv.AnyFloat(doc["expires_in"]); ok && sec > 0 {
			exp = time.Now().Add(time.Duration(sec) * time.Second).UnixMilli()
		}
		return at, rt, exp, false, nil
	}

	// AWS IdC 凭据（含仅携带 clientIdHash / clientId 的历史 IdC 记录）严禁回落到 Social /refreshToken 端点
	isIDC := strings.EqualFold(authMethod, "IdC") ||
		(!strings.EqualFold(authMethod, "social") && (strings.TrimSpace(pl.ClientIDHash) != "" || strings.TrimSpace(pl.ClientID) != ""))
	if isIDC {
		if pl.ClientID == "" || clientSecret == "" {
			return "", "", 0, true, errors.New("Kiro IdC 账号缺少 clientId/clientSecret，请重新登录")
		}
		body, _ := json.Marshal(map[string]any{
			"clientId": pl.ClientID, "clientSecret": clientSecret,
			"grantType": "refresh_token", "refreshToken": refreshTok,
		})
		resp, status, err := hostenv.PostJSONSimple(ctx, p.svc.Host.HTTPClient(), p.oidcBase(pl.IDCRegion)+"/token", body, nil)
		if err != nil {
			return "", "", 0, isKiroPermanentAuthError(status, err), fmt.Errorf("Kiro IdC Token 刷新失败: %w", err)
		}
		at := hostenv.FirstString(resp, "accessToken", "access_token")
		rt := hostenv.FirstString(resp, "refreshToken", "refresh_token")
		var exp int64
		if sec, ok := hostenv.AnyFloat(resp["expiresIn"]); ok && sec > 0 {
			exp = time.Now().Add(time.Duration(sec) * time.Second).UnixMilli()
		}
		return at, rt, exp, false, nil
	}
	body, _ := json.Marshal(map[string]any{"refreshToken": refreshTok})
	resp, status, err := hostenv.PostJSONSimple(ctx, p.svc.Host.HTTPClient(), p.authBase()+"/refreshToken", body, nil)
	if err != nil {
		return "", "", 0, isKiroPermanentAuthError(status, err), fmt.Errorf("Kiro Social Token 刷新失败: %w", err)
	}
	at := hostenv.FirstString(resp, "accessToken", "access_token")
	rt := hostenv.FirstString(resp, "refreshToken", "refresh_token")
	exp := hostenv.ParseTimestampMs(resp["expiresAt"])
	if exp == 0 {
		if sec, ok := hostenv.AnyFloat(resp["expiresIn"]); ok && sec > 0 {
			exp = time.Now().Add(time.Duration(sec) * time.Second).UnixMilli()
		}
	}
	return at, rt, exp, false, nil
}

func parseKiroQuota(raw map[string]any) *Quota {
	q := &Quota{PlanName: "Free", UpdatedAt: time.Now().UnixMilli()}
	if raw == nil {
		return q
	}
	root := raw
	if inner, ok := raw["kiro.resourceNotifications.usageState"].(map[string]any); ok {
		root = inner
	} else if inner, ok := raw["usageState"].(map[string]any); ok {
		root = inner
	}

	if pn := hostenv.ExtractNestedString(root,
		[]string{"subscriptionInfo", "subscriptionTitle"},
		[]string{"subscriptionInfo", "subscriptionName"},
		[]string{"planName"}, []string{"currentPlanName"}, []string{"plan", "name"},
	); pn != "" {
		q.PlanName = pn
	}
	q.PlanTier = hostenv.ExtractNestedString(root, []string{"subscriptionInfo", "type"}, []string{"planTier"}, []string{"tier"})

	var rawList []any
	if list, ok := root["usageBreakdownList"].([]any); ok && len(list) > 0 {
		rawList = list
	} else if list, ok := root["usageBreakdowns"].([]any); ok && len(list) > 0 {
		rawList = list
	}

	// 优先挑选 type/resourceType == "credit" 的主配额项，否则取首条，避免跨单位异构项累加失真；完整明细仍保留在 q.Breakdowns。
	primaryIdx := -1
	type parsedBreakdown struct {
		item        UsageBreakdownItem
		hasTotal    bool
		bonusTotal  float64
		bonusUsed   float64
		bonusRem    float64
		hasBonus    bool
		bonusDays   int64
		isCreditKey bool
	}
	parsedList := make([]parsedBreakdown, 0, len(rawList))
	for idx, el := range rawList {
		breakdown, ok := el.(map[string]any)
		if !ok || breakdown == nil {
			continue
		}
		total, hasTotal := hostenv.AnyFloat(breakdown["usageLimitWithPrecision"])
		if !hasTotal {
			total, hasTotal = hostenv.AnyFloat(breakdown["usageLimit"])
		}
		used, _ := hostenv.AnyFloat(breakdown["currentUsageWithPrecision"])
		if used == 0 {
			used, _ = hostenv.AnyFloat(breakdown["currentUsage"])
		}
		rs := hostenv.ParseTimestampMs(breakdown["nextDateReset"])
		if rs == 0 {
			rs = hostenv.ParseTimestampMs(breakdown["resetDate"])
		}
		if rs > 0 && (q.UsageResetAt == 0 || rs < q.UsageResetAt) {
			q.UsageResetAt = rs
		}
		rawType := hostenv.FirstString(breakdown, "type", "resourceType")
		key := spi.NonEmptyOr(hostenv.FirstString(breakdown, "resourceType", "type", "id"), fmt.Sprintf("item_%d", idx+1))
		disp := spi.NonEmptyOr(hostenv.FirstString(breakdown, "displayName", "displayNamePlural", "name"), key)
		var pb parsedBreakdown
		pb.isCreditKey = strings.EqualFold(rawType, "credit") || strings.EqualFold(key, "credit")
		if hasTotal {
			rem := math.Max(total-used, 0)
			itemPct := 0
			if total > 0 {
				itemPct = int(math.Round(hostenv.ClampFloat(rem/total*100, 0, 100)))
			}
			pb.hasTotal = true
			pb.item = UsageBreakdownItem{
				Key: key, DisplayName: disp, Used: used, Total: total, Remaining: rem, Percentage: itemPct, ResetAt: rs,
			}
			q.Breakdowns = append(q.Breakdowns, pb.item)
		}
		ft, _ := breakdown["freeTrialInfo"].(map[string]any)
		if ft == nil {
			ft, _ = breakdown["freeTrialUsage"].(map[string]any)
		}
		if ft != nil {
			bt, hasBT := hostenv.AnyFloat(ft["usageLimitWithPrecision"])
			if !hasBT {
				bt, hasBT = hostenv.AnyFloat(ft["usageLimit"])
			}
			bu, _ := hostenv.AnyFloat(ft["currentUsageWithPrecision"])
			if bu == 0 {
				bu, _ = hostenv.AnyFloat(ft["currentUsage"])
			}
			if hasBT && bt > 0 {
				pb.bonusTotal, pb.bonusUsed, pb.bonusRem, pb.hasBonus = bt, bu, math.Max(bt-bu, 0), true
			}
			if d, ok := hostenv.AnyFloat(ft["daysRemaining"]); ok {
				pb.bonusDays = int64(math.Round(d))
			} else if exp := hostenv.ParseTimestampMs(ft["freeTrialExpiry"]); exp > time.Now().UnixMilli() {
				pb.bonusDays = int64(math.Ceil(float64(exp-time.Now().UnixMilli()) / float64(24*time.Hour.Milliseconds())))
			}
		}
		if pb.isCreditKey && primaryIdx < 0 {
			primaryIdx = len(parsedList)
		}
		parsedList = append(parsedList, pb)
	}
	if primaryIdx < 0 && len(parsedList) > 0 {
		primaryIdx = 0
	}
	if primaryIdx >= 0 {
		primary := parsedList[primaryIdx]
		if primary.hasTotal {
			q.CreditsTotal, q.CreditsUsed, q.CreditsRemaining, q.HasCredits = primary.item.Total, primary.item.Used, primary.item.Remaining, true
			q.RemainingPercent = primary.item.Percentage
			if primary.item.ResetAt > 0 {
				q.UsageResetAt = primary.item.ResetAt
			}
		}
		if primary.hasBonus {
			q.BonusTotal, q.BonusUsed, q.BonusRemaining, q.HasBonus = primary.bonusTotal, primary.bonusUsed, primary.bonusRem, true
			q.BonusExpireDays = primary.bonusDays
		} else {
			for _, pb := range parsedList {
				if pb.hasBonus {
					q.BonusTotal, q.BonusUsed, q.BonusRemaining, q.HasBonus = pb.bonusTotal, pb.bonusUsed, pb.bonusRem, true
					q.BonusExpireDays = pb.bonusDays
					break
				}
			}
		}
	}
	if q.UsageResetAt == 0 {
		q.UsageResetAt = hostenv.ExtractNestedTimestampMs(root, []string{"nextDateReset"}, []string{"resetAt"}, []string{"resetTime"})
	}
	return q
}
