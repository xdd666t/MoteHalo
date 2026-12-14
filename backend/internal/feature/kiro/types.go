package kiro

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/contract"
)

const (
	PlatformID   = "kiro"
	kiroBrandSVG = "M4.594 6.677C6.67-2.226 18.746-2.211 21.16 6.632c.353 1.297 1.725 7.582-1.673 13.747-1.545 2.797-5.841 5.49-6.99 1.883C8.6 25.477 3.315 24.1 5.789 18.609l-.318.143c-3.57 1.305-3.863-1.208-3.173-2.513.45-.84.727-1.335.937-1.897.353-.975.458-1.568.593-2.498.27-1.837.277-3.607.765-5.167zm8.37.01a.92.92 0 00-.81.428c-.217.323-.33.825-.33 1.462 0 .705.15 1.89 1.14 1.89h.008c.757 0 1.214-.705 1.214-1.89 0-.622-.127-1.125-.367-1.455a1.014 1.014 0 00-.855-.435zm4.08 0a.92.92 0 00-.81.428c-.217.323-.33.825-.33 1.462 0 .705.15 1.89 1.14 1.89h.008c.757 0 1.215-.705 1.215-1.89 0-.622-.128-1.125-.368-1.455a1.014 1.014 0 00-.855-.435z"
)

type UsageBreakdownItem struct {
	Key         string  `json:"key"`
	DisplayName string  `json:"displayName"`
	Used        float64 `json:"used"`
	Total       float64 `json:"total"`
	Remaining   float64 `json:"remaining"`
	Percentage  int     `json:"percentage"`
	ResetAt     int64   `json:"resetAt,omitempty"`
}

type Quota struct {
	PlanName         string               `json:"planName"`
	PlanTier         string               `json:"planTier,omitempty"`
	CreditsTotal     float64              `json:"creditsTotal"`
	CreditsUsed      float64              `json:"creditsUsed"`
	CreditsRemaining float64              `json:"creditsRemaining"`
	RemainingPercent int                  `json:"remainingPercent"`
	HasCredits       bool                 `json:"hasCredits"`
	BonusTotal       float64              `json:"bonusTotal,omitempty"`
	BonusUsed        float64              `json:"bonusUsed,omitempty"`
	BonusRemaining   float64              `json:"bonusRemaining,omitempty"`
	BonusExpireDays  int64                `json:"bonusExpireDays,omitempty"`
	HasBonus         bool                 `json:"hasBonus,omitempty"`
	UsageResetAt     int64                `json:"usageResetAt,omitempty"`
	Breakdowns       []UsageBreakdownItem `json:"breakdowns,omitempty"`
	UpdatedAt        int64                `json:"updatedAt"`
}

type Payload struct {
	UserID        string `json:"userId,omitempty"`
	LoginProvider string `json:"loginProvider,omitempty"`
	AuthMethod    string `json:"authMethod,omitempty"` // social | IdC
	IDCRegion     string `json:"idcRegion,omitempty"`
	IssuerURL     string `json:"issuerUrl,omitempty"`
	ClientID      string `json:"clientId,omitempty"`
	ClientIDHash  string `json:"clientIdHash,omitempty"`
	Scopes        string `json:"scopes,omitempty"`
	LoginHint     string `json:"loginHint,omitempty"`
	TokenType     string `json:"tokenType,omitempty"`
	ExpiresAt     int64  `json:"expiresAt,omitempty"`
	StatusReason  string `json:"statusReason,omitempty"`
}

type Credentials struct {
	AccessToken  string         `json:"accessToken,omitempty"`
	RefreshToken string         `json:"refreshToken,omitempty"`
	ClientSecret string         `json:"clientSecret,omitempty"`
	AuthRaw      map[string]any `json:"authRaw,omitempty"`
	ProfileRaw   map[string]any `json:"profileRaw,omitempty"`
	UsageRaw     map[string]any `json:"usageRaw,omitempty"`
}

type Settings struct {
	AutoSwitch spi.PercentAutoSwitchConfig `json:"autoSwitch"`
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
		ID: PlatformID, DisplayName: "Kiro", ShortName: "Kiro", MicroCode: "KR",
		BrandColorLight: "#7C3AED", BrandColorDark: "#A78BFA",
		BrandSoftBg: "rgba(124, 58, 237, 0.12)",
		GlyphKind:   "kiro",
		GlyphLayers: []contract.GlyphLayerSpec{{Path: kiroBrandSVG, Opacity: 1.0}},
		GlyphScale:  2.15,
		Subtitle:    "AWS Social / Builder ID / Enterprise IdC 鉴权、Prompt Credits 消耗账本与隔离多开",
		Order:       60, DefaultPinned: true,
		SupportsOAuth: true, SupportsCheckin: false, SupportsUsage: true, SupportsMulti: true, SupportsTokenKeepalive: true,
		PathKeys: []spi.PathKeySpec{
			{Key: PlatformID, Label: "Kiro 客户端路径"},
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
	if strings.TrimSpace(pl.IDCRegion) == "" {
		pl.IDCRegion = "us-east-1"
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

func (p *Plugin) ProjectAccount(acc spi.StoredAccount, nowMs int64) spi.AccountProjection {
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	pl := decodePayload(acc)
	q := decodeQuota(acc)
	title := spi.NonEmptyOr(acc.Identity, spi.NonEmptyOr(acc.DisplayName, pl.UserID))
	subtitle := spi.NonEmptyOr(pl.LoginProvider, pl.AuthMethod)
	if subtitle == "" && acc.DisplayName != "" && !strings.EqualFold(acc.DisplayName, title) {
		subtitle = acc.DisplayName
	}
	plan := "Free"
	if q != nil && q.PlanName != "" {
		plan = q.PlanName
	}
	isBanned := hostenv.IsAccountStatusBanned(acc.Status, pl.StatusReason)
	proj := spi.AccountProjection{
		ID: acc.ID, Platform: PlatformID, Title: title,
		Subtitle: subtitle,
		PlanLabel: plan, TierKey: spi.NormalizeTierKey(plan),
		Health: "healthy", Score: 50, PrimaryMetric: "--",
		CanRefresh: true, CanSwitch: !acc.RequiresReauth && !isBanned,
		EligibleForAuto: !acc.RequiresReauth && !isBanned && acc.Status != "disabled",
		SearchHaystack:  strings.ToLower(strings.Join([]string{acc.Identity, acc.DisplayName, pl.UserID, pl.LoginProvider, pl.AuthMethod, plan, acc.Notes, strings.Join(acc.Tags, " ")}, " ")),
	}
	if isBanned {
		proj.Health, proj.Score = "abnormal", -100
		proj.StatusWarning = spi.NonEmptyOr(pl.StatusReason, "账号已被官方暂停/封禁")
	} else if acc.RequiresReauth {
		proj.Health, proj.Score = "abnormal", -100
		proj.StatusWarning = spi.NonEmptyOr(acc.ReauthReason, "登录态失效，请重新登录")
	} else if acc.QuotaError != "" {
		proj.StatusWarning = acc.QuotaError
	}
	if q != nil && q.HasCredits {
		rem := hostenv.ClampQuotaInt(q.RemainingPercent)
		proj.RemainingPct = hostenv.IntPtr(rem)
		if proj.Health == "healthy" {
			proj.Score = float64(rem)
		}
		tone := "success"
		if rem < 15 {
			tone = "danger"
		} else if rem < 35 {
			tone = "warning"
		}
		proj.PrimaryMetric = fmt.Sprintf("%s/%s", hostenv.FormatCompactCredits(q.CreditsRemaining), hostenv.FormatCompactCredits(q.CreditsTotal))
		proj.QuotaChips = append(proj.QuotaChips, spi.QuotaChip{
			Key: "credits", Label: "Credits", Percentage: rem, ValueText: proj.PrimaryMetric, Tone: tone,
		})
		if q.HasBonus && q.BonusTotal > 0 {
			bPct := int(hostenv.ClampFloat(q.BonusRemaining/q.BonusTotal*100, 0, 100))
			proj.QuotaChips = append(proj.QuotaChips, spi.QuotaChip{
				Key: "bonus", Label: "赠送", Percentage: bPct,
				ValueText: fmt.Sprintf("%s/%s", hostenv.FormatCompactCredits(q.BonusRemaining), hostenv.FormatCompactCredits(q.BonusTotal)),
				Tone:      "accent",
			})
		}
		if q.UsageResetAt > nowMs {
			proj.ResetAtMs = q.UsageResetAt
			proj.ResetHint = hostenv.FormatShortResetDuration(q.UsageResetAt - nowMs)
		}
	}
	return proj
}

func (p *Plugin) ProjectSummary(accs []spi.StoredAccount, activeID string, nowMs int64) spi.PlatformSummary {
	return hostenv.BuildStandardSummary(PlatformID, accs, activeID, func(a spi.StoredAccount) spi.AccountProjection {
		return p.ProjectAccount(a, nowMs)
	})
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

func (p *Plugin) ShouldAutoRefreshAccount(_ context.Context, acc spi.StoredAccount, force bool) bool {
	if force {
		return true
	}
	pl := decodePayload(acc)
	if hostenv.IsAccountStatusBanned(acc.Status, pl.StatusReason) {
		return false
	}
	return !acc.RequiresReauth && acc.Status != "disabled"
}
