package wxide

import (
	"math"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

type ResourcePackage struct {
	Code      string  `json:"code"`
	Name      string  `json:"name"`
	Total     float64 `json:"total"`
	Used      float64 `json:"used"`
	Remaining float64 `json:"remaining"`
	Unlimited bool    `json:"unlimited,omitempty"`
	ExpireAt  int64   `json:"expireAt,omitempty"`
}

type CreditGroup struct {
	Key        string  `json:"key"`
	Label      string  `json:"label"`
	Total      float64 `json:"total"`
	Used       float64 `json:"used"`
	Remaining  float64 `json:"remaining"`
	Percentage int     `json:"percentage"`
	ExpireAt   int64   `json:"expireAt,omitempty"`
}

type Quota struct {
	Plan             string            `json:"plan"`
	IsEnterprise     bool              `json:"isEnterprise,omitempty"`
	TotalCredits     float64           `json:"totalCredits"`
	UsedCredits      float64           `json:"usedCredits"`
	RemainingCredits float64           `json:"remainingCredits"`
	RemainingPercent int               `json:"remainingPercent"`
	IsUnlimited      bool              `json:"isUnlimited,omitempty"`
	HasUsage         bool              `json:"hasUsage"`
	ResetAtMs        int64             `json:"resetAtMs,omitempty"`
	Packages         []ResourcePackage `json:"packages,omitempty"`
	Groups           []CreditGroup     `json:"groups,omitempty"`
	PaymentType      string            `json:"paymentType,omitempty"`
	DosageNormal     bool              `json:"dosageNormal,omitempty"`
	DosageMessage    string            `json:"dosageMessage,omitempty"`
	Expiring24h      float64           `json:"expiring24h,omitempty"`
	UpdatedAt        int64             `json:"updatedAt"`
}

var (
	PaidPackageCodes = []string{
		"TCACA_code_002_AkiJS3ZHF5", "TCACA_code_005_maRGyrHhw1", "TCACA_code_003_FAnt7lcmRT",
		"TCACA_code_023_4xbGhMrE6q", "TCACA_code_026_BaESVICNoi", "TCACA_code_027_0FCGVA6vSa",
		"TCACA_code_043_6oIkxT7Z0S", "TCACA_code_009_0XmEQc2xOf", "TCACA_code_038_OhvqZtiPKr",
		"TCACA_code_036_lupO5WgNdG",
	}
	FreePackageCodes = []string{
		"TCACA_code_001_PqouKr6QWV", "TCACA_code_008_cfWoLwvjU4", "TCACA_code_035_ArVxJcGDsm",
		"TCACA_code_006_DbXS0lrypC", "TCACA_code_039_KRcQj7wUat", "TCACA_code_040_mi9rCYg46x",
		"TCACA_code_007_nzdH5h4Nl0", "TCACA_code_028_NtpWi0jzXs", "TCACA_code_037_WxOD3MpI2o",
		"TCACA_code_029_6wCGEWquYy", "TCACA_code_030_BjSt89qTvr",
	}
	AddonCodes = map[string]bool{
		"TCACA_code_009_0XmEQc2xOf": true, "TCACA_code_038_OhvqZtiPKr": true, "TCACA_code_036_lupO5WgNdG": true,
	}
	BonusCodes = map[string]bool{
		"TCACA_code_028_NtpWi0jzXs": true, "TCACA_code_037_WxOD3MpI2o": true,
		"TCACA_code_007_nzdH5h4Nl0": true, "TCACA_code_029_6wCGEWquYy": true, "TCACA_code_030_BjSt89qTvr": true,
	}
)

func FormatPlanLabel(raw string, isEnterprise bool) string {
	if isEnterprise {
		return "ENTERPRISE"
	}
	low := strings.ToLower(strings.TrimSpace(raw))
	switch {
	// @i18n-ignore: upstream Chinese plan keyword matcher
	case strings.Contains(low, "enterprise") || strings.Contains(low, "企业"):
		return "ENTERPRISE"
	case strings.Contains(low, "pro"):
		return "PRO"
	case strings.Contains(low, "team") || strings.Contains(low, "business"):
		return "TEAM"
	// @i18n-ignore: upstream Chinese plan keyword matcher
	case strings.Contains(low, "trial") || strings.Contains(low, "体验"):
		return "TRIAL"
	// @i18n-ignore: upstream Chinese plan keyword matcher
	case low == "" || strings.Contains(low, "free") || strings.Contains(low, "免费"):
		return "FREE"
	default:
		return strings.ToUpper(strings.TrimSpace(raw))
	}
}

func ParseDateTimeMs(raw string) int64 {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t.UnixMilli()
		}
	}
	return hostenv.ParseTimestampMs(s)
}

func FirstFloat(m map[string]any, keys ...string) (float64, bool) {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if f, fOk := hostenv.AnyFloat(v); fOk {
				return f, true
			}
		}
	}
	return 0, false
}

func ExtractResourceAccounts(body map[string]any) []map[string]any {
	candidates := [][]string{
		{"data", "resources"},
		{"data", "data", "resources"},
		{"data", "Response", "Data", "Accounts"},
		{"data", "data", "Response", "Data", "Accounts"},
		{"Response", "Data", "Accounts"},
	}
	for _, path := range candidates {
		if arr := walkPathSlice(body, path); arr != nil {
			var out []map[string]any
			for _, el := range arr {
				if m, ok := el.(map[string]any); ok {
					out = append(out, m)
				}
			}
			return out
		}
	}
	return nil
}

func walkPathSlice(body map[string]any, path []string) []any {
	var cur any = body
	for _, seg := range path {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = m[seg]
	}
	arr, _ := cur.([]any)
	return arr
}

type quotaAccum struct {
	pkgs          []ResourcePackage
	totalSum      float64
	usedSum       float64
	remSum        float64
	exp24h        float64
	earliestReset int64
	detectedPlan  string
	unlimited     bool
	groupTotals   map[string]*CreditGroup
}

func BuildQuotaFromItems(items []map[string]any, fallbackPlan string, dosageDoc, paymentDoc map[string]any, nowMs int64) Quota {
	acc := quotaAccum{
		groupTotals: map[string]*CreditGroup{
			"planBase": {Key: "planBase", Label: i18n.T("codebuddy.groupPlanBase")},
			"bonus":    {Key: "bonus", Label: i18n.T("codebuddy.groupBonus")},
			"addon":    {Key: "addon", Label: i18n.T("codebuddy.groupAddon")},
		},
	}
	for _, it := range items {
		acc.addItem(it, nowMs)
	}
	q := Quota{
		Plan:             FormatPlanLabel(spi.NonEmptyOr(acc.detectedPlan, fallbackPlan), false),
		TotalCredits:     acc.totalSum,
		UsedCredits:      acc.usedSum,
		RemainingCredits: acc.remSum,
		IsUnlimited:      acc.unlimited,
		HasUsage:         acc.totalSum > 0 || acc.unlimited,
		ResetAtMs:        acc.earliestReset,
		Packages:         acc.pkgs,
		Groups:           finalizeCreditGroups(acc.groupTotals),
		Expiring24h:      acc.exp24h,
		DosageNormal:     true,
		UpdatedAt:        nowMs,
	}
	if acc.unlimited {
		q.RemainingPercent = 100
	} else if acc.totalSum > 0 {
		q.RemainingPercent = hostenv.ClampQuotaInt(int(math.Round(acc.remSum / acc.totalSum * 100.0)))
	}
	applyQuotaNotices(&q, dosageDoc, paymentDoc)
	return q
}

func (a *quotaAccum) addItem(it map[string]any, nowMs int64) {
	code := hostenv.FirstString(it, "PackageCode", "packageCode")
	name := spi.NonEmptyOr(hostenv.FirstString(it, "PackageName", "packageName"), code)
	tot, hasTot := FirstFloat(it, "CycleCapacitySizePrecise", "CycleCapacitySize", "CapacitySize")
	rem, hasRem := FirstFloat(it, "CycleCapacityRemainPrecise", "CycleCapacityRemain", "CapacityRemain")
	used, hasUsed := FirstFloat(it, "CycleCapacityUsedPrecise", "CycleCapacityUsed", "CapacityUsed")
	isUnlim, _ := it["Unlimited"].(bool)
	if isUnlim || (hasTot && tot < 0) {
		a.unlimited = true
	}
	if hasTot && tot > 0 {
		if !hasRem && hasUsed {
			rem = math.Max(0, tot-used)
		} else if !hasUsed && hasRem {
			used = math.Max(0, tot-rem)
		}
		a.totalSum += tot
		a.usedSum += math.Max(0, used)
		a.remSum += math.Max(0, rem)
	}
	expMs := ParseDateTimeMs(hostenv.FirstString(it, "CycleEndTime", "CycleResetTime", "PackageEndTime"))
	if expMs > nowMs {
		if a.earliestReset == 0 || expMs < a.earliestReset {
			a.earliestReset = expMs
		}
		if expMs-nowMs <= 24*3600*1000 && rem > 0 {
			a.exp24h += rem
		}
	}
	grpKey := "planBase"
	if AddonCodes[code] {
		grpKey = "addon"
	} else if BonusCodes[code] {
		grpKey = "bonus"
	}
	g := a.groupTotals[grpKey]
	g.Total += math.Max(0, tot)
	g.Used += math.Max(0, used)
	g.Remaining += math.Max(0, rem)
	if expMs > nowMs && (g.ExpireAt == 0 || expMs < g.ExpireAt) {
		g.ExpireAt = expMs
	}
	if a.detectedPlan == "" && name != "" {
		a.detectedPlan = detectPlanFromPackageName(name)
	}
	a.pkgs = append(a.pkgs, ResourcePackage{
		Code: code, Name: name, Total: math.Max(0, tot), Used: math.Max(0, used),
		Remaining: math.Max(0, rem), Unlimited: isUnlim || (hasTot && tot < 0), ExpireAt: expMs,
	})
}

func detectPlanFromPackageName(name string) string {
	low := strings.ToLower(name)
	switch {
	// @i18n-ignore: upstream Chinese plan keyword matcher
	case strings.Contains(low, "enterprise") || strings.Contains(low, "企业"):
		return "ENTERPRISE"
	case strings.Contains(low, "pro"):
		return "PRO"
	case strings.Contains(low, "team"):
		return "TEAM"
	default:
		return ""
	}
}

func finalizeCreditGroups(groupTotals map[string]*CreditGroup) []CreditGroup {
	var groups []CreditGroup
	for _, k := range []string{"planBase", "bonus", "addon"} {
		g := groupTotals[k]
		if g.Total > 0 || g.Remaining > 0 {
			if g.Total > 0 {
				g.Percentage = hostenv.ClampQuotaInt(int(math.Round(g.Remaining / g.Total * 100.0)))
			}
			groups = append(groups, *g)
		}
	}
	return groups
}

func applyQuotaNotices(q *Quota, dosageDoc, paymentDoc map[string]any) {
	if dosageDoc != nil {
		data, _ := dosageDoc["data"].(map[string]any)
		if data == nil {
			data = dosageDoc
		}
		codeStr := hostenv.FirstString(data, "dosageNotifyCode", "dosage_notify_code", "code")
		msgZh := hostenv.FirstString(data, "dosageNotifyZh", "dosage_notify_zh", "message", "msg")
		if codeStr != "" && codeStr != "0" && !strings.EqualFold(codeStr, "NORMAL") {
			q.DosageNormal = false
			q.DosageMessage = spi.NonEmptyOr(msgZh, i18n.T("codebuddy.dosageNotice", codeStr))
		}
	}
	if paymentDoc != nil {
		data, _ := paymentDoc["data"].(map[string]any)
		if data == nil {
			data = paymentDoc
		}
		q.PaymentType = hostenv.FirstString(data, "paymentType", "payment_type", "type")
	}
}

func ParseEnterpriseQuota(body map[string]any, nowMs int64) Quota {
	data, _ := body["data"].(map[string]any)
	if inner, ok := data["data"].(map[string]any); ok {
		data = inner
	}
	limitNum, hasLimit := hostenv.AnyFloat(data["limit_num"])
	if !hasLimit {
		limitNum, hasLimit = hostenv.AnyFloat(data["limitNum"])
	}
	usedNum, _ := hostenv.AnyFloat(data["used_num"])
	if usedNum == 0 {
		if u, ok := hostenv.AnyFloat(data["usedNum"]); ok {
			usedNum = u
		} else if u, ok := hostenv.AnyFloat(data["credit"]); ok {
			usedNum = u
		}
	}
	unlimited := hasLimit && limitNum < 0
	rem, pct := 0.0, 0
	if unlimited {
		pct = 100
	} else if hasLimit && limitNum > 0 {
		rem = math.Max(0, limitNum-usedNum)
		pct = hostenv.ClampQuotaInt(int(math.Round(rem / limitNum * 100.0)))
	}
	resetMs := ParseDateTimeMs(hostenv.FirstString(data, "cycle_reset_time", "cycleResetTime", "cycle_end_time", "cycleEndTime"))
	return Quota{
		Plan: "ENTERPRISE", IsEnterprise: true, TotalCredits: math.Max(0, limitNum), UsedCredits: usedNum,
		RemainingCredits: rem, RemainingPercent: pct, IsUnlimited: unlimited, HasUsage: hasLimit, ResetAtMs: resetMs, UpdatedAt: nowMs,
	}
}

type CheckinInfo struct {
	CheckedInToday    bool   `json:"checkedInToday"`
	Active            bool   `json:"active"`
	StreakDays        int64  `json:"streakDays,omitempty"`
	DailyCredit       int64  `json:"dailyCredit,omitempty"`
	TodayCredit       int64  `json:"todayCredit,omitempty"`
	NextStreakDay     int64  `json:"nextStreakDay,omitempty"`
	StreakBonusCredit int64  `json:"streakBonusCredit,omitempty"`
	LastCheckinAt     int64  `json:"lastCheckinAt,omitempty"`
	LastMessage       string `json:"lastMessage,omitempty"`
}

func ParseCheckinStatus(body map[string]any) CheckinInfo {
	data, _ := body["data"].(map[string]any)
	checked, _ := hostenv.ParseJSONBool(data, "today_checked_in", "todayCheckedIn")
	active := true
	if a, hasA := hostenv.ParseJSONBool(data, "active", "Active"); hasA {
		active = a
	}
	streak, _ := hostenv.JSONInt64Field(data, "streak_days", "streakDays")
	daily, _ := hostenv.JSONInt64Field(data, "daily_credit", "dailyCredit")
	today, _ := hostenv.JSONInt64Field(data, "today_credit", "todayCredit")
	nextDay, _ := hostenv.JSONInt64Field(data, "next_streak_day", "nextStreakDay")
	bonus, _ := hostenv.JSONInt64Field(data, "streak_bonus_credit", "streakBonusCredit")
	return CheckinInfo{
		CheckedInToday: checked, Active: active, StreakDays: streak,
		DailyCredit: daily, TodayCredit: today, NextStreakDay: nextDay, StreakBonusCredit: bonus,
	}
}
