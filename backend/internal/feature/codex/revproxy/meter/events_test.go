package meter

import (
	"testing"
	"time"

	"motehalo/backend/internal/ai/spi"
)

func TestMergeEventsPairsEachRolloutOnce(t *testing.T) {
	log := NewLog(t.TempDir())
	defer log.Close()
	now := time.Now().Add(-2 * time.Second).UnixMilli()
	rec := RequestLogRecord{ID: "r1", AccountID: "a", AccountLabel: "A@example.com", Model: "gpt-5.3-codex", TimestampMs: now,
		InputTokens: 125, CachedTokens: 50, OutputTokens: 20, Outcome: "ok"}
	second := rec
	second.ID = "r2"
	second.TimestampMs += 500
	if changed, err := log.Merge([]RequestLogRecord{rec, second}, true); err != nil || !changed {
		t.Fatal(changed, err)
	}
	local := spi.UsageEvent{ID: "local", ConversationID: "session", Model: rec.Model, TimestampMs: now + 100, InputTokens: 75, CacheReadTokens: 50, OutputTokens: 20}
	rows := log.MergeEvents([]spi.UsageEvent{local}, nil)
	if len(rows) != 2 || rows[1].ID != "local" || rows[1].AccountEmail != "a@example.com" || rows[0].InputTokens != 75 || rows[0].CacheReadTokens != 50 {
		t.Fatalf("wrong attribution or double count: %+v", rows)
	}
	rows = log.MergeEvents([]spi.UsageEvent{local}, map[string]string{"session": "manual@example.com"})
	if len(rows) != 2 || rows[1].AccountEmail != "" {
		t.Fatal("manual attribution overwritten")
	}
	if err := log.Clear(); err != nil {
		t.Fatal(err)
	}
	if changed, err := log.Merge([]RequestLogRecord{rec}, true); changed || err != nil {
		t.Fatal("late sample restored after clear")
	}
}
