package session

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	_ "modernc.org/sqlite"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/core/i18n"
	_ "motehalo/backend/internal/feature/workbuddy/locales"
)

const wbAIMacBundleID = "com.workbuddy.workbuddy-ai"

var (
	wbPlistBundleIDRe  = regexp.MustCompile(`(?s)<key>\s*CFBundleIdentifier\s*</key>\s*<string>\s*([^<\s]+)\s*</string>`)
	wbSessionTransferM sync.Mutex
)

func readMacBundleIdentifier(appBundle string) string {
	raw, err := os.ReadFile(filepath.Join(appBundle, "Contents", "Info.plist"))
	if err != nil {
		return ""
	}
	m := wbPlistBundleIDRe.FindSubmatch(raw)
	if len(m) != 2 {
		return ""
	}
	return strings.TrimSpace(string(m[1]))
}

// FindMacApp 严格区分 WorkBuddy 国内版（WorkBuddy.app）与 WorkBuddy AI 国际版（WorkBuddy AI.app / com.workbuddy.workbuddy-ai）。
func FindMacApp(homeDir string, isolated bool, isCN bool) string {
	var roots []string
	if homeDir != "" {
		roots = append(roots, filepath.Join(homeDir, "Applications"))
	}
	if !isolated {
		roots = append(roots, "/Applications")
	}
	names := []string{"WorkBuddy AI.app", "WorkBuddyAI.app"}
	if isCN {
		names = []string{"WorkBuddy.app", "WorkBuddy CN.app"}
	}
	for _, root := range roots {
		for _, name := range names {
			cand := filepath.Join(root, name)
			st, err := os.Stat(cand)
			if err != nil || !st.IsDir() {
				continue
			}
			bid := readMacBundleIdentifier(cand)
			if !isCN {
				if bid == "" || strings.EqualFold(bid, wbAIMacBundleID) {
					return cand
				}
				continue
			}
			if strings.EqualFold(bid, wbAIMacBundleID) {
				continue
			}
			return cand
		}
	}
	return ""
}

// SessionTransferReport 描述 WorkBuddy 切号本地会话迁移结果。
type SessionTransferReport struct {
	AddedConversations    int
	ReplacedConversations int
	UpdatedSessionRows    int
	ScannedWorkspaces     int
	AddedPins             int
	BackupDir             string
}

func validateSessionUID(uid string) error {
	trimmed := strings.TrimSpace(uid)
	if trimmed == "" || trimmed != uid || len(uid) > 128 {
		return errors.New(i18n.T("workbuddy.invalidUIDLength"))
	}
	if strings.ContainsAny(uid, `/\`) || strings.Contains(uid, "..") || strings.ContainsRune(uid, 0) {
		return errors.New(i18n.T("workbuddy.invalidUIDPathChars"))
	}
	return nil
}

func rejectSymlink(path string) error {
	fi, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return errors.New(i18n.T("workbuddy.rejectSymlinkSession", path))
	}
	return nil
}

// TransferLocalSessions 执行 WorkBuddy 本地会话正文合并、workbuddy.db / 旧版 vscdb 重映射与置顶任务合并。
func TransferLocalSessions(
	configDir, electronDir string,
	extensionDataDirs []string,
	sourceUID, sourceEnterpriseID string,
	targetUID, targetEnterpriseID string,
	backupRoot string,
) (SessionTransferReport, error) {
	if err := validateSessionUID(sourceUID); err != nil {
		return SessionTransferReport{}, err
	}
	if err := validateSessionUID(targetUID); err != nil {
		return SessionTransferReport{}, err
	}
	if sourceUID == targetUID {
		return SessionTransferReport{}, nil
	}
	wbSessionTransferM.Lock()
	defer wbSessionTransferM.Unlock()

	if err := rejectSymlink(configDir); err != nil {
		return SessionTransferReport{}, err
	}
	var rep SessionTransferReport
	for _, extDir := range extensionDataDirs {
		if st, err := os.Stat(filepath.Join(extDir, sourceUID)); err == nil && st.IsDir() {
			added, replaced, scanned, sErr := syncWBExtensionHistory(extDir, sourceUID, targetUID, filepath.Join(backupRoot, "ext"))
			if sErr != nil {
				return rep, sErr
			}
			rep.AddedConversations += added
			rep.ReplacedConversations += replaced
			rep.ScannedWorkspaces += scanned
			break
		}
	}

	wbDB := filepath.Join(configDir, "workbuddy.db")
	if hostenv.FileExistsRegular(wbDB) {
		rows, err := remapWorkBuddyDB(wbDB, sourceUID, targetUID, filepath.Join(backupRoot, "database"))
		if err != nil {
			return rep, err
		}
		rep.UpdatedSessionRows += rows
		if rebound, rErr := RebindWorkspacePaths(wbDB, sourceUID, targetUID, filepath.Join(backupRoot, "workspace")); rErr == nil && rebound > 0 {
			rep.UpdatedSessionRows += rebound
		}
	}
	for _, legacyDB := range []string{
		filepath.Join(electronDir, "codebuddy-sessions.vscdb"),
		filepath.Join(configDir, "codebuddy-sessions.vscdb"),
	} {
		if hostenv.FileExistsRegular(legacyDB) {
			rows, err := remapLegacySessionsVSCDB(legacyDB, sourceUID, targetUID, filepath.Join(backupRoot, "legacy"))
			if err != nil {
				return rep, err
			}
			rep.UpdatedSessionRows += rows
			break
		}
	}
	if pins, err := transferLocalPins(configDir, sourceUID, sourceEnterpriseID, targetUID, targetEnterpriseID, filepath.Join(backupRoot, "pins")); err == nil {
		rep.AddedPins = pins
	}
	if entries, err := os.ReadDir(backupRoot); err == nil && len(entries) > 0 {
		rep.BackupDir = backupRoot
	}
	return rep, nil
}

func remapWorkBuddyDB(dbPath, sourceUID, targetUID, backupDir string) (int, error) {
	if err := rejectSymlink(dbPath); err != nil {
		return 0, err
	}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(dbPath)+"?_busy_timeout=5000")
	if err != nil {
		return 0, err
	}
	defer db.Close()

	cols := readSQLiteTableCols(db, "sessions")
	if len(cols) == 0 {
		return 0, nil
	}
	localFilter := ""
	if cols["transport"] {
		localFilter = " AND transport = 'local'"
	}
	var hasSpaces int
	_ = db.QueryRow("SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='spaces')").Scan(&hasSpaces)

	var needSess, needSpace int
	_ = db.QueryRow("SELECT EXISTS(SELECT 1 FROM sessions WHERE user_id = ? AND user_id != ? AND (deleted_at IS NULL OR deleted_at = -1)"+localFilter+")", sourceUID, targetUID).Scan(&needSess)
	if hasSpaces == 1 {
		_ = db.QueryRow("SELECT EXISTS(SELECT 1 FROM spaces WHERE user_id = ? AND user_id != ? AND (deleted_at IS NULL OR deleted_at = -1))", sourceUID, targetUID).Scan(&needSpace)
	}
	if needSess == 0 && needSpace == 0 {
		return 0, nil
	}
	if err = CopyAndVerifyBackup(dbPath, filepath.Join(backupDir, filepath.Base(dbPath))); err != nil {
		return 0, err
	}
	return execRemapWorkBuddyTx(db, cols["space_id"], hasSpaces == 1, localFilter, sourceUID, targetUID)
}

func execRemapWorkBuddyTx(db *sql.DB, hasSpaceID, hasSpaces bool, localFilter, sourceUID, targetUID string) (int, error) {
	conn, err := db.Conn(context.Background())
	if err != nil {
		return 0, err
	}
	defer conn.Close()
	if _, err = conn.ExecContext(context.Background(), "BEGIN IMMEDIATE"); err != nil {
		return 0, err
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(context.Background(), "ROLLBACK")
		}
	}()
	res, err := conn.ExecContext(context.Background(),
		"UPDATE sessions SET user_id = ? WHERE user_id = ? AND user_id != ? AND (deleted_at IS NULL OR deleted_at = -1)"+localFilter,
		targetUID, sourceUID, targetUID)
	if err != nil {
		return 0, err
	}
	affected, _ := res.RowsAffected()
	if hasSpaces {
		_, err = conn.ExecContext(context.Background(),
			"UPDATE spaces SET user_id = ? WHERE user_id = ? AND user_id != ? AND (deleted_at IS NULL OR deleted_at = -1)",
			targetUID, sourceUID, targetUID)
		if err != nil {
			return 0, err
		}
		if hasSpaceID {
			_, _ = conn.ExecContext(context.Background(),
				`UPDATE sessions SET space_id = NULL
				 WHERE user_id = ? AND (deleted_at IS NULL OR deleted_at = -1)
				   AND space_id IS NOT NULL AND space_id != '-1'
				   AND NOT EXISTS (SELECT 1 FROM spaces sp WHERE sp.id = sessions.space_id AND sp.user_id = ?)`,
				targetUID, targetUID)
		}
	}
	if _, err = conn.ExecContext(context.Background(), "COMMIT"); err != nil {
		return 0, err
	}
	committed = true
	return int(affected), nil
}

func remapLegacySessionsVSCDB(dbPath, sourceUID, targetUID, backupDir string) (int, error) {
	if err := rejectSymlink(dbPath); err != nil {
		return 0, err
	}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(dbPath)+"?_busy_timeout=5000")
	if err != nil {
		return 0, err
	}
	defer db.Close()

	rows, err := db.Query("SELECT key, CAST(value AS TEXT) FROM ItemTable WHERE key LIKE 'session:%'")
	if err != nil {
		return 0, nil
	}
	type pair struct{ k, v string }
	var updates []pair
	for rows.Next() {
		var k, v string
		if rows.Scan(&k, &v) != nil {
			continue
		}
		var obj map[string]any
		if json.Unmarshal([]byte(v), &obj) != nil || obj == nil {
			continue
		}
		if uid, _ := obj["userId"].(string); uid == sourceUID {
			obj["userId"] = targetUID
			if enc, mErr := json.Marshal(obj); mErr == nil {
				updates = append(updates, pair{k: k, v: string(enc)})
			}
		}
	}
	_ = rows.Close()
	if len(updates) == 0 {
		return 0, nil
	}
	if err = CopyAndVerifyBackup(dbPath, filepath.Join(backupDir, filepath.Base(dbPath))); err != nil {
		return 0, err
	}
	tx, err := db.Begin()
	if err != nil {
		return 0, err
	}
	for _, u := range updates {
		if _, err = tx.Exec("UPDATE ItemTable SET value = ? WHERE key = ?", u.v, u.k); err != nil {
			_ = tx.Rollback()
			return 0, err
		}
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	return len(updates), nil
}

// CopyAndVerifyBackup 在写库前执行落盘备份并校验备份文件非空且与源文件大小一致（#3386）。
func CopyAndVerifyBackup(srcPath, dstPath string) error {
	srcInfo, err := os.Stat(srcPath)
	if err != nil {
		return err
	}
	if err := copyFileBackup(srcPath, dstPath); err != nil {
		return err
	}
	dstInfo, err := os.Stat(dstPath)
	if err != nil {
		return fmt.Errorf("%s: %w", i18n.T("workbuddy.backupVerifyFailed"), err)
	}
	if !dstInfo.Mode().IsRegular() || dstInfo.Size() != srcInfo.Size() {
		return errors.New(i18n.T("workbuddy.backupSizeMismatch", srcInfo.Size(), dstInfo.Size()))
	}
	return nil
}

type workspacePathTarget struct {
	table, idCol, pathCol string
}

type workspacePathUpdate struct {
	table, pathCol, rowID, nextVal string
}

func readSQLiteTableCols(db *sql.DB, tbl string) map[string]bool {
	cols := map[string]bool{}
	rows, err := db.Query("SELECT name FROM pragma_table_info('" + tbl + "')")
	if err != nil {
		return cols
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if rows.Scan(&name) == nil {
			cols[name] = true
		}
	}
	return cols
}

func discoverWorkspacePathTargets(db *sql.DB) []workspacePathTarget {
	var targets []workspacePathTarget
	for _, tbl := range []string{"sessions", "spaces"} {
		cols := readSQLiteTableCols(db, tbl)
		if !cols["id"] {
			continue
		}
		for _, col := range []string{"workspace_path", "work_dir", "cwd", "root_path"} {
			if cols[col] {
				targets = append(targets, workspacePathTarget{table: tbl, idCol: "id", pathCol: col})
			}
		}
	}
	return targets
}

func collectWorkspacePathUpdates(db *sql.DB, targets []workspacePathTarget, sourceUID, targetUID string) []workspacePathUpdate {
	var updates []workspacePathUpdate
	for _, tgt := range targets {
		q := fmt.Sprintf("SELECT %s, %s FROM %s WHERE %s IS NOT NULL AND %s != ''", tgt.idCol, tgt.pathCol, tgt.table, tgt.pathCol, tgt.pathCol)
		rows, qErr := db.Query(q)
		if qErr != nil {
			continue
		}
		for rows.Next() {
			var id, rawPath string
			if rows.Scan(&id, &rawPath) != nil {
				continue
			}
			if relocated, changed := RelocateUIDScopedWorkspacePath(rawPath, sourceUID, targetUID); changed {
				updates = append(updates, workspacePathUpdate{table: tgt.table, pathCol: tgt.pathCol, rowID: id, nextVal: relocated})
			}
		}
		_ = rows.Close()
	}
	return updates
}

// RebindWorkspacePaths 在切号会话共享后，重定位 workbuddy.db 中引用旧账号 UID 作用域的工作区路径（#3364/#3373/#3374）。
func RebindWorkspacePaths(dbPath, sourceUID, targetUID, backupDir string) (int, error) {
	if err := rejectSymlink(dbPath); err != nil {
		return 0, err
	}
	if sourceUID == "" || targetUID == "" || sourceUID == targetUID {
		return 0, nil
	}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(dbPath)+"?_busy_timeout=5000")
	if err != nil {
		return 0, err
	}
	defer db.Close()

	targets := discoverWorkspacePathTargets(db)
	if len(targets) == 0 {
		return 0, nil
	}
	updates := collectWorkspacePathUpdates(db, targets, sourceUID, targetUID)
	if len(updates) == 0 {
		return 0, nil
	}
	if err := CopyAndVerifyBackup(dbPath, filepath.Join(backupDir, filepath.Base(dbPath))); err != nil {
		return 0, err
	}
	return execWorkspacePathUpdates(db, updates)
}

func execWorkspacePathUpdates(db *sql.DB, updates []workspacePathUpdate) (int, error) {
	conn, err := db.Conn(context.Background())
	if err != nil {
		return 0, err
	}
	defer conn.Close()
	if _, err = conn.ExecContext(context.Background(), "BEGIN IMMEDIATE"); err != nil {
		return 0, err
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(context.Background(), "ROLLBACK")
		}
	}()
	total := 0
	for _, u := range updates {
		stmt := fmt.Sprintf("UPDATE %s SET %s = ? WHERE id = ?", u.table, u.pathCol)
		if res, eErr := conn.ExecContext(context.Background(), stmt, u.nextVal, u.rowID); eErr == nil {
			if n, _ := res.RowsAffected(); n > 0 {
				total += int(n)
			}
		}
	}
	if _, err = conn.ExecContext(context.Background(), "COMMIT"); err != nil {
		return 0, err
	}
	committed = true
	return total, nil
}

func RelocateUIDScopedWorkspacePath(rawPath, sourceUID, targetUID string) (string, bool) {
	if rawPath == "" || sourceUID == "" || targetUID == "" {
		return rawPath, false
	}
	for _, sep := range []string{"/", `\`} {
		token := sep + sourceUID + sep
		if strings.Contains(rawPath, token) {
			return strings.ReplaceAll(rawPath, token, sep+targetUID+sep), true
		}
		suffix := sep + sourceUID
		if strings.HasSuffix(rawPath, suffix) {
			return strings.TrimSuffix(rawPath, suffix) + sep + targetUID, true
		}
	}
	return rawPath, false
}
