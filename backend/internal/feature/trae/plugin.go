package trae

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
	"mote/backend/internal/ai/usage"
	"mote/backend/internal/core/contract"
)

type Plugin struct {
	svc           spi.RuntimeServices
	CNAPIBase     string
	GlobalAPIBase string

	oauthMu sync.Mutex
	pending *pendingOAuth

	fetcher    *traeUsageFetcher
	calibrator *usage.QuotaCalibrator
	ledger     *usage.CreditsLedger
}

var (
	_ spi.PlatformPlugin  = (*Plugin)(nil)
	_ spi.OAuthCapable    = (*Plugin)(nil)
	_ spi.CheckinCapable  = (*Plugin)(nil)
	_ spi.InstanceCapable = (*Plugin)(nil)
	_ spi.UsageCapable            = (*Plugin)(nil)
	_ spi.UsageCalibrationCapable = (*Plugin)(nil)
	_ spi.TransferCapable = (*Plugin)(nil)
	_ spi.SettingsCapable       = (*Plugin)(nil)
	_ spi.CustomRPCCapable      = (*Plugin)(nil)
	_ spi.TokenKeepaliveCapable = (*Plugin)(nil)
)

func New() *Plugin {
	return &Plugin{
		CNAPIBase:     traeAPIOriginCN,
		GlobalAPIBase: traeAPIOriginNormal,
	}
}

func (p *Plugin) Init(svc spi.RuntimeServices) {
	p.svc = svc
	cacheDir := ""
	if svc.Host != nil && svc.Host.Paths().DataDir != "" {
		cacheDir = filepath.Join(svc.Host.Paths().DataDir, "ai_usage", PlatformID)
	}
	p.fetcher = newTraeUsageFetcher(cacheDir)
	p.calibrator = usage.NewQuotaCalibrator(cacheDir)
	p.ledger = usage.NewCreditsLedger(cacheDir)
}

func (p *Plugin) Contract() contract.FeatureContract {
	return contract.FeatureContract{
		ID:          PlatformID,
		RPCPrefixes: []string{"trae."},
		RPCSchemas: []contract.RPCSchemaEntry{
			{Method: "trae.importTokens", ReqTS: "{ text: string; variant?: string }", RespTS: "{ added: number; updated: number }"},
		},
		FrontendPkg:      "feature/trae-ui",
		TraceConstPrefix: "TRAE",
	}
}

func (p *Plugin) RegisterRPC(reg contract.RPCRegistrar) {
	reg.Register("trae.importTokens", func(ctx context.Context, raw json.RawMessage) (any, error) {
		in, err := contract.DecodeParams[struct {
			Text    string `json:"text"`
			Variant string `json:"variant"`
		}](raw)
		if err != nil {
			return nil, err
		}
		added, updated, err := p.ImportTokens(ctx, in.Text, in.Variant)
		if err != nil {
			return nil, err
		}
		p.svc.Events.NotifyPlatformChanged(PlatformID)
		return map[string]int{"added": added, "updated": updated}, nil
	})
}

func (p *Plugin) openCredentials(acc spi.StoredAccount) Credentials {
	m := hostenv.UnsealJSONMap(p.svc.Host, acc.CredentialsSealed)
	if m == nil {
		return Credentials{}
	}
	return Credentials{
		AccessToken:    hostenv.FirstString(m, "accessToken"),
		RefreshToken:   hostenv.FirstString(m, "refreshToken"),
		AuthRaw:        hostenv.FirstString(m, "authRaw"),
		ProfileRaw:     hostenv.FirstString(m, "profileRaw"),
		EntitlementRaw: hostenv.FirstString(m, "entitlementRaw"),
		UsageRaw:       hostenv.FirstString(m, "usageRaw"),
		ServerRaw:      hostenv.FirstString(m, "serverRaw"),
		DeviceKeyPair:  hostenv.FirstString(m, "deviceKeyPair"),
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
	if c.EntitlementRaw != "" {
		m["entitlementRaw"] = c.EntitlementRaw
	}
	if c.UsageRaw != "" {
		m["usageRaw"] = c.UsageRaw
	}
	if c.ServerRaw != "" {
		m["serverRaw"] = c.ServerRaw
	}
	if c.DeviceKeyPair != "" {
		m["deviceKeyPair"] = c.DeviceKeyPair
	}
	return hostenv.SealJSONMap(p.svc.Host, m)
}

func (p *Plugin) ResolveExecutable(customPaths map[string]string) spi.ExecutableTarget {
	for _, v := range allTraeVariants {
		if t := p.resolveVariantExecutable(v, customPaths); t.ExePath != "" {
			return t
		}
	}
	return spi.ExecutableTarget{InstallKind: "none"}
}

func (p *Plugin) resolveVariantExecutable(variant string, customPaths map[string]string) spi.ExecutableTarget {
	spec := specForVariant(variant)
	if customPaths != nil {
		if c := strings.TrimSpace(customPaths[spec.Variant]); c != "" && hostenv.AppTargetExists(c) {
			return spi.ExecutableTarget{InstallKind: "exe", ExePath: c}
		}
	}
	if p.svc.Host != nil && runtime.GOOS != "windows" {
		macApps := []string{spec.DataDirName + ".app"}
		linuxBins := []string{strings.ToLower(strings.ReplaceAll(spec.DataDirName, " ", "-"))}
		if spec.Variant == VariantCN {
			macApps = append(macApps, "TraeWork CN.app", "TraeWork.app")
		} else if spec.Variant == VariantGlobal {
			macApps = append(macApps, "TraeWork.app")
		}
		for _, appName := range macApps {
			if found := hostenv.FindDesktopApp(p.svc.Host.HomeDir(), p.svc.Host.IsolatedHost(), []string{appName}, nil, nil); found != "" && traeAppMatchesVariant(found, spec.Variant) {
				return spi.ExecutableTarget{InstallKind: "exe", ExePath: found}
			}
		}
		if found := hostenv.FindDesktopApp(p.svc.Host.HomeDir(), p.svc.Host.IsolatedHost(), nil, linuxBins, []string{"/usr/bin/" + linuxBins[0], "/opt/" + spec.DataDirName + "/" + linuxBins[0]}); found != "" {
			return spi.ExecutableTarget{InstallKind: "exe", ExePath: found}
		}
	}
	if runtime.GOOS == "windows" && p.svc.Host != nil {
		local := p.svc.Host.LocalAppDir()
		folderNames := []string{spec.DataDirName}
		exeNames := append([]string(nil), spec.WindowsExes...)
		if spec.Variant == VariantCN {
			folderNames = append(folderNames, "TraeWork CN", "TraeWork")
			exeNames = append(exeNames, "TraeWork CN.exe", "TraeWork.exe")
		} else if spec.Variant == VariantGlobal {
			folderNames = append(folderNames, "TraeWork")
			exeNames = append(exeNames, "TraeWork.exe")
		}
		var dirs []string
		for _, fn := range folderNames {
			dirs = append(dirs, filepath.Join(local, "Programs", fn), filepath.Join(local, fn))
		}
		if !p.svc.Host.IsolatedHost() {
			if pf := os.Getenv("PROGRAMFILES"); pf != "" {
				for _, fn := range folderNames {
					dirs = append(dirs, filepath.Join(pf, fn))
				}
			}
		}
		for _, dir := range dirs {
			for _, exe := range exeNames {
				if cand := filepath.Join(dir, exe); hostenv.FileExistsRegular(cand) && traeAppMatchesVariant(cand, spec.Variant) {
					return spi.ExecutableTarget{InstallKind: "exe", ExePath: cand}
				}
			}
		}
	}
	return spi.ExecutableTarget{InstallKind: "none"}
}

func (p *Plugin) StopClient(ctx context.Context, target string) error {
	var imgs []string
	var filters []string
	if strings.TrimSpace(target) != "" {
		spec := specForVariant(target)
		imgs = spec.WindowsExes
		filters = spec.MacAppFilters
	} else {
		for _, v := range allTraeVariants {
			spec := specForVariant(v)
			imgs = append(imgs, spec.WindowsExes...)
			filters = append(filters, spec.MacAppFilters...)
		}
	}
	return p.svc.Host.Launcher().StopProcessTree(ctx, imgs, filters, 6*time.Second)
}

func (p *Plugin) LaunchClient(ctx context.Context, target string) error {
	gs := p.svc.Store.GetGlobalSettings(ctx)
	var exe spi.ExecutableTarget
	if strings.TrimSpace(target) != "" {
		exe = p.resolveVariantExecutable(target, gs.CustomClientPaths)
	} else {
		exe = p.ResolveExecutable(gs.CustomClientPaths)
	}
	if exe.ExePath == "" {
		return errors.New("未检测到本机 Trae 客户端路径，请在设置中指定")
	}
	_, err := p.svc.Host.Launcher().LaunchDetachedWithEnv(exe.ExePath, nil, nil, "")
	return err
}

func (p *Plugin) ReconcileClient(ctx context.Context, accs []spi.StoredAccount, activeID string) (spi.ClientStatus, string) {
	gs := p.svc.Store.GetGlobalSettings(ctx)
	var targets []spi.ClientTargetStatus
	anyDetected, anyRunning := false, false
	primaryExe, primaryCred, matchedID := "", "", ""

	for _, v := range allTraeVariants {
		spec := specForVariant(v)
		exe := p.resolveVariantExecutable(v, gs.CustomClientPaths)
		running := p.svc.Host.Launcher().IsAnyMatchingRunning(spec.WindowsExes, spec.MacAppFilters)
		storPath := p.storagePathForVariant(v)
		localAuth, authErr := readTraeLocalAuth(storPath, v)
		hasCred := authErr == nil && localAuth.AccessToken != ""
		det := hasCred || exe.ExePath != ""
		if det {
			anyDetected = true
			if primaryExe == "" && exe.ExePath != "" {
				primaryExe = exe.ExePath
			}
			if primaryCred == "" && hasCred {
				primaryCred = storPath
			}
		}
		if running {
			anyRunning = true
		}
		var tMatch, tLabel string
		if hasCred {
			tMatch, tLabel = matchTraeLocalAccount(accs, v, localAuth)
			if tMatch != "" && (matchedID == "" || tMatch == activeID) {
				matchedID = tMatch
			}
		}
		targets = append(targets, spi.ClientTargetStatus{
			ID: v, Label: spec.DisplayName, Detected: det, Running: running,
			Path: exe.ExePath, ActiveAccountID: tMatch, ActiveLabel: tLabel, Synced: tMatch != "",
		})
	}
	st := spi.ClientStatus{
		Platform: PlatformID, DisplayName: "Trae", Detected: anyDetected, Running: anyRunning,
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
			st.ActiveLabel = spi.NonEmptyOr(pl.Nickname, spi.NonEmptyOr(a.DisplayName, a.Identity))
			break
		}
	}
	return st, matchedID
}

func matchTraeLocalAccount(accs []spi.StoredAccount, variant string, localAuth upsertInput) (string, string) {
	for _, a := range accs {
		pl := decodePayload(a)
		if pl.Variant != variant {
			continue
		}
		if (pl.UserID != "" && localAuth.UserID == pl.UserID) ||
			(a.Identity != "" && a.Identity != "unknown" && strings.EqualFold(a.Identity, localAuth.Email)) {
			return a.ID, spi.NonEmptyOr(pl.Nickname, spi.NonEmptyOr(a.DisplayName, a.Identity))
		}
	}
	return "", ""
}

func (p *Plugin) ImportAliases() []string {
	return []string{PlatformID, VariantCN, VariantSolo, VariantSoloCN}
}

func (p *Plugin) CockpitGroupConfigKeys() []string {
	return nil
}

func (p *Plugin) DedupeImportKey(cmd spi.UpsertAccountCmd) string {
	return strings.ToLower(cmd.ID)
}

func (p *Plugin) ClaimImportItem(raw map[string]any, hint string) (spi.UpsertAccountCmd, bool, error) {
	hintLow := strings.ToLower(strings.TrimSpace(hint))
	isTraeHint := hintLow == PlatformID || strings.Contains(hintLow, "trae")

	authRaw, _ := raw["trae_auth_raw"].(map[string]any)
	if authRaw == nil {
		if s := hostenv.FirstString(raw, "authRaw"); s != "" {
			_ = json.Unmarshal([]byte(s), &authRaw)
		}
	}
	profRaw, _ := raw["trae_profile_raw"].(map[string]any)
	entRaw, _ := raw["trae_entitlement_raw"].(map[string]any)
	usageRaw, _ := raw["trae_usage_raw"].(map[string]any)
	srvRaw, _ := raw["trae_server_raw"].(map[string]any)

	tok := hostenv.FirstString(raw, "access_token", "accessToken", "token")
	if tok == "" && authRaw != nil {
		tok = hostenv.FirstString(authRaw, "token", "accessToken", "access_token")
	}
	if tok == "" && isTraeHint {
		tok = hostenv.FirstString(raw, "raw_token")
	}
	refreshTok := spi.NonEmptyOr(hostenv.FirstString(raw, "refresh_token", "refreshToken"), hostenv.FirstString(authRaw, "refreshToken", "refresh_token"))
	if tok == "" && refreshTok == "" {
		return spi.UpsertAccountCmd{}, false, nil
	}
	hasTraeShape := isTraeHint || authRaw != nil || entRaw != nil || usageRaw != nil || srvRaw != nil || raw["entitlement_raw"] != nil || raw["platformId"] != nil || raw["platform_id"] != nil
	if !hasTraeShape {
		return spi.UpsertAccountCmd{}, false, nil
	}

	variantHint := spi.NonEmptyOr(hostenv.FirstString(raw, "_mote_variant", "variant", "platform_id", "platformId"), hint)
	variant := detectTraeVariantFromMaps(variantHint, raw, authRaw, profRaw, srvRaw, entRaw)
	uid := hostenv.FirstString(raw, "user_id", "userId", "uid")
	email := strings.ToLower(spi.NonEmptyOr(hostenv.FirstString(raw, "email"), "unknown"))
	nick := hostenv.FirstString(raw, "nickname", "screen_name", "name")

	var dk *DeviceKeyPair
	if dkMap, ok := raw["device_key_pair"].(map[string]any); ok {
		if priv := hostenv.FirstString(dkMap, "privateKeyPEM"); priv != "" {
			dk = &DeviceKeyPair{PrivateKeyPEM: priv, PublicKeyPEM: hostenv.FirstString(dkMap, "publicKeyPEM")}
		}
	} else if s := hostenv.FirstString(raw, "deviceKeyPair"); s != "" {
		var tmp DeviceKeyPair
		if json.Unmarshal([]byte(s), &tmp) == nil && tmp.PrivateKeyPEM != "" {
			dk = &tmp
		}
	}

	in := upsertInput{
		Email: email, UserID: uid, Nickname: nick, Variant: variant,
		Region:         hostenv.FirstString(raw, "region", "storeRegion"),
		PlanType:       hostenv.FirstString(raw, "plan_type", "planType"),
		PlanResetAt:    hostenv.ParseTimestampMs(hostenv.FirstNonNil(raw["plan_reset_at"], raw["planResetAt"])),
		TokenType:      hostenv.FirstString(raw, "token_type", "tokenType"),
		ExpiresAt:      hostenv.ParseTimestampMs(hostenv.FirstNonNil(raw["expires_at"], raw["expiresAt"])),
		AccessToken:    tok,
		RefreshToken:   refreshTok,
		AuthRaw:        authRaw,
		ProfileRaw:     profRaw,
		EntitlementRaw: entRaw,
		UsageRaw:       usageRaw,
		ServerRaw:      srvRaw,
		UserTagRaw:     hostenv.FirstString(raw, "trae_usertag_raw", "userTagRaw"),
		DeviceKeyPair:  dk,
	}
	cmd := p.buildUpsertCmd(in, "")
	cmd.Tags = hostenv.ExtractStringSlice(raw, "tags")
	cmd.Notes = hostenv.FirstString(raw, "notes", "account_note", "note")
	for _, r := range []string{email, uid, hostenv.FirstString(raw, "id")} {
		if r != "" && r != "unknown" {
			cmd.ImportRefKeys = append(cmd.ImportRefKeys, strings.ToLower(r))
		}
	}
	return cmd, true, nil
}

func (p *Plugin) SanitizeExportAccount(acc spi.PortableAccount, _ string) spi.PortableAccount {
	acc.Credentials = hostenv.StripJSONKeys(acc.Credentials, "profileRaw", "entitlementRaw", "usageRaw", "serverRaw")
	return acc
}
