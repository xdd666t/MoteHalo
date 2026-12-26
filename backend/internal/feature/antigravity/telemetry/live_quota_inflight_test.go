package telemetry

import (
	"testing"

	"motehalo/backend/internal/ai/spi"
)

func TestCountInflightAtExactBoundaries(t *testing.T) {
	dur := func(v float64) *float64 { return &v }
	events := []spi.UsageEvent{
		{TimestampMs: 1000, DurationMs: dur(500.0), Model: "gemini-2.5-pro"},    // [1000, 1500]
		{TimestampMs: 1000, DurationMs: dur(499.2), Model: "gemini-2.5-pro"},    // [1000, 1500] (ceil)
		{TimestampMs: 1501, DurationMs: dur(200.0), Model: "gemini-2.5-pro"},    // starts after anchor
		{TimestampMs: 800, DurationMs: dur(199.0), Model: "gemini-2.5-pro"},     // ends at 999 < 1000
		{TimestampMs: 1000, DurationMs: nil, Model: "gemini-2.5-pro"},           // nil duration
		{TimestampMs: 1000, DurationMs: dur(0), Model: "gemini-2.5-pro"},        // zero duration
		{TimestampMs: 1000, DurationMs: dur(900.0), Model: "claude-sonnet-4-5"}, // different pool
	}

	if got := countInflightAt(events, "gemini", 1000); got != 2 {
		t.Fatalf("at start=1000 expected 2 inflight, got %d", got)
	}
	if got := countInflightAt(events, "gemini", 1500); got != 2 {
		t.Fatalf("at end=1500 expected 2 inflight (inclusive ceil boundary), got %d", got)
	}
	if got := countInflightAt(events, "gemini", 1501); got != 1 {
		t.Fatalf("at 1501 expected only event starting at 1501, got %d", got)
	}
	if got := countInflightAt(events, "gemini", 999); got != 1 {
		t.Fatalf("at 999 expected only [800,999], got %d", got)
	}
	if got := countInflightAt(events, "gemini", 0); got != 0 {
		t.Fatalf("zero anchor must return 0, got %d", got)
	}
}
