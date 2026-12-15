package usage

// PortableCalibrationMemory 描述可安全跨机/备份同步的周期预算校准记忆（纯数值充分统计量，零对话内容）。
type PortableCalibrationMemory struct {
	Platform       string  `json:"platform"`
	Key            string  `json:"key"`
	Kind              string  `json:"kind"` // account | tier_pool | pair_ratio | credit_rate
	BudgetUsd         float64 `json:"budgetUsd"`
	UsdPer100Credits  float64 `json:"usdPer100Credits,omitempty"`
	Confidence        string  `json:"confidence"`
	SampleWeight      float64 `json:"sampleWeight,omitempty"`
	CleanCostUsd      float64 `json:"cleanCostUsd,omitempty"`
	CleanDeltaFrac    float64 `json:"cleanDeltaFraction,omitempty"`
	CleanDeltaCredits float64 `json:"cleanDeltaCredits,omitempty"`
	CleanRequests  int     `json:"cleanRequests,omitempty"`
	CycleCount     int     `json:"cycleCount,omitempty"`
	PairRatio      float64 `json:"pairRatio,omitempty"`
	Tier           string  `json:"tier,omitempty"`
	PricingMode    string  `json:"pricingMode,omitempty"`
	UpdatedAt      int64   `json:"updatedAt"`
}

// PortableDeviceCycleSummary 描述单台设备在活跃配额周期内的轻量汇总（每账号约 250B，零原始日志）。
type PortableDeviceCycleSummary struct {
	DeviceID        string  `json:"deviceId"`
	DeviceName      string  `json:"deviceName,omitempty"`
	Platform        string  `json:"platform"`
	AccountKey      string  `json:"accountKey"`
	BucketKey       string  `json:"bucketKey"`
	PricingMode     string  `json:"pricingMode,omitempty"`
	ResetTimeMs     int64   `json:"resetTimeMs"`
	ObservedCostUsd float64 `json:"observedCostUsd"`
	ObservedTokens  int64   `json:"observedTokens"`
	ObservedReqs    int     `json:"observedRequests"`
	FirstEventMs    int64   `json:"firstEventMs,omitempty"`
	LastEventMs     int64   `json:"lastEventMs,omitempty"`
	UpdatedAt       int64   `json:"updatedAt"`
}

// WeeklyBudgetHistoryEntry 记录单个自然重置周期的实测周总额、样本覆盖度与相对基线涨跌幅。
type WeeklyBudgetHistoryEntry struct {
	ID                string  `json:"id"`
	Platform          string  `json:"platform"`
	AccountKey        string  `json:"accountKey"`
	BucketKey         string  `json:"bucketKey"`
	PoolKey           string  `json:"poolKey,omitempty"`
	Label             string  `json:"label,omitempty"`
	Tier              string  `json:"tier,omitempty"`
	PricingMode       string  `json:"pricingMode,omitempty"`
	CycleStartMs      int64   `json:"cycleStartMs"`
	ResetTimeMs       int64   `json:"resetTimeMs"`
	ImpliedBudgetUsd  float64 `json:"impliedBudgetUsd"`
	FinalBudgetUsd    float64 `json:"finalBudgetUsd"`
	BaselineBeforeUsd float64 `json:"baselineBeforeUsd,omitempty"`
	ShiftKind         string  `json:"shiftKind,omitempty"` // "" | "shrink" | "expand" | "tier_change" | "pricing_change"
	ShiftPct          float64 `json:"shiftPct,omitempty"`
	CleanCostUsd      float64 `json:"cleanCostUsd"`
	CleanDeltaFrac    float64 `json:"cleanDeltaFraction"`
	CleanRequests     int     `json:"cleanRequests"`
	CleanSegments     int     `json:"cleanSegments"`
	ObservedLocalUsd  float64 `json:"observedLocalUsd"`
	SyncedOtherUsd    float64 `json:"syncedOtherUsd,omitempty"`
	EstimatedGapUsd   float64 `json:"estimatedGapUsd,omitempty"`
	HasRemoteGap      bool    `json:"hasRemoteGap,omitempty"`
	CreditsUsed       float64 `json:"creditsUsed,omitempty"`
	CreditsTotal      float64 `json:"creditsTotal,omitempty"`
	CleanDeltaCredits float64 `json:"cleanDeltaCredits,omitempty"`
	UsdPer100Credits  float64 `json:"usdPer100Credits,omitempty"`
	Confidence        string  `json:"confidence"`
	UpdatedAt         int64   `json:"updatedAt"`
}

// OfficialQuotaShiftEvent 记录同套餐同定价口径下检测到的官方疑似暗改（缩水/扩容）事件。
type OfficialQuotaShiftEvent struct {
	ID                string  `json:"id"`
	Platform          string  `json:"platform"`
	AccountKey        string  `json:"accountKey"`
	BucketKey         string  `json:"bucketKey"`
	PoolKey           string  `json:"poolKey,omitempty"`
	Label             string  `json:"label,omitempty"`
	Tier              string  `json:"tier,omitempty"`
	PricingMode       string  `json:"pricingMode,omitempty"`
	CycleStartMs      int64   `json:"cycleStartMs"`
	ResetTimeMs       int64   `json:"resetTimeMs"`
	DetectedAtMs      int64   `json:"detectedAtMs"`
	Kind              string  `json:"kind"` // "shrink" | "expand"
	UnitKind          string  `json:"unitKind,omitempty"` // "" | "per_100_credits"
	BaselineBeforeUsd float64 `json:"baselineBeforeUsd"`
	NewBudgetUsd      float64 `json:"newBudgetUsd"`
	ShiftPct          float64 `json:"shiftPct"`
	CleanDeltaFrac    float64 `json:"cleanDeltaFraction"`
	CleanRequests     int     `json:"cleanRequests"`
	Evidence          string  `json:"evidence,omitempty"`
}

// PortableCalibrationBundle 打包单个平台的全部轻量跨机校准同步数据（零原始对话日志）。
type PortableCalibrationBundle struct {
	Memories       []PortableCalibrationMemory  `json:"memories,omitempty"`
	DeviceLedgers  []PortableDeviceCycleSummary `json:"deviceLedgers,omitempty"`
	WeeklyHistory  []WeeklyBudgetHistoryEntry   `json:"weeklyHistory,omitempty"`
	OfficialShifts []OfficialQuotaShiftEvent    `json:"officialShifts,omitempty"`
}

// WeeklyBudgetHistoryResult 返回用量弹窗「周额走势」Tab 所需的历史周期与官方变动记录。
type WeeklyBudgetHistoryResult struct {
	Platform       string                     `json:"platform"`
	AccountKey     string                     `json:"accountKey"`
	Entries        []WeeklyBudgetHistoryEntry `json:"entries"`
	OfficialShifts []OfficialQuotaShiftEvent  `json:"officialShifts"`
}
