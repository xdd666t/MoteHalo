package codex

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/runtime"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/usage"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/feature/codex/appserver"
	"motehalo/backend/internal/feature/codex/proto"
	"motehalo/backend/internal/feature/codex/rollout"
)

func TestCodexWeeklyRatioAndConvergence(t *testing.T) {
	p := New()
	p.Calibrator = usage.NewQuotaCalibrator("")
	now := time.Now().UnixMilli()
	resetAt := now + 5*24*3600*1000
	cycStart := resetAt - proto.SevenDaysMs

	// 100% 满额起点到 80% 剩余（消耗 20%），本机 10 笔请求共 $40 => 真实周额约 $200
	q := Quota{WeeklyPresent: true, WeeklyPercentage: 80, WeeklyUsedPercent: 20, WeeklyResetAt: resetAt, UpdatedAt: now}
	acc := spi.StoredAccount{Identity: "test@example.test", Payload: hostenv.MustMarshalJSON(Payload{PlanType: "team"}), Quota: hostenv.MustMarshalJSON(q)}
	events := make([]spi.UsageEvent, 0, 12)
	each := 4.0
	for i := range 10 {
		events = append(events, spi.UsageEvent{
			ID:           fmt.Sprintf("ev-%d", i),
			AccountEmail: acc.Identity,
			TimestampMs:  cycStart + int64(i+1)*60_000,
			InputTokens:  1000,
			CostUsd:      &each,
		})
	}
	// 其他账号与上周期旧事件必须被排除
	otherCost := 99.0
	events = append(events,
		spi.UsageEvent{ID: "other", AccountEmail: "other", TimestampMs: now - 4000, InputTokens: 1000, CostUsd: &otherCost},
		spi.UsageEvent{ID: "stale", AccountEmail: acc.Identity, TimestampMs: cycStart - 1000, InputTokens: 1000, CostUsd: &otherCost},
	)

	s := p.BuildAccountUsageSummary(t.Context(), acc, events, p.PricingRates(), "standard", now)
	if s.MetricMode != "usd_budget" || s.PredictionSource != "calibrated" {
		t.Fatalf("expected calibrated usd_budget, got mode=%s src=%s pred=%.2f", s.MetricMode, s.PredictionSource, s.PredictedWeeklyUsd)
	}
	if math.Abs(s.PredictedWeeklyUsd-200) > 6 {
		t.Fatalf("expected predicted weekly near $200, got %.2f", s.PredictedWeeklyUsd)
	}
	if math.Abs(s.RemainingWeeklyUsd-s.PredictedWeeklyUsd*0.80) > 0.05 {
		t.Fatalf("remaining mismatch: rem=%.2f pred=%.2f", s.RemainingWeeklyUsd, s.PredictedWeeklyUsd)
	}
	if s.EstimatedGapCostUsd != 0 {
		t.Fatalf("expected zero gap on clean single-pc cycle, got %.2f", s.EstimatedGapCostUsd)
	}
}

func TestCodexWeeklyColdStartHidesGuessedPrior(t *testing.T) {
	p := New()
	p.Calibrator = usage.NewQuotaCalibrator("")
	q := (&appserver.RateLimitsResult{Secondary: &appserver.RateLimitWindow{UsedPercent: 0.25}}).ToQuota()
	acc := spi.StoredAccount{Identity: "test@example.test", Payload: hostenv.MustMarshalJSON(Payload{PlanType: "team"}), Quota: hostenv.MustMarshalJSON(q)}
	ev := spi.UsageEvent{ID: "tiny-1", AccountEmail: acc.Identity, TimestampMs: q.UpdatedAt - 1000, Model: "gpt-6.3-astra", OutputTokens: 6250}
	s := p.BuildAccountUsageSummary(t.Context(), acc, []spi.UsageEvent{ev}, p.PricingRates(), "standard", q.UpdatedAt)
	// 极小单次样本（0.25% / 1 req）绝不拿硬编码先验或单点噪声冒充周总额
	if s.MetricMode != "usd_spent_only" || s.PredictionSource != "prior" {
		t.Fatalf("expected honest usd_spent_only on tiny cold start, got mode=%s src=%s pred=%.2f", s.MetricMode, s.PredictionSource, s.PredictedWeeklyUsd)
	}
	if s.EstimatedGapCostUsd != 0 {
		t.Fatalf("expected zero fabricated gap on cold start prior, got %.2f", s.EstimatedGapCostUsd)
	}
}

func TestCodexWeeklyRolloutStreamAndHomeToOfficeGap(t *testing.T) {
	home := t.TempDir()
	p := New()
	rt, err := runtime.NewRuntimeWithHome(home, foundation.AppPaths{DataDir: home}, nil, nil, nil, nil, p)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()

	now := time.Now().Truncate(time.Second)
	reset := now.Add(72 * time.Hour).Unix()
	// 场景：家里电脑已用掉 40%（本地无日志），换到公司电脑后 MoteHalo 远端快照仍停留在 60% 剩余（40% 已用），
	// 随后用户在公司电脑跑了多笔会话请求，rollout JSONL 内置 rate_limits 忠实记录了 40% -> 45% -> 50% -> 55% 的连续变化，
	// 每 5% 消耗 $10（真实周额 $200）。最后 1 笔 $2 在读数之后无新读数。
	q := Quota{WeeklyPresent: true, WeeklyPercentage: 60, WeeklyUsedPercent: 40, WeeklyResetAt: reset * 1000, UpdatedAt: now.Add(-10 * time.Minute).UnixMilli()}
	acc, _, err := rt.Repo.UpsertAccount(t.Context(), spi.UpsertAccountCmd{
		Platform: PlatformID, Identity: "test@example.test",
		Payload: hostenv.MustMarshalJSON(Payload{PlanType: "team"}),
		Quota:   hostenv.MustMarshalJSON(q), SetActive: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, ".codex", "sessions")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}

	// gpt-6.3-astra output = $40 / 1M => 250,000 output tokens = $10; 50,000 = $2
	sessionLines := fmt.Sprintf(`{"type":"session_meta","timestamp":"%s","payload":{"id":"office-s1","model":"gpt-6.3-astra"}}
{"type":"event_msg","timestamp":"%s","payload":{"type":"token_count","info":{"total_token_usage":{"output_tokens":50000}},"rate_limits":{"limit_id":"codex","secondary":{"used_percent":41,"window_minutes":10080,"resets_at":%d}}}}
{"type":"event_msg","timestamp":"%s","payload":{"type":"token_count","info":{"total_token_usage":{"output_tokens":250000}},"rate_limits":{"limit_id":"codex","secondary":{"used_percent":45,"window_minutes":10080,"resets_at":%d}}}}
{"type":"event_msg","timestamp":"%s","payload":{"type":"token_count","info":{"total_token_usage":{"output_tokens":500000}},"rate_limits":{"limit_id":"codex","secondary":{"used_percent":50,"window_minutes":10080,"resets_at":%d}}}}
{"type":"event_msg","timestamp":"%s","payload":{"type":"token_count","info":{"total_token_usage":{"output_tokens":750000}},"rate_limits":{"limit_id":"codex","secondary":{"used_percent":55,"window_minutes":10080,"resets_at":%d}}}}
{"type":"event_msg","timestamp":"%s","payload":{"type":"token_count","info":{"total_token_usage":{"output_tokens":800000}},"rate_limits":{"limit_id":"codex","secondary":{"used_percent":99,"window_minutes":10080,"resets_at":%d}}}}
`,
		now.Add(-5*time.Minute).Format(time.RFC3339),
		now.Add(-4*time.Minute).Format(time.RFC3339), reset,
		now.Add(-3*time.Minute).Format(time.RFC3339), reset,
		now.Add(-2*time.Minute).Format(time.RFC3339), reset,
		now.Add(-1*time.Minute).Format(time.RFC3339), reset,
		now.Add(-10*time.Second).Format(time.RFC3339), reset+86400, // 不同 reset 必须忽略其百分比
	)
	if err := os.WriteFile(filepath.Join(dir, "rollout-office-s1.jsonl"), []byte(sessionLines), 0o600); err != nil {
		t.Fatal(err)
	}

	raw, changed := p.ProjectLiveQuota(t.Context(), acc, now.UnixMilli())
	if !changed {
		t.Fatal("missing live estimate")
	}
	acc.Quota = raw
	live := proto.DecodeQuota(acc)
	if live.WeeklyLive == nil || math.Abs(live.WeeklyLive.BudgetUsd-200) > 8 || live.WeeklyPercentage != 44 {
		t.Fatalf("expected budget ~$200 and live remaining 44%% (55%% + $2/$200 = 56%%), got pct=%d live=%+v", live.WeeklyPercentage, live.WeeklyLive)
	}

	result, err := p.ScanOrFetchEvents(t.Context(), spi.UsageScanReq{})
	if err != nil {
		t.Fatal(err)
	}
	summary := p.BuildAccountUsageSummary(t.Context(), acc, result.Events, p.PricingRates(), "standard", now.UnixMilli())
	// 本机实测 = $32（其中 $30 对应 40%->55% 的 15%，$2 在读数之后），家里断档 40% ≈ $80，综合已用 ≈ $112，预测周额 ≈ $200
	if summary.ObservedCostUsd != 32 {
		t.Fatalf("expected local observed $32, got %.2f", summary.ObservedCostUsd)
	}
	if math.Abs(summary.PredictedWeeklyUsd-200) > 8 {
		t.Fatalf("expected calibrated weekly budget near $200 (not poisoned by home gap), got %.2f", summary.PredictedWeeklyUsd)
	}
	if !summary.HasRemoteGap || math.Abs(summary.EstimatedGapCostUsd-80) > 6 {
		t.Fatalf("expected home-pc gap compensated near $80, got hasGap=%v gap=%.2f", summary.HasRemoteGap, summary.EstimatedGapCostUsd)
	}
	if math.Abs(summary.EstimatedTotalCostUsd-112) > 6 {
		t.Fatalf("expected total cycle cost ~$112 ($32 local + $80 gap), got %.2f", summary.EstimatedTotalCostUsd)
	}

	// 验证旧版缓存（WeeklyStreamV2=false）升级时会自动补读全部周窗轨迹
	cache := filepath.Dir(p.Scanner.CachePath())
	scanner := rollout.NewScanner(cache)
	if scanner.CachedFileCount() != 1 {
		t.Fatalf("expected 1 persisted session, got %d", scanner.CachedFileCount())
	}
	scanner.DowngradeWeeklyStreamCacheV1()

	reloaded := New()
	reloaded.Scanner = rollout.NewScanner(cache)
	events := reloaded.Scanner.ScanWithBoundRoots(t.Context(), nil, []rollout.BoundRolloutRoot{{Dir: filepath.Dir(dir), AccountKey: acc.Identity}}, false)
	if _, used := reloaded.WeeklyReading(&q, acc.Identity, events, q.UpdatedAt, now.UnixMilli()); used != 55 {
		t.Fatalf("weekly stream not restored after cache upgrade: got %v", used)
	}
	if _, used := reloaded.WeeklyReading(&q, "other", events, q.UpdatedAt, now.UnixMilli()); used != 40 {
		t.Fatalf("weekly sample leaked across accounts: %v", used)
	}
}

func TestCodexWeeklyResetAndNoDrop(t *testing.T) {
	p := New()
	p.Calibrator = usage.NewQuotaCalibrator("")
	now := time.Now().UnixMilli()
	acc := spi.StoredAccount{Identity: "test@example.test"}
	cost := 5.0
	events := []spi.UsageEvent{
		{ID: "e1", AccountEmail: acc.Identity, TimestampMs: now - 5000, InputTokens: 1, CostUsd: &cost},
		{ID: "e2", AccountEmail: acc.Identity, TimestampMs: now - 100, InputTokens: 1, CostUsd: &cost},
	}
	for _, q := range []Quota{
		{WeeklyPresent: true, WeeklyPercentage: 70, WeeklyResetAt: now - 1000, UpdatedAt: now - 2000},
		{WeeklyPresent: true, WeeklyPercentage: 100, WeeklyResetAt: now + proto.SevenDaysMs - 1000, UpdatedAt: now},
	} {
		acc.Quota = hostenv.MustMarshalJSON(q)
		s := p.BuildAccountUsageSummary(t.Context(), acc, events, p.PricingRates(), "standard", now)
		if s.MetricMode != "usd_spent_only" || s.PredictionSource == "calibrated" {
			t.Fatalf("stale or zero denominator should stay usd_spent_only: %+v", s)
		}
	}
}
