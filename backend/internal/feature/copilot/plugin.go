package copilot

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/i18n"
	_ "motehalo/backend/internal/feature/copilot/locales"
)

type Plugin struct {
	svc            spi.RuntimeServices
	APIBaseURL     string
	OAuthBaseURL   string
	DeviceClientID string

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
	_ spi.TokenKeepaliveCapable  = (*Plugin)(nil)
)

func New() *Plugin {
	return &Plugin{
		APIBaseURL:     defaultGitHubAPIBase,
		OAuthBaseURL:   defaultGitHubOAuthBase,
		DeviceClientID: defaultDeviceClientID,
	}
}

func (p *Plugin) Init(svc spi.RuntimeServices) {
	p.svc = svc
}

func (p *Plugin) Contract() contract.FeatureContract {
	return contract.FeatureContract{
		ID:          PlatformID,
		RPCPrefixes: []string{"copilot."},
		RPCSchemas: []contract.RPCSchemaEntry{
			{Method: "copilot.importTokens", ReqTS: "{ text: string }", RespTS: "{ added: number; updated: number }"},
		},
		FrontendPkg:      "feature/copilot-ui",
		TraceConstPrefix: "COPILOT",
	}
}

func (p *Plugin) RegisterRPC(reg contract.RPCRegistrar) {
	reg.Register("copilot.importTokens", func(ctx context.Context, raw json.RawMessage) (any, error) {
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

func (p *Plugin) apiBase() string {
	if strings.TrimSpace(p.APIBaseURL) != "" {
		return strings.TrimRight(strings.TrimSpace(p.APIBaseURL), "/")
	}
	return defaultGitHubAPIBase
}

func (p *Plugin) oauthBase() string {
	if strings.TrimSpace(p.OAuthBaseURL) != "" {
		return strings.TrimRight(strings.TrimSpace(p.OAuthBaseURL), "/")
	}
	return defaultGitHubOAuthBase
}

func (p *Plugin) deviceClientID() string {
	if v := strings.TrimSpace(os.Getenv("MOTEHALO_COPILOT_OAUTH_CLIENT_ID")); v != "" {
		return v
	}
	if strings.TrimSpace(p.DeviceClientID) != "" {
		return strings.TrimSpace(p.DeviceClientID)
	}
	return defaultDeviceClientID
}

func (p *Plugin) dataRootCandidates() []string {
	if p.svc.Host == nil {
		return nil
	}
	var baseDir string
	switch runtime.GOOS {
	case "darwin":
		baseDir = filepath.Join(p.svc.Host.HomeDir(), "Library", "Application Support")
	case "linux":
		baseDir = filepath.Join(p.svc.Host.HomeDir(), ".config")
	default:
		baseDir = p.svc.Host.AppDataDir()
	}
	if baseDir == "" {
		return nil
	}
	return []string{
		filepath.Join(baseDir, "Code"),
		filepath.Join(baseDir, "Code - Insiders"),
		filepath.Join(baseDir, "VSCodium"),
	}
}

func (p *Plugin) dataRoot() string {
	cands := p.dataRootCandidates()
	for _, c := range cands {
		if hostenv.FileExistsRegular(hostenv.VSCodeStateDBPath(c)) {
			return c
		}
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
		GitHubAccessToken: hostenv.FirstString(m, "githubAccessToken", "github_access_token", "accessToken", "access_token"),
		CopilotToken:      hostenv.FirstString(m, "copilotToken", "copilot_token"),
		QuotaResetDateRaw: hostenv.FirstString(m, "quotaResetDateRaw", "copilot_quota_reset_date"),
	}
	if v, ok := hostenv.JSONInt64Field(m, "copilotExpiresAt", "copilot_expires_at"); ok {
		c.CopilotExpiresAt = v
	}
	if v, ok := hostenv.JSONInt64Field(m, "copilotRefreshIn", "copilot_refresh_in"); ok {
		c.CopilotRefreshIn = v
	}
	if v, ok := hostenv.JSONInt64Field(m, "limitedResetDate", "copilot_limited_user_reset_date"); ok {
		c.LimitedResetDate = v
	}
	if raw, ok := m["quotaSnapshotsRaw"].(map[string]any); ok {
		c.QuotaSnapshotsRaw = raw
	}
	if raw, ok := m["limitedQuotasRaw"].(map[string]any); ok {
		c.LimitedQuotasRaw = raw
	}
	return c
}

func (p *Plugin) sealCredentials(c Credentials) string {
	m := map[string]any{}
	if c.GitHubAccessToken != "" {
		m["githubAccessToken"] = c.GitHubAccessToken
	}
	if c.CopilotToken != "" {
		m["copilotToken"] = c.CopilotToken
	}
	if c.CopilotExpiresAt > 0 {
		m["copilotExpiresAt"] = c.CopilotExpiresAt
	}
	if c.CopilotRefreshIn > 0 {
		m["copilotRefreshIn"] = c.CopilotRefreshIn
	}
	if c.QuotaResetDateRaw != "" {
		m["quotaResetDateRaw"] = c.QuotaResetDateRaw
	}
	if c.LimitedResetDate > 0 {
		m["limitedResetDate"] = c.LimitedResetDate
	}
	if len(c.QuotaSnapshotsRaw) > 0 {
		m["quotaSnapshotsRaw"] = c.QuotaSnapshotsRaw
	}
	if len(c.LimitedQuotasRaw) > 0 {
		m["limitedQuotasRaw"] = c.LimitedQuotasRaw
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
			WindowsExes:     []string{"Code.exe", "Code - Insiders.exe", "VSCodium.exe"},
			WindowsFolders:  []string{"Microsoft VS Code", "Microsoft VS Code Insiders", "VSCodium"},
			URLSchemes:      []string{"vscode", "vscode-insiders", "vscodium"},
			CLIBinNames:     []string{"code.cmd", "code-insiders.cmd", "codium.cmd"},
			DisplayNames:    []string{"Visual Studio Code", "VSCodium"},
			MacAppNames:     []string{"Visual Studio Code.app", "Visual Studio Code - Insiders.app", "VSCodium.app"},
			LinuxBins:       []string{"code", "code-insiders", "codium", "vscodium"},
			LinuxExtraPaths: []string{"/usr/bin/code", "/usr/share/code/code", "/snap/bin/code", "/usr/bin/codium"},
		}); found != "" {
			return spi.ExecutableTarget{InstallKind: "exe", ExePath: found}
		}
	}
	return spi.ExecutableTarget{InstallKind: "none"}
}

var (
	copilotProcessImages   = []string{"Code.exe", "Code - Insiders.exe", "VSCodium.exe"}
	copilotMacAppFilters   = []string{"Visual Studio Code.app/", "Visual Studio Code - Insiders.app/", "VSCodium.app/"}
	copilotSafeStorageApps = []string{"Code", "Code - Insiders", "VSCodium"}
)

func (p *Plugin) StopClient(ctx context.Context, _ string) error {
	return p.svc.Host.Launcher().StopProcessTree(ctx, copilotProcessImages, copilotMacAppFilters, 14*time.Second)
}

func (p *Plugin) LaunchClient(ctx context.Context, _ string) error {
	var custom map[string]string
	if p.svc.Store != nil {
		custom = p.svc.Store.GetGlobalSettings(ctx).CustomClientPaths
	}
	exe := p.ResolveExecutable(custom)
	if exe.ExePath == "" {
		return hostenv.MissingClientPathError(i18n.T("copilot.clientLabel"))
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
	dbPath := hostenv.VSCodeStateDBPath(p.dataRoot())
	dbExists := hostenv.FileExistsRegular(dbPath)
	running := p.svc.Host != nil && p.svc.Host.Launcher().IsAnyMatchingRunning(copilotProcessImages, copilotMacAppFilters)

	st := spi.ClientStatus{
		Platform:        PlatformID,
		DisplayName:     "VS Code (GitHub Copilot)",
		Detected:        dbExists || exe.ExePath != "",
		Running:         running,
		CredentialPath:  dbPath,
		ClientExePath:   exe.ExePath,
		ClientExeExists: exe.ExePath != "",
		InstallKind:     exe.InstallKind,
		ActiveAccountID: activeID,
	}

	diskLogin := p.readDiskActiveLogin()
	if diskLogin != "" {
		st.ActiveLabel = diskLogin
		for _, a := range accs {
			pl := decodePayload(a)
			if strings.EqualFold(pl.GitHubLogin, diskLogin) || strings.EqualFold(a.Identity, diskLogin) {
				st.ActiveAccountID = a.ID
				st.DiskMatched = true
				activeID = a.ID
				break
			}
		}
		if !st.DiskMatched {
			st.SyncWarning = i18n.T("copilot.localAccountNotImportedPrefix") + diskLogin + i18n.T("copilot.localAccountNotImportedSuffix")
		}
	}
	return st, activeID
}
