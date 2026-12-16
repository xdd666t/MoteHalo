package spi

const (
	RiskKindTriggered      = "risk_triggered"
	RiskKindBanned         = "banned"
	RiskKindReauthRequired = "reauth_required"
	RiskKindRecovered      = "recovered"
	RiskKindManualNote     = "manual_note"

	RiskSourceAuto     = "auto"
	RiskSourceManual   = "manual"
	RiskSourceBaseline = "baseline"

	MaxSyncRiskEventsPerAccount  = 50
	MaxLocalRiskEventsPerAccount = 200
	MaxSyncRiskSummaryRunes      = 160
	MaxSyncQuotaErrorRunes       = 160
)

// AccountRiskEvent 描述单条账号风控/状态跃迁时间线事件（含仅本机可见的完整诊断原文）。
type AccountRiskEvent struct {
	ID             string `json:"id"`
	Platform       string `json:"platform"`
	AccountID      string `json:"accountId"`
	Kind           string `json:"kind"`
	ReasonCode     string `json:"reasonCode,omitempty"`
	Summary        string `json:"summary"`
	RawDetail      string `json:"rawDetail,omitempty"`
	Source         string `json:"source"`
	Note           string `json:"note,omitempty"`
	OccurredAt     int64  `json:"occurredAt"`
	LastObservedAt int64  `json:"lastObservedAt,omitempty"`
	ResolvedAt     int64  `json:"resolvedAt,omitempty"`
	DurationMs     int64  `json:"durationMs,omitempty"`
	UpdatedAt      int64  `json:"updatedAt,omitempty"`
}

// PortableRiskEvent 是跨机同步与加密备份使用的精简风控时间线节点（绝不包含冗长本机堆栈）。
type PortableRiskEvent struct {
	ID             string `json:"id"`
	Kind           string `json:"kind"`
	ReasonCode     string `json:"reasonCode,omitempty"`
	Summary        string `json:"summary"`
	Source         string `json:"source"`
	Note           string `json:"note,omitempty"`
	OccurredAt     int64  `json:"occurredAt"`
	LastObservedAt int64  `json:"lastObservedAt,omitempty"`
	ResolvedAt     int64  `json:"resolvedAt,omitempty"`
	UpdatedAt      int64  `json:"updatedAt,omitempty"`
}

// AccountRiskSummary 汇总单个账号当前风控态与历史统计指标。
type AccountRiskSummary struct {
	CurrentlyAtRisk   bool   `json:"currentlyAtRisk"`
	CurrentKind       string `json:"currentKind,omitempty"`
	CurrentReasonCode string `json:"currentReasonCode,omitempty"`
	CurrentSummary    string `json:"currentSummary,omitempty"`
	CurrentSinceAt    int64  `json:"currentSinceAt,omitempty"`
	CurrentDurationMs int64  `json:"currentDurationMs,omitempty"`
	TotalRiskCount    int    `json:"totalRiskCount"`
	RecoveredCount    int    `json:"recoveredCount"`
	LastRiskAt        int64  `json:"lastRiskAt,omitempty"`
	LastRecoveredAt   int64  `json:"lastRecoveredAt,omitempty"`
}

// AccountCheckinItem 描述单账号在本机的单次签到结果记录。
type AccountCheckinItem struct {
	ID        string `json:"id"`
	Trigger   string `json:"trigger,omitempty"`
	Status    string `json:"status"`
	Message   string `json:"message,omitempty"`
	CreatedAt int64  `json:"createdAt"`
}

// AccountLocalActivity 聚合仅限本机展示（绝不上云同步）的账号活动记录。
type AccountLocalActivity struct {
	SwitchHistory []SwitchHistoryEntry `json:"switchHistory"`
	WakeupHistory []WakeupHistoryEntry `json:"wakeupHistory"`
	CheckinLogs   []AccountCheckinItem `json:"checkinLogs"`
	UsageSummary  *AccountUsageSummary `json:"usageSummary,omitempty"`
}

// AccountDetailView 为重构后的账号详情弹窗提供统一强类型聚合视图。
type AccountDetailView struct {
	Platform      string               `json:"platform"`
	AccountID     string               `json:"accountId"`
	RiskSummary   AccountRiskSummary   `json:"riskSummary"`
	RiskTimeline  []AccountRiskEvent   `json:"riskTimeline"`
	LocalActivity AccountLocalActivity `json:"localActivity"`
}

// AddAccountRiskEventInput 描述用户手动补录风控/解封/备注节点的请求参数。
type AddAccountRiskEventInput struct {
	Platform   string `json:"platform"`
	AccountID  string `json:"accountId"`
	Kind       string `json:"kind"`
	ReasonCode string `json:"reasonCode,omitempty"`
	Summary    string `json:"summary"`
	Note       string `json:"note,omitempty"`
	OccurredAt int64  `json:"occurredAt,omitempty"`
}
