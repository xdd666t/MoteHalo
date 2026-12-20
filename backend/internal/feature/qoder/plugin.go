package qoder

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
	"motehalo/backend/internal/ai/usage"
	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/i18n"
	_ "motehalo/backend/internal/feature/qoder/locales"
)

type Plugin struct {
	svc           spi.RuntimeServices
	CNAPIBase     string
	GlobalAPIBase string

	oauthMu sync.Mutex
	pending *pendingOAuth

	scanner    *qoderUsageScanner
	calibrator *usage.QuotaCalibrator
	ledger     *usage.CreditsLedger
}

var (
	_ spi.PlatformPlugin   = (*Plugin)(nil)
	_ spi.OAuthCapable     = (*Plugin)(nil)
	_ spi.CheckinCapable   = (*Plugin)(nil)
	_ spi.InstanceCapable  = (*Plugin)(nil)
	_ spi.UsageCapable            = (*Plugin)(nil)
	_ spi.UsageRecoveryCapable    = (*Plugin)(nil)
	_ spi.UsageCalibrationCapable = (*Plugin)(nil)
	_ spi.TransferCapable  = (*Plugin)(nil)
	_ spi.SettingsCapable       = (*Plugin)(nil)
	_ spi.CustomRPCCapable      = (*Plugin)(nil)
	_ spi.TokenKeepaliveCapable = (*Plugin)(nil)
)

func New() *Plugin {
	return &Plugin{
		CNAPIBase:     qoderCNOpenAPI,
		GlobalAPIBase: qoderGlobalOpenAPI,
	}
}

func (p *Plugin) Init(svc spi.RuntimeServices) {
	p.svc = svc
	cacheDir := ""
	if svc.Host != nil && svc.Host.Paths().DataDir != "" {
		cacheDir = filepath.Join(svc.Host.Paths().DataDir, "ai_usage", PlatformID)
	}
	p.scanner = newQoderUsageScanner(cacheDir)
	p.calibrator = usage.NewQuotaCalibrator(cacheDir)
	p.ledger = usage.NewCreditsLedger(cacheDir)
}

func (p *Plugin) Contract() contract.FeatureContract {
	return contract.FeatureContract{
		ID:          PlatformID,
		RPCPrefixes: []string{"qoder."},
		RPCSchemas: []contract.RPCSchemaEntry{
			{Method: "qoder.importTokens", ReqTS: "{ text: string; channel?: string }", RespTS: "{ added: number; updated: number }"},
		},
		FrontendPkg:      "feature/qoder-ui",
		TraceConstPrefix: "QODER",
	}
}

func (p *Plugin) RegisterRPC(reg contract.RPCRegistrar) {
	reg.Register("qoder.importTokens", func(ctx context.Context, raw json.RawMessage) (any, error) {
		in, err := contract.DecodeParams[struct {
			Text    string `json:"text"`
			Channel string `json:"channel"`
		}](raw)
		if err != nil {
			return nil, err
		}
		added, updated, err := p.ImportTokens(ctx, in.Text, in.Channel)
		if err != nil {
			return nil, err
		}
		p.svc.Events.NotifyPlatformChanged(PlatformID)
		return map[string]int{"added": added, "updated": updated}, nil
	})
}

func (p *Plugin) openAPIBase(ch string) string {
	spec := specForChannel(ch)
	if spec.IsCN && p.CNAPIBase != "" {
		return strings.TrimRight(p.CNAPIBase, "/")
	}
	if !spec.IsCN && p.GlobalAPIBase != "" {
		return strings.TrimRight(p.GlobalAPIBase, "/")
	}
	return spec.OpenAPIBase
}

func (p *Plugin) desktopDir(ch string) string {
	spec := specForChannel(ch)
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(p.svc.Host.HomeDir(), "Library", "Application Support", spec.DesktopDir)
	case "linux":
		return filepath.Join(p.svc.Host.HomeDir(), ".config", spec.DesktopDir)
	default:
		return filepath.Join(p.svc.Host.AppDataDir(), spec.DesktopDir)
	}
}

func (p *Plugin) cliDir(ch string) string {
	spec := specForChannel(ch)
	return filepath.Join(p.svc.Host.HomeDir(), spec.CLIDir, ".auth")
}

func (p *Plugin) ideDataRootForChannel(ch string, customPaths map[string]string) string {
	exe := p.resolveIDEExecutableForChannel(ch, customPaths)
	return resolvePortableOrDefaultIDEDataRoot(ch, exe.ExePath, p.svc.Host)
}

func (p *Plugin) ideStateDBPathForChannel(ch string, customPaths map[string]string) string {
	return filepath.Join(p.ideDataRootForChannel(ch, customPaths), "User", "globalStorage", "state.vscdb")
}

func (p *Plugin) openCredentials(acc spi.StoredAccount) Credentials {
	m := hostenv.UnsealJSONMap(p.svc.Host, acc.CredentialsSealed)
	if m == nil {
		return Credentials{}
	}
	c := Credentials{
		AccessToken:  hostenv.FirstString(m, "accessToken"),
		RefreshToken: hostenv.FirstString(m, "refreshToken"),
	}
	if v, ok := m["userInfoRaw"].(map[string]any); ok {
		c.UserInfoRaw = v
	}
	if v, ok := m["userPlanRaw"].(map[string]any); ok {
		c.UserPlanRaw = v
	}
	if v, ok := m["creditUsageRaw"].(map[string]any); ok {
		c.CreditUsageRaw = v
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
	if len(c.UserInfoRaw) > 0 {
		m["userInfoRaw"] = c.UserInfoRaw
	}
	if len(c.UserPlanRaw) > 0 {
		m["userPlanRaw"] = c.UserPlanRaw
	}
	if len(c.CreditUsageRaw) > 0 {
		m["creditUsageRaw"] = c.CreditUsageRaw
	}
	return hostenv.SealJSONMap(p.svc.Host, m)
}

func (p *Plugin) ResolveExecutable(customPaths map[string]string) spi.ExecutableTarget {
	for _, ch := range allQoderChannels {
		if t := p.resolveChannelExecutable(ch, customPaths); t.ExePath != "" {
			return t
		}
	}
	return spi.ExecutableTarget{InstallKind: "none"}
}

func (p *Plugin) resolveChannelExecutable(ch string, customPaths map[string]string) spi.ExecutableTarget {
	spec := specForChannel(ch)
	if customPaths != nil {
		if c := strings.TrimSpace(customPaths[spec.Channel]); c != "" && hostenv.AppTargetExists(c) {
			return spi.ExecutableTarget{InstallKind: "exe", ExePath: c}
		}
		if !spec.IsCN {
			if c := strings.TrimSpace(customPaths[PlatformID]); c != "" && hostenv.AppTargetExists(c) {
				return spi.ExecutableTarget{InstallKind: "exe", ExePath: c}
			}
		}
	}
	if p.svc.Host == nil {
		return spi.ExecutableTarget{InstallKind: "none"}
	}
	appSpec := hostenv.DesktopAppSpec{
		WindowsExes:     spec.WindowsExes,
		WindowsFolders:  []string{"Qoder", "com.qoder.app.stable"},
		URLSchemes:      []string{"qoder"},
		CLIBinNames:     []string{"qodercli.exe", "qodercli.cmd"},
		DisplayNames:    []string{"Qoder"},
		MacAppNames:     []string{"Qoder.app"},
		LinuxBins:       []string{"qoder"},
		LinuxExtraPaths: []string{"/usr/bin/qoder", "/opt/Qoder/qoder"},
	}
	if spec.IsCN {
		appSpec = hostenv.DesktopAppSpec{
			WindowsExes:     spec.WindowsExes,
			WindowsFolders:  []string{"Qoder CN", "QoderCN", "com.qodercn.app.stable"},
			URLSchemes:      []string{"qodercn", "qoder-cn"},
			CLIBinNames:     []string{"qoderclicn.exe", "qoderclicn.cmd"},
			DisplayNames:    []string{"Qoder CN", "QoderCN"},
			MacAppNames:     []string{"Qoder CN.app", "QoderCN.app"},
			LinuxBins:       []string{"qoder-cn", "qodercn"},
			LinuxExtraPaths: []string{"/usr/bin/qoder-cn", "/opt/Qoder CN/qoder-cn"},
		}
	}
	if found := hostenv.DiscoverDesktopApp(p.svc.Host, appSpec); found != "" {
		return spi.ExecutableTarget{InstallKind: "exe", ExePath: found}
	}
	return spi.ExecutableTarget{InstallKind: "none"}
}

func (p *Plugin) StopClient(ctx context.Context, target string) error {
	var imgs []string
	var filters []string
	t := strings.ToLower(strings.TrimSpace(target))
	if t != "" {
		if t == "qoder_cn_ide" {
			t = ChannelCN
		}
		spec := specForChannel(t)
		imgs = append(imgs, spec.WindowsExes...)
		filters = append(filters, spec.MacAppFilters...)
	} else {
		for _, ch := range allQoderChannels {
			spec := specForChannel(ch)
			imgs = append(imgs, spec.WindowsExes...)
			filters = append(filters, spec.MacAppFilters...)
		}
	}
	return p.svc.Host.Launcher().StopProcessTree(ctx, imgs, filters, 14*time.Second)
}

func (p *Plugin) LaunchClient(ctx context.Context, target string) error {
	gs := p.svc.Store.GetGlobalSettings(ctx)
	t := strings.ToLower(strings.TrimSpace(target))
	if t == "cli" || t == "qoder_cli" || t == "qoder_cn_cli" {
		ch := ChannelCN
		if t == "qoder_cli" {
			ch = ChannelGlobal
		}
		return p.launchCLIChannel(ch, gs.CustomClientPaths, "")
	}
	if t == "qoder_cn_ide" {
		if ide := p.resolveIDEExecutableForChannel(ChannelCN, gs.CustomClientPaths); ide.ExePath != "" {
			_, err := p.svc.Host.Launcher().LaunchDetachedWithEnv(ide.ExePath, nil, nil, "")
			return err
		}
		return hostenv.MissingClientPathError("Qoder CN IDE")
	}
	var exe spi.ExecutableTarget
	missingLabel := i18n.T("qoder.clientLabel")
	if strings.TrimSpace(target) != "" {
		missingLabel = specForChannel(target).DisplayName + i18n.T("qoder.clientSuffix")
		exe = p.resolveChannelExecutable(target, gs.CustomClientPaths)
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
	var targets []spi.ClientTargetStatus
	anyDetected, anyRunning := false, false
	primaryExe, primaryCred, matchedID := "", "", ""

	for _, ch := range allQoderChannels {
		spec := specForChannel(ch)
		exe := p.resolveChannelExecutable(ch, gs.CustomClientPaths)
		running := p.svc.Host.Launcher().IsAnyMatchingRunning(spec.WindowsExes, spec.MacAppFilters)
		credOK, credPath := p.detectLocalCredential(ch)
		det := credOK || exe.ExePath != ""
		if det {
			anyDetected = true
			if primaryExe == "" && exe.ExePath != "" {
				primaryExe = exe.ExePath
			}
			if primaryCred == "" && credOK {
				primaryCred = credPath
			}
		}
		if running {
			anyRunning = true
		}
		var tMatch, tLabel string
		if credOK {
			tMatch, tLabel = p.matchChannelLocalAccount(ch, accs)
			if tMatch != "" && (matchedID == "" || tMatch == activeID) {
				matchedID = tMatch
			}
		}
		targets = append(targets, spi.ClientTargetStatus{
			ID: ch, Label: spec.DisplayName, Detected: det, Running: running,
			Path: exe.ExePath, ActiveAccountID: tMatch, ActiveLabel: tLabel, Synced: tMatch != "",
		})
	}
	if cnIDE := p.resolveIDEExecutableForChannel(ChannelCN, gs.CustomClientPaths); cnIDE.ExePath != "" {
		targets = append(targets, spi.ClientTargetStatus{
			ID: "qoder_cn_ide", Label: "Qoder CN IDE", Detected: true, Path: cnIDE.ExePath,
		})
	}
	if cnCLI := p.detectCLIBinaryForChannel(ChannelCN, gs.CustomClientPaths); cnCLI != "" {
		targets = append(targets, spi.ClientTargetStatus{
			ID: "qoder_cn_cli", Label: "Qoder CN CLI", Detected: true, Path: cnCLI,
		})
	}
	if glCLI := p.detectCLIBinaryForChannel(ChannelGlobal, gs.CustomClientPaths); glCLI != "" {
		targets = append(targets, spi.ClientTargetStatus{
			ID: "qoder_cli", Label: "Qoder CLI", Detected: true, Path: glCLI,
		})
	}
	st := spi.ClientStatus{
		Platform: PlatformID, DisplayName: "Qoder", Detected: anyDetected, Running: anyRunning,
		CredentialPath: primaryCred, ClientExePath: primaryExe, ClientExeExists: primaryExe != "",
		InstallKind: func() string {
			if primaryExe != "" {
				return "exe"
			}
			return "none"
		}(),
		ActiveAccountID: spi.NonEmptyOr(matchedID, activeID), DiskMatched: matchedID != "", Targets: targets,
	}
	for _, a := range accs {
		if a.ID == st.ActiveAccountID {
			pl := decodePayload(a)
			st.ActiveLabel = spi.NonEmptyOr(pl.DisplayName, spi.NonEmptyOr(a.DisplayName, a.Identity))
			break
		}
	}
	return st, matchedID
}

func (p *Plugin) matchChannelLocalAccount(ch string, accs []spi.StoredAccount) (string, string) {
	local, err := p.readLocalForChannel(ch)
	if err != nil {
		return "", ""
	}
	for _, a := range accs {
		pl := decodePayload(a)
		if pl.Channel != ch {
			continue
		}
		sameUID := pl.UserID != "" && local.UserID != "" && strings.EqualFold(pl.UserID, local.UserID)
		sameEmail := a.Identity != "" && !strings.EqualFold(a.Identity, "unknown@qoder.local") && strings.EqualFold(a.Identity, local.Email)
		if sameUID || sameEmail {
			return a.ID, spi.NonEmptyOr(pl.DisplayName, spi.NonEmptyOr(a.DisplayName, a.Identity))
		}
	}
	return "", ""
}

func (p *Plugin) ImportAliases() []string {
	return []string{PlatformID, ChannelCN}
}

func (p *Plugin) CockpitGroupConfigKeys() []string {
	return nil
}

func (p *Plugin) DedupeImportKey(cmd spi.UpsertAccountCmd) string {
	return strings.ToLower(cmd.ID)
}

func (p *Plugin) ClaimImportItem(raw map[string]any, hint string) (spi.UpsertAccountCmd, bool, error) {
	hintLow := strings.ToLower(strings.TrimSpace(hint))
	isQoderHint := hintLow == PlatformID || strings.Contains(hintLow, "qoder")

	userInfo, _ := raw["auth_user_info_raw"].(map[string]any)
	if userInfo == nil {
		userInfo, _ = raw["user_info_raw"].(map[string]any)
	}
	if userInfo == nil {
		userInfo, _ = raw["userInfo"].(map[string]any)
	}
	if userInfo == nil {
		userInfo, _ = raw["user"].(map[string]any)
	}
	if userInfo == nil {
		if s := hostenv.FirstString(raw, "userInfoRaw"); s != "" {
			_ = json.Unmarshal([]byte(s), &userInfo)
		}
	}
	userPlan, _ := raw["auth_user_plan_raw"].(map[string]any)
	if userPlan == nil {
		userPlan, _ = raw["userPlan"].(map[string]any)
	}
	creditUsage, _ := raw["auth_credit_usage_raw"].(map[string]any)
	if creditUsage == nil {
		creditUsage, _ = raw["creditUsage"].(map[string]any)
	}

	tok := spi.NonEmptyOr(
		hostenv.FirstString(raw, "access_token", "accessToken", "token", "security_oauth_token", "securityOauthToken"),
		hostenv.FirstString(userInfo, "token", "securityOauthToken", "accessToken", "access_token"),
	)
	if tok == "" && isQoderHint {
		tok = hostenv.FirstString(raw, "raw_token")
	}
	refreshTok := spi.NonEmptyOr(hostenv.FirstString(raw, "refreshToken", "refresh_token"), hostenv.FirstString(userInfo, "refreshToken", "refresh_token"))
	if tok == "" && refreshTok == "" {
		return spi.UpsertAccountCmd{}, false, nil
	}
	loginSrc := strings.ToLower(strings.TrimSpace(hostenv.FirstString(raw, "login_source")))
	hasQoderShape := isQoderHint || loginSrc == "qoder_cn" || loginSrc == "qoder" ||
		raw["qoderUsage"] != nil || raw["auth_user_info_raw"] != nil || raw["auth_credit_usage_raw"] != nil || raw["auth_user_plan_raw"] != nil
	if !hasQoderShape {
		return spi.UpsertAccountCmd{}, false, nil
	}

	chHint := spi.NonEmptyOr(hostenv.FirstString(raw, "_motehalo_channel", "channel"), hint)
	if chHint != "" {
		if err := validateChannelMarker(userInfo, userPlan, chHint); err != nil {
			return spi.UpsertAccountCmd{}, false, err
		}
		if err := validateChannelMarker(raw, nil, chHint); err != nil {
			return spi.UpsertAccountCmd{}, false, err
		}
	}
	ch := detectChannelFromMaps(chHint, userInfo, userPlan)
	if userInfo == nil {
		ch = detectChannelFromMaps(ch, raw, nil)
	}
	if err := validateChannelMarker(userInfo, userPlan, ch); err != nil {
		return spi.UpsertAccountCmd{}, false, err
	}
	uid := spi.NonEmptyOr(hostenv.FirstString(raw, "user_id", "userId", "uid"), hostenv.FirstString(userInfo, "id", "user_id", "uid"))
	email := strings.ToLower(spi.NonEmptyOr(hostenv.FirstString(raw, "email"), spi.NonEmptyOr(hostenv.FirstString(userInfo, "email"), "unknown@qoder.local")))
	name := spi.NonEmptyOr(hostenv.FirstString(raw, "display_name", "displayName", "name", "nickname"), hostenv.FirstString(userInfo, "name", "nickname"))
	exp := parseQoderMillis(hostenv.FirstNonNil(raw["expires_at"], raw["expiresAt"], userInfo["expireTime"]))
	in := upsertInput{
		Email: email, UserID: uid, DisplayName: name, Channel: ch,
		PlanType:       hostenv.FirstString(raw, "plan_type", "planType"),
		ExpiresAt:      exp,
		AccessToken:    tok,
		RefreshToken:   refreshTok,
		UserInfoRaw:    userInfo,
		UserPlanRaw:    userPlan,
		CreditUsageRaw: creditUsage,
	}
	cmd, err := p.buildUpsertCmd(in, "")
	if err != nil {
		return spi.UpsertAccountCmd{}, false, err
	}
	cmd.Tags = hostenv.ExtractStringSlice(raw, "tags")
	cmd.Notes = hostenv.FirstString(raw, "notes", "account_note", "note")
	for _, r := range []string{email, uid, hostenv.FirstString(raw, "id")} {
		if r != "" && r != "unknown@qoder.local" {
			cmd.ImportRefKeys = append(cmd.ImportRefKeys, strings.ToLower(r))
		}
	}
	return cmd, true, nil
}

func (p *Plugin) SanitizeExportAccount(acc spi.PortableAccount, _ string) spi.PortableAccount {
	acc.Credentials = hostenv.StripJSONKeys(acc.Credentials, "userPlanRaw", "creditUsageRaw")
	return acc
}
