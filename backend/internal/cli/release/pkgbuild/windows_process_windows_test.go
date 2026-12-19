//go:build windows

package pkgbuild

import "testing"

func TestWindowsDirPrefixMatching(t *testing.T) {
	prefix := normalizeWindowsDirPrefix(`D:\Build\dist\windows`)
	if !pathHasWindowsDirPrefix(`d:\build\dist\windows\MoteHalo.exe`, prefix) {
		t.Fatalf("expected prefix %q to match MoteHalo.exe", prefix)
	}
	if pathHasWindowsDirPrefix(`D:\Build\dist\windows-prod\MoteHalo.exe`, prefix) {
		t.Fatalf("prefix %q must not match sibling directory", prefix)
	}
}
