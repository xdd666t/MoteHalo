package spi

import "strings"

const (
	AutoSwitchExecTurnBoundary     = "turn_boundary"
	AutoSwitchExecImmediateRestart = "immediate_restart"
)

// NormalizeAutoSwitchExecutionMode 规范化自动切号执行模式：
// 全系统仅保留「单步边界极速重启 (turn_boundary)」与「立即极速重启 (immediate_restart)」，
// 旧配置中的 hot_swap 等废弃值统一平滑归一为 turn_boundary。
func NormalizeAutoSwitchExecutionMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case AutoSwitchExecImmediateRestart:
		return AutoSwitchExecImmediateRestart
	default:
		return AutoSwitchExecTurnBoundary
	}
}

// SQLiteKeyBackupSpec 描述切号前需要做键级快照的 SQLite 数据库与键值集合（替代整库文件备份）。
type SQLiteKeyBackupSpec struct {
	DBPath string
	Table  string // 为空时默认 "ItemTable"
	Keys   []string
}

// WatchDirSpec 声明平台需要 OS 内核文件监听器关注的本机目录与后缀。
type WatchDirSpec struct {
	Dir       string
	Recursive bool
	Suffixes  []string
}

// LocalActivitySignal 描述单次 OS 内核文件变更触发后，平台增量解析产出的实时信号。
type LocalActivitySignal struct {
	UsageChanged   bool
	TurnInProgress bool
	TurnCompleted  bool
	RateLimitHit   bool
	RateLimitMsg   string
	AuthErrorHit   bool
	AuthErrorMsg   string
	ObservedAtMs   int64
}

// PreGuardCheckResult 描述实时外推平台的精细预检态：包含黄区预热、红区高置信直切、归零紧急核验与速率估算。
type PreGuardCheckResult struct {
	Needed               bool
	Urgent               bool
	HighConfidenceDirect bool
	InYellowBand         bool
	Reason               string
	BurnRatePctPerMin    float64
	EtaSeconds           int
}

// AutoSwitchCandidateView 描述后端权威排序后的单个备用候选账号视图。
type AutoSwitchCandidateView struct {
	ID            string `json:"id"`
	Title         string `json:"title"`
	Subtitle      string `json:"subtitle,omitempty"`
	PlanLabel     string `json:"planLabel,omitempty"`
	PrimaryMetric string `json:"primaryMetric"`
	EffectivePct  *int   `json:"effectivePct,omitempty"`
	ReasonTag     string `json:"reasonTag"`
	Prewarmed     bool   `json:"prewarmed,omitempty"`
	WarmedAtMs    int64  `json:"warmedAtMs,omitempty"`
}

// AutoSwitchSkippedAccount 描述在候选筛选阶段被跳过的单个账号及真实原因。
type AutoSwitchSkippedAccount struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Reason string `json:"reason"` // abnormal | quarantined | low_quota | out_of_scope | wrong_partition
	Detail string `json:"detail,omitempty"`
}

// AutoGuardInspection 是平台守卫单次只读评估的完整真相输出（决策 + 全量候选 + 跳过明细），供执行器与 UI 视图共享。
type AutoGuardInspection struct {
	ActiveHealthy     bool // 已确认当前账号无需接管，与候选池是否为空无关。
	Enabled           bool
	ExecutionMode     string
	SelectionStrategy string
	TriggerHint       string
	Decision          AutoSwitchDecision
	RankedCandidates  []AutoSwitchCandidateView
	Skipped           []AutoSwitchSkippedAccount
}

// AutoSwitchEventSummary 描述最近一次自动切号决策、拦截、延后或熔断的可观测摘要。
type AutoSwitchEventSummary struct {
	Kind        string `json:"kind"` // switched | blocked | deferred | storm_tripped | verify_failed
	Reason      string `json:"reason"`
	Detail      string `json:"detail,omitempty"`
	TargetTitle string `json:"targetTitle,omitempty"`
	AtMs        int64  `json:"atMs"`
}

// AutoSwitchRuntimeView 是后端输出给前端的自动切号单一真相运行态视图（彻底替代前端模拟排序）。
type AutoSwitchRuntimeView struct {
	CredentialsOnly bool   `json:"credentialsOnly,omitempty"`
	GuardDetail     string `json:"guardDetail,omitempty"`
	TurnAware       bool   `json:"turnAware"`
	Attempt         int    `json:"attempt,omitempty"`

	Enabled              bool                       `json:"enabled"`
	State                string                     `json:"state"`         // disabled | monitoring | prewarming | waiting_turn_end | storm_cooldown | cooldown | no_candidate | unsupported
	DetectionMode        string                     `json:"detectionMode"` // realtime_watcher | adaptive_poll
	ExecutionMode        string                     `json:"executionMode"` // turn_boundary | immediate_restart
	SelectionStrategy    string                     `json:"selectionStrategy"`
	ActiveAccountID      string                     `json:"activeAccountId,omitempty"`
	ActiveTitle          string                     `json:"activeTitle,omitempty"`
	ActiveMetric         string                     `json:"activeMetric,omitempty"`
	ActiveHealth         string                     `json:"activeHealth,omitempty"`
	TriggerHint          string                     `json:"triggerHint,omitempty"`
	BurnRatePctPerMin    float64                    `json:"burnRatePctPerMin,omitempty"`
	EtaSeconds           int                        `json:"etaSeconds,omitempty"`
	CooldownRemainingSec int                        `json:"cooldownRemainingSec,omitempty"`
	StormActive          bool                       `json:"stormActive,omitempty"`
	StormLevel           int                        `json:"stormLevel,omitempty"`
	StormReason          string                     `json:"stormReason,omitempty"`
	LastEvent            *AutoSwitchEventSummary    `json:"lastEvent,omitempty"`
	DebugLogEnabled      bool                       `json:"debugLogEnabled,omitempty"`
	DebugLogPath         string                     `json:"debugLogPath,omitempty"`
	PendingTurnWaitSec   int                        `json:"pendingTurnWaitSec,omitempty"`
	PendingTargetTitle   string                     `json:"pendingTargetTitle,omitempty"`
	LastSignalAgeMs      int64                      `json:"lastSignalAgeMs,omitempty"`
	Candidates           []AutoSwitchCandidateView  `json:"candidates,omitempty"`
	Skipped              []AutoSwitchSkippedAccount `json:"skipped,omitempty"`
	QuarantinedCount     int                        `json:"quarantinedCount,omitempty"`
	AbnormalCount        int                        `json:"abnormalCount,omitempty"`
	LowQuotaCount        int                        `json:"lowQuotaCount,omitempty"`
	OutOfScopeCount      int                        `json:"outOfScopeCount,omitempty"`
}

// AutoSwitchDryRunResult 描述只读演练检测的结果。
type AutoSwitchDryRunResult struct {
	Platform        string                   `json:"platform"`
	Enabled         bool                     `json:"enabled"`
	WouldTriggerNow bool                     `json:"wouldTriggerNow"`
	TriggerReason   string                   `json:"triggerReason,omitempty"`
	Urgent          bool                     `json:"urgent,omitempty"`
	BlockedReason   string                   `json:"blockedReason,omitempty"`
	PlannedAction   string                   `json:"plannedAction"` // none | sync_idle_credentials | turn_boundary_wait | immediate_restart
	ClientRunning   bool                     `json:"clientRunning"`
	DetectionMode   string                   `json:"detectionMode"`
	NextCandidate   *AutoSwitchCandidateView `json:"nextCandidate,omitempty"`
	CandidateCount  int                      `json:"candidateCount"`
	EvaluatedAtMs   int64                    `json:"evaluatedAtMs"`
}

// FormatAutoGuardCandidateReason 根据选号策略与候选属性生成统一的中文选号理由标签。
func FormatAutoGuardCandidateReason(strategy string, idx int, cand AutoGuardCandidate, metric string, nowMs int64) string {
	mode := NormalizeAutoSwitchSelectionStrategy(strategy)
	switch mode {
	case AutoSwitchStrategyPriority:
		return "列表顺位 #" + itoaSimple(idx+1)
	case AutoSwitchStrategyMaxQuota:
		if cand.Unlimited {
			return "无限续航"
		}
		if strings.TrimSpace(metric) != "" && metric != "--" {
			return "满血 " + metric
		}
		return "最高余量"
	default:
		exp := validFutureMs(cand.ExpiresAtMs, nowMs)
		rst := validFutureMs(cand.ResetAtMs, nowMs)
		if cand.Expiring || (exp > 0 && exp-nowMs <= fefoImminentExpiryWindowMs) {
			if exp > 0 {
				return formatCompactWait(exp-nowMs) + "后到期 · 优先消纳"
			}
			return "临期优先"
		}
		if rst > 0 && rst-nowMs <= fefoActiveShortWindowMs && (cand.Unlimited || cand.Score >= fefoComfortScoreFloor) {
			return formatCompactWait(rst-nowMs) + "后重置 · 优先烧完"
		}
		if exp > 0 && (cand.Unlimited || cand.Score >= fefoComfortScoreFloor) {
			return "订阅剩 " + formatCompactWait(exp-nowMs) + " · 先用"
		}
		if cand.Unlimited {
			return "无限额度"
		}
		if strings.TrimSpace(metric) != "" && metric != "--" {
			return "余量 " + metric
		}
		return "健康就绪"
	}
}

func formatCompactWait(diffMs int64) string {
	mins := diffMs / 60_000
	if mins < 1 {
		mins = 1
	}
	if mins < 60 {
		return itoaSimple(int(mins)) + "m"
	}
	hours := mins / 60
	if hours < 24 {
		rem := mins % 60
		if rem > 0 {
			return itoaSimple(int(hours)) + "h" + itoaSimple(int(rem)) + "m"
		}
		return itoaSimple(int(hours)) + "h"
	}
	days := (hours + 23) / 24
	return itoaSimple(int(days)) + "天"
}

func itoaSimple(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// IsActiveAccountBroken 判断活跃账号是否已因鉴权失效、封禁或停用彻底不可用（需故障接管）。
func IsActiveAccountBroken(acc StoredAccount) (bool, string) {
	if acc.RequiresReauth {
		reason := strings.TrimSpace(acc.ReauthReason)
		if reason != "" {
			return true, "当前账号需重新授权（" + reason + "），触发故障接管"
		}
		return true, "当前账号登录态已失效，触发故障接管"
	}
	switch strings.ToLower(strings.TrimSpace(acc.Status)) {
	case "banned":
		return true, "当前账号已被封禁，触发故障接管"
	case "disabled":
		return true, "当前账号已被停用，触发故障接管"
	}
	return false, ""
}

// ContainsRateLimitSignal 检查本机日志/错误串是否命中限流或额度耗尽信号（零分配小写扫描，避免裸数字误报）。
func ContainsRateLimitSignal(msg string) bool {
	s := strings.ToLower(strings.TrimSpace(msg))
	if s == "" {
		return false
	}
	for _, kw := range []string{
		"http 429",
		"status 429",
		"status code 429",
		"status_code\":429",
		"status_code\": 429",
		"error 429",
		"code 429",
		"rate_limit",
		"rate limit",
		"resource_exhausted",
		"usage_limit",
		"quota_exceeded",
		"quota exceeded",
		"insufficient_quota",
		"too many requests",
		"credit balance is too low",
	} {
		if strings.Contains(s, kw) {
			return true
		}
	}
	return false
}

// ContainsAuthFailureSignal 检查本机错误串是否命中永久鉴权失效/封禁信号（避免裸数字误报）。
func ContainsAuthFailureSignal(msg string) bool {
	s := strings.ToLower(strings.TrimSpace(msg))
	if s == "" {
		return false
	}
	for _, kw := range []string{
		"http 401",
		"status 401",
		"status code 401",
		"status_code\":401",
		"status_code\": 401",
		"error 401",
		"code 401",
		"unauthorized",
		"invalid_grant",
		"invalid_token",
		"token_expired",
		"refresh_token_expired",
		"refresh_token_invalidated",
		"token_revoked",
		"token revoked",
		"token_invalidated",
		"session_expired",
		"provided authentication token is expired",
		"authentication token is expired",
		"authentication token has been invalidated",
		"please try signing in again",
		"log out and sign in again",
		"account_banned",
		"account suspended",
		"device_limit",
		"device limit",
	} {
		if strings.Contains(s, kw) {
			return true
		}
	}
	return false
}
