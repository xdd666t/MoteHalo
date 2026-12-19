package zed

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"testing"
	"time"

	airuntime "motehalo/backend/internal/ai/runtime"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/persistence"
)

func newTestRuntime(t *testing.T, serverURL string) (*Plugin, *airuntime.Runtime) {
	t.Helper()
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatalf("open vault: %v", err)
	}
	plug := New()
	plug.SignInBaseURL = serverURL
	plug.CloudBaseURL = serverURL
	rt, err := airuntime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatalf("new runtime: %v", err)
	}
	t.Cleanup(func() {
		plug.ClearPendingOAuth()
		rt.Close()
	})
	return plug, rt
}

func TestZedOAuthRSADecryptSwitchImportAndCockpitRoundtrip(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/client/users/me" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "42 zed_secret_tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"user": map[string]any{
				"id":           42,
				"github_login": "octo-zed",
				"name":         "Octo Zed",
			},
			"plan": map[string]any{
				"plan_v3":              "zed_pro",
				"has_overdue_invoices": false,
				"subscription_period": map[string]any{
					"started_at": "2026-04-01T00:00:00Z",
					"ended_at":   "2026-05-01T00:00:00Z",
				},
				"usage": map[string]any{
					"edit_predictions": map[string]any{
						"used":  250,
						"limit": map[string]any{"limited": 1000},
					},
				},
			},
			"current_usage": map[string]any{
				"token_spend": map[string]any{
					"used":      400,
					"limit":     2000,
					"remaining": 1600,
				},
			},
		})
	}))
	defer srv.Close()

	plug, rt := newTestRuntime(t, srv.URL)
	view, err := plug.StartOAuth(context.Background(), spi.StartOAuthReq{})
	if err != nil {
		t.Fatalf("StartOAuth: %v", err)
	}
	u, err := url.Parse(view.AuthURL)
	if err != nil {
		t.Fatalf("parse AuthURL: %v", err)
	}
	pubDER, err := base64.RawURLEncoding.DecodeString(u.Query().Get("native_app_public_key"))
	if err != nil {
		t.Fatalf("decode pubkey: %v", err)
	}
	pub, err := x509.ParsePKCS1PublicKey(pubDER)
	if err != nil {
		t.Fatalf("parse pkcs1 pubkey: %v", err)
	}
	enc, err := rsa.EncryptOAEP(sha256.New(), rand.Reader, pub, []byte("zed_secret_tok"), nil)
	if err != nil {
		t.Fatalf("encrypt oaep: %v", err)
	}
	cbURL := fmt.Sprintf("http://127.0.0.1:%s/?user_id=42&access_token=%s",
		u.Query().Get("native_app_port"),
		base64.RawURLEncoding.EncodeToString(enc),
	)
	resp, err := http.Get(cbURL)
	if err != nil {
		t.Fatalf("loopback callback: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("callback status = %d", resp.StatusCode)
	}

	accs, err := rt.Repo.ListAccounts(context.Background(), PlatformID)
	if err != nil || len(accs) != 1 {
		t.Fatalf("expected 1 stored account, err=%v len=%d", err, len(accs))
	}
	acc := accs[0]
	proj := plug.ProjectAccount(acc, time.Now().UnixMilli())
	if proj.PlanLabel != "PRO" || proj.RemainingPct == nil || *proj.RemainingPct != 75 {
		t.Fatalf("unexpected projection: %+v", proj)
	}

	if _, err = plug.SwitchAccount(context.Background(), acc, spi.SwitchOptions{}); err != nil {
		t.Fatalf("SwitchAccount: %v", err)
	}
	imported, err := plug.ImportLocal(context.Background(), "")
	if err != nil || len(imported) != 1 || imported[0].Identity != "octo-zed" {
		t.Fatalf("ImportLocal: err=%v imported=%+v", err, imported)
	}

	rawCreds, _ := json.Marshal(plug.openCredentials(acc))
	exported, okExp := plug.ExportCockpitItem(acc, rawCreds)
	if !okExp || exported["access_token"] != "zed_secret_tok" {
		t.Fatalf("ExportCockpitItem: ok=%v %+v", okExp, exported)
	}
	claimed, okClaim, err := plug.ClaimImportItem(exported, "zed")
	if err != nil || !okClaim || claimed.Identity != "octo-zed" {
		t.Fatalf("ClaimImportItem: ok=%v err=%v", okClaim, err)
	}
}

func TestZedRefresh401429MissingCredsAndPKCS1v15Fallback(t *testing.T) {
	statusCode := http.StatusUnauthorized
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(statusCode)
	}))
	defer srv.Close()

	plug, rt := newTestRuntime(t, srv.URL)
	ctx := context.Background()

	// 1. Missing creds returns clean reauth mutation with QuotaError + TouchedRefreshed=true
	emptyAcc, _, _ := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "zed_empty", Platform: PlatformID, Identity: "empty-zed",
	})
	mutEmpty, err := plug.RefreshAccount(ctx, emptyAcc, true)
	if err != nil || mutEmpty.RequiresReauth == nil || !*mutEmpty.RequiresReauth || mutEmpty.QuotaError == nil || !mutEmpty.TouchedRefreshed {
		t.Fatalf("expected missing creds to return reauth mutation, mut=%+v err=%v", mutEmpty, err)
	}

	// 2. HTTP 401 returns clean reauth mutation with QuotaError + TouchedRefreshed=true
	acc, _, _ := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "zed_401", Platform: PlatformID, Identity: "zed401",
		CredentialsSealed: plug.sealCredentials(Credentials{UserID: "42", AccessToken: "expired_tok"}),
	})
	mut401, err := plug.RefreshAccount(ctx, acc, true)
	if err != nil || mut401.RequiresReauth == nil || !*mut401.RequiresReauth || mut401.QuotaError == nil {
		t.Fatalf("expected 401 reauth mutation, mut=%+v err=%v", mut401, err)
	}

	// 3. HTTP 429 returns non-reauth QuotaError
	statusCode = http.StatusTooManyRequests
	mut429, err := plug.RefreshAccount(ctx, acc, true)
	if err == nil || (mut429.RequiresReauth != nil && *mut429.RequiresReauth) || mut429.QuotaError == nil {
		t.Fatalf("expected 429 non-reauth QuotaError, mut=%+v err=%v", mut429, err)
	}

	// 4. RSA PKCS1v15 fallback decryption + invalid ciphertext rejection
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	ctV15, err := rsa.EncryptPKCS1v15(rand.Reader, &priv.PublicKey, []byte("pkcs1_secret_tok")) //nolint:staticcheck // tests Zed OAuth PKCS1v15 fallback compatibility
	if err != nil {
		t.Fatal(err)
	}
	dec, err := decryptAccessToken(priv, base64.RawURLEncoding.EncodeToString(ctV15))
	if err != nil || dec != "pkcs1_secret_tok" {
		t.Fatalf("expected PKCS1v15 fallback decryption, got %q err=%v", dec, err)
	}
	if _, err := decryptAccessToken(priv, "not-valid-cipher"); err == nil {
		t.Fatalf("expected invalid ciphertext rejected")
	}
}
