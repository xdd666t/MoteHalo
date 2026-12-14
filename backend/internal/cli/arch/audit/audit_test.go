package audit

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAnalyzeDetectsHotspotsDumpingGroundsAndNesting(t *testing.T) {
	repo := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		full := filepath.Join(repo, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
	}

	// Dumping ground directory (>= 5 files)
	for _, name := range []string{"a.go", "b.go", "c.go", "d.go", "e.go"} {
		write("backend/internal/core/utils/"+name, "package utils\nfunc F() {}\n")
	}
	// Deeply nested Go file (5 layers)
	write("backend/internal/feature/demo/deep.go", `package demo
func Deep(a, b, c, d, e bool) int {
	if a {
		if b {
			if c {
				if d {
					if e {
						return 1
					}
				}
			}
		}
	}
	return 0
}
`)

	rep := Analyze(repo, Options{Days: 30, Top: 5})
	if rep.Summary.DumpingGroundCount != 1 {
		t.Fatalf("expected 1 dumping ground, got %d (%+v)", rep.Summary.DumpingGroundCount, rep.DumpingGrounds)
	}
	if rep.Summary.HardNestingCount != 1 {
		t.Fatalf("expected 1 hard nesting function, got %d", rep.Summary.HardNestingCount)
	}
	if rep.Summary.HotspotCount == 0 {
		t.Fatalf("expected deeply nested file to surface in hotspots")
	}
}
