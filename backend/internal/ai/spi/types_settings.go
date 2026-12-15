package spi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

type autoVerifyRefreshCtxKey struct{}

// WithAutoVerifyRefresh 标记当前配额刷新来自低额预核验、重置到期核验或自适应切号守卫，
// 允许平台插件跳过短内存缓存并省略耗时非核心附加查询（零平台硬编码）。
func WithAutoVerifyRefresh(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, autoVerifyRefreshCtxKey{}, true)
}

// IsAutoVerifyRefresh 判断当前上下文是否属于自动切号/预核验轻快刷新路径。
func IsAutoVerifyRefresh(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, _ := ctx.Value(autoVerifyRefreshCtxKey{}).(bool)
	return v
}

// OAuthSessionView 描述当前进行中的 OAuth / 设备码授权状态。
type OAuthSessionView struct {
	Platform        string `json:"platform"`
	Mode            string `json:"mode"` // browser | device | callback | webview
	LoginID         string `json:"loginId"`
	AuthURL         string `json:"authUrl"`
	BuiltinWindow   bool   `json:"builtinWindow,omitempty"`
	UserCode        string `json:"userCode,omitempty"`
	CallbackHint    string `json:"callbackHint,omitempty"`
	ReauthAccountID string `json:"reauthAccountId,omitempty"`
	Status          string `json:"status"` // pending | completed | failed | cancelled
	Error           string `json:"error,omitempty"`
	Warning         string `json:"warning,omitempty"`
	ValidationURL   string `json:"validationUrl,omitempty"`
	ExpiresAt       int64  `json:"expiresAt"`
}

// StartOAuthReq 描述通用 OAuth 发起请求（平台特有参数通过 Extra 透传）。
type StartOAuthReq struct {
	Platform        string          `json:"platform"`
	Mode            string          `json:"mode,omitempty"`
	ReauthAccountID string          `json:"reauthAccountId,omitempty"`
	Extra           json.RawMessage `json:"extra,omitempty"`
}

// CheckinState 描述单个账号的每日签到结果。
type CheckinState struct {
	CheckedInToday bool            `json:"checkedInToday"`
	// Already 表示本次调用发现今日此前已签到（服务端确认），而不是本次新签。
	Already        bool            `json:"already,omitempty"`
	Active         bool            `json:"active"`
	LastCheckinAt  int64           `json:"lastCheckinAt,omitempty"`
	LastMessage    string          `json:"lastMessage,omitempty"`
	Extra          json.RawMessage `json:"extra,omitempty"`
}

// CheckinAccountLog 记录批量签到中单个账号的执行明细。
type CheckinAccountLog struct {
	AccountID string `json:"accountId"`
	Label     string `json:"label"`
	Status    string `json:"status"` // ok | already | skipped | failed
	Message   string `json:"message,omitempty"`
}

// CheckinLogRecord 记录单平台一次批量签到的汇总日志。
type CheckinLogRecord struct {
	ID                  string              `json:"id"`
	Platform            string              `json:"platform"`
	Trigger             string              `json:"trigger"`
	SuccessCount        int                 `json:"successCount"`
	AlreadyCheckedCount int                 `json:"alreadyCheckedCount"`
	FailedCount         int                 `json:"failedCount"`
	Entries             []CheckinAccountLog `json:"entries,omitempty"`
	CreatedAt           int64               `json:"createdAt"`
}

const (
	TaskResumeModeAuto        = "auto"
	TaskResumeModeDirectOnly  = "direct_only"
	TaskResumeModeHandoffOnly = "handoff_only"

	DefaultTaskResumePrompt = "账号已由 Mote 自动切换至新可用账号。请严格基于当前工作区现状与上述交接上下文，无缝继续完成尚未结束的任务，切勿重复已完成步骤。"
)

// TaskResumeContext 描述自动切号前捕获的活跃任务上下文（用于切号后无缝续跑）。
type TaskResumeContext struct {
	SessionID       string `json:"sessionId,omitempty"`
	WorkspaceDir    string `json:"workspaceDir,omitempty"`
	LastUserGoal    string `json:"lastUserGoal,omitempty"`
	LastProgress    string `json:"lastProgress,omitempty"`
	AccountScoped   bool   `json:"accountScoped,omitempty"`
	ActiveAtMs      int64  `json:"activeAtMs,omitempty"`
	InterruptedHint string `json:"interruptedHint,omitempty"`
}

// TaskResumeOptions 描述切号后任务续跑模式、交接提示词与熔断上下文。
type TaskResumeOptions struct {
	Mode               string
	Prompt             string
	IncludeGitStatus   bool
	MaxAutoRelays      int
	RelayIndex         int
	NewAccountID       string
	NewAccountLabel    string
	ClientRestartedGUI bool
}

// TaskResumeResult 描述切号后自动续跑的执行结果（内存态直推前端实时观测）。
type TaskResumeResult struct {
	Attempted    bool   `json:"attempted"`
	Succeeded    bool   `json:"succeeded"`
	Mode         string `json:"mode"` // direct_resume | handoff_relay | circuit_open | skipped | failed
	SessionID    string `json:"sessionId,omitempty"`
	WorkspaceDir string `json:"workspaceDir,omitempty"`
	Message      string `json:"message,omitempty"`
	Error        string `json:"error,omitempty"`
	RelayCount   int    `json:"relayCount,omitempty"`
	ExecutedAtMs int64  `json:"executedAtMs,omitempty"`
}

// AutoSwitchDecision 描述单平台自动切号评估结果（支持多候选有序 Failover、可调防抖冷却、耗尽紧急旁路、执行模式与切后任务自动续跑）。
type AutoSwitchDecision struct {
	ShouldSwitch         bool
	CandidateID          string
	CandidateIDs         []string
	Reason               string
	ExecutionMode        string
	Urgent               bool
	ActiveAbnormal       bool
	CooldownSec          int
	FailQuarantineMin    int
	AutoResumeEnabled    bool
	AutoResumeMode       string
	AutoResumePrompt     string
	AutoResumeMaxRelays  int
	AutoResumeIncludeGit bool
}

// PercentAutoSwitchConfig 是通用百分比低额自动切号配置。
type PercentAutoSwitchConfig struct {
	AlertEnabled          bool     `json:"alertEnabled"`
	AutoSwitchEnabled     bool     `json:"autoSwitchEnabled"`
	Threshold             int      `json:"threshold"`
	ScopeMode             string   `json:"scopeMode"` // all | group | selected
	CandidateGroupID      string   `json:"candidateGroupId,omitempty"`
	CandidateAccountIDs   []string `json:"candidateAccountIds,omitempty"`
	SelectionStrategy     string   `json:"selectionStrategy,omitempty"`     // fefo | max_quota | priority
	ExecutionMode         string   `json:"executionMode,omitempty"`         // turn_boundary | immediate_restart
	CooldownSeconds       int      `json:"cooldownSeconds,omitempty"`       // 10..600, 默认 30
	UrgentBypassCooldown  *bool    `json:"urgentBypassCooldown,omitempty"`  // 默认 true：配额归零时旁路防抖冷却
	MinCandidateRemaining int      `json:"minCandidateRemaining,omitempty"` // 0..95，0 表示仅要求 > 触发阈值
	FailQuarantineMinutes int      `json:"failQuarantineMinutes,omitempty"` // 1..60, 默认 5
	AutoResumeEnabled     *bool    `json:"autoResumeEnabled,omitempty"`     // 默认 false：切号后自动续跑中断任务
	AutoResumeMode        string   `json:"autoResumeMode,omitempty"`        // auto | direct_only | handoff_only
	AutoResumePrompt      string   `json:"autoResumePrompt,omitempty"`      // 自定义续跑提示词
	AutoResumeMaxRelays   int      `json:"autoResumeMaxRelays,omitempty"`   // 1..100, 默认 3
	AutoResumeIncludeGit  *bool    `json:"autoResumeIncludeGit,omitempty"`  // 默认 true：附带工作区 Git 变更清单
	DebugLogEnabled       bool     `json:"debugLogEnabled,omitempty"`       // 默认 false：按需落盘自动切号排障 JSONL 日志
}

func DefaultPercentAutoSwitchConfig() PercentAutoSwitchConfig {
	urgent := true
	resumeEnabled := false
	includeGit := true
	return PercentAutoSwitchConfig{
		Threshold:             15,
		ScopeMode:             "all",
		SelectionStrategy:     AutoSwitchStrategyFEFO,
		ExecutionMode:         AutoSwitchExecTurnBoundary,
		CooldownSeconds:       30,
		UrgentBypassCooldown:  &urgent,
		MinCandidateRemaining: 0,
		FailQuarantineMinutes: 5,
		AutoResumeEnabled:     &resumeEnabled,
		AutoResumeMode:        TaskResumeModeAuto,
		AutoResumeMaxRelays:   3,
		AutoResumeIncludeGit:  &includeGit,
	}
}

// AutoBackupSettings 配置本地定时加密备份策略。
type AutoBackupSettings struct {
	Enabled       bool   `json:"enabled"`
	IntervalHours int    `json:"intervalHours"`
	RetentionDays int    `json:"retentionDays"`
	MaxCount      int    `json:"maxCount"`
	Format        string `json:"format"` // vault | encrypted
	LastBackupAt  int64  `json:"lastBackupAt,omitempty"`
}

// QuotaRefreshStrategySettings 保存刷新、静默时段与本地推算参数。
type QuotaRefreshStrategySettings struct {
	Mode                     string          `json:"mode"` // hybrid | local_first | remote_first | manual_only | custom
	ActiveRefreshMinutes     int             `json:"activeRefreshMinutes"`
	AutoRefreshMinutes       int             `json:"autoRefreshMinutes"`
	ForegroundRefreshEnabled bool            `json:"foregroundRefreshEnabled"`
	QuietHoursEnabled        bool            `json:"quietHoursEnabled"`
	QuietHoursStart          string          `json:"quietHoursStart"`
	QuietHoursEnd            string          `json:"quietHoursEnd"`
	ResetDueAutoVerify       bool            `json:"resetDueAutoVerify"`
	LocalPollSeconds         int             `json:"localPollSeconds"`
	BudgetSourceMode         string          `json:"budgetSourceMode"` // auto | ewma_prior | prior_only
	FloorClampPct            int             `json:"floorClampPct"`
	CrossResetVirtualAnchor  bool            `json:"crossResetVirtualAnchor"`
	RemoteGapAntiPollution   bool            `json:"remoteGapAntiPollution"`
	LowQuotaPreGuardVerify   bool            `json:"lowQuotaPreGuardVerify"`
	LocalCalcDebugLog        bool            `json:"localCalcDebugLog"`
	TokenKeepaliveEnabled    *bool           `json:"tokenKeepaliveEnabled,omitempty"`
	PlatformAutoRefresh      map[string]bool `json:"platformAutoRefresh,omitempty"`
	PlatformLiveProjection   map[string]bool `json:"platformLiveProjection,omitempty"`
}

type PlatformQuotaStrategyEntry struct {
	Strategy             QuotaRefreshStrategySettings  `json:"strategy"`
	CustomProfile        *QuotaRefreshStrategySettings `json:"customProfile,omitempty"`
	PricingMode          string                        `json:"pricingMode"`
	DisplayCurrency      string                        `json:"displayCurrency,omitempty"`
	PluginSettings       json.RawMessage               `json:"pluginSettings,omitempty"`
	CustomPluginSettings json.RawMessage               `json:"customPluginSettings,omitempty"`
}

// GlobalAISettings 仅保留真正跨平台的通用设置（零平台私货）。
type GlobalAISettings struct {
	PrivacyMode               bool                          `json:"privacyMode"`
	CustomClientPaths         map[string]string             `json:"customClientPaths,omitempty"`
	DisplayCurrency           string                        `json:"displayCurrency"`
	PricingMode               string                        `json:"pricingMode"` // standard | promo
	RefreshStrategy           QuotaRefreshStrategySettings  `json:"refreshStrategy"`
	QuotaRefreshCustomProfile *QuotaRefreshStrategySettings `json:"quotaRefreshCustomProfile,omitempty"`
	AutoBackup                AutoBackupSettings            `json:"autoBackup"`
	WakeupRiskAccepted        bool                          `json:"wakeupRiskAccepted"`
	ScheduledPollingResetV1   bool                          `json:"scheduledPollingResetV1,omitempty"`
	PlatformStrategies            map[string]PlatformQuotaStrategyEntry `json:"platformStrategies,omitempty"`
	PlatformStrategiesMigratedV1  bool                                  `json:"platformStrategiesMigratedV1,omitempty"`
	PlatformDefaultModeMigratedV1 bool                                  `json:"platformDefaultModeMigratedV1,omitempty"`
	LocalFirstZeroAutoMigratedV1  bool                                  `json:"localFirstZeroAutoMigratedV1,omitempty"`
}

func DefaultGlobalAISettings() GlobalAISettings {
	return GlobalAISettings{
		PrivacyMode:                   false,
		CustomClientPaths:             map[string]string{},
		DisplayCurrency:               "USD",
		PricingMode:                   "standard",
		ScheduledPollingResetV1:       true,
		PlatformDefaultModeMigratedV1: true,
		LocalFirstZeroAutoMigratedV1:  true,
		RefreshStrategy: QuotaRefreshStrategySettings{
			Mode:                     "hybrid",
			ActiveRefreshMinutes:     0,
			AutoRefreshMinutes:       0,
			ForegroundRefreshEnabled: true,
			QuietHoursEnabled:        false,
			QuietHoursStart:          "00:00",
			QuietHoursEnd:            "07:00",
			ResetDueAutoVerify:       true,
			LocalPollSeconds:         20,
			BudgetSourceMode:         "auto",
			FloorClampPct:            1,
			CrossResetVirtualAnchor:  true,
			RemoteGapAntiPollution:   true,
			LowQuotaPreGuardVerify:   true,
			LocalCalcDebugLog:        false,
			TokenKeepaliveEnabled:    boolPtr(true),
			PlatformAutoRefresh:      map[string]bool{},
			PlatformLiveProjection:   map[string]bool{},
		},
		AutoBackup: AutoBackupSettings{
			Enabled:       false,
			IntervalHours: 24,
			RetentionDays: 15,
			MaxCount:      20,
			Format:        "vault",
		},
	}
}

func NormalizeGlobalAISettings(s *GlobalAISettings) {
	if s == nil {
		return
	}
	if s.CustomClientPaths == nil {
		s.CustomClientPaths = map[string]string{}
	}
	cur := strings.ToUpper(strings.TrimSpace(s.DisplayCurrency))
	if _, ok := CurrencyCatalog[cur]; !ok {
		cur = "USD"
	}
	s.DisplayCurrency = cur
	s.PricingMode = normalizeStrategyPricing(s.PricingMode)
	if s.PlatformStrategies != nil {
		s.PlatformStrategies = cloneStrategyEntries(s.PlatformStrategies)
	}
	normalizeRefreshStrategy(&s.RefreshStrategy)
	if s.QuotaRefreshCustomProfile != nil {
		normalizeRefreshStrategy(s.QuotaRefreshCustomProfile)
		s.QuotaRefreshCustomProfile.Mode = "custom"
	}
	if s.AutoBackup.IntervalHours <= 0 {
		s.AutoBackup.IntervalHours = 24
	}
	if s.AutoBackup.RetentionDays <= 0 {
		s.AutoBackup.RetentionDays = 15
	}
	if s.AutoBackup.MaxCount <= 0 {
		s.AutoBackup.MaxCount = 20
	}
	if s.AutoBackup.Format != "vault" && s.AutoBackup.Format != "encrypted" {
		s.AutoBackup.Format = "vault"
	}
}

func resetScheduledPolling(rs *QuotaRefreshStrategySettings) {
	if rs == nil {
		return
	}
	rs.ActiveRefreshMinutes = 0
	rs.AutoRefreshMinutes = 0
	if strings.EqualFold(strings.TrimSpace(rs.Mode), "remote_first") {
		rs.Mode = "hybrid"
	}
}

// EnforceScheduledPollingResetV1 对旧版持久化或旧备份中的定时轮询配置执行一次性强制清零迁移，
// 确保“当前活跃账号定时刷新”与“全量账号池后台串行巡检”默认均处于关闭状态。
func EnforceScheduledPollingResetV1(s *GlobalAISettings) bool {
	if s == nil || s.ScheduledPollingResetV1 {
		return false
	}
	s.ScheduledPollingResetV1 = true
	resetScheduledPolling(&s.RefreshStrategy)
	if s.QuotaRefreshCustomProfile != nil {
		s.QuotaRefreshCustomProfile.ActiveRefreshMinutes = 0
		s.QuotaRefreshCustomProfile.AutoRefreshMinutes = 0
	}
	for id, entry := range s.PlatformStrategies {
		resetScheduledPolling(&entry.Strategy)
		if entry.CustomProfile != nil {
			entry.CustomProfile.ActiveRefreshMinutes = 0
			entry.CustomProfile.AutoRefreshMinutes = 0
		}
		s.PlatformStrategies[id] = entry
	}
	return true
}

func normalizeRefreshStrategy(rs *QuotaRefreshStrategySettings) {
	if rs == nil {
		return
	}
	switch strings.ToLower(strings.TrimSpace(rs.Mode)) {
	case "hybrid", "local_first", "remote_first", "manual_only", "custom":
		rs.Mode = strings.ToLower(strings.TrimSpace(rs.Mode))
	default:
		rs.Mode = "hybrid"
	}
	if rs.ActiveRefreshMinutes < 0 {
		rs.ActiveRefreshMinutes = 0
	} else if rs.ActiveRefreshMinutes > 0 && rs.ActiveRefreshMinutes < 15 {
		rs.ActiveRefreshMinutes = 15
	} else if rs.ActiveRefreshMinutes > 60 {
		rs.ActiveRefreshMinutes = 60
	}
	if rs.AutoRefreshMinutes < 0 {
		rs.AutoRefreshMinutes = 0
	} else if rs.AutoRefreshMinutes > 0 && rs.AutoRefreshMinutes < 30 {
		rs.AutoRefreshMinutes = 30
	} else if rs.AutoRefreshMinutes > 120 {
		rs.AutoRefreshMinutes = 120
	}
	if _, ok := ParseHHMMMinutes(rs.QuietHoursStart); !ok {
		rs.QuietHoursStart = "00:00"
	}
	if _, ok := ParseHHMMMinutes(rs.QuietHoursEnd); !ok {
		rs.QuietHoursEnd = "07:00"
	}
	if rs.LocalPollSeconds <= 0 {
		rs.LocalPollSeconds = 20
	} else if rs.LocalPollSeconds < 10 {
		rs.LocalPollSeconds = 10
	} else if rs.LocalPollSeconds > 120 {
		rs.LocalPollSeconds = 120
	}
	switch strings.ToLower(strings.TrimSpace(rs.BudgetSourceMode)) {
	case "auto", "ewma_prior", "prior_only":
		rs.BudgetSourceMode = strings.ToLower(strings.TrimSpace(rs.BudgetSourceMode))
	default:
		rs.BudgetSourceMode = "auto"
	}
	if rs.FloorClampPct < 0 {
		rs.FloorClampPct = 0
	} else if rs.FloorClampPct > 10 {
		rs.FloorClampPct = 10
	}
	if rs.PlatformAutoRefresh == nil {
		rs.PlatformAutoRefresh = map[string]bool{}
	}
	if rs.PlatformLiveProjection == nil {
		rs.PlatformLiveProjection = map[string]bool{}
	}
	if rs.TokenKeepaliveEnabled == nil {
		rs.TokenKeepaliveEnabled = boolPtr(true)
	}
}

// ProgressTrack 与 ProgressEvent 描述长耗时批量刷新/切号/导入进度。
type ProgressTrack struct {
	Key          string `json:"key,omitempty"`
	Platform     string `json:"platform,omitempty"`
	Done         int    `json:"done"`
	Completed    int    `json:"completed"`
	Total        int    `json:"total"`
	Succeeded    int    `json:"succeeded"`
	Failed       int    `json:"failed"`
	CurrentKey   string `json:"currentKey,omitempty"`
	CurrentLabel string `json:"currentLabel,omitempty"`
	Label        string `json:"label,omitempty"`
	Status       string `json:"status"`
}

type ProgressEvent struct {
	TaskID       string          `json:"taskId"`
	Kind         string          `json:"kind"` // refresh_all | batch_refresh | switch_account | import | import_refresh | batch_checkin
	Platform     string          `json:"platform,omitempty"`
	Done         int             `json:"done"`
	Completed    int             `json:"completed"`
	Total        int             `json:"total"`
	Succeeded    int             `json:"succeeded"`
	Already      int             `json:"already,omitempty"` // 批量签到：今日已签且未重复请求的账号数（不计入 Succeeded / Failed）
	Failed       int             `json:"failed"`
	CurrentKey   string          `json:"currentKey,omitempty"`
	CurrentLabel string          `json:"currentLabel,omitempty"`
	ActiveTrack  string          `json:"activeTrack,omitempty"`
	Label        string          `json:"label,omitempty"`
	Message      string          `json:"message,omitempty"`
	Status       string          `json:"status"` // running | completed | failed
	Tracks       []ProgressTrack `json:"tracks,omitempty"`
}

// WakeupTask 与 WakeupHistoryEntry 描述定时/重置后唤醒任务。
type WakeupTask struct {
	ID          string   `json:"id"`
	Platform    string   `json:"platform"`
	Name        string   `json:"name"`
	Enabled     bool     `json:"enabled"`
	Mode        string   `json:"mode"` // schedule | on_reset
	Times       []string `json:"times,omitempty"`
	AccountIDs  []string `json:"accountIds,omitempty"`
	Model       string   `json:"model,omitempty"`
	LastRunAt   int64    `json:"lastRunAt,omitempty"`
	LastStatus  string   `json:"lastStatus,omitempty"`
	LastSummary string   `json:"lastSummary,omitempty"`
	CreatedAt   int64    `json:"createdAt"`
}

type WakeupTaskInput struct {
	ID         string   `json:"id,omitempty"`
	Platform   string   `json:"platform"`
	Name       string   `json:"name"`
	Enabled    bool     `json:"enabled"`
	Mode       string   `json:"mode"`
	Times      []string `json:"times,omitempty"`
	AccountIDs []string `json:"accountIds,omitempty"`
	Model      string   `json:"model,omitempty"`
}

type WakeupHistoryEntry struct {
	ID         string `json:"id"`
	TaskID     string `json:"taskId"`
	TaskName   string `json:"taskName"`
	Platform   string `json:"platform"`
	Trigger    string `json:"trigger"`
	Total      int    `json:"total"`
	Succeeded  int    `json:"succeeded"`
	Failed     int    `json:"failed"`
	Summary    string `json:"summary"`
	DurationMs int64  `json:"durationMs"`
	ExecutedAt int64  `json:"executedAt"`
}

// --- 通用纯工具函数 ---

func StableID(prefix, seed string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(seed))))
	return prefix + "_" + hex.EncodeToString(sum[:8])
}

func RandomHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func RandomUUIDv4() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func MaskSecret(secret string) string {
	n := len(secret)
	if n <= 8 {
		return "****"
	}
	return secret[:6] + "•••" + secret[n-4:]
}

func NonEmptyOr(primary, fallback string) string {
	if strings.TrimSpace(primary) != "" {
		return strings.TrimSpace(primary)
	}
	return fallback
}

func ParseHHMMMinutes(raw string) (int, bool) {
	parts := strings.Split(strings.TrimSpace(raw), ":")
	if len(parts) != 2 {
		return 0, false
	}
	h, errH := strconv.Atoi(parts[0])
	m, errM := strconv.Atoi(parts[1])
	if errH != nil || errM != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, false
	}
	return h*60 + m, true
}

func IsTimeInQuietHours(cfg QuotaRefreshStrategySettings, now time.Time) bool {
	if !cfg.QuietHoursEnabled {
		return false
	}
	startMin, okS := ParseHHMMMinutes(cfg.QuietHoursStart)
	endMin, okE := ParseHHMMMinutes(cfg.QuietHoursEnd)
	if !okS || !okE || startMin == endMin {
		return false
	}
	curMin := now.Hour()*60 + now.Minute()
	if startMin < endMin {
		return curMin >= startMin && curMin < endMin
	}
	return curMin >= startMin || curMin < endMin
}

func NormalizeTierKey(raw string) string {
	u := strings.ToUpper(strings.TrimSpace(raw))
	if u == "" {
		return "FREE"
	}
	if strings.Contains(u, "API") {
		return "API_KEY"
	}
	if (strings.Contains(u, "ULTRA") && strings.Contains(u, "LITE")) || strings.Contains(u, "5X") {
		return "ULTRA_LITE"
	}
	if strings.Contains(u, "ULTRA") || strings.Contains(u, "FLAGSHIP") || strings.Contains(u, "旗舰") {
		return "ULTRA"
	}
	if strings.Contains(u, "ENTERPRISE") || strings.Contains(u, "TEAM") || strings.Contains(u, "BUSINESS") || strings.Contains(u, "POWER") || strings.Contains(u, "企业") {
		return "ENTERPRISE"
	}
	if strings.Contains(u, "PRO") || strings.Contains(u, "PLUS") || strings.Contains(u, "专业") {
		return "PRO"
	}
	if strings.Contains(u, "TRIAL") || strings.Contains(u, "试用") {
		return "TRIAL"
	}
	if strings.Contains(u, "FREE") || strings.Contains(u, "免费") {
		return "FREE"
	}
	return u
}
