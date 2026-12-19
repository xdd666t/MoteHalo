//go:build windows

package process

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"motehalo/backend/internal/core/process/wininspect"
)

func TestSnapshotProcessMetricsNative(t *testing.T) {
	InvalidateProcessSnapshotCache()
	entries := SnapshotProcessMetrics(0)
	if len(entries) == 0 {
		t.Fatalf("expected non-empty NtQuerySystemInformation process snapshot")
	}
	myPID := uint32(os.Getpid())
	foundSelf := false
	for _, e := range entries {
		if e.PID == myPID {
			foundSelf = true
			if e.WorkingSetBytes == 0 {
				t.Errorf("expected non-zero WorkingSetBytes for current process")
			}
			break
		}
	}
	if !foundSelf {
		t.Fatalf("current process PID %d not found in NtQuerySystemInformation snapshot", myPID)
	}
	// Cached hit should return identical slice without syscall
	cached := SnapshotProcessMetrics(5 * time.Second)
	if len(cached) != len(entries) {
		t.Fatalf("expected cached snapshot len %d, got %d", len(entries), len(cached))
	}
}

func TestParseAppxFullNameAndVersionCompare(t *testing.T) {
	name, ver, fam, ok := wininspect.ParseAppxFullName("OpenAI.Codex_1.2.3.0_x64__2p2nqsd0c76g0")
	if !ok || name != "OpenAI.Codex" || ver != "1.2.3.0" || fam != "OpenAI.Codex_2p2nqsd0c76g0" {
		t.Fatalf("unexpected parseAppxFullName result: ok=%v name=%q ver=%q fam=%q", ok, name, ver, fam)
	}
	if wininspect.CompareDottedVersion("1.10.0.0", "1.2.9.0") <= 0 {
		t.Fatalf("expected 1.10.0.0 > 1.2.9.0")
	}
	dir := t.TempDir()
	manifest := `<?xml version="1.0" encoding="utf-8"?><Package><Applications><Application Id="CodexApp" Executable="app\Codex.exe" /></Applications></Package>`
	if err := os.WriteFile(filepath.Join(dir, "AppxManifest.xml"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := wininspect.ResolveAppxApplicationID(dir); got != "CodexApp" {
		t.Fatalf("expected CodexApp, got %q", got)
	}
}

func TestDetectStoreAppNativeFast(t *testing.T) {
	t0 := time.Now()
	_, _ = wininspect.DetectStoreAppNative([]string{"NonExistent.MoteHaloTestPkg"}, []string{"NonExistentPrefix"}, []string{"none.exe"})
	if elapsed := time.Since(t0); elapsed > 500*time.Millisecond {
		t.Fatalf("native Appx detection unexpectedly slow: %v (should be <10ms)", elapsed)
	}
}

func BenchmarkDetectStoreAppNative(b *testing.B) {
	for i := 0; i < b.N; i++ {
		_, _ = wininspect.DetectStoreAppNative([]string{"OpenAI.Codex"}, []string{"Codex"}, []string{"Codex.exe"})
	}
}

func BenchmarkSnapshotProcessMetricsCached(b *testing.B) {
	_ = SnapshotProcessMetrics(0)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = SnapshotProcessMetrics(defaultProcessCacheTTL)
	}
}
