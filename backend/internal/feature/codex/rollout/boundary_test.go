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
