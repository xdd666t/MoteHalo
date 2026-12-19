package updater

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
)

func buildSignedArchiveBytes(t *testing.T, priv ed25519.PrivateKey, files map[string][]byte) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	sum := sha256.New()
	gz, err := gzip.NewWriterLevel(io.MultiWriter(&buf, sum), gzip.BestCompression)
	if err != nil {
		t.Fatal(err)
	}
	tw := tar.NewWriter(gz)
	for rel, content := range files {
		hdr := &tar.Header{
			Name: rel,
			Mode: 0o644,
			Size: int64(len(content)),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes(), base64.StdEncoding.EncodeToString(ed25519.Sign(priv, sum.Sum(nil)))
}

func TestVerifyAndExtractArchiveRejectsTamperAndZipSlip(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	archiveBytes, sig := buildSignedArchiveBytes(t, priv, map[string][]byte{
		"MoteHalo.exe":            []byte("new-exe-v0.2.38"),
		"web-dist/index.html": []byte("<html>v0.2.38</html>"),
	})
	archivePath := filepath.Join(t.TempDir(), "update.tar.gz")
	if err := os.WriteFile(archivePath, archiveBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := verifyArchiveFile(archivePath, int64(len(archiveBytes)), sig, pub); err != nil {
		t.Fatalf("expected valid archive signature, got %v", err)
	}

	// 篡改单字节必须被 Ed25519 验签拒绝
	tampered := append([]byte(nil), archiveBytes...)
	tampered[len(tampered)-1] ^= 0xFF
	tamperedPath := filepath.Join(t.TempDir(), "tampered.tar.gz")
	if err := os.WriteFile(tamperedPath, tampered, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := verifyArchiveFile(tamperedPath, int64(len(tampered)), sig, pub); err == nil {
		t.Fatal("expected tampered archive to fail Ed25519 verification")
	}

	destDir := filepath.Join(t.TempDir(), "out")
	if err := extractVerifiedTarGz(archivePath, destDir); err != nil {
		t.Fatalf("extract valid archive failed: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(destDir, "web-dist", "index.html"))
	if err != nil || string(got) != "<html>v0.2.38</html>" {
		t.Fatalf("unexpected extracted content: %q (err=%v)", got, err)
	}

	// Zip-Slip 路径穿越必须被拦截
	slipBytes, _ := buildSignedArchiveBytes(t, priv, map[string][]byte{
		"../escape.txt": []byte("evil"),
	})
	slipPath := filepath.Join(t.TempDir(), "slip.tar.gz")
	if err := os.WriteFile(slipPath, slipBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := extractVerifiedTarGz(slipPath, filepath.Join(t.TempDir(), "slip-out")); err == nil {
		t.Fatal("expected zip-slip path traversal to be rejected")
	}
}

func TestIsReplaceLockOrPermissionError(t *testing.T) {
	positives := []error{
		errors.New(`mygo: installing the update: rename D:\APP\MoteHalo\MoteHalo.exe D:\APP\MoteHalo\.MoteHalo.exe.old-27952: Access is denied.`),
		errors.New(`The process cannot access the file because it is being used by another process.`),
		errors.New(`cannot write next to the app: permission denied`),
		os.ErrPermission,
	}
	for _, err := range positives {
		if !isReplaceLockOrPermissionError(err) {
			t.Fatalf("expected error to be classified as lock/permission error: %v", err)
		}
	}
	if isReplaceLockOrPermissionError(errors.New("unexpected EOF during download")) {
		t.Fatal("network EOF should not be classified as lock/permission error")
	}
}

func TestApplyStagedEntriesReplacesReadOnlyAndCleansOldBackups(t *testing.T) {
	targetDir := filepath.Join(t.TempDir(), "MoteHalo")
	stagedDir := filepath.Join(t.TempDir(), "staged-app")
	if err := os.MkdirAll(filepath.Join(targetDir, "web-dist"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(stagedDir, "web-dist"), 0o755); err != nil {
		t.Fatal(err)
	}

	oldExe := filepath.Join(targetDir, "MoteHalo.exe")
	if err := os.WriteFile(oldExe, []byte("old-binary"), 0o444); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(targetDir, "web-dist", "index.html"), []byte("old-ui"), 0o444); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stagedDir, "MoteHalo.exe"), []byte("new-binary-v0.2.38"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stagedDir, "web-dist", "index.html"), []byte("new-ui-v0.2.38"), 0o644); err != nil {
		t.Fatal(err)
	}

	jobPath := filepath.Join(t.TempDir(), "job.json")
	job := StagedUpdateJob{
		ParentPID:    0,
		TargetDir:    targetDir,
		StagedAppDir: stagedDir,
		SkipRelaunch: true,
		LogPath:      filepath.Join(t.TempDir(), "apply.log"),
	}
	raw, err := json.Marshal(job)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(jobPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := ExecuteStagedUpdateJobFile(jobPath); err != nil {
		t.Fatalf("ExecuteStagedUpdateJobFile failed: %v", err)
	}

	gotExe, err := os.ReadFile(oldExe)
	if err != nil || string(gotExe) != "new-binary-v0.2.38" {
		t.Fatalf("expected replaced MoteHalo.exe, got %q (err=%v)", gotExe, err)
	}
	gotUI, err := os.ReadFile(filepath.Join(targetDir, "web-dist", "index.html"))
	if err != nil || string(gotUI) != "new-ui-v0.2.38" {
		t.Fatalf("expected replaced index.html, got %q (err=%v)", gotUI, err)
	}
	oldBackups, _ := filepath.Glob(filepath.Join(targetDir, ".*.old-*"))
	if len(oldBackups) != 0 {
		t.Fatalf("expected old backup entries removed, got %v", oldBackups)
	}
}

func TestValidateStagedUpdateJobRejectsUnsafeTargets(t *testing.T) {
	dir := t.TempDir()
	staged := filepath.Join(dir, "staged")
	if err := os.MkdirAll(staged, 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "MoteHalo")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}

	badExe := filepath.Join(dir, "other", "evil.exe")
	if runtime.GOOS != "windows" {
		badExe = filepath.Join(dir, "other", "evil")
	}
	err := validateStagedUpdateJob(StagedUpdateJob{
		TargetDir:    target,
		StagedAppDir: staged,
		RelaunchExe:  badExe,
	})
	if err == nil {
		t.Fatal("expected relaunch exe outside targetDir to be rejected")
	}
}

func TestCleanupStagedUpdateEntriesPreservesActiveSession(t *testing.T) {
	root := t.TempDir()
	activeDir := filepath.Join(root, "apply-active")
	staleDir := filepath.Join(root, "apply-stale")
	staleDl := filepath.Join(root, "dl-stale.tar.gz")
	unrelated := filepath.Join(root, "keep-me")
	for _, d := range []string{activeDir, staleDir, unrelated} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(staleDl, []byte("tmp"), 0o600); err != nil {
		t.Fatal(err)
	}

	removed := cleanupStagedUpdateEntries(root, activeDir)
	if removed != 2 {
		t.Fatalf("expected 2 stale entries removed, got %d", removed)
	}
	if _, err := os.Stat(activeDir); err != nil {
		t.Fatalf("expected active staged dir preserved: %v", err)
	}
	if _, err := os.Stat(unrelated); err != nil {
		t.Fatalf("expected unrelated dir preserved: %v", err)
	}
	for _, gone := range []string{staleDir, staleDl} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Fatalf("expected %s to be removed", gone)
		}
	}
}

func TestMyGoUpdateProviderRelaunchWithErrorHandlesUACCancelAndSuccess(t *testing.T) {
	workDir := t.TempDir()
	jobPath := filepath.Join(workDir, "job.json")
	var quitCalls atomic.Int32
	var gotElevated atomic.Bool
	launchErr := errors.New("已取消管理员授权")

	p := &mygoUpdateProvider{
		goos:        "windows",
		enabled:     true,
		stagedWindows: &windowsStagedSession{
			workDir:   workDir,
			helperExe: filepath.Join(workDir, stagedHelperExeName),
			jobPath:   jobPath,
			job: StagedUpdateJob{
				TargetDir:    filepath.Join(workDir, "target"),
				StagedAppDir: filepath.Join(workDir, "app"),
				RelaunchExe:  filepath.Join(workDir, "target", "MoteHalo.exe"),
			},
		},
		needsElevationFn: func(string, string) bool { return true },
		launchHelperFn: func(_ string, _ string, elevated bool) error {
			gotElevated.Store(elevated)
			return launchErr
		},
		quitAppFn: func() { quitCalls.Add(1) },
	}
	p.enabledOnce.Do(func() {})

	// UAC 被用户取消时：返回错误、绝不退出当前进程，且保留暂存会话便于重试
	if err := p.RelaunchWithError(); err == nil {
		t.Fatal("expected error when helper launch is canceled")
	}
	if quitCalls.Load() != 0 {
		t.Fatalf("expected app not to quit on helper launch error, got %d quits", quitCalls.Load())
	}
	if !gotElevated.Load() {
		t.Fatal("expected elevated=true passed to launchHelperFn")
	}
	if p.activeWindowsStagedDir() != workDir {
		t.Fatal("expected staged session preserved after UAC cancel")
	}

	// 重试授权成功：应退出当前进程以交接给 helper 替换
	launchErr = nil
	if err := p.RelaunchWithError(); err != nil {
		t.Fatalf("expected relaunch to succeed after retry, got %v", err)
	}
	if quitCalls.Load() != 1 {
		t.Fatalf("expected app to quit once after helper started, got %d", quitCalls.Load())
	}
}
