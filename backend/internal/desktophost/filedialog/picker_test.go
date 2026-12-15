package filedialog

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolvePickedFolderCandidatePrefersSelectedDirThenCurrentFolder(t *testing.T) {
	isDir := func(p string) bool { return p == `D:\Work\Repo` }

	if got := resolvePickedFolderCandidate(`D:\Work\Repo`, `D:\Work`, isDir); got != filepath.Clean(`D:\Work\Repo`) {
		t.Fatalf("expected selected folder, got %q", got)
	}
	if got := resolvePickedFolderCandidate(`D:\Work\readme.md`, `D:\Work`, isDir); got != filepath.Clean(`D:\Work`) {
		t.Fatalf("expected fallback to current folder when file selected, got %q", got)
	}
	if got := resolvePickedFolderCandidate("", `D:\Work`, isDir); got != filepath.Clean(`D:\Work`) {
		t.Fatalf("expected current folder when nothing selected, got %q", got)
	}
	if got := resolvePickedFolderCandidate("", "", isDir); got != "" {
		t.Fatalf("expected empty when neither path present, got %q", got)
	}
}

func TestParseDefaultDialogPathHandlesDirAndFile(t *testing.T) {
	tmp := t.TempDir()
	sampleFile := filepath.Join(tmp, "demo.txt")
	if err := os.WriteFile(sampleFile, []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}

	dir, name := parseDefaultDialogPath(tmp, os.Stat)
	if dir != filepath.Clean(tmp) || name != "" {
		t.Fatalf("expected dir=%q name=\"\", got dir=%q name=%q", tmp, dir, name)
	}

	dir, name = parseDefaultDialogPath(sampleFile, os.Stat)
	if dir != filepath.Clean(tmp) || name != "demo.txt" {
		t.Fatalf("expected dir=%q name=demo.txt, got dir=%q name=%q", tmp, dir, name)
	}

	dir, name = parseDefaultDialogPath("  ", os.Stat)
	if dir != "" || name != "" {
		t.Fatalf("expected empty pair for blank input, got dir=%q name=%q", dir, name)
	}
}
