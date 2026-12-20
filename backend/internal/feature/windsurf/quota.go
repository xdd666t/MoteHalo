package windsurf

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"runtime"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

func windsurfMetadata(apiKey string) map[string]any {
	return map[string]any{
		"apiKey":           apiKey,
		"ideName":          "Windsurf",
		"ideVersion":       "1.10.0",
		"extensionName":    "codeium.windsurf",
		"extensionVersion": "1.10.0",
		"locale":           "en",
		"os":               runtime.GOOS,
	}
}

func (p *Plugin) connectJSONPost(ctx context.Context, endpoint string, payload map[string]any, bearerOrAuth string) (map[string]any, error) {
	bodyBytes, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Connect-Protocol-Version", "1")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", devinBrowserUA)
	if strings.TrimSpace(bearerOrAuth) != "" {
		req.Header.Set("Authorization", "Bearer "+bearerOrAuth)
		req.Header.Set("X-Auth-Token", bearerOrAuth)
	}
	resp, err := p.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, fmt.Errorf("%s", i18n.T("windsurf.reauthRejectedHTTP", resp.StatusCode))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("%s", i18n.T("windsurf.apiHTTP", resp.StatusCode))
	}
	var out map[string]any
	if err = json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.T("windsurf.parseRespFailed"), err)
	}
	return out, nil
}

func extractWindsurfQuota(resp map[string]any, nowMs int64) (Quota, string, string) {
	q := Quota{UpdatedAt: nowMs}
	if resp == nil {
		return q, "", ""
	}
	userStatus, planStatus, planInfo := resolveWindsurfStatusMaps(resp)
	email := hostenv.FirstString(userStatus, "email")
	name := hostenv.FirstString(userStatus, "name")
	q.PlanName = hostenv.FirstString(planInfo, "planName", "teamsTier", "plan_name")
	if q.PlanName == "" {
		q.PlanName = hostenv.FirstString(planStatus, "planName", "plan_name")
	}

	if bucket, ok := parseWindsurfCreditBucket(
		planInfo, planStatus,
		[]string{"monthlyPromptCredits", "monthly_prompt_credits"},
		[]string{"availablePromptCredits", "available_prompt_credits"},
		[]string{"usedPromptCredits", "used_prompt_credits"},
	); ok {
		q.PromptCredits = bucket
		q.RemainingPercent = bucket.Percentage
		q.HasUsage = true
	}

	if bucket, ok := parseWindsurfCreditBucket(
		planInfo, planStatus,
		[]string{"monthlyFlexCredits", "monthly_flex_credits"},
		[]string{
			"availableFlexCredits", "available_flex_credits",
			"flexCreditsAvailable", "flex_credits_available",
			"availableFlowCredits", "available_flow_credits",
			"availableAddOnCredits", "available_add_on_credits",
			"availableTopUpCredits", "available_top_up_credits",
		},
		[]string{
			"usedFlexCredits", "used_flex_credits",
			"usedFlowCredits", "used_flow_credits",
			"usedAddOnCredits", "used_add_on_credits",
		},
	); ok {
		q.AddOnCredits = bucket
		if !q.HasUsage {
			q.RemainingPercent = bucket.Percentage
			q.HasUsage = true
		}
	}

	q.ResetAtMs = extractWindsurfResetAtMs(planStatus)
	return q, email, name
}

func resolveWindsurfStatusMaps(resp map[string]any) (userStatus, planStatus, planInfo map[string]any) {
	userStatus, _ = resp["userStatus"].(map[string]any)
	if userStatus == nil {
		userStatus = resp
	}
	planStatus, _ = userStatus["planStatus"].(map[string]any)
	if planStatus == nil {
		planStatus, _ = resp["planStatus"].(map[string]any)
	}
	planInfo, _ = planStatus["planInfo"].(map[string]any)
	if planInfo == nil {
		planInfo, _ = resp["planInfo"].(map[string]any)
	}
	return userStatus, planStatus, planInfo
}

func pickWindsurfNum(m map[string]any, keys ...string) (float64, bool) {
	if m == nil {
		return 0, false
	}
	for _, k := range keys {
		if v, ok := hostenv.AnyFloat(m[k]); ok {
			return v, true
		}
	}
	return 0, false
}

// parseWindsurfCreditBucket normalizes a (total, used) credit pair using a shared divisor (hundredths vs direct).
func parseWindsurfCreditBucket(planInfo, planStatus map[string]any, monthlyKeys, availKeys, usedKeys []string) (CreditBucket, bool) {
	monthly, hasMonthly := pickWindsurfNum(planInfo, monthlyKeys...)
	avail, hasAvail := pickWindsurfNum(planStatus, availKeys...)
	usedRaw, hasUsed := pickWindsurfNum(planStatus, usedKeys...)
	rawTotal, hasTotal := monthly, hasMonthly
	if (!hasTotal || rawTotal <= 0) && hasAvail {
		rawTotal, hasTotal = avail, true
	}
	if !hasTotal || (rawTotal <= 0 && (!hasUsed || usedRaw <= 0)) {
		return CreditBucket{}, false
	}
	rawUsed := 0.0
	if hasUsed {
		rawUsed = usedRaw
	}
	tot, used := rawTotal, rawUsed
	if tot >= 10000 || used >= 10000 {
		tot, used = tot/100.0, used/100.0
	}
	rem := math.Max(0, tot-used)
	pct := 0
	if tot > 0 {
		pct = hostenv.ClampQuotaInt(int(math.Round(rem / tot * 100)))
	}
	return CreditBucket{Used: used, Total: tot, Remaining: rem, Percentage: pct, Present: true}, true
}

func extractWindsurfResetAtMs(planStatus map[string]any) int64 {
	if planStatus == nil {
		return 0
	}
	for _, k := range []string{"planEnd", "plan_end", "resetAt", "reset_at"} {
		raw, ok := planStatus[k]
		if !ok || raw == nil {
			continue
		}
		if obj, isObj := raw.(map[string]any); isObj {
			if sec, okSec := hostenv.JSONInt64Field(obj, "seconds"); okSec && sec > 0 {
				return sec * 1000
			}
			continue
		}
		if ts := hostenv.ParseTimestampMs(raw); ts > 0 {
			return ts
		}
	}
	return 0
}

func makeAccountID(seed string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(seed))))
	return "ws_" + hex.EncodeToString(sum[:8])
}

func (p *Plugin) buildUpsertFromAuth1(ctx context.Context, emailHint, auth1 string) (spi.UpsertAccountCmd, error) {
	ref, err := p.fullRefreshFromAuth1(ctx, auth1)
	if err != nil {
		return spi.UpsertAccountCmd{}, err
	}
	nowMs := time.Now().UnixMilli()
	statusResp, qErr := p.connectJSONPost(ctx, p.selfServeBase()+"/exa.seat_management_pb.SeatManagementService/GetUserStatus", map[string]any{
		"metadata": windsurfMetadata(ref.IDEToken),
	}, ref.IDEToken)
	q, email, name := extractWindsurfQuota(statusResp, nowMs)
	email = spi.NonEmptyOr(email, emailHint)
	ident := spi.NonEmptyOr(email, spi.NonEmptyOr(ref.AccountID, "windsurf_user"))

	pl := Payload{
		Email:        email,
		Name:         name,
		TokenType:    "devin-session",
		APIServerURL: p.selfServeBase(),
		PlanName:     q.PlanName,
		DevinAcctID:  ref.AccountID,
		DevinOrgID:   ref.OrgID,
	}
	creds := Credentials{
		APIKey:               ref.IDEToken,
		DevinAuth1Token:      ref.Auth1Token,
		DevinSessionToken:    ref.SessionToken,
		DevinUserStatusProto: ref.UserStatusProtoB64,
	}
	cmd := spi.UpsertAccountCmd{
		ID:                makeAccountID(spi.NonEmptyOr(ref.AccountID, ident)),
		Platform:          PlatformID,
		Identity:          ident,
		DisplayName:       spi.NonEmptyOr(name, ident),
		CredentialsSealed: p.sealCredentials(creds),
		Payload:           hostenv.MustMarshalJSON(pl),
		MarkRefreshed:     true,
		LastRefreshedAt:   nowMs,
	}
	if qErr != nil {
		cmd.QuotaError = qErr.Error()
	} else {
		cmd.Quota = hostenv.MustMarshalJSON(q)
	}
	return cmd, nil
}

func (p *Plugin) buildUpsertFromSessionToken(ctx context.Context, nameHint, sessTok, acctID, orgID string) (spi.UpsertAccountCmd, error) {
	nowMs := time.Now().UnixMilli()
	statusResp, qErr := p.connectJSONPost(ctx, p.selfServeBase()+"/exa.seat_management_pb.SeatManagementService/GetUserStatus", map[string]any{
		"metadata": windsurfMetadata(sessTok),
	}, sessTok)
	q, email, name := extractWindsurfQuota(statusResp, nowMs)
	name = spi.NonEmptyOr(name, nameHint)
	ident := spi.NonEmptyOr(email, spi.NonEmptyOr(name, spi.NonEmptyOr(acctID, "windsurf_user")))

	pl := Payload{
		Email:        email,
		Name:         name,
		TokenType:    "devin-session",
		APIServerURL: p.selfServeBase(),
		PlanName:     q.PlanName,
		DevinAcctID:  acctID,
		DevinOrgID:   orgID,
	}
	creds := Credentials{APIKey: sessTok, DevinSessionToken: sessTok}
	cmd := spi.UpsertAccountCmd{
		ID:                makeAccountID(spi.NonEmptyOr(acctID, ident)),
		Platform:          PlatformID,
		Identity:          ident,
		DisplayName:       spi.NonEmptyOr(name, ident),
		CredentialsSealed: p.sealCredentials(creds),
		Payload:           hostenv.MustMarshalJSON(pl),
		MarkRefreshed:     true,
		LastRefreshedAt:   nowMs,
	}
	if qErr != nil {
		cmd.QuotaError = qErr.Error()
	} else {
		cmd.Quota = hostenv.MustMarshalJSON(q)
	}
	return cmd, nil
}

func (p *Plugin) buildUpsertFromFirebaseKey(ctx context.Context, emailHint, apiKey, apiServerHint string) (spi.UpsertAccountCmd, error) {
	nowMs := time.Now().UnixMilli()
	base := p.legacyServerBase(apiServerHint)
	resp, qErr := p.connectJSONPost(ctx, base+"/exa.seat_management_pb.SeatManagementService/GetPlanStatus", map[string]any{
		"metadata": windsurfMetadata(apiKey),
	}, "")
	q, email, name := extractWindsurfQuota(resp, nowMs)
	email = spi.NonEmptyOr(email, emailHint)
	ident := spi.NonEmptyOr(email, spi.NonEmptyOr(name, "windsurf_legacy"))

	pl := Payload{
		Email:        email,
		Name:         name,
		TokenType:    "firebase",
		APIServerURL: base,
		PlanName:     q.PlanName,
	}
	creds := Credentials{APIKey: apiKey}
	cmd := spi.UpsertAccountCmd{
		ID:                makeAccountID(spi.NonEmptyOr(email, apiKey)),
		Platform:          PlatformID,
		Identity:          ident,
		DisplayName:       spi.NonEmptyOr(name, ident),
		CredentialsSealed: p.sealCredentials(creds),
		Payload:           hostenv.MustMarshalJSON(pl),
		MarkRefreshed:     true,
		LastRefreshedAt:   nowMs,
	}
	if qErr != nil {
		cmd.QuotaError = qErr.Error()
	} else {
		cmd.Quota = hostenv.MustMarshalJSON(q)
	}
	return cmd, nil
}

func (p *Plugin) RefreshAccount(ctx context.Context, acc spi.StoredAccount, _ bool) (spi.AccountMutation, error) {
	ctx = p.svc.Proxy.WithAccountProxy(ctx, PlatformID, acc.ID)
	creds := p.openCredentials(acc)
	pl := decodePayload(acc)
	nowMs := time.Now().UnixMilli()

	var statusResp map[string]any
	var err error
	if creds.DevinAuth1Token != "" {
		ref, rErr := p.fullRefreshFromAuth1(ctx, creds.DevinAuth1Token)
		if rErr != nil {
			errMsg := rErr.Error()
			if strings.Contains(errMsg, "HTTP 429") && p.svc.Host != nil {
				p.svc.Host.RecordRateLimit(PlatformID, acc.ID, 0, "windsurf_429", true)
			}
			if strings.HasPrefix(errMsg, "REAUTH:") {
				reauth := true
				reason := strings.TrimSpace(strings.TrimPrefix(errMsg, "REAUTH:"))
				return spi.AccountMutation{RequiresReauth: &reauth, ReauthReason: &reason, QuotaError: &reason, TouchedRefreshed: true}, errors.New(reason)
			}
			return spi.AccountMutation{QuotaError: &errMsg, TouchedRefreshed: true}, rErr
		}
		creds.APIKey = ref.IDEToken
		creds.DevinAuth1Token = ref.Auth1Token
		creds.DevinSessionToken = ref.SessionToken
		if ref.UserStatusProtoB64 != "" {
			creds.DevinUserStatusProto = ref.UserStatusProtoB64
		}
		pl.DevinAcctID = spi.NonEmptyOr(ref.AccountID, pl.DevinAcctID)
		pl.DevinOrgID = spi.NonEmptyOr(ref.OrgID, pl.DevinOrgID)
		pl.TokenType = "devin-session"
		statusResp, err = p.connectJSONPost(ctx, p.selfServeBase()+"/exa.seat_management_pb.SeatManagementService/GetUserStatus", map[string]any{
			"metadata": windsurfMetadata(ref.IDEToken),
		}, ref.IDEToken)
	} else if tok := spi.NonEmptyOr(creds.APIKey, creds.DevinSessionToken); tok != "" {
		if strings.HasPrefix(tok, "devin-session-token$") || pl.TokenType == "devin-session" {
			statusResp, err = p.connectJSONPost(ctx, p.selfServeBase()+"/exa.seat_management_pb.SeatManagementService/GetUserStatus", map[string]any{
				"metadata": windsurfMetadata(tok),
			}, tok)
		} else {
			base := p.legacyServerBase(pl.APIServerURL)
			statusResp, err = p.connectJSONPost(ctx, base+"/exa.seat_management_pb.SeatManagementService/GetPlanStatus", map[string]any{
				"metadata": windsurfMetadata(tok),
			}, "")
		}
	} else {
		reauth := true
		reason := i18n.T("windsurf.missingCredRelogin")
		return spi.AccountMutation{RequiresReauth: &reauth, ReauthReason: &reason}, errors.New(reason)
	}

	if err != nil {
		errMsg := err.Error()
		if strings.Contains(errMsg, "HTTP 429") && p.svc.Host != nil {
			p.svc.Host.RecordRateLimit(PlatformID, acc.ID, 0, "windsurf_429", true)
		}
		if strings.HasPrefix(errMsg, "REAUTH:") {
			reauth := true
			reason := strings.TrimSpace(strings.TrimPrefix(errMsg, "REAUTH:"))
			return spi.AccountMutation{RequiresReauth: &reauth, ReauthReason: &reason, QuotaError: &reason, TouchedRefreshed: true}, errors.New(reason)
		}
		return spi.AccountMutation{QuotaError: &errMsg, TouchedRefreshed: true}, err
	}
	if p.svc.Host != nil {
		p.svc.Host.ClearAccountBackoff(PlatformID, acc.ID)
	}

	q, email, name := extractWindsurfQuota(statusResp, nowMs)
	pl.Email = spi.NonEmptyOr(email, pl.Email)
	pl.Name = spi.NonEmptyOr(name, pl.Name)
	pl.PlanName = spi.NonEmptyOr(q.PlanName, pl.PlanName)
	sealed := p.sealCredentials(creds)
	reauthFalse := false
	empty := ""
	ident := spi.NonEmptyOr(pl.Email, acc.Identity)
	disp := spi.NonEmptyOr(pl.Name, ident)
	return spi.AccountMutation{
		Identity:          &ident,
		DisplayName:       &disp,
		RequiresReauth:    &reauthFalse,
		ReauthReason:      &empty,
		QuotaError:        &empty,
		CredentialsSealed: &sealed,
		Payload:           hostenv.MustMarshalJSON(pl),
		Quota:             hostenv.MustMarshalJSON(q),
		TouchedRefreshed:  true,
	}, nil
}

func (p *Plugin) ImportTokens(ctx context.Context, text string) (int, int, error) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return 0, 0, errors.New(i18n.T("windsurf.pastePromptCred"))
	}
	var cmds []spi.UpsertAccountCmd
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		var arr []map[string]any
		if strings.HasPrefix(trimmed, "[") {
			if err := json.Unmarshal([]byte(trimmed), &arr); err != nil {
				return 0, 0, fmt.Errorf("%s: %w", i18n.T("windsurf.parseJSONArrayFailed"), err)
			}
		} else {
			var obj map[string]any
			if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
				return 0, 0, fmt.Errorf("%s: %w", i18n.T("windsurf.parseJSONObjectFailed"), err)
			}
			arr = []map[string]any{obj}
		}
		for _, item := range arr {
			cmd, claimed, err := p.ClaimImportItem(item, PlatformID)
			if err == nil && claimed {
				cmds = append(cmds, cmd)
			}
		}
	} else {
		for _, line := range strings.Split(trimmed, "\n") {
			tok := strings.TrimSpace(line)
			if tok == "" {
				continue
			}
			var cmd spi.UpsertAccountCmd
			var err error
			switch {
			case strings.HasPrefix(tok, "auth1_"):
				cmd, err = p.buildUpsertFromAuth1(ctx, "", tok)
			case strings.HasPrefix(tok, "devin-session-token$"):
				cmd, err = p.buildUpsertFromSessionToken(ctx, "", tok, "", "")
			default:
				cmd, err = p.buildUpsertFromFirebaseKey(ctx, "", tok, "")
			}
			if err != nil {
				return 0, 0, err
			}
			cmds = append(cmds, cmd)
		}
	}
	if len(cmds) == 0 {
		return 0, 0, errors.New(i18n.T("windsurf.unrecognizedCred"))
	}
	added, updated := 0, 0
	for _, cmd := range cmds {
		_, isNew, err := p.svc.Store.UpsertAccount(ctx, cmd)
		if err != nil {
			return added, updated, err
		}
		if isNew {
			added++
		} else {
			updated++
		}
	}
	return added, updated, nil
}
