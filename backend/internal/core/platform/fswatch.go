package platform

import (
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// WatchTarget 声明单个待监听目录、是否递归与文件名后缀白名单。
type WatchTarget struct {
	Dir       string
	Recursive bool
	Suffixes  []string
}

func normalizeWatchTargets(targets []WatchTarget) []WatchTarget {
	seen := make(map[string]int, len(targets))
	out := make([]WatchTarget, 0, len(targets))
	for _, t := range targets {
		dir := strings.TrimSpace(t.Dir)
		if dir == "" {
			continue
		}
		cleanDir := filepath.Clean(dir)
		key := strings.ToLower(cleanDir)
		var normSuf []string
		for _, s := range t.Suffixes {
			ls := strings.ToLower(strings.TrimSpace(s))
			if ls != "" {
				normSuf = append(normSuf, ls)
			}
		}
		if idx, exists := seen[key]; exists {
			if t.Recursive {
				out[idx].Recursive = true
			}
			if len(out[idx].Suffixes) == 0 || len(normSuf) == 0 {
				out[idx].Suffixes = nil
			} else {
				out[idx].Suffixes = mergeUniqueStrings(out[idx].Suffixes, normSuf)
			}
			continue
		}
		seen[key] = len(out)
		out = append(out, WatchTarget{
			Dir:       cleanDir,
			Recursive: t.Recursive,
			Suffixes:  normSuf,
		})
	}
	return out
}

func mergeUniqueStrings(a, b []string) []string {
	m := make(map[string]struct{}, len(a)+len(b))
	out := make([]string, 0, len(a)+len(b))
	for _, s := range a {
		if _, ok := m[s]; !ok {
			m[s] = struct{}{}
			out = append(out, s)
		}
	}
	for _, s := range b {
		if _, ok := m[s]; !ok {
			m[s] = struct{}{}
			out = append(out, s)
		}
	}
	return out
}

func matchesWatchSuffix(name string, suffixes []string) bool {
	if len(suffixes) == 0 {
		return true
	}
	low := strings.ToLower(name)
	for _, suf := range suffixes {
		if strings.HasSuffix(low, suf) {
			return true
		}
	}
	return false
}

// watchDebouncer 合并短时间内的突发文件写入事件，并在持续流式写入时按 maxWait 强制刷新避免饿死。
type watchDebouncer struct {
	debounce time.Duration
	maxWait  time.Duration
	onBatch  func(paths []string)

	mu        sync.Mutex
	closed    bool
	pending map[string]struct{}
	firstAt time.Time
	timer   *time.Timer
}

func newWatchDebouncer(debounce time.Duration, onBatch func(paths []string)) *watchDebouncer {
	if debounce <= 0 {
		debounce = 120 * time.Millisecond
	}
	maxWait := debounce * 3
	if maxWait < 350*time.Millisecond {
		maxWait = 350 * time.Millisecond
	}
	return &watchDebouncer{
		debounce: debounce,
		maxWait:  maxWait,
		onBatch:  onBatch,
		pending:  make(map[string]struct{}, 16),
	}
}

func (d *watchDebouncer) Add(path string) {
	if d == nil || path == "" {
		return
	}
	now := time.Now()
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return
	}
	if len(d.pending) == 0 {
		d.firstAt = now
	}
	d.pending[path] = struct{}{}
	if now.Sub(d.firstAt) >= d.maxWait {
		if d.timer != nil {
			d.timer.Stop()
			d.timer = nil
		}
		batch := d.drainLocked()
		d.mu.Unlock()
		if len(batch) > 0 && d.onBatch != nil {
			d.onBatch(batch)
		}
		return
	}
	if d.timer != nil {
		d.timer.Reset(d.debounce)
	} else {
		d.timer = time.AfterFunc(d.debounce, d.flush)
	}
	d.mu.Unlock()
}

func (d *watchDebouncer) flush() {
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return
	}
	d.timer = nil
	batch := d.drainLocked()
	d.mu.Unlock()
	if len(batch) > 0 && d.onBatch != nil {
		d.onBatch(batch)
	}
}

func (d *watchDebouncer) drainLocked() []string {
	if len(d.pending) == 0 {
		return nil
	}
	out := make([]string, 0, len(d.pending))
	for p := range d.pending {
		out = append(out, p)
	}
	d.pending = make(map[string]struct{}, 16)
	d.firstAt = time.Time{}
	return out
}

func (d *watchDebouncer) Close() {
	if d == nil {
		return
	}
	d.mu.Lock()
	d.closed = true
	if d.timer != nil {
		d.timer.Stop()
		d.timer = nil
	}
	d.pending = nil
	d.mu.Unlock()
}
