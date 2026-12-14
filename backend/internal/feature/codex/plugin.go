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
	"time"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/ai/usage"
	"mote/backend/internal/core/contract"
	"mote/backend/internal/core/process"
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

	oauthDiscoveryMu sync.Mutex
	discoveredID     string

	oauthMu sync.Mutex
	pending *pendingOAuth

	wakeupState
	cliInstallMu              sync.Mutex
	cliInstallJob             *codexCLIInstallJob
	CodexCLIBinaryOverride    string
	CodexCLIRunner            CodexCLIRunnerFunc
	DegradeCLIRunner          DegradeCLIRunnerFunc
	DegradeCLICapsOverride    *DegradeCLICapabilities
	DegradeSkipJitter         bool
	TaskResumeRunner          TaskResumeRunnerFunc
	WakeupSkipJitter          bool
	CodexNpmRegistryBaseURL   string
	CodexGitHubLatestURL      string
	CodexInstallAllowLoopback bool

	degradeMu        sync.Mutex
	degradeStore     *degradeStore
	activeDegrade    *degradeActiveJob
	degradeCapsMu    sync.Mutex
	degradeCapsCache map[string]DegradeCLICapabilities

	scanner    *rolloutScanner
	calibrator *usage.QuotaCalibrator
	liveLog    *usage.LiveQuotaDebugLogger
	liveCache  codexLiveQuotaCache

	resetCredits resetCreditCache

	reconcileMu sync.RWMutex
	reconciles  map[string]usage.LiveReconcileRecord

	smartMu      sync.Mutex
	smartHistory []int64
	smartStatus  spi.SmartRefreshStatus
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
)

func New() *Plugin {
	return &Plugin{
		UsageURL:         "https://chatgpt.com/backend-api/wham/usage",
		AuthBaseURL:      "https://auth.openai.com",
		CheckURL:         "https://chatgpt.com/backend-api/accounts/check/v4-2023-04-27",
		SubscriptionsURL: "https://chatgpt.com/backend-api/subscriptions",
		ResponsesURL:     DefaultResponsesURL,
		reconciles:       make(map[string]usage.LiveReconcileRecord),
	}
}

func (p *Plugin) Init(svc spi.RuntimeServices) {
	p.svc = svc
	cacheDir := ""
	if svc.Host != nil {
		if svc.Host.Paths().DataDir != "" {
			cacheDir = filepath.Join(svc.Host.Paths().DataDir, "ai_usage", PlatformID)
		}
		p.liveLog = usage.NewLiveQuotaDebugLogger(svc.Host.Paths(), svc.Host.Logger())
	}
	p.scanner = newRolloutScanner(cacheDir)
	p.calibrator = usage.NewQuotaCalibrator(cacheDir)
	if p.reconciles == nil {
		p.reconciles = make(map[string]usage.LiveReconcileRecord)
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
	}, degradeRPCSchemas()...)

	return contract.FeatureContract{
		ID:               PlatformID,
		RPCPrefixes:      []string{"codex."},
		RPCSchemas:       schemas,
		FrontendPkg:      "feature/codex-ui",
		TraceConstPrefix: "CODEX",
		Trace: &contract.TraceNamespace{
			Prefix: "codex",
			Defaults: mergeDegradeTraceDefaults(map[string]string{
				"codex.wakeup_engine":           WakeupEngineCLI,
				"codex.wakeup_model":            DefaultWakeupModel,
				"codex.wakeup_reasoning_effort": DefaultWakeupReasoningEffort,
				"codex.wakeup_prompt":           "",
				"codex.wakeup_sort_by":          "hourly",
			}),
		},
	}
}

func (p *Plugin) RegisterRPC(reg contract.RPCRegistrar) {
	reg.Register("codex.consumeResetCredit", p.consumeResetCredit)
	reg.Register("codex.cachedResetTimes", func(ctx context.Context, raw json.RawMessage) (any, error) {
		in, err := contract.DecodeParams[struct {
			AccountID string `json:"accountId"`
		}](raw)
		if err != nil {
			return nil, err
		}
		return p.cachedResetTimes(ctx, strings.TrimSpace(in.AccountID))
	})
	reg.Register("codex.getResetCreditTimes", func(ctx context.Context, raw json.RawMessage) (any, error) {
		in, err := contract.DecodeParams[struct {
			AccountID string `json:"accountId"`
		}](raw)
		if err != nil {
			return nil, err
		}
		return p.getResetCreditTimes(ctx, strings.TrimSpace(in.AccountID))
	})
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
	p.registerDegradeRPC(reg)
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
		pl = decodePayload(*existing)
		if m := hostenv.UnsealJSONMap(p.svc.Host, existing.CredentialsSealed); m != nil {
			creds.APIKey = hostenv.FirstString(m, "apiKey")
		}
	}
	pl.AuthMode = "apikey"
	pl.PlanType = "API_KEY"
	pl.APIBaseURL = strings.TrimSpace(in.BaseURL)
	pl.APIModel = strings.TrimSpace(in.Model)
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
	id := strings.TrimSpace(in.ID)
	if id == "" {
		id = spi.StableID("codex_key", rawKey)
	}
	acc, _, err := p.svc.Store.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID:                id,
		Platform:          PlatformID,
		Identity:          label,
		DisplayName:       label,
		Notes:             strings.TrimSpace(in.Notes),
		CredentialsSealed: sealed,
		Payload:           hostenv.MustMarshalJSON(pl),
		MarkUsed:          true,
	})
	return acc, err
}

func (p *Plugin) ResolveExecutable(customPaths map[string]string) spi.ExecutableTarget {
	custom := ""
	if customPaths != nil {
		custom = strings.TrimSpace(customPaths[PlatformID])
	}
	launcher := p.svc.Host.Launcher()
	// 新版商店包的桌面入口为 ChatGPT.exe，同目录的 Codex.exe 启动多开时会直接退出。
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
	if p.svc.Host != nil && runtime.GOOS != "windows" {
		if found := hostenv.FindDesktopApp(
			p.svc.Host.HomeDir(),
			p.svc.Host.IsolatedHost(),
			[]string{"Codex.app", "ChatGPT.app"},
			[]string{"codex"},
			[]string{"/opt/homebrew/bin/codex", "/usr/local/bin/codex", "/usr/bin/codex"},
		); found != "" {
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
	local := p.svc.Host.LocalAppDir()
	appData := p.svc.Host.AppDataDir()
	return []string{
		filepath.Join(local, "Programs", "Codex", "Codex.exe"),
		filepath.Join(local, "Codex", "Codex.exe"),
		filepath.Join(appData, "npm", "codex.cmd"),
	}
}

func (p *Plugin) StopClient(ctx context.Context, _ string) error {
	return p.svc.Host.Launcher().StopProcessTree(ctx, codexProcessNames(), codexMacAppPathFilters(), 6*time.Second)
}

func (p *Plugin) LaunchClient(ctx context.Context, _ string) error {
	cfg := p.loadSettings(ctx)
	if spec := strings.TrimSpace(cfg.SpecifiedAppPath); spec != "" && !process.IsWindowsAppsPath(spec) && hostenv.AppTargetExists(spec) {
		_, err := p.svc.Host.Launcher().LaunchDetachedWithEnv(spec, nil, nil, "")
		return err
	}
	gs := p.svc.Store.GetGlobalSettings(ctx)
	target := p.ResolveExecutable(gs.CustomClientPaths)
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
	gs := p.svc.Store.GetGlobalSettings(ctx)
	exeTarget := p.ResolveExecutable(gs.CustomClientPaths)
	hasCred, credPath := p.detectLocalCredential()
	running := p.svc.Host.Launcher().IsAnyMatchingRunning(codexProcessNames(), codexMacAppPathFilters())

	st := spi.ClientStatus{
		Platform:         PlatformID,
		DisplayName:      "Codex",
		Detected:         hasCred || exeTarget.InstallKind != "none",
		Running:          running,
		CredentialPath:   credPath,
		ClientExePath:    exeTarget.ExePath,
		ClientExeExists:  exeTarget.InstallKind != "none",
		InstallKind:      exeTarget.InstallKind,
		StoreAppID:       exeTarget.StoreAppID,
		InstalledVersion: exeTarget.Version,
	}

	matchedID := ""
	if raw, err := p.readLocalAuthRaw(); err == nil && len(raw) > 0 {
		for _, a := range accs {
			pl := decodePayload(a)
			creds := p.openCredentials(a)
			if rawMatchesAccount(raw, a, pl, creds) {
				matchedID = a.ID
				st.ActiveAccountID = a.ID
				st.ActiveLabel = spi.NonEmptyOr(a.Identity, a.DisplayName)
				st.DiskMatched = true
				break
			}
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

func (p *Plugin) ImportAliases() []string {
	return []string{PlatformID, "openai"}
}

func (p *Plugin) CockpitGroupConfigKeys() []string {
	return []string{"codex_account_groups"}
}

func (p *Plugin) DedupeImportKey(cmd spi.UpsertAccountCmd) string {
	return strings.ToLower(cmd.ID)
}

// ClaimImportItem 认领外部导出（cockpit-tools ZIP/JSON / OpenAI auth.json / 裸 sk- API Key）。
func (p *Plugin) ClaimImportItem(raw map[string]any, hint string) (spi.UpsertAccountCmd, bool, error) {
	hintLow := strings.ToLower(strings.TrimSpace(hint))
	isCodexHint := hintLow == PlatformID || strings.Contains(hintLow, "codex") || strings.Contains(hintLow, "openai")
	if rawTok := hostenv.FirstString(raw, "raw_token"); rawTok != "" {
		if strings.HasPrefix(rawTok, "sk-") {
			raw = map[string]any{"auth_mode": "apikey", "OPENAI_API_KEY": rawTok}
		} else if hostenv.DecodeJWTPayload(rawTok) != nil {
			raw = map[string]any{"access_token": rawTok}
		} else if isCodexHint {
			raw = map[string]any{"refresh_token": rawTok}
		}
	}
	if hintLow != "" && !isCodexHint {
		if _, hasOpenAI := raw["OPENAI_API_KEY"]; !hasOpenAI && hostenv.FirstString(raw, "chatgpt_account_id", "id_token") == "" {
			return spi.UpsertAccountCmd{}, false, nil
		}
	}
	tags := hostenv.ExtractStringSlice(raw, "tags")
	notes := hostenv.FirstString(raw, "account_note", "notes", "note")
	authMode := strings.ToLower(hostenv.FirstString(raw, "auth_mode", "authMode"))
	if apiKey := hostenv.FirstString(raw, "OPENAI_API_KEY", "openai_api_key", "api_key", "apiKey"); apiKey != "" && (strings.HasPrefix(apiKey, "sk-") || authMode == "apikey") {
		name := hostenv.FirstString(raw, "account_name", "displayName", "name", "label", "email")
		if name == "" {
			name = "API Key (" + spi.MaskSecret(apiKey) + ")"
		}
		pl := Payload{
			AuthMode: "apikey", PlanType: "API_KEY",
			APIBaseURL:   hostenv.FirstString(raw, "api_base_url", "base_url", "baseUrl", "apiBaseUrl"),
			APIModel:     hostenv.FirstString(raw, "model", "apiModel"),
			APIKeyMasked: spi.MaskSecret(apiKey),
		}
		return spi.UpsertAccountCmd{
			ID: spi.StableID("codex_key", apiKey), Platform: PlatformID, Identity: name, DisplayName: name,
			Tags: tags, Notes: notes,
			CredentialsSealed: hostenv.SealJSONMap(p.svc.Host, map[string]any{"apiKey": apiKey}),
			Payload:           hostenv.MustMarshalJSON(pl),
			ImportRefKeys:     []string{strings.ToLower(name)},
		}, true, nil
	}

	tokMap, _ := raw["tokens"].(map[string]any)
	access := hostenv.FirstString(raw, "access_token", "accessToken", "personal_access_token")
	refresh := hostenv.FirstString(raw, "refresh_token", "refreshToken")
	idTok := hostenv.FirstString(raw, "id_token", "idToken")
	accHint := hostenv.FirstString(raw, "account_id", "accountId", "chatgpt_account_id")
	if tokMap != nil {
		access = spi.NonEmptyOr(access, hostenv.FirstString(tokMap, "access_token", "accessToken"))
		refresh = spi.NonEmptyOr(refresh, hostenv.FirstString(tokMap, "refresh_token", "refreshToken"))
		idTok = spi.NonEmptyOr(idTok, hostenv.FirstString(tokMap, "id_token", "idToken"))
		accHint = spi.NonEmptyOr(accHint, hostenv.FirstString(tokMap, "account_id", "accountId", "chatgpt_account_id"))
	}
	if access == "" && refresh == "" {
		return spi.UpsertAccountCmd{}, false, nil
	}
	ident := ExtractIdentity(idTok, access)
	accID := spi.NonEmptyOr(accHint, ident.AccountID)
	orgID := spi.NonEmptyOr(hostenv.FirstString(raw, "organization_id", "organizationId"), ident.OrganizationID)
	userID := spi.NonEmptyOr(hostenv.FirstString(raw, "user_id", "userId"), ident.UserID)
	if !isCodexHint && ident.AccountID == "" && idTok == "" && authMode != "chatgpt" && raw["tokens"] == nil && raw["plan_type"] == nil {
		return spi.UpsertAccountCmd{}, false, nil
	}
	email := strings.ToLower(spi.NonEmptyOr(hostenv.FirstString(raw, "email"), ident.Email))
	if email == "" {
		email = spi.NonEmptyOr(accID, spi.StableID("codex", spi.NonEmptyOr(access, refresh)))
	}
	tokGen, _ := hostenv.JSONInt64Field(raw, "token_generation", "tokenGeneration")
	tokUpdated, _ := hostenv.JSONInt64Field(raw, "token_updated_at", "tokenUpdatedAt")
	if tokUpdated == 0 {
		tokUpdated = time.Now().Unix()
	}
	pl := Payload{
		AuthMode:                "oauth",
		UserID:                  userID,
		PlanType:                spi.NonEmptyOr(hostenv.FirstString(raw, "plan_type", "planType"), ident.PlanType),
		AccountID:               accID,
		OrganizationID:          orgID,
		AccountName:             hostenv.FirstString(raw, "account_name", "accountName"),
		AccountStructure:        hostenv.FirstString(raw, "account_structure", "accountStructure"),
		SubscriptionActiveUntil: spi.NonEmptyOr(hostenv.FirstString(raw, "subscription_active_until", "subscriptionActiveUntil"), ident.SubscriptionActiveUntil),
		TokenGeneration:         tokGen,
		TokenUpdatedAt:          tokUpdated,
	}
	var quotaRaw json.RawMessage
	if q := parseImportedCodexQuota(raw["quota"]); q != nil {
		quotaRaw = hostenv.MustMarshalJSON(q)
	}
	var refs []string
	for _, r := range []string{email, accID, userID, hostenv.FirstString(raw, "id")} {
		if r != "" {
			refs = append(refs, strings.ToLower(r))
		}
	}
	creds := map[string]any{"accessToken": access, "refreshToken": refresh, "idToken": idTok}
	return spi.UpsertAccountCmd{
		ID:                spi.StableID("codex", email+"|"+accID+"|"+orgID),
		Platform:          PlatformID,
		Identity:          email,
		DisplayName:       hostenv.FirstString(raw, "account_name", "displayName", "name"),
		Tags:              tags,
		Notes:             notes,
		CredentialsSealed: hostenv.SealJSONMap(p.svc.Host, creds),
		Payload:           hostenv.MustMarshalJSON(pl),
		Quota:             quotaRaw,
		ImportRefKeys:     refs,
	}, true, nil
}

func parseImportedCodexQuota(raw any) *Quota {
	m, ok := raw.(map[string]any)
	if !ok || len(m) == 0 {
		return nil
	}
	q := &Quota{UpdatedAt: time.Now().UnixMilli()}
	if v, ok := hostenv.JSONInt64Field(m, "hourly_percentage", "hourlyPercentage"); ok {
		q.HourlyPercentage = hostenv.ClampQuotaInt(int(v))
		q.HourlyPresent = true
	}
	if v, ok := hostenv.JSONInt64Field(m, "hourly_reset_time", "hourlyResetAt"); ok && v > 0 {
		q.HourlyResetAt = hostenv.ParseTimestampMs(v)
	}
	if v, ok := hostenv.JSONInt64Field(m, "hourly_window_minutes", "hourlyWindowMinutes"); ok && v > 0 {
		q.HourlyWindowMinutes = v
	}
	if b, ok := hostenv.ParseJSONBool(m, "hourly_window_present", "hourlyPresent"); ok {
		q.HourlyPresent = b
	}
	if v, ok := hostenv.JSONInt64Field(m, "weekly_percentage", "weeklyPercentage"); ok {
		q.WeeklyPercentage = hostenv.ClampQuotaInt(int(v))
		q.WeeklyPresent = true
	}
	if v, ok := hostenv.JSONInt64Field(m, "weekly_reset_time", "weeklyResetAt"); ok && v > 0 {
		q.WeeklyResetAt = hostenv.ParseTimestampMs(v)
	}
	if v, ok := hostenv.JSONInt64Field(m, "weekly_window_minutes", "weeklyWindowMinutes"); ok && v > 0 {
		q.WeeklyWindowMinutes = v
	}
	if b, ok := hostenv.ParseJSONBool(m, "weekly_window_present", "weeklyPresent"); ok {
		q.WeeklyPresent = b
	}
	if v, ok := hostenv.JSONInt64Field(m, "reset_credits_available", "resetCreditsAvailable"); ok && v > 0 {
		q.ResetCreditsAvailable = int(v)
	}
	if !q.HourlyPresent && !q.WeeklyPresent {
		return nil
	}
	return q
}

func (p *Plugin) SanitizeExportAccount(acc spi.PortableAccount, _ string) spi.PortableAccount {
	return acc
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
