package cliutil

import (
	"database/sql"
	"path/filepath"
	"slices"
	"testing"

	_ "modernc.org/sqlite"

	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/i18n"
)

func seedTraceLocaleDB(t *testing.T, dataDir, localeVal string) {
	t.Helper()
	paths, err := foundation.ResolveAppPaths(dataDir)
	if err != nil {
		t.Fatalf("ResolveAppPaths failed: %v", err)
	}
	db, err := sql.Open("sqlite", filepath.ToSlash(paths.DBPath))
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS operation_trace (key TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at INTEGER NOT NULL DEFAULT 0);`); err != nil {
		t.Fatalf("create operation_trace failed: %v", err)
	}
	if _, err := db.Exec(`INSERT OR REPLACE INTO operation_trace (key, value, updated_at) VALUES ('settings.locale', ?, 1);`, localeVal); err != nil {
		t.Fatalf("insert settings.locale failed: %v", err)
	}
}

func TestResolveAndApplyCLILocalePriority(t *testing.T) {
	defer i18n.SetLocale(i18n.DefaultLocale)

	emptyDir := filepath.Join(t.TempDir(), "empty-data")
	t.Setenv("MOTEHALO_LANG", "")

	// 1. Default falls back to zh-CN when flag, env, and DB are unset.
	rest := ResolveAndApplyCLILocale([]string{"--data-dir", emptyDir, "arch", "check"})
	if got := i18n.CurrentLocale(); got != i18n.LocaleZhCN {
		t.Fatalf("default locale = %q, want %q", got, i18n.LocaleZhCN)
	}
	if !slices.Equal(rest, []string{"--data-dir", emptyDir, "arch", "check"}) {
		t.Fatalf("unexpected filtered args: %v", rest)
	}

	// 2. Read-only SQLite operation_trace['settings.locale'] overrides default.
	dbDir := filepath.Join(t.TempDir(), "db-data")
	seedTraceLocaleDB(t, dbDir, "en-US")
	ResolveAndApplyCLILocale([]string{"--data-dir", dbDir, "status"})
	if got := i18n.CurrentLocale(); got != i18n.LocaleEnUS {
		t.Fatalf("db locale = %q, want %q", got, i18n.LocaleEnUS)
	}

	// 3. MOTEHALO_LANG overrides SQLite trace value.
	t.Setenv("MOTEHALO_LANG", "zh-CN")
	ResolveAndApplyCLILocale([]string{"--data-dir=" + dbDir, "status"})
	if got := i18n.CurrentLocale(); got != i18n.LocaleZhCN {
		t.Fatalf("env locale = %q, want %q", got, i18n.LocaleZhCN)
	}

	// 4. --lang flag overrides both MOTEHALO_LANG and SQLite trace, and is stripped from args.
	rest = ResolveAndApplyCLILocale([]string{"--lang", "en-US", "--data-dir", dbDir, "status", "--", "--lang", "zh-CN"})
	if got := i18n.CurrentLocale(); got != i18n.LocaleEnUS {
		t.Fatalf("flag locale = %q, want %q", got, i18n.LocaleEnUS)
	}
	wantRest := []string{"--data-dir", dbDir, "status", "--", "--lang", "zh-CN"}
	if !slices.Equal(rest, wantRest) {
		t.Fatalf("filtered args = %v, want %v", rest, wantRest)
	}
	// 5. Invalid --lang falls back to MOTEHALO_LANG.
	ResolveAndApplyCLILocale([]string{"--lang=fr-FR", "--data-dir", dbDir, "status"})
	if got := i18n.CurrentLocale(); got != i18n.LocaleZhCN {
		t.Fatalf("invalid flag fallback = %q, want %q", got, i18n.LocaleZhCN)
	}
}
