package spi

import (
	"sort"
	"strings"
)

const (
	AutoSwitchStrategyFEFO     = "fefo"
	AutoSwitchStrategyMaxQuota = "max_quota"
	AutoSwitchStrategyPriority = "priority"

	fefoImminentExpiryWindowMs = 72 * 3600 * 1000
	fefoActiveShortWindowMs    = 6 * 3600 * 1000
	fefoComfortScoreFloor      = 30.0
)

// AutoGuardCandidate 描述已通过健康度、分区隔离、候选范围与阈值过滤的待排候选账号。
type AutoGuardCandidate struct {
	ID          string
	Score       float64
	ResetAtMs   int64
	ExpiresAtMs int64
	Priority    int
	Unlimited   bool
	Expiring    bool
}

// NormalizeAutoSwitchSelectionStrategy 规范化自动切号选号策略（默认 FEFO 防浪费优先）。
func NormalizeAutoSwitchSelectionStrategy(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case AutoSwitchStrategyMaxQuota:
		return AutoSwitchStrategyMaxQuota
	case AutoSwitchStrategyPriority:
		return AutoSwitchStrategyPriority
	default:
		return AutoSwitchStrategyFEFO
	}
}

// EffectiveAutoSwitchCooldownMs 返回生效的切号防抖冷却（默认 30s，范围 10s..600s）。
func EffectiveAutoSwitchCooldownMs(sec int) int64 {
	if sec <= 0 {
		return 30_000
	}
	if sec < 10 {
		sec = 10
	} else if sec > 600 {
		sec = 600
	}
	return int64(sec) * 1000
}

// EffectiveAutoFailQuarantineMs 返回失败候选的临时隔离时长（默认 5m，范围 1m..60m）。
func EffectiveAutoFailQuarantineMs(mins int) int64 {
	if mins <= 0 {
		return 5 * 60 * 1000
	}
	if mins < 1 {
		mins = 1
	} else if mins > 60 {
		mins = 60
	}
	return int64(mins) * 60 * 1000
}

// EffectiveUrgentBypass 返回配额归零时是否允许旁路冷却立即接管（未显式关闭时默认开启）。
func EffectiveUrgentBypass(v *bool) bool {
	return v == nil || *v
}

// ClampMinCandidateRemaining 约束候补账号最低起跳余量百分比（0 表示仅要求大于触发阈值）。
func ClampMinCandidateRemaining(v int) int {
	if v <= 0 {
		return 0
	}
	if v > 95 {
		return 95
	}
	return v
}

// NormalizeTaskResumeMode 规范化切号后任务续跑模式（默认 auto 双模）。
func NormalizeTaskResumeMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case TaskResumeModeDirectOnly:
		return TaskResumeModeDirectOnly
	case TaskResumeModeHandoffOnly:
		return TaskResumeModeHandoffOnly
	default:
		return TaskResumeModeAuto
	}
}

// ClampTaskResumeMaxRelays 约束连续自动续跑熔断上限（默认 3，范围 1..100）。
func ClampTaskResumeMaxRelays(v int) int {
	if v <= 0 {
		return 3
	}
	if v > 100 {
		return 100
	}
	return v
}

// EffectiveTaskResumeEnabled 返回切号后任务自动续跑是否开启（默认关闭，仅显式开启生效）。
func EffectiveTaskResumeEnabled(v *bool) bool {
	return v != nil && *v
}

// EffectiveTaskResumeIncludeGit 返回无损交接上下文是否附带工作区 Git 变更清单（默认 true）。
func EffectiveTaskResumeIncludeGit(v *bool) bool {
	return v == nil || *v
}

// BuildTaskHandoffPrompt 构造切号后新会话的无损交接指令（完全平台无关）。
func BuildTaskHandoffPrompt(prev *TaskResumeContext, opts TaskResumeOptions, gitStatusShort string) string {
	var b strings.Builder
	b.WriteString("[MoteHalo 自动切号任务接力交接]\n")
	if prev != nil {
		if prev.WorkspaceDir != "" {
			b.WriteString("工作目录: ")
			b.WriteString(prev.WorkspaceDir)
			b.WriteString("\n")
		}
		if prev.SessionID != "" {
			b.WriteString("原会话 ID: ")
			b.WriteString(prev.SessionID)
			b.WriteString("\n")
		}
		if prev.LastUserGoal != "" {
			b.WriteString("\n【原始任务目标】\n")
			b.WriteString(prev.LastUserGoal)
			b.WriteString("\n")
		}
		if prev.LastProgress != "" {
			b.WriteString("\n【切号前最新进展】\n")
			b.WriteString(prev.LastProgress)
			b.WriteString("\n")
		}
		if prev.InterruptedHint != "" {
			b.WriteString("\n【中断信号】\n")
			b.WriteString(prev.InterruptedHint)
			b.WriteString("\n")
		}
	}
	if s := strings.TrimSpace(gitStatusShort); s != "" {
		b.WriteString("\n【当前工作区变更 (git status --short)】\n")
		b.WriteString(s)
		b.WriteString("\n")
	}
	prompt := strings.TrimSpace(opts.Prompt)
	if prompt == "" {
		prompt = DefaultTaskResumePrompt
	}
	b.WriteString("\n【接力执行要求】\n")
	b.WriteString(prompt)
	return b.String()
}

// RankAutoGuardCandidates 按选号策略对合法候选账号排序，返回去重后的有序账号 ID 列表（供多候选 Failover 使用）。
func RankAutoGuardCandidates(strategy string, cands []AutoGuardCandidate, nowMs int64) []string {
	if len(cands) == 0 {
		return nil
	}
	mode := NormalizeAutoSwitchSelectionStrategy(strategy)
	list := make([]AutoGuardCandidate, 0, len(cands))
	seen := make(map[string]struct{}, len(cands))
	for _, c := range cands {
		id := strings.TrimSpace(c.ID)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		c.ID = id
		list = append(list, c)
	}
	if len(list) == 0 {
		return nil
	}

	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		switch mode {
		case AutoSwitchStrategyPriority:
			if a.Priority != b.Priority {
				return a.Priority < b.Priority
			}
			if a.Unlimited != b.Unlimited {
				return a.Unlimited
			}
			if a.Score != b.Score {
				return a.Score > b.Score
			}
			return a.ID < b.ID

		case AutoSwitchStrategyMaxQuota:
			if a.Unlimited != b.Unlimited {
				return a.Unlimited
			}
			if a.Score != b.Score {
				return a.Score > b.Score
			}
			if a.Priority != b.Priority {
				return a.Priority < b.Priority
			}
			return a.ID < b.ID

		default: // AutoSwitchStrategyFEFO
			ta, ka := fefoTierKey(a, nowMs)
			tb, kb := fefoTierKey(b, nowMs)
			if ta != tb {
				return ta < tb
			}
			if ka != kb {
				return ka < kb
			}
			// 同档内若均带到期时间，优先消耗更早到期的订阅/积分包
			aExp := validFutureMs(a.ExpiresAtMs, nowMs)
			bExp := validFutureMs(b.ExpiresAtMs, nowMs)
			if aExp != bExp {
				if aExp > 0 && bExp > 0 {
					return aExp < bExp
				}
				if aExp > 0 {
					return true
				}
				return false
			}
			if a.Unlimited != b.Unlimited {
				return a.Unlimited
			}
			if a.Score != b.Score {
				return a.Score > b.Score
			}
			if a.Priority != b.Priority {
				return a.Priority < b.Priority
			}
			return a.ID < b.ID
		}
	})

	out := make([]string, len(list))
	for i, c := range list {
		out[i] = c.ID
	}
	return out
}

func validFutureMs(ts, nowMs int64) int64 {
	if ts > nowMs && ts > 0 {
		return ts
	}
	return 0
}

// fefoTierKey 返回 FEFO 优先级档位（越小越优先）与同档内主排序键（越小越优先）：
//   - 档位 0：72h 内即将到期的订阅/积分包（防止额度彻底作废）
//   - 档位 1：已开启倒计时且 6h 内即将重置的短窗口（优先烧掉即将重置的 5h 额度），要求具备舒适余量避免反复切号
//   - 档位 2：带有限期截止时间的健康账号（优先消耗更早到期的订阅，如 9 天先于 18 天）
//   - 档位 3：其余健康候选（按余量从高到低兜底）
func fefoTierKey(c AutoGuardCandidate, nowMs int64) (int, int64) {
	comfortable := c.Unlimited || c.Score >= fefoComfortScoreFloor
	exp := validFutureMs(c.ExpiresAtMs, nowMs)
	if c.Expiring || (exp > 0 && exp-nowMs <= fefoImminentExpiryWindowMs) {
		if exp > 0 {
			return 0, exp
		}
		return 0, nowMs
	}
	if comfortable {
		if reset := validFutureMs(c.ResetAtMs, nowMs); reset > 0 && reset-nowMs <= fefoActiveShortWindowMs {
			return 1, reset
		}
		if exp > 0 {
			return 2, exp
		}
	}
	return 3, 0
}
