package meter

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"mote/backend/internal/core/persistence"
)

// Log 在同一事务中合并网关与引擎观测，沿用原有 JSON 数组及保留上限。
type Log struct {
	mu        sync.Mutex
	root      string
	limit     int
	rows      []RequestLogRecord
	clearedAt int64
}

func NewLog(root string, limit int) *Log { return &Log{root: root, limit: limit} }

func (l *Log) load() error {
	if l.rows != nil || l.root == "" {
		return nil
	}
	raw, err := os.ReadFile(filepath.Join(l.root, "request_logs.json"))
	if errors.Is(err, os.ErrNotExist) {
		l.rows = []RequestLogRecord{}
		return nil
	}
	if err != nil {
		return err
	}
	var rows []RequestLogRecord
	if err = json.Unmarshal(raw, &rows); err != nil {
		return err
	}
	l.rows = rows[max(0, len(rows)-l.limit):]
	return nil
}

func (l *Log) save(rows []RequestLogRecord) error {
	if l.root != "" {
		if err := os.MkdirAll(l.root, 0700); err != nil {
			return err
		}
		raw, err := json.Marshal(rows)
		if err != nil {
			return err
		}
		if err = persistence.AtomicWriteFile(filepath.Join(l.root, "request_logs.json"), raw, 0600); err != nil {
			return err
		}
	}
	l.rows = rows
	return nil
}

func (l *Log) List() []RequestLogRecord {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.load() != nil {
		return nil
	}
	return slices.Clone(l.rows)
}

func (l *Log) Clear() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.save([]RequestLogRecord{}); err != nil {
		return err
	}
	l.clearedAt = time.Now().UnixMilli()
	return nil
}

func (l *Log) Merge(records []RequestLogRecord, engine bool) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.load(); err != nil {
		return false, err
	}
	rows := slices.Clone(l.rows)
	changed := false
	for _, rec := range records {
		if rec.TimestampMs <= 0 {
			rec.TimestampMs = time.Now().UnixMilli()
		}
		if rec.TimestampMs <= l.clearedAt {
			continue
		}
		if rec.ID == "" {
			rec.ID = "req_" + rand.Text()
		}
		idx := slices.IndexFunc(rows, func(old RequestLogRecord) bool { return old.ID == rec.ID })
		if idx < 0 {
			rows = append(rows, rec)
		} else {
			prev := rows[idx]
			if !engine {
				continue
			}
			if prev.TotalTokens > 0 && rec.TotalTokens == 0 {
				rec.InputTokens, rec.CachedTokens = prev.InputTokens, prev.CachedTokens
				rec.OutputTokens, rec.TotalTokens = prev.OutputTokens, prev.TotalTokens
				rec.Model, rec.EstimatedCostUSD = prev.Model, prev.EstimatedCostUSD
			}
			if rec.AccountID == "" {
				rec.AccountID, rec.AccountLabel = prev.AccountID, prev.AccountLabel
			}
			if prev.Outcome == rec.Outcome {
				rec.ErrorMessage = prev.ErrorMessage
			}
			if prev == rec {
				continue
			}
			rows[idx] = rec
		}
		changed = true
	}
	if !changed {
		return false, nil
	}
	return true, l.save(rows[max(0, len(rows)-l.limit):])
}
