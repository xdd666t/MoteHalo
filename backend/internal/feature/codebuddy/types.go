package codebuddy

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
	"motehalo/backend/internal/feature/codebuddy/session"
	"motehalo/backend/internal/feature/codebuddy/wxide"
)

const (
	PlatformID      = "codebuddy"
	PartitionCN     = session.PartitionCN
	PartitionGlobal = session.PartitionGlobal

	defaultCNBaseURL     = session.DefaultCNBaseURL
	defaultGlobalBaseURL = session.DefaultGlobalBaseURL
	codebuddyAPIPrefix   = "/v2/plugin"
	codebuddySecretExtID = "tencent-cloud.coding-copilot"
	codebuddyCNSecretKey = session.CNSecretKey
	codebuddyGLSecretKey = session.GLSecretKey
	codebuddyBrowserUA   = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/147.0.0.0 Safari/537.36"

	// 24x24 CodeBuddy code-brackets & spark emblem.
	codebuddyBrandSVG = "M8.8 6.2L3 12L8.8 17.8L10.9 15.7L7.2 12L10.9 8.3L8.8 6.2ZM15.2 6.2L13.1 8.3L16.8 12L13.1 15.7L15.2 17.8L21 12L15.2 6.2ZM12 9.4L10.4 12L12 14.6L13.6 12L12 9.4Z"
)

type partitionSpec = session.PartitionSpec

var (
	NormalizePartition = session.NormalizePartition
	specForPartition   = session.SpecForPartition
)

type CheckinInfo = wxide.CheckinInfo

type Payload struct {
	Partition        string       `json:"partition"` // codebuddy_cn | codebuddy
	Email            string       `json:"email,omitempty"`
	UID              string       `json:"uid,omitempty"`
	Nickname         string       `json:"nickname,omitempty"`
	EnterpriseID     string       `json:"enterpriseId,omitempty"`
	EnterpriseName   string       `json:"enterpriseName,omitempty"`
	Domain           string       `json:"domain,omitempty"`
	TokenType        string       `json:"tokenType,omitempty"`
	ExpiresAt        int64        `json:"expiresAt,omitempty"`
	PlanType         string       `json:"planType,omitempty"`
	PaymentType      string       `json:"paymentType,omitempty"`
	DosageNotifyCode string       `json:"dosageNotifyCode,omitempty"`
	DosageNotifyZh   string       `json:"dosageNotifyZh,omitempty"`
	Checkin          *CheckinInfo `json:"checkin,omitempty"`
}

type Credentials struct {
	AccessToken  string `json:"accessToken,omitempty"`
	RefreshToken string `json:"refreshToken,omitempty"`
}

type (
	ResourcePackage = wxide.ResourcePackage
	CreditGroup     = wxide.CreditGroup
	Quota           = wxide.Quota
)

var (
	formatPlanLabel              = wxide.FormatPlanLabel
	buildCodeBuddyQuotaFromItems = wxide.BuildQuotaFromItems
	extractResourceAccounts      = wxide.ExtractResourceAccounts
)

type AutoCheckinConfig struct {
	Enabled   bool   `json:"enabled"`
	StartTime string `json:"startTime"`
	EndTime   string `json:"endTime"`
}

type Settings struct {
	AutoSwitch            spi.PercentAutoSwitchConfig `json:"autoSwitch"`
	AutoCheckin           AutoCheckinConfig           `json:"autoCheckin"`
	SyncCLIOnSwitch       bool                        `json:"syncCliOnSwitch"`
	SyncVSCodeExtOnSwitch bool                        `json:"syncVscodeExtOnSwitch"`
	SyncJetBrainsOnSwitch bool                        `json:"syncJetbrainsOnSwitch"`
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
		ID:              PlatformID,
		DisplayName:     "CodeBuddy",
		ShortName:       "CodeBuddy",
		MicroCode:       "CB",
		BrandColorLight: "#0052D9",
		BrandColorDark:  "#4F8CFF",
		BrandSoftBg:     "rgba(0, 82, 217, 0.12)",
		GlyphKind:       "codebuddy",
		GlyphLayers:     []contract.GlyphLayerSpec{{Path: codebuddyBrandSVG, Opacity: 1.0}},
		GlyphScale:      2.15,
		Subtitle:        i18n.T("codebuddy.descriptorSubtitle"),
		Order:           100,
		DefaultPinned:   false,
		SupportsOAuth:          true,
		SupportsCheckin:        true,
		SupportsMulti:          true,
		SupportsTokenKeepalive: true,
		DefaultCurrency:        "CNY",
		Partitions: []spi.PathKeySpec{
			{Key: PartitionCN, Label: "CodeBuddy CN"},
			{Key: PartitionGlobal, Label: "CodeBuddy Global"},
		},
		PathKeys: []spi.PathKeySpec{
			{Key: PartitionCN, Label: i18n.T("codebuddy.pathKeyCN")},
			{Key: PartitionGlobal, Label: i18n.T("codebuddy.pathKeyGlobal")},
			{Key: "codebuddy_cli", Label: "CodeBuddy Code CLI (cbc)"},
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
	if pl.Partition == "" {
		pl.Partition = NormalizePartition(acc.PartitionKey)
	} else {
		pl.Partition = NormalizePartition(pl.Partition)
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
	part := pl.Partition
	spec := specForPartition(part)

	title := spi.NonEmptyOr(pl.Nickname, spi.NonEmptyOr(pl.Email, spi.NonEmptyOr(acc.DisplayName, acc.Identity)))
	subtitle := pl.Email
	if subtitle == title {
		subtitle = pl.EnterpriseName
	}
	isEnt := pl.EnterpriseID != "" || (q != nil && q.IsEnterprise)
	rawPlan := pl.PlanType
	if q != nil && q.Plan != "" {
		rawPlan = q.Plan
	}
	plan := formatPlanLabel(rawPlan, isEnt)

	proj := spi.AccountProjection{
		ID:              acc.ID,
		Platform:        PlatformID,
		PartitionKey:    part,
		Title:           title,
		Subtitle:        subtitle,
		PlanLabel:       plan,
		TierKey:         spi.NormalizeTierKey(plan),
		Health:          "healthy",
		Score:           50,
		PrimaryMetric:   "--",
		CanRefresh:      true,
		CanSwitch:       !acc.RequiresReauth && acc.Status != "banned",
		CanCheckin:      spec.IsCN,
		CheckedInToday:  spec.IsCN && pl.Checkin != nil && pl.Checkin.CheckedInToday,
		EligibleForAuto: !acc.RequiresReauth && acc.Status != "disabled" && acc.Status != "banned",
		SearchHaystack: strings.ToLower(strings.Join([]string{
			acc.Identity, pl.Email, pl.Nickname, pl.UID, pl.EnterpriseName, plan, part, spec.DisplayName, acc.Notes, strings.Join(acc.Tags, " "),
		}, " ")),
	}
	if acc.RequiresReauth {
		proj.Health, proj.Score = "abnormal", -100
		proj.StatusWarning = spi.NonEmptyOr(acc.ReauthReason, i18n.T("codebuddy.loginExpiredReauth"))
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
		proj.PrimaryMetric = i18n.T("codebuddy.unlimited")
		proj.QuotaChips = append(proj.QuotaChips, spi.QuotaChip{
			Key: "credits", Label: spec.DisplayName, Percentage: 100, ValueText: i18n.T("codebuddy.unlimited"), ResetAtMs: q.ResetAtMs, ResetHint: resetHint, Tone: "success",
		})
		return proj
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
		proj.QuotaChips = append(proj.QuotaChips, spi.QuotaChip{
			Key: "credits", Label: i18n.T("codebuddy.creditsLabel"), Percentage: rem, ValueText: fmt.Sprintf("%d%%", rem),
			ResetAtMs: q.ResetAtMs, ResetHint: resetHint, Tone: tone,
		})
		if q.Expiring24h > 0 {
			proj.ExpiringSoon = true
		}
	}
	if !q.DosageNormal && q.DosageMessage != "" && proj.StatusWarning == "" {
		proj.StatusWarning = q.DosageMessage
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
