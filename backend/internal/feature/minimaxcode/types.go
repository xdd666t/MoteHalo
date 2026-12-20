package minimaxcode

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
	PlatformID  = "minimaxcode"
	PartitionCN = "cn"
	PartitionEN = "en"

	defaultCNAccountOrigin = "https://account.minimax.cn"
	defaultENAccountOrigin = "https://account.minimax.io"
	defaultCNAgentOrigin   = "https://agent.minimax.cn"
	defaultENAgentOrigin   = "https://agent.minimax.io"

	oauthClientID       = "mcode-public"
	oauthScope          = "agent.default"
	oauthAudience       = "agent-backend"
	oauthServiceBase    = "com.minimax.mcode.oauth"
	defaultBuildEnv     = "prod"
	minimaxCodeUA       = "MiniMax Code"
	deviceCodeGrantType = "urn:ietf:params:oauth:grant-type:device_code"

	// 24x24 geometric dual-wave M emblem for MiniMax Code.
	minimaxBrandSVG = "M3.5 18V6H6.8L12 13.2L17.2 6H20.5V18H17.6V10.6L12 18L6.4 10.6V18H3.5Z"
)

func NormalizeRegion(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case PartitionEN, "global", "intl", "international", "io", "us":
		return PartitionEN
	default:
		return PartitionCN
	}
}

func regionDisplayName(region string) string {
	if NormalizeRegion(region) == PartitionEN {
		return i18n.T("minimaxcode.regionEN")
	}
	return i18n.T("minimaxcode.regionCN")
}

type CheckinInfo struct {
	CheckedInToday bool   `json:"checkedInToday"`
	Active         bool   `json:"active"`
	StreakDays     int64  `json:"streakDays,omitempty"`
	Points         int64  `json:"points,omitempty"`
	BonusPoints    int64  `json:"bonusPoints,omitempty"`
	DayIndex       int64  `json:"dayIndex,omitempty"`
	LastCheckinAt  int64  `json:"lastCheckinAt,omitempty"`
	LastMessage    string `json:"lastMessage,omitempty"`
}

type Payload struct {
	Region    string       `json:"region"`
	Email     string       `json:"email,omitempty"`
	UID       string       `json:"uid,omitempty"`
	Nickname  string       `json:"nickname,omitempty"`
	TokenType string       `json:"tokenType,omitempty"`
	ExpiresAt int64        `json:"expiresAt,omitempty"`
	BuildEnv  string       `json:"buildEnv,omitempty"`
	AuthFile  string       `json:"authFile,omitempty"`
	PlanType  string       `json:"planType,omitempty"`
	Checkin   *CheckinInfo `json:"checkin,omitempty"`
}

type CreditBucket struct {
	Name      string  `json:"name"`
	Granted   float64 `json:"granted"`
	Remaining float64 `json:"remaining"`
	ExpireAt  int64   `json:"expireAt,omitempty"`
}

type Quota struct {
	Plan             string         `json:"plan,omitempty"`
	HasUsage         bool           `json:"hasUsage"`
	TotalCredits     float64        `json:"totalCredits"`
	RemainingCredits float64        `json:"remainingCredits"`
	UsedCredits      float64        `json:"usedCredits"`
	RemainingPercent int            `json:"remainingPercent"`
	ResetAtMs        int64          `json:"resetAtMs,omitempty"`
	Buckets          []CreditBucket `json:"buckets,omitempty"`
	UpdatedAt        int64          `json:"updatedAt"`
}

type Credentials struct {
	AccessToken  string `json:"accessToken,omitempty"`
	RefreshToken string `json:"refreshToken,omitempty"`
}

type AutoCheckinConfig struct {
	Enabled   bool   `json:"enabled"`
	StartTime string `json:"startTime"`
	EndTime   string `json:"endTime"`
}

type Settings struct {
	AutoSwitch  spi.PercentAutoSwitchConfig `json:"autoSwitch"`
	AutoCheckin AutoCheckinConfig           `json:"autoCheckin"`
}

func DefaultSettings() Settings {
	return Settings{
		AutoSwitch:  spi.DefaultPercentAutoSwitchConfig(),
		AutoCheckin: AutoCheckinConfig{Enabled: false, StartTime: "08:30", EndTime: "10:30"},
	}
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
	if strings.TrimSpace(in.AutoCheckin.StartTime) == "" {
		in.AutoCheckin.StartTime = "08:30"
	}
	if strings.TrimSpace(in.AutoCheckin.EndTime) == "" {
		in.AutoCheckin.EndTime = "10:30"
	}
	return in
}

func (p *Plugin) Descriptor() spi.PlatformDescriptor {
	return spi.PlatformDescriptor{
		ID:              PlatformID,
		DisplayName:     "MiniMax Code",
		ShortName:       "MiniMax",
		MicroCode:       "MM",
		BrandColorLight: "#E11D48",
		BrandColorDark:  "#FB7185",
		BrandSoftBg:     "rgba(225, 29, 72, 0.12)",
		GlyphKind:       "minimaxcode",
		GlyphLayers:     []contract.GlyphLayerSpec{{Path: minimaxBrandSVG, Opacity: 1.0}},
		GlyphScale:      2.15,
		Subtitle:        i18n.T("minimaxcode.manifestDescription"),
		Order:           110,
		DefaultPinned:   false,
		SupportsOAuth:          true,
		SupportsCheckin:        true,
		SupportsMulti:          true,
		SupportsTokenKeepalive: true,
		DefaultCurrency:        "CNY",
		Partitions: []spi.PathKeySpec{
			{Key: PartitionCN, Label: i18n.T("minimaxcode.regionCN")},
			{Key: PartitionEN, Label: i18n.T("minimaxcode.regionEN")},
		},
		PathKeys: []spi.PathKeySpec{
			{Key: PlatformID, Label: i18n.T("minimaxcode.clientPathLabel")},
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
	if pl.Region == "" {
		pl.Region = NormalizeRegion(acc.PartitionKey)
	} else {
		pl.Region = NormalizeRegion(pl.Region)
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

func formatPlanLabel(raw string) string {
	low := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case strings.Contains(low, "enterprise") || strings.Contains(low, "企业"): // @i18n-ignore: upstream Chinese plan name token
		return "ENTERPRISE"
	case strings.Contains(low, "max") || strings.Contains(low, "ultra"):
		return "MAX"
	case strings.Contains(low, "pro"):
		return "PRO"
	case strings.Contains(low, "plus") || strings.Contains(low, "starter"):
		return "PLUS"
	case low == "" || low == "0" || strings.Contains(low, "free") || strings.Contains(low, "免费"): // @i18n-ignore: upstream Chinese plan name token
		return "FREE"
	default:
		return strings.ToUpper(strings.TrimSpace(raw))
	}
}

func (p *Plugin) ProjectAccount(acc spi.StoredAccount, nowMs int64) spi.AccountProjection {
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	pl := decodePayload(acc)
	q := decodeQuota(acc)
	region := pl.Region

	title := spi.NonEmptyOr(pl.Nickname, spi.NonEmptyOr(pl.Email, spi.NonEmptyOr(acc.DisplayName, acc.Identity)))
	subtitle := pl.Email
	if subtitle == title {
		subtitle = regionDisplayName(region)
	}
	rawPlan := pl.PlanType
	if q != nil && q.Plan != "" {
		rawPlan = q.Plan
	}
	plan := formatPlanLabel(rawPlan)

	proj := spi.AccountProjection{
		ID:              acc.ID,
		Platform:        PlatformID,
		PartitionKey:    region,
		Title:           title,
		Subtitle:        subtitle,
		PlanLabel:       plan,
		TierKey:         spi.NormalizeTierKey(plan),
		Health:          "healthy",
		Score:           50,
		PrimaryMetric:   "--",
		CanRefresh:      true,
		CanSwitch:       !acc.RequiresReauth && acc.Status != "banned",
		CanCheckin:      true,
		CheckedInToday:  pl.Checkin != nil && pl.Checkin.CheckedInToday,
		EligibleForAuto: !acc.RequiresReauth && acc.Status != "disabled" && acc.Status != "banned",
		SearchHaystack: strings.ToLower(strings.Join([]string{
			acc.ID, acc.Identity, acc.DisplayName, pl.Email, pl.Nickname, pl.UID,
			region, regionDisplayName(region), plan, acc.Notes, strings.Join(acc.Tags, " "),
		}, " ")),
	}
	if acc.RequiresReauth {
		proj.Health, proj.Score = "abnormal", -100
		proj.StatusWarning = spi.NonEmptyOr(acc.ReauthReason, i18n.T("minimaxcode.loginExpiredReauth"))
	} else if acc.QuotaError != "" {
		proj.StatusWarning = acc.QuotaError
	}
	if q == nil || !q.HasUsage {
		return proj
	}
	rem := hostenv.ClampQuotaInt(q.RemainingPercent)
	proj.RemainingPct = hostenv.IntPtr(rem)
	proj.Score = float64(rem)
	proj.PrimaryMetric = fmt.Sprintf("%d%%", rem)
	var resetHint string
	if q.ResetAtMs > nowMs {
		proj.ResetAtMs = q.ResetAtMs
		resetHint = hostenv.FormatShortResetDuration(q.ResetAtMs - nowMs)
		proj.ResetHint = resetHint
	}
	tone := "success"
	if rem < 15 {
		tone = "danger"
	} else if rem < 35 {
		tone = "warning"
	}
	proj.QuotaChips = append(proj.QuotaChips, spi.QuotaChip{
		Key: "credits", Label: i18n.T("minimaxcode.labelPoints"), Percentage: rem, ValueText: fmt.Sprintf("%d%%", rem),
		ResetAtMs: q.ResetAtMs, ResetHint: resetHint, Tone: tone,
	})
	return proj
}

func (p *Plugin) ProjectSummary(accs []spi.StoredAccount, activeID string, nowMs int64) spi.PlatformSummary {
	return hostenv.BuildStandardSummary(PlatformID, accs, activeID, func(a spi.StoredAccount) spi.AccountProjection {
		return p.ProjectAccount(a, nowMs)
	})
}

func (p *Plugin) ShouldAutoRefreshAccount(_ context.Context, acc spi.StoredAccount, force bool) bool {
	if force {
		return true
	}
	return !acc.RequiresReauth && acc.Status != "disabled" && acc.Status != "banned"
}
