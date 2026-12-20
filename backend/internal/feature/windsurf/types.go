package windsurf

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/i18n"
)

const (
	PlatformID = "windsurf"

	defaultWebBaseURL       = "https://windsurf.com"
	defaultRegisterBaseURL  = "https://register.windsurf.com"
	defaultSelfServeBaseURL = "https://server.self-serve.windsurf.com"
	defaultLegacyAPIServer  = "https://server.codeium.com"

	windsurfAuthStatusKey      = "windsurfAuthStatus"
	windsurfLoginHintKey       = "codeium.windsurf-windsurf_auth"
	windsurfExtID              = "codeium.windsurf"
	windsurfSecretKey          = "windsurf_auth.sessions"
	windsurfAPIServerSecretKey = "windsurf_auth.apiServerUrl"
	devinAuthExtID             = "codeium.windsurf-auth"
	windsurfOnboardingKey      = "windsurfOnboarding"

	// 24x24 Windsurf wave/sail geometric mark.
	windsurfBrandSVG = "M3 17.5C6.2 12.2 10.6 7.8 18.8 5.2L21 8.4C14.8 10.3 11.4 13.6 8.8 18.2L3 17.5ZM7.8 20C11.2 15.8 14.9 13 21.5 11.4L20.4 15.2C15.9 16.2 13.4 18 11.5 20.8L7.8 20Z"
)

type Payload struct {
	Email        string `json:"email,omitempty"`
	Name         string `json:"name,omitempty"`
	TokenType    string `json:"tokenType,omitempty"` // devin-session | firebase
	APIServerURL string `json:"apiServerUrl,omitempty"`
	PlanName     string `json:"planName,omitempty"`
	DevinAcctID  string `json:"devinAccountId,omitempty"`
	DevinOrgID   string `json:"devinOrgId,omitempty"`
}

type Credentials struct {
	APIKey               string         `json:"apiKey,omitempty"`
	AuthToken            string         `json:"authToken,omitempty"`
	DevinAuth1Token      string         `json:"devinAuth1Token,omitempty"`
	DevinSessionToken    string         `json:"devinSessionToken,omitempty"`
	DevinUserStatusProto string         `json:"devinUserStatusProtoB64,omitempty"`
	AuthStatusRaw        map[string]any `json:"authStatusRaw,omitempty"`
}

type CreditBucket struct {
	Used       float64 `json:"used"`
	Total      float64 `json:"total"`
	Remaining  float64 `json:"remaining"`
	Percentage int     `json:"percentage"`
	Unlimited  bool    `json:"unlimited,omitempty"`
	Present    bool    `json:"present"`
}

type Quota struct {
	PlanName         string       `json:"planName"`
	PromptCredits    CreditBucket `json:"promptCredits"`
	AddOnCredits     CreditBucket `json:"addOnCredits"`
	RemainingPercent int          `json:"remainingPercent"`
	IsUnlimited      bool         `json:"isUnlimited,omitempty"`
	HasUsage         bool         `json:"hasUsage"`
	ResetAtMs        int64        `json:"resetAtMs,omitempty"`
	UpdatedAt        int64        `json:"updatedAt"`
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
		DisplayName:     "Windsurf",
		ShortName:       "Windsurf",
		MicroCode:       "WS",
		BrandColorLight: "#0D9488",
		BrandColorDark:  "#2DD4BF",
		BrandSoftBg:     "rgba(13, 148, 136, 0.12)",
		GlyphKind:       "windsurf",
		GlyphLayers:     []contract.GlyphLayerSpec{{Path: windsurfBrandSVG, Opacity: 1.0}},
		GlyphScale:      2.15,
		Subtitle:        i18n.T("windsurf.manifestDescription"),
		Order:           85,
		DefaultPinned:   false,
		SupportsOAuth:   true,
		SupportsMulti:   true,
		PathKeys:        []spi.PathKeySpec{{Key: PlatformID, Label: i18n.T("windsurf.clientPathLabel")}},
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
	s := strings.TrimSpace(raw)
	if s == "" {
		return "FREE"
	}
	up := strings.ToUpper(s)
	switch {
	case strings.Contains(up, "ENTERPRISE"):
		return "ENTERPRISE"
	case strings.Contains(up, "TEAM"):
		return "TEAM"
	case strings.Contains(up, "ULTIMATE"):
		return "ULTIMATE"
	case strings.Contains(up, "PRO"):
		return "PRO"
	case strings.Contains(up, "TRIAL"):
		return "TRIAL"
	case strings.Contains(up, "FREE"):
		return "FREE"
	default:
		return up
	}
}

func (p *Plugin) ProjectAccount(acc spi.StoredAccount, nowMs int64) spi.AccountProjection {
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	pl := decodePayload(acc)
	q := decodeQuota(acc)
	title := spi.NonEmptyOr(acc.Identity, spi.NonEmptyOr(pl.Email, spi.NonEmptyOr(pl.Name, acc.DisplayName)))
	subtitle := pl.Name
	if subtitle == title {
		subtitle = ""
	}
	if pl.TokenType == "devin-session" {
		if subtitle != "" {
			subtitle += " · Devin"
		} else {
			subtitle = "Devin Auth"
		}
	}
	rawPlan := pl.PlanName
	if q != nil && q.PlanName != "" {
		rawPlan = q.PlanName
	}
	plan := normalizePlanLabel(rawPlan)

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
			acc.Identity, pl.Email, pl.Name, pl.TokenType, plan, acc.Notes, strings.Join(acc.Tags, " "),
		}, " ")),
	}
	if acc.RequiresReauth {
		proj.Health, proj.Score = "abnormal", -100
		proj.StatusWarning = spi.NonEmptyOr(acc.ReauthReason, i18n.T("windsurf.credExpiredRelogin"))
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
		proj.PrimaryMetric = i18n.T("windsurf.labelUnlimited")
		proj.QuotaChips = append(proj.QuotaChips, spi.QuotaChip{
			Key: "prompt", Label: "Prompt", Percentage: 100, ValueText: i18n.T("windsurf.labelInfinite"), ResetAtMs: q.ResetAtMs, ResetHint: resetHint, Tone: "success",
		})
		return proj
	}
	if q.HasUsage {
		rem := hostenv.ClampQuotaInt(q.RemainingPercent)
		proj.RemainingPct = hostenv.IntPtr(rem)
		proj.Score = float64(rem)
		tone := "success"
		if rem < 15 {
			tone = "danger"
		} else if rem < 35 {
			tone = "warning"
		}
		if q.PromptCredits.Present && q.PromptCredits.Total > 0 {
			proj.PrimaryMetric = fmt.Sprintf("%s/%s", hostenv.FormatCompactCredits(q.PromptCredits.Remaining), hostenv.FormatCompactCredits(q.PromptCredits.Total))
		} else {
			proj.PrimaryMetric = fmt.Sprintf("%d%%", rem)
		}
		proj.QuotaChips = append(proj.QuotaChips, spi.QuotaChip{
			Key: "prompt", Label: "Prompt", Percentage: rem, ValueText: proj.PrimaryMetric,
			ResetAtMs: q.ResetAtMs, ResetHint: resetHint, Tone: tone,
		})
		if q.AddOnCredits.Present && q.AddOnCredits.Total > 0 {
			addPct := hostenv.ClampQuotaInt(int(math.Round(math.Max(0, q.AddOnCredits.Remaining) / q.AddOnCredits.Total * 100)))
			proj.QuotaChips = append(proj.QuotaChips, spi.QuotaChip{
				Key: "addon", Label: "Add-on", Percentage: addPct,
				ValueText: fmt.Sprintf("%s/%s", hostenv.FormatCompactCredits(q.AddOnCredits.Remaining), hostenv.FormatCompactCredits(q.AddOnCredits.Total)),
				Tone:      "accent",
			})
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
	return !acc.RequiresReauth && acc.Status != "disabled" && acc.Status != "banned"
}
