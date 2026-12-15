package calibration

import (
	"math"
	"testing"
)

func TestCreditRateSharedAcrossAccountsAndTiers(t *testing.T) {
	dir := t.TempDir()
	cal := NewQuotaCalibrator(dir)
	now := int64(1_760_000_000_000)
	resetAt := now + 15*24*3600*1000
	windowMs := int64(30 * 24 * 3600 * 1000)

	// 1. 账号 A（FREE，总 3500 积分，已耗 352.3，实测 $4.06 / 524 次，无开局 100% 快照）
	accA := QuotaBucketInput{
		HistoryID: "plat::acc-a::cycle", Platform: "plat", AccountKey: "acc-a", Tier: "FREE", PricingMode: "standard",
		TierPoolKey: "plat::FREE::monthly", BucketKey: "plat:cycle", PoolKey: "plat", Period: "monthly",
		Label: "积分包折算", RemainingFraction: (3500.0 - 352.3) / 3500.0,
		CreditsUsed: 352.3, CreditsTotal: 3500.0, ResetTimeMs: resetAt, WindowMs: windowMs, PriorBudgetUsd: 15.0,
	}
	if !cal.EnsureCreditRateSeeded(accA, 4.06, 122_000_000, 524, 0, now) {
		t.Fatalf("expected EnsureCreditRateSeeded to seed platform credit rate")
	}
	estA := cal.EstimateOnly(accA, 4.06, 122_000_000, 524, 0, now)
	if estA.Source != "calibrated" || estA.UsdPer100Credits == nil || *estA.UsdPer100Credits < 0.8 || *estA.UsdPer100Credits > 1.3 {
		t.Fatalf("expected calibrated accA with usdPer100 ~1.15, got src=%s rate=%v total=%.2f", estA.Source, estA.UsdPer100Credits, estA.PredictedTotalUsd)
	}
	if estA.CleanDeltaCredits < 340 || estA.CleanDeltaCredits > 365 {
		t.Fatalf("expected CleanDeltaCredits ~352.3, got %.2f", estA.CleanDeltaCredits)
	}

	// 2. 账号 B（同为 FREE 但总积分 7500，未消耗）：应按 7500 × 共享单价推算总额（≈$86），绝非写死 $15
	accB := QuotaBucketInput{
		HistoryID: "plat::acc-b::cycle", Platform: "plat", AccountKey: "acc-b", Tier: "FREE", PricingMode: "standard",
		TierPoolKey: "plat::FREE::monthly", BucketKey: "plat:cycle", PoolKey: "plat", Period: "monthly",
		Label: "积分包折算", RemainingFraction: 1.0,
		CreditsUsed: 0, CreditsTotal: 7500.0, ResetTimeMs: resetAt, WindowMs: windowMs, PriorBudgetUsd: 15.0,
	}
	estB := cal.EstimateOnly(accB, 0, 0, 0, 0, now)
	if estB.Source != "credit_rate" {
		t.Fatalf("expected accB to inherit credit_rate, got %s (pred=%.2f)", estB.Source, estB.PredictedTotalUsd)
	}
	if estB.PredictedTotalUsd < 75.0 || estB.PredictedTotalUsd > 95.0 {
		t.Fatalf("expected accB predicted total ~86 for 7500 credits, got %.2f", estB.PredictedTotalUsd)
	}

	// 3. 账号 C（FREE，总 7500 积分，远端已耗 1840.4，本机 0 消耗）：应给出总额 ≈$86、剩余 ≈$65、断档 ≈$21
	accC := accB
	accC.HistoryID = "plat::acc-c::cycle"
	accC.AccountKey = "acc-c"
	accC.CreditsUsed = 1840.4
	accC.RemainingFraction = (7500.0 - 1840.4) / 7500.0
	estC := cal.EstimateOnly(accC, 0, 0, 0, 0, now)
	if estC.Source != "credit_rate" || !estC.HasRemoteGap || estC.EstimatedGapCostUsd < 18.0 || estC.RemainingUsd < 55.0 {
		t.Fatalf("expected accC gap & remaining derived from credit_rate, got %+v", estC)
	}

	// 4. 账号 D（PRO 跨套餐，总 10000 积分）共享同平台单价，自身产生大量消耗后独立收敛到自己的单价（$2.00 / 100 积分）
	accD := accB
	accD.HistoryID = "plat::acc-d::cycle"
	accD.AccountKey = "acc-d"
	accD.Tier = "PRO"
	accD.TierPoolKey = "plat::PRO::monthly"
	accD.CreditsTotal = 10000.0
	estDInit := cal.EstimateOnly(accD, 0, 0, 0, 0, now)
	if estDInit.Source != "credit_rate" || estDInit.PredictedTotalUsd < 100.0 {
		t.Fatalf("expected PRO accD to inherit cross-tier credit_rate, got %+v", estDInit)
	}
	accD.RemainingFraction = 1.0
	cal.ObserveAndEstimate(accD, 0, 0, 0, 0, now)
	accD.CreditsUsed = 2500.0
	accD.RemainingFraction = 0.75
	estDOwn := cal.ObserveAndEstimate(accD, 50.0, 20_000_000, 80, 0, now+3600_000)
	if estDOwn.Source != "calibrated" || estDOwn.UsdPer100Credits == nil || math.Abs(*estDOwn.UsdPer100Credits-2.0) > 0.2 {
		t.Fatalf("expected accD to converge to its own $2.00/100cr rate, got %+v", estDOwn)
	}

	// 5. 跨机便携包导出与导入完整保留 credit_rate 与历史单价
	bundle := cal.ExportPortableBundle("plat")
	cal2 := NewQuotaCalibrator(t.TempDir())
	if applied := cal2.ImportPortableBundle(bundle, "merge"); applied == 0 {
		t.Fatalf("expected portable import to apply credit_rate memories")
	}
	estB2 := cal2.EstimateOnly(accB, 0, 0, 0, 0, now)
	if estB2.Source != "credit_rate" || estB2.UsdPer100Credits == nil {
		t.Fatalf("expected imported calibrator to resolve credit_rate, got %+v", estB2)
	}
}

func TestCreditPackAdditionDoesNotResetCalibration(t *testing.T) {
	cal := NewQuotaCalibrator(t.TempDir())
	now := int64(1_760_000_000_000)
	resetAt := now + 15*24*3600*1000
	windowMs := int64(30 * 24 * 3600 * 1000)

	in := QuotaBucketInput{
		HistoryID: "plat::pack::cycle", Platform: "plat", AccountKey: "pack", Tier: "FREE", PricingMode: "standard",
		BucketKey: "plat:cycle", PoolKey: "plat", Period: "monthly", Label: "积分包折算",
		RemainingFraction: 1.0, CreditsUsed: 0, CreditsTotal: 1000, ResetTimeMs: resetAt, WindowMs: windowMs, PriorBudgetUsd: 15,
	}
	cal.ObserveAndEstimate(in, 0, 0, 0, 0, now)
	// 消耗 100 积分 ($1.00)
	in.CreditsUsed = 100
	in.RemainingFraction = 0.9
	cal.ObserveAndEstimate(in, 1.0, 1_000_000, 10, 0, now+1000)
	// 中途签到新增 500 积分包（Total 1000 -> 1500，Used 从 100 -> 200，Fraction 反而从 0.90 -> 0.867 或若新增 2000 甚至跳升到 0.933）
	in.CreditsTotal = 3000
	in.CreditsUsed = 200
	in.RemainingFraction = (3000.0 - 200.0) / 3000.0
	est := cal.ObserveAndEstimate(in, 2.0, 2_000_000, 20, 0, now+2000)
	if est.Source != "calibrated" || est.UsdPer100Credits == nil || math.Abs(*est.UsdPer100Credits-1.0) > 0.25 {
		t.Fatalf("expected pack addition not to corrupt $1.00/100cr calibration, got %+v", est)
	}
}
