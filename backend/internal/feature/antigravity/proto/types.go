package proto

import (
	"strings"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/ai/usage"
)

const (
	PlatformID                 = "antigravity"
	MinSmartRefreshCooldownSec = 180
	FallbackFileName           = "jetski-standalone-oauth-token"
	CLISessionFileName         = "antigravity-oauth-token"
	DesktopForceEnv            = "AGY_CLI_FORCE_FILE_TOKEN_STORAGE"
	CLIForceProfileEnv         = "AGY_FORCE_PROFILE_TOKEN"
	AICodeScopeMarker          = "https://www.googleapis.com/auth/aicode"
)

type SystemCredentialPayload struct {
	Token struct {
		AccessToken  string `json:"access_token"`
		TokenType    string `json:"token_type"`
		RefreshToken string `json:"refresh_token"`
		Expiry       string `json:"expiry"`
	} `json:"token"`
	AuthMethod string `json:"auth_method"`
	IDToken    string `json:"id_token,omitempty"`
}

type Payload struct {
	ProjectID      string `json:"projectId,omitempty"`
	IsGCPTos       bool   `json:"isGcpTos,omitempty"`
	TokenExpirySec int64  `json:"tokenExpirySec,omitempty"`
	OAuthScope     string `json:"oauthScope,omitempty"`
	PendingOAuth   bool   `json:"pendingOAuth,omitempty"`
	QuotaErrorCode int    `json:"quotaErrorCode,omitempty"`
	ErrorReason    string `json:"errorReason,omitempty"`
	ValidationURL  string `json:"validationUrl,omitempty"`
	AgyError       string `json:"agyError,omitempty"`
}

type Credentials struct {
	AccessToken  string `json:"accessToken,omitempty"`
	RefreshToken string `json:"refreshToken,omitempty"`
	IDToken      string `json:"idToken,omitempty"`
}

type QuotaBucket struct {
	Key               string                   `json:"key"`
	Group             string                   `json:"group"`
	Period            string                   `json:"period"` // 5h | weekly
	Label             string                   `json:"label"`
	Percentage        int                      `json:"percentage"`
	RemainingFraction *float64                 `json:"remainingFraction,omitempty"`
	RemotePercentage  *int                     `json:"remotePercentage,omitempty"`
	RemoteFraction    *float64                 `json:"remoteFraction,omitempty"`
	ResetAt           int64                    `json:"resetAt,omitempty"`
	ResetRaw          string                   `json:"resetRaw,omitempty"`
	Exhausted         bool                     `json:"exhausted,omitempty"`
	Live              *spi.LiveQuotaWindowMeta `json:"live,omitempty"`
}

type ModelQuota struct {
	Name        string `json:"name"`
	DisplayName string `json:"displayName"`
	Percentage  int    `json:"percentage"`
	ResetAt     int64  `json:"resetAt,omitempty"`
	ResetRaw    string `json:"resetRaw,omitempty"`
}

type Credit struct {
	CreditType string `json:"creditType"`
	Amount     string `json:"amount"`
	MinUsage   string `json:"minUsage,omitempty"`
}

type Quota struct {
	SubscriptionTier string        `json:"subscriptionTier,omitempty"`
	TierID           string        `json:"tierId,omitempty"`
	ProjectID        string        `json:"projectId,omitempty"`
	IsGCPTos         bool          `json:"isGcpTos,omitempty"`
	IsForbidden      bool          `json:"isForbidden,omitempty"`
	Stale            bool          `json:"stale,omitempty"`
	Buckets          []QuotaBucket `json:"buckets,omitempty"`
	Models           []ModelQuota  `json:"models,omitempty"`
	Credits          []Credit      `json:"credits,omitempty"`
	UpdatedAt        int64         `json:"updatedAt"`
}

type SmartRefreshSettings struct {
	Enabled                bool    `json:"enabled"`
	Profile                string  `json:"profile"` // balanced | sensitive | conservative | custom
	MinCooldownSeconds     int     `json:"minCooldownSeconds"`
	MaxHourlyRefreshes     int     `json:"maxHourlyRefreshes"`
	UltraLite5hDropPct     float64 `json:"ultraLite5hDropPct"`
	UltraLiteWeeklyDropPct float64 `json:"ultraLiteWeeklyDropPct"`
	Ultra5hDropPct         float64 `json:"ultra5hDropPct"`
	UltraWeeklyDropPct     float64 `json:"ultraWeeklyDropPct"`
	Pro5hDropPct           float64 `json:"pro5hDropPct"`
	ProWeeklyDropPct       float64 `json:"proWeeklyDropPct"`
	Free5hDropPct          float64 `json:"free5hDropPct"`
	FreeWeeklyDropPct      float64 `json:"freeWeeklyDropPct"`
	LowQuotaAccelerate     bool    `json:"lowQuotaAccelerate"`
}

type Settings struct {
	SmartRefresh          SmartRefreshSettings `json:"smartRefresh"`
	BackgroundPoolRefresh bool                 `json:"backgroundPoolRefresh"`
	SyncIDE               bool                 `json:"syncIde"`
	SyncCLI               bool                 `json:"syncCli"`
}

type AgyCLIInstallStatus struct {
	Supported          bool   `json:"supported"`
	MinimumVersion     string `json:"minimumVersion"`
	Ready              bool   `json:"ready"`
	State              string `json:"state"`
	ResolvedPath       string `json:"resolvedPath,omitempty"`
	ConfiguredPath     string `json:"configuredPath,omitempty"`
	UsesConfiguredPath bool   `json:"usesConfiguredPath"`
	DefaultInstallPath string `json:"defaultInstallPath,omitempty"`
	InstallCommand     string `json:"installCommand"`
	GuideURL           string `json:"guideUrl"`
	InstalledVersion   string `json:"installedVersion,omitempty"`
	TargetVersion      string `json:"targetVersion,omitempty"`
	JobID              string `json:"jobId,omitempty"`
	Phase              string `json:"phase"`
	ReceivedBytes      int64  `json:"receivedBytes"`
	TotalBytes         int64  `json:"totalBytes,omitempty"`
	Error              string `json:"error,omitempty"`
	ErrorDetail        string `json:"errorDetail,omitempty"`
}

func NormalizeSubscriptionTier(raw string) string {
	u := strings.ToUpper(strings.TrimSpace(raw))
	switch {
	case u == "" || u == "UNKNOWN":
		return ""
	case strings.Contains(u, "ULTRA") && (strings.Contains(u, "LITE") || strings.Contains(u, "5X")):
		return "ULTRA LITE"
	case strings.Contains(u, "ULTRA"):
		return "ULTRA"
	case strings.Contains(u, "PRO"):
		return "PRO"
	case strings.Contains(u, "FREE") || strings.Contains(u, "LEGACY") || strings.Contains(u, "STANDARD"):
		return "FREE"
	default:
		return u
	}
}

func PresetSmartRefreshSettings(profile string) SmartRefreshSettings {
	switch strings.ToLower(strings.TrimSpace(profile)) {
	case "sensitive":
		return SmartRefreshSettings{
			Enabled: true, Profile: "sensitive", MinCooldownSeconds: 180, MaxHourlyRefreshes: 10,
			UltraLite5hDropPct: 10, UltraLiteWeeklyDropPct: 3, Ultra5hDropPct: 6, UltraWeeklyDropPct: 2,
			Pro5hDropPct: 15, ProWeeklyDropPct: 5, Free5hDropPct: 20, FreeWeeklyDropPct: 8, LowQuotaAccelerate: true,
		}
	case "conservative":
		return SmartRefreshSettings{
			Enabled: true, Profile: "conservative", MinCooldownSeconds: 600, MaxHourlyRefreshes: 4,
			UltraLite5hDropPct: 25, UltraLiteWeeklyDropPct: 8, Ultra5hDropPct: 15, UltraWeeklyDropPct: 5,
			Pro5hDropPct: 30, ProWeeklyDropPct: 12, Free5hDropPct: 35, FreeWeeklyDropPct: 15, LowQuotaAccelerate: false,
		}
	default:
		return SmartRefreshSettings{
			Enabled: true, Profile: "balanced", MinCooldownSeconds: 300, MaxHourlyRefreshes: 6,
			UltraLite5hDropPct: 15, UltraLiteWeeklyDropPct: 5, Ultra5hDropPct: 10, UltraWeeklyDropPct: 3,
			Pro5hDropPct: 20, ProWeeklyDropPct: 8, Free5hDropPct: 25, FreeWeeklyDropPct: 10, LowQuotaAccelerate: true,
		}
	}
}

func TierSmartRefreshThresholds(cfg SmartRefreshSettings, tier string) (float64, float64) {
	switch NormalizeSubscriptionTier(tier) {
	case "ULTRA LITE":
		return cfg.UltraLite5hDropPct, cfg.UltraLiteWeeklyDropPct
	case "ULTRA":
		return cfg.Ultra5hDropPct, cfg.UltraWeeklyDropPct
	case "PRO":
		return cfg.Pro5hDropPct, cfg.ProWeeklyDropPct
	default:
		return cfg.Free5hDropPct, cfg.FreeWeeklyDropPct
	}
}

func DefaultSettings() Settings {
	sr := PresetSmartRefreshSettings("conservative")
	sr.Enabled = false
	return Settings{
		SmartRefresh: sr, BackgroundPoolRefresh: false, SyncIDE: true, SyncCLI: true,
	}
}

func NormalizeSettings(in Settings) Settings {
	sr := &in.SmartRefresh
	prof := strings.ToLower(strings.TrimSpace(sr.Profile))
	if prof != "balanced" && prof != "sensitive" && prof != "conservative" && prof != "custom" {
		prof = "conservative"
	}
	sr.Profile = prof
	if prof != "custom" {
		enabled := sr.Enabled
		*sr = PresetSmartRefreshSettings(prof)
		sr.Enabled = enabled
		return in
	}
	sr.MinCooldownSeconds = min(3600, max(MinSmartRefreshCooldownSec, sr.MinCooldownSeconds))
	if sr.MaxHourlyRefreshes < 1 {
		sr.MaxHourlyRefreshes = 6
	} else if sr.MaxHourlyRefreshes > 20 {
		sr.MaxHourlyRefreshes = 20
	}
	clampPct := func(v *float64, fallback, minV, maxV float64) {
		if *v <= 0 {
			*v = fallback
		}
		*v = usage.ClampFloat(*v, minV, maxV)
	}
	clampPct(&sr.UltraLite5hDropPct, 15, 1, 60)
	clampPct(&sr.UltraLiteWeeklyDropPct, 5, 0.5, 30)
	clampPct(&sr.Ultra5hDropPct, 10, 1, 60)
	clampPct(&sr.UltraWeeklyDropPct, 3, 0.5, 30)
	clampPct(&sr.Pro5hDropPct, 20, 2, 60)
	clampPct(&sr.ProWeeklyDropPct, 8, 1, 40)
	clampPct(&sr.Free5hDropPct, 25, 3, 80)
	clampPct(&sr.FreeWeeklyDropPct, 10, 1, 50)
	return in
}

func BucketFraction(b QuotaBucket) float64 {
	if b.RemainingFraction != nil {
		return usage.ClampFloat(*b.RemainingFraction, 0, 1)
	}
	return float64(hostenv.ClampQuotaInt(b.Percentage)) / 100.0
}

func BucketPoolKey(group, key string) string {
	c := strings.ToLower(group + " " + key)
	if strings.Contains(c, "claude") || strings.Contains(c, "gpt") || strings.Contains(c, "3p") {
		return "claude"
	}
	if strings.Contains(c, "gemini") || strings.Contains(c, "carbon") {
		return "gemini"
	}
	return ""
}

func EventPoolKey(model string) string {
	l := strings.ToLower(strings.TrimSpace(model))
	if strings.Contains(l, "claude") || strings.Contains(l, "gpt") {
		return "claude"
	}
	if strings.Contains(l, "gemini") || strings.Contains(l, "orchestrator") {
		return "gemini"
	}
	return ""
}

func DecodePayload(acc spi.StoredAccount) Payload {
	pl, _ := hostenv.UnmarshalJSON[Payload](acc.Payload)
	return pl
}

func DecodeQuota(acc spi.StoredAccount) *Quota {
	q, ok := hostenv.UnmarshalJSON[Quota](acc.Quota)
	if !ok {
		return nil
	}
	return &q
}
