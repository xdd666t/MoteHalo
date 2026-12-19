package convdb

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"

	"motehalo/backend/internal/ai/spi"
)

const agStepStatusRunning = 2

// tailCursor 保存单个活跃会话 SQLite 库的增量读取游标，避免每次 WAL 变更对 31MB+ 会话库全表重扫。
type tailCursor struct {
	lastGenIdx        int
	lastStepIdx       int
	lastDBSize        int64
	projName          string
	projPath          string
	knownExecEnum     int64
	timings           map[int]StepTiming
	eventsByID        map[string]spi.UsageEvent
	lastStepActive    bool
	lastStepErr       string
	hasStepStatus     bool
	hasStepErrDetails bool
}

func probeStepSchema(db *sql.DB) (hasStatus, hasErrDetails bool) {
	rows, err := db.Query("PRAGMA table_info(steps)")
	if err != nil {
		return false, false
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, colType string
		var notNull, pk int
		var dflt sql.NullString
		if rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk) != nil {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "status":
			hasStatus = true
		case "error_details":
			hasErrDetails = true
		}
	}
	return hasStatus, hasErrDetails
}

// readConversationDBIncremental 在存在游标且库未缩容/重建时通过短生命周期常驻 RO 连接与原地游标更新，
// 仅拉取 WHERE idx > lastIdx 的增量行（含 steps.status 与 steps.error_details）。
func (s *Scanner) readConversationDBIncremental(dbPath, conversationID string, cur *tailCursor) (newEvents []spi.UsageEvent, allEvents []spi.UsageEvent, nextCur *tailCursor, turnActive bool, stepErrs []string, ok bool) {
	st, err := os.Stat(dbPath)
	if err != nil || st.IsDir() || st.Size() > convMaxSQLiteBytes {
		return nil, nil, cur, false, nil, false
	}
	if cur == nil || st.Size() < cur.lastDBSize {
		return s.readIncrementalBaseline(dbPath, conversationID, st.Size(), cur)
	}
	db, openErr := s.acquireROConn(dbPath)
	if openErr != nil {
		return nil, nil, cur, false, nil, false
	}
	cur.lastDBSize = st.Size()
	stepErrs, stepOK := advanceStepsIncremental(db, cur)
	if !stepOK {
		s.evictROConn(dbPath)
		return nil, nil, cur, false, nil, false
	}
	newEvents, genOK := advanceGenMetadataIncremental(db, conversationID, cur)
	if !genOK {
		s.evictROConn(dbPath)
		return nil, nil, cur, false, nil, false
	}
	if len(newEvents) > 0 {
		allEvents = make([]spi.UsageEvent, 0, len(cur.eventsByID))
		for _, ev := range cur.eventsByID {
			allEvents = append(allEvents, ev)
		}
	}
	return newEvents, allEvents, cur, cur.lastStepActive, stepErrs, true
}

func (s *Scanner) readIncrementalBaseline(dbPath, conversationID string, dbSize int64, prev *tailCursor) ([]spi.UsageEvent, []spi.UsageEvent, *tailCursor, bool, []string, bool) {
	s.evictROConn(dbPath)
	db, cleanup, openErr := openDirectReadOnlySQLite(dbPath)
	if openErr != nil {
		db, cleanup, openErr = openReadOnlySQLiteCopy(dbPath)
		if openErr != nil {
			return nil, nil, prev, false, nil, false
		}
	}
	defer cleanup()
	all, fullOK := readConversationDBEventsFromConn(db, conversationID)
	if !fullOK {
		return nil, nil, prev, false, nil, false
	}
	built := buildConvTailCursor(db, dbSize, all)
	return all, all, built, built.lastStepActive, nil, true
}

func advanceStepsIncremental(db *sql.DB, cur *tailCursor) ([]string, bool) {
	if cur.hasStepStatus {
		return advanceStatusStepsIncremental(db, cur)
	}
	return nil, advanceMetadataStepsIncremental(db, cur)
}

func advanceStatusStepsIncremental(db *sql.DB, cur *tailCursor) ([]string, bool) {
	query := "SELECT idx, status, metadata, '' FROM steps WHERE idx > ? ORDER BY idx"
	if cur.hasStepErrDetails {
		query = "SELECT idx, status, metadata, COALESCE(error_details, '') FROM steps WHERE idx > ? ORDER BY idx"
	}
	var stepErrs []string
	sRows, sErr := db.Query(query, cur.lastStepIdx)
	if sErr != nil {
		return nil, strings.Contains(strings.ToLower(sErr.Error()), "no such table")
	}
	for sRows.Next() {
		var idx, status int
		var meta []byte
		var errDet string
		if sRows.Scan(&idx, &status, &meta, &errDet) != nil {
			continue
		}
		_, cur.timings[idx] = decodeStepTiming(meta)
		trimmedErr := strings.TrimSpace(errDet)
		if trimmedErr != "" {
			stepErrs = append(stepErrs, trimmedErr)
		}
		if idx > cur.lastStepIdx {
			cur.lastStepIdx = idx
			cur.lastStepActive = (status == agStepStatusRunning)
			cur.lastStepErr = trimmedErr
		}
	}
	_ = sRows.Close()
	if extraErr := refreshLastStatusStep(db, cur); extraErr != "" {
		stepErrs = append(stepErrs, extraErr)
	}
	return stepErrs, true
}

func refreshLastStatusStep(db *sql.DB, cur *tailCursor) string {
	if cur.lastStepIdx < 0 {
		return ""
	}
	lastQ := "SELECT status, metadata, '' FROM steps WHERE idx = ?"
	if cur.hasStepErrDetails {
		lastQ = "SELECT status, metadata, COALESCE(error_details, '') FROM steps WHERE idx = ?"
	}
	var status int
	var meta []byte
	var errDet string
	if db.QueryRow(lastQ, cur.lastStepIdx).Scan(&status, &meta, &errDet) != nil {
		return ""
	}
	if len(meta) > 0 {
		_, cur.timings[cur.lastStepIdx] = decodeStepTiming(meta)
	}
	trimmedErr := strings.TrimSpace(errDet)
	var newlySeen string
	if trimmedErr != "" && trimmedErr != cur.lastStepErr {
		newlySeen = trimmedErr
	}
	cur.lastStepErr = trimmedErr
	cur.lastStepActive = (status == agStepStatusRunning)
	return newlySeen
}

func advanceMetadataStepsIncremental(db *sql.DB, cur *tailCursor) bool {
	sRows, sErr := db.Query("SELECT idx, metadata FROM steps WHERE idx > ? ORDER BY idx", cur.lastStepIdx)
	if sErr != nil {
		return strings.Contains(strings.ToLower(sErr.Error()), "no such table")
	}
	for sRows.Next() {
		var idx int
		var meta []byte
		if sRows.Scan(&idx, &meta) != nil {
			continue
		}
		_, t := decodeStepTiming(meta)
		cur.timings[idx] = t
		if idx > cur.lastStepIdx {
			cur.lastStepIdx = idx
			cur.lastStepActive = (t.Finished == nil && t.Completed == nil)
		}
	}
	_ = sRows.Close()
	if cur.lastStepIdx >= 0 {
		var meta []byte
		if db.QueryRow("SELECT metadata FROM steps WHERE idx = ?", cur.lastStepIdx).Scan(&meta) == nil && len(meta) > 0 {
			_, t := decodeStepTiming(meta)
			cur.timings[cur.lastStepIdx] = t
			cur.lastStepActive = (t.Finished == nil && t.Completed == nil)
		}
	}
	return true
}

func advanceGenMetadataIncremental(db *sql.DB, conversationID string, cur *tailCursor) ([]spi.UsageEvent, bool) {
	fromGenIdx := max(-1, cur.lastGenIdx-1)
	rows, qErr := db.Query("SELECT idx, data FROM gen_metadata WHERE idx >= ? ORDER BY idx", fromGenIdx)
	if qErr != nil {
		return nil, strings.Contains(strings.ToLower(qErr.Error()), "no such table")
	}
	defer rows.Close()
	var newEvents []spi.UsageEvent
	for rows.Next() {
		var idx int
		var raw []byte
		if rows.Scan(&idx, &raw) != nil {
			continue
		}
		if idx > cur.lastGenIdx {
			cur.lastGenIdx = idx
		}
		ev, execEnum, valid := decodeSingleAGGenEvent(idx, raw, conversationID, cur.projName, cur.projPath, cur.knownExecEnum, cur.timings)
		if cur.knownExecEnum == 0 && execEnum > 0 {
			cur.knownExecEnum = execEnum
		}
		if !valid {
			continue
		}
		if prevEv, existed := cur.eventsByID[ev.ID]; existed && usageEventMeaningfullyEqual(prevEv, ev) {
			continue
		}
		cur.eventsByID[ev.ID] = ev
		newEvents = append(newEvents, ev)
	}
	return newEvents, true
}

func usageEventMeaningfullyEqual(a, b spi.UsageEvent) bool {
	return a.TimestampMs == b.TimestampMs &&
		a.Model == b.Model &&
		a.InputTokens == b.InputTokens &&
		a.CacheReadTokens == b.CacheReadTokens &&
		a.OutputTokens == b.OutputTokens &&
		a.ThinkingTokens == b.ThinkingTokens &&
		a.ResponseTokens == b.ResponseTokens &&
		a.Status == b.Status &&
		a.Error == b.Error &&
		len(a.RetryErrors) == len(b.RetryErrors)
}

func buildConvTailCursor(db *sql.DB, dbSize int64, allEvents []spi.UsageEvent) *tailCursor {
	hasStatus, hasErrDetails := probeStepSchema(db)
	cur := &tailCursor{
		lastGenIdx:        -1,
		lastStepIdx:       -1,
		lastDBSize:        dbSize,
		timings:           make(map[int]StepTiming, 16),
		eventsByID:        make(map[string]spi.UsageEvent, len(allEvents)),
		hasStepStatus:     hasStatus,
		hasStepErrDetails: hasErrDetails,
	}
	for _, ev := range allEvents {
		cur.eventsByID[ev.ID] = ev
		if cur.projName == "" && ev.ProjectName != "" {
			cur.projName = ev.ProjectName
			cur.projPath = ev.ProjectPath
		}
	}
	var maxGen sql.NullInt64
	if db.QueryRow("SELECT MAX(idx) FROM gen_metadata").Scan(&maxGen) == nil && maxGen.Valid {
		cur.lastGenIdx = int(maxGen.Int64)
	}
	var maxStep sql.NullInt64
	if db.QueryRow("SELECT MAX(idx) FROM steps").Scan(&maxStep) == nil && maxStep.Valid {
		cur.lastStepIdx = int(maxStep.Int64)
		initCursorLastStep(db, cur)
	}
	return cur
}

func initCursorLastStep(db *sql.DB, cur *tailCursor) {
	if cur.hasStepStatus {
		_ = refreshLastStatusStep(db, cur)
		return
	}
	var meta []byte
	if db.QueryRow("SELECT metadata FROM steps WHERE idx = ?", cur.lastStepIdx).Scan(&meta) == nil && len(meta) > 0 {
		_, t := decodeStepTiming(meta)
		cur.timings[cur.lastStepIdx] = t
		cur.lastStepActive = (t.Finished == nil && t.Completed == nil)
	}
}

// mergeNewEventsDESC 将少量新增事件按时间倒序插入已排序的 cached 切片，避免每步重建 20k Map 与全量 sort.Slice。
func mergeNewEventsDESC(existing []spi.UsageEvent, incoming []spi.UsageEvent) []spi.UsageEvent {
	if len(incoming) == 0 {
		return existing
	}
	out := existing
	for _, ev := range incoming {
		dupIdx, insertAt := findEventInsertPos(out, ev)
		if dupIdx >= 0 {
			out[dupIdx] = ev
			continue
		}
		out = append(out, spi.UsageEvent{})
		copy(out[insertAt+1:], out[insertAt:])
		out[insertAt] = ev
	}
	return out
}

func findEventInsertPos(out []spi.UsageEvent, ev spi.UsageEvent) (dupIdx, insertAt int) {
	dupIdx, insertAt = -1, len(out)
	for i := range out {
		if out[i].ID == ev.ID {
			return i, insertAt
		}
		if insertAt == len(out) && (ev.TimestampMs > out[i].TimestampMs || (ev.TimestampMs == out[i].TimestampMs && ev.ID < out[i].ID)) {
			insertAt = i
		}
		if i >= 64 && insertAt < len(out) && out[i].TimestampMs < ev.TimestampMs {
			break
		}
	}
	return dupIdx, insertAt
}

func decodeSingleAGGenEvent(idx int, raw []byte, conversationID, projName, projPath string, knownExecEnum int64, timings map[int]StepTiming) (spi.UsageEvent, int64, bool) {
	g := decodeGenMetadataRow(idx, raw)
	ev, ok := buildGenUsageEvent(g, conversationID, projName, projPath, knownExecEnum, timings, true)
	return ev, g.execEnum, ok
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
	if len(allEvs) > 0 {
		ent := FileEntry{Stamp: stamp, Events: allEvs}
		s.fileCache[cacheKey] = ent
		delta.Upserts[cacheKey] = ent
	}
	changed := len(incNew) > 0 || s.cached == nil
	s.mu.Unlock()
	return incNew, activeNow, wasActive && !activeNow, errMsgs, changed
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
