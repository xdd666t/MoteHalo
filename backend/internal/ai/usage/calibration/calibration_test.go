package calibration

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"motehalo/backend/internal/ai/spi"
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

func TestSmallDropRemoteGapAndTwoSegmentOutlierProtection(t *testing.T) {
	cal := NewQuotaCalibrator(t.TempDir())
	now := time.Now().UnixMilli()
	sevenD := int64(7 * 24 * 3600 * 1000)
	resetWk := now + 5*24*3600*1000
	cycStart := resetWk - sevenD

	// 1. 精细浮点精度下，< 3% 小跌段（2.32%，本机仅 $0.226 -> 隐含 $9.74 vs 参考 $120）必须被拦截，不得拉低周额
	inFine := QuotaBucketInput{
		HistoryID: "smallgap@test::gemini:weekly", Platform: "antigravity", AccountKey: "smallgap@test",
		Tier: "PRO", PricingMode: "standard", TierPoolKey: "antigravity::PRO::gemini::weekly",
		BucketKey: "gemini:weekly", PoolKey: "gemini", Period: "weekly", Label: "Gemini · Weekly",
		ResetTimeMs: resetWk, WindowMs: sevenD, FixedCadence: true, PriorBudgetUsd: 120,
	}
	inFine.RemainingFraction = 1.0
	cal.ObserveAndEstimate(inFine, 0, 0, 0, 0, cycStart+10*60_000)
	inFine.RemainingFraction = 0.85 // 干净 15% = $18 -> $120
	cal.ObserveAndEstimate(inFine, 18.0, 5_000_000, 15, 0, cycStart+20*60_000)
	inFine.RemainingFraction = 0.8268 // 污染 2.32%，本机仅 +$0.226 -> 隐含 $9.74
	estFine := cal.ObserveAndEstimate(inFine, 18.226, 5_100_000, 17, 0, cycStart+30*60_000)
	if !estFine.HasRemoteGap {
		t.Fatalf("expected 2.32%% remote gap flagged, got %+v", estFine)
	}
	if estFine.PredictedTotalUsd < 116 || estFine.PredictedTotalUsd > 124 {
		t.Fatalf("2.32%% remote gap polluted budget away from $120: %+v", estFine)
	}

	// 2. 仅 2 段时（干净 $120 + 并发污染 $50，高于 0.35*120=$42 但低于 0.55*120=$66），2 段聚类过滤必须剔除低段
	inTwo := inFine
	inTwo.HistoryID = "twoseg@test::gemini:weekly"
	inTwo.AccountKey = "twoseg@test"
	inTwo.RemainingFraction = 1.0
	cal.ObserveAndEstimate(inTwo, 0, 0, 0, 0, cycStart+10*60_000)
	inTwo.RemainingFraction = 0.90 // 干净 10% = $12 -> $120
	cal.ObserveAndEstimate(inTwo, 12.0, 4_000_000, 10, 0, cycStart+20*60_000)
	inTwo.RemainingFraction = 0.85 // 并发污染 5%，本机仅 +$2.50 -> $50
	estTwo := cal.ObserveAndEstimate(inTwo, 14.5, 4_500_000, 13, 0, cycStart+30*60_000)
	if !estTwo.HasRemoteGap {
		t.Fatalf("expected 2-segment cluster filter to flag remote gap, got %+v", estTwo)
	}
	if estTwo.PredictedTotalUsd < 114 || estTwo.PredictedTotalUsd > 125 {
		t.Fatalf("expected 2-segment filter to drop $50 outlier and hold ~$120, got %+v", estTwo)
	}

	// 3. 粗糙整数 1% 精度：2% 严重断层（$0.15 -> 扣 1% 量化余量仍仅 $15 < $42）应被拦，而正常 2%（$1.60）应放行
	inCoarse := QuotaBucketInput{
		HistoryID: "coarse@test::7d", Platform: "plat", AccountKey: "coarse@test",
		Tier: "PLUS", PricingMode: "standard", TierPoolKey: "plat::PLUS::main::weekly",
		BucketKey: "7d", PoolKey: "main", Period: "weekly", Label: "7d",
		ResetTimeMs: resetWk, WindowMs: sevenD, FixedCadence: true, PriorBudgetUsd: 120,
	}
	inCoarse.RemainingFraction = 1.0
	cal.ObserveAndEstimate(inCoarse, 0, 0, 0, 0, cycStart+10*60_000)
	inCoarse.RemainingFraction = 0.90 // 10% = $12 -> $120
	cal.ObserveAndEstimate(inCoarse, 12.0, 4_000_000, 10, 0, cycStart+20*60_000)
	inCoarse.RemainingFraction = 0.88 // 污染 2%，本机仅 +$0.15
	estCoarse := cal.ObserveAndEstimate(inCoarse, 12.15, 4_050_000, 11, 0, cycStart+30*60_000)
	if !estCoarse.HasRemoteGap || estCoarse.PredictedTotalUsd < 115 {
		t.Fatalf("expected coarse 2%% remote gap rejected and budget kept near $120, got %+v", estCoarse)
	}
}

func TestFixedCadenceWeeklyIdleStartAndFullStartNoFalseRemoteGapLock(t *testing.T) {
	cal := NewQuotaCalibrator(t.TempDir())
	now := time.Now().UnixMilli()
	sevenD := int64(7 * 24 * 3600 * 1000)
	fiveH := int64(5 * 3600 * 1000)
	resetWk := now + 6*24*3600*1000
	cycWkStart := resetWk - sevenD

	// 1. 固定节拍周窗（如周日 08:19 自动重置，09:47 才发首条消息，延迟 88m）：绝不误判 startedRemotely 锁死整轮
	inWk := QuotaBucketInput{
		HistoryID: "fixed@test::gemini:weekly", Platform: "antigravity", AccountKey: "fixed@test",
		Tier: "ULTRA LITE", PricingMode: "standard", TierPoolKey: "antigravity::ULTRA_LITE::gemini::weekly",
		BucketKey: "gemini:weekly", PoolKey: "gemini", Period: "weekly", Label: "Gemini · Weekly",
		RemainingFraction: 0.8959, ResetTimeMs: resetWk, WindowMs: sevenD, FixedCadence: true,
		PriorBudgetUsd: 600, FirstLocalEventMs: cycWkStart + 88*60_000,
	}
	estWk := cal.ObserveAndEstimate(inWk, 61.99, 150_000_000, 80, 0, cycWkStart+140*60_000)
	if estWk.HasRemoteGap || estWk.Source != "calibrated" || estWk.PredictedTotalUsd < 570 || estWk.PredictedTotalUsd > 620 {
		t.Fatalf("fixed-cadence weekly idle gap falsely locked calibration: %+v", estWk)
	}

	// 2. 固定节拍周窗若真有跨端大断档（43% 仅观测 $6 -> $13.95 << 55%*$600），仍由 wholeCycleLowFactor 拦截
	inWkGap := inWk
	inWkGap.HistoryID = "fixedgap@test::gemini:weekly"
	inWkGap.AccountKey = "fixedgap@test"
	inWkGap.RemainingFraction = 0.57
	estWkGap := cal.ObserveAndEstimate(inWkGap, 6.0, 2_000_000, 5, 0, cycWkStart+140*60_000)
	if !estWkGap.HasRemoteGap || estWkGap.Source == "calibrated" {
		t.Fatalf("expected genuine remote gap on fixed-cadence weekly still blocked, got %+v", estWkGap)
	}

	// 3. 5h 触发型短窗若在首事件前 32s 已实测到 100% 满额检查点，即使晚于 cycleStart > 90s 也不误锁
	reset5h := now + 4*3600*1000
	cyc5hStart := reset5h - fiveH
	in5h := QuotaBucketInput{
		HistoryID: "fullstart5h@test::gemini:5h", Platform: "antigravity", AccountKey: "fullstart5h@test",
		Tier: "PRO", PricingMode: "standard", TierPoolKey: "antigravity::PRO::gemini::5h",
		BucketKey: "gemini:5h", PoolKey: "gemini", Period: "5h", Label: "Gemini · 5h",
		ResetTimeMs: reset5h, WindowMs: fiveH, PriorBudgetUsd: 30,
		FirstLocalEventMs: cyc5hStart + 4*60_000 + 2_000,
	}
	in5h.RemainingFraction = 1.0
	cal.ObserveAndEstimate(in5h, 0, 0, 0, 0, cyc5hStart+3*60_000+30_000)
	in5h.RemainingFraction = 0.70
	est5h := cal.ObserveAndEstimate(in5h, 9.0, 3_000_000, 12, 0, cyc5hStart+30*60_000)
	if est5h.HasRemoteGap || est5h.Source != "calibrated" || est5h.PredictedTotalUsd < 28 || est5h.PredictedTotalUsd > 32 {
		t.Fatalf("observed 100%% checkpoint before first event should prevent false startedRemotely lock: %+v", est5h)
	}
}

func TestLegacyHistoryIDTierScopedFallback(t *testing.T) {
	cal := NewQuotaCalibrator(t.TempDir())
	now := time.Now().UnixMilli()
	sevenD := int64(7 * 24 * 3600 * 1000)
	resetOld := now - sevenD
	resetNow := now + 5*24*3600*1000

	// 旧单号裸邮箱在 TEAM 下校准出 $210
	oldIn := QuotaBucketInput{
		HistoryID: "codex:7d:dup@example.com", Platform: "codex", AccountKey: "dup@example.com",
		Tier: "TEAM", PricingMode: "standard", TierPoolKey: "codex::TEAM::codex::weekly",
		BucketKey: "7d", PoolKey: "codex", Period: "weekly", Label: "7d",
		ResetTimeMs: resetOld, WindowMs: sevenD, PriorBudgetUsd: 240,
		FirstLocalEventMs: resetOld - sevenD + 1000,
	}
	oldIn.RemainingFraction = 1.0
	cal.ObserveAndEstimate(oldIn, 0, 0, 0, 0, resetOld-sevenD+500)
	oldIn.RemainingFraction = 0.70
	cal.ObserveAndEstimate(oldIn, 63.0, 2_000_000, 20, 0, resetOld-sevenD+3600_000)

	// 键拆分为 email#scope 后，同套餐 TEAM 应平滑继承 $210 记忆
	teamSplit := QuotaBucketInput{
		HistoryID: "codex:7d:dup@example.com#cacdb6a8", LegacyHistoryID: "codex:7d:dup@example.com",
		Platform: "codex", AccountKey: "dup@example.com#cacdb6a8",
		Tier: "TEAM", PricingMode: "standard", TierPoolKey: "codex::TEAM::codex::weekly",
		BucketKey: "7d", PoolKey: "codex", Period: "weekly", Label: "7d",
		RemainingFraction: 1.0, ResetTimeMs: resetNow, WindowMs: sevenD, PriorBudgetUsd: 240,
	}
	estTeam := cal.EstimateOnly(teamSplit, 0, 0, 0, 0, now)
	if estTeam.Source != "ewma" || estTeam.PredictedTotalUsd < 200 || estTeam.PredictedTotalUsd > 220 {
		t.Fatalf("expected TEAM scoped key to inherit bare-email TEAM memory ~$210, got %+v", estTeam)
	}

	// 同邮箱 FREE 套餐绝不可串用 TEAM 的 $210 记忆
	freeSplit := teamSplit
	freeSplit.HistoryID = "codex:7d:dup@example.com#695f18e5"
	freeSplit.AccountKey = "dup@example.com#695f18e5"
	freeSplit.Tier = "FREE"
	freeSplit.TierPoolKey = "codex::FREE::codex::weekly"
	freeSplit.PriorBudgetUsd = 25
	estFree := cal.EstimateOnly(freeSplit, 0, 0, 0, 0, now)
	if estFree.Source != "prior" || estFree.PredictedTotalUsd != 25 {
		t.Fatalf("FREE account must stay isolated from TEAM legacy memory, got %+v", estFree)
	}
}

func TestQ01LowDeltaAdmissionAndPreauthGuard(t *testing.T) {
	cal := NewQuotaCalibrator(t.TempDir())
	now := time.Now().UnixMilli()
	fiveH := int64(5 * 3600 * 1000)
	sevenD := int64(7 * 24 * 3600 * 1000)

	// Antigravity 5h 污染场景：dF=0.01095, cost=$0.49 -> rawWhole=$44.75 << ref=$140.69
	agHasGap := false
	admitAG := evaluateWholeCycleAdmission(0.01095, 0.49, 0, 0, 0.02, 140.69, 0, 20, true, false, &agHasGap)
	if admitAG || !agHasGap {
		t.Fatalf("expected AG 5h low-delta pollution blocked (admit=%v gap=%v)", admitAG, agHasGap)
	}

	// Codex 7d 污染场景：dF=0.01, cost=$0.38 -> rawWhole=$38 << ref=$118
	cxHasGap := false
	admitCX := evaluateWholeCycleAdmission(0.01, 0.38, 0, 0, 0.02, 118.0, 0, 8, false, false, &cxHasGap)
	if admitCX || !cxHasGap {
		t.Fatalf("expected Codex 7d low-delta pollution blocked (admit=%v gap=%v)", admitCX, cxHasGap)
	}

	// 无满额起点且 dF<0.03 & obsReqs<10 时，0.65*ref (<0.75) 也必须拦截抵御并发预扣
	preHasGap := false
	if evaluateWholeCycleAdmission(0.02, 1.82, 0, 0, 0.02, 140.0, 0, 5, false, false, &preHasGap) || !preHasGap {
		t.Fatalf("expected pre-auth small single-checkpoint ratio 0.65*ref blocked")
	}

	// 端到端验证稳态合法段 dF=0.01, cost=$1.39, ref=$141.52 仍被允许
	okGap := false
	if !evaluateWholeCycleAdmission(0.01, 1.39, 0, 0, 0.02, 141.52, 0, 21, true, false, &okGap) || okGap {
		t.Fatalf("expected legitimate steady-state dF=0.01 segment admitted")
	}

	// Q-02: RecordWindowPairRatio 拦截预扣拉偏（2.867 / 3.148），放行大样本真实比例变更
	pk := "nova::ULTRA LITE::pool"
	cal.RecordWindowPairRatio(pk, 0.40, 0.10, now-fiveH) // 4.0 (w=0.40)
	cal.RecordWindowPairRatio(pk, 0.60, 0.15, now-sevenD/100)
	cal.RecordWindowPairRatio(pk, 0.086, 0.03, now) // 2.867, dFracLong=0.03 >= 0.015 仍须被拦截
	cal.RecordWindowPairRatio(pk, 0.0944, 0.03, now) // 3.147
	if got := cal.pairRatios[pk].Ratio; got != 4.0 {
		t.Fatalf("expected pairRatio protected at 4.0 from preauth noise, got %.4f", got)
	}
	cal.RecordWindowPairRatio(pk, 0.80, 0.20, now) // 大样本真实变迁 4.0 -> 4.0
	cal.RecordWindowPairRatio(pk, 0.60, 0.20, now) // 大样本 dFracLong=0.20 >= 0.15 && dFracShort=0.60 >= 0.40 -> 允许跟随 3.0
	if got := cal.pairRatios[pk].Ratio; got >= 3.99 {
		t.Fatalf("expected large-sample true ratio shift to update pairRatio, got %.4f", got)
	}
}

func TestV4ToV5MigrationHealsLedgerMemoryAndPairRatiosLosslessly(t *testing.T) {
	dir := t.TempDir()
	raw := calibratorDisk{
		Version: 4,
		Samples: []quotaSample{
			{
				HistoryID: "acc@test::pool:5h::t=ULTRA_LITE::m=standard", CycleStartMs: 1000, ResetTimeMs: 999999,
				Checkpoints: []quotaCheckpoint{
					{AtMs: 10000, Fraction: 1.00},
					{AtMs: 20000, Fraction: 0.96},
					{AtMs: 30000, Fraction: 0.92},
					{AtMs: 40000, Fraction: 0.88},
				},
			},
			{
				HistoryID: "acc@test::pool:weekly::t=ULTRA_LITE::m=standard", CycleStartMs: 1000, ResetTimeMs: 9999999,
				Checkpoints: []quotaCheckpoint{
					{AtMs: 10500, Fraction: 1.00},
					{AtMs: 20500, Fraction: 0.99},
					{AtMs: 30500, Fraction: 0.98},
					{AtMs: 40500, Fraction: 0.9660}, // 噪点 2.86
				},
			},
		},
		Memories: map[string]calibratedMemory{
			"acc@test::pool:5h::t=ULTRA_LITE::m=standard": {BudgetUsd: 135.54, Confidence: "high", CleanDeltaFrac: 0.20},
		},
		PairRatios: map[string]calibratedRatio{
			"nova::ULTRA LITE::pool": {Ratio: 3.8245, UpdatedAt: 1000, SampleWeight: 2.0},
		},
		CycleLedger: map[string][]cycleLedgerRecord{
			"acc@test::pool:5h::t=ULTRA_LITE::m=standard": {
				{CleanCostUsd: 0.49, CleanDeltaFrac: 0.0109, CleanRequests: 20, ImpliedBudgetUsd: 44.39, FinalBudgetUsd: 135.54, BaselineBeforeUsd: 140.69, ShiftPct: -68.4, ResetTimeMs: 300000},
				{CleanCostUsd: 15.00, CleanDeltaFrac: 0.10, CleanRequests: 40, ImpliedBudgetUsd: 150.00, FinalBudgetUsd: 150.00, ResetTimeMs: 200000},
				{CleanCostUsd: 1.39, CleanDeltaFrac: 0.01, CleanRequests: 21, ImpliedBudgetUsd: 138.69, FinalBudgetUsd: 141.36, BaselineBeforeUsd: 141.52, ShiftPct: -2.0, ResetTimeMs: 100000},
			},
		},
		DeviceLedgers: map[string]spi.PortableDeviceCycleSummary{
			"dev1": {DeviceID: "dev1", ObservedCostUsd: 42.0},
		},
		OfficialShifts: []spi.OfficialQuotaShiftEvent{
			{ID: "shift1", Kind: "expand"},
		},
	}
	b, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ai_quota_calibration_v1.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	cal := NewQuotaCalibrator(dir)
	const key = "acc@test::pool:5h::t=ULTRA_LITE::m=standard"
	if len(cal.cycleLedger[key]) != 2 {
		t.Fatalf("expected poisoned entry removed while keeping 2 clean entries, got %+v", cal.cycleLedger[key])
	}
	if got := cal.memories[key].BudgetUsd; got < 148 || got > 151 {
		t.Fatalf("expected rebuilt clean memory ~$149, got %.2f (%+v)", got, cal.memories[key])
	}
	if got := cal.pairRatios["nova::ULTRA LITE::pool"].Ratio; math.Abs(got-4.0) > 0.001 {
		t.Fatalf("expected pairRatio healed to median 4.0000, got %.4f", got)
	}
	if len(cal.samples) != 2 || len(cal.deviceLedgers) != 1 || len(cal.officialShifts) != 1 {
		t.Fatalf("migration must preserve samples/deviceLedgers/officialShifts: s=%d d=%d o=%d", len(cal.samples), len(cal.deviceLedgers), len(cal.officialShifts))
	}
	// 幂等性：重新加载 v5 文件必须保持一致且版本为 5
	diskRaw, err := os.ReadFile(filepath.Join(dir, "ai_quota_calibration_v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var saved calibratorDisk
	if err := json.Unmarshal(diskRaw, &saved); err != nil || saved.Version != 5 {
		t.Fatalf("expected persisted version=5, got %d err=%v", saved.Version, err)
	}
	cal2 := NewQuotaCalibrator(dir)
	if cal2.memories[key].BudgetUsd != cal.memories[key].BudgetUsd || cal2.pairRatios["nova::ULTRA LITE::pool"].Ratio != 4.0 {
		t.Fatalf("expected idempotent reload after v5 migration")
	}
}
