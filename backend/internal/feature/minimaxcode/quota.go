package minimaxcode

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

func rejectAPIEnvelope(status int, body map[string]any, endpoint string) error {
	if status < 200 || status >= 300 {
		detail := hostenv.FirstString(body, "error_description", "error", "message", "msg")
		if detail == "" {
			detail = fmt.Sprintf("HTTP %d", status)
		}
		return fmt.Errorf("%s", i18n.T("minimaxcode.opFailedHTTP", endpoint, status, detail))
	}
	if errStr := hostenv.FirstString(body, "error"); errStr != "" {
		return fmt.Errorf("%s", i18n.T("minimaxcode.opFailedMsg", endpoint, errStr))
	}
	for _, spec := range [][3]string{
		{"base_resp", "status_code", "status_msg"},
		{"statusInfo", "code", "message"},
	} {
		env, _ := body[spec[0]].(map[string]any)
		if env == nil {
			continue
		}
		code, ok := hostenv.JSONInt64Field(env, spec[1])
		if ok && code != 0 {
			msg := hostenv.FirstString(env, spec[2])
			return fmt.Errorf("%s", i18n.T("minimaxcode.opFailedCode", endpoint, spec[0], spec[1], code, msg))
		}
	}
	return nil
}

func (p *Plugin) fetchUserInfo(ctx context.Context, accessToken, region string) (uid, nickname, email string, err error) {
	now := time.Now()
	_, offsetSec := now.Zone()
	tzOffsetMin := -offsetSec / 60
	q := url.Values{}
	q.Set("device_platform", "mcode")
	q.Set("biz_id", "3")
	q.Set("app_id", "3001")
	q.Set("version_code", "22201")
	q.Set("unix", strconv.FormatInt(now.Unix(), 10))
	q.Set("timezone_offset", strconv.Itoa(tzOffsetMin))

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.agentOrigin(region)+"/v1/api/user/info?"+q.Encode(), nil)
	if err != nil {
		return "", "", "", err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("User-Agent", minimaxCodeUA)
	resp, err := p.httpClient().Do(req)
	if err != nil {
		return "", "", "", fmt.Errorf("%s: %w", i18n.T("minimaxcode.queryUserFailed"), err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		return "", "", "", fmt.Errorf("%s: %w", i18n.T("minimaxcode.parseUserFailed"), err)
	}
	if err := rejectAPIEnvelope(resp.StatusCode, body, i18n.T("minimaxcode.queryUserLabel")); err != nil {
		return "", "", "", err
	}
	data, _ := body["data"].(map[string]any)
	info, _ := data["userInfo"].(map[string]any)
	if info == nil {
		info = data
	}
	uid = hostenv.FirstString(info, "realUserID", "userID", "uid", "id")
	nickname = hostenv.FirstString(info, "subUserName", "userName", "nickname")
	email = hostenv.FirstString(info, "email", "mail")
	return uid, nickname, email, nil
}

func (p *Plugin) postAgentJSON(ctx context.Context, accessToken, region, path string, payload map[string]any, label string) (map[string]any, error) {
	b, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.agentOrigin(region)+path, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", minimaxCodeUA)
	resp, err := p.httpClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.T("minimaxcode.opFailed", label), err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.T("minimaxcode.parseOpRespFailed", label), err)
	}
	if err := rejectAPIEnvelope(resp.StatusCode, body, label); err != nil {
		return nil, err
	}
	return body, nil
}

func firstFloat(m map[string]any, keys ...string) (float64, bool) {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if f, ok := hostenv.AnyFloat(v); ok {
				return f, true
			}
		}
	}
	return 0, false
}

func parseMembershipQuota(membership map[string]any) *Quota {
	q := &Quota{UpdatedAt: time.Now().UnixMilli()}
	if sub := hostenv.FirstString(membership, "subscription_name", "plan_name", "plan_type"); sub != "" {
		q.Plan = formatPlanLabel(sub)
	} else if subType, ok := hostenv.JSONInt64Field(membership, "subscription_type"); ok && subType > 0 {
		switch subType {
		case 1:
			q.Plan = "PLUS"
		case 2:
			q.Plan = "PRO"
		case 3:
			q.Plan = "MAX"
		default:
			q.Plan = fmt.Sprintf("TIER-%d", subType)
		}
	}
	if summary, ok := membership["op_credit_summary"].(map[string]any); ok {
		tot, hasTot := firstFloat(summary, "total_credit", "total", "granted_amount", "cycle_total")
		rem, hasRem := firstFloat(summary, "remaining_credit", "remaining", "available_credit", "balance")
		used, hasUsed := firstFloat(summary, "used_credit", "used")
		if hasTot && tot > 0 {
			if !hasRem && hasUsed {
				rem = math.Max(0, tot-used)
			} else if !hasUsed && hasRem {
				used = math.Max(0, tot-rem)
			}
			q.TotalCredits = tot
			q.RemainingCredits = math.Max(0, rem)
			q.UsedCredits = math.Max(0, used)
			q.HasUsage = true
			q.RemainingPercent = hostenv.ClampQuotaInt(int(math.Round((q.RemainingCredits / tot) * 100)))
		}
		if resetMs := hostenv.ParseTimestampMs(summary["reset_time"]); resetMs > 0 {
			q.ResetAtMs = resetMs
		} else if expMs := hostenv.ParseTimestampMs(summary["expire_time"]); expMs > 0 {
			q.ResetAtMs = expMs
		}
	}
	if !q.HasUsage {
		if bal, ok := firstFloat(membership, "opcredit_balance", "credit_balance", "balance"); ok && bal >= 0 {
			q.RemainingCredits = bal
			q.TotalCredits = bal
			q.HasUsage = true
			if bal > 0 {
				q.RemainingPercent = 100
			}
		}
	}
	return q
}

func (p *Plugin) fetchCreditDetails(ctx context.Context, accessToken, region string) ([]CreditBucket, float64, float64) {
	tz := url.QueryEscape(localIANATimezone())
	endpoint := fmt.Sprintf("%s/minimax-cloud/api/v1/credit/details?timezone_id=%s&page_number=1&page_size=20&include_expired=false", p.agentOrigin(region), tz)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, 0, 0
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("User-Agent", minimaxCodeUA)
	resp, err := p.httpClient().Do(req)
	if err != nil {
		return nil, 0, 0
	}
	defer resp.Body.Close()
	var body map[string]any
	if err := json.NewDecoder(io.LimitReader(resp.Body, 512<<10)).Decode(&body); err != nil {
		return nil, 0, 0
	}
	if rejectAPIEnvelope(resp.StatusCode, body, i18n.T("minimaxcode.queryPointsDetailLabel")) != nil {
		return nil, 0, 0
	}
	data, _ := body["data"].(map[string]any)
	details, _ := data["details"].([]any)
	var buckets []CreditBucket
	var totSum, remSum float64
	for _, raw := range details {
		dm, _ := raw.(map[string]any)
		if dm == nil {
			continue
		}
		granted, _ := firstFloat(dm, "granted_amount", "grantedAmount")
		rem, _ := firstFloat(dm, "remaining_amount", "remainingAmount")
		if granted <= 0 && rem <= 0 {
			continue
		}
		totSum += granted
		remSum += math.Max(0, rem)
		buckets = append(buckets, CreditBucket{
			Name:      spi.NonEmptyOr(hostenv.FirstString(dm, "credit_type_name", "name", "source"), i18n.T("minimaxcode.labelPointsPack")),
			Granted:   granted,
			Remaining: math.Max(0, rem),
			ExpireAt:  hostenv.ParseTimestampMs(dm["expire_time"]),
		})
	}
	return buckets, totSum, remSum
}

func (p *Plugin) fetchQuota(ctx context.Context, accessToken, region string) (*Quota, error) {
	extra, err := p.postAgentJSON(ctx, accessToken, region, "/matrix/api/v1/user/get_user_extra_info", map[string]any{}, i18n.T("minimaxcode.queryWorkspaceLabel"))
	if err != nil {
		return nil, err
	}
	reqBody := map[string]any{}
	if workspaces, ok := extra["workspaces"].([]any); ok {
		for _, ws := range workspaces {
			wm, _ := ws.(map[string]any)
			if wt, ok := hostenv.JSONInt64Field(wm, "workspace_type"); ok && wt == 0 {
				if wsID, ok := wm["workspace_id"]; ok && wsID != nil {
					reqBody["workspace_id"] = wsID
					break
				}
			}
		}
	}
	membership, err := p.postAgentJSON(ctx, accessToken, region, "/matrix/api/v1/commerce/get_membership_info", reqBody, i18n.T("minimaxcode.queryPlanAndPointsLabel"))
	if err != nil {
		return nil, err
	}
	q := parseMembershipQuota(membership)
	buckets, totSum, remSum := p.fetchCreditDetails(ctx, accessToken, region)
	if len(buckets) > 0 {
		q.Buckets = buckets
		if !q.HasUsage && totSum > 0 {
			q.TotalCredits = totSum
			q.RemainingCredits = remSum
			q.UsedCredits = math.Max(0, totSum-remSum)
			q.RemainingPercent = hostenv.ClampQuotaInt(int(math.Round((remSum / totSum) * 100)))
			q.HasUsage = true
		}
	}
	return q, nil
}

func isUnauthorizedErr(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "HTTP 401") || strings.Contains(strings.ToLower(msg), "invalid access token")
}

func (p *Plugin) RefreshAccount(ctx context.Context, acc spi.StoredAccount, _ bool) (spi.AccountMutation, error) {
	unlock := p.lockAccount(acc.ID)
	defer unlock()

	if p.svc.Proxy != nil {
		ctx = p.svc.Proxy.WithAccountProxy(ctx, PlatformID, acc.ID)
	}
	pl := decodePayload(acc)
	creds := p.openCredentials(acc)
	if creds.AccessToken == "" {
		reauth := true
		reason := i18n.T("minimaxcode.missingAccessTokenReauth")
		return spi.AccountMutation{RequiresReauth: &reauth, ReauthReason: &reason, TouchedRefreshed: true}, nil
	}

	credsChanged := false
	if p.syncAccountFromDiskAuth(&pl, &creds) {
		credsChanged = true
	}
	if creds.RefreshToken != "" && pl.ExpiresAt > 0 && time.Now().UnixMilli() >= pl.ExpiresAt-60_000 {
		if changed, err := p.refreshOrSyncCredential(ctx, acc.ID, &pl, &creds, false); err == nil && changed {
			credsChanged = true
		}
	}

	if uid, nick, email, uErr := p.fetchUserInfo(ctx, creds.AccessToken, pl.Region); uErr == nil {
		if uid != "" {
			pl.UID = uid
		}
		if nick != "" {
			pl.Nickname = nick
		}
		if email != "" {
			pl.Email = email
		}
	}

	q, err := p.fetchQuota(ctx, creds.AccessToken, pl.Region)
	if err != nil && isUnauthorizedErr(err) && creds.RefreshToken != "" {
		if changed, rErr := p.refreshOrSyncCredential(ctx, acc.ID, &pl, &creds, true); rErr == nil && changed {
			credsChanged = true
			q, err = p.fetchQuota(ctx, creds.AccessToken, pl.Region)
		}
	}

	mut := spi.AccountMutation{TouchedRefreshed: true}
	if credsChanged {
		sealed := p.sealCredentials(creds)
		mut.CredentialsSealed = &sealed
	}
	if err != nil {
		errMsg := err.Error()
		if strings.Contains(errMsg, "HTTP 429") && p.svc.Host != nil {
			p.svc.Host.RecordRateLimit(PlatformID, acc.ID, 0, "minimax_429", true)
		}
		mut.QuotaError = &errMsg
		if isUnauthorizedErr(err) {
			reauth := true
			mut.RequiresReauth = &reauth
			mut.ReauthReason = &errMsg
		}
		mut.Payload = hostenv.MustMarshalJSON(pl)
		return mut, err
	}
	if p.svc.Host != nil {
		p.svc.Host.ClearAccountBackoff(PlatformID, acc.ID)
	}
	if q.Plan != "" {
		pl.PlanType = q.Plan
	}
	if chk, cErr := p.fetchCheckinStatus(ctx, creds.AccessToken, pl.Region); cErr == nil {
		pl.Checkin = &chk
	}
	clearErr := ""
	reauth := false
	mut.Payload = hostenv.MustMarshalJSON(pl)
	mut.Quota = hostenv.MustMarshalJSON(q)
	mut.QuotaError = &clearErr
	mut.RequiresReauth = &reauth
	mut.ReauthReason = &clearErr
	return mut, nil
}
