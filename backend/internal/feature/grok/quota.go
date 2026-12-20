package grok

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

func (p *Plugin) cliProxyGet(ctx context.Context, rawURL, accessToken string) (map[string]any, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, 0, err
	}
	ver := p.resolvedClientVersion()
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(accessToken))
	req.Header.Set("Accept", "application/json")
	req.Header.Set("x-xai-token-auth", "xai-grok-cli")
	req.Header.Set("x-grok-cli-version", ver)
	req.Header.Set("x-grok-client-version", ver)
	req.Header.Set("x-grok-client-surface", "grok-cli")
	req.Header.Set("x-grok-client-identifier", "motehalo-toolbox")
	req.Header.Set("User-Agent", "grok-cli/"+ver)

	resp, err := p.httpClient(ctx).Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, resp.StatusCode, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var obj map[string]any
	if err = json.Unmarshal(body, &obj); err != nil {
		return nil, resp.StatusCode, err
	}
	return obj, resp.StatusCode, nil
}

func (p *Plugin) webProxyGet(ctx context.Context, rawURL, accessToken, userID, ua string) (map[string]any, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(accessToken))
	req.Header.Set("Accept", "application/json")
	req.Header.Set("x-xai-token-auth", "xai-grok-cli")
	req.Header.Set("User-Agent", ua)
	if userID != "" {
		req.Header.Set("x-userid", userID)
	}
	resp, err := p.httpClient(ctx).Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, resp.StatusCode, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var obj map[string]any
	if err = json.NewDecoder(io.LimitReader(resp.Body, 512*1024)).Decode(&obj); err != nil {
		return nil, resp.StatusCode, err
	}
	return obj, resp.StatusCode, nil
}

func jsonNumber(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		if !math.IsNaN(x) && !math.IsInf(x, 0) {
			return x, true
		}
	case int64:
		return float64(x), true
	case int:
		return float64(x), true
	case string:
		if f, err := strconv.ParseFloat(strings.TrimSpace(x), 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
			return f, true
		}
	case map[string]any:
		if val, ok := x["val"]; ok {
			return jsonNumber(val)
		}
	}
	return 0, false
}

func jsonCents(v any) *float64 {
	if m, ok := v.(map[string]any); ok && len(m) == 0 {
		z := 0.0
		return &z
	}
	if f, ok := jsonNumber(v); ok {
		return &f
	}
	return nil
}

func parseRFC3339Ms(raw string) int64 {
	if s := strings.TrimSpace(raw); s != "" {
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			return t.UnixMilli()
		}
	}
	return 0
}

func nestedNum(v any, key string) *float64 {
	switch x := v.(type) {
	case map[string]any:
		if raw, ok := x[key]; ok {
			if f, fOk := jsonNumber(raw); fOk {
				return &f
			}
		}
		for _, child := range x {
			if got := nestedNum(child, key); got != nil {
				return got
			}
		}
	case []any:
		for _, el := range x {
			if got := nestedNum(el, key); got != nil {
				return got
			}
		}
	}
	return nil
}

func creditBagAmounts(v any) (used, total, remaining *float64) {
	if arr, ok := v.([]any); ok {
		for _, el := range arr {
			u, t, r := creditBagAmounts(el)
			if u != nil || t != nil || r != nil {
				return u, t, r
			}
		}
		return nil, nil, nil
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, nil, nil
	}
	pick := func(keys ...string) *float64 {
		for _, k := range keys {
			if f, fOk := jsonNumber(m[k]); fOk {
				return &f
			}
		}
		return nil
	}
	total = pick("total", "limit", "cap", "allocation", "amount")
	used = pick("used", "spent", "consumed", "usage")
	remaining = pick("remaining", "balance", "left")
	if total == nil && used == nil && remaining == nil {
		if sub, subOk := m["bags"]; subOk {
			return creditBagAmounts(sub)
		}
		if sub, subOk := m["items"]; subOk {
			return creditBagAmounts(sub)
		}
		return nil, nil, nil
	}
	if used == nil && total != nil && remaining != nil {
		u := math.Max(0, *total-*remaining)
		used = &u
	}
	if remaining == nil && total != nil && used != nil {
		r := math.Max(0, *total-*used)
		remaining = &r
	}
	return used, total, remaining
}

func activeSubscription(root map[string]any) map[string]any {
	if root == nil {
		return nil
	}
	if sub, ok := root["subscription"].(map[string]any); ok {
		return sub
	}
	arr, ok := root["subscriptions"].([]any)
	if !ok || len(arr) == 0 {
		return nil
	}
	var first map[string]any
	for _, el := range arr {
		m, mOk := el.(map[string]any)
		if !mOk {
			continue
		}
		if first == nil {
			first = m
		}
		st := hostenv.FirstString(m, "status")
		if st == "SUBSCRIPTION_STATUS_ACTIVE" || st == "SubscriptionStatusActive" {
			return m
		}
	}
	return first
}

func parseProductUsageItem(m map[string]any, productKey string) (ProductUsage, bool) {
	if m == nil {
		return ProductUsage{}, false
	}
	product := spi.NonEmptyOr(
		hostenv.FirstString(m, "product", "name", "productName", "productId"),
		strings.TrimSpace(productKey),
	)
	if product == "" {
		return ProductUsage{}, false
	}
	usageObj, _ := m["usage"].(map[string]any)
	used, total, remaining := creditBagAmounts(m)
	if used == nil && total == nil && remaining == nil && usageObj != nil {
		used, total, remaining = creditBagAmounts(usageObj)
	}
	var usagePct *float64
	pickPct := func(src map[string]any) *float64 {
		if src == nil {
			return nil
		}
		for _, k := range []string{"usagePercent", "usedPercent", "usage_percent", "used_percent"} {
			if raw, ok := src[k]; ok {
				if f, okNum := jsonNumber(raw); okNum {
					clamped := math.Min(100, math.Max(0, f))
					return &clamped
				}
			}
		}
		return nil
	}
	usagePct = pickPct(m)
	if usagePct == nil {
		usagePct = pickPct(usageObj)
	}
	if usagePct == nil && used != nil && total != nil && *total > 0 {
		pct := math.Min(100, math.Max(0, (math.Max(0, *used) / *total)*100.0))
		usagePct = &pct
	}
	return ProductUsage{
		Product:      product,
		UsagePercent: usagePct,
		Used:         used,
		Total:        total,
		Remaining:    remaining,
	}, true
}

func parseProductUsages(raw any) []ProductUsage {
	var out []ProductUsage
	switch v := raw.(type) {
	case []any:
		for _, el := range v {
			if m, ok := el.(map[string]any); ok {
				if item, okItem := parseProductUsageItem(m, ""); okItem {
					out = append(out, item)
				}
			}
		}
	case map[string]any:
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if m, ok := v[k].(map[string]any); ok {
				if item, okItem := parseProductUsageItem(m, k); okItem {
					out = append(out, item)
				}
			}
		}
	}
	return out
}

func isActiveGrokSub(sub map[string]any) bool {
	if sub == nil {
		return false
	}
	st := hostenv.FirstString(sub, "status")
	return st == "" || st == "SUBSCRIPTION_STATUS_ACTIVE" || st == "SubscriptionStatusActive" || strings.EqualFold(st, "active")
}

func parseGrokQuota(billing, subscriptions, cliUser, taskUsage map[string]any) Quota {
	cfg, period, userNode := extractGrokQuotaNodes(billing, cliUser)
	sub := firstActiveGrokSub(userNode, subscriptions, billing, cfg)
	tier := resolveGrokQuotaTier(userNode, sub, billing, cfg)
	unified, unifiedPtr, onDemandPtr := resolveGrokBillingFlags(billing, cfg)
	usedPct, hasRawPctKey := extractRawGrokUsedPct(cfg)
	weeklyUsed, weeklyTotal, usedPct := resolveGrokWeeklyUsage(billing, cfg, unified, usedPct)
	legacyTotal := jsonCents(cfg["monthlyLimit"])
	legacyUsed := jsonCents(cfg["used"])
	if usedPct == nil && !unified && legacyUsed != nil && legacyTotal != nil && *legacyTotal > 0 {
		p := math.Min(100, math.Max(0, (*legacyUsed / *legacyTotal)*100.0))
		usedPct = &p
	}
	periodType, periodStartMs, periodEndMs, usedPct := resolveGrokPeriodWindow(cfg, period, legacyTotal, hasRawPctKey, usedPct)

	q := Quota{
		Plan:                 normalizeGrokPlan(tier, AuthModeOAuth),
		SubscriptionStatus:   hostenv.FirstString(sub, "status"),
		IsUnifiedBillingUser: unifiedPtr,
		OnDemandEnabled:      onDemandPtr,
		PeriodType:           periodType,
		PeriodStartMs:        periodStartMs,
		PeriodEndMs:          periodEndMs,
		UsedPercent:          usedPct,
		WeeklyUsed:           weeklyUsed,
		WeeklyTotal:          weeklyTotal,
		OnDemandUsedCents:    jsonCents(cfg["onDemandUsed"]),
		OnDemandCapCents:     jsonCents(cfg["onDemandCap"]),
		PrepaidBalanceCents:  jsonCents(cfg["prepaidBalance"]),
		Products:             extractGrokProductUsages(billing, cfg),
		UpdatedAt:            time.Now().UnixMilli(),
	}
	if taskUsage != nil {
		q.FrequentUsage = nestedNum(taskUsage, "frequentUsage")
		q.FrequentLimit = nestedNum(taskUsage, "frequentLimit")
		q.OccasionalUsage = nestedNum(taskUsage, "occasionalUsage")
		q.OccasionalLimit = nestedNum(taskUsage, "occasionalLimit")
	}
	if usedPct != nil {
		q.HasUsage = true
		q.RemainingPercent = hostenv.ClampQuotaInt(int(math.Round(100.0 - *usedPct)))
	}
	return q
}

func extractGrokQuotaNodes(billing, cliUser map[string]any) (cfg, period, userNode map[string]any) {
	cfg = billing
	if c, ok := billing["config"].(map[string]any); ok {
		cfg = c
	}
	period, _ = cfg["currentPeriod"].(map[string]any)
	if period == nil {
		period, _ = cfg["current_period"].(map[string]any)
	}
	userNode = cliUser
	if cliUser != nil {
		if u, ok := cliUser["user"].(map[string]any); ok {
			userNode = u
		}
	}
	return cfg, period, userNode
}

func firstActiveGrokSub(nodes ...map[string]any) map[string]any {
	for _, n := range nodes {
		if sub := activeSubscription(n); sub != nil {
			return sub
		}
	}
	return nil
}

func resolveGrokQuotaTier(userNode, sub, billing, cfg map[string]any) string {
	tierSources := []map[string]any{userNode}
	if isActiveGrokSub(sub) {
		tierSources = append(tierSources, sub, billing, cfg)
	} else {
		tierSources = append(tierSources, billing, cfg, sub)
	}
	for _, m := range tierSources {
		if m != nil {
			if t := hostenv.FirstString(m, "subscriptionTier", "subscription_tier", "tier"); t != "" {
				return t
			}
		}
	}
	return ""
}

func resolveGrokBillingFlags(billing, cfg map[string]any) (bool, *bool, *bool) {
	var unifiedPtr, onDemandPtr *bool
	unified := false
	if v, ok := cfg["isUnifiedBillingUser"].(bool); ok {
		unified = v
		unifiedPtr = &v
	}
	if v, ok := billing["onDemandEnabled"].(bool); ok {
		onDemandPtr = &v
	} else if v, ok := billing["on_demand_enabled"].(bool); ok {
		onDemandPtr = &v
	}
	return unified, unifiedPtr, onDemandPtr
}

func extractRawGrokUsedPct(cfg map[string]any) (*float64, bool) {
	for _, key := range []string{"creditUsagePercent", "credit_usage_percent"} {
		rawPct, ok := cfg[key]
		if !ok || rawPct == nil {
			continue
		}
		if f, fOk := jsonNumber(rawPct); fOk {
			clamped := math.Min(100, math.Max(0, f))
			return &clamped, true
		}
		return nil, true
	}
	return nil, false
}

func resolveGrokWeeklyUsage(billing, cfg map[string]any, unified bool, usedPct *float64) (*float64, *float64, *float64) {
	var weeklyUsed, weeklyTotal *float64
	sources := []any{cfg["sharedPool"], cfg["weeklyCredits"], cfg["subscriptionCredits"], cfg["includedCredits"]}
	if !unified {
		sources = append(sources, cfg["credits"], billing["credits"], billing["usage"], billing["creditBalance"])
	}
	for _, src := range sources {
		if src == nil {
			continue
		}
		u, t, _ := creditBagAmounts(src)
		if weeklyUsed == nil && weeklyTotal == nil && (u != nil || t != nil) {
			weeklyUsed, weeklyTotal = u, t
		}
		if usedPct == nil && u != nil && t != nil && *t > 0 {
			p := math.Min(100, math.Max(0, (*u / *t)*100.0))
			usedPct = &p
		}
	}
	return weeklyUsed, weeklyTotal, usedPct
}

func resolveGrokPeriodWindow(cfg, period map[string]any, legacyTotal *float64, hasRawPctKey bool, usedPct *float64) (string, int64, int64, *float64) {
	periodType := hostenv.FirstString(period, "type")
	if periodType == "" && legacyTotal != nil && *legacyTotal > 0 {
		periodType = "USAGE_PERIOD_TYPE_MONTHLY"
	}
	periodStartMs := parseRFC3339Ms(spi.NonEmptyOr(hostenv.FirstString(period, "start"), hostenv.FirstString(cfg, "billingPeriodStart", "billing_period_start")))
	periodEndMs := parseRFC3339Ms(spi.NonEmptyOr(hostenv.FirstString(period, "end"), hostenv.FirstString(cfg, "billingPeriodEnd", "billing_period_end")))
	if usedPct == nil && !hasRawPctKey && periodStartMs > 0 && periodEndMs > 0 {
		switch strings.ToUpper(strings.TrimSpace(periodType)) {
		case "USAGE_PERIOD_TYPE_WEEKLY", "USAGE_PERIOD_TYPE_MONTHLY", "WEEKLY", "MONTHLY":
			zero := 0.0
			usedPct = &zero
		}
	}
	return periodType, periodStartMs, periodEndMs, usedPct
}

func extractGrokProductUsages(billing, cfg map[string]any) []ProductUsage {
	for _, src := range []any{cfg["productUsage"], cfg["product_usage"], cfg["products"], billing["productUsage"], billing["product_usage"]} {
		if src == nil {
			continue
		}
		if parsed := parseProductUsages(src); len(parsed) > 0 {
			return parsed
		}
	}
	return nil
}

func (p *Plugin) fetchQuotaBundle(ctx context.Context, pl Payload, accessToken string) (Quota, error) {
	billing, status, err := p.cliProxyGet(ctx, p.billingBase()+"/v1/billing?format=credits", accessToken)
	if err != nil {
		return Quota{}, &httpStatusErr{status: status, msg: i18n.T("grok.queryBillingFailedPrefix") + err.Error()}
	}
	cliUser, _, _ := p.cliProxyGet(ctx, p.billingBase()+"/v1/user?include=subscription", accessToken)
	subs, _, _ := p.webProxyGet(ctx, p.webBase()+"/rest/subscriptions", accessToken, pl.UserID, "grok-cli/"+p.resolvedClientVersion())
	tasks, _, _ := p.webProxyGet(ctx, p.webBase()+"/rest/tasks/usage", accessToken, pl.UserID, "Grok Build")
	return parseGrokQuota(billing, subs, cliUser, tasks), nil
}

func (p *Plugin) ensureFreshOAuthForSwitch(ctx context.Context, acc spi.StoredAccount, pl Payload, creds Credentials) (Payload, Credentials, error) {
	if pl.AuthMode == AuthModeAPIKey {
		return pl, creds, nil
	}
	nowSec := time.Now().Unix()
	needRefresh := creds.AccessToken == "" || (pl.ExpiresAt > 0 && nowSec >= pl.ExpiresAt-300)
	if !needRefresh || strings.TrimSpace(creds.RefreshToken) == "" {
		return pl, creds, nil
	}
	if p.svc.Proxy != nil {
		ctx = p.svc.Proxy.WithAccountProxy(ctx, PlatformID, acc.ID)
	}
	tr, err := p.refreshOIDCToken(ctx, creds.RefreshToken, pl.TokenEndpoint, pl.OIDCClientID)
	if err != nil {
		if strings.TrimSpace(creds.AccessToken) != "" && (pl.ExpiresAt == 0 || pl.ExpiresAt > nowSec+60) {
			return pl, creds, nil
		}
		return pl, creds, fmt.Errorf("%s: %w", i18n.T("grok.refreshBeforeSwitchFailed"), err)
	}
	if strings.TrimSpace(tr.AccessToken) != "" {
		creds.AccessToken = strings.TrimSpace(tr.AccessToken)
	}
	if strings.TrimSpace(tr.RefreshToken) != "" {
		creds.RefreshToken = strings.TrimSpace(tr.RefreshToken)
	}
	if tr.ExpiresIn > 0 {
		pl.ExpiresAt = time.Now().Unix() + tr.ExpiresIn
	}
	if p.svc.Store != nil && acc.ID != "" {
		sealed := p.sealCredentials(creds)
		_, _ = p.svc.Store.ApplyAccountMutation(ctx, acc.ID, spi.AccountMutation{
			CredentialsSealed: &sealed,
			Payload:           hostenv.MustMarshalJSON(pl),
		})
	}
	return pl, creds, nil
}
