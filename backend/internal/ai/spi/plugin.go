package spi

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	_ "motehalo/backend/internal/ai/spi/locales"
	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/logging"
	"motehalo/backend/internal/core/persistence"
	"motehalo/backend/internal/core/platform"
	"motehalo/backend/internal/core/process"
)

type localizedError string

func (e localizedError) Error() string {
	return i18n.T(string(e))
}

// ErrSwitchStateNotSaved means the client was switched but local bookkeeping failed.
var ErrSwitchStateNotSaved error = localizedError("ai.spi.errSwitchStateNotSaved")

// CredentialStore 抽象跨平台操作系统凭据库（生产用 OS 实现，单测用纯内存实现）。
type CredentialStore interface {
	Read(spec platform.CredentialSpec) ([]byte, bool, error)
	ReadWithUser(spec platform.CredentialSpec) (userName string, secret []byte, found bool, err error)
	Write(spec platform.CredentialSpec, secret []byte) error
	Delete(spec platform.CredentialSpec) error
}

// ClientLauncher 抽象宿主机进程探测、整树关停与 MSIX/可执行文件拉起（完全平台无关）。
type ClientLauncher interface {
	DetectStoreApp(packageFamilies, displayNames, exeNames []string) (process.StoreAppInfo, bool)
	IsAnyImageRunning(imageNames []string) bool
	IsAnyMatchingRunning(imageNames []string, pathSubstrings []string) bool
	IsPIDRunning(pid uint32) bool
	FindPIDsByImageNames(imageNames []string) []uint32
	FindPIDsByImageAndCmdline(imageNames []string, cmdlineSubstr string) []uint32
	FocusWindowByPID(pid uint32) bool
	StopProcessTree(ctx context.Context, imageNames []string, pathSubstrings []string, timeout time.Duration) error
	StopPIDs(ctx context.Context, pids []uint32, force bool, timeout time.Duration) error
	LaunchStoreApp(ctx context.Context, aumid string) error
	LaunchDetachedWithEnv(exe string, args []string, extraEnv []string, workDir string) (int, error)
	LaunchDetachedWithOptions(opts process.LaunchDetachedOptions) (int, error)
	WaitForNewProcess(ctx context.Context, imageNames []string, excludePIDs map[uint32]struct{}, timeout time.Duration) (uint32, bool)
	LaunchInTerminal(workDir string, command string, extraEnv []string) error
	LaunchInTerminalWithRemoveEnv(workDir string, command string, extraEnv []string, removeEnv []string) error
}

// PlatformStore 为单个平台插件提供严格按 platform 隔离的持久化端口。
type PlatformStore interface {
	ListAccounts(ctx context.Context) ([]StoredAccount, error)
	GetAccount(ctx context.Context, id string) (StoredAccount, bool, error)
	UpsertAccount(ctx context.Context, cmd UpsertAccountCmd) (StoredAccount, bool, error)
	ApplyAccountMutation(ctx context.Context, id string, m AccountMutation) (StoredAccount, error)
	GetActiveAccountID(ctx context.Context) string
	SetActiveAccountID(ctx context.Context, accountID string) error
	GetPlatformSettings(ctx context.Context) json.RawMessage
	SavePlatformSettings(ctx context.Context, raw json.RawMessage) error
	GetGlobalSettings(ctx context.Context) GlobalAISettings
	ListCheckinLogs(ctx context.Context) ([]CheckinLogRecord, error)
	AppendCheckinLog(ctx context.Context, rec CheckinLogRecord) error
	ClearCheckinLogs(ctx context.Context) error
	GetCheckinSchedule(ctx context.Context) (json.RawMessage, error)
	SaveCheckinSchedule(ctx context.Context, raw json.RawMessage) error
	ListInstances(ctx context.Context) ([]ManagedInstance, error)
	GetRawDocument(ctx context.Context, key string) (string, bool, error)
	PutRawDocument(ctx context.Context, key, value string) error
}

// OAuthServices 提供平台无关的 OAuth 会话管理端口。
type OAuthServices interface {
	Begin(parentCtx context.Context, view OAuthSessionView) context.Context
	Finish(loginID, status, errMsg string)
	FinishWithNotice(loginID, status, errMsg, warning, validationURL, callbackHint string)
	Update(loginID string, fn func(s *OAuthSessionView))
	IsActive(loginID string) bool
	SetPending(platform string, state any)
	GetPending(platform string) any
}

// ProxyServices 提供按账号解析代理传输与上下文的端口。
type ProxyServices interface {
	WithAccountProxy(ctx context.Context, platformID, accountID string) context.Context
	ResolveEffectiveForAccount(platformID, accountID string) ResolvedProxySpec
}

// SwitchSafetyServices 提供切号前快照保护、历史审计、阶段进度与类人工冷却端口。
type SwitchSafetyServices interface {
	CaptureSnapshot(platformID string, filePaths []string, credSpecs []platform.CredentialSpec) string
	CaptureSnapshotEx(platformID string, filePaths []string, credSpecs []platform.CredentialSpec, sqliteSpecs []SQLiteKeyBackupSpec) string
	RollbackSnapshot(ctx context.Context, snapshotID string) (string, error)
	RecordHistory(ctx context.Context, entry SwitchHistoryEntry)
	BeginCustomSwitchProgress(taskID, platformID, accountID, label, trigger string, steps []SwitchProgressStep)
	FinishCustomSwitchProgress(taskID, platformID, accountID, label, trigger, message, warning string, err error)
	EmitStage(taskID string, step, total int, label, message string)
	EmitPhase(taskID, phase, label, detail string)
	WaitSwitchCooldown(ctx context.Context, taskID, label string) error
}

// EventServices 提供数据刷新广播、时间线归因记录与后台协作端口。
type EventServices interface {
	NotifyPlatformChanged(platformID string)
	InvalidateReconcileCache()
	BroadcastProgress(ev ProgressEvent)
	// RegisterCancelableTask 为可终止的批量任务派生子上下文；UI 通过 ai.cancelTask(taskID) 终止。done 必须在任务结束时调用。
	RegisterCancelableTask(parent context.Context, taskID string) (context.Context, func())
	BroadcastUsageUpdated(platformID string)
	RecordUsageTimeline(scope, accountKey string, tsMs int64, totalAccounts int)
	RecordUsageTimelineHints(scope string, hints []UsageTimelineHint)
	LookupUsageTimeline(scope string, tsMs int64) string
	LookupUsageTimelineBatch(scope string) func(tsMs int64) string
	RecordUsageDrift(scope string, tsMs int64)
	HasUsageDriftInWindow(scope string, startMs, endMs int64) bool
	LookupManualAttribution(platformID, conversationID string) string
	ListManualAttributions(platformID string) map[string]string
	TriggerRefreshAccount(ctx context.Context, platformID, accountID string, force bool) error
	BackgroundContext() context.Context
	BackgroundWG() *sync.WaitGroup
}

// HostServices 暴露受控的宿主机路径、密钥库、凭据库、进程控制、HTTP 客户端与风控单飞器。
type HostServices interface {
	Paths() foundation.AppPaths
	HomeDir() string
	AppDataDir() string
	LocalAppDir() string
	IsolatedHost() bool
	Vault() *persistence.SecretVault
	Logger() *logging.Logger
	HTTPClient() *http.Client
	Creds() CredentialStore
	Launcher() ClientLauncher
	OAuthWebView() contract.OAuthWebViewHost
	SealSecret(plain string) (string, error)
	OpenSecret(sealed string) string
	LockForAccount(platformID, accountID string) *sync.Mutex
	LockForPlatformSwitch(platformID string) *sync.Mutex
	SleepWithJitter(ctx context.Context, minMs, maxMs int) bool
	RecordRateLimit(platformID, accountID string, retryAfter time.Duration, reason string, platformWide bool) time.Duration
	ClearAccountBackoff(platformID, accountID string)
	DoSingleFlight(ctx context.Context, key string, fn func() error) error
}

// PeerAccountCatalog 为支持关联其他平台凭据的宿主型平台提供只读账号列表与投影端口（零跨包耦合）。
type PeerAccountCatalog interface {
	ListPlatformAccounts(ctx context.Context, platformID string) ([]StoredAccount, error)
	GetPlatformAccount(ctx context.Context, platformID, accountID string) (StoredAccount, bool, error)
	ProjectPlatformAccount(platformID string, acc StoredAccount, nowMs int64) (AccountProjection, bool)
}

// RuntimeServices 聚合微内核向每个平台插件注入的全部极简端口。
type RuntimeServices struct {
	Store        PlatformStore
	Host         HostServices
	OAuth        OAuthServices
	Proxy        ProxyServices
	SwitchSafety SwitchSafetyServices
	Events       EventServices
	Peers        PeerAccountCatalog
}

// PlatformPlugin 是所有 AI 平台必须实现的最小核心契约。
type PlatformPlugin interface {
	Descriptor() PlatformDescriptor
	Init(svc RuntimeServices)

	ProjectAccount(acc StoredAccount, nowMs int64) AccountProjection
	ProjectSummary(accs []StoredAccount, activeID string, nowMs int64) PlatformSummary

	RefreshAccount(ctx context.Context, acc StoredAccount, force bool) (AccountMutation, error)
	SwitchAccount(ctx context.Context, acc StoredAccount, opts SwitchOptions) (SwitchResult, error)
	ImportLocal(ctx context.Context, target string) ([]UpsertAccountCmd, error)

	ReconcileClient(ctx context.Context, accs []StoredAccount, activeID string) (ClientStatus, string)
	ResolveExecutable(customPaths map[string]string) ExecutableTarget
	StopClient(ctx context.Context, target string) error
	LaunchClient(ctx context.Context, target string) error
}

// --- 按需实现的可选能力接口（Interface Segregation）---

type OAuthCapable interface {
	StartOAuth(ctx context.Context, req StartOAuthReq) (OAuthSessionView, error)
	SubmitOAuthCallback(ctx context.Context, loginID, callbackURL string) error
	ClearPendingOAuth()
}

type CheckinCapable interface {
	GetCheckinStatus(ctx context.Context, acc StoredAccount) (CheckinState, error)
	PerformCheckin(ctx context.Context, acc StoredAccount) (CheckinState, error)
	PerformCheckinAll(ctx context.Context, trigger string) (CheckinLogRecord, error)
	RunDueAutoCheckins(ctx context.Context)
}

type InstanceCapable interface {
	HostDataRoots() []string
	HostExtensionsDirs() []string
	PrepareInstanceLaunch(ctx context.Context, req InstanceLaunchPrepReq) (InstanceLaunchSpec, error)
	PreflightInstance(ctx context.Context, inst ManagedInstance, acc *StoredAccount) []InstancePreflightCheck
	ReconcileInstanceWriteback(ctx context.Context, profileDir string, acc StoredAccount) bool
	IsInstanceLocalStateReady(profileDir string) bool
}

type UsageCapable interface {
	UsageCapabilities() UsageCapabilities
	PricingRates() []PricingRate
	UsageAccountKey(acc StoredAccount) string
	ScanOrFetchEvents(ctx context.Context, req UsageScanReq) (UsageScanResult, error)
	BuildAccountUsageSummary(ctx context.Context, acc StoredAccount, events []UsageEvent, rates []PricingRate, pricingMode string, nowMs int64) AccountUsageSummary
	OnQuotaUpdated(ctx context.Context, acc StoredAccount, prevQuota json.RawMessage, prevAnchorMs int64)
	CreditsLedger(ctx context.Context, accountKey string) []CreditsDeltaEntry
	SmartRefreshTelemetry() *SmartRefreshStatus
}

type LiveQuotaCapable interface {
	ProjectLiveQuota(ctx context.Context, acc StoredAccount, nowMs int64) (updatedQuota json.RawMessage, changed bool)
	EvaluateSmartRefresh(ctx context.Context, acc StoredAccount, nowMs int64) (shouldRefresh bool, reason string)
}

type AutoGuardCapable interface {
	EvaluateAutoGuard(ctx context.Context, accs []StoredAccount, activeID string, nowMs int64) AutoSwitchDecision
}

// AutoGuardInspectCapable 允许自定义守卫平台返回完整的只读评估视图（候选顺位 + 跳过原因 + 决策），彻底统一前后端真相。
type AutoGuardInspectCapable interface {
	InspectAutoGuard(ctx context.Context, accs []StoredAccount, activeID string, nowMs int64) AutoGuardInspection
}

// LocalActivityWatchCapable 允许平台声明需 OS 内核监听的本地日志/会话目录，实现 <50ms 毫秒级用量、回合边界与 429 感知。
type LocalActivityWatchCapable interface {
	WatchTargets(ctx context.Context) []WatchDirSpec
	OnLocalActivity(ctx context.Context, changedPaths []string, nowMs int64) LocalActivitySignal
}

// CandidatePrewarmCapable 允许平台在活跃号进入黄区预警带时，异步预热顺位 #1/#2 备用号的 OAuth 令牌与真实配额。
type CandidatePrewarmCapable interface {
	PrewarmCandidate(ctx context.Context, acc StoredAccount, nowMs int64) (AccountMutation, bool, error)
}

// LivePreGuardSignalCapable 允许实时外推平台提供精细化预检信号（黄区预警、高置信红区 0-RTT 直切、归零紧急核验、速率与 ETA）。
type LivePreGuardSignalCapable interface {
	InspectPreGuardState(ctx context.Context, acc StoredAccount, nowMs int64) PreGuardCheckResult
}

// TaskResumeCapable 是支持「自动切号后无缝续跑中断任务」的平台可选扩展。
type TaskResumeCapable interface {
	CaptureActiveTaskContext(ctx context.Context, nowMs int64) (*TaskResumeContext, bool)
	ResumeInterruptedTask(ctx context.Context, prev *TaskResumeContext, opts TaskResumeOptions) TaskResumeResult
}

type TransferCapable interface {
	ClaimImportItem(raw map[string]any, hint string) (UpsertAccountCmd, bool, error)
	SanitizeExportAccount(acc PortableAccount, mode string) PortableAccount
}

// CockpitImportCapable 声明平台在外部数据迁移包中的别名、分组配置键与去重键（零核心硬编码）。
type CockpitImportCapable interface {
	ImportAliases() []string
	CockpitGroupConfigKeys() []string
	DedupeImportKey(cmd UpsertAccountCmd) string
}

type SettingsCapable interface {
	DefaultPlatformSettings() json.RawMessage
	NormalizePlatformSettings(raw json.RawMessage) json.RawMessage
}

type CustomRPCCapable interface {
	Contract() contract.FeatureContract
	RegisterRPC(reg contract.RPCRegistrar)
}

// CLIManageCapable 允许平台插件向统一的「CLI 版本管理」中心暴露探测、查新、升级与自定义路径能力。
type CLIManageCapable interface {
	ListCLIStatuses(ctx context.Context, checkRemote bool, forceRemote bool) []CLIStatusItem
	StartCLIUpgrade(ctx context.Context, cliID string, opts CLIUpgradeOptions) (CLIStatusItem, error)
	CancelCLIUpgrade(ctx context.Context, cliID string) (CLIStatusItem, error)
	OnCLICustomPathChanged(ctx context.Context, cliID string)
}

// WakeupCapable 是支持激活窗口唤醒请求的平台可选扩展。
type WakeupCapable interface {
	WakeupAccount(ctx context.Context, acc StoredAccount, modelName string) error
}

// RefreshFilterCapable 允许平台按自身规则决定某账号是否参与后台巡检或全量刷新。
type RefreshFilterCapable interface {
	ShouldAutoRefreshAccount(ctx context.Context, acc StoredAccount, force bool) bool
}

// RefreshPacingCapable 允许平台声明防风控刷新并发上限与同平台多账号间随机抖动间隔（零微内核硬编码）。
type RefreshPacingCapable interface {
	RefreshMaxConcurrency() int
	RefreshSpacingMs() (minMs, maxMs int)
}

// UsageCycleCapable 允许平台向用量仪表盘提供活跃账号当前的真实配额重置周期。
type UsageCycleCapable interface {
	ResolveActiveQuotaCycle(ctx context.Context, acc StoredAccount, nowMs int64) (startMs, endMs, resetMs int64, ok bool)
}

// UsageModelGroupCapable 允许平台将模型 ID 归类为模型池分组名，供明细页按模型池筛选。
type UsageModelGroupCapable interface {
	ResolveEventModelGroup(model string) string
}

// LiveQuotaVerifyCapable 允许实时外推平台向协调器提供重置到期核验、低额预检与投影回退能力。
type LiveQuotaVerifyCapable interface {
	FindResetDueWindow(ctx context.Context, acc StoredAccount, nowMs int64, graceMs int64) (windowKey string, resetAtMs int64, due bool)
	NeedsLowQuotaPreGuardVerify(ctx context.Context, acc StoredAccount, nowMs int64) (reason string, needed bool)
	ClearLiveQuota(ctx context.Context, acc StoredAccount) (updatedQuota json.RawMessage, changed bool)
}

// PricingRefreshCapable 允许平台按需在线刷新官方模型价目表并回传元数据。
type PricingRefreshCapable interface {
	RefreshPricing(ctx context.Context, client *http.Client) ([]PricingRate, error)
	PricingMeta() (checkedAt, source, status string)
}

// PricingModelResolver 允许平台将专属模型展示名（如编排器别名）映射为标准计费模型键。
type PricingModelResolver interface {
	ResolvePricingModelKey(ev UsageEvent) string
}

// SettingsSyncSanitizer 允许平台在跨机同步覆盖配置时保留本机强绑定路径等不可移植字段。
type SettingsSyncSanitizer interface {
	SanitizeSyncedSettings(incoming, local json.RawMessage) json.RawMessage
}

// CockpitExportCapable 允许平台将账号导出为第三方 Cockpit 兼容的明文 JSON 条目。
type CockpitExportCapable interface {
	ExportCockpitItem(acc StoredAccount, rawCreds json.RawMessage) (map[string]any, bool)
}

// InstanceProcessCapable 允许平台声明多开实例进程镜像名，供微内核执行命令行存活探测。
type InstanceProcessCapable interface {
	ProcessImageNames(targetVariant string) []string
}

// TaskbarQuotaCapable 允许平台定制任务栏悬浮配额胶囊的主/次指标文本与告警状态。
type TaskbarQuotaCapable interface {
	FormatTaskbarQuota(base contract.TaskbarAIPlatformQuota, active StoredAccount, proj AccountProjection, nowMs int64) contract.TaskbarAIPlatformQuota
}

// UsageRecoveryCapable 允许支持本地记录扫描的平台提供轻量冷启动探针、多证据历史归属恢复与校准重建。
type UsageRecoveryCapable interface {
	ProbeLocalUsageSources(ctx context.Context) UsageSourceProbe
	ReconstructHistoricalAttribution(ctx context.Context, accs []StoredAccount, activeID string, events []UsageEvent) UsageAttributionReport
	RebuildUsageCalibration(ctx context.Context, accs []StoredAccount, events []UsageEvent, rates []PricingRate, pricingMode string, nowMs int64) int
}

// UsageCalibrationCapable 允许平台在加密备份与云同步时导出/导入纯数值预算校准数据包，并支持周额历史查询与单号重置。
type UsageCalibrationCapable interface {
	FlushUsageCalibration()
	ExportUsageCalibrationBundle() PortableCalibrationBundle
	ImportUsageCalibrationBundle(bundle PortableCalibrationBundle, mode string) int
	GetWeeklyBudgetHistory(accountKey string) WeeklyBudgetHistoryResult
	ResetAccountCalibration(accountKey string) int
}

// TokenKeepaliveStatus 描述单次后台 OAuth 令牌保活尝试的结果状态。
type TokenKeepaliveStatus string

const (
	TokenKeepaliveUnchanged TokenKeepaliveStatus = "unchanged"
	TokenKeepaliveUpdated   TokenKeepaliveStatus = "updated"
	TokenKeepaliveDeferred  TokenKeepaliveStatus = "deferred"
)

// TokenKeepaliveResult 描述单账号后台令牌保活执行结果（零平台硬编码）。
type TokenKeepaliveResult struct {
	Status       TokenKeepaliveStatus
	Mutation     AccountMutation
	HasMutation  bool
	BackoffAfter time.Duration // 可选自定义失败退避时长（<=0 时采用默认 15 分钟）
	Detail       string
}

// TokenKeepaliveCapable 允许支持 OAuth 令牌续期的平台接入后台静默保活（TokenKeeper）。
// 未实现该接口的平台绝不会产生任何后台令牌刷新请求。
type TokenKeepaliveCapable interface {
	IsTokenKeepaliveDue(ctx context.Context, acc StoredAccount, nowMs int64) bool
	KeepaliveToken(ctx context.Context, acc StoredAccount, isActive bool, nowMs int64) (TokenKeepaliveResult, error)
}

// PluginLifecycleCapable 允许平台插件挂接微内核后台启动与优雅关停钩子（零平台硬编码）。
type PluginLifecycleCapable interface {
	OnRuntimeStart(ctx context.Context)
	OnRuntimeClose()
}
