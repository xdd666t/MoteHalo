package antigravity

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/contract"
	"mote/backend/internal/feature/antigravity/agcli"
	"mote/backend/internal/feature/antigravity/proto"
	"mote/backend/internal/feature/antigravity/telemetry"
)

// Plugin 是 Antigravity 平台的自治后端实现，覆盖 OAuth/CLI/IDE/Desktop 三端切换、agy CLI 查额与安装、SQLite 会话用量扫描与实时推算。
type Plugin struct {
	svc               spi.RuntimeServices
	TokenURL          string
	UserURL           string
	OAuthClientID     string
	OAuthClientSecret string

	agOAuthState
	agQuotaCacheState
	agEmbeddedSubsystems
}

type cachedQuota struct {
	UpdatedAt time.Time
	Quota     *Quota
}

var (
	_ spi.PlatformPlugin            = (*Plugin)(nil)
	_ spi.OAuthCapable              = (*Plugin)(nil)
	_ spi.InstanceCapable           = (*Plugin)(nil)
	_ spi.UsageCapable              = (*Plugin)(nil)
	_ spi.UsageRecoveryCapable      = (*Plugin)(nil)
	_ spi.UsageCalibrationCapable   = (*Plugin)(nil)
	_ spi.PricingRefreshCapable     = (*Plugin)(nil)
	_ spi.PricingModelResolver      = (*Plugin)(nil)
	_ spi.LiveQuotaCapable          = (*Plugin)(nil)
	_ spi.LiveQuotaVerifyCapable    = (*Plugin)(nil)
	_ spi.RefreshFilterCapable      = (*Plugin)(nil)
	_ spi.RefreshPacingCapable      = (*Plugin)(nil)
	_ spi.UsageCycleCapable         = (*Plugin)(nil)
	_ spi.UsageModelGroupCapable    = (*Plugin)(nil)
	_ spi.TransferCapable           = (*Plugin)(nil)
	_ spi.SettingsCapable           = (*Plugin)(nil)
	_ spi.CustomRPCCapable          = (*Plugin)(nil)
)

func New() *Plugin {
	p := &Plugin{
		TokenURL: "https://oauth2.googleapis.com/token",
		UserURL:  "https://www.googleapis.com/oauth2/v2/userinfo",
		agQuotaCacheState: agQuotaCacheState{
			qCache: make(map[string]cachedQuota),
		},
	}
	p.Manager = agcli.NewManager(agcli.Deps{InstallRoots: p.installRoots})
	p.Engine = telemetry.NewEngine(telemetry.Deps{
		Descriptor:         p.Descriptor,
		LoadSettings:       p.loadSettings,
		ShouldAllowAutoRef: p.shouldAllowAGAutoRefresh,
		StateDBPaths:       p.stateDBPaths,
	})
	return p
}

func (p *Plugin) Init(svc spi.RuntimeServices) {
	p.svc = svc
	prevOverride, prevBase, prevLoopback, prevRunner := "", "", false, agcli.CLIRunner(nil)
	if p.Manager != nil {
		prevOverride = p.Manager.AgyBinaryOverride
		prevBase = p.Manager.AgyManifestBaseURL
		prevLoopback = p.Manager.AgyAllowLoopbackTest
		prevRunner = p.Manager.AgyRunner
	}
	p.Manager = agcli.NewManager(agcli.Deps{
		Svc:          svc,
		InstallRoots: p.installRoots,
	})
	p.Manager.AgyBinaryOverride = prevOverride
	p.Manager.AgyManifestBaseURL = prevBase
	p.Manager.AgyAllowLoopbackTest = prevLoopback
	p.Manager.AgyRunner = prevRunner

	p.Engine = telemetry.NewEngine(telemetry.Deps{
		Svc:                svc,
		Descriptor:         p.Descriptor,
		LoadSettings:       p.loadSettings,
		ShouldAllowAutoRef: p.shouldAllowAGAutoRefresh,
		StateDBPaths:       p.stateDBPaths,
	})
}

func (p *Plugin) Contract() contract.FeatureContract {
	return contract.FeatureContract{
		ID:          PlatformID,
		RPCPrefixes: []string{"antigravity."},
		RPCSchemas: []contract.RPCSchemaEntry{
			{Method: "antigravity.cliStatus", ReqTS: "{ force?: boolean }", RespTS: "AgyCLIInstallStatus"},
			{Method: "antigravity.installCli", ReqTS: "Record<string, never>", RespTS: "AgyCLIInstallStatus"},
			{Method: "antigravity.cancelCliInstall", ReqTS: "Record<string, never>", RespTS: "AgyCLIInstallStatus"},
		},
		FrontendPkg:      "feature/antigravity-ui",
		TraceConstPrefix: "ANTIGRAVITY",
		TSImports: []string{
			`import type { AgyCLIInstallStatus } from "../types";`,
		},
		Trace: &contract.TraceNamespace{
			Prefix: "antigravity",
			Defaults: map[string]string{
				"antigravity.cli_floating_dismissed": "false",
			},
		},
	}
}

func (p *Plugin) RegisterRPC(reg contract.RPCRegistrar) {
	reg.Register("antigravity.cliStatus", func(ctx context.Context, raw json.RawMessage) (any, error) {
		q, _ := contract.DecodeParams[struct {
			Force bool `json:"force"`
		}](raw)
		return p.GetCLIInstallStatus(ctx, q.Force), nil
	})
	reg.Register("antigravity.installCli", func(_ context.Context, _ json.RawMessage) (any, error) {
		return p.StartCLIInstall()
	})
	reg.Register("antigravity.cancelCliInstall", func(ctx context.Context, _ json.RawMessage) (any, error) {
		return p.CancelCLIInstall(ctx), nil
	})
}

func (p *Plugin) openCredentials(acc spi.StoredAccount) Credentials {
	m := hostenv.UnsealJSONMap(p.svc.Host, acc.CredentialsSealed)
	if m == nil {
		return Credentials{}
	}
	return Credentials{
		AccessToken:  hostenv.FirstString(m, "accessToken"),
		RefreshToken: hostenv.FirstString(m, "refreshToken"),
		IDToken:      hostenv.FirstString(m, "idToken"),
	}
}

func (p *Plugin) sealCredentials(c Credentials) string {
	m := make(map[string]any, 3)
	if c.AccessToken != "" {
		m["accessToken"] = c.AccessToken
	}
	if c.RefreshToken != "" {
		m["refreshToken"] = c.RefreshToken
	}
	if c.IDToken != "" {
		m["idToken"] = c.IDToken
	}
	return hostenv.SealJSONMap(p.svc.Host, m)
}

func (p *Plugin) ResolveExecutable(customPaths map[string]string) spi.ExecutableTarget {
	return p.resolveTargetExecutable("desktop", customPaths)
}

func (p *Plugin) resolveTargetExecutable(target string, customPaths map[string]string) spi.ExecutableTarget {
	if target == "cli" {
		if bin := p.DetectBinary(); bin != "" {
			return spi.ExecutableTarget{InstallKind: "exe", ExePath: bin}
		}
		return spi.ExecutableTarget{InstallKind: "none"}
	}
	key := PlatformID
	if target == "ide" {
		key = "antigravity_ide"
	}
	if c := strings.TrimSpace(customPaths[key]); c != "" && hostenv.AppTargetExists(c) {
		return spi.ExecutableTarget{InstallKind: "exe", ExePath: c}
	}
	if p.svc.Host == nil {
		return spi.ExecutableTarget{InstallKind: "none"}
	}
	if runtime.GOOS == "windows" {
		return p.resolveWindowsTargetExecutable(target)
	}
	return p.resolveUnixTargetExecutable(target)
}

func (p *Plugin) resolveUnixTargetExecutable(target string) spi.ExecutableTarget {
	macApps := []string{"Antigravity.app"}
	linuxBins := []string{"antigravity"}
	linuxPaths := []string{"/usr/bin/antigravity", "/opt/Antigravity/antigravity"}
	if target == "ide" {
		macApps = []string{"Antigravity IDE.app", "Antigravity.app"}
		linuxBins = []string{"antigravity-ide", "antigravity"}
		linuxPaths = []string{"/usr/bin/antigravity-ide", "/opt/Antigravity IDE/antigravity-ide"}
	}
	if found := hostenv.FindDesktopApp(p.svc.Host.HomeDir(), p.svc.Host.IsolatedHost(), macApps, linuxBins, linuxPaths); found != "" {
		return spi.ExecutableTarget{InstallKind: "exe", ExePath: found}
	}
	return spi.ExecutableTarget{InstallKind: "none"}
}

func (p *Plugin) resolveWindowsTargetExecutable(target string) spi.ExecutableTarget {
	local := p.svc.Host.LocalAppDir()
	cands := []string{
		filepath.Join(local, "Programs", "Antigravity", "Antigravity.exe"),
		filepath.Join(local, "Antigravity", "Antigravity.exe"),
	}
	if target == "ide" {
		cands = []string{filepath.Join(local, "Programs", "Antigravity IDE", "Antigravity IDE.exe")}
	} else if !p.svc.Host.IsolatedHost() {
		for _, envKey := range []string{"PROGRAMFILES", "PROGRAMFILES(X86)"} {
			if pf := os.Getenv(envKey); pf != "" {
				cands = append(cands, filepath.Join(pf, "Antigravity", "Antigravity.exe"))
			}
		}
	}
	for _, c := range cands {
		if hostenv.FileExistsRegular(c) {
			return spi.ExecutableTarget{InstallKind: "exe", ExePath: c}
		}
	}
	return spi.ExecutableTarget{InstallKind: "none"}
}

func (p *Plugin) StopClient(ctx context.Context, target string) error {
	var imgs, pathSubstrings []string
	var customKeys []string
	switch strings.ToLower(strings.TrimSpace(target)) {
	case "ide":
		imgs = []string{"Antigravity IDE.exe"}
		if runtime.GOOS == "darwin" {
			pathSubstrings = []string{"antigravity ide.app/"}
			customKeys = []string{"antigravity_ide"}
		}
	case "desktop":
		imgs = []string{"Antigravity.exe"}
		if runtime.GOOS == "darwin" {
			pathSubstrings = []string{"antigravity.app/"}
			customKeys = []string{PlatformID}
		}
	default:
		imgs = []string{"Antigravity.exe", "Antigravity IDE.exe"}
		if runtime.GOOS == "darwin" {
			pathSubstrings = []string{"antigravity.app/", "antigravity ide.app/"}
			customKeys = []string{PlatformID, "antigravity_ide"}
		}
	}
	if len(customKeys) > 0 && p.svc.Store != nil {
		gs := p.svc.Store.GetGlobalSettings(ctx)
		for _, key := range customKeys {
			if prefix := darwinCustomBundlePrefix(gs.CustomClientPaths[key]); prefix != "" {
				pathSubstrings = append(pathSubstrings, prefix)
			}
		}
	}
	return p.svc.Host.Launcher().StopProcessTree(ctx, imgs, pathSubstrings, 6*time.Second)
}

func (p *Plugin) LaunchClient(ctx context.Context, target string) error {
	return p.launchClientWithArgs(ctx, target, nil)
}

func (p *Plugin) launchClientWithArgs(ctx context.Context, target string, extraArgs []string) error {
	gs := p.svc.Store.GetGlobalSettings(ctx)
	t := strings.ToLower(strings.TrimSpace(target))
	if t == "cli" {
		return p.launchCLI("")
	}
	exe := p.resolveTargetExecutable(spi.NonEmptyOr(t, "desktop"), gs.CustomClientPaths)
	if exe.ExePath == "" {
		return errors.New("未检测到 Antigravity 客户端路径，请在设置中配置")
	}
	args := p.resolveLaunchDebugArgs(t, extraArgs)
	_, err := p.svc.Host.Launcher().LaunchDetachedWithEnv(exe.ExePath, args, nil, "")
	return err
}

func (p *Plugin) launchCLI(workDir string) error {
	bin := p.DetectBinary()
	if bin == "" {
		return errors.New("未检测到本机 agy CLI")
	}
	return p.svc.Host.Launcher().LaunchInTerminal(workDir, `"`+bin+`"`, nil)
}

func (p *Plugin) ReconcileClient(ctx context.Context, accs []spi.StoredAccount, activeID string) (spi.ClientStatus, string) {
	return p.reconcileClientTargets(ctx, accs, activeID)
}

func (p *Plugin) ImportAliases() []string { return []string{PlatformID, "antigravity_ide"} }

func (p *Plugin) CockpitGroupConfigKeys() []string { return []string{"account_groups"} }

func (p *Plugin) DedupeImportKey(cmd spi.UpsertAccountCmd) string {
	return strings.ToLower(spi.NonEmptyOr(cmd.Identity, cmd.ID))
}

// ClaimImportItem 认领 Antigravity 外部导出（cockpit-tools ZIP/JSON / Google refresh_token 1//...）。
func (p *Plugin) ClaimImportItem(raw map[string]any, hint string) (spi.UpsertAccountCmd, bool, error) {
	hintLow := strings.ToLower(strings.TrimSpace(hint))
	rt, access, idTok, projectID, isGCPTos, expirySec := extractImportTokens(raw, hintLow)
	pendingOAuth, _ := hostenv.ParseJSONBool(raw, "pending_oauth", "pendingOAuth")
	email := strings.ToLower(hostenv.FirstString(raw, "email"))
	if rt == "" && access == "" && (!pendingOAuth || email == "") {
		return spi.UpsertAccountCmd{}, false, nil
	}
	isAGHint := hintLow == PlatformID || strings.Contains(hintLow, "antigravity")
	if !strings.HasPrefix(rt, "1//") && !isAGHint && !pendingOAuth {
		return spi.UpsertAccountCmd{}, false, nil
	}
	if email == "" {
		email = spi.StableID("ag", spi.NonEmptyOr(rt, access)) + "@pending.local"
	}
	if expirySec == 0 {
		if v, ok := hostenv.JSONInt64Field(raw, "tokenExpirySec", "token_expiry_sec"); ok && v > 0 {
			expirySec = v
		}
	}
	disabled, _ := hostenv.ParseJSONBool(raw, "disabled")
	status := "active"
	if disabled {
		status = "disabled"
	}
	pl := Payload{
		ProjectID: projectID, IsGCPTos: isGCPTos, TokenExpirySec: expirySec,
		PendingOAuth: pendingOAuth && rt == "",
		ValidationURL: hostenv.FirstString(raw, "validation_url", "validationUrl"),
		ErrorReason:   hostenv.FirstString(raw, "disabled_reason", "disabledReason"),
	}
	var quotaRaw json.RawMessage
	if q := parseImportedAGQuota(raw["quota"], raw); q != nil {
		quotaRaw = hostenv.MustMarshalJSON(q)
	}
	var refs []string
	for _, r := range []string{email, hostenv.FirstString(raw, "id")} {
		if r != "" {
			refs = append(refs, strings.ToLower(r))
		}
	}
	return spi.UpsertAccountCmd{
		ID: spi.StableID("ag", email), Platform: PlatformID, Identity: email,
		DisplayName:       hostenv.FirstString(raw, "name", "displayName"),
		Tags:              hostenv.ExtractStringSlice(raw, "tags"),
		Notes:             hostenv.FirstString(raw, "notes", "note", "account_note", "remark"),
		Status:            status,
		CredentialsSealed: p.sealCredentials(Credentials{AccessToken: access, RefreshToken: rt, IDToken: idTok}),
		Payload:           hostenv.MustMarshalJSON(pl), Quota: quotaRaw, ImportRefKeys: refs,
	}, true, nil
}

func extractImportTokens(raw map[string]any, hintLow string) (rt, access, idTok, projectID string, isGCPTos bool, expirySec int64) {
	rt = hostenv.FirstString(raw, "refresh_token", "refreshToken")
	access = hostenv.FirstString(raw, "access_token", "accessToken")
	idTok = hostenv.FirstString(raw, "id_token", "idToken")
	projectID = validProjectID(hostenv.FirstString(raw, "project_id", "projectId"))
	isGCPTos, _ = hostenv.ParseJSONBool(raw, "is_gcp_tos", "isGcpTos")
	if tok, ok := raw["token"].(map[string]any); ok {
		rt = spi.NonEmptyOr(rt, hostenv.FirstString(tok, "refresh_token", "refreshToken"))
		access = spi.NonEmptyOr(access, hostenv.FirstString(tok, "access_token", "accessToken"))
		idTok = spi.NonEmptyOr(idTok, hostenv.FirstString(tok, "id_token", "idToken"))
		projectID = spi.NonEmptyOr(projectID, validProjectID(hostenv.FirstString(tok, "project_id", "projectId")))
		if gcp, gOK := hostenv.ParseJSONBool(tok, "is_gcp_tos", "isGcpTos"); gOK && gcp {
			isGCPTos = true
		}
		if v, vOK := hostenv.JSONInt64Field(tok, "expiry_timestamp", "expiryTimestamp"); vOK && v > 0 {
			expirySec = v
		}
	}
	if rt == "" {
		if rawTok := hostenv.FirstString(raw, "raw_token"); rawTok != "" && (strings.HasPrefix(rawTok, "1//") || hintLow == PlatformID || strings.Contains(hintLow, "antigravity")) {
			rt = rawTok
		}
	}
	return rt, access, idTok, projectID, isGCPTos, expirySec
}

func parseImportedAGQuota(raw any, parent map[string]any) *Quota {
	var q Quota
	m, hasQuotaMap := raw.(map[string]any)
	if hasQuotaMap && len(m) > 0 {
		if b, err := json.Marshal(m); err == nil {
			_ = json.Unmarshal(b, &q)
		}
		q.SubscriptionTier = spi.NonEmptyOr(q.SubscriptionTier, hostenv.FirstString(m, "subscription_tier", "subscriptionTier"))
		q.TierID = spi.NonEmptyOr(q.TierID, hostenv.FirstString(m, "tier_id", "tierId"))
		if !q.IsForbidden {
			if fb, ok := hostenv.ParseJSONBool(m, "is_forbidden", "isForbidden"); ok {
				q.IsForbidden = fb
			}
		}
	}
	if parent != nil {
		q.SubscriptionTier = spi.NonEmptyOr(q.SubscriptionTier, hostenv.FirstString(parent, "subscription_tier", "subscriptionTier"))
		q.TierID = spi.NonEmptyOr(q.TierID, hostenv.FirstString(parent, "tier_id", "tierId"))
	}
	if norm := proto.NormalizeSubscriptionTier(spi.NonEmptyOr(q.SubscriptionTier, q.TierID)); norm != "" {
		q.SubscriptionTier = norm
	}
	if hasQuotaMap && len(q.Models) == 0 {
		q.Models = parseImportedModels(m["models"])
	}
	if len(q.Buckets) == 0 && len(q.Models) > 0 {
		q.Buckets = buildAGBucketsFromModels(q.Models)
	}
	if q.SubscriptionTier == "" && len(q.Buckets) == 0 && len(q.Models) == 0 && !q.IsForbidden {
		return nil
	}
	if q.UpdatedAt == 0 {
		q.UpdatedAt = time.Now().UnixMilli()
	}
	return &q
}

func parseImportedModels(raw any) []ModelQuota {
	arr, ok := raw.([]any)
	if !ok {
		return nil
	}
	var models []ModelQuota
	for _, el := range arr {
		mm, mOK := el.(map[string]any)
		if !mOK {
			continue
		}
		name := hostenv.FirstString(mm, "name", "model", "id")
		if name == "" {
			continue
		}
		pct, _ := hostenv.JSONInt64Field(mm, "percentage", "remainingPercentage")
		resetRaw := hostenv.FirstString(mm, "reset_time", "resetTime", "resetRaw")
		resetAt := hostenv.ParseTimestampMs(hostenv.FirstNonNil(mm["resetAt"], mm["reset_at"], resetRaw))
		models = append(models, ModelQuota{
			Name: name, DisplayName: spi.NonEmptyOr(hostenv.FirstString(mm, "display_name", "displayName"), name),
			Percentage: hostenv.ClampQuotaInt(int(pct)), ResetAt: resetAt, ResetRaw: resetRaw,
		})
	}
	return models
}

func buildAGBucketsFromModels(models []ModelQuota) []QuotaBucket {
	type agg struct {
		minPct   int
		resetAt  int64
		resetRaw string
		seen     bool
	}
	groups := map[string]*agg{"gemini": {minPct: 101}, "claude": {minPct: 101}}
	for _, m := range models {
		key := proto.EventPoolKey(m.Name + " " + m.DisplayName)
		if key == "" {
			continue
		}
		g := groups[key]
		if !g.seen || m.Percentage < g.minPct {
			g.minPct, g.resetAt, g.resetRaw, g.seen = m.Percentage, m.ResetAt, m.ResetRaw, true
		}
	}
	var out []QuotaBucket
	for _, key := range []string{"gemini", "claude"} {
		g := groups[key]
		if !g.seen {
			continue
		}
		frac := float64(g.minPct) / 100.0
		out = append(out, QuotaBucket{
			Key: key + ":5h", Group: key, Period: "5h", Label: proto.FormatBucketLabel(key, "5h"),
			Percentage: g.minPct, RemainingFraction: &frac, ResetAt: g.resetAt, ResetRaw: g.resetRaw, Exhausted: g.minPct == 0,
		})
	}
	return out
}

func (p *Plugin) SanitizeExportAccount(acc spi.PortableAccount, _ string) spi.PortableAccount {
	return acc
}

func (p *Plugin) userDataDirs() []string {
	if p.svc.Host == nil {
		return nil
	}
	cands := []string{
		filepath.Join(p.svc.Host.AppDataDir(), "Antigravity IDE"),
		filepath.Join(p.svc.Host.AppDataDir(), "Antigravity"),
	}
	var out []string
	for _, c := range cands {
		if st, err := os.Stat(c); err == nil && st.IsDir() {
			out = append(out, c)
		}
	}
	return out
}

func (p *Plugin) stateDBPaths() []string {
	var out []string
	for _, dir := range p.userDataDirs() {
		db := filepath.Join(dir, "User", "globalStorage", "state.vscdb")
		if hostenv.FileExistsRegular(db) {
			out = append(out, db)
		}
	}
	return out
}
