package telemetry

import (
	"context"
	"path/filepath"
	"strings"

	"mote/backend/internal/ai/spi"
)

// WatchTargets 声明 Antigravity 本地会话目录，供 OS 内核文件监听器零轮询监听。
func (e *Engine) WatchTargets(ctx context.Context) []spi.WatchDirSpec {
	if e.Scanner == nil {
		return nil
	}
	var out []spi.WatchDirSpec
	seen := make(map[string]struct{})
	addDir := func(base string) {
		convDir := filepath.Join(filepath.Clean(base), "conversations")
		k := strings.ToLower(convDir)
		if _, dup := seen[k]; dup {
			return
		}
		seen[k] = struct{}{}
		out = append(out, spi.WatchDirSpec{
			Dir:       convDir,
			Recursive: false,
			Suffixes:  []string{".db", ".db-wal"},
		})
	}
	for _, b := range e.boundInstanceScanDirs(ctx) {
		addDir(b.Dir)
	}
	for _, d := range e.Scanner.DataDirs() {
		addDir(d)
	}
	return out
}

// OnLocalActivity 响应 OS 内核事件：仅对变更的 1-2 个活跃会话库执行 WHERE idx > ? 增量读取，并嗅探 429 与回合边界。
func (e *Engine) OnLocalActivity(_ context.Context, changedPaths []string, nowMs int64) spi.LocalActivitySignal {
	sig := spi.LocalActivitySignal{ObservedAtMs: nowMs}
	if e.Scanner == nil || len(changedPaths) == 0 {
		return sig
	}
	newEvs, turnActive, turnCompleted, errMsgs := e.Scanner.IngestChangedPaths(changedPaths, nowMs)
	sig.UsageChanged = len(newEvs) > 0
	sig.TurnInProgress = turnActive
	sig.TurnCompleted = turnCompleted
	for _, m := range errMsgs {
		if !sig.RateLimitHit && spi.ContainsRateLimitSignal(m) {
			sig.RateLimitHit = true
			sig.RateLimitMsg = m
		}
		if !sig.AuthErrorHit && spi.ContainsAuthFailureSignal(m) {
			sig.AuthErrorHit = true
			sig.AuthErrorMsg = m
		}
	}
	return sig
}
