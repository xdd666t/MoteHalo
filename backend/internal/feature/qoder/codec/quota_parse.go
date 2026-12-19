package codec

import (
	"math"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
)

type QuotaBucket struct {
	Used       float64 `json:"used"`
	Total      float64 `json:"total"`
	Remaining  float64 `json:"remaining"`
	Percentage int     `json:"percentage"`
	Present    bool    `json:"present"`
}

type Quota struct {
	PlanTag                 string      `json:"planTag"`
	UserType                string      `json:"userType,omitempty"`
	IsPersonalVersion       bool        `json:"isPersonalVersion,omitempty"`
	IsEnterpriseManaged     bool        `json:"isEnterpriseManaged,omitempty"`
	UserQuota               QuotaBucket `json:"userQuota"`
	AddOnQuota              QuotaBucket `json:"addOnQuota"`
	SharedCreditPackageUsed float64     `json:"sharedCreditPackageUsed,omitempty"`
	TotalUsagePercent       int         `json:"totalUsagePercent"`
	RemainingPercent        int         `json:"remainingPercent"`
	HasUsage                bool        `json:"hasUsage"`
	ExpiresAt               int64       `json:"expiresAt,omitempty"`
	DetailURL               string      `json:"detailUrl,omitempty"`
	UpgradeURL              string      `json:"upgradeUrl,omitempty"`
	AddCreditsURL           string      `json:"addCreditsUrl,omitempty"`
	UpdatedAt               int64       `json:"updatedAt"`
}

func ParseMillis(v any) int64 {
	ms := hostenv.ParseTimestampMs(v)
	if ms >= SentinelExpiresAtMs {
		return 0
	}
	return ms
}

func ParsePercentPoints(v any) (float64, bool) {
	f, ok := hostenv.AnyFloat(v)
	if !ok {
		return 0, false
	}
	if f <= 1 {
		f *= 100
	}
	return hostenv.ClampFloat(f, 0, 100), true
}

func ParseBucket(raw map[string]any) QuotaBucket {
	if raw == nil {
		return QuotaBucket{}
	}
	used, hasUsed := hostenv.AnyFloat(raw["used"])
	if !hasUsed {
		used, hasUsed = hostenv.AnyFloat(raw["usage"])
	}
	total, hasTotal := hostenv.AnyFloat(raw["total"])
	if !hasTotal {
		total, hasTotal = hostenv.AnyFloat(raw["quota"])
	}
	if !hasTotal {
		total, hasTotal = hostenv.AnyFloat(raw["limit"])
	}
	rem, hasRem := hostenv.AnyFloat(raw["remaining"])
	if !hasRem {
		rem, hasRem = hostenv.AnyFloat(raw["available"])
	}
	if !hasRem && hasTotal && hasUsed {
		rem = math.Max(total-used, 0)
		hasRem = true
	}
	pct := 0
	hasPct := false
	if hasTotal && total > 0 && hasUsed {
		pct = int(math.Round(hostenv.ClampFloat(used/total*100, 0, 100)))
		hasPct = true
	} else if p, ok := ParsePercentPoints(raw["percentage"]); ok {
		pct = int(math.Round(p))
		hasPct = true
	} else if p, ok := ParsePercentPoints(raw["usagePercent"]); ok {
		pct = int(math.Round(p))
		hasPct = true
	}
	return QuotaBucket{Used: used, Total: total, Remaining: rem, Percentage: pct, Present: hasUsed || hasTotal || hasRem || hasPct}
}

func resolveCreditUsageEnvelope(creditUsage map[string]any, q *Quota) map[string]any {
	if creditUsage == nil {
		return nil
	}
	displayMode := strings.ToLower(strings.TrimSpace(hostenv.FirstString(creditUsage, "displayMode")))
	if displayMode == "enterprise" {
		q.IsEnterpriseManaged = true
	}
	entObj, _ := creditUsage["enterpriseUsage"].(map[string]any)
	if entObj == nil {
		entObj, _ = creditUsage["enterprise_usage"].(map[string]any)
	}
	persObj, _ := creditUsage["qoderUsage"].(map[string]any)
	switch displayMode {
	case "enterprise":
		if entObj != nil {
			return entObj
		}
	case "hybrid":
		if entObj != nil {
			q.IsEnterpriseManaged = true
		}
		if persObj != nil {
			return persObj
		}
		if entObj != nil {
			return entObj
		}
	default:
		if persObj != nil {
			return persObj
		}
	}
	return creditUsage
}

func ParseQuota(userInfo, userPlan, creditUsage map[string]any, fallbackPlan string) *Quota {
	q := &Quota{PlanTag: spi.NonEmptyOr(fallbackPlan, "UNKNOWN"), UpdatedAt: time.Now().UnixMilli()}
	resolved := resolveCreditUsageEnvelope(creditUsage, q)
	planTag := hostenv.FirstString(userPlan, "plan_tier_name", "tier_name", "tierName", "planTierName", "plan")
	if planTag == "" {
		planTag = hostenv.FirstString(userInfo, "userTag", "user_tag")
	}
	if planTag == "" && resolved != nil {
		planTag = hostenv.FirstString(resolved, "plan_tier_name", "tier_name", "tierName", "planTierName")
	}
	if planTag != "" {
		q.PlanTag = planTag
	}
	q.UserType = spi.NonEmptyOr(hostenv.FirstString(resolved, "userType", "user_type"), spi.NonEmptyOr(hostenv.FirstString(userPlan, "userType", "user_type"), hostenv.FirstString(userInfo, "userType", "user_type")))
	if b, ok := resolved["isPersonalVersion"].(bool); ok {
		q.IsPersonalVersion = b
	}
	if resolved != nil {
		applyResolvedQuotaFields(resolved, q)
	}
	return q
}

func applyResolvedQuotaFields(resolved map[string]any, q *Quota) {
	if uq, ok := resolved["userQuota"].(map[string]any); ok {
		q.UserQuota = ParseBucket(uq)
	}
	for _, k := range []string{"addOnQuota", "addonQuota", "add_on_quota"} {
		if aq, ok := resolved[k].(map[string]any); ok {
			q.AddOnQuota = ParseBucket(aq)
			break
		}
	}
	for _, k := range []string{"orgResourcePackage", "organizationResourcePackage", "sharedCreditPackage", "resourcePackage"} {
		if sp, ok := resolved[k].(map[string]any); ok {
			if v, ok := hostenv.AnyFloat(sp["used"]); ok {
				q.SharedCreditPackageUsed = v
			}
			break
		}
	}
	if p, ok := ParsePercentPoints(resolved["totalUsagePercentage"]); ok {
		q.TotalUsagePercent, q.HasUsage = int(math.Round(p)), true
	} else if p, ok := ParsePercentPoints(resolved["total_usage_percentage"]); ok {
		q.TotalUsagePercent, q.HasUsage = int(math.Round(p)), true
	}
	if q.UserQuota.Present {
		q.HasUsage = true
		if q.UserQuota.Total > 0 || q.UserQuota.Percentage > 0 || q.TotalUsagePercent == 0 {
			q.TotalUsagePercent = q.UserQuota.Percentage
		}
	}
	q.RemainingPercent = int(hostenv.ClampFloat(float64(100-q.TotalUsagePercent), 0, 100))
	for _, k := range []string{"expiresAt", "expires_at", "resetAt", "reset_at"} {
		if ms := ParseMillis(resolved[k]); ms > 0 {
			q.ExpiresAt = ms
			break
		}
	}
	q.DetailURL = hostenv.FirstString(resolved, "creditBreakdownUrl", "usageDetailUrl", "detailUrl", "overviewUrl")
	q.UpgradeURL = hostenv.FirstString(resolved, "upgradeUrl")
	q.AddCreditsURL = hostenv.FirstString(resolved, "addCreditsUrl", "add_credits_url", "topUpUrl")
}

func BucketRemain(b QuotaBucket) float64 {
	if !b.Present {
		return 0
	}
	if b.Remaining > 0 {
		return b.Remaining
	}
	if b.Total > 0 {
		return math.Max(0, b.Total-b.Used)
	}
	return 0
}

// ResolveCycleCredits 计算 Qoder 本轮精确积分消耗、有效总池与剩余比例，并隔离永久赠送池及历史加量包残留。
func ResolveCycleCredits(q *Quota, ledgerDelta float64, ledgerFirstTs int64, hasLedger, hasLocal bool, firstLocalMs, nowMs int64) (usedCr, totCr, remFrac, rawUsed, rawTot float64) {
	remFrac = 1.0
	if q == nil {
		return
	}
	if q.HasUsage {
		remFrac = math.Max(0, math.Min(1, float64(q.RemainingPercent)/100.0))
	}
	hasUser := q.UserQuota.Present && q.UserQuota.Total > 0
	hasAddOn := q.AddOnQuota.Present && (q.AddOnQuota.Total > 0 || q.AddOnQuota.Remaining > 0)
	if !hasUser && !hasAddOn {
		return
	}
	leftCr := BucketRemain(q.UserQuota) + BucketRemain(q.AddOnQuota)
	userUsed, addOnUsed := math.Max(0, q.UserQuota.Used), math.Max(0, q.AddOnQuota.Used)
	rawUsed, rawTot = userUsed+addOnUsed, leftCr+userUsed+addOnUsed
	if q.ExpiresAt > nowMs {
		usedCr = math.Max(userUsed, ledgerDelta)
	} else if !hasLocal {
		usedCr = ledgerDelta
	} else if hasLedger && (firstLocalMs == 0 || ledgerFirstTs <= firstLocalMs) {
		usedCr = ledgerDelta
	} else {
		usedCr = math.Max(userUsed, ledgerDelta)
	}
	totCr = math.Max(0, leftCr+usedCr)
	if totCr > 0 {
		remFrac = math.Max(0, math.Min(1, leftCr/totCr))
	}
	return usedCr, totCr, remFrac, rawUsed, rawTot
}
