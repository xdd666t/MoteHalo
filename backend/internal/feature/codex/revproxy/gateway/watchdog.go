package gateway

import (
	"sync"
	"time"
)

const (
	watchdogWindow      = 5 * time.Minute
	watchdogMaxCrashes  = 5
)

var watchdogBackoffs = []time.Duration{
	1 * time.Second,
	2 * time.Second,
	5 * time.Second,
	10 * time.Second,
}

// WatchdogSnapshot 描述反代进程守护、崩溃自愈与蓝绿热切统计。
type WatchdogSnapshot struct {
	CrashCount      int   `json:"crashCount"`
	RestartCount    int   `json:"restartCount"`
	ReloadCount     int   `json:"reloadCount"`
	CircuitOpen     bool  `json:"circuitOpen"`
	LastCrashAt     int64 `json:"lastCrashAt,omitempty"`
	LastRecoveredAt int64 `json:"lastRecoveredAt,omitempty"`
}

// WatchdogTracker 追踪短窗崩溃次数、指数退避时长与熔断状态。
type WatchdogTracker struct {
	mu              sync.Mutex
	recentCrashes   []time.Time
	totalCrashes    int
	restartCount    int
	reloadCount     int
	circuitOpen     bool
	lastCrashAt     int64
	lastRecoveredAt int64
}

func NewWatchdogTracker() *WatchdogTracker {
	return &WatchdogTracker{}
}

// RecordCrash 记录一次意外退出，返回是否允许继续自愈以及本次退避延迟。
func (w *WatchdogTracker) RecordCrash(now time.Time) (allowRestart bool, backoff time.Duration) {
	w.mu.Lock()
	defer w.mu.Unlock()
	cutoff := now.Add(-watchdogWindow)
	kept := w.recentCrashes[:0]
	for _, ts := range w.recentCrashes {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	kept = append(kept, now)
	w.recentCrashes = kept
	w.totalCrashes++
	w.lastCrashAt = now.UnixMilli()
	if len(kept) >= watchdogMaxCrashes {
		w.circuitOpen = true
		return false, 0
	}
	idx := len(kept) - 1
	if idx >= len(watchdogBackoffs) {
		idx = len(watchdogBackoffs) - 1
	}
	return true, watchdogBackoffs[idx]
}

func (w *WatchdogTracker) RecordRecovered(now time.Time) {
	w.mu.Lock()
	w.restartCount++
	w.circuitOpen = false
	w.lastRecoveredAt = now.UnixMilli()
	w.mu.Unlock()
}

func (w *WatchdogTracker) RecordBlueGreenReload() {
	w.mu.Lock()
	w.reloadCount++
	w.mu.Unlock()
}

func (w *WatchdogTracker) ResetCircuit() {
	w.mu.Lock()
	w.recentCrashes = nil
	w.circuitOpen = false
	w.mu.Unlock()
}

func (w *WatchdogTracker) Snapshot() WatchdogSnapshot {
	w.mu.Lock()
	defer w.mu.Unlock()
	return WatchdogSnapshot{
		CrashCount:      w.totalCrashes,
		RestartCount:    w.restartCount,
		ReloadCount:     w.reloadCount,
		CircuitOpen:     w.circuitOpen,
		LastCrashAt:     w.lastCrashAt,
		LastRecoveredAt: w.lastRecoveredAt,
	}
}
