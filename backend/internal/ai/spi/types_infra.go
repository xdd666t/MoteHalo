package spi

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

const (
	ProxyModeAccount = "account"
	ProxyModeInherit = "inherit"
	ProxyModeDirect  = "direct"
	ProxyModeProfile = "profile"
	ProxyModeCustom  = "custom"

	FingerprintModeAutoIsolated  = "auto_isolated"
	FingerprintModeBoundProfile  = "bound_profile"
	FingerprintModeSystemDefault = "system_default"

	ExtensionsModeShared   = "shared"
	ExtensionsModeIsolated = "isolated"

	BundleSchemaV2 = "mote.ai.bundle.v2"
)

// ProxyProbeResult 记录代理节点连通性、延迟与出口国家地区实测结果。
type ProxyProbeResult struct {
	Reachable      bool   `json:"reachable"`
	LatencyMs      int64  `json:"latencyMs"`
	ExitIP         string `json:"exitIp,omitempty"`
	CountryCode    string `json:"countryCode,omitempty"`
	CountryName    string `json:"countryName,omitempty"`
	Region         string `json:"region,omitempty"`
	City           string `json:"city,omitempty"`
	ISP            string `json:"isp,omitempty"`
	CountryMatched bool   `json:"countryMatched"`
	Error          string `json:"error,omitempty"`
	CheckedAt      int64  `json:"checkedAt"`
}

// StoredProxyProfile 为持久化代理节点档案（密码经 Vault 密文落库）。
type StoredProxyProfile struct {
	ID              string            `json:"id"`
	Name            string            `json:"name"`
	Scheme          string            `json:"scheme"`
	Host            string            `json:"host"`
	Port            int               `json:"port"`
	Username        string            `json:"username,omitempty"`
	PasswordSealed  string            `json:"passwordSealed,omitempty"`
	ExpectedCountry string            `json:"expectedCountry,omitempty"`
	BypassList      string            `json:"bypassList,omitempty"`
	Notes           string            `json:"notes,omitempty"`
	LastProbe       *ProxyProbeResult `json:"lastProbe,omitempty"`
	CreatedAt       int64             `json:"createdAt"`
	UpdatedAt       int64             `json:"updatedAt"`
}

// ProxyProfileView 为返回前端的零明文密码代理节点视图。
type ProxyProfileView struct {
	ID              string            `json:"id"`
	Name            string            `json:"name"`
	Scheme          string            `json:"scheme"`
	Host            string            `json:"host"`
	Port            int               `json:"port"`
	Username        string            `json:"username,omitempty"`
	HasPassword     bool              `json:"hasPassword"`
	DisplayEndpoint string            `json:"displayEndpoint"`
	ExpectedCountry string            `json:"expectedCountry,omitempty"`
	BypassList      string            `json:"bypassList,omitempty"`
	Notes           string            `json:"notes,omitempty"`
	LastProbe       *ProxyProbeResult `json:"lastProbe,omitempty"`
	CreatedAt       int64             `json:"createdAt"`
	UpdatedAt       int64             `json:"updatedAt"`
}

func (s StoredProxyProfile) ToView() ProxyProfileView {
	var probeCopy *ProxyProbeResult
	if s.LastProbe != nil {
		cp := *s.LastProbe
		probeCopy = &cp
	}
	hasPwd := strings.TrimSpace(s.PasswordSealed) != ""
	return ProxyProfileView{
		ID:              s.ID,
		Name:            s.Name,
		Scheme:          s.Scheme,
		Host:            s.Host,
		Port:            s.Port,
		Username:        s.Username,
		HasPassword:     hasPwd,
		DisplayEndpoint: FormatRedactedProxyEndpoint(s.Scheme, s.Host, s.Port, s.Username, hasPwd),
		ExpectedCountry: strings.ToUpper(strings.TrimSpace(s.ExpectedCountry)),
		BypassList:      s.BypassList,
		Notes:           s.Notes,
		LastProbe:       probeCopy,
		CreatedAt:       s.CreatedAt,
		UpdatedAt:       s.UpdatedAt,
	}
}

type ProxyProfileInput struct {
	ID              string `json:"id,omitempty"`
	Name            string `json:"name"`
	RawURL          string `json:"rawUrl,omitempty"`
	Scheme          string `json:"scheme,omitempty"`
	Host            string `json:"host,omitempty"`
	Port            int    `json:"port,omitempty"`
	Username        string `json:"username,omitempty"`
	Password        string `json:"password,omitempty"`
	ClearPassword   bool   `json:"clearPassword,omitempty"`
	ExpectedCountry string `json:"expectedCountry,omitempty"`
	BypassList      string `json:"bypassList,omitempty"`
	Notes           string `json:"notes,omitempty"`
}

type ProxyBindingConfig struct {
	Mode              string `json:"mode,omitempty"`
	ProfileID         string `json:"profileId,omitempty"`
	CustomURL         string `json:"customUrl,omitempty"`
	CustomAuthSealed  string `json:"customAuthSealed,omitempty"`
	CustomURLRedacted string `json:"customUrlRedacted,omitempty"`
	ExpectedCountry   string `json:"expectedCountry,omitempty"`
	BypassList        string `json:"bypassList,omitempty"`
	FailClosed        bool   `json:"failClosed,omitempty"`
	StrictDNSGuard    bool   `json:"strictDnsGuard,omitempty"`
	WebRTCLeakGuard   *bool  `json:"webrtcLeakGuard,omitempty"`
}

func (c ProxyBindingConfig) PublicCopy() ProxyBindingConfig {
	cp := c
	cp.CustomAuthSealed = ""
	if cp.CustomURLRedacted != "" {
		cp.CustomURL = cp.CustomURLRedacted
	} else if cp.CustomURL != "" {
		cp.CustomURL = RedactRawProxyURL(cp.CustomURL)
		cp.CustomURLRedacted = cp.CustomURL
	}
	return cp
}

func (c ProxyBindingConfig) WebRTCGuardEnabled() bool {
	if c.WebRTCLeakGuard == nil {
		return true
	}
	return *c.WebRTCLeakGuard
}

type ResolvedProxySpec struct {
	Mode            string
	ProfileID       string
	Label           string
	Scheme          string
	Host            string
	Port            int
	Username        string
	Password        string
	ExpectedCountry string
	BypassList      string
	FailClosed      bool
	StrictDNSGuard  bool
	WebRTCLeakGuard bool
}

func (p ResolvedProxySpec) HasAuth() bool {
	return p.Username != "" || p.Password != ""
}

func (p ResolvedProxySpec) NeedsLocalBridge() bool {
	if p.Mode != ProxyModeCustom || p.Host == "" || p.Port <= 0 {
		return false
	}
	return p.HasAuth() || strings.HasPrefix(p.Scheme, "socks5")
}

func (p ResolvedProxySpec) RawURL() string {
	if p.Mode != ProxyModeCustom || p.Host == "" || p.Port <= 0 {
		return ""
	}
	u := &url.URL{
		Scheme: p.Scheme,
		Host:   fmt.Sprintf("%s:%d", FormatHostForURL(p.Host), p.Port),
	}
	if p.Username != "" || p.Password != "" {
		u.User = url.UserPassword(p.Username, p.Password)
	}
	return u.String()
}

func (p ResolvedProxySpec) RedactedEndpoint() string {
	if p.Mode == ProxyModeDirect {
		return "direct"
	}
	if p.Mode != ProxyModeCustom || p.Host == "" || p.Port <= 0 {
		return "inherit"
	}
	return FormatRedactedProxyEndpoint(p.Scheme, p.Host, p.Port, p.Username, p.Password != "")
}

type DeviceFingerprintProfile struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Source           string `json:"source"` // generated | captured_host | manual
	PlatformHint     string `json:"platformHint,omitempty"`
	MachineID        string `json:"machineId"`
	MacMachineID     string `json:"macMachineId"`
	DevDeviceID      string `json:"devDeviceId"`
	SqmID            string `json:"sqmId"`
	ServiceMachineID string `json:"serviceMachineId"`
	CLIMachineID     string `json:"cliMachineId"`
	Notes            string `json:"notes,omitempty"`
	CreatedAt        int64  `json:"createdAt"`
	UpdatedAt        int64  `json:"updatedAt"`
}

type FingerprintProfileInput struct {
	ID               string `json:"id,omitempty"`
	Name             string `json:"name"`
	PlatformHint     string `json:"platformHint,omitempty"`
	MachineID        string `json:"machineId,omitempty"`
	MacMachineID     string `json:"macMachineId,omitempty"`
	DevDeviceID      string `json:"devDeviceId,omitempty"`
	SqmID            string `json:"sqmId,omitempty"`
	ServiceMachineID string `json:"serviceMachineId,omitempty"`
	CLIMachineID     string `json:"cliMachineId,omitempty"`
	Notes            string `json:"notes,omitempty"`
}

type ManagedInstance struct {
	ID                  string                    `json:"id"`
	Platform            string                    `json:"platform"`
	Name                string                    `json:"name"`
	IsDefault           bool                      `json:"isDefault,omitempty"`
	ProfileDir          string                    `json:"profileDir"`
	BindAccountID       string                    `json:"bindAccountId,omitempty"`
	LaunchMode          string                    `json:"launchMode"`
	TargetVariant       string                    `json:"targetVariant,omitempty"`
	ExtensionsMode      string                    `json:"extensionsMode,omitempty"`
	SyncEditorPrefs     bool                      `json:"syncEditorPrefs,omitempty"`
	WorkDir             string                    `json:"workDir,omitempty"`
	ExtraArgs           string                    `json:"extraArgs,omitempty"`
	FingerprintMode     string                    `json:"fingerprintMode,omitempty"`
	FingerprintID       string                    `json:"fingerprintId,omitempty"`
	InlineFingerprint   *DeviceFingerprintProfile `json:"inlineFingerprint,omitempty"`
	DisableTelemetry    bool                      `json:"disableTelemetry,omitempty"`
	Proxy               ProxyBindingConfig        `json:"proxy,omitempty"`
	ProfilePrepared     bool                      `json:"-"`
	LaunchIdentity      string                    `json:"-"`
	LastPID             uint32                    `json:"lastPid,omitempty"`
	Running             bool                      `json:"running"`
	CreatedAt           int64                     `json:"createdAt"`
	LastLaunchedAt      int64                     `json:"lastLaunchedAt,omitempty"`
	LastExitIP          string                    `json:"lastExitIp,omitempty"`
	LastExitCountry     string                    `json:"lastExitCountry,omitempty"`
	EffectiveProxyLabel string                    `json:"effectiveProxyLabel,omitempty"`
	ActiveBridgeAddr    string                    `json:"activeBridgeAddr,omitempty"`
	LocalStateReady     bool                      `json:"localStateReady,omitempty"`
	FingerprintLabel    string                    `json:"fingerprintLabel,omitempty"`
	FingerprintShort    string                    `json:"fingerprintShort,omitempty"`
	IsolationWarnings   []string                  `json:"isolationWarnings,omitempty"`
}

type ManagedInstanceInput struct {
	ID               string              `json:"id,omitempty"`
	Platform         string              `json:"platform"`
	Name             string              `json:"name"`
	BindAccountID    string              `json:"bindAccountId,omitempty"`
	LaunchMode       string              `json:"launchMode,omitempty"`
	TargetVariant    string              `json:"targetVariant,omitempty"`
	ExtensionsMode   string              `json:"extensionsMode,omitempty"`
	SyncEditorPrefs  *bool               `json:"syncEditorPrefs,omitempty"`
	WorkDir          string              `json:"workDir,omitempty"`
	ExtraArgs        string              `json:"extraArgs,omitempty"`
	FingerprintMode  string              `json:"fingerprintMode,omitempty"`
	FingerprintID    string              `json:"fingerprintId,omitempty"`
	DisableTelemetry *bool               `json:"disableTelemetry,omitempty"`
	Proxy            *ProxyBindingConfig `json:"proxy,omitempty"`
}

type InstancePreflightCheck struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Status  string `json:"status"` // pass | warn | block
	Message string `json:"message"`
	Detail  string `json:"detail,omitempty"`
}

type InstancePreflightReport struct {
	InstanceID          string                   `json:"instanceId"`
	CanStart            bool                     `json:"canStart"`
	BlockingError       string                   `json:"blockingError,omitempty"`
	EffectiveProxyLabel string                   `json:"effectiveProxyLabel,omitempty"`
	ProxyProbe          *ProxyProbeResult        `json:"proxyProbe,omitempty"`
	Checks              []InstancePreflightCheck `json:"checks"`
	CheckedAt           int64                    `json:"checkedAt"`
}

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

// InstanceLaunchSpec 描述平台准备完毕后的受管子进程启动规格。
type InstanceLaunchSpec struct {
	ExePath              string
	Args                 []string
	ExtraEnv             []string
	RemoveEnv            []string
	WorkDir              string
	ImageNames           []string
	CmdlineMatchSubstr   string
	UseTerminal          bool
	FingerprintTargetDir string
	SkipEditorPrefSync   bool
}

// --- 导入导出与 WebDAV 同步（全新 mote.ai.bundle.v2 零平台分支结构）---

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
	Status            string          `json:"status,omitempty"`
	RequiresReauth    bool            `json:"requiresReauth,omitempty"`
	Credentials       json.RawMessage `json:"credentials,omitempty"` // 导出解密态或 WebDAV 传输态，绝不进前端公开快照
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

// --- 代理 URL 格式化工具 ---

func FormatHostForURL(host string) string {
	h := strings.TrimSpace(host)
	if strings.Contains(h, ":") && !strings.HasPrefix(h, "[") {
		return "[" + h + "]"
	}
	return h
}

func FormatRedactedProxyEndpoint(scheme, host string, port int, username string, hasPassword bool) string {
	if host == "" || port <= 0 {
		return ""
	}
	sc := strings.ToLower(strings.TrimSpace(scheme))
	if sc == "" {
		sc = "http"
	}
	authPart := ""
	if username != "" && hasPassword {
		authPart = username + ":***@"
	} else if username != "" {
		authPart = username + "@"
	} else if hasPassword {
		authPart = "***@"
	}
	return fmt.Sprintf("%s://%s%s:%d", sc, authPart, FormatHostForURL(host), port)
}

func RedactRawProxyURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" || u.User == nil {
		return trimmed
	}
	user := u.User.Username()
	_, hasPwd := u.User.Password()
	return FormatRedactedProxyEndpoint(u.Scheme, u.Hostname(), ParsePortInt(u.Port(), u.Scheme), user, hasPwd)
}

func ParsePortInt(portStr, scheme string) int {
	if p, err := strconv.Atoi(strings.TrimSpace(portStr)); err == nil && p >= 1 && p <= 65535 {
		return p
	}
	switch strings.ToLower(strings.TrimSpace(scheme)) {
	case "https":
		return 443
	case "socks5", "socks5h":
		return 1080
	default:
		return 8080
	}
}
