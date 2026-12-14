package codex

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/contract"
)

const (
	PlatformID              = "codex"
	codexBrandSVGPath       = "M8.086.457a6.105 6.105 0 013.046-.415c1.333.153 2.521.72 3.564 1.7a.117.117 0 00.107.029c1.408-.346 2.762-.224 4.061.366l.063.03.154.076c1.357.703 2.33 1.77 2.918 3.198.278.679.418 1.388.421 2.126a5.655 5.655 0 01-.18 1.631.167.167 0 00.04.155 5.982 5.982 0 011.578 2.891c.385 1.901-.01 3.615-1.183 5.14l-.182.22a6.063 6.063 0 01-2.934 1.851.162.162 0 00-.108.102c-.255.736-.511 1.364-.987 1.992-1.199 1.582-2.962 2.462-4.948 2.451-1.583-.008-2.986-.587-4.21-1.736a.145.145 0 00-.14-.032c-.518.167-1.04.191-1.604.185a5.924 5.924 0 01-2.595-.622 6.058 6.058 0 01-2.146-1.781c-.203-.269-.404-.522-.551-.821a7.74 7.74 0 01-.495-1.283 6.11 6.11 0 01-.017-3.064.166.166 0 00.008-.074.115.115 0 00-.037-.064 5.958 5.958 0 01-1.38-2.202 5.196 5.196 0 01-.333-1.589 6.915 6.915 0 01.188-2.132c.45-1.484 1.309-2.648 2.577-3.493.282-.188.55-.334.802-.438.286-.12.573-.22.861-.304a.129.129 0 00.087-.087A6.016 6.016 0 015.635 2.31C6.315 1.464 7.132.846 8.086.457zm-.804 7.85a.848.848 0 00-1.473.842l1.694 2.965-1.688 2.848a.849.849 0 001.46.864l1.94-3.272a.849.849 0 00.007-.854l-1.94-3.393zm5.446 6.24a.849.849 0 000 1.695h4.848a.849.849 0 000-1.696h-4.848z"
	codexDeviceLimitMsg     = "账号已触发 OpenAI 设备数量限制（Device limit reached），已自动暂停刷新与切号"
	codexAccountCheckTTL    = 24 * time.Hour
)

// Payload 是 Codex 账号私有公开元数据（存 ai_accounts.payload_json，零凭据）。
type Payload struct {
	AuthMode                string `json:"authMode"` // oauth | apikey
	UserID                  string `json:"userId,omitempty"`
	PlanType                string `json:"planType,omitempty"`
	AccountID               string `json:"accountId,omitempty"`
	OrganizationID          string `json:"organizationId,omitempty"`
	AccountName             string `json:"accountName,omitempty"`
	AccountStructure        string `json:"accountStructure,omitempty"`
	SubscriptionActiveUntil string `json:"subscriptionActiveUntil,omitempty"`
	LastAccountCheckAt      int64  `json:"lastAccountCheckAt,omitempty"`
	APIBaseURL              string `json:"apiBaseUrl,omitempty"`
	APIModel                string `json:"apiModel,omitempty"`
	APIKeyMasked            string `json:"apiKeyMasked,omitempty"`
	TokenGeneration         int64  `json:"tokenGeneration,omitempty"`
	TokenUpdatedAt          int64  `json:"tokenUpdatedAt,omitempty"`
	TokenRevoked            bool   `json:"tokenRevoked,omitempty"`
	DeviceRestricted        bool   `json:"deviceRestricted,omitempty"`
	DeviceRestrictedReason  string `json:"deviceRestrictedReason,omitempty"`
}

// Credentials 是 Codex 账号加密凭据载荷（AES-256-GCM 存 ai_accounts.credentials_sealed）。
type Credentials struct {
	AccessToken  string `json:"accessToken,omitempty"`
	RefreshToken string `json:"refreshToken,omitempty"`
	IDToken      string `json:"idToken,omitempty"`
	APIKey       string `json:"apiKey,omitempty"`
}

// Quota 是 Codex 5h/7d/CodeReview 配额快照（存 ai_accounts.quota_json）。
type Quota struct {
	HourlyPercentage       int                      `json:"hourlyPercentage"`
	HourlyRemotePercentage *int                     `json:"hourlyRemotePercentage,omitempty"`
	HourlyPresent          bool                     `json:"hourlyPresent"`
	HourlyResetAt          int64                    `json:"hourlyResetAt,omitempty"`
	HourlyWindowMinutes    int64                    `json:"hourlyWindowMinutes,omitempty"`
	WeeklyPercentage       int                      `json:"weeklyPercentage"`
	WeeklyUsedPercent      float64                  `json:"weeklyUsedPercent,omitempty"`
	WeeklyRemotePercentage *int                     `json:"weeklyRemotePercentage,omitempty"`
	WeeklyPresent          bool                     `json:"weeklyPresent"`
	WeeklyResetAt          int64                    `json:"weeklyResetAt,omitempty"`
	WeeklyWindowMinutes    int64                    `json:"weeklyWindowMinutes,omitempty"`
	CodeReviewPercentage   int                      `json:"codeReviewPercentage,omitempty"`
	CodeReviewPresent      bool                     `json:"codeReviewPresent,omitempty"`
	ResetCreditsAvailable  int                      `json:"resetCreditsAvailable,omitempty"`
	ResetCredits           []ResetCreditTime        `json:"resetCredits,omitempty"`
	HourlyLive             *spi.LiveQuotaWindowMeta `json:"hourlyLive,omitempty"`
	WeeklyLive             *spi.LiveQuotaWindowMeta `json:"weeklyLive,omitempty"`
	UpdatedAt              int64                    `json:"updatedAt"`
}

// AutoSwitchConfig 是 Codex 专属 5h/7d 双阈值自动切号配置。
type AutoSwitchConfig struct {
	AlertEnabled        bool     `json:"alertEnabled"`
	AutoSwitchEnabled   bool     `json:"autoSwitchEnabled"`
	PrimaryThreshold    int      `json:"primaryThreshold"`
	SecondaryThreshold  int      `json:"secondaryThreshold"`
	ScopeMode             string   `json:"scopeMode"` // all | group | selected
	CandidateGroupID      string   `json:"candidateGroupId,omitempty"`
	CandidateAccountIDs   []string `json:"candidateAccountIds,omitempty"`
	SelectionStrategy     string   `json:"selectionStrategy,omitempty"`     // fefo | max_quota | priority
	ExecutionMode         string   `json:"executionMode,omitempty"`         // turn_boundary | immediate_restart
	CooldownSeconds       int      `json:"cooldownSeconds,omitempty"`       // 10..600, 默认 30
	UrgentBypassCooldown  *bool    `json:"urgentBypassCooldown,omitempty"`  // 默认 true
	MinCandidateRemaining int      `json:"minCandidateRemaining,omitempty"` // 0..95
	FailQuarantineMinutes int      `json:"failQuarantineMinutes,omitempty"` // 1..60, 默认 5
	AutoResumeEnabled     *bool    `json:"autoResumeEnabled,omitempty"`
	AutoResumeMode        string   `json:"autoResumeMode,omitempty"` // auto | direct_only | handoff_only
	AutoResumePrompt      string   `json:"autoResumePrompt,omitempty"`
	AutoResumeMaxRelays   int      `json:"autoResumeMaxRelays,omitempty"`
	AutoResumeIncludeGit  *bool    `json:"autoResumeIncludeGit,omitempty"`
}

const MinCodexSmartRefreshCooldownSec = 90

// CodexSmartRefreshSettings 配置 Codex 消费驱动主动刷新阈值与频率护栏。
type CodexSmartRefreshSettings struct {
	Enabled            bool    `json:"enabled"`
	Drop5hPct          float64 `json:"drop5hPct"`
	DropWeeklyPct      float64 `json:"dropWeeklyPct"`
	MinCooldownSeconds int     `json:"minCooldownSeconds"`
	MaxHourlyRefreshes int     `json:"maxHourlyRefreshes"`
}

// Settings 是 Codex 专属平台设置（存 ai_settings platform="codex"）。
type Settings struct {
	AutoSwitch           AutoSwitchConfig          `json:"autoSwitch"`
	SmartRefresh         CodexSmartRefreshSettings `json:"smartRefresh"`
	RefreshPlanFilter    []string                  `json:"refreshPlanFilter,omitempty"`
	SyncWSL              bool                      `json:"syncWsl"`
	WSLConfigDir         string                    `json:"wslConfigDir,omitempty"`
	RestartAppOnSwitch   bool                      `json:"restartAppOnSwitch"`
	SpecifiedAppPath        string                    `json:"specifiedAppPath,omitempty"`
	SyncOpenCodeOnSwitch    bool                      `json:"syncOpenCodeOnSwitch"`
	RestartOpenCodeOnSwitch bool                      `json:"restartOpenCodeOnSwitch"`
	SyncOpenClawOnSwitch    bool                      `json:"syncOpenClawOnSwitch"`
	SyncHermesOnSwitch      bool                      `json:"syncHermesOnSwitch"`
}

// APIKeyInput 是新增/编辑 Codex API Key 账号的入参。
type APIKeyInput struct {
	ID      string `json:"id,omitempty"`
	Name    string `json:"name,omitempty"`
	APIKey  string `json:"apiKey,omitempty"`
	BaseURL string `json:"baseUrl,omitempty"`
	Model   string `json:"model,omitempty"`
	Notes   string `json:"notes,omitempty"`
}

type Identity struct {
	Email                   string
	UserID                  string
	AccountID               string
	OrganizationID          string
	PlanType                string
	SubscriptionActiveUntil string
}

func DefaultSettings() Settings {
	resumeOn := true
	return Settings{
		AutoSwitch: AutoSwitchConfig{
			PrimaryThreshold:    15,
			SecondaryThreshold:  10,
			ScopeMode:           "all",
			SelectionStrategy: spi.AutoSwitchStrategyFEFO,
			ExecutionMode:     spi.AutoSwitchExecTurnBoundary,
			AutoResumeEnabled: &resumeOn,
		},
		SmartRefresh: CodexSmartRefreshSettings{
			Enabled:            true,
			Drop5hPct:          12,
			DropWeeklyPct:      5,
			MinCooldownSeconds: 180,
			MaxHourlyRefreshes: 10,
		},
	}
}

func NormalizeSettings(in Settings) Settings {
	if in.AutoSwitch.PrimaryThreshold <= 0 || in.AutoSwitch.PrimaryThreshold > 100 {
		in.AutoSwitch.PrimaryThreshold = 15
	}
	if in.AutoSwitch.SecondaryThreshold <= 0 || in.AutoSwitch.SecondaryThreshold > 100 {
		in.AutoSwitch.SecondaryThreshold = 10
	}
	switch strings.ToLower(strings.TrimSpace(in.AutoSwitch.ScopeMode)) {
	case "group", "selected":
		in.AutoSwitch.ScopeMode = strings.ToLower(strings.TrimSpace(in.AutoSwitch.ScopeMode))
	default:
		in.AutoSwitch.ScopeMode = "all"
	}
	in.AutoSwitch.SelectionStrategy = spi.NormalizeAutoSwitchSelectionStrategy(in.AutoSwitch.SelectionStrategy)
	in.AutoSwitch.ExecutionMode = spi.NormalizeAutoSwitchExecutionMode(in.AutoSwitch.ExecutionMode)
	if in.AutoSwitch.AutoResumeEnabled == nil {
		on := true
		in.AutoSwitch.AutoResumeEnabled = &on
	}
	in.AutoSwitch.AutoResumeMode = spi.NormalizeTaskResumeMode(in.AutoSwitch.AutoResumeMode)
	in.AutoSwitch.AutoResumeMaxRelays = spi.ClampTaskResumeMaxRelays(in.AutoSwitch.AutoResumeMaxRelays)
	sr := &in.SmartRefresh
	if sr.Drop5hPct <= 0 {
		sr.Drop5hPct = 12
	} else if sr.Drop5hPct < 2 {
		sr.Drop5hPct = 2
	} else if sr.Drop5hPct > 50 {
		sr.Drop5hPct = 50
	}
	if sr.DropWeeklyPct <= 0 {
		sr.DropWeeklyPct = 5
	} else if sr.DropWeeklyPct < 1 {
		sr.DropWeeklyPct = 1
	} else if sr.DropWeeklyPct > 30 {
		sr.DropWeeklyPct = 30
	}
	if sr.MinCooldownSeconds <= 0 {
		sr.MinCooldownSeconds = 180
	} else if sr.MinCooldownSeconds < MinCodexSmartRefreshCooldownSec {
		sr.MinCooldownSeconds = MinCodexSmartRefreshCooldownSec
	} else if sr.MinCooldownSeconds > 3600 {
		sr.MinCooldownSeconds = 3600
	}
	if sr.MaxHourlyRefreshes <= 0 {
		sr.MaxHourlyRefreshes = 10
	} else if sr.MaxHourlyRefreshes < 4 {
		sr.MaxHourlyRefreshes = 4
	} else if sr.MaxHourlyRefreshes > 30 {
		sr.MaxHourlyRefreshes = 30
	}
	if len(in.RefreshPlanFilter) > 0 {
		seen := make(map[string]struct{}, len(in.RefreshPlanFilter))
		clean := make([]string, 0, len(in.RefreshPlanFilter))
		for _, p := range in.RefreshPlanFilter {
			u := strings.ToUpper(strings.TrimSpace(p))
			switch u {
			case "PRO", "PLUS", "TEAM", "FREE":
				if _, dup := seen[u]; !dup {
					seen[u] = struct{}{}
					clean = append(clean, u)
				}
			}
		}
		in.RefreshPlanFilter = clean
	}
	in.WSLConfigDir = strings.TrimSpace(in.WSLConfigDir)
	in.SpecifiedAppPath = strings.TrimSpace(in.SpecifiedAppPath)
	return in
}

func (p *Plugin) Descriptor() spi.PlatformDescriptor {
	return spi.PlatformDescriptor{
		ID:              PlatformID,
		DisplayName:     "Codex",
		ShortName:       "Codex",
		MicroCode:       "CX",
		BrandColorLight: "#10A37F",
		BrandColorDark:  "#34D399",
		BrandSoftBg:     "rgba(16, 163, 127, 0.12)",
		GlyphKind:       "codex",
		GlyphLayers:     []contract.GlyphLayerSpec{{Path: codexBrandSVGPath, Opacity: 1.0}},
		GlyphScale:      2.15,
		Subtitle:        "OpenAI Codex CLI & Desktop 账号、配额、WSL 同步与多开隔离",
		Order:           10,
		DefaultPinned:   true,
		SupportsOAuth:   true,
		SupportsUsage:   true,
		SupportsLive:    true,
		SupportsWakeup:         true,
		SupportsMulti:          true,
		SupportsTaskResume:     true,
		SupportsTokenKeepalive: true,
		QuotaStrategySettingKeys: []string{"refreshPlanFilter", "smartRefresh"},
		PathKeys: []spi.PathKeySpec{
			{Key: "codex", Label: "Codex Desktop / CLI 路径"},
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
		if entry, ok := p.svc.Store.GetGlobalSettings(ctx).PlatformStrategies[PlatformID]; ok && len(entry.PluginSettings) > 0 {
			_ = json.Unmarshal(entry.PluginSettings, &cfg)
		}
	}
	return NormalizeSettings(cfg)
}

func decodePayload(acc spi.StoredAccount) Payload {
	pl, _ := hostenv.UnmarshalJSON[Payload](acc.Payload)
	if pl.AuthMode == "" {
		pl.AuthMode = "oauth"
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

func effectiveQuota(q *Quota, nowMs int64) (hasH bool, hPct int, hasW bool, wPct int) {
	if q == nil {
		return false, 0, false, 0
	}
	if q.HourlyPresent {
		hasH = true
		hPct = hostenv.ClampQuotaInt(q.HourlyPercentage)
		if q.HourlyResetAt > 0 && nowMs >= q.HourlyResetAt && (q.HourlyLive == nil || !q.HourlyLive.AnchorFromReset) {
			hPct = 100
		}
	}
	if q.WeeklyPresent {
		hasW = true
		wPct = hostenv.ClampQuotaInt(q.WeeklyPercentage)
		if q.WeeklyResetAt > 0 && nowMs >= q.WeeklyResetAt && (q.WeeklyLive == nil || !q.WeeklyLive.AnchorFromReset) {
			wPct = 100
		}
	}
	return hasH, hPct, hasW, wPct
}

func (p *Plugin) ProjectAccount(acc spi.StoredAccount, nowMs int64) spi.AccountProjection {
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	pl := decodePayload(acc)
	q := decodeQuota(acc)
	title := spi.NonEmptyOr(acc.Identity, spi.NonEmptyOr(acc.DisplayName, acc.ID))
	subtitle := strings.TrimSpace(pl.AccountName)
	if subtitle == "" && acc.DisplayName != "" && !strings.EqualFold(acc.DisplayName, title) {
		subtitle = acc.DisplayName
	}
	plan := strings.ToUpper(spi.NonEmptyOr(pl.PlanType, "FREE"))
	if pl.AuthMode == "apikey" {
		plan = "API_KEY"
	}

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
		SearchHaystack:  strings.ToLower(strings.Join([]string{acc.Identity, acc.DisplayName, pl.AccountName, pl.PlanType, pl.APIModel, acc.Notes, strings.Join(acc.Tags, " ")}, " ")),
		CanRefresh:      pl.AuthMode != "apikey" && !pl.DeviceRestricted,
		CanSwitch:       !pl.DeviceRestricted && !pl.TokenRevoked && !acc.RequiresReauth,
		EligibleForAuto: pl.AuthMode != "apikey" && !pl.DeviceRestricted && !pl.TokenRevoked && !acc.RequiresReauth && acc.Status != "disabled" && acc.Status != "banned",
	}

	if pl.AuthMode == "apikey" {
		proj.PrimaryMetric = "API Key"
		proj.SecondaryMetric = spi.NonEmptyOr(pl.APIModel, pl.APIKeyMasked)
		proj.Score = 75
		proj.SecondaryScore = 75
		proj.RecommendReason = "API Key 备用直连"
		proj.QuotaChips = []spi.QuotaChip{{Key: "api", Label: "API", Percentage: -1, ValueText: "Key", Tone: "neutral"}}
		return proj
	}

	if pl.DeviceRestricted {
		proj.Health = "abnormal"
		proj.StatusWarning = spi.NonEmptyOr(pl.DeviceRestrictedReason, codexDeviceLimitMsg)
		proj.Score = -100
	} else if acc.RequiresReauth || pl.TokenRevoked {
		proj.Health = "abnormal"
		proj.StatusWarning = spi.NonEmptyOr(acc.ReauthReason, "授权失效，请重新登录")
		proj.Score = -100
	} else if acc.QuotaError != "" {
		proj.StatusWarning = acc.QuotaError
	}

	hasH, hPct, hasW, wPct := effectiveQuota(q, nowMs)
	if hasH || hasW {
		minPct := 100
		if hasH {
			minPct = hPct
			hint := ""
			if q.HourlyResetAt > nowMs {
				hint = hostenv.FormatShortResetDuration(q.HourlyResetAt - nowMs)
				proj.ResetAtMs = q.HourlyResetAt
				proj.ResetHint = hint
			}
			proj.QuotaChips = append(proj.QuotaChips, spi.QuotaChip{
				Key: "5h", Label: "5h", Percentage: hPct, ValueText: fmt.Sprintf("%d%%", hPct),
				ResetAtMs: q.HourlyResetAt, ResetHint: hint, Tone: toneForPct(hPct), Live: q.HourlyLive,
			})
		}
		if hasW {
			if !hasH || wPct < minPct {
				minPct = wPct
			}
			hint := ""
			if q.WeeklyResetAt > nowMs {
				hint = hostenv.FormatShortResetDuration(q.WeeklyResetAt - nowMs)
				if proj.ResetAtMs == 0 {
					proj.ResetAtMs = q.WeeklyResetAt
					proj.ResetHint = hint
				}
			}
			proj.QuotaChips = append(proj.QuotaChips, spi.QuotaChip{
				Key: "7d", Label: "7d", Percentage: wPct, ValueText: fmt.Sprintf("%d%%", wPct),
				ResetAtMs: q.WeeklyResetAt, ResetHint: hint, Tone: toneForPct(wPct), Live: q.WeeklyLive,
			})
		}
		proj.RemainingPct = hostenv.IntPtr(minPct)
		switch {
		case hasH && hasW:
			proj.PrimaryMetric = fmt.Sprintf("%d%%/%d%%", hPct, wPct)
			proj.Score = float64(hPct)*0.65 + float64(wPct)*0.35
			proj.SecondaryScore = float64(wPct)
			proj.RecommendReason = fmt.Sprintf("5h %d%% · 7d %d%%", hPct, wPct)
		case hasH:
			proj.PrimaryMetric = fmt.Sprintf("5h %d%%", hPct)
			proj.Score = float64(hPct)
			proj.SecondaryScore = float64(hPct)
			proj.RecommendReason = fmt.Sprintf("5h %d%%", hPct)
		case hasW:
			proj.PrimaryMetric = fmt.Sprintf("7d %d%%", wPct)
			proj.Score = float64(wPct)
			proj.SecondaryScore = float64(wPct)
			proj.RecommendReason = fmt.Sprintf("7d %d%%", wPct)
		}
	}
	if expMs := parseCodexSubscriptionUntilMs(pl.SubscriptionActiveUntil); expMs > 0 {
		proj.ExpiresAtMs = expMs
		if expMs > nowMs && expMs-nowMs <= 3*24*3600*1000 {
			proj.ExpiringSoon = true
		}
	}
	return proj
}

func (p *Plugin) ProjectSummary(accs []spi.StoredAccount, activeID string, nowMs int64) spi.PlatformSummary {
	return hostenv.BuildStandardSummary(PlatformID, accs, activeID, func(a spi.StoredAccount) spi.AccountProjection {
		return p.ProjectAccount(a, nowMs)
	})
}

func toneForPct(pct int) string {
	switch {
	case pct < 15:
		return "danger"
	case pct < 35:
		return "warning"
	default:
		return "success"
	}
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
