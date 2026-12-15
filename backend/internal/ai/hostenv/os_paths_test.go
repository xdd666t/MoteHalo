package hostenv

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveDarwinAppBundleBinaryAndUnixCLIDirs(t *testing.T) {
	root := t.TempDir()
	appDir := filepath.Join(root, "WorkBuddy.app")
	macOSDir := filepath.Join(appDir, "Contents", "MacOS")
	if err := os.MkdirAll(macOSDir, 0o755); err != nil {
		t.Fatal(err)
	}
	binPath := filepath.Join(macOSDir, "WorkBuddy")
	if err := os.WriteFile(binPath, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	plist := `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
	<key>CFBundleExecutable</key>
	<string>WorkBuddy</string>
</dict></plist>`
	if err := os.WriteFile(filepath.Join(appDir, "Contents", "Info.plist"), []byte(plist), 0o644); err != nil {
		t.Fatal(err)
	}

	got := ResolveDarwinAppBundleBinary(appDir)
	if got != binPath {
		t.Fatalf("ResolveDarwinAppBundleBinary got=%q want=%q", got, binPath)
	}

	dirs := ResolveUnixCLICandidateDirs(root, true)
	wantLocal := filepath.Join(root, ".local", "bin")
	wantNpm := filepath.Join(root, ".npm-global", "bin")
	foundLocal, foundNpm := false, false
	for _, d := range dirs {
		if d == wantLocal {
			foundLocal = true
		}
		if d == wantNpm {
			foundNpm = true
		}
	}
	if !foundLocal || !foundNpm {
		t.Fatalf("expected .local/bin and .npm-global/bin in %+v", dirs)
	}
}

func TestProjectNameFromCwdCrossOS(t *testing.T) {
	cases := []struct {
		cwd  string
		want string
	}{
		{cwd: `c:\Users\demo\WorkBuddy\my-project`, want: "my-project"},
		{cwd: `d:\repo\alpha\`, want: "alpha"},
		{cwd: `/Users/demo/workspace/beta/`, want: "beta"},
		{cwd: `C:\`, want: ""},
		{cwd: `/`, want: ""},
		{cwd: `.`, want: ""},
		{cwd: ``, want: ""},
	}
	for _, tc := range cases {
		if got := ProjectNameFromCwd(tc.cwd); got != tc.want {
			t.Fatalf("ProjectNameFromCwd(%q) = %q, want %q", tc.cwd, got, tc.want)
		}
	}
}
