package usage

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"motehalo/backend/internal/ai/spi"
)

func TestWeeklyCalibrationMonotonicConvergenceAndNoDoubleCount(t *testing.T) {
	cal := NewQuotaCalibrator(t.TempDir())
	winMs := int64(7 * 24 * 3600 * 1000)
	baseNow := time.Now().UnixMilli()
	reset1 := baseNow + 6*24*3600*1000
	cycStart1 := reset1 - winMs

	// 真实周额 $200，硬编码先验偏低为 $100
	makeIn := func(resetMs int64, remFrac float64, firstEv int64) QuotaBucketInput {
		return QuotaBucketInput{
			HistoryID: "plat:7d:alice@example.com", Platform: "plat", AccountKey: "alice@example.com",
			Tier: "TEAM", PricingMode: "standard", TierPoolKey: "plat::TEAM::main::weekly",
			BucketKey: "7d", PoolKey: "main", Period: "weekly", Label: "7 天窗口",
			RemainingFraction: remFrac, ResetTimeMs: resetMs, WindowMs: winMs,
			PriorBudgetUsd: 100, FirstLocalEventMs: firstEv,
		}
	}

	// 起点 100%
	cal.ObserveAndEstimate(makeIn(reset1, 1.0, cycStart1+5000), 0, 0, 0, 0, cycStart1+1000)

	// 模拟 120 次高频刷新（每步仅跌 0.5% = $1），验证：
	// 1) 不会因为超过 96 条检查点丢掉 100% 周期起点；
	// 2) 用量越多，误差单调收敛向真实 $200；
	// 3) 同一周期刷新 120 次不会重复计权成 120 个周期！
	var errAt5, errAt20, errAt60 float64
	for step := 1; step <= 120; step++ {
		usedFrac := float64(step) * 0.005 // 0.5% -> 60%
		cost := usedFrac * 200.0
		at := cycStart1 + int64(step)*60_000
		est := cal.ObserveAndEstimate(makeIn(reset1, 1.0-usedFrac, cycStart1+5000), cost, int64(step)*50_000, step, 0, at)
		if step == 10 { // 5%
			errAt5 = math.Abs(est.PredictedTotalUsd - 200.0)
		} else if step == 40 { // 20%
			errAt20 = math.Abs(est.PredictedTotalUsd - 200.0)
		} else if step == 120 { // 60%
			errAt60 = math.Abs(est.PredictedTotalUsd - 200.0)
			if est.CalibratedCycleCount != 1 {
				t.Fatalf("same cycle refreshed 120 times must count as 1 cycle, got %d", est.CalibratedCycleCount)
			}
			if est.TotalCleanDeltaFrac < 0.55 {
				t.Fatalf("checkpoint compaction lost early cycle anchor! cleanDelta=%.3f", est.TotalCleanDeltaFrac)
			}
		}
	}
	if !(errAt60 <= errAt20 && errAt20 < errAt5) || errAt60 > 1.5 {
		t.Fatalf("expected monotonic convergence toward $200: err5=%.2f err20=%.2f err60=%.2f", errAt5, errAt20, errAt60)
	}
}

func TestGradualSmallDropsAccumulateViaStepAnchor(t *testing.T) {
	cal := NewQuotaCalibrator(t.TempDir())
	winMs := int64(7 * 24 * 3600 * 1000)
	now := time.Now().UnixMilli()
	resetAt := now + 5*24*3600*1000
	cycStart := resetAt - winMs

	in := QuotaBucketInput{
		HistoryID: "plat:7d:gradual@example.com", Platform: "plat", AccountKey: "gradual@example.com",
		Tier: "PRO", PricingMode: "standard", BucketKey: "7d", PoolKey: "main",
		Period: "weekly", Label: "7 天窗口", ResetTimeMs: resetAt, WindowMs: winMs, PriorBudgetUsd: 1200,
	}
	// 模拟从 60% 开始（无满额起点），每次请求仅掉 0.2%（$2），连续 25 次 => 累计干净跌幅 5%（$50 => 真实 $1000）
	for i := 0; i <= 25; i++ {
		in.RemainingFraction = 0.60 - float64(i)*0.002
		est := cal.ObserveAndEstimate(in, float64(i)*2.0, int64(i)*100_000, i, 0, cycStart+int64(i+10)*60_000)
		if i == 25 {
			if est.Source != "calibrated" || est.CleanDeltaFraction < 0.045 {
				t.Fatalf("gradual 0.2%% drops should accumulate via stepAnchor, got %+v", est)
			}
			if math.Abs(est.PredictedTotalUsd-1000) > 80 {
				t.Fatalf("expected calibrated budget near $1000, got %.2f", est.PredictedTotalUsd)
			}
		}
	}
}

func TestHomeToOfficeGapDualLayerSyncAndOfflineRecovery(t *testing.T) {
	winMs := int64(7 * 24 * 3600 * 1000)
	now := time.Now().UnixMilli()
	resetAt := now + 4*24*3600*1000
	cycStart := resetAt - winMs

	// --- 场景 A：纯离线换机（从未同步 WebDAV）---
	officeOffline := NewQuotaCalibrator(t.TempDir())
	officeOffline.SetLocalDeviceID("dev-office", "Office-PC")
	// 家里先用掉 40%（$80 of $200），4 小时后用户在公司电脑未先刷新就跑了 3 笔请求（$6, 43% 已用）
	firstOfficeEv := cycStart + 4*3600*1000
	inOff := QuotaBucketInput{
		HistoryID: "plat:7d:bob@example.com", Platform: "plat", AccountKey: "bob@example.com",
		Tier: "TEAM", PricingMode: "standard", BucketKey: "7d", PoolKey: "main",
		Period: "weekly", Label: "7 天窗口", ResetTimeMs: resetAt, WindowMs: winMs,
		PriorBudgetUsd: 240, FirstLocalEventMs: firstOfficeEv,
	}
	inOff.RemainingFraction = 0.57 // 43% used, local $6
	estArrival := officeOffline.ObserveAndEstimate(inOff, 6.0, 200_000, 3, 0, firstOfficeEv+10*60_000)
	// 绝不能用 $6 / 43% = $13.95 污染周额！
	if estArrival.Source == "calibrated" && estArrival.PredictedTotalUsd < 100 {
		t.Fatalf("office arrival poisoned weekly budget with home gap: %+v", estArrival)
	}
	// 用户在公司继续消费：43% -> 58%（Δ15%, 本地累计 $36，新增 $30）
	inOff.RemainingFraction = 0.42
	estAfter := officeOffline.ObserveAndEstimate(inOff, 36.0, 1_200_000, 15, 0, firstOfficeEv+90*60_000)
	if estAfter.Source != "calibrated" || math.Abs(estAfter.PredictedTotalUsd-200) > 10 {
		t.Fatalf("expected office incremental calibration near $200, got %+v", estAfter)
	}
	// 家里 40% 断档应被动态精准弥补为 ~$80，本轮总已用 ~$116（58% of $200）
	if !estAfter.HasRemoteGap || math.Abs(estAfter.EstimatedGapCostUsd-80) > 8 {
		t.Fatalf("expected retroactive home gap ~$80, got gap=%.2f (est=%+v)", estAfter.EstimatedGapCostUsd, estAfter)
	}
	if math.Abs(estAfter.EstimatedTotalCostUsd-116) > 8 {
		t.Fatalf("expected total cycle spend ~$116, got %.2f", estAfter.EstimatedTotalCostUsd)
	}

	// --- 场景 B：开启 WebDAV 轻量同步（家里电脑导出轻量账本，公司电脑导入合入）---
	homePC := NewQuotaCalibrator(t.TempDir())
	homePC.SetLocalDeviceID("dev-home", "Home-PC")
	inHome := inOff
	inHome.FirstLocalEventMs = cycStart + 2000
	inHome.RemainingFraction = 1.0
	homePC.ObserveAndEstimate(inHome, 0, 0, 0, 0, cycStart+1000)
	inHome.RemainingFraction = 0.60 // 家里干净用掉 40% = $80
	homePC.ObserveAndEstimate(inHome, 80.0, 3_000_000, 30, 0, cycStart+2*3600*1000)

	bundle := homePC.ExportPortableBundle("plat")
	if len(bundle.DeviceLedgers) == 0 || len(bundle.WeeklyHistory) == 0 {
		t.Fatalf("expected non-empty device ledgers and weekly history in export bundle: %+v", bundle)
	}

	officeSynced := NewQuotaCalibrator(t.TempDir())
	officeSynced.SetLocalDeviceID("dev-office-2", "Office-PC-2")
	officeSynced.ImportPortableBundle(bundle, "merge")
	if officeSynced.LocalDeviceID() != "dev-office-2" {
		t.Fatalf("import must never overwrite LocalDeviceID")
	}

	// 公司电脑本地新增 $30（55% 已用），应自动拼合家里 $80，总计 $110，零断档误差！
	inOff2 := inOff
	inOff2.RemainingFraction = 0.45
	estSynced := officeSynced.EstimateOnly(inOff2, 30.0, 1_000_000, 12, 0, firstOfficeEv+60*60_000)
	if math.Abs(estSynced.SyncedOtherCostUsd-80) > 0.01 || estSynced.SyncedDeviceCount != 1 {
		t.Fatalf("expected synced other device spend $80 (1 dev), got %.2f (%d)", estSynced.SyncedOtherCostUsd, estSynced.SyncedDeviceCount)
	}
	if estSynced.EstimatedGapCostUsd > 1.0 {
		t.Fatalf("expected near-zero unexplained gap after syncing home PC ledger, got %.2f", estSynced.EstimatedGapCostUsd)
	}
	if math.Abs(estSynced.EstimatedTotalCostUsd-110) > 1.0 {
		t.Fatalf("expected exact combined spend $110 ($30 local + $80 home), got %.2f", estSynced.EstimatedTotalCostUsd)
	}
}

func TestAsymmetricOutlierFilterProtectsAgainstConcurrentDualPC(t *testing.T) {
	cal := NewQuotaCalibrator(t.TempDir())
	winMs := int64(7 * 24 * 3600 * 1000)
	now := time.Now().UnixMilli()
	resetAt := now + 5*24*3600*1000
	cycStart := resetAt - winMs

	in := QuotaBucketInput{
		HistoryID: "plat:7d:conc@example.com", Platform: "plat", AccountKey: "conc@example.com",
		Tier: "TEAM", PricingMode: "standard", BucketKey: "7d", PoolKey: "main",
		Period: "weekly", Label: "7 天窗口", ResetTimeMs: resetAt, WindowMs: winMs, PriorBudgetUsd: 240,
	}
	// 4 段纯净单机消耗（每段 Δ5% = $10 => $200）混入 2 段双机并发污染（每段 Δ10% 但本机仅 $6 => $60）
	points := []struct {
		rem  float64
		cost float64
		reqs int
	}{
		{1.00, 0, 0},
		{0.95, 10, 5},  // clean $200
		{0.85, 16, 8},  // polluted $60 (Δ10%, $6)
		{0.80, 26, 13}, // clean $200
		{0.70, 32, 16}, // polluted $60 (Δ10%, $6)
		{0.65, 42, 21}, // clean $200
		{0.60, 52, 26}, // clean $200
	}
	var last spi.BucketEstimate
	for i, pt := range points {
		in.RemainingFraction = pt.rem
		last = cal.ObserveAndEstimate(in, pt.cost, int64(pt.reqs)*100_000, pt.reqs, 0, cycStart+int64(i+1)*600_000)
	}
	if math.Abs(last.PredictedTotalUsd-200) > 12 {
		t.Fatalf("concurrent dual-PC segments dragged weekly budget down! got %.2f (want ~$200)", last.PredictedTotalUsd)
	}
	if !last.HasRemoteGap || last.EstimatedGapCostUsd < 20 {
		t.Fatalf("expected concurrent missing burn reconstructed as gap, got %+v", last)
	}
}

func TestOfficialQuotaShiftDetectionAndTierPricingIsolation(t *testing.T) {
	cal := NewQuotaCalibrator(t.TempDir())
	winMs := int64(7 * 24 * 3600 * 1000)
	baseReset := time.Now().UnixMilli() - 3*winMs

	// 连续 3 周稳定在 TEAM / standard = $200
	for w := range 3 {
		rMs := baseReset + int64(w)*winMs
		sMs := rMs - winMs
		in := QuotaBucketInput{
			HistoryID: "plat:7d:shift@example.com", Platform: "plat", AccountKey: "shift@example.com",
			Tier: "TEAM", PricingMode: "standard", BucketKey: "7d", PoolKey: "main",
			Period: "weekly", Label: "7 天窗口", ResetTimeMs: rMs, WindowMs: winMs, PriorBudgetUsd: 240,
			FirstLocalEventMs: sMs + 1000,
		}
		in.RemainingFraction = 1.0
		cal.ObserveAndEstimate(in, 0, 0, 0, 0, sMs+500)
		in.RemainingFraction = 0.60
		cal.ObserveAndEstimate(in, 80.0, 3_000_000, 25, 0, sMs+3600_000)
	}

	// 1. 升级到 PRO 或切换 promo 绝不可串记忆、绝不可误报官方暗改！
	rPro := baseReset + 3*winMs
	inPro := QuotaBucketInput{
		HistoryID: "plat:7d:shift@example.com", Platform: "plat", AccountKey: "shift@example.com",
		Tier: "PRO", PricingMode: "standard", BucketKey: "7d", PoolKey: "main",
		Period: "weekly", Label: "7 天窗口", ResetTimeMs: rPro, WindowMs: winMs, PriorBudgetUsd: 1200,
		FirstLocalEventMs: rPro - winMs + 1000,
	}
	inPro.RemainingFraction = 1.0
	cal.ObserveAndEstimate(inPro, 0, 0, 0, 0, rPro-winMs+500)
	inPro.RemainingFraction = 0.80
	estPro := cal.ObserveAndEstimate(inPro, 240.0, 9_000_000, 30, 0, rPro-winMs+3600_000)
	if estPro.PredictedTotalUsd < 1050 {
		t.Fatalf("PRO upgrade was poisoned by old TEAM $200 memory! got %.2f", estPro.PredictedTotalUsd)
	}
	histBefore := cal.GetWeeklyBudgetHistory("plat", "shift@example.com")
	if len(histBefore.OfficialShifts) != 0 {
		t.Fatalf("tier upgrade must NOT trigger false official shift alarm, got %+v", histBefore.OfficialShifts)
	}

	// 2. 同套餐 TEAM / standard 第 4 周官方突然暗改缩水 50%（$200 -> $100，干净覆盖 25%，25 次请求）
	rShrink := baseReset + 4*winMs
	inShrink := QuotaBucketInput{
		HistoryID: "plat:7d:shift@example.com", Platform: "plat", AccountKey: "shift@example.com",
		Tier: "TEAM", PricingMode: "standard", BucketKey: "7d", PoolKey: "main",
		Period: "weekly", Label: "7 天窗口", ResetTimeMs: rShrink, WindowMs: winMs, PriorBudgetUsd: 240,
		FirstLocalEventMs: rShrink - winMs + 1000,
	}
	inShrink.RemainingFraction = 1.0
	cal.ObserveAndEstimate(inShrink, 0, 0, 0, 0, rShrink-winMs+500)
	inShrink.RemainingFraction = 0.75 // Δ25%, cost $25 => $100 (-50% shrink!)
	estShrink := cal.ObserveAndEstimate(inShrink, 25.0, 1_000_000, 25, 0, rShrink-winMs+3600_000)

	if estShrink.PredictedTotalUsd > 145 {
		t.Fatalf("expected rapid adaptation after 50%% official shrink, still stuck at %.2f", estShrink.PredictedTotalUsd)
	}
	hist := cal.GetWeeklyBudgetHistory("plat", "shift@example.com")
	if len(hist.OfficialShifts) != 1 || hist.OfficialShifts[0].Kind != "shrink" || hist.OfficialShifts[0].ShiftPct > -40 {
		t.Fatalf("expected 1 official shrink shift event (~-50%%), got %+v", hist.OfficialShifts)
	}
	if len(hist.Entries) < 4 {
		t.Fatalf("expected >=4 weekly history entries, got %d", len(hist.Entries))
	}

	// 3. 重置单号校准记忆后应彻底清空该号历史与暗改记录
	removed := cal.ResetAccountCalibration("plat", "shift@example.com")
	if removed == 0 {
		t.Fatalf("expected ResetAccountCalibration to remove records")
	}
	histAfterReset := cal.GetWeeklyBudgetHistory("plat", "shift@example.com")
	if len(histAfterReset.Entries) != 0 || len(histAfterReset.OfficialShifts) != 0 {
		t.Fatalf("expected clean slate after reset, got %+v", histAfterReset)
	}
}

func TestLegacyV3DiskMigrationPreservesMemoryAndGeneratesDeviceID(t *testing.T) {
	dir := t.TempDir()
	v3 := map[string]any{
		"version": 3,
		"memories": map[string]any{
			"plat:7d:legacy@example.com": map[string]any{
				"budgetUsd":    188.5,
				"updatedAt":    time.Now().UnixMilli() - 3600_000,
				"confidence":   "high",
				"sampleWeight": 0.45,
			},
		},
	}
	raw, _ := json.Marshal(v3)
	if err := os.WriteFile(filepath.Join(dir, "ai_quota_calibration_v1.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}

	cal := NewQuotaCalibrator(dir)
	if cal.LocalDeviceID() == "" {
		t.Fatal("expected generated stable LocalDeviceID on v3 migration")
	}
	est := cal.EstimateOnly(QuotaBucketInput{
		HistoryID: "plat:7d:legacy@example.com", Platform: "plat", AccountKey: "legacy@example.com",
		Tier: "TEAM", PricingMode: "standard", BucketKey: "7d", PoolKey: "main", Period: "weekly",
		RemainingFraction: 0.90, ResetTimeMs: time.Now().UnixMilli() + 86400_000, WindowMs: 7 * 24 * 3600 * 1000, PriorBudgetUsd: 240,
	}, 0, 0, 0, 0, time.Now().UnixMilli())
	if est.Source != "ewma" || math.Abs(est.PredictedTotalUsd-188.5) > 0.1 {
		t.Fatalf("v3 migration lost legacy memory: %+v", est)
	}
}
