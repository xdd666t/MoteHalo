package codex

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/feature/codex/appserver"
	"motehalo/backend/internal/feature/codex/appserver/pkgupgrade"
	"motehalo/backend/internal/feature/codex/degrade"
	_ "motehalo/backend/internal/feature/codex/locales"
	"motehalo/backend/internal/feature/codex/proto"
	"motehalo/backend/internal/feature/codex/reset"
	"motehalo/backend/internal/feature/codex/revproxy"
	"motehalo/backend/internal/feature/codex/rollout"
	"motehalo/backend/internal/feature/codex/telemetry"
	"motehalo/backend/internal/feature/codex/wakeup"
)

// Plugin 是 Codex 平台的自治后端实现，实现全部必需与适用扩展 SPI。
type Plugin struct {
	svc              spi.RuntimeServices
	AuthBaseURL      string
	CheckURL         string
	SubscriptionsURL string
	OAuthClientID    string

	AppServer *appserver.Manager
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
	_ spi.CLIManageCapable          = (*Plugin)(nil)
	_ spi.TokenKeepaliveCapable     = (*Plugin)(nil)
	_ spi.WakeupCapable             = (*Plugin)(nil)
	_ spi.PluginLifecycleCapable    = (*Plugin)(nil)
)

func New() *Plugin {
	p := &Plugin{
		AuthBaseURL:      "https://auth.openai.com",
		CheckURL:         codexAccountsCheckURL,
		SubscriptionsURL: codexSubscriptionsURL,
	}
	p.AppServer = appserver.NewManager(p.appserverDeps())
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
	if p.AppServer != nil {
		p.AppServer.DrainActiveSessions(3 * time.Second)
	}
	if p.revProxy != nil {
		p.revProxy.Close()
	}
}
func (p *Plugin) isLocalProxyConfigActive() bool {
	return revproxy.IsLocalConfigPointingToProxy(p.revProxy, p.codexHomeDir())
}

func (p *Plugin) Init(svc spi.RuntimeServices) {
	p.svc = svc
	if p.AppServer == nil {
		p.AppServer = appserver.NewManager(p.appserverDeps())
	} else {
		p.AppServer.UpdateDeps(p.appserverDeps())
	}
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

func (p *Plugin) appserverDeps() appserver.Deps {
	return appserver.Deps{
		Svc:                p.svc,
		SyncFromLocal:      p.syncAccountFromLocalAuthority,
		IsUsedByClient:     p.isUsedByRunningClient,
		OpenCredentials:    p.openCredentials,
		ReconcileWriteback: p.ReconcileInstanceWriteback,
		WriteBackLocalIdle: p.writeBackLocalAuthIfMatchingAndIdle,
		OnDrainBeforeUpdate: func() {
			if p.Manager != nil {
				p.Manager.CancelWakeup()
			}
			if p.Engine != nil {
				if active := p.Engine.ActiveDegradeBatch(); active != nil && (active.Status == DegradeStatusRunning || active.Status == DegradeStatusCancelling) {
					_, _ = p.Engine.CancelDegradeBatch(active.ID)
				}
			}
		},
	}
}

func (p *Plugin) wakeupDeps() wakeup.Deps {
	return wakeup.Deps{
		Svc:            p.svc,
		AppServer:      p.AppServer,
		SaveRateLimits: p.SaveRateLimitsFromAppServer,
	}
}

func (p *Plugin) degradeDeps() degrade.Deps {
	return degrade.Deps{
		Svc:            p.svc,
		AppServer:      p.AppServer,
		SaveRateLimits: p.SaveRateLimitsFromAppServer,
	}
}

func (p *Plugin) resumeDeps() rollout.ResumeDeps {
	return rollout.ResumeDeps{
		Svc:       p.svc,
		DetectCLI: p.AppServer.DetectCLI,
	}
}

func (p *Plugin) telemetryDeps() telemetry.Deps {
	return telemetry.Deps{
		MergeProxyUsage: func(events []spi.UsageEvent, manual map[string]string, resolveKey func(accountID, accountLabel string) string) []spi.UsageEvent {
			return p.RevProxy().MergeUsage(events, manual, resolveKey)
		},
		Svc:               p.svc,
		CodexHomeDir:      p.codexHomeDir,
		LoadSettings:      p.loadSettings,
		Descriptor:        p.Descriptor,
		OpenCredentials:   p.openCredentials,
		SealCredentials:   p.sealCredentials,
		ResolveExecutable: p.ResolveExecutable,
		ProjectAccount:    p.ProjectAccount,
		RefreshAccountToken: func(ctx context.Context, acc spi.StoredAccount) (proto.RefreshedToken, string, error) {
			tb, errCode, err := p.refreshAccountTokenViaCLI(ctx, acc, false)
			return proto.RefreshedToken{IDToken: tb.IDToken, AccessToken: tb.AccessToken, RefreshToken: tb.RefreshToken}, errCode, err
		},
		RecordAuthError: p.recordAuthError,
	}
}

func (p *Plugin) resetDeps() reset.Deps {
	return reset.Deps{
		Svc:             p.svc,
		AppServer:       p.AppServer,
		OpenCredentials: p.openCredentials,
	}
}

func (p *Plugin) revproxyDeps() revproxy.Deps {
	return revproxy.Deps{
		Svc: p.svc, CodexHomeDir: p.codexHomeDir,
		OpenCredentials: p.openCredentials, SealCredentials: p.sealCredentials,
		SyncLocalAuthority:         p.syncActiveLocalAuthority,
		IsRefreshTokenOwnedByLocal: p.defaultProfileOwnsRefreshToken,
		LaunchCodexClient:          func(ctx context.Context) error { return p.LaunchClient(ctx, "") },
		EstimateModelCost: p.Telemetry().ProxyCostEstimator(),
		InvalidateUsage:   p.Telemetry().InvalidateUsageIndex,
		ResolveBoundOAuth: func(ctx context.Context, accountID string) (proto.Payload, proto.Credentials, string, error) {
			pl, creds, label, _, err := proto.ResolveBoundOAuthAccount(ctx, p.svc.Store, accountID, p.openCredentials, p.refreshExpiredBeforeSwitch)
			return pl, creds, label, err
		},
		ApplyProxyConfigToCodex: func(ctx context.Context, req revproxy.ApplyProxyRequest) (revproxy.ApplyProxyResult, error) {
			cfg, home, label := p.loadSettings(ctx), p.codexHomeDir(), spi.NonEmptyOr(req.BoundOAuthLabel, revproxy.ProviderName)
			target := p.desktopTarget(ctx, cfg)
			req.IsClientRunning = func() bool {
				running, _ := proto.DesktopRunning(p.svc.Host, target)
				return running
			}
			return revproxy.ApplyProxySwitchOrchestration(ctx, p.svc.Host, home, cfg.WSLConfigDir, req,
				func(sw bool) string {
					c := cfg
					c.SyncWSL = sw
					id, _, _ := p.captureSwitchSnapshot(c, home, p.authJSONPath(), filepath.Join(home, "secrets", "codex_auth.age"), p.configTOMLPath())
					return id
				},
				func(phase, detail string) {
					if p.svc.SwitchSafety != nil && req.TaskID != "" {
						p.svc.SwitchSafety.EmitPhase(req.TaskID, phase, label, detail)
					}
				},
				func(c context.Context) error {
					_, err := p.stopClientBeforeSwitch(c, req.TaskID, label, spi.SwitchOptions{Trigger: "manual"}, cfg)
					return err
				},
				func(c context.Context) string {
					_, w := p.restartClientAfterSwitch(c, req.TaskID, label, 0)
					return i18n.JoinSemi(w)
				})
		},
		RestoreCodexOfficial: func(ctx context.Context, req revproxy.RestoreOfficialRequest) (string, error) {
			cfg := p.loadSettings(ctx)
			target := p.desktopTarget(ctx, cfg)
			req.IsClientRunning = func() bool {
				running, _ := proto.DesktopRunning(p.svc.Host, target)
				return running
			}
			return revproxy.RestoreOfficialOrchestration(ctx, p.svc.Host, p.svc.Store, p.codexHomeDir(), cfg.WSLConfigDir, req,
				func(c context.Context, acc spi.StoredAccount, restart bool) (string, error) {
					res, err := p.SwitchAccount(c, acc, spi.SwitchOptions{Platform: PlatformID, AccountID: acc.ID, OperationID: req.TaskID, Trigger: "manual", AutoIdleWriteOnly: !restart})
					return res.RestartWarn, err
				},
				func(c context.Context, snapID string) error {
					if p.svc.SwitchSafety == nil {
						return nil
					}
					_, err := p.svc.SwitchSafety.RollbackSnapshot(c, snapID)
					return err
				})
		},
	}
}

// Contract 声明 Codex 专属自治 RPC（codex.*），由 motehalo-cli 生成至 web/packages/feature/codex-ui/src/generated/。
func (p *Plugin) Contract() contract.FeatureContract {
	const cliStatusTS = "{ available: boolean; compatible: boolean; compatReason?: string; binaryPath?: string; version?: string; latestVersion?: string; updateAvailable?: boolean; canUpgrade?: boolean; source?: string; message?: string; installDir?: string; installing?: boolean; installPhase?: string; targetVersion?: string; receivedBytes?: number; totalBytes?: number; installError?: string }"
	const modelCatalogTS = "{ models: Array<{ id: string; displayName: string; description?: string; defaultEffort: string; supportedEfforts: string[]; isDefault?: boolean; hidden?: boolean }>; defaultModel: string; source: string; updatedAt?: number }"
	schemas := append([]contract.RPCSchemaEntry{
		{Method: "codex.cachedResetTimes", ReqTS: "{ accountId: string }", RespTS: "{ availableCount: number; credits: Array<{ grantedAt?: number; expiresAt?: number }>; checkedAt: number; confirmation?: string } | null"},
		{Method: "codex.getResetCreditTimes", ReqTS: "{ accountId: string }", RespTS: "{ availableCount: number; credits: Array<{ grantedAt?: number; expiresAt?: number }>; checkedAt: number; confirmation?: string }"},
		{Method: "codex.consumeResetCredit", ReqTS: "{ accountId: string; confirmation: string }", RespTS: "{ reset: boolean }"},
		{Method: "codex.upsertApiKey", ReqTS: "{ id?: string; name?: string; apiKey?: string; baseUrl?: string; model?: string; notes?: string; boundOAuthAccountId?: string }", RespTS: "{ accountId: string }"},
		{Method: "codex.bindApiKeyOAuth", ReqTS: "{ accountId: string; oauthAccountId: string; taskId?: string }", RespTS: "{ ok: boolean; hotApplied: boolean; warning?: string }"},
		{Method: "codex.wakeupCliStatus", ReqTS: "Record<string, never>", RespTS: cliStatusTS},
		{Method: "codex.checkCliUpdate", ReqTS: "Record<string, never>", RespTS: cliStatusTS},
		{Method: "codex.installCli", ReqTS: "Record<string, never>", RespTS: cliStatusTS},
		{Method: "codex.cancelCliInstall", ReqTS: "Record<string, never>", RespTS: cliStatusTS},
		{Method: "codex.listModels", ReqTS: "{ accountId?: string; forceRefresh?: boolean }", RespTS: modelCatalogTS},
		{Method: "codex.wakeupAccounts", ReqTS: "{ accountIds: string[]; prompt?: string; model?: string; reasoningEffort?: string; refreshAfter?: boolean }", RespTS: "{ total: number; successCount: number; failureCount: number; cancelled?: boolean; engine: string; model: string; prompt: string; durationMs: number; records: Array<{ accountId: string; email: string; workspaceName?: string; engine: string; success: boolean; model: string; reasoningEffort: string; reply?: string; error?: string; quotaRefreshError?: string; durationMs: number }> }"},
		{Method: "codex.cancelWakeup", ReqTS: "Record<string, never>", RespTS: "{ cancelled: boolean }"},
		{Method: "codex.repairSessionProviders", ReqTS: "{ targetProvider?: string; dryRun?: boolean; closeClient?: boolean }", RespTS: "{ targetProvider: string; dryRun: boolean; scannedDbs: number; updatedDbs: number; mismatchedThreads: number; mismatchedCatalog: number; mismatchedRollouts: number; updatedThreads: number; updatedCatalog: number; updatedRollouts: number; providerCounts: Array<{ provider: string; count: number }>; backupDir?: string; encryptedContentCount?: number; encryptedContentWarning?: string; skippedCompressedRollouts?: number; skippedLockedDbs?: number; skippedUnusableDbs?: number; clientRunning: boolean; clientRestarted?: boolean; warning?: string }"},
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
	reg.Register("codex.bindApiKeyOAuth", func(ctx context.Context, raw json.RawMessage) (any, error) {
		in, err := contract.DecodeParams[struct {
			AccountID      string `json:"accountId"`
			OAuthAccountID string `json:"oauthAccountId"`
			TaskID         string `json:"taskId"`
		}](raw)
		if err != nil {
			return nil, err
		}
		hot, warn, err := p.BindAPIKeyOAuth(ctx, in.AccountID, in.OAuthAccountID, in.TaskID)
		if err != nil {
			return nil, err
		}
		return map[string]any{"ok": true, "hotApplied": hot, "warning": warn}, nil
	})
	reg.Register("codex.wakeupCliStatus", func(ctx context.Context, _ json.RawMessage) (any, error) {
		return p.AppServer.GetCLIStatus(ctx), nil
	})
	reg.Register("codex.checkCliUpdate", func(ctx context.Context, _ json.RawMessage) (any, error) {
		return p.AppServer.CheckCLIUpdate(ctx)
	})
	reg.Register("codex.installCli", func(ctx context.Context, _ json.RawMessage) (any, error) {
		return p.AppServer.StartCLIInstallWithOptions(ctx, spi.CLIUpgradeOptions{})
	})
	reg.Register("codex.cancelCliInstall", func(ctx context.Context, _ json.RawMessage) (any, error) {
		return p.AppServer.CancelCLIInstall(ctx), nil
	})
	reg.Register("codex.listModels", func(ctx context.Context, raw json.RawMessage) (any, error) {
		in, err := contract.DecodeParams[struct {
			AccountID    string `json:"accountId"`
			ForceRefresh bool   `json:"forceRefresh"`
		}](raw)
		if err != nil {
			return nil, err
		}
		return p.AppServer.GetModelCatalog(ctx, in.AccountID, in.ForceRefresh), nil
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
	reg.Register("codex.repairSessionProviders", func(ctx context.Context, raw json.RawMessage) (any, error) {
		in, err := contract.DecodeParams[RepairSessionProvidersInput](raw)
		if err != nil {
			return nil, err
		}
		return p.RepairSessionProviders(ctx, in)
	})
	p.Engine.RegisterRPC(reg)
	p.RevProxy().RegisterRPC(reg)
}

func (p *Plugin) UpsertAPIKey(ctx context.Context, in APIKeyInput) (spi.StoredAccount, error) {
	return proto.UpsertAPIKey(ctx, p.svc.Store, p.svc.Host, in)
}

func (p *Plugin) ListCLIStatuses(ctx context.Context, checkRemote, forceRemote bool) []spi.CLIStatusItem {
	return pkgupgrade.ListStatuses(ctx, p.AppServer, appserver.MinAppServerSemver, appserver.CompareSemver, checkRemote, forceRemote)
}
func (p *Plugin) StartCLIUpgrade(ctx context.Context, id string, opts spi.CLIUpgradeOptions) (spi.CLIStatusItem, error) {
	return pkgupgrade.StartUpgrade(ctx, p.AppServer, id, opts, appserver.MinAppServerSemver, appserver.CompareSemver)
}
func (p *Plugin) CancelCLIUpgrade(ctx context.Context, id string) (spi.CLIStatusItem, error) {
	return pkgupgrade.CancelUpgrade(ctx, p.AppServer, id, appserver.MinAppServerSemver, appserver.CompareSemver)
}
func (p *Plugin) OnCLICustomPathChanged(_ context.Context, id string) {
	if strings.EqualFold(strings.TrimSpace(id), pkgupgrade.ItemID) {
		p.AppServer.ClearCLICache()
	}
}

func (p *Plugin) ResolveExecutable(customPaths map[string]string) spi.ExecutableTarget {
	return proto.ResolveExecutable(p.svc.Host, customPaths)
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
		return errors.New(i18n.T("codex.clientExeNotDetected"))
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
		st.ActiveLabel = i18n.T("codex.revproxyPoolLabel")
		st.DiskMatched = true
		return st, ""
	}
	if matched, ok := proto.MatchDualTrackAPIKeyAccount(p.configTOMLPath(), accs, p.openCredentials); ok {
		matchedID = matched.ID
		st.ActiveAccountID = matched.ID
		st.ActiveLabel = spi.NonEmptyOr(matched.Identity, matched.DisplayName)
		st.DiskMatched = true
		return st, matchedID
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

// BindAPIKeyOAuth 委托 proto.BindAPIKeyOAuth 完成中转站 API Key 的 OAuth 绑定与激活态热更新。
func (p *Plugin) BindAPIKeyOAuth(ctx context.Context, accountID, oauthAccountID, taskID string) (bool, string, error) {
	return proto.BindAPIKeyOAuth(ctx, proto.BindAPIKeyOAuthParams{
		Svc: p.svc, ConfigTOMLPath: p.configTOMLPath(), RestartOnSwitch: p.loadSettings(ctx).RestartAppOnSwitch,
		IsProxyActive: p.isLocalProxyConfigActive, ReadLocalAuth: p.readLocalAuthRaw,
		OpenCreds: p.openCredentials, RefreshFn: p.refreshExpiredBeforeSwitch, SwitchFn: p.SwitchAccount,
	}, accountID, oauthAccountID, taskID)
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
