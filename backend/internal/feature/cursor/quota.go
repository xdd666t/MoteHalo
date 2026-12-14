package cursor

import (
	"bytes"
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

const cursorBalancePath = "/grok_api_v2.GrokBuildBilling/ListPrepaidBalanceChanges"

func (p *Plugin) RefreshAccount(ctx context.Context, acc spi.StoredAccount, _ bool) (spi.AccountMutation, error) {
	if p.svc.Proxy != nil {
		ctx = p.svc.Proxy.WithAccountProxy(ctx, PlatformID, acc.ID)
	}
	pl := decodePayload(acc)
	creds := p.openCredentials(acc)
	accessTok := strings.TrimSpace(creds.AccessToken)
	refreshTok := strings.TrimSpace(creds.RefreshToken)
	if accessTok == "" {
		return spi.AccountMutation{TouchedRefreshed: true}, errors.New("Cursor 账号缺少 accessToken")
	}

	credsChanged := false
	didRefresh := false
	// 1. JWT 即将过期（<= 5m）且有 refreshToken 时先刷新 OAuth Token
	if refreshTok != "" && isJWTExpiringSoon(accessTok, 5*time.Minute) {
		didRefresh = true
		newAT, newRT, shouldLogout, rErr := p.refreshOAuthToken(ctx, refreshTok)
		if shouldLogout {
			reason := "Cursor 会话已登出，请重新登录"
			return spi.AccountMutation{
				RequiresReauth: hostenv.BoolPtr(true), ReauthReason: &reason, QuotaError: &reason, TouchedRefreshed: true,
			}, errors.New(reason)
		}
		if rErr == nil && newAT != "" {
			accessTok, creds.AccessToken, credsChanged = newAT, newAT, true
			if newRT != "" {
				refreshTok, creds.RefreshToken = newRT, newRT
			}
			sealed := p.sealCredentials(creds)
			_, _ = p.svc.Store.ApplyAccountMutation(ctx, acc.ID, spi.AccountMutation{CredentialsSealed: &sealed})
		}
	}

	// 2. Connect-RPC 首次 401 时尝试刷新 OAuth Token 并重试一次
	planResp, _ := p.dashboardRead(ctx, accessTok, "GetPlanInfo", map[string]any{})
	periodResp, periodErr := p.dashboardRead(ctx, accessTok, "GetCurrentPeriodUsage", map[string]any{})
	if periodErr != nil && strings.Contains(periodErr.Error(), "HTTP 401") && !didRefresh && refreshTok != "" {
		newAT, newRT, shouldLogout, rErr := p.refreshOAuthToken(ctx, refreshTok)
		if shouldLogout {
			reason := "Cursor 会话已登出，请重新登录"
			return spi.AccountMutation{
				RequiresReauth: hostenv.BoolPtr(true), ReauthReason: &reason, QuotaError: &reason, TouchedRefreshed: true,
			}, errors.New(reason)
		}
		if rErr == nil && newAT != "" {
			accessTok, creds.AccessToken, credsChanged = newAT, newAT, true
			if newRT != "" {
				creds.RefreshToken = newRT
			}
			sealed := p.sealCredentials(creds)
			_, _ = p.svc.Store.ApplyAccountMutation(ctx, acc.ID, spi.AccountMutation{CredentialsSealed: &sealed})
			planResp, _ = p.dashboardRead(ctx, accessTok, "GetPlanInfo", map[string]any{})
			periodResp, periodErr = p.dashboardRead(ctx, accessTok, "GetCurrentPeriodUsage", map[string]any{})
		}
	}

	var idPtr, dnPtr *string
	// 3. GetUserMeta + Stripe Profile
	if meta, err := p.postBearerJSON(ctx, p.apiBase()+"/aiserver.v1.AuthService/GetUserMeta", accessTok, map[string]any{}, false); err == nil {
		if em := hostenv.FirstString(meta, "email"); em != "" {
			low := strings.ToLower(em)
			idPtr = &low
		}
		if nm := hostenv.FirstString(meta, "name", "displayName"); nm != "" {
			pl.Name = nm
			dnPtr = &nm
		}
		if st := hostenv.FirstString(meta, "signUpType", "sign_up_type"); st != "" {
			pl.SignUpType = st
		}
		if wid := hostenv.FirstString(meta, "workosId", "workos_id", "authId", "auth_id"); wid != "" {
			pl.AuthID = wid
		}
	}
	stripe, sErr := p.getBearerJSON(ctx, p.apiBase()+"/auth/full_stripe_profile", accessTok)
	if sErr != nil {
		stripe, sErr = p.getBearerJSON(ctx, p.apiBase()+"/auth/stripe_profile", accessTok)
	}
	var stripeMerged bool
	if sErr == nil && stripe != nil {
		var planAccessID string
		if pa, ok := stripe["planAccess"].(map[string]any); ok {
			if m, okM := pa["isMerged"].(bool); okM && m {
				stripeMerged = true
			}
			planAccessID = hostenv.FirstString(pa, "cursorPlanId", "cursor_plan_id")
		}
		resolvedMT := hostenv.FirstString(stripe, "membershipType", "teamMembershipType", "individualMembershipType")
		if resolvedMT == "" || (strings.EqualFold(resolvedMT, "free") && planAccessID != "") {
			if planAccessID != "" {
				resolvedMT = planAccessID
			}
		}
		if resolvedMT != "" {
			pl.MembershipType = resolvedMT
		}
		if ss := hostenv.FirstString(stripe, "subscriptionStatus"); ss != "" {
			pl.SubscriptionStatus = ss
		}
		if b, ok := stripe["isEnterprise"].(bool); ok {
			pl.IsEnterprise = b
		}
		if b, ok := stripe["isTeamMember"].(bool); ok {
			pl.IsTeamMember = b
		}
	}

	unifiedProbe := planResp
	if unifiedProbe == nil {
		unifiedProbe = creds.UsageRaw
	}
	unified := stripeMerged || isUnifiedUsage(unifiedProbe, pl.MembershipType)
	var legacySummary, creditsObj map[string]any
	var sand *SandUsage

	if !unified {
		legacySummary, _ = p.fetchUsageSummary(ctx, accessTok)
		if su, suErr := p.fetchSandUsage(ctx, accessTok); suErr == nil && su != nil {
			sand = su
		} else if pl.SandUsage != nil {
			cp := *pl.SandUsage
			cp.Stale = true
			sand = &cp
		}
	} else if !pl.IsEnterprise {
		creditsObj = p.readCredits(ctx, accessTok)
	}

	var usageMap map[string]any
	if periodResp != nil {
		usageMap = periodResp
	} else if legacySummary != nil {
		usageMap = legacySummary
	} else if periodErr != nil {
		errStr := periodErr.Error()
		if strings.Contains(errStr, "HTTP 429") && p.svc.Host != nil {
			p.svc.Host.RecordRateLimit(PlatformID, acc.ID, 0, "cursor_429", true)
		}
		mut := spi.AccountMutation{QuotaError: &errStr, TouchedRefreshed: true}
		if credsChanged {
			sealed := p.sealCredentials(creds)
			mut.CredentialsSealed = &sealed
		}
		if strings.Contains(errStr, "HTTP 401") {
			reason := "Cursor 授权已过期 (HTTP 401)，请重新登录"
			mut.RequiresReauth = hostenv.BoolPtr(true)
			mut.ReauthReason = &reason
			mut.QuotaError = &reason
		}
		return mut, periodErr
	} else {
		usageMap = map[string]any{}
	}
	if p.svc.Host != nil {
		p.svc.Host.ClearAccountBackoff(PlatformID, acc.ID)
	}

	if legacySummary != nil {
		if mt := hostenv.FirstString(legacySummary, "membershipType", "membership_type"); mt != "" {
			curMT := strings.ToLower(strings.TrimSpace(pl.MembershipType))
			// 禁止 legacySummary 中的 "free" 覆盖已经解析出的付费/Unified 会员等级
			if !(strings.EqualFold(mt, "free") && curMT != "" && curMT != "free") {
				pl.MembershipType = mt
			}
		}
		for _, k := range []string{
			"individualUsage", "individual_usage", "teamUsage", "team_usage",
			"limitType", "limit_type", "isUnlimited", "is_unlimited",
			"unifiedIncludedUsage", "unified_included_usage",
			"includedUsagePeriod", "included_usage_period",
			"includedUsageResetsAt", "included_usage_resets_at",
			"planInfo", "plan_info",
			"billingCycleEnd", "billing_cycle_end",
		} {
			if v, ok := legacySummary[k]; ok {
				usageMap[k] = v
			}
		}
	}
	if stripeMerged && !pl.IsEnterprise {
		usageMap["isMerged"] = true
	}
	if planResp != nil {
		if pi, ok := planResp["planInfo"].(map[string]any); ok {
			usageMap["planInfo"] = pi
		}
		if m, ok := planResp["isMerged"].(bool); ok {
			usageMap["isMerged"] = m && !pl.IsEnterprise
		}
	}
	if creditsObj != nil {
		usageMap["credits"] = creditsObj
	}
	if sand != nil {
		pl.SandUsage = sand
	}
	creds.UsageRaw = usageMap
	credsChanged = true

	q := parseCursorQuota(pl.MembershipType, pl.IsEnterprise, usageMap, pl.SandUsage)
	mut := spi.AccountMutation{
		Identity:         idPtr,
		DisplayName:      dnPtr,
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

func isJWTExpiringSoon(token string, window time.Duration) bool {
	exp := hostenv.JWTExpUnix(token)
	if exp <= 0 {
		return false
	}
	return exp*1000 <= time.Now().Add(window).UnixMilli()
}

func (p *Plugin) refreshOAuthToken(ctx context.Context, refreshTok string) (string, string, bool, error) {
	body, _ := json.Marshal(map[string]string{
		"grant_type": "refresh_token", "client_id": cursorOAuthClientID, "refresh_token": refreshTok,
	})
	resp, _, err := hostenv.PostJSONSimple(ctx, p.svc.Host.HTTPClient(), p.apiBase()+"/oauth/token", body, nil)
	if err != nil {
		return "", "", false, err
	}
	if sl, ok := resp["shouldLogout"].(bool); ok && sl {
		return "", "", true, errors.New("shouldLogout")
	}
	return hostenv.FirstString(resp, "access_token", "accessToken"), hostenv.FirstString(resp, "refresh_token", "refreshToken"), false, nil
}

func (p *Plugin) dashboardRead(ctx context.Context, token, method string, payload map[string]any) (map[string]any, error) {
	return p.postBearerJSON(ctx, p.apiBase()+"/aiserver.v1.DashboardService/"+method, token, payload, true)
}

func (p *Plugin) postBearerJSON(ctx context.Context, endpoint, token string, payload any, connectRPC bool) (map[string]any, error) {
	raw, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if connectRPC {
		req.Header.Set("Connect-Protocol-Version", "1")
	}
	resp, err := p.svc.Host.HTTPClient().Do(req)
	if err != nil {
		return nil, err
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var obj map[string]any
	if err := json.Unmarshal(body, &obj); err != nil {
		return nil, err
	}
	return obj, nil
}

func (p *Plugin) getBearerJSON(ctx context.Context, endpoint, token string) (map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	resp, err := p.svc.Host.HTTPClient().Do(req)
	if err != nil {
		return nil, err
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var obj map[string]any
	if err := json.Unmarshal(body, &obj); err != nil {
		return nil, err
	}
	return obj, nil
}

func sessionCookieHeader(accessTok string) string {
	uid := extractUserIDFromJWT(accessTok)
	if uid == "" {
		return ""
	}
	return "WorkosCursorSessionToken=" + uid + "%3A%3A" + accessTok
}

func (p *Plugin) fetchUsageSummary(ctx context.Context, token string) (map[string]any, error) {
	cookie := sessionCookieHeader(token)
	if cookie == "" {
		return nil, errors.New("Cursor token 无法构造 Session Cookie")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.webBase()+"/api/usage-summary", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Cookie", cookie)
	req.Header.Set("Accept", "application/json")
	resp, err := p.svc.Host.HTTPClient().Do(req)
	if err != nil {
		return nil, err
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var obj map[string]any
	if err := json.Unmarshal(body, &obj); err != nil {
		return nil, err
	}
	return obj, nil
}

func (p *Plugin) fetchSandUsage(ctx context.Context, token string) (*SandUsage, error) {
	cookie := sessionCookieHeader(token)
	if cookie == "" {
		return nil, errors.New("missing cookie")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.webBase()+"/api/dashboard/get-sand-usage-status", bytes.NewReader([]byte(`{}`)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Cookie", cookie)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := p.svc.Host.HTTPClient().Do(req)
	if err != nil {
		return nil, err
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var obj map[string]any
	if err := json.Unmarshal(body, &obj); err != nil {
		return nil, err
	}
	pct, ok := hostenv.AnyFloat(obj["percentUsed"])
	if !ok {
		pct, ok = hostenv.AnyFloat(obj["percent_used"])
	}
	if !ok {
		return nil, nil
	}
	return &SandUsage{PercentUsed: hostenv.ClampFloat(pct, 0, 100), ResetAt: hostenv.ParseTimestampMs(obj["resetAt"])}, nil
}

func (p *Plugin) readCredits(ctx context.Context, token string) map[string]any {
	credits := map[string]any{}
	if cents, ok, err := p.readWalletBalance(ctx, token); err == nil && ok {
		credits["balanceCents"] = cents
	}
	billing, bErr := p.dashboardRead(ctx, token, "GetUserPrepaidBilling", map[string]any{"limit": 1})
	limit, _ := p.dashboardRead(ctx, token, "GetHardLimit", map[string]any{"personalScope": true})
	if bErr == nil && billing["eligible"] == true {
		if spent, ok := hostenv.AnyFloat(billing["spentThisMonthCents"]); ok {
			credits["monthlyUsedCents"] = int64(spent)
		}
		if rule, ok := billing["autoTopUp"].(map[string]any); ok {
			enabled, _ := rule["enabled"].(bool)
			credits["autoTopUpEnabled"] = enabled
			if enabled {
				if th, ok := hostenv.AnyFloat(rule["thresholdCents"]); ok {
					credits["autoTopUpThresholdCents"] = int64(th)
				}
				if am, ok := hostenv.AnyFloat(rule["topUpAmountCents"]); ok {
					credits["autoTopUpAmountCents"] = int64(am)
				}
			}
		} else {
			credits["autoTopUpEnabled"] = false
		}
		if limit != nil {
			if limit["noUsageBasedAllowed"] == true {
				credits["monthlyLimitCents"] = int64(0)
			} else if hl, ok := hostenv.AnyFloat(limit["hardLimit"]); ok {
				n := int64(hl)
				if n <= 0 {
					credits["monthlyLimitCents"] = int64(0)
				} else if n >= math.MaxInt32 {
					credits["monthlyLimitCents"] = nil
				} else {
					credits["monthlyLimitCents"] = n * 100
				}
			}
		}
	}
	return credits
}

func (p *Plugin) readWalletBalance(ctx context.Context, token string) (int64, bool, error) {
	auth, err := p.dashboardRead(ctx, token, "GetXaiCommerceBearerToken", map[string]any{"purpose": 2})
	if err != nil {
		return 0, false, err
	}
	if _, refused := auth["refusal"]; refused {
		return 0, false, nil
	}
	cred, _ := auth["credential"].(map[string]any)
	walletTok := hostenv.FirstString(cred, "token")
	edgeBase := hostenv.FirstString(cred, "edgeBaseUrl")
	if walletTok == "" || edgeBase == "" {
		return 0, false, errors.New("Cursor 钱包响应缺少凭据或地址")
	}
	u, err := url.Parse(edgeBase)
	if err != nil || (u.Scheme != "https" && p.APIBaseURL == "") || u.Host == "" {
		return 0, false, errors.New("Cursor 钱包地址无效")
	}
	u.Path = cursorBalancePath
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader([]byte{0, 0, 0, 0, 0}))
	if err != nil {
		return 0, false, err
	}
	req.Header.Set("Authorization", "Bearer "+walletTok)
	req.Header.Set("Content-Type", "application/grpc-web+proto")
	req.Header.Set("X-Grpc-Web", "1")
	resp, err := p.svc.Host.HTTPClient().Do(req)
	if err != nil {
		return 0, false, err
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, false, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return decodeWalletBalanceGRPCWeb(body)
}
