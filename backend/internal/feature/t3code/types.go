package t3code

import (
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
	PlatformID    = "t3code"
	clerkDirName  = "clerk"
	clerkFileName = "clerk-tokens.json"
	clerkJWTKey   = "__clerk_client_jwt"

	driverCodex       = "codex"
	driverAntigravity = "antigravity"

	// 24x24 geometric T3 monogram emblem.
	t3codeBrandSVG = "M3 5.5H13.5V8.4H9.8V18.5H6.7V8.4H3V5.5ZM14.6 6.2H20.6V8.8H17.8L20.8 11.4V13.3C20.8 16.4 18.8 18.6 15.6 18.6C13.9 18.6 12.6 18 11.8 17.1L13.6 15.1C14.1 15.6 14.8 16 15.6 16C16.9 16 17.8 15.2 17.8 13.8C17.8 12.5 16.9 11.9 15.4 11.9H14.5V9.8L17.1 8.4H14.6V6.2Z"
)

type Payload struct {
	Email            string `json:"email,omitempty"`
	UserID           string `json:"userId,omitempty"`
	SessionID        string `json:"sessionId,omitempty"`
	Name             string `json:"name,omitempty"`
	PlanType         string `json:"planType,omitempty"`
	AuthMode         string `json:"authMode,omitempty"`
	TokenFingerprint string `json:"tokenFingerprint,omitempty"`
	ExpiresAt        int64  `json:"expiresAt,omitempty"`
	StateDir         string `json:"stateDir,omitempty"`
}

type Credentials struct {
	ClerkJWT string `json:"clerkJwt,omitempty"`
}

type Quota struct {
	Plan              string  `json:"plan,omitempty"`
	HasUsage          bool    `json:"hasUsage"`
	BoundProviders    int     `json:"boundProviders"`
	TotalProviders    int     `json:"totalProviders"`
	TotalCostUSD      float64 `json:"totalCostUsd,omitempty"`
	TotalTokens       int64   `json:"totalTokens,omitempty"`
	RangeDays         int     `json:"rangeDays,omitempty"`
	UpdatedAt         int64   `json:"updatedAt"`
}

type Settings struct {
	DefaultRangeDays int `json:"defaultRangeDays"`
}

type ProviderInstanceView struct {
	InstanceID       string `json:"instanceId"`
	Driver           string `json:"driver"`
	DisplayName      string `json:"displayName"`
	Enabled          bool   `json:"enabled"`
	BoundAccountID   string `json:"boundAccountId,omitempty"`
	BoundAccountName string `json:"boundAccountName,omitempty"`
	BoundPlan        string `json:"boundPlan,omitempty"`
	BoundRemaining   *int   `json:"boundRemaining,omitempty"`
	HomePath         string `json:"homePath,omitempty"`
	AuthStatus       string `json:"authStatus,omitempty"`
	StatusMessage    string `json:"statusMessage,omitempty"`
	UpdatedAt        int64  `json:"updatedAt,omitempty"`
}

type BindableAccountView struct {
	Platform     string `json:"platform"`
	AccountID    string `json:"accountId"`
	Title        string `json:"title"`
	Subtitle     string `json:"subtitle,omitempty"`
	PlanLabel    string `json:"planLabel,omitempty"`
	RemainingPct *int   `json:"remainingPct,omitempty"`
	Health       string `json:"health,omitempty"`
}

type ProviderWorkspaceView struct {
	T3InstanceID     string                 `json:"t3InstanceId"`
	StateDir         string                 `json:"stateDir"`
	T3Running        bool                   `json:"t3Running"`
	Providers        []ProviderInstanceView `json:"providers"`
	BindableAccounts []BindableAccountView  `json:"bindableAccounts"`
}

type UsageSummaryResponse struct {
	InstanceID    string         `json:"instanceId"`
	StateDir      string         `json:"stateDir"`
	T3Running     bool           `json:"t3Running"`
	LiveConnected bool           `json:"liveConnected"`
	FromCache     bool           `json:"fromCache"`
	RangeDays     int            `json:"rangeDays"`
	FetchedAt     int64          `json:"fetchedAt,omitempty"`
	Summary       map[string]any `json:"summary,omitempty"`
	Error         string         `json:"error,omitempty"`
	ErrorCode     string         `json:"errorCode,omitempty"`
}

func DefaultSettings() Settings {
	return Settings{
		DefaultRangeDays: 30,
	}
}

func NormalizeSettings(in Settings) Settings {
	switch in.DefaultRangeDays {
	case 1, 7, 30, 90:
	default:
		in.DefaultRangeDays = 30
	}
	return in
}

func (p *Plugin) Descriptor() spi.PlatformDescriptor {
	return spi.PlatformDescriptor{
		ID:              PlatformID,
		DisplayName:     "T3 Code",
		ShortName:       "T3 Code",
		MicroCode:       "T3",
		BrandColorLight: "#7C3AED",
		BrandColorDark:  "#A78BFA",
		BrandSoftBg:     "rgba(124, 58, 237, 0.12)",
		GlyphKind:       PlatformID,
		GlyphLayers:     []contract.GlyphLayerSpec{{Path: t3codeBrandSVG, Opacity: 1.0}},
		GlyphScale:      2.1,
		Subtitle:        i18n.T("t3code.manifestDescription"),
		Order:           115,
		DefaultPinned:   false,
		SupportsOAuth:   false,
		SupportsCheckin:       false,
		SupportsMulti:         true,
		AutoSwitchUnsupported: true,
		PathKeys: []spi.PathKeySpec{
			{Key: PlatformID, Label: i18n.T("t3code.clientPathLabel")},
		},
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

func decodePayload(acc spi.StoredAccount) Payload {
	pl, _ := hostenv.UnmarshalJSON[Payload](acc.Payload)
	return pl
}

func decodeQuota(acc spi.StoredAccount) *Quota {
	q, ok := hostenv.UnmarshalJSON[Quota](acc.Quota)
	if !ok {
		return nil
	}
	return &q
}

func (p *Plugin) ProjectAccount(acc spi.StoredAccount, nowMs int64) spi.AccountProjection {
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	pl := decodePayload(acc)
	q := decodeQuota(acc)
	title := spi.NonEmptyOr(pl.Name, spi.NonEmptyOr(pl.Email, spi.NonEmptyOr(acc.DisplayName, acc.Identity)))
	subtitle := pl.Email
	if subtitle == title {
		subtitle = spi.NonEmptyOr(pl.UserID, i18n.T("t3code.clerkSessionLabel"))
	}
	plan := strings.ToUpper(strings.TrimSpace(spi.NonEmptyOr(pl.PlanType, "LOCAL")))
	if q != nil && strings.TrimSpace(q.Plan) != "" {
		plan = strings.ToUpper(strings.TrimSpace(q.Plan))
	}

	proj := spi.AccountProjection{
		ID:              acc.ID,
		Platform:        PlatformID,
		Title:           title,
		Subtitle:        subtitle,
		PlanLabel:       plan,
		TierKey:         spi.NormalizeTierKey(plan),
		Health:          "healthy",
		Score:           60,
		PrimaryMetric:   i18n.T("t3code.statusReady"),
		CanRefresh:      true,
		CanSwitch:       !acc.RequiresReauth && acc.Status != "banned",
		EligibleForAuto: false,
		SearchHaystack: strings.ToLower(strings.Join([]string{
			acc.ID, acc.Identity, acc.DisplayName, pl.Email, pl.Name, pl.UserID, plan, acc.Notes, strings.Join(acc.Tags, " "),
		}, " ")),
	}
	if pl.ExpiresAt > 0 && pl.ExpiresAt < nowMs {
		proj.Health = "abnormal"
		proj.Score = -100
		proj.StatusWarning = i18n.T("t3code.sessionJWTExpired")
	}
	if acc.RequiresReauth {
		proj.Health = "abnormal"
		proj.Score = -100
		proj.StatusWarning = spi.NonEmptyOr(acc.ReauthReason, i18n.T("t3code.sessionNeedsReimport"))
	} else if acc.QuotaError != "" {
		proj.StatusWarning = acc.QuotaError
	}
	if q != nil && q.TotalProviders > 0 {
		proj.PrimaryMetric = fmt.Sprintf("%d/%d Provider", q.BoundProviders, q.TotalProviders)
	}
	return proj
}

func (p *Plugin) ProjectSummary(accs []spi.StoredAccount, activeID string, nowMs int64) spi.PlatformSummary {
	return hostenv.BuildStandardSummary(PlatformID, accs, activeID, func(a spi.StoredAccount) spi.AccountProjection {
		return p.ProjectAccount(a, nowMs)
	})
}

func (p *Plugin) FormatTaskbarQuota(base contract.TaskbarAIPlatformQuota, active spi.StoredAccount, proj spi.AccountProjection, _ int64) contract.TaskbarAIPlatformQuota {
	q := decodeQuota(active)
	item := base
	item.ShortName = "T3 Code"
	item.PrimaryLabel = "Provider"
	item.PrimaryPct = -1
	item.PrimaryText = spi.NonEmptyOr(proj.PrimaryMetric, i18n.T("t3code.statusReady"))
	if q != nil && q.TotalProviders > 0 {
		item.PrimaryText = fmt.Sprintf("%d/%d", q.BoundProviders, q.TotalProviders)
	}
	item.SecondaryLabel = ""
	item.SecondaryPct = -1
	item.SecondaryText = item.AccountLabel
	item.HasAlert = active.RequiresReauth
	return item
}
