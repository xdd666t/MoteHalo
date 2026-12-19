package policy

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"motehalo/backend/internal/feature/codex/revproxy/gateway"
)

func TestBudgetAndModelAllowlistGuard(t *testing.T) {
	g := NewGuard()
	now := time.Date(2026, 12, 17, 15, 0, 0, 0, time.Local)
	g.Configure(gateway.Defaults(), []gateway.Client{
		{
			ID:                  "opencode",
			Name:                "OpenCode",
			Enabled:             true,
			AllowedModels:       []string{"gpt-5*", "o3-mini"},
			DailyTokenLimit:     1000,
			DailyCostLimitUSD:   2.5,
			MonthlyCostLimitUSD: 10.0,
		},
	})

	if err := g.CheckRequest("opencode", "claude-3-5-sonnet", now); err == nil || err.Status != http.StatusForbidden {
		t.Fatalf("expected 403 for disallowed model, got %+v", err)
	}
	if err := g.CheckRequest("opencode", "gpt-5.3-codex", now); err != nil {
		t.Fatalf("expected allowed model to pass, got %+v", err)
	}

	g.RecordUsage("opencode", 1200, 1.0, now)
	if err := g.CheckRequest("opencode", "gpt-5.3-codex", now); err == nil || err.Code != "client_daily_token_limit" {
		t.Fatalf("expected daily token limit denial, got %+v", err)
	}

	// 次日自动重置日配额，累计多日触发月度费用上限。
	for d := 1; d <= 5; d++ {
		day := now.Add(time.Duration(d*24) * time.Hour)
		if err := g.CheckRequest("opencode", "gpt-5.3-codex", day); err != nil {
			t.Fatalf("day %d should pass before monthly cap, got %+v", d, err)
		}
		g.RecordUsage("opencode", 100, 2.0, day)
	}
	if err := g.CheckRequest("opencode", "gpt-5.3-codex", now.Add(5*24*time.Hour)); err == nil || err.Code != "client_monthly_cost_limit" {
		t.Fatalf("expected monthly cost limit denial, got %+v", err)
	}
}

func TestRewriteAliasAndOverrides(t *testing.T) {
	g := NewGuard()
	opts := gateway.Defaults()
	opts.ModelAliases = map[string]string{"claude-sonnet-*": "gpt-5.3-codex", "fast": "gpt-5-mini"}
	opts.DefaultReasoning = "high"
	opts.DefaultServiceTier = "priority"
	g.Configure(opts, []gateway.Client{
		{
			ID:               "cc",
			Name:             "Claude Code",
			Enabled:          true,
			ModelAliases:     map[string]string{"claude-sonnet-4-5": "gpt-5.4-codex"},
			DefaultReasoning: "xhigh",
		},
	})

	raw := []byte(`{"model":"claude-sonnet-4-5","input":"hi","reasoning":{"effort":"low"},"stream":true}`)
	res := g.RewriteBody("cc", "/v1/responses", raw)
	if !res.Changed || res.OriginalModel != "claude-sonnet-4-5" || res.EffectiveModel != "gpt-5.4-codex" || !res.Stream {
		t.Fatalf("unexpected rewrite result: %+v", res)
	}
	var doc map[string]any
	if err := json.Unmarshal(res.Body, &doc); err != nil {
		t.Fatal(err)
	}
	if doc["model"] != "gpt-5.4-codex" || doc["service_tier"] != "priority" {
		t.Fatalf("unexpected rewritten fields: %+v", doc)
	}
	reasoning, _ := doc["reasoning"].(map[string]any)
	if reasoning["effort"] != "xhigh" {
		t.Fatalf("expected client reasoning override xhigh, got %+v", reasoning)
	}

	// 全局非强制模式保留客户端自带 effort，并命中通配符映射。
	raw2 := []byte(`{"model":"claude-sonnet-3-7","reasoning":{"effort":"medium"}}`)
	res2 := g.RewriteBody("default", "/v1/responses", raw2)
	if !res2.Changed || res2.EffectiveModel != "gpt-5.3-codex" {
		t.Fatalf("expected wildcard alias match, got %+v", res2)
	}
	var doc2 map[string]any
	_ = json.Unmarshal(res2.Body, &doc2)
	if r2, _ := doc2["reasoning"].(map[string]any); r2["effort"] != "medium" {
		t.Fatalf("expected existing effort preserved when force=false, got %+v", r2)
	}
}

func TestEvaluatePoolQuotaAwareAndAutoMode(t *testing.T) {
	opts := gateway.Defaults()
	opts.QuotaAware = true
	opts.LowQuotaThreshold = 10
	opts.Weights = map[string]int{"high": 2}

	cands := []PoolCandidate{
		{AccountID: "high", GroupID: "work", PlanType: "TEAM", Eligible: true, HasHourly: true, HourlyPct: 90, HasWeekly: true, WeeklyPct: 80},
		{AccountID: "low", GroupID: "work", PlanType: "PLUS", Eligible: true, HasHourly: true, HourlyPct: 5, HasWeekly: true, WeeklyPct: 70},
		{AccountID: "bad", GroupID: "work", PlanType: "PLUS", Eligible: false},
	}

	autoPol := gateway.PoolPolicy{Mode: "auto", IncludeGroups: []string{"work"}, AutoIsolateAbnormal: true}
	res := EvaluatePool(cands, nil, autoPol, opts)
	if !res["high"].InPool || !res["low"].InPool || res["bad"].InPool {
		t.Fatalf("unexpected auto pool membership: %+v", res)
	}
	if res["high"].EffectiveWeight <= res["low"].EffectiveWeight || res["low"].EffectivePriority != 0 || !res["low"].LowQuota {
		t.Fatalf("expected low quota soft demotion, got high=%+v low=%+v", res["high"], res["low"])
	}

	opts.HardProtectLowQuota = true
	resHard := EvaluatePool(cands, nil, autoPol, opts)
	if !resHard["low"].HardProtected {
		t.Fatalf("expected hard protection flag on low quota account, got %+v", resHard["low"])
	}
}
