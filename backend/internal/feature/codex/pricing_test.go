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
	"motehalo/backend/internal/feature/codex/proto"
)

func TestCodexAstraPricing(t *testing.T) {
	home := t.TempDir()
	rt, err := runtime.NewRuntimeWithHome(home, foundation.AppPaths{DataDir: home}, nil, nil, nil, nil, New())
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	dir := filepath.Join(home, ".codex", "sessions")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for i, input := range []int{93776, 272000, 272001} {
		ts := time.Now().UTC().Add(-time.Minute).Format(time.RFC3339)
		data := fmt.Sprintf(`{"type":"session_meta","timestamp":"%s","payload":{"id":"s%d","model":"gpt-6.3-astra"}}
{"type":"event_msg","timestamp":"%s","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":%d,"cached_input_tokens":93600,"output_tokens":199}}}}
`, ts, i, ts, input)
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("rollout-%d.jsonl", i)), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		page, err := rt.Usage.GetEvents(t.Context(), spi.UsageEventsQuery{Platform: PlatformID, Limit: 10})
		if err != nil || len(page.Items) != 3 {
			t.Fatalf("events: %d, %v", len(page.Items), err)
		}
		want := map[int64]float64{176: 0.046808, 178400: 1.4726, 178401: 2.941236}
		for _, ev := range page.Items {
			cost, ok := want[ev.InputTokens]
			if !ok || ev.CostUsd == nil || math.Abs(*ev.CostUsd-cost) > 1e-8 {
				t.Errorf("input %d: got %v want %f", ev.InputTokens, ev.CostUsd, cost)
			}
			delete(want, ev.InputTokens)
		}
	}
}

func TestCodexWeeklyEstimate(t *testing.T) {
	p := New()
	p.Calibrator = usage.NewQuotaCalibrator("")
	now := time.Now().UnixMilli()
	resetAt := now + 3*86400000
	cycStart := resetAt - proto.SevenDaysMs
	acc := spi.StoredAccount{
		ID: "test", Identity: "team@example.test",
		Payload: hostenv.MustMarshalJSON(Payload{PlanType: "team"}),
		Quota: hostenv.MustMarshalJSON(Quota{
			WeeklyPresent: true, WeeklyPercentage: 90, WeeklyResetAt: resetAt, UpdatedAt: now,
		}),
	}
	var events []spi.UsageEvent
	for i := range 10 {
		events = append(events, spi.UsageEvent{
			ID: fmt.Sprintf("ev-%d", i), AccountEmail: acc.Identity,
			TimestampMs: cycStart + int64(i+1)*60_000, Model: "gpt-6.3-astra", OutputTokens: 50000, Status: "success",
		})
	}
	summary := func(n int) spi.AccountUsageSummary {
		return p.BuildAccountUsageSummary(t.Context(), acc, events[:n], p.PricingRates(), "standard", now)
	}
	// 单次极低样本不强行用 $2 / 10% = $20 冒充周额
	if s := summary(1); s.MetricMode != "usd_spent_only" || s.EstimatedGapCostUsd != 0 {
		t.Errorf("single-request cold start should stay honest usd_spent_only: %+v", s)
	}
	if s := summary(10); s.PredictionSource != "calibrated" || s.PredictedWeeklyUsd < 190 || s.PredictedWeeklyUsd > 220 || s.ObservedCostUsd != 20 {
		t.Errorf("weekly %v (%s), observed %v", s.PredictedWeeklyUsd, s.PredictionSource, s.ObservedCostUsd)
	}
	for i := range events {
		events[i].OutputTokens *= 2
	}
	if s := summary(10); s.PredictionSource != "calibrated" || s.PredictedWeeklyUsd < 350 || s.ObservedCostUsd != 40 {
		t.Errorf("weekly estimate did not follow increased local usage: %v", s.PredictedWeeklyUsd)
	}
}

func TestCodexMissingCatalogModelsPriced(t *testing.T) {
	p := New()
	rates := p.PricingRates()
	now := time.Now().UnixMilli()
	const tok = 1_000_000
	for _, tc := range []struct {
		model string
		want  float64
	}{
		{model: "gpt-6.1-sol", want: 2.0 + 0.10 + 10.0},
		{model: "gpt-6-sol", want: 2.0 + 0.20 + 10.0},
		{model: "gpt-5.6-luna", want: 0.20 + 0.02 + 1.20},
	} {
		ev := spi.UsageEvent{Model: tc.model, TimestampMs: now, InputTokens: tok, CacheReadTokens: tok, OutputTokens: tok}
		got, ok := usage.EstimateEventCost(ev, rates, "standard")
		if !ok || math.Abs(got-tc.want) > 1e-9 {
			t.Fatalf("model=%q got=(%v, %v), want (%v, true)", tc.model, got, ok, tc.want)
		}
	}
}
