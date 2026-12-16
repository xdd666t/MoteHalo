package hub

import "testing"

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
	isoCmd := `"C:\Users\me\AppData\Local\Programs\antigravity\resources\bin\language_server.exe" --app_data_dir antigravity --user-data-dir="C:\Users\me\AppData\Local\Mote\ai_instances\ag-1"`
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
