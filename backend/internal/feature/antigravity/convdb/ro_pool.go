package convdb

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/ai/spi"
)

const (
	convROConnIdleTTL   = 15 * time.Second
	convROConnMaxOpen   = 4
	convDeltaFlushDelay = 2500 * time.Millisecond
)

func (s *Scanner) acquireROConn(dbPath string) (*sql.DB, error) {
	key := strings.ToLower(filepath.ToSlash(dbPath))
	now := time.Now()
	if db := s.reuseROConn(key, now); db != nil {
		return db, nil
	}
	dsn := "file:" + filepath.ToSlash(dbPath) + "?mode=ro&_pragma=busy_timeout(300)&_pragma=query_only(ON)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err = db.Ping(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s.storeROConn(key, db, now), nil
}

func (s *Scanner) reuseROConn(key string, now time.Time) *sql.DB {
	s.roMu.Lock()
	defer s.roMu.Unlock()
	if s.roConns == nil {
		s.roConns = make(map[string]*roSQLiteHandle)
		return nil
	}
	h, ok := s.roConns[key]
	if !ok || h == nil || h.db == nil {
		return nil
	}
	h.lastUsed = now
	s.scheduleROSweepLocked()
	return h.db
}

func (s *Scanner) storeROConn(key string, db *sql.DB, now time.Time) *sql.DB {
	s.roMu.Lock()
	defer s.roMu.Unlock()
	if prev, ok := s.roConns[key]; ok && prev != nil && prev.db != nil {
		_ = db.Close()
		prev.lastUsed = now
		s.scheduleROSweepLocked()
		return prev.db
	}
	if len(s.roConns) >= convROConnMaxOpen {
		s.evictOldestROConnLocked()
	}
	s.roConns[key] = &roSQLiteHandle{db: db, lastUsed: now}
	s.scheduleROSweepLocked()
	return db
}

func (s *Scanner) evictOldestROConnLocked() {
	var oldestKey string
	var oldestAt time.Time
	for k, h := range s.roConns {
		if oldestKey == "" || h.lastUsed.Before(oldestAt) {
			oldestKey = k
			oldestAt = h.lastUsed
		}
	}
	if oldestKey == "" {
		return
	}
	if old := s.roConns[oldestKey]; old != nil && old.db != nil {
		_ = old.db.Close()
	}
	delete(s.roConns, oldestKey)
}

func (s *Scanner) evictROConn(dbPath string) {
	if s == nil {
		return
	}
	key := strings.ToLower(filepath.ToSlash(dbPath))
	s.roMu.Lock()
	if h, ok := s.roConns[key]; ok {
		delete(s.roConns, key)
		if h != nil && h.db != nil {
			_ = h.db.Close()
		}
	}
	s.roMu.Unlock()
}

// CloseAllROConns 立即释放全部活跃会话的只读 SQLite 句柄（切号停启客户端前调用，杜绝 Windows 文件锁冲突）。
func (s *Scanner) CloseAllROConns() {
	if s == nil {
		return
	}
	s.roMu.Lock()
	if s.roSweepTimer != nil {
		s.roSweepTimer.Stop()
		s.roSweepTimer = nil
	}
	for k, h := range s.roConns {
		if h != nil && h.db != nil {
			_ = h.db.Close()
		}
		delete(s.roConns, k)
	}
	s.roMu.Unlock()
}

func (s *Scanner) scheduleROSweepLocked() {
	if s.roSweepTimer != nil {
		return
	}
	s.roSweepTimer = time.AfterFunc(convROConnIdleTTL, func() {
		now := time.Now()
		s.roMu.Lock()
		s.roSweepTimer = nil
		for k, h := range s.roConns {
			if h == nil || h.db == nil || now.Sub(h.lastUsed) >= convROConnIdleTTL {
				if h != nil && h.db != nil {
					_ = h.db.Close()
				}
				delete(s.roConns, k)
			}
		}
		if len(s.roConns) > 0 {
			s.scheduleROSweepLocked()
		}
		s.roMu.Unlock()
	})
}

func (s *Scanner) scheduleSaveDelta(delta CacheDelta) {
	if s == nil || s.store == nil || len(delta.Upserts) == 0 {
		return
	}
	s.flushMu.Lock()
	if s.pendingDelta == nil {
		s.pendingDelta = &CacheDelta{
			Upserts:         make(map[string]FileEntry, len(delta.Upserts)),
			ArchiveUpserts:  make(map[string][]spi.UsageEvent),
			ArchivePruneMin: delta.ArchivePruneMin,
		}
	}
	for k, v := range delta.Upserts {
		s.pendingDelta.Upserts[k] = v
	}
	if delta.ArchivePruneMin > s.pendingDelta.ArchivePruneMin {
		s.pendingDelta.ArchivePruneMin = delta.ArchivePruneMin
	}
	if s.flushTimer == nil {
		s.flushTimer = time.AfterFunc(convDeltaFlushDelay, func() {
			s.FlushPendingDelta()
		})
	}
	s.flushMu.Unlock()
}

// FlushPendingDelta 立即落盘合并后的增量缓存（异步冷路径或停机前调用）。
func (s *Scanner) FlushPendingDelta() {
	if s == nil || s.store == nil {
		return
	}
	s.flushMu.Lock()
	if s.flushTimer != nil {
		s.flushTimer.Stop()
		s.flushTimer = nil
	}
	d := s.pendingDelta
	s.pendingDelta = nil
	s.flushMu.Unlock()
	if d != nil && len(d.Upserts) > 0 {
		s.store.SaveDelta(*d)
	}
}

func parseConvCandidatesConcurrent(ctx context.Context, jobs []convFileCandidate) []convParseResult {
	n := len(jobs)
	if n == 0 {
		return nil
	}
	results := make([]convParseResult, n)
	if n == 1 {
		evs, ok := readConversationDBEvents(jobs[0].dbPath, jobs[0].convID)
		results[0] = convParseResult{cand: jobs[0], events: evs, ok: ok}
		return results
	}
	workers := min(max(runtime.NumCPU(), 2), 6, n)
	idxCh := make(chan int, n)
	for i := 0; i < n; i++ {
		idxCh <- i
	}
	close(idxCh)

	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for idx := range idxCh {
				if ctx != nil && ctx.Err() != nil {
					return
				}
				cand := jobs[idx]
				evs, ok := readConversationDBEvents(cand.dbPath, cand.convID)
				results[idx] = convParseResult{cand: cand, events: evs, ok: ok}
			}
		}()
	}
	wg.Wait()
	return results
}

func convFileStampFromEntry(path string, ent os.DirEntry) string {
	if ent != nil {
		if st, err := ent.Info(); err == nil {
			return fmt.Sprintf("%d:%d", st.ModTime().UnixMilli(), st.Size())
		}
	}
	return convFileStamp(path)
}

func convFileStamp(path string) string {
	st, err := os.Stat(path)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%d:%d", st.ModTime().UnixMilli(), st.Size())
}

func FileStamp(path string) string { return convFileStamp(path) }
