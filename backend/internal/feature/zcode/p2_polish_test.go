package zcode

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"motehalo/backend/internal/ai/hostenv"
	airuntime "motehalo/backend/internal/ai/runtime"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/persistence"
)

func TestZCodeOAuthFallbacksAnd403AndTelemetryHeaders(t *testing.T) {
	var sawDeviceMid, sawTimezone string
	zaiBizFail := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/oauth/token":
			var req map[string]any
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req["provider"] == PartitionBigModel {
				// Top-level data.access_token fallback without nested bigmodel map
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code": 0,
					"data": map[string]any{
						"token":        "jwt_bm_fallback",
						"access_token": "bm_top_level_tok",
					},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"token": "jwt_zai_1",
					"zai":   map[string]any{"access_token": "zai_oauth_tok"},
				},
			})
		case "/api/auth/z/login":
			if zaiBizFail {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{"access_token": "zai_biz_tok"},
			})
		case "/api/v1/zcode-plan/billing/balance":
			sawDeviceMid = r.Header.Get("X-Device-Mid")
			sawTimezone = r.Header.Get("X-Client-Timezone")
			w.WriteHeader(http.StatusForbidden)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatal(err)
	}
	plug := New()
	plug.ZCodeBaseURL = srv.URL
	plug.ZaiAPIBaseURL = srv.URL
	plug.ZaiChatBaseURL = srv.URL
	plug.BigModelOpenURL = srv.URL
	rt, err := airuntime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rt.Close() })

	// Place telemetry-state.json in defaultV2Dir()
	v2Dir := plug.defaultV2Dir()
	if err := os.MkdirAll(v2Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	const wantMid = "11111111-2222-3333-4444-555555555555"
	if err := os.WriteFile(filepath.Join(v2Dir, "telemetry-state.json"), []byte(`{"deviceMid":"`+wantMid+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	creds, pl, err := plug.exchangeOAuthCode(context.Background(), PartitionBigModel, "code1", "st1")
	if err != nil {
		t.Fatalf("expected bigmodel top-level fallback to succeed, got %v", err)
	}
	if creds.AccessToken != "bm_top_level_tok" || pl.Provider != PartitionBigModel {
		t.Fatalf("unexpected creds/pl: %+v / %+v", creds, pl)
	}

	if _, _, err := plug.exchangeOAuthCode(context.Background(), PartitionZai, "code2", "st2"); err == nil {
		t.Fatal("expected Z.ai exchangeOAuthCode to fail when business token exchange fails")
	}

	acc := spi.StoredAccount{
		ID:                "zcode_test_403",
		Platform:          PlatformID,
		Payload:           hostenv.MustMarshalJSON(Payload{Provider: PartitionBigModel, AuthMode: AuthModeOAuth}),
		CredentialsSealed: plug.sealCredentials(Credentials{ZCodeJWTToken: "jwt_1", AccessToken: "at_1"}),
	}
	mut, err := plug.RefreshAccount(context.Background(), acc, true)
	if err == nil {
		t.Fatal("expected error on HTTP 403")
	}
	if mut.RequiresReauth != nil && *mut.RequiresReauth {
		t.Fatal("ZCode HTTP 403 must NOT set RequiresReauth=true")
	}
	if sawDeviceMid != wantMid {
		t.Fatalf("expected X-Device-Mid=%q, got %q", wantMid, sawDeviceMid)
	}
	if strings.TrimSpace(sawTimezone) == "" {
		t.Fatal("expected non-empty X-Client-Timezone header")
	}
}
