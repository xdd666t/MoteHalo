package t3code

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	airuntime "motehalo/backend/internal/ai/runtime"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/logging"
	"motehalo/backend/internal/core/persistence"
)

type fakePeers struct {
	accounts map[string][]spi.StoredAccount
}

func (f *fakePeers) ListPlatformAccounts(_ context.Context, platformID string) ([]spi.StoredAccount, error) {
	return f.accounts[platformID], nil
}

func (f *fakePeers) GetPlatformAccount(_ context.Context, platformID, accountID string) (spi.StoredAccount, bool, error) {
	for _, a := range f.accounts[platformID] {
		if a.ID == accountID {
			return a, true, nil
		}
	}
	return spi.StoredAccount{}, false, nil
}

func (f *fakePeers) ProjectPlatformAccount(platformID string, acc spi.StoredAccount, _ int64) (spi.AccountProjection, bool) {
	rem := 80
	return spi.AccountProjection{
		ID:           acc.ID,
		Platform:     platformID,
		Title:        spi.NonEmptyOr(acc.DisplayName, acc.Identity),
		Subtitle:     acc.Identity,
		PlanLabel:    "PRO",
		Health:       "healthy",
		RemainingPct: &rem,
	}, true
}

func makeFakeClerkJWT(claims map[string]any) string {
	hdr := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`))
	raw, _ := json.Marshal(claims)
	body := base64.RawURLEncoding.EncodeToString(raw)
	return hdr + "." + body + ".sig"
}

func newTestPlugin(t *testing.T, peers spi.PeerAccountCatalog) (*Plugin, *hostenv.Env) {
	t.Helper()
	root := t.TempDir()
	home := filepath.Join(root, "home")
	dataDir := filepath.Join(root, "data")
	_ = os.MkdirAll(home, 0o755)
	_ = os.MkdirAll(dataDir, 0o755)
	vault, err := persistence.OpenSecretVault(dataDir)
	if err != nil {
		t.Fatalf("open vault: %v", err)
	}
	env := &hostenv.Env{
		AppPaths:    foundation.AppPaths{DataDir: dataDir},
		Home:        home,
		Isolated:    true,
		SecretVault: vault,
		Log:         logging.NewLogger(20),
	}
	p := New()
	p.Init(spi.RuntimeServices{
		Host:  env,
		Peers: peers,
	})
	return p, env
}

func TestImportLocalAndSwitchClerkSession(t *testing.T) {
	p, _ := newTestPlugin(t, nil)
	ctx := context.Background()

	jwtA := makeFakeClerkJWT(map[string]any{
		"sub":   "user_a1",
		"email": "alice@t3.dev",
		"name":  "Alice",
		"sid":   "sess_1",
		"exp":   time.Now().Add(2 * time.Hour).Unix(),
	})
	if err := writeClerkTokenFile(p.defaultStateDir(), jwtA); err != nil {
		t.Fatalf("write clerk token: %v", err)
	}

	cmds, err := p.ImportLocal(ctx, "")
	if err != nil || len(cmds) != 1 {
		t.Fatalf("ImportLocal failed: cmds=%d err=%v", len(cmds), err)
	}
	if cmds[0].Identity != "alice@t3.dev" {
		t.Fatalf("unexpected identity: %q", cmds[0].Identity)
	}

	jwtB := makeFakeClerkJWT(map[string]any{
		"sub":   "user_b2",
		"email": "bob@t3.dev",
		"name":  "Bob",
		"exp":   time.Now().Add(2 * time.Hour).Unix(),
	})
	cmdB := p.buildAccountCmdFromJWT(jwtB, p.defaultStateDir(), "", "", "PRO", nil, "")
	accB := spi.StoredAccount{
		ID:                cmdB.ID,
		Platform:          PlatformID,
		Identity:          cmdB.Identity,
		DisplayName:       cmdB.DisplayName,
		CredentialsSealed: cmdB.CredentialsSealed,
		Payload:           cmdB.Payload,
	}

	res, err := p.SwitchAccount(ctx, accB, spi.SwitchOptions{})
	if err != nil {
		t.Fatalf("SwitchAccount failed: %v", err)
	}
	if res.AccountID != accB.ID {
		t.Fatalf("unexpected active id: %s", res.AccountID)
	}
	gotJWT, _, err := readClerkTokenFile(p.defaultStateDir())
	if err != nil || gotJWT != jwtB {
		t.Fatalf("clerk-tokens.json mismatch: got=%q err=%v", gotJWT, err)
	}
}

func TestProviderBindingsCodexAndAntigravity(t *testing.T) {
	peers := &fakePeers{accounts: map[string][]spi.StoredAccount{}}
	p, env := newTestPlugin(t, peers)
	ctx := context.Background()

	peers.accounts[driverCodex] = []spi.StoredAccount{{
		ID:          "cx_1",
		Platform:    driverCodex,
		Identity:    "dev@openai.test",
		DisplayName: "Codex Dev",
		CredentialsSealed: hostenv.SealJSONMap(env, map[string]any{
			"accessToken":  "cx-access",
			"refreshToken": "cx-refresh",
			"idToken":      "cx-id",
		}),
		Payload: hostenv.MustMarshalJSON(map[string]any{"accountId": "acct_123"}),
	}}
	peers.accounts[driverAntigravity] = []spi.StoredAccount{{
		ID:          "ag_1",
		Platform:    driverAntigravity,
		Identity:    "ag@google.test",
		DisplayName: "AG Dev",
		CredentialsSealed: hostenv.SealJSONMap(env, map[string]any{
			"accessToken":  "ag-access",
			"refreshToken": "1//ag-refresh",
		}),
		Payload: hostenv.MustMarshalJSON(map[string]any{"email": "ag@google.test", "projectId": "proj-1"}),
	}}

	ws, err := p.BindProviderAccount(ctx, BindProviderReq{
		ProviderInstanceID: "codex",
		Driver:             driverCodex,
		AccountID:          "cx_1",
	})
	if err != nil {
		t.Fatalf("bind codex failed: %v", err)
	}
	authPath := filepath.Join(codexShadowDir(p.defaultStateDir(), "codex"), "auth.json")
	if !hostenv.FileExistsRegular(authPath) {
		t.Fatalf("expected codex shadow auth.json at %s", authPath)
	}

	ws, err = p.BindProviderAccount(ctx, BindProviderReq{
		ProviderInstanceID: "antigravity",
		Driver:             driverAntigravity,
		AccountID:          "ag_1",
	})
	if err != nil {
		t.Fatalf("bind antigravity failed: %v", err)
	}
	acpDir := filepath.Join(antigravityProfileDir(p.defaultStateDir(), "antigravity"), "antigravity-acp")
	if !hostenv.FileExistsRegular(filepath.Join(acpDir, "acp_token.json")) ||
		!hostenv.FileExistsRegular(filepath.Join(acpDir, "antigravity-oauth-token")) {
		t.Fatalf("expected antigravity acp files in %s", acpDir)
	}

	boundCount := 0
	for _, pv := range ws.Providers {
		if pv.BoundAccountID != "" {
			boundCount++
		}
	}
	if boundCount != 2 {
		t.Fatalf("expected 2 bound providers, got %d", boundCount)
	}

	ws, err = p.RemoveProviderBinding(ctx, RemoveProviderReq{ProviderInstanceID: "codex"})
	if err != nil {
		t.Fatalf("remove provider failed: %v", err)
	}
	for _, pv := range ws.Providers {
		if pv.InstanceID == "codex" && pv.BoundAccountID != "" {
			t.Fatalf("expected codex binding cleared")
		}
	}
}

func TestUsageCacheRoundTripAndEviction(t *testing.T) {
	p, _ := newTestPlugin(t, nil)
	ctx := context.Background()

	cacheDir := filepath.Join(filepath.Dir(p.defaultStateDir()), "caches")
	_ = os.MkdirAll(cacheDir, 0o755)
	_ = os.WriteFile(filepath.Join(cacheDir, "codex.json"), []byte(`{"driver":"codex","displayName":"Codex","status":"ready","models":[{"id":"gpt-5"}]}`), 0o600)

	resp, err := p.GetUsageSummary(ctx, UsageQuery{RangeDays: 7})
	if err != nil {
		t.Fatalf("GetUsageSummary failed: %v", err)
	}
	if resp.Summary == nil || resp.FromCache {
		t.Fatalf("expected live readonly summary, got %+v", resp)
	}

	cachedResp, err := p.GetUsageSummary(ctx, UsageQuery{RangeDays: 7, CacheOnly: true})
	if err != nil || !cachedResp.FromCache || cachedResp.Summary == nil {
		t.Fatalf("expected cached summary, got %+v err=%v", cachedResp, err)
	}
}

func TestT3CodeRefreshTouchedAndInstanceWriteback(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatal(err)
	}
	p := New()
	rt, err := airuntime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, p)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	ctx := context.Background()

	jwtOld := makeFakeClerkJWT(map[string]any{"sub": "u_1", "email": "alice@t3.dev", "exp": time.Now().Add(time.Hour).Unix()})
	jwtNew := makeFakeClerkJWT(map[string]any{"sub": "u_1", "email": "alice@t3.dev", "sid": "sess_new", "exp": time.Now().Add(2 * time.Hour).Unix()})
	acc, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "t3_wb_1", Platform: PlatformID, Identity: "alice@t3.dev",
		CredentialsSealed: p.sealCredentials(Credentials{ClerkJWT: jwtOld}),
		Payload:           hostenv.MustMarshalJSON(Payload{UserID: "u_1", Email: "alice@t3.dev", TokenFingerprint: tokenFingerprint(jwtOld)}),
	})
	if err != nil {
		t.Fatal(err)
	}

	mut, err := p.RefreshAccount(ctx, acc, true)
	if err != nil || !mut.TouchedRefreshed {
		t.Fatalf("expected RefreshAccount TouchedRefreshed=true, got %+v err=%v", mut, err)
	}

	instDir := t.TempDir()
	if err := writeClerkTokenFile(stateDirForInstanceRoot(instDir), jwtOld); err != nil {
		t.Fatal(err)
	}
	// JWT 未变化时应返回 false
	if p.ReconcileInstanceWriteback(ctx, instDir, acc) {
		t.Fatalf("expected false when instance JWT unchanged")
	}
	// 实例内续期产生新 JWT 时应写回 SQLite 并返回 true
	if err := writeClerkTokenFile(stateDirForInstanceRoot(instDir), jwtNew); err != nil {
		t.Fatal(err)
	}
	if !p.ReconcileInstanceWriteback(ctx, instDir, acc) {
		t.Fatalf("expected true when instance JWT rotated")
	}
	updated, ok, err := rt.Repo.GetAccount(ctx, PlatformID, acc.ID)
	if err != nil || !ok || p.openCredentials(updated).ClerkJWT != jwtNew {
		t.Fatalf("expected rotated ClerkJWT persisted to store, got ok=%v err=%v", ok, err)
	}
}

func TestT3CodeConcurrentProviderBindAndDefaultUnbindClearsHomePath(t *testing.T) {
	peers := &fakePeers{accounts: map[string][]spi.StoredAccount{}}
	p, env := newTestPlugin(t, peers)
	ctx := context.Background()

	peers.accounts[driverCodex] = []spi.StoredAccount{
		{
			ID: "cx_1", Platform: driverCodex, Identity: "c1@openai.test",
			CredentialsSealed: hostenv.SealJSONMap(env, map[string]any{"accessToken": "cx-a1"}),
		},
		{
			ID: "cx_2", Platform: driverCodex, Identity: "c2@openai.test",
			CredentialsSealed: hostenv.SealJSONMap(env, map[string]any{"accessToken": "cx-a2"}),
		},
	}

	// Concurrent binds to same stateDir must stay race-free and produce valid JSON
	var wg sync.WaitGroup
	errs := make(chan error, 6)
	for i := 0; i < 6; i++ {
		wg.Add(1)
		idx := i
		go func() {
			defer wg.Done()
			slot := driverCodex
			accID := "cx_1"
			if idx%2 == 1 {
				slot = "codex_alt"
				accID = "cx_2"
			}
			_, err := p.BindProviderAccount(ctx, BindProviderReq{
				ProviderInstanceID: slot, Driver: driverCodex, AccountID: accID,
			})
			if err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent BindProviderAccount failed: %v", err)
	}

	// Unbinding default codex slot must clear BOTH shadowHomePath AND homePath
	if _, err := p.RemoveProviderBinding(ctx, RemoveProviderReq{ProviderInstanceID: driverCodex}); err != nil {
		t.Fatalf("RemoveProviderBinding default codex: %v", err)
	}
	settings, err := readT3SettingsMap(p.defaultStateDir())
	if err != nil {
		t.Fatalf("readT3SettingsMap: %v", err)
	}
	insts, _ := settings["providerInstances"].(map[string]any)
	entry, _ := insts[driverCodex].(map[string]any)
	cfg, _ := entry["config"].(map[string]any)
	if _, hasShadow := cfg["shadowHomePath"]; hasShadow {
		t.Fatalf("expected shadowHomePath deleted on unbind, got %+v", cfg)
	}
	if _, hasHome := cfg["homePath"]; hasHome {
		t.Fatalf("expected homePath deleted on unbind, got %+v", cfg)
	}
}
