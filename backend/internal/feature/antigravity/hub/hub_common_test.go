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
	if AppBundleOwnerFromPath("/Applications/Antigravity IDE.app/Contents/MacOS/Electron") != "ide" {
		t.Fatal("expected ide owner")
	}
	if AppBundleOwnerFromPath("/Applications/Antigravity.app/Contents/MacOS/Electron") != "desktop" {
		t.Fatal("expected desktop owner")
	}
}
