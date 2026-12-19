package convdb

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/usage"
)

func TestGeminiHeliumPricingAndNormalization(t *testing.T) {
	rates := DefaultPricingRates()
	var helium *spi.PricingRate
	for i := range rates {
		if rates[i].Model == "gemini-helium" {
			helium = &rates[i]
			break
		}
	}
	if helium == nil {
		t.Fatal("missing gemini-helium in DefaultPricingRates")
	}
	if helium.Input != 1.5 || helium.Cache != 0.075 || helium.Output != 7.5 {
		t.Fatalf("unexpected gemini-helium base rates: %+v", *helium)
	}
	if helium.Until != "2027-01-12" || helium.NextInput != 1.5 || helium.NextCache != 0.075 || helium.NextOutput != 7.5 || helium.NextCacheWrite != 1.875 {
		t.Fatalf("unexpected gemini-helium scheduled rates: %+v", *helium)
	}

	tsBefore := time.Date(2026, 12, 19, 0, 4, 55, 0, time.UTC).UnixMilli()
	tsAfter := time.Date(2027, 1, 12, 0, 0, 0, 0, time.UTC).UnixMilli()
	const wantCost = (2300.0*1.5 + 98600.0*0.075 + 176.0*7.5) / 1e6

	for _, tc := range []struct {
		model string
		tsMs  int64
		mode  string
	}{
		{model: "Gemini Helium (XHigh)", tsMs: tsBefore, mode: "active"},
		{model: "gemini-helium-xhigh", tsMs: tsBefore, mode: "standard"},
		{model: "gemini-helium-medium", tsMs: tsAfter, mode: "active"},
	} {
		ev := spi.UsageEvent{
			Model:           tc.model,
			TimestampMs:     tc.tsMs,
			InputTokens:     2300,
			CacheReadTokens: 98600,
			OutputTokens:    176,
		}
		got, ok := usage.EstimateEventCostWithKey(ev, ResolvePricingKey(ev), rates, tc.mode)
		if !ok || math.Abs(got-wantCost) > 1e-9 {
			t.Fatalf("model=%q mode=%q got=(%v, %v), want (%v, true)", tc.model, tc.mode, got, ok, wantCost)
		}
	}

	orchEv := spi.UsageEvent{Model: "Orchestrator (Gemini Helium)", Role: "planning"}
	if got := ResolvePricingKey(orchEv); got != "gemini-helium" {
		t.Fatalf("ResolvePricingKey(%q)=%q, want gemini-helium", orchEv.Model, got)
	}
}

func TestPricingStoreMergesMissingHeliumFromDefaults(t *testing.T) {
	dir := t.TempDir()
	rec := pricingDiskRecord{
		Rates: []spi.PricingRate{
			{Model: "gemini-4-hydrogen", Input: 1.5, Cache: 0.075, Output: 7.5},
		},
		CheckedAt: "2026-12-07T00:00:00Z",
		Source:    agOfficialPricingURL,
		Status:    "live",
	}
	raw, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pricing_v1.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}

	store := NewPricingStore(dir)
	var found bool
	for _, r := range store.Rates() {
		if r.Model == "gemini-helium" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("expected gemini-helium to be merged from DefaultPricingRates when absent in pricing_v1.json")
	}
}

func TestGeminiCodenameAliasesAndNonRegression(t *testing.T) {
	rates := DefaultPricingRates()
	tsDec19 := time.Date(2026, 12, 19, 7, 49, 0, 0, time.UTC).UnixMilli()
	const tok = 1_000_000

	cases := []struct {
		model   string
		mode    string
		wantKey string
		wantUsd float64
	}{
		{model: "Gemini Neon (High)", mode: "standard", wantKey: "gemini-4-neon", wantUsd: 3.0 + 0.15 + 15.0},
		{model: "gemini-4-neon-b", mode: "standard", wantKey: "gemini-4-neon", wantUsd: 3.0 + 0.15 + 15.0},
		{model: "Gemini Hydrogen (High)", mode: "standard", wantKey: "gemini-4-hydrogen", wantUsd: 1.5 + 0.075 + 7.5},
		{model: "gemini-4-hydrogen-tiered-high", mode: "standard", wantKey: "gemini-4-hydrogen", wantUsd: 1.5 + 0.075 + 7.5},
		{model: "Gemini Carbon (Medium)", mode: "active", wantKey: "gemini-4-carbon", wantUsd: 4.0 + 0.2 + 20.0},
		{model: "Gemini Argon (High)", mode: "active", wantKey: "gemini-4-argon", wantUsd: 4.0 + 0.2 + 20.0},
		{model: "Gemini 4 Helium (XHigh)", mode: "standard", wantKey: "gemini-helium", wantUsd: 1.5 + 0.075 + 7.5},
		{model: "gemini-4-helium", mode: "standard", wantKey: "gemini-helium", wantUsd: 1.5 + 0.075 + 7.5},
		{model: "Gemini Flash", mode: "standard", wantKey: "gemini-4-hydrogen", wantUsd: 1.5 + 0.075 + 7.5},
		{model: "gemini-flash-worker-agy", mode: "standard", wantKey: "gemini-4-hydrogen", wantUsd: 1.5 + 0.075 + 7.5},
		{model: "gemini-3.8-flash-tiered", mode: "active", wantKey: "", wantUsd: 0.75 + 0.075 + 3.75},
		{model: "gemini-3.6-flash", mode: "active", wantKey: "", wantUsd: 0.75 + 0.075 + 3.75},
		{model: "gemini-3.6-flash", mode: "standard", wantKey: "", wantUsd: 1.5 + 0.15 + 7.5},
	}
	for _, tc := range cases {
		ev := spi.UsageEvent{
			Model: tc.model, TimestampMs: tsDec19,
			InputTokens: tok, CacheReadTokens: tok, OutputTokens: tok,
		}
		gotKey := ResolvePricingKey(ev)
		if gotKey != tc.wantKey {
			t.Fatalf("ResolvePricingKey(%q)=%q, want %q", tc.model, gotKey, tc.wantKey)
		}
		gotCost, ok := usage.EstimateEventCostWithKey(ev, gotKey, rates, tc.mode)
		if !ok || math.Abs(gotCost-tc.wantUsd) > 1e-9 {
			t.Fatalf("model=%q mode=%q got=(%v, %v), want (%v, true)", tc.model, tc.mode, gotCost, ok, tc.wantUsd)
		}
	}

	// Conflicting major versions or standard versioned Flash models must not be aliased to Gemini 4.
	for _, m := range []string{"gemini-5-neon", "gemini-3.8-flash", "gemini-2.5-flash-lite"} {
		if k := ResolvePricingKey(spi.UsageEvent{Model: m}); k != "" {
			t.Fatalf("ResolvePricingKey(%q)=%q, want empty", m, k)
		}
	}
	if _, ok := usage.EstimateEventCostWithKey(spi.UsageEvent{Model: "gemini-5-neon", TimestampMs: tsDec19, InputTokens: tok}, "", rates, "standard"); ok {
		t.Fatal("gemini-5-neon must not silently match gemini-4-neon")
	}
}

func TestPricingStorePrefersNewerDefaultsAndCanonicalizesAliases(t *testing.T) {
	dir := t.TempDir()
	rec := pricingDiskRecord{
		Rates: []spi.PricingRate{
			{Model: "gemini-4-neon", Input: 2.0, Cache: 0.1, Output: 10.0, VerifiedAt: "2026-11-19"},
			{Model: "gemini-neon", Input: 2.5, Cache: 0.1, Output: 12.0, VerifiedAt: "2026-11-19"},
			{Model: "gemini-4-helium", Input: 1.6, Cache: 0.08, Output: 8.0, VerifiedAt: "2026-12-20"},
		},
		CheckedAt: "2026-12-20T00:00:00Z",
		Source:    agOfficialPricingURL,
		Status:    "live",
	}
	raw, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pricing_v1.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	store := NewPricingStore(dir)
	byModel := make(map[string]spi.PricingRate)
	for _, r := range store.Rates() {
		if _, dup := byModel[r.Model]; dup {
			t.Fatalf("duplicate model %q in merged rates", r.Model)
		}
		byModel[r.Model] = r
	}
	if _, bad := byModel["gemini-neon"]; bad {
		t.Fatal("alias gemini-neon should be canonicalized to gemini-4-neon")
	}
	if _, bad := byModel["gemini-4-helium"]; bad {
		t.Fatal("alias gemini-4-helium should be canonicalized to gemini-helium")
	}
	if neon := byModel["gemini-4-neon"]; neon.Input != 3.0 || neon.NextCacheWrite != 3.75 || neon.VerifiedAt != agPricingVerifiedAt {
		t.Fatalf("stale disk gemini-4-neon should yield to newer default: %+v", neon)
	}
	if hel := byModel["gemini-helium"]; hel.Input != 1.6 || hel.NextCacheWrite != 1.875 || hel.VerifiedAt != "2026-12-20" {
		t.Fatalf("newer disk gemini-4-helium should win and preserve NextCacheWrite: %+v", hel)
	}
}

func TestParseOfficialPricingSectionCanonicalizesAlias(t *testing.T) {
	sec := "## Gemini 4 Helium {:#gemini-4-helium}\n" +
		"<div id=\"gemini-4-helium\"></div>\n" +
		"{% tab title=\"Standard\" %}\n" +
		"* Input price\n  * $1.50\n---\n" +
		"* Output price\n  * $7.50\n---\n" +
		"* Context caching price\n  * $0.075\n{% /tab %}\n"
	rate, ok := parseOfficialPricingSection(sec, "2026-12-19")
	if !ok || rate.Model != "gemini-helium" || rate.Input != 1.5 || rate.Output != 7.5 || rate.Cache != 0.075 {
		t.Fatalf("unexpected parsed section: ok=%v rate=%+v", ok, rate)
	}
}
