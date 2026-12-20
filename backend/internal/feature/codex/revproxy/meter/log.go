package meter

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"motehalo/backend/internal/core/i18n"
	_ "modernc.org/sqlite"
)

// Log maintains one transactional ledger per local gateway. The sidecar and
// observer may report the same execution in either order.
type Log struct {
	mu     sync.Mutex
	writer sync.Mutex
	root   string
	db     *sql.DB
	nextGC int64
}

func NewLog(root string) *Log { return &Log{root: root} }

func (l *Log) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.db == nil {
		return nil
	}
	err := l.db.Close()
	l.db = nil
	return err
}

const schema = `
CREATE TABLE IF NOT EXISTS meta(k TEXT PRIMARY KEY, v INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS requests(
 id TEXT PRIMARY KEY, ts INTEGER, outcome TEXT, client TEXT, account TEXT, model TEXT,
 latency INTEGER, ttft INTEGER, hit INTEGER, data BLOB NOT NULL);
CREATE INDEX IF NOT EXISTS latest ON requests(ts DESC,id DESC);
CREATE INDEX IF NOT EXISTS by_client ON requests(client,ts DESC,id DESC);
CREATE INDEX IF NOT EXISTS by_account ON requests(account,ts DESC,id DESC);
CREATE INDEX IF NOT EXISTS by_model ON requests(model,ts DESC,id DESC);
CREATE INDEX IF NOT EXISTS by_outcome ON requests(outcome,ts DESC,id DESC);
CREATE TABLE IF NOT EXISTS buckets(
 grain INTEGER, ts INTEGER, outcome TEXT, client TEXT, account TEXT, model TEXT,
 n INTEGER, input INTEGER, cached INTEGER, output INTEGER, tokens INTEGER, cost REAL, latency INTEGER, saved REAL, last INTEGER,
 PRIMARY KEY(grain,ts,outcome,client,account,model)) WITHOUT ROWID;`

func (l *Log) open() (*sql.DB, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.db != nil {
		return l.db, nil
	}
	dsn := ":memory:"
	if l.root != "" {
		if err := os.MkdirAll(l.root, 0700); err != nil {
			return nil, err
		}
		dsn = filepath.Join(l.root, "usage.sqlite") + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	if l.root == "" {
		db.SetMaxOpenConns(1)
	} else {
		// WAL 让历史查询与实时计量并行，写事务由 writer 串行化。
		db.SetMaxOpenConns(4)
	}
	if _, err = db.Exec(schema); err == nil {
		err = l.migrate(db)
	}
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	l.db = db
	return db, nil
}

func (l *Log) migrate(db *sql.DB) error {
	if l.root == "" {
		return nil
	}
	var migrated int
	if err := db.QueryRow("SELECT count(*) FROM meta WHERE k='migrated'").Scan(&migrated); err != nil || migrated > 0 {
		return err
	}
	raw, err := os.ReadFile(filepath.Join(l.root, "request_logs.json"))
	var rows []RequestLogRecord
	if err == nil {
		err = json.Unmarshal(raw, &rows)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%s: %w", i18n.T("codex.meterLegacyReadFailed"), err)
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var tokens int64
	for _, r := range rows {
		tokens += r.TotalTokens
		if _, err = upsert(tx, r, false); err != nil {
			return err
		}
	}
	var n int
	var total int64
	if err = tx.QueryRow("SELECT coalesce(sum(tokens),0) FROM buckets WHERE grain=1").Scan(&total); err != nil {
		return err
	}
	if err = tx.QueryRow("SELECT count(*) FROM requests").Scan(&n); err != nil {
		return err
	}
	if n != len(rows) || tokens != total {
		return errors.New(i18n.T("codex.meterReconcileFailed"))
	}
	if _, err = tx.Exec("INSERT INTO meta VALUES('migrated',?)", n); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	if raw != nil {
		return os.Remove(filepath.Join(l.root, "request_logs.json"))
	}
	return nil
}

func (l *Log) Clear() error {
	l.writer.Lock()
	defer l.writer.Unlock()
	db, err := l.open()
	if err != nil {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec("DELETE FROM requests;DELETE FROM buckets;INSERT OR REPLACE INTO meta VALUES('cleared',?)", time.Now().UnixMilli()); err != nil {
		return err
	}
	return tx.Commit()
}

func (l *Log) Merge(records []RequestLogRecord, engine bool) (bool, error) {
	l.writer.Lock()
	defer l.writer.Unlock()
	db, err := l.open()
	if err != nil {
		return false, err
	}
	tx, err := db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var cleared int64
	if err = tx.QueryRow("SELECT coalesce(max(v),0) FROM meta WHERE k='cleared'").Scan(&cleared); err != nil {
		return false, err
	}
	changed := false
	for _, r := range records {
		if r.TimestampMs <= 0 {
			r.TimestampMs = time.Now().UnixMilli()
		}
		if r.TimestampMs <= cleared {
			continue
		}
		ok, err := upsert(tx, r, engine)
		if err != nil {
			return false, err
		}
		changed = changed || ok
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	return changed, l.Prune(time.Now())
}

func (l *Log) Prune(now time.Time) error {
	db, err := l.open()
	if err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.UnixMilli() < l.nextGC {
		return nil
	}
	month, year := now.AddDate(0, 0, -30).UnixMilli(), now.AddDate(0, 0, -365).UnixMilli()
	if _, err = db.Exec("DELETE FROM requests WHERE ts<?", month); err != nil {
		return err
	}
	if _, err = db.Exec("DELETE FROM buckets WHERE grain=1 AND ts<?", month-60000); err != nil {
		return err
	}
	if _, err = db.Exec("DELETE FROM buckets WHERE grain IN (60,1440) AND ts<?", year-86400000); err != nil {
		return err
	}
	l.nextGC = now.Add(time.Hour).UnixMilli()
	return nil
}

func reconcile(prev, r RequestLogRecord, engine bool) RequestLogRecord {
	if !engine {
		prev, r = r, prev
	}
	if r.ClientID == "" {
		r.ClientID = prev.ClientID
	}
	if r.RequestModel == "" {
		r.RequestModel = prev.RequestModel
	}
	if prev.TotalTokens > 0 && r.TotalTokens == 0 {
		r.InputTokens, r.CachedTokens, r.OutputTokens = prev.InputTokens, prev.CachedTokens, prev.OutputTokens
		r.Model, r.EstimatedCostUSD, r.TotalTokens = prev.Model, prev.EstimatedCostUSD, prev.TotalTokens
	}
	if r.AccountID == "" {
		r.AccountID, r.AccountLabel = prev.AccountID, prev.AccountLabel
	}
	if prev.Outcome == "canceled" {
		r.Outcome = "canceled"
	}
	if prev.Outcome == r.Outcome && r.ErrorMessage == "" {
		r.ErrorMessage = prev.ErrorMessage
	}
	return r
}

func upsert(tx *sql.Tx, r RequestLogRecord, engine bool) (bool, error) {
	if r.ID == "" {
		r.ID = "req_" + rand.Text()
	}
	var raw []byte
	err := tx.QueryRow("SELECT data FROM requests WHERE id=?", r.ID).Scan(&raw)
	if err == nil {
		var prev RequestLogRecord
		if err = json.Unmarshal(raw, &prev); err != nil {
			return false, err
		}
		r = reconcile(prev, r, engine)
		if prev == r {
			return false, nil
		}
		if err = rollup(tx, prev, -1); err != nil {
			return false, err
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	raw, err = json.Marshal(r)
	if err != nil {
		return false, err
	}
	hit := int64(-1)
	if r.InputTokens > 0 {
		hit = r.CachedTokens * 100 / r.InputTokens
	}
	_, err = tx.Exec("INSERT OR REPLACE INTO requests VALUES(?,?,?,?,?,?,?,?,?,?)", r.ID, r.TimestampMs, r.Outcome, r.ClientID, r.AccountID, r.Model, r.LatencyMs, r.TTFTMs, hit, raw)
	if err != nil {
		return false, err
	}
	return true, rollup(tx, r, 1)
}

func dayStart(ts int64) int64 {
	t := time.UnixMilli(ts)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location()).UnixMilli()
}

func rollup(tx *sql.Tx, r RequestLogRecord, sign int64) error {
	for _, grain := range []int64{1, 60, 1440} {
		ts := r.TimestampMs / (grain * 60000) * (grain * 60000)
		if grain == 1440 {
			ts = dayStart(r.TimestampMs)
		}
		_, err := tx.Exec(`INSERT INTO buckets VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
 ON CONFLICT DO UPDATE SET n=n+excluded.n,input=input+excluded.input,cached=cached+excluded.cached,
 output=output+excluded.output,tokens=tokens+excluded.tokens,cost=cost+excluded.cost,
 latency=latency+excluded.latency,saved=saved+excluded.saved,last=max(last,excluded.last)`,
			grain, ts, r.Outcome, r.ClientID, r.AccountID, r.Model, sign, r.InputTokens*sign, r.CachedTokens*sign, r.OutputTokens*sign, r.TotalTokens*sign,
			r.EstimatedCostUSD*float64(sign), r.LatencyMs*sign, r.SavedUSD*float64(sign), r.TimestampMs)
		if err == nil && sign < 0 {
			_, err = tx.Exec("DELETE FROM buckets WHERE grain=? AND ts=? AND outcome=? AND client=? AND account=? AND model=? AND n=0", grain, ts, r.Outcome, r.ClientID, r.AccountID, r.Model)
		}
		if err != nil {
			return err
		}
	}
	return nil
}
