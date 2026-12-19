package usage

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"motehalo/backend/internal/ai/spi"
)

func TestEventIndexBinarySearchEquivalence(t *testing.T) {
	rates := DefaultStandardLLMRates()
	matcher := NewRateMatcher(rates)
	baseMs := int64(1765000000000)
	events := make([]spi.UsageEvent, 0, 500)
	for i := 0; i < 500; i++ {
		email := fmt.Sprintf("u%02d@example.com", i%10)
		if i%17 == 0 {
			email = ""
		}
		model := "claude-opus-4-6"
		if i%3 == 0 {
			model = "gpt-5.3-codex"
		}
		events = append(events, spi.UsageEvent{
			ID:              fmt.Sprintf("ev-%04d", i),
			TimestampMs:     baseMs - int64(i)*60_000,
			AccountEmail:    email,
			Model:           model,
			Status:          "success",
			InputTokens:     1200 + int64(i),
			CacheReadTokens: 8000,
			OutputTokens:    350,
		})
	}
	idx := BuildEventIndex(events)
	afterMs := baseMs - 180*60_000
	endMs := baseMs - 20*60_000

	for u := 0; u < 10; u++ {
		key := fmt.Sprintf("u%02d@example.com", u)
		c1, tok1, r1, u1 := SumEventsWindow(events, func(ev spi.UsageEvent) bool {
			return strings.EqualFold(ev.AccountEmail, key)
		}, nil, afterMs, endMs, rates, "standard")
		c2, tok2, r2, u2 := SumEventsWindowDESC(idx.ByAccountDESC[key], nil, nil, afterMs, endMs, matcher, "standard")
		if math.Abs(c1-c2) > 1e-9 || tok1 != tok2 || r1 != r2 || u1 != u2 {
			t.Fatalf("mismatch for %s: linear=(%.6f,%d,%d,%d) desc=(%.6f,%d,%d,%d)", key, c1, tok1, r1, u1, c2, tok2, r2, u2)
		}
	}
	h1 := HasUnattributedEventsWindow(events, nil, afterMs, endMs)
	h2 := HasUnattributedEventsWindowDESC(idx.UnattributedDESC, nil, afterMs, endMs)
	if h1 != h2 {
		t.Fatalf("HasUnattributed mismatch: linear=%v desc=%v", h1, h2)
	}
}

func TestAnnotateCacheAnomaliesCompactionO1(t *testing.T) {
	base := int64(1765000000000)
	events := []spi.UsageEvent{
		{ID: "1", ConversationID: "c1", Model: "claude-opus-4-6", TimestampMs: base, InputTokens: 1000, CacheReadTokens: 15000, Status: "success"},
		{ID: "2", ConversationID: "c1", Model: "claude-opus-4-6", TimestampMs: base + 10_000, Kind: "compaction", Status: "success"},
		{ID: "3", ConversationID: "c1", Model: "claude-opus-4-6", TimestampMs: base + 20_000, InputTokens: 16000, CacheReadTokens: 0, Status: "success"},
		{ID: "4", ConversationID: "c2", Model: "claude-opus-4-6", TimestampMs: base, InputTokens: 1000, CacheReadTokens: 15000, Status: "success"},
		{ID: "5", ConversationID: "c2", Model: "claude-opus-4-6", TimestampMs: base + 20_000, InputTokens: 16000, CacheReadTokens: 0, Status: "success"},
	}
	anom := AnnotateCacheAnomalies(events)
	if _, bad := anom["3"]; bad {
		t.Fatalf("expected compaction to clear c1 history without flagging event 3")
	}
	if a, ok := anom["5"]; !ok || a.Kind != "cleared" {
		t.Fatalf("expected c2 event 5 to still be flagged as cleared, got %+v", anom)
	}
}

func BenchmarkLiveQuotaSumWindowDESC_25Acc_20kEvents(b *testing.B) {
	rates := DefaultStandardLLMRates()
	matcher := NewRateMatcher(rates)
	baseMs := int64(1765000000000)
	events := make([]spi.UsageEvent, 20000)
	for i := range events {
		events[i] = spi.UsageEvent{
			ID:              fmt.Sprintf("e-%05d", i),
			TimestampMs:     baseMs - int64(i)*60_000,
			AccountEmail:    fmt.Sprintf("acc-%02d@example.com", i%25),
			Model:           "claude-opus-4-6",
			Status:          "success",
			InputTokens:     2000,
			CacheReadTokens: 15000,
			OutputTokens:    500,
		}
	}
	idx := BuildEventIndex(events)
	afterMs := baseMs - 5*3600*1000
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for a := 0; a < 25; a++ {
			k := fmt.Sprintf("acc-%02d@example.com", a)
			SumEventsWindowDESC(idx.ByAccountDESC[k], nil, nil, afterMs, baseMs, matcher, "standard")
		}
	}
}
