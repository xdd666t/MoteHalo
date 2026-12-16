package hostenv

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func TestWaitForSQLiteReadySucceedsOnUnlockedDB(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "state.vscdb")
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(dbPath))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if _, err = db.Exec("CREATE TABLE ItemTable (key TEXT UNIQUE, value BLOB)"); err != nil {
		t.Fatalf("create table: %v", err)
	}
	_ = db.Close()

	if err = WaitForSQLiteReady(context.Background(), dbPath, time.Second); err != nil {
		t.Fatalf("expected unlocked sqlite ready, got %v", err)
	}
}

func TestRepairChromiumCleanExitFlagOnlyMutatesCrashedPreferences(t *testing.T) {
	dir := t.TempDir()
	pref := filepath.Join(dir, "Preferences")

	// 1. 正常退出态：不应改写文件
	normalRaw := []byte(`{"profile":{"exit_type":"Normal","exited_cleanly":true,"name":"Default"}}`)
	if err := os.WriteFile(pref, normalRaw, 0o600); err != nil {
		t.Fatal(err)
	}
	if RepairChromiumCleanExitFlag(dir) {
		t.Fatalf("expected normal Preferences to stay untouched")
	}

	// 2. 崩溃态：应无损修复 exit_type 与 exited_cleanly 且保留其他字段
	crashedRaw := []byte(`{"profile":{"exit_type":"Crashed","exited_cleanly":false,"name":"Default"},"custom":42}`)
	if err := os.WriteFile(pref, crashedRaw, 0o600); err != nil {
		t.Fatal(err)
	}
	if !RepairChromiumCleanExitFlag(dir) {
		t.Fatalf("expected crashed Preferences to be repaired")
	}
	gotRaw, err := os.ReadFile(pref)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err = json.Unmarshal(gotRaw, &doc); err != nil {
		t.Fatal(err)
	}
	prof := doc["profile"].(map[string]any)
	if prof["exit_type"] != "Normal" || prof["exited_cleanly"] != true || prof["name"] != "Default" {
		t.Fatalf("unexpected repaired profile: %+v", prof)
	}
	if doc["custom"].(float64) != 42 {
		t.Fatalf("expected custom key preserved, got %+v", doc["custom"])
	}
}
