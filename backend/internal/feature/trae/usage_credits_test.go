package trae

import (
	"context"
	"fmt"
	"math"
	"testing"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/usage"
	"motehalo/backend/internal/feature/trae/codec"
)

func makeTraeEvents(email string, startMs int64, count int, totalCost float64) []spi.UsageEvent {
	per := totalCost / float64(count)
	evs := make([]spi.UsageEvent, 0, count)
	for i := 0; i < count; i++ {
		c := per
		evs = append(evs, spi.UsageEvent{
			ID: fmt.Sprintf("tr_%s_%d", email, i), TimestampMs: startMs + int64(i)*60_000,
			Model: "claude-sonnet-4-5", AccountEmail: email, Status: "success",
			InputTokens: 1000, CacheReadTokens: 100_000, OutputTokens: 500, CostUsd: &c,
		})
	}
	return evs
}

func TestTraeCreditsPrecisionUnlimitedAndNonResettingIsolation(t *testing.T) {
	// 1. 无限包 (-1) 与有限包共存时，无限包的 spent 不得污染有限包的 CreditsUsed
	raw := map[string]any{
		"is_credits_billing": true,
		"user_entitlement_pack_list": []any{
			map[string]any{
				"entitlement_base_info": map[string]any{"product_type": 100, "quota": map[string]any{"credits_limit": -1}},
				"usage":                 map[string]any{"credits_amount": 999.0},
			},
			map[string]any{
				"entitlement_base_info": map[string]any{"product_type": 0, "quota": map[string]any{"credits_limit": 200.0}},
				"usage":                 map[string]any{"credits_amount": 10.0},
			},
		},
	}
	parsed := codec.ParseTraeQuota(true, raw, nil, nil, "CNExpress", 0)
	if !parsed.CreditsUnlimited || parsed.CreditsUsed != 10.0 {
		t.Fatalf("unlimited pack spent must not pollute finite CreditsUsed, got %+v", parsed)
	}

	dir := t.TempDir()
	plug := New()
	plug.calibrator = usage.NewQuotaCalibrator(dir)
	plug.ledger = usage.NewCreditsLedger(dir)

	nowMs := int64(1_797_300_000_000)
	resetAt := nowMs + 20*24*3600*1000
	ctx := context.Background()
	rates := plug.PricingRates()

	// 2. 精确浮点积分校准（200 / 2000，RemainingPercent 刻意偏差仍按精确 200/2000 计算）
	acc1 := spi.StoredAccount{
		ID: "t1", Platform: PlatformID, Identity: "t1@trae.test",
		Payload: hostenv.MustMarshalJSON(Payload{Variant: VariantCN, UserID: "t1"}),
		Quota: hostenv.MustMarshalJSON(Quota{
			PlanLabel: "PRO", UsageModel: "credits", HasUsage: true, RemainingPercent: 88,
			CreditsUsed: 200, CreditsLimit: 2000, CreditsRemaining: 1800, ResetAt: resetAt,
		}),
	}
	ev1 := makeTraeEvents("t1@trae.test", nowMs-3600_000, 12, 3.00)
	s1 := plug.BuildAccountUsageSummary(ctx, acc1, ev1, rates, "standard", nowMs)
	if len(s1.Buckets) == 0 || math.Abs(s1.Buckets[0].RemainingFraction-0.90) > 1e-6 {
		t.Fatalf("expected exact float RemainingFraction=0.90 (not coarse 0.88), got %+v", s1.Buckets)
	}
	if s1.PredictionSource != "calibrated" || s1.UsdPer100Credits == nil || math.Abs(*s1.UsdPer100Credits-1.5) > 0.3 {
		t.Fatalf("expected exact float Trae credit rate ~$1.50/100cr, got %+v", s1)
	}

	// 3. 无月度重置时间（resetAt==0）的未动用赠送积分号按各自剩余积分折算，不制造虚假断档
	accGiftA := spi.StoredAccount{
		ID: "t2", Platform: PlatformID, Identity: "t2@trae.test",
		Payload: hostenv.MustMarshalJSON(Payload{Variant: VariantCN, UserID: "t2"}),
		Quota: hostenv.MustMarshalJSON(Quota{
			PlanLabel: "FREE", UsageModel: "credits", HasUsage: true, RemainingPercent: 40,
			CreditsUsed: 600, CreditsLimit: 1000, CreditsRemaining: 400, ResetAt: 0,
		}),
	}
	accGiftB := spi.StoredAccount{
		ID: "t3", Platform: PlatformID, Identity: "t3@trae.test",
		Payload: hostenv.MustMarshalJSON(Payload{Variant: VariantCN, UserID: "t3"}),
		Quota: hostenv.MustMarshalJSON(Quota{
			PlanLabel: "FREE", UsageModel: "credits", HasUsage: true, RemainingPercent: 80,
			CreditsUsed: 200, CreditsLimit: 1000, CreditsRemaining: 800, ResetAt: 0,
		}),
	}
	sA := plug.BuildAccountUsageSummary(ctx, accGiftA, ev1, rates, "standard", nowMs)
	sB := plug.BuildAccountUsageSummary(ctx, accGiftB, ev1, rates, "standard", nowMs)
	if sA.EstimatedGapCostUsd != 0 || sB.EstimatedGapCostUsd != 0 {
		t.Fatalf("untouched non-resetting Trae accounts must not fabricate gap: A=%.2f B=%.2f", sA.EstimatedGapCostUsd, sB.EstimatedGapCostUsd)
	}
	if math.Abs(sB.PredictedWeeklyUsd/sA.PredictedWeeklyUsd-2.0) > 0.05 {
		t.Fatalf("expected budgets proportional to remaining (800 vs 400), got A=%.2f B=%.2f", sA.PredictedWeeklyUsd, sB.PredictedWeeklyUsd)
	}
}
