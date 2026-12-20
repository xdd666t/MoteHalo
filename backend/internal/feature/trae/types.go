package trae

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
	"motehalo/backend/internal/feature/trae/codec"
)

const (
	PlatformID    = "trae"
	VariantCN     = codec.VariantCN
	VariantGlobal = codec.VariantGlobal
	VariantSoloCN = codec.VariantSoloCN
	VariantSolo   = codec.VariantSolo
	traeBrandSVG  = "M24 20.541H3.428v-3.426H0V3.4h24V20.54zM3.428 17.115h17.144V6.827H3.428v10.288zm8.573-5.196l-2.425 2.424-2.424-2.424 2.424-2.424 2.425 2.424zm6.857-.001l-2.424 2.423-2.425-2.423 2.425-2.425 2.424 2.425z"
)

var (
	allTraeVariants  = []string{VariantCN, VariantGlobal, VariantSoloCN, VariantSolo}
	NormalizeVariant = codec.NormalizeVariant
)

func IsCNVariant(v string) bool {
	n := NormalizeVariant(v)
	return n == VariantCN || n == VariantSoloCN
}

type (
	DeviceKeyPair         = codec.DeviceKeyPair
	Quota                 = codec.Quota
	SessionTransferReport = codec.SessionTransferReport
)

var (
	traeByteCryptoEncryptV1       = codec.EncryptV1
	traeByteCryptoDecrypt         = codec.Decrypt
	encodeTraeCipherJSON          = codec.EncodeCipherJSON
	generateDeviceKeyPair         = codec.GenerateDeviceKeyPair
	signDeviceProof               = codec.SignDeviceProof
	TransferWorkspaceSessionState = codec.TransferWorkspaceSessionState
	isTraeCreditsBilling          = codec.IsTraeCreditsBilling
)

func parseTraeQuota(variant string, usageRaw, entRaw, serverRaw map[string]any, fallbackPlan string, fallbackReset int64) *Quota {
	return codec.ParseTraeQuota(IsCNVariant(variant), usageRaw, entRaw, serverRaw, fallbackPlan, fallbackReset)
}

func traeAppMatchesVariant(exePath, variant string) bool {
	spec := specForVariant(variant)
	return codec.AppMatchesVariantSpec(exePath, spec.IsCN, spec.IsSolo)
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
		Subtitle:    i18n.T("trae.manifestDescription"),
		Order:       40, DefaultPinned: true,
		SupportsOAuth: true, SupportsCheckin: true, SupportsUsage: true, SupportsMulti: true, SupportsTokenKeepalive: true,
		DefaultCurrency: "CNY",
		Partitions: []spi.PathKeySpec{
			{Key: VariantCN, Label: "Trae CN"},
			{Key: VariantGlobal, Label: "Trae Global"},
			{Key: VariantSoloCN, Label: "SOLO CN"},
			{Key: VariantSolo, Label: "SOLO Global"},
		},
		PathKeys: []spi.PathKeySpec{
			{Key: VariantCN, Label: i18n.T("trae.pathCN")},
			{Key: VariantGlobal, Label: i18n.T("trae.pathGlobal")},
			{Key: VariantSoloCN, Label: i18n.T("trae.pathSoloCN")},
			{Key: VariantSolo, Label: i18n.T("trae.pathSoloGlobal")},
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
		proj.StatusWarning = spi.NonEmptyOr(acc.ReauthReason, i18n.T("trae.reloginHint"))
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
				proj.PrimaryMetric = i18n.T("trae.unlimitedCredits")
			} else {
				proj.PrimaryMetric = fmt.Sprintf("%s/%s", hostenv.FormatCompactCredits(q.CreditsRemaining), hostenv.FormatCompactCredits(q.CreditsLimit))
			}
			proj.QuotaChips = append(proj.QuotaChips, spi.QuotaChip{Key: "credits", Label: i18n.T("trae.labelCredits"), Percentage: rem, ValueText: proj.PrimaryMetric, Tone: tone})
		case "fast_request":
			if q.FastRequestLimit < 0 {
				proj.PrimaryMetric = i18n.T("trae.unlimitedFast")
			} else {
				proj.PrimaryMetric = fmt.Sprintf("%.0f/%.0f", q.FastRequestAvailable, q.FastRequestLimit)
			}
			proj.QuotaChips = append(proj.QuotaChips, spi.QuotaChip{Key: "fast", Label: i18n.T("trae.labelFast"), Percentage: rem, ValueText: proj.PrimaryMetric, Tone: tone})
		default:
			proj.PrimaryMetric = fmt.Sprintf("%d%%", rem)
			proj.QuotaChips = append(proj.QuotaChips, spi.QuotaChip{Key: "usd", Label: i18n.T("trae.labelQuota"), Percentage: rem, ValueText: fmt.Sprintf("$%.1f/$%.0f", q.SpentUSD, q.TotalUSD), Tone: tone})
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
