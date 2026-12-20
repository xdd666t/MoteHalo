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

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

const cursorBalancePath = "/grok_api_v2.GrokBuildBilling/ListPrepaidBalanceChanges"

type cursorRefreshState struct {
	accID        string
	pl           Payload
	creds        Credentials
	accessTok    string
	refreshTok   string
	credsChanged bool
	didRefresh   bool
}

func (p *Plugin) RefreshAccount(ctx context.Context, acc spi.StoredAccount, _ bool) (spi.AccountMutation, error) {
	if p.svc.Proxy != nil {
		ctx = p.svc.Proxy.WithAccountProxy(ctx, PlatformID, acc.ID)
	}
	creds := p.openCredentials(acc)
	accessTok := strings.TrimSpace(creds.AccessToken)
	if accessTok == "" {
		return spi.AccountMutation{TouchedRefreshed: true}, errors.New(i18n.T("cursor.missingAccessToken"))
	}
	st := &cursorRefreshState{
		accID: acc.ID, pl: decodePayload(acc), creds: creds,
		accessTok: accessTok, refreshTok: strings.TrimSpace(creds.RefreshToken),
	}
	if st.refreshTok != "" && isJWTExpiringSoon(st.accessTok, 5*time.Minute) {
		if mut, err := p.tryRefreshCursorSession(ctx, st); err != nil {
			return mut, err
		}
	}
	planResp, periodResp, periodErr, logoutMut, logoutErr := p.fetchCursorDashboardUsage(ctx, st)
	if logoutErr != nil {
		return logoutMut, logoutErr
	}
	idPtr, dnPtr := p.enrichCursorUserMeta(ctx, st.accessTok, &st.pl)
	stripeMerged := p.enrichCursorStripeProfile(ctx, st.accessTok, &st.pl)
	legacySummary, creditsObj, sand := p.fetchCursorSecondaryBilling(ctx, st, planResp, stripeMerged)

	usageMap, failMut, failErr := p.resolveCursorUsageMap(st, periodResp, legacySummary, periodErr)
	if failErr != nil {
		return failMut, failErr
	}
	if p.svc.Host != nil {
		p.svc.Host.ClearAccountBackoff(PlatformID, acc.ID)
	}
	mergeCursorUsageDetails(usageMap, &st.pl, legacySummary, planResp, creditsObj, sand, stripeMerged)
	st.creds.UsageRaw = usageMap
	sealed := p.sealCredentials(st.creds)
	q := parseCursorQuota(st.pl.MembershipType, st.pl.IsEnterprise, usageMap, st.pl.SandUsage)
	return spi.AccountMutation{
		Identity: idPtr, DisplayName: dnPtr,
		Payload: hostenv.MustMarshalJSON(st.pl), Quota: hostenv.MustMarshalJSON(q),
		QuotaError: hostenv.StrPtr(""), RequiresReauth: hostenv.BoolPtr(false),
		ReauthReason: hostenv.StrPtr(""), CredentialsSealed: &sealed, TouchedRefreshed: true,
	}, nil
}

func (p *Plugin) tryRefreshCursorSession(ctx context.Context, st *cursorRefreshState) (spi.AccountMutation, error) {
	st.didRefresh = true
	newAT, newRT, shouldLogout, rErr := p.refreshOAuthToken(ctx, st.refreshTok)
	if shouldLogout {
		reason := i18n.T("cursor.sessionLoggedOut")
		return spi.AccountMutation{
			RequiresReauth: hostenv.BoolPtr(true), ReauthReason: &reason, QuotaError: &reason, TouchedRefreshed: true,
		}, errors.New(reason)
	}
	if rErr == nil && newAT != "" {
		st.accessTok, st.creds.AccessToken, st.credsChanged = newAT, newAT, true
		if newRT != "" {
			st.refreshTok, st.creds.RefreshToken = newRT, newRT
		}
		sealed := p.sealCredentials(st.creds)
		_, _ = p.svc.Store.ApplyAccountMutation(ctx, st.accID, spi.AccountMutation{CredentialsSealed: &sealed})
	}
	return spi.AccountMutation{}, nil
}

func (p *Plugin) fetchCursorDashboardUsage(ctx context.Context, st *cursorRefreshState) (planResp, periodResp map[string]any, periodErr error, logoutMut spi.AccountMutation, logoutErr error) {
	planResp, _ = p.dashboardRead(ctx, st.accessTok, "GetPlanInfo", map[string]any{})
	periodResp, periodErr = p.dashboardRead(ctx, st.accessTok, "GetCurrentPeriodUsage", map[string]any{})
	if periodErr == nil || !strings.Contains(periodErr.Error(), "HTTP 401") || st.didRefresh || st.refreshTok == "" {
		return planResp, periodResp, periodErr, spi.AccountMutation{}, nil
	}
	if mut, err := p.tryRefreshCursorSession(ctx, st); err != nil {
		return nil, nil, nil, mut, err
	}
	if st.credsChanged {
		planResp, _ = p.dashboardRead(ctx, st.accessTok, "GetPlanInfo", map[string]any{})
		periodResp, periodErr = p.dashboardRead(ctx, st.accessTok, "GetCurrentPeriodUsage", map[string]any{})
	}
	return planResp, periodResp, periodErr, spi.AccountMutation{}, nil
}

func (p *Plugin) enrichCursorUserMeta(ctx context.Context, accessTok string, pl *Payload) (*string, *string) {
	meta, err := p.postBearerJSON(ctx, p.apiBase()+"/aiserver.v1.AuthService/GetUserMeta", accessTok, map[string]any{}, false)
	if err != nil {
		return nil, nil
	}
	var idPtr, dnPtr *string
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
	return idPtr, dnPtr
}

func (p *Plugin) enrichCursorStripeProfile(ctx context.Context, accessTok string, pl *Payload) bool {
	stripe, sErr := p.getBearerJSON(ctx, p.apiBase()+"/auth/full_stripe_profile", accessTok)
	if sErr != nil {
		stripe, sErr = p.getBearerJSON(ctx, p.apiBase()+"/auth/stripe_profile", accessTok)
	}
	if sErr != nil || stripe == nil {
		return false
	}
	stripeMerged := false
	var planAccessID string
	if pa, ok := stripe["planAccess"].(map[string]any); ok {
		if m, okM := pa["isMerged"].(bool); okM && m {
			stripeMerged = true
		}
		planAccessID = hostenv.FirstString(pa, "cursorPlanId", "cursor_plan_id")
	}
	resolvedMT := hostenv.FirstString(stripe, "membershipType", "teamMembershipType", "individualMembershipType")
	if (resolvedMT == "" || strings.EqualFold(resolvedMT, "free")) && planAccessID != "" {
		resolvedMT = planAccessID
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
	return stripeMerged
}

func (p *Plugin) fetchCursorSecondaryBilling(ctx context.Context, st *cursorRefreshState, planResp map[string]any, stripeMerged bool) (map[string]any, map[string]any, *SandUsage) {
	unifiedProbe := planResp
	if unifiedProbe == nil {
		unifiedProbe = st.creds.UsageRaw
	}
	unified := stripeMerged || isUnifiedUsage(unifiedProbe, st.pl.MembershipType)
	if unified {
		if !st.pl.IsEnterprise {
			return nil, p.readCredits(ctx, st.accessTok), nil
		}
		return nil, nil, nil
	}
	legacySummary, _ := p.fetchUsageSummary(ctx, st.accessTok)
	if su, suErr := p.fetchSandUsage(ctx, st.accessTok); suErr == nil && su != nil {
		return legacySummary, nil, su
	}
	if st.pl.SandUsage != nil {
		cp := *st.pl.SandUsage
		cp.Stale = true
		return legacySummary, nil, &cp
	}
	return legacySummary, nil, nil
}

func (p *Plugin) resolveCursorUsageMap(st *cursorRefreshState, periodResp, legacySummary map[string]any, periodErr error) (map[string]any, spi.AccountMutation, error) {
	if periodResp != nil {
		return periodResp, spi.AccountMutation{}, nil
	}
	if legacySummary != nil {
		return legacySummary, spi.AccountMutation{}, nil
	}
	if periodErr == nil {
		return map[string]any{}, spi.AccountMutation{}, nil
	}
	errStr := periodErr.Error()
	if strings.Contains(errStr, "HTTP 429") && p.svc.Host != nil {
		p.svc.Host.RecordRateLimit(PlatformID, st.accID, 0, "cursor_429", true)
	}
	mut := spi.AccountMutation{QuotaError: &errStr, TouchedRefreshed: true}
	if st.credsChanged {
		sealed := p.sealCredentials(st.creds)
		mut.CredentialsSealed = &sealed
	}
	if strings.Contains(errStr, "HTTP 401") {
		reason := i18n.T("cursor.authExpired401")
		mut.RequiresReauth = hostenv.BoolPtr(true)
		mut.ReauthReason = &reason
		mut.QuotaError = &reason
	}
	return nil, mut, periodErr
}

func mergeCursorUsageDetails(usageMap map[string]any, pl *Payload, legacySummary, planResp, creditsObj map[string]any, sand *SandUsage, stripeMerged bool) {
	if legacySummary != nil {
		if mt := hostenv.FirstString(legacySummary, "membershipType", "membership_type"); mt != "" {
			curMT := strings.ToLower(strings.TrimSpace(pl.MembershipType))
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
			"planInfo", "plan_info", "billingCycleEnd", "billing_cycle_end",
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
		return nil, errors.New(i18n.T("cursor.cookieBuildFailed"))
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
		return 0, false, errors.New(i18n.T("cursor.walletMissingCred"))
	}
	u, err := url.Parse(edgeBase)
	if err != nil || (u.Scheme != "https" && p.APIBaseURL == "") || u.Host == "" {
		return 0, false, errors.New(i18n.T("cursor.walletInvalidAddr"))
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
