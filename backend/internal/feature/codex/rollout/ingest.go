package rollout

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"motehalo/backend/internal/ai/spi"
)

// IngestChangedPaths 仅按字节偏移增量解析 OS 内核上报的 1-2 个变更 .jsonl 文件（零 WalkDir）。
func (s *Scanner) IngestChangedPaths(changedPaths []string, nowMs int64) (newEvents []spi.UsageEvent, turnInProgress bool, turnCompleted bool, errMsgs []string) {
	if s == nil || len(changedPaths) == 0 {
		return nil, false, false, nil
	}
	s.ioMu.Lock()
	defer s.ioMu.Unlock()
	seen := make(map[string]struct{}, len(changedPaths))
	anyChanged := false

	for _, raw := range changedPaths {
		path := filepath.Clean(strings.TrimSpace(raw))
		if path == "" || !strings.HasSuffix(strings.ToLower(path), ".jsonl") {
			continue
		}
		lk := strings.ToLower(path)
		if _, dup := seen[lk]; dup {
			continue
		}
		seen[lk] = struct{}{}

		if s.activeTurns == nil {
			s.activeTurns = map[string]string{}
		}
		turn, done := readTurnBoundary(path, s.activeTurns[lk])
		if done {
			delete(s.activeTurns, lk)
			turnCompleted = true
		} else if turn != "" {
			s.activeTurns[lk] = turn
		}
		delta, errs, changed := s.ingestSinglePath(path, nowMs)
		if !changed {
			continue
		}
		anyChanged = true
		newEvents = append(newEvents, delta...)
		errMsgs = append(errMsgs, errs...)

	}

	if anyChanged && len(newEvents) > 0 {
		s.mergeIngestedEvents(newEvents, nowMs)
	}
	turnInProgress = len(s.activeTurns) > 0
	return newEvents, turnInProgress, turnCompleted && !turnInProgress, errMsgs
}

const freshBaselineErrWindowMs = 60_000

func (s *Scanner) ingestSinglePath(path string, nowMs int64) (delta []spi.UsageEvent, errMsgs []string, changed bool) {
	st, err := os.Stat(path)
	if err != nil || st.IsDir() {
		return nil, nil, false
	}
	stamp := fmt.Sprintf("%d:%d", st.Size(), st.ModTime().UnixNano())
	key := strings.ToLower(filepath.ToSlash(path))

	prev, prevEvCount, unchanged := s.lookupIncrementalPrev(key, stamp, st.Size())
	if unchanged {
		return nil, nil, false
	}

	next := parseRolloutIncremental(path, stamp, st.Size(), prev)
	isIncremental := prev != nil
	if len(next.Events) > prevEvCount {
		delta = next.Events[prevEvCount:]
		for _, ev := range delta {
			if strings.TrimSpace(ev.Error) == "" {
				continue
			}
			// 首次建立基线时仅接受 60s 内的新鲜错误，严禁重放历史旧日志中的 429/401。
			if !isIncremental && (ev.TimestampMs <= 0 || nowMs-ev.TimestampMs > freshBaselineErrWindowMs) {
				continue
			}
			errMsgs = append(errMsgs, ev.Error)
		}
	}
	s.mu.Lock()
	if s.files == nil {
		s.files = make(map[string]CachedRolloutFile)
	}
	s.files[key] = next
	s.mu.Unlock()
	return delta, errMsgs, true
}

func (s *Scanner) lookupIncrementalPrev(key, stamp string, size int64) (*CachedRolloutFile, int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, ok := s.files[key]
	if !ok || (!existing.ForkDeltaV1 && len(existing.Events) > 0) {
		return nil, 0, false
	}
	if existing.Stamp == stamp {
		return nil, 0, true
	}
	if size >= existing.LastOffset {
		cp := existing
		return &cp, len(existing.Events), false
	}
	return nil, 0, false
}

func (s *Scanner) mergeIngestedEvents(newEvents []spi.UsageEvent, nowMs int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.cachedEvents
	for _, ev := range newEvents {
		out = insertEventDESC(out, ev)
	}
	s.cachedEvents = out
	s.lastScanAt = nowMs
}

func insertEventDESC(out []spi.UsageEvent, ev spi.UsageEvent) []spi.UsageEvent {
	insertAt := len(out)
	for i := range out {
		if out[i].ID == ev.ID {
			out[i] = ev
			return out
		}
		if insertAt == len(out) && isNewerEvent(ev, out[i]) {
			insertAt = i
		}
		if i >= 64 && insertAt < len(out) && out[i].TimestampMs < ev.TimestampMs {
			break
		}
	}
	out = append(out, spi.UsageEvent{})
	copy(out[insertAt+1:], out[insertAt:])
	out[insertAt] = ev
	return out
}

func isNewerEvent(a, b spi.UsageEvent) bool {
	return a.TimestampMs > b.TimestampMs || (a.TimestampMs == b.TimestampMs && a.ID < b.ID)
}

// Keep a session active across long tool calls. Only a matching terminal event releases it.
func readTurnBoundary(path, prior string) (string, bool) {
	f, err := os.Open(path)
	if err != nil {
		return prior, false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size() == 0 {
		return prior, false
	}
	const tailWindow = 128 * 1024
	start := max(int64(0), st.Size()-tailWindow)
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return prior, false
	}
	buf, err := io.ReadAll(io.LimitReader(f, tailWindow))
	if err != nil || len(buf) == 0 {
		return prior, false
	}
	lines := bytes.Split(buf, []byte{'\n'})
	turn := prior
	done := false
	for _, ln := range lines {
		var row struct {
			Type    string `json:"type"`
			Payload struct {
				Type   string `json:"type"`
				TurnID string `json:"turn_id"`
			} `json:"payload"`
		}
		if json.Unmarshal(ln, &row) != nil || row.Type != "event_msg" && row.Type != "response_item" {
			continue
		}
		id := row.Payload.TurnID
		switch row.Payload.Type {
		case "task_started", "turn_started":
			turn = spi.NonEmptyOr(id, "active")
			done = false
		case "user_message", "function_call", "agent_reasoning", "reasoning":
			if turn == "" {
				turn = spi.NonEmptyOr(id, "active")
			}
			done = false
		case "token_count":
			if !done && turn == "" {
				turn = spi.NonEmptyOr(id, "active")
			}
		case "task_complete", "turn_aborted", "turn_complete":
			if id == "" || turn == "" || turn == "active" || id == turn {
				turn = ""
				done = true
			}
		}
	}
	return turn, done
}
