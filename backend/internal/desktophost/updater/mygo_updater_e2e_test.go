//go:build windows && e2e

package updater

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func buildSignedTestTarGz(t *testing.T, priv ed25519.PrivateKey, files map[string][]byte) ([]byte, string) {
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
			Name: filepath.ToSlash(rel),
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
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, sum.Sum(nil)))
	return buf.Bytes(), sig
}

func pickFreeLoopbackAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

// TestRealDesktopExeMyGoPublicUpdateE2E 编译真实零 CGO MoteHalo.exe (v0.1.0) 在独立安装目录运行，
// 连接零 Token 公开更新源执行真实 MyGo Ed25519 验签与原地热更新，验证 forceUpdate 透传与磁盘文件真实替换。
func TestRealDesktopExeMyGoPublicUpdateE2E(t *testing.T) {
	if testing.Short() {
		t.Skip("skip real binary build in -short mode")
	}

	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	pubB64 := base64.StdEncoding.EncodeToString(pub)

	installDir := t.TempDir()
	dataDir := t.TempDir()
	exePath := filepath.Join(installDir, "MoteHalo.exe")
	webDistDir := filepath.Join(installDir, "web-dist")
	if err := os.MkdirAll(filepath.Join(webDistDir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	oldIndexBytes := []byte("<html>old-v0.1.0</html>")
	oldChunkBytes := []byte("export const CodexPage = () => 'v0.1.0';")
	if err := os.WriteFile(filepath.Join(webDistDir, "index.html"), oldIndexBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(webDistDir, "assets", "CodexPage-8ZXLML3I.js"), oldChunkBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	backendDir, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	ldflags := fmt.Sprintf(
		"-s -w -X motehalo/backend/internal/core/foundation.BuildVersion=0.1.0 -X github.com/egoist/mygo.production=1 -X github.com/egoist/mygo.packageUpdateFeed=https://github.com/xdd666t/MoteHalo/releases/latest/download/update-windows-amd64.json -X github.com/egoist/mygo.packageUpdateKey=%s -X motehalo/backend/internal/desktophost/updater.updatePublicKey=%s",
		pubB64, pubB64,
	)
	buildCmd := exec.Command("go", "build", "-ldflags="+ldflags, "-o", exePath, "./cmd/motehalo-desktop")
	buildCmd.Dir = backendDir
	buildCmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, bErr := buildCmd.CombinedOutput(); bErr != nil {
		t.Fatalf("compile real MoteHalo.exe failed: %v\n%s", bErr, string(out))
	}

	newIndexBytes := []byte("<html>updated-v0.1.2-public</html>")
	newChunkBytes := []byte("export const CodexPage = () => 'v0.1.2';")
	newMarkerBytes := []byte("motehalo-hot-updated-0.1.2")
	archiveBytes, sig := buildSignedTestTarGz(t, priv, map[string][]byte{
		"web-dist/index.html":                   newIndexBytes,
		"web-dist/assets/CodexPage-NEWHASH9.js": newChunkBytes,
		"updated_marker.txt":                    newMarkerBytes,
	})

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 公开仓库更新严禁要求任何 Authorization Header
		if auth := strings.TrimSpace(r.Header.Get("Authorization")); auth != "" {
			t.Errorf("public updater must not send Authorization header, got %q", auth)
		}
		switch r.URL.Path {
		case "/update-windows-amd64.json":
			manifestObj := map[string]any{
				"version":     "0.1.2",
				"notes":       "- 公开免 Token MyGo 原地热更新端到端验证",
				"date":        time.Now().UTC().Format(time.RFC3339),
				"url":         srv.URL + "/MoteHalo-0.1.2-windows-amd64.tar.gz",
				"size":        len(archiveBytes),
				"signature":   sig,
				"forceUpdate": true,
			}
			_ = json.NewEncoder(w).Encode(manifestObj)
		case "/MoteHalo-0.1.2-windows-amd64.tar.gz":
			_, _ = w.Write(archiveBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	listenAddr := pickFreeLoopbackAddr(t)
	proc := exec.Command(
		exePath,
		"--no-window",
		"--addr", listenAddr,
		"--data-dir", dataDir,
		"--static-dir", webDistDir,
	)
	proc.Dir = installDir
	proc.Env = append(os.Environ(),
		updateFeedEnvKey+"="+srv.URL+"/update-windows-amd64.json",
	)
	if err := proc.Start(); err != nil {
		t.Fatalf("start MoteHalo.exe failed: %v", err)
	}
	defer func() {
		_ = proc.Process.Kill()
		_, _ = proc.Process.Wait()
	}()

	endpointFile := filepath.Join(dataDir, "motehalo-ipc.endpoint.json")
	var sessionToken string
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if raw, rErr := os.ReadFile(endpointFile); rErr == nil {
			var ep struct {
				Token string `json:"token"`
			}
			if json.Unmarshal(raw, &ep) == nil && strings.TrimSpace(ep.Token) != "" {
				sessionToken = ep.Token
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	if sessionToken == "" {
		t.Fatalf("MoteHalo backend endpoint metadata not ready within timeout")
	}

	rpcReqBody := `{"requestId":"motehalo-e2e-1","method":"updater.check","params":{"manual":false}}`
	req, err := http.NewRequest(http.MethodPost, "http://"+listenAddr+"/api/rpc", strings.NewReader(rpcReqBody))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-MoteHalo-Token", sessionToken)
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		t.Fatalf("RPC updater.check failed: %v", err)
	}
	defer resp.Body.Close()
	rawResp, _ := io.ReadAll(resp.Body)

	var rpcEnv struct {
		OK     bool `json:"ok"`
		Result struct {
			CurrentVersion string `json:"currentVersion"`
			LatestVersion  string `json:"latestVersion"`
			HasUpdate      bool   `json:"hasUpdate"`
			ReadyToInstall bool   `json:"readyToInstall"`
			ForceUpdate    bool   `json:"forceUpdate"`
			UpdateEnabled  bool   `json:"updateEnabled"`
			Phase          string `json:"phase"`
		} `json:"result"`
	}
	if err := json.Unmarshal(rawResp, &rpcEnv); err != nil || !rpcEnv.OK {
		t.Fatalf("unexpected rpc response: %s", string(rawResp))
	}
	if rpcEnv.Result.CurrentVersion != "0.1.0" ||
		rpcEnv.Result.LatestVersion != "0.1.2" ||
		!rpcEnv.Result.UpdateEnabled ||
		!rpcEnv.Result.HasUpdate ||
		!rpcEnv.Result.ReadyToInstall ||
		!rpcEnv.Result.ForceUpdate ||
		rpcEnv.Result.Phase != "Ready" {
		t.Fatalf("unexpected updater.check result: %+v (raw=%s)", rpcEnv.Result, string(rawResp))
	}

	gotIndex, err := os.ReadFile(filepath.Join(webDistDir, "index.html"))
	if err != nil || string(gotIndex) != string(newIndexBytes) {
		t.Fatalf("expected updated index.html %q, got %q (err=%v)", newIndexBytes, gotIndex, err)
	}
	if _, err := os.Stat(filepath.Join(webDistDir, "assets", "CodexPage-8ZXLML3I.js")); !os.IsNotExist(err) {
		t.Fatalf("expected old chunk removed from disk after hot-update, stat err=%v", err)
	}
	gotMarker, err := os.ReadFile(filepath.Join(installDir, "updated_marker.txt"))
	if err != nil || string(gotMarker) != string(newMarkerBytes) {
		t.Fatalf("expected updated_marker.txt %q, got %q (err=%v)", newMarkerBytes, gotMarker, err)
	}

	// 回归核心断言：磁盘 web-dist 已被原地替换为 v0.1.2，但仍在运行的 v0.1.0 进程必须继续
	// 从冻结内存快照返回旧版本动态导入 chunk，彻底消除重启前点击未访问页面触发的 404。
	oldChunkResp, err := (&http.Client{Timeout: 5 * time.Second}).Get("http://" + listenAddr + "/assets/CodexPage-8ZXLML3I.js")
	if err != nil {
		t.Fatalf("fetch old chunk from running process failed: %v", err)
	}
	defer oldChunkResp.Body.Close()
	gotOldChunk, _ := io.ReadAll(oldChunkResp.Body)
	if oldChunkResp.StatusCode != http.StatusOK || string(gotOldChunk) != string(oldChunkBytes) {
		t.Fatalf("expected running v0.1.0 to keep serving old chunk (200, %q), got (%d, %q)", oldChunkBytes, oldChunkResp.StatusCode, gotOldChunk)
	}
	if cc := oldChunkResp.Header.Get("Cache-Control"); cc != "public, max-age=31536000, immutable" {
		t.Fatalf("expected immutable Cache-Control on hashed asset, got %q", cc)
	}

	oldIdxResp, err := (&http.Client{Timeout: 5 * time.Second}).Get("http://" + listenAddr + "/")
	if err != nil {
		t.Fatalf("fetch index from running process failed: %v", err)
	}
	defer oldIdxResp.Body.Close()
	gotOldIdx, _ := io.ReadAll(oldIdxResp.Body)
	if oldIdxResp.StatusCode != http.StatusOK || string(gotOldIdx) != string(oldIndexBytes) {
		t.Fatalf("expected running v0.1.0 to keep serving old index (200, %q), got (%d, %q)", oldIndexBytes, oldIdxResp.StatusCode, gotOldIdx)
	}
	if cc := oldIdxResp.Header.Get("Cache-Control"); cc != "no-store, no-cache, must-revalidate" {
		t.Fatalf("expected no-store Cache-Control on index.html, got %q", cc)
	}
}

type testEndpointMeta struct {
	PID   int    `json:"pid"`
	Token string `json:"token"`
}

func waitForEndpointMeta(t *testing.T, endpointFile string, excludePID int, timeout time.Duration) testEndpointMeta {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if raw, err := os.ReadFile(endpointFile); err == nil {
			var ep testEndpointMeta
			if json.Unmarshal(raw, &ep) == nil && strings.TrimSpace(ep.Token) != "" && ep.PID > 0 && ep.PID != excludePID {
				return ep
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("endpoint metadata did not become ready (excludePID=%d) within %v", excludePID, timeout)
	return testEndpointMeta{}
}

func callUpdaterRPC(t *testing.T, listenAddr, token, method string, params string) []byte {
	t.Helper()
	body := fmt.Sprintf(`{"requestId":"motehalo-e2e-%s","method":"%s","params":%s}`, method, method, params)
	req, err := http.NewRequest(http.MethodPost, "http://"+listenAddr+"/api/rpc", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-MoteHalo-Token", token)
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		t.Fatalf("RPC %s failed: %v", method, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return raw
}

func buildRealDesktopTestExe(t *testing.T, backendDir, outPath, version, pubB64 string) {
	t.Helper()
	ldflags := fmt.Sprintf(
		"-s -w -X motehalo/backend/internal/core/foundation.BuildVersion=%s -X github.com/egoist/mygo.production=1 -X github.com/egoist/mygo.packageUpdateFeed=https://github.com/xdd666t/MoteHalo/releases/latest/download/update-windows-amd64.json -X github.com/egoist/mygo.packageUpdateKey=%s -X motehalo/backend/internal/desktophost/updater.updatePublicKey=%s",
		version, pubB64, pubB64,
	)
	cmd := exec.Command("go", "build", "-ldflags="+ldflags, "-o", outPath, "./cmd/motehalo-desktop")
	cmd.Dir = backendDir
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("compile MoteHalo.exe v%s failed: %v\n%s", version, err, string(out))
	}
}

func openDeleteLockHandle(t *testing.T, path string) windows.Handle {
	t.Helper()
	ptr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	// 仅共享 READ（刻意不带 FILE_SHARE_DELETE），精确复现外部进程/杀软阻止原地重命名 MoteHalo.exe 的场景。
	h, err := windows.CreateFile(
		ptr,
		windows.GENERIC_READ,
		windows.FILE_SHARE_READ,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_ATTRIBUTE_NORMAL,
		0,
	)
	if err != nil {
		t.Fatalf("open lock handle on %s failed: %v", path, err)
	}
	return h
}

// TestRealDesktopExeWindowsLockedFallbackE2E 真实复现 Windows 原地重命名 MoteHalo.exe 被锁定/拒绝访问
// （rename MoteHalo.exe .MoteHalo.exe.old-*: Access is denied / sharing violation），验证自动转入退出后
// Ed25519 验签暂存更新、独立 helper 等待旧进程退出后清除只读属性完成替换并重启到 v0.1.2 全闭环。
func TestRealDesktopExeWindowsLockedFallbackE2E(t *testing.T) {
	if testing.Short() {
		t.Skip("skip real binary build in -short mode")
	}

	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	pubB64 := base64.StdEncoding.EncodeToString(pub)

	installDir := t.TempDir()
	dataDir := t.TempDir()
	buildDir := t.TempDir()
	exePath := filepath.Join(installDir, "MoteHalo.exe")
	newExeBuilt := filepath.Join(buildDir, "MoteHalo-new.exe")
	webDistDir := filepath.Join(installDir, "web-dist")
	if err := os.MkdirAll(webDistDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(webDistDir, "index.html"), []byte("<html>v0.1.0</html>"), 0o644); err != nil {
		t.Fatal(err)
	}

	backendDir, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	buildRealDesktopTestExe(t, backendDir, exePath, "0.1.0", pubB64)
	buildRealDesktopTestExe(t, backendDir, newExeBuilt, "0.1.2", pubB64)

	newExeBytes, err := os.ReadFile(newExeBuilt)
	if err != nil {
		t.Fatal(err)
	}
	newIndexBytes := []byte("<html>v0.1.2-staged-replaced</html>")
	archiveBytes, sig := buildSignedTestTarGz(t, priv, map[string][]byte{
		"MoteHalo.exe":        newExeBytes,
		"web-dist/index.html": newIndexBytes,
	})

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/update-windows-amd64.json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"version":   "0.1.2",
				"notes":     "- Windows 锁定目录退出后自动替换回归验证",
				"date":      time.Now().UTC().Format(time.RFC3339),
				"url":       srv.URL + "/MoteHalo-0.1.2-windows-amd64.tar.gz",
				"size":      len(archiveBytes),
				"signature": sig,
			})
		case "/MoteHalo-0.1.2-windows-amd64.tar.gz":
			_, _ = w.Write(archiveBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	listenAddr := pickFreeLoopbackAddr(t)
	proc := exec.Command(exePath, "--no-window", "--addr", listenAddr, "--data-dir", dataDir, "--static-dir", webDistDir)
	proc.Dir = installDir
	proc.Env = append(os.Environ(), updateFeedEnvKey+"="+srv.URL+"/update-windows-amd64.json")
	if err := proc.Start(); err != nil {
		t.Fatalf("start MoteHalo.exe v0.1.0 failed: %v", err)
	}
	var relaunchedPID int
	t.Cleanup(func() {
		if proc.Process != nil {
			_ = proc.Process.Kill()
			_, _ = proc.Process.Wait()
		}
		if relaunchedPID > 0 {
			if p, findErr := os.FindProcess(relaunchedPID); findErr == nil {
				_ = p.Kill()
			}
		}
	})

	endpointFile := filepath.Join(dataDir, "motehalo-ipc.endpoint.json")
	oldEP := waitForEndpointMeta(t, endpointFile, 0, 15*time.Second)

	// 制造只读属性 + 禁止删除共享锁，使 mygo 原地 swapFiles 必然触发重命名失败
	if err := os.Chmod(exePath, 0o444); err != nil {
		t.Fatal(err)
	}
	lockHandle := openDeleteLockHandle(t, exePath)
	lockClosed := false
	releaseLock := func() {
		if !lockClosed {
			lockClosed = true
			_ = windows.CloseHandle(lockHandle)
		}
	}
	t.Cleanup(releaseLock)

	rawCheck := callUpdaterRPC(t, listenAddr, oldEP.Token, "updater.check", `{"manual":true}`)
	var checkEnv struct {
		OK     bool `json:"ok"`
		Result struct {
			CurrentVersion string `json:"currentVersion"`
			LatestVersion  string `json:"latestVersion"`
			ReadyToInstall bool   `json:"readyToInstall"`
			Phase          string `json:"phase"`
			Message        string `json:"message"`
		} `json:"result"`
	}
	if err := json.Unmarshal(rawCheck, &checkEnv); err != nil || !checkEnv.OK {
		t.Fatalf("unexpected updater.check response: %s", string(rawCheck))
	}
	if checkEnv.Result.Phase != "Ready" || !checkEnv.Result.ReadyToInstall || checkEnv.Result.LatestVersion != "0.1.2" {
		t.Fatalf("expected staged fallback to reach Ready, got %+v (raw=%s)", checkEnv.Result, string(rawCheck))
	}

	// 释放外部文件锁并触发「立即重启」：旧进程启动外部 helper 后退出，helper 替换 MoteHalo.exe 并拉起 v0.1.2
	releaseLock()
	_ = callUpdaterRPC(t, listenAddr, oldEP.Token, "updater.install", `{}`)

	newEP := waitForEndpointMeta(t, endpointFile, oldEP.PID, 30*time.Second)
	relaunchedPID = newEP.PID

	rawStatus := callUpdaterRPC(t, listenAddr, newEP.Token, "updater.status", `{}`)
	var statusEnv struct {
		OK     bool `json:"ok"`
		Result struct {
			CurrentVersion string `json:"currentVersion"`
		} `json:"result"`
	}
	if err := json.Unmarshal(rawStatus, &statusEnv); err != nil || !statusEnv.OK {
		t.Fatalf("unexpected updater.status response from relaunched process: %s", string(rawStatus))
	}
	if statusEnv.Result.CurrentVersion != "0.1.2" {
		t.Fatalf("expected relaunched process version 0.1.2, got %q (raw=%s)", statusEnv.Result.CurrentVersion, string(rawStatus))
	}

	gotIndex, err := os.ReadFile(filepath.Join(webDistDir, "index.html"))
	if err != nil || string(gotIndex) != string(newIndexBytes) {
		t.Fatalf("expected replaced index.html %q, got %q (err=%v)", newIndexBytes, gotIndex, err)
	}
}
