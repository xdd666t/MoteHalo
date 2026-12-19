package systools

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/persistence"
)

func newTestSysToolsRuntime(t *testing.T) *Runtime {
	t.Helper()
	paths, err := foundation.ResolveAppPaths(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := persistence.OpenStore(paths.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	rt := NewRuntime(paths, st, nil, nil)
	t.Cleanup(func() { _ = rt.Shutdown(context.Background()) })
	return rt
}

func TestHostsProfilesSyncMergeAndReplace(t *testing.T) {
	ctx := context.Background()
	rt := newTestSysToolsRuntime(t)

	// Seed local profiles
	initial := []HostsProfile{
		{ID: "p1", Name: "Dev", Content: "127.0.0.1 dev.local", UpdatedAt: 100},
		{ID: "p2", Name: "LocalOnly", Content: "127.0.0.1 only.local", UpdatedAt: 200},
	}
	if _, _, _, _, err := rt.ApplyHostsProfiles(ctx, initial, "replace"); err != nil {
		t.Fatalf("seed ApplyHostsProfiles failed: %v", err)
	}

	// Merge: p1 newer updates, p2 kept local, p3 added; stale p2 (ts 50 < 200) must not overwrite
	incomingMerge := []HostsProfile{
		{ID: "p1", Name: "Dev-V2", Content: "127.0.0.1 dev2.local", UpdatedAt: 300},
		{ID: "p2", Name: "StaleRemote", Content: "127.0.0.1 stale.local", UpdatedAt: 50},
		{ID: "p3", Name: "Staging", Content: "10.0.0.2 stage.local", UpdatedAt: 150},
	}
	added, updated, keptLocal, removed, err := rt.ApplyHostsProfiles(ctx, incomingMerge, "merge")
	if err != nil {
		t.Fatalf("merge ApplyHostsProfiles failed: %v", err)
	}
	if added != 1 || updated != 1 || keptLocal != 1 || removed != 0 {
		t.Fatalf("unexpected merge diff: added=%d updated=%d keptLocal=%d removed=%d", added, updated, keptLocal, removed)
	}

	exported := rt.ExportHostsProfiles()
	if len(exported) != 3 || exported[0].ID != "p1" || exported[0].Name != "Dev-V2" || exported[1].Name != "LocalOnly" || exported[2].ID != "p3" {
		t.Fatalf("unexpected profiles after merge: %+v", exported)
	}

	// Replace: drops p2 and p3, overwrites p1 even with older timestamp
	incomingReplace := []HostsProfile{
		{ID: "p1", Name: "Reset", Content: "127.0.0.1 reset.local", UpdatedAt: 10},
	}
	added, updated, keptLocal, removed, err = rt.ApplyHostsProfiles(ctx, incomingReplace, "replace")
	if err != nil {
		t.Fatalf("replace ApplyHostsProfiles failed: %v", err)
	}
	if added != 0 || updated != 1 || keptLocal != 0 || removed != 2 {
		t.Fatalf("unexpected replace diff: added=%d updated=%d keptLocal=%d removed=%d", added, updated, keptLocal, removed)
	}
	afterReplace := rt.ExportHostsProfiles()
	if len(afterReplace) != 1 || afterReplace[0].Name != "Reset" {
		t.Fatalf("unexpected profiles after replace: %+v", afterReplace)
	}
}

func TestTaskbarSyncPreservesLocalAdapterAndCoordinates(t *testing.T) {
	ctx := context.Background()
	rt := newTestSysToolsRuntime(t)

	localCfg := contract.DefaultTaskbarMonitorConfig()
	localCfg.Enabled = true
	localCfg.AdapterName = "Ethernet-Local-NIC"
	localCfg.FloatX = 1440
	localCfg.FloatY = 920
	if _, err := rt.SetTaskbarConfig(ctx, localCfg); err != nil {
		t.Fatalf("SetTaskbarConfig failed: %v", err)
	}

	// Export must strip machine-local NIC name and screen coordinates
	exported := rt.ExportTaskbarConfig()
	if exported.AdapterName != "" || exported.FloatX != 0 || exported.FloatY != 0 {
		t.Fatalf("ExportTaskbarConfig leaked machine-local fields: %+v", exported)
	}

	// Incoming sync with different machine NIC & coordinates must preserve target machine's values
	remoteCfg := contract.DefaultTaskbarMonitorConfig()
	remoteCfg.Enabled = true
	remoteCfg.AiQuotaMode = "ring"
	remoteCfg.AdapterName = "Remote-WiFi-NIC"
	remoteCfg.FloatX = 100
	remoteCfg.FloatY = 200
	if err := rt.ApplyTaskbarConfig(ctx, remoteCfg, "replace"); err != nil {
		t.Fatalf("ApplyTaskbarConfig failed: %v", err)
	}

	live := rt.TaskbarState().Config
	if live.AiQuotaMode != "ring" {
		t.Fatalf("expected portable AiQuotaMode=ring applied, got %q", live.AiQuotaMode)
	}
	if live.AdapterName != "Ethernet-Local-NIC" || live.FloatX != 1440 || live.FloatY != 920 {
		t.Fatalf("ApplyTaskbarConfig overwrote machine-local fields: %+v", live)
	}
}

func TestParsePathEntriesAndEnvValidation(t *testing.T) {
	rt := newTestSysToolsRuntime(t)
	existingDir := t.TempDir()
	missingDir := filepath.Join(existingDir, "definitely-missing-subdir")
	t.Setenv("MOTEHALO_TEST_DIR", existingDir)

	rawPath := existingDir + string(os.PathListSeparator) + "%MOTEHALO_TEST_DIR%" + string(os.PathListSeparator) + missingDir
	entries, dead := parsePathEntries(rawPath, "user")
	if len(entries) != 3 || dead != 1 {
		t.Fatalf("expected 3 path entries with 1 dead, got len=%d dead=%d entries=%+v", len(entries), dead, entries)
	}
	if !entries[0].Exists || !entries[1].Exists || entries[2].Exists {
		t.Fatalf("unexpected exists flags: %+v", entries)
	}

	// Guardrails: rejecting empty or PATH names before touching OS registry/env
	if _, err := rt.UpsertUserEnvVar(context.Background(), "", "v"); err == nil {
		t.Fatalf("expected UpsertUserEnvVar to reject empty key")
	}
	if _, err := rt.UpsertUserEnvVar(context.Background(), "PATH", "v"); err == nil {
		t.Fatalf("expected UpsertUserEnvVar to reject PATH")
	}
	if _, err := rt.DeleteUserEnvVar(context.Background(), "path"); err == nil {
		t.Fatalf("expected DeleteUserEnvVar to reject PATH")
	}
}
