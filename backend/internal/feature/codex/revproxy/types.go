package revproxy

import (
	"context"

	"mote/backend/internal/ai/spi"
	"mote/backend/internal/feature/codex/proto"
	"mote/backend/internal/feature/codex/revproxy/gateway"
	"mote/backend/internal/feature/codex/revproxy/meter"
)

const (
	VirtualActiveID = "__codex_revproxy__"
	ProviderID      = "mote_codex_proxy"
	ProviderName    = "Mote Codex Reverse Proxy"
	DefaultPort     = 8317

	StrategyFillFirst      = "fill-first"
	StrategyRoundRobin     = "round-robin"
	DefaultReleaseRepo     = "router-for-me/CLIProxyAPI"
	TraceModalTabKey       = "codex.revproxy_modal_tab"
	TraceRiskNoticeReadKey = "codex.revproxy_risk_notice_read"
	TraceCardHiddenKey     = "codex.revproxy_card_hidden"
)

// Config 是持久化在本地加密存储中的 Codex 反代网关配置。
type Config struct {
	Independent bool             `json:"independent"`
	Resume      bool             `json:"resume"`
	Clients     []gateway.Client `json:"clients,omitempty"`
	Options     gateway.Options  `json:"options"`

	Port                int      `json:"port"`
	RoutingStrategy     string   `json:"routingStrategy"`
	WhitelistAccountIDs []string `json:"whitelistAccountIds"`
	BoundOAuthAccountID string   `json:"boundOAuthAccountId,omitempty"`
	AutoRestartCodex    bool     `json:"autoRestartCodex"`
	SyncWSL             bool     `json:"syncWsl"`
	CustomBinaryPath    string   `json:"customBinaryPath,omitempty"`
	ActiveMode          bool     `json:"activeMode"`
	APIKeySealed        string   `json:"apiKeySealed,omitempty"`
	MgmtKeySealed       string   `json:"mgmtKeySealed,omitempty"`
	LastNormalAccountID string   `json:"lastNormalAccountId,omitempty"`
	PreSwitchSnapshotID string   `json:"preSwitchSnapshotId,omitempty"`
}

// PublicConfig 是下发给前端的脱敏配置视图（严禁包含明文密钥）。
type PublicConfig struct {
	Independent bool             `json:"independent"`
	Clients     []gateway.Client `json:"clients"`
	Options     gateway.Options  `json:"options"`
	Advanced    bool             `json:"advanced"`

	Port                int      `json:"port"`
	RoutingStrategy     string   `json:"routingStrategy"`
	WhitelistAccountIDs []string `json:"whitelistAccountIds"`
	BoundOAuthAccountID string   `json:"boundOAuthAccountId,omitempty"`
	AutoRestartCodex    bool     `json:"autoRestartCodex"`
	SyncWSL             bool     `json:"syncWsl"`
	CustomBinaryPath    string   `json:"customBinaryPath,omitempty"`
	APIKeyMasked        string   `json:"apiKeyMasked"`
	BaseURL             string   `json:"baseUrl"`
}

// BoundOAuthInfo 描述反代网关当前绑定的 Codex OAuth 官方登录身份。
type BoundOAuthInfo struct {
	AccountID     string `json:"accountId"`
	Email         string `json:"email"`
	WorkspaceName string `json:"workspaceName,omitempty"`
	PlanType      string `json:"planType,omitempty"`
	Status        string `json:"status"` // healthy | warning | missing
	StatusDetail  string `json:"statusDetail,omitempty"`
	InPool        bool   `json:"inPool"`
}

// EngineInfo 描述 CLIProxyAPI Sidecar 二进制安装与更新状态。
type EngineInfo struct {
	Installed       bool   `json:"installed"`
	BinaryPath      string `json:"binaryPath,omitempty"`
	Source          string `json:"source"` // managed | custom | missing
	Version         string `json:"version,omitempty"`
	LatestVersion   string `json:"latestVersion,omitempty"`
	UpdateAvailable bool   `json:"updateAvailable"`
	Downloading     bool   `json:"downloading"`
	DownloadPercent int    `json:"downloadPercent"`
	DownloadStage   string `json:"downloadStage,omitempty"`
	DownloadError   string `json:"downloadError,omitempty"`
	AssetName       string `json:"assetName,omitempty"`
	CheckedAt       int64  `json:"checkedAt,omitempty"`
}

// PoolQuotaSummary 是白名单号池的聚合 5h / 7d 配额概览。
type PoolQuotaSummary struct {
	TotalCount      int  `json:"totalCount"`
	HealthyCount    int  `json:"healthyCount"`
	CooldownCount   int  `json:"cooldownCount"`
	UnknownCount    int  `json:"unknownCount"`
	AbnormalCount   int  `json:"abnormalCount"`
	HourlyAvailable int  `json:"hourlyAvailable"`
	WeeklyAvailable int  `json:"weeklyAvailable"`
	HourlySamples   int  `json:"hourlySamples"`
	WeeklySamples   int  `json:"weeklySamples"`
	HasHourly       bool `json:"hasHourly"`
	HourlyTotalPct  int  `json:"hourlyTotalPct"`
	HasWeekly       bool `json:"hasWeekly"`
	WeeklyTotalPct  int  `json:"weeklyTotalPct"`
}

// PoolAccountItem 描述单个 Codex 账号在反代号池中的状态与统计。
type PoolAccountItem struct {
	AccountID        string  `json:"accountId"`
	Email            string  `json:"email"`
	WorkspaceName    string  `json:"workspaceName,omitempty"`
	PlanType         string  `json:"planType,omitempty"`
	GroupID          string  `json:"groupId,omitempty"`
	Whitelisted      bool    `json:"whitelisted"`
	Eligible         bool    `json:"eligible"`
	IneligibleReason string  `json:"ineligibleReason,omitempty"`
	Health           string  `json:"health"` // healthy | cooldown | abnormal | unknown
	CooldownUntil    int64   `json:"cooldownUntil,omitempty"`
	StatusDetail     string  `json:"statusDetail,omitempty"`
	HasHourly        bool    `json:"hasHourly"`
	HourlyPct        int     `json:"hourlyPct"`
	HourlyResetAt    int64   `json:"hourlyResetAt,omitempty"`
	HasWeekly        bool    `json:"hasWeekly"`
	WeeklyPct        int     `json:"weeklyPct"`
	WeeklyResetAt    int64   `json:"weeklyResetAt,omitempty"`
	Requests         int64   `json:"requests"`
	Errors           int64   `json:"errors"`
	TotalTokens      int64   `json:"totalTokens"`
	InputTokens      int64   `json:"inputTokens"`
	OutputTokens     int64   `json:"outputTokens"`
	CachedTokens     int64   `json:"cachedTokens"`
	EstimatedCostUSD float64 `json:"estimatedCostUsd"`
	LastRequestAt    int64   `json:"lastRequestAt,omitempty"`
}

// ModelStatItem 汇总单个模型的代理调用消耗与平均延迟。
type ModelStatItem struct {
	Model            string  `json:"model"`
	Requests         int64   `json:"requests"`
	Errors           int64   `json:"errors"`
	TotalTokens      int64   `json:"totalTokens"`
	InputTokens      int64   `json:"inputTokens"`
	OutputTokens     int64   `json:"outputTokens"`
	CachedTokens     int64   `json:"cachedTokens"`
	EstimatedCostUSD float64 `json:"estimatedCostUsd"`
	AvgLatencyMs     int64   `json:"avgLatencyMs"`
}

// UsageSummary 汇总反代网关全量与今日真实调用指标。
type UsageSummary struct {
	TotalRequests    int64   `json:"totalRequests"`
	SuccessRequests  int64   `json:"successRequests"`
	ErrorRequests    int64   `json:"errorRequests"`
	CanceledRequests int64   `json:"canceledRequests"`
	SuccessRatePct   float64 `json:"successRatePct"`
	TotalTokens      int64   `json:"totalTokens"`
	InputTokens      int64   `json:"inputTokens"`
	OutputTokens     int64   `json:"outputTokens"`
	CachedTokens     int64   `json:"cachedTokens"`
	CacheHitRatePct  float64 `json:"cacheHitRatePct"`
	EstimatedCostUSD float64 `json:"estimatedCostUsd"`
	AvgLatencyMs     int64   `json:"avgLatencyMs"`
	TodayRequests    int64   `json:"todayRequests"`
	TodayTokens      int64   `json:"todayTokens"`
	TodayCostUSD     float64 `json:"todayCostUsd"`
}

type RequestLogRecord = meter.RequestLogRecord

// StatusSnapshot 是反代控制台弹窗与首位卡片的完整强类型快照。
type StatusSnapshot struct {
	MeterError        string             `json:"meterError,omitempty"`
	Active            []RequestLogRecord `json:"active"`
	Running           bool               `json:"running"`
	ActiveMode        bool               `json:"activeMode"`
	StartedAtMs       int64              `json:"startedAtMs,omitempty"`
	UptimeSec         int64              `json:"uptimeSec"`
	ListenAddr        string             `json:"listenAddr"`
	BaseURL           string             `json:"baseUrl"`
	PID               int                `json:"pid,omitempty"`
	LastError         string             `json:"lastError,omitempty"`
	Config            PublicConfig       `json:"config"`
	BoundOAuth        *BoundOAuthInfo    `json:"boundOAuth,omitempty"`
	Engine            EngineInfo         `json:"engine"`
	PoolQuota         PoolQuotaSummary   `json:"poolQuota"`
	Stats             UsageSummary       `json:"stats"`
	PoolAccounts      []PoolAccountItem  `json:"poolAccounts"`
	ModelStats        []ModelStatItem    `json:"modelStats"`
	RecentProcessLogs []string           `json:"recentProcessLogs"`
	UpdatedAtMs       int64              `json:"updatedAtMs"`
}

// UpdateConfigInput 描述前端提交的反代配置变更。
type UpdateConfigInput struct {
	Options             *gateway.Options `json:"options,omitempty"`
	Force               bool             `json:"force"`
	Port                *int             `json:"port,omitempty"`
	RoutingStrategy     *string          `json:"routingStrategy,omitempty"`
	BoundOAuthAccountID *string          `json:"boundOAuthAccountId,omitempty"`
	AutoRestartCodex    *bool            `json:"autoRestartCodex,omitempty"`
	SyncWSL             *bool            `json:"syncWsl,omitempty"`
	CustomBinaryPath    *string          `json:"customBinaryPath,omitempty"`
	RegenerateAPIKey    bool             `json:"regenerateApiKey,omitempty"`
}

// ApplyProxyRequest 描述将本机 Codex 切换至本地反代网关的完整参数。
type ApplyProxyRequest struct {
	TaskID            string
	BaseURL           string
	APIKey            string
	BoundOAuthPayload *proto.Payload
	BoundOAuthCreds   *proto.Credentials
	BoundOAuthLabel   string
	AutoRestart       bool
	SyncWSL           bool
}

// ApplyProxyResult 描述写入反代配置后的快照与重启提示。
type ApplyProxyResult struct {
	SnapshotID  string
	RestartWarn string
}

// RestoreOfficialRequest 描述停止反代后恢复官方直连的三级回退参数。
type RestoreOfficialRequest struct {
	TaskID              string
	LastNormalAccountID string
	BoundOAuthAccountID string
	PreSwitchSnapshotID string
	AutoRestart         bool
	SyncWSL             bool
}

// Deps 注入 Codex 插件端口，保持 revproxy 子包零反向循环依赖。
type Deps struct {
	Svc                     spi.RuntimeServices
	CodexHomeDir            func() string
	OpenCredentials         func(spi.StoredAccount) proto.Credentials
	SealCredentials         func(proto.Credentials) string
	ResolveBoundOAuth       func(ctx context.Context, accountID string) (proto.Payload, proto.Credentials, string, error)
	ApplyProxyConfigToCodex func(ctx context.Context, req ApplyProxyRequest) (ApplyProxyResult, error)
	RestoreCodexOfficial    func(ctx context.Context, req RestoreOfficialRequest) (string, error)
	LaunchCodexClient       func(ctx context.Context) error
	InvalidateUsage         func()
	EstimateModelCost       func(model string, inTok, cachedTok, outTok int64) float64
	ReleaseAPIBaseURL       string // 仅测试覆盖 GitHub API 基址
}

type mgmtAuthRuntime struct {
	Unknown       bool
	Cooling       bool
	CooldownUntil int64
	StatusDetail  string
	Unavailable   bool
}
