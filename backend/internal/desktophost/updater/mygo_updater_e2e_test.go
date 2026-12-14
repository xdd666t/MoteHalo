//go:build windows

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

// TestRealDesktopExeMyGoPublicUpdateE2E 编译真实零 CGO Mote.exe (v0.1.0) 在独立安装目录运行，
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
	exePath := filepath.Join(installDir, "Mote.exe")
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
		"-s -w -X mote/backend/internal/core/foundation.BuildVersion=0.1.0 -X github.com/egoist/mygo.production=1 -X github.com/egoist/mygo.packageUpdateFeed=https://github.com/xdd666t/mote/releases/latest/download/update-windows-amd64.json -X github.com/egoist/mygo.packageUpdateKey=%s",
		pubB64,
	)
	buildCmd := exec.Command("go", "build", "-ldflags="+ldflags, "-o", exePath, "./cmd/mote-desktop")
	buildCmd.Dir = backendDir
	buildCmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, bErr := buildCmd.CombinedOutput(); bErr != nil {
		t.Fatalf("compile real Mote.exe failed: %v\n%s", bErr, string(out))
	}

	newIndexBytes := []byte("<html>updated-v0.1.2-public</html>")
	newChunkBytes := []byte("export const CodexPage = () => 'v0.1.2';")
	newMarkerBytes := []byte("mote-hot-updated-0.1.2")
	archiveBytes, sig := buildSignedTestTarGz(t, priv, map[string][]byte{
		"web-dist/index.html":                  newIndexBytes,
		"web-dist/assets/CodexPage-NEWHASH9.js": newChunkBytes,
		"updated_marker.txt":                   newMarkerBytes,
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
				"url":         srv.URL + "/Mote-0.1.2-windows-amd64.tar.gz",
				"size":        len(archiveBytes),
				"signature":   sig,
				"forceUpdate": true,
			}
			_ = json.NewEncoder(w).Encode(manifestObj)
		case "/Mote-0.1.2-windows-amd64.tar.gz":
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
		t.Fatalf("start Mote.exe failed: %v", err)
	}
	defer func() {
		_ = proc.Process.Kill()
		_, _ = proc.Process.Wait()
	}()

	endpointFile := filepath.Join(dataDir, "mote-ipc.endpoint.json")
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
		t.Fatalf("Mote backend endpoint metadata not ready within timeout")
	}

	rpcReqBody := `{"requestId":"mote-e2e-1","method":"updater.check","params":{"manual":false}}`
	req, err := http.NewRequest(http.MethodPost, "http://"+listenAddr+"/api/rpc", strings.NewReader(rpcReqBody))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Mote-Token", sessionToken)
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
