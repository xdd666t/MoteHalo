package infra

import (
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
