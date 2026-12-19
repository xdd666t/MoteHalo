package main

import (
	"path/filepath"
	"testing"
)

func TestStaticFSCandidatesIncludesMacOSResourcesAndLinuxOpt(t *testing.T) {
	cands := staticFSCandidates("", filepath.FromSlash("/Applications/MoteHalo.app/Contents/MacOS/MoteHalo"))
	wantMacRes := filepath.Clean(filepath.FromSlash("/Applications/MoteHalo.app/Contents/Resources/web-dist"))
	foundMac := false
	foundOpt := false
	for _, c := range cands {
		if filepath.Clean(c) == wantMacRes {
			foundMac = true
		}
		if c == "/opt/motehalo/web-dist" {
			foundOpt = true
		}
	}
	if !foundMac {
		t.Fatalf("expected macOS Resources/web-dist candidate %q in %v", wantMacRes, cands)
	}
	if !foundOpt {
		t.Fatalf("expected Linux /opt/motehalo/web-dist candidate in %v", cands)
	}
}

func TestShouldBypassDesktopLoopForSmokeVerify(t *testing.T) {
	cases := []struct {
		name    string
		goos    string
		display string
		wayland string
		want    bool
	}{
		{"linux headless", "linux", "", "", true},
		{"linux whitespace env", "linux", "   ", "\t", true},
		{"linux x11", "linux", ":0", "", false},
		{"linux wayland", "linux", "", "wayland-0", false},
		{"windows", "windows", "", "", false},
		{"darwin", "darwin", "", "", false},
	}
	for _, tc := range cases {
		if got := shouldBypassDesktopLoopForSmokeVerify(tc.goos, tc.display, tc.wayland); got != tc.want {
			t.Fatalf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}
