package background

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"motehalo/backend/internal/ai/spi"
)

func TestTokenKeepalivePlatformIsolationMatrix(t *testing.T) {
	dir := t.TempDir()
	g, err := NewRuntimeGraph(Config{
		CustomDataRoot: filepath.Join(dir, "motehalo-data"),
		ListenAddr:     "127.0.0.1:0",
		SessionToken:   "keepalive-matrix-token",
		RequireToken:   true,
	})
	if err != nil {
		t.Fatalf("NewRuntimeGraph: %v", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = g.Shutdown(ctx)
	}()

	expectedEnabled := map[string]bool{
		"codex":       true,
		"cursor":      true,
		"grok":        true,
		"copilot":     true,
		"kiro":        true,
		"codebuddy":   true,
		"workbuddy":   true,
		"minimaxcode": true,
		"qoder":       true,
		"trae":        true,
	}
	expectedExcluded := map[string]bool{
		"antigravity": true,
		"windsurf":    true,
		"zcode":       true,
		"zed":         true,
		"t3code":      true,
	}

	seen := make(map[string]bool)
	for _, plug := range g.AIRuntime.AllPlugins() {
		desc := plug.Descriptor()
		seen[desc.ID] = true
		_, implements := plug.(spi.TokenKeepaliveCapable)
		if expectedEnabled[desc.ID] {
			if !implements || !desc.SupportsTokenKeepalive {
				t.Errorf("platform %q must implement TokenKeepaliveCapable and set SupportsTokenKeepalive=true (impl=%v desc=%v)", desc.ID, implements, desc.SupportsTokenKeepalive)
			}
		} else if expectedExcluded[desc.ID] {
			if implements || desc.SupportsTokenKeepalive {
				t.Errorf("platform %q must stay isolated from background TokenKeeper (impl=%v desc=%v)", desc.ID, implements, desc.SupportsTokenKeepalive)
			}
		}
	}
	for id := range expectedEnabled {
		if !seen[id] {
			t.Errorf("expected keepalive platform %q not registered", id)
		}
	}
	for id := range expectedExcluded {
		if !seen[id] {
			t.Errorf("expected excluded platform %q not registered", id)
		}
	}
}
