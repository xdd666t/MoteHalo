package t3code

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
)

const (
	bindingsMetaFile       = "t3code_motehalo_bindings.json"
	legacyCockpitMetaFile  = "t3code_cockpit_bindings.json"
)

type persistedProviderBinding struct {
	Driver    string `json:"driver"`
	AccountID string `json:"accountId"`
	UpdatedAt int64  `json:"updatedAt"`
	Unlinked  bool   `json:"unlinked,omitempty"`
}

func (p *Plugin) resolveStateDirForInstance(ctx context.Context, t3InstanceID string) (string, string, error) {
	id := strings.TrimSpace(t3InstanceID)
	if id == "" || id == "__default__" {
		return "__default__", p.defaultStateDir(), nil
	}
	if p.svc.Store != nil {
		insts, err := p.svc.Store.ListInstances(ctx)
		if err == nil {
			for _, inst := range insts {
				if inst.ID == id {
					return id, stateDirForInstanceRoot(inst.ProfileDir), nil
				}
			}
		}
	}
	return "", "", fmt.Errorf("%s", i18n.T("t3code.instanceNotFound", id))
}

func loadPersistedBindings(stateDir string) map[string]persistedProviderBinding {
	out := make(map[string]persistedProviderBinding)
	for _, name := range []string{legacyCockpitMetaFile, bindingsMetaFile} {
		raw, err := os.ReadFile(filepath.Join(stateDir, name))
		if err != nil {
			continue
		}
		var m map[string]persistedProviderBinding
		if json.Unmarshal(raw, &m) == nil {
			for k, v := range m {
				out[k] = v
			}
		}
	}
	return out
}

func savePersistedBindings(stateDir string, bindings map[string]persistedProviderBinding) error {
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(bindings, "", "  ")
	if err != nil {
		return err
	}
	return persistence.AtomicWriteFile(filepath.Join(stateDir, bindingsMetaFile), append(raw, '\n'), 0o600)
}

func readT3SettingsMap(stateDir string) (map[string]any, error) {
	path := settingsJSONPath(stateDir)
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]any{}, nil
		}
		return nil, fmt.Errorf("%s: %w", i18n.T("t3code.readSettingsFailed"), err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.T("t3code.parseSettingsFailed"), err)
	}
	if doc == nil {
		doc = map[string]any{}
	}
	return doc, nil
}

func writeT3SettingsMap(stateDir string, doc map[string]any) error {
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	return persistence.AtomicWriteFile(settingsJSONPath(stateDir), append(raw, '\n'), 0o600)
}

func codexShadowDir(stateDir, instanceID string) string {
	return filepath.Join(stateDir, "providers", driverCodex, instanceID, "shadow")
}

func antigravityProfileDir(stateDir, instanceID string) string {
	sum := sha256.Sum256([]byte(instanceID))
	return filepath.Join(stateDir, "providers", driverAntigravity, hex.EncodeToString(sum[:]))
}

func validateProviderInstanceID(id string) error {
	id = strings.TrimSpace(id)
	if id == "" || id == "." || id == ".." || strings.ContainsAny(id, `/\`) {
		return errors.New(i18n.T("t3code.invalidProviderInstanceID"))
	}
	return nil
}

func readProviderRuntimeCache(stateDir, instanceID string) (authStatus, msg string) {
	cachePath := filepath.Join(filepath.Dir(stateDir), "caches", instanceID+".json")
	raw, err := os.ReadFile(cachePath)
	if err != nil {
		return "", ""
	}
	var doc map[string]any
	if json.Unmarshal(raw, &doc) != nil {
		return "", ""
	}
	if authObj, ok := doc["auth"].(map[string]any); ok {
		authStatus = hostenv.FirstString(authObj, "status")
	}
	msg = hostenv.FirstString(doc, "message", "status")
	return authStatus, msg
}

func (p *Plugin) ListProviderWorkspace(ctx context.Context, t3InstanceID string) (ProviderWorkspaceView, error) {
	resolvedID, stateDir, err := p.resolveStateDirForInstance(ctx, t3InstanceID)
	if err != nil {
		return ProviderWorkspaceView{}, err
	}
	running := p.svc.Host != nil && p.svc.Host.Launcher() != nil && p.svc.Host.Launcher().IsAnyImageRunning(p.ProcessImageNames(""))
	settings, err := readT3SettingsMap(stateDir)
	if err != nil {
		return ProviderWorkspaceView{}, err
	}
	bindings := loadPersistedBindings(stateDir)
	bindable, peerLookup := p.collectBindablePeerAccounts(ctx, time.Now().UnixMilli())
	rawInstances, _ := settings["providerInstances"].(map[string]any)
	providers := buildProviderInstanceViews(stateDir, rawInstances, bindings, peerLookup)
	return ProviderWorkspaceView{
		T3InstanceID: resolvedID, StateDir: stateDir, T3Running: running,
		Providers: providers, BindableAccounts: bindable,
	}, nil
}

func (p *Plugin) collectBindablePeerAccounts(ctx context.Context, nowMs int64) ([]BindableAccountView, map[string]BindableAccountView) {
	bindable := make([]BindableAccountView, 0)
	peerLookup := make(map[string]BindableAccountView)
	if p.svc.Peers == nil {
		return bindable, peerLookup
	}
	for _, driver := range []string{driverCodex, driverAntigravity} {
		accs, listErr := p.svc.Peers.ListPlatformAccounts(ctx, driver)
		if listErr != nil {
			continue
		}
		for _, a := range accs {
			view := BindableAccountView{
				Platform: driver, AccountID: a.ID, Title: spi.NonEmptyOr(a.DisplayName, a.Identity),
				Subtitle: a.Identity, Health: "healthy",
			}
			if proj, ok := p.svc.Peers.ProjectPlatformAccount(driver, a, nowMs); ok {
				view.Title, view.Subtitle, view.PlanLabel, view.Health, view.RemainingPct = spi.NonEmptyOr(proj.Title, view.Title), proj.Subtitle, proj.PlanLabel, proj.Health, proj.RemainingPct
			}
			bindable = append(bindable, view)
			peerLookup[driver+":"+a.ID] = view
		}
	}
	return bindable, peerLookup
}

func buildProviderInstanceViews(stateDir string, rawInstances map[string]any, bindings map[string]persistedProviderBinding, peerLookup map[string]BindableAccountView) []ProviderInstanceView {
	seen := make(map[string]bool)
	providers := make([]ProviderInstanceView, 0)
	appendOne := func(instID string, entry map[string]any) {
		if seen[instID] {
			return
		}
		seen[instID] = true
		if pv, ok := parseProviderInstanceView(stateDir, instID, entry, bindings, peerLookup); ok {
			providers = append(providers, pv)
		}
	}
	for _, defID := range []string{driverCodex, driverAntigravity} {
		var entry map[string]any
		if rawInstances != nil {
			entry, _ = rawInstances[defID].(map[string]any)
		}
		if entry == nil {
			entry = map[string]any{"driver": defID, "enabled": true}
		}
		appendOne(defID, entry)
	}
	for instID, raw := range rawInstances {
		if entry, ok := raw.(map[string]any); ok {
			appendOne(instID, entry)
		}
	}
	sort.SliceStable(providers, func(i, j int) bool {
		if providers[i].Driver != providers[j].Driver {
			return providers[i].Driver < providers[j].Driver
		}
		return providers[i].InstanceID < providers[j].InstanceID
	})
	return providers
}

func parseProviderInstanceView(stateDir, instID string, entry map[string]any, bindings map[string]persistedProviderBinding, peerLookup map[string]BindableAccountView) (ProviderInstanceView, bool) {
	driver := strings.TrimSpace(hostenv.FirstString(entry, "driver"))
	if driver == "" && (instID == driverCodex || instID == driverAntigravity) {
		driver = instID
	}
	if driver != driverCodex && driver != driverAntigravity {
		return ProviderInstanceView{}, false
	}
	displayName := hostenv.FirstString(entry, "displayName")
	if displayName == "" {
		if driver == driverCodex {
			displayName = "Codex"
		} else {
			displayName = "Antigravity"
		}
	}
	enabled := true
	if b, ok := entry["enabled"].(bool); ok {
		enabled = b
	}
	homePath := ""
	if cfg, ok := entry["config"].(map[string]any); ok {
		homePath = hostenv.FirstString(cfg, "shadowHomePath", "homePath")
	}
	authStatus, statusMsg := readProviderRuntimeCache(stateDir, instID)
	pv := ProviderInstanceView{
		InstanceID: instID, Driver: driver, DisplayName: displayName, Enabled: enabled,
		HomePath: homePath, AuthStatus: authStatus, StatusMessage: statusMsg,
	}
	if b, ok := bindings[instID]; ok && !b.Unlinked && b.Driver == driver {
		pv.BoundAccountID, pv.UpdatedAt = b.AccountID, b.UpdatedAt
		if peer, found := peerLookup[driver+":"+b.AccountID]; found {
			pv.BoundAccountName, pv.BoundPlan, pv.BoundRemaining = peer.Title, peer.PlanLabel, peer.RemainingPct
		}
	}
	return pv, true
}

type BindProviderReq struct {
	T3InstanceID       string `json:"t3InstanceId"`
	ProviderInstanceID string `json:"providerInstanceId"`
	Driver             string `json:"driver"`
	DisplayName        string `json:"displayName"`
	AccountID          string `json:"accountId"`
}

func (p *Plugin) BindProviderAccount(ctx context.Context, req BindProviderReq) (ProviderWorkspaceView, error) {
	driver := strings.ToLower(strings.TrimSpace(req.Driver))
	if driver != driverCodex && driver != driverAntigravity {
		return ProviderWorkspaceView{}, fmt.Errorf("%s", i18n.T("t3code.unsupportedProviderType", req.Driver))
	}
	instID := strings.TrimSpace(req.ProviderInstanceID)
	if instID == "" {
		instID = driver
	}
	if err := validateProviderInstanceID(instID); err != nil {
		return ProviderWorkspaceView{}, err
	}
	if strings.TrimSpace(req.AccountID) == "" {
		return ProviderWorkspaceView{}, errors.New(i18n.T("t3code.selectAccountToBind"))
	}
	if p.svc.Peers == nil {
		return ProviderWorkspaceView{}, errors.New(i18n.T("t3code.catalogNotInit"))
	}

	resolvedT3ID, stateDir, err := p.resolveStateDirForInstance(ctx, req.T3InstanceID)
	if err != nil {
		return ProviderWorkspaceView{}, err
	}
	unlock := p.lockProviderStateDir(stateDir)
	defer unlock()
	acc, found, err := p.svc.Peers.GetPlatformAccount(ctx, driver, req.AccountID)
	if err != nil {
		return ProviderWorkspaceView{}, err
	}
	if !found {
		return ProviderWorkspaceView{}, fmt.Errorf("%s", i18n.T("t3code.providerAccountNotFound", driver, req.AccountID))
	}

	credsMap := hostenv.UnsealJSONMap(p.svc.Host, acc.CredentialsSealed)
	var payloadMap map[string]any
	_ = json.Unmarshal(acc.Payload, &payloadMap)

	settings, err := readT3SettingsMap(stateDir)
	if err != nil {
		return ProviderWorkspaceView{}, err
	}
	instancesObj, _ := settings["providerInstances"].(map[string]any)
	if instancesObj == nil {
		instancesObj = map[string]any{}
		settings["providerInstances"] = instancesObj
	}
	entry, _ := instancesObj[instID].(map[string]any)
	if entry == nil {
		entry = map[string]any{}
	}
	entry["driver"] = driver
	entry["enabled"] = true
	if name := strings.TrimSpace(req.DisplayName); name != "" {
		entry["displayName"] = name
	} else if hostenv.FirstString(entry, "displayName") == "" {
		if driver == driverCodex {
			entry["displayName"] = "Codex"
		} else {
			entry["displayName"] = "Antigravity"
		}
	}
	cfgObj, _ := entry["config"].(map[string]any)
	if cfgObj == nil {
		cfgObj = map[string]any{}
	}
	delete(cfgObj, "enabled")

	switch driver {
	case driverCodex:
		shadowDir, wErr := writeCodexShadowAuth(stateDir, instID, acc, credsMap, payloadMap)
		if wErr != nil {
			return ProviderWorkspaceView{}, wErr
		}
		cfgObj["shadowHomePath"] = shadowDir
		cfgObj["homePath"] = shadowDir
	case driverAntigravity:
		if wErr := writeAntigravityACPProfile(stateDir, instID, acc, credsMap, payloadMap); wErr != nil {
			return ProviderWorkspaceView{}, wErr
		}
	}
	entry["config"] = cfgObj
	instancesObj[instID] = entry

	if err := writeT3SettingsMap(stateDir, settings); err != nil {
		return ProviderWorkspaceView{}, err
	}
	bindings := loadPersistedBindings(stateDir)
	bindings[instID] = persistedProviderBinding{
		Driver:    driver,
		AccountID: acc.ID,
		UpdatedAt: time.Now().Unix(),
	}
	if err := savePersistedBindings(stateDir, bindings); err != nil {
		return ProviderWorkspaceView{}, err
	}
	_ = os.Remove(filepath.Join(filepath.Dir(stateDir), "caches", instID+".json"))
	return p.ListProviderWorkspace(ctx, resolvedT3ID)
}

func writeCodexShadowAuth(stateDir, instID string, acc spi.StoredAccount, creds, payload map[string]any) (string, error) {
	accessTok := hostenv.FirstString(creds, "accessToken", "access_token")
	refreshTok := hostenv.FirstString(creds, "refreshToken", "refresh_token")
	idTok := hostenv.FirstString(creds, "idToken", "id_token")
	apiKey := hostenv.FirstString(creds, "apiKey", "api_key")
	if accessTok == "" && apiKey == "" {
		return "", errors.New(i18n.T("t3code.codexMissingCred"))
	}
	shadowDir := codexShadowDir(stateDir, instID)
	if err := os.MkdirAll(shadowDir, 0o700); err != nil {
		return "", fmt.Errorf("%s: %w", i18n.T("t3code.createCodexShadowDirFailed"), err)
	}
	authPath := filepath.Join(shadowDir, "auth.json")
	authDoc := map[string]any{}
	if existingRaw, rErr := os.ReadFile(authPath); rErr == nil && len(existingRaw) > 0 {
		_ = json.Unmarshal(existingRaw, &authDoc)
	}
	if authDoc == nil {
		authDoc = map[string]any{}
	}
	authDoc["last_refresh"] = time.Now().UTC().Format(time.RFC3339)
	if apiKey != "" && accessTok == "" {
		authDoc["OPENAI_API_KEY"] = apiKey
		delete(authDoc, "tokens")
		delete(authDoc, "auth_mode")
	} else {
		authDoc["auth_mode"] = "chatgpt"
		authDoc["OPENAI_API_KEY"] = nil
		tokens := map[string]any{
			"access_token":  accessTok,
			"refresh_token": refreshTok,
			"id_token":      idTok,
		}
		if aid := hostenv.FirstString(payload, "accountId", "account_id"); aid != "" {
			tokens["account_id"] = aid
		} else if acc.Identity != "" {
			tokens["account_id"] = acc.Identity
		}
		authDoc["tokens"] = tokens
	}
	raw, err := json.MarshalIndent(authDoc, "", "  ")
	if err != nil {
		return "", err
	}
	if err := persistence.AtomicWriteFile(authPath, append(raw, '\n'), 0o600); err != nil {
		return "", fmt.Errorf("%s: %w", i18n.T("t3code.writeCodexAuthFailed"), err)
	}
	return shadowDir, nil
}

func writeAntigravityACPProfile(stateDir, instID string, acc spi.StoredAccount, creds, payload map[string]any) error {
	refreshTok := hostenv.FirstString(creds, "refreshToken", "refresh_token")
	accessTok := hostenv.FirstString(creds, "accessToken", "access_token")
	if refreshTok == "" {
		return errors.New(i18n.T("t3code.antigravityMissingRefresh"))
	}
	profileDir := antigravityProfileDir(stateDir, instID)
	acpDir := filepath.Join(profileDir, "antigravity-acp")
	tmpDir := filepath.Join(acpDir, "tmp")
	for _, dir := range []string{profileDir, acpDir, tmpDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("%s: %w", i18n.T("t3code.createAntigravityDirFailed"), err)
		}
	}

	// Zero hardcoded secrets: read OAuth client metadata from env, account creds, or existing acp_token.json.
	existingACP := map[string]any{}
	if prevRaw, rErr := os.ReadFile(filepath.Join(acpDir, "acp_token.json")); rErr == nil && len(prevRaw) > 0 {
		_ = json.Unmarshal(prevRaw, &existingACP)
	}
	clientID := spi.NonEmptyOr(
		strings.TrimSpace(os.Getenv("MOTEHALO_ANTIGRAVITY_OAUTH_CLIENT_ID")),
		spi.NonEmptyOr(hostenv.FirstString(creds, "clientId", "client_id"), hostenv.FirstString(existingACP, "client_id")),
	)
	clientSecret := spi.NonEmptyOr(
		strings.TrimSpace(os.Getenv("MOTEHALO_ANTIGRAVITY_OAUTH_CLIENT_SECRET")),
		spi.NonEmptyOr(hostenv.FirstString(creds, "clientSecret", "client_secret"), hostenv.FirstString(existingACP, "client_secret")),
	)

	acpToken := map[string]any{
		"refresh_token": refreshTok,
	}
	if clientID != "" {
		acpToken["client_id"] = clientID
	}
	if clientSecret != "" {
		acpToken["client_secret"] = clientSecret
	}
	if pid := hostenv.FirstString(payload, "projectId", "project_id"); pid != "" {
		acpToken["project_id"] = pid
	}

	expiry := time.Now().Add(time.Hour).UTC()
	if expMs, ok := hostenv.JSONInt64Field(payload, "expiresAt", "expiryTimestamp"); ok && expMs > 0 {
		if expMs > 1_000_000_000_000 {
			expiry = time.UnixMilli(expMs).UTC()
		} else {
			expiry = time.Unix(expMs, 0).UTC()
		}
	}
	email := spi.NonEmptyOr(hostenv.FirstString(payload, "email"), acc.Identity)
	cliToken := map[string]any{
		"auth_method":    "consumer",
		"id_token_email": email,
		"token": map[string]any{
			"access_token":  accessTok,
			"refresh_token": refreshTok,
			"expires_in":    3600,
			"expiry":        expiry.Format(time.RFC3339),
			"token_type":    "Bearer",
		},
	}

	profileSettingsPath := filepath.Join(acpDir, "settings.json")
	profileSettings := map[string]any{}
	if existing, err := os.ReadFile(profileSettingsPath); err == nil {
		_ = json.Unmarshal(existing, &profileSettings)
	}
	authObj, _ := profileSettings["auth"].(map[string]any)
	if authObj == nil {
		authObj = map[string]any{}
	}
	authObj["type"] = "oauth-personal"
	profileSettings["auth"] = authObj

	files := []struct {
		path string
		data any
	}{
		{filepath.Join(acpDir, "acp_token.json"), acpToken},
		{filepath.Join(acpDir, "antigravity-oauth-token"), cliToken},
		{profileSettingsPath, profileSettings},
	}
	for _, f := range files {
		raw, err := json.MarshalIndent(f.data, "", "  ")
		if err != nil {
			return err
		}
		if err := persistence.AtomicWriteFile(f.path, append(raw, '\n'), 0o600); err != nil {
			return fmt.Errorf("%s: %w", i18n.T("t3code.writeFileFailed", filepath.Base(f.path)), err)
		}
	}
	return nil
}

type RemoveProviderReq struct {
	T3InstanceID       string `json:"t3InstanceId"`
	ProviderInstanceID string `json:"providerInstanceId"`
}

func (p *Plugin) RemoveProviderBinding(ctx context.Context, req RemoveProviderReq) (ProviderWorkspaceView, error) {
	instID := strings.TrimSpace(req.ProviderInstanceID)
	if err := validateProviderInstanceID(instID); err != nil {
		return ProviderWorkspaceView{}, err
	}
	resolvedT3ID, stateDir, err := p.resolveStateDirForInstance(ctx, req.T3InstanceID)
	if err != nil {
		return ProviderWorkspaceView{}, err
	}
	unlock := p.lockProviderStateDir(stateDir)
	defer unlock()
	bindings := loadPersistedBindings(stateDir)
	delete(bindings, instID)
	if err := savePersistedBindings(stateDir, bindings); err != nil {
		return ProviderWorkspaceView{}, err
	}

	removeProviderFromSettings(stateDir, instID)
	_ = os.Remove(filepath.Join(filepath.Dir(stateDir), "caches", instID+".json"))
	return p.ListProviderWorkspace(ctx, resolvedT3ID)
}

func removeProviderFromSettings(stateDir, instID string) {
	settings, err := readT3SettingsMap(stateDir)
	if err != nil {
		return
	}
	instancesObj, ok := settings["providerInstances"].(map[string]any)
	if !ok {
		return
	}
	if instID != driverCodex && instID != driverAntigravity {
		delete(instancesObj, instID)
	} else if entry, ok := instancesObj[instID].(map[string]any); ok {
		if cfg, ok := entry["config"].(map[string]any); ok {
			delete(cfg, "shadowHomePath")
			delete(cfg, "homePath")
		}
	}
	_ = writeT3SettingsMap(stateDir, settings)
}
