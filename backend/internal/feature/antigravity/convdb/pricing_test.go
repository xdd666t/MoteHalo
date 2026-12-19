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
