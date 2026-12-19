package analytics

import (
	"os"
	"path/filepath"
	"testing"

	"motehalo/backend/internal/ai/spi"
)

func TestUsageTimelineScopeNormalization(t *testing.T) {
	cases := []struct {
		plat string
		part string
		want string
	}{
		{"codex", "", "codex"},
		{"qoder", "qoder", "qoder"},
		{"qoder", "qoder_cn", "qoder_cn"},
		{"workbuddy", "cn", "workbuddy:cn"},
		{"workbuddy", "workbuddy_ai", "workbuddy_ai"},
		{"minimaxcode", "cn", "minimaxcode:cn"},
		{"codebuddy", "codebuddy_cn", "codebuddy_cn"},
	}
	for _, tc := range cases {
		if got := spi.UsageTimelineScope(tc.plat, tc.part); got != tc.want {
			t.Fatalf("UsageTimelineScope(%q, %q) = %q, want %q", tc.plat, tc.part, got, tc.want)
		}
	}
}

func TestTimelineStoreMigrateLegacyScopesMergesAndFiltersForeignAccounts(t *testing.T) {
	dir := t.TempDir()
	raw := `{
  "version": 1,
  "scopes": {
    "cn": [
      {"accountKey": "other-platform-user@test", "sinceMs": 1000},
      {"accountKey": "路人", "sinceMs": 2000},
      {"accountKey": "小扑街", "sinceMs": 3000},
      {"accountKey": "路人", "sinceMs": 5000}
    ],
    "workbuddy": [
      {"accountKey": "路人", "sinceMs": 1500},
      {"accountKey": "小扑街", "sinceMs": 3000}
    ]
  }
}`
	if err := os.WriteFile(filepath.Join(dir, "ai_usage_timelines_v1.json"), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}

	store := NewTimelineStore(dir)
	allowed := map[string]bool{"路人": true, "小扑街": true}
	migrated := store.MigrateLegacyScopes("workbuddy:cn", []string{"workbuddy", "cn"}, allowed)
	if migrated == 0 {
		t.Fatalf("expected legacy entries migrated into workbuddy:cn")
	}

	if got := store.KeyAt("workbuddy:cn", 1200); got != "" {
		t.Fatalf("foreign platform entry at 1000 must not leak into workbuddy:cn, got %q", got)
	}
	if got := store.KeyAt("workbuddy:cn", 1800); got != "路人" {
		t.Fatalf("ts=1800 expected 路人 from legacy workbuddy scope, got %q", got)
	}
	if got := store.KeyAt("workbuddy:cn", 3500); got != "小扑街" {
		t.Fatalf("ts=3500 expected 小扑街, got %q", got)
	}
	if got := store.KeyAt("workbuddy:cn", 5500); got != "路人" {
		t.Fatalf("ts=5500 expected 路人 after switch, got %q", got)
	}

	// Re-running migration must be idempotent and survive reload from disk.
	if second := store.MigrateLegacyScopes("workbuddy:cn", []string{"workbuddy", "cn"}, allowed); second != 0 {
		t.Fatalf("expected idempotent migration (0 changes), got %d", second)
	}
	reloaded := NewTimelineStore(dir)
	if got := reloaded.KeyAt("workbuddy:cn", 5500); got != "路人" {
		t.Fatalf("reloaded store ts=5500 expected 路人, got %q", got)
	}
}

func TestTimelineStoreRejectsUnknownAndPersistsDriftMarkers(t *testing.T) {
	dir := t.TempDir()
	dirty := `{
  "version": 1,
  "scopes": {
    "beta_cn": [
      {"accountKey": "unknown", "sinceMs": 1000},
      {"accountKey": "real@example.com", "sinceMs": 2000}
    ]
  }
}`
	if err := os.WriteFile(filepath.Join(dir, "ai_usage_timelines_v1.json"), []byte(dirty), 0o600); err != nil {
		t.Fatal(err)
	}

	store := NewTimelineStore(dir)
	if got := store.KeyAt("beta_cn", 1500); got != "" {
		t.Fatalf("pre-existing unknown key must be scrubbed on load, got %q", got)
	}
	if got := store.KeyAt("beta_cn", 2500); got != "real@example.com" {
		t.Fatalf("valid key should remain intact, got %q", got)
	}

	store.Record("beta_cn", "unknown", 3000, 2)
	store.Record("beta_cn", "UNKNOWN", 4000, 2)
	if got := store.KeyAt("beta_cn", 4500); got != "real@example.com" {
		t.Fatalf("unknown keys must be ignored on Record, got %q", got)
	}

	store.RecordDrift("alpha", 10_000)
	reloaded := NewTimelineStore(dir)
	if !reloaded.HasDriftInWindow("alpha", 5_000, 15_000) {
		t.Fatal("expected persisted drift marker within [5000, 15000]")
	}
	if reloaded.HasDriftInWindow("alpha", 15_001, 20_000) {
		t.Fatal("expected no drift marker outside window")
	}
}
