package workbuddy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/logging"
)

const (
	wbResourcePageSize      = 200
	wbResourceMaxPages      = 10
	wbResourceMaxRespBytes  = 2 * 1024 * 1024
	wbResourceMaxGroupBytes = 4 * 1024 * 1024
	wbResourceTotalTimeout  = 30 * time.Second
)

func (p *Plugin) RefreshAccount(ctx context.Context, acc spi.StoredAccount, _ bool) (spi.AccountMutation, error) {
	if p.svc.Proxy != nil {
		ctx = p.svc.Proxy.WithAccountProxy(ctx, PlatformID, acc.ID)
	}
	pl := decodePayload(acc)
	creds := p.openCredentials(acc)
	if strings.TrimSpace(creds.AccessToken) == "" {
		return spi.AccountMutation{}, errors.New(i18n.T("workbuddy.missingAccessToken"))
	}
	st := wbRefreshState{
		access: strings.TrimSpace(creds.AccessToken), refresh: strings.TrimSpace(creds.RefreshToken),
		domain: pl.Domain, pl: &pl, creds: &creds,
	}
	if pl.ExpiresAt > 0 && time.Now().UnixMilli() >= pl.ExpiresAt-10*60*1000 {
		p.tryRefreshWBToken(ctx, &st)
	}
	idPtr, dnPtr := p.refreshWBProfile(ctx, acc.Identity, &st)
	dosageDoc, paymentDoc, resDoc, resErr := p.queryWBBillingWithRetry(ctx, acc.ID, &st)
	if specForPartition(pl.Partition).IsCN {
		if chk, cErr := p.fetchCheckinStatus(ctx, st.access, pl.UID, strings.TrimSpace(pl.EnterpriseID), st.domain); cErr == nil {
			pl.Checkin = &chk
		}
	}
	return p.finalizeWBRefreshMutation(acc, idPtr, dnPtr, &st, dosageDoc, paymentDoc, resDoc, resErr), resErr
}

type wbRefreshState struct {
	access, refresh, domain     string
	pl                          *Payload
	creds                       *Credentials
	refreshedOnce, credsChanged bool
	tokenRefreshErr             error
}

func (p *Plugin) tryRefreshWBToken(ctx context.Context, st *wbRefreshState) bool {
	if st.refresh == "" || st.refreshedOnce {
		return false
	}
	st.refreshedOnce = true
	tokData, err := p.refreshToken(ctx, st.pl.Partition, st.access, st.refresh, st.domain)
	if err != nil {
		st.tokenRefreshErr = err
		return false
	}
	if na := hostenv.FirstString(tokData, "accessToken", "access_token"); na != "" {
		st.access, st.creds.AccessToken, st.credsChanged = na, na, true
	}
	if nr := hostenv.FirstString(tokData, "refreshToken", "refresh_token"); nr != "" {
		st.refresh, st.creds.RefreshToken, st.credsChanged = nr, nr, true
	}
	if nd := hostenv.FirstString(tokData, "domain"); nd != "" {
		st.domain, st.pl.Domain = nd, nd
	}
	if ne := parseWBTokenExpiryMs(tokData); ne > 0 {
		st.pl.ExpiresAt = ne
	}
	return st.credsChanged
}

func (p *Plugin) refreshWBProfile(ctx context.Context, identity string, st *wbRefreshState) (*string, *string) {
	prof, pErr := p.fetchProfileStrict(ctx, *st.pl, st.access, st.domain)
	if pErr != nil {
		return nil, nil
	}
	var idPtr, dnPtr *string
	if prof.Nickname != "" {
		st.pl.Nickname = prof.Nickname
		dnPtr = hostenv.StrPtr(prof.Nickname)
	}
	if prof.EnterpriseName != "" {
		st.pl.EnterpriseName = prof.EnterpriseName
	}
	if prof.Email != "" && (!strings.Contains(identity, "@") || strings.Contains(prof.Email, "@")) {
		idPtr = hostenv.StrPtr(prof.Email)
	}
	if prof.ProfileRaw != nil {
		if b, err := json.Marshal(prof.ProfileRaw); err == nil {
			st.creds.ProfileRaw, st.credsChanged = string(b), true
		}
	}
	return idPtr, dnPtr
}

func (p *Plugin) queryWBBillingOnce(ctx context.Context, st *wbRefreshState) (map[string]any, map[string]any, map[string]any, error) {
	entID := strings.TrimSpace(st.pl.EnterpriseID)
	var dosage, payment map[string]any
	if specForPartition(st.pl.Partition).IsCN {
		dosage, _ = p.postBilling(ctx, st.pl.Partition, "/v2/billing/meter/get-dosage-notify", map[string]any{}, st.access, st.pl.UID, entID, st.domain)
		payment, _ = p.postBilling(ctx, st.pl.Partition, "/v2/billing/meter/get-payment-type", map[string]any{}, st.access, st.pl.UID, entID, st.domain)
	}
	if entID != "" {
		entDoc, eErr := p.postBilling(ctx, st.pl.Partition, "/v2/billing/meter/get-enterprise-user-usage", map[string]any{}, st.access, st.pl.UID, entID, st.domain)
		if eErr != nil {
			return dosage, payment, nil, eErr
		}
		return dosage, payment, wrapWBEnterpriseUsage(entDoc), nil
	}
	res, rErr := p.fetchResourceV59(ctx, st.pl.Partition, st.access, st.pl.UID, st.domain)
	return dosage, payment, res, rErr
}

func (p *Plugin) queryWBBillingWithRetry(ctx context.Context, accID string, st *wbRefreshState) (map[string]any, map[string]any, map[string]any, error) {
	dosageDoc, paymentDoc, resDoc, resErr := p.queryWBBillingOnce(ctx, st)
	if resErr != nil && isWBQuotaUnauthorizedError(resErr.Error()) && p.tryRefreshWBToken(ctx, st) {
		dosageDoc, paymentDoc, resDoc, resErr = p.queryWBBillingOnce(ctx, st)
	} else if resErr != nil && isWBTransientBillingError(resErr) {
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
			dosageDoc, paymentDoc, resDoc, resErr = p.queryWBBillingOnce(ctx, st)
		}
	}
	if resErr != nil && isWBQuotaRateLimitedError(resErr.Error()) {
		p.svc.Host.RecordRateLimit(PlatformID, accID, 0, "workbuddy_429", true)
	} else if resErr == nil {
		p.svc.Host.ClearAccountBackoff(PlatformID, accID)
	}
	return dosageDoc, paymentDoc, resDoc, resErr
}

func (p *Plugin) finalizeWBRefreshMutation(acc spi.StoredAccount, idPtr, dnPtr *string, st *wbRefreshState, dosageDoc, paymentDoc, resDoc map[string]any, resErr error) spi.AccountMutation {
	var profileMap map[string]any
	if st.creds.ProfileRaw != "" {
		_ = json.Unmarshal([]byte(st.creds.ProfileRaw), &profileMap)
	}
	quota := buildWorkBuddyQuota(resDoc, dosageDoc, paymentDoc, profileMap, time.Now().UnixMilli())
	if resErr == nil && resDoc != nil {
		bundle := map[string]any{"userResource": resDoc}
		if dosageDoc != nil {
			bundle["dosage"] = dosageDoc
		}
		if paymentDoc != nil {
			bundle["paymentType"] = paymentDoc
		}
		if b, err := json.Marshal(bundle); err == nil {
			st.creds.QuotaRaw, st.credsChanged = string(b), true
		}
		if quota.PaymentType != "" {
			st.pl.PaymentType = quota.PaymentType
		}
	}
	var errMsg string
	reauth := false
	if resErr != nil {
		var classified string
		reauth, classified = classifyQuotaRefreshError(st.tokenRefreshErr, resErr, st.refresh != "")
		errMsg = logging.RedactSecrets(classified)
	}
	mut := spi.AccountMutation{
		Identity: idPtr, DisplayName: dnPtr,
		QuotaError: hostenv.StrPtr(errMsg), Payload: hostenv.MustMarshalJSON(st.pl), TouchedRefreshed: true,
	}
	if resErr == nil {
		mut.RequiresReauth, mut.ReauthReason, mut.Quota = hostenv.BoolPtr(false), hostenv.StrPtr(""), hostenv.MustMarshalJSON(quota)
	} else {
		if reauth {
			mut.RequiresReauth, mut.ReauthReason = hostenv.BoolPtr(true), hostenv.StrPtr(errMsg)
		}
		if len(acc.Quota) == 0 {
			mut.Quota = hostenv.MustMarshalJSON(quota)
		}
	}
	if st.credsChanged {
		sealed := p.sealCredentials(*st.creds)
		mut.CredentialsSealed = &sealed
	}
	return mut
}

func (p *Plugin) fetchResourceV59(ctx context.Context, partition, access, uid, domain string) (map[string]any, error) {
	reqCtx, cancel := context.WithTimeout(ctx, wbResourceTotalTimeout)
	defer cancel()
	dateStr := time.Now().Format("2006-01-02")
	var (
		wg          sync.WaitGroup
		summaryData map[string]any
		paidItems   []any
		freeItems   []any
		errMu       sync.Mutex
		firstErr    error
	)
	recErr := func(err error) {
		if err == nil {
			return
		}
		errMu.Lock()
		if firstErr == nil {
			firstErr = err
			cancel()
		}
		errMu.Unlock()
	}
	wg.Add(3)
	go func() {
		defer wg.Done()
		d, _, err := p.postMeterRoute(reqCtx, partition, "get-user-resource-summary", map[string]any{}, access, uid, domain)
		if err != nil {
			recErr(err)
			return
		}
		summaryData = d
	}()
	go func() {
		defer wg.Done()
		items, err := p.fetchMeterPackageGroup(reqCtx, partition, true, dateStr, access, uid, domain)
		if err != nil {
			recErr(err)
			return
		}
		paidItems = items
	}()
	go func() {
		defer wg.Done()
		items, err := p.fetchMeterPackageGroup(reqCtx, partition, false, dateStr, access, uid, domain)
		if err != nil {
			recErr(err)
			return
		}
		freeItems = items
	}()
	wg.Wait()
	if firstErr != nil {
		if errors.Is(reqCtx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
			return nil, errors.New("BUDDY_RESOURCE_TIMEOUT")
		}
		return nil, firstErr
	}
	if summaryData == nil {
		return nil, errors.New("BUDDY_RESOURCE_SUMMARY_MISSING")
	}
	if !specForPartition(partition).IsCN {
		if pkgs, ok := summaryData["Packages"].([]any); !ok || pkgs == nil {
			if pkgsAlt, okAlt := summaryData["packages"].([]any); !okAlt || pkgsAlt == nil {
				return nil, errors.New("BUDDY_RESOURCE_SUMMARY_MISSING")
			}
		}
	}
	return mergeWBResourceV59(summaryData, paidItems, freeItems), nil
}

func (p *Plugin) postMeterRoute(ctx context.Context, partition, route string, body map[string]any, access, uid, domain string) (map[string]any, int, error) {
	spec := specForPartition(partition)
	maxAttempts := 1
	if !spec.IsCN {
		maxAttempts = 2
	}
	var lastErr error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if attempt > 0 {
			timer := time.NewTimer(150 * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, 0, ctx.Err()
			case <-timer.C:
			}
		}
		req, err := p.newRequestFor(ctx, partition, http.MethodPost, "/billing/meter/"+route, body, access, uid, "", domain, false)
		if err != nil {
			return nil, 0, err
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Accept-Language", spec.AcceptLang)
		resp, err := p.svc.Host.HTTPClient().Do(req)
		if err != nil {
			lastErr = fmt.Errorf("BUDDY_RESOURCE_NETWORK: %w", err)
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
			lastErr = fmt.Errorf("BUDDY_RESOURCE_HTTP: %s %d", route, resp.StatusCode)
			if resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests {
				continue
			}
			return nil, 0, lastErr
		}
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, wbResourceMaxRespBytes+1))
		_ = resp.Body.Close()
		if readErr != nil || len(raw) > wbResourceMaxRespBytes {
			return nil, 0, errors.New("BUDDY_RESOURCE_RESPONSE_LIMIT")
		}
		var doc map[string]any
		if err = json.Unmarshal(raw, &doc); err != nil {
			return nil, 0, fmt.Errorf("BUDDY_RESOURCE_JSON: %w", err)
		}
		if code, ok := hostenv.JSONInt64Field(doc, "code"); ok && code != 0 && code != 200 {
			return nil, 0, fmt.Errorf("BUDDY_RESOURCE_API: %s %d", route, code)
		}
		data, ok := doc["data"].(map[string]any)
		if !ok || data == nil {
			return nil, 0, errors.New("BUDDY_RESOURCE_DATA_MISSING")
		}
		return data, len(raw), nil
	}
	return nil, 0, lastErr
}

func (p *Plugin) fetchMeterPackageGroup(ctx context.Context, partition string, paid bool, dateStr, access, uid, domain string) ([]any, error) {
	route, codes := "get-user-resource-free-packages", wbFreePackageCodes
	if paid {
		route, codes = "get-user-resource-paid-packages", wbPaidPackageCodes
	}
	var items []any
	var totalCount int64
	hasTotal, totalBytes := false, 0
	for page := 1; page <= wbResourceMaxPages; page++ {
		body := map[string]any{"PageNumber": page, "PageSize": wbResourcePageSize, "PackageCodes": codes, "Status": []int{0, 3}}
		if paid {
			body["NeedRenewInfo"] = true
		} else {
			body["SlicePeriodStartTime"], body["SlicePeriodEndTime"] = dateStr+" 00:00:00", dateStr+" 23:59:59"
		}
		data, size, err := p.postMeterRoute(ctx, partition, route, body, access, uid, domain)
		if err != nil {
			return nil, err
		}
		totalBytes += size
		if totalBytes > wbResourceMaxGroupBytes {
			return nil, errors.New("BUDDY_RESOURCE_GROUP_LIMIT")
		}
		var accounts []any
		if rawAccs, exists := data["Accounts"]; exists && rawAccs != nil {
			arr, ok := rawAccs.([]any)
			if !ok {
				return nil, errors.New("BUDDY_RESOURCE_ACCOUNTS_INVALID")
			}
			accounts = arr
		}
		if len(accounts) > wbResourcePageSize {
			return nil, errors.New("BUDDY_RESOURCE_PAGE_LIMIT")
		}
		if rt, ok := data["TotalCount"]; ok && rt != nil {
			switch v := rt.(type) {
			case float64:
				if v > 0 && !hasTotal {
					totalCount, hasTotal = int64(v), true
				}
			case string:
				if n, e := strconv.ParseInt(strings.TrimSpace(v), 10, 64); e == nil && n > 0 && !hasTotal {
					totalCount, hasTotal = n, true
				}
			}
		}
		if hasTotal && totalCount > int64(wbResourcePageSize*wbResourceMaxPages) {
			return nil, errors.New("BUDDY_RESOURCE_PAGE_LIMIT")
		}
		items = append(items, accounts...)
		if hasTotal {
			if int64(len(items)) >= totalCount {
				return items, nil
			}
			if len(accounts) == 0 {
				return nil, errors.New("BUDDY_RESOURCE_INCOMPLETE")
			}
		} else if len(accounts) < wbResourcePageSize {
			return items, nil
		}
	}
	return nil, errors.New("BUDDY_RESOURCE_INCOMPLETE")
}

func (p *Plugin) postBilling(ctx context.Context, partition, path string, body any, access, uid, entID, domain string) (map[string]any, error) {
	req, err := p.newRequestFor(ctx, partition, http.MethodPost, path, body, access, uid, entID, domain, false)
	if err != nil {
		return nil, err
	}
	resp, err := p.svc.Host.HTTPClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.T("workbuddy.reqPathFailed", path), err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	var doc map[string]any
	if err = json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.T("workbuddy.parsePathRespFailed", path, resp.StatusCode), err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, errors.New(i18n.T("workbuddy.reqPathHTTP", path, resp.StatusCode, spi.NonEmptyOr(hostenv.FirstString(doc, "message", "msg"), "unknown")))
	}
	if code, ok := hostenv.JSONInt64Field(doc, "code"); ok && code != 0 && code != 200 {
		return nil, errors.New(i18n.T("workbuddy.reqPathCode", path, code, spi.NonEmptyOr(hostenv.FirstString(doc, "message", "msg"), "unknown")))
	}
	return doc, nil
}
