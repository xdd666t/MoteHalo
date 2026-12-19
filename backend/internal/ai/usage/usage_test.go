package usage

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/store"
)

type mockUsagePlugin struct {
	id     string
	events []spi.UsageEvent
}

func (m *mockUsagePlugin) Descriptor() spi.PlatformDescriptor {
	return spi.PlatformDescriptor{ID: m.id, DisplayName: "Demo", SupportsUsage: true}
}
func (m *mockUsagePlugin) Init(_ spi.RuntimeServices) {}
func (m *mockUsagePlugin) ProjectAccount(acc spi.StoredAccount, _ int64) spi.AccountProjection {
	return spi.AccountProjection{ID: acc.ID, Platform: m.id, Title: acc.Identity}
}
func (m *mockUsagePlugin) ProjectSummary(accs []spi.StoredAccount, _ string, _ int64) spi.PlatformSummary {
	return spi.PlatformSummary{Platform: m.id, Total: len(accs)}
}
func (m *mockUsagePlugin) RefreshAccount(_ context.Context, _ spi.StoredAccount, _ bool) (spi.AccountMutation, error) {
	return spi.AccountMutation{}, nil
}
func (m *mockUsagePlugin) SwitchAccount(_ context.Context, _ spi.StoredAccount, _ spi.SwitchOptions) (spi.SwitchResult, error) {
	return spi.SwitchResult{}, nil
}
func (m *mockUsagePlugin) ImportLocal(_ context.Context, _ string) ([]spi.UpsertAccountCmd, error) {
	return nil, nil
}
func (m *mockUsagePlugin) ReconcileClient(_ context.Context, _ []spi.StoredAccount, _ string) (spi.ClientStatus, string) {
	return spi.ClientStatus{}, ""
}
func (m *mockUsagePlugin) ResolveExecutable(_ map[string]string) spi.ExecutableTarget {
	return spi.ExecutableTarget{}
}
func (m *mockUsagePlugin) StopClient(_ context.Context, _ string) error   { return nil }
func (m *mockUsagePlugin) LaunchClient(_ context.Context, _ string) error { return nil }

func (m *mockUsagePlugin) UsageCapabilities() spi.UsageCapabilities {
	return spi.UsageCapabilities{Platform: m.id, Mode: "token_full", SourceKind: "local", HasCacheMetrics: true}
}
func (m *mockUsagePlugin) PricingRates() []spi.PricingRate { return nil }
func (m *mockUsagePlugin) UsageAccountKey(acc spi.StoredAccount) string {
	return acc.Identity
}
func (m *mockUsagePlugin) ScanOrFetchEvents(_ context.Context, _ spi.UsageScanReq) (spi.UsageScanResult, error) {
	return spi.UsageScanResult{Events: m.events, FoundLocal: true, SyncStatus: "ok"}, nil
}
func (m *mockUsagePlugin) BuildAccountUsageSummary(_ context.Context, acc spi.StoredAccount, events []spi.UsageEvent, _ []spi.PricingRate, _ string, _ int64) spi.AccountUsageSummary {
	return spi.AccountUsageSummary{AccountID: acc.ID, AccountKey: acc.Identity, RequestCount: len(events)}
}
func (m *mockUsagePlugin) OnQuotaUpdated(_ context.Context, _ spi.StoredAccount, _ json.RawMessage, _ int64) {
}
func (m *mockUsagePlugin) CreditsLedger(_ context.Context, _ string) []spi.CreditsDeltaEntry {
	return nil
}
func (m *mockUsagePlugin) SmartRefreshTelemetry() *spi.SmartRefreshStatus { return nil }

type mockUsageHost struct {
	plug spi.PlatformPlugin
}

func (h *mockUsageHost) Plugin(id string) (spi.PlatformPlugin, bool) {
	if h.plug.Descriptor().ID == id {
		return h.plug, true
	}
	return nil, false
}
func (h *mockUsageHost) AllPlugins() []spi.PlatformPlugin {
	if h.plug == nil {
		return nil
	}
	return []spi.PlatformPlugin{h.plug}
}
func (h *mockUsageHost) BroadcastUsageUpdated(_ string)                   {}
func (h *mockUsageHost) BroadcastUsagePrefsUpdated(_ spi.AccountUsagePref) {}
func (h *mockUsageHost) BroadcastProgress(_ spi.ProgressEvent)             {}

func TestUsageEngineAnalyticsAndAnomalyDetection(t *testing.T) {
	repo, err := store.NewRepository(nil, nil)
	if err != nil {
		t.Fatalf("new repo: %v", err)
	}
	defer repo.Close()
	ctx := context.Background()
	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		Platform: "nova", Identity: "u@example.com", SetActive: true,
	})

	now := time.Now().UnixMilli()
	plug := &mockUsagePlugin{
		id: "nova",
		events: []spi.UsageEvent{
			{ID: "e1", ConversationID: "c1", TimestampMs: now - 60_000, Model: "anthropic/claude-4.5-sonnet", AccountEmail: "u@example.com", InputTokens: 2000, CacheReadTokens: 18000, OutputTokens: 500, Status: "success"},
			{ID: "e2", ConversationID: "c1", TimestampMs: now - 30_000, Model: "claude-sonnet-4-5", AccountEmail: "u@example.com", InputTokens: 20000, CacheReadTokens: 0, OutputTokens: 400, Status: "success"},
		},
	}
	eng := NewEngine(repo, nil, &mockUsageHost{plug: plug})

	dash, err := eng.GetDashboard(ctx, spi.UsageDashboardQuery{Platform: "nova", Preset: "24h"})
	if err != nil {
		t.Fatalf("GetDashboard failed: %v", err)
	}
	if dash.TotalRequests != 2 || len(dash.Models) != 1 || dash.Models[0].ID != "claude-sonnet-4-5" || dash.CostUsd == nil || *dash.CostUsd <= 0 {
		t.Fatalf("unexpected dashboard: %+v", dash)
	}

	page, err := eng.GetEvents(ctx, spi.UsageEventsQuery{Platform: "nova"})
	if err != nil {
		t.Fatalf("GetEvents failed: %v", err)
	}
	if page.AnomalyCount != 1 || len(page.Items) != 2 {
		t.Fatalf("expected 1 cache cleared anomaly, got %+v", page)
	}

	tl := NewTimelineStore("")
	tl.Record("nova", "a@x.com", 1000, 2)
	tl.Record("nova", "b@x.com", 2000, 2)
	if got := tl.KeyAt("nova", 1500); got != "a@x.com" {
		t.Fatalf("timeline lookup failed: %s", got)
	}
	if got := tl.KeyAt("nova", 2500); got != "b@x.com" {
		t.Fatalf("timeline lookup failed: %s", got)
	}
}

type mockCycleAndGroupPlugin struct {
	*mockUsagePlugin
	cycleStartMs int64
	cycleEndMs   int64
	cycleResetMs int64
}

func (m *mockCycleAndGroupPlugin) ResolveActiveQuotaCycle(_ context.Context, _ spi.StoredAccount, _ int64) (int64, int64, int64, bool) {
	return m.cycleStartMs, m.cycleEndMs, m.cycleResetMs, true
}

func (m *mockCycleAndGroupPlugin) ResolveEventModelGroup(model string) string {
	if strings.Contains(strings.ToLower(model), "alpha") {
		return "alpha_grp"
	}
	return "beta_grp"
}

func TestProjectWindowQuotaReconcileDebugLogAndModelGroup(t *testing.T) {
	nowMs := int64(1_800_000_000_000)

	// 1. 远端锚点扣减 + 安全封底（正余量封底到 floorClampPct=2，0% 远端保持 0%）
	pct, frac, meta := ProjectWindowQuota(0.50, 50, nowMs-60_000, nowMs+3600_000, nowMs, 60.0, 4, 0, 100.0, "prior", "medium", nil, 2, true)
	if pct != 2 || !meta.Projected || !meta.FloorClamped || frac < 0.019 {
		t.Fatalf("expected floor clamp to 2%%, got pct=%d frac=%.4f meta=%+v", pct, frac, meta)
	}
	zeroPct, _, zeroMeta := ProjectWindowQuota(0.0, 0, nowMs-60_000, nowMs+3600_000, nowMs, 10.0, 1, 0, 100.0, "prior", "medium", nil, 2, true)
	if zeroPct != 0 || zeroMeta.FloorClamped {
		t.Fatalf("expected 0%% anchor to stay 0%% without floor clamp, got pct=%d meta=%+v", zeroPct, zeroMeta)
	}

	// 2. 跨过 ResetAt 时虚拟 100% 起点生效
	resetPct, _, resetMeta := ProjectWindowQuota(0.10, 10, nowMs-3600_000, nowMs-60_000, nowMs, 20.0, 2, 0, 100.0, "prior", "medium", nil, 1, true)
	if resetPct != 80 || !resetMeta.AnchorFromReset || !resetMeta.Projected {
		t.Fatalf("expected cross-reset virtual 100%% -> 80%%, got pct=%d meta=%+v", resetPct, resetMeta)
	}

	// 2b. ResolveCrossResetWindowDESC 推算 5h 滚动重置与周额固定重置
	fiveH := int64(5 * 3600_000)
	sevenD := int64(7 * 24 * 3600_000)
	oldReset := nowMs - 10*3600_000
	eventsDesc := []spi.UsageEvent{
		{ID: "e3", TimestampMs: nowMs - 1*3600_000, InputTokens: 100}, // 当前 5h 窗第 2 笔
		{ID: "e2", TimestampMs: nowMs - 2*3600_000, InputTokens: 100}, // 当前 5h 窗第 1 笔
		{ID: "e1", TimestampMs: nowMs - 9*3600_000, InputTokens: 100}, // 上一轮 5h 窗，已于 -4h 过期
	}
	after5h, estReset5h := ResolveCrossResetWindowDESC(eventsDesc, nil, oldReset, fiveH, nowMs, false)
	if after5h != (nowMs-2*3600_000-1) || estReset5h != (nowMs-2*3600_000+fiveH) {
		t.Fatalf("unexpected 5h cross-reset window: after=%d est=%d", after5h, estReset5h)
	}
	afterWk, estResetWk := ResolveCrossResetWindowDESC(eventsDesc, nil, oldReset, sevenD, nowMs, true)
	if estResetWk != oldReset+sevenD || afterWk != oldReset {
		t.Fatalf("unexpected weekly cross-reset window: after=%d est=%d", afterWk, estResetWk)
	}

	// 3. ClassifyReconcileOutcome 跨端断层识别
	kind, _, suppress := ClassifyReconcileOutcome(0.80, 0.80, 0.50, nowMs+3600_000, nowMs+3600_000, 0)
	if kind != "remote_gap" || !suppress {
		t.Fatalf("expected remote_gap + suppress=true, got kind=%s suppress=%v", kind, suppress)
	}
	kind2, _, suppress2 := ClassifyReconcileOutcome(0.80, 0.78, 0.40, nowMs+3600_000, nowMs+3600_000, 1)
	if kind2 != "suspected_remote_gap" || !suppress2 {
		t.Fatalf("expected suspected_remote_gap + suppress=true, got kind=%s suppress=%v", kind2, suppress2)
	}
	kind3, _, suppress3 := ClassifyReconcileOutcome(0.40, 0.35, 0.95, nowMs-1000, nowMs+3600_000, 1)
	if kind3 != "reset_aligned" || suppress3 {
		t.Fatalf("expected reset_aligned + suppress=false, got kind=%s suppress=%v", kind3, suppress3)
	}

	// 4. LiveQuotaDebugLogger 关闭零落盘 / 开启写 JSONL
	logPath := filepath.Join(t.TempDir(), LiveQuotaLogFileName)
	dbg := NewLiveQuotaDebugLoggerWithPath(logPath, nil)
	dbg.EmitDebugLog(false, LiveQuotaLogRecord{Event: "projection", Platform: "nova"}, "disabled")
	if _, err := os.Stat(logPath); !os.IsNotExist(err) {
		t.Fatalf("expected no log file when disabled, err=%v", err)
	}
	dbg.EmitDebugLog(true, LiveQuotaLogRecord{Event: "projection", Platform: "nova", Bucket: "5h"}, "enabled")
	raw, err := os.ReadFile(logPath)
	if err != nil || !strings.Contains(string(raw), `"event":"projection"`) {
		t.Fatalf("expected JSONL line written, err=%v raw=%q", err, string(raw))
	}

	// 5. GetEvents ModelGroup 过滤与 GetDashboard UsageCycleCapable
	repo, err := store.NewRepository(nil, nil)
	if err != nil {
		t.Fatalf("new repo: %v", err)
	}
	defer repo.Close()
	ctx := context.Background()
	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{Platform: "nova", Identity: "u@nova.dev", SetActive: true})
	now := time.Now().UnixMilli()
	plug := &mockCycleAndGroupPlugin{
		mockUsagePlugin: &mockUsagePlugin{
			id: "nova",
			events: []spi.UsageEvent{
				{ID: "e1", TimestampMs: now - 30_000, Model: "alpha-pro", AccountEmail: "u@nova.dev", InputTokens: 500, OutputTokens: 100, Status: "success"},
				{ID: "e2", TimestampMs: now - 20_000, Model: "beta-mini", AccountEmail: "u@nova.dev", InputTokens: 500, OutputTokens: 100, Status: "success"},
				{ID: "e3", TimestampMs: now - 48*3600*1000, Model: "alpha-pro", AccountEmail: "u@nova.dev", InputTokens: 500, OutputTokens: 100, Status: "success"},
			},
		},
		cycleStartMs: now - 3600_000,
		cycleEndMs:   now,
		cycleResetMs: now + 6*24*3600_000,
	}
	eng := NewEngine(repo, nil, &mockUsageHost{plug: plug})
	page, err := eng.GetEvents(ctx, spi.UsageEventsQuery{Platform: "nova", ModelGroup: "alpha_grp"})
	if err != nil || len(page.Items) != 2 {
		t.Fatalf("expected 2 alpha_grp events, got err=%v len=%d", err, len(page.Items))
	}
	dash, err := eng.GetDashboard(ctx, spi.UsageDashboardQuery{Platform: "nova", Preset: "weeklyQuota"})
	if err != nil || dash.TotalRequests != 2 {
		t.Fatalf("expected 2 events inside custom weeklyQuota cycle (excluding 48h old), got err=%v reqs=%d", err, dash.TotalRequests)
	}
}

func TestUsageUnattributedCacheDropErrorsOnlyAndPromoExpiry(t *testing.T) {
	// 1. Promo rate past Until must automatically switch to NextInput/NextOutput even in promo mode.
	rates := []spi.PricingRate{
		{Model: "demo-expired", Input: 1, Cache: 0.1, Output: 2, Until: "2020-01-01", NextInput: 10, NextCache: 1, NextOutput: 20},
	}
	rr, ok := ResolveRate(spi.UsageEvent{Model: "demo-expired"}, rates, "promo")
	if !ok || rr.Input != 10 || rr.Output != 20 {
		t.Fatalf("expected expired promo rate to switch to NextInput/NextOutput (10/20), got ok=%v rate=%+v", ok, rr)
	}

	repo, err := store.NewRepository(nil, nil)
	if err != nil {
		t.Fatalf("new repo: %v", err)
	}
	defer repo.Close()
	ctx := context.Background()
	now := time.Now().UnixMilli()
	plug := &mockUsagePlugin{
		id: "nova",
		events: []spi.UsageEvent{
			{ID: "e1", ConversationID: "c1", TimestampMs: now - 50_000, Model: "claude-sonnet-4-5", AccountEmail: "u@nova.dev", InputTokens: 2000, CacheReadTokens: 18000, OutputTokens: 300, Status: "success"},
			{ID: "e2", ConversationID: "c1", TimestampMs: now - 40_000, Model: "claude-sonnet-4-5", AccountEmail: "u@nova.dev", InputTokens: 20000, CacheReadTokens: 0, OutputTokens: 300, Status: "success"},
			{
				ID: "e3", ConversationID: "c2", TimestampMs: now - 30_000, Model: "claude-sonnet-4-5", AccountEmail: "", InputTokens: 1000, OutputTokens: 100, Status: "success",
				RetryErrors: []string{"429 rate limit"},
			},
			{ID: "e4", ConversationID: "c3", TimestampMs: now - 20_000, Model: "claude-sonnet-4-5", AccountEmail: "", Status: "error", Error: "timeout"},
		},
	}
	eng := NewEngine(repo, nil, &mockUsageHost{plug: plug})

	// 2. __unattributed__ sentinel matches empty AccountEmail events in Dashboard & Events.
	unDash, err := eng.GetDashboard(ctx, spi.UsageDashboardQuery{Platform: "nova", Preset: "24h", AccountKey: "__unattributed__"})
	if err != nil || unDash.TotalRequests != 2 {
		t.Fatalf("expected 2 unattributed events in dashboard, got err=%v reqs=%d", err, unDash.TotalRequests)
	}
	unPage, err := eng.GetEvents(ctx, spi.UsageEventsQuery{Platform: "nova", AccountKey: "__unattributed__"})
	if err != nil || unPage.Total != 2 {
		t.Fatalf("expected 2 unattributed events in page, got err=%v total=%d", err, unPage.Total)
	}

	// 3. status="cache-drop" matches only events with CacheAnomaly.
	dropPage, err := eng.GetEvents(ctx, spi.UsageEventsQuery{Platform: "nova", Status: "cache-drop"})
	if err != nil || dropPage.Total != 1 || dropPage.Items[0].ID != "e2" {
		t.Fatalf("expected 1 cache-drop event (e2), got err=%v total=%d items=%+v", err, dropPage.Total, dropPage.Items)
	}

	// 4. ErrorsOnly returns error events + expanded RetryErrors without cache anomaly pollution.
	errPage, err := eng.GetEvents(ctx, spi.UsageEventsQuery{Platform: "nova", ErrorsOnly: true})
	if err != nil || errPage.Total != 2 || errPage.AnomalyCount != 0 {
		t.Fatalf("expected 2 error/retry entries and 0 cache anomalies, got err=%v total=%d anom=%d", err, errPage.Total, errPage.AnomalyCount)
	}
}

type countingUsageHost struct {
	mockUsageHost
	broadcasts int
}

func (h *countingUsageHost) BroadcastUsageUpdated(_ string) {
	h.broadcasts++
}

func TestUsageEngineInvalidateScanCacheAndGetEventsBroadcast(t *testing.T) {
	repo, err := store.NewRepository(nil, nil)
	if err != nil {
		t.Fatalf("new repo: %v", err)
	}
	defer repo.Close()
	ctx := context.Background()
	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		Platform: "nova", Identity: "u@example.com", SetActive: true,
	})

	now := time.Now().UnixMilli()
	plug := &mockUsagePlugin{
		id: "nova",
		events: []spi.UsageEvent{
			{ID: "e1", ConversationID: "c1", TimestampMs: now - 30_000, Model: "claude-sonnet-4-5", AccountEmail: "u@example.com", InputTokens: 1000, OutputTokens: 100, Status: "success"},
		},
	}
	host := &countingUsageHost{mockUsageHost: mockUsageHost{plug: plug}}
	eng := NewEngine(repo, nil, host)

	sum1, err := eng.GetSummaries(ctx, "nova", false)
	if err != nil || sum1.Summaries["acc_1"].RequestCount == 0 && len(sum1.Summaries) == 0 {
		t.Fatalf("unexpected initial summaries: err=%v sum=%+v", err, sum1)
	}
	for _, s := range sum1.Summaries {
		if s.RequestCount != 1 {
			t.Fatalf("expected 1 initial request, got %d", s.RequestCount)
		}
	}

	// 新事件到达但仍在 15s TTL 内：未清缓存时返回旧快照；调用 InvalidateScanCache 后立即看到新事件
	plug.events = append(plug.events, spi.UsageEvent{
		ID: "e2", ConversationID: "c1", TimestampMs: now - 10_000, Model: "claude-sonnet-4-5", AccountEmail: "u@example.com", InputTokens: 2000, OutputTokens: 200, Status: "success",
	})
	sumStale, _ := eng.GetSummaries(ctx, "nova", false)
	for _, s := range sumStale.Summaries {
		if s.RequestCount != 1 {
			t.Fatalf("expected cached count=1 before invalidation, got %d", s.RequestCount)
		}
	}

	eng.InvalidateScanCache("nova")
	sumFresh, err := eng.GetSummaries(ctx, "nova", false)
	if err != nil {
		t.Fatalf("GetSummaries after invalidation: %v", err)
	}
	for _, s := range sumFresh.Summaries {
		if s.RequestCount != 2 {
			t.Fatalf("expected fresh count=2 after invalidation, got %d", s.RequestCount)
		}
	}

	// 若 GetEvents(ForceScan: true) 扫描到更新事件，应主动触发 BroadcastUsageUpdated 同步卡片视图
	plug.events = append(plug.events, spi.UsageEvent{
		ID: "e3", ConversationID: "c1", TimestampMs: now - 5_000, Model: "claude-sonnet-4-5", AccountEmail: "u@example.com", InputTokens: 3000, OutputTokens: 300, Status: "success",
	})
	beforeBroadcasts := host.broadcasts
	page, err := eng.GetEvents(ctx, spi.UsageEventsQuery{Platform: "nova", ForceScan: true})
	if err != nil || page.Total != 3 || host.broadcasts <= beforeBroadcasts {
		t.Fatalf("expected GetEvents ForceScan to return 3 events and broadcast usageUpdated, err=%v total=%d broadcasts=%d->%d",
			err, page.Total, beforeBroadcasts, host.broadcasts)
	}
}

func TestSumEventsWindowDESCByBillingTimeHandlesBoundaryStraddlingRequests(t *testing.T) {
	nowMs := int64(1_800_000_000_000)
	cycStart := nowMs - 60_000
	dur5s := 5000.0
	cost1 := 1.25
	cost2 := 2.50
	// e1 创建于 cycStart 前 1s，但耗时 5s 于 cycStart 后 4s 才完成（典型 5h 触发首请求）
	eventsDesc := []spi.UsageEvent{
		{ID: "e2", TimestampMs: cycStart + 20_000, DurationMs: &dur5s, InputTokens: 1000, OutputTokens: 200, CostUsd: &cost2},
		{ID: "e1", TimestampMs: cycStart - 1_000, DurationMs: &dur5s, InputTokens: 1000, OutputTokens: 200, CostUsd: &cost1},
	}

	// 默认 SumEventsWindowDESC 按 TimestampMs 严格切窗（兼容 Codex 等 TimestampMs 已是完成时刻的平台）
	cDef, _, rDef, _ := SumEventsWindowDESC(eventsDesc, nil, nil, cycStart, nowMs, nil, "standard")
	if rDef != 1 || cDef != 2.50 {
		t.Fatalf("expected default SumEventsWindowDESC to count only e2 ($2.50), got reqs=%d cost=%.2f", rDef, cDef)
	}

	// SumEventsWindowDESCByBillingTime 按完成时刻归窗，正确纳入跨边界首请求 e1
	cBill, _, rBill, _ := SumEventsWindowDESCByBillingTime(eventsDesc, nil, nil, cycStart, nowMs, nil, "standard")
	if rBill != 2 || cBill != 3.75 {
		t.Fatalf("expected billing-time window to include straddling e1 ($3.75), got reqs=%d cost=%.2f", rBill, cBill)
	}

	// ResolveCrossResetWindowDESCByBillingTime 同样以完成时刻作为跨重置首请求起点
	fiveH := int64(5 * 3600_000)
	afterMs, estReset := ResolveCrossResetWindowDESCByBillingTime(eventsDesc, nil, cycStart, fiveH, nowMs, false)
	wantStart := cycStart + 4_000
	if afterMs != wantStart-1 || estReset != wantStart+fiveH {
		t.Fatalf("expected cross-reset billing start=%d, got after=%d estReset=%d", wantStart, afterMs, estReset)
	}
}
