package zed

import (
	"context"
	"encoding/json"
	"fmt"
	"runtime"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/platform"
)

const (
	PlatformID = "zed"

	defaultSignInBase = "https://zed.dev"
	defaultCloudBase  = "https://cloud.zed.dev"
	winCredTarget     = "zed:url=https://zed.dev"

	// 24x24 Zed geometric Z frame emblem (even-odd compatible for taskbar rasterizer).
	zedBrandSVG = "M4 4H20V7.2L10.2 16.8H20V20H4V16.8L13.8 7.2H4V4Z"
)

// zedCredSpec 返回跨平台 Zed 官方凭据库定位符：
// Windows 使用 Credential Manager 键 "zed:url=https://zed.dev"；macOS 使用 internet-password（写前自动清理同 service 旧 user_id）；Linux 使用 Secret Service url/service="https://zed.dev"。
func zedCredSpec(userID string) platform.CredentialSpec {
	return platform.CredentialSpec{
		Service:                 defaultSignInBase,
		Account:                 strings.TrimSpace(userID),
		WindowsTarget:           winCredTarget,
		Kind:                    platform.CredentialKindInternet,
		ClearServiceBeforeWrite: true,
	}
}

func zedCredTarget() string {
	if runtime.GOOS == "windows" {
		return winCredTarget
	}
	return defaultSignInBase
}

type Payload struct {
	UserID             string `json:"userId,omitempty"`
	GitHubLogin        string `json:"githubLogin,omitempty"`
	DisplayName        string `json:"displayName,omitempty"`
	AvatarURL          string `json:"avatarUrl,omitempty"`
	PlanRaw            string `json:"planRaw,omitempty"`
	SubscriptionStatus string `json:"subscriptionStatus,omitempty"`
	HasOverdueInvoices bool   `json:"hasOverdueInvoices,omitempty"`
	BillingPortalURL   string `json:"billingPortalUrl,omitempty"`
}

type Credentials struct {
	UserID      string `json:"userId,omitempty"`
	AccessToken string `json:"accessToken,omitempty"`
}

type Quota struct {
	Plan                        string `json:"plan"`
	TokenSpendUsedCents         int64  `json:"tokenSpendUsedCents,omitempty"`
	TokenSpendLimitCents        int64  `json:"tokenSpendLimitCents,omitempty"`
	TokenSpendRemainingCents    int64  `json:"tokenSpendRemainingCents,omitempty"`
	HasTokenSpend               bool   `json:"hasTokenSpend"`
	TokenSpendPercent           int    `json:"tokenSpendPercent"`
	EditPredictionsUsed         int64  `json:"editPredictionsUsed,omitempty"`
	EditPredictionsLimitRaw     string `json:"editPredictionsLimitRaw,omitempty"`
	EditPredictionsRemainingRaw string `json:"editPredictionsRemainingRaw,omitempty"`
	HasEditPredictions          bool   `json:"hasEditPredictions"`
	EditPredictionsPercent      int    `json:"editPredictionsPercent"`
	EditPredictionsUnlimited    bool   `json:"editPredictionsUnlimited,omitempty"`
	RemainingPercent            int    `json:"remainingPercent"`
	IsUnlimited                 bool   `json:"isUnlimited,omitempty"`
	HasUsage                    bool   `json:"hasUsage"`
	BillingPeriodStartMs        int64  `json:"billingPeriodStartMs,omitempty"`
	BillingPeriodEndMs          int64  `json:"billingPeriodEndMs,omitempty"`
	SpendingLimitCents          int64  `json:"spendingLimitCents,omitempty"`
	UpdatedAt                   int64  `json:"updatedAt"`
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
		ID:              PlatformID,
		DisplayName:     "Zed",
		ShortName:       "Zed",
		MicroCode:       "ZD",
		BrandColorLight: "#084CCF",
		BrandColorDark:  "#5B9AFF",
		BrandSoftBg:     "rgba(8, 76, 207, 0.12)",
		GlyphKind:       "zed",
		GlyphLayers:     []contract.GlyphLayerSpec{{Path: zedBrandSVG, Opacity: 1.0}},
		GlyphScale:      2.1,
		Subtitle:        i18n.T("zed.manifestDescription"),
		Order:           90,
		DefaultPinned:   false,
		SupportsOAuth:   true,
		SupportsMulti:   false,
		PathKeys:        []spi.PathKeySpec{{Key: PlatformID, Label: i18n.T("zed.clientPathLabel")}},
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

func normalizePlanLabel(raw string) string {
	low := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case strings.Contains(low, "enterprise"):
		return "ENTERPRISE"
	case strings.Contains(low, "business") || strings.Contains(low, "team"):
		return "TEAM"
	case strings.Contains(low, "trial"):
		return "TRIAL"
	case strings.Contains(low, "pro"):
		return "PRO"
	case low == "" || strings.Contains(low, "free"):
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
	title := spi.NonEmptyOr(pl.GitHubLogin, spi.NonEmptyOr(acc.DisplayName, acc.Identity))
	subtitle := pl.DisplayName
	if subtitle == title {
		subtitle = ""
	}
	planRaw := pl.PlanRaw
	if q != nil && strings.TrimSpace(q.Plan) != "" {
		planRaw = q.Plan
	}
	plan := normalizePlanLabel(planRaw)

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
		CanRefresh:      true,
		CanSwitch:       !acc.RequiresReauth && acc.Status != "banned",
		EligibleForAuto: !acc.RequiresReauth && acc.Status != "disabled" && acc.Status != "banned",
		SearchHaystack: strings.ToLower(strings.Join([]string{
			acc.Identity, pl.GitHubLogin, pl.DisplayName, pl.UserID, plan, acc.Notes, strings.Join(acc.Tags, " "),
		}, " ")),
	}
	if acc.RequiresReauth {
		proj.Health, proj.Score = "abnormal", -100
		proj.StatusWarning = spi.NonEmptyOr(acc.ReauthReason, i18n.T("zed.authExpiredRelogin"))
	} else if pl.HasOverdueInvoices {
		proj.Health, proj.Score = "abnormal", -100
		proj.StatusWarning = i18n.T("zed.overdueBilling")
	} else if acc.QuotaError != "" {
		proj.StatusWarning = acc.QuotaError
	}
	if q != nil {
		applyZedUsageProjection(&proj, q, nowMs)
	}
	return proj
}

func applyZedUsageProjection(proj *spi.AccountProjection, q *Quota, nowMs int64) {
	var resetHint string
	if q.BillingPeriodEndMs > nowMs {
		proj.ResetAtMs = q.BillingPeriodEndMs
		resetHint = hostenv.FormatShortResetDuration(q.BillingPeriodEndMs - nowMs)
		proj.ResetHint = resetHint
	}
	if q.IsUnlimited {
		proj.Unlimited = true
		proj.RemainingPct = hostenv.IntPtr(100)
		proj.Score = 100
		proj.PrimaryMetric = i18n.T("zed.labelUnlimited")
		proj.QuotaChips = append(proj.QuotaChips, spi.QuotaChip{
			Key: "zed", Label: i18n.T("zed.labelQuota"), Percentage: 100, ValueText: i18n.T("zed.labelUnlimited"), ResetAtMs: q.BillingPeriodEndMs, ResetHint: resetHint, Tone: "success",
		})
		return
	}
	if !q.HasUsage {
		return
	}
	rem := hostenv.ClampQuotaInt(q.RemainingPercent)
	proj.RemainingPct = hostenv.IntPtr(rem)
	proj.Score = float64(rem)
	proj.PrimaryMetric = fmt.Sprintf("%d%%", rem)
	if q.HasTokenSpend && q.TokenSpendLimitCents > 0 {
		pct := hostenv.ClampQuotaInt(q.TokenSpendPercent)
		proj.QuotaChips = append(proj.QuotaChips, spi.QuotaChip{
			Key: "token_spend", Label: "Spend", Percentage: pct, ValueText: fmt.Sprintf("%d%%", pct),
			ResetAtMs: q.BillingPeriodEndMs, ResetHint: resetHint, Tone: zedQuotaTone(pct),
		})
	}
	if q.HasEditPredictions {
		pct := hostenv.ClampQuotaInt(q.EditPredictionsPercent)
		valText := fmt.Sprintf("%d%%", pct)
		tone := zedQuotaTone(pct)
		if q.EditPredictionsUnlimited {
			pct, valText, tone = 100, i18n.T("zed.labelInfinite"), "success"
		}
		proj.QuotaChips = append(proj.QuotaChips, spi.QuotaChip{
			Key: "edit_predictions", Label: i18n.T("zed.labelCompletions"), Percentage: pct, ValueText: valText,
			ResetAtMs: q.BillingPeriodEndMs, ResetHint: resetHint, Tone: tone,
		})
	}
}

func zedQuotaTone(pct int) string {
	if pct < 15 {
		return "danger"
	}
	if pct < 35 {
		return "warning"
	}
	return "success"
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
