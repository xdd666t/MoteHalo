package hub

import (
	"testing"

	"motehalo/backend/internal/core/process"
)

func TestHubCommonArgParsing(t *testing.T) {
	args := SplitHubCmdlineArgs(`"/Users/me/.gemini/bin/agy" --hub --app_data_dir antigravity --port 9999`)
	if !IsAppDataHubArgs(args) {
		t.Fatalf("expected valid hub args, got %v", args)
	}
	if IsAppDataHubArgs([]string{"--hub", "--app_data_dir=other"}) {
		t.Fatal("expected other app_data_dir to be rejected")
	}
	lsCmd := `"C:\Users\me\AppData\Local\Programs\antigravity\resources\bin\language_server.exe" --standalone --app_data_dir antigravity --subclient_type hub`
	if !IsMainAppDataLanguageServerArgs(lsCmd) {
		t.Fatal("expected main antigravity language_server args to match")
	}
	isoCmd := `"C:\Users\me\AppData\Local\Programs\antigravity\resources\bin\language_server.exe" --app_data_dir antigravity --user-data-dir="C:\Users\me\AppData\Local\MoteHalo\ai_instances\ag-1"`
	if IsMainAppDataLanguageServerArgs(isoCmd) {
		t.Fatal("expected isolated ai_instances language_server to be excluded")
	}
	if AppBundleOwnerFromPath("/Applications/Antigravity IDE.app/Contents/MacOS/Electron") != "ide" {
		t.Fatal("expected ide owner")
	}
	if AppBundleOwnerFromPath("/Applications/Antigravity.app/Contents/MacOS/Electron") != "desktop" {
		t.Fatal("expected desktop owner")
	}
}

func TestFindExternalSharedProcessesDetectsAndroidStudioACPAndExcludesMoteHalo(t *testing.T) {
	entries := []process.ProcessSnapshotEntry{
		{PID: 100, PPID: 1, Name: "MoteHalo.exe", Exe: `D:\MySoftware\AI\MoteHalo\MoteHalo.exe`},
		{PID: 101, PPID: 100, Name: "agy.exe", Exe: `C:\Users\me\.gemini\bin\agy.exe`, Cmdline: `"C:\Users\me\.gemini\bin\agy.exe" usage --json`},
		{PID: 102, PPID: 101, Name: "cli_windows_x64.exe", Exe: `C:\Users\me\antigravity-acp\cli_windows_x64.exe`, Cmdline: `cli_windows_x64.exe acp --stdio`},
		{PID: 23156, PPID: 1, Name: "studio64.exe", Exe: `C:\Program Files\Android\Android Studio\bin\studio64.exe`},
		{PID: 18504, PPID: 23156, Name: "cli_windows_x64.exe", Exe: `C:\Users\me\.android\studio\agent\binaries\antigravity-acp\windows-x86_64\cli_windows_x64.exe`, Cmdline: `"C:\Users\me\.android\studio\agent\binaries\antigravity-acp\windows-x86_64\cli_windows_x64.exe" acp --process-per-session`},
		{PID: 98476, PPID: 18504, Name: "cli_windows_x64.exe", Exe: `C:\Users\me\.android\studio\agent\binaries\antigravity-acp\windows-x86_64\cli_windows_x64.exe`, Cmdline: `"C:\Users\me\.android\studio\agent\binaries\antigravity-acp\windows-x86_64\cli_windows_x64.exe" acp --worker --gemini_dir=.gemini --app_data_dir=antigravity-cli`},
		{PID: 500, PPID: 1, Name: "agy.exe", Exe: `C:\Users\me\.gemini\bin\agy.exe`, Cmdline: `"C:\Users\me\.gemini\bin\agy.exe" --app_data_dir=antigravity-cli`},
		{PID: 501, PPID: 1, Name: "agy.exe", Exe: `C:\Users\me\.gemini\bin\agy.exe`, Cmdline: `"C:\Users\me\.gemini\bin\agy.exe" --version`},
		{PID: 502, PPID: 1, Name: "language_server.exe", Exe: `C:\Users\me\antigravity\language_server.exe`, Cmdline: `"language_server.exe" --app_data_dir=antigravity-cli`},
		{PID: 503, PPID: 1, Name: "cli_windows_x64.exe", Exe: `C:\Users\me\Data\agy_profiles\abc\cli_windows_x64.exe`, Cmdline: `"cli_windows_x64.exe" acp --log-file="C:\Users\me\Data\agy_profiles\abc\cli.log"`},
		{PID: 504, PPID: 1, Name: "language_server.exe", Exe: `C:\Users\me\language_server.exe`, Cmdline: `"language_server.exe" --app_data_dir=antigravity --user-data-dir="C:\Data\ai_instances\ag-1"`},
	}

	got := FindExternalSharedProcesses(entries, 100, true)
	byPID := make(map[uint32]ExternalSharedProcess, len(got))
	for _, p := range got {
		byPID[p.PID] = p
	}
	if _, ok := byPID[101]; ok {
		t.Fatal("must exclude MoteHalo direct child agy.exe")
	}
	if _, ok := byPID[102]; ok {
		t.Fatal("must exclude MoteHalo nested descendant ACP process")
	}
	if _, ok := byPID[501]; ok {
		t.Fatal("must exclude read-only agy --version probe")
	}
	if _, ok := byPID[503]; ok {
		t.Fatal("must exclude /agy_profiles/ isolated process")
	}
	if _, ok := byPID[504]; ok {
		t.Fatal("must exclude /ai_instances/ isolated process")
	}
	if p, ok := byPID[18504]; !ok || p.Kind != "acp" || p.ParentName != "studio64.exe" {
		t.Fatalf("expected Android Studio ACP root (18504) with parent studio64.exe, got %+v (found=%v)", p, ok)
	}
	if p, ok := byPID[98476]; !ok || p.Kind != "acp" || p.ParentName != "studio64.exe" {
		t.Fatalf("expected Android Studio ACP worker (98476) to resolve root host parent studio64.exe, got %+v (found=%v)", p, ok)
	}
	if p, ok := byPID[500]; !ok || p.Kind != "cli" {
		t.Fatalf("expected standalone agy CLI (500), got %+v (found=%v)", p, ok)
	}
	if p, ok := byPID[502]; !ok || p.Kind != "language_server" {
		t.Fatalf("expected antigravity-cli language_server (502), got %+v (found=%v)", p, ok)
	}

	summary := FormatExternalSharedSummary([]ExternalSharedProcess{byPID[18504], byPID[98476]})
	if summary != "studio64.exe → cli_windows_x64.exe (2个)" {
		t.Fatalf("unexpected summary: %q", summary)
	}

	withoutACP := FindExternalSharedProcesses(entries, 100, false)
	for _, p := range withoutACP {
		if p.Kind == "acp" || p.Kind == "cli" {
			t.Fatalf("includeExternalACP=false must exclude acp/cli, got %+v", p)
		}
	}
}
