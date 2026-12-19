package rollout

import (
	"bytes"
	"math"
	"strings"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/usage"
)

const (
	codexMinStepDurMs = int64(50)
	codexMaxStepDurMs = int64(10 * 60 * 1000)
	codexMinTTFTMs    = int64(10)
)

var (
	codexNeedleTokenUsageRecord = []byte(`"token_usage_record"`)
	codexNeedleItemCompleted    = []byte(`"item_completed"`)
	codexNeedleTaskStarted      = []byte(`"task_started"`)
	codexNeedleTaskComplete     = []byte(`"task_complete"`)
	codexNeedleResponseItem     = []byte(`"response_item"`)
	codexNeedleToolCallOutput   = []byte(`"_call_output"`)
	codexNeedleCustomToolCall   = []byte(`"custom_tool_call"`)
	codexNeedleFuncCall         = []byte(`"function_call"`)
	codexNeedleAssistantRole    = []byte(`"assistant"`)
	codexNeedleUserRole         = []byte(`"user"`)
	codexNeedleReasoningType    = []byte(`"reasoning"`)
	codexNeedleTimestampKey     = []byte(`"timestamp"`)
)

func tryApplyResponseItemTiming(st *CachedRolloutFile, trimmed []byte) bool {
	if !bytes.Contains(trimmed, codexNeedleResponseItem) {
		return false
	}
	if bytes.Contains(trimmed, codexNeedleToolCallOutput) {
		if tsMs := extractFastTimestampPrefixMs(trimmed); tsMs > 0 {
			st.StepSawToolExec = true
			st.NextStepStartMs = tsMs
		}
		return true
	}
	tsMs := extractFastTimestampPrefixMs(trimmed)
	if tsMs <= 0 {
		return true
	}
	if bytes.Contains(trimmed, codexNeedleCustomToolCall) ||
		bytes.Contains(trimmed, codexNeedleFuncCall) ||
		bytes.Contains(trimmed, codexNeedleAssistantRole) ||
		bytes.Contains(trimmed, codexNeedleReasoningType) {
		if tsMs > st.StepModelEndMs {
			st.StepModelEndMs = tsMs
		}
		return true
	}
	if bytes.Contains(trimmed, codexNeedleUserRole) && st.StepModelEndMs == 0 && st.StepFirstTokMs == 0 {
		st.StepStartMs = tsMs
	}
	return true
}

func extractFastTimestampPrefixMs(trimmed []byte) int64 {
	limit := min(len(trimmed), 256)
	head := trimmed[:limit]
	idx := bytes.Index(head, codexNeedleTimestampKey)
	if idx < 0 {
		return 0
	}
	rest := head[idx+len(codexNeedleTimestampKey):]
	colon := bytes.IndexByte(rest, ':')
	if colon < 0 {
		return 0
	}
	rest = bytes.TrimLeft(rest[colon+1:], " \t")
	if len(rest) == 0 {
		return 0
	}
	if rest[0] == '"' {
		rest = rest[1:]
		end := bytes.IndexByte(rest, '"')
		if end <= 0 {
			return 0
		}
		return hostenv.ParseTimestampMs(string(rest[:end]))
	}
	end := 0
	for end < len(rest) && ((rest[end] >= '0' && rest[end] <= '9') || rest[end] == '.') {
		end++
	}
	if end == 0 {
		return 0
	}
	return hostenv.ParseTimestampMs(string(rest[:end]))
}

func beginCodexTurn(st *CachedRolloutFile, tsMs int64) {
	if tsMs > 0 {
		st.StepStartMs = tsMs
	}
	st.StepFirstTokMs = 0
	st.StepModelEndMs = 0
	st.NextStepStartMs = 0
	st.StepSawToolExec = false
	st.TurnStartEventIdx = len(st.Events)
}

func applyCodexItemCompleted(st *CachedRolloutFile, line *rolloutFastLine, tsMs int64) {
	itemType := ""
	if line.Payload.Item != nil {
		itemType = strings.TrimSpace(line.Payload.Item.Type)
	}
	startMs := line.Payload.StartedAtMs
	endMs := max(line.Payload.CompletedAtMs, tsMs)

	switch itemType {
	case "UserMessage":
		if st.StepModelEndMs == 0 && st.StepFirstTokMs == 0 && endMs > 0 {
			st.StepStartMs = endMs
		}
	case "AgentMessage", "Reasoning":
		if startMs > 0 && st.StepStartMs > 0 && startMs > st.StepStartMs && st.StepFirstTokMs == 0 {
			st.StepFirstTokMs = startMs
		}
		if endMs > st.StepModelEndMs {
			st.StepModelEndMs = endMs
		}
	case "CommandExecution":
		st.StepSawToolExec = true
	}
}

func applyCodexTaskComplete(st *CachedRolloutFile, line *rolloutFastLine) {
	if st.TurnStartEventIdx < 0 || len(st.Events)-st.TurnStartEventIdx != 1 {
		return
	}
	ev := &st.Events[st.TurnStartEventIdx]
	if ev.Status != "success" {
		return
	}
	durRaw := line.Payload.DurationMs
	ttftRaw := line.Payload.TimeToFirstTokenMs
	if ev.DurationMs != nil && (ev.TTFTMs != nil || ttftRaw == nil || *ttftRaw <= 0) {
		return
	}
	var ttftPtr, durPtr *float64
	if ev.TTFTMs != nil {
		ttftPtr = ev.TTFTMs
	} else if ttftRaw != nil && *ttftRaw >= float64(codexMinTTFTMs) && *ttftRaw <= float64(codexMaxStepDurMs) {
		v := math.Round(*ttftRaw)
		ttftPtr = &v
	}
	if ev.DurationMs != nil {
		durPtr = ev.DurationMs
	} else if durRaw != nil && *durRaw >= float64(codexMinStepDurMs) && *durRaw <= float64(codexMaxStepDurMs) {
		v := math.Round(*durRaw)
		durPtr = &v
	}
	if durPtr == nil {
		return
	}
	if ttftPtr != nil && *ttftPtr >= *durPtr {
		ttftPtr = nil
	}
	applyResolvedSpeedToEvent(ev, ttftPtr, durPtr)
}

func resolveCodexStepTiming(st *CachedRolloutFile, outTok int64, tokenCountTsMs int64) (*float64, *float64, usage.ResolvedSpeed) {
	startMs := st.StepStartMs
	if startMs <= 0 {
		return nil, nil, usage.ResolvedSpeed{}
	}
	endMs := st.StepModelEndMs
	if endMs <= startMs {
		if st.StepSawToolExec {
			return nil, nil, usage.ResolvedSpeed{}
		}
		endMs = tokenCountTsMs
	}
	durDiff := endMs - startMs
	if durDiff < codexMinStepDurMs || durDiff > codexMaxStepDurMs {
		return nil, nil, usage.ResolvedSpeed{}
	}
	dur := float64(durDiff)
	var ttftPtr, streamPtr *float64
	if st.StepFirstTokMs > startMs && st.StepFirstTokMs < endMs {
		ttftDiff := st.StepFirstTokMs - startMs
		if ttftDiff >= codexMinTTFTMs {
			t := float64(ttftDiff)
			ttftPtr = &t
			if sDiff := endMs - st.StepFirstTokMs; sDiff >= 20 {
				s := float64(sDiff)
				streamPtr = &s
			}
		}
	}
	spd := usage.ResolveRequestSpeed(outTok, ttftPtr, streamPtr, &dur)
	return ttftPtr, streamPtr, spd
}

func advanceCodexStepAfterTokenCount(st *CachedRolloutFile, tokenCountTsMs int64) {
	nextStart := tokenCountTsMs
	if st.NextStepStartMs > 0 && st.NextStepStartMs > nextStart {
		nextStart = st.NextStepStartMs
	}
	if nextStart > 0 {
		st.StepStartMs = nextStart
	}
	st.StepFirstTokMs = 0
	st.StepModelEndMs = 0
	st.NextStepStartMs = 0
	st.StepSawToolExec = false
}

func applyResolvedSpeedToEvent(ev *spi.UsageEvent, ttftPtr, durPtr *float64) {
	var streamPtr *float64
	if ttftPtr != nil && durPtr != nil && *durPtr-*ttftPtr >= 20 {
		s := math.Round(*durPtr - *ttftPtr)
		streamPtr = &s
	}
	spd := usage.ResolveRequestSpeed(ev.OutputTokens, ttftPtr, streamPtr, durPtr)
	ev.TTFTMs = ttftPtr
	ev.StreamingMs = streamPtr
	ev.DurationMs = spd.DurationMs
	ev.TPSDurationMs = spd.TPSDurationMs
	ev.TPS = spd.TPS
	ev.WholeTPS = spd.WholeTPS
	ev.TPSMode = spd.TPSMode
}
