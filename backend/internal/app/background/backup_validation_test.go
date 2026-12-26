package background

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHandleImportBackupPrevalidatesAllModulesAndReturnsCounts(t *testing.T) {
	dir := t.TempDir()
	g, err := NewRuntimeGraph(Config{
		CustomDataRoot: filepath.Join(dir, "motehalo-data"),
		ListenAddr:     "127.0.0.1:0",
		SessionToken:   "backup-test-token",
		RequireToken:   true,
	})
	if err != nil {
		t.Fatalf("NewRuntimeGraph: %v", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = g.Shutdown(ctx)
	}()

	ctx := context.Background()
	origLocale := g.SettingsRuntime.Snapshot().Settings.Locale
	badCases := []struct {
		name    string
		payload map[string]any
		expect  string
	}{
		{"corrupt_hosts", map[string]any{"hostsProfiles": "not-an-array"}, "hostsProfiles"},
		{"corrupt_taskbar", map[string]any{"taskbarConfig": []int{1, 2, 3}}, "taskbarConfig"},
		{"corrupt_freebies", map[string]any{"freebies": 12345}, "freebies"},
		{"corrupt_ai", map[string]any{"aiBundle": "corrupt-ai"}, "aiBundle"},
	}

	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			doc := map[string]any{
				"format":     "motehalo-backup-v1",
				"version":    "1.0.0",
				"exportedAt": "2026-12-26T00:00:00Z",
				"settings":   map[string]any{"locale": "en-US"},
			}
			for k, v := range tc.payload {
				doc[k] = v
			}
			raw, _ := json.Marshal(doc)
			fp := filepath.Join(dir, tc.name+".json")
			if wErr := os.WriteFile(fp, raw, 0o600); wErr != nil {
				t.Fatal(wErr)
			}
			params, _ := json.Marshal(map[string]any{
				"path":            fp,
				"restoreSettings": true,
				"restoreAI":       true,
			})
			_, impErr := g.handleImportBackupRPC(ctx, params)
			if impErr == nil || !strings.Contains(impErr.Error(), tc.expect) {
				t.Fatalf("expected error naming %q, got %v", tc.expect, impErr)
			}
			if got := g.SettingsRuntime.Snapshot().Settings.Locale; got != origLocale {
				t.Fatalf("settings must not be partially overwritten on validation error: got %q want %q", got, origLocale)
			}
		})
	}

	// 合法完整备份返回真实各域还原计数
	validDoc := map[string]any{
		"format":        "motehalo-backup-v1",
		"version":       "1.0.0",
		"exportedAt":    "2026-12-26T00:00:00Z",
		"settings":      map[string]any{"themeMode": "dark"},
		"taskbarConfig": map[string]any{"enabled": true},
		"hostsProfiles": []map[string]any{{"id": "h1", "name": "Dev", "content": "127.0.0.1 dev.local", "enabled": true}},
		"freebies": map[string]any{
			"policy":       map[string]any{"autoRefreshFeedHours": 6},
			"customFeeds":  []map[string]any{{"id": "cf1", "name": "CF", "kind": "json", "url": "https://a.example", "enabled": true}},
			"vaultKeys":    []map[string]any{{"id": "vk1", "name": "K1", "apiStyle": "openai", "baseUrl": "https://a.example"}},
		},
		"trace": map[string]string{"shell.active_route": "settings"},
		"aiBundle": map[string]any{
			"accounts": []map[string]any{},
		},
	}
	raw, _ := json.Marshal(validDoc)
	validPath := filepath.Join(dir, "valid.json")
	if wErr := os.WriteFile(validPath, raw, 0o600); wErr != nil {
		t.Fatal(wErr)
	}
	params, _ := json.Marshal(map[string]any{
		"path":            validPath,
		"restoreSettings": true,
		"restoreAI":       true,
	})
	resp, impErr := g.handleImportBackupRPC(ctx, params)
	if impErr != nil {
		t.Fatalf("expected valid import success, got %v", impErr)
	}
	resMap, ok := resp.(map[string]any)
	if !ok {
		t.Fatalf("unexpected response type: %T", resp)
	}
	if resMap["restoredSettings"] != true || resMap["restoredTaskbar"] != true ||
		resMap["restoredHosts"] != 1 || resMap["restoredFreebies"] != 2 || resMap["restoredTrace"] != 1 {
		t.Fatalf("unexpected restore counts: %+v", resMap)
	}
}

func TestHandleImportBackupPrevalidatesFreebiesProxyBusinessRules(t *testing.T) {
	dir := t.TempDir()
	g, err := NewRuntimeGraph(Config{
		CustomDataRoot: filepath.Join(dir, "motehalo-data"),
		ListenAddr:     "127.0.0.1:0",
		SessionToken:   "backup-proxy-token",
		RequireToken:   true,
	})
	if err != nil {
		t.Fatalf("NewRuntimeGraph: %v", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = g.Shutdown(ctx)
	}()

	origAccent := g.SettingsRuntime.Snapshot().Settings.Appearance.AccentColor
	if origAccent != "#2563EB" {
		t.Fatalf("expected default accent #2563EB, got %q", origAccent)
	}
	cases := []struct {
		name  string
		proxy map[string]any
	}{
		{"bad_scheme_ftp", map[string]any{"id": "p1", "name": "BadScheme", "scheme": "ftp", "host": "127.0.0.1", "port": 21}},
		{"empty_host", map[string]any{"id": "p2", "name": "EmptyHost", "scheme": "http", "host": "   ", "port": 7890}},
		{"bad_port", map[string]any{"id": "p3", "name": "BadPort", "scheme": "http", "host": "127.0.0.1", "port": 70000}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			doc := map[string]any{
				"format":     "motehalo-backup-v1",
				"version":    "1.0.0",
				"exportedAt": "2026-12-26T00:00:00Z",
				"settings":   map[string]any{"appearance": map[string]any{"accentColor": "#FF00FF"}},
				"freebies":   map[string]any{"proxies": []map[string]any{tc.proxy}},
			}
			raw, _ := json.Marshal(doc)
			fp := filepath.Join(dir, tc.name+".json")
			if wErr := os.WriteFile(fp, raw, 0o600); wErr != nil {
				t.Fatal(wErr)
			}
			params, _ := json.Marshal(map[string]any{"path": fp, "restoreSettings": true, "restoreAI": true})
			if _, impErr := g.handleImportBackupRPC(context.Background(), params); impErr == nil || !strings.Contains(impErr.Error(), "freebies") {
				t.Fatalf("expected prevalidation error naming freebies, got %v", impErr)
			}
			if got := g.SettingsRuntime.Snapshot().Settings.Appearance.AccentColor; got != origAccent {
				t.Fatalf("accentColor must remain %q without partial overwrite, got %q", origAccent, got)
			}
		})
	}
}
