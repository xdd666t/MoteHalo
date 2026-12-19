package zed

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"motehalo/backend/internal/ai/hostenv"
	airuntime "motehalo/backend/internal/ai/runtime"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/persistence"
)

func TestZedRefresh403DoesNotRequireReauthAndIncludesBodyPreview(t *testing.T) {
	statusCode := http.StatusForbidden
	bodyText := `{"error":"billing account suspended temporarily"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(statusCode)
		_, _ = w.Write([]byte(bodyText))
	}))
	defer srv.Close()

	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatal(err)
	}
	plug := New()
	plug.CloudBaseURL = srv.URL
	rt, err := airuntime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rt.Close() })

	acc := spi.StoredAccount{
		ID:                "zed_u1",
		Platform:          PlatformID,
		Payload:           hostenv.MustMarshalJSON(Payload{UserID: "u1"}),
		CredentialsSealed: plug.sealCredentials(Credentials{UserID: "u1", AccessToken: "tok_zed_1"}),
	}

	mut, err := plug.RefreshAccount(context.Background(), acc, true)
	if err == nil {
		t.Fatal("expected error on HTTP 403")
	}
	if mut.RequiresReauth != nil && *mut.RequiresReauth {
		t.Fatal("HTTP 403 must NOT set RequiresReauth=true")
	}
	if mut.QuotaError == nil || !strings.Contains(*mut.QuotaError, "billing account suspended") {
		t.Fatalf("expected sanitized body preview in QuotaError, got %+v", mut.QuotaError)
	}
	if !mut.TouchedRefreshed {
		t.Fatal("expected TouchedRefreshed=true")
	}

	statusCode = http.StatusUnauthorized
	bodyText = `{"error":"token expired"}`
	mut401, err401 := plug.RefreshAccount(context.Background(), acc, true)
	if err401 != nil {
		t.Fatalf("expected nil error when returning reauth mutation, got %v", err401)
	}
	if mut401.RequiresReauth == nil || !*mut401.RequiresReauth {
		t.Fatal("HTTP 401 must set RequiresReauth=true")
	}
}
