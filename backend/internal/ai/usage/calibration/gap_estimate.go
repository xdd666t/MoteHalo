package calibration

import (
	"fmt"
	"math"
	"strings"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

type cleanSummaryMetrics struct {
	delta             float64
	cost              float64
	reqs              int
	segCount          int
	usedWholeFallback bool
	hasCurClean       bool
}

type regimeShiftResult struct {
	shiftKind        string
	shiftPct         float64
	baselineBefore   float64
	effHistCost      float64
	effHistDelta     float64
	isCreditUnitShift bool
}

type predictedBudgetResult struct {
	predicted      float64
	source         string
	confidence     string
	tierPoolSource bool
	ratioHintSrc   string
	totalEmpCost   float64
	totalEmpDelta  float64
	totalEmpReqs   int
	cycleCount     int
}

// computeEstimateLocked 执行统一的多周期累积统计校准、物理不对称防污染过滤、双层跨机拼合与官方暗改检测。
func (c *QuotaCalibrator) computeEstimateLocked(
	in QuotaBucketInput, scopedID string, cycleStartMs, nowMs int64,
	cur quotaCheckpoint, history []quotaCheckpoint, remoteGapLocked bool,
	syncedOtherUsd float64, syncedDevCount int, allowWrite bool,
) (spi.BucketEstimate, bool, []GapSegment) {
	basePrior := in.PriorBudgetUsd
	if basePrior <= 0 {
		basePrior = 50.0
	}
	sharedRate, hasSharedRate := c.lookupCreditRateLocked(in)
	prior := effectiveCreditPrior(in, basePrior, sharedRate, hasSharedRate)
	hist := c.aggregateHistoryCyclesLocked(in, scopedID, in.ResetTimeMs)
	refBudget, hasEmpRef := c.resolveEmpiricalRefLocked(in, scopedID, hist, prior)

	frac := clamp01(in.RemainingFraction)
	delta := 1.0 - frac
	pts := trimPostResetCheckpoints(mergeTimelineCheckpoints(history, in.ExtraCheckpoints, cur, cycleStartMs))
	hasFullStart := len(pts) > 0 && pts[0].Fraction >= 0.995
	finePrec := hasFinePrecision(pts)
	minStepFrac, minEmpDelta := 0.005, 0.03
	if finePrec {
		minStepFrac, minEmpDelta = 0.002, 0.02
	}

	startToleranceMs := resolveRemoteStartToleranceMs(in)
	effectiveStartMs := cycleStartMs
	if hasFullStart && pts[0].ObservedRequests == 0 && pts[0].AtMs > effectiveStartMs {
		effectiveStartMs = pts[0].AtMs
	}
	startedRemotely := !in.FixedCadence && in.FirstLocalEventMs > 0 && effectiveStartMs > 0 && in.FirstLocalEventMs-effectiveStartMs > startToleranceMs
	hasRemoteGap := remoteGapLocked ||
		(!hasFullStart && len(pts) > 0 && pts[0].Fraction < 0.995 && pts[0].ObservedRequests == 0 && syncedOtherUsd <= 0) ||
		(startedRemotely && syncedOtherUsd <= 0 && delta >= 0.01)
	if delta < 0.01 && cur.ObservedRequests == 0 {
		hasRemoteGap = false
	}

	var cleanSegs []cleanCalibSeg
	var gapSegs []GapSegment
	if delta > 0 && len(pts) >= 2 {
		var segRemote bool
		cleanSegs, gapSegs, segRemote = extractCleanCalibrationSegments(pts, minStepFrac, refBudget, prior, hasEmpRef, finePrec)
		hasRemoteGap = hasRemoteGap || segRemote
	}

	clean := summarizeCleanSegments(cleanSegs, cur, in, delta, minEmpDelta, refBudget, syncedOtherUsd, hasFullStart, startedRemotely, &hasRemoteGap)
	clean.hasCurClean = isCurrentCleanUsable(clean, minEmpDelta, hist.weightDelta)

	shift := detectRegimeShift(in, clean, hist)
	budget := c.resolvePredictedBudgetLocked(in, clean, hist, shift, prior, refBudget, sharedRate, hasSharedRate, hasFullStart, finePrec)

	predictedRounded := round2(budget.predicted)
	estGapUsd, gapFrac, estTotalUsd := computeObservedGap(cur.ObservedCost+syncedOtherUsd, delta, predictedRounded, budget.source, &hasRemoteGap)

	shouldPersist := clean.hasCurClean && (budget.confidence == "high" || budget.confidence == "medium" || canPersistCreditInitialSample(in, clean, hasRemoteGap))
	if allowWrite && shouldPersist {
		c.persistCalibrationResultLocked(in, scopedID, cycleStartMs, nowMs, cur, syncedOtherUsd, estGapUsd, hasRemoteGap, clean, shift, budget, predictedRounded)
	}

	return buildBucketEstimateResult(in, frac, cycleStartMs, nowMs, cur, syncedOtherUsd, syncedDevCount, estGapUsd, gapFrac, estTotalUsd, hasRemoteGap, clean, budget, predictedRounded), hasRemoteGap, gapSegs
}

func summarizeCleanSegments(
	cleanSegs []cleanCalibSeg,
	cur quotaCheckpoint,
	in QuotaBucketInput,
	delta, minEmpDelta, refBudget, syncedOtherUsd float64,
	hasFullStart, startedRemotely bool,
	hasRemoteGap *bool,
) cleanSummaryMetrics {
	var segDelta, segCost float64
	segReqs := 0
	for _, s := range cleanSegs {
		segDelta += s.dFrac
		segCost += s.dCost
		segReqs += s.dReqs
	}
	res := cleanSummaryMetrics{
		delta:    segDelta,
		cost:     segCost,
		reqs:     segReqs,
		segCount: len(cleanSegs),
	}

	combinedCost := cur.ObservedCost + syncedOtherUsd
	wholeEligible := delta >= 0.01 && cur.ObservedRequests >= 3 && cur.ObservedTokens > 0 && cur.UnpricedRequests == 0 && !in.HistoryTruncated && combinedCost > 0
	if !wholeEligible {
		return res
	}
	admitWhole := evaluateWholeCycleAdmission(delta, combinedCost, segDelta, segCost, minEmpDelta, refBudget, syncedOtherUsd, cur.ObservedRequests, hasFullStart, startedRemotely, hasRemoteGap)
	if admitWhole && delta > res.delta+0.005 {
		res.delta = delta
		res.cost = combinedCost
		res.reqs = cur.ObservedRequests
		if res.segCount == 0 {
			res.segCount = 1
		}
		res.usedWholeFallback = !hasFullStart && segDelta < minEmpDelta
	}
	return res
}

func evaluateWholeCycleAdmission(
	delta, combinedCost, segDelta, segCost, minEmpDelta, refBudget, syncedOtherUsd float64,
	obsReqs int,
	hasFullStart, startedRemotely bool,
	hasRemoteGap *bool,
) bool {
	rawWhole := combinedCost / delta
	if !*hasRemoteGap && (hasFullStart || (!startedRemotely && syncedOtherUsd == 0)) {
		lowFactor := asymmetricLowFactor
		if !hasFullStart {
			lowFactor = wholeCycleLowFactor
		}
		wholeHigh := outlierHighFactor
		if delta >= 0.05 && obsReqs >= 6 {
			wholeHigh = sanityMaxFactor
		}
		if segDelta >= minEmpDelta && segCost > 0 {
			segImplied := segCost / segDelta
			if rawWhole >= segImplied*0.75 && rawWhole <= segImplied*1.35 {
				return true
			}
			if rawWhole < segImplied*0.75 {
				*hasRemoteGap = true
			}
			return false
		}
		if rawWhole < refBudget*lowFactor {
			*hasRemoteGap = true
			return false
		}
		if !hasFullStart && delta < 0.03 && obsReqs < 10 && rawWhole < refBudget*0.75 {
			*hasRemoteGap = true
			return false
		}
		return rawWhole <= refBudget*wholeHigh
	}
	if syncedOtherUsd > 0 && segDelta >= minEmpDelta && segCost > 0 {
		segImplied := segCost / segDelta
		return rawWhole >= segImplied*0.75 && rawWhole <= segImplied*1.35
	}
	return false
}

func isCurrentCleanUsable(clean cleanSummaryMetrics, minEmpDelta, histWeightDelta float64) bool {
	if clean.reqs < 3 || clean.cost <= 0 {
		return false
	}
	if clean.delta >= minEmpDelta {
		return true
	}
	return histWeightDelta >= 0.05 && clean.delta >= 0.01
}

func detectRegimeShift(in QuotaBucketInput, clean cleanSummaryMetrics, hist histAggregate) regimeShiftResult {
	useCreditUnit := isCreditBucket(in) && hist.baselineUsdPer100 > 0
	baseVal := hist.baselineUsd
	olderBase := hist.olderBaseline
	if useCreditUnit {
		baseVal = hist.baselineUsdPer100
		olderBase = hist.olderBaselineUsd100
	}
	res := regimeShiftResult{
		baselineBefore:    baseVal,
		effHistCost:       hist.weightCost,
		effHistDelta:      hist.weightDelta,
		isCreditUnitShift: useCreditUnit,
	}
	if !clean.hasCurClean || baseVal <= 0 || hist.weightDelta < 0.15 {
		return res
	}
	curMetric := clean.cost / clean.delta
	if useCreditUnit {
		curMetric = computeUsdPer100(curMetric, in.CreditsTotal)
	}
	relDiff := (curMetric - baseVal) / baseVal
	singleShift := clean.delta >= singleCycleShiftDeltaMin && clean.reqs >= singleCycleShiftReqsMin && math.Abs(relDiff) > singleCycleShiftRatio
	twoCycleShift := false
	if !singleShift && clean.delta >= twoCycleShiftDeltaMin && clean.reqs >= twoCycleShiftReqsMin &&
		hist.latestPrev != nil && hist.latestPrev.CleanDeltaFrac >= twoCycleShiftDeltaMin && olderBase > 0 {
		prevMetric := hist.latestPrev.ImpliedBudgetUsd
		if useCreditUnit {
			prevMetric = hist.latestPrev.UsdPer100Credits
		}
		if prevMetric > 0 {
			prevRel := (prevMetric - olderBase) / olderBase
			curVsOld := (curMetric - olderBase) / olderBase
			if math.Abs(prevRel) > twoCycleShiftRatio && math.Abs(curVsOld) > twoCycleShiftRatio &&
				((prevRel > 0 && curVsOld > 0) || (prevRel < 0 && curVsOld < 0)) {
				twoCycleShift = true
				res.baselineBefore = olderBase
				relDiff = curVsOld
			}
		}
	}
	if singleShift || twoCycleShift {
		if relDiff < 0 {
			res.shiftKind = "shrink"
		} else {
			res.shiftKind = "expand"
		}
		res.shiftPct = math.Round(relDiff*1000) / 10
		res.effHistCost *= postShiftDecayFactor
		res.effHistDelta *= postShiftDecayFactor
	}
	return res
}

func (c *QuotaCalibrator) resolvePredictedBudgetLocked(
	in QuotaBucketInput,
	clean cleanSummaryMetrics,
	hist histAggregate,
	shift regimeShiftResult,
	prior, refBudget float64,
	sharedRate calibratedCreditRate,
	hasSharedRate bool,
	hasFullStart, finePrec bool,
) predictedBudgetResult {
	res := predictedBudgetResult{
		predicted:     prior,
		source:        "prior",
		confidence:    "prior",
		totalEmpCost:  shift.effHistCost,
		totalEmpDelta: shift.effHistDelta,
		totalEmpReqs:  hist.totalReqs,
		cycleCount:    hist.cycleCount,
	}
	if clean.hasCurClean {
		res.totalEmpCost += clean.cost
		res.totalEmpDelta += clean.delta
		res.totalEmpReqs += clean.reqs
		res.cycleCount++
	}
	loSanity, hiSanity := creditSanityBounds(in, prior, res.totalEmpDelta, res.totalEmpReqs)

	if clean.hasCurClean {
		if cur := hist.currentCycle; !isCreditBucket(in) && cur != nil && cur.FinalBudgetUsd > 0 &&
			cur.CleanDeltaFrac >= 0.05 && cur.CleanDeltaFrac > clean.delta*1.5 &&
			(cur.Confidence == "high" || cur.Confidence == "medium") {
			return resolveCurrentCycleFallback(in, cur, loSanity, hiSanity, prior, hist.cycleCount)
		}
		rawEmp := res.totalEmpCost / res.totalEmpDelta
		if isCreditBucket(in) && shift.effHistDelta >= 0.03 && hist.baselineUsdPer100 > 0 {
			// 多周期积分账号按当前总积分将历史每百积分单价折算到本周期量纲后再与本周期实测混合
			histScaled := creditScaledBudget(hist.baselineUsdPer100, in.CreditsTotal)
			rawEmp = (clean.cost + histScaled*shift.effHistDelta) / (clean.delta + shift.effHistDelta)
		}
		estUsd := rawEmp
		if shift.effHistDelta < 0.03 {
			k0 := coarseShrinkageK
			if finePrec {
				k0 = fineShrinkageK
			}
			effK := k0 / (1.0 + math.Pow(res.totalEmpDelta/decoupleScaleDelta, 2))
			w := res.totalEmpDelta / (res.totalEmpDelta + effK)
			estUsd = w*rawEmp + (1.0-w)*refBudget
		}
		res.predicted = math.Max(loSanity, math.Min(hiSanity, estUsd))
		res.source = "calibrated"
		res.confidence = classifyCalibratedConfidence(clean.usedWholeFallback, hasFullStart, hist.cycleCount, res.totalEmpDelta, res.totalEmpReqs)
		return res
	}
	return c.resolveFallbackBudgetLocked(in, hist, prior, loSanity, hiSanity, sharedRate, hasSharedRate, res)
}

func clampSanity(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }

func resolveCurrentCycleFallback(in QuotaBucketInput, cur *cycleLedgerRecord, lo, hi, prior float64, pastCycles int) predictedBudgetResult {
	pred := blendShortWithCrossWindow(in, clampSanity(cur.FinalBudgetUsd, lo, hi), cur.CleanDeltaFrac, prior)
	return predictedBudgetResult{
		predicted: pred, source: "ewma",
		confidence: spi.NonEmptyOr(cur.Confidence, classifyEWMAConfidence(cur.CleanDeltaFrac)),
		totalEmpCost: cur.CleanCostUsd, totalEmpDelta: cur.CleanDeltaFrac, totalEmpReqs: cur.CleanRequests,
		cycleCount: max(1, pastCycles+1),
	}
}

func (c *QuotaCalibrator) resolveFallbackBudgetLocked(in QuotaBucketInput, hist histAggregate, prior, lo, hi float64, sharedRate calibratedCreditRate, hasSharedRate bool, res predictedBudgetResult) predictedBudgetResult {
	if isCreditBucket(in) {
		if hist.baselineUsdPer100 > 0 && hist.weightDelta >= 0.03 {
			if scaled := creditScaledBudget(hist.baselineUsdPer100, in.CreditsTotal); scaled > 0 {
				res.predicted, res.source, res.confidence = clampSanity(scaled, lo, hi), "ewma", classifyEWMAConfidence(hist.weightDelta)
				return res
			}
		}
		if in.CrossCheckBudgetUsd > 0 {
			res.predicted, res.source, res.confidence, res.ratioHintSrc = clampSanity(in.CrossCheckBudgetUsd, lo, hi), "cross_window", "medium", spi.NonEmptyOr(in.CrossCheckSource, "pair_ratio")
			return res
		}
		if hasSharedRate && sharedRate.UsdPer100Credits > 0 {
			if scaled := creditScaledBudget(sharedRate.UsdPer100Credits, in.CreditsTotal); scaled > 0 {
				res.predicted, res.source, res.confidence = clampSanity(scaled, lo, hi), "credit_rate", spi.NonEmptyOr(sharedRate.Confidence, "medium")
			}
		}
		return res
	}
	if hist.baselineUsd > 0 && hist.weightDelta >= 0.03 {
		res.predicted = blendShortWithCrossWindow(in, clampSanity(hist.baselineUsd, lo, hi), hist.weightDelta, prior)
		res.source, res.confidence = "ewma", classifyEWMAConfidence(hist.weightDelta)
		return res
	}
	if hist.currentCycle != nil && hist.currentCycle.FinalBudgetUsd > 0 && hist.currentCycle.CleanDeltaFrac >= 0.03 {
		return resolveCurrentCycleFallback(in, hist.currentCycle, lo, hi, prior, hist.cycleCount)
	}
	if mem, ok := c.lookupAccountMemoryForInputLocked(in, scopedHistoryID(in)); ok && mem.BudgetUsd > 0 {
		res.predicted = blendShortWithCrossWindow(in, clampSanity(mem.BudgetUsd, lo, hi), mem.SampleWeight, prior)
		res.source, res.confidence = "ewma", spi.NonEmptyOr(mem.Confidence, "medium")
		return res
	}
	if in.CrossCheckBudgetUsd > 0 {
		res.predicted, res.source, res.confidence, res.ratioHintSrc = clampSanity(in.CrossCheckBudgetUsd, lo, hi), "cross_window", "medium", spi.NonEmptyOr(in.CrossCheckSource, "pair_ratio")
		return res
	}
	if tmem, ok := c.lookupTierMemoryLocked(scopedTierPoolKey(in), in.TierPoolKey, in.PricingMode); ok && tmem.BudgetUsd > 0 {
		res.predicted, res.source, res.confidence, res.tierPoolSource = clampSanity(tmem.BudgetUsd, lo, hi), "tier_pool", "medium", true
	}
	return res
}

func classifyCalibratedConfidence(usedWholeFallback, hasFullStart bool, histCycles int, totalDelta float64, totalReqs int) string {
	switch {
	case usedWholeFallback && !hasFullStart && histCycles == 0:
		return "low"
	case totalDelta >= 0.15 && totalReqs >= 12:
		return "high"
	case totalDelta >= 0.05 && totalReqs >= 6:
		return "medium"
	default:
		return "low"
	}
}

func classifyEWMAConfidence(weightDelta float64) string {
	switch {
	case weightDelta >= 0.20:
		return "high"
	case weightDelta >= 0.06:
		return "medium"
	default:
		return "low"
	}
}

func computeObservedGap(knownObserved, delta, predictedRounded float64, source string, hasRemoteGap *bool) (estGapUsd, gapFrac, estTotalUsd float64) {
	if source != "prior" && delta >= 0.01 && predictedRounded > 0 {
		impliedUsedUsd := predictedRounded * delta
		deadband := math.Max(gapDeadbandMinUsd, predictedRounded*gapDeadbandRatio)
		if impliedUsedUsd-knownObserved > deadband {
			estGapUsd = round2(impliedUsedUsd - knownObserved)
			gapFrac = round4(clamp01(estGapUsd / predictedRounded))
			*hasRemoteGap = true
		}
	} else if delta >= 0.01 && knownObserved <= 0 {
		*hasRemoteGap = true
	}
	estTotalUsd = round2(knownObserved + estGapUsd)
	return estGapUsd, gapFrac, estTotalUsd
}

func (c *QuotaCalibrator) persistCalibrationResultLocked(
	in QuotaBucketInput,
	scopedID string,
	cycleStartMs, nowMs int64,
	cur quotaCheckpoint,
	syncedOtherUsd, estGapUsd float64,
	hasRemoteGap bool,
	clean cleanSummaryMetrics,
	shift regimeShiftResult,
	budget predictedBudgetResult,
	predictedRounded float64,
) {
	curImplied := round2(clean.cost / clean.delta)
	var cleanDeltaCr, curUsdPer100, finalUsdPer100 float64
	if isCreditBucket(in) {
		cleanDeltaCr = round2(clean.delta * in.CreditsTotal)
		curUsdPer100 = computeUsdPer100(curImplied, in.CreditsTotal)
		finalUsdPer100 = computeUsdPer100(predictedRounded, in.CreditsTotal)
	}
	if in.ResetTimeMs > 0 {
		recShiftPct := shift.shiftPct
		if shift.shiftKind == "" && shift.baselineBefore > 0 {
			cmpVal := curImplied
			if shift.isCreditUnitShift && curUsdPer100 > 0 {
				cmpVal = curUsdPer100
			}
			recShiftPct = math.Round((cmpVal-shift.baselineBefore)/shift.baselineBefore*1000) / 10
		}
		c.upsertCycleLedgerDirectLocked(scopedID, cycleLedgerRecord{
			HistoryID: scopedID, Platform: strings.ToLower(strings.TrimSpace(in.Platform)),
			AccountKey: strings.ToLower(strings.TrimSpace(in.AccountKey)), BucketKey: in.BucketKey,
			PoolKey: in.PoolKey, Period: in.Period, Label: in.Label,
			Tier: normalizeTierTag(in.Tier), PricingMode: normalizePricingTag(in.PricingMode),
			CycleStartMs: cycleStartMs, ResetTimeMs: in.ResetTimeMs,
			CleanCostUsd: round2(clean.cost), CleanDeltaFrac: round4(clean.delta),
			CleanRequests: clean.reqs, CleanSegments: clean.segCount,
			ImpliedBudgetUsd: curImplied, FinalBudgetUsd: predictedRounded,
			BaselineBeforeUsd: round2(shift.baselineBefore), ShiftKind: shift.shiftKind, ShiftPct: recShiftPct,
			Confidence: budget.confidence, HasRemoteGap: hasRemoteGap,
			ObservedLocalUsd: round2(cur.ObservedCost), SyncedOtherUsd: round2(syncedOtherUsd),
			EstimatedGapUsd: estGapUsd, CreditsUsed: round2(in.CreditsUsed), CreditsTotal: round2(in.CreditsTotal),
			CleanDeltaCredits: cleanDeltaCr, UsdPer100Credits: finalUsdPer100, UpdatedAt: nowMs,
		})
	}
	c.memories[scopedID] = calibratedMemory{
		BudgetUsd: predictedRounded, UsdPer100Credits: finalUsdPer100, UpdatedAt: nowMs, Confidence: budget.confidence,
		SampleWeight: round4(math.Min(6.0, budget.totalEmpDelta)), CleanCostUsd: round2(budget.totalEmpCost),
		CleanDeltaFrac: round4(budget.totalEmpDelta), CleanDeltaCredits: cleanDeltaCr, CleanRequests: budget.totalEmpReqs,
		CycleCount: max(1, budget.cycleCount), Tier: normalizeTierTag(in.Tier),
		PricingMode: normalizePricingTag(in.PricingMode), AccountKey: strings.ToLower(strings.TrimSpace(in.AccountKey)),
	}
	if isCreditBucket(in) && curUsdPer100 > 0 && cleanDeltaCr > 0 {
		c.updateCreditRateMemoryLocked(in, curUsdPer100, cleanDeltaCr, clean.cost, clean.reqs, budget.confidence, nowMs)
	} else if tk := scopedTierPoolKey(in); tk != "" && c.tierMemories != nil {
		c.updateTierPoolMemoryLocked(tk, predictedRounded, clean.delta, clean.reqs, budget.confidence, normalizeTierTag(in.Tier), normalizePricingTag(in.PricingMode), nowMs)
	}
	if (shift.shiftKind == "shrink" || shift.shiftKind == "expand") && !strings.EqualFold(in.Period, "5h") && in.ResetTimeMs > 0 {
		actionText := i18n.T("ai.usage.shiftShrink")
		if shift.shiftKind == "expand" {
			actionText = i18n.T("ai.usage.shiftExpand")
		}
		unitKind, baseBefore, newVal := "", round2(shift.baselineBefore), curImplied
		evidence := i18n.T("ai.usage.shiftEvidence", i18n.Vars{"action": actionText, "pct": fmt.Sprintf("%.1f", clean.delta*100.0), "reqs": clean.reqs})
		if shift.isCreditUnitShift && curUsdPer100 > 0 {
			unitKind, baseBefore, newVal = "per_100_credits", round4(shift.baselineBefore), round4(curUsdPer100)
			evidence = i18n.T("ai.usage.shiftEvidenceCredits", i18n.Vars{"action": actionText, "credits": fmt.Sprintf("%.1f", cleanDeltaCr), "reqs": clean.reqs})
		}
		c.upsertOfficialShiftLocked(spi.OfficialQuotaShiftEvent{
			ID: fmt.Sprintf("shift|%s|%d", scopedID, in.ResetTimeMs),
			Platform: strings.ToLower(strings.TrimSpace(in.Platform)), AccountKey: strings.ToLower(strings.TrimSpace(in.AccountKey)),
			BucketKey: in.BucketKey, PoolKey: in.PoolKey, Label: in.Label,
			Tier: normalizeTierTag(in.Tier), PricingMode: normalizePricingTag(in.PricingMode),
			CycleStartMs: cycleStartMs, ResetTimeMs: in.ResetTimeMs, DetectedAtMs: nowMs,
			Kind: shift.shiftKind, UnitKind: unitKind, BaselineBeforeUsd: baseBefore, NewBudgetUsd: newVal,
			ShiftPct: shift.shiftPct, CleanDeltaFrac: round4(clean.delta), CleanRequests: clean.reqs,
			Evidence: evidence,
		})
	}
}

func buildBucketEstimateResult(
	in QuotaBucketInput,
	frac float64,
	cycleStartMs, nowMs int64,
	cur quotaCheckpoint,
	syncedOtherUsd float64,
	syncedDevCount int,
	estGapUsd, gapFrac, estTotalUsd float64,
	hasRemoteGap bool,
	clean cleanSummaryMetrics,
	budget predictedBudgetResult,
	predictedRounded float64,
) spi.BucketEstimate {
	var expectedPace *float64
	if in.WindowMs > 0 && in.ResetTimeMs > nowMs {
		remRatio := clamp01(float64(in.ResetTimeMs-nowMs) / float64(in.WindowMs))
		v := math.Round(remRatio*1000) / 10
		expectedPace = &v
	}
	out := spi.BucketEstimate{
		BucketKey: in.BucketKey, PoolKey: in.PoolKey, Period: in.Period, Label: in.Label,
		RemainingFraction: frac, CycleStartMs: cycleStartMs, ResetTimeMs: in.ResetTimeMs,
		PredictedTotalUsd: predictedRounded, RemainingUsd: round2(predictedRounded * frac),
		ObservedCostUsd: round4(cur.ObservedCost), SyncedOtherCostUsd: round2(syncedOtherUsd),
		SyncedDeviceCount: syncedDevCount, EstimatedGapCostUsd: estGapUsd, EstimatedTotalCostUsd: estTotalUsd,
		GapFraction: gapFrac, ObservedTokens: cur.ObservedTokens, ObservedRequests: cur.ObservedRequests,
		CleanDeltaFraction: round4(clean.delta), CleanSegmentCount: clean.segCount,
		CleanObservedCostUsd: round2(clean.cost), CleanRequests: clean.reqs,
		TotalCleanDeltaFrac: round4(budget.totalEmpDelta), CalibratedCycleCount: budget.cycleCount,
		RatioHintSource: budget.ratioHintSrc, Confidence: budget.confidence,
		Source: budget.source, TierPoolSource: budget.tierPoolSource,
		HasRemoteGap: hasRemoteGap, ExpectedPacePct: expectedPace,
	}
	if isCreditBucket(in) {
		u, tot := round2(in.CreditsUsed), round2(in.CreditsTotal)
		out.CreditsUsed, out.CreditsTotal = &u, &tot
		if clean.delta > 0 {
			out.CleanDeltaCredits = round2(clean.delta * in.CreditsTotal)
		}
		if budget.source != "prior" && predictedRounded > 0 {
			if rate := computeUsdPer100(predictedRounded, in.CreditsTotal); rate > 0 {
				out.UsdPer100Credits = &rate
				out.CreditRateSource = budget.source
			}
		}
	}
	return out
}
