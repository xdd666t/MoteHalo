package rollout

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/feature/codex/proto"
)

var (
	codexNeedleTokenCount  = []byte(`"token_count"`)
	codexNeedleSessionMeta = []byte(`"session_meta"`)
	codexNeedleTurnContext = []byte(`"turn_context"`)
	codexNeedleTurnAborted = []byte(`"turn_aborted"`)
	codexNeedleEventMsg    = []byte(`"event_msg"`)
	codexNeedleError       = []byte(`"error"`)
)

func isRelevantRolloutLine(trimmed []byte) bool {
	if bytes.Contains(trimmed, codexNeedleTokenCount) ||
		bytes.Contains(trimmed, codexNeedleTokenUsageRecord) ||
		bytes.Contains(trimmed, codexNeedleItemCompleted) ||
		bytes.Contains(trimmed, codexNeedleTaskStarted) ||
		bytes.Contains(trimmed, codexNeedleTaskComplete) ||
		bytes.Contains(trimmed, codexNeedleSessionMeta) ||
		bytes.Contains(trimmed, codexNeedleTurnContext) ||
		bytes.Contains(trimmed, codexNeedleTurnAborted) {
		return true
	}
	return bytes.Contains(trimmed, codexNeedleEventMsg) && bytes.Contains(trimmed, codexNeedleError)
}

type rolloutTokJSON struct {
	InputTokens          *float64 `json:"input_tokens"`
	CachedInputTokens    *float64 `json:"cached_input_tokens"`
	CacheReadInputTokens *float64 `json:"cache_read_input_tokens"`
	OutputTokens         *float64 `json:"output_tokens"`
	ReasoningTokens      *float64 `json:"reasoning_output_tokens"`
	TotalTokens          *float64 `json:"total_tokens"`
}

func (r *rolloutTokJSON) toTuple() (TokTuple, bool) {
	if r == nil || (r.InputTokens == nil && r.OutputTokens == nil && r.TotalTokens == nil) {
		return TokTuple{}, false
	}
	var inT, caT, outT, reaT, totT int64
	if r.InputTokens != nil {
		inT = max(0, int64(*r.InputTokens))
	}
	if r.CachedInputTokens != nil && *r.CachedInputTokens > 0 {
		caT = max(0, int64(*r.CachedInputTokens))
	} else if r.CacheReadInputTokens != nil && *r.CacheReadInputTokens > 0 {
		caT = max(0, int64(*r.CacheReadInputTokens))
	}
	if r.OutputTokens != nil {
		outT = max(0, int64(*r.OutputTokens))
	}
	if r.ReasoningTokens != nil {
		reaT = max(0, int64(*r.ReasoningTokens))
	}
	if r.TotalTokens != nil {
		totT = max(0, int64(*r.TotalTokens))
	}
	return TokTuple{Input: inT, Cached: caT, Output: outT, Reasoning: reaT, Total: totT}, true
}

type rolloutFastLine struct {
	Type      string          `json:"type"`
	Timestamp json.RawMessage `json:"timestamp"`
	Payload   struct {
		Type       string          `json:"type"`
		ID         string          `json:"id"`
		SessionID  string          `json:"session_id"`
		Cwd        string          `json:"cwd"`
		Workspace  string          `json:"workspace"`
		Source     string          `json:"source"`
		Originator string          `json:"originator"`
		Model      string          `json:"model"`
		Message            string          `json:"message"`
		Error              string          `json:"error"`
		Reason             string          `json:"reason"`
		RateLimits         json.RawMessage `json:"rate_limits"`
		StartedAtMs        int64           `json:"started_at_ms"`
		CompletedAtMs      int64           `json:"completed_at_ms"`
		DurationMs         *float64        `json:"duration_ms"`
		TimeToFirstTokenMs *float64        `json:"time_to_first_token_ms"`
		Item               *struct {
			Type string `json:"type"`
		} `json:"item"`
		Info *struct {
			Model           string          `json:"model"`
			LastTokenUsage  *rolloutTokJSON `json:"last_token_usage"`
			TotalTokenUsage *rolloutTokJSON `json:"total_token_usage"`
		} `json:"info"`
	} `json:"payload"`
	ID         string `json:"id"`
	SessionID  string `json:"session_id"`
	Cwd        string `json:"cwd"`
	Workspace  string `json:"workspace"`
	Source     string `json:"source"`
	Originator string `json:"originator"`
	Model      string `json:"model"`
	Message    string `json:"message"`
	Error      string `json:"error"`
	Reason     string `json:"reason"`
}

func parseFastTimestampMs(raw json.RawMessage) int64 {
	if len(raw) == 0 {
		return 0
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return 0
	}
	return hostenv.ParseTimestampMs(v)
}

func applyRolloutFastLine(st *CachedRolloutFile, line *rolloutFastLine) {
	tsMs := parseFastTimestampMs(line.Timestamp)
	switch line.Type {
	case "session_meta":
		st.ConvID = spi.NonEmptyOr(spi.NonEmptyOr(line.Payload.ID, line.Payload.SessionID), spi.NonEmptyOr(spi.NonEmptyOr(line.ID, line.SessionID), st.ConvID))
		if cwd := spi.NonEmptyOr(spi.NonEmptyOr(line.Payload.Cwd, line.Payload.Workspace), spi.NonEmptyOr(line.Cwd, line.Workspace)); cwd != "" {
			st.ProjPath = cwd
			if base := hostenv.ProjectNameFromCwd(cwd); base != "" {
				st.ProjName = base
			}
		}
		st.Src = spi.NonEmptyOr(spi.NonEmptyOr(line.Payload.Source, line.Payload.Originator), spi.NonEmptyOr(spi.NonEmptyOr(line.Source, line.Originator), st.Src))
		st.CurModel = spi.NonEmptyOr(spi.NonEmptyOr(line.Payload.Model, line.Model), st.CurModel)
	case "turn_context":
		st.CurModel = spi.NonEmptyOr(spi.NonEmptyOr(line.Payload.Model, line.Model), st.CurModel)
		if tsMs > 0 && st.StepModelEndMs == 0 && st.StepFirstTokMs == 0 {
			st.StepStartMs = tsMs
		}
	case "token_usage_record":
		st.CurModel = spi.NonEmptyOr(spi.NonEmptyOr(line.Payload.Model, line.Model), st.CurModel)
		if tsMs > st.StepModelEndMs {
			st.StepModelEndMs = tsMs
		}
	case "event_msg":
		applyRolloutEventMsg(st, line, tsMs)
	}
}

func applyRolloutEventMsg(st *CachedRolloutFile, line *rolloutFastLine, tsMs int64) {
	pType := line.Payload.Type
	switch pType {
	case "token_count":
		applyTokenCountLine(st, line, tsMs)
		return
	case "task_started":
		beginCodexTurn(st, tsMs)
		return
	case "item_completed":
		applyCodexItemCompleted(st, line, tsMs)
		return
	case "task_complete":
		applyCodexTaskComplete(st, line)
		return
	}
	if pType != "error" && pType != "turn_aborted" {
		return
	}
	msg := spi.NonEmptyOr(spi.NonEmptyOr(line.Payload.Message, line.Payload.Error), spi.NonEmptyOr(line.Payload.Reason, spi.NonEmptyOr(line.Message, spi.NonEmptyOr(line.Error, line.Reason))))
	if msg == "" {
		return
	}
	st.StepIdx++
	st.Events = append(st.Events, spi.UsageEvent{
		ID: fmt.Sprintf("codex:err:%s:%d:%d", st.ConvID, tsMs, st.LineNo), ConversationID: st.ConvID, StepIndex: st.StepIdx,
		ProjectName: st.ProjName, ProjectPath: st.ProjPath, TimestampMs: tsMs, Model: spi.NonEmptyOr(st.CurModel, "gpt-5-codex"),
		Role: st.Src, Kind: pType, Status: "error", Error: msg,
	})
}

func applyTokenCountLine(st *CachedRolloutFile, line *rolloutFastLine, tsMs int64) {
	info := line.Payload.Info
	if info == nil {
		return
	}
	st.CurModel = spi.NonEmptyOr(info.Model, st.CurModel)
	delta, okDelta := computeTokenDelta(st, info.LastTokenUsage, info.TotalTokenUsage)
	if !okDelta || (delta.Input == 0 && delta.Cached == 0 && delta.Output == 0) {
		return
	}
	uncached := max(0, delta.Input-delta.Cached)
	totIn := uncached + delta.Cached
	var hit *float64
	if totIn > 0 {
		v := proto.Round1(float64(delta.Cached) / float64(totIn) * 100.0)
		hit = &v
	}
	ttftPtr, streamPtr, spd := resolveCodexStepTiming(st, delta.Output, tsMs)
	st.StepIdx++
	evID := fmt.Sprintf("codex:%s:%d:%d", st.ConvID, tsMs, st.LineNo)
	st.Events = append(st.Events, spi.UsageEvent{
		ID: evID, ConversationID: st.ConvID, StepIndex: st.StepIdx,
		ProjectName: st.ProjName, ProjectPath: st.ProjPath, TimestampMs: tsMs, Model: spi.NonEmptyOr(st.CurModel, "gpt-5-codex"),
		Role: st.Src, Kind: st.Src, InputTokens: uncached, CacheReadTokens: delta.Cached, OutputTokens: delta.Output,
		ThinkingTokens: delta.Reasoning, CacheHitPercent: hit,
		TTFTMs: ttftPtr, StreamingMs: streamPtr, DurationMs: spd.DurationMs,
		TPSDurationMs: spd.TPSDurationMs, TPS: spd.TPS, WholeTPS: spd.WholeTPS, TPSMode: spd.TPSMode,
		Status: "success",
	})
	advanceCodexStepAfterTokenCount(st, tsMs)
	appendWeeklySample(st, line.Payload.RateLimits, evID)
}

func computeTokenDelta(st *CachedRolloutFile, lastRaw, totRaw *rolloutTokJSON) (TokTuple, bool) {
	lastT, hasLast := lastRaw.toTuple()
	totT, hasTot := totRaw.toTuple()
	if !hasTot {
		return lastT, hasLast
	}
	if !st.HasPrev {
		st.PrevTotal, st.HasPrev = totT, true
		if hasLast && ((lastT.Input <= totT.Input && lastT.Output <= totT.Output) || (totT.Input == 0 && totT.Output == 0)) {
			return lastT, true
		}
		return totT, true
	}
	if totT == st.PrevTotal {
		return TokTuple{}, false
	}
	prev := st.PrevTotal
	st.PrevTotal = totT
	if totT.Input >= prev.Input && totT.Output >= prev.Output {
		return TokTuple{
			Input:     totT.Input - prev.Input,
			Cached:    max(0, totT.Cached-prev.Cached),
			Output:    totT.Output - prev.Output,
			Reasoning: max(0, totT.Reasoning-prev.Reasoning),
		}, true
	}
	return lastT, hasLast
}

func appendWeeklySample(st *CachedRolloutFile, raw json.RawMessage, evID string) {
	sample := proto.ParseWeeklySample(raw, evID)
	if sample == nil {
		return
	}
	st.Weekly = sample
	n := len(st.WeeklySamples)
	if n == 0 || st.WeeklySamples[n-1].ResetMs != sample.ResetMs ||
		sample.Used-st.WeeklySamples[n-1].Used >= 0.01 || st.WeeklySamples[n-1].Used-sample.Used >= 0.01 {
		st.WeeklySamples = append(st.WeeklySamples, *sample)
	}
}

func parseRolloutIncremental(path, stamp string, size int64, prev *CachedRolloutFile) CachedRolloutFile {
	state, startOff := initRolloutParseState(path, stamp, size, prev)
	f, err := os.Open(path)
	if err != nil {
		return state
	}
	defer f.Close()
	state.WeeklyScanned = true
	state.WeeklyStreamV2 = true
	state.TimingV1 = true
	state.ForkDeltaV1 = true
	offset := seekRolloutStart(f, &state, startOff)
	r := bufio.NewReaderSize(f, 64*1024)
	for {
		line, consumed, hasNewline, rErr := readBoundedLineWithLen(r, 8<<20)
		if hasNewline {
			offset += int64(consumed)
		}
		if len(line) > 0 && (hasNewline || rErr == io.EOF) {
			offset = processRolloutLine(&state, line, consumed, hasNewline, offset)
		}
		if rErr != nil {
			break
		}
	}
	state.LastOffset = offset
	return state
}

func initRolloutParseState(path, stamp string, size int64, prev *CachedRolloutFile) (CachedRolloutFile, int64) {
	if prev != nil {
		state := *prev
		state.Stamp = stamp
		state.LastSize = size
		state.Events = append([]spi.UsageEvent(nil), prev.Events...)
		state.WeeklySamples = append([]proto.WeeklySample(nil), prev.WeeklySamples...)
		return state, prev.LastOffset
	}
	return CachedRolloutFile{
		Stamp:    stamp,
		LastSize: size,
		ConvID:   strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)),
	}, 0
}

func seekRolloutStart(f *os.File, state *CachedRolloutFile, startOff int64) int64 {
	if startOff <= 0 {
		return 0
	}
	if _, err := f.Seek(startOff, io.SeekStart); err != nil {
		state.Events = nil
		state.Weekly = nil
		state.WeeklySamples = nil
		state.PrevTotal, state.HasPrev, state.StepIdx, state.LineNo = TokTuple{}, false, 0, 0
		state.StepStartMs, state.StepFirstTokMs, state.StepModelEndMs, state.NextStepStartMs, state.StepSawToolExec, state.TurnStartEventIdx = 0, 0, 0, 0, false, 0
		return 0
	}
	return startOff
}

func processRolloutLine(state *CachedRolloutFile, line []byte, consumed int, hasNewline bool, offset int64) int64 {
	state.LineNo++
	trimmed := bytes.TrimSpace(line)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return offset
	}
	if tryApplyResponseItemTiming(state, trimmed) {
		if !hasNewline {
			offset += int64(consumed)
		}
		return offset
	}
	if !isRelevantRolloutLine(trimmed) {
		if !hasNewline {
			offset += int64(consumed)
		}
		return offset
	}
	var parsed rolloutFastLine
	if json.Unmarshal(trimmed, &parsed) == nil {
		if !hasNewline {
			offset += int64(consumed)
		}
		applyRolloutFastLine(state, &parsed)
	}
	return offset
}

func readBoundedLineWithLen(r *bufio.Reader, maxBytes int) ([]byte, int, bool, error) {
	var buf []byte
	consumed := 0
	over := false
	for {
		frag, err := r.ReadSlice('\n')
		consumed += len(frag)
		hasNL := len(frag) > 0 && frag[len(frag)-1] == '\n'
		if !over {
			if len(buf)+len(frag) > maxBytes {
				over, buf = true, nil
			} else {
				buf = append(buf, frag...)
			}
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		if over {
			return nil, consumed, hasNL, err
		}
		return bytes.TrimRight(buf, "\r\n"), consumed, hasNL, err
	}
}
