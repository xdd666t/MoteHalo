package hostenv

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"motehalo/backend/internal/core/persistence"
)

// WaitForSQLiteReady 轮询确认目标 SQLite 文件已释放外部写锁（允许退出的客户端完成 WAL checkpoint），再安全执行写盘。
func WaitForSQLiteReady(ctx context.Context, dbPath string, maxWait time.Duration) error {
	clean := strings.TrimSpace(dbPath)
	if clean == "" || !FileExistsRegular(clean) {
		return nil
	}
	if maxWait <= 0 {
		maxWait = 2500 * time.Millisecond
	}
	deadline := time.Now().Add(maxWait)
	var lastErr error
	for {
		if err := probeSQLiteWritable(ctx, clean); err == nil {
			return nil
		} else {
			lastErr = err
		}
		if !time.Now().Before(deadline) {
			return lastErr
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(120 * time.Millisecond):
		}
	}
}

func probeSQLiteWritable(ctx context.Context, dbPath string) error {
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(dbPath)+"?_busy_timeout=250")
	if err != nil {
		return err
	}
	defer db.Close()
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err = conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return err
	}
	_, _ = conn.ExecContext(context.Background(), "ROLLBACK")
	return nil
}

// RepairChromiumCleanExitFlag 仅在客户端被迫触发兜底终止时无损修复 Chromium/Electron Preferences 中的 Crashed 标记，
// 避免重启后弹出异常崩溃恢复横幅；若原文件已是正常退出态，不触碰磁盘文件。
func RepairChromiumCleanExitFlag(userDataDir string) bool {
	root := strings.TrimSpace(userDataDir)
	if root == "" {
		return false
	}
	candidates := []string{
		filepath.Join(root, "Preferences"),
		filepath.Join(root, "Default", "Preferences"),
	}
	repaired := false
	for _, prefPath := range candidates {
		if repairSinglePreferencesExitFlag(prefPath) {
			repaired = true
		}
	}
	return repaired
}

func repairSinglePreferencesExitFlag(prefPath string) bool {
	if !FileExistsRegular(prefPath) {
		return false
	}
	raw, err := os.ReadFile(prefPath)
	if err != nil || len(raw) == 0 {
		return false
	}
	var doc map[string]any
	if json.Unmarshal(raw, &doc) != nil || doc == nil {
		return false
	}
	prof, ok := doc["profile"].(map[string]any)
	if !ok || prof == nil {
		return false
	}
	dirty := false
	if et, ok := prof["exit_type"].(string); ok && strings.EqualFold(strings.TrimSpace(et), "crashed") {
		prof["exit_type"] = "Normal"
		dirty = true
	}
	if clean, ok := prof["exited_cleanly"].(bool); ok && !clean {
		prof["exited_cleanly"] = true
		dirty = true
	}
	if !dirty {
		return false
	}
	encoded, err := json.Marshal(doc)
	if err != nil {
		return false
	}
	return persistence.AtomicWriteFile(prefPath, encoded, 0o600) == nil
}
