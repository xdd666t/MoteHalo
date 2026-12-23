package convdb

import (
	"database/sql"
	"os"
	"strings"

	"motehalo/backend/internal/ai/spi"
)

const agStepStatusRunning = 2

// tailCursor 保存单个活跃会话 SQLite 库的增量读取游标，避免每次 WAL 变更对 31MB+ 会话库全表重扫。
type tailCursor struct {
	lastGenIdx         int
	lastStepIdx        int
	lastDBSize         int64
	projName           string
	projPath           string
	knownExecEnum      int64
	timings            map[int]StepTiming
	eventsByID         map[string]spi.UsageEvent
	coveredSteps       map[int]struct{}
	coveredReqIDs      map[string]struct{}
	pendingCheckpoints map[int]struct{}
	modelHints         []stepModelHint
	lastStepActive     bool
	lastStepErr        string
	hasStepType        bool
	hasStepStatus      bool
	hasStepPayload     bool
	hasStepErrDetails  bool
}

func probeStepSchema(db *sql.DB) (hasStepType, hasStatus, hasPayload, hasErrDetails bool) {
	rows, err := db.Query("PRAGMA table_info(steps)")
	if err != nil {
		return false, false, false, false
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
		case "step_type":
			hasStepType = true
		case "status":
			hasStatus = true
		case "step_payload":
			hasPayload = true
		case "error_details":
			hasErrDetails = true
		}
	}
	return hasStepType, hasStatus, hasPayload, hasErrDetails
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
	stepErrs, newCPs, stepOK := advanceStepsIncremental(db, cur)
	if !stepOK {
		s.evictROConn(dbPath)
		return nil, nil, cur, false, nil, false
	}
	newEvents, genOK := advanceGenMetadataIncremental(db, conversationID, cur)
	if !genOK {
		s.evictROConn(dbPath)
		return nil, nil, cur, false, nil, false
	}
	if len(newCPs) > 0 {
		newEvents = appendIncrementalCheckpoints(db, conversationID, cur, newCPs, newEvents)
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
	snap, fullOK := readConversationDBSnapshotFromConn(db, conversationID)
	if !fullOK {
		return nil, nil, prev, false, nil, false
	}
	built := buildConvTailCursor(db, dbSize, snap)
	return snap.events, snap.events, built, built.lastStepActive, nil, true
}

func advanceStepsIncremental(db *sql.DB, cur *tailCursor) ([]string, []CheckpointRow, bool) {
	if cur.hasStepStatus {
		return advanceStatusStepsIncremental(db, cur)
	}
	cps, ok := advanceMetadataStepsIncremental(db, cur)
	return nil, cps, ok
}

func advanceStatusStepsIncremental(db *sql.DB, cur *tailCursor) ([]string, []CheckpointRow, bool) {
	typeExpr := "0"
	if cur.hasStepType {
		typeExpr = "COALESCE(step_type, 0)"
	}
	errExpr := "''"
	if cur.hasStepErrDetails {
		errExpr = "COALESCE(error_details, '')"
	}
	query := "SELECT idx, " + typeExpr + ", status, metadata, " + errExpr + " FROM steps WHERE idx > ? ORDER BY idx"
	var stepErrs []string
	var cpRows []CheckpointRow
	seenCP := make(map[int]bool)
	sRows, sErr := db.Query(query, cur.lastStepIdx)
	if sErr != nil {
		return nil, nil, strings.Contains(strings.ToLower(sErr.Error()), "no such table")
	}
	for sRows.Next() {
		var idx, stepType, status int
		var meta []byte
		var errDet string
		if sRows.Scan(&idx, &stepType, &status, &meta, &errDet) != nil {
			continue
		}
		m, t := decodeStepTiming(meta)
		cur.timings[idx] = t
		if cur.hasStepType && stepType == 23 {
			cpRows = append(cpRows, CheckpointRow{Idx: idx, Status: status, Meta: m, Timing: t})
			seenCP[idx] = true
			if isCheckpointPending(true, status, t) {
				cur.pendingCheckpoints[idx] = struct{}{}
			}
		}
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
	cpRows = refreshPendingCheckpoints(db, cur, seenCP, cpRows)
	return stepErrs, cpRows, true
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

func advanceMetadataStepsIncremental(db *sql.DB, cur *tailCursor) ([]CheckpointRow, bool) {
	typeExpr := "0"
	if cur.hasStepType {
		typeExpr = "COALESCE(step_type, 0)"
	}
	sRows, sErr := db.Query("SELECT idx, "+typeExpr+", metadata FROM steps WHERE idx > ? ORDER BY idx", cur.lastStepIdx)
	if sErr != nil {
		return nil, strings.Contains(strings.ToLower(sErr.Error()), "no such table")
	}
	var cpRows []CheckpointRow
	seenCP := make(map[int]bool)
	for sRows.Next() {
		var idx, stepType int
		var meta []byte
		if sRows.Scan(&idx, &stepType, &meta) != nil {
			continue
		}
		m, t := decodeStepTiming(meta)
		cur.timings[idx] = t
		if cur.hasStepType && stepType == 23 {
			cpRows = append(cpRows, CheckpointRow{Idx: idx, Meta: m, Timing: t})
			seenCP[idx] = true
			if isCheckpointPending(false, 0, t) {
				cur.pendingCheckpoints[idx] = struct{}{}
			}
		}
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
	cpRows = refreshPendingCheckpoints(db, cur, seenCP, cpRows)
	return cpRows, true
}

func isCheckpointPending(hasStatus bool, status int, t StepTiming) bool {
	if hasStatus {
		return status == agStepStatusRunning
	}
	return t.Finished == nil && t.Completed == nil
}

func refreshPendingCheckpoints(db *sql.DB, cur *tailCursor, seen map[int]bool, cpRows []CheckpointRow) []CheckpointRow {
	for idx := range cur.pendingCheckpoints {
		if seen[idx] {
			continue
		}
		var status int
		var meta []byte
		var qErr error
		if cur.hasStepStatus {
			qErr = db.QueryRow("SELECT status, metadata FROM steps WHERE idx = ?", idx).Scan(&status, &meta)
		} else {
			qErr = db.QueryRow("SELECT metadata FROM steps WHERE idx = ?", idx).Scan(&meta)
		}
		if qErr != nil {
			continue
		}
		m, t := decodeStepTiming(meta)
		cur.timings[idx] = t
		cpRows = append(cpRows, CheckpointRow{Idx: idx, Status: status, Meta: m, Timing: t})
		if !isCheckpointPending(cur.hasStepStatus, status, t) {
			delete(cur.pendingCheckpoints, idx)
		}
	}
	return cpRows
}

func appendIncrementalCheckpoints(db *sql.DB, conversationID string, cur *tailCursor, cpRows []CheckpointRow, newEvents []spi.UsageEvent) []spi.UsageEvent {
	resolveModel := func(stepIdx int, mEnum int64) string {
		return resolvePrecedingModel(cur.modelHints, stepIdx, mEnum)
	}
	extracted := ExtractCheckpointEvents(db, cpRows, cur.coveredSteps, cur.coveredReqIDs, resolveModel, conversationID, cur.projName, cur.projPath, cur.hasStepStatus, cur.hasStepPayload)
	for _, ev := range extracted {
		if prevEv, existed := cur.eventsByID[ev.ID]; existed && usageEventMeaningfullyEqual(prevEv, ev) {
			continue
		}
		cur.eventsByID[ev.ID] = ev
		newEvents = append(newEvents, ev)
	}
	return newEvents
}

func advanceGenMetadataIncremental(db *sql.DB, conversationID string, cur *tailCursor) ([]spi.UsageEvent, bool) {
	fromGenIdx := max(-1, cur.lastGenIdx-1)
	rows, qErr := db.Query("SELECT idx, data FROM gen_metadata WHERE idx >= ? ORDER BY idx", fromGenIdx)
	if qErr != nil {
		return nil, strings.Contains(strings.ToLower(qErr.Error()), "no such table")
	}
	type rawGenRow struct {
		idx int
		raw []byte
	}
	var pending []rawGenRow
	for rows.Next() {
		var r rawGenRow
		if rows.Scan(&r.idx, &r.raw) != nil {
			continue
		}
		pending = append(pending, r)
	}
	// 单连接 SQLite 池必须在发起 ensureGenStepTimings 二次 QueryRow 前关闭游标，避免死锁阻塞 15s。
	_ = rows.Close()
	if rows.Err() != nil {
		return nil, false
	}
	var newEvents []spi.UsageEvent
	for _, r := range pending {
		if r.idx > cur.lastGenIdx {
			cur.lastGenIdx = r.idx
		}
		g := decodeGenMetadataRow(r.idx, r.raw)
		recordIncrementalGenHints(cur, g)
		ensureGenStepTimings(db, cur, g.steps)
		ev, valid := buildGenUsageEvent(g, conversationID, cur.projName, cur.projPath, cur.knownExecEnum, cur.timings, true)
		if cur.knownExecEnum == 0 && g.execEnum > 0 {
			cur.knownExecEnum = g.execEnum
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

func recordIncrementalGenHints(cur *tailCursor, g decodedGen) {
	maxStep := -1
	for _, si := range g.steps {
		cur.coveredSteps[si] = struct{}{}
		if si > maxStep {
			maxStep = si
		}
	}
	if g.req != "" {
		cur.coveredReqIDs[g.req] = struct{}{}
	}
	if g.model != "" && maxStep >= 0 {
		cur.modelHints = append(cur.modelHints, stepModelHint{step: maxStep, genIdx: g.idx, modelEnum: g.modelEnum, modelName: g.model})
	}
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

func ensureGenStepTimings(db *sql.DB, cur *tailCursor, steps []int) {
	for _, si := range steps {
		if t, ok := cur.timings[si]; ok && t.Created != nil {
			continue
		}
		var meta []byte
		if db.QueryRow("SELECT metadata FROM steps WHERE idx = ?", si).Scan(&meta) == nil && len(meta) > 0 {
			_, cur.timings[si] = decodeStepTiming(meta)
		}
	}
}

func buildConvTailCursor(db *sql.DB, dbSize int64, snap convDBSnapshot) *tailCursor {
	hasType, hasStatus, hasPayload, hasErrDetails := probeStepSchema(db)
	timings := snap.timings
	if timings == nil {
		timings = make(map[int]StepTiming, 16)
	}
	coveredSteps := snap.coveredSteps
	if coveredSteps == nil {
		coveredSteps = make(map[int]struct{}, len(snap.events)*2)
	}
	coveredReqIDs := snap.coveredReqIDs
	if coveredReqIDs == nil {
		coveredReqIDs = make(map[string]struct{}, len(snap.events))
	}
	cur := &tailCursor{
		lastGenIdx: -1, lastStepIdx: -1, lastDBSize: dbSize,
		projName: snap.projName, projPath: snap.projPath, knownExecEnum: snap.knownExecEnum,
		timings: timings, eventsByID: make(map[string]spi.UsageEvent, len(snap.events)),
		coveredSteps: coveredSteps, coveredReqIDs: coveredReqIDs,
		pendingCheckpoints: make(map[int]struct{}), modelHints: snap.modelHints,
		hasStepType: hasType, hasStepStatus: hasStatus, hasStepPayload: hasPayload, hasStepErrDetails: hasErrDetails,
	}
	for _, ev := range snap.events {
		cur.eventsByID[ev.ID] = ev
	}
	for _, cp := range snap.cpRows {
		if _, covered := cur.coveredSteps[cp.Idx]; !covered && isCheckpointPending(hasStatus, cp.Status, cp.Timing) {
			cur.pendingCheckpoints[cp.Idx] = struct{}{}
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
