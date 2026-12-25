package proto

import (
	"strings"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/usage"
)

type EffectiveBucket struct {
	Bucket     QuotaBucket
	Percentage int
	Period     string
	Group      string
}

func NormalizeBucketPeriod(b QuotaBucket) string {
	p := strings.ToLower(strings.TrimSpace(b.Period))
	if p == "weekly" || p == "5h" {
		return p
	}
	if strings.Contains(strings.ToLower(b.Key), "weekly") {
		return "weekly"
	}
	return "5h"
}

func RemoteBucketAnchor(b QuotaBucket) (int, float64) {
	if b.RemotePercentage != nil {
		pct := hostenv.ClampQuotaInt(*b.RemotePercentage)
		frac := float64(pct) / 100.0
		if b.RemoteFraction != nil {
			frac = usage.ClampFloat(*b.RemoteFraction, 0, 1)
		}
		return pct, frac
	}
	if b.Live != nil && b.Live.Projected && !b.Live.AnchorFromReset {
		return hostenv.ClampQuotaInt(b.Live.AnchorPercentage), usage.ClampFloat(b.Live.AnchorFraction, 0, 1)
	}
	return hostenv.ClampQuotaInt(b.Percentage), BucketFraction(b)
}

func NormalizeGroupKey(b QuotaBucket) string {
	g := strings.ToLower(strings.TrimSpace(b.Group))
	if g != "" {
		return g
	}
	k := strings.ToLower(strings.TrimSpace(b.Key))
	if idx := strings.IndexByte(k, ':'); idx > 0 {
		return k[:idx]
	}
	return k
}

func BucketBasePercentage(b QuotaBucket, authoritative bool) int {
	if authoritative {
		pct, _ := RemoteBucketAnchor(b)
		return pct
	}
	return hostenv.ClampQuotaInt(b.Percentage)
}

const IdleRollingResetToleranceMs = 3 * 60 * 1000 // 3 分钟 CLI 往返与时钟容差

// IsIdleRollingResetAnchor 判断远端满额（remaining_fraction == 1）桶携带的 resetAt 是否仅为官方未开窗时的滚动占位时间（约等于查询时刻 + 窗口时长）。
func IsIdleRollingResetAnchor(b QuotaBucket, anchorAtMs, winMs int64) bool {
	if anchorAtMs <= 0 || winMs <= 0 || b.ResetAt <= anchorAtMs {
		return false
	}
	_, rFrac := RemoteBucketAnchor(b)
	if rFrac < 1.0-1e-6 {
		return false
	}
	diff := b.ResetAt - anchorAtMs
	return diff >= winMs-IdleRollingResetToleranceMs && diff <= winMs+IdleRollingResetToleranceMs
}

func IsBucketLocallyExpired(b QuotaBucket, nowMs int64, authoritative bool) bool {
	if b.ResetAt <= 0 || nowMs < b.ResetAt {
		return false
	}
	if !authoritative && b.Live != nil && b.Live.AnchorFromReset {
		return false
	}
	return true
}

func resolveEffectiveBucketPct(b QuotaBucket, period, grp string, basePct int, forbidden bool, nowMs int64, authoritative bool, weeklyExpiredRestored map[string]bool) int {
	if forbidden {
		return basePct
	}
	expired := IsBucketLocallyExpired(b, nowMs, authoritative)
	if period == "weekly" {
		if expired {
			return 100
		}
		return basePct
	}
	if expired || (basePct <= 0 && b.ResetAt <= 0 && weeklyExpiredRestored[grp]) {
		return 100
	}
	return basePct
}

// ComputeEffectiveBuckets 计算各配额桶的有效剩余百分比：5h 到期按官方口径独立回满 100%，周额耗尽另由评分与提示层体现。
func ComputeEffectiveBuckets(q *Quota, nowMs int64, authoritative bool) []EffectiveBucket {
	if q == nil || len(q.Buckets) == 0 {
		return nil
	}
	weeklyExpiredRestored := make(map[string]bool)

	for _, b := range q.Buckets {
		if NormalizeBucketPeriod(b) != "weekly" {
			continue
		}
		grp := NormalizeGroupKey(b)
		pct := BucketBasePercentage(b, authoritative)
		if pct > 0 && !b.Exhausted {
			continue
		}
		if !q.IsForbidden && IsBucketLocallyExpired(b, nowMs, authoritative) {
			weeklyExpiredRestored[grp] = true
		}
	}

	out := make([]EffectiveBucket, 0, len(q.Buckets))
	for _, b := range q.Buckets {
		grp := NormalizeGroupKey(b)
		period := NormalizeBucketPeriod(b)
		basePct := BucketBasePercentage(b, authoritative)
		pct := resolveEffectiveBucketPct(b, period, grp, basePct, q.IsForbidden, nowMs, authoritative, weeklyExpiredRestored)
		out = append(out, EffectiveBucket{Bucket: b, Percentage: hostenv.ClampQuotaInt(pct), Period: period, Group: grp})
	}
	return out
}
