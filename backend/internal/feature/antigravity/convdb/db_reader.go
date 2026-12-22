package convdb

import (
	"database/sql"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/feature/antigravity/proto"
)

func hasActiveSQLiteSidecar(dbPath string) bool {
	for _, suf := range []string{"-wal", "-journal"} {
		if st, err := os.Stat(dbPath + suf); err == nil && !st.IsDir() && st.Size() > 0 {
			return true
		}
	}
	return false
}

// openDirectReadOnlySQLite 优先以只读零拷贝直开会话 SQLite：
// 1. 静止历史库（无活跃 WAL/Journal 且 3s 未修改）：使用 immutable=1 零锁直读；
// 2. 活跃写入库（存在 -wal 或近期写入）：使用标准 mode=ro 直接并发读最新已提交 WAL 帧；仅在锁死/异常时降级拷贝。
func openDirectReadOnlySQLite(dbPath string) (*sql.DB, func(), error) {
	st, err := os.Stat(dbPath)
	if err != nil || st.IsDir() || st.Size() > convMaxSQLiteBytes {
		return nil, nil, fmt.Errorf("invalid sqlite file")
	}
	isActive := time.Since(st.ModTime()) < 3*time.Second || hasActiveSQLiteSidecar(dbPath)
	dsn := "file:" + filepath.ToSlash(dbPath) + "?mode=ro&immutable=1&_pragma=busy_timeout(500)"
	if isActive {
		dsn = "file:" + filepath.ToSlash(dbPath) + "?mode=ro&_pragma=busy_timeout(300)&_pragma=query_only(ON)"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, nil, err
	}
	db.SetMaxOpenConns(1)
	if err = db.Ping(); err != nil {
		_ = db.Close()
		return nil, nil, err
	}
	return db, func() { _ = db.Close() }, nil
}

func openReadOnlySQLiteCopy(dbPath string) (*sql.DB, func(), error) {
	tmpDir, err := os.MkdirTemp("", "motehalo-ag-sqlite-*")
	if err != nil {
		return nil, nil, err
	}
	snapPath := filepath.Join(tmpDir, "snap.db")
	if err := copySQLiteFileLimited(dbPath, snapPath); err != nil {
		_ = os.RemoveAll(tmpDir)
		return nil, nil, err
	}
	for _, suf := range []string{"-wal", "-journal"} {
		if st, sErr := os.Stat(dbPath + suf); sErr == nil && !st.IsDir() && st.Size() > 0 {
			_ = copySQLiteFileLimited(dbPath+suf, snapPath+suf)
		}
	}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(snapPath)+"?_pragma=busy_timeout(1000)")
	if err != nil {
		_ = os.RemoveAll(tmpDir)
		return nil, nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("PRAGMA query_only=ON;"); err != nil {
		_ = db.Close()
		_ = os.RemoveAll(tmpDir)
		return nil, nil, err
	}
	return db, func() { _ = db.Close(); _ = os.RemoveAll(tmpDir) }, nil
}

func copySQLiteFileLimited(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if st, sErr := in.Stat(); sErr == nil && st.Size() > convMaxSQLiteBytes {
		return fmt.Errorf("sqlite snapshot exceeds limit")
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, cpErr := io.Copy(out, io.LimitReader(in, convMaxSQLiteBytes+1))
	if cErr := out.Close(); cpErr == nil {
		cpErr = cErr
	}
	return cpErr
}

func readConversationDBEvents(dbPath, conversationID string) ([]spi.UsageEvent, bool) {
	if db, cleanup, err := openDirectReadOnlySQLite(dbPath); err == nil {
		evs, ok := readConversationDBEventsFromConn(db, conversationID)
		cleanup()
		if ok {
			return evs, true
		}
	}
	db, cleanup, err := openReadOnlySQLiteCopy(dbPath)
	if err != nil {
		return nil, false
	}
	defer cleanup()
	return readConversationDBEventsFromConn(db, conversationID)
}

type decodedGen struct {
	idx                        int
	execID, errStr, model, req string
	role                       string
	steps                      []int
	modelEnum, execEnum        int64
	inTok, cacheTok, outTok    int64
	thinkTok, respTok          int64
	retries                    int
	retryErrs                  []string
	ttftMs, streamMs           *float64
}

type stepModelHint struct {
	step, genIdx int
	modelEnum    int64
	modelName    string
}

type convDBSnapshot struct {
	events        []spi.UsageEvent
	timings       map[int]StepTiming
	cpRows        []CheckpointRow
	coveredSteps  map[int]struct{}
	coveredReqIDs map[string]struct{}
	modelHints    []stepModelHint
	knownExecEnum int64
	projName      string
	projPath      string
}

func readConversationDBEventsFromConn(db *sql.DB, conversationID string) ([]spi.UsageEvent, bool) {
	snap, ok := readConversationDBSnapshotFromConn(db, conversationID)
	return snap.events, ok
}

func readConversationDBSnapshotFromConn(db *sql.DB, conversationID string) (convDBSnapshot, bool) {
	gens, ok := readGenMetadataRows(db)
	if !ok {
		return convDBSnapshot{}, false
	}
	coveredSteps, coveredReqIDs, modelHints, knownExecEnum := collectGenHints(gens)
	timings, cpRows, hasStatus, hasPayload := readStepTimingsAndCheckpoints(db, len(gens)*2)
	projName, projPath := readWorkspaceProject(db)

	events := make([]spi.UsageEvent, 0, len(gens)+len(cpRows))
	for _, g := range gens {
		if ev, valid := buildGenUsageEvent(g, conversationID, projName, projPath, knownExecEnum, timings, false); valid {
			events = append(events, ev)
		}
	}
	resolveModel := func(stepIdx int, mEnum int64) string {
		return resolvePrecedingModel(modelHints, stepIdx, mEnum)
	}
	events = append(events, ExtractCheckpointEvents(db, cpRows, coveredSteps, coveredReqIDs, resolveModel, conversationID, projName, projPath, hasStatus, hasPayload)...)
	return convDBSnapshot{
		events: events, timings: timings, cpRows: cpRows,
		coveredSteps: coveredSteps, coveredReqIDs: coveredReqIDs,
		modelHints: modelHints, knownExecEnum: knownExecEnum,
		projName: projName, projPath: projPath,
	}, true
}

func readGenMetadataRows(db *sql.DB) ([]decodedGen, bool) {
	rows, qErr := db.Query("SELECT idx, data FROM gen_metadata ORDER BY idx")
	if qErr != nil {
		// 缺表视为空会话；若数据库连接本身损坏则返回 false 触发快照拷贝回落。
		if !strings.Contains(strings.ToLower(qErr.Error()), "no such table") {
			return nil, false
		}
		return nil, true
	}
	defer rows.Close()
	var gens []decodedGen
	for rows.Next() {
		var idx int
		var raw []byte
		if rows.Scan(&idx, &raw) != nil {
			continue
		}
		gens = append(gens, decodeGenMetadataRow(idx, raw))
	}
	return gens, true
}

func decodeGenMetadataRow(idx int, raw []byte) decodedGen {
	gen := proto.DecodeMessage(raw)
	chat := gen.Nested(1)
	planExec := gen.Nested(3).Nested(60)
	u := chat.Nested(4)
	mEnum, eEnum := chat.FirstInt(3, 0), planExec.FirstInt(1, 0)
	modelName := spi.NonEmptyOr(chat.FirstString(21), spi.NonEmptyOr(chat.FirstString(19), proto.KnownModelEnums[mEnum]))
	role := ""
	if eEnum > 0 {
		if mEnum == eEnum {
			role = "execution"
		} else {
			role = "planner"
		}
	}
	return decodedGen{
		idx: idx, execID: gen.FirstString(4), errStr: gen.FirstString(5), model: modelName,
		req: extractGenRequestID(chat[20]), role: role, steps: decodeGenSteps(gen[2]),
		modelEnum: mEnum, execEnum: eEnum,
		inTok: max(int64(0), u.FirstInt(2, 0)), cacheTok: max(int64(0), u.FirstInt(5, 0)),
		outTok: max(int64(0), u.FirstInt(3, 0)), thinkTok: max(int64(0), u.FirstInt(9, 0)),
		respTok: max(int64(0), u.FirstInt(10, 0)), retries: int(max(int64(0), chat.FirstInt(14, 0))),
		retryErrs: extractGenRetryErrors(chat[17]),
		ttftMs:    proto.TimestampMs(chat.FirstBytes(11)), streamMs: proto.TimestampMs(chat.FirstBytes(12)),
	}
}

func decodeGenSteps(vals []proto.FieldVal) []int {
	var steps []int
	for _, v := range vals {
		if v.Wire == 0 {
			steps = append(steps, int(v.Varint))
			continue
		}
		if v.Wire != 2 {
			continue
		}
		for off := 0; off < len(v.Bytes); {
			num, next, rErr := proto.ReadVarint(v.Bytes, off)
			if rErr != nil {
				break
			}
			steps = append(steps, int(num))
			off = next
		}
	}
	return steps
}

func extractGenRequestID(vals []proto.FieldVal) string {
	for _, ev := range vals {
		if ev.Wire != 2 {
			continue
		}
		em := proto.DecodeMessage(ev.Bytes)
		if em.FirstString(1) == "request_id" {
			return em.FirstString(2)
		}
	}
	return ""
}

func extractGenRetryErrors(vals []proto.FieldVal) []string {
	var out []string
	for _, ev := range vals {
		if ev.Wire != 2 {
			continue
		}
		if m := strings.TrimSpace(proto.DecodeMessage(ev.Bytes).FirstString(3)); m != "" {
			out = append(out, m)
		}
	}
	return out
}

func collectGenHints(gens []decodedGen) (map[int]struct{}, map[string]struct{}, []stepModelHint, int64) {
	coveredSteps := make(map[int]struct{}, len(gens)*2)
	coveredReqIDs := make(map[string]struct{}, len(gens))
	modelHints := make([]stepModelHint, 0, len(gens))
	var knownExecEnum int64
	for _, g := range gens {
		if knownExecEnum == 0 && g.execEnum > 0 {
			knownExecEnum = g.execEnum
		}
		maxStep := -1
		for _, si := range g.steps {
			coveredSteps[si] = struct{}{}
			if si > maxStep {
				maxStep = si
			}
		}
		if g.req != "" {
			coveredReqIDs[g.req] = struct{}{}
		}
		if name := spi.NonEmptyOr(g.model, proto.KnownModelEnums[g.modelEnum]); name != "" {
			modelHints = append(modelHints, stepModelHint{step: maxStep, genIdx: g.idx, modelEnum: g.modelEnum, modelName: name})
		}
	}
	return coveredSteps, coveredReqIDs, modelHints, knownExecEnum
}

func resolvePrecedingModel(modelHints []stepModelHint, stepIdx int, mEnum int64) string {
	var best, matching *stepModelHint
	later := func(a, b *stepModelHint) bool {
		return b == nil || a.step > b.step || (a.step == b.step && a.genIdx > b.genIdx)
	}
	for i := range modelHints {
		h := &modelHints[i]
		if h.step < 0 || h.step >= stepIdx {
			continue
		}
		if later(h, best) {
			best = h
		}
		if mEnum > 0 && h.modelEnum == mEnum && later(h, matching) {
			matching = h
		}
	}
	if matching != nil {
		return matching.modelName
	}
	if mEnum > 0 && proto.KnownModelEnums[mEnum] != "" {
		return proto.KnownModelEnums[mEnum]
	}
	if best != nil {
		return best.modelName
	}
	return ""
}

func inspectStepsTableColumns(db *sql.DB) (hasStepType, hasStatus, hasPayload bool) {
	cols, err := db.Query("PRAGMA table_info(steps)")
	if err != nil {
		return false, false, false
	}
	defer cols.Close()
	for cols.Next() {
		var cid, notnull, pk int
		var name, ctype string
		var dflt sql.NullString
		if cols.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk) != nil {
			continue
		}
		switch name {
		case "step_type":
			hasStepType = true
		case "status":
			hasStatus = true
		case "step_payload":
			hasPayload = true
		}
	}
	return hasStepType, hasStatus, hasPayload
}

func decodeStepTiming(meta []byte) (proto.Message, StepTiming) {
	m := proto.DecodeMessage(meta)
	return m, StepTiming{
		Created: proto.TimestampMs(m.FirstBytes(1)), Viewable: proto.TimestampMs(m.FirstBytes(6)),
		Finished: proto.TimestampMs(m.FirstBytes(7)), Completed: proto.TimestampMs(m.FirstBytes(8)),
		Started: proto.TimestampMs(m.FirstBytes(32)),
	}
}

func readStepTimingsAndCheckpoints(db *sql.DB, capHint int) (map[int]StepTiming, []CheckpointRow, bool, bool) {
	hasStepType, hasStatus, hasPayload := inspectStepsTableColumns(db)
	timings := make(map[int]StepTiming, capHint)
	var cpRows []CheckpointRow
	stepSQL := "SELECT idx, metadata FROM steps ORDER BY idx"
	if hasStepType && hasStatus {
		stepSQL = "SELECT idx, step_type, status, metadata FROM steps ORDER BY idx"
	} else if hasStepType {
		stepSQL = "SELECT idx, step_type, metadata FROM steps ORDER BY idx"
	}
	sRows, err := db.Query(stepSQL)
	if err != nil {
		return timings, cpRows, hasStatus, hasPayload
	}
	defer sRows.Close()
	for sRows.Next() {
		idx, stepType, status, meta, scanErr := scanStepRow(sRows, hasStepType, hasStatus)
		if scanErr != nil {
			continue
		}
		m, t := decodeStepTiming(meta)
		timings[idx] = t
		if hasStepType && stepType == 23 {
			cpRows = append(cpRows, CheckpointRow{Idx: idx, Status: status, Meta: m, Timing: t})
		}
	}
	return timings, cpRows, hasStatus, hasPayload
}

func scanStepRow(rows *sql.Rows, hasStepType, hasStatus bool) (idx, stepType, status int, meta []byte, err error) {
	if hasStepType && hasStatus {
		var stN, statN sql.NullInt64
		err = rows.Scan(&idx, &stN, &statN, &meta)
		return idx, int(stN.Int64), int(statN.Int64), meta, err
	}
	if hasStepType {
		var stN sql.NullInt64
		err = rows.Scan(&idx, &stN, &meta)
		return idx, int(stN.Int64), 0, meta, err
	}
	err = rows.Scan(&idx, &meta)
	return idx, 0, 0, meta, err
}

func readWorkspaceProject(db *sql.DB) (string, string) {
	var wsBlob []byte
	if db.QueryRow("SELECT data FROM trajectory_metadata_blob WHERE id = 'main'").Scan(&wsBlob) != nil || len(wsBlob) == 0 {
		return "", ""
	}
	for _, ent := range proto.DecodeMessage(wsBlob)[1] {
		if ent.Wire != 2 {
			continue
		}
		w := proto.DecodeMessage(ent.Bytes)
		if uri := spi.NonEmptyOr(w.FirstString(1), w.FirstString(2)); uri != "" {
			return proto.ParseWorkspaceURI(uri)
		}
	}
	return "", ""
}

func buildGenUsageEvent(g decodedGen, conversationID, projName, projPath string, knownExecEnum int64, timings map[int]StepTiming, fallbackNow bool) (spi.UsageEvent, bool) {
	if g.model == "" && g.errStr == "" && g.outTok == 0 && g.inTok == 0 && g.cacheTok == 0 {
		return spi.UsageEvent{}, false
	}
	minStep, tsMs := resolveGenStepWindow(g.steps, timings, fallbackNow)
	role := resolveGenRole(g.role, g.modelEnum, g.execEnum, knownExecEnum)
	ttftMs, streamMs, stepDurMs := resolveGenTimings(g, timings, !fallbackNow)
	spd := ResolveRequestSpeed(g.outTok, ttftMs, streamMs, stepDurMs)
	status := "recorded"
	if g.errStr != "" {
		status = "error"
	} else if g.outTok > 0 {
		status = "success"
	}
	evID := spi.NonEmptyOr(g.req, fmt.Sprintf("%s:%s:%d:%d:%s", conversationID, g.execID, g.idx, tsMs, g.model))
	return spi.UsageEvent{
		ID: evID, ConversationID: conversationID, StepIndex: minStep, ProjectName: projName, ProjectPath: projPath,
		TimestampMs: tsMs, Model: g.model, Role: role, InputTokens: g.inTok, CacheReadTokens: g.cacheTok,
		OutputTokens: g.outTok, ThinkingTokens: g.thinkTok, ResponseTokens: g.respTok,
		CacheHitPercent: computeCacheHitPercent(g.inTok, g.cacheTok),
		TTFTMs: ttftMs, StreamingMs: streamMs, DurationMs: spd.DurationMs, TPSDurationMs: spd.TPSDurationMs,
		TPS: spd.TPS, WholeTPS: spd.WholeTPS, TPSMode: spd.TPSMode,
		Status: status, Error: g.errStr, Retries: g.retries, RetryErrors: g.retryErrs,
	}, true
}

func resolveGenStepWindow(steps []int, timings map[int]StepTiming, fallbackNow bool) (int, int64) {
	var tsMs int64
	minStep := -1
	for _, si := range steps {
		if minStep < 0 || si < minStep {
			minStep = si
		}
		if t, ok := timings[si]; ok && t.Created != nil {
			if tsMs == 0 || int64(*t.Created) < tsMs {
				tsMs = int64(*t.Created)
			}
		}
	}
	if tsMs == 0 && fallbackNow {
		tsMs = time.Now().UnixMilli()
	}
	return minStep, tsMs
}

func resolveGenRole(role string, modelEnum, execEnum, knownExecEnum int64) string {
	if role != "" {
		return role
	}
	effExec := execEnum
	if effExec == 0 {
		effExec = knownExecEnum
	}
	if effExec <= 0 || modelEnum <= 0 {
		return ""
	}
	if modelEnum == effExec {
		return "execution"
	}
	return "planner"
}

func resolveGenTimings(g decodedGen, timings map[int]StepTiming, fillFromSingleStep bool) (ttftMs, streamMs, stepDurMs *float64) {
	ttftMs, streamMs = g.ttftMs, g.streamMs
	if !fillFromSingleStep || len(g.steps) != 1 || (ttftMs != nil && streamMs != nil) {
		return ttftMs, streamMs, nil
	}
	t, ok := timings[g.steps[0]]
	if !ok {
		return ttftMs, streamMs, nil
	}
	start, end := t.Created, t.Finished
	if start == nil {
		start = t.Started
	}
	if end == nil {
		end = t.Completed
	}
	if ttftMs == nil {
		ttftMs = PositiveElapsedMs(start, t.Viewable)
	}
	if streamMs == nil {
		streamMs = PositiveElapsedMs(t.Viewable, end)
	}
	return ttftMs, streamMs, PositiveElapsedMs(start, end)
}
