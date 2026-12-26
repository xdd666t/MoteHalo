package tray

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/store"
	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/persistence"
)

type mockTrayHandler struct {
	ov           spi.OverviewSnapshot
	lastSwitched string
	lastRefresh  string
}

func (m *mockTrayHandler) BuildOverview(_ context.Context) spi.OverviewSnapshot { return m.ov }
func (m *mockTrayHandler) SwitchAccountFromTray(_ context.Context, p, id string) error {
	m.lastSwitched = p + ":" + id
	return nil
}
func (m *mockTrayHandler) RefreshFromTray(_ context.Context, scope string) error {
	m.lastRefresh = scope
	return nil
}

func TestTrayContributionAndTaskbarSnapshotGeneric(t *testing.T) {
	pctHigh := 88
	pctLow := 12
	act := spi.AccountProjection{
		ID:            "a1",
		Platform:      "nova",
		Title:         "alice@example.com",
		PlanLabel:     "PRO",
		Health:        "healthy",
		Score:         12,
		RemainingPct:  &pctLow,
		PrimaryMetric: "12%",
		CanSwitch:     true,
		QuotaChips: []spi.QuotaChip{
			{Label: "5h", Percentage: 12, ValueText: "12%"},
			{Label: "7d", Percentage: 65, ValueText: "65%"},
		},
	}
	rec := spi.AccountProjection{
		ID:              "a2",
		Platform:        "nova",
		Title:           "bob@example.com",
		PlanLabel:       "PRO",
		Health:          "healthy",
		Score:           88,
		RemainingPct:    &pctHigh,
		PrimaryMetric:   "88%",
		CanSwitch:       true,
		EligibleForAuto: true,
		RecommendReason: "余量充沛",
	}
	ov := spi.OverviewSnapshot{
		UpdatedAtMs: 1700000000000,
		Platforms: []spi.OverviewPlatformCard{{
			Descriptor: spi.PlatformDescriptor{
				ID: "nova", DisplayName: "Nova AI", ShortName: "NV", MicroCode: "NV",
				BrandColorLight: "#2563EB", BrandColorDark: "#60A5FA", GlyphKind: "spark",
			},
			ActiveAccountID: "a1",
			Summary:         spi.PlatformSummary{Platform: "nova", Total: 2, ActiveAccount: &act},
			Accounts:        []spi.AccountProjection{act, rec},
		}},
	}

	tb := BuildTaskbarQuotaSnapshot(ov)
	if len(tb.Platforms) != 1 || tb.Platforms[0].MicroCode != "NV" || !tb.Platforms[0].HasAlert || tb.Platforms[0].PrimaryPct != 12 || tb.Platforms[0].SecondaryPct != 65 {
		t.Fatalf("unexpected taskbar snapshot: %+v", tb)
	}

	h := &mockTrayHandler{ov: ov}
	svc := NewService(nil, h)
	contrib := svc.TrayContribution()
	if len(contrib.TooltipFragments) != 1 || contrib.TooltipFragments[0] != "NV 12%" {
		t.Fatalf("unexpected tooltip fragments: %+v", contrib.TooltipFragments)
	}
	if len(contrib.Items) != 1 || len(contrib.Items[0].Submenu) < 4 {
		t.Fatalf("unexpected tray menu items: %+v", contrib.Items)
	}
	if !strings.Contains(contrib.Items[0].Submenu[0].Label, "bob") {
		t.Fatalf("expected recommended candidate bob first, got: %s", contrib.Items[0].Submenu[0].Label)
	}

	handled, err := svc.HandleTrayAction(context.Background(), ActionSwitchPrefix+"nova:a2")
	if !handled || err != nil || h.lastSwitched != "nova:a2" {
		t.Fatalf("switch action failed: handled=%v err=%v last=%s", handled, err, h.lastSwitched)
	}
}

func TestTrayFilterMatchesFrontendAccountTabFilterSchema(t *testing.T) {
	coreStore, err := persistence.OpenStore(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatalf("open core store: %v", err)
	}
	defer coreStore.Close()
	if err := coreStore.RegisterTraceNamespace(contract.TraceNamespace{
		Prefix: "ai",
		DynamicPrefixes: []string{
			TabFilterTracePfx,
			CurrentFirstTracePfx,
		},
	}); err != nil {
		t.Fatalf("register trace namespace: %v", err)
	}
	repo, err := store.NewRepository(coreStore, nil)
	if err != nil {
		t.Fatalf("new repo: %v", err)
	}
	defer repo.Close()

	// 写入与前端 AccountTabFilterState 完全一致的 JSON 字段 + 按平台隔离的 ai.current_first_nova=false
	filterJSON := `{"query":"team","groupFilters":["g1"],"tierFilters":["PRO"],"healthFilters":["healthy"],"tagFilters":["vip"],"checkinFilter":"unchecked","sortBy":"recent"}`
	if _, err := coreStore.WriteTraceBatch(context.Background(), map[string]string{
		TabFilterTracePfx + "nova":    filterJSON,
		CurrentFirstTracePfx + "nova": "false",
	}, 1700000000000); err != nil {
		t.Fatalf("update traces: %v", err)
	}

	pctA, pctB, pctC := 60, 80, 95
	a1 := spi.AccountProjection{
		ID: "a1", Platform: "nova", Title: "team-active@nova.dev", PlanLabel: "PRO", TierKey: "PRO",
		GroupID: "g1", Tags: []string{"vip"}, Health: "healthy",
		CanSwitch: true, CanCheckin: true, CheckedInToday: false,
		RemainingPct: &pctA, PrimaryMetric: "60%", LastUsedAt: 1000,
		SearchHaystack: "team-active@nova.dev",
	}
	a2 := spi.AccountProjection{
		ID: "a2", Platform: "nova", Title: "team-recent@nova.dev", PlanLabel: "PRO", TierKey: "PRO",
		GroupID: "g1", Tags: []string{"vip"}, Health: "healthy",
		CanSwitch: true, CanCheckin: true, CheckedInToday: false,
		RemainingPct: &pctB, PrimaryMetric: "80%", LastUsedAt: 9000,
		SearchHaystack: "team-recent@nova.dev",
	}
	a3 := spi.AccountProjection{
		ID: "a3", Platform: "nova", Title: "team-other@nova.dev", PlanLabel: "FREE", TierKey: "FREE",
		GroupID: "g2", Tags: []string{"other"}, Health: "abnormal",
		CanSwitch: true, CanCheckin: true, CheckedInToday: true,
		RemainingPct: &pctC, PrimaryMetric: "95%", LastUsedAt: 9999,
		SearchHaystack: "team-other@nova.dev",
	}
	ov := spi.OverviewSnapshot{
		UpdatedAtMs: 1700000000000,
		Platforms: []spi.OverviewPlatformCard{{
			Descriptor: spi.PlatformDescriptor{
				ID: "nova", DisplayName: "Nova AI", ShortName: "NV", MicroCode: "NV",
			},
			ActiveAccountID: "a1",
			Summary:         spi.PlatformSummary{Platform: "nova", Total: 3, ActiveAccount: &a1},
			Accounts:        []spi.AccountProjection{a1, a2, a3},
		}},
	}

	svc := NewService(repo, &mockTrayHandler{ov: ov})
	contrib := svc.TrayContribution()
	if len(contrib.Items) != 1 {
		t.Fatalf("expected 1 platform submenu, got %+v", contrib.Items)
	}
	var accountLabels []string
	for _, it := range contrib.Items[0].Submenu {
		if strings.HasPrefix(it.ID, "tray_nova_") && strings.HasPrefix(it.ActionID, ActionSwitchPrefix) {
			accountLabels = append(accountLabels, it.Label)
		}
	}
	// a3 应被过滤掉；因 sortBy=recent 且 current_first=false，a2(LastUsedAt=9000) 应排在 a1(1000) 之前
	if len(accountLabels) < 2 {
		t.Fatalf("expected filtered switch items, got %v", accountLabels)
	}
	for _, lbl := range accountLabels {
		if strings.Contains(lbl, "team-other") {
			t.Fatalf("expected team-other filtered out, got %v", accountLabels)
		}
	}
	if !strings.Contains(accountLabels[0], "team-recent") {
		t.Fatalf("expected team-recent first when sortBy=recent & currentFirst=false, got %v", accountLabels)
	}
}

type mockTaskbarPlugin struct{}

func (mockTaskbarPlugin) Descriptor() spi.PlatformDescriptor { return spi.PlatformDescriptor{ID: "nova"} }
func (mockTaskbarPlugin) Init(_ spi.RuntimeServices)         {}
func (mockTaskbarPlugin) ProjectAccount(acc spi.StoredAccount, _ int64) spi.AccountProjection {
	return spi.AccountProjection{ID: acc.ID, Platform: "nova"}
}
func (mockTaskbarPlugin) ProjectSummary(_ []spi.StoredAccount, _ string, _ int64) spi.PlatformSummary {
	return spi.PlatformSummary{Platform: "nova"}
}
func (mockTaskbarPlugin) RefreshAccount(_ context.Context, _ spi.StoredAccount, _ bool) (spi.AccountMutation, error) {
	return spi.AccountMutation{}, nil
}
func (mockTaskbarPlugin) SwitchAccount(_ context.Context, _ spi.StoredAccount, _ spi.SwitchOptions) (spi.SwitchResult, error) {
	return spi.SwitchResult{}, nil
}
func (mockTaskbarPlugin) ImportLocal(_ context.Context, _ string) ([]spi.UpsertAccountCmd, error) {
	return nil, nil
}
func (mockTaskbarPlugin) ReconcileClient(_ context.Context, _ []spi.StoredAccount, _ string) (spi.ClientStatus, string) {
	return spi.ClientStatus{}, ""
}
func (mockTaskbarPlugin) ResolveExecutable(_ map[string]string) spi.ExecutableTarget {
	return spi.ExecutableTarget{}
}
func (mockTaskbarPlugin) StopClient(_ context.Context, _ string) error   { return nil }
func (mockTaskbarPlugin) LaunchClient(_ context.Context, _ string) error { return nil }
func (mockTaskbarPlugin) FormatTaskbarQuota(base contract.TaskbarAIPlatformQuota, _ spi.StoredAccount, _ spi.AccountProjection, _ int64) contract.TaskbarAIPlatformQuota {
	base.PrimaryLabel = "CUSTOM"
	base.PrimaryText = "99%"
	return base
}

func TestTrayTaskbarDelegationAndRecommendationTieBreakers(t *testing.T) {
	p1 := spi.AccountProjection{ID: "a1", Platform: "nova", Title: "active@nova.dev", PlanLabel: "PRO", TierKey: "PRO", Score: 50, CanSwitch: true, EligibleForAuto: true, Health: "healthy"}
	p2 := spi.AccountProjection{ID: "a2", Platform: "nova", Title: "tie-low-sec@nova.dev", PlanLabel: "PRO", TierKey: "PRO", Score: 80, SecondaryScore: 40, Priority: 1, CanSwitch: true, EligibleForAuto: true, Health: "healthy"}
	p3 := spi.AccountProjection{ID: "a3", Platform: "nova", Title: "tie-high-sec@nova.dev", PlanLabel: "PRO", TierKey: "PRO", Score: 80, SecondaryScore: 95, Priority: 5, CanSwitch: true, EligibleForAuto: true, Health: "healthy", RecommendReason: "高次级余量"}
	ov := spi.OverviewSnapshot{
		UpdatedAtMs: 1700000000000,
		Platforms: []spi.OverviewPlatformCard{{
			Descriptor:      spi.PlatformDescriptor{ID: "nova", DisplayName: "Nova", ShortName: "NV", MicroCode: "NV"},
			ActiveAccountID: "a1",
			Summary:         spi.PlatformSummary{Platform: "nova", Total: 3, ActiveAccount: &p1},
			Accounts:        []spi.AccountProjection{p1, p2, p3},
		}},
	}

	tb := BuildTaskbarQuotaSnapshotWith(ov, func(_, accID string) (spi.PlatformPlugin, spi.StoredAccount, bool) {
		return mockTaskbarPlugin{}, spi.StoredAccount{ID: accID, Platform: "nova"}, true
	})
	if len(tb.Platforms) != 1 || tb.Platforms[0].PrimaryLabel != "CUSTOM" || tb.Platforms[0].PrimaryText != "99%" {
		t.Fatalf("expected FormatTaskbarQuota delegation, got %+v", tb.Platforms)
	}

	contrib := BuildTrayContributionWithOptions(ov, map[string]string{"nova": `{"tierFilters":["PRO"]}`}, true)
	if len(contrib.Items) != 1 || len(contrib.Items[0].Submenu) == 0 {
		t.Fatalf("unexpected tray items: %+v", contrib.Items)
	}
	recLabel := contrib.Items[0].Submenu[0].Label
	if !strings.Contains(recLabel, "[按筛选范围]") || !strings.Contains(recLabel, "tie-high-sec") {
		t.Fatalf("expected scoped recommendation picking tie-high-sec, got %q", recLabel)
	}
}

func TestTrayParityAutoEligibilityManualOrderTierNormResetDueAndEmptyCount(t *testing.T) {
	now := int64(1700000000000)

	// 1. 排除 !EligibleForAuto；当健康当前号已是最高分时不展示推荐项
	actTop := spi.AccountProjection{ID: "a1", Platform: "nova", Title: "top@nova.dev", TierKey: "PRO", Health: "healthy", Score: 90, CanSwitch: true, EligibleForAuto: true}
	noAuto := spi.AccountProjection{ID: "a2", Platform: "nova", Title: "noauto@nova.dev", TierKey: "PRO", Health: "healthy", Score: 99, CanSwitch: true, EligibleForAuto: false}
	lower := spi.AccountProjection{ID: "a3", Platform: "nova", Title: "lower@nova.dev", TierKey: "PRO", Health: "healthy", Score: 80, CanSwitch: true, EligibleForAuto: true}
	if rec := pickRecommendedProjection([]spi.AccountProjection{actTop, noAuto, lower}, "a1", &actTop); rec != nil {
		t.Fatalf("expected nil recommendation when active is highest healthy and higher-score candidate is ineligible, got %+v", rec)
	}

	// 2. sortBy=manual 保留原切片顺序（绝不按 Score 重排）
	manualFiltered := filterAndSortProjections([]spi.AccountProjection{
		{ID: "m1", Title: "First", Score: 10, Health: "healthy"},
		{ID: "m2", Title: "Second", Score: 95, Health: "healthy"},
		{ID: "m3", Title: "Third", Score: 50, Health: "healthy"},
	}, parseTabFilter(`{"sortBy":"manual"}`), "m1", false, now)
	if len(manualFiltered) != 3 || manualFiltered[0].ID != "m1" || manualFiltered[1].ID != "m2" || manualFiltered[2].ID != "m3" {
		t.Fatalf("expected manual sort to preserve original slice order, got %+v", manualFiltered)
	}

	// 3. 通用套餐归一（PRO 匹配 PLUS/专业；ENTERPRISE 匹配 TEAM）与 reauth -> abnormal 兼容
	tierItems := []spi.AccountProjection{
		{ID: "t1", Title: "plus", TierKey: "PLUS", Health: "healthy"},
		{ID: "t2", Title: "team", TierKey: "TEAM", Health: "healthy"},
		{ID: "t3", Title: "reauth", TierKey: "PRO", Health: "abnormal"},
	}
	proOut := filterAndSortProjections(tierItems, parseTabFilter(`{"tierFilters":["PRO"],"healthFilters":["healthy"]}`), "", false, now)
	if len(proOut) != 1 || proOut[0].ID != "t1" {
		t.Fatalf("expected PLUS normalized to match PRO filter, got %+v", proOut)
	}
	reauthOut := filterAndSortProjections(tierItems, parseTabFilter(`{"healthFilters":["reauth"]}`), "", false, now)
	if len(reauthOut) != 1 || reauthOut[0].ID != "t3" {
		t.Fatalf("expected legacy reauth filter mapped to abnormal, got %+v", reauthOut)
	}

	// 4. 本地重置点到期回满 100%（尊重 AnchorFromReset=true 不误回满）
	pct10 := 10
	resetItems := []spi.AccountProjection{
		{ID: "r1", Title: "due", Health: "healthy", Score: 10, RemainingPct: &pct10, ResetAtMs: now - 1000},
		{
			ID: "r2", Title: "anchored", Health: "healthy", Score: 20, RemainingPct: &pct10,
			QuotaChips: []spi.QuotaChip{{Label: "5h", Percentage: 20, ResetAtMs: now - 1000, Live: &spi.LiveQuotaWindowMeta{AnchorFromReset: true}}},
		},
		{ID: "r3", Title: "mid", Health: "healthy", Score: 60},
	}
	sortedReset := filterAndSortProjections(resetItems, parseTabFilter(`{"sortBy":"quota_desc"}`), "", false, now)
	if sortedReset[0].ID != "r1" || sortedReset[0].Score != 100 || sortedReset[1].ID != "r3" || sortedReset[2].ID != "r2" || sortedReset[2].Score != 20 {
		t.Fatalf("expected due account recovered to 100 while anchored stayed at 20, got %+v", sortedReset)
	}

	// 5. 全过滤空态 header 保留 (0/N)
	ov := spi.OverviewSnapshot{
		UpdatedAtMs: now,
		Platforms: []spi.OverviewPlatformCard{{
			Descriptor:      spi.PlatformDescriptor{ID: "nova", DisplayName: "Nova", ShortName: "NV"},
			ActiveAccountID: "a1",
			Summary:         spi.PlatformSummary{Platform: "nova", Total: 2, ActiveAccount: &actTop},
			Accounts:        []spi.AccountProjection{actTop, lower},
		}},
	}
	contrib := BuildTrayContribution(ov, map[string]string{"nova": `{"query":"no-such-account"}`})
	if len(contrib.Items) != 1 || !strings.Contains(contrib.Items[0].Label, "(0/2)") {
		t.Fatalf("expected (0/2) count in scoped empty tray header, got %+v", contrib.Items)
	}
}

type blockingTrayHandler struct {
	ov          spi.OverviewSnapshot
	mu          sync.Mutex
	seenRemain  time.Duration
	hasDeadline bool
	active      atomic.Int32
	maxActive   atomic.Int32
	retErr      error
}

func (b *blockingTrayHandler) BuildOverview(_ context.Context) spi.OverviewSnapshot { return b.ov }
func (b *blockingTrayHandler) RefreshFromTray(_ context.Context, _ string) error    { return nil }
func (b *blockingTrayHandler) SwitchAccountFromTray(ctx context.Context, _, _ string) error {
	cur := b.active.Add(1)
	for {
		prev := b.maxActive.Load()
		if cur <= prev || b.maxActive.CompareAndSwap(prev, cur) {
			break
		}
	}
	defer b.active.Add(-1)
	if dl, ok := ctx.Deadline(); ok {
		b.mu.Lock()
		b.hasDeadline = true
		b.seenRemain = time.Until(dl)
		b.mu.Unlock()
	}
	time.Sleep(30 * time.Millisecond)
	return b.retErr
}

func TestTraySwitchTimeoutBudgetSerializationAndErrorPropagation(t *testing.T) {
	wantErr := errors.New("switch failed: client busy")
	h := &blockingTrayHandler{retErr: wantErr}
	svc := NewService(nil, h)

	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range 2 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, errs[idx] = svc.HandleTrayAction(context.Background(), ActionSwitchPrefix+"nova:a2")
		}(i)
	}
	wg.Wait()

	if h.maxActive.Load() != 1 {
		t.Fatalf("expected concurrent tray switch clicks serialized (max=1), got %d", h.maxActive.Load())
	}
	h.mu.Lock()
	hasDL, rem := h.hasDeadline, h.seenRemain
	h.mu.Unlock()
	if !hasDL || rem <= 55*time.Second || rem > 61*time.Second {
		t.Fatalf("expected tray switch timeout budget around 60s, got hasDL=%v rem=%v", hasDL, rem)
	}
	for i, err := range errs {
		if !errors.Is(err, wantErr) {
			t.Fatalf("call %d expected error %v, got %v", i, wantErr, err)
		}
	}

	// BUG-3(b): 废弃 healthFilters 值（low / expiring）应被丢弃，与前端 filters.ts 严格一致
	items := []spi.AccountProjection{
		{ID: "h1", Title: "one", Health: "healthy"},
		{ID: "h2", Title: "two", Health: "abnormal"},
	}
	lowOut := filterAndSortProjections(items, parseTabFilter(`{"healthFilters":["low","expiring"]}`), "", false, 0)
	if len(lowOut) != 2 {
		t.Fatalf("expected deprecated low/expiring healthFilters dropped, got %+v", lowOut)
	}
	mixOut := filterAndSortProjections(items, parseTabFilter(`{"healthFilters":["low","reauth"]}`), "", false, 0)
	if len(mixOut) != 1 || mixOut[0].ID != "h2" {
		t.Fatalf("expected reauth mapped to abnormal after dropping low, got %+v", mixOut)
	}

	// BUG-3(d): 排队等待期间可响应外层 ctx.Done()，立即退出而不阻塞
	hold := &blockingTrayHandler{retErr: nil}
	svc2 := NewService(nil, hold)
	done1 := make(chan struct{})
	go func() {
		defer close(done1)
		_, _ = svc2.HandleTrayAction(context.Background(), ActionSwitchPrefix+"nova:a1")
	}()
	time.Sleep(5 * time.Millisecond)
	qCtx, qCancel := context.WithCancel(context.Background())
	qCancel()
	if _, qErr := svc2.HandleTrayAction(qCtx, ActionSwitchPrefix+"nova:a2"); !errors.Is(qErr, context.Canceled) {
		t.Fatalf("expected queued switch to abort on outer context cancel, got %v", qErr)
	}
	<-done1
}
