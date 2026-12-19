package codec

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/persistence"
)

const (
	usageCacheVersion = 3
	scanMinIntervalMs = 15 * 1000
	archiveRetMs      = 90 * 24 * 60 * 60 * 1000
	archiveMaxReqs    = 20000
)

type LocalSource struct {
	Channel string
	DBPath  string
	CLIDir  string
}

type fileEventsEntry struct {
	Stamp  string           `json:"stamp"`
	Events []spi.UsageEvent `json:"events"`
}

type scanCandidate struct {
	path    string
	key     string
	stamp   string
	channel string
	isDB    bool
}

type scanParseRes struct {
	evs []spi.UsageEvent
	ok  bool
}

// UsageScanner 双源只读增量扫描 Qoder/QoderCN local.db（仅元数据，绝不读正文）与 ~/.qoder/projects JSONL。
type UsageScanner struct {
	mu           sync.Mutex
	ioMu         sync.Mutex
	cacheDir     string
	loadedDisk   bool
	fileCache    map[string]fileEventsEntry
	archive      []spi.UsageEvent
	lastScanAt   int64
	cachedEvents []spi.UsageEvent
}

func NewUsageScanner(cacheDir string) *UsageScanner {
	return &UsageScanner{cacheDir: cacheDir, fileCache: make(map[string]fileEventsEntry)}
}

func (s *UsageScanner) loadDiskLocked() {
	if s.loadedDisk || s.cacheDir == "" {
		s.loadedDisk = true
		return
	}
	s.loadedDisk = true
	if raw, err := os.ReadFile(filepath.Join(s.cacheDir, "qoder_events_cache_v3.json")); err == nil {
		var disk struct {
			Version int                        `json:"version"`
			Files   map[string]fileEventsEntry `json:"files"`
		}
		if json.Unmarshal(raw, &disk) == nil && disk.Version == usageCacheVersion && disk.Files != nil {
			s.fileCache = disk.Files
		}
	}
	if raw, err := os.ReadFile(filepath.Join(s.cacheDir, "qoder_usage_archive_v2.json")); err == nil {
		var archived []spi.UsageEvent
		if json.Unmarshal(raw, &archived) == nil {
			s.archive = archived
		}
	}
}

func (s *UsageScanner) flushSnapshot(files map[string]fileEventsEntry, archive []spi.UsageEvent) {
	if s.cacheDir == "" {
		return
	}
	s.ioMu.Lock()
	defer s.ioMu.Unlock()
	_ = os.MkdirAll(s.cacheDir, 0o700)
	if b, err := json.Marshal(struct {
		Version int                        `json:"version"`
		Files   map[string]fileEventsEntry `json:"files"`
	}{Version: usageCacheVersion, Files: files}); err == nil {
		_ = persistence.AtomicWriteFile(filepath.Join(s.cacheDir, "qoder_events_cache_v3.json"), b, 0o600)
	}
	if b, err := json.Marshal(archive); err == nil {
		_ = persistence.AtomicWriteFile(filepath.Join(s.cacheDir, "qoder_usage_archive_v2.json"), b, 0o600)
	}
}

func (s *UsageScanner) Scan(sources []LocalSource, force bool) []spi.UsageEvent {
	s.mu.Lock()
	s.loadDiskLocked()
	nowMs := time.Now().UnixMilli()
	if !force && s.lastScanAt > 0 && nowMs-s.lastScanAt < scanMinIntervalMs && s.cachedEvents != nil {
		cp := append([]spi.UsageEvent(nil), s.cachedEvents...)
		s.mu.Unlock()
		return cp
	}
	s.mu.Unlock()

	cands, activePaths := collectScanCandidates(sources)
	cachedHits, toParse := s.partitionCachedCandidates(cands, force)
	parsed := parseScanCandidatesParallel(toParse)
	all, filesSnap, archSnap := s.mergeScanResults(cands, activePaths, cachedHits, toParse, parsed, nowMs)

	if filesSnap != nil {
		s.flushSnapshot(filesSnap, archSnap)
	}
	return append([]spi.UsageEvent(nil), all...)
}

func collectScanCandidates(sources []LocalSource) ([]scanCandidate, map[string]struct{}) {
	cands := make([]scanCandidate, 0, 32)
	activePaths := map[string]struct{}{}
	for _, src := range sources {
		if src.DBPath != "" && hostenv.FileExistsRegular(src.DBPath) {
			key := strings.ToLower(filepath.ToSlash(src.DBPath))
			activePaths[key] = struct{}{}
			cands = append(cands, scanCandidate{
				path: src.DBPath, key: key,
				stamp: fileStamp(src.DBPath) + "|" + fileStamp(src.DBPath+"-wal"),
				channel: src.Channel, isDB: true,
			})
		}
		cands = appendCLICandidates(cands, activePaths, src)
	}
	return cands, activePaths
}

func appendCLICandidates(cands []scanCandidate, activePaths map[string]struct{}, src LocalSource) []scanCandidate {
	if src.CLIDir == "" {
		return cands
	}
	st, err := os.Stat(src.CLIDir)
	if err != nil || !st.IsDir() {
		return cands
	}
	_ = filepath.WalkDir(src.CLIDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(strings.ToLower(d.Name()), ".jsonl") {
			return nil
		}
		key := strings.ToLower(filepath.ToSlash(path))
		activePaths[key] = struct{}{}
		cands = append(cands, scanCandidate{path: path, key: key, stamp: fileStamp(path), channel: src.Channel})
		return nil
	})
	return cands
}

func (s *UsageScanner) partitionCachedCandidates(cands []scanCandidate, force bool) (map[string][]spi.UsageEvent, []scanCandidate) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cachedHits := make(map[string][]spi.UsageEvent, len(cands))
	toParse := make([]scanCandidate, 0, 8)
	for _, c := range cands {
		if ent, ok := s.fileCache[c.key]; !force && ok && ent.Stamp == c.stamp {
			cachedHits[c.key] = ent.Events
		} else {
			toParse = append(toParse, c)
		}
	}
	return cachedHits, toParse
}

func parseScanCandidatesParallel(toParse []scanCandidate) []scanParseRes {
	parsed := make([]scanParseRes, len(toParse))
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
				c := toParse[i]
				if c.isDB {
					evs, ok := readLocalDBEvents(c.path, c.channel)
					parsed[i] = scanParseRes{evs: evs, ok: ok}
				} else {
					evs, ok := parseCLIJSONL(c.path, c.channel)
					parsed[i] = scanParseRes{evs: evs, ok: ok}
				}
			}
		}()
	}
	wg.Wait()
	return parsed
}

func (s *UsageScanner) mergeScanResults(cands []scanCandidate, activePaths map[string]struct{}, cachedHits map[string][]spi.UsageEvent, toParse []scanCandidate, parsed []scanParseRes, nowMs int64) ([]spi.UsageEvent, map[string]fileEventsEntry, []spi.UsageEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	for i, c := range toParse {
		if parsed[i].ok {
			s.fileCache[c.key] = fileEventsEntry{Stamp: c.stamp, Events: parsed[i].evs}
			cachedHits[c.key] = parsed[i].evs
			changed = true
		} else if prev, ok := s.fileCache[c.key]; ok {
			cachedHits[c.key] = prev.Events
		}
	}
	for k := range s.fileCache {
		if _, ok := activePaths[k]; !ok {
			delete(s.fileCache, k)
			changed = true
		}
	}
	unique := map[string]spi.UsageEvent{}
	for _, c := range cands {
		for _, ev := range cachedHits[c.key] {
			unique[ev.ID] = ev
		}
	}
	cutoff := nowMs - archiveRetMs
	for _, ev := range s.archive {
		if ev.TimestampMs >= cutoff {
			if _, dup := unique[ev.ID]; !dup {
				unique[ev.ID] = ev
			}
		}
	}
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
	var filesSnap map[string]fileEventsEntry
	var archSnap []spi.UsageEvent
	if changed {
		lim := min(len(all), archiveMaxReqs)
		s.archive = append([]spi.UsageEvent(nil), all[:lim]...)
		if s.cacheDir != "" {
			filesSnap = make(map[string]fileEventsEntry, len(s.fileCache))
			for k, v := range s.fileCache {
				filesSnap[k] = v
			}
			archSnap = append([]spi.UsageEvent(nil), s.archive...)
		}
	}
	s.cachedEvents = all
	s.lastScanAt = nowMs
	return all, filesSnap, archSnap
}

func fileStamp(path string) string {
	fi, err := os.Stat(path)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%d:%d", fi.Size(), fi.ModTime().UnixNano())
}

func openReadOnlySQLiteCopy(srcPath string) (*sql.DB, func(), error) {
	tmpDir, err := os.MkdirTemp("", "motehalo-qoder-ro-*")
	if err != nil {
		return nil, func() {}, err
	}
	cleanup := func() { _ = os.RemoveAll(tmpDir) }
	copyOne := func(src, dst string) error {
		in, err := os.Open(src)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.Create(dst)
		if err != nil {
			return err
		}
		_, cErr := io.Copy(out, in)
		_ = out.Close()
		return cErr
	}
	dstDB := filepath.Join(tmpDir, "local.db")
	if err := copyOne(srcPath, dstDB); err != nil {
		cleanup()
		return nil, func() {}, err
	}
	for _, suf := range []string{"-wal", "-shm"} {
		if hostenv.FileExistsRegular(srcPath + suf) {
			_ = copyOne(srcPath+suf, dstDB+suf)
		}
	}
	db, err := sql.Open("sqlite", fmt.Sprintf("file:%s?mode=ro&_busy_timeout=2000", filepath.ToSlash(dstDB)))
	if err != nil {
		cleanup()
		return nil, func() {}, err
	}
	return db, func() { _ = db.Close(); cleanup() }, nil
}

// readLocalDBEvents 只读探测 chat_message 与 chat_session 元数据列（绝不查询或暴露聊天正文 content）。
func readLocalDBEvents(dbPath, channel string) ([]spi.UsageEvent, bool) {
	db, cleanup, err := openReadOnlySQLiteCopy(dbPath)
	if err != nil {
		return nil, false
	}
	defer cleanup()

	colSet := readTableColumns(db, "chat_message")
	if !colSet["token_info"] {
		return nil, false
	}
	sessProject := readSessionTitles(db)
	query := buildLocalDBQuery(colSet)
	mRows, err := db.Query(query)
	if err != nil {
		return nil, false
	}
	defer mRows.Close()

	var events []spi.UsageEvent
	step := 0
	for mRows.Next() {
		ev, ok := scanLocalDBEventRow(mRows, channel, sessProject, step+1)
		if ok {
			step++
			events = append(events, ev)
		}
	}
	return events, true
}

func readTableColumns(db *sql.DB, table string) map[string]bool {
	colSet := map[string]bool{}
	rows, err := db.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		return colSet
	}
	defer rows.Close()
	for rows.Next() {
		var cid, notnull, pk int
		var name, ctype string
		var dflt sql.NullString
		if rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk) == nil {
			colSet[strings.ToLower(name)] = true
		}
	}
	return colSet
}

func readSessionTitles(db *sql.DB) map[string]string {
	sessProject := map[string]string{}
	sRows, err := db.Query("SELECT id, title FROM chat_session")
	if err != nil {
		return sessProject
	}
	defer sRows.Close()
	for sRows.Next() {
		var sid, title sql.NullString
		if sRows.Scan(&sid, &title) == nil && sid.String != "" {
			sessProject[sid.String] = strings.TrimSpace(title.String)
		}
	}
	return sessProject
}

func buildLocalDBQuery(colSet map[string]bool) string {
	pickCol := func(cands ...string) string {
		for _, c := range cands {
			if colSet[c] || c == "rowid" {
				return c
			}
		}
		return ""
	}
	nullCol := func(c string) string {
		if c == "" {
			return "''"
		}
		return c
	}
	return fmt.Sprintf(
		"SELECT COALESCE(CAST(%s AS TEXT), ''), %s, %s, %s, token_info FROM chat_message WHERE token_info IS NOT NULL AND token_info != ''",
		pickCol("id", "message_id", "rowid"),
		nullCol(pickCol("session_id", "conversation_id")),
		nullCol(pickCol("gmt_create", "created_at", "timestamp", "create_time")),
		nullCol(pickCol("model_info", "model", "model_name")),
	)
}

func scanLocalDBEventRow(rows *sql.Rows, channel string, sessProject map[string]string, step int) (spi.UsageEvent, bool) {
	var idStr string
	var sessNull, modelNull, tokNull sql.NullString
	var tsAny any
	if rows.Scan(&idStr, &sessNull, &tsAny, &modelNull, &tokNull) != nil {
		return spi.UsageEvent{}, false
	}
	var tokObj map[string]any
	if json.Unmarshal([]byte(strings.TrimSpace(tokNull.String)), &tokObj) != nil || tokObj == nil {
		return spi.UsageEvent{}, false
	}
	inTok, cacheTok, outTok, thinkTok := parseTokenInfo(tokObj)
	if inTok == 0 && cacheTok == 0 && outTok == 0 {
		return spi.UsageEvent{}, false
	}
	tsMs := hostenv.ParseTimestampMs(tsAny)
	if tsMs <= 0 {
		tsMs = time.Now().UnixMilli()
	}
	var hitPct *float64
	if tot := inTok + cacheTok; tot > 0 {
		v := math.Round((float64(cacheTok)/float64(tot)*100)*10) / 10
		hitPct = &v
	}
	ttftPtr, streamPtr, spd := extractQoderExplicitTiming(nil, tokObj, outTok)
	return spi.UsageEvent{
		ID: fmt.Sprintf("qoder:%s:%s", channel, spi.NonEmptyOr(idStr, fmt.Sprintf("%d:%d", tsMs, step))),
		ConversationID: sessNull.String, StepIndex: step, ProjectName: sessProject[sessNull.String],
		TimestampMs: tsMs, Model: spi.NonEmptyOr(parseModelInfo(modelNull.String, tokObj), "auto"),
		Kind: channel, Role: "ide", InputTokens: inTok, CacheReadTokens: cacheTok,
		OutputTokens: outTok, ThinkingTokens: thinkTok, CacheHitPercent: hitPct,
		TTFTMs: ttftPtr, StreamingMs: streamPtr, DurationMs: spd.DurationMs,
		TPSDurationMs: spd.TPSDurationMs, TPS: spd.TPS, WholeTPS: spd.WholeTPS, TPSMode: spd.TPSMode,
		Status: "success",
	}, true
}
