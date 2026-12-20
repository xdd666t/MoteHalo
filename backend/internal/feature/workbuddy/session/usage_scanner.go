package session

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
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
	"motehalo/backend/internal/feature/workbuddy/codec"
)

const (
	wbUsageCacheVersion = 3
	wbUsageCacheFile    = "wb_usage_cache_v3.json"
	wbScanThrottleMs    = 15000
)

type wbFileCacheEntry struct {
	Stamp  string           `json:"stamp"`
	Events []spi.UsageEvent `json:"events"`
}

type wbUsageCacheDisk struct {
	Version int                         `json:"version"`
	Files   map[string]wbFileCacheEntry `json:"files"`
}

// BoundUsageRoot 描述绑定到特定分区/账号的 WorkBuddy 用量日志根目录（含隔离多开实例）。
type BoundUsageRoot struct {
	JSONLDirs  []string
	LogDirs    []string
	AccountKey string
	Partition  string
}

// ScannedEvent 携带扫描出的原始事件及其所属 WorkBuddy 分区（cn / workbuddy_ai）。
type ScannedEvent struct {
	Event     spi.UsageEvent
	Partition string
}

type wbScanCand struct {
	path       string
	key        string
	stamp      string
	isLog      bool
	accountKey string
	partition  string
}

type UsageScanner struct {
	mu       sync.Mutex
	ioMu     sync.Mutex
	cacheDir string
	loaded   bool
	files    map[string]wbFileCacheEntry
	lastScan int64
	cached   []ScannedEvent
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

func (s *UsageScanner) ScanRoots(roots []BoundUsageRoot, force bool) ([]ScannedEvent, bool) {
	s.mu.Lock()
	s.loadDiskCacheLocked()
	nowMs := time.Now().UnixMilli()
	if !force && s.lastScan > 0 && nowMs-s.lastScan < wbScanThrottleMs && s.cached != nil {
		cp, f := append([]ScannedEvent(nil), s.cached...), s.found
		s.mu.Unlock()
		return cp, f
	}
	s.mu.Unlock()

	cands, active, found := collectWBScanCandidates(roots)
	cachedHits, toParse := s.partitionCachedCands(cands, force)
	parsed := parseWBCandsParallel(toParse)
	all, snap := s.mergeWBScanResults(cands, active, cachedHits, toParse, parsed, found, nowMs)

	if snap != nil {
		s.flushCacheSnap(snap)
	}
	return append([]ScannedEvent(nil), all...), found
}

func (s *UsageScanner) loadDiskCacheLocked() {
	if s.loaded || s.cacheDir == "" {
		s.loaded = true
		return
	}
	s.loaded = true
	raw, err := os.ReadFile(filepath.Join(s.cacheDir, wbUsageCacheFile))
	if err != nil {
		return
	}
	var disk wbUsageCacheDisk
	if json.Unmarshal(raw, &disk) == nil && disk.Version == wbUsageCacheVersion && disk.Files != nil {
		s.files = disk.Files
	}
}

func collectWBScanCandidates(roots []BoundUsageRoot) ([]wbScanCand, map[string]bool, bool) {
	cands := make([]wbScanCand, 0, 32)
	active := map[string]bool{}
	found := false

	walkDirSet := func(dirs []string, isLog bool, accountKey, partition string) {
		for _, dir := range dirs {
			if strings.TrimSpace(dir) == "" {
				continue
			}
			cands, found = walkOneWBDir(dir, isLog, accountKey, partition, cands, active, found)
		}
	}

	for _, r := range roots {
		part := codec.NormalizePartition(r.Partition)
		walkDirSet(r.JSONLDirs, false, r.AccountKey, part)
		walkDirSet(r.LogDirs, true, r.AccountKey, part)
	}
	return cands, active, found
}

func walkOneWBDir(dir string, isLog bool, accountKey, partition string, cands []wbScanCand, active map[string]bool, found bool) ([]wbScanCand, bool) {
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if isLog && isSkippedLogSubdir(d.Name()) {
				return fs.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if !matchWBScanFilename(path, d.Name(), isLog) {
			return nil
		}
		if !isLog {
			found = true
		}
		key := strings.ToLower(filepath.ToSlash(path))
		if isLog {
			key = "log:" + key
		}
		if active[key] {
			return nil
		}
		active[key] = true
		if st, sErr := d.Info(); sErr == nil {
			cands = append(cands, wbScanCand{
				path: path, key: key,
				stamp:      fmt.Sprintf("%d:%d", st.ModTime().UnixNano(), st.Size()),
				isLog:      isLog,
				accountKey: accountKey,
				partition:  partition,
			})
		}
		return nil
	})
	return cands, found
}

func isSkippedLogSubdir(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "update", "sandbox", "startup", "perf", "telemetry":
		return true
	default:
		return false
	}
}

func matchWBScanFilename(path, name string, isLog bool) bool {
	low := strings.ToLower(name)
	if isLog {
		if !strings.HasSuffix(low, ".log") && !strings.HasSuffix(low, ".txt") {
			return false
		}
		return !shouldSkipNonLLMLogPath(path)
	}
	return strings.HasSuffix(low, ".jsonl")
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

func (s *UsageScanner) mergeWBScanResults(
	cands []wbScanCand,
	active map[string]bool,
	cachedHits map[string][]spi.UsageEvent,
	toParse []wbScanCand,
	parsed [][]spi.UsageEvent,
	found bool,
	nowMs int64,
) ([]ScannedEvent, map[string]wbFileCacheEntry) {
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

	unique := make(map[string]ScannedEvent, len(cands)*4)
	for _, c := range cands {
		for _, ev := range cachedHits[c.key] {
			if c.accountKey != "" && ev.AccountEmail == "" {
				ev.AccountEmail = c.accountKey
			}
			if prev, exists := unique[ev.ID]; !exists || shouldReplaceWBEvent(prev.Event, ev) {
				unique[ev.ID] = ScannedEvent{Event: ev, Partition: c.partition}
			}
		}
	}

	all := make([]ScannedEvent, 0, len(unique))
	for _, item := range unique {
		all = append(all, item)
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].Event.TimestampMs != all[j].Event.TimestampMs {
			return all[i].Event.TimestampMs > all[j].Event.TimestampMs
		}
		return all[i].Event.ID > all[j].Event.ID
	})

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
	disk := wbUsageCacheDisk{Version: wbUsageCacheVersion, Files: snap}
	if b, err := json.Marshal(disk); err == nil {
		_ = persistence.AtomicWriteFile(filepath.Join(s.cacheDir, wbUsageCacheFile), b, 0o600)
	}
}

func DefaultUsageCapabilities() spi.UsageCapabilities {
	return spi.UsageCapabilities{
		Platform: codec.PlatformID, Mode: "token_full", SourceKind: "local", SourceLabel: i18n.T("workbuddy.usageSourceLabel"),
		HasCacheMetrics: true, HasLatencyMetrics: true, HasErrorEvents: true, HasBucketPrediction: true,
		HasPricingTable: true, CanManualSync: true,
		DataSourceHint: i18n.T("workbuddy.usageSourceHint"),
	}
}

func DefaultPartitionRoots(home, appData string) []BoundUsageRoot {
	return []BoundUsageRoot{
		{
			Partition: codec.PartitionCN,
			JSONLDirs: []string{filepath.Join(home, ".workbuddy", "projects")},
			LogDirs: []string{
				filepath.Join(home, ".workbuddy", "logs"),
				filepath.Join(appData, "WorkBuddy", "logs"),
			},
		},
		{
			Partition: codec.PartitionGlobal,
			JSONLDirs: []string{filepath.Join(home, ".workbuddy-ai", "projects")},
			LogDirs: []string{
				filepath.Join(home, ".workbuddy-ai", "logs"),
				filepath.Join(appData, "WorkBuddy AI", "logs"),
			},
		},
	}
}

func BuildBoundInstanceRoots(insts []spi.ManagedInstance, accKeyByID map[string]string) []BoundUsageRoot {
	seen := make(map[string]bool, len(insts))
	var out []BoundUsageRoot
	for _, inst := range insts {
		prof := strings.TrimSpace(inst.ProfileDir)
		if prof == "" {
			continue
		}
		cl := filepath.Clean(prof)
		if lk := strings.ToLower(cl); seen[lk] {
			continue
		} else {
			seen[lk] = true
		}
		boundKey := accKeyByID[strings.TrimSpace(inst.BindAccountID)]
		out = append(out,
			BoundUsageRoot{
				JSONLDirs:  []string{filepath.Join(cl, ".workbuddy", "projects")},
				LogDirs:    []string{filepath.Join(cl, ".workbuddy", "logs")},
				AccountKey: boundKey,
				Partition:  codec.PartitionCN,
			},
			BoundUsageRoot{
				JSONLDirs:  []string{filepath.Join(cl, ".workbuddy-ai", "projects")},
				LogDirs:    []string{filepath.Join(cl, ".workbuddy-ai", "logs")},
				AccountKey: boundKey,
				Partition:  codec.PartitionGlobal,
			},
		)
	}
	return out
}

func AttributeScannedEvents(
	scanned []ScannedEvent,
	manualMap map[string]string,
	lookupBatch func(scope string) func(int64) string,
	partSingle map[string]string,
) []spi.UsageEvent {
	timelineLookups := make(map[string]func(int64) string, 2)
	events := make([]spi.UsageEvent, len(scanned))
	for i, item := range scanned {
		ev := item.Event
		if ev.AccountEmail == "" {
			part := codec.NormalizePartition(item.Partition)
			if manual := manualMap[ev.ConversationID]; manual != "" {
				ev.AccountEmail = manual
			} else if lookupBatch != nil {
				scope := spi.UsageTimelineScope(codec.PlatformID, part)
				fn, ok := timelineLookups[scope]
				if !ok {
					fn = lookupBatch(scope)
					timelineLookups[scope] = fn
				}
				if fn != nil {
					ev.AccountEmail = fn(ev.TimestampMs)
				}
			}
			if ev.AccountEmail == "" {
				ev.AccountEmail = partSingle[part]
			}
		}
		events[i] = ev
	}
	return events
}

func DefaultPricingRates() []spi.PricingRate {
	return []spi.PricingRate{
		{Model: "deepseek-v4.1-flash", Input: 0.25, Cache: 0.025, Output: 1.00, Source: "reference", VerifiedAt: "2026-12-15"},
		{Model: "hy4-flash-free", Input: 0, Cache: 0, Output: 0, Source: "workbuddy-free", VerifiedAt: "2026-12-15"},
		{Model: "hy4-flash", Input: 0.10, Cache: 0.01, Output: 0.40, Source: "reference", VerifiedAt: "2026-12-15"},
		{Model: "hunyuan-2.0", Input: 0.30, Cache: 0.03, Output: 1.20, Source: "reference", VerifiedAt: "2026-12-15"},
		{Model: "kimi-k2.5", Input: 0.60, Cache: 0.10, Output: 2.50, Source: "reference", VerifiedAt: "2026-12-15"},
		{Model: "minimax-m2.5", Input: 0.30, Cache: 0.03, Output: 1.20, Source: "reference", VerifiedAt: "2026-12-15"},
	}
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
	probe := spi.UsageSourceProbe{SourceLabel: i18n.T("workbuddy.probeSourceLabel")}
	for _, dir := range jsonlDirs {
		if strings.TrimSpace(dir) == "" {
			continue
		}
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
