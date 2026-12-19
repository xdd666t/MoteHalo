package gateway

import "motehalo/backend/internal/ai/spi"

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
		{Key: "prepare", Title: "校验号池与 OAuth 绑定", Status: "running", Detail: "正在校验白名单号池与绑定 OAuth 登录身份"},
		{Key: "start_proxy", Title: "启动本地反代网关", Status: "pending"},
		{Key: "stop_client", Title: "优雅退出 Codex 客户端", Status: rest},
		{Key: "write_creds", Title: "写入反代路由与 OAuth 身份", Status: "pending"},
		{Key: "cooldown", Title: "自然冷却等待", Status: rest},
		{Key: "launch_client", Title: "模拟桌面启动", Status: rest},
		{Key: "verify", Title: "核验反代状态就绪", Status: "pending"},
	}
}

func BuildStopProxySteps(expectRestart bool) []spi.SwitchProgressStep {
	rest := stepRest(expectRestart)
	return []spi.SwitchProgressStep{
		{Key: "stop_proxy", Title: "停止本地反代网关", Status: "running", Detail: "正在回写轮转凭据并关闭本地反代进程"},
		{Key: "stop_client", Title: "优雅退出 Codex 客户端", Status: rest},
		{Key: "write_creds", Title: "恢复官方直连配置", Status: "pending"},
		{Key: "cooldown", Title: "自然冷却等待", Status: rest},
		{Key: "launch_client", Title: "模拟桌面启动", Status: rest},
		{Key: "verify", Title: "核验官方直连就绪", Status: "pending"},
	}
}

func BuildRebindOAuthSteps(expectRestart bool) []spi.SwitchProgressStep {
	rest := stepRest(expectRestart)
	return []spi.SwitchProgressStep{
		{Key: "prepare", Title: "校验新绑定 OAuth 账号", Status: "running", Detail: "正在校验并刷新目标 OAuth 凭据"},
		{Key: "stop_client", Title: "优雅退出 Codex 客户端", Status: rest},
		{Key: "write_creds", Title: "热写入 OAuth 登录身份", Status: "pending"},
		{Key: "cooldown", Title: "自然冷却等待", Status: rest},
		{Key: "launch_client", Title: "模拟桌面启动", Status: rest},
		{Key: "verify", Title: "核验反代绑定就绪", Status: "pending"},
	}
}

func stepRest(expectRestart bool) string {
	if expectRestart {
		return "pending"
	}
	return "skipped"
}
