package session

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/persistence"
	"mote/backend/internal/feature/workbuddy/codec"
)

var (
	reWBLogTS    = regexp.MustCompile(`(20\d{2}-\d{2}-\d{2}[T ]\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:?\d{2})?)`)
	reWBLogModel = regexp.MustCompile(`(?i)(?:model["'=:\s]+)([a-z0-9._-]+)`)
)

type wbFileCacheEntry struct {
	Stamp  string           `json:"stamp"`
	Events []spi.UsageEvent `json:"events"`
}

type wbScanCand struct {
	path  string
	key   string
	stamp string
	isLog bool
}

type UsageScanner struct {
	mu       sync.Mutex
	ioMu     sync.Mutex
	cacheDir string
	loaded   bool
	files    map[string]wbFileCacheEntry
	lastScan int64
	cached   []spi.UsageEvent
	found    bool
}

func NewUsageScanner(cacheDir string) *UsageScanner {
	return &UsageScanner{cacheDir: cacheDir, files: map[string]wbFileCacheEntry{}}
}

func (s *UsageScanner) HasFoundLocal() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.found
}

func (s *UsageScanner) Scan(jsonlDirs, logDirs []string, force bool) ([]spi.UsageEvent, bool) {
	s.mu.Lock()
	if !s.loaded && s.cacheDir != "" {
		s.loaded = true
		if raw, err := os.ReadFile(filepath.Join(s.cacheDir, "wb_usage_cache_v1.json")); err == nil {
			_ = json.Unmarshal(raw, &s.files)
		}
	}
	nowMs := time.Now().UnixMilli()
	if !force && s.lastScan > 0 && nowMs-s.lastScan < 15000 && s.cached != nil {
		cp, f := append([]spi.UsageEvent(nil), s.cached...), s.found
		s.mu.Unlock()
		return cp, f
	}
	s.mu.Unlock()

	cands, active, found := collectWBScanCandidates(jsonlDirs, logDirs)
	cachedHits, toParse := s.partitionCachedCands(cands, force)
	parsed := parseWBCandsParallel(toParse)
	all, snap := s.mergeWBScanResults(cands, active, cachedHits, toParse, parsed, found, nowMs)

	if snap != nil {
		s.flushCacheSnap(snap)
	}
	return append([]spi.UsageEvent(nil), all...), found
}

func collectWBScanCandidates(jsonlDirs, logDirs []string) ([]wbScanCand, map[string]bool, bool) {
	cands := make([]wbScanCand, 0, 32)
	active := map[string]bool{}
	found := false
	walk := func(dirs []string, isLog bool) {
		for _, dir := range dirs {
			_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return nil
				}
				low := strings.ToLower(d.Name())
				if (isLog && !strings.HasSuffix(low, ".log") && !strings.HasSuffix(low, ".txt")) || (!isLog && !strings.HasSuffix(low, ".jsonl")) {
					return nil
				}
				if !isLog {
					found = true
				}
				key := strings.ToLower(filepath.ToSlash(path))
				if isLog {
					key = "log:" + key
				}
				active[key] = true
				if st, sErr := d.Info(); sErr == nil {
					cands = append(cands, wbScanCand{path: path, key: key, stamp: fmt.Sprintf("%d:%d", st.ModTime().UnixMilli(), st.Size()), isLog: isLog})
				}
				return nil
			})
		}
	}
	walk(jsonlDirs, false)
	walk(logDirs, true)
	return cands, active, found
}

func (s *UsageScanner) partitionCachedCands(cands []wbScanCand, force bool) (map[string][]spi.UsageEvent, []wbScanCand) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cachedHits := make(map[string][]spi.UsageEvent, len(cands))
	toParse := make([]wbScanCand, 0, 8)
	for _, c := range cands {
		if ent, ok := s.files[c.key]; !force && ok && ent.Stamp == c.stamp {
			cachedHits[c.key] = ent.Events
		} else {
			toParse = append(toParse, c)
		}
	}
	return cachedHits, toParse
}

func parseWBCandsParallel(toParse []wbScanCand) [][]spi.UsageEvent {
	parsed := make([][]spi.UsageEvent, len(toParse))
	if len(toParse) == 0 {
		return parsed
	}
	workers := min(len(toParse), max(2, min(runtime.NumCPU(), 6)))
	ch := make(chan int, len(toParse))
	for i := range toParse {
		ch <- i
	}
	close(ch)
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for i := range ch {
				if toParse[i].isLog {
					parsed[i] = ParseRateLimitLog(toParse[i].path)
				} else {
					parsed[i] = ParseJSONL(toParse[i].path)
				}
			}
		}()
	}
	wg.Wait()
	return parsed
}

func (s *UsageScanner) mergeWBScanResults(cands []wbScanCand, active map[string]bool, cachedHits map[string][]spi.UsageEvent, toParse []wbScanCand, parsed [][]spi.UsageEvent, found bool, nowMs int64) ([]spi.UsageEvent, map[string]wbFileCacheEntry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := len(toParse) > 0
	for i, c := range toParse {
		s.files[c.key] = wbFileCacheEntry{Stamp: c.stamp, Events: parsed[i]}
		cachedHits[c.key] = parsed[i]
	}
	for k := range s.files {
		if !active[k] {
			delete(s.files, k)
			changed = true
		}
	}
	unique := map[string]spi.UsageEvent{}
	for _, c := range cands {
		for _, ev := range cachedHits[c.key] {
			unique[ev.ID] = ev
		}
	}
	all := make([]spi.UsageEvent, 0, len(unique))
	for _, ev := range unique {
		all = append(all, ev)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].TimestampMs > all[j].TimestampMs })
	var snap map[string]wbFileCacheEntry
	if changed && s.cacheDir != "" {
		snap = make(map[string]wbFileCacheEntry, len(s.files))
		for k, v := range s.files {
			snap[k] = v
		}
	}
	s.cached, s.found, s.lastScan = all, found, nowMs
	return all, snap
}

func (s *UsageScanner) flushCacheSnap(snap map[string]wbFileCacheEntry) {
	s.ioMu.Lock()
	defer s.ioMu.Unlock()
	_ = os.MkdirAll(s.cacheDir, 0o700)
	if b, err := json.Marshal(snap); err == nil {
		_ = persistence.AtomicWriteFile(filepath.Join(s.cacheDir, "wb_usage_cache_v1.json"), b, 0o600)
	}
}

func ParseJSONL(path string) []spi.UsageEvent {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	convID := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	proj := filepath.Base(filepath.Dir(path))
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	var out []spi.UsageEvent
	seen := map[string]bool{}
	lineNo := 0
	for sc.Scan() {
		lineNo++
		if ev, ok := parseWBJSONLLine(sc.Bytes(), convID, proj, lineNo, seen); ok {
			out = append(out, ev)
		}
	}
	return out
}

func parseWBJSONLLine(raw []byte, convID, proj string, lineNo int, seen map[string]bool) (spi.UsageEvent, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return spi.UsageEvent{}, false
	}
	var doc map[string]any
	if json.Unmarshal(trimmed, &doc) != nil {
		return spi.UsageEvent{}, false
	}
	u, _ := doc["usage"].(map[string]any)
	if u == nil {
		if msg, ok := doc["message"].(map[string]any); ok {
			u, _ = msg["usage"].(map[string]any)
		}
	}
	if u == nil {
		return spi.UsageEvent{}, false
	}
	inRaw, _ := codec.ParseJSONFloat(u, "input_tokens", "prompt_tokens")
	cRead, _ := codec.ParseJSONFloat(u, "cache_read_input_tokens", "cached_tokens")
	cCreate, _ := codec.ParseJSONFloat(u, "cache_creation_input_tokens")
	outRaw, _ := codec.ParseJSONFloat(u, "output_tokens", "completion_tokens")
	inTok, crTok, outTok := max(int64(0), int64(inRaw+cCreate)), max(int64(0), int64(cRead)), max(int64(0), int64(outRaw))
	if inTok == 0 && crTok == 0 && outTok == 0 {
		return spi.UsageEvent{}, false
	}
	msgID := hostenv.FirstString(doc, "requestId", "uuid")
	if msg, ok := doc["message"].(map[string]any); ok {
		msgID = spi.NonEmptyOr(hostenv.FirstString(msg, "id"), msgID)
	}
	if msgID != "" {
		if seen[msgID] {
			return spi.UsageEvent{}, false
		}
		seen[msgID] = true
	}
	tsMs := hostenv.ParseTimestampMs(doc["timestamp"])
	if tsMs <= 0 {
		tsMs = time.Now().UnixMilli()
	}
	modelName := hostenv.FirstString(doc, "model", "modelId")
	if msg, ok := doc["message"].(map[string]any); ok {
		modelName = spi.NonEmptyOr(hostenv.FirstString(msg, "model"), modelName)
	}
	var hitPct *float64
	if tot := inTok + crTok; tot > 0 {
		v := math.Round((float64(crTok)/float64(tot)*100)*10) / 10
		hitPct = &v
	}
	return spi.UsageEvent{
		ID: fmt.Sprintf("wb:%s:%s", convID, spi.NonEmptyOr(msgID, strconv.Itoa(lineNo))),
		ConversationID: convID, StepIndex: lineNo, ProjectName: proj, TimestampMs: tsMs,
		Model: spi.NonEmptyOr(modelName, "auto"), InputTokens: inTok, CacheReadTokens: crTok, OutputTokens: outTok,
		CacheHitPercent: hitPct, Status: "success",
	}, true
}

func ParseRateLimitLog(path string) []spi.UsageEvent {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	if len(raw) > 2*1024*1024 {
		raw = raw[len(raw)-2*1024*1024:]
	}
	var out []spi.UsageEvent
	base := filepath.Base(path)
	for i, line := range strings.Split(string(raw), "\n") {
		low := strings.ToLower(line)
		if !strings.Contains(low, "429") && !strings.Contains(low, "rate limit") && !strings.Contains(low, "too many requests") {
			continue
		}
		m := reWBLogTS.FindStringSubmatch(line)
		if len(m) != 2 {
			continue
		}
		tsMs := codec.ParseDateMs(m[1])
		if tsMs <= 0 {
			continue
		}
		modelName := "workbuddy"
		if mm := reWBLogModel.FindStringSubmatch(line); len(mm) == 2 {
			modelName = mm[1]
		}
		msg := strings.TrimSpace(line)
		if len(msg) > 260 {
			msg = msg[:260] + "..."
		}
		out = append(out, spi.UsageEvent{
			ID: fmt.Sprintf("wb:log:%s:%d:%d", base, tsMs, i+1), ConversationID: "log:" + base,
			StepIndex: i + 1, TimestampMs: tsMs, Model: modelName, Kind: "rate_limit", Status: "error", Error: msg,
		})
	}
	return out
}

func PriorBudgetUsd(planBadge string) float64 {
	p := strings.ToUpper(strings.TrimSpace(planBadge))
	switch {
	case strings.Contains(p, "ENTERPRISE") || strings.Contains(p, "FLAGSHIP"):
		return 120.0
	case strings.Contains(p, "PRO"):
		return 45.0
	default:
		return 15.0
	}
}

func TierPoolKey(planBadge string) string {
	t := strings.ToUpper(strings.TrimSpace(planBadge))
	if t == "" {
		t = "FREE"
	}
	return codec.PlatformID + "::" + t + "::monthly"
}

func ProbeLocalUsageDirs(ctx context.Context, jsonlDirs []string) spi.UsageSourceProbe {
	probe := spi.UsageSourceProbe{SourceLabel: "WorkBuddy 本地 JSONL"}
	for _, dir := range jsonlDirs {
		_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if ctx != nil && ctx.Err() != nil {
				return fs.SkipAll
			}
			if err != nil || d.IsDir() || !strings.HasSuffix(strings.ToLower(d.Name()), ".jsonl") {
				return nil
			}
			probe.CandidateFiles++
			probe.HasLocalData = true
			if info, iErr := d.Info(); iErr == nil {
				probe.TotalBytes += info.Size()
				if ms := info.ModTime().UnixMilli(); ms > probe.NewestFileMs {
					probe.NewestFileMs = ms
				}
			}
			return nil
		})
	}
	return probe
}
