package qoder

import (
	"context"
	"fmt"
	"math"
	"testing"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/usage"
)

func makeQoderEvents(email string, startMs int64, count int, totalCost float64) []spi.UsageEvent {
	per := totalCost / float64(count)
	evs := make([]spi.UsageEvent, 0, count)
	for i := 0; i < count; i++ {
		c := per
		evs = append(evs, spi.UsageEvent{
			ID: fmt.Sprintf("qd_%s_%d", email, i), TimestampMs: startMs + int64(i)*60_000,
			Model: "claude-sonnet-4-5", AccountEmail: email, Status: "success",
			InputTokens: 1000, CacheReadTokens: 100_000, OutputTokens: 500, CostUsd: &c,
		})
	}
	return evs
}

func TestQoderCreditPrecisionAddOnAndLifetimeUntouchedAccounts(t *testing.T) {
	dir := t.TempDir()
	plug := New()
	plug.calibrator = usage.NewQuotaCalibrator(dir)
	plug.ledger = usage.NewCreditsLedger(dir)

	nowMs := int64(1_797_300_000_000)
	resetAt := nowMs + 20*24*3600*1000
	ctx := context.Background()
	rates := plug.PricingRates()

	// 1. 有精确浮点消耗的月度账号（100 / 2000，且 RemainingPercent 刻意失真为 94%）应使用精确浮点 100/2000 校准单价 $3.00/100cr
	acc1 := spi.StoredAccount{
		ID: "q1", Platform: PlatformID, Identity: "q1@qoder.test",
		Payload: hostenv.MustMarshalJSON(Payload{Channel: ChannelCN, UserID: "q1"}),
		Quota: hostenv.MustMarshalJSON(Quota{
			PlanTag: "PRO", HasUsage: true, RemainingPercent: 94, ExpiresAt: resetAt,
			UserQuota: QuotaBucket{Used: 100, Total: 2000, Remaining: 1900, Percentage: 5, Present: true},
		}),
	}
	ev1 := makeQoderEvents("q1@qoder.test", nowMs-3600_000, 12, 3.00)
	s1 := plug.BuildAccountUsageSummary(ctx, acc1, ev1, rates, "standard", nowMs)
	if len(s1.Buckets) == 0 || math.Abs(s1.Buckets[0].RemainingFraction-0.95) > 1e-6 {
		t.Fatalf("expected exact float RemainingFraction=0.95 (not coarse 0.94), got %+v", s1.Buckets)
	}
	if s1.PredictionSource != "calibrated" || s1.UsdPer100Credits == nil || math.Abs(*s1.UsdPer100Credits-3.0) > 0.3 {
		t.Fatalf("expected exact float credit rate ~$3.00/100cr, got %+v", s1)
	}

	// 2. 无重置时间（ExpiresAt==0，永久/一次性赠送池）且本轮未使用：剩 400/1000 与剩 850/1000 应各自按 400 与 850 折算且 0 虚假断档
	accFreeA := spi.StoredAccount{
		ID: "q2", Platform: PlatformID, Identity: "q2@qoder.test",
		Payload: hostenv.MustMarshalJSON(Payload{Channel: ChannelCN, UserID: "q2"}),
		Quota: hostenv.MustMarshalJSON(Quota{
			PlanTag: "FREE", HasUsage: true, RemainingPercent: 40, ExpiresAt: 0,
			UserQuota: QuotaBucket{Used: 600, Total: 1000, Remaining: 400, Percentage: 60, Present: true},
		}),
	}
	accFreeB := spi.StoredAccount{
		ID: "q3", Platform: PlatformID, Identity: "q3@qoder.test",
		Payload: hostenv.MustMarshalJSON(Payload{Channel: ChannelCN, UserID: "q3"}),
		Quota: hostenv.MustMarshalJSON(Quota{
			PlanTag: "FREE", HasUsage: true, RemainingPercent: 85, ExpiresAt: 0,
			UserQuota: QuotaBucket{Used: 150, Total: 1000, Remaining: 850, Percentage: 15, Present: true},
		}),
	}
	sA := plug.BuildAccountUsageSummary(ctx, accFreeA, ev1, rates, "standard", nowMs)
	sB := plug.BuildAccountUsageSummary(ctx, accFreeB, ev1, rates, "standard", nowMs)
	if sA.EstimatedGapCostUsd != 0 || sB.EstimatedGapCostUsd != 0 {
		t.Fatalf("untouched lifetime Qoder accounts must not fabricate gap: A=%.2f B=%.2f", sA.EstimatedGapCostUsd, sB.EstimatedGapCostUsd)
	}
	if sA.PredictedWeeklyUsd >= sB.PredictedWeeklyUsd || math.Abs(sB.PredictedWeeklyUsd/sA.PredictedWeeklyUsd-850.0/400.0) > 0.05 {
		t.Fatalf("expected lifetime Qoder budgets proportional to remaining (400 vs 850), got A=%.2f B=%.2f", sA.PredictedWeeklyUsd, sB.PredictedWeeklyUsd)
	}

	// 3. 含历史已用 AddOnQuota 的月度账号：AddOnQuota 剩余并入可用池，历史 AddOnQuota.Used 不制造假断档
	accAddon := spi.StoredAccount{
		ID: "q4", Platform: PlatformID, Identity: "q4@qoder.test",
		Payload: hostenv.MustMarshalJSON(Payload{Channel: ChannelCN, UserID: "q4"}),
		Quota: hostenv.MustMarshalJSON(Quota{
			PlanTag: "PRO", HasUsage: true, RemainingPercent: 100, ExpiresAt: resetAt,
			UserQuota:  QuotaBucket{Used: 0, Total: 2000, Remaining: 2000, Present: true},
			AddOnQuota: QuotaBucket{Used: 600, Total: 1000, Remaining: 400, Present: true},
		}),
	}
	sAddon := plug.BuildAccountUsageSummary(ctx, accAddon, ev1, rates, "standard", nowMs)
	if sAddon.EstimatedGapCostUsd != 0 || *sAddon.CreditsTotal != 2400 || *sAddon.CreditsUsed != 0 {
		t.Fatalf("expected AddOn remaining included (2400) without fake gap, got %+v", sAddon)
	}
}
