package freebies

import (
	"crypto/rand"
	"encoding/hex"

	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/feature/freebies/feedparse"
)

const (
	DefaultAihotFeedID   = "aihot-free-tokens"
	DefaultAihotFeedURL  = "https://aihot.news/free-tokens.md"
	DefaultAihotPageURL  = "https://aihot.news/free-tokens"
	DefaultAihotFeedName = "AIHOT · Token 羊毛清单" // @i18n-ignore: built-in feed seed name in DB

	OfferCatDaily   = "daily"
	OfferCatWeekly  = "weekly"
	OfferCatMonthly = "monthly"
	OfferCatOther   = "other"

	TrackNone    = "none"
	TrackWatch   = "watching"
	TrackClaimed = "claimed"
	TrackIgnored = "ignored"
)

// PolicyConfig 描述羊毛雷达的情报源自动同步策略。
type PolicyConfig struct {
	AutoRefreshFeedHours int `json:"autoRefreshFeedHours"` // 情报源自动同步周期（小时），默认 6
}

func DefaultPolicyConfig() PolicyConfig {
	return PolicyConfig{
		AutoRefreshFeedHours: 6,
	}
}

func NormalizePolicyConfig(in PolicyConfig) PolicyConfig {
	def := DefaultPolicyConfig()
	if in.AutoRefreshFeedHours < 1 || in.AutoRefreshFeedHours > 72 {
		in.AutoRefreshFeedHours = def.AutoRefreshFeedHours
	}
	return in
}

// FeedSource 描述一个全网羊毛情报订阅源。
type FeedSource struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Kind           string `json:"kind"` // "aihot_md" | "custom_md" | "custom_json" | "manual"
	URL            string `json:"url"`
	Enabled        bool   `json:"enabled"`
	BuiltIn        bool   `json:"builtIn"`
	ETag           string `json:"etag,omitempty"`
	LastModified   string `json:"lastModified,omitempty"`
	LastFetchedAt  int64  `json:"lastFetchedAt,omitempty"`
	SourceUpdated  string `json:"sourceUpdated,omitempty"`
	LastError      string `json:"lastError,omitempty"`
	CooldownMin    int    `json:"cooldownMin"`
	AttributionURL string `json:"attributionUrl,omitempty"`
	ItemCount      int    `json:"itemCount"`
	UpdatedAt      int64  `json:"updatedAt"`
}

// OfferItem / VaultProviderHint 类型别名与纯解析函数入口（由 feedparse 子包承载）。
type (
	OfferItem         = feedparse.OfferItem
	VaultProviderHint = feedparse.VaultProviderHint
)

var (
	ParseAihotMarkdown   = feedparse.ParseAihotMarkdown
	ParseCustomJSONFeed  = feedparse.ParseCustomJSONFeed
	ParseSmartVaultInput = feedparse.ParseSmartVaultInput
	offerFingerprint     = feedparse.OfferFingerprint
	normalizeCategory    = feedparse.NormalizeCategory
	beijingLocation      = feedparse.BeijingLocation
)

// SmartVaultImportInput 描述单框智能收纳输入（支持粘贴 Key、.env、curl 或网址+Key）。
type SmartVaultImportInput struct {
	Raw              string `json:"raw"`
	OverrideBaseURL  string `json:"overrideBaseUrl,omitempty"`
	OverrideName     string `json:"overrideName,omitempty"`
	OverrideProvider string `json:"overrideProvider,omitempty"`
	OverrideAPIStyle string `json:"overrideApiStyle,omitempty"`
	LinkedOfferID    string `json:"linkedOfferId,omitempty"`
	DailyLimitText   string `json:"dailyLimitText,omitempty"`
	ExpiresAt        int64  `json:"expiresAt,omitempty"`
	Notes            string `json:"notes,omitempty"`
}

// SmartVaultImportResult 描述智能收纳回执（仅在通用 sk- 缺少站点时返回 needs_base_url）。
type SmartVaultImportResult struct {
	Status             string              `json:"status"` // saved | needs_base_url
	Key                *VaultKeyView       `json:"key,omitempty"`
	DetectedKeyMask    string              `json:"detectedKeyMask,omitempty"`
	DetectedStyle      string              `json:"detectedStyle,omitempty"`
	Message            string              `json:"message"`
	SuggestedProviders []VaultProviderHint `json:"suggestedProviders,omitempty"`
}

// OfferState 记录用户对某条羊毛情报的个人追踪状态。
type OfferState struct {
	OfferID     string `json:"offerId"`
	TrackStatus string `json:"trackStatus"`
	Starred     bool   `json:"starred"`
	LinkedKeyID string `json:"linkedKeyId,omitempty"`
	Note        string `json:"note,omitempty"`
	UpdatedAt   int64  `json:"updatedAt"`
}

// VaultKeyRecord 内部持久层免费 API Key 记录。
type VaultKeyRecord struct {
	ID              string
	Name            string
	Provider        string
	APIStyle        string // openai | anthropic | gemini | custom
	BaseURL         string
	KeySealed       string
	KeyMask         string
	FreeModels      []string
	DailyLimitText  string
	ExpiresAt       int64
	ProxyID         string
	LinkedOfferID   string
	ProbeURL        string
	Status          string // unknown | healthy | expiring | expired | error
	LastProbeAt     int64
	LastLatencyMs   int64
	LastBalanceText string
	LastModelsCount int
	LastError       string
	Notes           string
	CreatedAt       int64
	UpdatedAt       int64
}

// VaultKeyView 返回给前端的脱敏免费 API Key 视图。
type VaultKeyView struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Provider        string   `json:"provider"`
	APIStyle        string   `json:"apiStyle"`
	BaseURL         string   `json:"baseUrl"`
	KeyMask         string   `json:"keyMask"`
	HasKey          bool     `json:"hasKey"`
	FreeModels      []string `json:"freeModels"`
	DailyLimitText  string   `json:"dailyLimitText,omitempty"`
	ExpiresAt       int64    `json:"expiresAt,omitempty"`
	ExpiringSoon    bool     `json:"expiringSoon"`
	ProxyID         string   `json:"proxyId,omitempty"`
	LinkedOfferID   string   `json:"linkedOfferId,omitempty"`
	ProbeURL        string   `json:"probeUrl,omitempty"`
	Status          string   `json:"status"`
	LastProbeAt     int64    `json:"lastProbeAt,omitempty"`
	LastLatencyMs   int64    `json:"lastLatencyMs,omitempty"`
	LastBalanceText string   `json:"lastBalanceText,omitempty"`
	LastModelsCount int      `json:"lastModelsCount,omitempty"`
	LastError       string   `json:"lastError,omitempty"`
	Notes           string   `json:"notes,omitempty"`
	CreatedAt       int64    `json:"createdAt"`
	UpdatedAt       int64    `json:"updatedAt"`
}

// VaultKeyUpsertInput 供前端新增或更新免费 API Key。
type VaultKeyUpsertInput struct {
	ID             string   `json:"id,omitempty"`
	Name           string   `json:"name"`
	Provider       string   `json:"provider"`
	APIStyle       string   `json:"apiStyle"`
	BaseURL        string   `json:"baseUrl"`
	APIKey         string   `json:"apiKey,omitempty"` // 留空则保持既有密文
	FreeModels     []string `json:"freeModels,omitempty"`
	DailyLimitText string   `json:"dailyLimitText,omitempty"`
	ExpiresAt      int64    `json:"expiresAt,omitempty"`
	ProxyID        string   `json:"proxyId,omitempty"`
	LinkedOfferID  string   `json:"linkedOfferId,omitempty"`
	ProbeURL       string   `json:"probeUrl,omitempty"`
	Notes          string   `json:"notes,omitempty"`
}

// ProxyRecord 内部持久层代理配置记录。
type ProxyRecord struct {
	ID            string
	Name          string
	Scheme        string // http | https | socks5 | socks5h
	Host          string
	Port          int
	Username      string
	AuthSealed    string // 仅加密密码
	HasPassword   bool
	Enabled       bool
	LastLatencyMs int64
	LastTestAt    int64
	LastError     string
	CreatedAt     int64
	UpdatedAt     int64
}

// ProxyView 返回给前端的脱敏代理视图。
type ProxyView struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Scheme        string `json:"scheme"`
	Host          string `json:"host"`
	Port          int    `json:"port"`
	Username      string `json:"username,omitempty"`
	HasPassword   bool   `json:"hasPassword"`
	Enabled       bool   `json:"enabled"`
	LastLatencyMs int64  `json:"lastLatencyMs,omitempty"`
	LastTestAt    int64  `json:"lastTestAt,omitempty"`
	LastError     string `json:"lastError,omitempty"`
	CreatedAt     int64  `json:"createdAt"`
	UpdatedAt     int64  `json:"updatedAt"`
}

// ProxyUpsertInput 供前端增改代理。
type ProxyUpsertInput struct {
	ID            string `json:"id,omitempty"`
	Name          string `json:"name"`
	Scheme        string `json:"scheme"`
	Host          string `json:"host"`
	Port          int    `json:"port"`
	Username      string `json:"username,omitempty"`
	Password      string `json:"password,omitempty"`
	ClearPassword bool   `json:"clearPassword,omitempty"`
	Enabled       bool   `json:"enabled"`
}

// OverviewStats 聚合 MoteHalo 已接入 AI 平台今日签到进度与羊毛情报、免费 Key 保险箱摘要。
type OverviewStats struct {
	Date                string                              `json:"date"`
	AIPlatforms         []contract.AICheckinPlatformSummary `json:"aiPlatforms"`
	TotalAllAccounts    int                                 `json:"totalAllAccounts"`
	DoneAllToday        int                                 `json:"doneAllToday"`
	PendingAllToday     int                                 `json:"pendingAllToday"`
	ActiveOffersCount   int                                 `json:"activeOffersCount"`
	NewOffersCount      int                                 `json:"newOffersCount"`
	ExpiringOffersCount int                                 `json:"expiringOffersCount"`
	TotalCNYValue       float64                             `json:"totalCnyValue"`
	VaultKeysCount      int                                 `json:"vaultKeysCount"`
	VaultHealthyCount   int                                 `json:"vaultHealthyCount"`
	VaultExpiringCount  int                                 `json:"vaultExpiringCount"`
}

// BatchRunSummary 描述一键补签所有待签 AI 平台的汇总回执。
type BatchRunSummary struct {
	TriggeredPlatforms int `json:"triggeredPlatforms"`
	TotalAccounts      int `json:"totalAccounts"`
	DoneToday          int `json:"doneToday"`
	PendingToday       int `json:"pendingToday"`
}

// Snapshot 是前端拉取的全量只读聚合快照（绝对零明文凭据）。
type Snapshot struct {
	Overview    OverviewStats  `json:"overview"`
	Policy      PolicyConfig   `json:"policy"`
	Feeds       []FeedSource   `json:"feeds"`
	Offers      []OfferItem    `json:"offers"`
	VaultKeys   []VaultKeyView `json:"vaultKeys"`
	Proxies     []ProxyView    `json:"proxies"`
	UpdatedAtMs int64          `json:"updatedAtMs"`
}

// PortableBundle 用于 MoteHalo 本地加密备份与 WebDAV 跨机加密同步。
type PortableBundle struct {
	Policy       PolicyConfig       `json:"policy"`
	CustomFeeds  []FeedSource       `json:"customFeeds,omitempty"`
	CustomOffers []OfferItem        `json:"customOffers,omitempty"`
	OfferStates  []OfferState       `json:"offerStates,omitempty"`
	VaultKeys    []PortableVaultKey `json:"vaultKeys,omitempty"`
	Proxies      []PortableProxy    `json:"proxies,omitempty"`
}

type PortableVaultKey struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Provider       string   `json:"provider"`
	APIStyle       string   `json:"apiStyle"`
	BaseURL        string   `json:"baseUrl"`
	APIKey         string   `json:"apiKey,omitempty"`
	FreeModels     []string `json:"freeModels,omitempty"`
	DailyLimitText string   `json:"dailyLimitText,omitempty"`
	ExpiresAt      int64    `json:"expiresAt,omitempty"`
	ProxyID        string   `json:"proxyId,omitempty"`
	LinkedOfferID  string   `json:"linkedOfferId,omitempty"`
	ProbeURL       string   `json:"probeUrl,omitempty"`
	Notes          string   `json:"notes,omitempty"`
	UpdatedAt      int64    `json:"updatedAt"`
}

type PortableProxy struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Scheme    string `json:"scheme"`
	Host      string `json:"host"`
	Port      int    `json:"port"`
	Username  string `json:"username,omitempty"`
	Password  string `json:"password,omitempty"`
	Enabled   bool   `json:"enabled"`
	UpdatedAt int64  `json:"updatedAt"`
}

func randomID(prefix string) string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return prefix + "_" + hex.EncodeToString(b)
}
