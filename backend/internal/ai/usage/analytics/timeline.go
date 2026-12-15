package analytics

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/persistence"
)

const maxTimelineEntries = 500

// --- 多账号切号归因时间线 ---

type TimelineEntry struct {
	AccountKey string `json:"accountKey"`
	SinceMs    int64  `json:"sinceMs"`
}

type timelineDisk struct {
	Version int                        `json:"version"`
	Scopes  map[string][]TimelineEntry `json:"scopes"`
}

// TimelineStore 按任意作用域维护多账号切换时间线，用于为本地日志回溯归因账号。
type TimelineStore struct {
	mu           sync.RWMutex
	path         string
	scopes       map[string][]TimelineEntry
	bootstrapped map[string]bool
}

func NewTimelineStore(cacheDir string) *TimelineStore {
	p := ""
	if strings.TrimSpace(cacheDir) != "" {
		p = filepath.Join(cacheDir, "ai_usage_timelines_v1.json")
	}
	t := &TimelineStore{path: p, scopes: make(map[string][]TimelineEntry), bootstrapped: make(map[string]bool)}
	t.load()
	return t
}

func (t *TimelineStore) load() {
	if t.path == "" {
		return
	}
	raw, err := os.ReadFile(t.path)
	if err != nil {
		return
	}
	var disk timelineDisk
	if json.Unmarshal(raw, &disk) == nil && disk.Scopes != nil {
		for k, v := range disk.Scopes {
			t.scopes[k] = collapseTimeline(v)
		}
	}
}

func (t *TimelineStore) saveLocked() {
	if t.path == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(t.path), 0o700)
	if b, err := json.Marshal(timelineDisk{Version: 1, Scopes: t.scopes}); err == nil {
		_ = persistence.AtomicWriteFile(t.path, b, 0o600)
	}
}

func collapseTimeline(entries []TimelineEntry) []TimelineEntry {
	if len(entries) == 0 {
		return nil
	}
	cp := append([]TimelineEntry(nil), entries...)
	sort.SliceStable(cp, func(i, j int) bool { return cp[i].SinceMs < cp[j].SinceMs })
	out := make([]TimelineEntry, 0, len(cp))
	for _, e := range cp {
		k := strings.ToLower(strings.TrimSpace(e.AccountKey))
		if k == "" {
			continue
		}
		e.AccountKey = k
		if len(out) > 0 && out[len(out)-1].AccountKey == k {
			continue
		}
		out = append(out, e)
	}
	if len(out) > maxTimelineEntries {
		out = out[len(out)-maxTimelineEntries:]
	}
	return out
}

func (t *TimelineStore) Record(scope, accountKey string, tsMs int64, totalAccounts int) {
	normScope := strings.ToLower(strings.TrimSpace(scope))
	normKey := strings.ToLower(strings.TrimSpace(accountKey))
	if normScope == "" || normKey == "" {
		return
	}
	if tsMs <= 0 {
		tsMs = time.Now().UnixMilli()
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	entries := t.scopes[normScope]
	if len(entries) == 0 {
		since := int64(0)
		if totalAccounts > 1 {
			since = tsMs
		}
		t.scopes[normScope] = []TimelineEntry{{AccountKey: normKey, SinceMs: since}}
		t.saveLocked()
		return
	}
	last := entries[len(entries)-1]
	if last.AccountKey == normKey {
		return
	}
	since := tsMs
	if since <= last.SinceMs {
		since = last.SinceMs + 1
	}
	entries = append(entries, TimelineEntry{AccountKey: normKey, SinceMs: since})
	if len(entries) > maxTimelineEntries {
		entries = entries[len(entries)-maxTimelineEntries:]
	}
	t.scopes[normScope] = entries
	t.saveLocked()
}

// BootstrapScope 冷启动时按作用域从历史切号记录幂等回填时间线。
func (t *TimelineStore) BootstrapScope(scope string, history []TimelineEntry, activeKey string, knownCount int) {
	normScope := strings.ToLower(strings.TrimSpace(scope))
	if normScope == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.bootstrapped[normScope] {
		return
	}
	t.bootstrapped[normScope] = true
	merged := make([]TimelineEntry, 0, len(t.scopes[normScope])+len(history))
	merged = append(merged, t.scopes[normScope]...)
	for _, h := range history {
		if h.SinceMs > 0 && strings.TrimSpace(h.AccountKey) != "" {
			merged = append(merged, h)
		}
	}
	next := collapseTimeline(merged)
	if len(next) == 0 {
		if act := strings.ToLower(strings.TrimSpace(activeKey)); act != "" {
			since := int64(0)
			if knownCount > 1 {
				since = time.Now().UnixMilli()
			}
			next = []TimelineEntry{{AccountKey: act, SinceMs: since}}
		}
	}
	prev := t.scopes[normScope]
	changed := len(next) != len(prev)
	if !changed {
		for i := range next {
			if next[i] != prev[i] {
				changed = true
				break
			}
		}
	}
	if changed {
		t.scopes[normScope] = next
		t.saveLocked()
	}
}

func lookupTimelineEntries(entries []TimelineEntry, tsMs int64) string {
	if tsMs <= 0 || len(entries) == 0 {
		return ""
	}
	idx := sort.Search(len(entries), func(i int) bool {
		return entries[i].SinceMs > tsMs
	}) - 1
	if idx < 0 {
		return ""
	}
	return entries[idx].AccountKey
}

func (t *TimelineStore) KeyAt(scope string, tsMs int64) string {
	if tsMs <= 0 {
		return ""
	}
	normScope := strings.ToLower(strings.TrimSpace(scope))
	t.mu.RLock()
	entries := t.scopes[normScope]
	res := lookupTimelineEntries(entries, tsMs)
	t.mu.RUnlock()
	return res
}

// LookupFunc 返回指定作用域的时间线零锁快照二分查找器，供批量事件归因避免万次重复加锁。
func (t *TimelineStore) LookupFunc(scope string) func(tsMs int64) string {
	if t == nil {
		return func(int64) string { return "" }
	}
	normScope := strings.ToLower(strings.TrimSpace(scope))
	t.mu.RLock()
	src := t.scopes[normScope]
	var snap []TimelineEntry
	if len(src) > 0 {
		snap = append([]TimelineEntry(nil), src...)
	}
	t.mu.RUnlock()
	if len(snap) == 0 {
		return func(int64) string { return "" }
	}
	return func(tsMs int64) string {
		return lookupTimelineEntries(snap, tsMs)
	}
}

// ScopeBootstrap 描述冷启动时单个平台分区作用域的回填与旧数据迁移输入。
type ScopeBootstrap struct {
	Partition   string
	ActiveKey   string
	AccountKeys map[string]bool
	KnownCount  int
	History     []TimelineEntry
}

// BootstrapPlatform 统一执行单平台所有分区作用域的旧时间线迁移与切号历史幂等回填。
func (t *TimelineStore) BootstrapPlatform(plat string, platIsPartition bool, scopes map[string]*ScopeBootstrap) {
	for sc, sb := range scopes {
		if sb == nil {
			continue
		}
		var legacy []string
		if !platIsPartition && plat != "" && plat != sc {
			legacy = append(legacy, plat)
		}
		if lp := strings.ToLower(strings.TrimSpace(sb.Partition)); lp != "" && lp != sc && lp != plat {
			legacy = append(legacy, lp)
		}
		if len(legacy) > 0 {
			t.MigrateLegacyScopes(sc, legacy, sb.AccountKeys)
		}
		t.BootstrapScope(sc, sb.History, sb.ActiveKey, sb.KnownCount)
	}
}

// MigrateLegacyScopes 将旧版裸平台或裸分区时间线中属于当前作用域已知账号的历史锚点幂等合并到目标作用域。
func (t *TimelineStore) MigrateLegacyScopes(targetScope string, legacyScopes []string, allowedAccountKeys map[string]bool) int {
	normTarget := strings.ToLower(strings.TrimSpace(targetScope))
	if normTarget == "" || len(legacyScopes) == 0 || len(allowedAccountKeys) == 0 {
		return 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	prev := t.scopes[normTarget]
	merged := append([]TimelineEntry(nil), prev...)
	minKeepMs := int64(0)
	if len(prev) >= maxTimelineEntries {
		minKeepMs = prev[0].SinceMs
	}
	added := 0
	for _, ls := range legacyScopes {
		normLegacy := strings.ToLower(strings.TrimSpace(ls))
		if normLegacy == "" || normLegacy == normTarget {
			continue
		}
		for _, e := range t.scopes[normLegacy] {
			k := strings.ToLower(strings.TrimSpace(e.AccountKey))
			if k == "" || !allowedAccountKeys[k] || e.SinceMs < minKeepMs {
				continue
			}
			merged = append(merged, TimelineEntry{AccountKey: k, SinceMs: e.SinceMs})
			added++
		}
	}
	if added == 0 {
		return 0
	}
	next := collapseTimeline(merged)
	if timelineEntriesEqual(next, prev) {
		return 0
	}
	t.scopes[normTarget] = next
	t.saveLocked()
	return added
}

// MergeHints 将客户端认证日志、窗口起点指纹或凭据 mtime 推导出的历史时间线锚点幂等合入，
// 不覆盖已有更晚的确定性切号记录，按时间戳升序合并去重。
func (t *TimelineStore) MergeHints(scope string, hints []spi.UsageTimelineHint) int {
	normScope := strings.ToLower(strings.TrimSpace(scope))
	if normScope == "" || len(hints) == 0 {
		return 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	prev := t.scopes[normScope]
	merged := make([]TimelineEntry, 0, len(prev)+len(hints))
	merged = append(merged, prev...)
	added := 0
	for _, h := range hints {
		k := strings.ToLower(strings.TrimSpace(h.AccountKey))
		if k == "" || h.SinceMs <= 0 {
			continue
		}
		if hasConflictingTimelineEntry(prev, h.SinceMs, k) {
			continue
		}
		merged = append(merged, TimelineEntry{AccountKey: k, SinceMs: h.SinceMs})
		added++
	}
	if added == 0 {
		return 0
	}
	next := collapseTimeline(merged)
	if timelineEntriesEqual(next, prev) {
		return 0
	}
	t.scopes[normScope] = next
	t.saveLocked()
	return added
}

func hasConflictingTimelineEntry(prev []TimelineEntry, sinceMs int64, key string) bool {
	for _, ex := range prev {
		diff := ex.SinceMs - sinceMs
		if diff < 0 {
			diff = -diff
		}
		if diff <= 30_000 && ex.AccountKey != key {
			return true
		}
	}
	return false
}

func timelineEntriesEqual(a, b []TimelineEntry) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
