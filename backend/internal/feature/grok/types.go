package grok

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/i18n"
)

const (
	PlatformID = "grok"

	defaultOIDCIssuer        = "https://auth.x.ai"
	defaultOIDCClientID      = "b1a00492-073a-47ea-816f-4c329264a828"
	defaultOIDCScope         = "openid profile email offline_access grok-cli:access api:access conversations:read conversations:write workspaces:read workspaces:write"
	defaultAuthRegistryKey   = "https://auth.x.ai::b1a00492-073a-47ea-816f-4c329264a828"
	defaultTokenEndpoint     = "https://auth.x.ai/oauth2/token"
	defaultBillingBaseURL    = "https://cli-chat-proxy.grok.com"
	defaultGrokWebBaseURL    = "https://grok.com"
	defaultGrokClientVersion = "1.0.52"

	AuthModeOAuth  = "oauth"
	AuthModeAPIKey = "api_key"

	// 24x24 Grok / xAI slash-orbit emblem.
	grokBrandSVG = "M12 2.5C6.8 2.5 2.5 6.8 2.5 12C2.5 17.2 6.8 21.5 12 21.5C17.2 21.5 21.5 17.2 21.5 12C21.5 10.6 21.2 9.3 20.6 8.1L18.4 10.3C18.6 10.8 18.8 11.4 18.8 12C18.8 15.8 15.8 18.8 12 18.8C8.2 18.8 5.2 15.8 5.2 12C5.2 8.2 8.2 5.2 12 5.2C13.7 5.2 15.2 5.8 16.4 6.8L18.3 4.9C16.6 3.4 14.4 2.5 12 2.5ZM18.9 3.6L9.1 13.4L10.8 15.1L20.6 5.3L18.9 3.6Z"
)

type Payload struct {
	Email                     string `json:"email,omitempty"`
	AuthMode                  string `json:"authMode,omitempty"` // oauth | api_key
	FirstName                 string `json:"firstName,omitempty"`
	LastName                  string `json:"lastName,omitempty"`
	UserID                    string `json:"userId,omitempty"`
	PrincipalID               string `json:"principalId,omitempty"`
	PrincipalType             string `json:"principalType,omitempty"`
	TeamID                    string `json:"teamId,omitempty"`
	OIDCIssuer                string `json:"oidcIssuer,omitempty"`
	OIDCClientID              string `json:"oidcClientId,omitempty"`
	TokenEndpoint             string `json:"tokenEndpoint,omitempty"`
	ExpiresAt                 int64  `json:"expiresAt,omitempty"` // unix seconds
	APIBaseURL                string `json:"apiBaseUrl,omitempty"`
	APIModel                  string `json:"apiModel,omitempty"`
	PlanType                  string `json:"planType,omitempty"`
	HasGrokCodeAccess         *bool  `json:"hasGrokCodeAccess,omitempty"`
	CodingDataRetentionOptOut *bool  `json:"codingDataRetentionOptOut,omitempty"`
}

type Credentials struct {
	AccessToken  string `json:"accessToken,omitempty"`
	RefreshToken string `json:"refreshToken,omitempty"`
	IDToken      string `json:"idToken,omitempty"`
	TokenType    string `json:"tokenType,omitempty"`
	APIKey       string `json:"apiKey,omitempty"`
}

type ProductUsage struct {
	Product      string   `json:"product"`
	UsagePercent *float64 `json:"usagePercent,omitempty"`
	Used         *float64 `json:"used,omitempty"`
	Total        *float64 `json:"total,omitempty"`
	Remaining    *float64 `json:"remaining,omitempty"`
}

type Quota struct {
	Plan                 string         `json:"plan"`
	SubscriptionStatus   string         `json:"subscriptionStatus,omitempty"`
	IsUnifiedBillingUser *bool          `json:"isUnifiedBillingUser,omitempty"`
	OnDemandEnabled      *bool          `json:"onDemandEnabled,omitempty"`
	PeriodType           string         `json:"periodType,omitempty"`
	PeriodStartMs        int64          `json:"periodStartMs,omitempty"`
	PeriodEndMs          int64          `json:"periodEndMs,omitempty"`
	UsedPercent          *float64       `json:"usedPercent,omitempty"`
	RemainingPercent     int            `json:"remainingPercent"`
	WeeklyUsed           *float64       `json:"weeklyUsed,omitempty"`
	WeeklyTotal          *float64       `json:"weeklyTotal,omitempty"`
	OnDemandUsedCents    *float64       `json:"onDemandUsedCents,omitempty"`
	OnDemandCapCents     *float64       `json:"onDemandCapCents,omitempty"`
	PrepaidBalanceCents  *float64       `json:"prepaidBalanceCents,omitempty"`
	FrequentUsage        *float64       `json:"frequentUsage,omitempty"`
	FrequentLimit        *float64       `json:"frequentLimit,omitempty"`
	OccasionalUsage      *float64       `json:"occasionalUsage,omitempty"`
	OccasionalLimit      *float64       `json:"occasionalLimit,omitempty"`
	Products             []ProductUsage `json:"products,omitempty"`
	HasUsage             bool           `json:"hasUsage"`
	UpdatedAt            int64          `json:"updatedAt"`
}

type Settings struct {
	AutoSwitch           spi.PercentAutoSwitchConfig `json:"autoSwitch"`
	SyncOpenCodeOnSwitch bool                        `json:"syncOpenCodeOnSwitch"`
}

func DefaultSettings() Settings {
	return Settings{AutoSwitch: spi.DefaultPercentAutoSwitchConfig()}
}

func NormalizeSettings(in Settings) Settings {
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

func (p *Plugin) Descriptor() spi.PlatformDescriptor {
	return spi.PlatformDescriptor{
		ID: PlatformID, CredentialsOnly: true,
		DisplayName:            "Grok CLI",
		ShortName:              "Grok",
		MicroCode:              "GK",
		BrandColorLight:        "#18181B",
		BrandColorDark:         "#F4F4F5",
		BrandSoftBg:            "rgba(113, 113, 122, 0.14)",
		GlyphKind:              "grok",
		GlyphLayers:            []contract.GlyphLayerSpec{{Path: grokBrandSVG, Opacity: 1.0}},
		GlyphScale:             2.1,
		Subtitle:               i18n.T("grok.manifestDescription"),
		Order:                  95,
		DefaultPinned:          false,
		SupportsOAuth:          true,
		SupportsMulti:          true,
		SupportsTokenKeepalive: true,
		PathKeys:               []spi.PathKeySpec{{Key: PlatformID, Label: i18n.T("grok.cliPathLabel")}},
	}
}

func (p *Plugin) DefaultPlatformSettings() json.RawMessage {
	return hostenv.MustMarshalJSON(DefaultSettings())
}

func (p *Plugin) NormalizePlatformSettings(raw json.RawMessage) json.RawMessage {
	cfg := DefaultSettings()
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &cfg)
	}
	return hostenv.MustMarshalJSON(NormalizeSettings(cfg))
}

func (p *Plugin) loadSettings(ctx context.Context) Settings {
	cfg := DefaultSettings()
	if p.svc.Store != nil {
		if raw := p.svc.Store.GetPlatformSettings(ctx); len(raw) > 0 {
			_ = json.Unmarshal(raw, &cfg)
		}
	}
	return NormalizeSettings(cfg)
}

func decodePayload(acc spi.StoredAccount) Payload {
	pl, _ := hostenv.UnmarshalJSON[Payload](acc.Payload)
	if pl.AuthMode == "" {
		pl.AuthMode = AuthModeOAuth
	}
	return pl
}

func decodeQuota(acc spi.StoredAccount) *Quota {
	q, ok := hostenv.UnmarshalJSON[Quota](acc.Quota)
	if !ok {
		return nil
	}
	return &q
}

func normalizeGrokPlan(raw string, authMode string) string {
	if authMode == AuthModeAPIKey {
		return "API_KEY"
	}
	low := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case strings.Contains(low, "heavy"):
		return "HEAVY"
	case strings.Contains(low, "supergrok") || strings.Contains(low, "super_grok"):
		return "SUPERGROK"
	case strings.Contains(low, "enterprise"):
		return "ENTERPRISE"
	case strings.Contains(low, "team") || strings.Contains(low, "business"):
		return "TEAM"
	case strings.Contains(low, "pro"):
		return "PRO"
	case strings.Contains(low, "plus"):
		return "PLUS"
	case low == "" || strings.Contains(low, "free") || strings.Contains(low, "basic"):
		return "FREE"
	default:
		clean := strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(raw)), "SUBSCRIPTION_TIER_")
		return spi.NonEmptyOr(clean, "FREE")
	}
}

func (p *Plugin) ProjectAccount(acc spi.StoredAccount, nowMs int64) spi.AccountProjection {
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	pl := decodePayload(acc)
	q := decodeQuota(acc)
	title := spi.NonEmptyOr(acc.DisplayName, spi.NonEmptyOr(pl.Email, acc.Identity))
	subtitle := pl.Email
	if pl.AuthMode == AuthModeAPIKey {
		if pl.APIModel != "" {
			subtitle = pl.APIModel
		} else {
			subtitle = "xAI API Key"
		}
	} else if subtitle == title {
		subtitle = ""
	}
	planRaw := pl.PlanType
	if q != nil && q.Plan != "" {
		planRaw = q.Plan
	}
	plan := normalizeGrokPlan(planRaw, pl.AuthMode)

	proj := spi.AccountProjection{
		ID:              acc.ID,
		Platform:        PlatformID,
		Title:           title,
		Subtitle:        subtitle,
		PlanLabel:       plan,
		TierKey:         spi.NormalizeTierKey(plan),
		Health:          "healthy",
		Score:           50,
		PrimaryMetric:   "--",
		CanRefresh:      pl.AuthMode != AuthModeAPIKey,
		CanSwitch:       !acc.RequiresReauth && acc.Status != "banned",
		EligibleForAuto: pl.AuthMode != AuthModeAPIKey && !acc.RequiresReauth && acc.Status != "disabled" && acc.Status != "banned",
		SearchHaystack: strings.ToLower(strings.Join([]string{
			acc.Identity, acc.DisplayName, pl.Email, pl.APIModel, pl.APIBaseURL, plan, pl.AuthMode, acc.Notes, strings.Join(acc.Tags, " "),
		}, " ")),
	}
	if pl.AuthMode == AuthModeAPIKey {
		proj.PrimaryMetric = "API Key"
		proj.Score = 80
		return proj
	}
	if acc.RequiresReauth {
		proj.Health, proj.Score = "abnormal", -100
		proj.StatusWarning = spi.NonEmptyOr(acc.ReauthReason, i18n.T("grok.oidcExpiredRelogin"))
	} else if acc.QuotaError != "" {
		proj.StatusWarning = acc.QuotaError
	}
	if q == nil {
		return proj
	}
	var resetHint string
	if q.PeriodEndMs > nowMs {
		proj.ResetAtMs = q.PeriodEndMs
		resetHint = hostenv.FormatShortResetDuration(q.PeriodEndMs - nowMs)
		proj.ResetHint = resetHint
	}
	if q.HasUsage {
		rem := hostenv.ClampQuotaInt(q.RemainingPercent)
		proj.RemainingPct = hostenv.IntPtr(rem)
		proj.Score = float64(rem)
		proj.PrimaryMetric = fmt.Sprintf("%d%%", rem)
		tone := "success"
		if rem < 15 {
			tone = "danger"
		} else if rem < 35 {
			tone = "warning"
		}
		label := i18n.T("grok.labelCycleQuota")
		if strings.Contains(strings.ToUpper(q.PeriodType), "WEEK") {
			label = i18n.T("grok.labelWeeklyQuota")
		} else if strings.Contains(strings.ToUpper(q.PeriodType), "MONTH") {
			label = i18n.T("grok.labelMonthlyQuota")
		}
		proj.QuotaChips = append(proj.QuotaChips, spi.QuotaChip{
			Key: "period", Label: label, Percentage: rem, ValueText: fmt.Sprintf("%d%%", rem),
			ResetAtMs: q.PeriodEndMs, ResetHint: resetHint, Tone: tone,
		})
	}
	return proj
}

func (p *Plugin) ProjectSummary(accs []spi.StoredAccount, activeID string, nowMs int64) spi.PlatformSummary {
	return hostenv.BuildStandardSummary(PlatformID, accs, activeID, func(a spi.StoredAccount) spi.AccountProjection {
		return p.ProjectAccount(a, nowMs)
	})
}

func (p *Plugin) ShouldAutoRefreshAccount(_ context.Context, acc spi.StoredAccount, force bool) bool {
	pl := decodePayload(acc)
	if pl.AuthMode == AuthModeAPIKey {
		return false
	}
	if force {
		return true
	}
	return !acc.RequiresReauth && acc.Status != "disabled" && acc.Status != "banned"
}
