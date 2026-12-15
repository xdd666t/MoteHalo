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

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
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
	convID   string
	projName string
	projPath string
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
		if base := filepath.Base(filepath.Clean(cwd)); base != "" && base != "." {
			cctx.projName = base
		}
	}
	u := extractUsageMap(doc)
	if u == nil {
		return "", spi.UsageEvent{}, false
	}
	inTok, cacheTok, outTok, thinkTok := parseTokenInfo(u)
	if inTok == 0 && cacheTok == 0 && outTok == 0 {
		return "", spi.UsageEvent{}, false
	}
	tsMs := hostenv.ParseTimestampMs(doc["timestamp"])
	if tsMs <= 0 {
		tsMs = hostenv.ParseTimestampMs(doc["gmt_create"])
	}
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
	var hitPct *float64
	if tot := inTok + cacheTok; tot > 0 {
		v := math.Round((float64(cacheTok)/float64(tot)*100)*10) / 10
		hitPct = &v
	}
	return dedupKey, spi.UsageEvent{
		ID: fmt.Sprintf("qoder-cli:%s:%s:%s", channel, cctx.convID, dedupKey), ConversationID: cctx.convID,
		StepIndex: lineNo, ProjectName: cctx.projName, ProjectPath: cctx.projPath, TimestampMs: tsMs, Model: modelName,
		Kind: channel, Role: "cli", InputTokens: inTok, CacheReadTokens: cacheTok,
		OutputTokens: outTok, ThinkingTokens: thinkTok, CacheHitPercent: hitPct, Status: "success",
	}, true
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
