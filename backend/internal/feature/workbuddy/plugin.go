package workbuddy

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
	"motehalo/backend/internal/ai/usage"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/feature/workbuddy/codec"
	_ "motehalo/backend/internal/feature/workbuddy/locales"
)

type Plugin struct {
	svc              spi.RuntimeServices
	APIBase          string
	GlobalAPIBase    string
	wbKeyMu          sync.Mutex
	wbKeyCache       wbKeyState
	wbGlobalKeyCache wbKeyState
	WBKeyOverride    *wbOfficialKey
	scanner          *wbUsageScanner
	calibrator       *usage.QuotaCalibrator
	ledger           *usage.CreditsLedger
}

var (
	_ spi.PlatformPlugin          = (*Plugin)(nil)
	_ spi.OAuthCapable            = (*Plugin)(nil)
	_ spi.CheckinCapable          = (*Plugin)(nil)
	_ spi.InstanceCapable         = (*Plugin)(nil)
	_ spi.UsageCapable            = (*Plugin)(nil)
	_ spi.UsageRecoveryCapable    = (*Plugin)(nil)
	_ spi.UsageCalibrationCapable = (*Plugin)(nil)
	_ spi.AutoGuardCapable        = (*Plugin)(nil)
	_ spi.TransferCapable         = (*Plugin)(nil)
	_ spi.SettingsCapable         = (*Plugin)(nil)
	_ spi.TokenKeepaliveCapable   = (*Plugin)(nil)
)

func New() *Plugin {
	return &Plugin{
		APIBase:       "https://copilot.tencent.com",
		GlobalAPIBase: wbAIBaseURL,
	}
}

func (p *Plugin) apiBaseFor(partition string) string {
	if NormalizePartition(partition) == PartitionGlobal {
		return strings.TrimRight(spi.NonEmptyOr(strings.TrimSpace(p.GlobalAPIBase), wbAIBaseURL), "/")
	}
	return strings.TrimRight(spi.NonEmptyOr(strings.TrimSpace(p.APIBase), "https://copilot.tencent.com"), "/")
}

func (p *Plugin) Init(svc spi.RuntimeServices) {
	p.svc = svc
	cacheDir := ""
	if svc.Host != nil && svc.Host.Paths().DataDir != "" {
		cacheDir = filepath.Join(svc.Host.Paths().DataDir, "ai_usage", PlatformID)
	}
	p.scanner = newWBUsageScanner(cacheDir)
	p.calibrator = usage.NewQuotaCalibrator(cacheDir)
	p.ledger = usage.NewCreditsLedger(cacheDir)
}

func (p *Plugin) openCredentials(acc spi.StoredAccount) Credentials {
	m := hostenv.UnsealJSONMap(p.svc.Host, acc.CredentialsSealed)
	if m == nil {
		return Credentials{}
	}
	return Credentials{
		AccessToken:  hostenv.FirstString(m, "accessToken"),
		RefreshToken: hostenv.FirstString(m, "refreshToken"),
		AuthRaw:      hostenv.FirstString(m, "authRaw"),
		ProfileRaw:   hostenv.FirstString(m, "profileRaw"),
		QuotaRaw:     hostenv.FirstString(m, "quotaRaw"),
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
	if c.AuthRaw != "" {
		m["authRaw"] = c.AuthRaw
	}
	if c.ProfileRaw != "" {
		m["profileRaw"] = c.ProfileRaw
	}
	if c.QuotaRaw != "" {
		m["quotaRaw"] = c.QuotaRaw
	}
	return hostenv.SealJSONMap(p.svc.Host, m)
}

func (p *Plugin) resolveExecutableForPartition(customPaths map[string]string, partition string) spi.ExecutableTarget {
	spec := specForPartition(partition)
	if customPaths != nil {
		if c := strings.TrimSpace(customPaths[spec.PathKey]); c != "" && hostenv.AppTargetExists(c) {
			return spi.ExecutableTarget{InstallKind: "exe", ExePath: c}
		}
		if spec.IsCN {
			if c := strings.TrimSpace(customPaths[PlatformID]); c != "" && hostenv.AppTargetExists(c) {
				return spi.ExecutableTarget{InstallKind: "exe", ExePath: c}
			}
		}
	}
	if p.svc.Host != nil && runtime.GOOS != "windows" {
		if runtime.GOOS == "darwin" {
			if found := findWorkBuddyMacApp(p.svc.Host.HomeDir(), p.svc.Host.IsolatedHost(), spec.IsCN); found != "" {
				return spi.ExecutableTarget{InstallKind: "exe", ExePath: found}
			}
		} else {
			linuxBins := []string{"workbuddy-ai", "workbuddy"}
			linuxPaths := []string{"/usr/bin/workbuddy-ai", "/opt/WorkBuddy AI/workbuddy-ai"}
			if spec.IsCN {
				linuxBins = []string{"workbuddy-cn", "workbuddy"}
				linuxPaths = []string{"/usr/bin/workbuddy-cn", "/usr/bin/workbuddy", "/opt/WorkBuddy/workbuddy"}
			}
			if found := hostenv.FindDesktopApp(p.svc.Host.HomeDir(), p.svc.Host.IsolatedHost(), nil, linuxBins, linuxPaths); found != "" {
				return spi.ExecutableTarget{InstallKind: "exe", ExePath: found}
			}
		}
	}
	if runtime.GOOS == "windows" && p.svc.Host != nil {
		if found := hostenv.DiscoverDesktopApp(p.svc.Host, hostenv.DesktopAppSpec{
			WindowsExes:    spec.ExeNames,
			WindowsFolders: spec.InstallDirs,
			URLSchemes:     workbuddyURLSchemes(spec.IsCN),
			DisplayNames:   []string{spec.DisplayName},
		}); found != "" {
			return spi.ExecutableTarget{InstallKind: "exe", ExePath: found}
		}
	}
	return spi.ExecutableTarget{InstallKind: "none"}
}

func workbuddyURLSchemes(isCN bool) []string {
	if isCN {
		return []string{"workbuddy", "workbuddy-cn"}
	}
	return []string{"workbuddy-ai", "workbuddyai"}
}

func (p *Plugin) ResolveExecutable(customPaths map[string]string) spi.ExecutableTarget {
	if t := p.resolveExecutableForPartition(customPaths, PartitionCN); t.ExePath != "" {
		return t
	}
	return p.resolveExecutableForPartition(customPaths, PartitionGlobal)
}

func workbuddyMacAppPathFilters(partition string) []string {
	if strings.TrimSpace(partition) != "" {
		if NormalizePartition(partition) == PartitionGlobal {
			return []string{"WorkBuddyAI.app/", "WorkBuddy Global.app/"}
		}
		return []string{"WorkBuddy.app/"}
	}
	return []string{"WorkBuddy.app/", "WorkBuddyAI.app/", "WorkBuddy Global.app/"}
}

func (p *Plugin) StopClient(ctx context.Context, target string) error {
	if strings.TrimSpace(target) != "" {
		return p.svc.Host.Launcher().StopProcessTree(ctx, specForPartition(target).ExeNames, workbuddyMacAppPathFilters(target), 14*time.Second)
	}
	return p.svc.Host.Launcher().StopProcessTree(ctx, []string{"WorkBuddy.exe", "WorkBuddy-app.exe", "WorkBuddyAI.exe", "WorkBuddyAI-app.exe"}, workbuddyMacAppPathFilters(""), 14*time.Second)
}

func (p *Plugin) LaunchClient(ctx context.Context, target string) error {
	gs := p.svc.Store.GetGlobalSettings(ctx)
	var exe spi.ExecutableTarget
	missingLabel := i18n.T("workbuddy.clientLabel")
	if strings.TrimSpace(target) != "" {
		missingLabel = specForPartition(target).DisplayName + i18n.T("workbuddy.clientSuffix")
		exe = p.resolveExecutableForPartition(gs.CustomClientPaths, target)
	} else {
		exe = p.ResolveExecutable(gs.CustomClientPaths)
	}
	if exe.ExePath == "" {
		return hostenv.MissingClientPathError(missingLabel)
	}
	_, err := p.svc.Host.Launcher().LaunchDetachedWithEnv(exe.ExePath, nil, nil, "")
	return err
}

func (p *Plugin) ReconcileClient(ctx context.Context, accs []spi.StoredAccount, activeID string) (spi.ClientStatus, string) {
	gs := p.svc.Store.GetGlobalSettings(ctx)
	exeCN := p.resolveExecutableForPartition(gs.CustomClientPaths, PartitionCN)
	exeGL := p.resolveExecutableForPartition(gs.CustomClientPaths, PartitionGlobal)
	exe := exeCN
	if exe.ExePath == "" {
		exe = exeGL
	}
	hasCred, credPath := p.detectLocalCredential()
	cnRun := p.svc.Host.Launcher().IsAnyMatchingRunning(specForPartition(PartitionCN).ExeNames, workbuddyMacAppPathFilters(PartitionCN))
	glRun := p.svc.Host.Launcher().IsAnyMatchingRunning(specForPartition(PartitionGlobal).ExeNames, workbuddyMacAppPathFilters(PartitionGlobal))
	running := cnRun || glRun
	parts := []string{PartitionCN, PartitionGlobal}
	for _, a := range accs {
		if a.ID != activeID {
			continue
		}
		part := decodePayload(a).Partition
		if part == PartitionGlobal {
			parts[0], parts[1] = parts[1], parts[0]
		}
		running = p.svc.Host.Launcher().IsAnyMatchingRunning(specForPartition(part).ExeNames, workbuddyMacAppPathFilters(part))
		break
	}
	matchedID := p.identifyDiskAccount(ctx, accs, parts)
	targets := []spi.ClientTargetStatus{
		{ID: PlatformID, Label: specForPartition(PartitionCN).DisplayName, Detected: exeCN.ExePath != "" || hostenv.FileExistsRegular(p.authFilePathFor(PartitionCN)), Running: cnRun, Path: exeCN.ExePath},
		{ID: "workbuddy_ai", Label: specForPartition(PartitionGlobal).DisplayName, Detected: exeGL.ExePath != "" || hostenv.FileExistsRegular(p.authFilePathFor(PartitionGlobal)), Running: glRun, Path: exeGL.ExePath},
	}

	st := spi.ClientStatus{
		Platform: PlatformID, DisplayName: "WorkBuddy",
		Detected: hasCred || exe.ExePath != "", Running: running,
		CredentialPath: credPath, ClientExePath: exe.ExePath, ClientExeExists: exe.ExePath != "",
		InstallKind: exe.InstallKind, ActiveAccountID: spi.NonEmptyOr(matchedID, activeID),
		DiskMatched: matchedID != "", Targets: targets,
	}
	for _, a := range accs {
		if a.ID == st.ActiveAccountID {
			pl := decodePayload(a)
			st.ActiveLabel = spi.NonEmptyOr(pl.Nickname, spi.NonEmptyOr(a.DisplayName, a.Identity))
			break
		}
	}
	return st, matchedID
}

func (p *Plugin) identifyDiskAccount(ctx context.Context, accs []spi.StoredAccount, parts []string) string {
	for _, part := range parts {
		authFile := p.authFilePathFor(part)
		if !hostenv.FileExistsRegular(authFile) || hostenv.FileExistsRegular(logoutMarkerPath(authFile)) {
			continue
		}
		raw, err := os.ReadFile(authFile)
		if err != nil {
			continue
		}
		var doc map[string]any
		if json.Unmarshal(raw, &doc) != nil {
			continue
		}
		if containsWBEncryptedWrapper(doc) {
			cached := p.cachedOfficialKey(part)
			if cached == nil && p.svc.Host != nil && !p.svc.Host.IsolatedHost() {
				fetchCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
				if key, kErr := p.getOfficialKeyFor(fetchCtx, part); kErr == nil {
					cached = key
				}
				cancel()
			}
			if cached != nil {
				_ = decodeWBSessionWithKey(doc, cached)
			}
		}
		accObj, _ := doc["account"].(map[string]any)
		uid := spi.NonEmptyOr(hostenv.FirstString(doc, "uid"), hostenv.FirstString(accObj, "uid", "id"))
		email := spi.NonEmptyOr(hostenv.FirstString(doc, "email"), hostenv.FirstString(accObj, "email"))
		if uid == "" {
			if tok := extractWBJSONAccessToken(doc); tok != "" {
				uid, _ = extractWBTokenParts(tok)
			}
		}
		for _, a := range accs {
			pl := decodePayload(a)
			if pl.Partition != part {
				continue
			}
			if (uid != "" && strings.EqualFold(pl.UID, uid)) || (strings.Contains(email, "@") && strings.EqualFold(a.Identity, email)) {
				return a.ID
			}
		}
	}
	return ""
}

func (p *Plugin) ImportAliases() []string {
	return []string{PlatformID, PartitionGlobal}
}

func (p *Plugin) CockpitGroupConfigKeys() []string {
	return nil
}

func (p *Plugin) DedupeImportKey(cmd spi.UpsertAccountCmd) string {
	return strings.ToLower(cmd.ID)
}

// ClaimImportItem 认领 cockpit-tools / JSON 导出的 WorkBuddy 账号（保留 auth_raw / profile_raw / quota_raw / 签到与标签）。
func (p *Plugin) ClaimImportItem(raw map[string]any, hint string) (spi.UpsertAccountCmd, bool, error) {
	item, ok := codec.ParseImportItem(raw, hint)
	if !ok {
		return spi.UpsertAccountCmd{}, false, nil
	}
	return spi.UpsertAccountCmd{
		ID: item.ID, Platform: PlatformID, PartitionKey: item.Partition, Identity: item.Identity,
		DisplayName: item.DisplayName, Tags: item.Tags, Notes: item.Notes,
		CredentialsSealed: p.sealCredentials(item.Credentials),
		Payload:           hostenv.MustMarshalJSON(item.Payload),
		Quota:             item.Quota,
		ImportRefKeys:     item.ImportRefKeys,
	}, true, nil
}

func (p *Plugin) SanitizeExportAccount(acc spi.PortableAccount, _ string) spi.PortableAccount {
	acc.Credentials = hostenv.StripJSONKeys(acc.Credentials, "quotaRaw")
	return acc
}
