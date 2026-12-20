package calibration

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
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
	weightCost           float64
	weightDelta          float64
	baselineUsd          float64
	weightCredits        float64
	baselineUsdPer100    float64
	olderBaselineUsd100  float64
	cycleCount          int
	totalReqs           int
	latestPrev          *cycleLedgerRecord
	currentCycle        *cycleLedgerRecord
	olderBaseline       float64
	prevShiftEvent      bool
}

func (c *QuotaCalibrator) aggregateHistoryCyclesLocked(scopedID, legacyID, pricingMode string, currentResetMs int64) histAggregate {
	var agg histAggregate
	records := c.cycleLedger[scopedID]
	var past []cycleLedgerRecord
	for _, r := range records {
		if currentResetMs > 0 && absInt64(r.ResetTimeMs-currentResetMs) <= 10*60*1000 {
			if r.CleanDeltaFrac >= 0.02 && r.CleanCostUsd > 0 && r.FinalBudgetUsd > 0 {
				cp := r
				agg.currentCycle = &cp
			}
			continue
		}
		if r.CleanDeltaFrac < 0.02 || r.CleanCostUsd <= 0 {
			continue
		}
		past = append(past, r)
	}
	sort.Slice(past, func(i, j int) bool { return past[i].ResetTimeMs > past[j].ResetTimeMs })

	if len(past) >= 2 {
		var oldC, oldD, oldCrC, oldCr float64
		for _, r := range past[1:] {
			ageW := 1.0
			if currentResetMs > r.ResetTimeMs && r.ResetTimeMs > 0 {
				weeks := float64(currentResetMs-r.ResetTimeMs) / float64(7*24*3600*1000)
				ageW = math.Pow(0.5, weeks/cycleDecayHalfLifeWeeks)
			}
			oldC += ageW * r.CleanCostUsd
			oldD += ageW * r.CleanDeltaFrac
			if r.CleanDeltaCredits > 0 && r.UsdPer100Credits > 0 {
				oldCrC += ageW * r.CleanCostUsd
				oldCr += ageW * r.CleanDeltaCredits
			}
		}
		if oldD >= 0.10 {
			agg.olderBaseline = oldC / oldD
		}
		if oldCr >= 20 {
			agg.olderBaselineUsd100 = round4((oldCrC / oldCr) * 100.0)
		}
	}

	shiftAtten := 1.0
	var crCostSum float64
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
		if r.CleanDeltaCredits > 0 && r.UsdPer100Credits > 0 {
			crCostSum += w * r.CleanCostUsd
			agg.weightCredits += w * r.CleanDeltaCredits
		}
		agg.totalReqs += r.CleanRequests
		agg.cycleCount++
		if r.ShiftKind == "shrink" || r.ShiftKind == "expand" {
			shiftAtten *= postShiftDecayFactor
			agg.prevShiftEvent = true
		}
	}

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
			if mem.UsdPer100Credits > 0 {
				agg.baselineUsdPer100 = mem.UsdPer100Credits
				agg.weightCredits = math.Max(20, mem.CleanDeltaCredits)
			}
			agg.cycleCount = max(1, mem.CycleCount)
			agg.totalReqs = mem.CleanRequests
			return agg
		}
	}
	if agg.weightDelta > 0 {
		agg.baselineUsd = agg.weightCost / agg.weightDelta
	}
	if agg.weightCredits > 0 && crCostSum > 0 {
		agg.baselineUsdPer100 = round4((crCostSum / agg.weightCredits) * 100.0)
	}
	return agg
}

func (c *QuotaCalibrator) resolveEmpiricalRefLocked(in QuotaBucketInput, scopedID string, hist histAggregate, prior float64) (ref float64, isEmpirical bool) {
	lo, hi := creditSanityBounds(in, prior, hist.weightDelta, hist.totalReqs)
	if isCreditBucket(in) && hist.baselineUsdPer100 > 0 && hist.weightDelta >= 0.03 {
		if scaled := creditScaledBudget(hist.baselineUsdPer100, in.CreditsTotal); scaled > 0 {
			return math.Max(lo, math.Min(hi, scaled)), true
		}
	}
	if !isCreditBucket(in) && hist.baselineUsd > 0 && hist.weightDelta >= 0.03 {
		return math.Max(lo, math.Min(hi, hist.baselineUsd)), true
	}
	if !isCreditBucket(in) && hist.currentCycle != nil && hist.currentCycle.FinalBudgetUsd > 0 && hist.currentCycle.CleanDeltaFrac >= 0.03 {
		return math.Max(lo, math.Min(hi, hist.currentCycle.FinalBudgetUsd)), true
	}
	if in.CrossCheckBudgetUsd > 0 {
		return math.Max(lo, math.Min(hi, in.CrossCheckBudgetUsd)), true
	}
	if rate, ok := c.lookupCreditRateLocked(in); ok {
		if scaled := creditScaledBudget(rate.UsdPer100Credits, in.CreditsTotal); scaled > 0 {
			return math.Max(lo, math.Min(hi, scaled)), true
		}
	}
	scopedTier := scopedTierPoolKey(in)
	if !isCreditBucket(in) {
		if tmem, ok := c.lookupTierMemoryLocked(scopedTier, in.TierPoolKey, in.PricingMode); ok && tmem.BudgetUsd > 0 {
			return math.Max(lo, math.Min(hi, tmem.BudgetUsd)), true
		}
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
		return i18n.T("ai.usage.noteOfficial")
	case "calibrated":
		cov := b.TotalCleanDeltaFrac
		if cov <= 0 {
			cov = b.CleanDeltaFraction
		}
		if b.CalibratedCycleCount > 1 && cov > 0 {
			return i18n.T("ai.usage.noteCalibratedCycles", i18n.Vars{"cycles": b.CalibratedCycleCount, "pct": fmt.Sprintf("%.0f", cov*100.0)})
		}
		if b.CleanSegmentCount > 0 && b.CleanDeltaCredits > 0 && b.CleanObservedCostUsd > 0 {
			return i18n.T("ai.usage.noteCalibratedCredits", i18n.Vars{"segs": b.CleanSegmentCount, "cost": fmt.Sprintf("%.2f", b.CleanObservedCostUsd), "credits": fmt.Sprintf("%.1f", b.CleanDeltaCredits)})
		}
		if b.CleanSegmentCount > 0 && b.CleanDeltaFraction > 0 && b.CleanObservedCostUsd > 0 {
			return i18n.T("ai.usage.noteCalibratedFrac", i18n.Vars{"segs": b.CleanSegmentCount, "cost": fmt.Sprintf("%.2f", b.CleanObservedCostUsd), "pct": fmt.Sprintf("%.1f", b.CleanDeltaFraction*100.0)})
		}
		return i18n.T("ai.usage.noteCalibratedFallback")
	case "credit_rate":
		return i18n.T("ai.usage.noteCreditRate")
	case "ewma":
		if b.CalibratedCycleCount > 0 && b.TotalCleanDeltaFrac > 0 {
			return i18n.T("ai.usage.noteEwmaCycles", i18n.Vars{"cycles": b.CalibratedCycleCount, "pct": fmt.Sprintf("%.0f", b.TotalCleanDeltaFrac*100.0)})
		}
		return i18n.T("ai.usage.noteEwmaFallback")
	case "cross_window":
		return i18n.T("ai.usage.noteCrossWindow")
	case "tier_pool":
		return i18n.T("ai.usage.noteTierPool")
	default:
		return i18n.T("ai.usage.noteDefault")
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
