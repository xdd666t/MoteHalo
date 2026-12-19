package desktopipc

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiscoverLocalEndpointRejectsRemoteURL(t *testing.T) {
	dir := t.TempDir()
	raw, _ := json.Marshal(endpointMetadata{
		BaseURL: "http://evil.example.com:18180",
		Token:   "secret-token",
		PID:     1234,
	})
	if err := os.WriteFile(filepath.Join(dir, endpointFileName), raw, 0o600); err != nil {
		t.Fatalf("write endpoint: %v", err)
	}
	if _, err := DiscoverLocalEndpoint(dir); err == nil || !strings.Contains(err.Error(), "回环") {
		t.Fatalf("expected loopback guard rejection, got %v", err)
	}
}

func TestClientDiscoverHealthAndAuthenticatedRPC(t *testing.T) {
	dir := t.TempDir()
	token := GenerateSessionToken()
	srv := NewServer(ServerConfig{
		ListenAddr:   "127.0.0.1:0",
		DataDir:      dir,
		SessionToken: token,
		RequireToken: true,
	})
	srv.Register("demo.echo", func(_ context.Context, raw json.RawMessage) (any, error) {
		var p struct {
			Msg string `json:"msg"`
		}
		_ = json.Unmarshal(raw, &p)
		return map[string]any{"echo": p.Msg}, nil
	})
	if err := srv.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = srv.Shutdown(context.Background()) })

	client, err := DiscoverClient(dir)
	if err != nil {
		t.Fatalf("DiscoverClient: %v", err)
	}
	health, err := client.Health(context.Background())
	if err != nil || !health.OK {
		t.Fatalf("Health: (%+v, %v)", health, err)
	}
	var out struct {
		Echo string `json:"echo"`
	}
	if err := client.Call(context.Background(), "demo.echo", map[string]any{"msg": "hello-motehalo"}, &out); err != nil {
		t.Fatalf("Call: %v", err)
	}
	if out.Echo != "hello-motehalo" {
		t.Fatalf("unexpected echo: %+v", out)
	}

	// Wrong token must fail with unauthorized error
	badEp := client.Endpoint()
	badEp.Token = "wrong-token"
	badClient := NewClient(badEp)
	if err := badClient.Call(context.Background(), "demo.echo", map[string]any{"msg": "x"}, &out); err == nil {
		t.Fatalf("expected unauthorized error for wrong token")
	}
}
