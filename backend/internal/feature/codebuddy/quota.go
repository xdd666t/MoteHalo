package codebuddy

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/feature/codebuddy/wxide"
)

func (p *Plugin) postBillingMeter(ctx context.Context, pl Payload, accessToken, path string, payload map[string]any) (map[string]any, int, error) {
	base := p.apiBase(pl.Partition)
	rawBody, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+path, bytes.NewReader(rawBody))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", codebuddyBrowserUA)
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(accessToken))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/plain, */*")
	if pl.UID != "" {
		req.Header.Set("X-User-Id", pl.UID)
	}
	if pl.EnterpriseID != "" {
		req.Header.Set("X-Enterprise-Id", pl.EnterpriseID)
		req.Header.Set("X-Tenant-Id", pl.EnterpriseID)
	}
	if pl.Domain != "" {
		req.Header.Set("X-Domain", pl.Domain)
	}
	resp, err := p.httpClient().Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	var parsed map[string]any
	_ = json.Unmarshal(body, &parsed)
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return parsed, resp.StatusCode, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return parsed, resp.StatusCode, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if code, ok := hostenv.JSONInt64Field(parsed, "code"); ok && code != 0 && code != 200 {
		msg := spi.NonEmptyOr(hostenv.FirstString(parsed, "message", "msg"), fmt.Sprintf("code=%d", code))
		return parsed, resp.StatusCode, fmt.Errorf("%s", msg)
	}
	return parsed, resp.StatusCode, nil
}

func (p *Plugin) fetchQuota(ctx context.Context, pl Payload, accessToken string) (Quota, error) {
	nowMs := time.Now().UnixMilli()
	if pl.EnterpriseID != "" {
		body, status, err := p.postBillingMeter(ctx, pl, accessToken, "/v2/billing/meter/get-enterprise-user-usage", map[string]any{})
		if err != nil {
			return Quota{}, &statusErr{status: status, msg: i18n.T("codebuddy.fetchEnterpriseQuotaFailed", err.Error())}
		}
		return wxide.ParseEnterpriseQuota(body, nowMs), nil
	}

	if qV59, fallback, vErr := p.fetchQuotaV59(ctx, pl, accessToken); vErr != nil {
		return Quota{}, vErr
	} else if !fallback {
		return qV59, nil
	}

	now := time.Now()
	reqPayload := map[string]any{
		"PageNumber":               1,
		"PageSize":                 100,
		"ProductCode":              "p_tcaca",
		"Status":                   []int{0, 3},
		"PackageEndTimeRangeBegin": now.Format("2006-01-02 15:04:05"),
		"PackageEndTimeRangeEnd":   now.AddDate(101, 0, 0).Format("2006-01-02 15:04:05"),
	}
	body, status, err := p.postBillingMeter(ctx, pl, accessToken, "/v2/billing/meter/get-user-resource", reqPayload)
	if err != nil {
		return Quota{}, &statusErr{status: status, msg: i18n.T("codebuddy.fetchResourceQuotaFailed", err.Error())}
	}
	items := extractResourceAccounts(body)
	return buildCodeBuddyQuotaFromItems(items, pl.PlanType, nil, nil, nowMs), nil
}

type statusErr struct {
	status int
	msg    string
}

func (e *statusErr) Error() string { return e.msg }

func (p *Plugin) tryRefreshCredentials(ctx context.Context, pl *Payload, creds *Credentials) bool {
	if creds.RefreshToken == "" {
		return false
	}
	newAT, newRT, newExp, newDom, err := p.refreshAccessToken(ctx, pl.Partition, creds.AccessToken, creds.RefreshToken, pl.Domain)
	if err != nil {
		return false
	}
	creds.AccessToken = newAT
	if newRT != "" {
		creds.RefreshToken = newRT
	}
	if newExp > 0 {
		pl.ExpiresAt = newExp
	}
	if newDom != "" {
		pl.Domain = newDom
	}
	return true
}

func (p *Plugin) fetchQuotaWithRetry(ctx context.Context, pl *Payload, creds *Credentials, credsChanged *bool) (Quota, error) {
	q, err := p.fetchQuota(ctx, *pl, creds.AccessToken)
	if err == nil {
		return q, nil
	}
	if se, ok := err.(*statusErr); ok && se.status == http.StatusUnauthorized {
		if !*credsChanged && p.tryRefreshCredentials(ctx, pl, creds) {
			*credsChanged = true
			return p.fetchQuota(ctx, *pl, creds.AccessToken)
		}
		return q, err
	}
	if isCBTransientError(err) {
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
			return p.fetchQuota(ctx, *pl, creds.AccessToken)
		}
	}
	return q, err
}

func (p *Plugin) buildRefreshErrMutation(accID string, pl Payload, creds Credentials, credsChanged bool, err error) spi.AccountMutation {
	if se, ok := err.(*statusErr); ok && se.status == http.StatusTooManyRequests && p.svc.Host != nil {
		p.svc.Host.RecordRateLimit(PlatformID, accID, 0, "codebuddy_429", true)
	}
	errMsg := err.Error()
	mut := spi.AccountMutation{QuotaError: &errMsg, Payload: hostenv.MustMarshalJSON(pl), TouchedRefreshed: true}
	if credsChanged {
		sealed := p.sealCredentials(creds)
		mut.CredentialsSealed = &sealed
	}
	if se, ok := err.(*statusErr); ok && se.status == http.StatusUnauthorized {
		reauth := true
		reason := i18n.T("codebuddy.loginExpiredReauth")
		mut.RequiresReauth = &reauth
		mut.ReauthReason = &reason
		mut.QuotaError = &reason
	}
	return mut
}

func (p *Plugin) RefreshAccount(ctx context.Context, acc spi.StoredAccount, _ bool) (spi.AccountMutation, error) {
	if p.svc.Proxy != nil {
		ctx = p.svc.Proxy.WithAccountProxy(ctx, PlatformID, acc.ID)
	}
	pl := decodePayload(acc)
	creds := p.openCredentials(acc)
	if creds.AccessToken == "" {
		reauth := true
		reason := i18n.T("codebuddy.missingAccessTokenReauth")
		return spi.AccountMutation{RequiresReauth: &reauth, ReauthReason: &reason, TouchedRefreshed: true}, nil
	}

	credsChanged := false
	if pl.ExpiresAt == 0 || time.Now().UnixMilli() >= pl.ExpiresAt-5*60*1000 {
		credsChanged = p.tryRefreshCredentials(ctx, &pl, &creds)
	}
	q, err := p.fetchQuotaWithRetry(ctx, &pl, &creds, &credsChanged)
	if err != nil {
		return p.buildRefreshErrMutation(acc.ID, pl, creds, credsChanged, err), err
	}
	if p.svc.Host != nil {
		p.svc.Host.ClearAccountBackoff(PlatformID, acc.ID)
	}
	if specForPartition(pl.Partition).IsCN {
		if st, sErr := p.fetchCheckinStatus(ctx, pl, creds.AccessToken); sErr == nil {
			pl.Checkin = &st
		}
	}
	pl.PlanType = spi.NonEmptyOr(q.Plan, pl.PlanType)
	if q.PaymentType != "" {
		pl.PaymentType = q.PaymentType
	}
	reauthFalse, empty := false, ""
	mut := spi.AccountMutation{
		Payload: hostenv.MustMarshalJSON(pl), Quota: hostenv.MustMarshalJSON(q),
		QuotaError: &empty, RequiresReauth: &reauthFalse, ReauthReason: &empty, TouchedRefreshed: true,
	}
	if credsChanged {
		sealed := p.sealCredentials(creds)
		mut.CredentialsSealed = &sealed
		if p.pointerPointsTo(pl.Partition, acc.ID) {
			_ = p.writeCLIAuthFileWithRetry(acc, pl, creds)
		}
	}
	return mut, nil
}
