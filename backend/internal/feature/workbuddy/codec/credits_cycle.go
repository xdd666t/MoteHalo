package codec

import "math"

const RecentPackageHorizonMs int64 = 35 * 24 * 3600 * 1000

// RawCreditPkg 描述单个非无限积分包的原始消耗与总量快照。
type RawCreditPkg struct {
	ID    string
	Used  float64
	Total float64
}

// RawCreditSnapshot 汇总 WorkBuddy 多包钱包在当前时刻的可用余量、累计已用、近期包已用与月度重置锚点。
type RawCreditSnapshot struct {
	LeftCr       float64
	RawUsedCr    float64
	RecentUsedCr float64
	ResetAt      int64
	Pkgs         []RawCreditPkg
}

// ExtractRawCredits 从 WorkBuddy 配额结构提取可用总积分、近期短期包已耗与 planBase 月度周期重置时间。
func ExtractRawCredits(q *Quota, nowMs int64) RawCreditSnapshot {
	var raw RawCreditSnapshot
	if q == nil {
		return raw
	}
	for _, g := range q.Groups {
		if g.Kind == "planBase" && g.TimeMs > 0 && raw.ResetAt == 0 {
			raw.ResetAt = g.TimeMs
		}
		if !g.Unlimited {
			raw.RawUsedCr += math.Max(0, g.Used)
			raw.LeftCr += math.Max(0, g.Left)
		}
	}
	if q.HasTotalLeft && q.TotalLeft >= 0 {
		raw.LeftCr = q.TotalLeft
	}
	if raw.ResetAt == 0 {
		raw.ResetAt = q.NextExpiryAt
	}
	hasPkgs := false
	for _, pk := range q.Packages {
		if pk.Unlimited {
			continue
		}
		hasPkgs = true
		if pk.ID != "" {
			raw.Pkgs = append(raw.Pkgs, RawCreditPkg{ID: pk.ID, Used: pk.Used, Total: pk.Total})
		}
		if pk.Used <= 0 {
			continue
		}
		if pk.GroupKind == "planBase" || pk.GroupKind == "planBonus" ||
			(pk.ExpireAt > nowMs && pk.ExpireAt-nowMs <= RecentPackageHorizonMs) {
			raw.RecentUsedCr += pk.Used
		}
	}
	if !hasPkgs {
		raw.RecentUsedCr = raw.RawUsedCr
	}
	return raw
}

// ResolveCycleCredits 结合账本增量与本地实测记录计算本轮真实积分消耗与有效周期总池，隔离历史长效活动包残留。
func ResolveCycleCredits(raw RawCreditSnapshot, ledgerDelta float64, ledgerFirstTs int64, hasLedger, hasLocal bool, firstLocalMs int64) (usedCr, totCr, remFrac float64, remPct int) {
	if !hasLocal {
		usedCr = ledgerDelta
	} else if hasLedger && (firstLocalMs == 0 || ledgerFirstTs <= firstLocalMs) {
		usedCr = ledgerDelta
	} else {
		baseUsed := raw.RecentUsedCr
		if baseUsed <= 0 {
			baseUsed = raw.RawUsedCr
		}
		usedCr = math.Max(baseUsed, ledgerDelta)
	}
	totCr = math.Max(0, raw.LeftCr+usedCr)
	remFrac, remPct = 1.0, 100
	if totCr > 0 {
		remFrac = math.Max(0, math.Min(1, raw.LeftCr/totCr))
		remPct = int(math.Round(remFrac * 100))
	}
	return usedCr, totCr, remFrac, remPct
}
