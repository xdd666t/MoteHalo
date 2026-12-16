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

func TestSameDesktopPathHandlesMSIXSiblingAndVersionUpdate(t *testing.T) {
	want := `C:\Program Files\WindowsApps\OpenAI.Codex_26.1215.100.0_x64__2p2nqsd0c76g0\app\ChatGPT.exe`
	if !sameDesktopPath(`C:\Program Files\WindowsApps\OpenAI.Codex_26.1215.100.0_x64__2p2nqsd0c76g0\app\Codex.exe`, want) {
		t.Fatal("expected sibling Codex.exe in same WindowsApps app dir to match")
	}
	if !sameDesktopPath(`C:\Program Files\WindowsApps\OpenAI.Codex_26.1212.4238.0_x64__2p2nqsd0c76g0\app\ChatGPT.exe`, want) {
		t.Fatal("expected previous MSIX package version ChatGPT.exe to match")
	}
	if sameDesktopPath(`C:\Program Files\WindowsApps\OpenAI.Codex_26.1215.100.0_x64__2p2nqsd0c76g0\app\resources\codex.exe`, want) {
		t.Fatal("expected helper app/resources/codex.exe not to match desktop exe")
	}
}
