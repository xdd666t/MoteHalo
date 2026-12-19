package grok

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"motehalo/backend/internal/ai/hostenv"
	airuntime "motehalo/backend/internal/ai/runtime"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/persistence"
)

func TestGrokParseProductUsagesAndVersionFloor(t *testing.T) {
	if defaultGrokClientVersion != "1.0.52" {
		t.Fatalf("expected defaultGrokClientVersion 1.0.52, got %q", defaultGrokClientVersion)
	}
	if acceptableGrokVersion("1.0.12") || !acceptableGrokVersion("1.0.13") || !acceptableGrokVersion("1.2.0") || acceptableGrokVersion("1.0") {
		t.Fatal("unexpected acceptableGrokVersion behavior")
	}

	qArr := parseGrokQuota(map[string]any{
		"config": map[string]any{
			"creditUsagePercent": 25.0,
			"productUsage": []any{
				map[string]any{"product": "grok-code", "used": 40.0, "total": 100.0},
				map[string]any{"name": "grok-web", "usagePercent": 65.5},
			},
		},
	}, nil, nil, nil)
	if len(qArr.Products) != 2 {
		t.Fatalf("expected 2 products from array, got %+v", qArr.Products)
	}
	if qArr.Products[0].Product != "grok-code" || qArr.Products[0].UsagePercent == nil || *qArr.Products[0].UsagePercent != 40.0 {
		t.Fatalf("unexpected first product: %+v", qArr.Products[0])
	}

	qMap := parseGrokQuota(map[string]any{
		"config": map[string]any{
			"product_usage": map[string]any{
				"cli": map[string]any{"usage": map[string]any{"used": 10.0, "total": 50.0}},
			},
		},
	}, nil, nil, nil)
	if len(qMap.Products) != 1 || qMap.Products[0].Product != "cli" || qMap.Products[0].UsagePercent == nil || *qMap.Products[0].UsagePercent != 20.0 {
		t.Fatalf("unexpected map products: %+v", qMap.Products)
	}
}

func TestGrokMultiLineAPIKeyImportAnd403NonReauth(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()

	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatal(err)
	}
	plug := New()
	plug.BillingBaseURL = srv.URL
	plug.GrokWebBaseURL = srv.URL
	rt, err := airuntime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rt.Close() })

	added, updated, err := plug.ImportTokens(context.Background(), "xai-test-key-one\nxai-test-key-two\n")
	if err != nil {
		t.Fatalf("ImportTokens failed: %v", err)
	}
	if added != 2 || updated != 0 {
		t.Fatalf("expected 2 API keys imported, got added=%d updated=%d", added, updated)
	}

	oauthAcc := spi.StoredAccount{
		ID:                "grok_oauth_403",
		Platform:          PlatformID,
		Payload:           hostenv.MustMarshalJSON(Payload{AuthMode: AuthModeOAuth, Email: "u@example.com"}),
		CredentialsSealed: plug.sealCredentials(Credentials{AccessToken: "tok_403"}),
	}
	mut, err := plug.RefreshAccount(context.Background(), oauthAcc, true)
	if err == nil {
		t.Fatal("expected error on HTTP 403")
	}
	if mut.RequiresReauth != nil && *mut.RequiresReauth {
		t.Fatal("Grok HTTP 403 must NOT set RequiresReauth=true")
	}
	if !mut.TouchedRefreshed {
		t.Fatal("expected TouchedRefreshed=true")
	}
}
