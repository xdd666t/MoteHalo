package zed

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/i18n"
	_ "motehalo/backend/internal/feature/zed/locales"
)

type Plugin struct {
	svc           spi.RuntimeServices
	SignInBaseURL string
	CloudBaseURL  string

	oauthMu sync.Mutex
	pending *pendingOAuth
}

var (
	_ spi.PlatformPlugin       = (*Plugin)(nil)
	_ spi.OAuthCapable         = (*Plugin)(nil)
	_ spi.TransferCapable      = (*Plugin)(nil)
	_ spi.CockpitImportCapable = (*Plugin)(nil)
	_ spi.CockpitExportCapable = (*Plugin)(nil)
	_ spi.SettingsCapable      = (*Plugin)(nil)
	_ spi.CustomRPCCapable     = (*Plugin)(nil)
	_ spi.RefreshFilterCapable = (*Plugin)(nil)
	_ spi.TaskbarQuotaCapable  = (*Plugin)(nil)
)

func New() *Plugin {
	return &Plugin{
		SignInBaseURL: defaultSignInBase,
		CloudBaseURL:  defaultCloudBase,
	}
}

func (p *Plugin) Init(svc spi.RuntimeServices) {
	p.svc = svc
}

func (p *Plugin) Contract() contract.FeatureContract {
	return contract.FeatureContract{
		ID:          PlatformID,
		RPCPrefixes: []string{"zed."},
		RPCSchemas: []contract.RPCSchemaEntry{
			{Method: "zed.importTokens", ReqTS: "{ text: string }", RespTS: "{ added: number; updated: number }"},
		},
		FrontendPkg:      "feature/zed-ui",
		TraceConstPrefix: "ZED",
	}
}

func (p *Plugin) RegisterRPC(reg contract.RPCRegistrar) {
	reg.Register("zed.importTokens", func(ctx context.Context, raw json.RawMessage) (any, error) {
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

func (p *Plugin) signInBase() string {
	return strings.TrimRight(spi.NonEmptyOr(strings.TrimSpace(p.SignInBaseURL), defaultSignInBase), "/")
}

func (p *Plugin) cloudBase() string {
	return strings.TrimRight(spi.NonEmptyOr(strings.TrimSpace(p.CloudBaseURL), defaultCloudBase), "/")
}

func (p *Plugin) openCredentials(acc spi.StoredAccount) Credentials {
	m := hostenv.UnsealJSONMap(p.svc.Host, acc.CredentialsSealed)
	if m == nil {
		return Credentials{}
	}
	return Credentials{
		UserID:      hostenv.FirstString(m, "userId", "user_id"),
		AccessToken: hostenv.FirstString(m, "accessToken", "access_token"),
	}
}

func (p *Plugin) sealCredentials(c Credentials) string {
	m := map[string]any{}
	if strings.TrimSpace(c.UserID) != "" {
		m["userId"] = strings.TrimSpace(c.UserID)
	}
	if strings.TrimSpace(c.AccessToken) != "" {
		m["accessToken"] = strings.TrimSpace(c.AccessToken)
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
			WindowsExes:     []string{"Zed.exe", "zed.exe"},
			WindowsFolders:  []string{"Zed"},
			URLSchemes:      []string{"zed"},
			CLIBinNames:     []string{"zed.exe", "zed.cmd"},
			DisplayNames:    []string{"Zed"},
			MacAppNames:     []string{"Zed.app", "Zed Preview.app"},
			LinuxBins:       []string{"zed", "zeditor"},
			LinuxExtraPaths: []string{"/usr/bin/zed", "/usr/bin/zeditor", "/usr/local/bin/zed", "/opt/zed/bin/zed"},
		}); found != "" {
			return spi.ExecutableTarget{InstallKind: "exe", ExePath: found}
		}
	}
	return spi.ExecutableTarget{InstallKind: "none"}
}

var (
	zedProcessImages = []string{"Zed.exe", "zed.exe", "zeditor", "zed-editor"}
	zedMacAppFilters = []string{"Zed.app/", "Zed Preview.app/"}
)

func (p *Plugin) StopClient(ctx context.Context, _ string) error {
	return p.svc.Host.Launcher().StopProcessTree(ctx, zedProcessImages, zedMacAppFilters, 14*time.Second)
}

func (p *Plugin) LaunchClient(ctx context.Context, _ string) error {
	var custom map[string]string
	if p.svc.Store != nil {
		custom = p.svc.Store.GetGlobalSettings(ctx).CustomClientPaths
	}
	exe := p.ResolveExecutable(custom)
	if exe.ExePath == "" {
		return hostenv.MissingClientPathError(i18n.T("zed.clientLabel"))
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
	running := p.svc.Host != nil && p.svc.Host.Launcher().IsAnyMatchingRunning(zedProcessImages, zedMacAppFilters)

	var liveUserID, liveToken string
	if p.svc.Host != nil && p.svc.Host.Creds() != nil {
		if u, tok, found, err := p.svc.Host.Creds().ReadWithUser(zedCredSpec("")); err == nil && found {
			liveUserID = strings.TrimSpace(u)
			liveToken = strings.TrimSpace(string(tok))
		}
	}
	signedIn := liveUserID != "" && liveToken != ""
	resolvedActive := activeID
	matched := false
	activeLabel := liveUserID
	if signedIn {
		for _, acc := range accs {
			creds := p.openCredentials(acc)
			pl := decodePayload(acc)
			if creds.AccessToken == liveToken ||
				(creds.UserID != "" && creds.UserID == liveUserID) ||
				(pl.UserID != "" && pl.UserID == liveUserID) {
				resolvedActive = acc.ID
				activeLabel = spi.NonEmptyOr(pl.GitHubLogin, spi.NonEmptyOr(acc.DisplayName, acc.Identity))
				matched = true
				break
			}
		}
	}

	st := spi.ClientStatus{
		Platform:        PlatformID,
		DisplayName:     "Zed",
		Detected:        exe.ExePath != "" || signedIn,
		Running:         running,
		CredentialPath:  zedCredTarget(),
		ClientExePath:   exe.ExePath,
		ClientExeExists: exe.ExePath != "",
		InstallKind:     exe.InstallKind,
		ActiveAccountID: resolvedActive,
		ActiveLabel:     activeLabel,
		DiskMatched:     matched,
	}
	if signedIn && !matched {
		st.SyncWarning = i18n.T("zed.localAccountNotImportedPrefix") + liveUserID + i18n.T("zed.localAccountNotImportedSuffix")
	}
	return st, resolvedActive
}
