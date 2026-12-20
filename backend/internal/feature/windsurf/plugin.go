package windsurf

import (
	"context"
	"encoding/json"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/i18n"
	_ "motehalo/backend/internal/feature/windsurf/locales"
)

type Plugin struct {
	svc              spi.RuntimeServices
	WebBaseURL       string
	RegisterBaseURL  string
	SelfServeBaseURL string
	LegacyAPIServer  string
	RetryDelay       time.Duration

	oauthMu sync.Mutex
	pending *pendingOAuth
}

var (
	_ spi.PlatformPlugin         = (*Plugin)(nil)
	_ spi.OAuthCapable           = (*Plugin)(nil)
	_ spi.InstanceCapable        = (*Plugin)(nil)
	_ spi.InstanceProcessCapable = (*Plugin)(nil)
	_ spi.TransferCapable        = (*Plugin)(nil)
	_ spi.CockpitImportCapable   = (*Plugin)(nil)
	_ spi.CockpitExportCapable   = (*Plugin)(nil)
	_ spi.SettingsCapable        = (*Plugin)(nil)
	_ spi.CustomRPCCapable       = (*Plugin)(nil)
	_ spi.RefreshFilterCapable   = (*Plugin)(nil)
	_ spi.TaskbarQuotaCapable    = (*Plugin)(nil)
)

func New() *Plugin {
	return &Plugin{
		WebBaseURL:       defaultWebBaseURL,
		RegisterBaseURL:  defaultRegisterBaseURL,
		SelfServeBaseURL: defaultSelfServeBaseURL,
		LegacyAPIServer:  defaultLegacyAPIServer,
	}
}

func (p *Plugin) Init(svc spi.RuntimeServices) {
	p.svc = svc
}

func (p *Plugin) Contract() contract.FeatureContract {
	return contract.FeatureContract{
		ID:          PlatformID,
		RPCPrefixes: []string{"windsurf."},
		RPCSchemas: []contract.RPCSchemaEntry{
			{Method: "windsurf.importTokens", ReqTS: "{ text: string }", RespTS: "{ added: number; updated: number }"},
			{Method: "windsurf.loginPassword", ReqTS: "{ email: string; password: string }", RespTS: "{ accountId: string }"},
		},
		FrontendPkg:      "feature/windsurf-ui",
		TraceConstPrefix: "WINDSURF",
	}
}

func (p *Plugin) RegisterRPC(reg contract.RPCRegistrar) {
	reg.Register("windsurf.importTokens", func(ctx context.Context, raw json.RawMessage) (any, error) {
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
	reg.Register("windsurf.loginPassword", func(ctx context.Context, raw json.RawMessage) (any, error) {
		in, err := contract.DecodeParams[struct {
			Email    string `json:"email"`
			Password string `json:"password"`
		}](raw)
		if err != nil {
			return nil, err
		}
		accID, err := p.LoginDevinPassword(ctx, in.Email, in.Password)
		if err != nil {
			return nil, err
		}
		p.svc.Events.NotifyPlatformChanged(PlatformID)
		return map[string]string{"accountId": accID}, nil
	})
}

func (p *Plugin) webBase() string {
	return strings.TrimRight(spi.NonEmptyOr(strings.TrimSpace(p.WebBaseURL), defaultWebBaseURL), "/")
}

func (p *Plugin) registerBase() string {
	return strings.TrimRight(spi.NonEmptyOr(strings.TrimSpace(p.RegisterBaseURL), defaultRegisterBaseURL), "/")
}

func (p *Plugin) selfServeBase() string {
	return strings.TrimRight(spi.NonEmptyOr(strings.TrimSpace(p.SelfServeBaseURL), defaultSelfServeBaseURL), "/")
}

func (p *Plugin) legacyServerBase(hint string) string {
	if strings.TrimSpace(p.LegacyAPIServer) != "" && p.LegacyAPIServer != defaultLegacyAPIServer {
		return strings.TrimRight(strings.TrimSpace(p.LegacyAPIServer), "/")
	}
	if strings.TrimSpace(hint) != "" {
		return strings.TrimRight(strings.TrimSpace(hint), "/")
	}
	return defaultLegacyAPIServer
}

func (p *Plugin) dataRootCandidates() []string {
	if p.svc.Host == nil {
		return nil
	}
	var base string
	switch runtime.GOOS {
	case "darwin":
		base = filepath.Join(p.svc.Host.HomeDir(), "Library", "Application Support")
	case "linux":
		base = filepath.Join(p.svc.Host.HomeDir(), ".config")
	default:
		base = p.svc.Host.AppDataDir()
	}
	// Devin 为 Windsurf 2026-04+ 新版目录，Windsurf 保留兼容旧安装。
	return []string{filepath.Join(base, "Devin"), filepath.Join(base, "Windsurf")}
}

func (p *Plugin) activeDataRoot() string {
	cands := p.dataRootCandidates()
	for _, root := range cands {
		if hostenv.FileExistsRegular(hostenv.VSCodeStateDBPath(root)) {
			return root
		}
	}
	if len(cands) > 1 {
		return cands[1]
	}
	if len(cands) > 0 {
		return cands[0]
	}
	return ""
}

func (p *Plugin) openCredentials(acc spi.StoredAccount) Credentials {
	m := hostenv.UnsealJSONMap(p.svc.Host, acc.CredentialsSealed)
	if m == nil {
		return Credentials{}
	}
	c := Credentials{
		APIKey:               hostenv.FirstString(m, "apiKey", "windsurf_api_key"),
		AuthToken:            hostenv.FirstString(m, "authToken", "windsurf_auth_token"),
		DevinAuth1Token:      hostenv.FirstString(m, "devinAuth1Token", "devin_auth1_token"),
		DevinSessionToken:    hostenv.FirstString(m, "devinSessionToken", "devin_session_token"),
		DevinUserStatusProto: hostenv.FirstString(m, "devinUserStatusProtoB64", "devin_user_status_proto_b64"),
	}
	if raw, ok := m["authStatusRaw"].(map[string]any); ok && len(raw) > 0 {
		c.AuthStatusRaw = raw
	}
	return c
}

func (p *Plugin) sealCredentials(c Credentials) string {
	m := map[string]any{}
	if c.APIKey != "" {
		m["apiKey"] = c.APIKey
	}
	if c.AuthToken != "" {
		m["authToken"] = c.AuthToken
	}
	if c.DevinAuth1Token != "" {
		m["devinAuth1Token"] = c.DevinAuth1Token
	}
	if c.DevinSessionToken != "" {
		m["devinSessionToken"] = c.DevinSessionToken
	}
	if c.DevinUserStatusProto != "" {
		m["devinUserStatusProtoB64"] = c.DevinUserStatusProto
	}
	if len(c.AuthStatusRaw) > 0 {
		m["authStatusRaw"] = c.AuthStatusRaw
	}
	return hostenv.SealJSONMap(p.svc.Host, m)
}

func (p *Plugin) ResolveExecutable(customPaths map[string]string) spi.ExecutableTarget {
	if customPaths != nil {
		if c := strings.TrimSpace(customPaths[PlatformID]); c != "" && hostenv.AppTargetExists(c) {
			return spi.ExecutableTarget{InstallKind: "exe", ExePath: c}
		}
	}
	if p.svc.Host != nil {
		if found := hostenv.DiscoverDesktopApp(p.svc.Host, hostenv.DesktopAppSpec{
			WindowsExes:     []string{"Windsurf.exe", "Devin.exe"},
			WindowsFolders:  []string{"Windsurf", "Devin"},
			URLSchemes:      []string{"windsurf", "devin"},
			CLIBinNames:     []string{"windsurf.cmd", "devin.cmd"},
			DisplayNames:    []string{"Windsurf", "Devin"},
			MacAppNames:     []string{"Windsurf.app", "Devin.app"},
			LinuxBins:       []string{"windsurf", "devin"},
			LinuxExtraPaths: []string{"/usr/bin/windsurf", "/opt/Windsurf/windsurf", "/usr/share/windsurf/windsurf"},
		}); found != "" {
			return spi.ExecutableTarget{InstallKind: "exe", ExePath: found}
		}
	}
	return spi.ExecutableTarget{InstallKind: "none"}
}

var (
	windsurfProcessImages   = []string{"Windsurf.exe", "Devin.exe"}
	windsurfMacAppFilters   = []string{"Windsurf.app/", "Devin.app/"}
	windsurfSafeStorageApps = []string{"Windsurf", "Devin"}
)

func (p *Plugin) StopClient(ctx context.Context, _ string) error {
	return p.svc.Host.Launcher().StopProcessTree(ctx, windsurfProcessImages, windsurfMacAppFilters, 14*time.Second)
}

func (p *Plugin) LaunchClient(ctx context.Context, _ string) error {
	var custom map[string]string
	if p.svc.Store != nil {
		custom = p.svc.Store.GetGlobalSettings(ctx).CustomClientPaths
	}
	exe := p.ResolveExecutable(custom)
	if exe.ExePath == "" {
		return hostenv.MissingClientPathError(i18n.T("windsurf.clientLabel"))
	}
	_, err := p.svc.Host.Launcher().LaunchDetachedWithEnv(exe.ExePath, nil, nil, "")
	return err
}

func (p *Plugin) ReconcileClient(ctx context.Context, accs []spi.StoredAccount, activeID string) (spi.ClientStatus, string) {
	var custom map[string]string
	if p.svc.Store != nil {
		custom = p.svc.Store.GetGlobalSettings(ctx).CustomClientPaths
	}
	exe := p.ResolveExecutable(custom)
	root := p.activeDataRoot()
	dbPath := hostenv.VSCodeStateDBPath(root)
	dbExists := hostenv.FileExistsRegular(dbPath)
	running := p.svc.Host != nil && p.svc.Host.Launcher().IsAnyMatchingRunning(windsurfProcessImages, windsurfMacAppFilters)

	st := spi.ClientStatus{
		Platform:        PlatformID,
		DisplayName:     "Windsurf",
		Detected:        dbExists || exe.ExePath != "",
		Running:         running,
		CredentialPath:  dbPath,
		ClientExePath:   exe.ExePath,
		ClientExeExists: exe.ExePath != "",
		InstallKind:     exe.InstallKind,
		ActiveAccountID: activeID,
	}

	if authStatus, err := p.readLocalAuthStatus(); err == nil && authStatus != nil {
		diskEmail := hostenv.FirstString(authStatus, "email", "name")
		diskKey := hostenv.FirstString(authStatus, "apiKey")
		st.ActiveLabel = diskEmail
		for _, a := range accs {
			pl := decodePayload(a)
			creds := p.openCredentials(a)
			if (diskEmail != "" && (strings.EqualFold(a.Identity, diskEmail) || strings.EqualFold(pl.Email, diskEmail) || strings.EqualFold(pl.Name, diskEmail))) ||
				(diskKey != "" && (creds.APIKey == diskKey || creds.DevinSessionToken == diskKey)) {
				st.ActiveAccountID = a.ID
				st.DiskMatched = true
				activeID = a.ID
				break
			}
		}
		if !st.DiskMatched && diskEmail != "" {
			st.SyncWarning = i18n.T("windsurf.localAccountNotImportedPrefix") + diskEmail + i18n.T("windsurf.localAccountNotImportedSuffix")
		}
	}
	return st, activeID
}
