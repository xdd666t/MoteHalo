package codebuddy

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/feature/codebuddy/wxide"
)

const (
	cbV59PageSize = 200
	cbV59MaxPages = 10
	cbV59Timeout  = 25 * time.Second
)

var (
	cbPaidPackageCodes = wxide.PaidPackageCodes
	cbFreePackageCodes = wxide.FreePackageCodes
)

type localSessionInfo struct {
	AccessToken  string
	RefreshToken string
	UID          string
	Domain       string
	ExpiresAt    int64
}

func (p *Plugin) readLocalSessionFromRoot(dataRoot, partition string) (localSessionInfo, error) {
	spec := specForPartition(partition)
	raw, ok, err := hostenv.ReadVSCodeSecretStorageForApp(dataRoot, spec.SafeStorageHints, codebuddySecretExtID, spec.SecretKey)
	if err != nil || !ok || strings.TrimSpace(raw) == "" {
		return localSessionInfo{}, err
	}
	var obj map[string]any
	if json.Unmarshal([]byte(raw), &obj) == nil && obj != nil {
		rawTok := hostenv.FirstString(obj, "token", "accessToken")
		rt := hostenv.FirstString(obj, "refreshToken")
		dom := hostenv.FirstString(obj, "domain")
		expAt, _ := hostenv.JSONInt64Field(obj, "expiresAt")
		var uid string
		if authObj, aOk := obj["auth"].(map[string]any); aOk {
			if rawTok == "" {
				rawTok = hostenv.FirstString(authObj, "accessToken")
			}
			rt = spi.NonEmptyOr(rt, hostenv.FirstString(authObj, "refreshToken"))
			dom = spi.NonEmptyOr(dom, hostenv.FirstString(authObj, "domain"))
			if expAt <= 0 {
				expAt, _ = hostenv.JSONInt64Field(authObj, "expiresAt")
			}
		}
		if accObj, acOk := obj["account"].(map[string]any); acOk {
			uid = hostenv.FirstString(accObj, "uid", "id")
		}
		tokUID, cleanTok := splitUIDAndToken(rawTok)
		if uid == "" {
			uid = tokUID
		}
		return localSessionInfo{
			AccessToken:  cleanTok,
			RefreshToken: rt,
			UID:          uid,
			Domain:       dom,
			ExpiresAt:    expAt,
		}, nil
	}
	tokUID, cleanTok := splitUIDAndToken(raw)
	return localSessionInfo{AccessToken: cleanTok, UID: tokUID}, nil
}

func isCBTransientError(err error) bool {
	if err == nil {
		return false
	}
	if se, ok := err.(*statusErr); ok {
		return se.status == http.StatusRequestTimeout || se.status == http.StatusTooManyRequests || se.status >= 500
	}
	low := strings.ToLower(err.Error())
	for _, kw := range []string{"timeout", "connection reset", "eof", "temporarily unavailable", "http 408", "http 429", "http 500", "http 502", "http 503", "http 504"} {
		if strings.Contains(low, kw) {
			return true
		}
	}
	return false
}

func (p *Plugin) fetchMeterV59PackageGroup(ctx context.Context, pl Payload, accessToken string, paid bool, dateStr string) ([]map[string]any, int, error) {
	path, codes := "/billing/meter/get-user-resource-free-packages", cbFreePackageCodes
	if paid {
		path, codes = "/billing/meter/get-user-resource-paid-packages", cbPaidPackageCodes
	}
	var out []map[string]any
	var totalCount int64
	hasTotal := false
	for page := 1; page <= cbV59MaxPages; page++ {
		body := map[string]any{"PageNumber": page, "PageSize": cbV59PageSize, "PackageCodes": codes, "Status": []int{0, 3}}
		if paid {
			body["NeedRenewInfo"] = true
		} else {
			body["SlicePeriodStartTime"], body["SlicePeriodEndTime"] = dateStr+" 00:00:00", dateStr+" 23:59:59"
		}
		doc, status, err := p.postBillingMeter(ctx, pl, accessToken, path, body)
		if err != nil {
			return nil, status, err
		}
		data, _ := doc["data"].(map[string]any)
		if data == nil {
			return nil, status, errors.New("empty v59 data")
		}
		var accounts []any
		if rawAccs, exists := data["Accounts"]; exists && rawAccs != nil {
			arr, ok := rawAccs.([]any)
			if !ok {
				return nil, status, errors.New("BUDDY_RESOURCE_ACCOUNTS_INVALID")
			}
			accounts = arr
		}
		if len(accounts) > cbV59PageSize {
			return nil, status, errors.New("BUDDY_RESOURCE_PAGE_LIMIT")
		}
		if tc, ok := data["TotalCount"]; ok && tc != nil && !hasTotal {
			switch v := tc.(type) {
			case float64:
				if v > 0 {
					totalCount, hasTotal = int64(v), true
				}
			case string:
				if n, e := strconv.ParseInt(strings.TrimSpace(v), 10, 64); e == nil && n > 0 {
					totalCount, hasTotal = n, true
				}
			}
		}
		if hasTotal && totalCount > int64(cbV59PageSize*cbV59MaxPages) {
			return nil, status, errors.New("BUDDY_RESOURCE_PAGE_LIMIT")
		}
		for _, el := range accounts {
			if m, ok := el.(map[string]any); ok {
				out = append(out, m)
			}
		}
		if hasTotal {
			if int64(len(out)) >= totalCount {
				return out, http.StatusOK, nil
			}
			if len(accounts) == 0 {
				return nil, status, errors.New("BUDDY_RESOURCE_INCOMPLETE")
			}
		} else if len(accounts) < cbV59PageSize {
			return out, http.StatusOK, nil
		}
	}
	if hasTotal && int64(len(out)) < totalCount {
		return nil, http.StatusOK, errors.New("BUDDY_RESOURCE_INCOMPLETE")
	}
	return out, http.StatusOK, nil
}

// fetchQuotaV59 并行拉取 CodeBuddy v5.9 三路由资源包（summary + paid + free 去重）以及 CN dosage/paymentType。
// 当上游不支持 v5.9 路由（如 404/405/501）时返回 okFallback=true 交由旧 /v2/billing/meter/get-user-resource 兜底。
func (p *Plugin) fetchQuotaV59(ctx context.Context, pl Payload, accessToken string) (Quota, bool, error) {
	reqCtx, cancel := context.WithTimeout(ctx, cbV59Timeout)
	defer cancel()
	dateStr := time.Now().Format("2006-01-02")

	var (
		wg          sync.WaitGroup
		paidItems   []map[string]any
		freeItems   []map[string]any
		dosageDoc   map[string]any
		paymentDoc  map[string]any
		errMu       sync.Mutex
		firstStatus int
		firstErr    error
	)
	recErr := func(st int, err error) {
		if err == nil {
			return
		}
		errMu.Lock()
		if firstErr == nil {
			firstStatus = st
			firstErr = err
			cancel()
		}
		errMu.Unlock()
	}

	wg.Add(3)
	go func() {
		defer wg.Done()
		_, st, err := p.postBillingMeter(reqCtx, pl, accessToken, "/billing/meter/get-user-resource-summary", map[string]any{})
		if err != nil {
			recErr(st, err)
		}
	}()
	go func() {
		defer wg.Done()
		items, st, err := p.fetchMeterV59PackageGroup(reqCtx, pl, accessToken, true, dateStr)
		if err != nil {
			recErr(st, err)
			return
		}
		paidItems = items
	}()
	go func() {
		defer wg.Done()
		items, st, err := p.fetchMeterV59PackageGroup(reqCtx, pl, accessToken, false, dateStr)
		if err != nil {
			recErr(st, err)
			return
		}
		freeItems = items
	}()
	if specForPartition(pl.Partition).IsCN {
		wg.Add(2)
		go func() {
			defer wg.Done()
			dosageDoc, _, _ = p.postBillingMeter(reqCtx, pl, accessToken, "/v2/billing/meter/get-dosage-notify", map[string]any{})
		}()
		go func() {
			defer wg.Done()
			paymentDoc, _, _ = p.postBillingMeter(reqCtx, pl, accessToken, "/v2/billing/meter/get-payment-type", map[string]any{})
		}()
	}
	wg.Wait()

	if firstErr != nil {
		if firstStatus == http.StatusNotFound || firstStatus == http.StatusMethodNotAllowed || firstStatus == http.StatusNotImplemented {
			return Quota{}, true, nil
		}
		return Quota{}, false, &statusErr{status: firstStatus, msg: i18n.T("codebuddy.fetchV59QuotaFailed", firstErr.Error())}
	}

	seen := make(map[string]struct{}, len(paidItems)+len(freeItems))
	merged := make([]map[string]any, 0, len(paidItems)+len(freeItems))
	for _, list := range [][]map[string]any{paidItems, freeItems} {
		for _, item := range list {
			resID := hostenv.FirstStringOrNumber(item, "ResourceId", "resourceId")
			if resID != "" {
				if _, dup := seen[resID]; dup {
					continue
				}
				seen[resID] = struct{}{}
			}
			merged = append(merged, item)
		}
	}
	q := buildCodeBuddyQuotaFromItems(merged, pl.PlanType, dosageDoc, paymentDoc, time.Now().UnixMilli())
	return q, false, nil
}
