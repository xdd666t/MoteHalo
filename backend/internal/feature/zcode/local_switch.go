package zcode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
)

const (
	credentialsFileName = "credentials.json"
	configFileName      = "config.json"
	settingsFileName    = "setting.json"
)

func readJSONMapFile(path string) (map[string]any, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]any{}, nil
		}
		return nil, err
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return map[string]any{}, nil
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	if m == nil {
		m = map[string]any{}
	}
	return m, nil
}

func writeJSONMapAtomic(path string, m map[string]any) error {
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return persistence.AtomicWriteFile(path, append(raw, '\n'), 0o600)
}

func (p *Plugin) defaultSettingsPath() string {
	return filepath.Join(p.svc.Host.HomeDir(), ".zcode", "v2", settingsFileName)
}

func (p *Plugin) defaultV2Dir() string {
	home := p.svc.Host.HomeDir()
	def := filepath.Join(home, ".zcode", "v2")
	if m, err := readJSONMapFile(filepath.Join(def, settingsFileName)); err == nil {
		if base := hostenv.FirstString(m, "dataBaseDir"); base != "" {
			return filepath.Join(base, ".zcode", "v2")
		}
	}
	return def
}

func (p *Plugin) defaultElectronUserDataDir() string {
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(p.svc.Host.HomeDir(), "Library", "Application Support", "ZCode")
	case "linux":
		return filepath.Join(p.svc.Host.HomeDir(), ".config", "ZCode")
	default:
		return filepath.Join(p.svc.Host.AppDataDir(), "ZCode")
	}
}

func readTeamPlanFromSettings(settingsPath string) *TeamPlan {
	m, err := readJSONMapFile(settingsPath)
	if err != nil {
		return nil
	}
	if hostenv.FirstString(m, "providerFamilyDomain") != PartitionBigModel {
		return nil
	}
	sels, _ := m["providerFamilyConnectionSelections"].(map[string]any)
	bm, _ := sels["bigmodel"].(map[string]any)
	if bm == nil || hostenv.FirstString(bm, "kind") != "team-coding-plan" {
		return nil
	}
	orgID := hostenv.FirstString(bm, "organizationId")
	projID := hostenv.FirstString(bm, "projectId")
	if orgID == "" || projID == "" {
		return nil
	}
	return &TeamPlan{OrganizationID: orgID, ProjectID: projID}
}

func (p *Plugin) readAccountFromCredentialsMap(rawMap map[string]any, credsPath, settingsPath string) (Payload, Credentials, error) {
	home := p.svc.Host.HomeDir()
	var credsStore spi.CredentialStore
	if p.svc.Host != nil {
		credsStore = p.svc.Host.Creds()
	}
	v2Cache := map[string][32]byte{}
	getVal := func(key string) (string, bool, error) {
		raw, ok := rawMap[key].(string)
		if !ok || strings.TrimSpace(raw) == "" {
			return "", false, nil
		}
		plain, err := decryptCredentialValue(raw, credsPath, home, credsStore, v2Cache)
		if err != nil {
			return "", false, err
		}
		return strings.TrimSpace(plain), true, nil
	}

	providerRaw, _, err := getVal(activeProviderKey)
	if err != nil {
		return Payload{}, Credentials{}, err
	}
	provider := NormalizeProvider(providerRaw)
	if providerRaw == "" {
		if _, ok := rawMap["oauth:zai:access_token"]; ok {
			provider = PartitionZai
		} else if _, ok := rawMap["oauth:bigmodel:access_token"]; ok {
			provider = PartitionBigModel
		}
	}
	accessTok, okAccess, err := getVal("oauth:" + provider + ":access_token")
	if err != nil {
		return Payload{}, Credentials{}, err
	}
	zcodeJWT, okJWT, err := getVal(zcodeJWTKey)
	if err != nil {
		return Payload{}, Credentials{}, err
	}
	if !okAccess || !okJWT || accessTok == "" || zcodeJWT == "" {
		return Payload{}, Credentials{}, errors.New(i18n.T("zcode.localCredMissingOAuth"))
	}
	refreshTok, _, _ := getVal("oauth:" + provider + ":refresh_token")
	userInfoRawStr, _, _ := getVal("oauth:" + provider + ":user_info")

	pl := Payload{
		Provider: provider,
		AuthMode: AuthModeOAuth,
	}
	if userInfoRawStr != "" {
		var info map[string]any
		if json.Unmarshal([]byte(userInfoRawStr), &info) == nil {
			applyUserInfoMap(&pl, info)
		}
	}
	if pl.UserID == "" {
		pl.UserID = extractJWTSubject(zcodeJWT)
	}
	if provider == PartitionBigModel && settingsPath != "" {
		pl.TeamPlan = readTeamPlanFromSettings(settingsPath)
	}
	return pl, Credentials{
		AccessToken:   accessTok,
		RefreshToken:  refreshTok,
		ZCodeJWTToken: zcodeJWT,
	}, nil
}

func readAPIKeyAccountsFromConfig(configPath string) []struct {
	Provider string
	APIKey   string
} {
	root, err := readJSONMapFile(configPath)
	if err != nil {
		return nil
	}
	provs, _ := root["provider"].(map[string]any)
	if provs == nil {
		return nil
	}
	var out []struct {
		Provider string
		APIKey   string
	}
	for _, spec := range []struct {
		prov string
		id   string
	}{
		{PartitionBigModel, bigModelAPIKeyProviderID},
		{PartitionZai, zaiAPIKeyProviderID},
	} {
		pm, _ := provs[spec.id].(map[string]any)
		opts, _ := pm["options"].(map[string]any)
		key := hostenv.FirstString(opts, "apiKey")
		if key != "" {
			out = append(out, struct {
				Provider string
				APIKey   string
			}{Provider: spec.prov, APIKey: key})
		}
	}
	return out
}

func ensureSubMap(root map[string]any, key string) map[string]any {
	if existing, ok := root[key].(map[string]any); ok {
		return existing
	}
	sub := map[string]any{}
	root[key] = sub
	return sub
}

func defaultAPIKeyModels() map[string]any {
	return map[string]any{
		"GLM-5.2": map[string]any{
			"limit":      map[string]any{"context": 1_000_000},
			"modalities": map[string]any{"input": []string{"text"}, "output": []string{"text"}},
		},
		"GLM-5-Turbo": map[string]any{
			"name":       "glm-5-turbo",
			"reasoning":  map[string]any{"enabled": true, "variants": []string{"enabled", "off"}, "defaultVariant": "enabled"},
			"limit":      map[string]any{"context": 200_000, "output": 64_000},
			"modalities": map[string]any{"input": []string{"text"}, "output": []string{"text"}},
		},
	}
}

func writeAPIKeyToConfig(configPath, provider, apiKey string) error {
	provider = NormalizeProvider(provider)
	providerID := zaiAPIKeyProviderID
	displayName := "Z.ai - API Key"
	baseURL := zaiAPIAnthropicBaseURL
	if provider == PartitionBigModel {
		providerID = bigModelAPIKeyProviderID
		displayName = "Bigmodel - API Key"
		baseURL = bigModelAnthropicBaseURL
	}
	root, err := readJSONMapFile(configPath)
	if err != nil {
		return err
	}
	provs := ensureSubMap(root, "provider")
	cfg := ensureSubMap(provs, providerID)
	cfg["name"] = displayName
	cfg["kind"] = "anthropic"
	cfg["enabled"] = true
	cfg["source"] = "custom"
	cfg["updatedAt"] = time.Now().UnixMilli()
	delete(cfg, "systemDisabledReason")
	if _, ok := cfg["models"].(map[string]any); !ok {
		cfg["models"] = defaultAPIKeyModels()
	}
	opts := ensureSubMap(cfg, "options")
	opts["apiKey"] = apiKey
	opts["baseURL"] = baseURL
	return writeJSONMapAtomic(configPath, root)
}

func buildProfileForCredentials(pl Payload, creds Credentials) (map[string]any, error) {
	if pl.Provider == PartitionBigModel {
		if raw, ok := pl.UserInfoRaw.(map[string]any); ok {
			if hostenv.FirstString(raw, "id") != "" && hostenv.FirstString(raw, "username") != "" && hostenv.FirstString(raw, "displayName") != "" {
				return raw, nil
			}
		}
		uid := spi.NonEmptyOr(extractJWTSubject(creds.ZCodeJWTToken), pl.UserID)
		if uid == "" {
			uid = spi.NonEmptyOr(pl.Email, "bigmodel_user")
		}
		name := spi.NonEmptyOr(pl.DisplayName, spi.NonEmptyOr(pl.Email, uid))
		prof := map[string]any{
			"id":          uid,
			"username":    name,
			"displayName": name,
			"email":       pl.Email,
		}
		if pl.AvatarURL != "" {
			prof["avatarUrl"] = pl.AvatarURL
		}
		if pl.UserInfoRaw != nil {
			prof["rawProfile"] = pl.UserInfoRaw
		}
		return prof, nil
	}
	if raw, ok := pl.UserInfoRaw.(map[string]any); ok && len(raw) > 0 {
		return raw, nil
	}
	return map[string]any{
		"user_id": pl.UserID,
		"email":   pl.Email,
		"name":    pl.DisplayName,
		"avatar":  pl.AvatarURL,
	}, nil
}

func (p *Plugin) writeOAuthToCredentials(credsPath string, pl Payload, creds Credentials) error {
	provider := NormalizeProvider(pl.Provider)
	home := p.svc.Host.HomeDir()
	prof, err := buildProfileForCredentials(pl, creds)
	if err != nil {
		return err
	}
	profBytes, err := json.Marshal(prof)
	if err != nil {
		return err
	}
	values, err := readJSONMapFile(credsPath)
	if err != nil {
		return err
	}
	for _, prov := range []string{"zai", "bigmodel", "zai_cn"} {
		for _, suffix := range []string{"access_token", "refresh_token", "user_info"} {
			delete(values, "oauth:"+prov+":"+suffix)
		}
	}
	if provider == PartitionBigModel {
		delete(values, "oauth:linked_bigmodel")
	}
	putEnc := func(k, v string) error {
		enc, encErr := encryptCredentialV1(v, home)
		if encErr != nil {
			return encErr
		}
		values[k] = enc
		return nil
	}
	if err := putEnc(activeProviderKey, provider); err != nil {
		return err
	}
	if err := putEnc("oauth:"+provider+":access_token", creds.AccessToken); err != nil {
		return err
	}
	if creds.RefreshToken != "" {
		if err := putEnc("oauth:"+provider+":refresh_token", creds.RefreshToken); err != nil {
			return err
		}
	}
	if err := putEnc("oauth:"+provider+":user_info", string(profBytes)); err != nil {
		return err
	}
	if err := putEnc(zcodeJWTKey, creds.ZCodeJWTToken); err != nil {
		return err
	}
	return writeJSONMapAtomic(credsPath, values)
}

func writeSettingsForAccount(settingsPath string, pl Payload) error {
	root, err := readJSONMapFile(settingsPath)
	if err != nil {
		return err
	}
	provider := NormalizeProvider(pl.Provider)
	curDomain := hostenv.FirstString(root, "providerFamilyDomain")
	modes := ensureSubMap(root, "modelProviderFamilyModes")
	preserveDomain := false
	if pl.AuthMode == AuthModeOAuth && curDomain != "" {
		if curDomain == provider {
			preserveDomain = true
		} else if strings.EqualFold(hostenv.FirstString(modes, curDomain), "apiKey") {
			preserveDomain = true
		}
	}
	bumpCAS := func() {
		prev, _ := hostenv.JSONInt64Field(root, "providerFamilyDomainUpdatedAt")
		next := time.Now().UnixMilli()
		if next <= prev {
			next = prev + 1
		}
		root["providerFamilyDomainUpdatedAt"] = next
		root["providerFamilyDomainMigrated"] = true
	}
	if !preserveDomain {
		root["providerFamilyDomain"] = provider
		bumpCAS()
	}
	if pl.AuthMode == AuthModeAPIKey {
		modes[provider] = "apiKey"
	} else {
		modes[provider] = "oauth"
	}
	if pl.AuthMode == AuthModeOAuth && provider == PartitionBigModel {
		if sels, ok := root["providerFamilyConnectionSelections"].(map[string]any); ok {
			if bm, ok := sels["bigmodel"].(map[string]any); ok && hostenv.FirstString(bm, "kind") == "team-coding-plan" {
				if pl.TeamPlan == nil {
					sels["bigmodel"] = map[string]any{"kind": "individual-coding-plan"}
					bumpCAS()
				} else if hostenv.FirstString(bm, "organizationId") != pl.TeamPlan.OrganizationID ||
					hostenv.FirstString(bm, "projectId") != pl.TeamPlan.ProjectID {
					delete(sels, "bigmodel")
					bumpCAS()
				}
			}
		}
	}
	return writeJSONMapAtomic(settingsPath, root)
}

func (p *Plugin) injectAccountIntoDirs(v2Dir, settingsPath string, acc spi.StoredAccount) (string, error) {
	pl := decodePayload(acc)
	creds := p.openCredentials(acc)
	var target string
	if pl.AuthMode == AuthModeAPIKey {
		if creds.APIKey == "" {
			return "", errors.New(i18n.T("zcode.apiKeyMissing"))
		}
		cfgPath := filepath.Join(v2Dir, configFileName)
		if err := writeAPIKeyToConfig(cfgPath, pl.Provider, creds.APIKey); err != nil {
			return "", err
		}
		target = i18n.T("zcode.wroteConfigAndSettingPrefix") + providerDisplayName(pl.Provider) + " API Key)"
	} else {
		if creds.AccessToken == "" || creds.ZCodeJWTToken == "" {
			return "", errors.New(i18n.T("zcode.missingOAuthReauth"))
		}
		credsPath := filepath.Join(v2Dir, credentialsFileName)
		if err := p.writeOAuthToCredentials(credsPath, pl, creds); err != nil {
			return "", err
		}
		target = i18n.T("zcode.wroteEncryptedCredPrefix") + providerDisplayName(pl.Provider) + ")"
	}
	if err := writeSettingsForAccount(settingsPath, pl); err != nil {
		return "", err
	}
	return target, nil
}

func (p *Plugin) SwitchAccount(ctx context.Context, acc spi.StoredAccount, opts spi.SwitchOptions) (spi.SwitchResult, error) {
	pl := decodePayload(acc)
	label := spi.NonEmptyOr(acc.DisplayName, spi.NonEmptyOr(pl.Email, acc.Identity))
	taskID := opts.OperationID
	v2Dir := p.defaultV2Dir()
	settingsPath := p.defaultSettingsPath()
	credsPath := filepath.Join(v2Dir, credentialsFileName)
	cfgPath := filepath.Join(v2Dir, configFileName)

	p.svc.SwitchSafety.EmitStage(taskID, 1, 3, label, i18n.T("zcode.stageSnapshot"))
	snapID := p.svc.SwitchSafety.CaptureSnapshot(PlatformID, []string{credsPath, cfgPath, settingsPath}, nil)

	shouldRestart := opts.ShouldRestartClient()
	if shouldRestart {
		p.svc.SwitchSafety.EmitStage(taskID, 2, 3, label, i18n.T("zcode.stageClosing"))
		if stopErr := p.StopClient(ctx, ""); stopErr != nil {
			return spi.SwitchResult{SnapshotID: snapID}, fmt.Errorf("%s: %w", i18n.T("zcode.closeClientFailed"), stopErr)
		}
	}
	p.svc.SwitchSafety.EmitStage(taskID, 3, 3, label, i18n.T("zcode.stageWriting"))
	target, err := p.injectAccountIntoDirs(v2Dir, settingsPath, acc)
	if err != nil {
		return spi.SwitchResult{SnapshotID: snapID, RollbackSafe: true}, err
	}
	var restarted bool
	var restartWarn string
	if shouldRestart {
		if err := p.svc.SwitchSafety.WaitSwitchCooldown(ctx, taskID, label); err != nil {
			return spi.SwitchResult{SnapshotID: snapID, RollbackSafe: true}, err
		}
		p.svc.SwitchSafety.EmitPhase(taskID, "launch_client", label, i18n.T("zcode.stageStarting"))
		if lErr := p.LaunchClient(ctx, ""); lErr != nil {
			restartWarn = lErr.Error()
		} else {
			restarted = true
		}
	}
	return spi.SwitchResult{
		Platform:      PlatformID,
		AccountID:     acc.ID,
		AccountLabel:  label,
		SnapshotID:    snapID,
		WrittenTarget: target,
		Restarted:     restarted,
		RestartWarn:   restartWarn,
	}, nil
}

func (p *Plugin) ImportLocal(ctx context.Context, _ string) ([]spi.UpsertAccountCmd, error) {
	v2Dir := p.defaultV2Dir()
	credsPath := filepath.Join(v2Dir, credentialsFileName)
	cfgPath := filepath.Join(v2Dir, configFileName)
	settingsPath := p.defaultSettingsPath()

	var out []spi.UpsertAccountCmd
	var oauthErr error
	if hostenv.FileExistsRegular(credsPath) {
		if rawMap, err := readJSONMapFile(credsPath); err == nil {
			if pl, creds, err := p.readAccountFromCredentialsMap(rawMap, credsPath, settingsPath); err == nil {
				var quotaRaw json.RawMessage
				if q, qErr := p.fetchQuota(ctx, pl, creds); qErr == nil {
					pl.PlanType = spi.NonEmptyOr(q.Plan, pl.PlanType)
					quotaRaw = hostenv.MustMarshalJSON(q)
				}
				identity := spi.NonEmptyOr(pl.Email, spi.NonEmptyOr(pl.DisplayName, spi.NonEmptyOr(pl.UserID, pl.Provider+"_local")))
				out = append(out, spi.UpsertAccountCmd{
					ID:                zcodeAccountID(pl.Provider, pl.UserID, identity),
					Platform:          PlatformID,
					PartitionKey:      pl.Provider,
					Identity:          identity,
					DisplayName:       spi.NonEmptyOr(pl.DisplayName, identity),
					CredentialsSealed: p.sealCredentials(creds),
					Payload:           hostenv.MustMarshalJSON(pl),
					Quota:             quotaRaw,
					LastRefreshedAt:   time.Now().UnixMilli(),
					SetActive:         true,
				})
			} else {
				oauthErr = err
			}
		}
	}
	for _, ak := range readAPIKeyAccountsFromConfig(cfgPath) {
		pl := Payload{
			Provider:    ak.Provider,
			AuthMode:    AuthModeAPIKey,
			DisplayName: fmt.Sprintf("%s API Key %s", providerDisplayName(ak.Provider), maskAPIKeyHint(ak.APIKey)),
			PlanType:    "API Key",
			APIKeyHint:  maskAPIKeyHint(ak.APIKey),
		}
		out = append(out, spi.UpsertAccountCmd{
			ID:                zcodeAPIKeyAccountID(ak.Provider, ak.APIKey),
			Platform:          PlatformID,
			PartitionKey:      ak.Provider,
			Identity:          pl.DisplayName,
			DisplayName:       pl.DisplayName,
			CredentialsSealed: p.sealCredentials(Credentials{APIKey: ak.APIKey}),
			Payload:           hostenv.MustMarshalJSON(pl),
			LastRefreshedAt:   time.Now().UnixMilli(),
			SetActive:         len(out) == 0,
		})
	}
	if len(out) == 0 {
		if oauthErr != nil {
			return nil, oauthErr
		}
		return nil, errors.New(i18n.T("zcode.localCredNotFound", v2Dir))
	}
	return out, nil
}

func (p *Plugin) ReconcileClient(ctx context.Context, accs []spi.StoredAccount, activeID string) (spi.ClientStatus, string) {
	var custom map[string]string
	if p.svc.Store != nil {
		custom = p.svc.Store.GetGlobalSettings(ctx).CustomClientPaths
	}
	exe := p.ResolveExecutable(custom)
	v2Dir := p.defaultV2Dir()
	credsPath := filepath.Join(v2Dir, credentialsFileName)
	cfgPath := filepath.Join(v2Dir, configFileName)
	detected := exe.ExePath != "" || hostenv.FileExistsRegular(credsPath) || hostenv.FileExistsRegular(cfgPath)
	running := p.svc.Host != nil && p.svc.Host.Launcher().IsAnyMatchingRunning(zcodeProcessNames(), []string{"ZCode.app/"})
	st := spi.ClientStatus{
		Platform:        PlatformID,
		DisplayName:     "ZCode",
		Detected:        detected,
		Running:         running,
		CredentialPath:  credsPath,
		ClientExePath:   exe.ExePath,
		ClientExeExists: exe.ExePath != "",
		InstallKind:     exe.InstallKind,
		ActiveAccountID: activeID,
	}
	if matched, ok := p.matchDiskOAuthAccount(credsPath, accs); ok {
		st.ActiveAccountID = matched.ID
		st.ActiveLabel = spi.NonEmptyOr(matched.DisplayName, matched.Identity)
		st.DiskMatched = true
		return st, matched.ID
	}
	return st, activeID
}

func (p *Plugin) matchDiskOAuthAccount(credsPath string, accs []spi.StoredAccount) (spi.StoredAccount, bool) {
	if !hostenv.FileExistsRegular(credsPath) {
		return spi.StoredAccount{}, false
	}
	rawMap, err := readJSONMapFile(credsPath)
	if err != nil {
		return spi.StoredAccount{}, false
	}
	pl, creds, err := p.readAccountFromCredentialsMap(rawMap, credsPath, p.defaultSettingsPath())
	if err != nil {
		return spi.StoredAccount{}, false
	}
	for _, a := range accs {
		apl := decodePayload(a)
		if apl.AuthMode != AuthModeOAuth || apl.Provider != pl.Provider {
			continue
		}
		ac := p.openCredentials(a)
		if ac.ZCodeJWTToken == creds.ZCodeJWTToken || (ac.AccessToken != "" && ac.AccessToken == creds.AccessToken) {
			return a, true
		}
	}
	return spi.StoredAccount{}, false
}
