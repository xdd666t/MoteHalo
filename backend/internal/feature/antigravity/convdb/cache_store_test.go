package convdb

import (
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"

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

func appendProtoVarint(dst []byte, fieldNum int, val uint64) []byte {
	dst = binary.AppendUvarint(dst, uint64(fieldNum<<3))
	return binary.AppendUvarint(dst, val)
}

func appendProtoBytes(dst []byte, fieldNum int, payload []byte) []byte {
	dst = binary.AppendUvarint(dst, uint64(fieldNum<<3|2))
	dst = binary.AppendUvarint(dst, uint64(len(payload)))
	return append(dst, payload...)
}

func encodeProtoTimestamp(sec int64) []byte {
	return appendProtoVarint(nil, 1, uint64(sec))
}

func TestIncrementalIngestCapturesCheckpointCompactionSteps(t *testing.T) {
	home := t.TempDir()
	cacheDir := t.TempDir()
	convDir := filepath.Join(home, ".gemini", "antigravity", "conversations")
	if err := os.MkdirAll(convDir, 0o700); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(convDir, "conv-inc-cp.db")
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(dbPath))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`
		CREATE TABLE steps (idx INTEGER PRIMARY KEY, step_type INTEGER, status INTEGER, metadata BLOB, step_payload BLOB);
		CREATE TABLE gen_metadata (idx INTEGER PRIMARY KEY, data BLOB);
	`); err != nil {
		t.Fatal(err)
	}

	baseSec := int64(1_800_000_000)
	step1Meta := appendProtoBytes(nil, 1, encodeProtoTimestamp(baseSec))
	if _, err := db.Exec(`INSERT INTO steps (idx, step_type, status, metadata, step_payload) VALUES (1, 15, 3, ?, NULL)`, step1Meta); err != nil {
		t.Fatal(err)
	}
	usage1 := appendProtoVarint(nil, 2, 1000)
	usage1 = appendProtoVarint(usage1, 3, 200)
	chat1 := appendProtoBytes(nil, 4, usage1)
	chat1 = appendProtoBytes(chat1, 21, []byte("Gemini Neon (High)"))
	gen1 := appendProtoBytes(nil, 1, chat1)
	gen1 = appendProtoVarint(gen1, 2, 1)
	if _, err := db.Exec(`INSERT INTO gen_metadata (idx, data) VALUES (0, ?)`, gen1); err != nil {
		t.Fatal(err)
	}

	scanner := NewScanner(home, cacheDir, true)
	defer scanner.CloseAllROConns()

	// 1. 首次冷基线摄取：读取 gen_metadata
	evs1, _, _, _ := scanner.IngestChangedPaths([]string{dbPath}, (baseSec+5)*1000)
	if len(evs1) != 1 || evs1[0].Model != "Gemini Neon (High)" {
		t.Fatalf("expected 1 baseline gen event, got %+v", evs1)
	}

	// 2. 增量追加 step_type=23 的 compaction checkpoint（无新 gen_metadata 行）
	cpUsage := appendProtoVarint(nil, 2, 50000)
	cpUsage = appendProtoVarint(cpUsage, 3, 1200)
	cpUsage = appendProtoVarint(cpUsage, 5, 100000)
	cpUsage = appendProtoBytes(cpUsage, 7, []byte("req-compaction-1"))
	cpMeta := appendProtoBytes(nil, 1, encodeProtoTimestamp(baseSec+30))
	cpMeta = appendProtoBytes(cpMeta, 8, encodeProtoTimestamp(baseSec+35))
	cpMeta = appendProtoBytes(cpMeta, 9, cpUsage)
	if _, err := db.Exec(`INSERT INTO steps (idx, step_type, status, metadata, step_payload) VALUES (2, 23, 3, ?, ?)`, cpMeta, []byte("compact")); err != nil {
		t.Fatal(err)
	}

	evs2, _, _, _ := scanner.IngestChangedPaths([]string{dbPath}, (baseSec+40)*1000)
	if len(evs2) != 1 || evs2[0].Kind != "compaction" || evs2[0].InputTokens != 50000 || evs2[0].Model != "Gemini Neon (High)" {
		t.Fatalf("expected incremental compaction step captured with preceding model, got %+v", evs2)
	}
}
