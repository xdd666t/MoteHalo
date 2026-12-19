package codec

import (
	"math"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
)

type Quota struct {
	PlanLabel            string  `json:"planLabel"`
	IdentityStr          string  `json:"identityStr,omitempty"`
	UsageModel           string  `json:"usageModel"` // credits | fast_request | usd | unknown
	UsedPercent          int     `json:"usedPercent"`
	RemainingPercent     int     `json:"remainingPercent"`
	HasUsage             bool    `json:"hasUsage"`
	UsageExhausted       bool    `json:"usageExhausted,omitempty"`
	SpentUSD             float64 `json:"spentUsd,omitempty"`
	TotalUSD             float64 `json:"totalUsd,omitempty"`
	BasicQuota           float64 `json:"basicQuota,omitempty"`
	BasicUsage           float64 `json:"basicUsage,omitempty"`
	BonusQuota           float64 `json:"bonusQuota,omitempty"`
	BonusUsage           float64 `json:"bonusUsage,omitempty"`
	PayAsYouGoOpen       bool    `json:"payAsYouGoOpen,omitempty"`
	PayAsYouGoUSD        float64 `json:"payAsYouGoUsd,omitempty"`
	FastRequestUsed      float64 `json:"fastRequestUsed,omitempty"`
	FastRequestLimit     float64 `json:"fastRequestLimit,omitempty"`
	FastRequestAvailable float64 `json:"fastRequestAvailable,omitempty"`
	CreditsUsed          float64 `json:"creditsUsed,omitempty"`
	CreditsLimit         float64 `json:"creditsLimit,omitempty"`
	CreditsRemaining     float64 `json:"creditsRemaining,omitempty"`
	CreditsUnlimited     bool    `json:"creditsUnlimited,omitempty"`
	NextBillingAt        int64   `json:"nextBillingAt,omitempty"`
	ResetAt              int64   `json:"resetAt,omitempty"`
	UpdatedAt            int64   `json:"updatedAt"`
}

func IsTraeCreditsBilling(raw map[string]any) bool {
	for _, root := range collectTraeUsageRoots(raw) {
		if b, ok := root["is_credits_billing"].(bool); ok && b {
			return true
		}
	}
	return false
}

func collectTraeUsageRoots(raw map[string]any) []map[string]any {
	if raw == nil {
		return nil
	}
	out := []map[string]any{raw}
	for _, k := range []string{"data", "Result", "result", "payload", "user_current_entitlement_list", "ide_user_ent_usage"} {
		if m, ok := raw[k].(map[string]any); ok && m != nil {
			out = append(out, m)
		}
	}
	return out
}

func extractTraePacks(raw map[string]any) []map[string]any {
	for _, root := range collectTraeUsageRoots(raw) {
		if arr, ok := root["user_entitlement_pack_list"].([]any); ok {
			out := make([]map[string]any, 0, len(arr))
			for _, it := range arr {
				if m, ok := it.(map[string]any); ok {
					out = append(out, m)
				}
			}
			return out
		}
	}
	return nil
}

func traePackProductType(pack map[string]any) int {
	if base, ok := pack["entitlement_base_info"].(map[string]any); ok {
		if v, ok := hostenv.AnyFloat(base["product_type"]); ok {
			return int(v)
		}
	}
	if v, ok := hostenv.AnyFloat(pack["product_type"]); ok {
		return int(v)
	}
	return -1
}

func traePackQuotaObj(pack map[string]any) map[string]any {
	base, _ := pack["entitlement_base_info"].(map[string]any)
	if base == nil {
		return nil
	}
	if q, ok := base["quota"].(map[string]any); ok {
		return q
	}
	if pe, ok := base["product_extra"].(map[string]any); ok {
		for _, k := range []string{"subscription_extra", "package_extra"} {
			if se, ok := pe[k].(map[string]any); ok {
				if q, ok := se["quota"].(map[string]any); ok {
					return q
				}
			}
		}
	}
	return nil
}

func traeIdentityFromProductType(pt int) string {
	switch pt {
	case 100:
		return "CNExpress"
	case 6:
		return "Ultra"
	case 4, 5:
		return "Pro+"
	case 1, 9:
		return "Pro"
	case 8:
		return "Lite"
	case 0:
		return "Free"
	default:
		return ""
	}
}

func selectTraePrimaryPack(packs []map[string]any, isCN bool) map[string]any {
	order := []int{6, 4, 1, 9, 8, 0}
	if isCN {
		order = []int{100, 6, 5, 4, 1, 9, 8, 0}
	}
	for _, allowHidden := range []bool{false, true} {
		for _, want := range order {
			for _, pk := range packs {
				if hide, _ := pk["is_hide"].(bool); hide && !allowHidden {
					continue
				}
				if traePackProductType(pk) == want {
					return pk
				}
			}
		}
	}
	return nil
}

func ParseTraeQuota(isCN bool, usageRaw, entRaw, serverRaw map[string]any, fallbackPlan string, fallbackReset int64) *Quota {
	q := &Quota{PlanLabel: spi.NonEmptyOr(fallbackPlan, "UNKNOWN"), UsageModel: "usd", ResetAt: fallbackReset, UpdatedAt: time.Now().UnixMilli()}
	if isCN {
		q.UsageModel = "unknown"
	}
	resolveFallbackPlanLabel(q, entRaw, serverRaw)
	packs := extractTraePacks(usageRaw)
	if len(packs) == 0 {
		return q
	}
	if IsTraeCreditsBilling(usageRaw) {
		applyCreditsQuotaPacks(q, packs, isCN)
		return q
	}
	if isCN {
		applyCNFastRequestPacks(q, packs)
	}
	applyPrimaryPackQuota(q, packs, isCN)
	applyPayAsYouGoPacks(q, packs)
	return q
}

func resolveFallbackPlanLabel(q *Quota, entRaw, serverRaw map[string]any) {
	if entRaw != nil {
		if pl := hostenv.ExtractNestedString(entRaw, []string{"data", "user_pay_identity_str"}, []string{"user_pay_identity_str"}, []string{"entitlementInfo", "identityStr"}); pl != "" {
			q.PlanLabel = pl
		}
	}
	if q.PlanLabel == "UNKNOWN" && serverRaw != nil {
		if pl := hostenv.ExtractNestedString(serverRaw, []string{"entitlementInfo", "identityStr"}, []string{"identityStr"}); pl != "" {
			q.PlanLabel = pl
		}
	}
}

func applyPrimaryPackMeta(q *Quota, sel map[string]any, isCN bool) {
	if isCN {
		if desc := hostenv.FirstString(sel, "display_desc"); desc != "" {
			q.PlanLabel, q.IdentityStr = desc, desc
		}
	}
	if q.IdentityStr == "" {
		if id := traeIdentityFromProductType(traePackProductType(sel)); id != "" {
			q.PlanLabel, q.IdentityStr = id, id
		}
	}
	if rs := hostenv.ParseTimestampMs(sel["next_billing_time"]); rs > 0 {
		q.NextBillingAt = rs
	}
	if base, ok := sel["entitlement_base_info"].(map[string]any); ok {
		if end := hostenv.ParseTimestampMs(base["end_time"]); end > 0 {
			q.ResetAt = end
		}
	}
}

func applyCreditsQuotaPacks(q *Quota, packs []map[string]any, isCN bool) {
	var used, limit, rem float64
	known, unlimited := false, false
	for _, pack := range packs {
		if hide, _ := pack["is_hide"].(bool); hide {
			continue
		}
		pq := traePackQuotaObj(pack)
		pu, _ := pack["usage"].(map[string]any)
		capVal, hasCap := hostenv.AnyFloat(pq["credits_limit"])
		spent, _ := hostenv.AnyFloat(pu["credits_amount"])
		if hasCap && capVal == -1 {
			known, unlimited = true, true
		} else if hasCap && capVal > 0 {
			known = true
			limit += capVal
			rem += math.Max(capVal-spent, 0)
		}
		if hasCap && capVal > 0 {
			used += spent
		}
	}
	q.UsageModel, q.CreditsUsed, q.CreditsLimit, q.CreditsRemaining, q.CreditsUnlimited, q.HasUsage = "credits", used, limit, rem, unlimited, known
	if unlimited {
		q.RemainingPercent = 100
	} else if limit > 0 {
		pct := int(math.Round(hostenv.ClampFloat(used/limit*100, 0, 100)))
		q.UsedPercent, q.RemainingPercent, q.UsageExhausted = pct, 100-pct, rem <= 0
	}
	if sel := selectTraePrimaryPack(packs, isCN); sel != nil {
		applyPrimaryPackMeta(q, sel, isCN)
	}
}

func applyCNFastRequestPacks(q *Quota, packs []map[string]any) {
	var totalLimit, totalUsed float64
	hasFast, unlimited := false, false
	for _, pack := range packs {
		if hide, _ := pack["is_hide"].(bool); hide {
			continue
		}
		pq := traePackQuotaObj(pack)
		pu, _ := pack["usage"].(map[string]any)
		if lim, ok := hostenv.AnyFloat(pq["premium_model_fast_request_limit"]); ok {
			hasFast = true
			if lim == -1 {
				unlimited = true
			} else if lim > 0 {
				totalLimit += lim
			}
		}
		if u, ok := hostenv.AnyFloat(pu["premium_model_fast_amount"]); ok {
			hasFast = true
			totalUsed += u
		}
	}
	if !hasFast {
		return
	}
	q.UsageModel, q.FastRequestUsed, q.HasUsage = "fast_request", totalUsed, true
	if unlimited {
		q.FastRequestLimit, q.FastRequestAvailable, q.RemainingPercent = -1, -1, 100
		return
	}
	q.FastRequestLimit, q.FastRequestAvailable = totalLimit, math.Max(totalLimit-totalUsed, 0)
	if totalLimit > 0 {
		pct := int(math.Round(hostenv.ClampFloat(totalUsed/totalLimit*100, 0, 100)))
		q.UsedPercent, q.RemainingPercent, q.UsageExhausted = pct, 100-pct, q.FastRequestAvailable <= 0
	}
}

func applyPrimaryPackQuota(q *Quota, packs []map[string]any, isCN bool) {
	sel := selectTraePrimaryPack(packs, isCN)
	if sel == nil {
		return
	}
	applyPrimaryPackMeta(q, sel, isCN)
	pq := traePackQuotaObj(sel)
	pu, _ := sel["usage"].(map[string]any)
	q.BasicQuota, _ = hostenv.AnyFloat(pq["basic_usage_limit"])
	q.BasicUsage, _ = hostenv.AnyFloat(pu["basic_usage_amount"])
	q.BonusQuota, _ = hostenv.AnyFloat(pq["bonus_usage_limit"])
	q.BonusUsage, _ = hostenv.AnyFloat(pu["bonus_usage_amount"])
	if q.UsageModel != "fast_request" && q.BasicQuota > 0 {
		q.UsageModel, q.SpentUSD, q.TotalUSD, q.HasUsage = "usd", q.BasicUsage, q.BasicQuota, true
		pct := int(math.Round(hostenv.ClampFloat(q.BasicUsage/q.BasicQuota*100, 0, 100)))
		q.UsedPercent, q.RemainingPercent = pct, 100-pct
		q.UsageExhausted = q.BasicUsage >= q.BasicQuota && (q.BonusQuota <= 0 || q.BonusUsage >= q.BonusQuota)
	}
}

func applyPayAsYouGoPacks(q *Quota, packs []map[string]any) {
	for _, pack := range packs {
		if traePackProductType(pack) != 7 {
			continue
		}
		q.PayAsYouGoOpen = true
		if pu, ok := pack["usage"].(map[string]any); ok {
			if usd, ok := hostenv.AnyFloat(pu["basic_usage_amount"]); ok {
				q.PayAsYouGoUSD = usd
			}
		}
	}
}
