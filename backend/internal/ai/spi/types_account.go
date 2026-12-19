package spi

import (
	"encoding/json"

	"motehalo/backend/internal/core/contract"
)

const GlobalSettingsPlatformKey = "_global"

// PathKeySpec 声明单个平台可供用户自定义的客户端路径键与展示文案。
type PathKeySpec struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// PlatformDescriptor 是单个 AI 平台的权威静态元数据，由各平台插件自声明，供全系统动态消费。
type PlatformDescriptor struct {
	CredentialsOnly            bool                      `json:"-"`
	ID                         string                    `json:"id"`
	DisplayName                string                    `json:"displayName"`
	ShortName                  string                    `json:"shortName"`
	MicroCode                  string                    `json:"microCode"`
	BrandColorLight            string                    `json:"brandColorLight"`
	BrandColorDark             string                    `json:"brandColorDark"`
	BrandSoftBg                string                    `json:"brandSoftBg,omitempty"`
	GlyphKind                  string                    `json:"glyphKind"`
	GlyphLayers                []contract.GlyphLayerSpec `json:"glyphLayers,omitempty"`
	GlyphScale                 float64                   `json:"glyphScale,omitempty"`
	Subtitle                   string                    `json:"subtitle"`
	Order                      int                       `json:"order"`
	DefaultPinned              bool                      `json:"defaultPinned"`
	SupportsOAuth              bool                      `json:"supportsOAuth"`
	SupportsCheckin            bool                      `json:"supportsCheckin"`
	SupportsUsage              bool                      `json:"supportsUsage"`
	SupportsLive               bool                      `json:"supportsLive"`
	SupportsMulti              bool                      `json:"supportsMulti"`
	SupportsWakeup             bool                      `json:"supportsWakeup"`
	SupportsTaskResume         bool                      `json:"supportsTaskResume,omitempty"`
	SupportsTokenKeepalive     bool                      `json:"supportsTokenKeepalive,omitempty"`
	AutoSwitchUnsupported      bool                      `json:"autoSwitchUnsupported,omitempty"`
	DefaultAutoRefreshDisabled bool                      `json:"defaultAutoRefreshDisabled,omitempty"`
	DefaultPollingOffInHybrid  bool                      `json:"defaultPollingOffInHybrid,omitempty"`
	DefaultStrategyMode        string                    `json:"defaultStrategyMode,omitempty"`
	DefaultCurrency            string                    `json:"defaultCurrency,omitempty"`
	LegacyPollingOptInKey      string                    `json:"-"`
	QuotaStrategySettingKeys   []string                  `json:"-"`
	Partitions                 []PathKeySpec             `json:"partitions,omitempty"`
	PathKeys                   []PathKeySpec             `json:"pathKeys,omitempty"`
}

// StoredAccount 是 SQLite ai_accounts 表的完整持久化行记录（含密文凭据，严禁直返前端）。
type StoredAccount struct {
	ID                string          `json:"id"`
	Platform          string          `json:"platform"`
	Identity          string          `json:"identity"`
	DisplayName       string          `json:"displayName,omitempty"`
	PartitionKey      string          `json:"partitionKey,omitempty"`
	GroupID           string          `json:"groupId,omitempty"`
	Tags              []string        `json:"tags,omitempty"`
	Notes             string          `json:"notes,omitempty"`
	Priority          int             `json:"priority"`
	Status            string          `json:"status,omitempty"` // active | disabled | banned
	RequiresReauth    bool            `json:"requiresReauth"`
	ReauthReason      string          `json:"reauthReason,omitempty"`
	QuotaError        string          `json:"quotaError,omitempty"`
	CredentialsSealed string          `json:"credentialsSealed,omitempty"`
	Payload           json.RawMessage `json:"payload,omitempty"`
	Quota             json.RawMessage `json:"quota,omitempty"`
	CreatedAt         int64           `json:"createdAt"`
	LastUsedAt        int64           `json:"lastUsedAt"`
	LastSwitchedAt    int64           `json:"lastSwitchedAt,omitempty"`
	LastRefreshedAt   int64           `json:"lastRefreshedAt"`
	MetadataUpdatedAt int64           `json:"metadataUpdatedAt,omitempty"`
}

// PublicAccountEnvelope 是返回前端的零凭据账号信封（含后端统一计算的标准投影）。
type PublicAccountEnvelope struct {
	ID              string            `json:"id"`
	Platform        string            `json:"platform"`
	Identity        string            `json:"identity"`
	DisplayName     string            `json:"displayName,omitempty"`
	PartitionKey    string            `json:"partitionKey,omitempty"`
	GroupID         string            `json:"groupId,omitempty"`
	Tags            []string          `json:"tags,omitempty"`
	Notes           string            `json:"notes,omitempty"`
	Priority        int               `json:"priority"`
	Status          string            `json:"status,omitempty"`
	RequiresReauth  bool              `json:"requiresReauth"`
	ReauthReason    string            `json:"reauthReason,omitempty"`
	QuotaError      string            `json:"quotaError,omitempty"`
	HasCredentials  bool              `json:"hasCredentials"`
	Payload         json.RawMessage   `json:"payload,omitempty"`
	Quota           json.RawMessage   `json:"quota,omitempty"`
	Projection      AccountProjection `json:"projection"`
	CreatedAt       int64             `json:"createdAt"`
	LastUsedAt      int64             `json:"lastUsedAt"`
	LastSwitchedAt  int64             `json:"lastSwitchedAt,omitempty"`
	LastRefreshedAt int64             `json:"lastRefreshedAt"`
}

// QuotaChip 描述单条配额进度胶囊，供总览、任务栏浮窗与紧凑卡片统一渲染。
type QuotaChip struct {
	Key        string               `json:"key,omitempty"`
	Label      string               `json:"label"`
	Percentage int                  `json:"percentage"` // 0..100, -1 表示纯文本指标
	ValueText  string               `json:"valueText,omitempty"`
	ResetAtMs  int64                `json:"resetAtMs,omitempty"`
	ResetHint  string               `json:"resetHint,omitempty"`
	Tooltip    string               `json:"tooltip,omitempty"`
	Tone       string               `json:"tone,omitempty"` // success | warning | danger | neutral
	Live       *LiveQuotaWindowMeta `json:"live,omitempty"`
}

// AccountProjection 是由后端各平台插件产出的全系统唯一标准化投影。
type AccountProjection struct {
	ID              string      `json:"id"`
	Platform        string      `json:"platform"`
	Title           string      `json:"title"`
	Subtitle        string      `json:"subtitle,omitempty"`
	PlanLabel       string      `json:"planLabel"`
	TierKey         string      `json:"tierKey"`
	PartitionKey    string      `json:"partitionKey,omitempty"`
	PartitionLabel  string      `json:"partitionLabel,omitempty"`
	Health          string      `json:"health"` // healthy | low | expiring | abnormal；abnormal = 账号当前不可用且需用户介入（授权失效/需重登、封禁停用、设备受限、验证拦截、逾期账单等），统一不参与推荐与自动切换
	Score           float64     `json:"score"`
	SecondaryScore  float64     `json:"secondaryScore,omitempty"`
	Priority        int         `json:"priority,omitempty"`
	RemainingPct    *int        `json:"remainingPct,omitempty"`
	PrimaryMetric   string      `json:"primaryMetric"`
	SecondaryMetric string      `json:"secondaryMetric,omitempty"`
	ResetAtMs       int64       `json:"resetAtMs,omitempty"`
	ResetHint       string      `json:"resetHint,omitempty"`
	ExpiresAtMs     int64       `json:"expiresAtMs,omitempty"`
	QuotaChips      []QuotaChip `json:"quotaChips,omitempty"`
	StatusWarning   string      `json:"statusWarning,omitempty"`
	GroupID         string      `json:"groupId,omitempty"`
	Tags            []string    `json:"tags,omitempty"`
	Notes           string      `json:"notes,omitempty"`
	SearchHaystack  string      `json:"searchHaystack"`
	CanRefresh      bool        `json:"canRefresh"`
	CanSwitch       bool        `json:"canSwitch"`
	CanCheckin      bool        `json:"canCheckin"`
	CheckedInToday  bool        `json:"checkedInToday,omitempty"`
	RecommendReason string      `json:"recommendReason,omitempty"`
	EligibleForAuto bool        `json:"eligibleForAuto"`
	Unlimited       bool        `json:"unlimited,omitempty"`
	ExpiringSoon    bool        `json:"expiringSoon,omitempty"`
	LastUsedAt      int64       `json:"lastUsedAt,omitempty"`
}

// PlatformSummary 汇总单平台的健康度、签到进度与推荐接棒候选账号。
type PlatformSummary struct {
	Platform       string             `json:"platform"`
	Total          int                `json:"total"`
	Healthy        int                `json:"healthy"`
	Abnormal       int                `json:"abnormal"`
	CheckinCapable int                `json:"checkinCapable,omitempty"`
	CheckedIn      int                `json:"checkedIn,omitempty"`
	ExtraBadge     string             `json:"extraBadge,omitempty"`
	ExtraBadgeHint string             `json:"extraBadgeHint,omitempty"`
	ExtraBadgeTone string             `json:"extraBadgeTone,omitempty"`
	ActiveAccount  *AccountProjection `json:"activeAccount,omitempty"`
	Recommended    *AccountProjection `json:"recommended,omitempty"`
}

// PlatformSnapshot 是单个 AI 平台工作台的完整强类型数据切片。
type PlatformSnapshot struct {
	Platform            string                        `json:"platform"`
	Revision            int64                         `json:"revision"`
	Descriptor          PlatformDescriptor            `json:"descriptor"`
	ActiveAccountID     string                        `json:"activeAccountId,omitempty"`
	Accounts            []PublicAccountEnvelope       `json:"accounts"`
	Summary             PlatformSummary               `json:"summary"`
	Client              ClientStatus                  `json:"client"`
	Groups              []AccountGroup                `json:"groups"`
	Tags                []AccountTag                  `json:"tags"`
	Instances           []ManagedInstance             `json:"instances"`
	WakeupTasks         []WakeupTask                  `json:"wakeupTasks"`
	PlatformSettings    json.RawMessage               `json:"platformSettings"`
	GlobalSettings      GlobalAISettings              `json:"globalSettings"`
	ProxyProfiles       []ProxyProfileView            `json:"proxyProfiles"`
	FingerprintProfiles []DeviceFingerprintProfile    `json:"fingerprintProfiles"`
	AccountProxies      map[string]ProxyBindingConfig `json:"accountProxies"`
	AccountFingerprints map[string]string             `json:"accountFingerprints"`
	PlatformProxy       *ProxyBindingConfig           `json:"platformProxy,omitempty"`
	OAuthSession        *OAuthSessionView             `json:"oauthSession,omitempty"`
	LastTaskResume      *TaskResumeResult             `json:"lastTaskResume,omitempty"`
	AutoSwitchView      *AutoSwitchRuntimeView        `json:"autoSwitchView,omitempty"`
	UpdatedAtMs         int64                         `json:"updatedAtMs"`
}

// OverviewPlatformCard 是 AI 总览与任务栏浮窗消费的轻量单平台视图。
type OverviewPlatformCard struct {
	Descriptor      PlatformDescriptor     `json:"descriptor"`
	Revision        int64                  `json:"revision"`
	ActiveAccountID string                 `json:"activeAccountId,omitempty"`
	ActiveEnvelope  *PublicAccountEnvelope `json:"activeEnvelope,omitempty"`
	Summary         PlatformSummary        `json:"summary"`
	Client          ClientStatus           `json:"client"`
	Accounts        []AccountProjection    `json:"accounts"`
	Groups          []AccountGroup         `json:"groups,omitempty"`
}

// OverviewSnapshot 是全平台轻量聚合视图（供 AI 总览、任务栏浮窗与全局搜索消费）。
type OverviewSnapshot struct {
	Revision         int64                  `json:"revision"`
	Catalog          []PlatformDescriptor   `json:"catalog"`
	GlobalSettings   GlobalAISettings       `json:"globalSettings"`
	Platforms        []OverviewPlatformCard `json:"platforms"`
	TotalAccounts    int                    `json:"totalAccounts"`
	HealthyAccounts  int                    `json:"healthyAccounts"`
	AbnormalAccounts int                    `json:"abnormalAccounts"`
	RecycledCount    int                    `json:"recycledCount"`
	DetectedClients  int                    `json:"detectedClients"`
	OAuthSession     *OAuthSessionView      `json:"oauthSession,omitempty"`
	LiveQuotaLogPath string                 `json:"liveQuotaLogPath,omitempty"`
	UpdatedAtMs      int64                  `json:"updatedAtMs"`
}

// ClientTargetStatus 描述单平台下某一具体本机端（Desktop / IDE / CLI / WSL / 渠道变体）的实时对账态。
type ClientTargetStatus struct {
	ID              string `json:"id"`
	Label           string `json:"label"`
	Detected        bool   `json:"detected"`
	Running         bool   `json:"running"`
	Path            string `json:"path,omitempty"`
	ActiveAccountID string `json:"activeAccountId,omitempty"`
	ActiveLabel     string `json:"activeLabel,omitempty"`
	Synced          bool   `json:"synced"`
	Detail          string `json:"detail,omitempty"`
}

// ClientStatus 描述单个 AI 平台本机客户端的实时探测、运行态与磁盘对账结果。
type ClientStatus struct {
	ProbeError       error                `json:"-"`
	Platform         string               `json:"platform"`
	DisplayName      string               `json:"displayName"`
	Detected         bool                 `json:"detected"`
	Running          bool                 `json:"running"`
	CredentialPath   string               `json:"credentialPath,omitempty"`
	ClientExePath    string               `json:"clientExePath,omitempty"`
	ClientExeExists  bool                 `json:"clientExeExists"`
	InstallKind      string               `json:"installKind,omitempty"` // msix | exe | none
	StoreAppID       string               `json:"storeAppId,omitempty"`
	InstalledVersion string               `json:"installedVersion,omitempty"`
	ActiveAccountID  string               `json:"activeAccountId,omitempty"`
	ActiveLabel      string               `json:"activeLabel,omitempty"`
	DiskMatched      bool                 `json:"diskMatched"`
	SyncWarning      string               `json:"syncWarning,omitempty"`
	Detail           string               `json:"detail,omitempty"`
	Targets          []ClientTargetStatus `json:"targets,omitempty"`
}

// ExecutableTarget 描述解析出的可执行文件或 Store MSIX 目标。
type ExecutableTarget struct {
	InstallKind string // msix | exe | none
	StoreAppID  string
	ExePath     string
	Version     string
}

// UpsertAccountCmd 是平台插件向共享仓储写入/合并账号的标准指令。
type UpsertAccountCmd struct {
	ID                string
	Platform          string
	Identity          string
	DisplayName       string
	PartitionKey      string
	GroupID           string
	Tags              []string
	Notes             string
	Status            string
	RequiresReauth    bool
	ReauthReason      string
	QuotaError        string
	CredentialsSealed string
	Payload           json.RawMessage
	Quota             json.RawMessage
	ImportRefKeys     []string
	Priority          *int
	CreatedAt         int64
	LastUsedAt        int64
	LastSwitchedAt    int64
	LastRefreshedAt   int64
	MetadataUpdatedAt int64
	MarkUsed          bool
	MarkRefreshed     bool
	SetActive         bool
}

// AccountMutation 描述单次刷新后对账号字段的增量变更。
type AccountMutation struct {
	Identity          *string
	DisplayName       *string
	PartitionKey      *string
	Status            *string
	RequiresReauth    *bool
	ReauthReason      *string
	QuotaError        *string
	CredentialsSealed *string
	Payload           json.RawMessage
	Quota             json.RawMessage
	TouchedRefreshed  bool
}

// SwitchOptions 描述切号入参。
// 全系统统一采用重启切号模型：手动/托盘/CLI/MCP 切号默认始终停启或拉起目标客户端；
// 后台自动切号仅在目标 GUI 运行中时执行停启，未运行时经 AutoIdleWriteOnly 静默同步凭据不弹窗。
type SwitchOptions struct {
	Attempt           int    `json:"-"`
	OperationID       string `json:"-"`
	Platform          string `json:"platform"`
	AccountID         string `json:"id"`
	Target            string `json:"target,omitempty"`
	WorkDir           string `json:"workDir,omitempty"`
	InstanceID        string `json:"instanceId,omitempty"`
	Trigger           string `json:"trigger,omitempty"` // manual | auto | tray | floating | cli
	AutoReason        string `json:"autoReason,omitempty"`
	AutoIdleWriteOnly bool   `json:"-"`
}

// ShouldRestartClient 返回本次切号是否需要停启/拉起目标客户端。
func (o SwitchOptions) ShouldRestartClient() bool {
	return !o.AutoIdleWriteOnly
}

// SwitchResult 描述切号结果。
type SwitchResult struct {
	EnvOnly      bool `json:"-"`
	RollbackSafe bool `json:"-"`

	CredentialsVerified bool   `json:"credentialsVerified"`
	ClientReady         bool   `json:"clientReady"`
	OperationID         string `json:"operationId,omitempty"`

	Platform      string `json:"platform"`
	AccountID     string `json:"accountId"`
	AccountLabel  string `json:"accountLabel"`
	SnapshotID    string `json:"snapshotId,omitempty"`
	WrittenTarget string `json:"writtenTarget,omitempty"`
	Restarted     bool   `json:"restarted"`
	RestartWarn   string `json:"restartWarn,omitempty"`
	Message       string `json:"message,omitempty"`
}

// AccountGroup 表示按平台划分的自定义账号分组。
type AccountGroup struct {
	ID        string `json:"id"`
	Platform  string `json:"platform"`
	Name      string `json:"name"`
	Order     int    `json:"order"`
	CreatedAt int64  `json:"createdAt"`
}

// AccountTag 表示按平台划分的自定义账号标签。
type AccountTag struct {
	ID        string `json:"id"`
	Platform  string `json:"platform"`
	Name      string `json:"name"`
	Order     int    `json:"order"`
	CreatedAt int64  `json:"createdAt"`
}

// RecycledAccountView 是加密回收站公开视图（零凭据）。
type RecycledAccountView struct {
	RecycleID string `json:"recycleId"`
	Platform  string `json:"platform"`
	AccountID string `json:"accountId"`
	Label     string `json:"label"`
	PlanLabel string `json:"planLabel,omitempty"`
	DeletedAt int64  `json:"deletedAt"`
}

// SwitchHistoryEntry 描述一次切号审计记录。
type SwitchHistoryEntry struct {
	Outcome       string `json:"outcome,omitempty"`
	ID            string `json:"id"`
	Platform      string `json:"platform"`
	AccountID     string `json:"accountId"`
	AccountLabel  string `json:"accountLabel"`
	Trigger       string `json:"trigger"`
	Reason        string `json:"reason,omitempty"`
	WrittenTarget string `json:"writtenTarget,omitempty"`
	SnapshotID    string `json:"snapshotId,omitempty"`
	CanRollback   bool   `json:"canRollback"`
	CreatedAt     int64  `json:"createdAt"`
}
