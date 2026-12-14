package cursor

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
	PlatformID     = "cursor"
	cursorBrandSVG = "M22.106 5.68L12.5.135a.998.998 0 00-.998 0L1.893 5.68a.84.84 0 00-.419.726v11.186c0 .3.16.577.42.727l9.607 5.547a.999.999 0 00.998 0l9.608-5.547a.84.84 0 00.42-.727V6.407a.84.84 0 00-.42-.726zm-.603 1.176L12.228 22.92c-.063.108-.228.064-.228-.061V12.34a.59.59 0 00-.295-.51l-9.11-5.26c-.107-.062-.063-.228.062-.228h18.55c.264 0 .428.286.296.514z"
)

type SandUsage struct {
	PercentUsed float64 `json:"percentUsed"`
	ResetAt     int64   `json:"resetAt,omitempty"`
	Stale       bool    `json:"stale,omitempty"`
}

type CreditsSnapshot struct {
	BalanceCents           *int64 `json:"balanceCents,omitempty"`
	MonthlyUsedCents       *int64 `json:"monthlyUsedCents,omitempty"`
	MonthlyLimitCents      *int64 `json:"monthlyLimitCents,omitempty"`
	HasUnlimitedMonthlyCap bool   `json:"hasUnlimitedMonthlyCap,omitempty"`
	AutoTopUpEnabled       *bool  `json:"autoTopUpEnabled,omitempty"`
}

type Quota struct {
	PlanLabel          string           `json:"planLabel"`
	PlanBadge          string           `json:"planBadge"`
	UnifiedBilling     bool             `json:"unifiedBilling,omitempty"`
	AllowancePeriod    string           `json:"allowancePeriod"` // weekly | monthly
	AllowanceResetAt   int64            `json:"allowanceResetAt,omitempty"`
	UsedPercent        int              `json:"usedPercent"`
	RemainingPercent   int              `json:"remainingPercent"`
	HasUsage           bool             `json:"hasUsage"`
	AutoPercentUsed    *float64         `json:"autoPercentUsed,omitempty"`
	APIPercentUsed     *float64         `json:"apiPercentUsed,omitempty"`
	PlanUsedCents      *int64           `json:"planUsedCents,omitempty"`
	PlanLimitCents     *int64           `json:"planLimitCents,omitempty"`
	OnDemandUsedCents  *int64           `json:"onDemandUsedCents,omitempty"`
	OnDemandLimitCents *int64           `json:"onDemandLimitCents,omitempty"`
	OnDemandEnabled    *bool            `json:"onDemandEnabled,omitempty"`
	IsUnlimited        bool             `json:"isUnlimited,omitempty"`
	Credits            *CreditsSnapshot `json:"credits,omitempty"`
	SandUsage          *SandUsage       `json:"sandUsage,omitempty"`
	UpdatedAt          int64            `json:"updatedAt"`
}

type Payload struct {
	AuthID             string     `json:"authId,omitempty"`
	Name               string     `json:"name,omitempty"`
	MembershipType     string     `json:"membershipType,omitempty"`
	SubscriptionStatus string     `json:"subscriptionStatus,omitempty"`
	SignUpType         string     `json:"signUpType,omitempty"`
	IsEnterprise       bool       `json:"isEnterprise,omitempty"`
	IsTeamMember       bool       `json:"isTeamMember,omitempty"`
	StatusReason       string     `json:"statusReason,omitempty"`
	SandUsage          *SandUsage `json:"sandUsage,omitempty"`
}

type Credentials struct {
	AccessToken  string         `json:"accessToken,omitempty"`
	RefreshToken string         `json:"refreshToken,omitempty"`
	AuthRaw      map[string]any `json:"authRaw,omitempty"`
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
		ID: PlatformID, DisplayName: "Cursor", ShortName: "Cursor", MicroCode: "CR",
		BrandColorLight: "#4F46E5", BrandColorDark: "#818CF8",
		BrandSoftBg: "rgba(79, 70, 229, 0.12)",
		GlyphKind:   "cursor",
		GlyphLayers: []contract.GlyphLayerSpec{{Path: cursorBrandSVG, Opacity: 1.0}},
		GlyphScale:  2.15,
		Subtitle:    "单事务 state.vscdb 切号、Unified/Legacy 套餐与钱包余额、三路云端账单回退同步",
		Order:       70, DefaultPinned: true,
		SupportsOAuth: true, SupportsCheckin: false, SupportsUsage: true, SupportsMulti: true, SupportsTokenKeepalive: true,
		PathKeys: []spi.PathKeySpec{
			{Key: PlatformID, Label: "Cursor 客户端路径"},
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
	title := spi.NonEmptyOr(acc.Identity, spi.NonEmptyOr(acc.DisplayName, spi.NonEmptyOr(pl.Name, pl.AuthID)))
	subtitle := ""
	if name := spi.NonEmptyOr(pl.Name, acc.DisplayName); name != "" && !strings.EqualFold(name, title) {
		subtitle = name
	}
	plan := spi.NonEmptyOr(pl.MembershipType, "Unknown")
	if q != nil && q.PlanLabel != "" {
		plan = q.PlanLabel
	}
	isBanned := hostenv.IsAccountStatusBanned(acc.Status, pl.StatusReason)
	proj := spi.AccountProjection{
		ID: acc.ID, Platform: PlatformID, Title: title, Subtitle: subtitle,
		PlanLabel: plan, TierKey: spi.NormalizeTierKey(plan),
		Health: "healthy", Score: 50, PrimaryMetric: "--",
		CanRefresh: true, CanSwitch: !acc.RequiresReauth && !isBanned,
		EligibleForAuto: !acc.RequiresReauth && !isBanned && acc.Status != "disabled",
		SearchHaystack:  strings.ToLower(strings.Join([]string{acc.Identity, pl.Name, pl.AuthID, pl.MembershipType, plan, acc.Notes, strings.Join(acc.Tags, " ")}, " ")),
	}
	if isBanned {
		proj.Health, proj.Score = "abnormal", -100
		proj.StatusWarning = spi.NonEmptyOr(pl.StatusReason, "账号状态异常")
	} else if acc.RequiresReauth {
		proj.Health, proj.Score = "abnormal", -100
		proj.StatusWarning = spi.NonEmptyOr(acc.ReauthReason, "会话已登出，请重新登录")
	} else if acc.QuotaError != "" {
		proj.StatusWarning = acc.QuotaError
	}
	if q != nil && q.HasUsage {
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
		periodLbl := "月度"
		if q.AllowancePeriod == "weekly" {
			periodLbl = "每周"
		}
		proj.PrimaryMetric = fmt.Sprintf("%d%%", rem)
		if q.PlanUsedCents != nil && q.PlanLimitCents != nil && *q.PlanLimitCents > 0 {
			proj.PrimaryMetric = fmt.Sprintf("$%.1f/$%.0f", float64(*q.PlanUsedCents)/100.0, float64(*q.PlanLimitCents)/100.0)
		}
		proj.QuotaChips = append(proj.QuotaChips, spi.QuotaChip{
			Key: "plan", Label: periodLbl, Percentage: rem, ValueText: proj.PrimaryMetric, Tone: tone,
		})
		if q.Credits != nil && q.Credits.BalanceCents != nil {
			proj.QuotaChips = append(proj.QuotaChips, spi.QuotaChip{
				Key: "wallet", Label: "余额", Percentage: 100,
				ValueText: fmt.Sprintf("$%.2f", float64(*q.Credits.BalanceCents)/100.0), Tone: "accent",
			})
		}
		if q.AllowanceResetAt > nowMs {
			proj.ResetAtMs = q.AllowanceResetAt
			proj.ResetHint = hostenv.FormatShortResetDuration(q.AllowanceResetAt - nowMs)
		}
	}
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
	pl := decodePayload(acc)
	if hostenv.IsAccountStatusBanned(acc.Status, pl.StatusReason) {
		return false
	}
	return !acc.RequiresReauth && acc.Status != "disabled"
}
