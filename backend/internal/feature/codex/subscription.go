package codex

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
)

type accountCheckMeta struct {
	AccountID               string
	PlanType                string
	SubscriptionActiveUntil string
	AccountName             string
	AccountStructure        string
	FreeWithoutActiveSub    bool
}

func parseSubscriptionUnix(raw string) (int64, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, false
	}
	if ts, err := strconv.ParseInt(trimmed, 10, 64); err == nil {
		if ts >= 1_000_000_000_000 {
			ts /= 1000
		}
		return ts, ts > 0
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(layout, trimmed); err == nil {
			return t.Unix(), true
		}
	}
	return 0, false
}

func isSubscriptionMissingOrExpired(raw string, nowSec int64) bool {
	ts, ok := parseSubscriptionUnix(raw)
	return !ok || ts <= nowSec
}

type accountCheckEntry struct {
	key  string
	node map[string]any
}

func collectAccountCheckEntries(doc any) []accountCheckEntry {
	var entries []accountCheckEntry
	if m, ok := doc.(map[string]any); ok {
		switch accs := m["accounts"].(type) {
		case map[string]any:
			for k, v := range accs {
				if vm, ok := v.(map[string]any); ok {
					entries = append(entries, accountCheckEntry{key: strings.TrimSpace(k), node: vm})
				}
			}
		case []any:
			for _, v := range accs {
				if vm, ok := v.(map[string]any); ok {
					entries = append(entries, accountCheckEntry{node: vm})
				}
			}
		}
	} else if arr, ok := doc.([]any); ok {
		for _, v := range arr {
			if vm, ok := v.(map[string]any); ok {
				entries = append(entries, accountCheckEntry{node: vm})
			}
		}
	}
	return entries
}

func extractAccountCheckParts(e accountCheckEntry) (map[string]any, map[string]any) {
	accObj, _ := e.node["account"].(map[string]any)
	if accObj == nil {
		accObj = e.node
	}
	ent, _ := e.node["entitlement"].(map[string]any)
	return accObj, ent
}

func accountCheckWorkspaceID(e accountCheckEntry, expectedAccID string) string {
	accObj, _ := extractAccountCheckParts(e)
	if id := hostenv.FirstString(accObj, "account_id", "id", "chatgpt_account_id", "workspace_id"); id != "" {
		return id
	}
	if expectedAccID != "" && strings.EqualFold(e.key, expectedAccID) {
		return expectedAccID
	}
	return ""
}

func accountCheckPlan(e accountCheckEntry) string {
	accObj, ent := extractAccountCheckParts(e)
	if ent != nil {
		if sp := hostenv.FirstString(ent, "subscription_plan"); sp != "" {
			return sp
		}
	}
	return hostenv.FirstString(accObj, "plan_type", "planType")
}

func (p *Plugin) fetchAccountCheck(ctx context.Context, accessToken, chatgptAccountID, preferredOrgID string) accountCheckMeta {
	if strings.TrimSpace(p.CheckURL) == "" || accessToken == "" {
		return accountCheckMeta{}
	}
	checkURL := appendTimezoneOffsetQuery(p.CheckURL)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, checkURL, nil)
	if err != nil {
		return accountCheckMeta{}
	}
	applyWebCheckHeaders(req, accessToken, chatgptAccountID, "/backend-api/accounts/check/v4-2023-04-27")
	resp, err := p.svc.Host.HTTPClient().Do(req)
	if err != nil {
		return accountCheckMeta{}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return accountCheckMeta{}
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	var doc any
	if json.Unmarshal(raw, &doc) != nil {
		return accountCheckMeta{}
	}
	entries := collectAccountCheckEntries(doc)
	if len(entries) == 0 {
		return accountCheckMeta{}
	}
	accID := strings.TrimSpace(chatgptAccountID)
	selected, orgMatched := selectAccountCheckEntry(entries, strings.TrimSpace(preferredOrgID), accID)
	return buildAccountCheckMeta(*selected, accID, orgMatched)
}

func appendTimezoneOffsetQuery(checkURL string) string {
	parsed, err := url.Parse(checkURL)
	if err != nil {
		return checkURL
	}
	q := parsed.Query()
	if q.Get("timezone_offset_min") == "" {
		_, offsetSec := time.Now().Zone()
		q.Set("timezone_offset_min", strconv.Itoa(-offsetSec/60))
		parsed.RawQuery = q.Encode()
		return parsed.String()
	}
	return checkURL
}

func applyWebCheckHeaders(req *http.Request, accessToken, chatgptAccountID, targetPath string) {
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Referer", webReferer)
	req.Header.Set("User-Agent", webUserAgent)
	req.Header.Set("x-openai-target-path", targetPath)
	req.Header.Set("x-openai-target-route", targetPath)
	if chatgptAccountID != "" {
		req.Header.Set("ChatGPT-Account-Id", chatgptAccountID)
	}
}

func selectAccountCheckEntry(entries []accountCheckEntry, orgID, accID string) (*accountCheckEntry, bool) {
	if orgID != "" {
		for i := range entries {
			if strings.EqualFold(entries[i].key, orgID) {
				return &entries[i], true
			}
		}
	}
	if accID != "" {
		for i := range entries {
			if strings.EqualFold(accountCheckWorkspaceID(entries[i], accID), accID) {
				return &entries[i], false
			}
		}
	}
	for i := range entries {
		accObj, _ := extractAccountCheckParts(entries[i])
		if isDef, _ := accObj["is_default"].(bool); isDef {
			return &entries[i], false
		}
	}
	for i := range entries {
		if plan := accountCheckPlan(entries[i]); plan != "" && !strings.EqualFold(plan, "free") {
			return &entries[i], false
		}
	}
	for i := range entries {
		if entries[i].key != "default" {
			return &entries[i], false
		}
	}
	return &entries[0], false
}

func buildAccountCheckMeta(selected accountCheckEntry, accID string, orgMatched bool) accountCheckMeta {
	resolvedAccID := accountCheckWorkspaceID(selected, accID)
	if accID != "" && resolvedAccID != "" && !strings.EqualFold(resolvedAccID, accID) && !orgMatched {
		return accountCheckMeta{AccountID: accID}
	}
	accObj, ent := extractAccountCheckParts(selected)
	meta := accountCheckMeta{
		AccountID:        spi.NonEmptyOr(resolvedAccID, accID),
		AccountName:      hostenv.FirstString(accObj, "name"),
		AccountStructure: hostenv.FirstString(accObj, "structure"),
	}
	if ent != nil {
		meta.SubscriptionActiveUntil = hostenv.FirstString(ent, "expires_at", "active_until")
	}
	if meta.SubscriptionActiveUntil == "" {
		meta.SubscriptionActiveUntil = hostenv.FirstString(accObj, "expires_at", "active_until")
	}
	accPlan := hostenv.FirstString(accObj, "plan_type", "planType")
	entPlan := ""
	if ent != nil {
		entPlan = hostenv.FirstString(ent, "subscription_plan")
	}
	nowSec := time.Now().Unix()
	if isSubscriptionMissingOrExpired(meta.SubscriptionActiveUntil, nowSec) && strings.EqualFold(accPlan, "free") {
		meta.PlanType = accPlan
	} else {
		meta.PlanType = spi.NonEmptyOr(entPlan, accPlan)
	}
	meta.FreeWithoutActiveSub = strings.EqualFold(meta.PlanType, "free") && isSubscriptionMissingOrExpired(meta.SubscriptionActiveUntil, nowSec)
	return meta
}

func (p *Plugin) fetchSubscriptions(ctx context.Context, accessToken, chatgptAccountID string) accountCheckMeta {
	if strings.TrimSpace(p.SubscriptionsURL) == "" || accessToken == "" {
		return accountCheckMeta{}
	}
	subURL := p.SubscriptionsURL
	if chatgptAccountID != "" {
		if parsed, err := url.Parse(subURL); err == nil {
			q := parsed.Query()
			if q.Get("account_id") == "" {
				q.Set("account_id", chatgptAccountID)
				parsed.RawQuery = q.Encode()
				subURL = parsed.String()
			}
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, subURL, nil)
	if err != nil {
		return accountCheckMeta{}
	}
	applyWebCheckHeaders(req, accessToken, chatgptAccountID, "/backend-api/subscriptions")
	resp, err := p.svc.Host.HTTPClient().Do(req)
	if err != nil {
		return accountCheckMeta{}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return accountCheckMeta{}
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 128*1024))
	var doc map[string]any
	if json.Unmarshal(raw, &doc) != nil {
		return accountCheckMeta{}
	}
	var meta accountCheckMeta
	meta.PlanType = hostenv.FirstString(doc, "subscription_plan", "plan_type")
	meta.SubscriptionActiveUntil = hostenv.FirstString(doc, "active_until", "expires_at", "current_period_end")
	if meta.PlanType == "" || meta.SubscriptionActiveUntil == "" {
		if items, ok := doc["subscriptions"].([]any); ok {
			for _, it := range items {
				if m, ok := it.(map[string]any); ok {
					meta.PlanType = spi.NonEmptyOr(meta.PlanType, hostenv.FirstString(m, "subscription_plan", "plan_type"))
					meta.SubscriptionActiveUntil = spi.NonEmptyOr(meta.SubscriptionActiveUntil, hostenv.FirstString(m, "active_until", "expires_at", "current_period_end"))
				}
			}
		}
	}
	return meta
}
