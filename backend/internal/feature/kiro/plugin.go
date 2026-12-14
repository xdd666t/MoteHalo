package kiro

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/contract"
)

type Plugin struct {
	svc         spi.RuntimeServices
	AuthBaseURL string
	MgmtBaseURL string
	OIDCBaseURL string

	oauthMu sync.Mutex
	pending *pendingOAuth

	ledger *kiroCreditsLedger
}

var (
	_ spi.PlatformPlugin   = (*Plugin)(nil)
	_ spi.OAuthCapable     = (*Plugin)(nil)
	_ spi.InstanceCapable  = (*Plugin)(nil)
	_ spi.UsageCapable     = (*Plugin)(nil)
	_ spi.TransferCapable  = (*Plugin)(nil)
	_ spi.SettingsCapable       = (*Plugin)(nil)
	_ spi.CustomRPCCapable      = (*Plugin)(nil)
	_ spi.TokenKeepaliveCapable = (*Plugin)(nil)
)

func New() *Plugin {
	return &Plugin{AuthBaseURL: kiroDefaultAuthBase}
}

func (p *Plugin) Init(svc spi.RuntimeServices) {
	p.svc = svc
	cacheDir := ""
	if svc.Host != nil && svc.Host.Paths().DataDir != "" {
		cacheDir = filepath.Join(svc.Host.Paths().DataDir, "ai_usage", PlatformID)
	}
	p.ledger = newKiroCreditsLedger(cacheDir)
}

func (p *Plugin) Contract() contract.FeatureContract {
	return contract.FeatureContract{
		ID:          PlatformID,
		RPCPrefixes: []string{"kiro."},
		RPCSchemas: []contract.RPCSchemaEntry{
			{Method: "kiro.importTokens", ReqTS: "{ text: string }", RespTS: "{ added: number; updated: number }"},
		},
		FrontendPkg:      "feature/kiro-ui",
		TraceConstPrefix: "KIRO",
		Trace: &contract.TraceNamespace{
			Prefix: "kiro",
			Defaults: map[string]string{
				"kiro.oauth_mode": "google",
			},
		},
	}
}

func (p *Plugin) RegisterRPC(reg contract.RPCRegistrar) {
	reg.Register("kiro.importTokens", func(ctx context.Context, raw json.RawMessage) (any, error) {
		in, err := contract.DecodeParams[struct {
			Text string `json:"text"`
		}](raw)
		if err != nil {
			return nil, err
		}
		added, updated, err := p.ImportTokens(ctx, in.Text)
		if err != nil {
			return nil, err
		}
		p.svc.Events.NotifyPlatformChanged(PlatformID)
		return map[string]int{"added": added, "updated": updated}, nil
	})
}

func (p *Plugin) ssoCacheDir() string {
	return filepath.Join(p.svc.Host.HomeDir(), ".aws", "sso", "cache")
}

func (p *Plugin) authTokenPath() string {
	return filepath.Join(p.ssoCacheDir(), kiroLocalAuthFileName)
}

func (p *Plugin) dataRoot() string {
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(p.svc.Host.HomeDir(), "Library", "Application Support", "Kiro")
	case "linux":
		return filepath.Join(p.svc.Host.HomeDir(), ".config", "Kiro")
	default:
		return filepath.Join(p.svc.Host.AppDataDir(), "Kiro")
	}
}

func (p *Plugin) profilePath() string {
	return filepath.Join(p.dataRoot(), "User", "globalStorage", "kiro.kiroagent", "profile.json")
}

func (p *Plugin) stateDBPath() string {
	return filepath.Join(p.dataRoot(), "User", "globalStorage", "state.vscdb")
}

func (p *Plugin) openCredentials(acc spi.StoredAccount) Credentials {
	m := hostenv.UnsealJSONMap(p.svc.Host, acc.CredentialsSealed)
	if m == nil {
		return Credentials{}
	}
	c := Credentials{
		AccessToken:  hostenv.FirstString(m, "accessToken"),
		RefreshToken: hostenv.FirstString(m, "refreshToken"),
		ClientSecret: hostenv.FirstString(m, "clientSecret"),
	}
	if v, ok := m["authRaw"].(map[string]any); ok {
		c.AuthRaw = v
	}
	if v, ok := m["profileRaw"].(map[string]any); ok {
		c.ProfileRaw = v
	}
	if v, ok := m["usageRaw"].(map[string]any); ok {
		c.UsageRaw = v
	}
	return c
}

func (p *Plugin) sealCredentials(c Credentials) string {
	m := map[string]any{}
	if c.AccessToken != "" {
		m["accessToken"] = c.AccessToken
	}
	if c.RefreshToken != "" {
		m["refreshToken"] = c.RefreshToken
	}
	if c.ClientSecret != "" {
		m["clientSecret"] = c.ClientSecret
	}
	if len(c.AuthRaw) > 0 {
		m["authRaw"] = c.AuthRaw
	}
	if len(c.ProfileRaw) > 0 {
		m["profileRaw"] = c.ProfileRaw
	}
	if len(c.UsageRaw) > 0 {
		m["usageRaw"] = c.UsageRaw
	}
	return hostenv.SealJSONMap(p.svc.Host, m)
}

func (p *Plugin) ResolveExecutable(customPaths map[string]string) spi.ExecutableTarget {
	if customPaths != nil {
		if c := strings.TrimSpace(customPaths[PlatformID]); c != "" && hostenv.AppTargetExists(c) {
			return spi.ExecutableTarget{InstallKind: "exe", ExePath: c}
		}
	}
	if p.svc.Host != nil && runtime.GOOS != "windows" {
		if found := hostenv.FindDesktopApp(
			p.svc.Host.HomeDir(),
			p.svc.Host.IsolatedHost(),
			[]string{"Kiro.app"},
			[]string{"kiro"},
			[]string{"/usr/bin/kiro", "/usr/local/bin/kiro", "/opt/Kiro/kiro"},
		); found != "" {
			return spi.ExecutableTarget{InstallKind: "exe", ExePath: found}
		}
	}
	if runtime.GOOS == "windows" && p.svc.Host != nil {
		local := p.svc.Host.LocalAppDir()
		dirs := []string{filepath.Join(local, "Programs", "Kiro"), filepath.Join(local, "Kiro")}
		if !p.svc.Host.IsolatedHost() {
			if pf := os.Getenv("PROGRAMFILES"); pf != "" {
				dirs = append(dirs, filepath.Join(pf, "Kiro"))
			}
		}
		for _, dir := range dirs {
			if cand := filepath.Join(dir, "Kiro.exe"); hostenv.FileExistsRegular(cand) {
				return spi.ExecutableTarget{InstallKind: "exe", ExePath: cand}
			}
		}
	}
	return spi.ExecutableTarget{InstallKind: "none"}
}

var (
	kiroProcessImages = []string{"Kiro.exe"}
	kiroMacAppFilters = []string{"Kiro.app/"}
)

func (p *Plugin) StopClient(ctx context.Context, _ string) error {
	return p.svc.Host.Launcher().StopProcessTree(ctx, kiroProcessImages, kiroMacAppFilters, 6*time.Second)
}

func (p *Plugin) LaunchClient(ctx context.Context, _ string) error {
	gs := p.svc.Store.GetGlobalSettings(ctx)
	exe := p.ResolveExecutable(gs.CustomClientPaths)
	if exe.ExePath == "" {
		return errors.New("未检测到本机 Kiro 客户端路径，请在设置中指定")
	}
	_, err := p.svc.Host.Launcher().LaunchDetachedWithEnv(exe.ExePath, nil, nil, "")
	return err
}

func (p *Plugin) ReconcileClient(ctx context.Context, accs []spi.StoredAccount, activeID string) (spi.ClientStatus, string) {
	gs := p.svc.Store.GetGlobalSettings(ctx)
	exe := p.ResolveExecutable(gs.CustomClientPaths)
	running := p.svc.Host.Launcher().IsAnyMatchingRunning(kiroProcessImages, kiroMacAppFilters)
	credPath := p.authTokenPath()
	credOK := hostenv.FileExistsRegular(credPath)
	matchedID := ""
	if credOK {
		if local, err := p.readLocalAuth(); err == nil {
			for _, a := range accs {
				pl := decodePayload(a)
				if (pl.UserID != "" && local.UserID != "" && strings.EqualFold(pl.UserID, local.UserID)) ||
					(a.Identity != "" && !strings.EqualFold(a.Identity, "unknown@kiro.local") && strings.EqualFold(a.Identity, local.Email)) {
					matchedID = a.ID
					break
				}
				creds := p.openCredentials(a)
				if local.RefreshToken != "" && creds.RefreshToken == local.RefreshToken {
					matchedID = a.ID
					break
				}
			}
		}
	}
	st := spi.ClientStatus{
		Platform: PlatformID, DisplayName: "Kiro", Detected: credOK || exe.ExePath != "", Running: running,
		CredentialPath: credPath, ClientExePath: exe.ExePath, ClientExeExists: exe.ExePath != "",
		InstallKind: exe.InstallKind, ActiveAccountID: spi.NonEmptyOr(matchedID, activeID), DiskMatched: matchedID != "",
	}
	for _, a := range accs {
		if a.ID == st.ActiveAccountID {
			st.ActiveLabel = spi.NonEmptyOr(a.Identity, spi.NonEmptyOr(a.DisplayName, decodePayload(a).UserID))
			break
		}
	}
	return st, matchedID
}

func (p *Plugin) ImportAliases() []string {
	return []string{PlatformID}
}

func (p *Plugin) CockpitGroupConfigKeys() []string {
	return nil
}

func (p *Plugin) DedupeImportKey(cmd spi.UpsertAccountCmd) string {
	return strings.ToLower(cmd.ID)
}

func (p *Plugin) ClaimImportItem(raw map[string]any, hint string) (spi.UpsertAccountCmd, bool, error) {
	hintLow := strings.ToLower(strings.TrimSpace(hint))
	isKiroHint := hintLow == PlatformID || strings.Contains(hintLow, "kiro")

	authRaw, _ := raw["kiro_auth_token_raw"].(map[string]any)
	if authRaw == nil {
		if s := hostenv.FirstString(raw, "authRaw"); s != "" {
			_ = json.Unmarshal([]byte(s), &authRaw)
		}
	}
	profRaw, _ := raw["kiro_profile_raw"].(map[string]any)
	usageRaw, _ := raw["kiro_usage_raw"].(map[string]any)

	at := spi.NonEmptyOr(hostenv.FirstString(raw, "accessToken", "access_token", "token"), hostenv.FirstString(authRaw, "accessToken", "access_token"))
	rt := spi.NonEmptyOr(hostenv.FirstString(raw, "refreshToken", "refresh_token"), hostenv.FirstString(authRaw, "refreshToken", "refresh_token"))
	if rt == "" && at == "" && isKiroHint {
		rt = hostenv.FirstString(raw, "raw_token")
	}
	if at == "" && rt == "" {
		return spi.UpsertAccountCmd{}, false, nil
	}
	isKiro := isKiroHint || authRaw != nil || usageRaw != nil ||
		raw["clientIdHash"] != nil || raw["client_id_hash"] != nil ||
		raw["idcRegion"] != nil || raw["idc_region"] != nil ||
		strings.Contains(strings.ToLower(hostenv.FirstString(raw, "startUrl", "start_url", "issuerUrl", "issuer_url")), "awsapps.com") ||
		strings.EqualFold(hostenv.FirstString(raw, "authMethod", "auth_method"), "IdC")
	if !isKiro {
		return spi.UpsertAccountCmd{}, false, nil
	}
	authMethod := spi.NonEmptyOr(hostenv.FirstString(raw, "auth_method", "authMethod"), hostenv.FirstString(authRaw, "authMethod", "auth_method"))
	issuerURL := spi.NonEmptyOr(hostenv.FirstString(raw, "issuer_url", "issuerUrl", "start_url", "startUrl"), hostenv.FirstString(authRaw, "startUrl", "issuerUrl"))
	clientID := spi.NonEmptyOr(hostenv.FirstString(raw, "client_id", "clientId"), hostenv.FirstString(authRaw, "clientId", "client_id"))
	if authMethod == "" {
		if issuerURL != "" || clientID != "" || hostenv.FirstString(raw, "client_id_hash", "clientIdHash") != "" {
			authMethod = "IdC"
		} else {
			authMethod = "social"
		}
	}
	hash := strings.ToLower(spi.NonEmptyOr(hostenv.FirstString(raw, "client_id_hash", "clientIdHash"), hostenv.FirstString(authRaw, "clientIdHash", "client_id_hash")))
	if hash == "" && issuerURL != "" {
		hash = computeClientIDHash(issuerURL)
	}
	clientSecret := spi.NonEmptyOr(hostenv.FirstString(raw, "client_secret", "clientSecret"), hostenv.FirstString(authRaw, "clientSecret", "client_secret"))
	if clientSecret == "" && authRaw != nil {
		if reg, ok := authRaw["clientRegistration"].(map[string]any); ok {
			clientSecret = hostenv.FirstString(reg, "clientSecret", "client_secret")
		}
	}
	if authRaw == nil {
		authRaw = raw
	}
	email := strings.ToLower(spi.NonEmptyOr(hostenv.FirstString(raw, "email", "userEmail"), "unknown@kiro.local"))
	uid := hostenv.FirstString(raw, "user_id", "userId", "sub")
	in := upsertInput{
		Email:         email,
		UserID:        uid,
		LoginProvider: hostenv.FirstString(raw, "login_provider", "loginProvider", "provider"),
		AuthMethod:    authMethod,
		IDCRegion:     spi.NonEmptyOr(hostenv.FirstString(raw, "idc_region", "idcRegion", "region"), "us-east-1"),
		IssuerURL:     issuerURL,
		ClientID:      clientID,
		ClientIDHash:  hash,
		Scopes:        hostenv.FirstString(raw, "scopes"),
		LoginHint:     hostenv.FirstString(raw, "login_hint", "loginHint"),
		TokenType:     spi.NonEmptyOr(hostenv.FirstString(raw, "token_type", "tokenType"), "Bearer"),
		ExpiresAt:     hostenv.ParseTimestampMs(hostenv.FirstNonNil(raw["expires_at"], raw["expiresAt"])),
		Status:        hostenv.FirstString(raw, "status"),
		StatusReason:  hostenv.FirstString(raw, "status_reason", "statusReason"),
		AccessToken:   at,
		RefreshToken:  rt,
		ClientSecret:  clientSecret,
		AuthRaw:       authRaw,
		ProfileRaw:    profRaw,
		UsageRaw:      usageRaw,
	}
	cmd := p.buildUpsertCmd(in, "")
	cmd.Tags = hostenv.ExtractStringSlice(raw, "tags")
	cmd.Notes = hostenv.FirstString(raw, "notes", "account_note", "note")
	for _, r := range []string{email, uid, hostenv.FirstString(raw, "id")} {
		if r != "" && r != "unknown@kiro.local" {
			cmd.ImportRefKeys = append(cmd.ImportRefKeys, strings.ToLower(r))
		}
	}
	return cmd, true, nil
}

func (p *Plugin) SanitizeExportAccount(acc spi.PortableAccount, _ string) spi.PortableAccount {
	acc.Credentials = hostenv.StripJSONKeys(acc.Credentials, "usageRaw")
	return acc
}
