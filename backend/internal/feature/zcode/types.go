package zcode

import (
	"encoding/json"
	"strings"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
)

const (
	PlatformID = "zcode"

	PartitionBigModel = "bigmodel"
	PartitionZai      = "zai"

	AuthModeOAuth  = "oauth"
	AuthModeAPIKey = "api_key"

	defaultZCodeBaseURL        = "https://zcode.z.ai"
	defaultZaiChatBaseURL      = "https://chat.z.ai"
	defaultZaiAPIBaseURL       = "https://api.z.ai"
	defaultBigModelBaseURL     = "https://bigmodel.cn"
	defaultBigModelOpenBaseURL = "https://open.bigmodel.cn"
	defaultZaiOAuthClientID    = "client_P8X5CMWmlaRO9gyO-KSqtg"
	defaultAppVersion          = "3.18.2"

	desktopOAuthRedirectURI = "https://zcode.z.ai/app/oauth/login?redirect=zcode%3A%2F%2Foauth%2Fcallback&app_version=3.18.2"
	oauthCallbackSchemeURL  = "zcode://oauth/callback"

	activeProviderKey        = "oauth:active_provider"
	zcodeJWTKey              = "zcodejwttoken"
	zaiAPIKeyProviderID      = "builtin:zai"
	bigModelAPIKeyProviderID = "builtin:bigmodel"
	zaiAPIAnthropicBaseURL   = "https://api.z.ai/api/anthropic"
	bigModelAnthropicBaseURL = "https://open.bigmodel.cn/api/anthropic"

	// 24x24 geometric Z-prism emblem for ZCode.
	zcodeBrandSVG = "M4.5 5.5H19.5V8.6L9.8 15.4H19.5V18.5H4.5V15.4L14.2 8.6H4.5V5.5Z"
)

type TeamPlan struct {
	OrganizationID string `json:"organizationId"`
	ProjectID      string `json:"projectId"`
}

type Payload struct {
	Provider    string    `json:"provider"`
	AuthMode    string    `json:"authMode"`
	Email       string    `json:"email,omitempty"`
	UserID      string    `json:"userId,omitempty"`
	DisplayName string    `json:"displayName,omitempty"`
	AvatarURL   string    `json:"avatarUrl,omitempty"`
	PlanType    string    `json:"planType,omitempty"`
	TeamPlan    *TeamPlan `json:"teamPlan,omitempty"`
	APIKeyHint  string    `json:"apiKeyHint,omitempty"`
	UserInfoRaw any       `json:"userInfoRaw,omitempty"`
	ExpiresAt   int64     `json:"expiresAt,omitempty"`
}

type QuotaItem struct {
	ID         string  `json:"id,omitempty"`
	Name       string  `json:"name"`
	Total      float64 `json:"total"`
	Used       float64 `json:"used"`
	Remaining  float64 `json:"remaining"`
	ResetAt    int64   `json:"resetAt,omitempty"`
	RemainingP int     `json:"remainingPercent"`
}

type Quota struct {
	Plan             string      `json:"plan,omitempty"`
	IsTeam           bool        `json:"isTeam,omitempty"`
	HasUsage         bool        `json:"hasUsage"`
	Total            float64     `json:"total"`
	Used             float64     `json:"used"`
	Remaining        float64     `json:"remaining"`
	RemainingPercent int         `json:"remainingPercent"`
	ResetAt          int64       `json:"resetAt,omitempty"`
	Items            []QuotaItem `json:"items,omitempty"`
	UpdatedAt        int64       `json:"updatedAt,omitempty"`
}

type Credentials struct {
	AccessToken   string `json:"accessToken,omitempty"`
	RefreshToken  string `json:"refreshToken,omitempty"`
	ZCodeJWTToken string `json:"zcodeJwtToken,omitempty"`
	APIKey        string `json:"apiKey,omitempty"`
}

type Settings struct {
	AutoSwitch spi.PercentAutoSwitchConfig `json:"autoSwitch"`
}

func DefaultSettingsVal() Settings {
	return Settings{
		AutoSwitch: spi.DefaultPercentAutoSwitchConfig(),
	}
}

func NormalizeSettingsVal(in Settings) Settings {
	if in.AutoSwitch.Threshold <= 0 || in.AutoSwitch.Threshold > 100 {
		in.AutoSwitch.Threshold = 15
	}
	switch strings.ToLower(strings.TrimSpace(in.AutoSwitch.ScopeMode)) {
	case "group", "selected":
		in.AutoSwitch.ScopeMode = strings.ToLower(strings.TrimSpace(in.AutoSwitch.ScopeMode))
	default:
		in.AutoSwitch.ScopeMode = "all"
	}
	return in
}

func NormalizeProvider(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case PartitionZai, "z.ai", "global", "en", "intl":
		return PartitionZai
	case PartitionBigModel, "zhipu", "cn", "zh", "zai_cn":
		return PartitionBigModel
	default:
		return PartitionBigModel
	}
}

func NormalizeAuthMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case AuthModeAPIKey, "apikey", "key":
		return AuthModeAPIKey
	default:
		return AuthModeOAuth
	}
}

func providerDisplayName(provider string) string {
	if NormalizeProvider(provider) == PartitionZai {
		return "Z.ai"
	}
	return "BigModel"
}

func maskAPIKeyHint(key string) string {
	key = strings.TrimSpace(key)
	if len(key) <= 4 {
		return "****"
	}
	return "..." + key[len(key)-4:]
}

func decodePayload(acc spi.StoredAccount) Payload {
	pl, _ := hostenv.UnmarshalJSON[Payload](acc.Payload)
	if pl.Provider == "" {
		pl.Provider = NormalizeProvider(acc.PartitionKey)
	} else {
		pl.Provider = NormalizeProvider(pl.Provider)
	}
	pl.AuthMode = NormalizeAuthMode(pl.AuthMode)
	return pl
}

func decodeQuota(acc spi.StoredAccount) *Quota {
	if len(acc.Quota) == 0 {
		return nil
	}
	q, ok := hostenv.UnmarshalJSON[Quota](acc.Quota)
	if !ok {
		return nil
	}
	return &q
}

func decodeSettings(raw json.RawMessage) Settings {
	cfg := DefaultSettingsVal()
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &cfg)
	}
	return NormalizeSettingsVal(cfg)
}

func derivePlanTier(pl Payload, q *Quota) (string, string) {
	if pl.AuthMode == AuthModeAPIKey {
		return "API_KEY", "API Key"
	}
	raw := strings.TrimSpace(pl.PlanType)
	if q != nil && strings.TrimSpace(q.Plan) != "" {
		raw = strings.TrimSpace(q.Plan)
	}
	if pl.TeamPlan != nil {
		if raw == "" {
			return "TEAM", "Team"
		}
		return "TEAM", raw
	}
	up := strings.ToUpper(raw)
	switch {
	case strings.Contains(up, "ENTERPRISE"):
		return "ENTERPRISE", raw
	case strings.Contains(up, "TEAM"):
		return "TEAM", raw
	case strings.Contains(up, "MAX"):
		return "MAX", raw
	case strings.Contains(up, "PRO"):
		return "PRO", raw
	case strings.Contains(up, "START") || strings.Contains(up, "LITE"):
		return "START", raw
	case raw != "":
		return up, raw
	default:
		return "FREE", "Free"
	}
}
