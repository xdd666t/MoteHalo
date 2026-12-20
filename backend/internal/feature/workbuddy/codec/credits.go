package codec

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

const (
	PkgFree        = "TCACA_code_001_PqouKr6QWV"
	PkgProMon      = "TCACA_code_002_AkiJS3ZHF5"
	PkgProYear     = "TCACA_code_003_FAnt7lcmRT"
	PkgProMonPlus  = "TCACA_code_005_maRGyrHhw1"
	PkgGift        = "TCACA_code_006_DbXS0lrypC"
	PkgActivity    = "TCACA_code_007_nzdH5h4Nl0"
	PkgFreeMon     = "TCACA_code_008_cfWoLwvjU4"
	PkgExtra       = "TCACA_code_009_0XmEQc2xOf"
	PkgYouth       = "TCACA_code_023_4xbGhMrE6q"
	PkgAdvanced    = "TCACA_code_026_BaESVICNoi"
	PkgFlagship    = "TCACA_code_027_0FCGVA6vSa"
	PkgBonus28     = "TCACA_code_028_NtpWi0jzXs"
	PkgBonus29     = "TCACA_code_029_6wCGEWquYy"
	PkgBonus30     = "TCACA_code_030_BjSt89qTvr"
	PkgFreeMonIntl = "TCACA_code_035_ArVxJcGDsm"
	PkgExtraIntl   = "TCACA_code_036_lupO5WgNdG"
	PkgBonusIntl   = "TCACA_code_037_WxOD3MpI2o"
	PkgExtra38     = "TCACA_code_038_OhvqZtiPKr"
	PkgProTrialMon = "TCACA_code_039_KRcQj7wUat"
	PkgProTrialYr  = "TCACA_code_040_mi9rCYg46x"
	PkgBuddyOneVIP = "TCACA_code_043_6oIkxT7Z0S"
	PkgEnterprise  = "TCACA_code_enterprise"
)

var (
	PaidPackageCodes = []string{
		PkgProMon, PkgProMonPlus, PkgProYear, PkgYouth, PkgAdvanced,
		PkgFlagship, PkgBuddyOneVIP, PkgExtra, PkgExtra38, PkgExtraIntl,
	}
	FreePackageCodes = []string{
		PkgFree, PkgFreeMon, PkgFreeMonIntl, PkgGift, PkgProTrialMon,
		PkgProTrialYr, PkgActivity, PkgBonus28, PkgBonusIntl, PkgBonus29, PkgBonus30,
	}
	wbGroupCodes = map[string][]string{
		"planBase": {
			PkgProMon, PkgProMonPlus, PkgProYear, PkgYouth, PkgAdvanced,
			PkgFlagship, PkgBuddyOneVIP, PkgFreeMon, PkgFreeMonIntl,
			PkgProTrialMon, PkgProTrialYr, PkgFree, PkgGift, PkgEnterprise,
		},
		"planBonus": {PkgBonus28, PkgBonusIntl},
		"benefit":   {PkgActivity, PkgBonus29, PkgBonus30},
		"addon":     {PkgExtra, PkgExtra38, PkgExtraIntl},
	}
	wbBasePriority = map[string]int{
		PkgEnterprise: 6, PkgBuddyOneVIP: 5, PkgFlagship: 4, PkgAdvanced: 3,
		PkgProMon: 2, PkgProMonPlus: 2, PkgProYear: 2, PkgYouth: 1,
	}
)

type wbCreditRes struct {
	id, code, name      string
	total, left         float64
	expireAt, refreshAt int64
	unlimited           bool
}

func wbGroupLabel(kind string) string {
	switch kind {
	case "planBase":
		return i18n.T("workbuddy.groupPlanBase")
	case "planBonus":
		return i18n.T("workbuddy.groupPlanBonus")
	case "benefit":
		return i18n.T("workbuddy.groupBenefit")
	case "addon":
		return i18n.T("workbuddy.groupAddon")
	default:
		return kind
	}
}

func MergeResourceV59(summary map[string]any, paid, free []any) map[string]any {
	seen := make(map[string]struct{}, len(paid)+len(free))
	resources := make([]any, 0, len(paid)+len(free))
	appendUnique := func(list []any) {
		for _, item := range list {
			if m, ok := item.(map[string]any); ok {
				if resID := hostenv.FirstStringOrNumber(m, "ResourceId", "resourceId"); resID != "" {
					if _, dup := seen[resID]; dup {
						continue
					}
					seen[resID] = struct{}{}
				}
			}
			resources = append(resources, item)
		}
	}
	appendUnique(paid)
	appendUnique(free)
	return map[string]any{"code": 0, "data": map[string]any{"resources": resources, "resourceSummary": summary}}
}

func WrapEnterpriseUsage(doc map[string]any) map[string]any {
	data := doc
	if d, ok := doc["data"].(map[string]any); ok {
		data = d
		if inner, ok := d["data"].(map[string]any); ok {
			data = inner
		}
	}
	limit, hasLimit := ParseJSONFloat(data, "limit_num", "limitNum")
	if !hasLimit {
		return doc
	}
	used, _ := ParseJSONFloat(data, "used_num", "usedNum", "credit")
	unlimited := limit == -1
	remain := -1.0
	if !unlimited {
		remain = math.Max(0, limit-used)
	}
	acc := map[string]any{
		"PackageCode": PkgEnterprise, "PackageName": i18n.T("workbuddy.planEnterprise"),
		"CycleCapacitySizePrecise":   fmt.Sprintf("%g", limit),
		"CycleCapacityRemainPrecise": fmt.Sprintf("%g", remain),
		"CycleCapacityUsedPrecise":   fmt.Sprintf("%g", used),
		"CycleStartTime":             hostenv.FirstString(data, "cycle_start_time", "cycleStartTime"),
		"CycleEndTime":               hostenv.FirstString(data, "cycle_end_time", "cycleEndTime"),
		"CycleResetTime":             hostenv.FirstString(data, "cycle_reset_time", "cycleResetTime"),
		"Unlimited":                  unlimited, "Status": 0,
	}
	return map[string]any{"code": 0, "data": map[string]any{"Response": map[string]any{"Data": map[string]any{"Accounts": []any{acc}}}}}
}

func BuildQuotaFromRaw(quotaRaw, profileMap map[string]any, paymentType string, nowMs int64) *Quota {
	if quotaRaw == nil {
		return nil
	}
	resDoc, _ := quotaRaw["userResource"].(map[string]any)
	if resDoc == nil {
		resDoc = quotaRaw
	}
	dosageDoc, _ := quotaRaw["dosage"].(map[string]any)
	var paymentDoc map[string]any
	switch pt := quotaRaw["paymentType"].(type) {
	case map[string]any:
		paymentDoc = pt
	case string:
		if strings.TrimSpace(pt) != "" {
			paymentDoc = map[string]any{"data": strings.TrimSpace(pt)}
		}
	}
	if paymentDoc == nil && strings.TrimSpace(paymentType) != "" {
		paymentDoc = map[string]any{"data": strings.TrimSpace(paymentType)}
	}
	return BuildWorkBuddyQuota(resDoc, dosageDoc, paymentDoc, profileMap, nowMs)
}

func BuildWorkBuddyQuota(resDoc, dosageDoc, paymentDoc, profileMap map[string]any, nowMs int64) *Quota {
	q := &Quota{PlanBadge: "UNKNOWN", PlanLabel: i18n.T("workbuddy.planUnknown"), DosageNormal: true, UpdatedAt: nowMs}
	applyWBDosageAndPayment(q, dosageDoc, paymentDoc)
	active := collectActiveWBResources(extractWBResourceItems(resDoc))
	summary := extractWBResourceSummary(resDoc)
	resolveQuotaPlanLabel(q, active, summary, profileMap)

	for _, kind := range []string{"planBase", "planBonus", "benefit", "addon"} {
		appendWBCreditGroup(q, kind, active, nowMs)
	}
	applyWBTotalLeft(q, summary)
	return q
}

func applyWBDosageAndPayment(q *Quota, dosageDoc, paymentDoc map[string]any) {
	if dosageDoc != nil {
		if d, ok := dosageDoc["data"].(map[string]any); ok {
			q.DosageCode = scalarString(d["dosageNotifyCode"])
			q.DosageMessage = spi.NonEmptyOr(hostenv.FirstString(d, "dosageNotifyZh"), hostenv.FirstString(d, "dosageNotifyEn"))
			q.DosageNormal = q.DosageCode == "" || q.DosageCode == "0" || q.DosageCode == "USAGE_NORMAL"
		}
	}
	if paymentDoc != nil {
		if s, ok := paymentDoc["data"].(string); ok {
			q.PaymentType = strings.TrimSpace(s)
		} else if d, ok := paymentDoc["data"].(map[string]any); ok {
			q.PaymentType = hostenv.FirstString(d, "paymentType")
		}
	}
}

func collectActiveWBResources(rawItems []map[string]any) []wbCreditRes {
	active := make([]wbCreditRes, 0, len(rawItems))
	for _, m := range rawItems {
		if !isWBActiveResource(m) {
			continue
		}
		unlimited, _ := hostenv.ParseJSONBool(m, "Unlimited", "unlimited")
		total, left := parseWBCycleTotal(m), parseWBCycleRemain(m)
		if total == -1 {
			unlimited = true
		}
		if !unlimited {
			total, left = math.Max(0, total), math.Max(0, left)
		}
		cycleEnd := ParseDateMs(m["CycleEndTime"])
		expireAt := ParseDateMs(m["DeductionEndTime"])
		if expireAt == 0 {
			expireAt = ParseDateMs(m["ExpiredTime"])
		}
		if expireAt == 0 {
			expireAt = cycleEnd
		}
		refreshAt := ParseDateMs(m["CycleResetTime"])
		if refreshAt == 0 && cycleEnd > 0 {
			refreshAt = cycleEnd + 1000
		}
		active = append(active, wbCreditRes{
			id: scalarString(m["ResourceId"]), code: hostenv.FirstString(m, "PackageCode", "package_code", "commodity_code"),
			name: extractWBGrantName(m), total: total, left: left, expireAt: expireAt, refreshAt: refreshAt, unlimited: unlimited,
		})
	}
	return active
}

func resolveQuotaPlanLabel(q *Quota, active []wbCreditRes, summary, profileMap map[string]any) {
	q.PlanBadge, q.PlanLabel = resolveWBPlanBadge(active, profileMap, q.PaymentType)
	if q.PlanBadge != "UNKNOWN" || summary == nil {
		return
	}
	if subCode := hostenv.FirstString(summary, "SubscriptionPackageCode"); subCode != "" {
		q.PlanBadge, q.PlanLabel = resolveWBPlanBadge([]wbCreditRes{{code: subCode}}, profileMap, q.PaymentType)
	} else if paid, _ := hostenv.ParseJSONBool(summary, "IsPaidUser", "isPaidUser"); !paid {
		q.PlanBadge, q.PlanLabel = "FREE", i18n.T("workbuddy.planFree")
	}
}

func appendWBCreditGroup(q *Quota, kind string, active []wbCreditRes, nowMs int64) {
	const horizon24h = int64(24 * time.Hour / time.Millisecond)
	const horizon3d = int64(72 * time.Hour / time.Millisecond)

	codes := wbGroupCodes[kind]
	var members []wbCreditRes
	for _, item := range active {
		if !sliceContains(codes, item.code) || (kind != "planBase" && item.expireAt > 0 && item.expireAt <= nowMs) {
			continue
		}
		members = append(members, item)
	}
	if len(members) == 0 {
		return
	}
	if kind == "planBase" && len(members) > 1 {
		sort.Slice(members, func(i, j int) bool {
			pi, pj := wbBasePriority[members[i].code], wbBasePriority[members[j].code]
			if pi != pj {
				return pi > pj
			}
			return members[i].total > members[j].total
		})
		members = members[:1]
	}
	usesExpiry := kind == "benefit" || kind == "addon"
	var total, left, used float64
	var minTime int64
	unlimited, expiring3d := false, false
	for _, m := range members {
		if m.unlimited {
			unlimited, q.Unlimited = true, true
		} else {
			total += m.total
			left += m.left
			used += math.Max(0, m.total-m.left)
		}
		t := m.refreshAt
		if usesExpiry {
			t = m.expireAt
		}
		if t > 0 && (minTime == 0 || t < minTime) {
			minTime = t
		}
		if usesExpiry && m.left > 0 && m.expireAt > nowMs {
			rem := m.expireAt - nowMs
			if rem <= horizon3d {
				expiring3d = true
			}
			if q.NextExpiryAt == 0 || m.expireAt < q.NextExpiryAt {
				q.NextExpiryAt = m.expireAt
			}
			if rem <= horizon24h {
				q.Expiring24h += m.left
			}
		}
		q.Packages = append(q.Packages, CreditPackage{
			ID: spi.NonEmptyOr(m.id, m.code), PackageCode: m.code, GroupKind: kind,
			Name: spi.NonEmptyOr(m.name, wbGroupLabel(kind)), Total: m.total,
			Used: math.Max(0, m.total-m.left), Left: m.left, ExpireAt: m.expireAt, RefreshAt: m.refreshAt, Unlimited: m.unlimited,
		})
	}
	remPct, usedPct := 0, 0
	if unlimited {
		remPct = 100
	} else if total > 0 {
		remPct = int(math.Round(math.Max(0, math.Min(100, left/total*100))))
		usedPct = int(math.Round(math.Max(0, math.Min(100, used/total*100))))
	}
	q.Groups = append(q.Groups, CreditGroup{
		Kind: kind, Label: wbGroupLabel(kind), Total: total, Used: used, Left: left,
		RemainPct: remPct, UsedPct: usedPct, TimeMs: minTime, UsesExpiry: usesExpiry, Expiring: expiring3d, Unlimited: unlimited,
	})
}

func applyWBTotalLeft(q *Quota, summary map[string]any) {
	if summary != nil {
		if pkgs, ok := summary["Packages"].([]any); ok && (len(pkgs) > 0 || len(q.Groups) == 0) {
			q.HasTotalLeft = true
			q.TotalLeft = sumSummaryPackagesLeft(pkgs)
		}
	}
	if !q.HasTotalLeft && len(q.Groups) > 0 {
		q.HasTotalLeft = true
		for _, g := range q.Groups {
			if !g.Unlimited {
				q.TotalLeft += g.Left
			}
		}
	}
}

func sumSummaryPackagesLeft(pkgs []any) float64 {
	var sum float64
	for _, rp := range pkgs {
		pm, ok := rp.(map[string]any)
		if !ok {
			continue
		}
		if rem, has := ParseJSONFloat(pm, "CycleRemainCapacity", "CycleCapacityRemainPrecise", "CycleCapacityRemain"); has && rem > 0 {
			sum += rem
		}
	}
	return sum
}

func extractWBResourceSummary(doc map[string]any) map[string]any {
	if doc == nil {
		return nil
	}
	if data, ok := doc["data"].(map[string]any); ok {
		if rs, ok := data["resourceSummary"].(map[string]any); ok {
			return rs
		}
		if inner, ok := data["data"].(map[string]any); ok {
			if rs, ok := inner["resourceSummary"].(map[string]any); ok {
				return rs
			}
		}
	}
	rs, _ := doc["resourceSummary"].(map[string]any)
	return rs
}

func resolveWBPlanBadge(active []wbCreditRes, profileMap map[string]any, paymentType string) (string, string) {
	if profileMap != nil {
		t := strings.ToLower(hostenv.FirstString(profileMap, "type"))
		if t == "ultimate" || t == "exclusive" || t == "premise" {
			return "ENTERPRISE", i18n.T("workbuddy.planEnterprise")
		}
	}
	hasGift := false
	for _, it := range active {
		switch it.code {
		case PkgEnterprise:
			return "ENTERPRISE", i18n.T("workbuddy.planEnterprise")
		case PkgBuddyOneVIP, PkgFlagship, PkgAdvanced, PkgProMon, PkgProMonPlus, PkgProYear, PkgYouth:
			return "PRO", i18n.T("workbuddy.planPro")
		case PkgProTrialMon, PkgProTrialYr, PkgGift:
			hasGift = true
		}
	}
	if hasGift {
		return "TRIAL", i18n.T("workbuddy.planTrial")
	}
	if len(active) > 0 {
		return "FREE", i18n.T("workbuddy.planFree")
	}
	low := strings.ToLower(paymentType)
	switch {
	case strings.Contains(low, "enterprise"):
		return "ENTERPRISE", i18n.T("workbuddy.planEnterprise")
	case strings.Contains(low, "pro"):
		return "PRO", i18n.T("workbuddy.planPro")
	case strings.Contains(low, "trial"):
		return "TRIAL", i18n.T("workbuddy.planTrial")
	case strings.Contains(low, "free"):
		return "FREE", i18n.T("workbuddy.planFree")
	}
	return "UNKNOWN", i18n.T("workbuddy.planUnknown")
}

func extractWBResourceItems(doc map[string]any) []map[string]any {
	if doc == nil {
		return nil
	}
	paths := [][]string{
		{"data", "resources"}, {"data", "data", "resources"},
		{"data", "Response", "Data", "Accounts"}, {"data", "data", "Response", "Data", "Accounts"}, {"Response", "Data", "Accounts"},
	}
	for _, p := range paths {
		if arr := walkWBPath(doc, p); arr != nil {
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

func walkWBPath(doc map[string]any, path []string) []any {
	var cur any = doc
	for _, k := range path {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = m[k]
	}
	arr, _ := cur.([]any)
	return arr
}

func isWBActiveResource(m map[string]any) bool {
	if unl, _ := hostenv.ParseJSONBool(m, "Unlimited", "unlimited"); unl {
		return true
	}
	st, ok := hostenv.JSONInt64Field(m, "Status", "status")
	return !ok || st == 0 || st == 3
}

func wbCurrentSlice(m map[string]any) map[string]any {
	if ct, ok := hostenv.JSONInt64Field(m, "CapacityType"); !ok || ct != 4 {
		return nil
	}
	arr, _ := m["SlicePeriodUsageDetails"].([]any)
	if len(arr) == 0 {
		return nil
	}
	s, _ := arr[0].(map[string]any)
	return s
}

func parseWBCycleTotal(m map[string]any) float64 {
	if sl := wbCurrentSlice(m); sl != nil {
		v, _ := ParseJSONFloat(sl, "SlicePeriodCapacitySizePrecise")
		return v
	}
	v, _ := ParseJSONFloat(m, "CycleCapacitySizePrecise", "CycleCapacitySize", "CapacitySizePrecise", "CapacitySize", "total", "limit_num")
	return v
}

func parseWBCycleRemain(m map[string]any) float64 {
	if sl := wbCurrentSlice(m); sl != nil {
		v, _ := ParseJSONFloat(sl, "SlicePeriodCapacityRemainPrecise")
		return v
	}
	v, _ := ParseJSONFloat(m, "CycleCapacityRemainPrecise", "CycleCapacityRemain", "CapacityRemainPrecise", "CapacityRemain", "remaining", "remain")
	return v
}

func extractWBGrantName(m map[string]any) string {
	if attrs, ok := m["AccountAttributes"].([]any); ok {
		for _, a := range attrs {
			if am, ok := a.(map[string]any); ok && hostenv.FirstString(am, "Key") == "grantReason" {
				if val := hostenv.FirstString(am, "Value"); val != "" {
					return val
				}
			}
		}
	}
	return hostenv.FirstString(m, "PackageName", "name", "package_name")
}

func ParseDateMs(v any) int64 {
	if v == nil {
		return 0
	}
	if ms := hostenv.ParseTimestampMs(v); ms > 0 {
		return ms
	}
	if s, ok := v.(string); ok {
		for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02T15:04:05", "2006-01-02"} {
			if t, err := time.ParseInLocation(layout, strings.TrimSpace(s), time.Local); err == nil {
				return t.UnixMilli()
			}
		}
	}
	return 0
}

func ParseJSONFloat(m map[string]any, keys ...string) (float64, bool) {
	for _, k := range keys {
		if v, exists := m[k]; exists && v != nil {
			if f, ok := toFloat(v); ok {
				return f, true
			}
		}
	}
	return 0, false
}

func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, !math.IsNaN(n) && !math.IsInf(n, 0)
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
		return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	}
	return 0, false
}

func scalarString(v any) string {
	switch s := v.(type) {
	case string:
		return strings.TrimSpace(s)
	case float64:
		return strconv.FormatInt(int64(s), 10)
	case int64:
		return strconv.FormatInt(s, 10)
	case int:
		return strconv.Itoa(s)
	}
	return ""
}

func sliceContains(arr []string, target string) bool {
	for _, s := range arr {
		if s == target {
			return true
		}
	}
	return false
}
