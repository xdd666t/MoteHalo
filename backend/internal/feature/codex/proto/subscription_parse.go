package proto

import (
	"encoding/json"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
)

// SubscriptionMeta 封装只读订阅检查接口解析出的工作区与订阅到期元数据。
type SubscriptionMeta struct {
	AccountID               string
	PlanType                string
	SubscriptionActiveUntil string
	AccountName             string
	AccountStructure        string
	FreeWithoutActiveSub    bool
}

type accountCheckEntry struct {
	key  string
	node map[string]any
}

// ParseAccountCheckMeta 解析 ChatGPT `/backend-api/accounts/check` 响应中的目标工作区订阅元数据。
func ParseAccountCheckMeta(raw []byte, chatgptAccountID, preferredOrgID string, nowMs int64) SubscriptionMeta {
	var doc any
	if json.Unmarshal(raw, &doc) != nil {
		return SubscriptionMeta{}
	}
	entries := collectAccountCheckEntries(doc)
	if len(entries) == 0 {
		return SubscriptionMeta{}
	}
	accID := strings.TrimSpace(chatgptAccountID)
	selected, orgMatched := selectAccountCheckEntry(entries, strings.TrimSpace(preferredOrgID), accID)
	return buildAccountCheckMeta(*selected, accID, orgMatched, nowMs)
}

// ParseWorkspaceSubscriptionMeta 解析 `/backend-api/subscriptions?account_id=...` 响应中的真实到期时间。
func ParseWorkspaceSubscriptionMeta(raw []byte, chatgptAccountID string) SubscriptionMeta {
	var doc map[string]any
	if json.Unmarshal(raw, &doc) != nil {
		return SubscriptionMeta{}
	}
	until := hostenv.FirstString(doc, "active_until", "expires_at", "current_period_end")
	if ParseSubscriptionUntilMs(until) <= 0 {
		until = ""
	}
	return SubscriptionMeta{
		AccountID:               strings.TrimSpace(chatgptAccountID),
		PlanType:                hostenv.FirstString(doc, "subscription_plan", "plan_type"),
		SubscriptionActiveUntil: until,
	}
}

func collectAccountCheckEntries(doc any) []accountCheckEntry {
	var out []accountCheckEntry
	if m, ok := doc.(map[string]any); ok {
		switch accs := m["accounts"].(type) {
		case map[string]any:
			for k, v := range accs {
				if vm, ok := v.(map[string]any); ok {
					out = append(out, accountCheckEntry{key: strings.TrimSpace(k), node: vm})
				}
			}
		case []any:
			for _, v := range accs {
				if vm, ok := v.(map[string]any); ok {
					out = append(out, accountCheckEntry{node: vm})
				}
			}
		}
	}
	return out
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

func selectAccountCheckEntry(entries []accountCheckEntry, orgID, accID string) (*accountCheckEntry, bool) {
	for i := range entries {
		if orgID != "" && strings.EqualFold(entries[i].key, orgID) {
			return &entries[i], true
		}
	}
	for i := range entries {
		if accID != "" && strings.EqualFold(accountCheckWorkspaceID(entries[i], accID), accID) {
			return &entries[i], false
		}
	}
	for i := range entries {
		accObj, _ := extractAccountCheckParts(entries[i])
		if isDef, _ := accObj["is_default"].(bool); isDef {
			return &entries[i], false
		}
	}
	for i := range entries {
		accObj, ent := extractAccountCheckParts(entries[i])
		plan := hostenv.FirstString(accObj, "plan_type", "planType")
		if ent != nil {
			plan = spi.NonEmptyOr(hostenv.FirstString(ent, "subscription_plan"), plan)
		}
		if plan != "" && !strings.EqualFold(plan, "free") {
			return &entries[i], false
		}
	}
	return &entries[0], false
}

func buildAccountCheckMeta(selected accountCheckEntry, accID string, orgMatched bool, nowMs int64) SubscriptionMeta {
	resolvedAccID := accountCheckWorkspaceID(selected, accID)
	if accID != "" && resolvedAccID != "" && !strings.EqualFold(resolvedAccID, accID) && !orgMatched {
		return SubscriptionMeta{AccountID: accID}
	}
	accObj, ent := extractAccountCheckParts(selected)
	until := ""
	if ent != nil {
		until = hostenv.FirstString(ent, "expires_at", "active_until")
	}
	if until == "" {
		until = hostenv.FirstString(accObj, "expires_at", "active_until")
	}
	if ParseSubscriptionUntilMs(until) <= 0 {
		until = ""
	}
	accPlan := hostenv.FirstString(accObj, "plan_type", "planType")
	entPlan := ""
	if ent != nil {
		entPlan = hostenv.FirstString(ent, "subscription_plan")
	}
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	expiredOrMissing := until == "" || ParseSubscriptionUntilMs(until) <= nowMs
	plan := spi.NonEmptyOr(entPlan, accPlan)
	if expiredOrMissing && strings.EqualFold(accPlan, "free") {
		plan = accPlan
	}
	return SubscriptionMeta{
		AccountID:               spi.NonEmptyOr(resolvedAccID, accID),
		AccountName:             hostenv.FirstString(accObj, "name"),
		AccountStructure:        hostenv.FirstString(accObj, "structure"),
		PlanType:                plan,
		SubscriptionActiveUntil: until,
		FreeWithoutActiveSub:    strings.EqualFold(plan, "free") && expiredOrMissing,
	}
}
