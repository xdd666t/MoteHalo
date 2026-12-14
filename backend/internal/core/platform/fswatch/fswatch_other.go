//go:build !windows && !linux && !darwin

package fswatch

import "time"

// FileWatcher 在不支持内核监听的平台上优雅降级为无操作实现（由外层长周期轮询兜底）。
type FileWatcher struct{}

func NewFileWatcher(_ time.Duration, _ func(paths []string)) (*FileWatcher, error) {
	return &FileWatcher{}, nil
}

func (w *FileWatcher) Active() bool                    { return false }
func (w *FileWatcher) SetTargets(_ []WatchTarget) error { return nil }
func (w *FileWatcher) Close() error                    { return nil }
