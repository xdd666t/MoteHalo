package codec

import (
	"math"
	"strings"

	"motehalo/backend/internal/ai/usage"
)

// CycleCreditsInput 承载周期额度积分换算所需的纯字段快照。
type CycleCreditsInput struct {
	HasUsage         bool
	CreditsUnlimited bool
	CreditsLimit     float64
	CreditsUsed      float64
	CreditsRemaining float64
	UsageModel       string
	FastRequestLimit float64
	FastRequestUsed  float64
	RemainingPercent int
}

// PriorBudgetUsd 根据套餐标签估算月度先验美元预算。
func PriorBudgetUsd(planLabel string) float64 {
	p := strings.ToUpper(strings.TrimSpace(planLabel))
	switch {
	case strings.Contains(p, "ULTRA"):
		return 120.0
	case strings.Contains(p, "PRO") || strings.Contains(p, "SOLO"):
		return 40.0
	case strings.Contains(p, "LITE"):
		return 20.0
	default:
		return 10.0
	}
}

// TierPoolKey 构造套餐群体校准池键。
func TierPoolKey(platformID, planLabel string) string {
	t := strings.ToUpper(strings.TrimSpace(planLabel))
	if t == "" {
		t = "FREE"
	}
	return platformID + "::" + t + "::monthly"
}

// ResolveCycleCredits 结合远端快照与本地积分账本计算当前周期的消耗、总额与剩余比例。
func ResolveCycleCredits(in CycleCreditsInput, resetAt int64, ledger *usage.CreditsLedger, key string, win usage.DateWindow, st usage.WindowAggregateStats, nowMs int64) (usedCr, totCr, remFrac, rawUsed, rawTot float64, hasLedger bool) {
	remFrac = 1.0
	if !in.HasUsage || in.CreditsUnlimited {
		return
	}
	if in.CreditsLimit > 0 {
		rawUsed = math.Max(0, in.CreditsUsed)
		leftCr := in.CreditsRemaining
		if leftCr <= 0 && in.CreditsLimit > rawUsed {
			leftCr = math.Max(0, in.CreditsLimit-rawUsed)
		}
		rawTot = leftCr + rawUsed
		var ledgerDelta float64
		var ledgerFirstTs int64
		if ledger != nil {
			ledgerDelta, ledgerFirstTs, hasLedger = ledger.WindowStats(key, win.StartMs, nowMs)
		}
		hasLocal := st.RequestCount > 0 || st.CostUsd > 0
		if resetAt > nowMs {
			usedCr = math.Max(rawUsed, ledgerDelta)
		} else if !hasLocal {
			usedCr = ledgerDelta
		} else if hasLedger && (st.FirstEventMs == 0 || ledgerFirstTs <= st.FirstEventMs) {
			usedCr = ledgerDelta
		} else {
			usedCr = math.Max(rawUsed, ledgerDelta)
		}
		totCr = math.Max(0, leftCr+usedCr)
		if totCr > 0 {
			remFrac = math.Max(0, math.Min(1, leftCr/totCr))
		}
		return usedCr, totCr, remFrac, rawUsed, rawTot, hasLedger
	}
	if in.UsageModel == "fast_request" && in.FastRequestLimit > 0 {
		remFrac = math.Max(0, math.Min(1, math.Max(0, in.FastRequestLimit-in.FastRequestUsed)/in.FastRequestLimit))
		return
	}
	remFrac = math.Max(0, math.Min(1, float64(in.RemainingPercent)/100.0))
	return
}
