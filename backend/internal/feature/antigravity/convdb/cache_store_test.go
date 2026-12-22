package convdb

import (
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"fmt"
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

func TestIncrementalIngestHydratesTimingsPendingCompactionSortingAndCLIScope(t *testing.T) {
	home := t.TempDir()
	cacheDir := t.TempDir()
	cliConvDir := filepath.Join(home, ".gemini", "antigravity-cli", "conversations")
	if err := os.MkdirAll(cliConvDir, 0o700); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(cliConvDir, "conv-cli-inc.db")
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

	// 1. 构造含真实历史 Created 时间戳的步骤 0 与初始 0-token gen 0（位于 antigravity-cli 目录下）
	realSec := int64(1_795_000_000)
	step0Meta := appendProtoBytes(nil, 1, encodeProtoTimestamp(realSec))
	if _, err := db.Exec(`INSERT INTO steps (idx, step_type, status, metadata, step_payload) VALUES (0, 15, 3, ?, NULL)`, step0Meta); err != nil {
		t.Fatal(err)
	}
	buildGen := func(inTok, outTok uint64) []byte {
		var u []byte
		if inTok > 0 {
			u = appendProtoVarint(u, 2, inTok)
		}
		if outTok > 0 {
			u = appendProtoVarint(u, 3, outTok)
		}
		reqEntry := append(appendProtoBytes(nil, 1, []byte("request_id")), appendProtoBytes(nil, 2, []byte("req-cli-0"))...)
		chat := appendProtoBytes(nil, 21, []byte("Gemini Neon (High)"))
		chat = appendProtoBytes(chat, 4, u)
		chat = appendProtoBytes(chat, 20, reqEntry)
		gen := appendProtoBytes(nil, 1, chat)
		return appendProtoVarint(gen, 2, 0)
	}
	if _, err := db.Exec(`INSERT INTO gen_metadata (idx, data) VALUES (0, ?)`, buildGen(0, 0)); err != nil {
		t.Fatal(err)
	}

	scanner := NewScanner(home, cacheDir, true)
	defer scanner.CloseAllROConns()

	// 冷基线读取：CLI 目录应自动打标 SourceScope="cli"，并水合 step 0 的真实时间戳
	evs1, _, _, _ := scanner.IngestChangedPaths([]string{dbPath}, (realSec+3600)*1000)
	if len(evs1) != 1 || evs1[0].TimestampMs != realSec*1000 || evs1[0].SourceScope != "cli" {
		t.Fatalf("expected baseline CLI event with real step timestamp and cli scope, got %+v", evs1)
	}

	// 2. 原地补写 gen 0 token（无新 step 行）：增量读必须沿用 step 0 真实历史时间戳而非 time.Now()
	if _, err := db.Exec(`UPDATE gen_metadata SET data = ? WHERE idx = 0`, buildGen(8000, 900)); err != nil {
		t.Fatal(err)
	}
	evs2, _, _, _ := scanner.IngestChangedPaths([]string{dbPath}, (realSec+7200)*1000)
	if len(evs2) != 1 || evs2[0].InputTokens != 8000 || evs2[0].TimestampMs != realSec*1000 || evs2[0].SourceScope != "cli" {
		t.Fatalf("incremental update lost real step timestamp or cli scope: %+v", evs2)
	}

	// 3. 插入运行中（status=2，尚无用量）的 step_type=23 compaction 行 -> 稍后更新为 status=3 并补齐用量
	cpStartMeta := appendProtoBytes(nil, 1, encodeProtoTimestamp(realSec+60))
	if _, err := db.Exec(`INSERT INTO steps (idx, step_type, status, metadata, step_payload) VALUES (1, 23, 2, ?, ?)`, cpStartMeta, []byte("compact")); err != nil {
		t.Fatal(err)
	}
	evsRunning, activeNow, _, _ := scanner.IngestChangedPaths([]string{dbPath}, (realSec+7210)*1000)
	if len(evsRunning) != 0 || !activeNow {
		t.Fatalf("expected running compaction step to wait for completion (active=true, 0 events), got active=%v evs=%+v", activeNow, evsRunning)
	}
	cpUsage := appendProtoVarint(nil, 2, 42000)
	cpUsage = appendProtoVarint(cpUsage, 3, 1500)
	cpUsage = appendProtoBytes(cpUsage, 7, []byte("req-pending-cp"))
	cpDoneMeta := appendProtoBytes(nil, 1, encodeProtoTimestamp(realSec+60))
	cpDoneMeta = appendProtoBytes(cpDoneMeta, 8, encodeProtoTimestamp(realSec+70))
	cpDoneMeta = appendProtoBytes(cpDoneMeta, 9, cpUsage)
	if _, err := db.Exec(`UPDATE steps SET status = 3, metadata = ? WHERE idx = 1`, cpDoneMeta); err != nil {
		t.Fatal(err)
	}
	evsDone, _, _, _ := scanner.IngestChangedPaths([]string{dbPath}, (realSec+7220)*1000)
	if len(evsDone) != 1 || evsDone[0].ID != "req-pending-cp" || evsDone[0].InputTokens != 42000 || evsDone[0].SourceScope != "cli" {
		t.Fatalf("expected completed pending compaction step extracted on next poll, got %+v", evsDone)
	}

	// 4. mergeNewEventsDESC：同 ID 事件从 >64 位置跳到最新时间戳时，不得产生重复 ID 且必须严格降序
	existing := make([]spi.UsageEvent, 80)
	for i := range existing {
		existing[i] = spi.UsageEvent{ID: fmt.Sprintf("ev-%03d", i), TimestampMs: int64(10000 - i*10)}
	}
	moved := spi.UsageEvent{ID: "ev-075", TimestampMs: 10500, InputTokens: 999}
	merged := mergeNewEventsDESC(existing, []spi.UsageEvent{moved})
	if len(merged) != 80 || merged[0].ID != "ev-075" || merged[0].InputTokens != 999 {
		t.Fatalf("expected ev-075 moved to index 0 without duplication (len=80), got len=%d first=%+v", len(merged), merged[0])
	}
	seenIDs := make(map[string]bool, len(merged))
	for i, ev := range merged {
		if seenIDs[ev.ID] {
			t.Fatalf("duplicate event ID %s after mergeNewEventsDESC", ev.ID)
		}
		seenIDs[ev.ID] = true
		if i > 0 && merged[i-1].TimestampMs < ev.TimestampMs {
			t.Fatalf("mergeNewEventsDESC broke DESC order at index %d: %d < %d", i, merged[i-1].TimestampMs, ev.TimestampMs)
		}
	}
}
