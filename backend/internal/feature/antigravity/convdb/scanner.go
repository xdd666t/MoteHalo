package convdb

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/ai/spi"
)

const (
	convScanMinIntervalMs = 8 * 1000
	convMaxSQLiteBytes    = 256 * 1024 * 1024
	convArchiveRetMs      = 90 * 24 * 60 * 60 * 1000
	convArchiveMaxReqs    = 20000
)

var ReConvDBFile = regexp.MustCompile(`^[\w-]+\.db$`)

type BoundConvDir struct {
	Dir         string
	AccountKey  string
	SourceScope string
}

type FileEntry struct {
	Stamp  string           `json:"stamp"`
	Events []spi.UsageEvent `json:"events"`
}

type roSQLiteHandle struct {
	db       *sql.DB
	lastUsed time.Time
}

type Scanner struct {
	ingestMu       sync.Mutex // 增量游标在缓存锁外原地更新，同一时间只允许一个写入者。
	mu             sync.Mutex
	homeDir        string
	cacheDir       string
	isolatedHost   bool
	store          *CacheStore
	loaded         bool
	fileCache      map[string]FileEntry
	archiveConvs   map[string][]spi.UsageEvent
	tailCursors    map[string]*tailCursor
	lastScanAt     int64
	lastPruneAt    int64
	cached         []spi.UsageEvent
	cachedFound    bool
	cachedBoundSig string
	cachedDirs     []BoundConvDir
	revision       uint64 // 与 cached 在同一把锁内发布，包括同 ID 的内容修订。

	roMu         sync.Mutex
	roConns      map[string]*roSQLiteHandle
	roSweepTimer *time.Timer

	flushMu      sync.Mutex
	pendingDelta *CacheDelta
	flushTimer   *time.Timer

	scanFlight *convScanCall

	smartMu      sync.Mutex
	smartStatus  spi.SmartRefreshStatus
	smartHistory []int64
}

type convScanCall struct {
	done chan struct{}
	dirs []BoundConvDir
}

func NewScanner(homeDir, cacheDir string, isolated bool) *Scanner {
	return &Scanner{
		homeDir:      homeDir,
		cacheDir:     cacheDir,
		isolatedHost: isolated,
		store:        NewCacheStore(cacheDir),
		fileCache:    make(map[string]FileEntry),
		archiveConvs: make(map[string][]spi.UsageEvent),
		tailCursors:  make(map[string]*tailCursor),
		roConns:      make(map[string]*roSQLiteHandle),
	}
}

func (s *Scanner) CLIDataDir() string {
	if s.homeDir == "" {
		return ""
	}
	cliDir := filepath.Join(s.homeDir, ".gemini", "antigravity-cli")
	if !s.isolatedHost {
		if c := strings.TrimSpace(os.Getenv("ANTIGRAVITY_CLI_DATA_DIR")); c != "" {
			cliDir = c
		}
	}
	return filepath.Clean(cliDir)
}

func (s *Scanner) DataDirs() []string {
	var cands []string
	if !s.isolatedHost {
		if c := strings.TrimSpace(os.Getenv("ANTIGRAVITY_APP_DATA_DIR")); c != "" {
			cands = append(cands, c)
		}
	}
	if s.homeDir != "" {
		cands = append(cands, filepath.Join(s.homeDir, ".gemini", "antigravity"))
		cliDir := filepath.Join(s.homeDir, ".gemini", "antigravity-cli")
		if !s.isolatedHost {
			if c := strings.TrimSpace(os.Getenv("ANTIGRAVITY_CLI_DATA_DIR")); c != "" {
				cliDir = c
			}
		}
		cands = append(cands, cliDir)
	}
	seen := map[string]bool{}
	var out []string
	for _, d := range cands {
		cl := filepath.Clean(d)
		k := strings.ToLower(cl)
		if !seen[k] {
			seen[k] = true
			out = append(out, cl)
		}
	}
	return out
}

func (s *Scanner) SmartRefreshSnapshot() *spi.SmartRefreshStatus {
	if s == nil {
		return nil
	}
	s.smartMu.Lock()
	cp := s.smartStatus
	s.smartMu.Unlock()
	return &cp
}

func (s *Scanner) UpdateSmartDrift(anyAnchorChanged bool) {
	if s == nil {
		return
	}
	s.smartMu.Lock()
	defer s.smartMu.Unlock()
	if anyAnchorChanged {
		s.smartStatus.DriftMultiplier = 1.0
		return
	}
	cur := s.smartStatus.DriftMultiplier
	switch {
	case cur < 1.5:
		s.smartStatus.DriftMultiplier = 1.5
	case cur < 2.0:
		s.smartStatus.DriftMultiplier = 2.0
	default:
		s.smartStatus.DriftMultiplier = 3.0
	}
}

func (s *Scanner) WithSmartState(fn func(st *spi.SmartRefreshStatus, history *[]int64)) {
	if s == nil || fn == nil {
		return
	}
	s.smartMu.Lock()
	defer s.smartMu.Unlock()
	fn(&s.smartStatus, &s.smartHistory)
}

func (s *Scanner) ensureLoaded() {
	s.mu.Lock()
	if s.loaded {
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()

	files, archive := s.store.LoadAll()

	s.mu.Lock()
	if !s.loaded {
		s.fileCache = files
		s.archiveConvs = archive
		s.loaded = true
	}
	s.mu.Unlock()
}

func (s *Scanner) ScanWithBoundDirs(ctx context.Context, bypassThrottle, forceAll bool, boundDirs []BoundConvDir) ([]spi.UsageEvent, bool) {
	s.Refresh(ctx, bypassThrottle, forceAll, boundDirs)
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.cached), s.cachedFound
}

// SnapshotIfChanged 仅当版本号与 expectedRev 不一致或 forceClone 时拷贝当前缓存事件，避免无变更时分配。
func (s *Scanner) SnapshotIfChanged(expectedRev uint64, forceClone bool) (uint64, []spi.UsageEvent, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rev := s.revision
	if !forceClone && rev == expectedRev {
		return rev, nil, false
	}
	return rev, slices.Clone(s.cached), true
}

func (s *Scanner) Revision() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.revision
}

func (s *Scanner) CachedSnapshot() []spi.UsageEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.cached)
}

func (s *Scanner) SeedCached(lastScanAt int64, events []spi.UsageEvent) {
	s.mu.Lock()
	s.loaded = true
	s.lastScanAt = lastScanAt
	s.cached = events
	s.mu.Unlock()
}

func (s *Scanner) SetFileCacheEntry(key string, ent FileEntry) {
	s.mu.Lock()
	s.loaded = true
	s.fileCache[key] = ent
	s.mu.Unlock()
}

func (s *Scanner) SetArchiveEvents(convID string, events []spi.UsageEvent) {
	s.mu.Lock()
	s.loaded = true
	s.archiveConvs[convID] = events
	s.mu.Unlock()
}

func (s *Scanner) ResetLastPruneAt() {
	s.mu.Lock()
	s.lastPruneAt = 0
	s.mu.Unlock()
}

// Refresh 只保证完成对账。需要修改事件的调用者另取副本，实时额度可先核对版本。
func (s *Scanner) Refresh(ctx context.Context, bypassThrottle, forceAll bool, boundDirs []BoundConvDir) {
	s.ensureLoaded()
	for {
		if ctx != nil && ctx.Err() != nil {
			return
		}
		s.mu.Lock()
		age := time.Now().UnixMilli() - s.lastScanAt
		if !bypassThrottle && !forceAll && age >= 0 && age < convScanMinIntervalMs &&
			s.cached != nil && slices.Equal(s.cachedDirs, boundDirs) {
			s.mu.Unlock()
			return
		}
		if call := s.scanFlight; call != nil {
			s.mu.Unlock()
			select {
			case <-call.done:
				if !forceAll && slices.Equal(call.dirs, boundDirs) {
					return
				}
				continue
			case <-ctxDone(ctx):
				return
			}
		}
		call := &convScanCall{done: make(chan struct{}), dirs: slices.Clone(boundDirs)}
		s.scanFlight = call
		revision := s.revision
		s.mu.Unlock()
		s.runScanConcurrent(ctx, forceAll, boundDirs, revision)
		s.mu.Lock()
		s.scanFlight = nil
		close(call.done)
		s.mu.Unlock()
		return
	}
}

func ctxDone(ctx context.Context) <-chan struct{} {
	if ctx == nil {
		return nil
	}
	return ctx.Done()
}

type convFileCandidate struct {
	dbPath      string
	cacheKey    string
	convID      string
	stamp       string
	accountKey  string
	sourceScope string
}

type convParseResult struct {
	cand   convFileCandidate
	events []spi.UsageEvent
	ok     bool
}

func convEntryName(ent os.DirEntry) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(ent.Name())
	}
	return ent.Name()
}

func (s *Scanner) runScanConcurrent(ctx context.Context, forceAll bool, boundDirs []BoundConvDir, revision uint64) {
	nowMs := time.Now().UnixMilli()
	sources, boundSig := s.collectScanSources(boundDirs)
	candidates, activePaths, foundLocal, ok := discoverConvCandidates(ctx, sources)
	if !ok {
		return
	}

	s.mu.Lock()
	if s.revision != revision || (ctx != nil && ctx.Err() != nil) {
		s.mu.Unlock()
		return
	}
	cachedHits, toParse := s.partitionScanCandidatesLocked(candidates, forceAll)
	if s.canShortCircuitScanLocked(forceAll, len(toParse), len(activePaths), foundLocal, boundSig, nowMs) {
		s.lastScanAt = nowMs
		s.cachedDirs = slices.Clone(boundDirs)
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()

	parsedResults := parseConvCandidatesConcurrent(ctx, toParse)
	delta, committed := s.commitScanResults(ctx, revision, parsedResults, candidates, activePaths, cachedHits, boundDirs, foundLocal, boundSig, nowMs)
	if committed && (len(delta.Upserts) > 0 || len(delta.DeletedKeys) > 0 || len(delta.ArchiveUpserts) > 0) {
		s.store.SaveDelta(delta)
	}
}

func (s *Scanner) collectScanSources(boundDirs []BoundConvDir) ([]BoundConvDir, string) {
	sources := make([]BoundConvDir, 0, len(s.DataDirs())+len(boundDirs))
	seenDirs := map[string]bool{}
	cliDir := strings.ToLower(s.CLIDataDir())
	appendSource := func(dir, accountKey, sourceScope string) {
		cl := filepath.Clean(dir)
		lk := strings.ToLower(cl)
		if cl != "" && !seenDirs[lk] {
			seenDirs[lk] = true
			sources = append(sources, BoundConvDir{Dir: cl, AccountKey: accountKey, SourceScope: sourceScope})
		}
	}
	for _, b := range boundDirs {
		appendSource(b.Dir, b.AccountKey, b.SourceScope)
	}
	for _, d := range s.DataDirs() {
		scope := ""
		if cliDir != "" && strings.EqualFold(filepath.Clean(d), cliDir) {
			scope = "cli"
		}
		appendSource(d, "", scope)
	}
	var sigB strings.Builder
	for _, b := range sources {
		sigB.WriteString(strings.ToLower(b.Dir))
		sigB.WriteByte('=')
		sigB.WriteString(b.AccountKey)
		sigB.WriteByte(':')
		sigB.WriteString(b.SourceScope)
		sigB.WriteByte('|')
	}
	return sources, sigB.String()
}

func discoverConvCandidates(ctx context.Context, sources []BoundConvDir) ([]convFileCandidate, map[string]bool, bool, bool) {
	candidates := make([]convFileCandidate, 0, 64)
	activePaths := make(map[string]bool, 64)
	foundLocal := false
	for _, src := range sources {
		if ctx != nil && ctx.Err() != nil {
			return nil, nil, false, false
		}
		dirCands, dirOK := scanConvDirEntries(src)
		if !dirOK {
			return nil, nil, false, false
		}
		for _, c := range dirCands {
			foundLocal = true
			activePaths[c.cacheKey] = true
			candidates = append(candidates, c)
		}
	}
	return candidates, activePaths, foundLocal, true
}

func scanConvDirEntries(src BoundConvDir) ([]convFileCandidate, bool) {
	convDir := filepath.Join(src.Dir, "conversations")
	entries, err := os.ReadDir(convDir)
	if err != nil {
		return nil, os.IsNotExist(err)
	}
	wals := make(map[string]os.DirEntry)
	for _, ent := range entries {
		if db, ok := strings.CutSuffix(convEntryName(ent), "-wal"); ok {
			wals[db] = ent
		}
	}
	var out []convFileCandidate
	for _, ent := range entries {
		if ent.IsDir() || !ReConvDBFile.MatchString(ent.Name()) {
			continue
		}
		dbPath := filepath.Join(convDir, ent.Name())
		stamp := convFileStampFromEntry(dbPath, ent) + "|"
		if wal := wals[convEntryName(ent)]; wal != nil {
			stamp += convFileStampFromEntry(dbPath+"-wal", wal)
		}
		out = append(out, convFileCandidate{
			dbPath:      dbPath,
			cacheKey:    strings.ToLower(filepath.ToSlash(dbPath)),
			convID:      strings.TrimSuffix(ent.Name(), ".db"),
			stamp:       stamp,
			accountKey:  src.AccountKey,
			sourceScope: src.SourceScope,
		})
	}
	return out, true
}

func (s *Scanner) partitionScanCandidatesLocked(candidates []convFileCandidate, forceAll bool) (map[string][]spi.UsageEvent, []convFileCandidate) {
	cachedHits := make(map[string][]spi.UsageEvent, len(candidates))
	toParse := make([]convFileCandidate, 0, 16)
	for _, cand := range candidates {
		cached, ok := s.fileCache[cand.cacheKey]
		if !forceAll && ok && cand.stamp != "|" && cached.Stamp == cand.stamp {
			cachedHits[cand.cacheKey] = cached.Events
		} else {
			toParse = append(toParse, cand)
		}
	}
	return cachedHits, toParse
}

func (s *Scanner) canShortCircuitScanLocked(forceAll bool, toParseCount, activeCount int, foundLocal bool, boundSig string, nowMs int64) bool {
	return !forceAll &&
		toParseCount == 0 &&
		activeCount == len(s.fileCache) &&
		s.cached != nil &&
		s.cachedFound == foundLocal &&
		s.cachedBoundSig == boundSig &&
		s.lastPruneAt > 0 && nowMs-s.lastPruneAt < 3600*1000
}

func (s *Scanner) commitScanResults(
	ctx context.Context,
	revision uint64,
	parsedResults []convParseResult,
	candidates []convFileCandidate,
	activePaths map[string]bool,
	cachedHits map[string][]spi.UsageEvent,
	boundDirs []BoundConvDir,
	foundLocal bool,
	boundSig string,
	nowMs int64,
) (CacheDelta, bool) {
	cutoff := nowMs - convArchiveRetMs
	delta := CacheDelta{
		Upserts:         make(map[string]FileEntry, len(parsedResults)),
		ArchiveUpserts:  make(map[string][]spi.UsageEvent),
		ArchivePruneMin: cutoff,
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.revision != revision || (ctx != nil && ctx.Err() != nil) {
		return delta, false
	}
	for _, res := range parsedResults {
		if res.ok {
			ent := FileEntry{Stamp: res.cand.stamp, Events: res.events}
			s.fileCache[res.cand.cacheKey] = ent
			delta.Upserts[res.cand.cacheKey] = ent
			cachedHits[res.cand.cacheKey] = res.events
		} else if prev, ok := s.fileCache[res.cand.cacheKey]; ok {
			cachedHits[res.cand.cacheKey] = prev.Events
		}
	}
	parsedConvs, unique := collectActiveUniqueEvents(candidates, cachedHits)
	s.archiveDeletedFilesLocked(activePaths, cutoff, &delta)
	s.mergeFreshArchiveLocked(parsedConvs, unique, cutoff)

	s.cached = sortUniqueEventsDESC(unique)
	s.revision++
	s.cachedDirs = slices.Clone(boundDirs)
	s.cachedFound = foundLocal
	s.cachedBoundSig = boundSig
	s.lastScanAt = nowMs
	s.lastPruneAt = nowMs
	return delta, true
}

func collectActiveUniqueEvents(candidates []convFileCandidate, cachedHits map[string][]spi.UsageEvent) (map[string]bool, map[string]spi.UsageEvent) {
	parsedConvs := make(map[string]bool, len(candidates))
	unique := make(map[string]spi.UsageEvent, len(candidates)*8)
	for _, cand := range candidates {
		parsedConvs[cand.convID] = true
		for _, ev := range cachedHits[cand.cacheKey] {
			if cand.accountKey != "" {
				ev.AccountEmail = cand.accountKey
			}
			if cand.sourceScope != "" {
				ev.SourceScope = cand.sourceScope
			}
			if _, dup := unique[ev.ID]; !dup {
				unique[ev.ID] = ev
			}
		}
	}
	return parsedConvs, unique
}

func (s *Scanner) archiveDeletedFilesLocked(activePaths map[string]bool, cutoff int64, delta *CacheDelta) {
	for k, ent := range s.fileCache {
		if activePaths[k] {
			continue
		}
		delete(s.fileCache, k)
		delta.DeletedKeys = append(delta.DeletedKeys, k)
		convID, kept := filterKeptArchiveEvents(ent.Events, cutoff)
		if convID != "" && len(kept) > 0 {
			s.archiveConvs[convID] = kept
			delta.ArchiveUpserts[convID] = kept
		}
	}
}

func filterKeptArchiveEvents(events []spi.UsageEvent, cutoff int64) (string, []spi.UsageEvent) {
	var kept []spi.UsageEvent
	convID := ""
	for _, ev := range events {
		if ev.TimestampMs < cutoff {
			continue
		}
		kept = append(kept, ev)
		if convID == "" {
			convID = ev.ConversationID
		}
	}
	return convID, kept
}

func (s *Scanner) mergeFreshArchiveLocked(parsedConvs map[string]bool, unique map[string]spi.UsageEvent, cutoff int64) {
	for cid, evs := range s.archiveConvs {
		if parsedConvs[cid] {
			continue
		}
		hasFresh := false
		for _, ev := range evs {
			if ev.TimestampMs < cutoff {
				continue
			}
			hasFresh = true
			if _, dup := unique[ev.ID]; !dup {
				unique[ev.ID] = ev
			}
		}
		if !hasFresh {
			delete(s.archiveConvs, cid)
		}
	}
}

func sortUniqueEventsDESC(unique map[string]spi.UsageEvent) []spi.UsageEvent {
	all := make([]spi.UsageEvent, 0, len(unique))
	for _, ev := range unique {
		all = append(all, ev)
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].TimestampMs != all[j].TimestampMs {
			return all[i].TimestampMs > all[j].TimestampMs
		}
		return all[i].ID < all[j].ID
	})
	return all
}
