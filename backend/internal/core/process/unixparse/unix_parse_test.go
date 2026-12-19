package unixparse

import (
	"strings"
	"testing"
)

func TestUnixProcessParsingTreeAndMatching(t *testing.T) {
	comm, ppid, ok := ParseLinuxProcStat("1234 (Code - Insiders (GPU)) S 42 1234 42 0 -1")
	if !ok || comm != "Code - Insiders (GPU)" || ppid != 42 {
		t.Fatalf("parseLinuxProcStat failed: comm=%q ppid=%d ok=%v", comm, ppid, ok)
	}

	psComm := "100 1 /Applications/Visual Studio Code.app/Contents/MacOS/Electron\n" +
		"101 100 /Applications/Visual Studio Code.app/Contents/Frameworks/Code Helper.app/Contents/MacOS/Code Helper\n" +
		"200 1 /usr/local/bin/codex\n"
	psArgs := "100 /Applications/Visual Studio Code.app/Contents/MacOS/Electron --user-data-dir=/tmp/prof1\n" +
		"101 /Applications/Visual Studio Code.app/Contents/Frameworks/Code Helper.app/Contents/MacOS/Code Helper --type=renderer\n" +
		"200 /usr/local/bin/codex app-server\n"

	entries := ParseDarwinPSOutput(psComm, psArgs)
	if len(entries) != 3 {
		t.Fatalf("expected 3 entries, got %d: %+v", len(entries), entries)
	}

	// Passing Windows-style .exe image name must still match macOS/Linux binaries cleanly
	want := NormalizeImageWantSet([]string{"codex.exe"})
	if !MatchEntry(entries[2], want, nil) {
		t.Fatalf("expected codex.exe want set to match /usr/local/bin/codex")
	}

	// Path substring matching on .app bundle
	filters := NormalizePathFilters([]string{"Visual Studio Code.app"})
	if !MatchEntry(entries[0], nil, filters) {
		t.Fatalf("expected .app path substring match")
	}

	// Tree collection must gather descendants
	tree := CollectProcessTreePIDs(entries, []uint32{100})
	if len(tree) != 2 || tree[0] != 100 || tree[1] != 101 {
		t.Fatalf("expected [100 101], got %+v", tree)
	}

	script := BuildTerminalShellScript("/tmp/my 'dir'", "codex", []string{"FOO=bar'baz"}, []string{"HTTP_PROXY"})
	if !strings.Contains(script, "unset HTTP_PROXY") || !strings.Contains(script, `export FOO='bar'\''baz'`) || !strings.Contains(script, "codex") {
		t.Fatalf("unexpected shell script: %s", script)
	}

	// Multi-instance Electron PID matching on macOS (exe is Electron while want is Code.exe)
	instEntries := append([]Entry(nil), entries...)
	instEntries = append(instEntries,
		Entry{
			PID:     300,
			PPID:    1,
			Comm:    "/Applications/Visual Studio Code.app/Contents/MacOS/Electron",
			Exe:     "/Applications/Visual Studio Code.app/Contents/MacOS/Electron",
			Cmdline: "/Applications/Visual Studio Code.app/Contents/MacOS/Electron --user-data-dir=/Users/u/.motehalo/ai_instances/copilot/inst_copilot_1",
		},
		Entry{
			PID:     301,
			PPID:    300,
			Comm:    "/Applications/Visual Studio Code.app/Contents/Frameworks/Code Helper.app/Contents/MacOS/Code Helper",
			Exe:     "/Applications/Visual Studio Code.app/Contents/Frameworks/Code Helper.app/Contents/MacOS/Code Helper",
			Cmdline: "/Applications/Visual Studio Code.app/Contents/Frameworks/Code Helper.app/Contents/MacOS/Code Helper --type=renderer",
		},
	)
	codeWant := NormalizeImageWantSet([]string{"Code.exe"})
	instPIDs := MatchPIDsByImageAndCmdline(instEntries, codeWant, "/users/u/.motehalo/ai_instances/copilot/inst_copilot_1")
	if len(instPIDs) != 1 || instPIDs[0] != 300 {
		t.Fatalf("expected isolated Electron PID [300], got %+v", instPIDs)
	}

	// Host stop tree must include host app [100, 101] while protecting isolated instance [300, 301]
	stopTargets := CollectStopTreeTargets(instEntries, codeWant, filters)
	if len(stopTargets) != 2 || stopTargets[0] != 100 || stopTargets[1] != 101 {
		t.Fatalf("expected host stop targets [100 101] excluding isolated [300 301], got %+v", stopTargets)
	}
}
