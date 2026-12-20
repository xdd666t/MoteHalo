package cursor

import (
	"encoding/binary"
	"errors"
	"math"
	"strconv"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

// decodeWalletBalanceGRPCWeb 解析 gRPC-Web 帧 + Protobuf field 2 (total) -> field 1 (Cent.val) 取反得余额分。
func decodeWalletBalanceGRPCWeb(body []byte) (int64, bool, error) {
	var msg []byte
	statusOK := false
	for len(body) > 0 {
		if len(body) < 5 {
			return 0, false, errors.New(i18n.T("cursor.grpcFrameHeaderIncomplete"))
		}
		flags := body[0]
		sz := int(binary.BigEndian.Uint32(body[1:5]))
		body = body[5:]
		if len(body) < sz {
			return 0, false, errors.New(i18n.T("cursor.grpcFrameBodyIncomplete"))
		}
		chunk := body[:sz]
		body = body[sz:]
		switch flags {
		case 0x00:
			if msg == nil {
				msg = chunk
			}
		case 0x80:
			if hasGRPCStatusOK(chunk) {
				statusOK = true
			}
		}
	}
	if !statusOK || msg == nil {
		return 0, false, errors.New(i18n.T("cursor.grpcWalletQueryFailed"))
	}
	totalBytes, found := readProtoField(msg, 2, 2)
	if !found {
		return 0, false, nil
	}
	valBytes, found := readProtoField(totalBytes, 1, 0)
	if !found || len(valBytes) == 0 {
		return 0, true, nil
	}
	uVal, n := binary.Uvarint(valBytes)
	if n <= 0 {
		return 0, false, errors.New(i18n.T("cursor.parseVarintFailed"))
	}
	return -int64(uVal), true, nil
}

func hasGRPCStatusOK(chunk []byte) bool {
	for _, line := range strings.Split(string(chunk), "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok || !strings.EqualFold(strings.TrimSpace(k), "grpc-status") {
			continue
		}
		if code, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && code == 0 {
			return true
		}
	}
	return false
}

func readProtoField(data []byte, wantField, wantWire uint64) ([]byte, bool) {
	pos := 0
	for pos < len(data) {
		tag, n := binary.Uvarint(data[pos:])
		if n <= 0 {
			return nil, false
		}
		pos += n
		field, wire := tag>>3, tag&7
		start := pos
		switch wire {
		case 0:
			_, vn := binary.Uvarint(data[pos:])
			if vn <= 0 {
				return nil, false
			}
			pos += vn
			if field == wantField && wire == wantWire {
				return data[start:pos], true
			}
		case 1:
			pos += 8
		case 2:
			ln, vn := binary.Uvarint(data[pos:])
			if vn <= 0 {
				return nil, false
			}
			pos += vn
			end := pos + int(ln)
			if end > len(data) {
				return nil, false
			}
			if field == wantField && wire == wantWire {
				return data[pos:end], true
			}
			pos = end
		case 5:
			pos += 4
		default:
			return nil, false
		}
		if pos > len(data) {
			return nil, false
		}
	}
	return nil, false
}

func isUnifiedUsage(raw map[string]any, membership string) bool {
	tier := strings.ToLower(strings.TrimSpace(membership))
	tierUnified := tier == "super" || strings.HasPrefix(tier, "unified_")
	if raw == nil {
		return tierUnified
	}
	if b, ok := raw["isMerged"].(bool); ok && b {
		return true
	}
	pi, _ := raw["planInfo"].(map[string]any)
	if pi == nil {
		pi, _ = raw["plan_info"].(map[string]any)
	}
	perVal := hostenv.FirstNonNil(
		func() any {
			if pi != nil {
				return hostenv.FirstNonNil(pi["includedUsagePeriod"], pi["included_usage_period"])
			}
			return nil
		}(),
		raw["includedUsagePeriod"],
		raw["included_usage_period"],
	)
	if perVal != nil {
		switch v := perVal.(type) {
		case float64:
			if int(v) == 2 {
				return true
			}
			if int(v) == 1 {
				return false
			}
		case int:
			if v == 2 {
				return true
			}
			if v == 1 {
				return false
			}
		case string:
			per := strings.ToLower(strings.TrimSpace(v))
			if per == "weekly" || per == "included_usage_period_weekly" || per == "2" {
				return true
			}
			if per == "monthly" || per == "included_usage_period_monthly" || per == "1" {
				return false
			}
		}
	}
	if tierUnified {
		return true
	}
	if b, ok := raw["unifiedIncludedUsage"].(bool); ok && b {
		return true
	}
	if b, ok := raw["unified_included_usage"].(bool); ok && b {
		return true
	}
	for _, key := range []string{"includedUsageResetsAt", "included_usage_resets_at"} {
		if pi != nil && pi[key] != nil {
			return true
		}
		if raw[key] != nil {
			return true
		}
	}
	return false
}

func parseCursorQuota(membership string, isEnterprise bool, raw map[string]any, sand *SandUsage) *Quota {
	q := &Quota{PlanLabel: spi.NonEmptyOr(membership, "Unknown"), PlanBadge: cursorPlanBadge(membership), UpdatedAt: time.Now().UnixMilli()}
	if strings.EqualFold(membership, "unified_ultra") {
		q.PlanLabel = "X Ultra"
	} else if strings.EqualFold(membership, "super") {
		q.PlanLabel = "Super"
	}
	if sand != nil {
		cp := *sand
		q.SandUsage = &cp
	}
	if raw == nil {
		return q
	}
	desktopPlan, _ := raw["planUsage"].(map[string]any)
	if desktopPlan == nil {
		desktopPlan, _ = raw["plan_usage"].(map[string]any)
	}
	unified := isUnifiedUsage(raw, membership)
	q.UnifiedBilling = unified && !isEnterprise
	if unified {
		applyUnifiedCursorQuota(q, raw, desktopPlan)
		return q
	}
	applyMonthlyCursorQuota(q, raw, resolveMonthlyCursorPlan(raw, desktopPlan))
	return q
}

func applyUnifiedCursorQuota(q *Quota, raw, desktopPlan map[string]any) {
	q.AllowancePeriod = "weekly"
	q.AllowanceResetAt = hostenv.ExtractNestedTimestampMs(raw, []string{"planInfo", "includedUsageResetsAt"}, []string{"includedUsageResetsAt"})
	if pct, ok := hostenv.AnyFloat(desktopPlan["totalPercentUsed"]); ok {
		p := int(math.Round(hostenv.ClampFloat(pct, 0, 100)))
		q.UsedPercent, q.RemainingPercent, q.HasUsage = p, 100-p, true
	}
	if cred, ok := raw["credits"].(map[string]any); ok {
		q.Credits = parseCursorCreditsSnapshot(cred)
	}
}

func parseCursorCreditsSnapshot(cred map[string]any) *CreditsSnapshot {
	snap := &CreditsSnapshot{}
	if v, ok := hostenv.AnyFloat(cred["balanceCents"]); ok {
		n := int64(v)
		snap.BalanceCents = &n
	}
	if v, ok := hostenv.AnyFloat(cred["monthlyUsedCents"]); ok {
		n := int64(v)
		snap.MonthlyUsedCents = &n
	}
	if val, exists := cred["monthlyLimitCents"]; exists {
		if val == nil {
			snap.HasUnlimitedMonthlyCap = true
		} else if v, ok := hostenv.AnyFloat(val); ok {
			n := int64(v)
			snap.MonthlyLimitCents = &n
		}
	}
	if b, ok := cred["autoTopUpEnabled"].(bool); ok {
		snap.AutoTopUpEnabled = &b
	}
	return snap
}

func resolveMonthlyCursorPlan(raw, desktopPlan map[string]any) map[string]any {
	if desktopPlan != nil {
		return desktopPlan
	}
	if ind, ok := raw["individualUsage"].(map[string]any); ok {
		plan, _ := ind["plan"].(map[string]any)
		return plan
	}
	return nil
}

func applyMonthlyCursorQuota(q *Quota, raw, plan map[string]any) {
	q.AllowancePeriod = "monthly"
	q.AllowanceResetAt = hostenv.ExtractNestedTimestampMs(raw, []string{"billingCycleEnd"}, []string{"billing_cycle_end"}, []string{"planInfo", "billingCycleEnd"})
	if plan != nil {
		applyMonthlyCursorPlanFields(q, plan)
	}
	if ind, ok := raw["individualUsage"].(map[string]any); ok {
		if od, ok := ind["onDemand"].(map[string]any); ok {
			if u, ok := hostenv.AnyFloat(od["used"]); ok {
				n := int64(u)
				q.OnDemandUsedCents = &n
			}
			if l, ok := hostenv.AnyFloat(od["limit"]); ok {
				n := int64(l)
				q.OnDemandLimitCents = &n
			}
			if en, ok := od["enabled"].(bool); ok {
				q.OnDemandEnabled = &en
			}
		}
	}
	if b, ok := raw["isUnlimited"].(bool); ok {
		q.IsUnlimited = b
	}
}

func applyMonthlyCursorPlanFields(q *Quota, plan map[string]any) {
	if pct, ok := hostenv.AnyFloat(plan["totalPercentUsed"]); ok {
		p := int(math.Round(hostenv.ClampFloat(pct, 0, 100)))
		q.UsedPercent, q.RemainingPercent, q.HasUsage = p, 100-p, true
	}
	if ap, ok := hostenv.AnyFloat(plan["autoPercentUsed"]); ok {
		q.AutoPercentUsed = &ap
	}
	if ap, ok := hostenv.AnyFloat(plan["apiPercentUsed"]); ok {
		q.APIPercentUsed = &ap
	}
	if u, ok := hostenv.AnyFloat(plan["includedSpend"]); ok {
		n := int64(u)
		q.PlanUsedCents = &n
	} else if u, ok := hostenv.AnyFloat(plan["used"]); ok {
		n := int64(u)
		q.PlanUsedCents = &n
	}
	if l, ok := hostenv.AnyFloat(plan["limit"]); ok {
		n := int64(l)
		q.PlanLimitCents = &n
		if !q.HasUsage && q.PlanUsedCents != nil && l > 0 {
			p := int(math.Round(hostenv.ClampFloat(float64(*q.PlanUsedCents)/l*100, 0, 100)))
			q.UsedPercent, q.RemainingPercent, q.HasUsage = p, 100-p, true
		}
	}
}

func cursorPlanBadge(membership string) string {
	switch strings.ToLower(strings.TrimSpace(membership)) {
	case "free":
		return "FREE"
	case "pro", "pro_student":
		return "PRO"
	case "pro_plus":
		return "PRO_PLUS"
	case "ultra", "unified_ultra", "super":
		return "ULTRA"
	case "enterprise", "business", "team":
		return "ENTERPRISE"
	case "free_trial":
		return "FREE_TRIAL"
	default:
		if strings.TrimSpace(membership) != "" {
			return strings.ToUpper(strings.TrimSpace(membership))
		}
		return "UNKNOWN"
	}
}
