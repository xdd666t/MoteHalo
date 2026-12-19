package desktopipc

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalFileRangeStreamingAndStageUpload(t *testing.T) {
	dir := t.TempDir()
	srv := NewServer(ServerConfig{
		ListenAddr:   "127.0.0.1:0",
		DataDir:      dir,
		StageDir:     filepath.Join(dir, "staged"),
		RequireToken: false,
	})
	if err := srv.Start(); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	defer func() { _ = srv.Shutdown(context.Background()) }()

	// 1. 注册本地文件并验证 HTTP Range 206 流式读取
	samplePath := filepath.Join(dir, "clip.mp4")
	sampleBytes := []byte("0123456789abcdefghijklmnopqrstuvwxyz")
	if err := os.WriteFile(samplePath, sampleBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	meta, err := srv.RegisterLocalFile(samplePath)
	if err != nil {
		t.Fatalf("RegisterLocalFile failed: %v", err)
	}
	if meta.MimeType != "video/mp4" || !strings.Contains(meta.StreamURL, "/api/local-file/") {
		t.Fatalf("unexpected meta: %+v", meta)
	}

	req, _ := http.NewRequest(http.MethodGet, meta.StreamURL, nil)
	req.Header.Set("Range", "bytes=0-9")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("Range GET failed: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent || string(body) != "0123456789" {
		t.Fatalf("expected 206 '0123456789', got status=%d body=%q", resp.StatusCode, string(body))
	}

	// 2. 拒绝非法/伪造路径令牌
	badResp, err := http.Get(srv.BaseURL() + "/api/local-file/nonexistent-token")
	if err != nil {
		t.Fatal(err)
	}
	badResp.Body.Close()
	if badResp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown token, got %d", badResp.StatusCode)
	}

	// 3. POST /api/stage-file 原始二进制暂存并立即返回可流式访问的 LocalFileMeta
	stageReq, _ := http.NewRequest(http.MethodPost, srv.BaseURL()+"/api/stage-file", bytes.NewReader([]byte("staged-payload-123")))
	stageReq.Header.Set("X-File-Name", "../evil/demo.png")
	stageResp, err := http.DefaultClient.Do(stageReq)
	if err != nil {
		t.Fatalf("stage-file failed: %v", err)
	}
	stageBody, _ := io.ReadAll(stageResp.Body)
	stageResp.Body.Close()
	if stageResp.StatusCode != http.StatusOK {
		t.Fatalf("stage-file status=%d body=%s", stageResp.StatusCode, string(stageBody))
	}
	var parsed struct {
		OK   bool          `json:"ok"`
		File LocalFileMeta `json:"file"`
	}
	if err := json.Unmarshal(stageBody, &parsed); err != nil || !parsed.OK {
		t.Fatalf("unexpected stage response: %s", string(stageBody))
	}
	if parsed.File.Name != "demo.png" {
		t.Fatalf("expected sanitized basename demo.png, got %q", parsed.File.Name)
	}
	if _, statErr := os.Stat(parsed.File.Path); statErr != nil {
		t.Fatalf("staged file missing on disk: %v", statErr)
	}

	name := strings.Repeat("账户定期备份", 5) + "%20+.json"
	encoded := url.QueryEscape(name)
	unicodeReq, _ := http.NewRequest(http.MethodPost, srv.BaseURL()+"/api/stage-file?name="+encoded, strings.NewReader("{}"))
	unicodeReq.Header.Set("X-File-Name", encoded)
	unicodeResp, err := http.DefaultClient.Do(unicodeReq)
	if err != nil {
		t.Fatal(err)
	}
	defer unicodeResp.Body.Close()
	if err := json.NewDecoder(unicodeResp.Body).Decode(&parsed); err != nil || unicodeResp.StatusCode != http.StatusOK || !parsed.OK {
		t.Fatalf("Unicode stage failed: status=%d body=%+v err=%v", unicodeResp.StatusCode, parsed, err)
	}
	if parsed.File.Name != name || parsed.File.Ext != "json" {
		t.Fatalf("original filename and extension must survive staging: %+v", parsed.File)
	}
}

func TestLocalCORSAllowsMyGoWindowsOriginAndEnforcesSessionToken(t *testing.T) {
	allowedOrigins := []string{
		"http://mygo.localhost",
		"http://sub.mygo.localhost",
		"https://mygo.localhost",
		"mygo://localhost",
		"http://127.0.0.1:18180",
		"http://localhost:5173",
		"http://[::1]:5173",
	}
	for _, origin := range allowedOrigins {
		if !isTrustedLoopbackOrigin(origin) {
			t.Fatalf("expected trusted loopback origin %q to be allowed", origin)
		}
	}

	rejectedOrigins := []string{
		"",
		"null",
		"file://",
		"https://evil.com",
		"http://localhost.evil.com",
		"http://mygo.localhost.evil.com",
		"http://evilmygo.localhost",
	}
	for _, origin := range rejectedOrigins {
		if isTrustedLoopbackOrigin(origin) {
			t.Fatalf("expected untrusted origin %q to be rejected", origin)
		}
	}

	dir := t.TempDir()
	sessionToken := GenerateSessionToken()
	srv := NewServer(ServerConfig{
		ListenAddr:   "127.0.0.1:0",
		DataDir:      dir,
		StageDir:     filepath.Join(dir, "staged"),
		SessionToken: sessionToken,
		RequireToken: true,
	})
	srv.RegisterHTTPHandler("/api/vision/online-binary", func(w http.ResponseWriter, r *http.Request) {
		if !srv.CheckAuth(r) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"ok":false,"error":"unauthorized"}`))
			return
		}
		w.Header().Set("Content-Type", "image/webp")
		w.Header().Set("X-MoteHalo-Ext", "webp")
		w.Header().Set("X-MoteHalo-Width", "128")
		w.Header().Set("X-MoteHalo-Height", "128")
		w.Header().Set("X-MoteHalo-Degraded-To-Thumb", "0")
		_, _ = w.Write([]byte("RIFFxxxxWEBP"))
	})
	if err := srv.Start(); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	defer func() { _ = srv.Shutdown(context.Background()) }()

	// 1. Windows WebView2 mygo 嵌入式来源预检请求必须放行且允许 X-MoteHalo-Token
	preReq, _ := http.NewRequest(http.MethodOptions, srv.BaseURL()+"/api/vision/online-binary?token=tok_asset_1", nil)
	preReq.Header.Set("Origin", "http://mygo.localhost")
	preReq.Header.Set("Access-Control-Request-Method", "GET")
	preReq.Header.Set("Access-Control-Request-Headers", "X-MoteHalo-Token")
	preResp, err := http.DefaultClient.Do(preReq)
	if err != nil {
		t.Fatalf("preflight failed: %v", err)
	}
	preResp.Body.Close()
	if preResp.StatusCode != http.StatusNoContent {
		t.Fatalf("expected 204 preflight, got %d", preResp.StatusCode)
	}
	if got := preResp.Header.Get("Access-Control-Allow-Origin"); got != "http://mygo.localhost" {
		t.Fatalf("expected ACAO http://mygo.localhost, got %q", got)
	}
	if !strings.Contains(preResp.Header.Get("Access-Control-Allow-Headers"), "X-MoteHalo-Token") {
		t.Fatalf("expected X-MoteHalo-Token in ACAH, got %q", preResp.Header.Get("Access-Control-Allow-Headers"))
	}

	// 2. 未携带 X-MoteHalo-Token 时，query 中的 assetToken 不得绕过会话鉴权，应返回 401 且保留 CORS 头便于前端读取 JSON 错误
	unauthReq, _ := http.NewRequest(http.MethodGet, srv.BaseURL()+"/api/vision/online-binary?token=tok_asset_1", nil)
	unauthReq.Header.Set("Origin", "http://mygo.localhost")
	unauthResp, err := http.DefaultClient.Do(unauthReq)
	if err != nil {
		t.Fatalf("unauth GET failed: %v", err)
	}
	unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without X-MoteHalo-Token, got %d", unauthResp.StatusCode)
	}
	if got := unauthResp.Header.Get("Access-Control-Allow-Origin"); got != "http://mygo.localhost" {
		t.Fatalf("expected ACAO on 401 response, got %q", got)
	}

	// 3. 携带有效 X-MoteHalo-Token 时返回 200 及自定义图像元信息响应头
	authReq, _ := http.NewRequest(http.MethodGet, srv.BaseURL()+"/api/vision/online-binary?token=tok_asset_1", nil)
	authReq.Header.Set("Origin", "http://mygo.localhost")
	authReq.Header.Set("X-MoteHalo-Token", sessionToken)
	authResp, err := http.DefaultClient.Do(authReq)
	if err != nil {
		t.Fatalf("auth GET failed: %v", err)
	}
	authBody, _ := io.ReadAll(authResp.Body)
	authResp.Body.Close()
	if authResp.StatusCode != http.StatusOK || string(authBody) != "RIFFxxxxWEBP" {
		t.Fatalf("expected 200 image bytes, got status=%d body=%q", authResp.StatusCode, string(authBody))
	}
	if got := authResp.Header.Get("Access-Control-Allow-Origin"); got != "http://mygo.localhost" {
		t.Fatalf("expected ACAO http://mygo.localhost, got %q", got)
	}

	// 4. POST /api/stage-file 在 RequireToken=true 下必须要求 X-MoteHalo-Token 且支持 http://mygo.localhost
	stageUnauth, _ := http.NewRequest(http.MethodPost, srv.BaseURL()+"/api/stage-file", bytes.NewReader([]byte("abc")))
	stageUnauth.Header.Set("Origin", "http://mygo.localhost")
	stageUnauthResp, err := http.DefaultClient.Do(stageUnauth)
	if err != nil {
		t.Fatalf("stage unauth failed: %v", err)
	}
	stageUnauthResp.Body.Close()
	if stageUnauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated stage-file, got %d", stageUnauthResp.StatusCode)
	}

	stageAuth, _ := http.NewRequest(http.MethodPost, srv.BaseURL()+"/api/stage-file", bytes.NewReader([]byte("abc")))
	stageAuth.Header.Set("Origin", "http://mygo.localhost")
	stageAuth.Header.Set("X-MoteHalo-Token", sessionToken)
	stageAuth.Header.Set("X-File-Name", "sample.png")
	stageAuthResp, err := http.DefaultClient.Do(stageAuth)
	if err != nil {
		t.Fatalf("stage auth failed: %v", err)
	}
	stageAuthResp.Body.Close()
	if stageAuthResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for authenticated stage-file, got %d", stageAuthResp.StatusCode)
	}
	if got := stageAuthResp.Header.Get("Access-Control-Allow-Origin"); got != "http://mygo.localhost" {
		t.Fatalf("expected ACAO on stage-file, got %q", got)
	}

	// 5. 非法外部来源不得收到 Access-Control-Allow-Origin
	evilReq, _ := http.NewRequest(http.MethodGet, srv.BaseURL()+"/api/health", nil)
	evilReq.Header.Set("Origin", "https://evil.com")
	evilResp, err := http.DefaultClient.Do(evilReq)
	if err != nil {
		t.Fatalf("evil origin GET failed: %v", err)
	}
	evilResp.Body.Close()
	if got := evilResp.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("expected empty ACAO for evil origin, got %q", got)
	}
}
