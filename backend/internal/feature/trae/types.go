package trae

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
	PlatformID    = "trae"
	VariantCN     = "trae_cn"
	VariantGlobal = "trae"
	VariantSoloCN = "trae_solo_cn"
	VariantSolo   = "trae_solo"
	traeBrandSVG  = "M24 20.541H3.428v-3.426H0V3.4h24V20.54zM3.428 17.115h17.144V6.827H3.428v10.288zm8.573-5.196l-2.425 2.424-2.424-2.424 2.424-2.424 2.425 2.424zm6.857-.001l-2.424 2.423-2.425-2.423 2.425-2.425 2.424 2.425z"
)

var allTraeVariants = []string{VariantCN, VariantGlobal, VariantSoloCN, VariantSolo}

func NormalizeVariant(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case VariantGlobal, "global", "intl", "international":
		return VariantGlobal
	case VariantSoloCN, "solo_cn", "traesolocn":
		return VariantSoloCN
	case VariantSolo, "solo", "traesolo":
		return VariantSolo
	default:
		return VariantCN
	}
}

func IsCNVariant(v string) bool {
	n := NormalizeVariant(v)
	return n == VariantCN || n == VariantSoloCN
}

type DeviceKeyPair struct {
	PrivateKeyPEM string `json:"privateKeyPEM"`
	PublicKeyPEM  string `json:"publicKeyPEM"`
}

type CheckinInfo struct {
	CheckedInToday bool   `json:"checkedInToday"`
	Active         bool   `json:"active"`
	TotalCredits   int64  `json:"totalCredits,omitempty"`
	LastCheckinAt  int64  `json:"lastCheckinAt,omitempty"`
	LastMessage    string `json:"lastMessage,omitempty"`
}

type Payload struct {
	UserID      string       `json:"userId,omitempty"`
	Nickname    string       `json:"nickname,omitempty"`
	Variant     string       `json:"variant"`
	Region      string       `json:"region,omitempty"`
	PlanType    string       `json:"planType,omitempty"`
	PlanResetAt int64        `json:"planResetAt,omitempty"`
	TokenType   string       `json:"tokenType,omitempty"`
	ExpiresAt   int64        `json:"expiresAt,omitempty"`
	UserTagRaw  string       `json:"userTagRaw,omitempty"`
	Checkin     *CheckinInfo `json:"checkin,omitempty"`
}

type Credentials struct {
	AccessToken    string `json:"accessToken,omitempty"`
	RefreshToken   string `json:"refreshToken,omitempty"`
	AuthRaw        string `json:"authRaw,omitempty"`
	ProfileRaw     string `json:"profileRaw,omitempty"`
	EntitlementRaw string `json:"entitlementRaw,omitempty"`
	UsageRaw       string `json:"usageRaw,omitempty"`
	ServerRaw      string `json:"serverRaw,omitempty"`
	DeviceKeyPair  string `json:"deviceKeyPair,omitempty"`
}

type Quota struct {
	PlanLabel            string  `json:"planLabel"`
	IdentityStr          string  `json:"identityStr,omitempty"`
	UsageModel           string  `json:"usageModel"` // credits | fast_request | usd | unknown
	UsedPercent          int     `json:"usedPercent"`
	RemainingPercent     int     `json:"remainingPercent"`
	HasUsage             bool    `json:"hasUsage"`
	UsageExhausted       bool    `json:"usageExhausted,omitempty"`
	SpentUSD             float64 `json:"spentUsd,omitempty"`
	TotalUSD             float64 `json:"totalUsd,omitempty"`
	BasicQuota           float64 `json:"basicQuota,omitempty"`
	BasicUsage           float64 `json:"basicUsage,omitempty"`
	BonusQuota           float64 `json:"bonusQuota,omitempty"`
	BonusUsage           float64 `json:"bonusUsage,omitempty"`
	PayAsYouGoOpen       bool    `json:"payAsYouGoOpen,omitempty"`
	PayAsYouGoUSD        float64 `json:"payAsYouGoUsd,omitempty"`
	FastRequestUsed      float64 `json:"fastRequestUsed,omitempty"`
	FastRequestLimit     float64 `json:"fastRequestLimit,omitempty"`
	FastRequestAvailable float64 `json:"fastRequestAvailable,omitempty"`
	CreditsUsed          float64 `json:"creditsUsed,omitempty"`
	CreditsLimit         float64 `json:"creditsLimit,omitempty"`
	CreditsRemaining     float64 `json:"creditsRemaining,omitempty"`
	CreditsUnlimited     bool    `json:"creditsUnlimited,omitempty"`
	NextBillingAt        int64   `json:"nextBillingAt,omitempty"`
	ResetAt              int64   `json:"resetAt,omitempty"`
	UpdatedAt            int64   `json:"updatedAt"`
}

type AutoCheckinConfig struct {
	Enabled   bool   `json:"enabled"`
	StartTime string `json:"startTime"`
	EndTime   string `json:"endTime"`
}

type Settings struct {
	AutoSwitch            spi.PercentAutoSwitchConfig `json:"autoSwitch"`
	AutoCheckin           AutoCheckinConfig           `json:"autoCheckin"`
	ShareSessionsOnSwitch bool                        `json:"shareSessionsOnSwitch"`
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
		ID: PlatformID, DisplayName: "Trae", ShortName: "Trae", MicroCode: "TR",
		BrandColorLight: "#0EA5E9", BrandColorDark: "#38BDF8",
		BrandSoftBg: "rgba(14, 165, 233, 0.12)",
		GlyphKind:   "trae",
		GlyphLayers: []contract.GlyphLayerSpec{{Path: traeBrandSVG, Opacity: 1.0}},
		GlyphScale:  2.18,
		Subtitle:    "Trae CN / Global / SOLO 四变体隔离、ByteCrypto 切号、国内签到与云端账单分析",
		Order:       40, DefaultPinned: true,
		SupportsOAuth: true, SupportsCheckin: true, SupportsUsage: true, SupportsMulti: true, SupportsTokenKeepalive: true,
		Partitions: []spi.PathKeySpec{
			{Key: VariantCN, Label: "Trae CN"},
			{Key: VariantGlobal, Label: "Trae Global"},
			{Key: VariantSoloCN, Label: "SOLO CN"},
			{Key: VariantSolo, Label: "SOLO Global"},
		},
		PathKeys: []spi.PathKeySpec{
			{Key: VariantCN, Label: "Trae CN 客户端路径"},
			{Key: VariantGlobal, Label: "Trae 国际版路径"},
			{Key: VariantSoloCN, Label: "TRAE SOLO CN 路径"},
			{Key: VariantSolo, Label: "TRAE SOLO 国际版路径"},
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
	pl.Variant = NormalizeVariant(spi.NonEmptyOr(pl.Variant, acc.PartitionKey))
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
	spec := specForVariant(pl.Variant)
	title := spi.NonEmptyOr(pl.Nickname, spi.NonEmptyOr(acc.DisplayName, spi.NonEmptyOr(acc.Identity, pl.UserID)))
	plan := spi.NonEmptyOr(pl.PlanType, "FREE")
	if q != nil && q.PlanLabel != "" && q.PlanLabel != "UNKNOWN" {
		plan = q.PlanLabel
	}
	canCheckin := spec.IsCN
	proj := spi.AccountProjection{
		ID: acc.ID, Platform: PlatformID, Title: title, Subtitle: acc.Identity,
		PlanLabel: plan, TierKey: spi.NormalizeTierKey(plan),
		PartitionKey: pl.Variant, PartitionLabel: spec.DisplayName,
		Health: "healthy", Score: 50, PrimaryMetric: "--",
		CanRefresh: true, CanSwitch: !acc.RequiresReauth, CanCheckin: canCheckin,
		EligibleForAuto: !acc.RequiresReauth && acc.Status != "disabled" && acc.Status != "banned",
		SearchHaystack:  strings.ToLower(strings.Join([]string{acc.Identity, pl.Nickname, pl.UserID, spec.DisplayName, plan, acc.Notes, strings.Join(acc.Tags, " ")}, " ")),
	}
	if canCheckin && pl.Checkin != nil {
		proj.CheckedInToday = pl.Checkin.CheckedInToday
	}
	if acc.RequiresReauth {
		proj.Health, proj.Score = "abnormal", -100
		proj.StatusWarning = spi.NonEmptyOr(acc.ReauthReason, "登录态失效，请重新登录")
	} else if acc.QuotaError != "" {
		proj.StatusWarning = acc.QuotaError
	}
	if q != nil && q.HasUsage {
		rem := hostenv.ClampQuotaInt(q.RemainingPercent)
		proj.RemainingPct = hostenv.IntPtr(rem)
		proj.Score = float64(rem)
		tone := "success"
		if rem < 15 {
			tone = "danger"
		} else if rem < 35 {
			tone = "warning"
		}
		switch q.UsageModel {
		case "credits":
			if q.CreditsUnlimited {
				proj.PrimaryMetric = "无限积分"
			} else {
				proj.PrimaryMetric = fmt.Sprintf("%s/%s", hostenv.FormatCompactCredits(q.CreditsRemaining), hostenv.FormatCompactCredits(q.CreditsLimit))
			}
			proj.QuotaChips = append(proj.QuotaChips, spi.QuotaChip{Key: "credits", Label: "积分", Percentage: rem, ValueText: proj.PrimaryMetric, Tone: tone})
		case "fast_request":
			if q.FastRequestLimit < 0 {
				proj.PrimaryMetric = "无限速通"
			} else {
				proj.PrimaryMetric = fmt.Sprintf("%.0f/%.0f", q.FastRequestAvailable, q.FastRequestLimit)
			}
			proj.QuotaChips = append(proj.QuotaChips, spi.QuotaChip{Key: "fast", Label: "速通", Percentage: rem, ValueText: proj.PrimaryMetric, Tone: tone})
		default:
			proj.PrimaryMetric = fmt.Sprintf("%d%%", rem)
			proj.QuotaChips = append(proj.QuotaChips, spi.QuotaChip{Key: "usd", Label: "额度", Percentage: rem, ValueText: fmt.Sprintf("$%.1f/$%.0f", q.SpentUSD, q.TotalUSD), Tone: tone})
		}
		if q.ResetAt > nowMs {
			proj.ResetAtMs = q.ResetAt
			proj.ResetHint = hostenv.FormatShortResetDuration(q.ResetAt - nowMs)
		}
	}
	return proj
}

func (p *Plugin) ProjectSummary(accs []spi.StoredAccount, activeID string, nowMs int64) spi.PlatformSummary {
	sum := hostenv.BuildStandardSummary(PlatformID, accs, activeID, func(a spi.StoredAccount) spi.AccountProjection {
		return p.ProjectAccount(a, nowMs)
	})
	today := time.UnixMilli(nowMs).Format("2006-01-02")
	for _, a := range accs {
		pl := decodePayload(a)
		if pl.Checkin != nil && (pl.Checkin.CheckedInToday || (pl.Checkin.LastCheckinAt > 0 && time.UnixMilli(pl.Checkin.LastCheckinAt).Format("2006-01-02") == today)) {
			sum.CheckedIn++
		}
	}
	return sum
}

func (p *Plugin) ShouldAutoRefreshAccount(_ context.Context, acc spi.StoredAccount, force bool) bool {
	if force {
		return true
	}
	return !acc.RequiresReauth && acc.Status != "disabled" && acc.Status != "banned"
}
