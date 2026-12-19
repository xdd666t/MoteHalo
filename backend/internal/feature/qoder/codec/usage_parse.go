package codec

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/usage"
)

const maxQoderJSONLLineBytes = 16 * 1024 * 1024

func parseTokenInfo(m map[string]any) (uncachedIn, cacheRead, outTok, thinkTok int64) {
	if m == nil {
		return 0, 0, 0, 0
	}
	firstF := func(src map[string]any, keys ...string) int64 {
		if src == nil {
			return 0
		}
		for _, k := range keys {
			if f, ok := hostenv.AnyFloat(src[k]); ok && f > 0 {
				return int64(f)
			}
		}
		return 0
	}
	p := firstF(m, "prompt_tokens", "input_tokens", "inputTokens")
	c := firstF(m, "prompt_cache_hit_tokens", "cached_tokens", "cache_read_tokens", "cache_read_input_tokens", "cachedTokens")
	if c == 0 {
		if det, ok := m["prompt_tokens_details"].(map[string]any); ok {
			c = firstF(det, "cached_tokens", "cache_read_tokens")
		}
	}
	cw := firstF(m, "cache_creation_input_tokens", "prompt_cache_write_tokens", "cache_write_tokens")
	o := firstF(m, "completion_tokens", "output_tokens", "outputTokens")
	t := firstF(m, "completion_thinking_tokens", "reasoning_tokens", "thinking_tokens")
	if t == 0 {
		if det, ok := m["completion_tokens_details"].(map[string]any); ok {
			t = firstF(det, "reasoning_tokens", "thinking_tokens")
		}
	}
	tot := firstF(m, "total_tokens", "totalTokens")

	if missRaw, ok := m["prompt_cache_miss_tokens"]; ok && missRaw != nil {
		if mf, okF := hostenv.AnyFloat(missRaw); okF && mf >= 0 {
			miss := int64(mf)
			if p > 0 && (miss > 0 || c > 0) && (absDiff64(miss+c+cw, p) <= 4 || absDiff64(miss+c, p) <= 4) {
				return max(int64(0), miss+cw), c, o, t
			}
		}
	}
	if tot > 0 && p > 0 && c > 0 {
		diffInc := absDiff64(p+o, tot)
		diffExc := absDiff64(p+c+cw+o, tot)
		if diffInc < diffExc && c <= p {
			return max(int64(0), p-c), c, o, t
		}
		if diffExc < diffInc {
			return max(int64(0), p+cw), c, o, t
		}
	}
	_, hasPrompt := m["prompt_tokens"]
	_, hasPromptDet := m["prompt_tokens_details"]
	if (hasPrompt || hasPromptDet) && c > 0 && c <= p {
		return max(int64(0), p-c), c, o, t
	}
	return max(int64(0), p+cw), c, o, t
}

func absDiff64(a, b int64) int64 {
	if a >= b {
		return a - b
	}
	return b - a
}

func parseModelInfo(raw string, tokObj map[string]any) string {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "{") {
		var obj map[string]any
		if json.Unmarshal([]byte(trimmed), &obj) == nil && obj != nil {
			if m := hostenv.FirstString(obj, "model", "model_name", "modelName", "name", "id"); m != "" {
				return m
			}
		}
	} else if trimmed != "" {
		return trimmed
	}
	return hostenv.FirstString(tokObj, "model", "model_name", "modelName")
}

type qoderCLICtx struct {
	convID        string
	projName      string
	projPath      string
	stepStartMs   int64
	lastUsageTsMs int64
	lastUsageKey  string
}

func parseCLIJSONL(path, channel string) ([]spi.UsageEvent, bool) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	cctx := qoderCLICtx{
		convID:   strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)),
		projName: filepath.Base(filepath.Dir(path)),
	}
	reader := bufio.NewReaderSize(f, 64*1024)
	var events []spi.UsageEvent
	idxByKey := make(map[string]int, 32)
	lineNo := 0
	for {
		line, oversized, rErr := readBoundedLine(reader, maxQoderJSONLLineBytes)
		if len(line) > 0 || oversized {
			lineNo++
			if !oversized {
				if key, ev, ok := parseCLIJSONLLine(line, channel, &cctx, lineNo); ok {
					mergeQoderCLIEvent(&events, idxByKey, key, ev)
				}
			}
		}
		if rErr != nil {
			break
		}
	}
	return events, true
}

func mergeQoderCLIEvent(events *[]spi.UsageEvent, idxByKey map[string]int, key string, ev spi.UsageEvent) {
	if idx, dup := idxByKey[key]; dup {
		prev := (*events)[idx]
		prevTot := prev.InputTokens + prev.CacheReadTokens + prev.OutputTokens
		nextTot := ev.InputTokens + ev.CacheReadTokens + ev.OutputTokens
		if nextTot > prevTot || (nextTot == prevTot && ev.OutputTokens >= prev.OutputTokens) {
			(*events)[idx] = ev
		}
		return
	}
	idxByKey[key] = len(*events)
	*events = append(*events, ev)
}

func parseCLIJSONLLine(line []byte, channel string, cctx *qoderCLICtx, lineNo int) (string, spi.UsageEvent, bool) {
	trimmed := bytes.TrimSpace(line)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return "", spi.UsageEvent{}, false
	}
	var doc map[string]any
	if json.Unmarshal(trimmed, &doc) != nil || doc == nil {
		return "", spi.UsageEvent{}, false
	}
	if sid := hostenv.FirstString(doc, "sessionId", "session_id"); sid != "" {
		cctx.convID = sid
	}
	if cwd := hostenv.FirstString(doc, "cwd"); cwd != "" {
		cctx.projPath = cwd
		if base := hostenv.ProjectNameFromCwd(cwd); base != "" {
			cctx.projName = base
		}
	}
	explicitTs := parseQoderExplicitTimestamp(doc)
	docType := strings.ToLower(hostenv.FirstString(doc, "type"))
	role := strings.ToLower(hostenv.FirstString(doc, "role"))
	if explicitTs > 0 && (docType == "user" || role == "user" || docType == "function_call_result" || docType == "tool_result") {
		cctx.stepStartMs = explicitTs
	}
	u := extractUsageMap(doc)
	if u == nil {
		return "", spi.UsageEvent{}, false
	}
	inTok, cacheTok, outTok, thinkTok := parseTokenInfo(u)
	if inTok == 0 && cacheTok == 0 && outTok == 0 {
		return "", spi.UsageEvent{}, false
	}
	tsMs := explicitTs
	if tsMs <= 0 {
		tsMs = time.Now().UnixMilli()
	}
	modelName := spi.NonEmptyOr(hostenv.ExtractNestedString(
		doc,
		[]string{"providerData", "model"},
		[]string{"providerData", "requestModelId"},
		[]string{"message", "model"},
		[]string{"model"},
		[]string{"model_name"},
	), "auto")
	dedupKey := buildQoderCLIDedupKey(doc, lineNo)
	ttftPtr, streamPtr, spd := resolveQoderCLITiming(doc, u, outTok, explicitTs, dedupKey, cctx)
	if explicitTs > 0 {
		cctx.lastUsageTsMs = explicitTs
		cctx.lastUsageKey = dedupKey
	}
	var hitPct *float64
	if tot := inTok + cacheTok; tot > 0 {
		v := math.Round((float64(cacheTok)/float64(tot)*100)*10) / 10
		hitPct = &v
	}
	return dedupKey, spi.UsageEvent{
		ID: fmt.Sprintf("qoder-cli:%s:%s:%s", channel, cctx.convID, dedupKey), ConversationID: cctx.convID,
		StepIndex: lineNo, ProjectName: cctx.projName, ProjectPath: cctx.projPath, TimestampMs: tsMs, Model: modelName,
		Kind: channel, Role: "cli", InputTokens: inTok, CacheReadTokens: cacheTok,
		OutputTokens: outTok, ThinkingTokens: thinkTok, CacheHitPercent: hitPct,
		TTFTMs: ttftPtr, StreamingMs: streamPtr, DurationMs: spd.DurationMs,
		TPSDurationMs: spd.TPSDurationMs, TPS: spd.TPS, WholeTPS: spd.WholeTPS, TPSMode: spd.TPSMode,
		Status: "success",
	}, true
}

func parseQoderExplicitTimestamp(doc map[string]any) int64 {
	if ts := hostenv.ParseTimestampMs(doc["timestamp"]); ts > 0 {
		return ts
	}
	return hostenv.ParseTimestampMs(doc["gmt_create"])
}

func resolveQoderCLITiming(doc, u map[string]any, outTok, explicitTs int64, dedupKey string, cctx *qoderCLICtx) (*float64, *float64, usage.ResolvedSpeed) {
	if ttft, stream, spd := extractQoderExplicitTiming(doc, u, outTok); spd.DurationMs != nil || ttft != nil {
		return ttft, stream, spd
	}
	if explicitTs <= 0 || cctx == nil {
		return nil, nil, usage.ResolvedSpeed{}
	}
	anchorMs := cctx.stepStartMs
	if cctx.lastUsageTsMs > anchorMs && dedupKey != cctx.lastUsageKey && explicitTs-cctx.lastUsageTsMs <= 120_000 {
		anchorMs = cctx.lastUsageTsMs
	}
	return nil, nil, usage.ResolveWallClockSpeed(outTok, anchorMs, explicitTs, 50, 600_000)
}

func extractQoderExplicitTiming(doc, u map[string]any, outTok int64) (*float64, *float64, usage.ResolvedSpeed) {
	cands := []map[string]any{u, doc}
	if u != nil {
		if calls, ok := u["model_calls"].([]any); ok {
			for i := len(calls) - 1; i >= 0; i-- {
				if m, okM := calls[i].(map[string]any); okM {
					cands = append([]map[string]any{m}, cands...)
					break
				}
			}
		}
	}
	for _, m := range cands {
		if m == nil {
			continue
		}
		durMs := firstPosFloat(m, "duration_ms", "durationMs", "latency_ms", "latencyMs")
		ttftMs := firstPosFloat(m, "time_to_first_token_ms", "ttft_ms", "ttftMs")
		if durMs <= 0 && ttftMs <= 0 {
			continue
		}
		var ttftPtr, streamPtr, durPtr *float64
		if ttftMs > 0 {
			v := math.Round(ttftMs)
			ttftPtr = &v
		}
		if durMs > 0 {
			v := math.Round(durMs)
			durPtr = &v
		}
		if ttftPtr != nil && durPtr != nil && *durPtr-*ttftPtr >= 20 {
			s := math.Round(*durPtr - *ttftPtr)
			streamPtr = &s
		}
		return ttftPtr, streamPtr, usage.ResolveRequestSpeed(outTok, ttftPtr, streamPtr, durPtr)
	}
	return nil, nil, usage.ResolvedSpeed{}
}

func firstPosFloat(m map[string]any, keys ...string) float64 {
	for _, k := range keys {
		if v, ok := hostenv.AnyFloat(m[k]); ok && v > 0 {
			return v
		}
	}
	return 0
}

func buildQoderCLIDedupKey(doc map[string]any, lineNo int) string {
	if pd, ok := doc["providerData"].(map[string]any); ok {
		if mid := hostenv.FirstString(pd, "messageId", "message_id"); mid != "" {
			return "m:" + mid
		}
	}
	msgID := ""
	if msg, ok := doc["message"].(map[string]any); ok {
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

func readBoundedLine(r *bufio.Reader, maxBytes int) ([]byte, bool, error) {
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

func extractUsageMap(doc map[string]any) map[string]any {
	if pd, ok := doc["providerData"].(map[string]any); ok {
		if ru, ok := pd["rawUsage"].(map[string]any); ok {
			return ru
		}
	}
	for _, k := range []string{"usage", "token_info", "turnUsage"} {
		if u, ok := doc[k].(map[string]any); ok {
			return u
		}
	}
	if msg, ok := doc["message"].(map[string]any); ok {
		if u, ok := msg["usage"].(map[string]any); ok {
			return u
		}
	}
	return nil
}
