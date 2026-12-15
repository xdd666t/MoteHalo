package proto

import (
	"testing"

	"mote/backend/internal/core/process"
)

func TestDesktopRootsExcludeIsolatedAndHelpers(t *testing.T) {
	const path = "app/ChatGPT.exe"
	entries := []process.ProcessSnapshotEntry{
		{PID: 1, Exe: path, Cmdline: path},
		{PID: 6, PPID: 1, Exe: path, Cmdline: path},
		{PID: 2, Exe: path, Cmdline: path + " --type=renderer"},
		{PID: 3, Exe: path, Cmdline: path + " --user-data-dir=other"},
		{PID: 4, Exe: "app/resources/codex.exe", Cmdline: "codex app-server"},
		{PID: 5, Exe: "other/ChatGPT.exe", Cmdline: "other"},
	}
	roots, err := desktopRoots(entries, path)
	if err != nil || len(roots) != 1 || roots[0] != 1 {
		t.Fatalf("roots=%v err=%v", roots, err)
	}
	if _, err := desktopRoots(append(entries, entries[0]), path); err == nil {
		t.Fatal("ambiguous main processes")
	}
	if desktopPath("app/resources/codex.exe") {
		t.Fatal("helper accepted as desktop")
	}
}
