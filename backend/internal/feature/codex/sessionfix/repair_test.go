package sessionfix

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"motehalo/backend/internal/feature/codex/proto"
)

func seedHardenedFixture(t *testing.T, home string) (string, string, string) {
	t.Helper()
	sessionsDir := filepath.Join(home, "sessions", "2026", "12", "17")
	if err := os.MkdirAll(sessionsDir, 0o700); err != nil {
		t.Fatalf("mkdir sessions: %v", err)
	}
	rolloutPath := filepath.Join(sessionsDir, "rollout-2026-12-17T01-00-00-t1.jsonl")
	line0 := `{"timestamp":"2026-12-17T01:00:00Z","ordinal":0,"type":"session_meta","payload":{"id":"t1","cwd":"D:\\repo","model_provider":"motehalo_custom"}}`
	line1 := `{"timestamp":"2026-12-17T01:00:01Z","ordinal":1,"type":"response_item","payload":{"type":"reasoning","encrypted_content":"abc123"}}`
	if err := os.WriteFile(rolloutPath, []byte(line0+"\n"+line1+"\n"), 0o600); err != nil {
		t.Fatalf("write rollout: %v", err)
	}
	fixedMod := time.Date(2026, 12, 17, 1, 2, 3, 0, time.UTC)
	_ = os.Chtimes(rolloutPath, fixedMod, fixedMod)

	// 使用 Windows \\?\ 前缀测试路径规范化
	storedRolloutPath := `\\?\` + rolloutPath
	stateDB := filepath.Join(home, "state_5.sqlite")
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(stateDB))
	if err != nil {
		t.Fatalf("open state_5.sqlite: %v", err)
	}
	_, err = db.Exec(`
		CREATE TABLE threads (
			id TEXT PRIMARY KEY,
			model_provider TEXT,
			rollout_path TEXT,
			source TEXT,
			thread_source TEXT
		);
		INSERT INTO threads VALUES
			('t1', 'motehalo_custom', ?, 'vscode', 'user'),
			('t2', 'openai', '', 'vscode', 'user'),
			('sub1', 'motehalo_custom', '', '{"subagent":{"thread_spawn":true}}', 'subagent');
	`, storedRolloutPath)
	_ = db.Close()
	if err != nil {
		t.Fatalf("seed threads: %v", err)
	}

	if err := os.MkdirAll(filepath.Join(home, "sqlite"), 0o700); err != nil {
		t.Fatalf("mkdir sqlite: %v", err)
	}
	catalogDB := filepath.Join(home, "sqlite", "codex.db")
	cdb, err := sql.Open("sqlite", "file:"+filepath.ToSlash(catalogDB))
	if err != nil {
		t.Fatalf("open codex.db: %v", err)
	}
	_, err = cdb.Exec(`
		CREATE TABLE local_thread_catalog_hosts (host_id TEXT PRIMARY KEY, host_kind TEXT);
		INSERT INTO local_thread_catalog_hosts VALUES ('local', 'local'), ('chatgpt:acc1', 'chatgpt'), ('ssh:prod', 'ssh');
		CREATE TABLE local_thread_catalog (host_id TEXT, thread_id TEXT, model_provider TEXT, missing_candidate INTEGER DEFAULT 0);
		CREATE TABLE local_thread_catalog_metadata (id INTEGER PRIMARY KEY, catalog_revision INTEGER DEFAULT 0);
		INSERT INTO local_thread_catalog VALUES
			('local', 't1', 'motehalo_custom', 1),
			('local', 't2', 'openai', 0),
			('chatgpt:acc1', 'r1', NULL, 0),
			('ssh:prod', 's1', 'motehalo_custom', 0);
	`)
	_ = cdb.Close()
	if err != nil {
		t.Fatalf("seed catalog: %v", err)
	}
	return stateDB, catalogDB, rolloutPath
}

func TestRepairMoteHaloCustomToOpenAIExactLengthInPlaceAndScopedCatalog(t *testing.T) {
	home := t.TempDir()
	backupRoot := filepath.Join(t.TempDir(), "backups")
	stateDB, catalogDB, rolloutPath := seedHardenedFixture(t, home)
	origBytes, _ := os.ReadFile(rolloutPath)
	origStat, _ := os.Stat(rolloutPath)

	// 1. DryRun 预览：仅计入用户线程（跳过 subagent），仅计入 local host（跳过 ssh:prod），并检测 encrypted_content
	preview, err := Repair(context.Background(), home, Options{DryRun: true, BackupRoot: backupRoot})
	if err != nil {
		t.Fatalf("dry-run: %v", err)
	}
	if preview.MismatchedThreads != 1 || preview.MismatchedCatalog != 1 || preview.MismatchedRollouts != 1 {
		t.Fatalf("unexpected preview: %+v", preview)
	}
	if preview.EncryptedContentCount != 1 || !strings.Contains(preview.EncryptedContentWarning, "encrypted_content") {
		t.Fatalf("expected encrypted_content warning, got: %+v", preview)
	}

	// 2. 执行修复：等长原位修改 rollout，总字节数与 mtime 100% 不变，ordinal 保持 0/1
	applied, err := Repair(context.Background(), home, Options{DryRun: false, BackupRoot: backupRoot})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if applied.UpdatedThreads != 1 || applied.UpdatedCatalog != 1 || applied.UpdatedRollouts != 1 || applied.BackupDir == "" {
		t.Fatalf("unexpected apply: %+v", applied)
	}

	afterBytes, _ := os.ReadFile(rolloutPath)
	afterStat, _ := os.Stat(rolloutPath)
	if len(afterBytes) != len(origBytes) {
		t.Fatalf("expected identical byte length %d, got %d", len(origBytes), len(afterBytes))
	}
	if !afterStat.ModTime().Equal(origStat.ModTime()) {
		t.Fatalf("expected mtime preserved %v, got %v", origStat.ModTime(), afterStat.ModTime())
	}
	lines := strings.Split(strings.TrimSuffix(string(afterBytes), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 lines, got %d", len(lines))
	}
	var l0 rolloutLineMeta
	if err := json.Unmarshal([]byte(lines[0]), &l0); err != nil {
		t.Fatalf("patched line0 invalid JSON: %v", err)
	}
	if got, _ := l0.Payload["model_provider"].(string); got != proto.DefaultModelProviderID {
		t.Fatalf("expected patched model_provider=openai, got %q", got)
	}
	if l0.Ordinal == nil || *l0.Ordinal != 0 {
		t.Fatalf("expected ordinal 0 preserved, got %v", l0.Ordinal)
	}

	// 校验 subagent 行未被改动
	db, _ := sql.Open("sqlite", "file:"+filepath.ToSlash(stateDB)+"?mode=ro")
	defer func() { _ = db.Close() }()
	var subProv string
	_ = db.QueryRow("SELECT model_provider FROM threads WHERE id = 'sub1'").Scan(&subProv)
	if subProv != "motehalo_custom" {
		t.Fatalf("expected subagent thread untouched, got %q", subProv)
	}

	// 校验 ssh:prod 远程 host 未被改动，且 local_thread_catalog_metadata 空表自动插入 revision=1
	cdb, _ := sql.Open("sqlite", "file:"+filepath.ToSlash(catalogDB)+"?mode=ro")
	defer func() { _ = cdb.Close() }()
	var sshProv string
	var rev int
	_ = cdb.QueryRow("SELECT model_provider FROM local_thread_catalog WHERE host_id = 'ssh:prod'").Scan(&sshProv)
	_ = cdb.QueryRow("SELECT catalog_revision FROM local_thread_catalog_metadata WHERE id = 1").Scan(&rev)
	if sshProv != "motehalo_custom" {
		t.Fatalf("expected ssh remote host untouched, got %q", sshProv)
	}
	if rev != 1 {
		t.Fatalf("expected catalog_revision inserted as 1, got %d", rev)
	}
}

func TestRepairOpenAIToMoteHaloCustomLeavesRolloutUntouched(t *testing.T) {
	home := t.TempDir()
	sessionsDir := filepath.Join(home, "sessions")
	_ = os.MkdirAll(sessionsDir, 0o700)
	rolloutPath := filepath.Join(sessionsDir, "rollout-openai.jsonl")
	orig := `{"timestamp":"2026-12-17T01:00:00Z","ordinal":0,"type":"session_meta","payload":{"id":"t1","model_provider":"openai"}}` + "\n"
	_ = os.WriteFile(rolloutPath, []byte(orig), 0o600)

	stateDB := filepath.Join(home, "state_5.sqlite")
	db, _ := sql.Open("sqlite", "file:"+filepath.ToSlash(stateDB))
	_, _ = db.Exec(`CREATE TABLE threads (id TEXT PRIMARY KEY, model_provider TEXT, rollout_path TEXT); INSERT INTO threads VALUES ('t1', 'openai', ?);`, rolloutPath)
	_ = db.Close()

	res, err := Repair(context.Background(), home, Options{TargetProvider: proto.MoteHaloCustomProviderID})
	if err != nil {
		t.Fatalf("repair openai->motehalo_custom: %v", err)
	}
	if res.UpdatedThreads != 1 || res.UpdatedRollouts != 0 {
		t.Fatalf("expected SQLite-only update with 0 rollout writes, got %+v", res)
	}
	after, _ := os.ReadFile(rolloutPath)
	if string(after) != orig {
		t.Fatalf("openai rollout must not be touched")
	}
}

func TestRepairShortProviderAppendsMonotonicOrdinal(t *testing.T) {
	home := t.TempDir()
	sessionsDir := filepath.Join(home, "sessions")
	_ = os.MkdirAll(sessionsDir, 0o700)
	rolloutPath := filepath.Join(sessionsDir, "rollout-crs.jsonl")
	orig := "{\"ordinal\":0,\"type\":\"session_meta\",\"payload\":{\"id\":\"t1\",\"model_provider\":\"crs\"}}\n{\"ordinal\":1,\"type\":\"event_msg\",\"payload\":{}}\n"
	_ = os.WriteFile(rolloutPath, []byte(orig), 0o600)

	stateDB := filepath.Join(home, "state_5.sqlite")
	db, _ := sql.Open("sqlite", "file:"+filepath.ToSlash(stateDB))
	_, _ = db.Exec(`CREATE TABLE threads (id TEXT PRIMARY KEY, model_provider TEXT, rollout_path TEXT); INSERT INTO threads VALUES ('t1', 'crs', ?);`, rolloutPath)
	_ = db.Close()

	res, err := Repair(context.Background(), home, Options{TargetProvider: proto.DefaultModelProviderID})
	if err != nil {
		t.Fatalf("repair crs->openai: %v", err)
	}
	if res.UpdatedRollouts != 1 || res.UpdatedThreads != 1 {
		t.Fatalf("unexpected result: %+v", res)
	}
	after, _ := os.ReadFile(rolloutPath)
	lines := strings.Split(strings.TrimSuffix(string(after), "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 lines after append fallback, got %d", len(lines))
	}
	var tail rolloutLineMeta
	if err := json.Unmarshal([]byte(lines[2]), &tail); err != nil {
		t.Fatalf("parse appended line: %v", err)
	}
	if tail.Ordinal == nil || *tail.Ordinal != 2 {
		t.Fatalf("expected monotonic ordinal 2, got %v", tail.Ordinal)
	}
	if got, _ := tail.Payload["model_provider"].(string); got != proto.DefaultModelProviderID {
		t.Fatalf("expected openai in appended meta, got %q", got)
	}
}

func TestRepairBeforeWriteGuardAbortsWithoutMutation(t *testing.T) {
	home := t.TempDir()
	backupRoot := filepath.Join(t.TempDir(), "backups")
	_, _, rolloutPath := seedHardenedFixture(t, home)
	origBytes, _ := os.ReadFile(rolloutPath)

	calls := 0
	_, err := Repair(context.Background(), home, Options{
		BackupRoot: backupRoot,
		BeforeWriteGuard: func() error {
			calls++
			if calls == 2 {
				return errors.New("Codex 在备份期间被外部启动")
			}
			return nil
		},
	})
	if err == nil || !strings.Contains(err.Error(), "备份期间") {
		t.Fatalf("expected guard abort error, got %v", err)
	}
	afterBytes, _ := os.ReadFile(rolloutPath)
	if string(afterBytes) != string(origBytes) {
		t.Fatalf("rollout must remain untouched when guard aborts")
	}
	entries, _ := os.ReadDir(backupRoot)
	if len(entries) != 0 {
		t.Fatalf("incomplete backup dir should be cleaned up on guard abort, found %d", len(entries))
	}
}
