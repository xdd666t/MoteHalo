package tray

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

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
	p1 := spi.AccountProjection{ID: "a1", Platform: "nova", Title: "active@nova.dev", PlanLabel: "PRO", TierKey: "PRO", Score: 50, CanSwitch: true, Health: "healthy"}
	p2 := spi.AccountProjection{ID: "a2", Platform: "nova", Title: "tie-low-sec@nova.dev", PlanLabel: "PRO", TierKey: "PRO", Score: 80, SecondaryScore: 40, Priority: 1, CanSwitch: true, Health: "healthy"}
	p3 := spi.AccountProjection{ID: "a3", Platform: "nova", Title: "tie-high-sec@nova.dev", PlanLabel: "PRO", TierKey: "PRO", Score: 80, SecondaryScore: 95, Priority: 5, CanSwitch: true, Health: "healthy", RecommendReason: "高次级余量"}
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
