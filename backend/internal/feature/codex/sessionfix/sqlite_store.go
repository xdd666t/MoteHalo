package sessionfix

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	_ "modernc.org/sqlite"
)

type dbRepairPlan struct {
	dbPath            string
	relPath           string
	hasThreads        bool
	hasCatalog        bool
	threadCols        map[string]bool
	catalogCols       map[string]bool
	localHostID       string
	mismatchedThreads int
	mismatchedCatalog int
	rolloutRefs       []rolloutRef
}

type rolloutRef struct {
	threadID string
	path     string
	provider string
}

func (p dbRepairPlan) needsWrite() bool {
	return p.mismatchedThreads > 0 || p.mismatchedCatalog > 0
}

func discoverSessionSQLiteDBs(codexHome string) []string {
	var paths []string
	seen := make(map[string]struct{})
	add := func(p string) {
		cl := filepath.Clean(p)
		key := strings.ToLower(cl)
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		paths = append(paths, cl)
	}
	if entries, err := os.ReadDir(codexHome); err == nil {
		for _, entry := range entries {
			if !entry.IsDir() && isStateSQLiteFileName(entry.Name()) {
				add(filepath.Join(codexHome, entry.Name()))
			}
		}
	}
	sqliteDir := filepath.Join(codexHome, "sqlite")
	if entries, err := os.ReadDir(sqliteDir); err == nil {
		for _, entry := range entries {
			if !entry.IsDir() && isSQLiteFileName(entry.Name()) {
				add(filepath.Join(sqliteDir, entry.Name()))
			}
		}
	}
	sort.Strings(paths)
	return paths
}

func isStateSQLiteFileName(name string) bool {
	low := strings.ToLower(name)
	return strings.HasPrefix(low, "state_") && isSQLiteFileName(low)
}

func isSQLiteFileName(name string) bool {
	low := strings.ToLower(name)
	return strings.HasSuffix(low, ".sqlite") || strings.HasSuffix(low, ".db") || strings.HasSuffix(low, ".sqlite3")
}

func openSessionSQLite(dbPath string, readOnly bool) (*sql.DB, error) {
	slash := filepath.ToSlash(dbPath)
	dsn := "file:" + slash + "?_pragma=busy_timeout(3000)"
	if readOnly {
		dsn = "file:" + slash + "?mode=ro&_pragma=busy_timeout(2000)"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

func scanSessionSQLiteDB(
	ctx context.Context,
	codexHome, dbPath, target string,
	counts map[string]int,
) (dbRepairPlan, error) {
	plan := dbRepairPlan{dbPath: dbPath, relPath: safeRelPath(codexHome, dbPath)}
	db, err := openSessionSQLite(dbPath, true)
	if err != nil {
		return plan, classifySQLiteError(err)
	}
	defer func() { _ = db.Close() }()

	threadCols, err := readSQLiteTableColumns(ctx, db, "threads")
	if err != nil {
		return plan, classifySQLiteError(err)
	}
	catalogCols, err := readSQLiteTableColumns(ctx, db, "local_thread_catalog")
	if err != nil {
		return plan, classifySQLiteError(err)
	}
	plan.threadCols, plan.catalogCols = threadCols, catalogCols
	plan.hasThreads = threadCols["model_provider"]
	plan.hasCatalog = catalogCols["model_provider"]

	if plan.hasThreads {
		mismatched, refs, err := inspectThreadsTable(ctx, db, threadCols, target, counts)
		if err != nil {
			return plan, classifySQLiteError(err)
		}
		plan.mismatchedThreads = mismatched
		plan.rolloutRefs = refs
	}
	if plan.hasCatalog {
		hostID, err := resolveLocalCatalogHostID(ctx, db, catalogCols)
		if err != nil {
			return plan, classifySQLiteError(err)
		}
		plan.localHostID = hostID
		mismatched, err := inspectCatalogTable(ctx, db, catalogCols, hostID, target)
		if err != nil {
			return plan, classifySQLiteError(err)
		}
		plan.mismatchedCatalog = mismatched
	}
	return plan, nil
}

func buildUserThreadsFilter(cols map[string]bool) string {
	var parts []string
	if cols["source"] {
		parts = append(parts, "LOWER(COALESCE(source, '')) NOT LIKE '%subagent%' AND LOWER(COALESCE(source, '')) NOT LIKE '%internal%'")
	}
	if cols["thread_source"] {
		parts = append(parts, "LOWER(COALESCE(thread_source, '')) NOT IN ('subagent', 'memory_consolidation', 'ambient_suggestions')")
	}
	if len(parts) == 0 {
		return "1=1"
	}
	return strings.Join(parts, " AND ")
}

func inspectThreadsTable(
	ctx context.Context,
	db *sql.DB,
	cols map[string]bool,
	target string,
	counts map[string]int,
) (int, []rolloutRef, error) {
	filter := buildUserThreadsFilter(cols)
	rows, err := db.QueryContext(ctx, "SELECT COALESCE(model_provider, ''), COUNT(*) FROM threads WHERE "+filter+" GROUP BY COALESCE(model_provider, '')")
	if err != nil {
		return 0, nil, err
	}
	mismatched := 0
	for rows.Next() {
		var provider string
		var n int
		if err := rows.Scan(&provider, &n); err != nil {
			_ = rows.Close()
			return 0, nil, err
		}
		counts[provider] += n
		if provider != target {
			mismatched += n
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return 0, nil, err
	}
	_ = rows.Close()

	var refs []rolloutRef
	if cols["id"] && cols["rollout_path"] {
		q := "SELECT id, COALESCE(rollout_path, ''), COALESCE(model_provider, '') FROM threads WHERE (" + filter + ") AND COALESCE(rollout_path, '') <> ''"
		r2, err := db.QueryContext(ctx, q)
		if err != nil {
			return mismatched, nil, err
		}
		defer func() { _ = r2.Close() }()
		for r2.Next() {
			var rf rolloutRef
			if err := r2.Scan(&rf.threadID, &rf.path, &rf.provider); err != nil {
				return mismatched, nil, err
			}
			refs = append(refs, rf)
		}
		if err := r2.Err(); err != nil {
			return mismatched, nil, err
		}
	}
	return mismatched, refs, nil
}

func resolveLocalCatalogHostID(ctx context.Context, db *sql.DB, catalogCols map[string]bool) (string, error) {
	if !catalogCols["host_id"] {
		return "", nil
	}
	hostCols, err := readSQLiteTableColumns(ctx, db, "local_thread_catalog_hosts")
	if err != nil {
		return "", err
	}
	if !hostCols["host_id"] {
		return "local", nil
	}
	q := "SELECT host_id FROM local_thread_catalog_hosts WHERE host_id = 'local' LIMIT 1"
	if hostCols["host_kind"] {
		q = "SELECT host_id FROM local_thread_catalog_hosts WHERE LOWER(COALESCE(host_kind, '')) = 'local' ORDER BY host_id LIMIT 1"
	}
	var hostID string
	err = db.QueryRowContext(ctx, q).Scan(&hostID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(hostID), nil
}

func inspectCatalogTable(ctx context.Context, db *sql.DB, cols map[string]bool, hostID, target string) (int, error) {
	if cols["host_id"] && hostID == "" {
		return 0, nil
	}
	var mismatched int
	if cols["host_id"] {
		err := db.QueryRowContext(
			ctx,
			"SELECT COUNT(*) FROM local_thread_catalog WHERE host_id = ? AND COALESCE(model_provider, '') <> '' AND model_provider <> ?",
			hostID, target,
		).Scan(&mismatched)
		return mismatched, err
	}
	err := db.QueryRowContext(
		ctx,
		"SELECT COUNT(*) FROM local_thread_catalog WHERE COALESCE(model_provider, '') <> '' AND model_provider <> ?",
		target,
	).Scan(&mismatched)
	return mismatched, err
}

func backupSQLitePlan(ctx context.Context, plan dbRepairPlan, backupDir string) (string, error) {
	destPath := filepath.Join(backupDir, "db", filepath.FromSlash(plan.relPath))
	if err := os.MkdirAll(filepath.Dir(destPath), 0o700); err != nil {
		return "", err
	}
	_ = os.Remove(destPath)
	db, err := openSessionSQLite(plan.dbPath, false)
	if err != nil {
		return "", classifySQLiteError(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.ExecContext(ctx, "VACUUM main INTO ?", destPath); err != nil {
		return "", classifySQLiteError(err)
	}
	return destPath, nil
}

func restoreSQLiteBackup(backupFile, targetDBPath string) error {
	if err := removeSQLiteSidecars(targetDBPath); err != nil {
		return err
	}
	if err := copyFileAtomic(backupFile, targetDBPath); err != nil {
		return err
	}
	return removeSQLiteSidecars(targetDBPath)
}

func removeSQLiteSidecars(dbPath string) error {
	for _, suffix := range []string{"-wal", "-shm"} {
		if err := os.Remove(dbPath + suffix); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func copyFileAtomic(srcPath, dstPath string) error {
	src, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }()

	tmpPath := dstPath + ".motehalo-restore.tmp"
	dst, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := dst.Sync(); err != nil {
		_ = dst.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := dst.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, dstPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

func applySQLitePlan(ctx context.Context, plan dbRepairPlan, target string) (int, int, error) {
	db, err := openSessionSQLite(plan.dbPath, false)
	if err != nil {
		return 0, 0, classifySQLiteError(err)
	}
	defer func() { _ = db.Close() }()

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, classifySQLiteError(err)
	}
	defer func() { _ = tx.Rollback() }()

	var updThreads, updCatalog int
	if plan.mismatchedThreads > 0 {
		filter := buildUserThreadsFilter(plan.threadCols)
		sqlStmt := "UPDATE threads SET model_provider = ? WHERE (" + filter + ") AND COALESCE(model_provider, '') <> ?"
		res, err := tx.ExecContext(ctx, sqlStmt, target, target)
		if err != nil {
			return 0, 0, classifySQLiteError(err)
		}
		n, _ := res.RowsAffected()
		updThreads = int(n)
	}
	if plan.mismatchedCatalog > 0 {
		n, err := updateLocalCatalogTx(ctx, tx, plan, target)
		if err != nil {
			return 0, 0, classifySQLiteError(err)
		}
		updCatalog = n
		if updCatalog > 0 {
			if err := bumpCatalogMetadataRevision(ctx, tx, int64(updCatalog)); err != nil {
				return 0, 0, classifySQLiteError(err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, classifySQLiteError(err)
	}
	return updThreads, updCatalog, nil
}

func updateLocalCatalogTx(ctx context.Context, tx *sql.Tx, plan dbRepairPlan, target string) (int, error) {
	setExpr := "model_provider = ?"
	if plan.catalogCols["missing_candidate"] {
		setExpr = "model_provider = ?, missing_candidate = 0"
	}
	var res sql.Result
	var err error
	if plan.catalogCols["host_id"] {
		sqlStmt := "UPDATE local_thread_catalog SET " + setExpr + " WHERE host_id = ? AND COALESCE(model_provider, '') <> '' AND model_provider <> ?"
		res, err = tx.ExecContext(ctx, sqlStmt, target, plan.localHostID, target)
	} else {
		sqlStmt := "UPDATE local_thread_catalog SET " + setExpr + " WHERE COALESCE(model_provider, '') <> '' AND model_provider <> ?"
		res, err = tx.ExecContext(ctx, sqlStmt, target, target)
	}
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

func bumpCatalogMetadataRevision(ctx context.Context, tx *sql.Tx, delta int64) error {
	cols, err := readSQLiteTableColumnsTx(ctx, tx, "local_thread_catalog_metadata")
	if err != nil || !cols["catalog_revision"] {
		return err
	}
	res, err := tx.ExecContext(ctx, "UPDATE local_thread_catalog_metadata SET catalog_revision = COALESCE(catalog_revision, 0) + ?", delta)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 && cols["id"] {
		_, err = tx.ExecContext(ctx, "INSERT INTO local_thread_catalog_metadata (id, catalog_revision) VALUES (1, ?)", delta)
		return err
	}
	return nil
}

func readSQLiteTableColumns(ctx context.Context, db *sql.DB, tableName string) (map[string]bool, error) {
	var exists int
	err := db.QueryRowContext(ctx, "SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = ? LIMIT 1", tableName).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, fmt.Sprintf(`PRAGMA table_info("%s")`, tableName))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	return scanColumnNames(rows)
}

func readSQLiteTableColumnsTx(ctx context.Context, tx *sql.Tx, tableName string) (map[string]bool, error) {
	var exists int
	err := tx.QueryRowContext(ctx, "SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = ? LIMIT 1", tableName).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, fmt.Sprintf(`PRAGMA table_info("%s")`, tableName))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	return scanColumnNames(rows)
}

func scanColumnNames(rows *sql.Rows) (map[string]bool, error) {
	cols := make(map[string]bool)
	for rows.Next() {
		var cid int
		var name, colType string
		var notNull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			return nil, err
		}
		cols[strings.ToLower(name)] = true
	}
	return cols, rows.Err()
}

func safeRelPath(root, path string) string {
	rel, err := filepath.Rel(root, path)
	if err != nil || strings.HasPrefix(rel, "..") {
		return filepath.Base(path)
	}
	return filepath.ToSlash(rel)
}

func classifySQLiteError(err error) error {
	if err == nil {
		return nil
	}
	low := strings.ToLower(err.Error())
	if strings.Contains(low, "database is locked") ||
		strings.Contains(low, "database table is locked") ||
		strings.Contains(low, "sqlite_busy") {
		return fmt.Errorf("%w: %v", ErrSessionDBLocked, err)
	}
	return err
}

func isUnusableSQLiteError(err error) bool {
	if err == nil {
		return false
	}
	low := strings.ToLower(err.Error())
	return strings.Contains(low, "file is not a database") ||
		strings.Contains(low, "database disk image is malformed") ||
		strings.Contains(low, "not a database")
}
