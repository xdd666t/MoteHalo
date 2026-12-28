package revproxy

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"motehalo/backend/internal/feature/codex/revproxy/gateway"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/logging"
	"motehalo/backend/internal/core/persistence"
	"motehalo/backend/internal/feature/codex/proto"
	"motehalo/backend/internal/feature/codex/revproxy/meter"
	"motehalo/backend/internal/feature/codex/revproxy/policy"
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

func TestUsageQueueJoinsHTTPAndSeparatesSocketTurns(t *testing.T) {
	host := &fakeHost{dataDir: t.TempDir()}
	acc := makeCodexAccount("a", "a@example.com", "oauth", "stub", "stub", 98, 97)
	deps := Deps{Svc: spi.RuntimeServices{Host: host, Store: newFakePlatformStore(acc)}, OpenCredentials: openTestCreds,
		EstimateModelCost: func(_ string, input, cached, output int64) float64 { return float64(input-cached+output) / 1000 }}
	m := NewManager(deps)
	defer m.store.log.Close()
	m.syncedAuthRefs["a.json"] = syncedAuthRef{AccountID: "a", AccountLabel: acc.Identity}
	_, err := m.store.MutateConfig(host, func(c *Config) error { c.WhitelistAccountIDs = []string{"a"}; return nil })
	if err != nil {
		t.Fatal(err)
	}
	path, err := m.writeCLIProxyConfigYAML(12345, "test", "test", "fill-first", "")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if !bytes.Contains(raw, []byte("usage-statistics-enabled: true")) {
		t.Fatal("engine metering disabled")
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/responses" {
			w.Header().Set("X-Cpa-Trace-Id", "20261216215218-0b1d128522a6b244-http-1")
			fmt.Fprint(w, `{"model":"gpt-5.4","usage":{"input_tokens":125,"output_tokens":20}}`)
			return
		}
		if r.URL.Path != "/v0/management/usage-queue" || r.Header.Get("Authorization") != "Bearer test" {
			t.Errorf("unexpected management request")
			return
		}
		fmt.Fprintf(w, `[
        {"timestamp":%q,"trace_id":"http-1","auth_id":"a.json","endpoint":"POST /v1/responses","model":"gpt-5.4","tokens":{"input_tokens":125,"cached_tokens":50,"output_tokens":20},"api_key":"never-store-this"},
        {"timestamp":%q,"request_id":"ws","execution_id":"turn1","source":"a@example.com","endpoint":"GET /v1/responses","model":"gpt-5.4","tokens":{"input_tokens":25,"output_tokens":5}},
        {"timestamp":%q,"request_id":"ws","execution_id":"turn2","source":"never-store-this","endpoint":"GET /v1/responses","model":"gpt-5.4","failed":true,"fail":{"status_code":429,"body":"never-store-this"}},
        {"request_id":"ws","execution_id":"turn1","fail":{"state_only":true}}
      ]`, time.Now().Format(time.RFC3339Nano), time.Now().Format(time.RFC3339Nano), time.Now().Format(time.RFC3339Nano))
	}))
	defer upstream.Close()
	obs, err := meter.StartObserver(0, upstream.URL, "", deps.EstimateModelCost, m.handleObservedRequest)
	if err != nil {
		t.Fatal(err)
	}
	defer obs.Close(context.Background())
	res, err := http.Post(fmt.Sprintf("http://127.0.0.1:%d/v1/responses", obs.Port()), "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, res.Body)
	_ = res.Body.Close()
	port := upstream.Listener.Addr().(*net.TCPAddr).Port
	for range 2 {
		m.pollUsage(t.Context(), port, "test")
	}
	snap := m.StatusSnapshot(t.Context())
	if snap.Stats.TotalRequests != 3 || snap.Stats.TotalTokens != 175 || snap.Stats.CachedTokens != 50 || snap.Stats.TodayCostUSD != 0.125 ||
		snap.PoolAccounts[0].Requests != 2 || snap.ModelStats[0].Errors != 1 {
		t.Fatalf("bad aggregate: %+v", snap.Stats)
	}
	other := NewManager(deps)
	defer other.Close()
	page, err := other.store.log.Query(meter.Filter{Outcome: "rate_limit", Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 1 || page.Items[0].AccountID != "" {
		t.Fatalf("bad log: %+v", page)
	}
	data, err := json.Marshal(page)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte("never-store-this")) {
		t.Fatal("untrusted engine metadata persisted")
	}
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
	obs, err := meter.StartObserver(0, upstream.URL, "sk-local-test", func(_ string, inTok, cachedTok, outTok int64) float64 {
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
	defer mgr.store.log.Close()

	snap, err := mgr.UpdateWhitelist(context.Background(), []string{"a1", "a2"})
	if err != nil {
		t.Fatalf("UpdateWhitelist failed: %v", err)
	}
	if snap.PoolQuota.HealthyCount != 1 || snap.PoolQuota.AbnormalCount != 1 || snap.PoolQuota.HourlyTotalPct != 80 {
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
		t.Fatalf("expected rotated tokens persisted in MoteHalo store, got %+v", c)
	}
}

func TestEngineDownloadVerifySHA256AndZipSlipProtection(t *testing.T) {
	// 1. 验证 Zip-Slip 路径穿越必须被拦截
	var badZip bytes.Buffer
	zw := zip.NewWriter(&badZip)
	f, _ := zw.Create("../evil.exe")
	_, _ = f.Write([]byte("boom"))
	_ = zw.Close()
	if _, err := gateway.ExtractBinary("test.zip", badZip.Bytes(), "windows"); err == nil {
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
			_ = json.NewEncoder(w).Encode(gateway.Release{
				TagName: "v8.1.28",
				Assets: []gateway.ReleaseAsset{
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
	defer mgr.store.log.Close()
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
	defer mgr.store.log.Close()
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
	defer mgr.store.log.Close()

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

	cfg := gateway.DefaultConfig()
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
		RestoreCodexOfficial: func(_ context.Context, _ RestoreOfficialRequest) (string, error) {
			restoreCalled++
			return "", nil
		},
	})
	defer mgr.store.log.Close()

	// 1. 安装托管引擎并写入配置与活性标记
	engDir := gateway.ManagedEngineDir(mgr.store.RootDir())
	if err := os.MkdirAll(engDir, 0o700); err != nil {
		t.Fatalf("mkdir engine dir failed: %v", err)
	}
	binPath := filepath.Join(engDir, gateway.ManagedBinaryName(runtime.GOOS))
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

func TestDualTrackOAuthBindingWriteAndThreeTierRestore(t *testing.T) {
	tmp := t.TempDir()
	codexHome := filepath.Join(tmp, ".codex")
	if err := os.MkdirAll(codexHome, 0o700); err != nil {
		t.Fatalf("mkdir codexHome: %v", err)
	}
	host := &fakeHost{dataDir: tmp}

	boundPL := proto.Payload{AuthMode: "oauth", AccountID: "acct-bound-1", PlanType: "plus", TokenUpdatedAt: 1700000000}
	boundCreds := proto.Credentials{AccessToken: "at-bound-1", RefreshToken: "rt-bound-1", IDToken: "id-bound-1"}
	wslHome := t.TempDir()
	req := ApplyProxyRequest{BaseURL: "http://127.0.0.1:8317/v1", APIKey: "sk-motehalo-codex-localkey123", BoundOAuthPayload: &boundPL, BoundOAuthCreds: &boundCreds, BoundOAuthLabel: "bound@example.com", SyncWSL: true}
	if _, err := ApplyProxySwitchOrchestration(context.Background(), host, codexHome, wslHome, req, nil, nil, nil, nil); err != nil {
		t.Fatalf("WriteCodexProxyFiles dual-track failed: %v", err)
	}

	rawAuth, err := os.ReadFile(filepath.Join(codexHome, "auth.json"))
	if err != nil {
		t.Fatalf("read auth.json: %v", err)
	}
	var af map[string]any
	if err := json.Unmarshal(rawAuth, &af); err != nil {
		t.Fatalf("unmarshal auth.json: %v", err)
	}
	if af["auth_mode"] != "chatgpt" || af["OPENAI_API_KEY"] != nil || af["tokens"] == nil {
		t.Fatalf("dual-track auth.json must keep chatgpt OAuth tokens without OPENAI_API_KEY, got: %s", string(rawAuth))
	}
	if strings.Contains(string(rawAuth), "sk-motehalo-codex-") {
		t.Fatalf("dual-track auth.json must NEVER contain local proxy api key, got: %s", string(rawAuth))
	}

	rawCfg, err := os.ReadFile(filepath.Join(codexHome, "config.toml"))
	if err != nil {
		t.Fatalf("read config.toml: %v", err)
	}
	for _, home := range []string{codexHome, wslHome} {
		cfg, err := os.ReadFile(filepath.Join(home, "config.toml"))
		if err != nil || !strings.Contains(string(cfg), `name = "bound@example.com"`) {
			t.Fatalf("bound account name missing from %s/config.toml: %v", home, err)
		}
	}
	cfgText := string(rawCfg)
	if !strings.Contains(cfgText, `model_provider = "motehalo_custom"`) ||
		!strings.Contains(cfgText, `base_url = "http://127.0.0.1:8317/v1"`) ||
		!strings.Contains(cfgText, "requires_openai_auth = true") ||
		!strings.Contains(cfgText, `experimental_bearer_token = "sk-motehalo-codex-localkey123"`) {
		t.Fatalf("unexpected dual-track config.toml:\n%s", cfgText)
	}

	// 验证三级恢复顺序：1. 优先切回 LastNormalAccountID -> 2. 回退 BoundOAuthAccountID -> 3. 回滚快照并清理残留 sk-motehalo-codex-
	accNormal := makeCodexAccount("acc-normal", "normal@example.com", "oauth", "at-n", "rt-n", 90, 90)
	accBound := makeCodexAccount("acc-bound", "bound@example.com", "oauth", "at-b", "rt-b", 80, 80)
	store := newFakePlatformStore(accNormal, accBound)

	var switchedID string
	switchFn := func(_ context.Context, acc spi.StoredAccount, _ bool) (string, error) {
		switchedID = acc.ID
		return "", nil
	}
	if _, err := RestoreOfficialOrchestration(context.Background(), host, store, codexHome, "", RestoreOfficialRequest{
		LastNormalAccountID: "acc-normal",
		BoundOAuthAccountID: "acc-bound",
	}, switchFn, nil); err != nil {
		t.Fatalf("tier-1 restore failed: %v", err)
	}
	if switchedID != "acc-normal" {
		t.Fatalf("expected tier-1 to restore acc-normal, got %q", switchedID)
	}

	switchedID = ""
	if _, err := RestoreOfficialOrchestration(context.Background(), host, store, codexHome, "", RestoreOfficialRequest{
		LastNormalAccountID: "deleted-acc",
		BoundOAuthAccountID: "acc-bound",
	}, switchFn, nil); err != nil {
		t.Fatalf("tier-2 restore failed: %v", err)
	}
	if switchedID != "acc-bound" {
		t.Fatalf("expected tier-2 fallback to restore acc-bound, got %q", switchedID)
	}

	// Tier-3：模拟旧版纯 apikey 残留 sk-motehalo-codex-，确保兜底恢复清理 config.toml 且剥离残留 proxy key
	_ = os.WriteFile(filepath.Join(codexHome, "auth.json"), []byte(`{"auth_mode":"apikey","OPENAI_API_KEY":"sk-motehalo-codex-stale999"}`), 0o600)
	rollbackCalled := 0
	if _, err := RestoreOfficialOrchestration(context.Background(), host, store, codexHome, "", RestoreOfficialRequest{
		LastNormalAccountID: "deleted-1",
		BoundOAuthAccountID: "deleted-2",
		PreSwitchSnapshotID: "snap-1",
	}, switchFn, func(_ context.Context, _ string) error {
		rollbackCalled++
		return nil
	}); err != nil {
		t.Fatalf("tier-3 restore failed: %v", err)
	}
	if rollbackCalled != 1 {
		t.Fatalf("expected rollbackSnapshot called once, got %d", rollbackCalled)
	}
	afterAuth, _ := os.ReadFile(filepath.Join(codexHome, "auth.json"))
	if strings.Contains(string(afterAuth), "sk-motehalo-codex-") {
		t.Fatalf("tier-3 restore must strip stale sk-motehalo-codex- key, got: %s", string(afterAuth))
	}
	afterCfg, _ := os.ReadFile(filepath.Join(codexHome, "config.toml"))
	if strings.Contains(string(afterCfg), "motehalo_custom") {
		t.Fatalf("tier-3 restore must clear custom provider section, got:\n%s", string(afterCfg))
	}
}

func TestRevProxyBindOAuthValidationAndSnapshotProjection(t *testing.T) {
	tmp := t.TempDir()
	acc1 := makeCodexAccount("acc-1", "alice@example.com", "oauth", "at-1", "rt-1", 80, 90)
	store := newFakePlatformStore(acc1)
	mgr := NewManager(Deps{
		Svc: spi.RuntimeServices{
			Host:  &fakeHost{dataDir: tmp},
			Store: store,
		},
		OpenCredentials: openTestCreds,
		ResolveBoundOAuth: func(_ context.Context, accountID string) (proto.Payload, proto.Credentials, string, error) {
			if accountID != "acc-1" {
				return proto.Payload{}, proto.Credentials{}, "", fmt.Errorf("not found")
			}
			return proto.DecodePayload(acc1), openTestCreds(acc1), acc1.Identity, nil
		},
	})
	defer mgr.store.log.Close()
	// 放一个占位二进制让引擎检测通过，再校验未绑定 OAuth 时启动被阻断
	engDir := gateway.ManagedEngineDir(mgr.store.RootDir())
	_ = os.MkdirAll(engDir, 0o700)
	_ = os.WriteFile(filepath.Join(engDir, gateway.ManagedBinaryName(runtime.GOOS)), []byte("bin"), 0o755)
	_, _ = mgr.UpdateWhitelist(context.Background(), []string{"acc-1"})

	if _, err := mgr.SwitchAndStart(context.Background(), false); err == nil || !strings.Contains(err.Error(), "OAuth") {
		t.Fatalf("expected SwitchAndStart to require bound OAuth account, got err=%v", err)
	}

	snap, err := mgr.BindOAuthAccount(context.Background(), "acc-1", "")
	if err != nil {
		t.Fatalf("BindOAuthAccount failed: %v", err)
	}
	if snap.BoundOAuth == nil || snap.BoundOAuth.Email != "alice@example.com" || !snap.BoundOAuth.InPool || snap.BoundOAuth.Status != "healthy" {
		t.Fatalf("unexpected boundOAuth snapshot: %+v", snap.BoundOAuth)
	}

	// 激活态下禁止解绑
	_, _ = mgr.store.MutateConfig(mgr.deps.Svc.Host, func(c *Config) error {
		c.ActiveMode = true
		return nil
	})
	if _, err := mgr.BindOAuthAccount(context.Background(), "", ""); err == nil {
		t.Fatalf("expected unbinding while activeMode=true to be rejected")
	}
}

func TestPoolTotalsOnlyHealthyAndCooling(t *testing.T) {
	m := NewManager(Deps{OpenCredentials: openTestCreds})
	accounts := []spi.StoredAccount{
		makeCodexAccount("a", "a@example.com", "oauth", "a", "a", 100, 50),
		makeCodexAccount("b", "b@example.com", "oauth", "b", "b", 95, 90),
		makeCodexAccount("c", "c@example.com", "oauth", "c", "c", 77, 88),
		makeCodexAccount("d", "d@example.com", "oauth", "d", "d", 100, 100),
	}
	decs := map[string]policy.PoolDecision{
		"a": {InPool: true}, "b": {InPool: true}, "c": {InPool: true}, "d": {InPool: true},
	}
	_, q := m.buildPoolAccountsAndQuota(accounts, decs, nil, map[string]mgmtAuthRuntime{"a": {}, "b": {Unavailable: true, CooldownUntil: time.Now().Add(time.Hour).UnixMilli()}, "c": {Unavailable: true}}, nil, time.Now().UnixMilli())
	if q.HourlyTotalPct != 195 || q.HourlyAvailable != 100 || q.HourlySamples != 2 || q.WeeklyTotalPct != 140 || q.WeeklyAvailable != 50 || q.WeeklySamples != 2 || q.AbnormalCount != 1 || q.UnknownCount != 1 {
		t.Fatal(q)
	}
}

func TestActivePoolProjectionForTaskbar(t *testing.T) {
	host := &fakeHost{dataDir: t.TempDir()}
	m := NewManager(Deps{Svc: spi.RuntimeServices{Host: host}, OpenCredentials: openTestCreds})
	defer m.store.log.Close()
	accounts := []spi.StoredAccount{
		makeCodexAccount("a", "a@example.com", "oauth", "a", "a", 100, 50),
		makeCodexAccount("b", "b@example.com", "oauth", "b", "b", 95, 90),
		makeCodexAccount("excluded", "c@example.com", "oauth", "c", "c", 100, 100),
	}
	if _, ok := m.ProjectActivePoolSummary(accounts, time.Now().UnixMilli()); ok {
		t.Fatal("ordinary account replaced by proxy")
	}
	_, err := m.store.MutateConfig(host, func(c *Config) error { c.ActiveMode = true; c.WhitelistAccountIDs = []string{"a", "b"}; return nil })
	if err != nil {
		t.Fatal(err)
	}
	proj, ok := m.ProjectActivePoolSummary(accounts, time.Now().UnixMilli())
	if !ok || proj.PrimaryMetric != "5h 195%" || proj.SecondaryMetric != "7d 140%" || len(proj.QuotaChips) != 2 {
		t.Fatal(proj)
	}
	if a, z := proj.QuotaChips[0], proj.QuotaChips[1]; a.ValueText != "195%" || a.Percentage != 97 || z.ValueText != "140%" || z.Percentage != 70 {
		t.Fatal(proj.QuotaChips)
	}
}

func TestToolClientLifecycle(t *testing.T) {
	host := &fakeHost{dataDir: t.TempDir()}
	m := NewManager(Deps{Svc: spi.RuntimeServices{Host: host}})
	defer m.store.log.Close()
	snap, err := m.updateClient(context.Background(), clientPatch{Action: "create", Name: "Example"})
	if err != nil || len(snap.Config.Clients) != 2 {
		t.Fatal(err, snap.Config.Clients)
	}
	client := snap.Config.Clients[1]
	cfg := m.store.GetConfig(host)
	if client.Sealed != "" || !keepService(cfg) || !strings.HasPrefix(cfg.Clients[0].Sealed, "sealed:") {
		t.Fatal("unexpected published or stored client")
	}
	_, err = m.updateClient(context.Background(), clientPatch{Action: "toggle", ID: client.ID, Enabled: false})
	cfg = m.store.GetConfig(host)
	if err != nil || keepService(cfg) || len(m.clientKeys(cfg)) != 0 {
		t.Fatal("disabled client kept service active", err)
	}
	cfg.Independent = true
	if !keepService(cfg) {
		t.Fatal("independent service should stay running")
	}
}

func TestObserverBlueGreenSwapAndPolicyEndToEnd(t *testing.T) {
	var seenModel, seenTier string
	up1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		seenModel, _ = body["model"].(string)
		seenTier, _ = body["service_tier"].(string)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"r1","model":"gpt-5.3-codex","usage":{"input_tokens":10,"output_tokens":5,"total_tokens":15}}`))
	}))
	defer up1.Close()
	up2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"r2","model":"gpt-5.4-codex","usage":{"input_tokens":8,"output_tokens":4,"total_tokens":12}}`))
	}))
	defer up2.Close()

	obs, err := meter.StartObserver(0, up1.URL, "sk-main", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer obs.Close(context.Background())

	guard := policy.NewGuard()
	opts := gateway.Defaults()
	opts.ModelAliases = map[string]string{"claude-sonnet-*": "gpt-5.3-codex"}
	opts.DefaultServiceTier = "priority"
	guard.Configure(opts, []gateway.Client{{ID: "c1", Name: "ClaudeCode", Enabled: true, AllowedModels: []string{"gpt-5*"}}})
	obs.SetPolicy(guard)
	obs.Watch(map[string]string{"c1": "sk-c1"}, nil)

	req, _ := http.NewRequest(http.MethodPost, fmt.Sprintf("http://127.0.0.1:%d/v1/responses", obs.Port()), strings.NewReader(`{"model":"claude-sonnet-4","input":"hello"}`))
	req.Header.Set("Authorization", "Bearer sk-c1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 through observer, err=%v resp=%v", err, resp)
	}
	_ = resp.Body.Close()
	if seenModel != "gpt-5.3-codex" || seenTier != "priority" {
		t.Fatalf("expected rewritten model & tier, got model=%q tier=%q", seenModel, seenTier)
	}

	// 蓝绿原子切换上游至 up2，外端口不断流。
	if err := obs.SwapUpstream(up2.URL); err != nil {
		t.Fatal(err)
	}
	req2, _ := http.NewRequest(http.MethodPost, fmt.Sprintf("http://127.0.0.1:%d/v1/responses", obs.Port()), strings.NewReader(`{"model":"gpt-5.4-codex","input":"hi"}`))
	req2.Header.Set("Authorization", "Bearer sk-c1")
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil || resp2.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 after blue-green swap, err=%v resp=%v", err, resp2)
	}
	raw2, _ := io.ReadAll(resp2.Body)
	_ = resp2.Body.Close()
	if !strings.Contains(string(raw2), "gpt-5.4-codex") {
		t.Fatalf("expected response from up2, got %s", string(raw2))
	}
}

func TestProbeAndDoctorRPCFlow(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	host := &fakeHost{dataDir: t.TempDir()}
	acc := makeCodexAccount("p1", "probe@example.com", "oauth", "tok-1", "ref-1", 88, 92)
	mgr := NewManager(Deps{
		Svc:              spi.RuntimeServices{Host: host, Store: newFakePlatformStore(acc)},
		OpenCredentials:  openTestCreds,
		ProbeEndpointURL: srv.URL,
	})
	defer mgr.store.log.Close()

	_, _ = mgr.UpdateWhitelist(context.Background(), []string{"p1"})
	results, err := mgr.ProbeAccounts(context.Background(), "p1")
	if err != nil || len(results) != 1 || !results[0].OK {
		t.Fatalf("expected probe ok, err=%v res=%+v", err, results)
	}
	doc := mgr.Doctor(context.Background())
	if len(doc.Items) != 6 || doc.Score <= 0 {
		t.Fatalf("unexpected doctor report: %+v", doc)
	}
}

func TestSyncBackRotatedTokensUpdatesSubscriptionActiveUntil(t *testing.T) {
	host := &fakeHost{dataDir: t.TempDir()}
	oldSub := time.Now().Add(-5 * 24 * time.Hour).UTC().Format(time.RFC3339)
	newSub := time.Now().Add(25 * 24 * time.Hour).UTC().Format(time.RFC3339)
	makeJWT := func(sub string, exp time.Time) string {
		raw, _ := json.Marshal(map[string]any{
			"email": "pool@example.com",
			"exp":   exp.Unix(),
			"https://api.openai.com/auth": map[string]any{
				"chatgpt_account_id":                "ws-pool-1",
				"chatgpt_plan_type":                 "team",
				"chatgpt_subscription_active_until": sub,
			},
		})
		return "eyJhbGciOiJub25lIn0." + base64.RawURLEncoding.EncodeToString(raw) + ".sig"
	}
	oldJWT := makeJWT(oldSub, time.Now().Add(1*time.Hour))
	newJWT := makeJWT(newSub, time.Now().Add(24*time.Hour))

	acc := makeCodexAccount("pool1", "pool@example.com", "oauth", oldJWT, "rt-old", 90, 90)
	pl := proto.DecodePayload(acc)
	pl.AccountID = "ws-pool-1"
	pl.PlanType = "team"
	pl.SubscriptionActiveUntil = oldSub
	acc.Payload, _ = json.Marshal(pl)
	store := newFakePlatformStore(acc)
	mgr := NewManager(Deps{
		Svc:             spi.RuntimeServices{Host: host, Store: store},
		OpenCredentials: openTestCreds,
		SealCredentials: sealTestCreds,
	})
	defer mgr.store.log.Close()

	authDir := authDirForRoot(mgr.store.RootDir())
	if err := os.MkdirAll(authDir, 0o700); err != nil {
		t.Fatal(err)
	}
	fileName := "codex-pool1.json"
	mgr.syncedAuthRefs[fileName] = syncedAuthRef{AccountID: acc.ID, AccountLabel: acc.Identity, FileName: fileName}
	diskRaw, _ := json.Marshal(cliProxyCodexAuthFile{
		Type:         "codex",
		IDToken:      newJWT,
		AccessToken:  newJWT,
		RefreshToken: "rt-new",
		AccountID:    "ws-pool-1",
		Email:        "pool@example.com",
		LastRefresh:  time.Now().Add(time.Minute).UTC().Format(time.RFC3339),
	})
	if err := os.WriteFile(filepath.Join(authDir, fileName), diskRaw, 0o600); err != nil {
		t.Fatal(err)
	}

	if updated := mgr.syncBackRotatedTokens(context.Background()); updated != 1 {
		t.Fatalf("expected 1 rotated account synced back, got %d", updated)
	}
	latest, found, err := store.GetAccount(context.Background(), acc.ID)
	if err != nil || !found {
		t.Fatalf("get updated account: found=%v err=%v", found, err)
	}
	if got := proto.DecodePayload(latest).SubscriptionActiveUntil; got != newSub {
		t.Fatalf("expected revproxy sync-back to update SubscriptionActiveUntil=%q, got %q", newSub, got)
	}
}

func TestSingleRefreshOwnerStripsAndHotPushesBoundToken(t *testing.T) {
	host := &fakeHost{dataDir: t.TempDir()}
	makeJWT := func(email string, exp time.Time) string {
		raw, _ := json.Marshal(map[string]any{"email": email, "exp": exp.Unix()})
		return "eyJhbGciOiJub25lIn0." + base64.RawURLEncoding.EncodeToString(raw) + ".sig"
	}
	atBound1 := makeJWT("bound@example.com", time.Now().Add(12*time.Hour))
	atBound2 := makeJWT("bound@example.com", time.Now().Add(48*time.Hour))
	atPool := makeJWT("pool@example.com", time.Now().Add(24*time.Hour))

	accBound := makeCodexAccount("acc-bound", "bound@example.com", "oauth", atBound1, "rt-bound-1", 80, 80)
	accPool := makeCodexAccount("acc-pool", "pool@example.com", "oauth", atPool, "rt-pool-1", 90, 90)
	store := newFakePlatformStore(accBound, accPool)

	localOwnedRT := ""
	localSyncCalled := 0
	var localSyncReturn bool
	mgr := NewManager(Deps{
		Svc:             spi.RuntimeServices{Host: host, Store: store},
		OpenCredentials: openTestCreds,
		SealCredentials: sealTestCreds,
		IsRefreshTokenOwnedByLocal: func(rt string) bool {
			return localOwnedRT != "" && rt == localOwnedRT
		},
		SyncLocalAuthority: func(ctx context.Context) bool {
			localSyncCalled++
			return localSyncReturn
		},
	})
	defer mgr.store.log.Close()

	cfg, err := mgr.store.MutateConfig(host, func(c *Config) error {
		c.WhitelistAccountIDs = []string{"acc-bound", "acc-pool"}
		c.BoundOAuthAccountID = "acc-bound"
		c.ActiveMode = true
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. ActiveMode 下同步：绑定号必须剥离 refresh_token，普通号池账号保留 refresh_token。
	refs, count, err := mgr.syncWhitelistAuthFiles(context.Background(), cfg)
	if err != nil || count != 2 {
		t.Fatalf("syncWhitelistAuthFiles failed: count=%d err=%v", count, err)
	}
	readDisk := func(accountID string) (cliProxyCodexAuthFile, syncedAuthRef) {
		t.Helper()
		for fileName, ref := range refs {
			if ref.AccountID == accountID {
				raw, rErr := os.ReadFile(filepath.Join(authDirForRoot(mgr.store.RootDir()), fileName))
				if rErr != nil {
					t.Fatalf("read %s: %v", fileName, rErr)
				}
				var f cliProxyCodexAuthFile
				if uErr := json.Unmarshal(raw, &f); uErr != nil {
					t.Fatalf("unmarshal %s: %v", fileName, uErr)
				}
				return f, ref
			}
		}
		t.Fatalf("account %s not found in refs", accountID)
		return cliProxyCodexAuthFile{}, syncedAuthRef{}
	}

	boundDisk, boundRef := readDisk("acc-bound")
	if boundDisk.RefreshToken != "" || boundDisk.AccessToken != atBound1 || !boundRef.LocalAuthManaged {
		t.Fatalf("expected bound account stripped refresh_token, got disk=%+v ref=%+v", boundDisk, boundRef)
	}
	poolDisk, poolRef := readDisk("acc-pool")
	if poolDisk.RefreshToken != "rt-pool-1" || poolRef.LocalAuthManaged {
		t.Fatalf("expected normal pool account kept refresh_token, got disk=%+v ref=%+v", poolDisk, poolRef)
	}

	// 2. syncBackRotatedTokens 不应触碰本机托管的绑定号。
	if updated := mgr.syncBackRotatedTokens(context.Background()); updated != 0 {
		t.Fatalf("expected 0 rotated updates for local-managed auth, got %d", updated)
	}

	// 3. 模拟本机官方客户端刷新了绑定号并回写进库：hasStaleLocalManagedAuth 应检测到并单向热推新 access_token（仍无 refresh_token）。
	pl := proto.DecodePayload(accBound)
	pl.TokenUpdatedAt = time.Now().Add(time.Minute).Unix()
	sealed := sealTestCreds(proto.Credentials{AccessToken: atBound2, RefreshToken: "rt-bound-2"})
	plRaw, _ := json.Marshal(pl)
	_, _ = store.ApplyAccountMutation(context.Background(), "acc-bound", spi.AccountMutation{
		CredentialsSealed: &sealed,
		Payload:           plRaw,
	})
	if !mgr.hasStaleLocalManagedAuth(context.Background()) {
		t.Fatal("expected hasStaleLocalManagedAuth=true after store access_token rotated")
	}
	refs, _, err = mgr.syncWhitelistAuthFiles(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	boundDisk, _ = readDisk("acc-bound")
	if boundDisk.AccessToken != atBound2 || boundDisk.RefreshToken != "" {
		t.Fatalf("expected hot-pushed new access_token without refresh_token, got %+v", boundDisk)
	}
	if mgr.hasStaleLocalManagedAuth(context.Background()) {
		t.Fatal("expected hasStaleLocalManagedAuth=false after hot push")
	}
	storedBound, _, _ := store.GetAccount(context.Background(), "acc-bound")
	if openTestCreds(storedBound).RefreshToken != "rt-bound-2" {
		t.Fatalf("expected store to preserve rotated refresh_token, got %q", openTestCreds(storedBound).RefreshToken)
	}

	// 4. 退出 ActiveMode 且本机改为持有 acc-pool：acc-bound 自动恢复 refresh_token，acc-pool 自动剥离 refresh_token。
	cfg, err = mgr.store.MutateConfig(host, func(c *Config) error {
		c.ActiveMode = false
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	localOwnedRT = "rt-pool-1"
	refs, _, err = mgr.syncWhitelistAuthFiles(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	boundDisk, boundRef = readDisk("acc-bound")
	if boundDisk.RefreshToken != "rt-bound-2" || boundRef.LocalAuthManaged {
		t.Fatalf("expected acc-bound restored refresh_token after leaving ActiveMode, got disk=%+v ref=%+v", boundDisk, boundRef)
	}
	poolDisk, poolRef = readDisk("acc-pool")
	if poolDisk.RefreshToken != "" || !poolRef.LocalAuthManaged {
		t.Fatalf("expected local-owned acc-pool stripped refresh_token, got disk=%+v ref=%+v", poolDisk, poolRef)
	}
	if localSyncCalled == 0 {
		t.Fatal("expected SyncLocalAuthority hook to be invoked during sync")
	}
}

type realVaultHost struct {
	spi.HostServices
	dataDir string
	vault   *persistence.SecretVault
}

func (h *realVaultHost) Paths() foundation.AppPaths { return foundation.AppPaths{DataDir: h.dataDir} }
func (h *realVaultHost) SealSecret(plain string) (string, error) {
	if plain == "" || h.vault == nil {
		return plain, nil
	}
	return h.vault.Seal(plain)
}
func (h *realVaultHost) OpenSecret(sealed string) string {
	if sealed == "" || h.vault == nil {
		return sealed
	}
	plain, err := h.vault.Open(sealed)
	if err != nil {
		return ""
	}
	return plain
}
func (h *realVaultHost) HTTPClient() *http.Client { return http.DefaultClient }
func (h *realVaultHost) Logger() *logging.Logger  { return nil }

func TestRevproxySecretsSelfHealOnVaultMismatchAndTooLongMgmtKey(t *testing.T) {
	dirOld := t.TempDir()
	vaultOld, err := persistence.OpenSecretVault(dirOld)
	if err != nil {
		t.Fatalf("OpenSecretVault(old): %v", err)
	}
	staleAPI, err := vaultOld.Seal(generateRandomSecret("sk-motehalo-codex-", 20))
	if err != nil {
		t.Fatalf("Seal stale api: %v", err)
	}
	staleMgmt, err := vaultOld.Seal(generateRandomSecret("motehalo-mgmt-", 20))
	if err != nil {
		t.Fatalf("Seal stale mgmt: %v", err)
	}
	staleClient, err := vaultOld.Seal(generateRandomSecret("sk-motehalo-client-", 24))
	if err != nil {
		t.Fatalf("Seal stale client: %v", err)
	}

	dirNew := t.TempDir()
	vaultNew, err := persistence.OpenSecretVault(dirNew)
	if err != nil {
		t.Fatalf("OpenSecretVault(new): %v", err)
	}
	revDir := filepath.Join(dirNew, "codex_revproxy")
	if err := os.MkdirAll(revDir, 0o700); err != nil {
		t.Fatal(err)
	}
	seedCfg := gateway.DefaultConfig()
	seedCfg.APIKeySealed = staleAPI
	seedCfg.MgmtKeySealed = staleMgmt
	seedCfg.Clients = []gateway.Client{{ID: "tool-stale", Name: "Stale", Enabled: true, Sealed: staleClient}}
	rawSeed, err := json.MarshalIndent(seedCfg, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(revDir, "config.json"), rawSeed, 0o600); err != nil {
		t.Fatal(err)
	}

	hostNew := &realVaultHost{dataDir: dirNew, vault: vaultNew}
	mgr := NewManager(Deps{Svc: spi.RuntimeServices{Host: hostNew}})
	defer mgr.store.log.Close()

	cfg := mgr.store.GetConfig(hostNew)
	apiPlain := openWithHost(hostNew, cfg.APIKeySealed)
	mgmtPlain := openWithHost(hostNew, cfg.MgmtKeySealed)
	if !strings.HasPrefix(apiPlain, "sk-motehalo-codex-") || gateway.IsSealedCiphertext(apiPlain) {
		t.Fatalf("expected healed apiKey plaintext, got %q", apiPlain)
	}
	if !strings.HasPrefix(mgmtPlain, "motehalo-mgmt-") || gateway.IsSealedCiphertext(mgmtPlain) || len(mgmtPlain) > gateway.MaxMgmtKeyBytes {
		t.Fatalf("expected healed mgmtKey <= %d bytes, got len=%d val=%q", gateway.MaxMgmtKeyBytes, len(mgmtPlain), mgmtPlain)
	}
	if keys := mgr.clientKeys(cfg); len(keys) != 0 {
		t.Fatalf("expected undecryptable client key to be skipped, got %+v", keys)
	}

	cfgPath, err := mgr.writeCLIProxyConfigYAML(18317, apiPlain, mgmtPlain, StrategyRoundRobin, "")
	if err != nil {
		t.Fatalf("writeCLIProxyConfigYAML after self-heal failed: %v", err)
	}
	yamlBytes, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(yamlBytes, []byte(gateway.VaultCipherPrefix)) {
		t.Fatalf("cliproxy.config.yaml must never contain sealed ciphertext:\n%s", string(yamlBytes))
	}

	// 验证落盘持久化：重启后应复用到同一对修复后的密钥，而非再次轮换。
	mgr2 := NewManager(Deps{Svc: spi.RuntimeServices{Host: hostNew}})
	defer mgr2.store.log.Close()
	cfg2 := mgr2.store.GetConfig(hostNew)
	if cfg2.APIKeySealed != cfg.APIKeySealed || cfg2.MgmtKeySealed != cfg.MgmtKeySealed {
		t.Fatalf("expected healed secrets to persist across reload")
	}

	// 验证过长（>72 字节）管理密钥也能自动轮换修复。
	tooLongMgmt, err := vaultNew.Seal(strings.Repeat("a", 80))
	if err != nil {
		t.Fatal(err)
	}
	_, err = mgr2.store.MutateConfig(hostNew, func(c *Config) error {
		c.MgmtKeySealed = tooLongMgmt
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	healedLong := openWithHost(hostNew, mgr2.store.GetConfig(hostNew).MgmtKeySealed)
	if healedLong == "" || len(healedLong) > gateway.MaxMgmtKeyBytes {
		t.Fatalf("expected >72-byte mgmtKey to self-heal, got len=%d", len(healedLong))
	}

	// 验证防御性校验：严禁把密文或超长管理密钥写入 YAML。
	if openWithHost(nil, staleMgmt) != "" || openWithHost(hostNew, staleMgmt) != "" {
		t.Fatal("openWithHost must never fall back to raw enc:v1 ciphertext")
	}
	if openWithHost(nil, "sk-plain-test") != "sk-plain-test" {
		t.Fatal("openWithHost should preserve plaintext when host is nil")
	}
	if _, err := mgr2.writeCLIProxyConfigYAML(18317, staleAPI, mgmtPlain, StrategyRoundRobin, ""); err == nil {
		t.Fatal("expected writeCLIProxyConfigYAML to reject sealed apiKey ciphertext")
	}
	if _, err := mgr2.writeCLIProxyConfigYAML(18317, apiPlain, staleMgmt, StrategyRoundRobin, ""); err == nil {
		t.Fatal("expected writeCLIProxyConfigYAML to reject sealed mgmtKey ciphertext")
	}
	if _, err := mgr2.writeCLIProxyConfigYAML(18317, apiPlain, strings.Repeat("x", gateway.MaxMgmtKeyBytes+1), StrategyRoundRobin, ""); err == nil {
		t.Fatal("expected writeCLIProxyConfigYAML to reject >72-byte mgmtKey")
	}
}

func TestPoolAccountsCarryDegradeTags(t *testing.T) {
	acc1 := makeCodexAccount("a1", "degraded@example.com", "oauth", "at-1", "rt-1", 95, 90)
	acc1.Tags = []string{"降智", "主力"}
	acc2 := makeCodexAccount("a2", "clean@example.com", "oauth", "at-2", "rt-2", 80, 85)
	mgr := NewManager(Deps{
		Svc: spi.RuntimeServices{
			Host:  &fakeHost{dataDir: t.TempDir()},
			Store: newFakePlatformStore(acc1, acc2),
		},
		OpenCredentials: openTestCreds,
	})
	defer mgr.store.log.Close()

	snap := mgr.StatusSnapshot(context.Background())
	raw, err := json.Marshal(snap.PoolAccounts)
	if err != nil {
		t.Fatalf("marshal PoolAccounts failed: %v", err)
	}
	var items []map[string]any
	if err := json.Unmarshal(raw, &items); err != nil {
		t.Fatalf("unmarshal PoolAccounts failed: %v", err)
	}
	byID := make(map[string]map[string]any, len(items))
	for _, item := range items {
		byID[item["accountId"].(string)] = item
	}
	tags, ok := byID["a1"]["tags"].([]any)
	if !ok || len(tags) != 2 || tags[0] != "降智" || tags[1] != "主力" {
		t.Fatalf("expected a1 tags [降智 主力], got %#v", byID["a1"]["tags"])
	}
	if _, hasTags := byID["a2"]["tags"]; hasTags {
		t.Fatalf("expected empty tags omitted for a2, got %#v", byID["a2"]["tags"])
	}
}
