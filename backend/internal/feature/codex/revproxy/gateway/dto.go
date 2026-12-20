package gateway

import (
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	_ "motehalo/backend/internal/feature/codex/locales"
)

// PublicClient 是下发给前端的脱敏客户端视图（含当日/当月预算消耗）。
type PublicClient struct {
	Client
	DayTokens    int64   `json:"dayTokens,omitempty"`
	DayCostUSD   float64 `json:"dayCostUsd,omitempty"`
	MonthCostUSD float64 `json:"monthCostUsd,omitempty"`
}

// BoundOAuthInfo 描述反代网关当前绑定的 Codex OAuth 官方登录身份。
type BoundOAuthInfo struct {
	AccountID          string `json:"accountId"`
	Email              string `json:"email"`
	WorkspaceName      string `json:"workspaceName,omitempty"`
	PlanType           string `json:"planType,omitempty"`
	Status             string `json:"status"` // healthy | expiring | warning | missing
	StatusDetail       string `json:"statusDetail,omitempty"`
	InPool             bool   `json:"inPool"`
	SuggestedAccountID string `json:"suggestedAccountId,omitempty"`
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
	ProtectedCount  int  `json:"protectedCount"`
	HourlyAvailable int  `json:"hourlyAvailable"`
	WeeklyAvailable int  `json:"weeklyAvailable"`
	HourlySamples   int  `json:"hourlySamples"`
	WeeklySamples   int  `json:"weeklySamples"`
	HasHourly       bool `json:"hasHourly"`
	HourlyTotalPct  int  `json:"hourlyTotalPct"`
	HasWeekly       bool `json:"hasWeekly"`
	WeeklyTotalPct  int  `json:"weeklyTotalPct"`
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

func BuildStartProxySteps(expectRestart bool) []spi.SwitchProgressStep {
	rest := stepRest(expectRestart)
	return []spi.SwitchProgressStep{
		{Key: "prepare", Title: i18n.T("codex.gwStepPreparePool"), Status: "running", Detail: i18n.T("codex.gwStepPreparePoolDetail")},
		{Key: "start_proxy", Title: i18n.T("codex.gwStepStartProxy"), Status: "pending"},
		{Key: "stop_client", Title: i18n.T("codex.stepStopCodexClient"), Status: rest},
		{Key: "write_creds", Title: i18n.T("codex.gwStepWriteRouteOAuth"), Status: "pending"},
		{Key: "cooldown", Title: i18n.T("codex.stepCooldown"), Status: rest},
		{Key: "launch_client", Title: i18n.T("codex.stepSimulateLaunch"), Status: rest},
		{Key: "verify", Title: i18n.T("codex.gwStepVerifyProxyReady"), Status: "pending"},
	}
}

func BuildStopProxySteps(expectRestart bool) []spi.SwitchProgressStep {
	rest := stepRest(expectRestart)
	return []spi.SwitchProgressStep{
		{Key: "stop_proxy", Title: i18n.T("codex.gwStepStopProxy"), Status: "running", Detail: i18n.T("codex.gwStepStopProxyDetail")},
		{Key: "stop_client", Title: i18n.T("codex.stepStopCodexClient"), Status: rest},
		{Key: "write_creds", Title: i18n.T("codex.gwStepRestoreOfficial"), Status: "pending"},
		{Key: "cooldown", Title: i18n.T("codex.stepCooldown"), Status: rest},
		{Key: "launch_client", Title: i18n.T("codex.stepSimulateLaunch"), Status: rest},
		{Key: "verify", Title: i18n.T("codex.gwStepVerifyDirectReady"), Status: "pending"},
	}
}

func BuildRebindOAuthSteps(expectRestart bool) []spi.SwitchProgressStep {
	rest := stepRest(expectRestart)
	return []spi.SwitchProgressStep{
		{Key: "prepare", Title: i18n.T("codex.gwStepPrepareRebind"), Status: "running", Detail: i18n.T("codex.gwStepPrepareRebindDetail")},
		{Key: "stop_client", Title: i18n.T("codex.stepStopCodexClient"), Status: rest},
		{Key: "write_creds", Title: i18n.T("codex.gwStepWriteOAuth"), Status: "pending"},
		{Key: "cooldown", Title: i18n.T("codex.stepCooldown"), Status: rest},
		{Key: "launch_client", Title: i18n.T("codex.stepSimulateLaunch"), Status: rest},
		{Key: "verify", Title: i18n.T("codex.gwStepVerifyRebindReady"), Status: "pending"},
	}
}

func stepRest(expectRestart bool) string {
	if expectRestart {
		return "pending"
	}
	return "skipped"
}
