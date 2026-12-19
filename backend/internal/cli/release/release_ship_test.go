package release

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"motehalo/backend/internal/cli/release/pkgbuild"
)

func TestResolveCrossCompileTargetsDefaultAndSubset(t *testing.T) {
	all, err := resolveCrossCompileTargets("")
	if err != nil || len(all) != 5 {
		t.Fatalf("default targets = %d, err=%v, want 5", len(all), err)
	}
	sub, err := resolveCrossCompileTargets("windows-amd64, darwin-arm64, windows-amd64")
	if err != nil || len(sub) != 2 {
		t.Fatalf("subset targets = %d, err=%v, want 2", len(sub), err)
	}
	if _, err := resolveCrossCompileTargets("unknown-target"); err == nil {
		t.Fatalf("expected error for unknown target")
	}
}

func TestPrepareReleaseValidatesTagAndWritesGitHubOutput(t *testing.T) {
	root := t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "version.properties"), []byte("version=0.1.83\nforceUpdate=false\n"), 0o644)
	_ = os.MkdirAll(filepath.Join(root, "docs", "changelog"), 0o755)
	_ = os.WriteFile(filepath.Join(root, "docs", "changelog", "CHANGELOG.md"), []byte("# CHANGELOG\n\n## v0.1.83 (2026-12-08)\n- 新增：原子发布\n"), 0o644)

	// Tag 与 version.properties 不匹配时必须立即失败
	if code := PrepareReleaseCommand(root, PrepareReleaseOptions{
		Tag:    "v0.1.82",
		DryRun: true,
	}); code == 0 {
		t.Fatalf("expected tag mismatch to fail")
	}

	// 缺少私钥 Secret 且开启 RequireUpdaterKey 时必须失败
	t.Setenv(pkgbuild.MygoUpdateKeyEnv, "")
	if code := PrepareReleaseCommand(root, PrepareReleaseOptions{
		Tag:               "v0.1.83",
		DryRun:            true,
		RequireUpdaterKey: true,
	}); code == 0 {
		t.Fatalf("expected missing updater private key to fail")
	}

	// 合法 DryRun 必须写出标准 GITHUB_OUTPUT 键值
	t.Setenv(pkgbuild.MygoUpdateKeyEnv, "dummy-key")
	outFile := filepath.Join(root, "gh_output.txt")
	if code := PrepareReleaseCommand(root, PrepareReleaseOptions{
		Tag:               "v0.1.83",
		DryRun:            true,
		RequireUpdaterKey: true,
		GitHubOutputPath:  outFile,
	}); code != 0 {
		t.Fatalf("PrepareReleaseCommand dry-run failed with code %d", code)
	}
	raw, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{"version=0.1.83", "tag=v0.1.83", "was_draft=true"} {
		if !strings.Contains(text, want) {
			t.Fatalf("gh output missing %q:\n%s", want, text)
		}
	}
}

func TestUploadAssetsDryRunAndAtomicPublishZeroDownloadMerge(t *testing.T) {
	root := t.TempDir()
	winDir := filepath.Join(root, "dist", "installer")
	_ = os.MkdirAll(winDir, 0o755)
	_ = os.WriteFile(filepath.Join(winDir, "MoteHalo-Setup-0.1.83.exe"), []byte("win-setup"), 0o644)
	_ = os.WriteFile(filepath.Join(winDir, "MoteHalo-0.1.83-darwin-arm64.dmg"), []byte("mac-arm64"), 0o644)
	_ = os.WriteFile(filepath.Join(winDir, "MoteHalo-0.1.83-darwin-amd64.dmg"), []byte("mac-amd64"), 0o644)

	winJSON := filepath.Join(root, "meta", "checksums-win.json")
	macJSON := filepath.Join(root, "meta", "checksums-mac.json")
	if code := UploadAssetsCommand(root, UploadAssetsOptions{
		ChecksumsOut: winJSON,
		DryRun:       true,
		Files:        []string{"dist/installer/MoteHalo-Setup-*.exe"},
	}); code != 0 {
		t.Fatalf("UploadAssetsCommand win failed: %d", code)
	}
	if code := UploadAssetsCommand(root, UploadAssetsOptions{
		ChecksumsOut: macJSON,
		DryRun:       true,
		Files:        []string{"dist/installer/MoteHalo-*-darwin-*.dmg"},
	}); code != 0 {
		t.Fatalf("UploadAssetsCommand mac failed: %d", code)
	}

	// 资产数低于 expected-count 时必须拒绝合并发布，杜绝残缺版本
	finalDir := filepath.Join(root, "dist", "final-manifests")
	if code := AtomicPublishCommand(root, AtomicPublishOptions{
		Version:       "0.1.83",
		ChecksumsGlob: filepath.Join(root, "meta", "checksums-*.json"),
		OutDir:        finalDir,
		ExpectedCount: 5,
		DryRun:        true,
	}); code == 0 {
		t.Fatalf("expected AtomicPublishCommand to reject insufficient asset count")
	}

	// 满足 expected-count 时必须零下载产出排序后的 SHA256SUMS.txt 与真实哈希 motehalo.rb
	if code := AtomicPublishCommand(root, AtomicPublishOptions{
		Version:       "0.1.83",
		ChecksumsGlob: filepath.Join(root, "meta", "checksums-*.json"),
		OutDir:        finalDir,
		ExpectedCount: 3,
		DryRun:        true,
	}); code != 0 {
		t.Fatalf("AtomicPublishCommand merge failed: %d", code)
	}
	sumsRaw, err := os.ReadFile(filepath.Join(finalDir, "SHA256SUMS.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"MoteHalo-0.1.83-darwin-amd64.dmg", "MoteHalo-0.1.83-darwin-arm64.dmg", "MoteHalo-Setup-0.1.83.exe"} {
		if !strings.Contains(string(sumsRaw), want) {
			t.Fatalf("merged SHA256SUMS.txt missing %q:\n%s", want, string(sumsRaw))
		}
	}
	caskRaw, err := os.ReadFile(filepath.Join(finalDir, "motehalo.rb"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(caskRaw), "REPLACE_WITH_") {
		t.Fatalf("motehalo.rb must contain real darwin dmg sha256:\n%s", string(caskRaw))
	}
}

func TestConcurrentUploadPlacesManifestsStrictlyLast(t *testing.T) {
	var (
		mu       sync.Mutex
		uploaded []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/assets"):
			_ = json.NewEncoder(w).Encode([]githubReleaseAsset{})
		case r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/upload"):
			name := r.URL.Query().Get("name")
			mu.Lock()
			uploaded = append(uploaded, name)
			mu.Unlock()
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":1}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// 验证并发上传分类逻辑：二进制先并发上传，清单资产始终排在最后上传。
	dir := t.TempDir()
	files := []string{
		filepath.Join(dir, "MoteHalo-Setup-0.1.83.exe"),
		filepath.Join(dir, "MoteHalo-0.1.83-windows-amd64.tar.gz"),
		filepath.Join(dir, "SHA256SUMS.txt"),
		filepath.Join(dir, "update-windows-amd64.json"),
	}
	for _, f := range files {
		_ = os.WriteFile(f, []byte("payload-"+filepath.Base(f)), 0o644)
	}

	// 劫持 api.github.com 的列表查询指向 httptest，避免外网访问。
	client := srv.Client()
	client.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		clone := req.Clone(req.Context())
		clone.URL.Scheme = "http"
		clone.URL.Host = strings.TrimPrefix(srv.URL, "http://")
		return http.DefaultTransport.RoundTrip(clone)
	})

	if err := uploadGitHubReleaseAssetsConcurrent(client, client, "x", "m", 42, srv.URL+"/upload{?name,label}", "tok", files, true, 2); err != nil {
		t.Fatalf("uploadGitHubReleaseAssetsConcurrent: %v", err)
	}
	if len(uploaded) != 4 {
		t.Fatalf("uploaded count = %d, want 4 (%v)", len(uploaded), uploaded)
	}
	// 前两个应为大文件（任意并发顺序），最后两个必须严格是 SHA256SUMS.txt 与 update-windows-amd64.json
	if uploaded[2] != "SHA256SUMS.txt" || uploaded[3] != "update-windows-amd64.json" {
		t.Fatalf("manifests must be uploaded strictly last, got order: %v", uploaded)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}
