package calibration

import (
	"fmt"
	"testing"
	"time"
)

func TestIdleSamplesDoNotEvictActive5hCheckpoints(t *testing.T) {
	cal := NewQuotaCalibrator(t.TempDir())
	now := time.Now().UnixMilli()
	fiveH := int64(5 * 3600 * 1000)
	activeReset := now + 3*3600*1000

	// 1. 活跃账号建立 5h 周期并写入 2 个检查点（1.0 -> 0.90, $15 -> $150 预算）
	activeIn := QuotaBucketInput{
		HistoryID: "active::5h", TierPoolKey: "nova::ULTRA_LITE::main::5h",
		BucketKey: "5h", PoolKey: "main", Period: "5h", Label: "5h",
		ResetTimeMs: activeReset, WindowMs: fiveH, PriorBudgetUsd: 150,
	}
	activeIn.RemainingFraction = 1.0
	cal.ObserveAndEstimate(activeIn, 0, 0, 0, 0, now-2*3600*1000)
	activeIn.RemainingFraction = 0.90
	cal.ObserveAndEstimate(activeIn, 15.0, 500_000, 10, 0, now-3600*1000)

	// 2. 模拟 30 个空闲 100% 账号持续刷新 8 轮（共 240 次刷新，每次 ResetTimeMs 滑动 +30m）
	for round := 0; round < 8; round++ {
		ts := now - int64(8-round)*30*60*1000
		for accIdx := 0; accIdx < 30; accIdx++ {
			idleIn := QuotaBucketInput{
				HistoryID: fmt.Sprintf("idle-%02d::5h", accIdx), TierPoolKey: "nova::PRO::main::5h",
				BucketKey: "5h", PoolKey: "main", Period: "5h", Label: "5h",
				RemainingFraction: 1.0, ResetTimeMs: ts + fiveH, WindowMs: fiveH, PriorBudgetUsd: 30,
			}
			cal.ObserveAndEstimate(idleIn, 0, 0, 0, 0, ts)
		}
	}

	// 空闲账号必须原地覆写、不可复制 240 条刷爆缓冲区，且活跃 5h 检查点必须完整保留
	cal.mu.RLock()
	totalSamples := len(cal.samples)
	activeCps := 0
	for _, s := range cal.samples {
		if s.HistoryID == "active::5h" {
			activeCps = len(s.Checkpoints)
		}
	}
	cal.mu.RUnlock()
	if totalSamples > 35 {
		t.Fatalf("expected deduplicated idle samples <= 35, got %d", totalSamples)
	}
	if activeCps < 2 {
		t.Fatalf("expected active 5h checkpoints preserved (>=2), got %d", activeCps)
	}

	// 3. 活跃账号继续消耗（0.90 -> 0.80, +$15）：仍走分段差分并保持 ~$150
	activeIn.RemainingFraction = 0.80
	est := cal.ObserveAndEstimate(activeIn, 30.0, 1_000_000, 20, 0, now)
	if est.CleanSegmentCount < 2 || est.PredictedTotalUsd < 140 || est.PredictedTotalUsd > 160 {
		t.Fatalf("expected >=2 clean segments and budget ~$150 after idle flood, got %+v", est)
	}
}

func TestTruncatedHistoryAndMidCycleSingleCheckpointAntiPollution(t *testing.T) {
	cal := NewQuotaCalibrator(t.TempDir())
	now := time.Now().UnixMilli()
	fiveH := int64(5 * 3600 * 1000)
	resetAt := now + 50*60*1000

	// 场景 A：时间线截断导致前半周期消费未归属（58% 掉额仅观测到 $41.23 -> rawWhole=$71.16），
	// HistoryTruncated=true 必须完全阻断单点全周期除法并保护先验/记忆不被腰斩。
	inTrunc := QuotaBucketInput{
		HistoryID: "trunc::5h", TierPoolKey: "nova::ULTRA_LITE::main::5h",
		BucketKey: "5h", PoolKey: "main", Period: "5h", Label: "5h",
		RemainingFraction: 0.4206, ResetTimeMs: resetAt, WindowMs: fiveH,
		PriorBudgetUsd: 150, HistoryTruncated: true,
	}
	estTrunc := cal.ObserveAndEstimate(inTrunc, 41.23, 120_000_000, 508, 0, now-1200_000)
	if estTrunc.PredictedTotalUsd < 140 || estTrunc.Source != "prior" {
		t.Fatalf("expected truncated single checkpoint to fall back to prior $150, got %+v", estTrunc)
	}
	if _, polluted := cal.memories["trunc::5h"]; polluted {
		t.Fatalf("expected truncated single checkpoint not to write EWMA memory: %+v", cal.memories["trunc::5h"])
	}

	// 场景 B：即使 HistoryTruncated=false（例如跨设备用掉前半周期），单点无 100% 起点且 rawWhole < 55% refBudget 也必须阻断。
	inCrossDev := inTrunc
	inCrossDev.HistoryID = "crossdev::5h"
	inCrossDev.HistoryTruncated = false
	estCross := cal.ObserveAndEstimate(inCrossDev, 41.23, 120_000_000, 508, 0, now-1200_000)
	if !estCross.HasRemoteGap || estCross.PredictedTotalUsd < 140 {
		t.Fatalf("expected mid-cycle 47%% ratio blocked by wholeCycleLowFactor, got %+v", estCross)
	}
	if _, polluted := cal.memories["crossdev::5h"]; polluted {
		t.Fatalf("expected cross-device mid-cycle checkpoint not to pollute EWMA memory: %+v", cal.memories["crossdev::5h"])
	}

	// 场景 C：trunc::5h 迎来第二个检查点（0.4206 -> 0.3206, +$15.00, +15 reqs），
	// 即使 HistoryTruncated=true，分段差分可抵消前半缺失历史并精准校准到 ~$150！
	inTrunc.RemainingFraction = 0.3206
	estSeg := cal.ObserveAndEstimate(inTrunc, 56.23, 140_000_000, 523, 0, now)
	if estSeg.Source != "calibrated" || estSeg.PredictedTotalUsd < 140 || estSeg.PredictedTotalUsd > 160 {
		t.Fatalf("expected differential segment calibration to converge near $150 despite earlier truncation, got %+v", estSeg)
	}
}

func TestCurrentCycleFallbackShortWindowToleranceAndCrossWindowBlend(t *testing.T) {
	cal := NewQuotaCalibrator(t.TempDir())
	now := time.Now().UnixMilli()
	fiveH := int64(5 * 3600 * 1000)
	sevenD := int64(7 * 24 * 3600 * 1000)
	resetWk := now + 24*3600*1000
	reset5h := now + 3*3600*1000

	// 1. 当前周周期已在 cycleLedger 落盘高置信实测（如他机同步的 $118.82，52% 覆盖），
	// 本机仅观测到局部断层消费时，EstimateOnly 必须保住本周期高置信记录而非跌落到偏低 cross_window。
	wkIn := QuotaBucketInput{
		HistoryID: "acc@test::gemini:weekly", Platform: "antigravity", AccountKey: "acc@test",
		Tier: "PRO", PricingMode: "standard", TierPoolKey: "antigravity::PRO::gemini::weekly",
		BucketKey: "gemini:weekly", PoolKey: "gemini", Period: "weekly", Label: "Gemini · Weekly",
		RemainingFraction: 0.48, ResetTimeMs: resetWk, WindowMs: sevenD,
		PriorBudgetUsd: 120, CrossCheckBudgetUsd: 113.18, CrossCheckSource: "short_to_long_ratio",
	}
	scopedWk := scopedHistoryID(wkIn)
	cal.mu.Lock()
	cal.cycleLedger[scopedWk] = []cycleLedgerRecord{{
		HistoryID: scopedWk, Platform: "antigravity", AccountKey: "acc@test", BucketKey: "gemini:weekly",
		Tier: "PRO", PricingMode: "standard", CycleStartMs: resetWk - sevenD, ResetTimeMs: resetWk,
		CleanCostUsd: 62.02, CleanDeltaFrac: 0.522, CleanRequests: 701, CleanSegments: 4,
		ImpliedBudgetUsd: 118.82, FinalBudgetUsd: 118.82, Confidence: "high", UpdatedAt: now - 3600_000,
	}}
	cal.memories[scopedWk] = calibratedMemory{
		BudgetUsd: 118.82, UpdatedAt: now - 3600_000, Confidence: "high",
		SampleWeight: 0.522, CleanCostUsd: 62.02, CleanDeltaFrac: 0.522, CleanRequests: 701, CycleCount: 1,
	}
	cal.mu.Unlock()

	estWk := cal.EstimateOnly(wkIn, 10.21, 30_000_000, 199, 0, now)
	if estWk.Source != "ewma" || estWk.PredictedTotalUsd < 118.5 || estWk.PredictedTotalUsd > 119.2 {
		t.Fatalf("expected currentCycle high-confidence $118.82 preserved, got %+v", estWk)
	}

	// 2. 5h 短窗收紧开窗容忍至 90s：首事件滞后 7 分钟（420s）必须判为 startedRemotely，阻断单点整周期除法拉低记忆。
	cyc5hStart := reset5h - fiveH
	in5hLag := QuotaBucketInput{
		HistoryID: "lag@test::gemini:5h", Platform: "antigravity", AccountKey: "lag@test",
		Tier: "PRO", PricingMode: "standard", TierPoolKey: "antigravity::PRO::gemini::5h",
		BucketKey: "gemini:5h", PoolKey: "gemini", Period: "5h", Label: "Gemini · 5h",
		RemainingFraction: 0.70, ResetTimeMs: reset5h, WindowMs: fiveH,
		PriorBudgetUsd: 30, FirstLocalEventMs: cyc5hStart + 7*60*1000,
	}
	estLag := cal.ObserveAndEstimate(in5hLag, 7.2, 20_000_000, 60, 0, cyc5hStart+30*60*1000)
	if !estLag.HasRemoteGap || estLag.Source == "calibrated" {
		t.Fatalf("expected 5h 7m start lag blocked as startedRemotely, got %+v", estLag)
	}

	// 3. 稳定双窗倍率 + 本账号高置信周额 ($118.82 / 4.0 = $29.71) 应平滑反校略偏低的 5h 记忆 ($28.26)，
	// 但绝不覆盖跨账号 tier_pool 或半额特例账号。
	cal.RecordWindowPairRatio("antigravity::PRO::gemini", 0.40, 0.10, now-1000)
	cal.RecordWindowPairRatio("antigravity::PRO::gemini", 0.40, 0.10, now)
	ref, ok := cal.ResolveCrossWindowRefScoped("acc@test::gemini:weekly", "PRO", "standard", "antigravity::PRO::gemini::weekly", "antigravity::PRO::gemini", true)
	if !ok || !ref.AccountOwned || ref.BudgetUsd < 29.5 || ref.BudgetUsd > 29.9 || ref.Weight <= 0.35 {
		t.Fatalf("expected account-owned high-weight cross ref ~$29.71, got ok=%v ref=%+v", ok, ref)
	}
	in5hBlend := QuotaBucketInput{
		HistoryID: "acc@test::gemini:5h", Platform: "antigravity", AccountKey: "acc@test",
		Tier: "PRO", PricingMode: "standard", TierPoolKey: "antigravity::PRO::gemini::5h",
		BucketKey: "gemini:5h", PoolKey: "gemini", Period: "5h", Label: "Gemini · 5h",
		RemainingFraction: 1.0, ResetTimeMs: reset5h, WindowMs: fiveH, PriorBudgetUsd: 30,
		CrossCheckBudgetUsd: ref.BudgetUsd, CrossCheckSource: ref.Source,
		CrossCheckWeight: ref.Weight, CrossCheckAccountOwned: ref.AccountOwned,
	}
	scoped5h := scopedHistoryID(in5hBlend)
	cal.mu.Lock()
	cal.memories[scoped5h] = calibratedMemory{
		BudgetUsd: 28.26, UpdatedAt: now - 3600_000, Confidence: "high", SampleWeight: 0.74,
	}
	cal.mu.Unlock()
	bud5h, src5h, _ := cal.ResolveBudgetForMode(in5hBlend, 0, 0, 0, 0, now, "ewma_prior")
	if src5h != "ewma" || bud5h <= 28.6 || bud5h >= 29.8 {
		t.Fatalf("expected 5h memory $28.26 blended toward weekly-implied $29.71, got $%.2f (%s)", bud5h, src5h)
	}
}
