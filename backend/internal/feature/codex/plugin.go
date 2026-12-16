package codex

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/contract"
	"mote/backend/internal/core/process"
	"mote/backend/internal/feature/codex/degrade"
	"mote/backend/internal/feature/codex/proto"
	"mote/backend/internal/feature/codex/reset"
	"mote/backend/internal/feature/codex/revproxy"
	"mote/backend/internal/feature/codex/rollout"
	"mote/backend/internal/feature/codex/telemetry"
	"mote/backend/internal/feature/codex/wakeup"
)

// Plugin 是 Codex 平台的自治后端实现，实现全部必需与适用扩展 SPI。
type Plugin struct {
	svc              spi.RuntimeServices
	UsageURL         string
	AuthBaseURL      string
	CheckURL         string
	SubscriptionsURL string
	ResponsesURL     string
	OAuthClientID    string

	*wakeup.Manager
	*degrade.Engine
	*rollout.TaskResumer
	embeddedTelemetry
	embeddedReset
	revProxy *revproxy.Manager

	oauthDiscoveryMu sync.Mutex
	discoveredID     string
	oauthMu          sync.Mutex
	pending          *pendingOAuth
}

var (
	_ spi.PlatformPlugin            = (*Plugin)(nil)
	_ spi.OAuthCapable              = (*Plugin)(nil)
	_ spi.InstanceCapable           = (*Plugin)(nil)
	_ spi.UsageCapable              = (*Plugin)(nil)
	_ spi.UsageRecoveryCapable      = (*Plugin)(nil)
	_ spi.UsageCalibrationCapable   = (*Plugin)(nil)
	_ spi.LiveQuotaCapable          = (*Plugin)(nil)
	_ spi.LiveQuotaVerifyCapable    = (*Plugin)(nil)
	_ spi.RefreshFilterCapable      = (*Plugin)(nil)
	_ spi.UsageCycleCapable         = (*Plugin)(nil)
	_ spi.AutoGuardCapable          = (*Plugin)(nil)
	_ spi.AutoGuardInspectCapable   = (*Plugin)(nil)
	_ spi.LocalActivityWatchCapable = (*Plugin)(nil)
	_ spi.CandidatePrewarmCapable   = (*Plugin)(nil)
	_ spi.LivePreGuardSignalCapable = (*Plugin)(nil)
	_ spi.TaskResumeCapable         = (*Plugin)(nil)
	_ spi.TransferCapable           = (*Plugin)(nil)
	_ spi.SettingsCapable           = (*Plugin)(nil)
	_ spi.CustomRPCCapable          = (*Plugin)(nil)
	_ spi.TokenKeepaliveCapable     = (*Plugin)(nil)
	_ spi.WakeupCapable             = (*Plugin)(nil)
	_ spi.PluginLifecycleCapable    = (*Plugin)(nil)
)

func New() *Plugin {
	p := &Plugin{
		UsageURL:         "https://chatgpt.com/backend-api/wham/usage",
		AuthBaseURL:      "https://auth.openai.com",
		CheckURL:         "https://chatgpt.com/backend-api/accounts/check/v4-2023-04-27",
		SubscriptionsURL: "https://chatgpt.com/backend-api/subscriptions",
		ResponsesURL:     proto.DefaultResponsesURL,
	}
	p.Manager = wakeup.NewManager(p.wakeupDeps())
	p.Engine = degrade.NewEngine(p.degradeDeps())
	p.TaskResumer = rollout.NewTaskResumer(p.resumeDeps())
	p.EngineTelemetryInit()
	p.ResetEngineInit()
	p.revProxy = revproxy.NewManager(p.revproxyDeps())
	return p
}

func (p *Plugin) EngineTelemetryInit() {
	if p.Telemetry() == nil {
		p.telemetrySet(telemetry.NewEngine(p.telemetryDeps()))
	}
}

func (p *Plugin) ResetEngineInit() {
	if p.Reset() == nil {
		p.resetSet(reset.NewEngine(p.resetDeps()))
	}
}

func (p *Plugin) Telemetry() *telemetry.Engine { return p.telemetryEngine() }
func (p *Plugin) Reset() *reset.Engine         { return p.resetEngine() }
func (p *Plugin) RevProxy() *revproxy.Manager {
	if p.revProxy == nil {
		p.revProxy = revproxy.NewManager(p.revproxyDeps())
	}
	return p.revProxy
}
func (p *Plugin) OnRuntimeStart(ctx context.Context) {
	if p.revProxy != nil {
		p.revProxy.AutoRestoreOnStart(ctx)
	}
}
func (p *Plugin) OnRuntimeClose() {
	if p.revProxy != nil {
		p.revProxy.Close()
	}
}
func (p *Plugin) isLocalProxyConfigActive() bool {
	return revproxy.IsLocalConfigPointingToProxy(p.revProxy, p.codexHomeDir())
}

func (p *Plugin) Init(svc spi.RuntimeServices) {
	p.svc = svc
	if p.Manager == nil {
		p.Manager = wakeup.NewManager(p.wakeupDeps())
	} else {
		p.Manager.UpdateDeps(p.wakeupDeps())
	}
	if p.Engine == nil {
		p.Engine = degrade.NewEngine(p.degradeDeps())
	} else {
		p.Engine.UpdateDeps(p.degradeDeps())
	}
	if p.TaskResumer == nil {
		p.TaskResumer = rollout.NewTaskResumer(p.resumeDeps())
	} else {
		p.TaskResumer.UpdateDeps(p.resumeDeps())
	}
	if p.Telemetry() == nil {
		p.telemetrySet(telemetry.NewEngine(p.telemetryDeps()))
	}
	p.Telemetry().Init(p.telemetryDeps())
	if p.Reset() == nil {
		p.resetSet(reset.NewEngine(p.resetDeps()))
	} else {
		p.Reset().UpdateDeps(p.resetDeps())
	}
	if p.revProxy == nil {
		p.revProxy = revproxy.NewManager(p.revproxyDeps())
	} else {
		p.revProxy.UpdateDeps(p.revproxyDeps())
	}
}

func (p *Plugin) wakeupDeps() wakeup.Deps {
	return wakeup.Deps{
		Svc:          p.svc,
		ResponsesURL: func() string { return p.ResponsesURL },
		FallbackCLIRunner: func() wakeup.CodexCLIRunnerFunc {
			if p.DegradeCLIRunner != nil {
				return func(ctx context.Context, binary string, args []string, workDir string, extraEnv, removeEnv []string) (process.CaptureResult, error) {
					return p.DegradeCLIRunner(ctx, binary, args, workDir, nil, extraEnv, removeEnv)
				}
			}
			return nil
		},
		SyncFromLocal:       p.syncAccountFromLocalAuthority,
		IsUsedByClient:      p.isUsedByRunningClient,
		OpenCredentials:     p.openCredentials,
		SealCredentials:     p.sealCredentials,
		RefreshToken:        p.refreshTokenProto,
		PersistRotatedCreds: p.persistRotatedCredentialsIfCurrent,
		WriteBackLocalIdle:  p.writeBackLocalAuthIfMatchingAndIdle,
		RecordAuthError:     p.recordAuthError,
		ReconcileWriteback:  p.ReconcileInstanceWriteback,
		RefreshAccount:      p.RefreshAccount,
	}
}

func (p *Plugin) degradeDeps() degrade.Deps {
	return degrade.Deps{
		Svc:                p.svc,
		DetectCLI:          p.DetectCodexCLI,
		SyncFromLocal:      p.syncAccountFromLocalAuthority,
		OpenCredentials:    p.openCredentials,
		ReconcileWriteback: p.ReconcileInstanceWriteback,
		RefreshAccount:     p.RefreshAccount,
	}
}

func (p *Plugin) resumeDeps() rollout.ResumeDeps {
	return rollout.ResumeDeps{
		Svc:       p.svc,
		DetectCLI: p.DetectCodexCLI,
	}
}

func (p *Plugin) telemetryDeps() telemetry.Deps {
	return telemetry.Deps{
		Svc:               p.svc,
		CodexHomeDir:      p.codexHomeDir,
		LoadSettings:      p.loadSettings,
		Descriptor:        p.Descriptor,
		OpenCredentials:   p.openCredentials,
		SealCredentials:   p.sealCredentials,
		ResolveExecutable: p.ResolveExecutable,
		ProjectAccount:    p.ProjectAccount,
		RefreshToken:      p.refreshTokenProto,
		RecordAuthError:   p.recordAuthError,
	}
}

func (p *Plugin) resetDeps() reset.Deps {
	return reset.Deps{
		Svc:              p.svc,
		OpenCredentials:  p.openCredentials,
		ApplyAuthHeaders: p.applyAuthHeaders,
	}
}

func (p *Plugin) revproxyDeps() revproxy.Deps {
	return revproxy.Deps{
		Svc: p.svc, CodexHomeDir: p.codexHomeDir,
		OpenCredentials: p.openCredentials, SealCredentials: p.sealCredentials,
		LaunchCodexClient: func(ctx context.Context) error { return p.LaunchClient(ctx, "") },
		EstimateModelCost: func(model string, inTok, cachedTok, outTok int64) float64 {
			return revproxy.EstimateCostWithRates(p.PricingRates(), model, inTok, cachedTok, outTok)
		},
		ApplyProxyConfigToCodex: func(ctx context.Context, baseURL, apiKey string, autoRestart, syncWSL bool) error {
			cfg, home := p.loadSettings(ctx), p.codexHomeDir()
			return revproxy.ApplyProxySwitchOrchestration(ctx, p.svc.Host, home, cfg.WSLConfigDir, baseURL, apiKey, autoRestart, syncWSL,
				func(sw bool) { c := cfg; c.SyncWSL = sw; p.captureSwitchSnapshot(c, home, p.authJSONPath(), filepath.Join(home, "secrets", "codex_auth.age"), p.configTOMLPath()) },
				func(c context.Context) error { _, err := p.stopClientBeforeSwitch(c, "", revproxy.ProviderName, spi.SwitchOptions{Trigger: "manual"}, cfg); return err },
				func(c context.Context) { _, _ = p.restartClientAfterSwitch(c, "", revproxy.ProviderName, 0) })
		},
		RestoreCodexOfficial: func(ctx context.Context, lastID string, autoRestart, syncWSL bool) error {
			return revproxy.RestoreOfficialOrchestration(ctx, p.svc.Store, p.codexHomeDir(), p.loadSettings(ctx).WSLConfigDir, lastID, autoRestart, syncWSL,
				func(c context.Context, acc spi.StoredAccount, restart bool) error {
					_, err := p.SwitchAccount(c, acc, spi.SwitchOptions{Platform: PlatformID, AccountID: acc.ID, Trigger: "manual", AutoIdleWriteOnly: !restart})
					return err
				})
		},
	}
}

// Contract 声明 Codex 专属自治 RPC（codex.*），由 mote-cli 生成至 web/packages/feature/codex-ui/src/generated/。
func (p *Plugin) Contract() contract.FeatureContract {
	schemas := append([]contract.RPCSchemaEntry{
		{Method: "codex.cachedResetTimes", ReqTS: "{ accountId: string }", RespTS: "{ availableCount: number; credits: Array<{ grantedAt?: number; expiresAt?: number }>; checkedAt: number; confirmation?: string } | null"},
		{Method: "codex.getResetCreditTimes", ReqTS: "{ accountId: string }", RespTS: "{ availableCount: number; credits: Array<{ grantedAt?: number; expiresAt?: number }>; checkedAt: number; confirmation?: string }"},
		{Method: "codex.consumeResetCredit", ReqTS: "{ accountId: string; confirmation: string }", RespTS: "{ reset: boolean }"},
		{Method: "codex.upsertApiKey", ReqTS: "{ id?: string; name?: string; apiKey?: string; baseUrl?: string; model?: string; notes?: string }", RespTS: "{ accountId: string }"},
		{Method: "codex.wakeupCliStatus", ReqTS: "Record<string, never>", RespTS: "{ available: boolean; binaryPath?: string; version?: string; source?: string; message?: string; installDir?: string; installing?: boolean; installPhase?: string; targetVersion?: string; receivedBytes?: number; totalBytes?: number; installError?: string }"},
		{Method: "codex.installCli", ReqTS: "Record<string, never>", RespTS: "{ available: boolean; binaryPath?: string; version?: string; source?: string; message?: string; installDir?: string; installing?: boolean; installPhase?: string; targetVersion?: string; receivedBytes?: number; totalBytes?: number; installError?: string }"},
		{Method: "codex.cancelCliInstall", ReqTS: "Record<string, never>", RespTS: "{ available: boolean; binaryPath?: string; version?: string; source?: string; message?: string; installDir?: string; installing?: boolean; installPhase?: string; targetVersion?: string; receivedBytes?: number; totalBytes?: number; installError?: string }"},
		{Method: "codex.wakeupAccounts", ReqTS: "{ accountIds: string[]; engine?: \"cli\" | \"api\"; prompt?: string; model?: string; reasoningEffort?: string; refreshAfter?: boolean }", RespTS: "{ total: number; successCount: number; failureCount: number; cancelled?: boolean; engine: \"cli\" | \"api\"; model: string; prompt: string; durationMs: number; records: Array<{ accountId: string; email: string; workspaceName?: string; engine: \"cli\" | \"api\"; success: boolean; httpStatus?: number; model: string; reasoningEffort: string; reply?: string; error?: string; quotaRefreshError?: string; durationMs: number }> }"},
		{Method: "codex.cancelWakeup", ReqTS: "Record<string, never>", RespTS: "{ cancelled: boolean }"},
	}, degrade.RPCSchemas()...)
	schemas = append(schemas, revproxy.RPCSchemas()...)

	return contract.FeatureContract{
		ID:               PlatformID,
		RPCPrefixes:      []string{"codex."},
		RPCSchemas:       schemas,
		FrontendPkg:      "feature/codex-ui",
		TraceConstPrefix: "CODEX",
		Trace: &contract.TraceNamespace{
			Prefix: "codex",
			Defaults: revproxy.MergeTraceDefaults(degrade.MergeTraceDefaults(map[string]string{
				"codex.wakeup_engine":           WakeupEngineCLI,
				"codex.wakeup_model":            DefaultWakeupModel,
				"codex.wakeup_reasoning_effort": DefaultWakeupReasoningEffort,
				"codex.wakeup_prompt":           "",
				"codex.wakeup_sort_by":          "hourly",
			})),
		},
	}
}

func (p *Plugin) RegisterRPC(reg contract.RPCRegistrar) {
	p.Reset().RegisterRPC(reg)
	reg.Register("codex.upsertApiKey", func(ctx context.Context, raw json.RawMessage) (any, error) {
		in, err := contract.DecodeParams[APIKeyInput](raw)
		if err != nil {
			return nil, err
		}
		acc, err := p.UpsertAPIKey(ctx, in)
		if err != nil {
			return nil, err
		}
		if p.svc.Events != nil {
			p.svc.Events.NotifyPlatformChanged(PlatformID)
		}
		return map[string]any{"accountId": acc.ID}, nil
	})
	reg.Register("codex.wakeupCliStatus", func(ctx context.Context, _ json.RawMessage) (any, error) {
		return p.GetCLIStatus(ctx), nil
	})
	reg.Register("codex.installCli", func(_ context.Context, _ json.RawMessage) (any, error) {
		return p.StartCLIInstall()
	})
	reg.Register("codex.cancelCliInstall", func(ctx context.Context, _ json.RawMessage) (any, error) {
		return p.CancelCLIInstall(ctx), nil
	})
	reg.Register("codex.wakeupAccounts", func(ctx context.Context, raw json.RawMessage) (any, error) {
		in, err := contract.DecodeParams[WakeupAccountsInput](raw)
		if err != nil {
			return nil, err
		}
		return p.WakeupAccounts(ctx, in)
	})
	reg.Register("codex.cancelWakeup", func(_ context.Context, _ json.RawMessage) (any, error) {
		return map[string]any{"cancelled": p.CancelWakeup()}, nil
	})
	p.Engine.RegisterRPC(reg)
	p.RevProxy().RegisterRPC(reg)
}

func (p *Plugin) UpsertAPIKey(ctx context.Context, in APIKeyInput) (spi.StoredAccount, error) {
	rawKey := strings.TrimSpace(in.APIKey)
	if rawKey == "" && strings.TrimSpace(in.ID) == "" {
		return spi.StoredAccount{}, errors.New("API Key 不能为空")
	}
	var existing *spi.StoredAccount
	if strings.TrimSpace(in.ID) != "" {
		if acc, found, _ := p.svc.Store.GetAccount(ctx, strings.TrimSpace(in.ID)); found {
			existing = &acc
		}
	}
	var pl Payload
	var creds Credentials
	if existing != nil {
		pl = proto.DecodePayload(*existing)
		if m := hostenv.UnsealJSONMap(p.svc.Host, existing.CredentialsSealed); m != nil {
			creds.APIKey = hostenv.FirstString(m, "apiKey")
		}
	}
	pl.AuthMode, pl.PlanType = "apikey", "API_KEY"
	pl.APIBaseURL, pl.APIModel = strings.TrimSpace(in.BaseURL), strings.TrimSpace(in.Model)
	if rawKey != "" {
		creds.APIKey = rawKey
		pl.APIKeyMasked = spi.MaskSecret(rawKey)
	}
	sealed := hostenv.SealJSONMap(p.svc.Host, map[string]any{"apiKey": creds.APIKey})
	label := strings.TrimSpace(in.Name)
	if label == "" {
		if existing != nil && existing.DisplayName != "" {
			label = existing.DisplayName
		} else {
			label = "API Key (" + pl.APIKeyMasked + ")"
		}
	}
	id := spi.NonEmptyOr(strings.TrimSpace(in.ID), spi.StableID("codex_key", rawKey))
	acc, _, err := p.svc.Store.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: id, Platform: PlatformID, Identity: label, DisplayName: label,
		Notes: strings.TrimSpace(in.Notes), CredentialsSealed: sealed,
		Payload: hostenv.MustMarshalJSON(pl), MarkUsed: true,
	})
	return acc, err
}

func (p *Plugin) ResolveExecutable(customPaths map[string]string) spi.ExecutableTarget {
	custom := ""
	if customPaths != nil {
		custom = strings.TrimSpace(customPaths[PlatformID])
	}
	launcher := p.svc.Host.Launcher()
	storeInfo, hasStore := launcher.DetectStoreApp(
		[]string{"OpenAI.Codex", "OpenAI.ChatGPT"},
		[]string{"Codex"},
		[]string{"ChatGPT.exe", "Codex.exe"},
	)
	if custom != "" && hostenv.AppTargetExists(custom) {
		if process.IsWindowsAppsPath(custom) && hasStore && storeInfo.AppUserModelID != "" {
			if strings.EqualFold(filepath.Base(custom), "Codex.exe") &&
				strings.EqualFold(filepath.Dir(custom), filepath.Dir(storeInfo.MainExePath)) {
				custom = storeInfo.MainExePath
			}
			return spi.ExecutableTarget{InstallKind: "msix", StoreAppID: storeInfo.AppUserModelID, ExePath: custom, Version: storeInfo.Version}
		}
		return spi.ExecutableTarget{InstallKind: "exe", ExePath: custom}
	}
	if hasStore && storeInfo.AppUserModelID != "" {
		return spi.ExecutableTarget{InstallKind: "msix", StoreAppID: storeInfo.AppUserModelID, ExePath: storeInfo.MainExePath, Version: storeInfo.Version}
	}
	if p.svc.Host != nil {
		if found := hostenv.DiscoverDesktopApp(p.svc.Host, hostenv.DesktopAppSpec{
			WindowsExes:     []string{"Codex.exe", "ChatGPT.exe"},
			WindowsFolders:  []string{"Codex", "OpenAI Codex"},
			URLSchemes:      []string{"codex"},
			CLIBinNames:     []string{"codex.cmd", "codex.exe"},
			DisplayNames:    []string{"Codex"},
			MacAppNames:     []string{"Codex.app", "ChatGPT.app"},
			LinuxBins:       []string{"codex"},
			LinuxExtraPaths: []string{"/opt/homebrew/bin/codex", "/usr/local/bin/codex", "/usr/bin/codex"},
		}); found != "" {
			return spi.ExecutableTarget{InstallKind: "exe", ExePath: found}
		}
	}
	for _, cand := range p.candidateExePaths() {
		if hostenv.AppTargetExists(cand) {
			return spi.ExecutableTarget{InstallKind: "exe", ExePath: cand}
		}
	}
	return spi.ExecutableTarget{InstallKind: "none"}
}

func (p *Plugin) candidateExePaths() []string {
	if runtime.GOOS != "windows" {
		return nil
	}
	local, appData := p.svc.Host.LocalAppDir(), p.svc.Host.AppDataDir()
	return []string{
		filepath.Join(local, "Programs", "Codex", "Codex.exe"),
		filepath.Join(local, "Codex", "Codex.exe"),
		filepath.Join(appData, "npm", "codex.cmd"),
	}
}

func (p *Plugin) StopClient(ctx context.Context, _ string) error {
	return proto.StopDesktop(ctx, p.svc.Host, p.desktopTarget(ctx, p.loadSettings(ctx)), false)
}

func (p *Plugin) desktopTarget(ctx context.Context, cfg Settings) spi.ExecutableTarget {
	gs := p.svc.Store.GetGlobalSettings(ctx)
	return proto.DesktopTarget(p.ResolveExecutable(gs.CustomClientPaths), cfg.SpecifiedAppPath)
}
func (p *Plugin) LaunchClient(ctx context.Context, _ string) error {
	target := p.desktopTarget(ctx, p.loadSettings(ctx))
	switch target.InstallKind {
	case "msix":
		return p.svc.Host.Launcher().LaunchStoreApp(ctx, target.StoreAppID)
	case "exe":
		_, err := p.svc.Host.Launcher().LaunchDetachedWithEnv(target.ExePath, nil, nil, "")
		return err
	default:
		return errors.New("未检测到 Codex 客户端可执行文件，请在设置中手动指定路径")
	}
}

func (p *Plugin) ReconcileClient(ctx context.Context, accs []spi.StoredAccount, activeID string) (spi.ClientStatus, string) {
	exeTarget := p.desktopTarget(ctx, p.loadSettings(ctx))
	hasCred, credPath := p.detectLocalCredential()
	running, probeErr := proto.DesktopRunning(p.svc.Host, exeTarget)

	st := spi.ClientStatus{
		Platform: PlatformID, DisplayName: "Codex",
		Detected: hasCred || exeTarget.InstallKind != "none", Running: running, ProbeError: probeErr,
		CredentialPath: credPath, ClientExePath: exeTarget.ExePath,
		ClientExeExists: exeTarget.InstallKind != "none", InstallKind: exeTarget.InstallKind,
		StoreAppID: exeTarget.StoreAppID, InstalledVersion: exeTarget.Version,
	}

	matchedID := ""
	if p.isLocalProxyConfigActive() {
		st.ActiveAccountID = revproxy.VirtualActiveID
		st.ActiveLabel = "Codex 反代池"
		st.DiskMatched = true
		return st, ""
	}
	if raw, err := p.readLocalAuthRaw(); err == nil && len(raw) > 0 {
		if matched, ok := proto.MatchBestAccount(raw, accs, p.openCredentials); ok {
			matchedID = matched.ID
			st.ActiveAccountID = matched.ID
			st.ActiveLabel = spi.NonEmptyOr(matched.Identity, matched.DisplayName)
			st.DiskMatched = true
		}
	}
	if matchedID == "" && activeID != "" {
		st.ActiveAccountID = activeID
		for _, a := range accs {
			if a.ID == activeID {
				st.ActiveLabel = spi.NonEmptyOr(a.Identity, a.DisplayName)
				break
			}
		}
	}
	return st, matchedID
}

func (p *Plugin) ImportAliases() []string          { return []string{PlatformID, "openai"} }
func (p *Plugin) CockpitGroupConfigKeys() []string { return []string{"codex_account_groups"} }
func (p *Plugin) DedupeImportKey(cmd spi.UpsertAccountCmd) string {
	return strings.ToLower(cmd.ID)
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
		APIKey:       hostenv.FirstString(m, "apiKey"),
	}
}

func (p *Plugin) sealCredentials(c Credentials) string {
	m := make(map[string]any, 4)
	if c.AccessToken != "" {
		m["accessToken"] = c.AccessToken
	}
	if c.RefreshToken != "" {
		m["refreshToken"] = c.RefreshToken
	}
	if c.IDToken != "" {
		m["idToken"] = c.IDToken
	}
	if c.APIKey != "" {
		m["apiKey"] = c.APIKey
	}
	return hostenv.SealJSONMap(p.svc.Host, m)
}

func (p *Plugin) codexHomeDir() string {
	if p.svc.Host != nil && !p.svc.Host.IsolatedHost() {
		if env := strings.TrimSpace(os.Getenv("CODEX_HOME")); env != "" {
			return env
		}
	}
	if p.svc.Host == nil {
		return ".codex"
	}
	return filepath.Join(p.svc.Host.HomeDir(), ".codex")
}
