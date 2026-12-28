package revproxy

import (
	"context"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/feature/codex/proto"
	"motehalo/backend/internal/feature/codex/revproxy/gateway"
	"motehalo/backend/internal/feature/codex/revproxy/meter"
	"motehalo/backend/internal/feature/codex/revproxy/probe"
)

const (
	VirtualActiveID = "__codex_revproxy__"
	ProviderID      = "motehalo_codex_proxy"
	ProviderName    = "MoteHalo Codex Reverse Proxy"
	DefaultPort     = 8317

	StrategyFillFirst      = "fill-first"
	StrategyRoundRobin     = "round-robin"
	DefaultReleaseRepo     = "router-for-me/CLIProxyAPI"
	TraceModalTabKey       = gateway.TraceModalTabKey
	TraceRiskNoticeReadKey = gateway.TraceRiskNoticeReadKey
	TraceCardHiddenKey     = gateway.TraceCardHiddenKey
)

type (
	Config           = gateway.Config
	PublicClient     = gateway.PublicClient
	BoundOAuthInfo   = gateway.BoundOAuthInfo
	EngineInfo       = gateway.EngineInfo
	PoolQuotaSummary = gateway.PoolQuotaSummary
	ModelStatItem    = gateway.ModelStatItem
	UsageSummary     = gateway.UsageSummary
	RequestLogRecord = meter.RequestLogRecord
)

type PublicConfig struct {
	Independent         bool               `json:"independent"`
	Clients             []PublicClient     `json:"clients"`
	Options             gateway.Options    `json:"options"`
	PoolPolicy          gateway.PoolPolicy `json:"poolPolicy"`
	Advanced            bool               `json:"advanced"`
	Port                int                `json:"port"`
	RoutingStrategy     string             `json:"routingStrategy"`
	WhitelistAccountIDs []string           `json:"whitelistAccountIds"`
	BoundOAuthAccountID string             `json:"boundOAuthAccountId,omitempty"`
	AutoRestartCodex    bool               `json:"autoRestartCodex"`
	SyncWSL             bool               `json:"syncWsl"`
	CustomBinaryPath    string             `json:"customBinaryPath,omitempty"`
	APIKeyMasked        string             `json:"apiKeyMasked"`
	BaseURL             string             `json:"baseUrl"`
}

type PoolAccountItem struct {
	AccountID         string                    `json:"accountId"`
	Email             string                    `json:"email"`
	WorkspaceName     string                    `json:"workspaceName,omitempty"`
	PlanType          string                    `json:"planType,omitempty"`
	GroupID           string                    `json:"groupId,omitempty"`
	Tags              []string                  `json:"tags,omitempty"`
	Whitelisted       bool                      `json:"whitelisted"`
	AutoIncluded      bool                      `json:"autoIncluded,omitempty"`
	Eligible          bool                      `json:"eligible"`
	IneligibleReason  string                    `json:"ineligibleReason,omitempty"`
	Health            string                    `json:"health"`
	CooldownUntil     int64                     `json:"cooldownUntil,omitempty"`
	StatusDetail      string                    `json:"statusDetail,omitempty"`
	EffectiveWeight   int                       `json:"effectiveWeight,omitempty"`
	EffectivePriority int                       `json:"effectivePriority,omitempty"`
	LowQuota          bool                      `json:"lowQuota,omitempty"`
	HardProtected     bool                      `json:"hardProtected,omitempty"`
	LastProbe         *probe.AccountProbeResult `json:"lastProbe,omitempty"`
	HasHourly         bool                      `json:"hasHourly"`
	HourlyPct         int                       `json:"hourlyPct"`
	HourlyResetAt     int64                     `json:"hourlyResetAt,omitempty"`
	HasWeekly         bool                      `json:"hasWeekly"`
	WeeklyPct         int                       `json:"weeklyPct"`
	WeeklyResetAt     int64                     `json:"weeklyResetAt,omitempty"`
	Requests          int64                     `json:"requests"`
	Errors            int64                     `json:"errors"`
	TotalTokens       int64                     `json:"totalTokens"`
	InputTokens       int64                     `json:"inputTokens"`
	OutputTokens      int64                     `json:"outputTokens"`
	CachedTokens      int64                     `json:"cachedTokens"`
	EstimatedCostUSD  float64                   `json:"estimatedCostUsd"`
	LastRequestAt     int64                     `json:"lastRequestAt,omitempty"`
}

type StatusSnapshot struct {
	MeterError        string                   `json:"meterError,omitempty"`
	Active            []RequestLogRecord       `json:"active"`
	Running           bool                     `json:"running"`
	ActiveMode        bool                     `json:"activeMode"`
	StartedAtMs       int64                    `json:"startedAtMs,omitempty"`
	UptimeSec         int64                    `json:"uptimeSec"`
	ListenAddr        string                   `json:"listenAddr"`
	BaseURL           string                   `json:"baseUrl"`
	PID               int                      `json:"pid,omitempty"`
	LastError         string                   `json:"lastError,omitempty"`
	Watchdog          gateway.WatchdogSnapshot `json:"watchdog"`
	Config            PublicConfig             `json:"config"`
	BoundOAuth        *BoundOAuthInfo          `json:"boundOAuth,omitempty"`
	Engine            EngineInfo               `json:"engine"`
	PoolQuota         PoolQuotaSummary         `json:"poolQuota"`
	Stats             UsageSummary             `json:"stats"`
	PoolAccounts      []PoolAccountItem        `json:"poolAccounts"`
	ModelStats        []ModelStatItem          `json:"modelStats"`
	RecentProcessLogs []string                 `json:"recentProcessLogs"`
	UpdatedAtMs       int64                    `json:"updatedAtMs"`
}

type UpdateConfigInput struct {
	Options             *gateway.Options    `json:"options,omitempty"`
	PoolPolicy          *gateway.PoolPolicy `json:"poolPolicy,omitempty"`
	Force               bool                `json:"force"`
	Port                *int                `json:"port,omitempty"`
	RoutingStrategy     *string             `json:"routingStrategy,omitempty"`
	BoundOAuthAccountID *string             `json:"boundOAuthAccountId,omitempty"`
	AutoRestartCodex    *bool               `json:"autoRestartCodex,omitempty"`
	SyncWSL             *bool               `json:"syncWsl,omitempty"`
	CustomBinaryPath    *string             `json:"customBinaryPath,omitempty"`
	RegenerateAPIKey    bool                `json:"regenerateApiKey,omitempty"`
}

type ApplyProxyRequest struct {
	TaskID            string
	BaseURL           string
	APIKey            string
	BoundOAuthPayload *proto.Payload
	BoundOAuthCreds   *proto.Credentials
	BoundOAuthLabel   string
	AutoRestart       bool
	SyncWSL           bool
	IsClientRunning   func() bool
}

type ApplyProxyResult struct {
	SnapshotID  string
	RestartWarn string
}

type RestoreOfficialRequest struct {
	TaskID              string
	LastNormalAccountID string
	BoundOAuthAccountID string
	PreSwitchSnapshotID string
	AutoRestart         bool
	SyncWSL             bool
	IsClientRunning     func() bool
}

type Deps struct {
	Svc                     spi.RuntimeServices
	CodexHomeDir            func() string
	OpenCredentials            func(spi.StoredAccount) proto.Credentials
	SealCredentials            func(proto.Credentials) string
	SyncLocalAuthority         func(ctx context.Context) bool
	IsRefreshTokenOwnedByLocal func(refreshToken string) bool
	ResolveBoundOAuth          func(ctx context.Context, accountID string) (proto.Payload, proto.Credentials, string, error)
	ApplyProxyConfigToCodex func(ctx context.Context, req ApplyProxyRequest) (ApplyProxyResult, error)
	RestoreCodexOfficial    func(ctx context.Context, req RestoreOfficialRequest) (string, error)
	LaunchCodexClient       func(ctx context.Context) error
	InvalidateUsage         func()
	EstimateModelCost       func(model string, inTok, cachedTok, outTok int64) float64
	ReleaseAPIBaseURL       string
	ProbeEndpointURL        string
}

type mgmtAuthRuntime struct {
	Unknown       bool
	Cooling       bool
	CooldownUntil int64
	StatusDetail  string
	Unavailable   bool
}
