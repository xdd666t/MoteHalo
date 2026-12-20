package persistence

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	_ "modernc.org/sqlite"

	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/i18n"
)

// Store 封装纯 Go 嵌入式 SQLite (WAL 模式) 持久化与 OperationTrace 内存投影。
// 写操作走单写连接池串行防 SQLITE_BUSY，只读查询走独立并发连接池充分释放多核读吞吐。
type Store struct {
	mu                  sync.RWMutex
	db                  *sql.DB
	readDB              *sql.DB
	trace               map[string]string
	allowed             map[string]string
	dynamicPrefixes     []string
	rawTrace            map[string]string
	nonPortable         map[string]struct{}
	nonPortablePrefixes []string
}

func openReadOnlyPool(dbPath string) *sql.DB {
	clean := strings.TrimSpace(dbPath)
	if clean == "" || clean == ":memory:" || strings.Contains(strings.ToLower(clean), "mode=memory") {
		return nil
	}
	readDSN := fmt.Sprintf("file:%s?mode=ro&_pragma=busy_timeout(5000)&_pragma=cache_size(-16000)", filepath.ToSlash(clean))
	rdb, err := sql.Open("sqlite", readDSN)
	if err != nil {
		return nil
	}
	conns := runtime.NumCPU()
	if conns < 2 {
		conns = 2
	} else if conns > 8 {
		conns = 8
	}
	rdb.SetMaxOpenConns(conns)
	rdb.SetMaxIdleConns(conns)
	if err = rdb.Ping(); err != nil {
		_ = rdb.Close()
		return nil
	}
	return rdb
}

// OpenStore 打开并初始化 MoteHalo SQLite 数据库与全部核心表结构。
func OpenStore(dbPath string) (*Store, error) {
	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)&_pragma=cache_size(-16000)", filepath.ToSlash(dbPath))
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.T("core.persistence.openSQLiteFailed"), err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	if err = initSchema(db); err != nil {
		_ = db.Close()
		return nil, err
	}

	readDB := openReadOnlyPool(dbPath)
	if readDB == nil {
		readDB = db
	}

	s := &Store{
		db:          db,
		readDB:      readDB,
		trace:       make(map[string]string, len(DefaultOperationTraceValues)),
		allowed:     make(map[string]string, len(DefaultOperationTraceValues)),
		rawTrace:    make(map[string]string),
		nonPortable: make(map[string]struct{}, len(CoreNonPortableTraceKeys)),
	}
	for k, v := range DefaultOperationTraceValues {
		s.trace[k] = v
		s.allowed[k] = v
	}
	for _, k := range CoreNonPortableTraceKeys {
		s.nonPortable[k] = struct{}{}
	}
	if err = s.loadTraceSnapshot(); err != nil {
		if readDB != nil && readDB != db {
			_ = readDB.Close()
		}
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func initSchema(db *sql.DB) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS operation_trace (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL,
			updated_at INTEGER NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS kv_documents (
			namespace TEXT NOT NULL,
			key TEXT NOT NULL,
			payload TEXT NOT NULL,
			updated_at INTEGER NOT NULL,
			PRIMARY KEY (namespace, key)
		);`,
		`CREATE TABLE IF NOT EXISTS jobs_history (
			id TEXT PRIMARY KEY,
			kind TEXT NOT NULL,
			title TEXT NOT NULL,
			status TEXT NOT NULL,
			progress INTEGER NOT NULL,
			stage TEXT NOT NULL,
			detail TEXT NOT NULL,
			output_path TEXT NOT NULL,
			error_message TEXT NOT NULL,
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_jobs_history_created_at ON jobs_history(created_at DESC);`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			return fmt.Errorf("%s: %w", i18n.T("core.persistence.initSQLiteSchemaFailed"), err)
		}
	}
	return nil
}

// DB 暴露底层写连接供同仓领域模块在事务内读写专属表。
func (s *Store) DB() *sql.DB {
	return s.db
}

// ReadDB 暴露 WAL 并发只读连接池供同仓领域模块并发执行只读查询（内存库模式回落主连接）。
func (s *Store) ReadDB() *sql.DB {
	if s == nil {
		return nil
	}
	if s.readDB != nil {
		return s.readDB
	}
	return s.db
}

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.readDB != nil && s.readDB != s.db {
		_ = s.readDB.Close()
	}
	s.readDB = nil
	if s.db == nil {
		return nil
	}
	err := s.db.Close()
	s.db = nil
	return err
}

func (s *Store) loadTraceSnapshot() error {
	rows, err := s.db.Query(`SELECT key, value FROM operation_trace`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if scanErr := rows.Scan(&k, &v); scanErr != nil {
			return scanErr
		}
		s.rawTrace[k] = v
		if _, allowed := s.allowed[k]; allowed {
			s.trace[k] = v
		}
	}
	return rows.Err()
}

// RegisterTraceNamespace 允许各业务模块自注册专属 OperationTrace 命名空间、默认值、
// 非便携键标记以及历史旧键迁移器，彻底解除 core/persistence 对业务模块的硬编码耦合。
func (s *Store) RegisterTraceNamespace(ns contract.TraceNamespace) error {
	prefix := strings.TrimSpace(ns.Prefix)
	if prefix == "" {
		return fmt.Errorf("%s", i18n.T("core.persistence.traceNamespaceMissingPrefix"))
	}
	wantPrefix := prefix + "."

	s.mu.Lock()
	defer s.mu.Unlock()

	for k, defVal := range ns.Defaults {
		if !strings.HasPrefix(k, wantPrefix) {
			return fmt.Errorf("%s", i18n.T("core.persistence.traceKeyPrefixMismatch", k, wantPrefix))
		}
		if _, dup := s.allowed[k]; dup {
			return fmt.Errorf("%s", i18n.T("core.persistence.traceKeyDuplicate", k))
		}
		s.allowed[k] = defVal
		if rawVal, exists := s.rawTrace[k]; exists {
			s.trace[k] = rawVal
		} else {
			s.trace[k] = defVal
		}
	}
	for _, dp := range ns.DynamicPrefixes {
		cleanDP := strings.TrimSpace(dp)
		if cleanDP == "" {
			continue
		}
		if !strings.HasPrefix(cleanDP, wantPrefix) {
			return fmt.Errorf("%s", i18n.T("core.persistence.traceDynPrefixMismatch", cleanDP, wantPrefix))
		}
		s.dynamicPrefixes = append(s.dynamicPrefixes, cleanDP)
		for k, rawVal := range s.rawTrace {
			if matchDynamicTraceKey(k, cleanDP) {
				s.trace[k] = rawVal
			}
		}
	}
	for _, k := range ns.NonPortableKeys {
		if strings.TrimSpace(k) != "" {
			s.nonPortable[k] = struct{}{}
		}
	}
	for _, pfx := range ns.NonPortablePrefixes {
		clean := strings.TrimSpace(pfx)
		if clean == "" {
			continue
		}
		if !strings.HasPrefix(clean, wantPrefix) {
			return fmt.Errorf("%s", i18n.T("core.persistence.traceNonPortablePrefixMismatch", clean, wantPrefix))
		}
		s.nonPortablePrefixes = append(s.nonPortablePrefixes, clean)
	}
	if ns.Migrate != nil && len(s.rawTrace) > 0 {
		rawCopy := make(map[string]string, len(s.rawTrace))
		for k, v := range s.rawTrace {
			rawCopy[k] = v
		}
		ns.Migrate(rawCopy, s.trace)
	}
	return nil
}

// IsNonPortableTraceKey 判断轨迹键是否属于本机私有路径/布局状态（不参与跨机同步）。
func (s *Store) IsNonPortableTraceKey(key string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.isNonPortableTraceKeyLocked(key)
}

// AllowedTraceDefaults 返回已注册的全部平台与模块 OperationTrace 键默认值拷贝。
func (s *Store) AllowedTraceDefaults() map[string]string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]string, len(s.allowed))
	for k, v := range s.allowed {
		out[k] = v
	}
	return out
}

// TraceSnapshot 返回防御性拷贝后的全量现场记忆快照。
func (s *Store) TraceSnapshot() map[string]string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]string, len(s.trace))
	for k, v := range s.trace {
		out[k] = v
	}
	return out
}

// PortableTraceSnapshot 返回过滤掉所有本机私有键（NonPortableKeys / NonPortablePrefixes）后的可跨机同步轨迹快照。
func (s *Store) PortableTraceSnapshot() map[string]string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]string, len(s.trace))
	for k, v := range s.trace {
		if s.isNonPortableTraceKeyLocked(k) {
			continue
		}
		out[k] = v
	}
	return out
}

// ReadTrace 读取单项操作轨迹。
func (s *Store) ReadTrace(key string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.trace[key]
}

// WriteTraceBatch 在单个 SQLite 事务中原子写入多项轨迹，仅在 Commit 成功后更新内存投影。
func (s *Store) WriteTraceBatch(ctx context.Context, updates map[string]string, nowUnixMs int64) (map[string]string, error) {
	if len(updates) == 0 {
		return s.TraceSnapshot(), nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil {
		return nil, fmt.Errorf("%s", i18n.T("core.persistence.dbClosed"))
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.PrepareContext(ctx, `INSERT INTO operation_trace(key, value, updated_at) VALUES(?, ?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at`)
	if err != nil {
		return nil, err
	}
	defer stmt.Close()

	validUpdates := make(map[string]string, len(updates))
	for k, v := range updates {
		if !s.isAllowedTraceKeyLocked(k) {
			continue
		}
		if _, execErr := stmt.ExecContext(ctx, k, v, nowUnixMs); execErr != nil {
			return nil, execErr
		}
		validUpdates[k] = v
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	for k, v := range validUpdates {
		s.trace[k] = v
		s.rawTrace[k] = v
	}
	out := make(map[string]string, len(s.trace))
	for k, v := range s.trace {
		out[k] = v
	}
	return out, nil
}

// ReplacePortableTrace 在单个 SQLite 事务中以覆盖语义还原全部可便携轨迹：
// 保留本机私有键（NonPortableKeys）不动，将其他静态键复位为默认值、清除多余动态键，再原子写入 incoming 中的合法便携键。
func (s *Store) ReplacePortableTrace(ctx context.Context, incoming map[string]string, nowUnixMs int64) (map[string]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil {
		return nil, fmt.Errorf("%s", i18n.T("core.persistence.dbClosed"))
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	preservedNonPortable := make(map[string]string, len(s.nonPortable))
	for k, v := range s.trace {
		if s.isNonPortableTraceKeyLocked(k) {
			preservedNonPortable[k] = v
		}
	}

	if _, err = tx.ExecContext(ctx, `DELETE FROM operation_trace`); err != nil {
		return nil, err
	}

	stmt, err := tx.PrepareContext(ctx, `INSERT INTO operation_trace(key, value, updated_at) VALUES(?, ?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at`)
	if err != nil {
		return nil, err
	}
	defer stmt.Close()

	for k, v := range preservedNonPortable {
		if _, execErr := stmt.ExecContext(ctx, k, v, nowUnixMs); execErr != nil {
			return nil, execErr
		}
	}

	validIncoming := make(map[string]string, len(incoming))
	for k, v := range incoming {
		if s.isNonPortableTraceKeyLocked(k) {
			continue
		}
		if !s.isAllowedTraceKeyLocked(k) {
			continue
		}
		if _, execErr := stmt.ExecContext(ctx, k, v, nowUnixMs); execErr != nil {
			return nil, execErr
		}
		validIncoming[k] = v
	}

	if err = tx.Commit(); err != nil {
		return nil, err
	}

	nextTrace := make(map[string]string, len(s.allowed)+len(validIncoming))
	for k, defVal := range s.allowed {
		nextTrace[k] = defVal
	}
	for k, v := range preservedNonPortable {
		nextTrace[k] = v
	}
	for k, v := range validIncoming {
		nextTrace[k] = v
	}
	s.trace = nextTrace

	nextRaw := make(map[string]string, len(preservedNonPortable)+len(validIncoming))
	for k, v := range preservedNonPortable {
		nextRaw[k] = v
	}
	for k, v := range validIncoming {
		nextRaw[k] = v
	}
	s.rawTrace = nextRaw

	out := make(map[string]string, len(s.trace))
	for k, v := range s.trace {
		out[k] = v
	}
	return out, nil
}

// PutDocument 原子写入命名空间 JSON 文档。
func (s *Store) PutDocument(ctx context.Context, namespace, key, payload string, nowUnixMs int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil {
		return fmt.Errorf("%s", i18n.T("core.persistence.dbClosed"))
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	_, err = tx.ExecContext(
		ctx,
		`INSERT INTO kv_documents(namespace, key, payload, updated_at) VALUES(?, ?, ?, ?) ON CONFLICT(namespace, key) DO UPDATE SET payload=excluded.payload, updated_at=excluded.updated_at`,
		namespace, key, payload, nowUnixMs,
	)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// GetDocument 读取命名空间 JSON 文档（走 WAL 并发只读连接池）。
func (s *Store) GetDocument(ctx context.Context, namespace, key string) (string, bool, error) {
	s.mu.RLock()
	rdb := s.ReadDB()
	s.mu.RUnlock()
	if rdb == nil {
		return "", false, fmt.Errorf("%s", i18n.T("core.persistence.dbClosed"))
	}
	var payload string
	err := rdb.QueryRowContext(ctx, `SELECT payload FROM kv_documents WHERE namespace = ? AND key = ?`, namespace, key).Scan(&payload)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return payload, true, nil
}

// DeleteDocument 原子删除指定命名空间键。
func (s *Store) DeleteDocument(ctx context.Context, namespace, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil {
		return fmt.Errorf("%s", i18n.T("core.persistence.dbClosed"))
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.ExecContext(ctx, `DELETE FROM kv_documents WHERE namespace = ? AND key = ?`, namespace, key); err != nil {
		return err
	}
	return tx.Commit()
}

// DocumentEntry 表示 kv_documents 中的单条 JSON 记录。
type DocumentEntry struct {
	Key       string `json:"key"`
	Payload   string `json:"payload"`
	UpdatedAt int64  `json:"updatedAt"`
}

// ListDocuments 按命名空间与可选键前缀列出轻量 JSON 文档（走 WAL 并发只读连接池）。
func (s *Store) ListDocuments(ctx context.Context, namespace, keyPrefix string) ([]DocumentEntry, error) {
	s.mu.RLock()
	rdb := s.ReadDB()
	s.mu.RUnlock()
	if rdb == nil {
		return nil, fmt.Errorf("%s", i18n.T("core.persistence.dbClosed"))
	}
	var (
		rows *sql.Rows
		err  error
	)
	if keyPrefix == "" {
		rows, err = rdb.QueryContext(ctx, `SELECT key, payload, updated_at FROM kv_documents WHERE namespace = ? ORDER BY key ASC`, namespace)
	} else {
		rows, err = rdb.QueryContext(ctx, `SELECT key, payload, updated_at FROM kv_documents WHERE namespace = ? AND key LIKE ? ESCAPE '\' ORDER BY key ASC`, namespace, escapeLikePrefix(keyPrefix)+"%")
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]DocumentEntry, 0, 16)
	for rows.Next() {
		var item DocumentEntry
		if scanErr := rows.Scan(&item.Key, &item.Payload, &item.UpdatedAt); scanErr != nil {
			return nil, scanErr
		}
		out = append(out, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) isAllowedTraceKeyLocked(key string) bool {
	if _, ok := s.allowed[key]; ok {
		return true
	}
	for _, dp := range s.dynamicPrefixes {
		if matchDynamicTraceKey(key, dp) {
			return true
		}
	}
	return false
}

func matchDynamicTraceKey(key, prefix string) bool {
	if !strings.HasPrefix(key, prefix) || len(key) <= len(prefix) || len(key) > 96 {
		return false
	}
	for i := len(prefix); i < len(key); i++ {
		c := key[i]
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

func escapeLikePrefix(s string) string {
	var b []byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '%' || c == '_' || c == '\\' {
			b = append(b, '\\')
		}
		b = append(b, c)
	}
	return string(b)
}
