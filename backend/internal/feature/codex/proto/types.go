package proto

import (
	"errors"
	"math"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	_ "motehalo/backend/internal/feature/codex/locales"
)

type localizedErr string

func (e localizedErr) Error() string { return i18n.T(string(e)) }

// LocalizedErr 返回按当前全局语言动态求值的哨兵错误（兼容 errors.Is 比较）。
func LocalizedErr(key string) error { return localizedErr(key) }

// DeviceLimitMsg 返回当前语言下的设备数量限制提示文案。
func DeviceLimitMsg() string { return i18n.T("codex.deviceLimitMsg") }

const (
	PlatformID                      = "codex"
	AccountCheckTTL                 = 24 * time.Hour
	MinCodexSmartRefreshCooldownSec = 90
	TokenSkewSeconds                = 300
	FiveHoursMs                     = 5 * 60 * 60 * 1000
	SevenDaysMs                     = 7 * 24 * 60 * 60 * 1000

	WakeupEngineCLI              = "cli"
	DefaultWakeupPrompt          = "hi"
	DefaultWakeupModel           = "gpt-6.3-astra"
	DefaultWakeupReasoningEffort = "medium"
	CLIVersionTimeout            = 8 * time.Second
	CLIAccountTimeout            = 90 * time.Second
)

var (
	ErrDeviceRestricted = LocalizedErr("codex.deviceLimitMsg")
	ErrIdentityMismatch = LocalizedErr("codex.identityMismatch")
)

type IdentityMismatchError struct {
	Message string
}

func (e IdentityMismatchError) Error() string { return e.Message }

func (e IdentityMismatchError) Is(target error) bool { return target == ErrIdentityMismatch }

type AuthErrorClass string

const (
	AuthErrTransient      AuthErrorClass = "transient"
	AuthErrReused         AuthErrorClass = "reused"
	AuthErrRevoked        AuthErrorClass = "revoked"
	AuthErrRefreshInvalid AuthErrorClass = "refresh_invalid"
	AuthErrExpired        AuthErrorClass = "expired"
)

// ResetCreditTime 只保留展示用时间戳，不保存可用于兑换的标识。
type ResetCreditTime struct {
	GrantedAt int64 `json:"grantedAt,omitempty"`
	ExpiresAt int64 `json:"expiresAt,omitempty"`
}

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
	BoundOAuthAccountID     string `json:"boundOAuthAccountId,omitempty"`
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
	AlertEnabled          bool     `json:"alertEnabled"`
	AutoSwitchEnabled     bool     `json:"autoSwitchEnabled"`
	PrimaryThreshold      int      `json:"primaryThreshold"`
	SecondaryThreshold    int      `json:"secondaryThreshold"`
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
	DebugLogEnabled       bool     `json:"debugLogEnabled,omitempty"`
}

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
	AutoSwitch              AutoSwitchConfig          `json:"autoSwitch"`
	SmartRefresh            CodexSmartRefreshSettings `json:"smartRefresh"`
	RefreshPlanFilter       []string                  `json:"refreshPlanFilter,omitempty"`
	SyncWSL                 bool                      `json:"syncWsl"`
	WSLConfigDir            string                    `json:"wslConfigDir,omitempty"`
	RestartAppOnSwitch      bool                      `json:"restartAppOnSwitch"`
	SpecifiedAppPath        string                    `json:"specifiedAppPath,omitempty"`
	SyncOpenCodeOnSwitch    bool                      `json:"syncOpenCodeOnSwitch"`
	RestartOpenCodeOnSwitch bool                      `json:"restartOpenCodeOnSwitch"`
	SyncOpenClawOnSwitch    bool                      `json:"syncOpenClawOnSwitch"`
	SyncHermesOnSwitch      bool                      `json:"syncHermesOnSwitch"`
}

// APIKeyInput 是新增/编辑 Codex API Key 账号的入参。
type APIKeyInput struct {
	ID                  string  `json:"id,omitempty"`
	Name                string  `json:"name,omitempty"`
	APIKey              string  `json:"apiKey,omitempty"`
	BaseURL             string  `json:"baseUrl,omitempty"`
	Model               string  `json:"model,omitempty"`
	Notes               string  `json:"notes,omitempty"`
	BoundOAuthAccountID *string `json:"boundOAuthAccountId,omitempty"`
}

type Identity struct {
	Email                   string
	UserID                  string
	AccountID               string
	OrganizationID          string
	PlanType                string
	SubscriptionActiveUntil string
}

// CodexCLIStatus 描述本机官方 Codex CLI 探测状态、app-server 协议兼容性及一键安装/升级进度。
type CodexCLIStatus struct {
	Available       bool   `json:"available"`
	Compatible      bool   `json:"compatible"`
	CompatReason    string `json:"compatReason,omitempty"`
	BinaryPath      string `json:"binaryPath,omitempty"`
	Version         string `json:"version,omitempty"`
	LatestVersion   string `json:"latestVersion,omitempty"`
	UpdateAvailable bool   `json:"updateAvailable,omitempty"`
	CanUpgrade      bool   `json:"canUpgrade,omitempty"`
	Source          string `json:"source,omitempty"`
	Message         string `json:"message,omitempty"`
	InstallDir      string `json:"installDir,omitempty"`
	Installing      bool   `json:"installing,omitempty"`
	InstallPhase    string `json:"installPhase,omitempty"`
	TargetVersion   string `json:"targetVersion,omitempty"`
	ReceivedBytes   int64  `json:"receivedBytes,omitempty"`
	TotalBytes      int64  `json:"totalBytes,omitempty"`
	InstallError    string `json:"installError,omitempty"`
}

// CodexModelOption 描述官方 Codex app-server 返回的单个模型及其支持的思考强度。
type CodexModelOption struct {
	ID               string   `json:"id"`
	DisplayName      string   `json:"displayName"`
	Description      string   `json:"description,omitempty"`
	DefaultEffort    string   `json:"defaultEffort"`
	SupportedEfforts []string `json:"supportedEfforts"`
	IsDefault        bool     `json:"isDefault,omitempty"`
}

// CodexModelCatalog 描述通过 codex app-server model/list 拉取（或回退）的可用模型目录。
type CodexModelCatalog struct {
	Models       []CodexModelOption `json:"models"`
	DefaultModel string             `json:"defaultModel"`
	Source       string             `json:"source"` // live | cache | fallback
	UpdatedAt    int64              `json:"updatedAt,omitempty"`
}

type RefreshedToken struct {
	IDToken      string
	AccessToken  string
	RefreshToken string
}

func DefaultSettings() Settings {
	resumeOn := false
	return Settings{
		AutoSwitch: AutoSwitchConfig{
			PrimaryThreshold:   15,
			SecondaryThreshold: 10,
			ScopeMode:          "all",
			SelectionStrategy:  spi.AutoSwitchStrategyFEFO,
			ExecutionMode:      spi.AutoSwitchExecTurnBoundary,
			AutoResumeEnabled:  &resumeOn,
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
		off := false
		in.AutoSwitch.AutoResumeEnabled = &off
	}
	in.AutoSwitch.AutoResumeMode = spi.NormalizeTaskResumeMode(in.AutoSwitch.AutoResumeMode)
	in.AutoSwitch.AutoResumeMaxRelays = spi.ClampTaskResumeMaxRelays(in.AutoSwitch.AutoResumeMaxRelays)
	normalizeSmartRefresh(&in.SmartRefresh)
	if len(in.RefreshPlanFilter) > 0 {
		in.RefreshPlanFilter = normalizePlanFilter(in.RefreshPlanFilter)
	}
	in.WSLConfigDir = strings.TrimSpace(in.WSLConfigDir)
	in.SpecifiedAppPath = strings.TrimSpace(in.SpecifiedAppPath)
	return in
}

func normalizeSmartRefresh(sr *CodexSmartRefreshSettings) {
	if sr.Drop5hPct <= 0 {
		sr.Drop5hPct = 12
	} else {
		sr.Drop5hPct = math.Max(2, math.Min(50, sr.Drop5hPct))
	}
	if sr.DropWeeklyPct <= 0 {
		sr.DropWeeklyPct = 5
	} else {
		sr.DropWeeklyPct = math.Max(1, math.Min(30, sr.DropWeeklyPct))
	}
	if sr.MinCooldownSeconds <= 0 {
		sr.MinCooldownSeconds = 180
	} else {
		sr.MinCooldownSeconds = min(3600, max(MinCodexSmartRefreshCooldownSec, sr.MinCooldownSeconds))
	}
	if sr.MaxHourlyRefreshes <= 0 {
		sr.MaxHourlyRefreshes = 10
	} else {
		sr.MaxHourlyRefreshes = min(30, max(4, sr.MaxHourlyRefreshes))
	}
}

func normalizePlanFilter(raw []string) []string {
	seen := make(map[string]struct{}, len(raw))
	clean := make([]string, 0, len(raw))
	for _, p := range raw {
		u := strings.ToUpper(strings.TrimSpace(p))
		switch u {
		case "PRO", "PLUS", "TEAM", "FREE":
			if _, dup := seen[u]; !dup {
				seen[u] = struct{}{}
				clean = append(clean, u)
			}
		}
	}
	return clean
}

func DecodePayload(acc spi.StoredAccount) Payload {
	pl, _ := hostenv.UnmarshalJSON[Payload](acc.Payload)
	if pl.AuthMode == "" {
		pl.AuthMode = "oauth"
	}
	return pl
}

func DecodeQuota(acc spi.StoredAccount) *Quota {
	q, ok := hostenv.UnmarshalJSON[Quota](acc.Quota)
	if !ok {
		return nil
	}
	return &q
}

func EffectiveQuota(q *Quota, nowMs int64) (hasH bool, hPct int, hasW bool, wPct int) {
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

// ResolveWindowMinutes 解析配额窗口真实时长（分钟），旧快照缺少时长时按重置跨度保守推断。
func ResolveWindowMinutes(windowMinutes, resetAtMs, updatedAtMs, fallbackMinutes int64) int64 {
	if windowMinutes > 0 {
		return windowMinutes
	}
	if resetAtMs <= 0 || updatedAtMs <= 0 || resetAtMs <= updatedAtMs {
		return fallbackMinutes
	}
	spanMins := (resetAtMs - updatedAtMs) / 60_000
	if spanMins <= fallbackMinutes+60 {
		return fallbackMinutes
	}
	switch {
	case spanMins >= 27*1440 && spanMins <= 32*1440:
		return 30 * 1440
	case spanMins >= 6*1440 && spanMins <= 8*1440:
		return 7 * 1440
	case spanMins >= 22*60 && spanMins <= 26*60:
		return 1440
	case spanMins >= 1440:
		return int64(math.Round(float64(spanMins)/1440)) * 1440
	default:
		return int64(math.Round(float64(spanMins)/60)) * 60
	}
}

// FormatWindowShortLabel 将窗口时长（分钟）格式化为紧凑标签（如 5h / 7d / 30d）。
func FormatWindowShortLabel(minutes int64) string {
	if minutes <= 0 {
		return "5h"
	}
	if minutes >= 1440 {
		if minutes%1440 == 0 {
			return itoa64(minutes/1440) + "d"
		}
		if minutes < 48*60 && minutes%60 == 0 {
			return itoa64(minutes/60) + "h"
		}
		return itoa64(int64(math.Round(float64(minutes)/1440))) + "d"
	}
	if minutes >= 60 && minutes%60 == 0 {
		return itoa64(minutes/60) + "h"
	}
	return itoa64(minutes) + "m"
}

func itoa64(v int64) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}

// HourlyWindowShortLabel 返回主配额窗口的实际短标签（如 5h / 7d / 30d）。
func HourlyWindowShortLabel(q *Quota) string {
	if q == nil {
		return "5h"
	}
	return FormatWindowShortLabel(ResolveWindowMinutes(q.HourlyWindowMinutes, q.HourlyResetAt, q.UpdatedAt, 300))
}

// WeeklyWindowShortLabel 返回次配额窗口的实际短标签（默认 7d）。
func WeeklyWindowShortLabel(q *Quota) string {
	if q == nil {
		return "7d"
	}
	return FormatWindowShortLabel(ResolveWindowMinutes(q.WeeklyWindowMinutes, q.WeeklyResetAt, q.UpdatedAt, 10080))
}

func ParseSubscriptionUntilMs(raw string) int64 {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UnixMilli()
		}
	}
	return 0
}

func Round1(v float64) float64 { return math.Round(v*10) / 10 }

// WeeklyUsed 返回周额已用百分比（0..100），新快照保留小数，避免不足 1% 时分母为零。
func (q *Quota) WeeklyUsed() float64 {
	if q.WeeklyUsedPercent > 0 {
		return math.Min(100, q.WeeklyUsedPercent)
	}
	return float64(100 - RemoteAnchorPct(q.WeeklyPercentage, q.WeeklyRemotePercentage, q.WeeklyLive))
}

// WeeklySample 记录会话日志内带周窗读数的事件快照。
type WeeklySample struct {
	EventID string  `json:"eventId"`
	ResetMs int64   `json:"resetMs"`
	Used    float64 `json:"used"`
}

func ParseWeeklySample(raw []byte, id string) *WeeklySample {
	var limits struct {
		ID        string `json:"limit_id"`
		Secondary struct {
			Used    *float64 `json:"used_percent"`
			Minutes int64    `json:"window_minutes"`
			Reset   int64    `json:"resets_at"`
		} `json:"secondary"`
	}
	if len(raw) == 0 || unmarshalJSONBytes(raw, &limits) != nil || limits.ID != PlatformID {
		return nil
	}
	w := limits.Secondary
	if w.Used == nil || *w.Used < 0 || *w.Used > 100 || w.Minutes != 7*24*60 || w.Reset <= 0 {
		return nil
	}
	return &WeeklySample{EventID: id, ResetMs: w.Reset * 1000, Used: *w.Used}
}

type AuthFile struct {
	AuthMode            string      `json:"auth_mode,omitempty"`
	OpenAIAPIKey        any         `json:"OPENAI_API_KEY"`
	BaseURL             string      `json:"base_url,omitempty"`
	Tokens              *AuthTokens `json:"tokens,omitempty"`
	PersonalAccessToken string      `json:"personal_access_token,omitempty"`
	LastRefresh         any         `json:"last_refresh,omitempty"`
}

type AuthTokens struct {
	IDToken      string `json:"id_token"`
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	AccountID    string `json:"account_id,omitempty"`
}

func ValidateSwitchPreconditions(acc spi.StoredAccount, pl Payload) error {
	if pl.AuthMode == "apikey" {
		return nil
	}
	if pl.DeviceRestricted {
		return errors.New(i18n.T("codex.switchBlockedDeviceLimit"))
	}
	if pl.TokenRevoked {
		return errors.New(i18n.T("codex.switchBlockedRevoked"))
	}
	if reauth, revoked, _ := EffectiveAuthIssue(acc, pl); reauth || revoked {
		if revoked {
			return errors.New(i18n.T("codex.switchBlockedRevoked"))
		}
		return errors.New(i18n.T("codex.switchBlockedReauth"))
	}
	return nil
}
