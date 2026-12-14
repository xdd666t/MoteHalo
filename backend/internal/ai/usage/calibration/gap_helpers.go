package calibration

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"mote/backend/internal/ai/spi"
)

func weightedQuantileImplied(segs []cleanCalibSeg, q float64) float64 {
	if len(segs) == 0 {
		return 0
	}
	cp := append([]cleanCalibSeg(nil), segs...)
	sort.Slice(cp, func(i, j int) bool { return cp[i].implied < cp[j].implied })
	totalW := 0.0
	for _, s := range cp {
		totalW += s.dFrac
	}
	if totalW <= 0 {
		idx := int(math.Floor(float64(len(cp)-1) * q))
		return cp[idx].implied
	}
	target := totalW * q
	acc := 0.0
	for _, s := range cp {
		acc += s.dFrac
		if acc >= target {
			return s.implied
		}
	}
	return cp[len(cp)-1].implied
}

func hasFinePrecision(pts []quotaCheckpoint) bool {
	for _, p := range pts {
		scaled := p.Fraction * 100.0
		if math.Abs(scaled-math.Round(scaled)) > 0.01 {
			return true
		}
	}
	return false
}

func mergeTimelineCheckpoints(history []quotaCheckpoint, extra []QuotaCheckpointInput, cur quotaCheckpoint, cycleStartMs int64) []quotaCheckpoint {
	pts := make([]quotaCheckpoint, 0, len(history)+len(extra)+1)
	pts = append(pts, history...)
	for _, ex := range extra {
		if ex.AtMs <= 0 || (cycleStartMs > 0 && ex.AtMs < cycleStartMs-60_000) || ex.AtMs > cur.AtMs+60_000 {
			continue
		}
		pts = append(pts, quotaCheckpoint{
			AtMs:             ex.AtMs,
			Fraction:         clamp01(ex.Fraction),
			ObservedCost:     ex.ObservedCost,
			ObservedTokens:   ex.ObservedTokens,
			ObservedRequests: ex.ObservedRequests,
			UnpricedRequests: ex.UnpricedRequests,
		})
	}
	pts = append(pts, cur)
	sort.SliceStable(pts, func(i, j int) bool {
		if pts[i].AtMs != pts[j].AtMs {
			return pts[i].AtMs < pts[j].AtMs
		}
		if pts[i].ObservedRequests != pts[j].ObservedRequests {
			return pts[i].ObservedRequests < pts[j].ObservedRequests
		}
		return pts[i].Fraction > pts[j].Fraction
	})
	dedup := make([]quotaCheckpoint, 0, len(pts))
	for _, p := range pts {
		if len(dedup) > 0 {
			last := &dedup[len(dedup)-1]
			if p.AtMs-last.AtMs <= 2000 && math.Abs(p.Fraction-last.Fraction) < 0.05 {
				if p.ObservedRequests >= last.ObservedRequests && p.ObservedCost >= last.ObservedCost {
					*last = p
				}
				continue
			}
			if p.Fraction-last.Fraction < 0.05 && p.ObservedCost < last.ObservedCost-0.0001 {
				continue
			}
		}
		dedup = append(dedup, p)
	}
	return dedup
}

type histAggregate struct {
	weightCost     float64
	weightDelta    float64
	baselineUsd    float64
	cycleCount     int
	totalReqs      int
	latestPrev     *cycleLedgerRecord
	olderBaseline  float64
	prevShiftEvent bool
}

func (c *QuotaCalibrator) aggregateHistoryCyclesLocked(scopedID, legacyID, pricingMode string, currentResetMs int64) histAggregate {
	var agg histAggregate
	records := c.cycleLedger[scopedID]
	var past []cycleLedgerRecord
	for _, r := range records {
		if currentResetMs > 0 && absInt64(r.ResetTimeMs-currentResetMs) <= 10*60*1000 {
			continue
		}
		if r.CleanDeltaFrac < 0.02 || r.CleanCostUsd <= 0 {
			continue
		}
		past = append(past, r)
	}
	sort.Slice(past, func(i, j int) bool { return past[i].ResetTimeMs > past[j].ResetTimeMs })

	if len(past) >= 2 {
		var oldC, oldD float64
		for _, r := range past[1:] {
			ageW := 1.0
			if currentResetMs > r.ResetTimeMs && r.ResetTimeMs > 0 {
				weeks := float64(currentResetMs-r.ResetTimeMs) / float64(7*24*3600*1000)
				ageW = math.Pow(0.5, weeks/cycleDecayHalfLifeWeeks)
			}
			oldC += ageW * r.CleanCostUsd
			oldD += ageW * r.CleanDeltaFrac
		}
		if oldD >= 0.10 {
			agg.olderBaseline = oldC / oldD
		}
	}

	shiftAtten := 1.0
	for i := range past {
		r := past[i]
		if i == 0 {
			cp := r
			agg.latestPrev = &cp
		}
		ageW := 1.0
		if currentResetMs > r.ResetTimeMs && r.ResetTimeMs > 0 {
			weeks := float64(currentResetMs-r.ResetTimeMs) / float64(7*24*3600*1000)
			ageW = math.Pow(0.5, weeks/cycleDecayHalfLifeWeeks)
		}
		w := ageW * shiftAtten
		agg.weightCost += w * r.CleanCostUsd
		agg.weightDelta += w * r.CleanDeltaFrac
		agg.totalReqs += r.CleanRequests
		agg.cycleCount++
		if r.ShiftKind == "shrink" || r.ShiftKind == "expand" {
			shiftAtten *= postShiftDecayFactor
			agg.prevShiftEvent = true
		}
	}

	// 仅在该隔离键完全没有周期账本（如 v3 升级迁移或仅导入了摘要记忆）时借用 memories 作为种子；
	// 严禁在已有当前周期账本时把当前周期自己写入的 memories 当作历史周期重复计权！
	if len(records) == 0 && agg.cycleCount == 0 {
		if mem, ok := c.lookupAccountMemoryLocked(scopedID, legacyID, pricingMode); ok && mem.BudgetUsd > 0 {
			seedDelta := mem.CleanDeltaFrac
			if seedDelta <= 0 {
				seedDelta = math.Min(0.25, math.Max(0.06, mem.SampleWeight))
			}
			seedDelta = math.Min(1.5, seedDelta)
			agg.weightDelta = seedDelta
			agg.weightCost = mem.BudgetUsd * seedDelta
			agg.baselineUsd = mem.BudgetUsd
			agg.cycleCount = max(1, mem.CycleCount)
			agg.totalReqs = mem.CleanRequests
			return agg
		}
	}
	if agg.weightDelta > 0 {
		agg.baselineUsd = agg.weightCost / agg.weightDelta
	}
	return agg
}

func (c *QuotaCalibrator) resolveEmpiricalRefLocked(in QuotaBucketInput, scopedID string, hist histAggregate, prior float64) (ref float64, isEmpirical bool) {
	lo, hi := prior*sanityMinFactor, prior*sanityMaxFactor
	if hist.baselineUsd > 0 && hist.weightDelta >= 0.03 {
		return math.Max(lo, math.Min(hi, hist.baselineUsd)), true
	}
	if in.CrossCheckBudgetUsd > 0 {
		return math.Max(lo, math.Min(hi, in.CrossCheckBudgetUsd)), true
	}
	scopedTier := scopedTierPoolKey(in)
	if tmem, ok := c.lookupTierMemoryLocked(scopedTier, in.TierPoolKey, in.PricingMode); ok && tmem.BudgetUsd > 0 {
		return math.Max(lo, math.Min(hi, tmem.BudgetUsd)), true
	}
	return prior, false
}

// EstimateWindowGapCost 计算落在 [startMs, endMs] 内的已观测断层分段估算费用。
func EstimateWindowGapCost(segs []GapSegment, predictedBudget float64, startMs, endMs int64) float64 {
	if len(segs) == 0 || predictedBudget <= 0 || endMs <= startMs {
		return 0
	}
	totalFrac := 0.0
	for _, s := range segs {
		if s.DeltaFrac <= 0 {
			continue
		}
		anchor := s.EndMs
		if anchor <= 0 {
			anchor = s.StartMs
		}
		if anchor >= startMs && anchor <= endMs {
			totalFrac += s.DeltaFrac
		}
	}
	if totalFrac <= 0 {
		return 0
	}
	return round2(predictedBudget * clamp01(totalFrac))
}

// FormatBucketCalibrationNote 为单个配额桶生成面向用户的简洁实测反推证据说明。
func FormatBucketCalibrationNote(b spi.BucketEstimate) string {
	switch b.Source {
	case "official":
		return "官方账单限额"
	case "calibrated":
		cov := b.TotalCleanDeltaFrac
		if cov <= 0 {
			cov = b.CleanDeltaFraction
		}
		if b.CalibratedCycleCount > 1 && cov > 0 {
			return fmt.Sprintf("累计 %d 周期 · %.0f%% 纯净样本", b.CalibratedCycleCount, cov*100.0)
		}
		if b.CleanSegmentCount > 0 && b.CleanDeltaFraction > 0 && b.CleanObservedCostUsd > 0 {
			return fmt.Sprintf("%d 段实测 · Δ$%.2f / Δ%.1f%%", b.CleanSegmentCount, b.CleanObservedCostUsd, b.CleanDeltaFraction*100.0)
		}
		return "本周期实测反推"
	case "ewma":
		if b.CalibratedCycleCount > 0 && b.TotalCleanDeltaFrac > 0 {
			return fmt.Sprintf("历史 %d 周期记忆 · %.0f%% 样本", b.CalibratedCycleCount, b.TotalCleanDeltaFrac*100.0)
		}
		return "本号历史周期记忆"
	case "cross_window":
		return "双窗同步跌幅比例推导"
	case "tier_pool":
		return "同套餐实测群体参考"
	default:
		return "收集实测中 · 达标后自动校准"
	}
}

// WindowAnchorCandidate 描述单个账号已激活配额窗口的起点指纹（用于重装后历史归属恢复）。
type WindowAnchorCandidate struct {
	AccountKey    string
	PoolKey       string
	WindowStartMs int64
}

// MatchWindowStartAnchors 通过 5h/7d 官方配额窗口精确起点与本机未归属事件时间戳匹配，
// 跳过窗口起点间距 < 120s 的模糊候选以避免多号误归属，仅产出高置信度历史时间线锚点。
func MatchWindowStartAnchors(
	candidates []WindowAnchorCandidate,
	events []spi.UsageEvent,
	poolOfModel func(string) string,
) []spi.UsageTimelineHint {
	if len(candidates) == 0 || len(events) == 0 {
		return nil
	}
	const (
		ambiguityGapMs = 120_000
		matchWindowMs  = 90_000
		leadBufferMs   = 5_000
	)
	valid := make([]WindowAnchorCandidate, 0, len(candidates))
	for _, c := range candidates {
		k := strings.ToLower(strings.TrimSpace(c.AccountKey))
		if k == "" || c.WindowStartMs <= 0 {
			continue
		}
		valid = append(valid, WindowAnchorCandidate{
			AccountKey:    k,
			PoolKey:       strings.ToLower(strings.TrimSpace(c.PoolKey)),
			WindowStartMs: c.WindowStartMs,
		})
	}
	if len(valid) == 0 {
		return nil
	}

	unambiguous := make([]WindowAnchorCandidate, 0, len(valid))
	for i, c := range valid {
		ambiguous := false
		for j, other := range valid {
			if i == j || other.AccountKey == c.AccountKey {
				continue
			}
			if c.PoolKey != "" && other.PoolKey != "" && c.PoolKey != other.PoolKey {
				continue
			}
			if absInt64(c.WindowStartMs-other.WindowStartMs) < ambiguityGapMs {
				ambiguous = true
				break
			}
		}
		if !ambiguous {
			unambiguous = append(unambiguous, c)
		}
	}

	var hints []spi.UsageTimelineHint
	for _, c := range unambiguous {
		bestDiff := int64(matchWindowMs + 1)
		bestTs := int64(0)
		for _, ev := range events {
			if ev.TimestampMs <= 0 || strings.TrimSpace(ev.AccountEmail) != "" {
				continue
			}
			if c.PoolKey != "" && poolOfModel != nil {
				if ep := strings.ToLower(strings.TrimSpace(poolOfModel(ev.Model))); ep != "" && ep != c.PoolKey {
					continue
				}
			}
			diff := absInt64(ev.TimestampMs - c.WindowStartMs)
			if diff <= matchWindowMs && diff < bestDiff {
				bestDiff = diff
				bestTs = ev.TimestampMs
			}
		}
		if bestTs > 0 {
			since := bestTs - leadBufferMs
			if since < 1 {
				since = 1
			}
			hints = append(hints, spi.UsageTimelineHint{
				AccountKey: c.AccountKey,
				SinceMs:    since,
				Source:     "window_fingerprint",
			})
		}
	}
	sort.Slice(hints, func(i, j int) bool { return hints[i].SinceMs < hints[j].SinceMs })
	return hints
}
