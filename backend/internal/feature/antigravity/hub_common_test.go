package antigravity

import "testing"

func TestHubCommonArgParsing(t *testing.T) {
	args := splitHubCmdlineArgs(`"/Users/me/.gemini/bin/agy" --hub --app_data_dir antigravity --port 9999`)
	if !isAppDataHubArgs(args) {
		t.Fatalf("expected valid hub args, got %v", args)
	}
	if isAppDataHubArgs([]string{"--hub", "--app_data_dir=other"}) {
		t.Fatal("expected other app_data_dir to be rejected")
	}
	if appBundleOwnerFromPath("/Applications/Antigravity IDE.app/Contents/MacOS/Electron") != "ide" {
		t.Fatal("expected ide owner")
	}
	if appBundleOwnerFromPath("/Applications/Antigravity.app/Contents/MacOS/Electron") != "desktop" {
		t.Fatal("expected desktop owner")
	}
}
