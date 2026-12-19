package updater

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCleanupStaleUpdateDirsForExeRemovesOnlyStaleEntries(t *testing.T) {
	root := t.TempDir()
	appDir := filepath.Join(root, "MoteHalo")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	exePath := filepath.Join(appDir, "MoteHalo.exe")
	if err := os.WriteFile(exePath, []byte("bin"), 0o644); err != nil {
		t.Fatal(err)
	}

	staleUpdateDir := filepath.Join(root, ".MoteHalo.update-12345")
	staleProbeDir := filepath.Join(root, ".mygo-update-99999")
	unrelatedDir := filepath.Join(root, "OtherApp")
	staleOldFile := filepath.Join(appDir, ".MoteHalo.exe.old-42")
	keepFile := filepath.Join(appDir, "web-dist")

	for _, d := range []string{staleUpdateDir, staleProbeDir, unrelatedDir, keepFile} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(staleOldFile, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}

	removed := cleanupStaleUpdateDirsForExe(exePath)
	if removed != 3 {
		t.Fatalf("expected 3 stale entries removed, got %d", removed)
	}
	for _, gone := range []string{staleUpdateDir, staleProbeDir, staleOldFile} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Fatalf("expected %s to be removed", gone)
		}
	}
	for _, kept := range []string{unrelatedDir, keepFile, exePath} {
		if _, err := os.Stat(kept); err != nil {
			t.Fatalf("expected %s to be preserved: %v", kept, err)
		}
	}
}

func TestCleanupStaleUpdateDirsForExeEmptyPathIsNoop(t *testing.T) {
	if got := cleanupStaleUpdateDirsForExe(""); got != 0 {
		t.Fatalf("expected 0 for empty path, got %d", got)
	}
}

func TestCleanupStaleUpdateDirsForMacOSAppBundle(t *testing.T) {
	appsDir := t.TempDir()
	macOSDir := filepath.Join(appsDir, "MoteHalo.app", "Contents", "MacOS")
	if err := os.MkdirAll(macOSDir, 0o755); err != nil {
		t.Fatal(err)
	}
	exePath := filepath.Join(macOSDir, "MoteHalo")
	if err := os.WriteFile(exePath, []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	staleBundleUpdate := filepath.Join(appsDir, ".MoteHalo.app.update-9876")
	staleProbe := filepath.Join(appsDir, ".mygo-update-1111")
	otherApp := filepath.Join(appsDir, "Safari.app")
	for _, d := range []string{staleBundleUpdate, staleProbe, otherApp} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	removed := cleanupStaleUpdateDirsForExe(exePath)
	if removed != 2 {
		t.Fatalf("expected 2 macOS stale dirs removed, got %d", removed)
	}
	for _, gone := range []string{staleBundleUpdate, staleProbe} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Fatalf("expected %s to be removed", gone)
		}
	}
	if _, err := os.Stat(otherApp); err != nil {
		t.Fatalf("expected unrelated app %s preserved", otherApp)
	}
}
