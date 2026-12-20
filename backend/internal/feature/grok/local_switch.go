package grok

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
)

func readAuthRegistryMap(path string) map[string]any {
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) == 0 {
		return nil
	}
	var m map[string]any
	if err = json.Unmarshal(raw, &m); err != nil {
		return nil
	}
	return m
}

func readActiveAuthEntry(path string) map[string]any {
	reg := readAuthRegistryMap(path)
	if reg == nil {
		return nil
	}
	if entry, ok := reg[defaultAuthRegistryKey].(map[string]any); ok {
		return entry
	}
	for k, v := range reg {
		if strings.HasPrefix(k, defaultOIDCIssuer+"::") {
			if entry, ok := v.(map[string]any); ok {
				return entry
			}
		}
	}
	if hostenv.FirstString(reg, "key") != "" {
		return reg
	}
	return nil
}

func buildOfficialAuthEntry(pl Payload, creds Credentials) map[string]any {
	issuer := spi.NonEmptyOr(pl.OIDCIssuer, defaultOIDCIssuer)
	clientID := spi.NonEmptyOr(pl.OIDCClientID, defaultOIDCClientID)
	optOut := true
	if pl.CodingDataRetentionOptOut != nil {
		optOut = *pl.CodingDataRetentionOptOut
	}
	entry := map[string]any{
		"key":                           creds.AccessToken,
		"auth_mode":                     "oidc",
		"email":                         spi.NonEmptyOr(pl.Email, "unknown@grok.local"),
		"coding_data_retention_opt_out": optOut,
		"oidc_issuer":                   issuer,
		"oidc_client_id":                clientID,
	}
	if creds.RefreshToken != "" {
		entry["refresh_token"] = creds.RefreshToken
	}
	if pl.UserID != "" {
		entry["user_id"] = pl.UserID
	}
	if pl.PrincipalID != "" {
		entry["principal_id"] = pl.PrincipalID
	}
	if pl.PrincipalType != "" {
		entry["principal_type"] = pl.PrincipalType
	}
	if pl.TeamID != "" {
		entry["team_id"] = pl.TeamID
	}
	if pl.FirstName != "" {
		entry["first_name"] = pl.FirstName
	}
	if pl.LastName != "" {
		entry["last_name"] = pl.LastName
	}
	if pl.ExpiresAt > 0 {
		entry["expires_at"] = time.Unix(pl.ExpiresAt, 0).UTC().Format(time.RFC3339)
	}
	return entry
}

func writeAuthRegistryEntry(authPath string, pl Payload, creds Credentials) error {
	reg := readAuthRegistryMap(authPath)
	if reg == nil {
		reg = map[string]any{}
	}
	issuer := strings.TrimRight(spi.NonEmptyOr(pl.OIDCIssuer, defaultOIDCIssuer), "/")
	clientID := spi.NonEmptyOr(pl.OIDCClientID, defaultOIDCClientID)
	reg[issuer+"::"+clientID] = buildOfficialAuthEntry(pl, creds)
	enc, err := json.MarshalIndent(reg, "", "  ")
	if err != nil {
		return err
	}
	return persistence.AtomicWriteFile(authPath, append(enc, '\n'), 0o600)
}

func writeAPIKeyConfigTOML(profileDir, baseURL, model string) error {
	if strings.TrimSpace(baseURL) == "" || strings.TrimSpace(model) == "" {
		return nil
	}
	content := fmt.Sprintf("[models]\ndefault = \"motehalo-api\"\n\n[model.motehalo-api]\nmodel = %q\nbase_url = %q\nname = %q\nenv_key = \"XAI_API_KEY\"\n", model, baseURL, model)
	return persistence.AtomicWriteFile(filepath.Join(profileDir, "config.toml"), []byte(content), 0o600)
}

func (p *Plugin) syncGrokToOpenCode(ctx context.Context, accID string, pl Payload, creds Credentials) (bool, string) {
	if p.svc.Host == nil {
		return false, ""
	}
	var entry map[string]any
	if pl.AuthMode == AuthModeAPIKey {
		if strings.TrimSpace(pl.APIBaseURL) != "" {
			return false, i18n.T("grok.thirdPartySkipOpenCode")
		}
		if strings.TrimSpace(creds.APIKey) == "" {
			return false, i18n.T("grok.apiKeyMissingSkipOpenCode")
		}
		entry = map[string]any{"type": "api", "key": strings.TrimSpace(creds.APIKey)}
	} else {
		if strings.TrimSpace(creds.AccessToken) == "" {
			return false, i18n.T("grok.accessTokenMissingSkipOpenCode")
		}
		expMs := pl.ExpiresAt
		if expMs > 0 && expMs <= 10_000_000_000 {
			expMs *= 1000
		}
		if expMs <= 0 {
			if jwtExp := hostenv.JWTExpUnix(creds.AccessToken); jwtExp > 0 {
				expMs = jwtExp * 1000
			}
		}
		if strings.TrimSpace(creds.RefreshToken) != "" {
			usedV2, _, v2Err := hostenv.SyncOpenCodeV2Credential(ctx, hostenv.OpenCodeV2SyncParams{
				HomeDir:       p.svc.Host.HomeDir(),
				AppDataDir:    p.svc.Host.AppDataDir(),
				Isolated:      p.svc.Host.IsolatedHost(),
				IntegrationID: "xai",
				AccountKey:    accID,
				ManagedPrefix: "cred_motehalo_grok_",
				Label:         "MoteHalo",
				RefreshToken:  strings.TrimSpace(creds.RefreshToken),
				AccessToken:   strings.TrimSpace(creds.AccessToken),
				ExpiresMs:     expMs,
			})
			if usedV2 {
				if v2Err != nil {
					return false, i18n.T("grok.syncOpenCodeV2FailedPrefix") + v2Err.Error()
				}
				return true, ""
			}
		}
		entry = map[string]any{
			"type":    "oauth",
			"access":  strings.TrimSpace(creds.AccessToken),
			"refresh": strings.TrimSpace(creds.RefreshToken),
			"expires": expMs,
		}
	}
	if _, err := hostenv.UpsertOpenCodeAuthEntry(p.svc.Host.HomeDir(), p.svc.Host.AppDataDir(), p.svc.Host.IsolatedHost(), "xai", entry); err != nil {
		return false, i18n.T("grok.syncOpenCodeFailedPrefix") + err.Error()
	}
	return true, ""
}

func (p *Plugin) SwitchAccount(ctx context.Context, acc spi.StoredAccount, opts spi.SwitchOptions) (spi.SwitchResult, error) {
	pl := decodePayload(acc)
	creds := p.openCredentials(acc)
	cfg := p.loadSettings(ctx)
	label := spi.NonEmptyOr(acc.DisplayName, spi.NonEmptyOr(pl.Email, acc.Identity))
	taskID := opts.OperationID

	if pl.AuthMode == AuthModeAPIKey {
		if creds.APIKey == "" {
			return spi.SwitchResult{}, errors.New(i18n.T("grok.apiKeyMissing"))
		}
		var snapFiles []string
		if cfg.SyncOpenCodeOnSwitch && p.svc.Host != nil {
			if ocPath := hostenv.ResolveOpenCodeAuthPath(p.svc.Host.HomeDir(), p.svc.Host.AppDataDir(), p.svc.Host.IsolatedHost()); ocPath != "" && hostenv.FileExistsRegular(ocPath) {
				snapFiles = append(snapFiles, ocPath)
			}
		}
		var snapID string
		if len(snapFiles) > 0 {
			snapID = p.svc.SwitchSafety.CaptureSnapshot(PlatformID, snapFiles, nil)
		}
		writtenTarget := i18n.T("grok.apiKeyActivated")
		var warn string
		if cfg.SyncOpenCodeOnSwitch {
			if synced, w := p.syncGrokToOpenCode(ctx, acc.ID, pl, creds); synced {
				writtenTarget += " + OpenCode (xai)"
			} else if w != "" {
				warn = w
			}
		}
		return spi.SwitchResult{
			Platform:      PlatformID,
			AccountID:     acc.ID,
			AccountLabel:  label,
			SnapshotID:    snapID,
			WrittenTarget: writtenTarget, EnvOnly: true,
			RestartWarn: warn,
		}, nil
	}
	var refreshErr error
	pl, creds, refreshErr = p.ensureFreshOAuthForSwitch(ctx, acc, pl, creds)
	if refreshErr != nil {
		return spi.SwitchResult{}, refreshErr
	}
	if creds.AccessToken == "" {
		return spi.SwitchResult{}, errors.New(i18n.T("grok.missingAccessTokenRelogin"))
	}

	authPath := filepath.Join(p.defaultGrokHome(), "auth.json")
	snapFiles := []string{authPath}
	if cfg.SyncOpenCodeOnSwitch && p.svc.Host != nil {
		if ocPath := hostenv.ResolveOpenCodeAuthPath(p.svc.Host.HomeDir(), p.svc.Host.AppDataDir(), p.svc.Host.IsolatedHost()); ocPath != "" && hostenv.FileExistsRegular(ocPath) {
			snapFiles = append(snapFiles, ocPath)
		}
	}
	p.svc.SwitchSafety.EmitStage(taskID, 1, 2, label, i18n.T("grok.stageSnapshot"))
	snapID := p.svc.SwitchSafety.CaptureSnapshot(PlatformID, snapFiles, nil)
	p.svc.SwitchSafety.EmitStage(taskID, 2, 2, label, i18n.T("grok.stageWriting"))
	if err := writeAuthRegistryEntry(authPath, pl, creds); err != nil {
		return spi.SwitchResult{SnapshotID: snapID, RollbackSafe: true}, fmt.Errorf("%s: %w", i18n.T("grok.writeAuthFailed"), err)
	}
	writtenTarget := i18n.T("grok.atomicWrote")
	var warn string
	if cfg.SyncOpenCodeOnSwitch {
		if synced, w := p.syncGrokToOpenCode(ctx, acc.ID, pl, creds); synced {
			writtenTarget += " + OpenCode (xai)"
		} else if w != "" {
			warn = w
		}
	}
	return spi.SwitchResult{
		Platform:      PlatformID,
		AccountID:     acc.ID,
		AccountLabel:  label,
		SnapshotID:    snapID,
		WrittenTarget: writtenTarget,
		RestartWarn:   warn,
	}, nil
}

func (p *Plugin) ImportLocal(_ context.Context, _ string) ([]spi.UpsertAccountCmd, error) {
	authPath := filepath.Join(p.defaultGrokHome(), "auth.json")
	entry := readActiveAuthEntry(authPath)
	if entry == nil {
		return nil, fmt.Errorf("%s", i18n.T("grok.localAuthNotFound", authPath))
	}
	cmd, ok, err := p.ClaimImportItem(entry, PlatformID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.New(i18n.T("grok.localAuthMissingKey"))
	}
	cmd.SetActive = true
	return []spi.UpsertAccountCmd{cmd}, nil
}

// --- InstanceCapable ---

func (p *Plugin) HostDataRoots() []string {
	if p.svc.Host == nil {
		return nil
	}
	return []string{p.defaultGrokHome()}
}

func (p *Plugin) HostExtensionsDirs() []string { return nil }

func (p *Plugin) IsInstanceLocalStateReady(profileDir string) bool {
	return hostenv.FileExistsRegular(filepath.Join(profileDir, "auth.json"))
}

func (p *Plugin) PreflightInstance(_ context.Context, _ spi.ManagedInstance, acc *spi.StoredAccount) []spi.InstancePreflightCheck {
	if acc != nil && acc.RequiresReauth {
		return []spi.InstancePreflightCheck{{
			Key: "grok_auth", Label: i18n.T("grok.authTitle"), Status: "block", Message: i18n.T("grok.authExpiredRelogin"),
		}}
	}
	return nil
}

func (p *Plugin) PrepareInstanceLaunch(ctx context.Context, req spi.InstanceLaunchPrepReq) (spi.InstanceLaunchSpec, error) {
	if err := os.MkdirAll(req.Instance.ProfileDir, 0o700); err != nil {
		return spi.InstanceLaunchSpec{}, err
	}
	env := append([]string{"GROK_HOME=" + req.Instance.ProfileDir}, req.ProxyEnv...)
	authPath := filepath.Join(req.Instance.ProfileDir, "auth.json")
	if req.BoundAccount != nil && !req.UnboundBootstrap {
		pl := decodePayload(*req.BoundAccount)
		creds := p.openCredentials(*req.BoundAccount)
		if pl.AuthMode == AuthModeAPIKey {
			if creds.APIKey == "" {
				return spi.InstanceLaunchSpec{}, errors.New(i18n.T("grok.boundAPIKeyMissing"))
			}
			// 清空隔离目录 auth.json，避免 OAuth 会话覆盖 XAI_API_KEY
			if err := persistence.AtomicWriteFile(authPath, []byte("{}\n"), 0o600); err != nil {
				return spi.InstanceLaunchSpec{}, err
			}
			if err := writeAPIKeyConfigTOML(req.Instance.ProfileDir, pl.APIBaseURL, pl.APIModel); err != nil {
				return spi.InstanceLaunchSpec{}, err
			}
			env = append(env, "XAI_API_KEY="+creds.APIKey)
		} else {
			var refreshErr error
			pl, creds, refreshErr = p.ensureFreshOAuthForSwitch(ctx, *req.BoundAccount, pl, creds)
			if refreshErr != nil {
				return spi.InstanceLaunchSpec{}, refreshErr
			}
			if creds.AccessToken == "" {
				return spi.InstanceLaunchSpec{}, errors.New(i18n.T("grok.boundOAuthMissingToken"))
			}
			if err := writeAuthRegistryEntry(authPath, pl, creds); err != nil {
				return spi.InstanceLaunchSpec{}, err
			}
		}
	}

	exe := p.ResolveExecutable(req.CustomPaths)
	return spi.InstanceLaunchSpec{
		UseTerminal: true,
		ExePath:     spi.NonEmptyOr(exe.ExePath, "grok"), Args: req.ExtraArgs,
		WorkDir:            req.Instance.WorkDir,
		ExtraEnv:           env,
		RemoveEnv:          req.ProxyRemoveEnv,
		SkipEditorPrefSync: true,
	}, nil
}

func (p *Plugin) ReconcileInstanceWriteback(ctx context.Context, profileDir string, acc spi.StoredAccount) bool {
	pl := decodePayload(acc)
	if pl.AuthMode == AuthModeAPIKey {
		return false
	}
	entry := readActiveAuthEntry(filepath.Join(profileDir, "auth.json"))
	if entry == nil {
		return false
	}
	newKey := hostenv.FirstString(entry, "key")
	if newKey == "" {
		return false
	}
	creds := p.openCredentials(acc)
	if newKey == creds.AccessToken {
		return false
	}
	creds.AccessToken = newKey
	if rt := hostenv.FirstString(entry, "refresh_token"); rt != "" {
		creds.RefreshToken = rt
	}
	sealed := p.sealCredentials(creds)
	_, err := p.svc.Store.ApplyAccountMutation(ctx, acc.ID, spi.AccountMutation{CredentialsSealed: &sealed})
	return err == nil
}

// --- TransferCapable & CockpitImportCapable ---

func (p *Plugin) ImportAliases() []string {
	return []string{"grok"}
}

func (p *Plugin) CockpitGroupConfigKeys() []string {
	return []string{"grok_groups"}
}

func (p *Plugin) DedupeImportKey(cmd spi.UpsertAccountCmd) string {
	pl, _ := hostenv.UnmarshalJSON[Payload](cmd.Payload)
	if pl.AuthMode == AuthModeAPIKey {
		return strings.ToLower("apikey:" + spi.NonEmptyOr(cmd.ID, cmd.Identity))
	}
	return strings.ToLower(spi.NonEmptyOr(pl.PrincipalID, spi.NonEmptyOr(pl.UserID, spi.NonEmptyOr(pl.Email, cmd.Identity))))
}

func (p *Plugin) SanitizeExportAccount(acc spi.PortableAccount, _ string) spi.PortableAccount {
	return acc
}

func (p *Plugin) ClaimImportItem(raw map[string]any, hint string) (spi.UpsertAccountCmd, bool, error) {
	lowHint := strings.ToLower(strings.TrimSpace(hint))
	// 支持官方 ~/.grok/auth.json 注册表包装及裸 xai- API Key 自动识别
	if rawTok := hostenv.FirstString(raw, "raw_token"); strings.HasPrefix(rawTok, "xai-") {
		raw = map[string]any{"auth_mode": AuthModeAPIKey, "api_key": rawTok}
	}
	if entry, ok := raw[defaultAuthRegistryKey].(map[string]any); ok {
		raw = entry
	}
	authMode := strings.ToLower(hostenv.FirstString(raw, "auth_mode", "authMode"))
	apiKey := hostenv.FirstString(raw, "api_key", "apiKey")
	accessTok := hostenv.FirstString(raw, "access_token", "accessToken", "key")
	refreshTok := hostenv.FirstString(raw, "refresh_token", "refreshToken")

	if authMode == AuthModeAPIKey || (apiKey != "" && lowHint == PlatformID) {
		if apiKey == "" {
			return spi.UpsertAccountCmd{}, false, nil
		}
		email := spi.NonEmptyOr(hostenv.FirstString(raw, "email"), maskAPIKeyLabel(apiKey))
		pl := Payload{
			Email:      email,
			AuthMode:   AuthModeAPIKey,
			APIBaseURL: hostenv.FirstString(raw, "api_base_url", "apiBaseUrl"),
			APIModel:   hostenv.FirstString(raw, "api_model", "apiModel"),
			PlanType:   "API_KEY",
		}
		idSeed := spi.NonEmptyOr(hostenv.FirstString(raw, "id"), "grok_api_"+spi.RandomHex(6))
		return spi.UpsertAccountCmd{
			ID:                idSeed,
			Platform:          PlatformID,
			Identity:          email,
			DisplayName:       email,
			Tags:              hostenv.ExtractStringSlice(raw, "tags"),
			Notes:             hostenv.FirstString(raw, "notes"),
			CredentialsSealed: p.sealCredentials(Credentials{APIKey: apiKey}),
			Payload:           hostenv.MustMarshalJSON(pl),
			CreatedAt:         hostenv.ParseTimestampMs(raw["created_at"]),
			LastUsedAt:        hostenv.ParseTimestampMs(raw["last_used"]),
		}, true, nil
	}

	if accessTok == "" && refreshTok == "" {
		return spi.UpsertAccountCmd{}, false, nil
	}
	if lowHint != "" && lowHint != PlatformID && lowHint != "auto" {
		if hostenv.FirstString(raw, "oidc_client_id", "oidc_issuer", "principal_id") == "" {
			return spi.UpsertAccountCmd{}, false, nil
		}
	}
	if hostenv.FirstString(raw, "github_access_token", "windsurf_api_key", "devin_auth1_token") != "" {
		return spi.UpsertAccountCmd{}, false, nil
	}

	email := spi.NonEmptyOr(hostenv.FirstString(raw, "email"), "unknown@grok.local")
	pl := Payload{
		Email:         email,
		AuthMode:      AuthModeOAuth,
		FirstName:     hostenv.FirstString(raw, "first_name", "firstName"),
		LastName:      hostenv.FirstString(raw, "last_name", "lastName"),
		UserID:        hostenv.FirstString(raw, "user_id", "userId"),
		PrincipalID:   hostenv.FirstString(raw, "principal_id", "principalId"),
		PrincipalType: hostenv.FirstString(raw, "principal_type", "principalType"),
		TeamID:        hostenv.FirstString(raw, "team_id", "teamId"),
		OIDCIssuer:    spi.NonEmptyOr(hostenv.FirstString(raw, "oidc_issuer", "oidcIssuer"), defaultOIDCIssuer),
		OIDCClientID:  spi.NonEmptyOr(hostenv.FirstString(raw, "oidc_client_id", "oidcClientId"), defaultOIDCClientID),
		TokenEndpoint: spi.NonEmptyOr(hostenv.FirstString(raw, "token_endpoint", "tokenEndpoint"), defaultTokenEndpoint),
		PlanType:      hostenv.FirstString(raw, "plan_type", "planType"),
	}
	if expMs := hostenv.ParseTimestampMs(raw["expires_at"]); expMs > 0 {
		pl.ExpiresAt = expMs / 1000
	}
	idSeed := spi.NonEmptyOr(hostenv.FirstString(raw, "id"), "grok_"+strings.ToLower(spi.NonEmptyOr(pl.PrincipalID, email)))
	return spi.UpsertAccountCmd{
		ID:                idSeed,
		Platform:          PlatformID,
		Identity:          email,
		DisplayName:       email,
		Tags:              hostenv.ExtractStringSlice(raw, "tags"),
		Notes:             hostenv.FirstString(raw, "notes"),
		CredentialsSealed: p.sealCredentials(Credentials{AccessToken: accessTok, RefreshToken: refreshTok, IDToken: hostenv.FirstString(raw, "id_token", "idToken"), TokenType: "Bearer"}),
		Payload:           hostenv.MustMarshalJSON(pl),
		ImportRefKeys:     []string{pl.PrincipalID, pl.UserID, email, hostenv.FirstString(raw, "id")},
		CreatedAt:         hostenv.ParseTimestampMs(raw["created_at"]),
		LastUsedAt:        hostenv.ParseTimestampMs(raw["last_used"]),
	}, true, nil
}

func extractGrokJSONItems(trimmed string) []map[string]any {
	var anyVal any
	if json.Unmarshal([]byte(trimmed), &anyVal) != nil {
		return nil
	}
	var rawList []any
	switch x := anyVal.(type) {
	case []any:
		rawList = x
	case map[string]any:
		if arr, ok := x["accounts"].([]any); ok {
			rawList = arr
		} else {
			return []map[string]any{x}
		}
	}
	items := make([]map[string]any, 0, len(rawList))
	for _, el := range rawList {
		if m, ok := el.(map[string]any); ok {
			items = append(items, m)
		}
	}
	return items
}

func (p *Plugin) ImportTokens(ctx context.Context, text string) (int, int, error) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return 0, 0, errors.New(i18n.T("grok.pastePrompt"))
	}
	var cmds []spi.UpsertAccountCmd
	var apiKeyAdded int
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		for _, it := range extractGrokJSONItems(trimmed) {
			if cmd, ok, err := p.ClaimImportItem(it, PlatformID); err == nil && ok {
				cmds = append(cmds, cmd)
			}
		}
	} else {
		var err error
		cmds, apiKeyAdded, err = p.parseGrokLineTokens(ctx, trimmed)
		if err != nil {
			return apiKeyAdded, 0, err
		}
	}
	if len(cmds) == 0 && apiKeyAdded == 0 {
		return 0, 0, errors.New(i18n.T("grok.unrecognizedCred"))
	}
	added, updated := apiKeyAdded, 0
	for _, cmd := range cmds {
		_, isNew, err := p.svc.Store.UpsertAccount(ctx, cmd)
		if err != nil {
			return added, updated, err
		}
		if isNew {
			added++
		} else {
			updated++
		}
	}
	return added, updated, nil
}

func (p *Plugin) parseGrokLineTokens(ctx context.Context, trimmed string) ([]spi.UpsertAccountCmd, int, error) {
	var cmds []spi.UpsertAccountCmd
	var apiKeyAdded int
	for _, line := range strings.Split(trimmed, "\n") {
		tok := strings.TrimSpace(line)
		if tok == "" {
			continue
		}
		if strings.HasPrefix(tok, "xai-") {
			if _, err := p.AddAPIKeyAccount(ctx, tok, "", "", ""); err != nil {
				return cmds, apiKeyAdded, err
			}
			apiKeyAdded++
			continue
		}
		if cmd, ok, err := p.ClaimImportItem(map[string]any{"access_token": tok}, PlatformID); err == nil && ok {
			cmds = append(cmds, cmd)
		}
	}
	return cmds, apiKeyAdded, nil
}
