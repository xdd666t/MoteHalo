package copilot

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
)

func TestCopilotRefresh403PersistsQuotaErrorAndHeaders(t *testing.T) {
	var sawEditorVer, sawPluginVer string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/user":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 99, "login": "alice", "email": "alice@example.com"})
		case "/copilot_internal/v2/token":
			sawEditorVer = r.Header.Get("Editor-Version")
			sawPluginVer = r.Header.Get("Editor-Plugin-Version")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"message":"no copilot subscription"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	plug, rt := newTestRuntime(t, srv.URL)
	acc, _, err := rt.Repo.UpsertAccount(context.Background(), spi.UpsertAccountCmd{
		ID:                "ghcp_alice",
		Platform:          PlatformID,
		Identity:          "alice@example.com",
		DisplayName:       "alice",
		Payload:           hostenv.MustMarshalJSON(Payload{GitHubLogin: "alice", GitHubID: 99}),
		CredentialsSealed: plug.sealCredentials(Credentials{GitHubAccessToken: "test_token_alice"}),
	})
	if err != nil {
		t.Fatal(err)
	}

	mut, err := plug.RefreshAccount(context.Background(), acc, true)
	if err == nil {
		t.Fatal("expected error on HTTP 403")
	}
	if mut.RequiresReauth != nil && *mut.RequiresReauth {
		t.Fatal("HTTP 403 must not force RequiresReauth")
	}
	if mut.QuotaError == nil || !strings.Contains(*mut.QuotaError, "403") {
		t.Fatalf("expected QuotaError with 403, got %+v", mut.QuotaError)
	}
	if !mut.TouchedRefreshed {
		t.Fatal("expected TouchedRefreshed=true on non-401 error")
	}
	if sawEditorVer == "" || sawPluginVer == "" {
		t.Fatalf("expected Editor-Version and Editor-Plugin-Version headers, got %q / %q", sawEditorVer, sawPluginVer)
	}
}

func TestCopilotStableAccountIDReusesLegacyAndAssignsNumericID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/user":
			if strings.Contains(r.Header.Get("Authorization"), "legacy") {
				_ = json.NewEncoder(w).Encode(map[string]any{"id": 101, "login": "legacyuser", "email": "legacy@example.com"})
			} else {
				_ = json.NewEncoder(w).Encode(map[string]any{"id": 202, "login": "newuser", "email": "new@example.com"})
			}
		case "/copilot_internal/v2/token":
			_ = json.NewEncoder(w).Encode(map[string]any{"token": "tid=1:sig", "sku": "pro", "chat_enabled": true})
		case "/copilot_internal/user":
			_ = json.NewEncoder(w).Encode(map[string]any{"copilot_plan": "pro"})
		}
	}))
	defer srv.Close()

	plug, rt := newTestRuntime(t, srv.URL)
	if _, _, err := rt.Repo.UpsertAccount(context.Background(), spi.UpsertAccountCmd{
		ID:          "ghcp_legacyuser",
		Platform:    PlatformID,
		Identity:    "legacy@example.com",
		DisplayName: "legacyuser",
		Payload:     hostenv.MustMarshalJSON(Payload{GitHubLogin: "legacyuser"}),
	}); err != nil {
		t.Fatal(err)
	}

	legacyCmd, err := plug.buildUpsertFromGitHubToken(context.Background(), "tok_legacy", "bearer", "")
	if err != nil {
		t.Fatal(err)
	}
	if legacyCmd.ID != "ghcp_legacyuser" {
		t.Fatalf("expected existing legacy ID ghcp_legacyuser to be reused, got %q", legacyCmd.ID)
	}

	newCmd, err := plug.buildUpsertFromGitHubToken(context.Background(), "tok_new", "bearer", "")
	if err != nil {
		t.Fatal(err)
	}
	if newCmd.ID != "ghcp_id_202" {
		t.Fatalf("expected stable numeric ID ghcp_id_202, got %q", newCmd.ID)
	}
}
