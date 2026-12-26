package automation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/store"
	"motehalo/backend/internal/core/foundation"
)

type mockAutoPlugin struct {
	id string
}

func (m *mockAutoPlugin) Descriptor() spi.PlatformDescriptor {
	return spi.PlatformDescriptor{ID: m.id, DisplayName: "Nova", SupportsLive: true}
}
func (m *mockAutoPlugin) Init(_ spi.RuntimeServices) {}
func (m *mockAutoPlugin) ProjectAccount(acc spi.StoredAccount, _ int64) spi.AccountProjection {
	return spi.AccountProjection{ID: acc.ID, Platform: m.id, Title: acc.Identity, CanRefresh: true, CanSwitch: true}
}
func (m *mockAutoPlugin) ProjectSummary(accs []spi.StoredAccount, _ string, _ int64) spi.PlatformSummary {
	return spi.PlatformSummary{Platform: m.id, Total: len(accs)}
}
func (m *mockAutoPlugin) RefreshAccount(_ context.Context, _ spi.StoredAccount, _ bool) (spi.AccountMutation, error) {
	return spi.AccountMutation{}, nil
}
func (m *mockAutoPlugin) SwitchAccount(_ context.Context, _ spi.StoredAccount, _ spi.SwitchOptions) (spi.SwitchResult, error) {
	return spi.SwitchResult{}, nil
}
func (m *mockAutoPlugin) ImportLocal(_ context.Context, _ string) ([]spi.UpsertAccountCmd, error) {
	return nil, nil
}
func (m *mockAutoPlugin) ReconcileClient(_ context.Context, _ []spi.StoredAccount, _ string) (spi.ClientStatus, string) {
	return spi.ClientStatus{}, ""
}
func (m *mockAutoPlugin) ResolveExecutable(_ map[string]string) spi.ExecutableTarget {
	return spi.ExecutableTarget{}
}
func (m *mockAutoPlugin) StopClient(_ context.Context, _ string) error   { return nil }
func (m *mockAutoPlugin) LaunchClient(_ context.Context, _ string) error { return nil }

type mockAutoHost struct {
	mu        sync.Mutex
	plugins   map[string]spi.PlatformPlugin
	refreshed []string
	events    []spi.ProgressEvent
}

func (h *mockAutoHost) AllPlugins() []spi.PlatformPlugin {
	out := make([]spi.PlatformPlugin, 0, len(h.plugins))
	for _, p := range h.plugins {
		out = append(out, p)
	}
	return out
}
func (h *mockAutoHost) Plugin(id string) (spi.PlatformPlugin, bool) {
	p, ok := h.plugins[id]
	return p, ok
}
func (h *mockAutoHost) RefreshAccount(_ context.Context, platformID, accountID string, _ bool) error {
	h.mu.Lock()
	h.refreshed = append(h.refreshed, platformID+":"+accountID)
	h.mu.Unlock()
	return nil
}
func (h *mockAutoHost) SwitchAccountLocked(_ context.Context, _ string, _ string, _ spi.SwitchOptions) (spi.SwitchResult, error) {
	return spi.SwitchResult{}, nil
}
func (h *mockAutoHost) NotifyPlatformChanged(_ string)                {}
func (h *mockAutoHost) InvalidateReconcileCache()                     {}
func (h *mockAutoHost) ReconcilePlatform(_ context.Context, _ string) {}
func (h *mockAutoHost) BroadcastProgress(ev spi.ProgressEvent) {
	h.mu.Lock()
	h.events = append(h.events, ev)
	h.mu.Unlock()
}

func TestLaunchPhasedRefreshDualTrackAndZeroTargets(t *testing.T) {
	repo, err := store.NewRepository(nil, nil)
	if err != nil {
		t.Fatalf("new repo: %v", err)
	}
	defer repo.Close()

	var wg sync.WaitGroup
	host := &mockAutoHost{plugins: map[string]spi.PlatformPlugin{"nova": &mockAutoPlugin{id: "nova"}}}
	env := &hostenv.Env{AppPaths: foundation.AppPaths{DataDir: t.TempDir()}, Isolated: true}
	coord := NewCoordinator(repo, env, host, context.Background(), &wg)

	// 1. 0 目标时立刻广播 completed，防止前端永久转圈
	coord.LaunchPhasedRefresh("refresh_all", nil, nil, false)
	host.mu.Lock()
	if len(host.events) != 1 || host.events[0].Status != "completed" || len(host.events[0].Tracks) != 2 {
		t.Fatalf("expected immediate dual-track completed on zero targets, got %+v", host.events)
	}
	host.events = nil
	host.mu.Unlock()

	// 2. 双轨顺序刷新：visible 先于 hidden，附带真实账号标签
	vis := []RefreshTarget{
		{Platform: "nova", AccountID: "v1", Label: "alice@nova.dev"},
		{Platform: "nova", AccountID: "v2", Label: "bob@nova.dev"},
	}
	hid := []RefreshTarget{
		{Platform: "nova", AccountID: "h1", Label: "carol@nova.dev"},
	}
	coord.LaunchPhasedRefresh("refresh_all", vis, hid, true)
	wg.Wait()

	host.mu.Lock()
	defer host.mu.Unlock()
	if len(host.refreshed) != 3 || host.refreshed[0] != "nova:v1" || host.refreshed[1] != "nova:v2" || host.refreshed[2] != "nova:h1" {
		t.Fatalf("expected strict visible->hidden refresh order, got %v", host.refreshed)
	}
	if len(host.events) < 4 {
		t.Fatalf("expected multiple dual-track progress events, got %d", len(host.events))
	}
	last := host.events[len(host.events)-1]
	if last.Status != "completed" || last.Completed != 3 || last.Total != 3 || len(last.Tracks) != 2 {
		t.Fatalf("unexpected final progress event: %+v", last)
	}
	if last.Tracks[0].Key != "visible" || last.Tracks[0].Status != "completed" || last.Tracks[0].Completed != 2 ||
		last.Tracks[1].Key != "hidden" || last.Tracks[1].Status != "completed" || last.Tracks[1].Completed != 1 {
		t.Fatalf("unexpected final tracks: %+v", last.Tracks)
	}
	sawVisibleLabel := false
	for _, ev := range host.events {
		if ev.ActiveTrack == "visible" && ev.CurrentLabel == "alice@nova.dev" {
			sawVisibleLabel = true
			break
		}
	}
	if !sawVisibleLabel {
		t.Fatalf("expected CurrentLabel alice@nova.dev in visible track progress events")
	}

	// 3. 0 可见 + 1 隐藏：visible 轨标 skipped，hidden 轨正常完成
	host.events = nil
	host.refreshed = nil
	host.mu.Unlock()
	coord.LaunchPhasedRefresh("refresh_all", nil, hid, false)
	wg.Wait()
	host.mu.Lock()
	if len(host.events) == 0 || host.events[len(host.events)-1].Tracks[0].Status != "skipped" || host.events[len(host.events)-1].Tracks[1].Status != "completed" {
		t.Fatalf("expected visible=skipped hidden=completed, got %+v", host.events)
	}
}

func TestRefreshActiveOnForegroundCooldownAndModeFlags(t *testing.T) {
	repo, err := store.NewRepository(nil, nil)
	if err != nil {
		t.Fatalf("new repo: %v", err)
	}
	defer repo.Close()
	ctx := context.Background()
	acc, _, err := repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		Platform: "nova", Identity: "active@nova.dev", SetActive: true,
	})
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}

	var wg sync.WaitGroup
	host := &mockAutoHost{plugins: map[string]spi.PlatformPlugin{"nova": &mockAutoPlugin{id: "nova"}}}
	env := &hostenv.Env{
		AppPaths:  foundation.AppPaths{DataDir: t.TempDir()},
		Isolated:  true,
		RiskGuard: hostenv.NewRiskGuardState(),
	}
	coord := NewCoordinator(repo, env, host, ctx, &wg)

	// 首次前台切回刷新命中激活账号
	if got := coord.RefreshActiveOnForeground(ctx, "all"); got != 1 {
		t.Fatalf("expected 1 refreshed on first foreground, got %d", got)
	}
	// 60s 冷却内二次切回跳过
	if got := coord.RefreshActiveOnForeground(ctx, "all"); got != 0 {
		t.Fatalf("expected 0 refreshed inside 60s cooldown, got %d", got)
	}
	host.mu.Lock()
	if len(host.refreshed) != 1 || host.refreshed[0] != "nova:"+acc.ID {
		t.Fatalf("unexpected refreshed list: %v", host.refreshed)
	}
	host.mu.Unlock()

	// 验证 remote_first 仍开启本地推算，仅 manual_only 强制关闭
	g := spi.DefaultGlobalAISettings()
	g.RefreshStrategy.Mode = "remote_first"
	_ = repo.SaveGlobalSettings(ctx, g)
	if !liveProjectionEnabled(g.RefreshStrategy, "nova") {
		t.Fatalf("remote_first must keep live projection enabled")
	}
	g.RefreshStrategy.Mode = "manual_only"
	_ = repo.SaveGlobalSettings(ctx, g)
	if liveProjectionEnabled(g.RefreshStrategy, "nova") {
		t.Fatalf("manual_only must disable live projection")
	}

	// 验证关闭 foregroundRefreshEnabled 时直接返回 0
	g = spi.DefaultGlobalAISettings()
	g.RefreshStrategy.ForegroundRefreshEnabled = false
	_ = repo.SaveGlobalSettings(ctx, g)
	time.Sleep(1 * time.Millisecond)
	if got := coord.RefreshActiveOnForeground(ctx, "nova"); got != 0 {
		t.Fatalf("expected 0 when foregroundRefreshEnabled=false, got %d", got)
	}
}

func TestBatchRefreshExecutesImmediatelyWithoutJitterDelay(t *testing.T) {
	repo, err := store.NewRepository(nil, nil)
	if err != nil {
		t.Fatalf("new repo: %v", err)
	}
	defer repo.Close()

	var wg sync.WaitGroup
	host := &mockAutoHost{plugins: map[string]spi.PlatformPlugin{"nova": &mockAutoPlugin{id: "nova"}}}
	// Isolated=false 才会触发真实 SleepWithJitter；若 batch_refresh 误加 250~600ms 抖动，4 个账号必超 750ms
	env := &hostenv.Env{AppPaths: foundation.AppPaths{DataDir: t.TempDir()}, Isolated: false}
	coord := NewCoordinator(repo, env, host, context.Background(), &wg)

	targets := []RefreshTarget{
		{Platform: "nova", AccountID: "a1", Label: "a1"},
		{Platform: "nova", AccountID: "a2", Label: "a2"},
		{Platform: "nova", AccountID: "a3", Label: "a3"},
		{Platform: "nova", AccountID: "a4", Label: "a4"},
	}
	start := time.Now()
	coord.LaunchAsyncRefreshTargets("batch_refresh", targets, true)
	wg.Wait()
	elapsed := time.Since(start)

	if elapsed >= 200*time.Millisecond {
		t.Fatalf("expected batch_refresh to execute immediately without jitter delay, took %v", elapsed)
	}
	host.mu.Lock()
	defer host.mu.Unlock()
	if len(host.refreshed) != 4 {
		t.Fatalf("expected 4 refreshed accounts, got %v", host.refreshed)
	}
}

type failingAutoHost struct {
	mockAutoHost
	failMap map[string]error
}

func (h *failingAutoHost) RefreshAccount(_ context.Context, platformID, accountID string, _ bool) error {
	if err := h.failMap[accountID]; err != nil {
		return err
	}
	return nil
}

func TestPhasedAndBatchRefreshFailureAggregation(t *testing.T) {
	repo, err := store.NewRepository(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()

	// 1. 全部失败 -> status="failed"，Failures 最多 5 条且脱敏
	var wg sync.WaitGroup
	failMap := make(map[string]error)
	targets := make([]RefreshTarget, 0, 7)
	for i := range 7 {
		id := fmt.Sprintf("f%d", i)
		targets = append(targets, RefreshTarget{Platform: "nova", AccountID: id, Label: id + "@nova.dev"})
		failMap[id] = fmt.Errorf("Bearer secret-tok-%d failed", i)
	}
	host := &failingAutoHost{
		mockAutoHost: mockAutoHost{plugins: map[string]spi.PlatformPlugin{"nova": &mockAutoPlugin{id: "nova"}}},
		failMap:      failMap,
	}
	env := &hostenv.Env{AppPaths: foundation.AppPaths{DataDir: t.TempDir()}, Isolated: true}
	coord := NewCoordinator(repo, env, host, context.Background(), &wg)

	coord.LaunchPhasedRefresh("refresh_all", targets, nil, true)
	wg.Wait()
	host.mu.Lock()
	last := host.events[len(host.events)-1]
	host.events = nil
	host.mu.Unlock()
	if last.Status != "failed" || last.Failed != 7 || last.Succeeded != 0 || len(last.Failures) != 5 {
		t.Fatalf("expected all-failed status=failed with 5 capped failures, got %+v", last)
	}
	for _, item := range last.Failures {
		if strings.Contains(item.Reason, "secret-tok-") || !strings.Contains(item.Reason, "[REDACTED]") {
			t.Fatalf("expected redacted failure reason, got %+v", item)
		}
	}

	// 2. 部分失败（LaunchAsyncRefreshTargets）-> status="completed"，Failed=1，Failures 含失败项
	partialHost := &failingAutoHost{
		mockAutoHost: mockAutoHost{plugins: map[string]spi.PlatformPlugin{"nova": &mockAutoPlugin{id: "nova"}}},
		failMap:      map[string]error{"p2": errors.New("upstream 503")},
	}
	coord2 := NewCoordinator(repo, env, partialHost, context.Background(), &wg)
	coord2.LaunchAsyncRefreshTargets("batch_refresh", []RefreshTarget{
		{Platform: "nova", AccountID: "p1", Label: "ok@nova.dev"},
		{Platform: "nova", AccountID: "p2", Label: "bad@nova.dev"},
	}, true)
	wg.Wait()
	partialHost.mu.Lock()
	plast := partialHost.events[len(partialHost.events)-1]
	partialHost.mu.Unlock()
	if plast.Status != "completed" || plast.Succeeded != 1 || plast.Failed != 1 || len(plast.Failures) != 1 || plast.Failures[0].Label != "bad@nova.dev" {
		t.Fatalf("expected partial failure completed event with detail, got %+v", plast)
	}
}

type pacedMockPlugin struct {
	mockAutoPlugin
	defaultOff  bool
	filterFn    func(ctx context.Context, acc spi.StoredAccount, force bool) bool
	mu          sync.Mutex
	seenSources []string
}

func (p *pacedMockPlugin) Descriptor() spi.PlatformDescriptor {
	return spi.PlatformDescriptor{
		ID:                         p.id,
		DisplayName:                p.id,
		SupportsLive:               true,
		DefaultAutoRefreshDisabled: p.defaultOff,
	}
}
func (p *pacedMockPlugin) RefreshMaxConcurrency() int   { return 1 }
func (p *pacedMockPlugin) RefreshSpacingMs() (int, int) { return 2000, 4500 }
func (p *pacedMockPlugin) ShouldAutoRefreshAccount(ctx context.Context, acc spi.StoredAccount, force bool) bool {
	p.mu.Lock()
	p.seenSources = append(p.seenSources, spi.AutoRefreshSource(ctx))
	p.mu.Unlock()
	if p.filterFn != nil {
		return p.filterFn(ctx, acc, force)
	}
	return true
}

func TestRefreshPacingQuotaOnlyContextAndDefaultAutoRefreshDisabled(t *testing.T) {
	repo, err := store.NewRepository(nil, nil)
	if err != nil {
		t.Fatalf("new repo: %v", err)
	}
	defer repo.Close()
	ctx := context.Background()

	paced := &pacedMockPlugin{
		mockAutoPlugin: mockAutoPlugin{id: "guarded"},
		defaultOff:     true,
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	var quotaOnlyFlags []bool
	var activeConcurrent int
	var maxConcurrent int

	type customHost struct {
		*mockAutoHost
	}
	baseHost := &mockAutoHost{plugins: map[string]spi.PlatformPlugin{"guarded": paced}}
	wrappedHost := struct {
		*mockAutoHost
	}{baseHost}
	_ = customHost{baseHost}
	_ = wrappedHost

	// 使用自定义 HostPort 验证 RefreshAccount 收到 QuotaOnlyRefresh 且 batch_refresh 严格单线程串行
	h := &pacingTestHost{
		plugins: map[string]spi.PlatformPlugin{"guarded": paced},
		onRefresh: func(rCtx context.Context, _ string, _ string) {
			mu.Lock()
			activeConcurrent++
			if activeConcurrent > maxConcurrent {
				maxConcurrent = activeConcurrent
			}
			quotaOnlyFlags = append(quotaOnlyFlags, spi.IsQuotaOnlyRefresh(rCtx))
			mu.Unlock()
			time.Sleep(15 * time.Millisecond)
			mu.Lock()
			activeConcurrent--
			mu.Unlock()
		},
	}

	env := &hostenv.Env{
		AppPaths:  foundation.AppPaths{DataDir: t.TempDir()},
		Isolated:  true,
		RiskGuard: hostenv.NewRiskGuardState(),
	}
	coord := NewCoordinator(repo, env, h, ctx, &wg)

	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{ID: "g1", Platform: "guarded", Identity: "g1@test", SetActive: true})
	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{ID: "g2", Platform: "guarded", Identity: "g2@test"})
	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{ID: "g3", Platform: "guarded", Identity: "g3@test"})

	// 1. DefaultAutoRefreshDisabled=true 在默认 hybrid 模式下自动跳过后台巡检与前台自动刷新（含旧库显式存 true 的场景）
	gs := spi.DefaultGlobalAISettings()
	gs.RefreshStrategy.Mode = "hybrid"
	gs.RefreshStrategy.PlatformAutoRefresh = map[string]bool{"guarded": true}
	_ = repo.SaveGlobalSettings(ctx, gs)

	coord.RefreshAllBackground(ctx)
	if got := coord.RefreshActiveOnForeground(ctx, "all"); got != 0 {
		t.Fatalf("expected DefaultAutoRefreshDisabled platform skipped on foreground in hybrid mode, got %d", got)
	}
	mu.Lock()
	if len(quotaOnlyFlags) != 0 {
		t.Fatalf("expected 0 automatic refreshes for DefaultAutoRefreshDisabled in hybrid mode, got %d", len(quotaOnlyFlags))
	}
	mu.Unlock()

	// 2. 切换为 custom 并显式启用后：前台刷新携带 RefreshSourceForeground 且强制传递 QuotaOnlyRefresh
	gs.RefreshStrategy.Mode = "custom"
	gs.RefreshStrategy.PlatformAutoRefresh = map[string]bool{"guarded": true}
	_ = repo.SaveGlobalSettings(ctx, gs)
	if got := coord.RefreshActiveOnForeground(ctx, "guarded"); got != 1 {
		t.Fatalf("expected 1 foreground refresh when explicitly enabled in custom mode, got %d", got)
	}
	paced.mu.Lock()
	if len(paced.seenSources) == 0 || paced.seenSources[len(paced.seenSources)-1] != spi.RefreshSourceForeground {
		t.Fatalf("expected RefreshSourceForeground passed to ShouldAutoRefreshAccount, got %v", paced.seenSources)
	}
	paced.mu.Unlock()

	// 3. batch_refresh 对实现 RefreshPacingCapable (MaxConcurrency=1) 的平台严格串行执行并携带 QuotaOnlyRefresh
	coord.LaunchAsyncRefreshTargets("batch_refresh", []RefreshTarget{
		{Platform: "guarded", AccountID: "g1"},
		{Platform: "guarded", AccountID: "g2"},
		{Platform: "guarded", AccountID: "g3"},
	}, true)
	wg.Wait()

	mu.Lock()
	defer mu.Unlock()
	if maxConcurrent != 1 {
		t.Fatalf("expected batch_refresh max concurrency=1 for paced plugin, got %d", maxConcurrent)
	}
	if len(quotaOnlyFlags) != 4 {
		t.Fatalf("expected 4 total refreshes (1 foreground + 3 batch), got %d", len(quotaOnlyFlags))
	}
	for i, qOnly := range quotaOnlyFlags {
		if !qOnly {
			t.Fatalf("expected QuotaOnlyRefresh=true on automated/batch call #%d", i)
		}
	}
}

type pacingTestHost struct {
	plugins   map[string]spi.PlatformPlugin
	onRefresh func(ctx context.Context, plat, id string)
}

func (h *pacingTestHost) AllPlugins() []spi.PlatformPlugin {
	out := make([]spi.PlatformPlugin, 0, len(h.plugins))
	for _, p := range h.plugins {
		out = append(out, p)
	}
	return out
}
func (h *pacingTestHost) Plugin(id string) (spi.PlatformPlugin, bool) {
	p, ok := h.plugins[id]
	return p, ok
}
func (h *pacingTestHost) RefreshAccount(ctx context.Context, plat, id string, _ bool) error {
	if h.onRefresh != nil {
		h.onRefresh(ctx, plat, id)
	}
	return nil
}
func (h *pacingTestHost) SwitchAccountLocked(context.Context, string, string, spi.SwitchOptions) (spi.SwitchResult, error) {
	return spi.SwitchResult{}, nil
}
func (h *pacingTestHost) NotifyPlatformChanged(string)              {}
func (h *pacingTestHost) InvalidateReconcileCache()                 {}
func (h *pacingTestHost) ReconcilePlatform(context.Context, string) {}
func (h *pacingTestHost) BroadcastProgress(spi.ProgressEvent)       {}

type liveDebugMockPlugin struct {
	pacedMockPlugin
}

func (p *liveDebugMockPlugin) ProjectLiveQuota(context.Context, spi.StoredAccount, int64) (json.RawMessage, bool) {
	return nil, false
}
func (p *liveDebugMockPlugin) EvaluateSmartRefresh(context.Context, spi.StoredAccount, int64) (bool, string) {
	return true, "threshold_hit"
}

func TestPerPlatformStrategyIsolationInCoordinatorAndDebugLog(t *testing.T) {
	dir := t.TempDir()
	repo, err := store.NewRepository(nil, nil)
	if err != nil {
		t.Fatalf("new repo: %v", err)
	}
	defer repo.Close()
	ctx := context.Background()

	alphaPlug := &liveDebugMockPlugin{pacedMockPlugin: pacedMockPlugin{mockAutoPlugin: mockAutoPlugin{id: "alpha"}}}
	betaPlug := &liveDebugMockPlugin{pacedMockPlugin: pacedMockPlugin{mockAutoPlugin: mockAutoPlugin{id: "beta"}}}
	var refreshedMu sync.Mutex
	var refreshed []string
	h := &pacingTestHost{
		plugins: map[string]spi.PlatformPlugin{"alpha": alphaPlug, "beta": betaPlug},
		onRefresh: func(_ context.Context, plat, id string) {
			refreshedMu.Lock()
			refreshed = append(refreshed, plat+":"+id)
			refreshedMu.Unlock()
		},
	}
	env := &hostenv.Env{
		AppPaths:  foundation.AppPaths{DataDir: dir, LogsDir: dir},
		Isolated:  true,
		RiskGuard: hostenv.NewRiskGuardState(),
	}
	var wg sync.WaitGroup
	coord := NewCoordinator(repo, env, h, ctx, &wg)

	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{ID: "a1", Platform: "alpha", Identity: "a1@alpha.test", SetActive: true})
	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{ID: "b1", Platform: "beta", Identity: "b1@beta.test", SetActive: true})

	// alpha = manual_only + debug log OFF; beta = hybrid (foreground ON) + debug log ON
	gs := spi.DefaultGlobalAISettings()
	gs.PlatformStrategiesMigratedV1 = true
	gs.PlatformStrategies = map[string]spi.PlatformQuotaStrategyEntry{
		"alpha": {
			Strategy: spi.QuotaRefreshStrategySettings{
				Mode:                     "manual_only",
				ForegroundRefreshEnabled: false,
				LocalCalcDebugLog:        false,
				PlatformAutoRefresh:      map[string]bool{"alpha": false},
			},
			PricingMode: "standard",
		},
		"beta": {
			Strategy: spi.QuotaRefreshStrategySettings{
				Mode:                     "hybrid",
				ForegroundRefreshEnabled: true,
				LocalCalcDebugLog:        true,
				PlatformAutoRefresh:      map[string]bool{"beta": true},
			},
			PricingMode: "promo",
		},
	}
	if err = repo.SaveGlobalSettings(ctx, gs); err != nil {
		t.Fatalf("save global settings: %v", err)
	}

	if got := coord.RefreshActiveOnForeground(ctx, "all"); got != 1 {
		t.Fatalf("expected only beta foreground refresh (1), got %d", got)
	}
	refreshedMu.Lock()
	if len(refreshed) != 1 || refreshed[0] != "beta:b1" {
		t.Fatalf("expected only beta:b1 refreshed, got %v", refreshed)
	}
	refreshedMu.Unlock()

	// Smart refresh decision log: alpha debug log OFF -> not logged; beta debug log ON -> logged
	env.RiskGuard = hostenv.NewRiskGuardState()
	coord.processLiveQuotaForPlatform(ctx, alphaPlug, alphaPlug, time.Now().UnixMilli())
	coord.processLiveQuotaForPlatform(ctx, betaPlug, betaPlug, time.Now().UnixMilli())

	raw, readErr := os.ReadFile(filepath.Join(dir, "ai_live_quota_debug.jsonl"))
	if readErr != nil {
		t.Fatalf("expected shared debug log written by beta: %v", readErr)
	}
	content := string(raw)
	if strings.Contains(content, `"platform":"alpha"`) {
		t.Fatalf("alpha has localCalcDebugLog=false so no alpha log lines should be written: %s", content)
	}
	if !strings.Contains(content, `"platform":"beta"`) {
		t.Fatalf("beta has localCalcDebugLog=true so beta log lines must be written: %s", content)
	}

	// Verify local_first with PlatformAutoRefresh=false blocks EvaluateSmartRefresh (zero auto requests),
	// whereas custom with PlatformAutoRefresh=true triggers EvaluateSmartRefresh without hidden mode blocking.
	refreshedMu.Lock()
	refreshed = nil
	refreshedMu.Unlock()
	gs.PlatformStrategies["alpha"] = spi.PlatformQuotaStrategyEntry{
		Strategy: spi.QuotaRefreshStrategySettings{
			Mode:                "local_first",
			PlatformAutoRefresh: map[string]bool{"alpha": false},
		},
		PricingMode: "standard",
	}
	gs.PlatformStrategies["beta"] = spi.PlatformQuotaStrategyEntry{
		Strategy: spi.QuotaRefreshStrategySettings{
			Mode:                "custom",
			PlatformAutoRefresh: map[string]bool{"beta": true},
		},
		PricingMode: "standard",
	}
	if err = repo.SaveGlobalSettings(ctx, gs); err != nil {
		t.Fatalf("save updated global settings: %v", err)
	}
	env.RiskGuard = hostenv.NewRiskGuardState()
	coord.processLiveQuotaForPlatform(ctx, alphaPlug, alphaPlug, time.Now().UnixMilli())
	coord.processLiveQuotaForPlatform(ctx, betaPlug, betaPlug, time.Now().UnixMilli())
	refreshedMu.Lock()
	gotRef := append([]string(nil), refreshed...)
	refreshedMu.Unlock()
	if len(gotRef) != 1 || gotRef[0] != "beta:b1" {
		t.Fatalf("expected local_first(auto=false) skipped and custom(auto=true) smart-refreshed, got %v", gotRef)
	}
}
