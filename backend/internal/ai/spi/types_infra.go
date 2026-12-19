package spi

import (
	"encoding/json"
	"strings"

	spiinfra "motehalo/backend/internal/ai/spi/infra"
)

const (
	ProxyModeAccount = spiinfra.ProxyModeAccount
	ProxyModeInherit = spiinfra.ProxyModeInherit
	ProxyModeDirect  = spiinfra.ProxyModeDirect
	ProxyModeProfile = spiinfra.ProxyModeProfile
	ProxyModeCustom  = spiinfra.ProxyModeCustom

	FingerprintModeAutoIsolated  = spiinfra.FingerprintModeAutoIsolated
	FingerprintModeBoundProfile  = spiinfra.FingerprintModeBoundProfile
	FingerprintModeSystemDefault = spiinfra.FingerprintModeSystemDefault

	ExtensionsModeShared   = spiinfra.ExtensionsModeShared
	ExtensionsModeIsolated = spiinfra.ExtensionsModeIsolated

	BundleSchemaV2 = "motehalo.ai.bundle.v2"
)

type (
	ProxyProbeResult         = spiinfra.ProxyProbeResult
	StoredProxyProfile       = spiinfra.StoredProxyProfile
	ProxyProfileView         = spiinfra.ProxyProfileView
	ProxyProfileInput        = spiinfra.ProxyProfileInput
	ProxyBindingConfig       = spiinfra.ProxyBindingConfig
	ResolvedProxySpec        = spiinfra.ResolvedProxySpec
	DeviceFingerprintProfile = spiinfra.DeviceFingerprintProfile
	FingerprintProfileInput  = spiinfra.FingerprintProfileInput
	ManagedInstance          = spiinfra.ManagedInstance
	ManagedInstanceInput     = spiinfra.ManagedInstanceInput
	InstancePreflightCheck   = spiinfra.InstancePreflightCheck
	InstancePreflightReport  = spiinfra.InstancePreflightReport
	InstanceLaunchSpec       = spiinfra.InstanceLaunchSpec
)

var (
	FormatHostForURL            = spiinfra.FormatHostForURL
	FormatRedactedProxyEndpoint = spiinfra.FormatRedactedProxyEndpoint
	RedactRawProxyURL           = spiinfra.RedactRawProxyURL
	ParsePortInt                = spiinfra.ParsePortInt
)

// InstanceLaunchPrepReq 是共享多开引擎传递给平台 InstanceCapable 的准备上下文。
type InstanceLaunchPrepReq struct {
	Instance          ManagedInstance
	BoundAccount      *StoredAccount
	Fingerprint       *DeviceFingerprintProfile
	CustomPaths       map[string]string
	EffectiveProxy    ResolvedProxySpec
	EffectiveProxyURL string
	ProxyFlags        []string
	ProxyEnv          []string
	ProxyRemoveEnv    []string
	ExtraArgs         []string
	UnboundBootstrap  bool
}

// --- 导入导出与 WebDAV 同步（全新 motehalo.ai.bundle.v2 零平台分支结构）---

type PortableAccount struct {
	ID                string          `json:"id"`
	Platform          string          `json:"platform"`
	Identity          string          `json:"identity"`
	DisplayName       string          `json:"displayName,omitempty"`
	PartitionKey      string          `json:"partitionKey,omitempty"`
	GroupID           string          `json:"groupId,omitempty"`
	Tags              []string        `json:"tags,omitempty"`
	Notes             string          `json:"notes,omitempty"`
	Priority          int             `json:"priority,omitempty"`
	Status            string              `json:"status,omitempty"`
	RequiresReauth    bool                `json:"requiresReauth,omitempty"`
	ReauthReason      string              `json:"reauthReason,omitempty"`
	QuotaError        string              `json:"quotaError,omitempty"`
	RiskEvents        []PortableRiskEvent `json:"riskEvents,omitempty"`
	Credentials       json.RawMessage     `json:"credentials,omitempty"` // 导出解密态或 WebDAV 传输态，绝不进前端公开快照
	Payload           json.RawMessage `json:"payload,omitempty"`
	Quota             json.RawMessage `json:"quota,omitempty"`
	CreatedAt         int64           `json:"createdAt,omitempty"`
	LastUsedAt        int64           `json:"lastUsedAt,omitempty"`
	LastSwitchedAt    int64           `json:"lastSwitchedAt,omitempty"`
	LastRefreshedAt   int64           `json:"lastRefreshedAt,omitempty"`
	MetadataUpdatedAt int64           `json:"metadataUpdatedAt,omitempty"`
}

type PortableProxyProfile struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Scheme          string `json:"scheme"`
	Host            string `json:"host"`
	Port            int    `json:"port"`
	Username        string `json:"username,omitempty"`
	Password        string `json:"password,omitempty"`
	ExpectedCountry string `json:"expectedCountry,omitempty"`
	BypassList      string `json:"bypassList,omitempty"`
	Notes           string `json:"notes,omitempty"`
	CreatedAt       int64  `json:"createdAt,omitempty"`
	UpdatedAt       int64  `json:"updatedAt,omitempty"`
}

type PortableProxyBinding struct {
	Mode              string `json:"mode,omitempty"`
	ProfileID         string `json:"profileId,omitempty"`
	CustomURL         string `json:"customUrl,omitempty"`
	CustomAuthPlain   string `json:"customAuthPlain,omitempty"`
	CustomURLRedacted string `json:"customUrlRedacted,omitempty"`
	ExpectedCountry   string `json:"expectedCountry,omitempty"`
	BypassList        string `json:"bypassList,omitempty"`
	FailClosed        bool   `json:"failClosed,omitempty"`
	StrictDNSGuard    bool   `json:"strictDnsGuard,omitempty"`
	WebRTCLeakGuard   *bool  `json:"webrtcLeakGuard,omitempty"`
}

type PortableManagedInstance struct {
	ID                string                    `json:"id"`
	Platform          string                    `json:"platform"`
	Name              string                    `json:"name"`
	IsDefault         bool                      `json:"isDefault,omitempty"`
	ProfileDir        string                    `json:"profileDir,omitempty"`
	BindAccountID     string                    `json:"bindAccountId,omitempty"`
	LaunchMode        string                    `json:"launchMode"`
	TargetVariant     string                    `json:"targetVariant,omitempty"`
	ExtensionsMode    string                    `json:"extensionsMode,omitempty"`
	SyncEditorPrefs   bool                      `json:"syncEditorPrefs,omitempty"`
	WorkDir           string                    `json:"workDir,omitempty"`
	ExtraArgs         string                    `json:"extraArgs,omitempty"`
	FingerprintMode   string                    `json:"fingerprintMode,omitempty"`
	FingerprintID     string                    `json:"fingerprintId,omitempty"`
	InlineFingerprint *DeviceFingerprintProfile `json:"inlineFingerprint,omitempty"`
	DisableTelemetry  bool                      `json:"disableTelemetry,omitempty"`
	Proxy             PortableProxyBinding      `json:"proxy,omitempty"`
	CreatedAt         int64                     `json:"createdAt,omitempty"`
}

type PortableBundleV2 struct {
	Schema                   string                          `json:"schema"`
	AppVersion               string                          `json:"appVersion"`
	ExportedAt               string                          `json:"exportedAt"`
	Platform                 string                          `json:"platform"`
	GlobalSettings           *GlobalAISettings               `json:"globalSettings,omitempty"`
	PlatformSettings         map[string]json.RawMessage      `json:"platformSettings,omitempty"`
	Groups                   []AccountGroup                  `json:"groups,omitempty"`
	Tags                     []AccountTag                    `json:"tags,omitempty"`
	WakeupTasks              []WakeupTask                    `json:"wakeupTasks,omitempty"`
	CheckinSchedules         map[string]json.RawMessage      `json:"checkinSchedules,omitempty"`
	Proxies                  []PortableProxyProfile          `json:"proxies,omitempty"`
	ProxyBindings            map[string]PortableProxyBinding `json:"proxyBindings,omitempty"`
	Fingerprints             []DeviceFingerprintProfile      `json:"fingerprints,omitempty"`
	FingerprintBindings      map[string]string               `json:"fingerprintBindings,omitempty"`
	Instances                []PortableManagedInstance       `json:"instances,omitempty"`
	AccountUsagePrefs        []AccountUsagePref              `json:"accountUsagePrefs,omitempty"`
	UsageCalibrationMemories []PortableCalibrationMemory     `json:"usageCalibrationMemories,omitempty"`
	UsageDeviceCycleLedgers  []PortableDeviceCycleSummary    `json:"usageDeviceCycleLedgers,omitempty"`
	UsageWeeklyHistory       []WeeklyBudgetHistoryEntry      `json:"usageWeeklyHistory,omitempty"`
	UsageOfficialShifts      []OfficialQuotaShiftEvent       `json:"usageOfficialShifts,omitempty"`
	Accounts                 []PortableAccount               `json:"accounts"`
}

func (b PortableBundleV2) PlatformAccountCounts() map[string]int {
	counts := make(map[string]int)
	for _, acc := range b.Accounts {
		if p := strings.ToLower(strings.TrimSpace(acc.Platform)); p != "" {
			counts[p]++
		}
	}
	return counts
}

type ImportPlatformPreview struct {
	Platform   string   `json:"platform"`
	Label      string   `json:"label"`
	Count      int      `json:"count"`
	NewCount   int      `json:"newCount"`
	MergeCount int      `json:"mergeCount"`
	Samples    []string `json:"samples,omitempty"`
}

type ImportSkippedPlatform struct {
	Platform string `json:"platform"`
	Count    int    `json:"count"`
	Reason   string `json:"reason"`
}

type ImportPreviewResult struct {
	PreviewID        string                  `json:"previewId"`
	DetectedFormat   string                  `json:"detectedFormat"`
	SourceLabel      string                  `json:"sourceLabel"`
	ExportedAt       string                  `json:"exportedAt,omitempty"`
	Encrypted        bool                    `json:"encrypted"`
	NeedsPassphrase  bool                    `json:"needsPassphrase"`
	TotalAccounts    int                     `json:"totalAccounts"`
	GroupCount       int                     `json:"groupCount"`
	Platforms        []ImportPlatformPreview `json:"platforms"`
	SkippedPlatforms []ImportSkippedPlatform `json:"skippedPlatforms,omitempty"`
	Warnings         []string                `json:"warnings,omitempty"`
}

type ImportCommitInput struct {
	PreviewID    string   `json:"previewId"`
	Platforms    []string `json:"platforms,omitempty"`
	ImportGroups bool     `json:"importGroups"`
	RefreshAfter bool     `json:"refreshAfter"`
}

type ImportCommitResult struct {
	ImportedCount     int                     `json:"importedCount"`
	UpdatedCount      int                     `json:"updatedCount"`
	GroupCount        int                     `json:"groupCount"`
	SkippedCount      int                     `json:"skippedCount"`
	Platforms         []string                `json:"platforms"`
	DetectedFormat    string                  `json:"detectedFormat,omitempty"`
	Encrypted         bool                    `json:"encrypted,omitempty"`
	NeedsPassphrase   bool                    `json:"needsPassphrase,omitempty"`
	PlatformSummaries []ImportPlatformPreview `json:"platformSummaries,omitempty"`
	Overview          OverviewSnapshot        `json:"overview"`
}

type ExportRequest struct {
	Mode              string   `json:"mode"` // encrypted | cockpit_json
	Platform          string   `json:"platform,omitempty"`
	AccountIDs        []string `json:"accountIds,omitempty"`
	Passphrase        string   `json:"passphrase,omitempty"`
	SavePath          string   `json:"savePath,omitempty"`
	StripPersonalMeta bool     `json:"stripPersonalMeta,omitempty"`
}

type ExportResult struct {
	Mode          string `json:"mode"`
	Format        string `json:"format"`
	AccountCount  int    `json:"accountCount"`
	Encrypted     bool   `json:"encrypted"`
	SavedPath     string `json:"savedPath,omitempty"`
	DecryptorPath string `json:"decryptorPath,omitempty"`
	Content       string `json:"content,omitempty"`
}

type AutoBackupEntry struct {
	FileName     string `json:"fileName"`
	FilePath     string `json:"filePath"`
	Format       string `json:"format"`
	Trigger      string `json:"trigger"`
	SizeBytes    int64  `json:"sizeBytes"`
	AccountCount int    `json:"accountCount"`
	CreatedAt    int64  `json:"createdAt"`
}
