package codex

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/runtime"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/persistence"
	"motehalo/backend/internal/feature/codex/proto"
)

func makeTestJWT(email, accountID, plan string) string {
	claims := map[string]any{
		"email": email,
		"exp":   time.Now().Add(2 * time.Hour).Unix(),
		"https://api.openai.com/auth": map[string]any{
			"chatgpt_account_id": accountID,
			"chatgpt_plan_type":  plan,
		},
	}
	raw, _ := json.Marshal(claims)
	return "eyJhbGciOiJub25lIn0." + base64.RawURLEncoding.EncodeToString(raw) + ".sig"
}

func TestCodexSwitchBetweenOAuthAndCustomAPIAutoManagesConfigTOML(t *testing.T) {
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
	if err := os.MkdirAll(codexDir, 0o700); err != nil {
		t.Fatalf("mkdir .codex: %v", err)
	}
	cfgPath := filepath.Join(codexDir, "config.toml")
	authPath := filepath.Join(codexDir, "auth.json")

	// 模拟真实 Codex Desktop 原生 config.toml（含 [desktop]、[mcp_servers]、[projects]）
	initialTOML := strings.Join([]string{
		`service_tier = "default"`,
		`model = "gpt-6.3-astra"`,
		`model_provider = "openai"`,
		`[desktop]`,
		`followUpQueueMode = "steer"`,
		``,
		`[mcp_servers.demo]`,
		`base_url = "https://mcp.internal.local"`,
		``,
		`[projects.'D:\Develop\GitHub\motehalo']`,
		`trust_level = "trusted"`,
		``,
	}, "\n")
	if err := os.WriteFile(cfgPath, []byte(initialTOML), 0o600); err != nil {
		t.Fatalf("write initial config.toml: %v", err)
	}

	jwtTok := makeTestJWT("official@example.com", "acc-official-1", "team")
	oauthAcc, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		Platform: PlatformID, Identity: "official@example.com", DisplayName: "Official Team",
		Payload: hostenv.MustMarshalJSON(Payload{
			AuthMode: "oauth", AccountID: "acc-official-1", PlanType: "team",
			TokenUpdatedAt: time.Now().Unix(),
		}),
		CredentialsSealed: hostenv.SealJSONMap(plug.svc.Host, map[string]any{
			"accessToken": jwtTok, "idToken": jwtTok, "refreshToken": "rt-official-1",
		}),
	})
	if err != nil {
		t.Fatalf("upsert oauth: %v", err)
	}

	customAPIA, err := plug.UpsertAPIKey(ctx, APIKeyInput{
		Name:    "中转站 A",
		APIKey:  "sk-relay-a-123456",
		BaseURL: "https://relay-a.example.com/v1",
		Model:   "gpt-5.3-codex",
	})
	if err != nil {
		t.Fatalf("upsert customAPIA: %v", err)
	}

	customAPIB, err := plug.UpsertAPIKey(ctx, APIKeyInput{
		Name:    "中转站 B",
		APIKey:  "sk-relay-b-654321",
		BaseURL: "https://relay-b.example.com/v1",
	})
	if err != nil {
		t.Fatalf("upsert customAPIB: %v", err)
	}

	officialAPI, err := plug.UpsertAPIKey(ctx, APIKeyInput{
		Name:   "官方直连 Key",
		APIKey: "sk-openai-direct-999999",
	})
	if err != nil {
		t.Fatalf("upsert officialAPI: %v", err)
	}

	switchOpts := spi.SwitchOptions{Trigger: "auto", AutoIdleWriteOnly: true}

	// 1. 官网 -> 自定义 API A：自动写入 model_provider="motehalo_custom" 和 [model_providers.motehalo_custom]
	res, err := plug.SwitchAccount(ctx, customAPIA, switchOpts)
	if err != nil {
		t.Fatalf("switch to customAPIA: %v", err)
	}
	if !strings.Contains(res.WrittenTarget, "config.toml") {
		t.Fatalf("expected config.toml in writtenTargets, got %q", res.WrittenTarget)
	}
	rawAuth, _ := os.ReadFile(authPath)
	var af map[string]any
	_ = json.Unmarshal(rawAuth, &af)
	if af["auth_mode"] != "apikey" || af["OPENAI_API_KEY"] != "sk-relay-a-123456" || af["tokens"] != nil {
		t.Fatalf("unexpected auth.json for customAPIA: %s", string(rawAuth))
	}
	rawCfg, _ := os.ReadFile(cfgPath)
	cfgText := string(rawCfg)
	if !strings.Contains(cfgText, `model_provider = "motehalo_custom"`) {
		t.Fatalf("expected model_provider=motehalo_custom, got:\n%s", cfgText)
	}
	if !strings.Contains(cfgText, `model = "gpt-5.3-codex"`) {
		t.Fatalf("expected top-level model updated, got:\n%s", cfgText)
	}
	if !strings.Contains(cfgText, "[model_providers.motehalo_custom]") ||
		!strings.Contains(cfgText, `base_url = "https://relay-a.example.com/v1"`) ||
		!strings.Contains(cfgText, `wire_api = "responses"`) ||
		!strings.Contains(cfgText, "requires_openai_auth = true") {
		t.Fatalf("expected complete [model_providers.motehalo_custom] block, got:\n%s", cfgText)
	}
	if !strings.Contains(cfgText, `base_url = "https://mcp.internal.local"`) {
		t.Fatalf("must preserve unrelated [mcp_servers.demo].base_url, got:\n%s", cfgText)
	}
	// 验证 ImportLocal 能准确读回该自定义 API 的 BaseURL 和 Model
	gotURL, gotModel := proto.ParseConfigTOML(cfgPath)
	if gotURL != "https://relay-a.example.com/v1" || gotModel != "gpt-5.3-codex" {
		t.Fatalf("parseConfigTOML mismatch: url=%q model=%q", gotURL, gotModel)
	}

	// 2. 自定义 API A -> 自定义 API B：原地更新 [model_providers.motehalo_custom] 不重复
	if _, err := plug.SwitchAccount(ctx, customAPIB, switchOpts); err != nil {
		t.Fatalf("switch to customAPIB: %v", err)
	}
	rawCfg, _ = os.ReadFile(cfgPath)
	cfgText = string(rawCfg)
	if strings.Count(cfgText, "[model_providers.motehalo_custom]") != 1 {
		t.Fatalf("expected single [model_providers.motehalo_custom] section, got:\n%s", cfgText)
	}
	if !strings.Contains(cfgText, `base_url = "https://relay-b.example.com/v1"`) || strings.Contains(cfgText, "relay-a.example.com") {
		t.Fatalf("expected provider updated to relay-b, got:\n%s", cfgText)
	}

	// 3. 自定义 API B -> 官网 ChatGPT OAuth：自动删除 model_provider 和 [model_providers.*] 组
	if _, err := plug.SwitchAccount(ctx, oauthAcc, switchOpts); err != nil {
		t.Fatalf("switch to oauthAcc: %v", err)
	}
	rawAuth, _ = os.ReadFile(authPath)
	af = nil
	_ = json.Unmarshal(rawAuth, &af)
	if af["auth_mode"] != "chatgpt" || af["OPENAI_API_KEY"] != nil || af["tokens"] == nil {
		t.Fatalf("unexpected auth.json for oauthAcc: %s", string(rawAuth))
	}
	rawCfg, _ = os.ReadFile(cfgPath)
	cfgText = string(rawCfg)
	if strings.Contains(cfgText, "model_provider") || strings.Contains(cfgText, "motehalo_custom") || strings.Contains(cfgText, "relay-b.example.com") {
		t.Fatalf("expected model_provider and [model_providers.*] completely removed on switch to OAuth, got:\n%s", cfgText)
	}
	if !strings.Contains(cfgText, `[desktop]`) || !strings.Contains(cfgText, `[projects.'D:\Develop\GitHub\motehalo']`) || !strings.Contains(cfgText, `base_url = "https://mcp.internal.local"`) {
		t.Fatalf("expected user sections preserved, got:\n%s", cfgText)
	}

	// 4. 官网 -> 自定义 API A -> 官方直连 API Key（无 BaseURL）：自动删除 model_provider 和自定义 provider 组
	if _, err := plug.SwitchAccount(ctx, customAPIA, switchOpts); err != nil {
		t.Fatalf("switch back to customAPIA: %v", err)
	}
	if _, err := plug.SwitchAccount(ctx, officialAPI, switchOpts); err != nil {
		t.Fatalf("switch to officialAPI: %v", err)
	}
	rawCfg, _ = os.ReadFile(cfgPath)
	cfgText = string(rawCfg)
	if strings.Contains(cfgText, "model_provider") || strings.Contains(cfgText, "motehalo_custom") {
		t.Fatalf("expected model_provider and custom provider removed for official API Key, got:\n%s", cfgText)
	}
}

func TestCodexSwitchCleansUserManualProviderAndLegacyBrokenBaseURL(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.toml")

	// 用户原本手写了自定义 provider="crs" + preferred_auth_method="apikey" + 旧版 bug 写到 [projects] 末尾的裸 base_url
	manualTOML := strings.Join([]string{
		`model = "gpt-5.3-codex"`,
		`model_provider = "crs"`,
		`preferred_auth_method = "apikey"`,
		`openai_base_url = "https://legacy-proxy.example.com/v1"`,
		``,
		`[model_providers.crs]`,
		`name = "crs"`,
		`base_url = "https://crs.example.com/openai"`,
		`wire_api = "responses"`,
		`requires_openai_auth = true`,
		``,
		`[projects.'D:\test']`,
		`trust_level = "trusted"`,
		`base_url = "https://broken-old-motehalo.example.com/v1"`,
		``,
	}, "\n")
	if err := os.WriteFile(cfgPath, []byte(manualTOML), 0o600); err != nil {
		t.Fatalf("write manual config.toml: %v", err)
	}

	// 1. parseConfigTOML 应优先解析当前激活的 [model_providers.crs].base_url
	u, m := proto.ParseConfigTOML(cfgPath)
	if u != "https://crs.example.com/openai" || m != "gpt-5.3-codex" {
		t.Fatalf("parseConfigTOML got url=%q model=%q", u, m)
	}

	// 2. 切到官网 OAuth 时：model_provider 和 [model_providers.crs] 全部删除，同时清 preferred_auth_method/openai_base_url/错写 base_url
	changed, err := proto.SyncConfigTOMLForSwitch(cfgPath, Payload{AuthMode: "oauth"}, "official@example.com")
	if err != nil || !changed {
		t.Fatalf("syncConfigTOMLForSwitch oauth: changed=%v err=%v", changed, err)
	}
	raw, _ := os.ReadFile(cfgPath)
	out := string(raw)
	if strings.Contains(out, "model_provider") || strings.Contains(out, "crs.example.com") {
		t.Fatalf("expected model_provider and [model_providers.crs] removed, got:\n%s", out)
	}
	if strings.Contains(out, "preferred_auth_method") || strings.Contains(out, "openai_base_url") || strings.Contains(out, "broken-old-motehalo.example.com") {
		t.Fatalf("expected stale custom API overrides cleaned, got:\n%s", out)
	}
	// 再次切 OAuth 应幂等不重写
	changed2, err := proto.SyncConfigTOMLForSwitch(cfgPath, Payload{AuthMode: "oauth"}, "official2@example.com")
	if err != nil || changed2 {
		t.Fatalf("expected idempotent no-op on second OAuth switch, got changed=%v err=%v", changed2, err)
	}
}

func TestCodexSwitchSyncsWSLandInstanceConfigTOML(t *testing.T) {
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

	wslDir := filepath.Join(dir, "wsl_codex")
	if err := os.MkdirAll(wslDir, 0o700); err != nil {
		t.Fatalf("mkdir wsl: %v", err)
	}
	_ = rt.Repo.SavePlatformSettings(ctx, PlatformID, hostenv.MustMarshalJSON(Settings{
		SyncWSL:      true,
		WSLConfigDir: wslDir,
	}))

	jwtTok := makeTestJWT("wsl@example.com", "acc-wsl-1", "plus")
	oauthAcc, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		Platform: PlatformID, Identity: "wsl@example.com",
		Payload:           hostenv.MustMarshalJSON(Payload{AuthMode: "oauth", AccountID: "acc-wsl-1", PlanType: "plus"}),
		CredentialsSealed: hostenv.SealJSONMap(plug.svc.Host, map[string]any{"accessToken": jwtTok, "idToken": jwtTok, "refreshToken": "rt-wsl"}),
	})
	if err != nil {
		t.Fatalf("upsert oauth: %v", err)
	}
	apiAcc, err := plug.UpsertAPIKey(ctx, APIKeyInput{
		Name: "WSL Relay", APIKey: "sk-wsl-relay-123", BaseURL: "https://wsl-relay.example.com/v1", Model: "gpt-5.3-codex",
	})
	if err != nil {
		t.Fatalf("upsert apiAcc: %v", err)
	}

	opts := spi.SwitchOptions{Trigger: "auto", AutoIdleWriteOnly: true}

	// WSL 切到自定义 API -> 生成 WSL config.toml
	if _, err := plug.SwitchAccount(ctx, apiAcc, opts); err != nil {
		t.Fatalf("switch apiAcc: %v", err)
	}
	wslCfgPath := filepath.Join(wslDir, "config.toml")
	wslCfg, err := os.ReadFile(wslCfgPath)
	if err != nil {
		t.Fatalf("read wsl config.toml: %v", err)
	}
	if !strings.Contains(string(wslCfg), "[model_providers.motehalo_custom]") || !strings.Contains(string(wslCfg), "https://wsl-relay.example.com/v1") {
		t.Fatalf("expected WSL config.toml to have custom provider, got:\n%s", string(wslCfg))
	}

	// WSL 切回官网 OAuth -> 清理 WSL config.toml 中的 model_provider 与 [model_providers.*]
	if _, err := plug.SwitchAccount(ctx, oauthAcc, opts); err != nil {
		t.Fatalf("switch oauthAcc: %v", err)
	}
	wslCfg, _ = os.ReadFile(wslCfgPath)
	if strings.Contains(string(wslCfg), "model_provider") || strings.Contains(string(wslCfg), "motehalo_custom") {
		t.Fatalf("expected WSL config.toml cleaned on OAuth switch, got:\n%s", string(wslCfg))
	}

	// 多开实例：先绑定 API Key，再改绑 OAuth，验证实例内 config.toml 自动增删
	instDir := filepath.Join(dir, "inst_profile")
	if err := os.MkdirAll(instDir, 0o700); err != nil {
		t.Fatalf("mkdir inst: %v", err)
	}
	inst := spi.ManagedInstance{ID: "i1", Platform: PlatformID, ProfileDir: instDir, LaunchMode: "cli"}
	if _, err := plug.PrepareInstanceLaunch(ctx, spi.InstanceLaunchPrepReq{Instance: inst, BoundAccount: &apiAcc}); err != nil {
		t.Fatalf("PrepareInstanceLaunch api: %v", err)
	}
	instCfg, _ := os.ReadFile(filepath.Join(instDir, "config.toml"))
	if !strings.Contains(string(instCfg), "[model_providers.motehalo_custom]") {
		t.Fatalf("expected instance config.toml to add custom provider, got:\n%s", string(instCfg))
	}
	if _, err := plug.PrepareInstanceLaunch(ctx, spi.InstanceLaunchPrepReq{Instance: inst, BoundAccount: &oauthAcc}); err != nil {
		t.Fatalf("PrepareInstanceLaunch oauth: %v", err)
	}
	instCfg, _ = os.ReadFile(filepath.Join(instDir, "config.toml"))
	if strings.Contains(string(instCfg), "model_provider") || strings.Contains(string(instCfg), "motehalo_custom") {
		t.Fatalf("expected instance config.toml cleaned on OAuth rebind, got:\n%s", string(instCfg))
	}

	// 验证 rawMatchesAccount 严格区分 auth_mode
	apiRaw := []byte(fmt.Sprintf(`{"auth_mode":"apikey","OPENAI_API_KEY":"sk-wsl-relay-123","tokens":{"access_token":%q}}`, jwtTok))
	if !proto.RawMatchesAccount(apiRaw, apiAcc, proto.DecodePayload(apiAcc), plug.openCredentials(apiAcc)) {
		t.Fatalf("expected apikey raw to match apiAcc")
	}
	if proto.RawMatchesAccount(apiRaw, oauthAcc, proto.DecodePayload(oauthAcc), plug.openCredentials(oauthAcc)) {
		t.Fatalf("expected apikey raw NOT to match oauthAcc even if stale tokens exist")
	}
}

func TestCodexAPIKeyDualTrackOAuthBindingSwitchAndReconcile(t *testing.T) {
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
	if err := os.MkdirAll(codexDir, 0o700); err != nil {
		t.Fatalf("mkdir .codex: %v", err)
	}
	cfgPath := filepath.Join(codexDir, "config.toml")
	authPath := filepath.Join(codexDir, "auth.json")

	jwtA := makeTestJWT("oauth-a@example.com", "acc-oauth-a", "plus")
	jwtB := makeTestJWT("oauth-b@example.com", "acc-oauth-b", "team")
	oauthA, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		Platform: PlatformID, Identity: "oauth-a@example.com",
		Payload:           hostenv.MustMarshalJSON(Payload{AuthMode: "oauth", AccountID: "acc-oauth-a", PlanType: "plus", TokenUpdatedAt: time.Now().Unix()}),
		CredentialsSealed: hostenv.SealJSONMap(plug.svc.Host, map[string]any{"accessToken": jwtA, "idToken": jwtA, "refreshToken": "rt-a"}),
	})
	if err != nil {
		t.Fatalf("upsert oauthA: %v", err)
	}
	oauthB, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		Platform: PlatformID, Identity: "oauth-b@example.com",
		Payload:           hostenv.MustMarshalJSON(Payload{AuthMode: "oauth", AccountID: "acc-oauth-b", PlanType: "team", TokenUpdatedAt: time.Now().Unix()}),
		CredentialsSealed: hostenv.SealJSONMap(plug.svc.Host, map[string]any{"accessToken": jwtB, "idToken": jwtB, "refreshToken": "rt-b"}),
	})
	if err != nil {
		t.Fatalf("upsert oauthB: %v", err)
	}

	relayAcc, err := plug.UpsertAPIKey(ctx, APIKeyInput{
		Name:                "中转站双轨",
		APIKey:              "sk-relay-dual-123",
		BaseURL:             "https://relay-dual.example.com/v1",
		Model:               "gpt-5.3-codex",
		BoundOAuthAccountID: &oauthA.ID,
	})
	if err != nil {
		t.Fatalf("upsert relayAcc: %v", err)
	}

	// 1. 切到绑定了 OAuth 的中转站 -> auth.json 保留 oauthA 的 chatgpt tokens，config.toml 写 experimental_bearer_token
	if _, err := plug.SwitchAccount(ctx, relayAcc, spi.SwitchOptions{Trigger: "manual", AutoIdleWriteOnly: true}); err != nil {
		t.Fatalf("switch relayAcc: %v", err)
	}
	rawAuth, _ := os.ReadFile(authPath)
	if !strings.Contains(string(rawAuth), `"auth_mode": "chatgpt"`) || !strings.Contains(string(rawAuth), jwtA) || strings.Contains(string(rawAuth), "sk-relay-dual-123") {
		t.Fatalf("expected dual-track auth.json with oauthA and no relay api key, got:\n%s", string(rawAuth))
	}
	rawCfg, _ := os.ReadFile(cfgPath)
	if !strings.Contains(string(rawCfg), "requires_openai_auth = false") || !strings.Contains(string(rawCfg), `experimental_bearer_token = "sk-relay-dual-123"`) {
		t.Fatalf("expected dual-track config.toml with experimental_bearer_token, got:\n%s", string(rawCfg))
	}

	// 2. ReconcileClient 必须准确识别为 relayAcc，不能误判为 oauthA
	accs, _ := rt.Repo.ListAccounts(ctx, PlatformID)
	st, matchedID := plug.ReconcileClient(ctx, accs, "")
	if matchedID != relayAcc.ID || st.ActiveAccountID != relayAcc.ID {
		t.Fatalf("expected ReconcileClient to match relayAcc %q, got matchedID=%q activeID=%q", relayAcc.ID, matchedID, st.ActiveAccountID)
	}

	// 3. 激活态下热换绑至 oauthB -> 立即热写入 auth.json
	_ = rt.Repo.SavePlatformSettings(ctx, PlatformID, hostenv.MustMarshalJSON(Settings{RestartAppOnSwitch: false}))
	hotApplied, _, err := plug.BindAPIKeyOAuth(ctx, relayAcc.ID, oauthB.ID, "")
	if err != nil || !hotApplied {
		t.Fatalf("expected BindAPIKeyOAuth hotApplied=true, got hot=%v err=%v", hotApplied, err)
	}
	rawAuthAfter, _ := os.ReadFile(authPath)
	if !strings.Contains(string(rawAuthAfter), jwtB) {
		t.Fatalf("expected hot rebind to update auth.json to oauthB, got:\n%s", string(rawAuthAfter))
	}

	// 4. 多开实例启动也遵循双轨写入
	instDir := filepath.Join(dir, "inst_dual")
	_ = os.MkdirAll(instDir, 0o700)
	latestRelay, _, _ := rt.Repo.GetAccount(ctx, PlatformID, relayAcc.ID)
	inst := spi.ManagedInstance{ID: "i-dual", Platform: PlatformID, ProfileDir: instDir, LaunchMode: "cli"}
	if _, err := plug.PrepareInstanceLaunch(ctx, spi.InstanceLaunchPrepReq{Instance: inst, BoundAccount: &latestRelay}); err != nil {
		t.Fatalf("PrepareInstanceLaunch dual-track: %v", err)
	}
	instAuth, _ := os.ReadFile(filepath.Join(instDir, "auth.json"))
	instCfg, _ := os.ReadFile(filepath.Join(instDir, "config.toml"))
	if !strings.Contains(string(instAuth), jwtB) || !strings.Contains(string(instCfg), `experimental_bearer_token = "sk-relay-dual-123"`) {
		t.Fatalf("expected instance dual-track files, auth=%s\ncfg=%s", string(instAuth), string(instCfg))
	}
}
