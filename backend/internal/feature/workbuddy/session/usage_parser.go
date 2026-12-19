package session

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
)

const (
	maxJSONLLineBytes = 16 * 1024 * 1024
)

var (
	wbNeedleUsage      = []byte(`"usage"`)
	wbNeedleRawUsage   = []byte(`"rawUsage"`)
	wbNeedleModelCalls = []byte(`"model_calls"`)
	wbNeedleCwd        = []byte(`"cwd"`)
	wbNeedleSessionID  = []byte(`"sessionId"`)
	wbNeedleError      = []byte(`"error"`)
	wbNeedleAPIError   = []byte(`"isApiErrorMessage"`)
	wbNeedleFailed     = []byte(`"failed"`)
	wbNeedleUser       = []byte(`"user"`)
	wbNeedleFuncResult = []byte(`"function_call_result"`)
	wbNeedleToolResult = []byte(`"tool_result"`)
)

type wbFileParseCtx struct {
	convID        string
	projName      string
	projPath      string
	lastModel     string
	stepStartMs   int64
	lastUsageTsMs int64
	lastUsageKey  string
}

func ParseJSONL(path string) []spi.UsageEvent {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()

	fctx := wbFileParseCtx{
		convID:   strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)),
		projName: filepath.Base(filepath.Dir(path)),
	}
	reader := bufio.NewReaderSize(f, 64*1024)
	var out []spi.UsageEvent
	idxByKey := make(map[string]int, 32)
	lineNo := 0

	for {
		line, oversized, rErr := readBoundedJSONLLine(reader, maxJSONLLineBytes)
		if len(line) > 0 || oversized {
			lineNo++
			if !oversized {
				if key, ev, ok := parseWBJSONLLine(line, &fctx, lineNo); ok {
					mergeDedupEvent(&out, idxByKey, key, ev)
				}
			}
		}
		if rErr != nil {
			break
		}
	}
	return out
}

func readBoundedJSONLLine(r *bufio.Reader, maxBytes int) ([]byte, bool, error) {
	var buf []byte
	oversized := false
	for {
		frag, isPrefix, err := r.ReadLine()
		if !oversized {
			if len(buf)+len(frag) <= maxBytes {
				buf = append(buf, frag...)
			} else {
				oversized = true
				buf = nil
			}
		}
		if !isPrefix || err != nil {
			if err == io.EOF && (len(buf) > 0 || oversized) {
				return buf, oversized, nil
			}
			return buf, oversized, err
		}
	}
}

func isRelevantWBJSONLLine(trimmed []byte) bool {
	if len(trimmed) < 2 || trimmed[0] != '{' {
		return false
	}
	return bytes.Contains(trimmed, wbNeedleUsage) ||
		bytes.Contains(trimmed, wbNeedleRawUsage) ||
		bytes.Contains(trimmed, wbNeedleModelCalls) ||
		bytes.Contains(trimmed, wbNeedleCwd) ||
		bytes.Contains(trimmed, wbNeedleSessionID) ||
		bytes.Contains(trimmed, wbNeedleError) ||
		bytes.Contains(trimmed, wbNeedleAPIError) ||
		bytes.Contains(trimmed, wbNeedleFailed) ||
		bytes.Contains(trimmed, wbNeedleUser) ||
		bytes.Contains(trimmed, wbNeedleFuncResult) ||
		bytes.Contains(trimmed, wbNeedleToolResult)
}

func parseWBJSONLLine(raw []byte, fctx *wbFileParseCtx, lineNo int) (string, spi.UsageEvent, bool) {
	trimmed := bytes.TrimSpace(raw)
	if !isRelevantWBJSONLLine(trimmed) {
		return "", spi.UsageEvent{}, false
	}
	var doc map[string]any
	if json.Unmarshal(trimmed, &doc) != nil || doc == nil {
		return "", spi.UsageEvent{}, false
	}
	updateFileContext(fctx, doc)

	pd, _ := doc["providerData"].(map[string]any)
	msg, _ := doc["message"].(map[string]any)
	rawUsage, _ := pd["rawUsage"].(map[string]any)
	msgUsage := extractFallbackUsage(doc, msg)

	if rawUsage == nil && msgUsage == nil {
		return parseWBErrorOnlyLine(doc, pd, msg, fctx, lineNo)
	}
	return parseWBUsageLine(doc, pd, msg, rawUsage, msgUsage, fctx, lineNo)
}

func updateFileContext(fctx *wbFileParseCtx, doc map[string]any) {
	if sid := hostenv.FirstString(doc, "sessionId", "session_id"); sid != "" {
		fctx.convID = sid
	}
	if cwd := hostenv.FirstString(doc, "cwd"); cwd != "" {
		fctx.projPath = cwd
		if base := hostenv.ProjectNameFromCwd(cwd); base != "" {
			fctx.projName = base
		}
	}
	if pd, ok := doc["providerData"].(map[string]any); ok {
		if m := hostenv.FirstString(pd, "model", "requestModelId", "requestModelName"); m != "" {
			fctx.lastModel = m
		}
	}
	updateWBTimingAnchor(fctx, doc)
}

func updateWBTimingAnchor(fctx *wbFileParseCtx, doc map[string]any) {
	docType := strings.ToLower(hostenv.FirstString(doc, "type"))
	role := strings.ToLower(hostenv.FirstString(doc, "role"))
	if docType != "user" && role != "user" && docType != "function_call_result" && docType != "tool_result" {
		return
	}
	if ts := resolveWBExplicitTimestamp(doc); ts > 0 {
		fctx.stepStartMs = ts
	}
}

func extractFallbackUsage(doc, msg map[string]any) map[string]any {
	if msg != nil {
		if u, ok := msg["usage"].(map[string]any); ok {
			return u
		}
	}
	if u, ok := doc["usage"].(map[string]any); ok {
		return u
	}
	return nil
}

func parseWBUsageLine(doc, pd, msg, rawUsage, msgUsage map[string]any, fctx *wbFileParseCtx, lineNo int) (string, spi.UsageEvent, bool) {
	tok := parseWBTokenTuple(rawUsage, msgUsage)
	timing := parseWBModelCalls(rawUsage, tok.outTok)

	if tok.uncachedIn == 0 && tok.cacheRead == 0 && tok.outTok == 0 {
		if timing.allFailed && timing.lastError != "" {
			return buildWBFailedCallEvent(doc, pd, msg, timing, fctx, lineNo)
		}
		return "", spi.UsageEvent{}, false
	}

	dedupKey := buildWBDedupKey(doc, pd, msg, lineNo)
	explicitTs := resolveWBExplicitTimestamp(doc)
	tsMs := explicitTs
	if tsMs <= 0 {
		tsMs = time.Now().UnixMilli()
	}
	if timing.durationMs == nil {
		fillWBFallbackTiming(&timing, doc, rawUsage, tok.outTok, explicitTs, dedupKey, fctx)
	}
	if explicitTs > 0 {
		fctx.lastUsageTsMs = explicitTs
		fctx.lastUsageKey = dedupKey
	}
	modelName := resolveWBModelName(doc, pd, msg, rawUsage, timing.model, fctx.lastModel)
	if modelName != "" && modelName != "auto" {
		fctx.lastModel = modelName
	}

	var hitPct *float64
	if totIn := tok.uncachedIn + tok.cacheRead; totIn > 0 {
		v := round1(float64(tok.cacheRead) / float64(totIn) * 100.0)
		hitPct = &v
	}

	ev := spi.UsageEvent{
		ID: fmt.Sprintf("wb:%s:%s", fctx.convID, dedupKey), ConversationID: fctx.convID,
		StepIndex: resolveWBStepIndex(pd, lineNo), ProjectName: fctx.projName, ProjectPath: fctx.projPath,
		TimestampMs: tsMs, Model: spi.NonEmptyOr(modelName, "auto"),
		Role: hostenv.FirstString(pd, "agent"), Kind: hostenv.FirstString(doc, "type"),
		InputTokens: tok.uncachedIn, CacheReadTokens: tok.cacheRead, OutputTokens: tok.outTok,
		ThinkingTokens: tok.thinking, ResponseTokens: tok.response, CacheHitPercent: hitPct,
		TTFTMs: timing.ttftMs, StreamingMs: timing.streamingMs, DurationMs: timing.durationMs,
		TPSDurationMs: timing.tpsDurMs, TPS: timing.tps, WholeTPS: timing.wholeTPS, TPSMode: timing.tpsMode,
		Status: "success", Retries: timing.retries, RetryErrors: timing.retryErrors,
	}
	return dedupKey, ev, true
}

func buildWBFailedCallEvent(doc, pd, msg map[string]any, timing wbTimingInfo, fctx *wbFileParseCtx, lineNo int) (string, spi.UsageEvent, bool) {
	dedupKey := buildWBDedupKey(doc, pd, msg, lineNo)
	modelName := resolveWBModelName(doc, pd, msg, nil, timing.model, fctx.lastModel)
	ev := spi.UsageEvent{
		ID: fmt.Sprintf("wb:err:%s:%s", fctx.convID, dedupKey), ConversationID: fctx.convID,
		StepIndex: resolveWBStepIndex(pd, lineNo), ProjectName: fctx.projName, ProjectPath: fctx.projPath,
		TimestampMs: resolveWBEventTimestamp(doc), Model: spi.NonEmptyOr(modelName, "auto"),
		Role: hostenv.FirstString(pd, "agent"), Kind: "model_call_error",
		TTFTMs: timing.ttftMs, DurationMs: timing.durationMs,
		Status: "error", Error: truncateErrMsg(timing.lastError, 260),
		Retries: timing.retries, RetryErrors: timing.retryErrors,
	}
	return "err:" + dedupKey, ev, true
}

func parseWBErrorOnlyLine(doc, pd, msg map[string]any, fctx *wbFileParseCtx, lineNo int) (string, spi.UsageEvent, bool) {
	docType := strings.ToLower(hostenv.FirstString(doc, "type"))
	if docType == "function_call_result" || docType == "tool_result" || docType == "file-history-snapshot" || docType == "session-meta" {
		return "", spi.UsageEvent{}, false
	}
	status := strings.ToLower(hostenv.FirstString(doc, "status"))
	isAPIErr, _ := hostenv.ParseJSONBool(doc, "isApiErrorMessage")
	errMsg := extractStructuredError(doc["error"])
	if errMsg == "" && pd != nil {
		errMsg = extractStructuredError(pd["error"])
	}
	if !isAPIErr && docType != "error" && status != "error" && status != "failed" && errMsg == "" {
		return "", spi.UsageEvent{}, false
	}
	if errMsg == "" {
		errMsg = hostenv.FirstString(doc, "errorMessage", "reason")
	}
	if errMsg == "" {
		return "", spi.UsageEvent{}, false
	}
	lowErr := strings.ToLower(errMsg)
	if strings.Contains(lowErr, "aborted by user") || strings.Contains(lowErr, "user cancel") {
		return "", spi.UsageEvent{}, false
	}

	dedupKey := "err:" + buildWBDedupKey(doc, pd, msg, lineNo)
	modelName := resolveWBModelName(doc, pd, msg, nil, "", fctx.lastModel)
	ev := spi.UsageEvent{
		ID: fmt.Sprintf("wb:err:%s:%s", fctx.convID, dedupKey), ConversationID: fctx.convID,
		StepIndex: resolveWBStepIndex(pd, lineNo), ProjectName: fctx.projName, ProjectPath: fctx.projPath,
		TimestampMs: resolveWBEventTimestamp(doc), Model: spi.NonEmptyOr(modelName, "auto"),
		Role: hostenv.FirstString(pd, "agent"), Kind: spi.NonEmptyOr(docType, "api_error"),
		Status: "error", Error: truncateErrMsg(errMsg, 260),
	}
	return dedupKey, ev, true
}

func extractStructuredError(raw any) string {
	switch v := raw.(type) {
	case string:
		return strings.TrimSpace(v)
	case map[string]any:
		code := hostenv.FirstStringOrNumber(v, "code", "status", "statusCode", "type")
		msg := hostenv.FirstString(v, "message", "error", "detail", "reason")
		if code != "" && msg != "" {
			return code + ": " + msg
		}
		return spi.NonEmptyOr(msg, code)
	default:
		return ""
	}
}

func buildWBDedupKey(doc, pd, msg map[string]any, lineNo int) string {
	if pd != nil {
		if mid := hostenv.FirstString(pd, "messageId", "message_id"); mid != "" {
			return "m:" + mid
		}
		reqID := hostenv.FirstString(pd, "conversationRequestId", "requestId")
		step := firstPosInt64(pd, "stepSeq", "step_seq")
		if reqID != "" && step > 0 {
			return fmt.Sprintf("r:%s:%d", reqID, step)
		}
	}
	msgID := ""
	if msg != nil {
		msgID = hostenv.FirstString(msg, "id")
	}
	reqID := hostenv.FirstString(doc, "requestId", "request_id")
	if msgID != "" && reqID != "" {
		return "mr:" + msgID + ":" + reqID
	}
	if msgID != "" {
		return "m:" + msgID
	}
	if reqID != "" {
		return "r:" + reqID
	}
	if uid := hostenv.FirstString(doc, "uuid", "id"); uid != "" {
		return "u:" + uid
	}
	return "l:" + strconv.Itoa(lineNo)
}

func mergeDedupEvent(out *[]spi.UsageEvent, idxByKey map[string]int, key string, ev spi.UsageEvent) {
	if idx, exists := idxByKey[key]; exists {
		if shouldReplaceWBEvent((*out)[idx], ev) {
			(*out)[idx] = ev
		}
		return
	}
	idxByKey[key] = len(*out)
	*out = append(*out, ev)
}

func shouldReplaceWBEvent(prev, next spi.UsageEvent) bool {
	prevTot := prev.InputTokens + prev.CacheReadTokens + prev.OutputTokens
	nextTot := next.InputTokens + next.CacheReadTokens + next.OutputTokens
	if nextTot != prevTot {
		return nextTot > prevTot
	}
	if next.OutputTokens != prev.OutputTokens {
		return next.OutputTokens > prev.OutputTokens
	}
	prevScore := wbEventMetadataScore(prev)
	nextScore := wbEventMetadataScore(next)
	if nextScore != prevScore {
		return nextScore > prevScore
	}
	return next.TimestampMs >= prev.TimestampMs
}

func wbEventMetadataScore(ev spi.UsageEvent) int {
	score := 0
	if ev.Model != "" && ev.Model != "auto" {
		score += 4
	}
	if ev.TTFTMs != nil || ev.DurationMs != nil {
		score += 3
	}
	if ev.ThinkingTokens > 0 {
		score += 2
	}
	if ev.ProjectPath != "" {
		score++
	}
	return score
}

func resolveWBModelName(doc, pd, msg, rawUsage map[string]any, callModel, fallbackModel string) string {
	candidates := []string{callModel}
	if pd != nil {
		candidates = append(candidates,
			hostenv.FirstString(pd, "model", "requestModelId", "requestModelName"),
		)
	}
	if rawUsage != nil {
		if q, ok := rawUsage["quota"].(map[string]any); ok {
			candidates = append(candidates, hostenv.FirstString(q, "model"))
		}
	}
	if msg != nil {
		candidates = append(candidates, hostenv.FirstString(msg, "model", "modelId"))
	}
	candidates = append(candidates, hostenv.FirstString(doc, "model", "modelId", "model_name"), fallbackModel)
	for _, c := range candidates {
		if trimmed := strings.TrimSpace(c); trimmed != "" {
			return trimmed
		}
	}
	return "auto"
}

func resolveWBExplicitTimestamp(doc map[string]any) int64 {
	if ts := hostenv.ParseTimestampMs(doc["timestamp"]); ts > 0 {
		return ts
	}
	if ts := hostenv.ParseTimestampMs(doc["createdAt"]); ts > 0 {
		return ts
	}
	return 0
}

func resolveWBEventTimestamp(doc map[string]any) int64 {
	if ts := resolveWBExplicitTimestamp(doc); ts > 0 {
		return ts
	}
	return time.Now().UnixMilli()
}

func resolveWBStepIndex(pd map[string]any, lineNo int) int {
	if step := firstPosInt64(pd, "stepSeq", "step_seq"); step > 0 {
		return int(step)
	}
	return lineNo
}
