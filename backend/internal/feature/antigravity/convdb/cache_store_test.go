package convdb

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"motehalo/backend/internal/ai/spi"
)

func TestConvCacheStoreLegacyMigrationAndIncrementalDelta(t *testing.T) {
	dir := t.TempDir()
	nowMs := int64(1_800_000_000_000)

	legacyCache := map[string]any{
		"files": map[string]FileEntry{
			"conv-a": {
				Stamp: "123456:4096",
				Events: []spi.UsageEvent{
					{ID: "ev-a1", ConversationID: "conv-a", TimestampMs: nowMs - 1000, Model: "claude-sonnet-4-6", InputTokens: 100, OutputTokens: 50, Status: "success"},
				},
			},
		},
	}
	legacyArchive := []spi.UsageEvent{
		{ID: "ev-arch-1", ConversationID: "conv-deleted", TimestampMs: nowMs - 2000, Model: "gemini-2.5-pro", InputTokens: 200, OutputTokens: 80, Status: "success"},
	}
	rawC, _ := json.Marshal(legacyCache)
	rawA, _ := json.Marshal(legacyArchive)
	legacyCachePath := filepath.Join(dir, LegacyFileCacheJSON)
	legacyArchivePath := filepath.Join(dir, LegacyArchiveJSON)
	if err := os.WriteFile(legacyCachePath, rawC, 0o600); err != nil {
		t.Fatalf("write legacy cache: %v", err)
	}
	if err := os.WriteFile(legacyArchivePath, rawA, 0o600); err != nil {
		t.Fatalf("write legacy archive: %v", err)
	}

	store := NewCacheStore(dir)
	files, arch := store.LoadAll()
	if len(files) != 1 || len(files["conv-a"].Events) != 1 {
		t.Fatalf("expected migrated conv-a file cache, got %+v", files)
	}
	if len(arch["conv-deleted"]) != 1 || arch["conv-deleted"][0].ID != "ev-arch-1" {
		t.Fatalf("expected migrated archive event, got %+v", arch)
	}
	if _, err := os.Stat(legacyCachePath); !os.IsNotExist(err) {
		t.Fatalf("expected legacy cache JSON removed after migration")
	}
	if _, err := os.Stat(legacyArchivePath); !os.IsNotExist(err) {
		t.Fatalf("expected legacy archive JSON removed after migration")
	}

	store.SaveDelta(CacheDelta{
		Upserts: map[string]FileEntry{
			"conv-b": {
				Stamp:  "999999:8192",
				Events: []spi.UsageEvent{{ID: "ev-b1", ConversationID: "conv-b", TimestampMs: nowMs, Model: "claude-opus-4-6", InputTokens: 300, OutputTokens: 100, Status: "success"}},
			},
		},
		DeletedKeys: []string{"conv-a"},
		ArchiveUpserts: map[string][]spi.UsageEvent{
			"conv-b": {{ID: "ev-b1", ConversationID: "conv-b", TimestampMs: nowMs, Model: "claude-opus-4-6", InputTokens: 300, OutputTokens: 100, Status: "success"}},
		},
		ArchivePruneMin: nowMs - 86_400_000,
	})

	files2, arch2 := NewCacheStore(dir).LoadAll()
	if len(files2) != 1 || files2["conv-b"].Stamp != "999999:8192" {
		t.Fatalf("expected only conv-b after delta, got %+v", files2)
	}
	if len(arch2["conv-deleted"]) != 1 || len(arch2["conv-b"]) != 1 {
		t.Fatalf("expected both archive convs preserved, got %+v", arch2)
	}
}
