package fswatch

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFileWatcherDetectsWriteAndFiltersSuffix(t *testing.T) {
	dir := t.TempDir()
	gotCh := make(chan []string, 8)
	fw, err := NewFileWatcher(40*time.Millisecond, func(paths []string) {
		gotCh <- paths
	})
	if err != nil {
		t.Fatalf("NewFileWatcher failed: %v", err)
	}
	defer func() { _ = fw.Close() }()

	if err := fw.SetTargets([]WatchTarget{{
		Dir:       dir,
		Recursive: true,
		Suffixes:  []string{".jsonl"},
	}}); err != nil {
		t.Fatalf("SetTargets failed: %v", err)
	}
	if !fw.Active() {
		t.Skip("OS file watcher inactive on this platform")
	}

	// 写入不匹配后缀的文件不应触发
	_ = os.WriteFile(filepath.Join(dir, "ignore.txt"), []byte("noop\n"), 0o600)
	target := filepath.Join(dir, "rollout-live.jsonl")
	start := time.Now()
	if err := os.WriteFile(target, []byte(`{"type":"event_msg"}`+"\n"), 0o600); err != nil {
		t.Fatalf("write jsonl failed: %v", err)
	}

	select {
	case batch := <-gotCh:
		elapsed := time.Since(start)
		matched := false
		for _, p := range batch {
			if strings.HasSuffix(strings.ToLower(p), ".txt") {
				t.Fatalf("unexpected non-matching suffix event: %v", batch)
			}
			if strings.EqualFold(filepath.Clean(p), filepath.Clean(target)) || strings.EqualFold(filepath.Clean(p), filepath.Clean(dir)) {
				matched = true
			}
		}
		if !matched {
			t.Fatalf("expected target %s in batch %v", target, batch)
		}
		if elapsed > 1500*time.Millisecond {
			t.Fatalf("watcher latency too slow: %v", elapsed)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for FileWatcher event")
	}
}

func BenchmarkFileWatcherDetectLatency(b *testing.B) {
	dir := b.TempDir()
	gotCh := make(chan struct{}, 16)
	fw, err := NewFileWatcher(10*time.Millisecond, func(_ []string) {
		select {
		case gotCh <- struct{}{}:
		default:
		}
	})
	if err != nil {
		b.Fatalf("NewFileWatcher: %v", err)
	}
	defer func() { _ = fw.Close() }()
	_ = fw.SetTargets([]WatchTarget{{Dir: dir, Suffixes: []string{".jsonl"}}})
	if !fw.Active() {
		b.Skip("watcher inactive")
	}
	target := filepath.Join(dir, "bench.jsonl")
	f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		b.Fatalf("open: %v", err)
	}
	defer f.Close()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = f.WriteString("{\"k\":1}\n")
		_ = f.Sync()
		select {
		case <-gotCh:
		case <-time.After(time.Second):
			b.Fatalf("timed out on iter %d", i)
		}
	}
}
