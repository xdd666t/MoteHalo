package codebuddy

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
	_ "motehalo/backend/internal/feature/codebuddy/locales"
)

type Plugin struct {
	svc           spi.RuntimeServices
	CNBaseURL     string
	GlobalBaseURL string

	oauthMu sync.Mutex
	pending *pendingOAuth
}

var (
	_ spi.PlatformPlugin         = (*Plugin)(nil)
	_ spi.OAuthCapable           = (*Plugin)(nil)
	_ spi.CheckinCapable         = (*Plugin)(nil)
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
		CNBaseURL:     defaultCNBaseURL,
		GlobalBaseURL: defaultGlobalBaseURL,
	}
}

func (p *Plugin) Init(svc spi.RuntimeServices) {
	p.svc = svc
}

func (p *Plugin) Contract() contract.FeatureContract {
	return contract.FeatureContract{
		ID:          PlatformID,
		RPCPrefixes: []string{"codebuddy."},
		RPCSchemas: []contract.RPCSchemaEntry{
			{Method: "codebuddy.importTokens", ReqTS: "{ text: string; partitionKey?: string }", RespTS: "{ added: number; updated: number }"},
			{Method: "codebuddy.linkageStatus", ReqTS: "Record<string, never>", RespTS: "{ cliAvailable: boolean; cliBinaryPath?: string; cliAuthPath: string; cliAuthExists: boolean; vscodeDetected: boolean; vscodeDbPath?: string; jetbrainsTargets: Array<{ name: string; configDir: string; pluginInstalled: boolean }> }"},
			{Method: "codebuddy.launchCli", ReqTS: "{ accountId?: string; workDir?: string }", RespTS: "{ launched: boolean; authPath: string }"},
			{Method: "codebuddy.terminalFollowStatus", ReqTS: "Record<string, never>", RespTS: "{ installed: boolean; pointerPath: string; pointerExists: boolean; activePartition?: string; activeAccountId?: string; profilePaths: string[]; installedProfiles: string[] }"},
			{Method: "codebuddy.installTerminalFollow", ReqTS: "Record<string, never>", RespTS: "{ installed: boolean; pointerPath: string; pointerExists: boolean; activePartition?: string; activeAccountId?: string; profilePaths: string[]; installedProfiles: string[] }"},
			{Method: "codebuddy.uninstallTerminalFollow", ReqTS: "Record<string, never>", RespTS: "{ installed: boolean; pointerPath: string; pointerExists: boolean; activePartition?: string; activeAccountId?: string; profilePaths: string[]; installedProfiles: string[] }"},
		},
		FrontendPkg:      "feature/codebuddy-ui",
		TraceConstPrefix: "CODEBUDDY",
	}
}

func (p *Plugin) RegisterRPC(reg contract.RPCRegistrar) {
	reg.Register("codebuddy.importTokens", func(ctx context.Context, raw json.RawMessage) (any, error) {
		in, err := contract.DecodeParams[struct {
			Text         string `json:"text"`
			PartitionKey string `json:"partitionKey"`
		}](raw)
		if err != nil {
			return nil, err
		}
		added, updated, err := p.ImportTokens(ctx, in.Text, in.PartitionKey)
		if err != nil {
			return nil, err
		}
		p.svc.Events.NotifyPlatformChanged(PlatformID)
		return map[string]int{"added": added, "updated": updated}, nil
	})
	reg.Register("codebuddy.linkageStatus", func(ctx context.Context, _ json.RawMessage) (any, error) {
		return p.GetLinkageStatus(ctx), nil
	})
	reg.Register("codebuddy.launchCli", func(ctx context.Context, raw json.RawMessage) (any, error) {
		in, _ := contract.DecodeParams[struct {
			AccountID string `json:"accountId"`
			WorkDir   string `json:"workDir"`
		}](raw)
		authPath, err := p.LaunchCLI(ctx, in.AccountID, in.WorkDir)
		if err != nil {
			return nil, err
		}
		return map[string]any{"launched": true, "authPath": authPath}, nil
	})
	reg.Register("codebuddy.terminalFollowStatus", func(_ context.Context, _ json.RawMessage) (any, error) {
		return p.GetTerminalFollowStatus(), nil
	})
	reg.Register("codebuddy.installTerminalFollow", func(ctx context.Context, _ json.RawMessage) (any, error) {
		return p.InstallTerminalFollow(ctx)
	})
	reg.Register("codebuddy.uninstallTerminalFollow", func(_ context.Context, _ json.RawMessage) (any, error) {
		return p.UninstallTerminalFollow()
	})
}

func (p *Plugin) apiBase(partition string) string {
	spec := specForPartition(partition)
	if spec.IsCN {
		return strings.TrimRight(spi.NonEmptyOr(strings.TrimSpace(p.CNBaseURL), defaultCNBaseURL), "/")
	}
	return strings.TrimRight(spi.NonEmptyOr(strings.TrimSpace(p.GlobalBaseURL), defaultGlobalBaseURL), "/")
}

func (p *Plugin) dataRootForPartition(partition string) string {
	if p.svc.Host == nil {
		return ""
	}
	spec := specForPartition(partition)
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(p.svc.Host.HomeDir(), "Library", "Application Support", spec.DataDirName)
	case "linux":
		return filepath.Join(p.svc.Host.HomeDir(), ".config", spec.DataDirName)
	default:
		return filepath.Join(p.svc.Host.AppDataDir(), spec.DataDirName)
	}
}

func (p *Plugin) openCredentials(acc spi.StoredAccount) Credentials {
	m := hostenv.UnsealJSONMap(p.svc.Host, acc.CredentialsSealed)
	if m == nil {
		return Credentials{}
	}
	return Credentials{
		AccessToken:  hostenv.FirstString(m, "accessToken", "access_token"),
		RefreshToken: hostenv.FirstString(m, "refreshToken", "refresh_token"),
	}
}

func (p *Plugin) sealCredentials(c Credentials) string {
	m := map[string]any{}
	if c.AccessToken != "" {
		m["accessToken"] = c.AccessToken
	}
	if c.RefreshToken != "" {
		m["refreshToken"] = c.RefreshToken
	}
	return hostenv.SealJSONMap(p.svc.Host, m)
}

func (p *Plugin) resolveExecutableForPartition(customPaths map[string]string, partition string) spi.ExecutableTarget {
	spec := specForPartition(partition)
	if customPaths != nil {
		if c := strings.TrimSpace(customPaths[spec.Key]); c != "" && hostenv.AppTargetExists(c) {
			return spi.ExecutableTarget{InstallKind: "exe", ExePath: c}
		}
		if c := strings.TrimSpace(customPaths[PlatformID]); c != "" && hostenv.AppTargetExists(c) {
			return spi.ExecutableTarget{InstallKind: "exe", ExePath: c}
		}
	}
	if p.svc.Host != nil {
		appSpec := hostenv.DesktopAppSpec{
			WindowsExes:     spec.WindowsExes,
			WindowsFolders:  []string{spec.DataDirName},
			URLSchemes:      []string{"codebuddy"},
			DisplayNames:    []string{spec.DisplayName},
			MacAppNames:     []string{"CodeBuddy.app"},
			LinuxBins:       []string{"codebuddy"},
			LinuxExtraPaths: []string{"/usr/bin/codebuddy", "/opt/CodeBuddy/codebuddy"},
		}
		if spec.IsCN {
			appSpec.URLSchemes = []string{"codebuddy-cn", "codebuddycn"}
			appSpec.MacAppNames = []string{"CodeBuddy CN.app", "CodeBuddyCN.app"}
			appSpec.LinuxBins = []string{"codebuddy-cn", "codebuddycn"}
			appSpec.LinuxExtraPaths = []string{"/usr/bin/codebuddy-cn", "/opt/CodeBuddy CN/codebuddy-cn"}
		}
		if found := hostenv.DiscoverDesktopApp(p.svc.Host, appSpec); found != "" {
			return spi.ExecutableTarget{InstallKind: "exe", ExePath: found}
		}
	}
	return spi.ExecutableTarget{InstallKind: "none"}
}

func (p *Plugin) ResolveExecutable(customPaths map[string]string) spi.ExecutableTarget {
	if t := p.resolveExecutableForPartition(customPaths, PartitionCN); t.ExePath != "" {
		return t
	}
	return p.resolveExecutableForPartition(customPaths, PartitionGlobal)
}

func (p *Plugin) StopClient(ctx context.Context, target string) error {
	if strings.TrimSpace(target) != "" {
		spec := specForPartition(target)
		return p.svc.Host.Launcher().StopProcessTree(ctx, spec.WindowsExes, spec.MacAppFilters, 14*time.Second)
	}
	allFilters := append(append([]string(nil), specForPartition(PartitionCN).MacAppFilters...), specForPartition(PartitionGlobal).MacAppFilters...)
	return p.svc.Host.Launcher().StopProcessTree(ctx, []string{"CodeBuddy CN.exe", "CodeBuddyCN.exe", "CodeBuddy.exe"}, allFilters, 14*time.Second)
}

func (p *Plugin) LaunchClient(ctx context.Context, target string) error {
	var custom map[string]string
	if p.svc.Store != nil {
		custom = p.svc.Store.GetGlobalSettings(ctx).CustomClientPaths
	}
	part := PartitionCN
	if strings.TrimSpace(target) != "" {
		part = NormalizePartition(target)
	}
	exe := p.resolveExecutableForPartition(custom, part)
	if exe.ExePath == "" {
		exe = p.ResolveExecutable(custom)
	}
	if exe.ExePath == "" {
		return hostenv.MissingClientPathError(i18n.T("codebuddy.clientLabel", specForPartition(part).DisplayName))
	}
	_, err := p.svc.Host.Launcher().LaunchDetachedWithEnv(exe.ExePath, nil, nil, "")
	return err
}

func (p *Plugin) ReconcileClient(ctx context.Context, accs []spi.StoredAccount, activeID string) (spi.ClientStatus, string) {
	var custom map[string]string
	if p.svc.Store != nil {
		custom = p.svc.Store.GetGlobalSettings(ctx).CustomClientPaths
	}
	exeCN := p.resolveExecutableForPartition(custom, PartitionCN)
	exeGL := p.resolveExecutableForPartition(custom, PartitionGlobal)
	exe := exeCN
	if exe.ExePath == "" {
		exe = exeGL
	}
	cnRoot := p.dataRootForPartition(PartitionCN)
	glRoot := p.dataRootForPartition(PartitionGlobal)
	cnDB := hostenv.VSCodeStateDBPath(cnRoot)
	glDB := hostenv.VSCodeStateDBPath(glRoot)
	detected := exe.ExePath != "" || hostenv.FileExistsRegular(cnDB) || hostenv.FileExistsRegular(glDB)
	cnSpec := specForPartition(PartitionCN)
	glSpec := specForPartition(PartitionGlobal)
	cnRun := p.svc.Host != nil && p.svc.Host.Launcher().IsAnyMatchingRunning(cnSpec.WindowsExes, cnSpec.MacAppFilters)
	glRun := p.svc.Host != nil && p.svc.Host.Launcher().IsAnyMatchingRunning(glSpec.WindowsExes, glSpec.MacAppFilters)
	running := cnRun || glRun
	cliBin := p.detectCLIBinary(custom)
	targets := []spi.ClientTargetStatus{
		{ID: cnSpec.Key, Label: cnSpec.DisplayName, Detected: exeCN.ExePath != "" || hostenv.FileExistsRegular(cnDB), Running: cnRun, Path: exeCN.ExePath},
		{ID: glSpec.Key, Label: glSpec.DisplayName, Detected: exeGL.ExePath != "" || hostenv.FileExistsRegular(glDB), Running: glRun, Path: exeGL.ExePath},
		{ID: "codebuddy_cli", Label: "CodeBuddy Code CLI", Detected: cliBin != "", Path: cliBin},
	}

	credPath := cnDB
	if !hostenv.FileExistsRegular(cnDB) && hostenv.FileExistsRegular(glDB) {
		credPath = glDB
	}
	st := spi.ClientStatus{
		Platform:        PlatformID,
		DisplayName:     "CodeBuddy",
		Detected:        detected,
		Running:         running,
		CredentialPath:  credPath,
		ClientExePath:   exe.ExePath,
		ClientExeExists: exe.ExePath != "",
		InstallKind:     exe.InstallKind,
		ActiveAccountID: activeID,
		Targets:         targets,
	}

	parts := []string{PartitionCN, PartitionGlobal}
	for _, a := range accs {
		if a.ID != activeID {
			continue
		}
		part := decodePayload(a).Partition
		if part == PartitionGlobal {
			parts[0], parts[1] = parts[1], parts[0]
		}
		spec := specForPartition(part)
		st.Running = p.svc.Host != nil && p.svc.Host.Launcher().IsAnyMatchingRunning(spec.WindowsExes, spec.MacAppFilters)
		break
	}
	for _, part := range parts {
		tok, uid, err := p.readLocalTokenFromRoot(p.dataRootForPartition(part), part)
		if err != nil || tok == "" {
			continue
		}
		for _, a := range accs {
			pl := decodePayload(a)
			if pl.Partition != part {
				continue
			}
			creds := p.openCredentials(a)
			if creds.AccessToken == tok || (uid != "" && pl.UID == uid) {
				st.ActiveAccountID = a.ID
				st.ActiveLabel = spi.NonEmptyOr(pl.Nickname, spi.NonEmptyOr(pl.Email, a.Identity))
				st.DiskMatched = true
				activeID = a.ID
				return st, activeID
			}
		}
	}
	return st, activeID
}
