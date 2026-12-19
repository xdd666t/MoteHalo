package zcode

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	airuntime "motehalo/backend/internal/ai/runtime"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/persistence"
	"motehalo/backend/internal/core/platform"
)

func setupZCodeTest(t *testing.T) (*airuntime.Runtime, *Plugin, string) {
	t.Helper()
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatalf("OpenSecretVault: %v", err)
	}
	plug := New()
	rt, err := airuntime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatalf("NewRuntimeWithHome: %v", err)
	}
	t.Cleanup(func() { rt.Close() })
	return rt, plug, dir
}

func TestZCodeCryptoV1AndV2Roundtrip(t *testing.T) {
	home := t.TempDir()
	enc, err := encryptCredentialV1("hello-zcode-secret", home)
	if err != nil {
		t.Fatalf("encrypt v1: %v", err)
	}
	if !strings.HasPrefix(enc, credentialPrefix) {
		t.Fatalf("expected enc:v1 prefix, got %s", enc)
	}
	dec, err := decryptCredentialValue(enc, filepath.Join(home, ".zcode", "v2", "credentials.json"), home, nil, nil)
	if err != nil || dec != "hello-zcode-secret" {
		t.Fatalf("decrypt v1 got (%q, %v)", dec, err)
	}

	// Test enc:v2:os with MemoryCredentialStore
	credsPath := filepath.Join(home, ".zcode", "v2", "credentials.json")
	rawKey := sha256.Sum256([]byte("test-os-key-material-32-bytes-ok"))
	accountHash, err := zcodeKeyringAccount(credsPath)
	if err != nil {
		t.Fatalf("zcodeKeyringAccount: %v", err)
	}
	mem := hostenv.NewMemoryCredentialStore()
	_ = mem.Write(platform.CredentialSpec{
		Service:       credentialKeyringService,
		Account:       accountHash,
		WindowsTarget: accountHash + "." + credentialKeyringService,
	}, []byte(base64.RawURLEncoding.EncodeToString(rawKey[:])))
	keyFP := sha256.Sum256(rawKey[:])
	payload, err := encryptPayloadGCM("v2-secret-value", rawKey)
	if err != nil {
		t.Fatalf("encryptPayloadGCM: %v", err)
	}
	v2Cipher := credentialV2Prefix + "os:" + hex.EncodeToString(keyFP[:])[:24] + ":" + payload
	gotV2, err := decryptCredentialValue(v2Cipher, credsPath, home, mem, map[string][32]byte{})
	if err != nil || gotV2 != "v2-secret-value" {
		t.Fatalf("decrypt v2:os got (%q, %v)", gotV2, err)
	}
}

func TestZCodeOAuthSwitchQuotaAndInstance(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/v1/oauth/token":
			var req map[string]string
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req["provider"] == PartitionZai {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code": 0,
					"data": map[string]any{
						"token": "jwt.zai.token",
						"zai":   map[string]any{"access_token": "zai-oauth-at", "refresh_token": "zai-rt"},
					},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"token":    "jwt.bm.token",
					"bigmodel": map[string]any{"access_token": "bm-at", "refresh_token": "bm-rt"},
				},
			})
		case r.URL.Path == "/api/auth/z/login":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{"access_token": "zai-biz-at"},
			})
		case r.URL.Path == "/api/oauth/userinfo":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "u-zai-1", "email": "zai@example.com", "name": "Zai User",
			})
		case r.URL.Path == "/api/biz/customer/getCustomerInfo":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{"customerId": "u-bm-1", "email": "bm@example.com", "customerName": "BM User"},
			})
		case r.URL.Path == "/api/v1/zcode-plan/billing/balance":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"plans": []any{map[string]any{"name": "Pro Plan", "status": "active"}},
					"balances": []any{
						map[string]any{"entitlement_id": "b1", "show_name": "Monthly", "total_units": 1000, "used_units": 250, "remaining_units": 750, "period_end": 1893456000},
					},
				},
			})
		case r.URL.Path == "/api/v1/mcp/usage":
			if r.Header.Get("Bigmodel-Organization") != "org-1" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"level":           "Team Pro",
					"next_refresh_at": 1893456000,
					"total_usage":     map[string]any{"limit": 500, "used": 100, "remaining": 400},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	rt, plug, dir := setupZCodeTest(t)
	plug.ZCodeBaseURL = srv.URL
	plug.ZaiChatBaseURL = srv.URL
	plug.ZaiAPIBaseURL = srv.URL
	plug.BigModelBaseURL = srv.URL
	plug.BigModelOpenURL = srv.URL

	ctx := context.Background()
	sess, err := plug.StartOAuth(ctx, spi.StartOAuthReq{Extra: json.RawMessage(`{"provider":"zai"}`)})
	if err != nil {
		t.Fatalf("StartOAuth: %v", err)
	}
	if !strings.Contains(sess.AuthURL, "client_P8X5CMWmlaRO9gyO-KSqtg") {
		t.Fatalf("unexpected authorize URL: %s", sess.AuthURL)
	}
	if err := plug.SubmitOAuthCallback(ctx, sess.LoginID, "zcode://oauth/callback?code=abc123"); err != nil {
		t.Fatalf("SubmitOAuthCallback: %v", err)
	}
	accs, err := rt.Repo.ListAccounts(ctx, PlatformID)
	if err != nil || len(accs) != 1 || accs[0].PartitionKey != PartitionZai {
		t.Fatalf("expected 1 zai account, got (%+v, %v)", accs, err)
	}
	q := decodeQuota(accs[0])
	if q == nil || !q.HasUsage || q.RemainingPercent != 75 || q.Plan != "Pro Plan" {
		t.Fatalf("unexpected quota: %+v", q)
	}

	// Switch writes encrypted credentials.json + setting.json, then ImportLocal reads it back.
	res, err := plug.SwitchAccount(ctx, accs[0], spi.SwitchOptions{})
	if err != nil || !strings.Contains(res.WrittenTarget, "AES-256-GCM") {
		t.Fatalf("SwitchAccount: (%+v, %v)", res, err)
	}
	imported, err := plug.ImportLocal(ctx, "")
	if err != nil || len(imported) != 1 || imported[0].PartitionKey != PartitionZai {
		t.Fatalf("ImportLocal: (%+v, %v)", imported, err)
	}

	// API Key add + switch writes config.json + setting.json
	akID, err := plug.AddAPIKey(ctx, "sk-zhipu-test-9876", PartitionBigModel, "My BM Key")
	if err != nil || akID == "" {
		t.Fatalf("AddAPIKey: (%q, %v)", akID, err)
	}
	akAcc, ok, err := rt.Repo.GetAccount(ctx, PlatformID, akID)
	if err != nil || !ok {
		t.Fatalf("API key account missing: (%v, %v)", ok, err)
	}
	if _, err := plug.SwitchAccount(ctx, akAcc, spi.SwitchOptions{}); err != nil {
		t.Fatalf("Switch API Key: %v", err)
	}
	cfgBytes, err := os.ReadFile(filepath.Join(dir, ".zcode", "v2", "config.json"))
	if err != nil || !strings.Contains(string(cfgBytes), "sk-zhipu-test-9876") {
		t.Fatalf("expected apiKey in config.json, got err=%v", err)
	}

	// Team quota check
	teamQ, err := plug.fetchQuota(ctx, Payload{
		Provider: PartitionBigModel,
		AuthMode: AuthModeOAuth,
		TeamPlan: &TeamPlan{OrganizationID: "org-1", ProjectID: "proj-1"},
	}, Credentials{AccessToken: "bm-at", ZCodeJWTToken: "jwt.bm.token"})
	if err != nil || !teamQ.IsTeam || teamQ.RemainingPercent != 80 {
		t.Fatalf("team quota got (%+v, %v)", teamQ, err)
	}

	// PrepareInstanceLaunch isolates data & electron dirs
	fakeExe := filepath.Join(dir, "ZCode.exe")
	_ = os.WriteFile(fakeExe, []byte("exe"), 0o600)
	instDir := filepath.Join(dir, "inst-zcode")
	spec, err := plug.PrepareInstanceLaunch(ctx, spi.InstanceLaunchPrepReq{
		Instance:     spi.ManagedInstance{Name: "Work", ProfileDir: instDir},
		BoundAccount: &accs[0],
		CustomPaths:  map[string]string{PlatformID: fakeExe},
	})
	if err != nil {
		t.Fatalf("PrepareInstanceLaunch: %v", err)
	}
	wantEnv := "ZCODE_DATA_BASE_DIR=" + filepath.Join(instDir, "data")
	foundEnv := false
	for _, e := range spec.ExtraEnv {
		if e == wantEnv {
			foundEnv = true
			break
		}
	}
	if !foundEnv {
		t.Fatalf("expected %q in ExtraEnv: %+v", wantEnv, spec.ExtraEnv)
	}
	if !plug.IsInstanceLocalStateReady(instDir) {
		t.Fatalf("expected instance credentials ready")
	}

	// Cockpit export -> claim roundtrip
	exp, ok := plug.ExportCockpitItem(accs[0], json.RawMessage(`{"accessToken":"zai-biz-at","zcodeJwtToken":"jwt.zai.token"}`))
	if !ok {
		t.Fatalf("ExportCockpitItem failed")
	}
	claimedCmd, claimed, err := plug.ClaimImportItem(exp, "zcode")
	if err != nil || !claimed || claimedCmd.PartitionKey != PartitionZai {
		t.Fatalf("ClaimImportItem got (%+v, %v, %v)", claimedCmd, claimed, err)
	}
}

type mockOAuthWebViewHost struct {
	mu      sync.Mutex
	opened  []contract.OAuthWebViewRequest
	closed  []string
	onOpen  func(req contract.OAuthWebViewRequest) error
}

func (m *mockOAuthWebViewHost) OpenOAuthWindow(req contract.OAuthWebViewRequest) error {
	m.mu.Lock()
	m.opened = append(m.opened, req)
	fn := m.onOpen
	m.mu.Unlock()
	if fn != nil {
		return fn(req)
	}
	return nil
}

func (m *mockOAuthWebViewHost) CloseOAuthWindow(loginID string) {
	m.mu.Lock()
	m.closed = append(m.closed, loginID)
	m.mu.Unlock()
}

func TestZCodeBuiltinOAuthWebViewAutoInterceptAndCancel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/oauth/token":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"token":    "jwt.bm.webview",
					"bigmodel": map[string]any{"access_token": "bm-wv-at", "refresh_token": "bm-wv-rt"},
				},
			})
		case "/api/biz/customer/getCustomerInfo":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{"customerId": "u-bm-wv", "email": "wv@example.com", "customerName": "WebView User"},
			})
		case "/api/v1/zcode-plan/billing/balance":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"plans":    []any{map[string]any{"name": "Pro Plan", "status": "active"}},
					"balances": []any{map[string]any{"entitlement_id": "b1", "show_name": "Monthly", "total_units": 100, "used_units": 20, "remaining_units": 80}},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	rt, plug, _ := setupZCodeTest(t)
	plug.ZCodeBaseURL = srv.URL
	plug.ZaiChatBaseURL = srv.URL
	plug.ZaiAPIBaseURL = srv.URL
	plug.BigModelBaseURL = srv.URL
	plug.BigModelOpenURL = srv.URL

	doneCh := make(chan struct{}, 1)
	mockHost := &mockOAuthWebViewHost{
		onOpen: func(req contract.OAuthWebViewRequest) error {
			u, _ := url.Parse(req.AuthURL)
			state := u.Query().Get("state")
			go func() {
				req.OnCallbackIntercept("zcode://oauth/callback?code=wv-code-1&state=" + state)
				doneCh <- struct{}{}
			}()
			return nil
		},
	}
	rt.SetOAuthWebViewHost(mockHost)

	ctx := context.Background()
	view, err := plug.StartOAuth(ctx, spi.StartOAuthReq{Extra: json.RawMessage(`{"provider":"bigmodel"}`)})
	if err != nil {
		t.Fatalf("StartOAuth builtin: %v", err)
	}
	if !view.BuiltinWindow || view.Mode != "webview" {
		t.Fatalf("expected builtin webview session, got %+v", view)
	}
	select {
	case <-doneCh:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for callback intercept")
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if snap := rt.OAuth.Snapshot(); snap != nil && snap.Status == "completed" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	snap := rt.OAuth.Snapshot()
	if snap == nil || snap.Status != "completed" {
		t.Fatalf("expected completed OAuth session, got %+v", snap)
	}
	accs, err := rt.Repo.ListAccounts(ctx, PlatformID)
	if err != nil || len(accs) != 1 || accs[0].Identity != "wv@example.com" {
		t.Fatalf("expected auto-intercepted account, got (%+v, %v)", accs, err)
	}
	mockHost.mu.Lock()
	if len(mockHost.opened) != 1 || !mockHost.opened[0].Incognito || len(mockHost.opened[0].CallbackSchemes) != 1 || mockHost.opened[0].CallbackSchemes[0] != "zcode" {
		t.Fatalf("unexpected open request: %+v", mockHost.opened)
	}
	closedCount := len(mockHost.closed)
	mockHost.mu.Unlock()
	if closedCount == 0 {
		t.Fatalf("expected CloseOAuthWindow to be invoked after completion")
	}

	// Early window close transitions pending session to cancelled
	closedDone := make(chan struct{}, 1)
	mockHost.mu.Lock()
	mockHost.onOpen = func(req contract.OAuthWebViewRequest) error {
		go func() {
			req.OnClosed()
			closedDone <- struct{}{}
		}()
		return nil
	}
	mockHost.mu.Unlock()

	if _, err := plug.StartOAuth(ctx, spi.StartOAuthReq{Extra: json.RawMessage(`{"provider":"zai"}`)}); err != nil {
		t.Fatalf("StartOAuth cancel case: %v", err)
	}
	<-closedDone
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if s := rt.OAuth.Snapshot(); s != nil && s.Status == "cancelled" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if s := rt.OAuth.Snapshot(); s == nil || s.Status != "cancelled" {
		t.Fatalf("expected cancelled OAuth session on early close, got %+v", s)
	}

	// Opting out of builtin window falls back to manual callback mode without opening window
	mockHost.mu.Lock()
	openedBefore := len(mockHost.opened)
	mockHost.onOpen = nil
	mockHost.mu.Unlock()
	extView, err := plug.StartOAuth(ctx, spi.StartOAuthReq{Extra: json.RawMessage(`{"provider":"zai","useBuiltinWindow":false}`)})
	if err != nil {
		t.Fatalf("StartOAuth external fallback: %v", err)
	}
	if extView.BuiltinWindow || extView.Mode != "callback" {
		t.Fatalf("expected manual callback fallback, got %+v", extView)
	}
	mockHost.mu.Lock()
	openedAfter := len(mockHost.opened)
	mockHost.mu.Unlock()
	if openedAfter != openedBefore {
		t.Fatalf("expected builtin window not opened when useBuiltinWindow=false")
	}
}

func TestZCodeCryptoV2EnvAndRefreshErrorPaths(t *testing.T) {
	home := t.TempDir()
	credsPath := filepath.Join(home, ".zcode", "v2", "credentials.json")
	secretText := "env-master-key-material-32-bytes-long-secret"
	envKey := sha256.Sum256([]byte(secretText))
	t.Setenv("ZCODE_CREDENTIAL_SECRET", secretText)
	fp := sha256.Sum256(envKey[:])
	payload, err := encryptPayloadGCM("v2-env-secret", envKey)
	if err != nil {
		t.Fatalf("encryptPayloadGCM: %v", err)
	}
	cipherText := credentialV2Prefix + "env:" + hex.EncodeToString(fp[:])[:24] + ":" + payload
	plain, err := decryptCredentialValue(cipherText, credsPath, home, nil, map[string][32]byte{})
	if err != nil || plain != "v2-env-secret" {
		t.Fatalf("decrypt enc:v2:env failed: got %q err=%v", plain, err)
	}

	// HTTP 401 -> RequiresReauth=true, HTTP 429 -> non-reauth rate-limit
	var status int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
	}))
	defer srv.Close()
	rt, plug, _ := setupZCodeTest(t)
	plug.ZCodeBaseURL = srv.URL
	plug.ZaiAPIBaseURL = srv.URL
	plug.BigModelBaseURL = srv.URL
	plug.BigModelOpenURL = srv.URL

	ctx := context.Background()
	acc, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "zc_err_1", Platform: PlatformID, PartitionKey: PartitionZai, Identity: "err@zai.test",
		CredentialsSealed: plug.sealCredentials(Credentials{AccessToken: "at", ZCodeJWTToken: "jwt"}),
		Payload:           hostenv.MustMarshalJSON(Payload{Provider: PartitionZai, AuthMode: AuthModeOAuth}),
	})
	if err != nil {
		t.Fatal(err)
	}

	status = http.StatusUnauthorized
	mut401, err := plug.RefreshAccount(ctx, acc, true)
	if err == nil || mut401.RequiresReauth == nil || !*mut401.RequiresReauth {
		t.Fatalf("expected 401 RequiresReauth=true, mut=%+v err=%v", mut401, err)
	}
	status = http.StatusTooManyRequests
	mut429, err := plug.RefreshAccount(ctx, acc, true)
	if err == nil || (mut429.RequiresReauth != nil && *mut429.RequiresReauth) {
		t.Fatalf("expected 429 non-reauth error, mut=%+v err=%v", mut429, err)
	}
}
