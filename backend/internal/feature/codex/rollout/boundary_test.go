package rollout

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestConcurrentRolloutsRequireAllMatchingCompletions(t *testing.T) {
	s := NewScanner("")
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.jsonl"), filepath.Join(dir, "b.jsonl")
	write := func(path, event, id string) {
		line := fmt.Sprintf(`{"type":"event_msg","payload":{"type":"%s","turn_id":"%s"}}`, event, id)
		if err := os.WriteFile(path, []byte(line+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want bool, paths ...string) {
		t.Helper()
		_, active, done, _ := s.IngestChangedPaths(paths, 100)
		if active != want || done == want {
			t.Fatalf("active=%t done=%t want active=%t", active, done, want)
		}
	}
	write(a, "task_started", "one")
	write(b, "task_started", "two")
	check(true, a, b)
	write(a, "task_complete", "one")
	check(true, a)
	write(b, "task_complete", "stale")
	check(true, b)
	write(b, "turn_aborted", "two")
	check(false, b)
}

func TestForkedSessionRolloutUsesLastTokenUsageOnFirstLineAndSelfHealsCache(t *testing.T) {
	home := t.TempDir()
	cacheDir := t.TempDir()
	sessDir := filepath.Join(home, "sessions", "2026", "12", "22")
	if err := os.MkdirAll(sessDir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(sessDir, "rollout-forked.jsonl")
	// 分支会话首行 total_token_usage 继承了父会话 1.359 亿累计 token，而 last_token_usage 才是本回合真实增量
	lines := `{"type":"session_meta","timestamp":"2026-12-22T01:00:00Z","payload":{"id":"fork-1","model":"gpt-6.1-terra"}}
{"type":"event_msg","timestamp":"2026-12-22T01:00:10Z","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":242740,"cached_input_tokens":239744,"output_tokens":2487},"total_token_usage":{"input_tokens":135969628,"cached_input_tokens":130275968,"output_tokens":490468}}}}
{"type":"event_msg","timestamp":"2026-12-22T01:00:20Z","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":10000,"cached_input_tokens":8000,"output_tokens":500},"total_token_usage":{"input_tokens":135979628,"cached_input_tokens":130283968,"output_tokens":490968}}}}
`
	if err := os.WriteFile(path, []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}

	s := NewScanner(cacheDir)
	evs := s.Scan(t.Context(), []string{home}, false)
	if len(evs) != 2 {
		t.Fatalf("expected 2 events, got %d: %+v", len(evs), evs)
	}
	// Scan 按 TimestampMs 降序返回：evs[1] 为第 1 回合，evs[0] 为第 2 回合
	turn1, turn2 := evs[1], evs[0]
	if turn1.InputTokens != 2996 || turn1.CacheReadTokens != 239744 || turn1.OutputTokens != 2487 {
		t.Fatalf("forked turn 1 inflated with parent total_token_usage! got in=%d cache=%d out=%d", turn1.InputTokens, turn1.CacheReadTokens, turn1.OutputTokens)
	}
	if turn2.InputTokens != 2000 || turn2.CacheReadTokens != 8000 || turn2.OutputTokens != 500 {
		t.Fatalf("forked turn 2 delta wrong: got in=%d cache=%d out=%d", turn2.InputTokens, turn2.CacheReadTokens, turn2.OutputTokens)
	}

	// 验证旧缓存（ForkDeltaV1=false）加载时会自动重解析自愈
	s.mu.Lock()
	for k, f := range s.files {
		f.ForkDeltaV1 = false
		f.Events[0].InputTokens = 99_999_999
		s.files[k] = f
	}
	snap := make(map[string]CachedRolloutFile, len(s.files))
	for k, f := range s.files {
		snap[k] = f
	}
	s.mu.Unlock()
	s.saveCacheSnapshot(snap)

	reloaded := NewScanner(cacheDir)
	healed := reloaded.Scan(t.Context(), []string{home}, false)
	if len(healed) != 2 || healed[1].InputTokens != 2996 {
		t.Fatalf("expected legacy rollout cache without ForkDeltaV1 to auto-reparse and heal, got %+v", healed)
	}
}
