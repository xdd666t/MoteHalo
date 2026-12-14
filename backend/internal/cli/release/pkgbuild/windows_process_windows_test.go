//go:build windows

package pkgbuild

import "testing"

func TestWindowsDirPrefixMatching(t *testing.T) {
	prefix := normalizeWindowsDirPrefix(`D:\Build\dist\windows`)
	if !pathHasWindowsDirPrefix(`d:\build\dist\windows\Mote.exe`, prefix) {
		t.Fatalf("expected prefix %q to match Mote.exe", prefix)
	}
	if pathHasWindowsDirPrefix(`D:\Build\dist\windows-prod\Mote.exe`, prefix) {
		t.Fatalf("prefix %q must not match sibling directory", prefix)
	}
}
