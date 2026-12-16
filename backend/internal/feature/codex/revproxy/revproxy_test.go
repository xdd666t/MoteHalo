package revproxy

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/foundation"
	"mote/backend/internal/core/logging"
	"mote/backend/internal/core/persistence"
	"mote/backend/internal/feature/codex/proto"
)

type fakeHost struct {
	spi.HostServices
	dataDir string
}

func (f *fakeHost) Paths() foundation.AppPaths { return foundation.AppPaths{DataDir: f.dataDir} }
func (f *fakeHost) SealSecret(plain string) (string, error) {
	return "sealed:" + plain, nil
}
func (f *fakeHost) OpenSecret(sealed string) string {
	return strings.TrimPrefix(sealed, "sealed:")
}
func (f *fakeHost) HTTPClient() *http.Client { return http.DefaultClient }
func (f *fakeHost) Logger() *logging.Logger  { return nil }

type fakePlatformStore struct {
	spi.PlatformStore
	mu       sync.Mutex
	accounts map[string]spi.StoredAccount
	activeID string
}

func newFakePlatformStore(accs ...spi.StoredAccount) *fakePlatformStore {
	m := make(map[string]spi.StoredAccount, len(accs))
	for _, a := range accs {
		m[a.ID] = a
	}
	return &fakePlatformStore{accounts: m}
}

func (s *fakePlatformStore) ListAccounts(_ context.Context) ([]spi.StoredAccount, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]spi.StoredAccount, 0, len(s.accounts))
	for _, a := range s.accounts {
		out = append(out, a)
	}
	return out, nil
}

func (s *fakePlatformStore) GetAccount(_ context.Context, id string) (spi.StoredAccount, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.accounts[id]
	return a, ok, nil
}

func (s *fakePlatformStore) ApplyAccountMutation(_ context.Context, id string, mut spi.AccountMutation) (spi.StoredAccount, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.accounts[id]
	if mut.CredentialsSealed != nil {
		a.CredentialsSealed = *mut.CredentialsSealed
	}
	if len(mut.Payload) > 0 {
		a.Payload = mut.Payload
	}
	if mut.RequiresReauth != nil {
		a.RequiresReauth = *mut.RequiresReauth
	}
	s.accounts[id] = a
	return a, nil
}

func (s *fakePlatformStore) GetActiveAccountID(_ context.Context) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.activeID
}

func makeCodexAccount(id, email, authMode, access, refresh string, hPct, wPct int) spi.StoredAccount {
	pl, _ := json.Marshal(proto.Payload{
		AuthMode:       authMode,
		PlanType:       "plus",
		AccountID:      "acct_" + id,
		TokenUpdatedAt: 1000,
	})
	q, _ := json.Marshal(proto.Quota{
		HourlyPercentage: hPct,
		HourlyPresent:    true,
		WeeklyPercentage: wPct,
		WeeklyPresent:    true,
		UpdatedAt:        time.Now().UnixMilli(),
	})
	creds, _ := json.Marshal(proto.Credentials{
		AccessToken:  access,
		RefreshToken: refresh,
	})
	return spi.StoredAccount{
		ID:                id,
		Platform:          "codex",
		Identity:          email,
		DisplayName:       email,
		CredentialsSealed: string(creds),
		Payload:           pl,
		Quota:             q,
	}
}

func openTestCreds(acc spi.StoredAccount) proto.Credentials {
	var c proto.Credentials
	_ = json.Unmarshal([]byte(acc.CredentialsSealed), &c)
	return c
}

func sealTestCreds(c proto.Credentials) string {
	raw, _ := json.Marshal(c)
	return string(raw)
}

func TestObserverCapturesJSONAndSSETelemetryAndErrors(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/responses":
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("X-CLIProxy-Auth", "alice@example.com")
			w.WriteHeader(http.StatusOK)
			fl, _ := w.(http.Flusher)
			_, _ = w.Write([]byte("event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"model\":\"gpt-5.4\",\"usage\":{\"input_tokens\":1000,\"output_tokens\":250,\"input_tokens_details\":{\"cached_tokens\":600},\"total_tokens\":1250}}}\n\n"))
			if fl != nil {
				fl.Flush()
			}
		case "/v1/chat/completions":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"message":"rate limit reached for sk-secret-1234567890"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstream.Close()

	var mu sync.Mutex
	var recorded []RequestLogRecord
	recCh := make(chan struct{}, 4)
	obs, err := startObserverServer(0, upstream.URL, "sk-local-test", func(_ string, inTok, cachedTok, outTok int64) float64 {
		return float64(inTok-cachedTok+outTok) * 0.00001
	}, func(rec RequestLogRecord) {
		mu.Lock()
		recorded = append(recorded, rec)
		mu.Unlock()
		recCh <- struct{}{}
	})
	if err != nil {
		t.Fatalf("startObserverServer failed: %v", err)
	}
	defer func() { _ = obs.Close(context.Background()) }()

	base := fmt.Sprintf("http://127.0.0.1:%d", obs.Port())

	// 1. 无效 Key 必须 401
	reqBad, _ := http.NewRequest(http.MethodPost, base+"/v1/responses", strings.NewReader(`{"model":"gpt-5.4","stream":true}`))
	reqBad.Header.Set("Authorization", "Bearer wrong")
	respBad, err := http.DefaultClient.Do(reqBad)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	_ = respBad.Body.Close()
	if respBad.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong key, got %d", respBad.StatusCode)
	}

	// 2. SSE Responses 请求应采集真实 token、缓存、模型、账户与费用
	reqOK, _ := http.NewRequest(http.MethodPost, base+"/v1/responses", strings.NewReader(`{"model":"gpt-5.4","stream":true}`))
	reqOK.Header.Set("Authorization", "Bearer sk-local-test")
	respOK, err := http.DefaultClient.Do(reqOK)
	if err != nil {
		t.Fatalf("SSE request failed: %v", err)
	}
	_, _ = io.ReadAll(respOK.Body)
	_ = respOK.Body.Close()
	if respOK.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", respOK.StatusCode)
	}

	// 3. 429 错误应归类 rate_limit 并脱敏密钥
	req429, _ := http.NewRequest(http.MethodPost, base+"/v1/chat/completions", strings.NewReader(`{"model":"gpt-5.3"}`))
	req429.Header.Set("Authorization", "Bearer sk-local-test")
	resp429, err := http.DefaultClient.Do(req429)
	if err != nil {
		t.Fatalf("429 request failed: %v", err)
	}
	_, _ = io.ReadAll(resp429.Body)
	_ = resp429.Body.Close()

	for i := 0; i < 2; i++ {
		select {
		case <-recCh:
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for telemetry record")
		}
	}

	mu.Lock()
	defer mu.Unlock()
	if len(recorded) != 2 {
		t.Fatalf("expected 2 recorded requests, got %d", len(recorded))
	}
	if recorded[0].Outcome != "ok" || recorded[0].InputTokens != 1000 || recorded[0].CachedTokens != 600 || recorded[0].OutputTokens != 250 || recorded[0].Model != "gpt-5.4" {
		t.Fatalf("unexpected SSE telemetry record: %+v", recorded[0])
	}
	if recorded[0].EstimatedCostUSD <= 0 {
		t.Fatalf("expected positive estimated cost, got %f", recorded[0].EstimatedCostUSD)
	}
	if recorded[1].Outcome != "rate_limit" || recorded[1].StatusCode != 429 || strings.Contains(recorded[1].ErrorMessage, "sk-secret-1234567890") {
		t.Fatalf("unexpected 429 record: %+v", recorded[1])
	}
}

func TestWhitelistSyncAndRotatedTokenWriteback(t *testing.T) {
	tmp := t.TempDir()
	acc1 := makeCodexAccount("a1", "alice@example.com", "oauth", "access_old", "refresh_old", 80, 90)
	acc2 := makeCodexAccount("a2", "bob@example.com", "apikey", "", "", 0, 0)
	st := newFakePlatformStore(acc1, acc2)
	mgr := NewManager(Deps{
		Svc: spi.RuntimeServices{
			Store: st,
			Host:  &fakeHost{dataDir: tmp},
		},
		OpenCredentials: openTestCreds,
		SealCredentials: sealTestCreds,
	})

	snap, err := mgr.UpdateWhitelist(context.Background(), []string{"a1", "a2"})
	if err != nil {
		t.Fatalf("UpdateWhitelist failed: %v", err)
	}
	if snap.PoolQuota.HealthyCount != 1 || snap.PoolQuota.AbnormalCount != 1 || snap.PoolQuota.HourlyAvgPct != 80 {
		t.Fatalf("unexpected pool quota summary: %+v", snap.PoolQuota)
	}

	refs, count, err := mgr.syncWhitelistAuthFiles(context.Background(), mgr.store.GetConfig(mgr.deps.Svc.Host))
	if err != nil || count != 1 {
		t.Fatalf("expected 1 synced auth file, got count=%d err=%v", count, err)
	}

	// 模拟 CLIProxyAPI 在运行期间轮转了 OpenAI refresh_token
	var fname string
	for k := range refs {
		fname = k
	}
	authPath := filepath.Join(authDirForRoot(mgr.store.RootDir()), fname)
	rotated := cliProxyCodexAuthFile{
		Type:         "codex",
		AccessToken:  "access_rotated",
		RefreshToken: "refresh_rotated",
		AccountID:    "acct_a1",
		Email:        "alice@example.com",
		LastRefresh:  time.Now().UTC().Format(time.RFC3339),
	}
	raw, _ := json.Marshal(rotated)
	if err := persistence.AtomicWriteFile(authPath, raw, 0o600); err != nil {
		t.Fatalf("write rotated auth failed: %v", err)
	}

	if updated := mgr.syncBackRotatedTokens(context.Background()); updated != 1 {
		t.Fatalf("expected 1 rotated account written back, got %d", updated)
	}
	after, _, _ := st.GetAccount(context.Background(), "a1")
	c := openTestCreds(after)
	if c.AccessToken != "access_rotated" || c.RefreshToken != "refresh_rotated" {
		t.Fatalf("expected rotated tokens persisted in Mote store, got %+v", c)
	}
}

func TestEngineDownloadVerifySHA256AndZipSlipProtection(t *testing.T) {
	// 1. 验证 Zip-Slip 路径穿越必须被拦截
	var badZip bytes.Buffer
	zw := zip.NewWriter(&badZip)
	f, _ := zw.Create("../evil.exe")
	_, _ = f.Write([]byte("boom"))
	_ = zw.Close()
	if _, err := extractCLIProxyBinary("test.zip", badZip.Bytes(), "windows"); err == nil {
		t.Fatal("expected Zip-Slip archive to be rejected")
	}

	// 2. 验证真实 SHA-256 校验与原子安装
	if runtime.GOOS != "windows" {
		t.Skip("zip asset download mock targets windows binary suffix")
	}
	var goodZip bytes.Buffer
	gz := zip.NewWriter(&goodZip)
	bf, _ := gz.Create("cli-proxy-api.exe")
	_, _ = bf.Write([]byte("fake-cli-proxy-binary"))
	_ = gz.Close()
	zipBytes := goodZip.Bytes()
	sum := sha256.Sum256(zipBytes)
	assetName := fmt.Sprintf("CLIProxyAPI_8.1.28_windows_%s.zip", map[string]string{"amd64": "amd64", "arm64": "aarch64"}[runtime.GOARCH])
	checksumLine := fmt.Sprintf("%s  %s\n", hex.EncodeToString(sum[:]), assetName)

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/latest":
			_ = json.NewEncoder(w).Encode(githubRelease{
				TagName: "v8.1.28",
				Assets: []githubReleaseAsset{
					{Name: assetName, DownloadURL: srv.URL + "/asset.zip", Size: int64(len(zipBytes))},
					{Name: "checksums.txt", DownloadURL: srv.URL + "/checksums.txt", Size: int64(len(checksumLine))},
				},
			})
		case "/checksums.txt":
			_, _ = w.Write([]byte(checksumLine))
		case "/asset.zip":
			_, _ = w.Write(zipBytes)
		}
	}))
	defer srv.Close()

	tmp := t.TempDir()
	mgr := NewManager(Deps{
		Svc:               spi.RuntimeServices{Host: &fakeHost{dataDir: tmp}},
		ReleaseAPIBaseURL: srv.URL,
	})
	info, err := mgr.DownloadEngine(context.Background())
	if err != nil {
		t.Fatalf("DownloadEngine failed: %v", err)
	}
	if !info.Installed || info.Version != "v8.1.28" || info.Source != "managed" {
		t.Fatalf("unexpected installed engine info: %+v", info)
	}
	installedBytes, err := os.ReadFile(info.BinaryPath)
	if err != nil || string(installedBytes) != "fake-cli-proxy-binary" {
		t.Fatalf("unexpected binary payload: %q err=%v", string(installedBytes), err)
	}
}

func TestStatusSnapshotSerializesEmptySlicesAsJSONArrays(t *testing.T) {
	mgr := NewManager(Deps{
		Svc: spi.RuntimeServices{
			Host:  &fakeHost{dataDir: t.TempDir()},
			Store: newFakePlatformStore(),
		},
	})
	raw, err := json.Marshal(mgr.StatusSnapshot(context.Background()))
	if err != nil {
		t.Fatalf("marshal StatusSnapshot failed: %v", err)
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		t.Fatalf("unmarshal StatusSnapshot failed: %v", err)
	}
	for _, key := range []string{"recentProcessLogs", "poolAccounts", "modelStats"} {
		arr, ok := obj[key].([]any)
		if !ok || arr == nil {
			t.Fatalf("expected %s to serialize as JSON array [], got %#v", key, obj[key])
		}
	}
	cfg, _ := obj["config"].(map[string]any)
	wl, ok := cfg["whitelistAccountIds"].([]any)
	if !ok || wl == nil {
		t.Fatalf("expected config.whitelistAccountIds to serialize as JSON array [], got %#v", cfg["whitelistAccountIds"])
	}
}

type fakeProxyServices struct {
	specs map[string]spi.ResolvedProxySpec
}

func (f *fakeProxyServices) WithAccountProxy(ctx context.Context, _, _ string) context.Context {
	return ctx
}

func (f *fakeProxyServices) ResolveEffectiveForAccount(_, accountID string) spi.ResolvedProxySpec {
	if spec, ok := f.specs[accountID]; ok {
		return spec
	}
	if spec, ok := f.specs[""]; ok {
		return spec
	}
	return spi.ResolvedProxySpec{Mode: spi.ProxyModeInherit}
}

func TestProxyURLPropagatedToConfigYAMLAndPerAccountAuthFiles(t *testing.T) {
	acc1 := makeCodexAccount("acc-us", "us@example.com", "oauth", "at-1", "rt-1", 90, 90)
	acc2 := makeCodexAccount("acc-direct", "direct@example.com", "oauth", "at-2", "rt-2", 80, 80)
	proxySvc := &fakeProxyServices{
		specs: map[string]spi.ResolvedProxySpec{
			"": {Mode: spi.ProxyModeCustom, Scheme: "http", Host: "127.0.0.1", Port: 7890},
			"acc-us": {
				Mode:   spi.ProxyModeCustom,
				Scheme: "socks5",
				Host:   "10.0.0.8",
				Port:   1080,
			},
			"acc-direct": {Mode: spi.ProxyModeDirect},
		},
	}
	mgr := NewManager(Deps{
		Svc: spi.RuntimeServices{
			Host:  &fakeHost{dataDir: t.TempDir()},
			Store: newFakePlatformStore(acc1, acc2),
			Proxy: proxySvc,
		},
		OpenCredentials: openTestCreds,
		SealCredentials: sealTestCreds,
	})

	cfgPath, err := mgr.writeCLIProxyConfigYAML(18317, "sk-test", "mgmt-test", StrategyFillFirst, mgr.resolveEffectiveProxyURL(""))
	if err != nil {
		t.Fatalf("writeCLIProxyConfigYAML failed: %v", err)
	}
	rawYAML, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read yaml failed: %v", err)
	}
	if !strings.Contains(string(rawYAML), "requests:\n  proxy-url: \"http://127.0.0.1:7890\"") {
		t.Fatalf("expected requests.proxy-url in yaml, got:\n%s", string(rawYAML))
	}

	cfg := defaultConfig()
	cfg.WhitelistAccountIDs = []string{"acc-us", "acc-direct"}
	refs, count, err := mgr.syncWhitelistAuthFiles(context.Background(), cfg)
	if err != nil || count != 2 {
		t.Fatalf("syncWhitelistAuthFiles failed: count=%d err=%v", count, err)
	}
	authDir := authDirForRoot(mgr.store.RootDir())
	byAcc := map[string]cliProxyCodexAuthFile{}
	for fileName, ref := range refs {
		raw, rErr := os.ReadFile(filepath.Join(authDir, fileName))
		if rErr != nil {
			t.Fatalf("read auth file %s failed: %v", fileName, rErr)
		}
		var item cliProxyCodexAuthFile
		if uErr := json.Unmarshal(raw, &item); uErr != nil {
			t.Fatalf("unmarshal auth file %s failed: %v", fileName, uErr)
		}
		byAcc[ref.AccountID] = item
	}
	if got := byAcc["acc-us"].ProxyURL; got != "socks5://10.0.0.8:1080" {
		t.Fatalf("expected acc-us proxy_url=socks5://10.0.0.8:1080, got %q", got)
	}
	if got := byAcc["acc-direct"].ProxyURL; got != "direct" {
		t.Fatalf("expected acc-direct proxy_url=direct, got %q", got)
	}
}

func TestUninstallEngineCleansManagedDirRestoresActiveAndKeepsCustomFile(t *testing.T) {
	tmp := t.TempDir()
	restoreCalled := 0
	mgr := NewManager(Deps{
		Svc: spi.RuntimeServices{
			Host:  &fakeHost{dataDir: tmp},
			Store: newFakePlatformStore(),
		},
		RestoreCodexOfficial: func(_ context.Context, _ string, _, _ bool) error {
			restoreCalled++
			return nil
		},
	})

	// 1. 安装托管引擎并写入配置与活性标记
	engDir := managedEngineDir(mgr.store.RootDir())
	if err := os.MkdirAll(engDir, 0o700); err != nil {
		t.Fatalf("mkdir engine dir failed: %v", err)
	}
	binPath := filepath.Join(engDir, managedBinaryName(runtime.GOOS))
	if err := os.WriteFile(binPath, []byte("managed-bin"), 0o755); err != nil {
		t.Fatalf("write binary failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(engDir, "meta.json"), []byte(`{"version":"v8.1.28"}`), 0o600); err != nil {
		t.Fatalf("write meta failed: %v", err)
	}
	_, err := mgr.store.MutateConfig(mgr.deps.Svc.Host, func(c *Config) error {
		c.Port = 18317
		c.ActiveMode = true
		return nil
	})
	if err != nil {
		t.Fatalf("mutate config failed: %v", err)
	}

	info, err := mgr.UninstallEngine(context.Background())
	if err != nil {
		t.Fatalf("UninstallEngine failed: %v", err)
	}
	if info.Installed || info.Source != "missing" || info.Version != "" {
		t.Fatalf("expected missing engine after uninstall, got %+v", info)
	}
	if _, statErr := os.Stat(engDir); !os.IsNotExist(statErr) {
		t.Fatalf("expected managed engine dir removed, stat err=%v", statErr)
	}
	if restoreCalled != 1 {
		t.Fatalf("expected RestoreCodexOfficial called once when active, got %d", restoreCalled)
	}
	cfgAfter := mgr.store.GetConfig(mgr.deps.Svc.Host)
	if cfgAfter.ActiveMode || cfgAfter.Port != 18317 {
		t.Fatalf("expected activeMode=false and port=18317 preserved, got %+v", cfgAfter)
	}

	// 2. 自定义二进制路径：卸载仅清空配置路径，绝不删除用户硬盘上的外部文件
	customPath := filepath.Join(tmp, "external-cli-proxy.exe")
	if err := os.WriteFile(customPath, []byte("user-owned-binary"), 0o755); err != nil {
		t.Fatalf("write custom binary failed: %v", err)
	}
	if _, err := mgr.UpdateConfig(context.Background(), UpdateConfigInput{CustomBinaryPath: &customPath}); err != nil {
		t.Fatalf("set custom binary failed: %v", err)
	}
	infoCustom, err := mgr.UninstallEngine(context.Background())
	if err != nil {
		t.Fatalf("UninstallEngine (custom) failed: %v", err)
	}
	if infoCustom.Installed || infoCustom.Source != "missing" {
		t.Fatalf("expected missing after custom uninstall, got %+v", infoCustom)
	}
	if mgr.store.GetConfig(mgr.deps.Svc.Host).CustomBinaryPath != "" {
		t.Fatalf("expected CustomBinaryPath cleared")
	}
	if _, err := os.Stat(customPath); err != nil {
		t.Fatalf("external custom binary must NOT be deleted, err=%v", err)
	}
}
