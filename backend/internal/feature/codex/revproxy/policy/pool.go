package policy

import (
	"math"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/feature/codex/revproxy/gateway"
)

// PoolCandidate 描述参与号池策略评估的单个账号只读视图。
type PoolCandidate struct {
	AccountID  string
	GroupID    string
	PlanType   string
	Eligible   bool
	HasHourly  bool
	HourlyPct  int
	HasWeekly  bool
	WeeklyPct  int
}

// PoolDecision 描述单个账号经过号池规则与配额感知调度后的生效路由参数。
type PoolDecision struct {
	InPool            bool
	AutoIncluded      bool
	LowQuota          bool
	HardProtected     bool
	EffectiveWeight   int
	EffectivePriority int
}

// EvaluatePool 按手动白名单或智能自动号池规则，结合 5h/7d 实时余量计算生效权重与优先级。
func EvaluatePool(
	candidates []PoolCandidate,
	whitelist []string,
	poolPolicy gateway.PoolPolicy,
	opts gateway.Options,
) map[string]PoolDecision {
	pol := gateway.NormalizePoolPolicy(poolPolicy)
	wl := toSet(whitelist, false)
	excl := toSet(pol.ExcludeAccountIDs, false)
	groups := toSet(pol.IncludeGroups, false)
	plans := toSet(pol.IncludePlans, true)

	out := make(map[string]PoolDecision, len(candidates))
	for _, c := range candidates {
		inPool, autoIncluded := decideMembership(c, pol, wl, excl, groups, plans)
		d := PoolDecision{
			InPool:       inPool,
			AutoIncluded: autoIncluded,
		}
		if inPool && c.Eligible {
			w, prio, low := ComputeQuotaRouting(c, opts)
			d.LowQuota = low
			d.EffectiveWeight = w
			d.EffectivePriority = prio
			if low && opts.QuotaAware && opts.HardProtectLowQuota {
				d.HardProtected = true
			}
		}
		out[c.AccountID] = d
	}
	return out
}

func decideMembership(
	c PoolCandidate,
	pol gateway.PoolPolicy,
	wl, excl, groups, plans map[string]bool,
) (inPool, autoIncluded bool) {
	if pol.Mode != "auto" {
		return wl[c.AccountID], false
	}
	if excl[c.AccountID] {
		return false, false
	}
	if pol.AutoIsolateAbnormal && !c.Eligible {
		return false, false
	}
	if len(groups) > 0 && !groups[strings.TrimSpace(c.GroupID)] {
		return false, false
	}
	if len(plans) > 0 && !plans[strings.ToUpper(strings.TrimSpace(c.PlanType))] {
		return false, false
	}
	return true, true
}

// ComputeQuotaRouting 综合实时 5h(70%) + 7d(30%) 余量与用户手动设置，计算动态 weight 与 priority。
func ComputeQuotaRouting(c PoolCandidate, opts gateway.Options) (weight, priority int, lowQuota bool) {
	baseWeight := opts.Weights[c.AccountID]
	if baseWeight < 1 {
		baseWeight = 1
	}
	basePriority := opts.Priorities[c.AccountID]
	if !opts.QuotaAware {
		return baseWeight, basePriority, false
	}
	threshold := opts.LowQuotaThreshold
	if threshold < 0 {
		threshold = 0
	}
	lowH := c.HasHourly && c.HourlyPct <= threshold
	lowW := c.HasWeekly && c.WeeklyPct <= threshold
	lowQuota = threshold > 0 && (lowH || lowW)
	if lowQuota {
		// 低额默认软降权垫底：其他健康号都不可用时仍可兜底，绝不白白报错。
		return 1, 0, true
	}

	score := compositeQuotaScore(c)
	// 动态权重在 [5, 100] 基础上乘以用户手动倍率因子，保持可预测且平滑。
	dyn := int(math.Round(max(5.0, score) * float64(baseWeight)))
	if dyn > 1000 {
		dyn = 1000
	}
	if dyn < 1 {
		dyn = 1
	}
	// 健康正常号赋予基础优先级 10（加上用户手动偏置，上限 100），确保严格高于低额软降权的 0。
	prio := min(100, 10+basePriority)
	return dyn, prio, false
}

func compositeQuotaScore(c PoolCandidate) float64 {
	switch {
	case c.HasHourly && c.HasWeekly:
		return 0.7*float64(clampPct(c.HourlyPct)) + 0.3*float64(clampPct(c.WeeklyPct))
	case c.HasHourly:
		return float64(clampPct(c.HourlyPct))
	case c.HasWeekly:
		return float64(clampPct(c.WeeklyPct))
	default:
		return 50.0
	}
}

// EvaluateBoundOAuthExpiry 在账号本身可用的前提下检查 JWT 访问令牌是否将在 24 小时内临期。
func EvaluateBoundOAuthExpiry(accessToken string, now time.Time) (expiring bool, detail string) {
	exp := hostenv.JWTExpUnix(strings.TrimSpace(accessToken))
	if exp <= 0 {
		return false, ""
	}
	rem := time.Until(time.Unix(exp, 0))
	if !now.IsZero() {
		rem = time.Unix(exp, 0).Sub(now)
	}
	if rem <= 0 {
		return true, "绑定 OAuth 访问令牌已过期，建议立即刷新或切绑健康账号"
	}
	if rem <= 24*time.Hour {
		hours := max(1, int(math.Ceil(rem.Hours())))
		return true, "绑定 OAuth 访问令牌将在约 " + itoa(hours) + " 小时内过期，建议提前刷新"
	}
	return false, ""
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

func clampPct(v int) int {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func toSet(src []string, upper bool) map[string]bool {
	out := make(map[string]bool, len(src))
	for _, s := range src {
		v := strings.TrimSpace(s)
		if upper {
			v = strings.ToUpper(v)
		}
		if v != "" {
			out[v] = true
		}
	}
	return out
}
