package proto

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"

	"motehalo/backend/internal/core/process"
)

func TestWaitDesktopExit(t *testing.T) {
	const exe = "app/ChatGPT.exe"
	main := process.ProcessSnapshotEntry{PID: 17, Exe: exe, Cmdline: exe}
	closing := process.ProcessSnapshotEntry{PID: 18, PPID: 17, Exe: exe}
	synctest.Test(t, func(t *testing.T) {
		frames := [][]process.ProcessSnapshotEntry{{closing}, {main}, nil, {main}, nil, nil}
		err := waitDesktopExit(t.Context(), exe, 17, func() []process.ProcessSnapshotEntry {
			frame := frames[0]
			frames = frames[1:]
			return frame
		})
		if err != nil || len(frames) != 0 {
			t.Fatalf("exit not confirmed: remaining=%d err=%v", len(frames), err)
		}
	})
	for _, tc := range []struct {
		entry process.ProcessSnapshotEntry
		want  string
	}{
		{main, "17"},
		{closing, "无法识别"},
		{process.ProcessSnapshotEntry{PID: 42, Exe: exe, Cmdline: exe}, "重新启动"},
	} {
		synctest.Test(t, func(t *testing.T) {
			err := waitDesktopExit(t.Context(), exe, 17, func() []process.ProcessSnapshotEntry {
				return []process.ProcessSnapshotEntry{tc.entry}
			})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := waitDesktopExit(ctx, exe, 17, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled stop: %v", err)
	}
}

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
