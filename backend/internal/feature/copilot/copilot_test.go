package copilot

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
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

func newTestRuntime(t *testing.T, srvURL string) (*Plugin, *airuntime.Runtime) {
	t.Helper()
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatalf("OpenSecretVault failed: %v", err)
	}
	plug := New()
	plug.APIBaseURL = srvURL
	plug.OAuthBaseURL = srvURL
	rt, err := airuntime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatalf("NewRuntimeWithHome failed: %v", err)
	}
	t.Cleanup(func() { rt.Close() })
	return plug, rt
}

func TestCopilotDeviceOAuthRefreshAndCockpitRoundtrip(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login/device/code":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"device_code": "dev_123", "user_code": "ABCD-1234",
				"verification_uri": "https://github.com/login/device",
				"expires_in": 300, "interval": 1,
			})
		case "/login/oauth/access_token":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "gho_test_token_999", "token_type": "bearer", "scope": "read:user user:email",
			})
		case "/user":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": 42, "login": "octocat", "name": "The Octocat", "email": "octocat@github.com",
			})
		case "/copilot_internal/v2/token":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"token": "tid=1;cq=2000;tq=50:sig", "sku": "copilot_individual_pro",
				"chat_enabled": true, "expires_at": time.Now().Add(time.Hour).Unix(),
			})
		case "/copilot_internal/user":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"copilot_plan":     "individual_pro",
				"quota_reset_date": "2027-01-01",
				"quota_snapshots": map[string]any{
					"premium_interactions": map[string]any{"entitlement": 300, "remaining": 240, "percent_remaining": 80.0},
					"chat":                 map[string]any{"unlimited": true},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	plug, rt := newTestRuntime(t, srv.URL)
	view, err := plug.StartOAuth(context.Background(), spi.StartOAuthReq{Platform: PlatformID})
	if err != nil {
		t.Fatalf("StartOAuth failed: %v", err)
	}
	if view.Mode != "device" || view.UserCode != "ABCD-1234" {
		t.Fatalf("unexpected oauth view: %+v", view)
	}

	deadline := time.Now().Add(5 * time.Second)
	var accs []spi.StoredAccount
	for time.Now().Before(deadline) {
		accs, _ = rt.Repo.ListAccounts(context.Background(), PlatformID)
		if len(accs) == 1 {
			break
		}
		time.Sleep(80 * time.Millisecond)
	}
	if len(accs) != 1 {
		t.Fatalf("expected 1 stored account after device flow, got %d", len(accs))
	}

	proj := plug.ProjectAccount(accs[0], time.Now().UnixMilli())
	if proj.PlanLabel != "PRO" || proj.RemainingPct == nil || *proj.RemainingPct != 80 {
		t.Fatalf("unexpected projection: %+v", proj)
	}

	// Verify RefreshAccount
	mut, err := plug.RefreshAccount(context.Background(), accs[0], true)
	if err != nil || len(mut.Quota) == 0 {
		t.Fatalf("RefreshAccount failed: err=%v", err)
	}

	// Verify Cockpit Export -> Claim roundtrip
	rawCreds, _ := json.Marshal(plug.openCredentials(accs[0]))
	exported, ok := plug.ExportCockpitItem(accs[0], rawCreds)
	if !ok || exported["github_login"] != "octocat" {
		t.Fatalf("unexpected cockpit export: ok=%v %+v", ok, exported)
	}
	claimed, okClaim, err := plug.ClaimImportItem(exported, "github_copilot")
	if err != nil || !okClaim || claimed.DisplayName != "octocat" {
		t.Fatalf("ClaimImportItem failed: ok=%v err=%v cmd=%+v", okClaim, err, claimed)
	}

	// Verify taskbar formatting
	tb := plug.FormatTaskbarQuota(contract.TaskbarAIPlatformQuota{Platform: PlatformID}, accs[0], proj, time.Now().UnixMilli())
	if tb.PrimaryText != "80%" || tb.PrimaryPct != 80 {
		t.Fatalf("unexpected taskbar quota: %+v", tb)
	}
}

func TestCopilotSwitchAndImportLocalRoundtrip(t *testing.T) {
	if !platform.SupportsDPAPI() {
		t.Skip("DPAPI only available on Windows")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/user":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 7, "login": "devuser", "email": "dev@example.com"})
		case "/copilot_internal/v2/token":
			_ = json.NewEncoder(w).Encode(map[string]any{"token": "tid=1:sig", "sku": "pro", "chat_enabled": true})
		case "/copilot_internal/user":
			_ = json.NewEncoder(w).Encode(map[string]any{"copilot_plan": "pro"})
		}
	}))
	defer srv.Close()

	plug, rt := newTestRuntime(t, srv.URL)
	root := plug.dataRoot()
	if err := os.MkdirAll(filepath.Join(root, "User", "globalStorage"), 0o755); err != nil {
		t.Fatal(err)
	}
	rawKey := []byte("0123456789abcdef0123456789abcdef")
	dpapiBlob, err := platform.DPAPIProtect(rawKey)
	if err != nil {
		t.Fatal(err)
	}
	lsRaw, _ := json.Marshal(map[string]any{
		"os_crypt": map[string]any{"encrypted_key": base64.StdEncoding.EncodeToString(append([]byte("DPAPI"), dpapiBlob...))},
	})
	if err = os.WriteFile(filepath.Join(root, "Local State"), lsRaw, 0o600); err != nil {
		t.Fatal(err)
	}

	acc, _, err := rt.Repo.UpsertAccount(context.Background(), spi.UpsertAccountCmd{
		ID: "ghcp_devuser", Platform: PlatformID, Identity: "dev@example.com", DisplayName: "devuser",
		Payload:           hostenv.MustMarshalJSON(Payload{GitHubLogin: "devuser", GitHubID: 7, GitHubEmail: "dev@example.com"}),
		CredentialsSealed: plug.sealCredentials(Credentials{GitHubAccessToken: "gho_live_switch_token"}),
	})
	if err != nil {
		t.Fatal(err)
	}

	res, err := plug.SwitchAccount(context.Background(), acc, spi.SwitchOptions{})
	if err != nil {
		t.Fatalf("SwitchAccount failed: %v", err)
	}
	if !strings.Contains(res.WrittenTarget, "state.vscdb") {
		t.Fatalf("unexpected written target: %+v", res)
	}
	imported, err := plug.ImportLocal(context.Background(), "")
	if err != nil || len(imported) != 1 || imported[0].DisplayName != "devuser" {
		t.Fatalf("ImportLocal failed: err=%v imported=%+v", err, imported)
	}
}

func TestCopilotRefreshErrorPathsAndEmailFallback(t *testing.T) {
	var tokenStatus int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/user":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 99, "login": "private-user", "email": ""})
		case "/user/emails":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"email": "sec@example.com", "primary": false, "verified": true},
				{"email": "primary@example.com", "primary": true, "verified": true},
			})
		case "/copilot_internal/v2/token":
			if tokenStatus != 0 {
				w.WriteHeader(tokenStatus)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"token": "tid=2:sig", "sku": "free_limited_copilot",
				"limited_user_quotas": map[string]any{"chat": 20, "completions": 400},
			})
		case "/copilot_internal/user":
			w.WriteHeader(http.StatusNotFound)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	plug, rt := newTestRuntime(t, srv.URL)
	ctx := context.Background()
	acc, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "ghcp_err_1", Platform: PlatformID, Identity: "private-user",
		CredentialsSealed: plug.sealCredentials(Credentials{GitHubAccessToken: "gho_tok"}),
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Primary verified email fallback from /user/emails
	_, email, err := plug.fetchGitHubProfile(ctx, "gho_tok")
	if err != nil || email != "primary@example.com" {
		t.Fatalf("expected primary@example.com fallback, got %q err=%v", email, err)
	}

	// 2. HTTP 401 -> RequiresReauth=true
	tokenStatus = http.StatusUnauthorized
	mut401, err := plug.RefreshAccount(ctx, acc, true)
	if err == nil || mut401.RequiresReauth == nil || !*mut401.RequiresReauth {
		t.Fatalf("expected 401 RequiresReauth=true, mut=%+v err=%v", mut401, err)
	}

	// 3. HTTP 403 -> non-reauth QuotaError
	tokenStatus = http.StatusForbidden
	mut403, err := plug.RefreshAccount(ctx, acc, true)
	if err == nil || (mut403.RequiresReauth != nil && *mut403.RequiresReauth) || mut403.QuotaError == nil {
		t.Fatalf("expected 403 non-reauth QuotaError, mut=%+v err=%v", mut403, err)
	}

	// 4. HTTP 429 -> non-reauth rate limit error
	tokenStatus = http.StatusTooManyRequests
	mut429, err := plug.RefreshAccount(ctx, acc, true)
	if err == nil || (mut429.RequiresReauth != nil && *mut429.RequiresReauth) {
		t.Fatalf("expected 429 non-reauth error, mut=%+v err=%v", mut429, err)
	}
}

func TestCopilotSharedStorageAndScopeAwareSessionMerge(t *testing.T) {
	if got := resolveSharedStorageDBPath(`C:\Users\demo`, `C:\Users\demo\AppData\Roaming\Code`, true); !strings.HasSuffix(filepath.ToSlash(got), "/.vscode-shared/sharedStorage/state.vscdb") {
		t.Fatalf("unexpected Code shared storage path: %q", got)
	}
	if got := resolveSharedStorageDBPath(`C:\Users\demo`, `C:\Users\demo\AppData\Roaming\Code - Insiders`, true); !strings.HasSuffix(filepath.ToSlash(got), "/.vscode-shared-insiders/sharedStorage/state.vscdb") {
		t.Fatalf("unexpected Insiders shared storage path: %q", got)
	}

	// 验证同账号其它 scope（如 gist）不被 Copilot 切号误删，仅替换 Copilot scope 会话。
	var gistSess, oldCopilotSess, newCopilotSess vscodeGitHubSession
	gistSess.ID = "gist-1"
	gistSess.AccessToken = "gho_gist_keep"
	gistSess.Account.Label = "devuser"
	gistSess.Account.ID = "7"
	gistSess.Scopes = []string{"gist"}

	oldCopilotSess.ID = "cop-old"
	oldCopilotSess.AccessToken = "gho_old_copilot"
	oldCopilotSess.Account.Label = "devuser"
	oldCopilotSess.Account.ID = "7"
	oldCopilotSess.Scopes = []string{"workflow", "read:user", "user:email", "repo"}

	newCopilotSess.ID = "cop-new"
	newCopilotSess.AccessToken = "gho_new_copilot"
	newCopilotSess.Account.Label = "devuser"
	newCopilotSess.Account.ID = "7"
	newCopilotSess.Scopes = []string{"read:user", "repo", "user:email", "workflow"}

	merged := mergeCopilotSessions([]vscodeGitHubSession{gistSess, oldCopilotSess}, newCopilotSess, "devuser", "7")
	if len(merged) != 2 || merged[0].AccessToken != "gho_new_copilot" || merged[1].AccessToken != "gho_gist_keep" {
		t.Fatalf("expected gist session preserved and copilot session replaced, got %+v", merged)
	}

	if !platform.SupportsDPAPI() {
		return
	}
	plug, rt := newTestRuntime(t, "http://127.0.0.1:1")
	root := plug.dataRoot()
	if err := os.MkdirAll(filepath.Join(root, "User", "globalStorage"), 0o755); err != nil {
		t.Fatal(err)
	}
	rawKey := []byte("0123456789abcdef0123456789abcdef")
	dpapiBlob, err := platform.DPAPIProtect(rawKey)
	if err != nil {
		t.Fatal(err)
	}
	lsRaw, _ := json.Marshal(map[string]any{
		"os_crypt": map[string]any{"encrypted_key": base64.StdEncoding.EncodeToString(append([]byte("DPAPI"), dpapiBlob...))},
	})
	if err = os.WriteFile(filepath.Join(root, "Local State"), lsRaw, 0o600); err != nil {
		t.Fatal(err)
	}

	acc, _, err := rt.Repo.UpsertAccount(context.Background(), spi.UpsertAccountCmd{
		ID: "ghcp_shared_test", Platform: PlatformID, Identity: "dev@example.com", DisplayName: "devuser",
		Payload:           hostenv.MustMarshalJSON(Payload{GitHubLogin: "devuser", GitHubID: 7, GitHubEmail: "dev@example.com"}),
		CredentialsSealed: plug.sealCredentials(Credentials{GitHubAccessToken: "gho_shared_sync_tok"}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = plug.SwitchAccount(context.Background(), acc, spi.SwitchOptions{}); err != nil {
		t.Fatalf("SwitchAccount failed: %v", err)
	}
	sharedDB := resolveSharedStorageDBPath(plug.svc.Host.HomeDir(), root, true)
	gotLogin, ok, err := hostenv.ReadVSCodeItem(sharedDB, vscodeCopilotCurrentKey)
	if err != nil || !ok || gotLogin != "devuser" {
		t.Fatalf("expected sharedStorage state.vscdb updated on Windows, got=%q ok=%v err=%v", gotLogin, ok, err)
	}
}
