package codebuddy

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
	PlatformID      = "codebuddy"
	PartitionCN     = "codebuddy_cn"
	PartitionGlobal = "codebuddy"

	defaultCNBaseURL     = "https://www.codebuddy.cn"
	defaultGlobalBaseURL = "https://www.codebuddy.ai"
	codebuddyAPIPrefix   = "/v2/plugin"
	codebuddySecretExtID = "tencent-cloud.coding-copilot"
	codebuddyCNSecretKey = "planning-genie.new.accessTokencn"
	codebuddyGLSecretKey = "planning-genie.new.accessToken"
	codebuddyBrowserUA   = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/147.0.0.0 Safari/537.36"

	// 24x24 CodeBuddy code-brackets & spark emblem.
	codebuddyBrandSVG = "M8.8 6.2L3 12L8.8 17.8L10.9 15.7L7.2 12L10.9 8.3L8.8 6.2ZM15.2 6.2L13.1 8.3L16.8 12L13.1 15.7L15.2 17.8L21 12L15.2 6.2ZM12 9.4L10.4 12L12 14.6L13.6 12L12 9.4Z"
)

type partitionSpec struct {
	Key            string
	DisplayName    string
	DefaultBaseURL string
	DataDirName    string
	SecretKey      string
	ClientID       string
	WindowsExes      []string
	MacAppFilters    []string
	SafeStorageHints []string
	IsCN             bool
}

func NormalizePartition(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case PartitionGlobal, "global", "intl", "international", "en", "ai", "codebuddy_ai":
		return PartitionGlobal
	default:
		return PartitionCN
	}
}

func specForPartition(part string) partitionSpec {
	if NormalizePartition(part) == PartitionCN {
		return partitionSpec{
			Key:              PartitionCN,
			DisplayName:      "CodeBuddy CN",
			DefaultBaseURL:   defaultCNBaseURL,
			DataDirName:      "CodeBuddy CN",
			SecretKey:        codebuddyCNSecretKey,
			ClientID:         "Tencent-Cloud.genie-ide-cn",
			WindowsExes:      []string{"CodeBuddy CN.exe", "CodeBuddyCN.exe"},
			MacAppFilters:    []string{"CodeBuddy CN.app/", "CodeBuddyCN.app/"},
			SafeStorageHints: []string{"CodeBuddy CN", "CodeBuddyCN"},
			IsCN:             true,
		}
	}
	return partitionSpec{
		Key:              PartitionGlobal,
		DisplayName:      "CodeBuddy Global",
		DefaultBaseURL:   defaultGlobalBaseURL,
		DataDirName:      "CodeBuddy",
		SecretKey:        codebuddyGLSecretKey,
		ClientID:         "Tencent-Cloud.genie-ide",
		WindowsExes:      []string{"CodeBuddy.exe"},
		MacAppFilters:    []string{"CodeBuddy.app/", "CodeBuddy IDE.app/"},
		SafeStorageHints: []string{"CodeBuddy", "CodeBuddy IDE"},
		IsCN:             false,
	}
}

type CheckinInfo struct {
	CheckedInToday    bool   `json:"checkedInToday"`
	Active            bool   `json:"active"`
	StreakDays        int64  `json:"streakDays,omitempty"`
	DailyCredit       int64  `json:"dailyCredit,omitempty"`
	TodayCredit       int64  `json:"todayCredit,omitempty"`
	NextStreakDay     int64  `json:"nextStreakDay,omitempty"`
	StreakBonusCredit int64  `json:"streakBonusCredit,omitempty"`
	LastCheckinAt     int64  `json:"lastCheckinAt,omitempty"`
	LastMessage       string `json:"lastMessage,omitempty"`
}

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

type ResourcePackage struct {
	Code      string  `json:"code"`
	Name      string  `json:"name"`
	Total     float64 `json:"total"`
	Used      float64 `json:"used"`
	Remaining float64 `json:"remaining"`
	Unlimited bool    `json:"unlimited,omitempty"`
	ExpireAt  int64   `json:"expireAt,omitempty"`
}

type CreditGroup struct {
	Key        string  `json:"key"`
	Label      string  `json:"label"`
	Total      float64 `json:"total"`
	Used       float64 `json:"used"`
	Remaining  float64 `json:"remaining"`
	Percentage int     `json:"percentage"`
	ExpireAt   int64   `json:"expireAt,omitempty"`
}

type Quota struct {
	Plan             string            `json:"plan"`
	IsEnterprise     bool              `json:"isEnterprise,omitempty"`
	TotalCredits     float64           `json:"totalCredits"`
	UsedCredits      float64           `json:"usedCredits"`
	RemainingCredits float64           `json:"remainingCredits"`
	RemainingPercent int               `json:"remainingPercent"`
	IsUnlimited      bool              `json:"isUnlimited,omitempty"`
	HasUsage         bool              `json:"hasUsage"`
	ResetAtMs        int64             `json:"resetAtMs,omitempty"`
	Packages         []ResourcePackage `json:"packages,omitempty"`
	Groups           []CreditGroup     `json:"groups,omitempty"`
	PaymentType      string            `json:"paymentType,omitempty"`
	DosageNormal     bool              `json:"dosageNormal,omitempty"`
	DosageMessage    string            `json:"dosageMessage,omitempty"`
	Expiring24h      float64           `json:"expiring24h,omitempty"`
	UpdatedAt        int64             `json:"updatedAt"`
}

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
		Subtitle:        "CodeBuddy 国内版 (CN) / 国际版 (Global) 严格双区隔离、资源包积分监控、CN 每日签到与加密多开",
		Order:           100,
		DefaultPinned:   false,
		SupportsOAuth:          true,
		SupportsCheckin:        true,
		SupportsMulti:          true,
		SupportsTokenKeepalive: true,
		Partitions: []spi.PathKeySpec{
			{Key: PartitionCN, Label: "CodeBuddy CN"},
			{Key: PartitionGlobal, Label: "CodeBuddy Global"},
		},
		PathKeys: []spi.PathKeySpec{
			{Key: PartitionCN, Label: "CodeBuddy CN 客户端路径"},
			{Key: PartitionGlobal, Label: "CodeBuddy 国际版路径"},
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

func formatPlanLabel(raw string, isEnterprise bool) string {
	if isEnterprise {
		return "ENTERPRISE"
	}
	low := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case strings.Contains(low, "enterprise") || strings.Contains(low, "企业"):
		return "ENTERPRISE"
	case strings.Contains(low, "pro"):
		return "PRO"
	case strings.Contains(low, "team") || strings.Contains(low, "business"):
		return "TEAM"
	case strings.Contains(low, "trial") || strings.Contains(low, "体验"):
		return "TRIAL"
	case low == "" || strings.Contains(low, "free") || strings.Contains(low, "免费"):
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
		proj.StatusWarning = spi.NonEmptyOr(acc.ReauthReason, "CodeBuddy 登录态已过期，请重新授权")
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
		proj.PrimaryMetric = "无限制"
		proj.QuotaChips = append(proj.QuotaChips, spi.QuotaChip{
			Key: "credits", Label: spec.DisplayName, Percentage: 100, ValueText: "无限制", ResetAtMs: q.ResetAtMs, ResetHint: resetHint, Tone: "success",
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
			Key: "credits", Label: "积分", Percentage: rem, ValueText: fmt.Sprintf("%d%%", rem),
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
