package codex

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/runtime"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/persistence"
	"motehalo/backend/internal/feature/codex/proto"
	"motehalo/backend/internal/feature/codex/revproxy"
)

func seedCodexSQLiteSessions(t *testing.T, codexDir, provider string) (string, string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(codexDir, "sqlite"), 0o700); err != nil {
		t.Fatalf("mkdir sqlite: %v", err)
	}
	stateDB := filepath.Join(codexDir, "state_5.sqlite")
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(stateDB))
	if err != nil {
		t.Fatalf("open state_5.sqlite: %v", err)
	}
	_, err = db.Exec(`
		CREATE TABLE threads (id TEXT PRIMARY KEY, model_provider TEXT);
		INSERT INTO threads (id, model_provider) VALUES ('t-1', ?), ('t-2', ?);
	`, provider, provider)
	_ = db.Close()
	if err != nil {
		t.Fatalf("seed threads: %v", err)
	}

	catalogDB := filepath.Join(codexDir, "sqlite", "codex.db")
	cdb, err := sql.Open("sqlite", "file:"+filepath.ToSlash(catalogDB))
	if err != nil {
		t.Fatalf("open codex.db: %v", err)
	}
	_, err = cdb.Exec(`
		CREATE TABLE local_thread_catalog (host_id TEXT, thread_id TEXT, model_provider TEXT, missing_candidate INTEGER DEFAULT 0);
		INSERT INTO local_thread_catalog VALUES ('local', 't-1', ?, 1), ('remote', 'r-1', NULL, 0);
	`, provider)
	_ = cdb.Close()
	if err != nil {
		t.Fatalf("seed catalog: %v", err)
	}
	return stateDB, catalogDB
}

func countProviderRows(t *testing.T, dbPath, query string, args ...any) int {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(dbPath)+"?mode=ro")
	if err != nil {
		t.Fatalf("open %s: %v", dbPath, err)
	}
	defer func() { _ = db.Close() }()
	var n int
	if err := db.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatalf("query %s: %v", query, err)
	}
	return n
}

func TestSwitchAccountAndRevProxyAutoAlignSessionProviders(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}
	plug := New()
	rt, err := runtime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	defer rt.Close()
	ctx := context.Background()

	codexDir := filepath.Join(dir, ".codex")
	stateDB, catalogDB := seedCodexSQLiteSessions(t, codexDir, proto.DefaultModelProviderID)

	// 1. 切入反代 -> 原有 openai 会话自动对齐为 motehalo_custom
	_, err = revproxy.ApplyProxySwitchOrchestration(ctx, plug.svc.Host, codexDir, "", revproxy.ApplyProxyRequest{
		BaseURL: "http://127.0.0.1:18317/v1",
		APIKey:  "sk-motehalo-codex-test",
	}, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("ApplyProxySwitchOrchestration: %v", err)
	}
	if got := countProviderRows(t, stateDB, "SELECT COUNT(*) FROM threads WHERE model_provider = 'motehalo_custom'"); got != 2 {
		t.Fatalf("expected 2 motehalo_custom threads after proxy start, got %d", got)
	}
	if got := countProviderRows(t, catalogDB, "SELECT COUNT(*) FROM local_thread_catalog WHERE model_provider = 'motehalo_custom'"); got != 1 {
		t.Fatalf("expected 1 motehalo_custom catalog row after proxy start, got %d", got)
	}

	// 2. 切回正常 OAuth 账号 -> motehalo_custom 会话自动对齐回 openai，且远端 NULL 行保留
	jwtTok := makeTestJWT("normal@example.com", "acc-normal-1", "plus")
	oauthAcc, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		Platform: PlatformID, Identity: "normal@example.com", DisplayName: "Normal Plus",
		Payload: hostenv.MustMarshalJSON(Payload{
			AuthMode: "oauth", AccountID: "acc-normal-1", PlanType: "plus",
			TokenUpdatedAt: time.Now().Unix(),
		}),
		CredentialsSealed: hostenv.SealJSONMap(plug.svc.Host, map[string]any{
			"accessToken": jwtTok, "idToken": jwtTok, "refreshToken": "rt-normal-1",
		}),
	})
	if err != nil {
		t.Fatalf("upsert oauth: %v", err)
	}
	if _, err := plug.SwitchAccount(ctx, oauthAcc, spi.SwitchOptions{AutoIdleWriteOnly: true}); err != nil {
		t.Fatalf("SwitchAccount to oauth: %v", err)
	}
	if got := countProviderRows(t, stateDB, "SELECT COUNT(*) FROM threads WHERE model_provider = 'openai'"); got != 2 {
		t.Fatalf("expected 2 openai threads after switch to oauth, got %d", got)
	}
	if got := countProviderRows(t, catalogDB, "SELECT COUNT(*) FROM local_thread_catalog WHERE model_provider = 'openai'"); got != 1 {
		t.Fatalf("expected 1 openai catalog row after switch to oauth, got %d", got)
	}
	if got := countProviderRows(t, catalogDB, "SELECT COUNT(*) FROM local_thread_catalog WHERE model_provider IS NULL"); got != 1 {
		t.Fatalf("expected remote NULL catalog row preserved, got %d", got)
	}
}

func TestManualRepairSessionProvidersRPC(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}
	plug := New()
	rt, err := runtime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	defer rt.Close()
	ctx := context.Background()

	codexDir := filepath.Join(dir, ".codex")
	stateDB, _ := seedCodexSQLiteSessions(t, codexDir, proto.MoteHaloCustomProviderID)

	preview, err := plug.RepairSessionProviders(ctx, RepairSessionProvidersInput{DryRun: true})
	if err != nil {
		t.Fatalf("manual dry-run: %v", err)
	}
	if preview.TargetProvider != proto.DefaultModelProviderID || preview.MismatchedThreads != 2 || preview.MismatchedCatalog != 1 {
		t.Fatalf("unexpected dry-run result: %+v", preview)
	}

	applied, err := plug.RepairSessionProviders(ctx, RepairSessionProvidersInput{DryRun: false})
	if err != nil {
		t.Fatalf("manual apply: %v", err)
	}
	if applied.UpdatedThreads != 2 || applied.UpdatedCatalog != 1 || applied.BackupDir == "" {
		t.Fatalf("unexpected apply result: %+v", applied)
	}
	if got := countProviderRows(t, stateDB, "SELECT COUNT(*) FROM threads WHERE model_provider = 'openai'"); got != 2 {
		t.Fatalf("expected 2 openai threads after manual repair, got %d", got)
	}
}
