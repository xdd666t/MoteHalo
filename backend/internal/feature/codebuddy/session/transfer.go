package session

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
)

var cbSessionTransferMu sync.Mutex

// SessionTransferReport 描述 CodeBuddy 本地会话迁移统计。
type SessionTransferReport struct {
	AddedConversations    int
	ReplacedConversations int
	UpdatedSessionRows    int
	UpdatedCatalogRows    int
	ScannedWorkspaces     int
}

func validateCBUID(uid string) error {
	trimmed := strings.TrimSpace(uid)
	if trimmed == "" || trimmed != uid || len(uid) > 128 {
		return errors.New(i18n.T("codebuddy.invalidUID"))
	}
	if strings.ContainsAny(uid, `/\`) || strings.Contains(uid, "..") || strings.ContainsRune(uid, 0) {
		return errors.New(i18n.T("codebuddy.invalidUIDPathChars"))
	}
	return nil
}

func rejectCBSymlink(path string) error {
	fi, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return errors.New(i18n.T("codebuddy.refuseSymlinkSession", path))
	}
	return nil
}

// TransferLocalSessions 同步 CodeBuddyExtension/Data 正文、重映射 codebuddy-sessions.vscdb 与 5.0+ codebuddy.db Catalog。
func TransferLocalSessions(extDataDir, userDataDir, catalogDBPath, sourceUID, targetUID, backupRoot string) (SessionTransferReport, error) {
	if err := validateCBUID(sourceUID); err != nil {
		return SessionTransferReport{}, err
	}
	if err := validateCBUID(targetUID); err != nil {
		return SessionTransferReport{}, err
	}
	if sourceUID == targetUID {
		return SessionTransferReport{}, nil
	}
	cbSessionTransferMu.Lock()
	defer cbSessionTransferMu.Unlock()

	var rep SessionTransferReport
	if extDataDir != "" {
		a, r, sc, err := syncCBExtensionHistory(extDataDir, sourceUID, targetUID, filepath.Join(backupRoot, "history"))
		if err != nil {
			return rep, err
		}
		rep.AddedConversations, rep.ReplacedConversations, rep.ScannedWorkspaces = a, r, sc
	}
	sessDB := filepath.Join(userDataDir, "codebuddy-sessions.vscdb")
	if hostenv.FileExistsRegular(sessDB) {
		n, err := remapCBSessionVSCDB(sessDB, sourceUID, targetUID, filepath.Join(backupRoot, "vscdb"))
		if err != nil {
			return rep, err
		}
		rep.UpdatedSessionRows = n
	}
	if catalogDBPath != "" && hostenv.FileExistsRegular(catalogDBPath) {
		n, err := remapCBCatalogDB(catalogDBPath, sourceUID, targetUID, filepath.Join(backupRoot, "catalog"))
		if err != nil {
			return rep, err
		}
		rep.UpdatedCatalogRows = n
	}
	return rep, nil
}

func syncCBExtensionHistory(extDataDir, sourceUID, targetUID, backupRoot string) (added, replaced, scanned int, err error) {
	srcOuter := filepath.Join(extDataDir, sourceUID)
	if err = rejectCBSymlink(srcOuter); err != nil {
		return 0, 0, 0, err
	}
	ides, rErr := os.ReadDir(srcOuter)
	if rErr != nil {
		return 0, 0, 0, nil
	}
	auxKinds := []string{"check-point", "file-tree", "plan-task", "genie-cache", "connectors"}
	for _, ide := range ides {
		if !ide.IsDir() {
			continue
		}
		srcAccRoot := filepath.Join(srcOuter, ide.Name(), sourceUID)
		srcHist := filepath.Join(srcAccRoot, "history")
		wsEntries, wErr := os.ReadDir(srcHist)
		if wErr != nil {
			continue
		}
		dstAccRoot := filepath.Join(extDataDir, targetUID, ide.Name(), targetUID)
		dstHist := filepath.Join(dstAccRoot, "history")
		for _, ws := range wsEntries {
			if !ws.IsDir() {
				continue
			}
			a, r, mErr := mergeCBWorkspaceHistory(
				filepath.Join(srcHist, ws.Name()),
				filepath.Join(dstHist, ws.Name()),
				srcAccRoot, dstAccRoot, ws.Name(), auxKinds,
				filepath.Join(backupRoot, ide.Name(), ws.Name()),
			)
			if mErr != nil {
				return added, replaced, scanned, mErr
			}
			scanned++
			added += a
			replaced += r
		}
	}
	return added, replaced, scanned, nil
}

func mergeCBWorkspaceHistory(srcWS, dstWS, srcAccRoot, dstAccRoot, wsName string, auxKinds []string, backupDir string) (added, replaced int, err error) {
	srcConvs := readWorkspaceConversations(filepath.Join(srcWS, "index.json"))
	if len(srcConvs) == 0 {
		return 0, 0, nil
	}
	if _, stErr := os.Stat(dstWS); errors.Is(stErr, os.ErrNotExist) {
		if err = copyCBDir(srcWS, dstWS); err != nil {
			return 0, 0, err
		}
		copyWorkspaceAuxDirs(srcAccRoot, dstAccRoot, wsName, "", auxKinds)
		return len(srcConvs), 0, nil
	}
	dstIdxPath := filepath.Join(dstWS, "index.json")
	dstIdx, byID, merged := loadDestWorkspaceIndex(dstIdxPath, backupDir)
	for _, m := range srcConvs {
		a, r, mErr := mergeSingleConversation(m, srcWS, dstWS, srcAccRoot, dstAccRoot, wsName, auxKinds, byID, &merged)
		if mErr != nil {
			return added, replaced, mErr
		}
		added += a
		replaced += r
	}
	if added == 0 && replaced == 0 {
		return 0, 0, nil
	}
	sort.Slice(merged, func(i, j int) bool { return cbConvTs(merged[i]) > cbConvTs(merged[j]) })
	dstIdx["conversations"] = merged
	enc, err := json.MarshalIndent(dstIdx, "", "  ")
	if err != nil {
		return added, replaced, err
	}
	return added, replaced, persistence.AtomicWriteFile(dstIdxPath, append(enc, '\n'), 0o600)
}

func readWorkspaceConversations(indexPath string) []map[string]any {
	raw, err := os.ReadFile(indexPath)
	if err != nil || len(raw) == 0 {
		return nil
	}
	var idx map[string]any
	if json.Unmarshal(raw, &idx) != nil || idx == nil {
		return nil
	}
	arr, _ := idx["conversations"].([]any)
	var out []map[string]any
	for _, it := range arr {
		if m, ok := it.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func loadDestWorkspaceIndex(dstIdxPath, backupDir string) (map[string]any, map[string]map[string]any, []map[string]any) {
	dstIdx := map[string]any{}
	if rawDst, rErr := os.ReadFile(dstIdxPath); rErr == nil {
		_ = json.Unmarshal(rawDst, &dstIdx)
		_ = copyCBFile(dstIdxPath, filepath.Join(backupDir, "index.json"))
	}
	dstConvs, _ := dstIdx["conversations"].([]any)
	byID := make(map[string]map[string]any, len(dstConvs))
	var merged []map[string]any
	for _, it := range dstConvs {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		if id, _ := m["id"].(string); id != "" {
			byID[id] = m
			merged = append(merged, m)
		}
	}
	return dstIdx, byID, merged
}

func mergeSingleConversation(m map[string]any, srcWS, dstWS, srcAccRoot, dstAccRoot, wsName string, auxKinds []string, byID map[string]map[string]any, merged *[]map[string]any) (int, int, error) {
	id, _ := m["id"].(string)
	if id == "" || strings.ContainsAny(id, `/\`) || strings.Contains(id, "..") {
		return 0, 0, nil
	}
	srcDir := filepath.Join(srcWS, id)
	if st, sErr := os.Stat(srcDir); sErr != nil || !st.IsDir() {
		return 0, 0, nil
	}
	dstDir := filepath.Join(dstWS, id)
	prev, exists := byID[id]
	if !exists {
		if err := copyCBDir(srcDir, dstDir); err != nil {
			return 0, 0, err
		}
		copyWorkspaceAuxDirs(srcAccRoot, dstAccRoot, wsName, id, auxKinds)
		byID[id] = m
		*merged = append(*merged, m)
		return 1, 0, nil
	}
	if cbConvTs(m) <= cbConvTs(prev) {
		return 0, 0, nil
	}
	_ = os.RemoveAll(dstDir)
	if err := copyCBDir(srcDir, dstDir); err != nil {
		return 0, 0, err
	}
	for i := range *merged {
		if (*merged)[i]["id"] == id {
			(*merged)[i] = m
			break
		}
	}
	return 0, 1, nil
}

func copyWorkspaceAuxDirs(srcAccRoot, dstAccRoot, wsName, convID string, auxKinds []string) {
	for _, kind := range auxKinds {
		s := filepath.Join(srcAccRoot, kind, wsName)
		d := filepath.Join(dstAccRoot, kind, wsName)
		if convID != "" {
			s = filepath.Join(s, convID)
			d = filepath.Join(d, convID)
		}
		if st, e := os.Stat(s); e == nil && st.IsDir() {
			_ = copyCBDir(s, d)
		}
	}
}

func cbConvTs(m map[string]any) int64 {
	switch x := m["lastMessageAt"].(type) {
	case float64:
		return int64(x)
	case string:
		if t, err := time.Parse(time.RFC3339, strings.TrimSpace(x)); err == nil {
			return t.UnixMilli()
		}
	}
	return 0
}

func remapCBSessionVSCDB(dbPath, sourceUID, targetUID, backupDir string) (int, error) {
	if err := rejectCBSymlink(dbPath); err != nil {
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
	type kv struct{ k, v string }
	var updates []kv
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
				updates = append(updates, kv{k: k, v: string(enc)})
			}
		}
	}
	_ = rows.Close()
	if len(updates) == 0 {
		return 0, nil
	}
	if err = copyCBFile(dbPath, filepath.Join(backupDir, filepath.Base(dbPath))); err != nil {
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
	return len(updates), tx.Commit()
}

func remapCBCatalogDB(dbPath, sourceUID, targetUID, backupDir string) (int, error) {
	if err := rejectCBSymlink(dbPath); err != nil {
		return 0, err
	}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(dbPath)+"?_busy_timeout=5000")
	if err != nil {
		return 0, err
	}
	defer db.Close()
	tableExists := func(name string) bool {
		var ok int
		_ = db.QueryRow("SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name=?)", name).Scan(&ok)
		return ok == 1
	}
	if !tableExists("conversations") {
		return 0, nil
	}
	var cnt int
	_ = db.QueryRow("SELECT COUNT(1) FROM conversations WHERE user_id = ? AND (deleted_at IS NULL OR deleted_at < 0)", sourceUID).Scan(&cnt)
	if cnt == 0 {
		return 0, nil
	}
	if err = copyCBFile(dbPath, filepath.Join(backupDir, "codebuddy-catalog.db")); err != nil {
		return 0, err
	}
	tx, err := db.Begin()
	if err != nil {
		return 0, err
	}
	res, err := tx.Exec("UPDATE conversations SET user_id = ?, revision = revision + 1 WHERE user_id = ? AND (deleted_at IS NULL OR deleted_at < 0)", targetUID, sourceUID)
	if err != nil {
		_ = tx.Rollback()
		return 0, err
	}
	updated, _ := res.RowsAffected()
	for _, tbl := range []string{"conversation_runtime_sources", "catalog_applied_events"} {
		if tableExists(tbl) {
			_, _ = tx.Exec("UPDATE "+tbl+" SET user_id = ? WHERE user_id = ?", targetUID, sourceUID)
		}
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	return int(updated), nil
}

func copyCBFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

func copyCBDir(src, dst string) error {
	fi, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return errors.New(i18n.T("codebuddy.refuseCopySymlink", src))
	}
	if !fi.IsDir() {
		return copyCBFile(src, dst)
	}
	if err := os.MkdirAll(dst, 0o700); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := copyCBDir(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name())); err != nil {
			return err
		}
	}
	return nil
}
