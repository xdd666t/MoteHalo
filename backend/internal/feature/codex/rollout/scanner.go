package rollout

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/persistence"
	"motehalo/backend/internal/feature/codex/proto"
)

type BoundRolloutRoot struct {
	Dir        string
	AccountKey string
}

type TokTuple struct{ Input, Cached, Output, Reasoning, Total int64 }

type CachedRolloutFile struct {
	Stamp             string               `json:"stamp"`
	LastOffset        int64                `json:"lastOffset,omitempty"`
	LastSize          int64                `json:"lastSize,omitempty"`
	PrevTotal         TokTuple             `json:"prevTotal,omitempty"`
	HasPrev           bool                 `json:"hasPrev,omitempty"`
	StepIdx           int                  `json:"stepIdx,omitempty"`
	LineNo            int                  `json:"lineNo,omitempty"`
	ConvID            string               `json:"convId,omitempty"`
	ProjPath          string               `json:"projPath,omitempty"`
	ProjName          string               `json:"projName,omitempty"`
	Src               string               `json:"src,omitempty"`
	CurModel          string               `json:"curModel,omitempty"`
	Events            []spi.UsageEvent     `json:"events"`
	Weekly            *proto.WeeklySample  `json:"weekly,omitempty"`
	WeeklySamples     []proto.WeeklySample `json:"weeklySamples,omitempty"`
	WeeklyScanned     bool                 `json:"weeklyScanned,omitempty"`
	WeeklyStreamV2    bool                 `json:"weeklyStreamV2,omitempty"`
	TimingV1          bool                 `json:"timingV1,omitempty"`
	ForkDeltaV1       bool                 `json:"forkDeltaV1,omitempty"`
	StepStartMs       int64                `json:"stepStartMs,omitempty"`
	StepFirstTokMs    int64                `json:"stepFirstTokMs,omitempty"`
	StepModelEndMs    int64                `json:"stepModelEndMs,omitempty"`
	NextStepStartMs   int64                `json:"nextStepStartMs,omitempty"`
	StepSawToolExec   bool                 `json:"stepSawToolExec,omitempty"`
	TurnStartEventIdx int                  `json:"turnStartEventIdx,omitempty"`
}

type Scanner struct {
	activeTurns   map[string]string
	mu            sync.Mutex
	ioMu          sync.Mutex
	cachePath     string
	files         map[string]CachedRolloutFile
	lastScanAt    int64
	lastScopeKey  string
	cachedEvents  []spi.UsageEvent
	weeklyByEvent map[string]proto.WeeklySample
}

func NewScanner(cacheDir string) *Scanner {
	s := &Scanner{files: make(map[string]CachedRolloutFile)}
	if strings.TrimSpace(cacheDir) != "" {
		s.cachePath = filepath.Join(cacheDir, "codex_rollout_cache_v1.json")
		if raw, err := os.ReadFile(s.cachePath); err == nil && len(raw) > 0 {
			var loaded map[string]CachedRolloutFile
			if json.Unmarshal(raw, &loaded) == nil && loaded != nil {
				s.files = loaded
			}
		}
	}
	return s
}

func (s *Scanner) WeeklySamplesSnapshot() map[string]proto.WeeklySample {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	samples := s.weeklyByEvent
	s.mu.Unlock()
	return samples
}

func (s *Scanner) CachePath() string { return s.cachePath }

func (s *Scanner) CachedFileCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.files)
}

func (s *Scanner) DowngradeWeeklyStreamCacheV1() {
	s.mu.Lock()
	snap := make(map[string]CachedRolloutFile, len(s.files))
	for k, file := range s.files {
		file.WeeklyStreamV2, file.WeeklySamples, file.Weekly = false, nil, nil
		s.files[k] = file
		snap[k] = file
	}
	s.mu.Unlock()
	s.saveCacheSnapshot(snap)
}

func (s *Scanner) saveCacheSnapshot(snap map[string]CachedRolloutFile) {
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

func (s *Scanner) Scan(ctx context.Context, roots []string, force bool) []spi.UsageEvent {
	return s.ScanWithBoundRoots(ctx, roots, nil, force)
}

type candRolloutFile struct {
	path       string
	key        string
	stamp      string
	size       int64
	accountKey string
}

type rolloutParseJob struct {
	path       string
	key        string
	stamp      string
	size       int64
	accountKey string
	prev       *CachedRolloutFile
}

func (s *Scanner) ScanWithBoundRoots(ctx context.Context, roots []string, boundRoots []BoundRolloutRoot, force bool) []spi.UsageEvent {
	sources, scopeKey := buildScanSources(roots, boundRoots)
	nowMs := time.Now().UnixMilli()
	cands, seenKeys := walkRolloutCandidates(ctx, sources)

	jobs, cachedHits, fastOut, hitCache := s.planRolloutJobs(cands, seenKeys, scopeKey, nowMs, force)
	if hitCache {
		return fastOut
	}
	parsed := runRolloutWorkers(ctx, jobs)
	out, persistSnap := s.mergeRolloutScanResults(cands, seenKeys, jobs, parsed, cachedHits, scopeKey, nowMs)
	if persistSnap != nil {
		s.saveCacheSnapshot(persistSnap)
	}
	return out
}

func buildScanSources(roots []string, boundRoots []BoundRolloutRoot) ([]BoundRolloutRoot, string) {
	sources := make([]BoundRolloutRoot, 0, len(roots)+len(boundRoots))
	seenDirs := map[string]bool{}
	var scopeParts []string
	for _, b := range boundRoots {
		cl := filepath.Clean(b.Dir)
		lk := strings.ToLower(cl)
		if cl != "" && !seenDirs[lk] {
			seenDirs[lk] = true
			sources = append(sources, BoundRolloutRoot{Dir: cl, AccountKey: b.AccountKey})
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
			sources = append(sources, BoundRolloutRoot{Dir: cl})
			scopeParts = append(scopeParts, lk)
		}
	}
	return sources, strings.Join(scopeParts, "|")
}

func walkRolloutCandidates(ctx context.Context, sources []BoundRolloutRoot) ([]candRolloutFile, map[string]struct{}) {
	cands := make([]candRolloutFile, 0, 32)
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
				cands = append(cands, candRolloutFile{
					path: path, key: key, stamp: stamp, size: info.Size(), accountKey: src.AccountKey,
				})
				return nil
			})
		}
	}
	return cands, seenKeys
}

func (s *Scanner) planRolloutJobs(
	cands []candRolloutFile,
	seenKeys map[string]struct{},
	scopeKey string,
	nowMs int64,
	force bool,
) ([]rolloutParseJob, map[string][]spi.UsageEvent, []spi.UsageEvent, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	jobs := make([]rolloutParseJob, 0, 8)
	cachedHits := make(map[string][]spi.UsageEvent, len(cands))
	for _, cf := range cands {
		c, ok := s.files[cf.key]
		if ok && (!c.TimingV1 || !c.ForkDeltaV1) && len(c.Events) > 0 {
			ok = false
		}
		if ok && (!c.WeeklyScanned || !c.WeeklyStreamV2) && len(c.Events) > 0 && c.Events[len(c.Events)-1].TimestampMs >= nowMs-proto.SevenDaysMs {
			ok = false
		}
		if ok && !force && c.Stamp == cf.stamp {
			cachedHits[cf.key] = c.Events
			continue
		}
		var prev *CachedRolloutFile
		if ok && !force && c.LastOffset > 0 && c.LastSize > 0 && cf.size >= c.LastSize && cf.size > c.LastOffset {
			cp := c
			prev = &cp
		}
		jobs = append(jobs, rolloutParseJob{
			path: cf.path, key: cf.key, stamp: cf.stamp, size: cf.size, accountKey: cf.accountKey, prev: prev,
		})
	}
	if !force && len(jobs) == 0 && len(seenKeys) == len(s.files) && s.lastScopeKey == scopeKey && s.cachedEvents != nil {
		out := append([]spi.UsageEvent(nil), s.cachedEvents...)
		s.lastScanAt = nowMs
		return nil, nil, out, true
	}
	return jobs, cachedHits, nil, false
}

func runRolloutWorkers(ctx context.Context, jobs []rolloutParseJob) []CachedRolloutFile {
	parsed := make([]CachedRolloutFile, len(jobs))
	if len(jobs) == 0 {
		return parsed
	}
	if len(jobs) == 1 {
		parsed[0] = parseRolloutIncremental(jobs[0].path, jobs[0].stamp, jobs[0].size, jobs[0].prev)
		return parsed
	}
	workers := min(len(jobs), min(6, max(2, runtime.NumCPU())))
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
	return parsed
}

func (s *Scanner) mergeRolloutScanResults(
	cands []candRolloutFile,
	seenKeys map[string]struct{},
	jobs []rolloutParseJob,
	parsed []CachedRolloutFile,
	cachedHits map[string][]spi.UsageEvent,
	scopeKey string,
	nowMs int64,
) ([]spi.UsageEvent, map[string]CachedRolloutFile) {
	s.mu.Lock()
	defer s.mu.Unlock()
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
	weekly := make(map[string]proto.WeeklySample)
	for _, cf := range cands {
		collectFileSamples(s.files[cf.key], weekly)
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

	var persistSnap map[string]CachedRolloutFile
	if dirty && s.cachePath != "" {
		persistSnap = make(map[string]CachedRolloutFile, len(s.files))
		for k, v := range s.files {
			persistSnap[k] = v
		}
	}
	return append([]spi.UsageEvent(nil), out...), persistSnap
}

func collectFileSamples(f CachedRolloutFile, dst map[string]proto.WeeklySample) {
	if len(f.WeeklySamples) > 0 {
		for _, ws := range f.WeeklySamples {
			dst[ws.EventID] = ws
		}
		return
	}
	if f.Weekly != nil {
		dst[f.Weekly.EventID] = *f.Weekly
	}
}
