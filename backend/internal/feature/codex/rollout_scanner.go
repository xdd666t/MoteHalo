package codex

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/persistence"
)

type boundRolloutRoot struct {
	Dir        string
	AccountKey string
}

type tokTuple struct{ Input, Cached, Output, Reasoning, Total int64 }

type cachedRolloutFile struct {
	Stamp         string           `json:"stamp"`
	LastOffset    int64            `json:"lastOffset,omitempty"`
	LastSize      int64            `json:"lastSize,omitempty"`
	PrevTotal     tokTuple         `json:"prevTotal,omitempty"`
	HasPrev       bool             `json:"hasPrev,omitempty"`
	StepIdx       int              `json:"stepIdx,omitempty"`
	LineNo        int              `json:"lineNo,omitempty"`
	ConvID        string           `json:"convId,omitempty"`
	ProjPath      string           `json:"projPath,omitempty"`
	ProjName      string           `json:"projName,omitempty"`
	Src           string           `json:"src,omitempty"`
	CurModel      string           `json:"curModel,omitempty"`
	Events         []spi.UsageEvent `json:"events"`
	Weekly         *weeklySample    `json:"weekly,omitempty"`
	WeeklySamples  []weeklySample   `json:"weeklySamples,omitempty"`
	WeeklyScanned  bool             `json:"weeklyScanned,omitempty"`
	WeeklyStreamV2 bool             `json:"weeklyStreamV2,omitempty"`
}

type rolloutScanner struct {
	mu            sync.Mutex
	ioMu          sync.Mutex
	cachePath     string
	files         map[string]cachedRolloutFile
	lastScanAt    int64
	lastScopeKey  string
	cachedEvents  []spi.UsageEvent
	weeklyByEvent map[string]weeklySample
}

func newRolloutScanner(cacheDir string) *rolloutScanner {
	s := &rolloutScanner{files: make(map[string]cachedRolloutFile)}
	if strings.TrimSpace(cacheDir) != "" {
		s.cachePath = filepath.Join(cacheDir, "codex_rollout_cache_v1.json")
		if raw, err := os.ReadFile(s.cachePath); err == nil && len(raw) > 0 {
			var loaded map[string]cachedRolloutFile
			if json.Unmarshal(raw, &loaded) == nil && loaded != nil {
				s.files = loaded
			}
		}
	}
	return s
}

func (s *rolloutScanner) saveCacheSnapshot(snap map[string]cachedRolloutFile) {
	if s.cachePath == "" {
		return
	}
	s.ioMu.Lock()
	defer s.ioMu.Unlock()
	_ = os.MkdirAll(filepath.Dir(s.cachePath), 0o700)
	if raw, err := json.Marshal(snap); err == nil {
		_ = persistence.AtomicWriteFile(s.cachePath, raw, 0o600)
	}
}

func (s *rolloutScanner) Scan(ctx context.Context, roots []string, force bool) []spi.UsageEvent {
	return s.ScanWithBoundRoots(ctx, roots, nil, force)
}

type rolloutParseJob struct {
	path       string
	key        string
	stamp      string
	size       int64
	accountKey string
	prev       *cachedRolloutFile
}

func (s *rolloutScanner) ScanWithBoundRoots(ctx context.Context, roots []string, boundRoots []boundRolloutRoot, force bool) []spi.UsageEvent {
	sources := make([]boundRolloutRoot, 0, len(roots)+len(boundRoots))
	seenDirs := map[string]bool{}
	var scopeParts []string
	for _, b := range boundRoots {
		cl := filepath.Clean(b.Dir)
		lk := strings.ToLower(cl)
		if cl != "" && !seenDirs[lk] {
			seenDirs[lk] = true
			sources = append(sources, boundRolloutRoot{Dir: cl, AccountKey: b.AccountKey})
			scopeParts = append(scopeParts, lk+"="+b.AccountKey)
		}
	}
	for _, r := range roots {
		if strings.TrimSpace(r) == "" {
			continue
		}
		cl := filepath.Clean(r)
		lk := strings.ToLower(cl)
		if !seenDirs[lk] {
			seenDirs[lk] = true
			sources = append(sources, boundRolloutRoot{Dir: cl})
			scopeParts = append(scopeParts, lk)
		}
	}
	scopeKey := strings.Join(scopeParts, "|")
	nowMs := time.Now().UnixMilli()

	// 1. 锁外枚举所有 .jsonl 文件元信息。
	type candFile struct {
		path       string
		key        string
		stamp      string
		size       int64
		accountKey string
	}
	cands := make([]candFile, 0, 32)
	seenKeys := make(map[string]struct{}, 32)
	for _, src := range sources {
		for _, sub := range []string{"sessions", "archived_sessions"} {
			dir := filepath.Join(src.Dir, sub)
			_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
				if ctx != nil && ctx.Err() != nil {
					return fs.SkipAll
				}
				if err != nil || d.IsDir() || !strings.HasSuffix(strings.ToLower(d.Name()), ".jsonl") {
					return nil
				}
				info, iErr := d.Info()
				if iErr != nil {
					return nil
				}
				stamp := fmt.Sprintf("%d:%d", info.Size(), info.ModTime().UnixNano())
				key := strings.ToLower(filepath.ToSlash(path))
				seenKeys[key] = struct{}{}
				cands = append(cands, candFile{
					path: path, key: key, stamp: stamp, size: info.Size(), accountKey: src.AccountKey,
				})
				return nil
			})
		}
	}

	// 2. 短锁比对缓存，挑选需要增量/全量解析的作业。
	s.mu.Lock()
	jobs := make([]rolloutParseJob, 0, 8)
	cachedHits := make(map[string][]spi.UsageEvent, len(cands))
	for _, cf := range cands {
		c, ok := s.files[cf.key]
		// 升级旧缓存时仅重读最近七天有请求的文件，之后继续按字节偏移增量扫描。
		if ok && (!c.WeeklyScanned || !c.WeeklyStreamV2) && len(c.Events) > 0 && c.Events[len(c.Events)-1].TimestampMs >= nowMs-codexSevenDaysMs {
			ok = false
		}
		if ok && !force && c.Stamp == cf.stamp {
			cachedHits[cf.key] = c.Events
			continue
		}
		var prev *cachedRolloutFile
		if ok && !force && c.LastOffset > 0 && c.LastSize > 0 && cf.size >= c.LastSize && cf.size > c.LastOffset {
			cp := c
			prev = &cp
		}
		jobs = append(jobs, rolloutParseJob{
			path: cf.path, key: cf.key, stamp: cf.stamp, size: cf.size, accountKey: cf.accountKey, prev: prev,
		})
	}
	// 无任何文件变更且范围未变时直接命中内存结果，零重新排序与写盘。
	if !force && len(jobs) == 0 && len(seenKeys) == len(s.files) && s.lastScopeKey == scopeKey && s.cachedEvents != nil {
		out := append([]spi.UsageEvent(nil), s.cachedEvents...)
		s.lastScanAt = nowMs
		s.mu.Unlock()
		return out
	}
	s.mu.Unlock()

	// 3. 锁外多核 Worker Pool 并发增量解析 .jsonl 文件。
	parsed := make([]cachedRolloutFile, len(jobs))
	if len(jobs) == 1 {
		parsed[0] = parseRolloutIncremental(jobs[0].path, jobs[0].stamp, jobs[0].size, jobs[0].prev)
	} else if len(jobs) > 1 {
		workers := runtime.NumCPU()
		if workers < 2 {
			workers = 2
		} else if workers > 6 {
			workers = 6
		}
		if workers > len(jobs) {
			workers = len(jobs)
		}
		ch := make(chan int, len(jobs))
		for i := range jobs {
			ch <- i
		}
		close(ch)
		var wg sync.WaitGroup
		wg.Add(workers)
		for w := 0; w < workers; w++ {
			go func() {
				defer wg.Done()
				for i := range ch {
					if ctx != nil && ctx.Err() != nil {
						return
					}
					j := jobs[i]
					parsed[i] = parseRolloutIncremental(j.path, j.stamp, j.size, j.prev)
				}
			}()
		}
		wg.Wait()
	}

	// 4. 短锁合并解析结果并构建待持久化快照。
	s.mu.Lock()
	dirty := len(jobs) > 0
	for i, j := range jobs {
		s.files[j.key] = parsed[i]
		cachedHits[j.key] = parsed[i].Events
	}
	for k := range s.files {
		if _, ok := seenKeys[k]; !ok {
			delete(s.files, k)
			dirty = true
		}
	}
	unique := make(map[string]spi.UsageEvent, len(cands)*8)
	weekly := make(map[string]weeklySample)
	for _, cf := range cands {
		f := s.files[cf.key]
		if len(f.WeeklySamples) > 0 {
			for _, ws := range f.WeeklySamples {
				weekly[ws.EventID] = ws
			}
		} else if f.Weekly != nil {
			weekly[f.Weekly.EventID] = *f.Weekly
		}
		for _, ev := range cachedHits[cf.key] {
			if cf.accountKey != "" {
				ev.AccountEmail = cf.accountKey
			}
			unique[ev.ID] = ev
		}
	}
	out := make([]spi.UsageEvent, 0, len(unique))
	for _, ev := range unique {
		out = append(out, ev)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TimestampMs > out[j].TimestampMs })
	s.cachedEvents = out
	s.weeklyByEvent = weekly
	s.lastScanAt = nowMs
	s.lastScopeKey = scopeKey

	var persistSnap map[string]cachedRolloutFile
	if dirty && s.cachePath != "" {
		persistSnap = make(map[string]cachedRolloutFile, len(s.files))
		for k, v := range s.files {
			persistSnap[k] = v
		}
	}
	s.mu.Unlock()

	if persistSnap != nil {
		s.saveCacheSnapshot(persistSnap)
	}
	return append([]spi.UsageEvent(nil), out...)
}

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

func (r *rolloutTokJSON) toTuple() (tokTuple, bool) {
	if r == nil || (r.InputTokens == nil && r.OutputTokens == nil && r.TotalTokens == nil) {
		return tokTuple{}, false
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
	return tokTuple{Input: inT, Cached: caT, Output: outT, Reasoning: reaT, Total: totT}, true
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
		Message    string          `json:"message"`
		Error      string          `json:"error"`
		Reason     string          `json:"reason"`
		RateLimits json.RawMessage `json:"rate_limits"`
		Info       *struct {
			Model           string          `json:"model"`
			LastTokenUsage  *rolloutTokJSON `json:"last_token_usage"`
			TotalTokenUsage *rolloutTokJSON `json:"total_token_usage"`
		} `json:"info"`
	} `json:"payload"`
	// 兼容平铺字段（无 payload 包装的简化 JSONL）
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

func applyRolloutFastLine(st *cachedRolloutFile, line *rolloutFastLine) {
	tsMs := parseFastTimestampMs(line.Timestamp)
	switch line.Type {
	case "session_meta":
		st.ConvID = spi.NonEmptyOr(spi.NonEmptyOr(line.Payload.ID, line.Payload.SessionID), spi.NonEmptyOr(spi.NonEmptyOr(line.ID, line.SessionID), st.ConvID))
		if cwd := spi.NonEmptyOr(spi.NonEmptyOr(line.Payload.Cwd, line.Payload.Workspace), spi.NonEmptyOr(line.Cwd, line.Workspace)); cwd != "" {
			st.ProjPath, st.ProjName = cwd, filepath.Base(filepath.Clean(cwd))
		}
		st.Src = spi.NonEmptyOr(spi.NonEmptyOr(line.Payload.Source, line.Payload.Originator), spi.NonEmptyOr(spi.NonEmptyOr(line.Source, line.Originator), st.Src))
		st.CurModel = spi.NonEmptyOr(spi.NonEmptyOr(line.Payload.Model, line.Model), st.CurModel)
	case "turn_context":
		st.CurModel = spi.NonEmptyOr(spi.NonEmptyOr(line.Payload.Model, line.Model), st.CurModel)
	case "event_msg":
		pType := line.Payload.Type
		if pType == "token_count" {
			info := line.Payload.Info
			if info == nil {
				return
			}
			st.CurModel = spi.NonEmptyOr(info.Model, st.CurModel)
			lastT, hasLast := info.LastTokenUsage.toTuple()
			totT, hasTot := info.TotalTokenUsage.toTuple()
			var delta tokTuple
			okDelta := false
			if hasTot {
				if st.HasPrev {
					if totT == st.PrevTotal {
						return
					}
					if totT.Input >= st.PrevTotal.Input && totT.Output >= st.PrevTotal.Output {
						delta = tokTuple{
							Input:     totT.Input - st.PrevTotal.Input,
							Cached:    max(0, totT.Cached-st.PrevTotal.Cached),
							Output:    totT.Output - st.PrevTotal.Output,
							Reasoning: max(0, totT.Reasoning-st.PrevTotal.Reasoning),
						}
						okDelta = true
					} else if hasLast {
						delta, okDelta = lastT, true
					}
				} else {
					delta, okDelta = totT, true
					if hasLast && lastT.Input <= totT.Input && (totT.Input == lastT.Input || totT.Input == 0) {
						delta = lastT
					}
				}
				st.PrevTotal, st.HasPrev = totT, true
			} else if hasLast {
				delta, okDelta = lastT, true
			}
			if !okDelta || (delta.Input == 0 && delta.Cached == 0 && delta.Output == 0) {
				return
			}
			uncached := max(0, delta.Input-delta.Cached)
			totIn := uncached + delta.Cached
			var hit *float64
			if totIn > 0 {
				v := round1(float64(delta.Cached) / float64(totIn) * 100.0)
				hit = &v
			}
			st.StepIdx++
			st.Events = append(st.Events, spi.UsageEvent{
				ID: fmt.Sprintf("codex:%s:%d:%d", st.ConvID, tsMs, st.LineNo), ConversationID: st.ConvID, StepIndex: st.StepIdx,
				ProjectName: st.ProjName, ProjectPath: st.ProjPath, TimestampMs: tsMs, Model: spi.NonEmptyOr(st.CurModel, "gpt-5-codex"),
				Role: st.Src, Kind: st.Src, InputTokens: uncached, CacheReadTokens: delta.Cached, OutputTokens: delta.Output,
				ThinkingTokens: delta.Reasoning, CacheHitPercent: hit, Status: "success",
			})
			if sample := parseWeeklySample(line.Payload.RateLimits, st.Events[len(st.Events)-1].ID); sample != nil {
				st.Weekly = sample
				n := len(st.WeeklySamples)
				if n == 0 || st.WeeklySamples[n-1].ResetMs != sample.ResetMs ||
					sample.Used-st.WeeklySamples[n-1].Used >= 0.01 || st.WeeklySamples[n-1].Used-sample.Used >= 0.01 {
					st.WeeklySamples = append(st.WeeklySamples, *sample)
				}
			}
		} else if pType == "error" || pType == "turn_aborted" {
			msg := spi.NonEmptyOr(spi.NonEmptyOr(line.Payload.Message, line.Payload.Error), spi.NonEmptyOr(line.Payload.Reason, spi.NonEmptyOr(line.Message, spi.NonEmptyOr(line.Error, line.Reason))))
			if msg != "" {
				st.StepIdx++
				st.Events = append(st.Events, spi.UsageEvent{
					ID: fmt.Sprintf("codex:err:%s:%d:%d", st.ConvID, tsMs, st.LineNo), ConversationID: st.ConvID, StepIndex: st.StepIdx,
					ProjectName: st.ProjName, ProjectPath: st.ProjPath, TimestampMs: tsMs, Model: spi.NonEmptyOr(st.CurModel, "gpt-5-codex"),
					Role: st.Src, Kind: pType, Status: "error", Error: msg,
				})
			}
		}
	}
}

// parseRolloutIncremental 支持从上次完整换行符字节偏移处增量续读，并通过字节级特征预筛 + 定型结构体跳过 95%+ 无关工具输出行。
func parseRolloutIncremental(path, stamp string, size int64, prev *cachedRolloutFile) cachedRolloutFile {
	state := cachedRolloutFile{
		Stamp:    stamp,
		LastSize: size,
		ConvID:   strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)),
	}
	var startOff int64
	if prev != nil {
		state = *prev
		state.Stamp = stamp
		state.LastSize = size
		state.Events = append([]spi.UsageEvent(nil), prev.Events...)
		state.WeeklySamples = append([]weeklySample(nil), prev.WeeklySamples...)
		startOff = prev.LastOffset
	}
	f, err := os.Open(path)
	if err != nil {
		return state
	}
	defer f.Close()
	state.WeeklyScanned = true
	state.WeeklyStreamV2 = true
	if startOff > 0 {
		if _, sErr := f.Seek(startOff, io.SeekStart); sErr != nil {
			startOff = 0
			state.Events = nil
			state.Weekly = nil
			state.WeeklySamples = nil
			state.PrevTotal, state.HasPrev, state.StepIdx, state.LineNo = tokTuple{}, false, 0, 0
		}
	}
	offset := startOff
	r := bufio.NewReaderSize(f, 64*1024)
	for {
		line, consumed, hasNewline, rErr := readBoundedLineWithLen(r, 8<<20)
		if hasNewline {
			offset += int64(consumed)
		}
		if len(line) > 0 && (hasNewline || rErr == io.EOF) {
			state.LineNo++
			trimmed := bytes.TrimSpace(line)
			if len(trimmed) > 0 && trimmed[0] == '{' {
				if !isRelevantRolloutLine(trimmed) {
					if !hasNewline {
						offset += int64(consumed)
					}
					if rErr != nil {
						break
					}
					continue
				}
				var parsed rolloutFastLine
				if json.Unmarshal(trimmed, &parsed) == nil {
					if !hasNewline {
						offset += int64(consumed)
					}
					applyRolloutFastLine(&state, &parsed)
				}
			}
		}
		if rErr == io.EOF || rErr != nil {
			break
		}
	}
	state.LastOffset = offset
	return state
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
