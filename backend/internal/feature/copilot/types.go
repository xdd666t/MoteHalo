package copilot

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
	PlatformID = "copilot"

	defaultGitHubAPIBase   = "https://api.github.com"
	defaultGitHubOAuthBase = "https://github.com"
	defaultDeviceClientID  = "Iv1.b507a08c87ecfe98"
	githubAPIVersion       = "2025-04-01"
	copilotUserAgent       = "MoteHalo-Copilot-Client/1.0"

	vscodeGitHubAuthExtID     = "vscode.github-authentication"
	vscodeGitHubAuthSecretKey = "github.auth"
	vscodeCopilotCurrentKey   = "github.copilot-github"

	// 24x24 GitHub Copilot visor/goggles glyph (even-odd compatible for taskbar rasterizer).
	copilotBrandSVG = "M12 3C7.2 3 3.6 5.6 2.4 9.2L1.2 12.2C.9 13 1.4 13.8 2.2 13.9L3.6 14.1C4.4 17.5 7.7 20 12 20C16.3 20 19.6 17.5 20.4 14.1L21.8 13.9C22.6 13.8 23.1 13 22.8 12.2L21.6 9.2C20.4 5.6 16.8 3 12 3ZM7.6 10.2C9.2 10.2 10.5 11.4 10.5 13C10.5 14.6 9.2 15.8 7.6 15.8C6 15.8 4.8 14.6 4.8 13C4.8 11.4 6 10.2 7.6 10.2ZM16.4 10.2C18 10.2 19.2 11.4 19.2 13C19.2 14.6 18 15.8 16.4 15.8C14.8 15.8 13.5 14.6 13.5 13C13.5 11.4 14.8 10.2 16.4 10.2ZM7.6 11.8C7 11.8 6.5 12.3 6.5 13C6.5 13.7 7 14.2 7.6 14.2C8.2 14.2 8.7 13.7 8.7 13C8.7 12.3 8.2 11.8 7.6 11.8ZM16.4 11.8C15.8 11.8 15.3 12.3 15.3 13C15.3 13.7 15.8 14.2 16.4 14.2C17 14.2 17.5 13.7 17.5 13C17.5 12.3 17 11.8 16.4 11.8Z"
)

type Payload struct {
	GitHubLogin       string `json:"githubLogin,omitempty"`
	GitHubID          int64  `json:"githubId,omitempty"`
	GitHubName        string `json:"githubName,omitempty"`
	GitHubEmail       string `json:"githubEmail,omitempty"`
	TokenType         string `json:"tokenType,omitempty"`
	Scope             string `json:"scope,omitempty"`
	CopilotPlan       string `json:"copilotPlan,omitempty"`
	ChatEnabled       *bool  `json:"chatEnabled,omitempty"`
	TokenBasedBilling *bool  `json:"tokenBasedBilling,omitempty"`
}

type Credentials struct {
	GitHubAccessToken string         `json:"githubAccessToken,omitempty"`
	CopilotToken      string         `json:"copilotToken,omitempty"`
	CopilotExpiresAt  int64          `json:"copilotExpiresAt,omitempty"`
	CopilotRefreshIn  int64          `json:"copilotRefreshIn,omitempty"`
	QuotaSnapshotsRaw map[string]any `json:"quotaSnapshotsRaw,omitempty"`
	LimitedQuotasRaw  map[string]any `json:"limitedQuotasRaw,omitempty"`
	QuotaResetDateRaw string         `json:"quotaResetDateRaw,omitempty"`
	LimitedResetDate  int64          `json:"limitedResetDate,omitempty"`
}

type QuotaMetric struct {
	Key        string  `json:"key"`
	Label      string  `json:"label"`
	Remaining  float64 `json:"remaining,omitempty"`
	Total      float64 `json:"total,omitempty"`
	Percentage int     `json:"percentage"`
	Unlimited  bool    `json:"unlimited,omitempty"`
	HasData    bool    `json:"hasData"`
}

type Quota struct {
	Plan              string      `json:"plan"`
	ChatEnabled       bool        `json:"chatEnabled"`
	TokenBasedBilling bool        `json:"tokenBasedBilling,omitempty"`
	Premium           QuotaMetric `json:"premium"`
	Chat              QuotaMetric `json:"chat"`
	Inline            QuotaMetric `json:"inline"`
	RemainingPercent  int         `json:"remainingPercent"`
	IsUnlimited       bool        `json:"isUnlimited,omitempty"`
	HasUsage          bool        `json:"hasUsage"`
	ResetAtMs         int64       `json:"resetAtMs,omitempty"`
	ResetDateRaw      string      `json:"resetDateRaw,omitempty"`
	UpdatedAt         int64       `json:"updatedAt"`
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
		ID:              PlatformID,
		DisplayName:     "GitHub Copilot",
		ShortName:       "Copilot",
		MicroCode:       "GH",
		BrandColorLight: "#0969DA",
		BrandColorDark:  "#58A6FF",
		BrandSoftBg:     "rgba(9, 105, 218, 0.12)",
		GlyphKind:       "copilot",
		GlyphLayers:     []contract.GlyphLayerSpec{{Path: copilotBrandSVG, Opacity: 1.0}},
		GlyphScale:      2.1,
		Subtitle:        i18n.T("copilot.manifestDescription"),
		Order:           80,
		DefaultPinned:   false,
		SupportsOAuth:          true,
		SupportsMulti:          true,
		SupportsTokenKeepalive: true,
		PathKeys:        []spi.PathKeySpec{{Key: PlatformID, Label: i18n.T("copilot.clientPathLabel")}},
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

func formatCopilotPlanLabel(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "FREE"
	}
	low := strings.ToLower(s)
	switch {
	case strings.Contains(low, "enterprise"):
		return "ENTERPRISE"
	case strings.Contains(low, "business"):
		return "BUSINESS"
	case strings.Contains(low, "pro_plus"), strings.Contains(low, "pro+"):
		return "PRO+"
	case strings.Contains(low, "individual_pro"), strings.Contains(low, "pro"), low == "individual":
		return "PRO"
	case strings.Contains(low, "free_limited"), strings.Contains(low, "free"):
		return "FREE"
	default:
		return strings.ToUpper(s)
	}
}

func (p *Plugin) ProjectAccount(acc spi.StoredAccount, nowMs int64) spi.AccountProjection {
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	pl := decodePayload(acc)
	q := decodeQuota(acc)
	title := spi.NonEmptyOr(pl.GitHubLogin, spi.NonEmptyOr(acc.DisplayName, acc.Identity))
	subtitle := spi.NonEmptyOr(pl.GitHubEmail, pl.GitHubName)
	if subtitle == title {
		subtitle = ""
	}
	rawPlan := pl.CopilotPlan
	if q != nil && q.Plan != "" {
		rawPlan = q.Plan
	}
	plan := formatCopilotPlanLabel(rawPlan)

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
			acc.Identity, pl.GitHubLogin, pl.GitHubEmail, pl.GitHubName, plan, acc.Notes, strings.Join(acc.Tags, " "),
		}, " ")),
	}
	if acc.RequiresReauth {
		proj.Health, proj.Score = "abnormal", -100
		proj.StatusWarning = spi.NonEmptyOr(acc.ReauthReason, i18n.T("copilot.githubAuthExpiredRelogin"))
	} else if acc.QuotaError != "" {
		proj.StatusWarning = acc.QuotaError
	}
	if q == nil {
		return proj
	}

	var resetHint string
	if q.ResetAtMs > nowMs {
		proj.ResetAtMs = q.ResetAtMs
		resetHint = hostenv.FormatShortResetDuration(q.ResetAtMs - nowMs)
		proj.ResetHint = resetHint
	}
	if q.IsUnlimited {
		proj.Unlimited = true
		proj.RemainingPct = hostenv.IntPtr(100)
		proj.Score = 100
		proj.PrimaryMetric = i18n.T("copilot.labelUnlimited")
		proj.QuotaChips = append(proj.QuotaChips, spi.QuotaChip{
			Key: "copilot", Label: i18n.T("copilot.labelQuota"), Percentage: 100, ValueText: i18n.T("copilot.labelUnlimited"), ResetAtMs: q.ResetAtMs, ResetHint: resetHint, Tone: "success",
		})
		return proj
	}
	if q.HasUsage {
		applyCopilotUsageProjection(&proj, q, resetHint)
	}
	return proj
}

func applyCopilotUsageProjection(proj *spi.AccountProjection, q *Quota, resetHint string) {
	rem := hostenv.ClampQuotaInt(q.RemainingPercent)
	proj.RemainingPct = hostenv.IntPtr(rem)
	proj.Score = float64(rem)
	proj.PrimaryMetric = fmt.Sprintf("%d%%", rem)
	for _, m := range []QuotaMetric{q.Premium, q.Chat, q.Inline} {
		if chip, ok := buildCopilotMetricChip(m, q.ResetAtMs, resetHint); ok {
			proj.QuotaChips = append(proj.QuotaChips, chip)
		}
	}
	if len(proj.QuotaChips) == 0 {
		proj.QuotaChips = append(proj.QuotaChips, spi.QuotaChip{
			Key: "quota", Label: i18n.T("copilot.labelQuota"), Percentage: rem, ValueText: proj.PrimaryMetric,
			ResetAtMs: q.ResetAtMs, ResetHint: resetHint, Tone: copilotQuotaTone(rem),
		})
	}
}

func buildCopilotMetricChip(m QuotaMetric, resetAtMs int64, resetHint string) (spi.QuotaChip, bool) {
	if !m.HasData {
		return spi.QuotaChip{}, false
	}
	pct := hostenv.ClampQuotaInt(m.Percentage)
	valText := fmt.Sprintf("%d%%", pct)
	tone := copilotQuotaTone(pct)
	if m.Unlimited {
		pct, valText, tone = 100, i18n.T("copilot.labelInfinite"), "success"
	}
	return spi.QuotaChip{
		Key: m.Key, Label: m.Label, Percentage: pct, ValueText: valText,
		ResetAtMs: resetAtMs, ResetHint: resetHint, Tone: tone,
	}, true
}

func copilotQuotaTone(pct int) string {
	switch {
	case pct < 15:
		return "danger"
	case pct < 35:
		return "warning"
	default:
		return "success"
	}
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
