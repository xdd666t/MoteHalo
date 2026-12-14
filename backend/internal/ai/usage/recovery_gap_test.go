package usage

import (
	"context"
	"fmt"
	"math"
	"testing"
	"time"

	"mote/backend/internal/ai/spi"
	"mote/backend/internal/ai/store"
)

type mockRecoveryPlugin struct {
	*mockUsagePlugin
	probe   spi.UsageSourceProbe
	rebuilt int
}

func (m *mockRecoveryPlugin) ProbeLocalUsageSources(_ context.Context) spi.UsageSourceProbe {
	return m.probe
}

func (m *mockRecoveryPlugin) ReconstructHistoricalAttribution(_ context.Context, _ []spi.StoredAccount, _ string, _ []spi.UsageEvent) spi.UsageAttributionReport {
	return spi.UsageAttributionReport{WindowAnchors: 1}
}

func (m *mockRecoveryPlugin) RebuildUsageCalibration(_ context.Context, accs []spi.StoredAccount, _ []spi.UsageEvent, _ []spi.PricingRate, _ string, _ int64) int {
	m.rebuilt++
	return len(accs)
}

func TestGapCalibrationAntiPollutionTierPoolAndReevaluation(t *testing.T) {
	cal := NewQuotaCalibrator(t.TempDir())
	now := time.Now().UnixMilli()
	winMs := int64(7 * 24 * 3600 * 1000)
	resetAt := now + 5*24*3600*1000
	tierKey := "nova::PRO::main::weekly"

	// 1. 干净基线账号：从 100% 消耗到 80%（Δ=20%），本机观测 $40 => 真实周额约 $200（先验 $120，经收缩平滑后上升）
	baseIn := QuotaBucketInput{
		HistoryID: "accA::weekly", TierPoolKey: tierKey, BucketKey: "weekly", PoolKey: "main",
		Period: "weekly", Label: "Weekly", ResetTimeMs: resetAt, WindowMs: winMs, PriorBudgetUsd: 120,
	}
	baseIn.RemainingFraction = 1.0
	cal.ObserveAndEstimate(baseIn, 0, 0, 0, 0, now-3600_000)
	baseIn.RemainingFraction = 0.80
	estA := cal.ObserveAndEstimate(baseIn, 40.0, 2_000_000, 15, 0, now-1800_000)
	if estA.Source != "calibrated" || estA.PredictedTotalUsd <= 165 || estA.PredictedTotalUsd >= 205 {
		t.Fatalf("expected shrinkage-calibrated budget near 180-190, got %+v", estA)
	}

	// 2. 并发跨端污染段：剩余额度再暴跌 50% (0.80 -> 0.30)，但本机仅新增 $2 (4 次请求) => 隐含预算 $4 << 35% 参考值，必须被过滤且不得拉低预算！
	baseIn.RemainingFraction = 0.30
	estPolluted := cal.ObserveAndEstimate(baseIn, 42.0, 2_100_000, 19, 0, now)
	if !estPolluted.HasRemoteGap {
		t.Fatalf("expected suspected remote gap flagged on concurrent huge drop, got %+v", estPolluted)
	}
	if estPolluted.PredictedTotalUsd < 160 {
		t.Fatalf("suspected remote gap polluted weekly budget downwards: %+v", estPolluted)
	}
	if estPolluted.EstimatedGapCostUsd < 50 {
		t.Fatalf("expected gap cost reconstructed for missing 50%% remote consumption, got %+v", estPolluted)
	}

	// 3. 同套餐新账号 B（重装/换机零本地记录，剩余 50%）应继承同套餐群体基准 tier_pool 并推算断层消费
	accBIn := QuotaBucketInput{
		HistoryID: "accB::weekly", TierPoolKey: tierKey, BucketKey: "weekly", PoolKey: "main",
		Period: "weekly", Label: "Weekly", RemainingFraction: 0.50, ResetTimeMs: resetAt, WindowMs: winMs, PriorBudgetUsd: 120,
	}
	estB := cal.EstimateOnly(accBIn, 0, 0, 0, 0, now)
	if estB.Source != "tier_pool" {
		t.Fatalf("expected account B to inherit tier_pool baseline, got %+v", estB)
	}
	if estB.EstimatedGapCostUsd <= 70 {
		t.Fatalf("expected account B 50%% gap cost > $70, got %+v", estB)
	}

	// 4. 重装前误锁解除：账号 C 先在未扫描本地记录时记录了 80% / 0 reqs 导致 RemoteGapLocked=true；
	// 扫描补齐本地 $36 / 15 reqs 后调用 ReevaluateCycleCheckpoints 必须解除误锁并恢复校准！
	accCIn := QuotaBucketInput{
		HistoryID: "accC::weekly", TierPoolKey: "nova::ULTRA::main::weekly", BucketKey: "weekly", PoolKey: "main",
		Period: "weekly", Label: "Weekly", RemainingFraction: 0.80, ResetTimeMs: resetAt, WindowMs: winMs, PriorBudgetUsd: 180,
	}
	cal.ObserveAndEstimate(accCIn, 0, 0, 0, 0, now-600_000)
	reEst := cal.ReevaluateCycleCheckpoints(accCIn, func(_, endMs int64) (float64, int64, int, int) {
		return 36.0, 1_500_000, 15, 0
	}, now)
	if reEst.HasRemoteGap || reEst.Source != "calibrated" {
		t.Fatalf("expected ReevaluateCycleCheckpoints to unlock false RemoteGapLocked and calibrate, got %+v", reEst)
	}
}

func TestMatchWindowStartAnchorsAndAmbiguityGuard(t *testing.T) {
	base := int64(1_796_000_000_000)
	cands := []WindowAnchorCandidate{
		{AccountKey: "alice@example.com", PoolKey: "pool_a", WindowStartMs: base},
		// bob 与 carol 的窗口起点仅相隔 30s (< 120s)，必须双双跳过以防串号
		{AccountKey: "bob@example.com", PoolKey: "pool_a", WindowStartMs: base + 600_000},
		{AccountKey: "carol@example.com", PoolKey: "pool_a", WindowStartMs: base + 630_000},
	}
	events := []spi.UsageEvent{
		{ID: "e1", TimestampMs: base + 12_000, Model: "m-a", AccountEmail: ""},
		{ID: "e2", TimestampMs: base + 610_000, Model: "m-a", AccountEmail: ""},
	}
	hints := MatchWindowStartAnchors(cands, events, func(string) string { return "pool_a" })
	if len(hints) != 1 || hints[0].AccountKey != "alice@example.com" || hints[0].Source != "window_fingerprint" {
		t.Fatalf("expected only unambiguous alice anchor, got %+v", hints)
	}
}

func TestPerAccountUsagePrefsAndSummaryLinkage(t *testing.T) {
	repo, err := store.NewRepository(nil, nil)
	if err != nil {
		t.Fatalf("new repo: %v", err)
	}
	defer repo.Close()
	ctx := context.Background()
	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{ID: "a1", Platform: "nova", Identity: "a@example.com", SetActive: true})
	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{ID: "a2", Platform: "nova", Identity: "b@example.com"})

	now := time.Now().UnixMilli()
	plug := &mockUsagePlugin{
		id: "nova",
		events: []spi.UsageEvent{
			// a@example.com: 1 条在 2h 前，1 条在 3 天前
			{ID: "a_recent", TimestampMs: now - 2*3600_000, Model: "claude-sonnet-4-5", AccountEmail: "a@example.com", InputTokens: 10000, OutputTokens: 2000, Status: "success"},
			{ID: "a_old", TimestampMs: now - 72*3600_000, Model: "claude-sonnet-4-5", AccountEmail: "a@example.com", InputTokens: 50000, OutputTokens: 10000, Status: "success"},
			// b@example.com: 1 条在 3 天前
			{ID: "b_old", TimestampMs: now - 72*3600_000, Model: "claude-sonnet-4-5", AccountEmail: "b@example.com", InputTokens: 30000, OutputTokens: 5000, Status: "success"},
		},
	}
	eng := NewEngine(repo, nil, &mockUsageHost{plug: plug})

	p24 := "24h"
	tabReq := "requests"
	saved, err := eng.SetAccountUsagePref(ctx, spi.AccountUsagePrefPatch{
		Platform: "nova", AccountKey: "a@example.com", Preset: &p24, ActiveTab: &tabReq,
	})
	if err != nil || saved.Preset != "24h" || saved.ActiveTab != "requests" {
		t.Fatalf("SetAccountUsagePref failed: err=%v saved=%+v", err, saved)
	}

	res, err := eng.GetSummaries(ctx, "nova", true)
	if err != nil {
		t.Fatalf("GetSummaries failed: %v", err)
	}
	sumA := res.Summaries["a1"]
	sumB := res.Summaries["a2"]
	if sumA.ActivePreset != "24h" || sumA.ActiveRangeLabel != "24h" || sumA.RequestCount != 1 {
		t.Fatalf("expected account A to reflect independent 24h range (1 req), got %+v", sumA)
	}
	if sumB.ActivePreset != "weeklyQuota" || sumB.ActiveRangeLabel != "本轮" || sumB.RequestCount != 3 {
		// mockUsagePlugin.BuildAccountUsageSummary counts len(events) for weeklyQuota default
		t.Fatalf("expected account B to remain on weeklyQuota, got %+v", sumB)
	}
	if math.Abs(sumA.CostUsd-sumA.ObservedCostUsd) > 1e-6 {
		t.Fatalf("expected observed cost synchronized in custom range: %+v", sumA)
	}
}

func TestUsageRecoveryProbeScanDismissAndManualAssign(t *testing.T) {
	repo, err := store.NewRepository(nil, nil)
	if err != nil {
		t.Fatalf("new repo: %v", err)
	}
	defer repo.Close()
	ctx := context.Background()
	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{ID: "u1", Platform: "nova", Identity: "owner@example.com", SetActive: true})

	now := time.Now().UnixMilli()
	plug := &mockRecoveryPlugin{
		mockUsagePlugin: &mockUsagePlugin{
			id: "nova",
			events: []spi.UsageEvent{
				{ID: "ev1", ConversationID: "conv_orphan_1", TimestampMs: now - 3600_000, Model: "claude-sonnet-4-5", AccountEmail: "", InputTokens: 5000, OutputTokens: 1000, Status: "success"},
			},
		},
		probe: spi.UsageSourceProbe{
			HasLocalData: true, CandidateFiles: 3, TotalBytes: 4096, SourceLabel: "Local DB",
		},
	}
	eng := NewEngine(repo, nil, &mockUsageHost{plug: plug})

	st, err := eng.GetRecoveryStatus(ctx, "all")
	if err != nil || !st.ShouldPrompt || st.TotalFiles != 3 || st.PromptFingerprint == "" {
		t.Fatalf("expected cold-start shouldPrompt=true with 3 files, got err=%v st=%+v", err, st)
	}

	if err := eng.DismissRecoveryPrompt(ctx, st.PromptFingerprint); err != nil {
		t.Fatalf("DismissRecoveryPrompt: %v", err)
	}
	stDismissed, _ := eng.GetRecoveryStatus(ctx, "all")
	if stDismissed.ShouldPrompt {
		t.Fatalf("expected shouldPrompt=false after dismissing same fingerprint")
	}

	runRes, err := eng.RunRecoveryScan(ctx, spi.UsageRecoveryRunReq{Scope: "nova", ForceReparse: true})
	if err != nil || runRes.TotalUnattributed != 1 || plug.rebuilt != 1 {
		t.Fatalf("unexpected recovery scan result: err=%v res=%+v rebuilt=%d", err, runRes, plug.rebuilt)
	}

	assignedRes, err := eng.AssignUnattributedEvents(ctx, "nova", "owner@example.com")
	if err != nil || assignedRes.TotalAttributed != 1 || assignedRes.TotalUnattributed != 0 {
		t.Fatalf("expected manual assignment to attribute orphan conversation, got err=%v res=%+v", err, assignedRes)
	}
}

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

func TestCrossWindowRatioAndWeakenedPriorClamping(t *testing.T) {
	cal := NewQuotaCalibrator(t.TempDir())
	now := time.Now().UnixMilli()
	winWk := int64(7 * 24 * 3600 * 1000)
	win5h := int64(5 * 3600 * 1000)

	// 1. 实测真实限额是先验的 6 倍（prior=$100，真实=$600）：
	// 攒够 2 段干净采样（累计 20% 跌幅 / 20 reqs）后，弱化先验收缩 + 放宽钳制必须收敛到 ~$600（不再卡死在 4x=$400）。
	wkIn := QuotaBucketInput{
		HistoryID: "shift::weekly", TierPoolKey: "nova::PRO::main::weekly",
		BucketKey: "weekly", PoolKey: "main", Period: "weekly", Label: "Weekly",
		ResetTimeMs: now + 5*24*3600*1000, WindowMs: winWk, PriorBudgetUsd: 100,
	}
	wkIn.RemainingFraction = 1.0
	cal.ObserveAndEstimate(wkIn, 0, 0, 0, 0, now-3*3600*1000)
	wkIn.RemainingFraction = 0.90
	cal.ObserveAndEstimate(wkIn, 60.0, 2_000_000, 10, 0, now-2*3600*1000)
	wkIn.RemainingFraction = 0.80
	estWk := cal.ObserveAndEstimate(wkIn, 120.0, 4_000_000, 20, 0, now-3600*1000)
	if estWk.Source != "calibrated" || estWk.PredictedTotalUsd < 550 || estWk.PredictedTotalUsd > 620 {
		t.Fatalf("expected weakened prior clamp to converge near $600 (6x prior), got %+v", estWk)
	}
	if estWk.CleanSegmentCount != 2 || estWk.CleanObservedCostUsd < 119 || estWk.CleanRequests != 20 {
		t.Fatalf("expected transparent clean segment evidence, got %+v", estWk)
	}

	// 2. 双窗同步跌幅比例推导：记录 5h 掉 8%、周额掉 2% => R=4.0；
	// 5h 窗口无自身记忆与样本时，应由周额实测记忆 / 4.0 推导出 ~$145-150（source="cross_window"），而非退回先验 $25！
	cal.RecordWindowPairRatio("nova::PRO::main", 0.08, 0.02, now-3600*1000)
	derived5h, hintSrc, ok := cal.ResolveCrossWindowBudget("shift::weekly", "nova::PRO::main::weekly", "nova::PRO::main", true)
	if !ok || hintSrc != "long_to_short_ratio" || derived5h < 130 || derived5h > 160 {
		t.Fatalf("expected cross-window 5h budget ~$145-150 from weekly/4, got ok=%v src=%s bud=%.2f", ok, hintSrc, derived5h)
	}
	in5h := QuotaBucketInput{
		HistoryID: "shift::5h", TierPoolKey: "nova::PRO::main::5h",
		BucketKey: "5h", PoolKey: "main", Period: "5h", Label: "5h",
		RemainingFraction: 1.0, ResetTimeMs: now + 4*3600*1000, WindowMs: win5h,
		PriorBudgetUsd: 25, CrossCheckBudgetUsd: derived5h, CrossCheckSource: hintSrc,
	}
	est5h := cal.EstimateOnly(in5h, 0, 0, 0, 0, now)
	if est5h.Source != "cross_window" || est5h.PredictedTotalUsd < 130 || est5h.PredictedTotalUsd > 160 {
		t.Fatalf("expected 5h EstimateOnly to use cross_window ~$145-150 instead of prior $25, got %+v", est5h)
	}
}

type recordingUsageHost struct {
	plug         spi.PlatformPlugin
	usageUpdates []string
	progressEvs  []spi.ProgressEvent
}

func (h *recordingUsageHost) Plugin(id string) (spi.PlatformPlugin, bool) {
	if h.plug != nil && h.plug.Descriptor().ID == id {
		return h.plug, true
	}
	return nil, false
}
func (h *recordingUsageHost) AllPlugins() []spi.PlatformPlugin {
	if h.plug == nil {
		return nil
	}
	return []spi.PlatformPlugin{h.plug}
}
func (h *recordingUsageHost) BroadcastUsageUpdated(platformID string) {
	h.usageUpdates = append(h.usageUpdates, platformID)
}
func (h *recordingUsageHost) BroadcastUsagePrefsUpdated(_ spi.AccountUsagePref) {}
func (h *recordingUsageHost) BroadcastProgress(ev spi.ProgressEvent) {
	h.progressEvs = append(h.progressEvs, ev)
}

func TestRunSilentBootstrapIfNeeded(t *testing.T) {
	repo, err := store.NewRepository(nil, nil)
	if err != nil {
		t.Fatalf("new repo: %v", err)
	}
	defer repo.Close()
	ctx := context.Background()

	now := time.Now().UnixMilli()
	plug := &mockRecoveryPlugin{
		mockUsagePlugin: &mockUsagePlugin{
			id: "nova",
			events: []spi.UsageEvent{
				{ID: "ev1", ConversationID: "conv_1", TimestampMs: now - 3600_000, Model: "claude-sonnet-4-5", AccountEmail: "owner@example.com", InputTokens: 5000, OutputTokens: 1000, Status: "success"},
			},
		},
		probe: spi.UsageSourceProbe{
			HasLocalData: true, CandidateFiles: 2, TotalBytes: 2048, SourceLabel: "Local DB",
		},
	}
	host := &recordingUsageHost{plug: plug}
	eng := NewEngine(repo, nil, host)

	// 1. 尚无账号时不扫描且不标记为已冷启动
	if _, ran := eng.RunSilentBootstrapIfNeeded(ctx, "all"); ran {
		t.Fatalf("expected silent bootstrap to skip when platform has 0 accounts")
	}
	if eng.IsPlatformBootstrapped("nova") {
		t.Fatalf("expected platform not marked bootstrapped before any account exists")
	}

	// 2. 导入账号后首次静默后台扫描：应完成扫描校准、广播 usageUpdated，且绝不广播 ai.progress
	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{ID: "u1", Platform: "nova", Identity: "owner@example.com", SetActive: true})
	res, ran := eng.RunSilentBootstrapIfNeeded(ctx, "all")
	if !ran || res.TotalEvents != 1 || plug.rebuilt != 1 {
		t.Fatalf("expected silent bootstrap to run once, got ran=%v res=%+v rebuilt=%d", ran, res, plug.rebuilt)
	}
	if len(host.progressEvs) != 0 {
		t.Fatalf("expected silent bootstrap to emit 0 progress events, got %d", len(host.progressEvs))
	}
	if len(host.usageUpdates) == 0 || host.usageUpdates[0] != "nova" {
		t.Fatalf("expected silent bootstrap to broadcast usageUpdated for nova, got %v", host.usageUpdates)
	}
	if !eng.IsPlatformBootstrapped("nova") {
		t.Fatalf("expected platform marked bootstrapped after silent scan")
	}

	// 3. 二次调用必须幂等跳过，不再重复全量扫描
	if _, ranAgain := eng.RunSilentBootstrapIfNeeded(ctx, "all"); ranAgain {
		t.Fatalf("expected second silent bootstrap call to be skipped")
	}
	if plug.rebuilt != 1 {
		t.Fatalf("expected calibration rebuild count to remain 1, got %d", plug.rebuilt)
	}
}
