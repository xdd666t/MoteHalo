package agcli

import (
	"context"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"

	"motehalo/backend/internal/core/process"
)

func TestIsVersionNewerAndCompareTriplets(t *testing.T) {
	if !IsVersionNewer("1.2.0", "1.2.1") {
		t.Fatal("expected 1.2.1 > 1.2.0")
	}
	if IsVersionNewer("1.3.0", "1.2.9") {
		t.Fatal("expected 1.2.9 not newer than 1.3.0")
	}
	if IsVersionNewer("1.2.3", "1.2.3") {
		t.Fatal("expected equal versions not newer")
	}
	if !IsVersionNewer("", "1.0.0") {
		t.Fatal("expected any valid version newer than empty")
	}
}

func TestCheckLatestUpdateCachesAndRespectsForce(t *testing.T) {
	var hits atomic.Int32
	payload := []byte("fake-binary-bytes")
	sum := sha512.Sum512(payload)
	hexSum := hex.EncodeToString(sum[:])

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]string{
			"version": "1.99.0",
			"url":     srv.URL + "/agy.exe",
			"sha512":  hexSum,
		})
	}))
	defer srv.Close()

	mgr := NewManager(Deps{})
	mgr.AgyManifestBaseURL = srv.URL
	mgr.AgyAllowLoopbackTest = true

	ver1, ts1, err := mgr.CheckLatestUpdate(context.Background(), false)
	if err != nil || ver1 != "1.99.0" || ts1 <= 0 {
		t.Fatalf("first CheckLatestUpdate failed: ver=%q ts=%d err=%v", ver1, ts1, err)
	}
	ver2, _, err := mgr.CheckLatestUpdate(context.Background(), false)
	if err != nil || ver2 != "1.99.0" {
		t.Fatalf("cached CheckLatestUpdate failed: ver=%q err=%v", ver2, err)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected 1 manifest hit with cache, got %d", hits.Load())
	}
	if _, _, err := mgr.CheckLatestUpdate(context.Background(), true); err != nil {
		t.Fatalf("force CheckLatestUpdate failed: %v", err)
	}
	if hits.Load() != 2 {
		t.Fatalf("expected 2 manifest hits after force=true, got %d", hits.Load())
	}
}

func TestExecuteInstallPipelineUpgradesReadyBinaryWhenRequested(t *testing.T) {
	dir := t.TempDir()
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	target := filepath.Join(dir, "agy"+ext)
	if err := os.WriteFile(target, []byte("old-bin"), 0o755); err != nil {
		t.Fatalf("write old binary: %v", err)
	}
	newBin := []byte("new-bin-v2")
	sum := sha512.Sum512(newBin)
	hexSum := hex.EncodeToString(sum[:])

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if filepath.Ext(r.URL.Path) == ".json" {
			_ = json.NewEncoder(w).Encode(map[string]string{
				"version": "9.9.9",
				"url":     srv.URL + "/agy" + ext,
				"sha512":  hexSum,
			})
			return
		}
		_, _ = w.Write(newBin)
	}))
	defer srv.Close()

	mgr := NewManager(Deps{})
	mgr.AgyBinaryOverride = target
	mgr.AgyManifestBaseURL = srv.URL
	mgr.AgyAllowLoopbackTest = true
	mgr.AgyRunner = func(_ context.Context, binary string, args []string, _ string, _, _ []string) (process.CaptureResult, error) {
		if filepath.Clean(binary) == filepath.Clean(target) {
			return process.CaptureResult{ExitCode: 0, Stdout: []byte("agy 9.1.0\n")}, nil
		}
		return process.CaptureResult{ExitCode: 0, Stdout: []byte("agy 9.9.9\n")}, nil
	}

	ver, outPath, errCode, errDetail := mgr.executeInstallPipelineWithMode(context.Background(), "job-test", platformManifestSlug(), target, true, false)
	if errCode != "" {
		t.Fatalf("upgrade failed: %s %s", errCode, errDetail)
	}
	if ver != "9.9.9" || filepath.Clean(outPath) != filepath.Clean(target) {
		t.Fatalf("unexpected upgrade result: ver=%q path=%q", ver, outPath)
	}
	got, err := os.ReadFile(target)
	if err != nil || string(got) != string(newBin) {
		t.Fatalf("expected replaced binary %q, got %q err=%v", newBin, got, err)
	}
}
