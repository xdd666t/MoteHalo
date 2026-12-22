package convdb

import (
	"path/filepath"
	"sort"
	"strings"

	"motehalo/backend/internal/ai/spi"
)

// mergeNewEventsDESC 将少量新增或时间发生变更的事件按 (TimestampMs DESC, ID ASC) 融合进已排序缓存。
func mergeNewEventsDESC(existing []spi.UsageEvent, incoming []spi.UsageEvent) []spi.UsageEvent {
	if len(incoming) == 0 {
		return existing
	}
	if len(existing) == 0 || len(incoming) > 32 {
		unique := make(map[string]spi.UsageEvent, len(existing)+len(incoming))
		for _, ev := range existing {
			unique[ev.ID] = ev
		}
		for _, ev := range incoming {
			unique[ev.ID] = ev
		}
		return sortUniqueEventsDESC(unique)
	}
	out := existing
	for _, ev := range incoming {
		dupIdx := -1
		for i := range out {
			if out[i].ID == ev.ID {
				dupIdx = i
				break
			}
		}
		if dupIdx >= 0 {
			if out[dupIdx].TimestampMs == ev.TimestampMs {
				out[dupIdx] = ev
				continue
			}
			copy(out[dupIdx:], out[dupIdx+1:])
			out = out[:len(out)-1]
		}
		insertAt := sort.Search(len(out), func(i int) bool {
			return ev.TimestampMs > out[i].TimestampMs || (ev.TimestampMs == out[i].TimestampMs && ev.ID < out[i].ID)
		})
		out = append(out, spi.UsageEvent{})
		copy(out[insertAt+1:], out[insertAt:])
		out[insertAt] = ev
	}
	return out
}

// IngestChangedPaths 仅对 OS 内核监听器上报的 1-2 个变更会话库做增量读取与缓存融合（0 次全目录 ReadDir）。
func (s *Scanner) IngestChangedPaths(changedPaths []string, nowMs int64) (newEvents []spi.UsageEvent, turnActive bool, turnCompleted bool, errMsgs []string) {
	if s == nil || len(changedPaths) == 0 {
		return nil, false, false, nil
	}
	s.ingestMu.Lock()
	defer s.ingestMu.Unlock()
	s.ensureLoaded()

	dbPaths := normalizeChangedDBPaths(changedPaths)
	if len(dbPaths) == 0 {
		return nil, false, false, nil
	}
	delta := CacheDelta{
		Upserts:         make(map[string]FileEntry, len(dbPaths)),
		ArchiveUpserts:  make(map[string][]spi.UsageEvent),
		ArchivePruneMin: nowMs - convArchiveRetMs,
	}
	anyChanged := false
	for _, dbPath := range dbPaths {
		evs, active, completed, errs, changed := s.ingestSingleChangedDB(dbPath, nowMs, &delta)
		if active {
			turnActive = true
		}
		if completed {
			turnCompleted = true
		}
		errMsgs = append(errMsgs, errs...)
		newEvents = append(newEvents, evs...)
		if changed {
			anyChanged = true
		}
	}
	if anyChanged {
		s.publishIngestedEvents(newEvents, nowMs, delta)
	}
	return newEvents, turnActive, turnCompleted, errMsgs
}

func normalizeChangedDBPaths(changedPaths []string) []string {
	dbPaths := make([]string, 0, len(changedPaths))
	seen := make(map[string]struct{}, len(changedPaths))
	for _, raw := range changedPaths {
		p := filepath.Clean(strings.TrimSpace(raw))
		if p == "" {
			continue
		}
		low := strings.ToLower(p)
		switch {
		case strings.HasSuffix(low, ".db-wal"), strings.HasSuffix(low, ".db-shm"):
			p = p[:len(p)-4]
		case strings.HasSuffix(low, ".db"):
		default:
			continue
		}
		if !ReConvDBFile.MatchString(filepath.Base(p)) {
			continue
		}
		lk := strings.ToLower(p)
		if _, dup := seen[lk]; dup {
			continue
		}
		seen[lk] = struct{}{}
		dbPaths = append(dbPaths, p)
	}
	return dbPaths
}

func (s *Scanner) ingestSingleChangedDB(dbPath string, nowMs int64, delta *CacheDelta) ([]spi.UsageEvent, bool, bool, []string, bool) {
	cacheKey := strings.ToLower(filepath.ToSlash(dbPath))
	convID := strings.TrimSuffix(filepath.Base(dbPath), ".db")
	stamp := convFileStamp(dbPath) + "|" + convFileStamp(dbPath+"-wal")

	s.mu.Lock()
	prevCur := s.tailCursors[cacheKey]
	wasActive := prevCur != nil && prevCur.lastStepActive
	s.mu.Unlock()

	isColdBaseline := prevCur == nil
	incNew, allEvs, nextCur, activeNow, stepErrs, ok := s.readConversationDBIncremental(dbPath, convID, prevCur)
	if !ok {
		return nil, false, false, nil, false
	}
	errMsgs := collectFreshIngestErrors(stepErrs, incNew, isColdBaseline, nowMs)

	s.mu.Lock()
	if s.tailCursors == nil {
		s.tailCursors = make(map[string]*tailCursor)
	}
	s.tailCursors[cacheKey] = nextCur
	accKey, srcScope := s.resolveIngestPathMetaLocked(dbPath)
	if len(allEvs) > 0 {
		ent := FileEntry{Stamp: stamp, Events: allEvs}
		s.fileCache[cacheKey] = ent
		delta.Upserts[cacheKey] = ent
	}
	changed := len(incNew) > 0 || s.cached == nil
	s.mu.Unlock()
	taggedNew := applyIngestSourceMeta(incNew, accKey, srcScope)
	return taggedNew, activeNow, wasActive && !activeNow, errMsgs, changed
}

func (s *Scanner) resolveIngestPathMetaLocked(dbPath string) (string, string) {
	dataDir := filepath.Clean(filepath.Dir(filepath.Dir(dbPath)))
	for _, b := range s.cachedDirs {
		if strings.EqualFold(filepath.Clean(b.Dir), dataDir) {
			return b.AccountKey, b.SourceScope
		}
	}
	if cliDir := s.CLIDataDir(); cliDir != "" && strings.EqualFold(dataDir, cliDir) {
		return "", "cli"
	}
	return "", ""
}

func applyIngestSourceMeta(events []spi.UsageEvent, accKey, srcScope string) []spi.UsageEvent {
	if (accKey == "" && srcScope == "") || len(events) == 0 {
		return events
	}
	out := make([]spi.UsageEvent, len(events))
	for i, ev := range events {
		if accKey != "" {
			ev.AccountEmail = accKey
		}
		if srcScope != "" {
			ev.SourceScope = srcScope
		}
		out[i] = ev
	}
	return out
}

func collectFreshIngestErrors(stepErrs []string, incNew []spi.UsageEvent, isColdBaseline bool, nowMs int64) []string {
	errMsgs := append([]string(nil), stepErrs...)
	for _, ev := range incNew {
		// 冷启动基线全量建游标时跳过历史陈旧错误（仅放行 30s 内新鲜报错）。
		if isColdBaseline && (ev.TimestampMs <= 0 || nowMs-ev.TimestampMs > 30_000) {
			continue
		}
		if strings.TrimSpace(ev.Error) != "" {
			errMsgs = append(errMsgs, ev.Error)
		}
		errMsgs = append(errMsgs, ev.RetryErrors...)
	}
	return errMsgs
}

func (s *Scanner) publishIngestedEvents(newEvents []spi.UsageEvent, nowMs int64, delta CacheDelta) {
	s.mu.Lock()
	s.cached = mergeNewEventsDESC(s.cached, newEvents)
	s.revision++
	s.cachedFound = true
	s.lastScanAt = nowMs
	s.mu.Unlock()
	if len(delta.Upserts) > 0 {
		s.scheduleSaveDelta(delta)
	}
}
