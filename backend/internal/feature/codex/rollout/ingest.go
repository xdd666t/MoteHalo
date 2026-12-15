package rollout

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"mote/backend/internal/ai/spi"
)

// IngestChangedPaths 仅按字节偏移增量解析 OS 内核上报的 1-2 个变更 .jsonl 文件（零 WalkDir）。
func (s *Scanner) IngestChangedPaths(changedPaths []string, nowMs int64) (newEvents []spi.UsageEvent, turnInProgress bool, turnCompleted bool, errMsgs []string) {
	if s == nil || len(changedPaths) == 0 {
		return nil, false, false, nil
	}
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

		delta, errs, inProg, done, changed := s.ingestSinglePath(path, nowMs)
		if !changed {
			continue
		}
		anyChanged = true
		newEvents = append(newEvents, delta...)
		errMsgs = append(errMsgs, errs...)
		turnInProgress = turnInProgress || inProg
		turnCompleted = turnCompleted || done
	}

	if anyChanged && len(newEvents) > 0 {
		s.mergeIngestedEvents(newEvents, nowMs)
	}
	return newEvents, turnInProgress, turnCompleted, errMsgs
}

const freshBaselineErrWindowMs = 60_000

func (s *Scanner) ingestSinglePath(path string, nowMs int64) (delta []spi.UsageEvent, errMsgs []string, inProg, done, changed bool) {
	st, err := os.Stat(path)
	if err != nil || st.IsDir() {
		return nil, nil, false, false, false
	}
	stamp := fmt.Sprintf("%d:%d", st.Size(), st.ModTime().UnixNano())
	key := strings.ToLower(filepath.ToSlash(path))

	prev, prevEvCount, unchanged := s.lookupIncrementalPrev(key, stamp, st.Size())
	if unchanged {
		return nil, nil, false, false, false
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
	inProg, done = DetectRolloutTurnState(path)
	if inProg && nowMs > 0 && nowMs-st.ModTime().UnixMilli() > freshBaselineErrWindowMs {
		inProg = false
	}

	s.mu.Lock()
	if s.files == nil {
		s.files = make(map[string]CachedRolloutFile)
	}
	s.files[key] = next
	s.mu.Unlock()
	return delta, errMsgs, inProg, done, true
}

func (s *Scanner) lookupIncrementalPrev(key, stamp string, size int64) (*CachedRolloutFile, int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, ok := s.files[key]
	if !ok {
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

func DetectRolloutTurnState(path string) (inProgress bool, completed bool) {
	f, err := os.Open(path)
	if err != nil {
		return false, false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size() == 0 {
		return false, false
	}
	const tailWindow = 8 * 1024
	start := max(int64(0), st.Size()-tailWindow)
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return false, false
	}
	buf, err := io.ReadAll(io.LimitReader(f, tailWindow))
	if err != nil || len(buf) == 0 {
		return false, false
	}
	lines := bytes.Split(buf, []byte{'\n'})
	for i := len(lines) - 1; i >= 0; i-- {
		ln := bytes.TrimSpace(lines[i])
		if len(ln) == 0 || ln[0] != '{' {
			continue
		}
		if bytes.Contains(ln, []byte(`"task_complete"`)) || bytes.Contains(ln, []byte(`"turn_aborted"`)) || bytes.Contains(ln, []byte(`"turn_complete"`)) {
			return false, true
		}
		if bytes.Contains(ln, []byte(`"user_message"`)) ||
			bytes.Contains(ln, []byte(`"token_count"`)) ||
			bytes.Contains(ln, []byte(`"function_call"`)) ||
			bytes.Contains(ln, []byte(`"agent_reasoning"`)) ||
			bytes.Contains(ln, []byte(`"reasoning"`)) {
			return true, false
		}
	}
	return false, false
}
