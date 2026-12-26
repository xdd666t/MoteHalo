package webdav

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/logging"
	"motehalo/backend/internal/core/persistence"
)

type stubDataPort struct {
	mu          sync.Mutex
	data        PortableData
	stats       ManifestStats
	lastApplied string
}

func (s *stubDataPort) CollectPortableData() (PortableData, ManifestStats, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.data, s.stats, nil
}

func (s *stubDataPort) DiffPortableData(incoming PortableData, mode string) (SyncDiffPreview, error) {
	return SyncDiffPreview{
		Mode:         mode,
		TotalAdded:   2,
		TotalUpdated: 1,
		Modules: []ModuleDiff{
			{Label: "Codex 账号", Added: 2, Updated: 1},
		},
	}, nil
}

func (s *stubDataPort) ApplyPortableData(_ context.Context, incoming PortableData, mode string) (SyncDiffPreview, error) {
	s.mu.Lock()
	s.data = incoming
	s.lastApplied = mode
	s.mu.Unlock()
	return s.DiffPortableData(incoming, mode)
}

func newTestRuntime(t *testing.T, server *httptest.Server, port DataPort) *Runtime {
	t.Helper()
	dir := t.TempDir()
	paths := foundation.AppPaths{
		DataDir:    dir,
		BackupsDir: filepath.Join(dir, "backups"),
	}
	_ = os.MkdirAll(paths.BackupsDir, 0o755)
	store, err := persistence.OpenStore(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	vault, err := persistence.OpenSecretVault(dir)
	if err != nil {
		t.Fatalf("open vault: %v", err)
	}
	var tlsCfg *tls.Config
	if server != nil {
		tlsCfg = server.Client().Transport.(*http.Transport).TLSClientConfig
	}
	return newRuntimeWithOptions(paths, store, vault, logging.NewLogger(100), port, nil, tlsCfg, false)
}

func TestValidationAndProxyCompatibility(t *testing.T) {
	badURLs := []string{
		"",
		"ftp://dav.jianguoyun.com/dav/",
		"https://user:pass@dav.jianguoyun.com/dav/",
		"https://dav.jianguoyun.com/dav/?foo=1",
		"https://dav.jianguoyun.com/dav/#hash",
	}
	for _, raw := range badURLs {
		if _, err := NormalizeBaseURL(raw); err == nil {
			t.Fatalf("expected validation error for %q", raw)
		}
	}

	validCases := []struct {
		raw  string
		want string
	}{
		{"https://dav.jianguoyun.com/dav/", "https://dav.jianguoyun.com/dav"},
		{"http://192.168.1.10:5244/dav/", "http://192.168.1.10:5244/dav"},
		{"http://127.0.0.1:7890/dav/", "http://127.0.0.1:7890/dav"},
		{"https://nas.local/dav/", "https://nas.local/dav"},
	}
	for _, tc := range validCases {
		got, err := NormalizeBaseURL(tc.raw)
		if err != nil || got != tc.want {
			t.Fatalf("expected valid normalized url for %q -> %q, got %q err=%v", tc.raw, tc.want, got, err)
		}
	}

	// 验证默认客户端可直接连接本地代理/回环与局域网服务，不再被误拦截
	localSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer localSrv.Close()
	client := newTransportClient(nil)
	resp, err := client.send(context.Background(), "u", "p", httpRequestSpec{
		URL:    localSrv.URL + "/dav/",
		Method: http.MethodOptions,
	})
	if err != nil || !resp.OK {
		t.Fatalf("expected loopback/proxy-compatible transport to succeed, got resp=%+v err=%v", resp, err)
	}

	badDirs := []string{`foo\bar`, `../secret`, `foo/../bar`, `foo//bar`, `foo%2fbar`, `foo?a=1`}
	for _, d := range badDirs {
		if _, dErr := NormalizeRemoteDir(d); dErr == nil {
			t.Fatalf("expected error for invalid remoteDir %q", d)
		}
	}
	if !IsBackupFileName("motehalo-backup-2026-12-05_18-30-00.enc.zip") {
		t.Fatal("expected valid backup file name")
	}
	if IsBackupFileName("../evil.zip") || IsBackupFileName("motehalo-backup-2026-99-05_18-30-00.enc.zip") {
		t.Fatal("expected invalid backup file name rejection")
	}
}

func TestCrossOriginRedirectBlocked(t *testing.T) {
	client := newTransportClient(nil)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://evil.example.com/steal", http.StatusFound)
	}))
	defer srv.Close()
	client.httpClient.Transport = srv.Client().Transport

	_, err := client.send(context.Background(), "u", "p", httpRequestSpec{
		URL:    srv.URL + "/dav/",
		Method: http.MethodGet,
	})
	if err == nil || !strings.Contains(err.Error(), "跨源重定向") {
		t.Fatalf("expected cross-origin redirect block, got %v", err)
	}
}

func TestNutstoreRootFallbackAndPropfindXML(t *testing.T) {
	var mu sync.Mutex
	files := map[string][]byte{}
	dirs := map[string]bool{"/dav/": true, "/dav/我的坚果云/": true}

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "alice@example.com" || pass != "app-secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		p := r.URL.Path
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case "PROPFIND":
			if p == "/dav/" && r.Header.Get("Depth") == "1" {
				w.WriteHeader(http.StatusMultiStatus)
				_, _ = io.WriteString(w, `<?xml version="1.0" encoding="utf-8"?>
<d:multistatus xmlns:d="DAV:">
  <d:response><d:href>/dav/</d:href><d:propstat><d:prop><d:resourcetype><d:collection/></d:resourcetype></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>
  <d:response><d:href>/dav/%E6%88%91%E7%9A%84%E5%9D%9A%E6%9E%9C%E4%BA%91/</d:href><d:propstat><d:prop><d:resourcetype><d:collection/></d:resourcetype></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>
</d:multistatus>`)
				return
			}
			if dirs[p] {
				if r.Header.Get("Depth") == "1" {
					w.WriteHeader(http.StatusMultiStatus)
					var b strings.Builder
					b.WriteString(`<D:multistatus xmlns:D="DAV:">`)
					for fPath, content := range files {
						if strings.HasPrefix(fPath, p) {
							b.WriteString(`<D:response><D:href>` + fPath + `</D:href><D:propstat><D:prop><D:getcontentlength>` +
								string(rune(0)) + `</D:getcontentlength></D:prop></D:propstat></D:response>`)
							_ = content
						}
					}
					// Use clean JSON/XML formatting
					b.Reset()
					b.WriteString(`<D:multistatus xmlns:D="DAV:">`)
					for fPath, content := range files {
						if strings.HasPrefix(fPath, p) {
							b.WriteString("<D:response><D:href>")
							b.WriteString(fPath)
							b.WriteString("</D:href><D:propstat><D:prop><D:getcontentlength>")
							b.WriteString(jsonInt(len(content)))
							b.WriteString("</D:getcontentlength></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>")
						}
					}
					b.WriteString(`</D:multistatus>`)
					_, _ = io.WriteString(w, b.String())
					return
				}
				w.WriteHeader(http.StatusMultiStatus)
				return
			}
			w.WriteHeader(http.StatusNotFound)
		case "MKCOL":
			if p == "/dav/MoteHaloBackups/" {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			dirs[p] = true
			w.WriteHeader(http.StatusCreated)
		case http.MethodPut:
			body, _ := io.ReadAll(r.Body)
			files[p] = body
			w.WriteHeader(http.StatusCreated)
		case http.MethodGet:
			if data, exists := files[p]; exists {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(data)
				return
			}
			w.WriteHeader(http.StatusNotFound)
		case http.MethodDelete:
			delete(files, p)
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer srv.Close()

	port := &stubDataPort{
		data: PortableData{
			Settings: map[string]any{"themeMode": "dark"},
			AI:       map[string]any{"accounts": []any{map[string]any{"id": "c1", "platform": "alpha", "quota": map[string]any{"pct": 99}}}},
			Trace:    map[string]string{"shell.active_route": "ai-overview"},
		},
		stats: ManifestStats{HasSettings: true, AIPlatformCounts: map[string]int{"alpha": 1}, TraceKeyCount: 1},
	}
	rt := newTestRuntime(t, srv, port)
	defer func() { _ = rt.Shutdown(context.Background()) }()

	_, err := rt.UpdateConfig(context.Background(), ConfigInput{
		Enabled:        true,
		AutoSync:       true,
		URL:            srv.URL + "/dav",
		Username:       "alice@example.com",
		Password:       "app-secret",
		SyncPassphrase: "master-sync-password",
		RemoteDir:      "MoteHaloBackups",
		RetentionDays:  30,
		IntervalHours:  24,
	})
	if err != nil {
		t.Fatalf("update config: %v", err)
	}

	testRes, err := rt.TestConnection(context.Background(), nil)
	if err != nil {
		t.Fatalf("test connection: %v", err)
	}
	if testRes.RemoteDir != "我的坚果云/MoteHaloBackups" {
		t.Fatalf("expected Nutstore fallback remoteDir, got %q", testRes.RemoteDir)
	}

	upRes, err := rt.UploadNow(context.Background(), false)
	if err != nil || upRes.Skipped {
		t.Fatalf("expected upload success, got res=%+v err=%v", upRes, err)
	}

	// Volatile quota change must still yield identical fingerprint and skip non-forced upload.
	port.mu.Lock()
	port.data.AI = map[string]any{"accounts": []any{map[string]any{"id": "c1", "platform": "alpha", "quota": map[string]any{"pct": 12}}}}
	port.mu.Unlock()

	skipRes, err := rt.UploadNow(context.Background(), false)
	if err != nil || !skipRes.Skipped {
		t.Fatalf("expected fingerprint deduplication skip, got res=%+v err=%v", skipRes, err)
	}

	list, err := rt.ListBackups(context.Background())
	if err != nil || len(list) != 1 || list[0].FileName != upRes.FileName {
		t.Fatalf("unexpected backup list: %+v err=%v", list, err)
	}

	prev, err := rt.PreviewRemoteBackup(context.Background(), upRes.FileName, "")
	if err != nil || !prev.Unlocked || !prev.AutoUnlockedVault || prev.MergeDiff == nil {
		t.Fatalf("expected auto vault unlock preview, got %+v err=%v", prev, err)
	}

	wrongPrev, err := rt.PreviewRemoteBackup(context.Background(), upRes.FileName, "wrong-password")
	if err != nil || !wrongPrev.NeedsPassword || wrongPrev.DecryptError == "" {
		t.Fatalf("expected decrypt failure prompt for wrong passphrase, got %+v err=%v", wrongPrev, err)
	}

	htmlPath, err := rt.ExportOfflineDecryptor(context.Background(), upRes.FileName)
	if err != nil {
		t.Fatalf("export offline decryptor: %v", err)
	}
	htmlBytes, _ := os.ReadFile(htmlPath)
	if !strings.Contains(string(htmlBytes), "MoteHalo 离线加密备份解密器") || !strings.Contains(string(htmlBytes), `"compression":"gzip"`) || !strings.Contains(string(htmlBytes), "DecompressionStream") {
		t.Fatalf("unexpected decryptor html content")
	}

	applyRes, err := rt.ApplyRemoteRestore(context.Background(), upRes.FileName, "merge", "")
	if err != nil || applyRes.Mode != "merge" {
		t.Fatalf("apply restore: %+v err=%v", applyRes, err)
	}

	if err = rt.DeleteBackup(context.Background(), upRes.FileName); err != nil {
		t.Fatalf("delete backup: %v", err)
	}
	listAfter, _ := rt.ListBackups(context.Background())
	if len(listAfter) != 0 {
		t.Fatalf("expected empty list after delete, got %d", len(listAfter))
	}
}

func TestUpdateConfigTargetChangeResetsFingerprintAndNotice(t *testing.T) {
	var files sync.Map
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case "PROPFIND":
			w.WriteHeader(http.StatusMultiStatus)
		case "MKCOL":
			w.WriteHeader(http.StatusCreated)
		case http.MethodPut:
			body, _ := io.ReadAll(r.Body)
			files.Store(r.URL.Path, body)
			w.WriteHeader(http.StatusCreated)
		case http.MethodDelete:
			files.Delete(r.URL.Path)
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer srv.Close()

	port := &stubDataPort{
		data:  PortableData{Settings: map[string]any{"themeMode": "dark"}},
		stats: ManifestStats{HasSettings: true},
	}
	rt := newTestRuntime(t, srv, port)
	defer func() { _ = rt.Shutdown(context.Background()) }()

	ctx := context.Background()
	_, err := rt.UpdateConfig(ctx, ConfigInput{
		Enabled: true, URL: srv.URL + "/dav", Username: "alice", Password: "pw",
		SyncPassphrase: "sync", RemoteDir: "DirA", RetentionDays: 30, IntervalHours: 24,
	})
	if err != nil {
		t.Fatal(err)
	}
	// override 测试目录变更不得改写已保存配置
	if _, err = rt.TestConnection(ctx, &ConfigInput{
		URL: srv.URL + "/dav", Username: "alice", Password: "pw", RemoteDir: "OtherDir",
	}); err != nil {
		t.Fatal(err)
	}
	if rt.Snapshot().Config.RemoteDir != "DirA" {
		t.Fatalf("override TestConnection must not mutate saved RemoteDir, got %q", rt.Snapshot().Config.RemoteDir)
	}
	up1, err := rt.UploadNow(ctx, false)
	if err != nil || up1.Skipped {
		t.Fatalf("first upload failed: %+v err=%v", up1, err)
	}
	// 同目标去重跳过
	skip1, err := rt.UploadNow(ctx, false)
	if err != nil || !skip1.Skipped {
		t.Fatalf("expected skip on same target, got %+v err=%v", skip1, err)
	}
	// 注入 remoteNotice 与 dismissed 状态，换 RemoteDir 后必须清空且再次非强制上传不再跳过
	rt.mu.Lock()
	rt.remoteNotice = &RemoteNotice{FileName: "old.enc.zip", RemoteDir: "DirA"}
	rt.syncState.DismissedRemoteFileName = "old.enc.zip"
	rt.syncState.LastRestoreFileName = "old-restore.enc.zip"
	rt.mu.Unlock()

	if _, err = rt.UpdateConfig(ctx, ConfigInput{
		Enabled: true, URL: srv.URL + "/dav", Username: "alice", Password: "",
		RemoteDir: "DirB", RetentionDays: 30, IntervalHours: 24,
	}); err != nil {
		t.Fatal(err)
	}
	snap := rt.Snapshot()
	if snap.RemoteNotice != nil || snap.LastUploadFileName != "" || snap.LastRestoreFileName != "" {
		t.Fatalf("expected fingerprint and notices cleared after RemoteDir change, got %+v", snap)
	}
	up2, err := rt.UploadNow(ctx, false)
	if err != nil || up2.Skipped {
		t.Fatalf("expected real upload (not skipped) after target change, got %+v err=%v", up2, err)
	}
}

func TestDetectNewerRemoteBackup(t *testing.T) {
	items := []RemoteBackupItem{{
		FileName:  "motehalo-backup-2026-12-05_19-00-00.enc.zip",
		CreatedAt: time.Date(2026, 12, 5, 19, 0, 0, 0, time.Local).UnixMilli(),
		SizeBytes: 2048,
		Encrypted: true,
	}}
	notice := detectNewerRemoteBackup(items, persistedSyncState{
		LastSyncAt:         time.Date(2026, 12, 5, 18, 0, 0, 0, time.Local).UnixMilli(),
		LastUploadFileName: "motehalo-backup-2026-12-05_18-00-00.enc.zip",
	}, "MoteHaloBackups")
	if notice == nil || notice.FileName != items[0].FileName {
		t.Fatalf("expected remote notice for newer backup, got %+v", notice)
	}
	dismissed := detectNewerRemoteBackup(items, persistedSyncState{
		DismissedRemoteFileName: items[0].FileName,
	}, "MoteHaloBackups")
	if dismissed != nil {
		t.Fatalf("expected nil notice when dismissed, got %+v", dismissed)
	}
}

func TestPackEncryptedArchiveCompressesBeforeEncrypt(t *testing.T) {
	accounts := make([]map[string]any, 0, 40)
	for i := 0; i < 40; i++ {
		accounts = append(accounts, map[string]any{
			"id":    "acc_" + jsonInt(i),
			"email": "user" + jsonInt(i) + "@example.com",
			"quota": map[string]any{
				"models": []map[string]any{
					{"name": "claude-sonnet-4", "remainingPercentage": 85, "resetTime": "2026-12-06T00:00:00Z"},
					{"name": "gemini-2.5-pro", "remainingPercentage": 100, "resetTime": "2026-12-06T00:00:00Z"},
					{"name": "gpt-5.2-codex", "remainingPercentage": 72, "resetTime": "2026-12-06T00:00:00Z"},
				},
			},
		})
	}
	bundle := SyncBundle{
		ExportedAt:  "2026-12-05T13:00:00Z",
		ExportedMs:  time.Now().UnixMilli(),
		DeviceName:  "test-host",
		Fingerprint: "abc123",
		Payload: PortableData{
			AI: map[string]any{"accounts": accounts},
		},
	}
	rawJSON, err := json.Marshal(bundle)
	if err != nil {
		t.Fatalf("marshal bundle: %v", err)
	}
	zipBytes, err := PackEncryptedArchive(bundle, ManifestStats{AIPlatformCounts: map[string]int{"beta": len(accounts)}}, "strong-sync-pass")
	if err != nil {
		t.Fatalf("pack archive: %v", err)
	}
	// 压缩后（含 ZIP 头 + Manifest + AES-GCM 密文）应远小于原始明文 JSON（至少压缩掉 70% 以上）
	if len(zipBytes) >= len(rawJSON)/3 {
		t.Fatalf("expected compressed encrypted archive << raw JSON, got zip=%d raw=%d", len(zipBytes), len(rawJSON))
	}
	man, payloadRaw, err := InspectArchive(zipBytes)
	if err != nil {
		t.Fatalf("inspect archive: %v", err)
	}
	if man.Compression != "gzip" || man.Stats.AIPlatformCounts["beta"] != len(accounts) {
		t.Fatalf("unexpected manifest: %+v", man)
	}
	restored, err := DecryptArchivePayload(payloadRaw, "strong-sync-pass")
	if err != nil {
		t.Fatalf("decrypt payload: %v", err)
	}
	if restored.Fingerprint != "abc123" || restored.DeviceName != "test-host" {
		t.Fatalf("unexpected restored bundle: %+v", restored)
	}
}

func jsonInt(v int) string {
	b, _ := json.Marshal(v)
	return string(b)
}
