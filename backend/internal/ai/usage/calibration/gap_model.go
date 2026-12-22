package calibration

import (
	"math"
	"sort"
	"strings"
)

const (
	gapDeadbandMinUsd        = 0.50
	gapDeadbandRatio         = 0.015
	coarseShrinkageK         = 0.045
	fineShrinkageK           = 0.025
	decoupleScaleDelta       = 0.08
	asymmetricLowFactor      = 0.35
	wholeCycleLowFactor      = 0.55
	outlierHighFactor        = 3.5
	sanityMinFactor          = 0.10
	sanityMaxFactor          = 12.0
	strongSanityMinFactor       = 0.05
	strongSanityMaxFactor       = 25.0
	remoteStartToleranceLongMs  = 15 * 60 * 1000
	remoteStartToleranceShortMs = 90 * 1000
	cycleDecayHalfLifeWeeks     = 6.0
	singleCycleShiftDeltaMin = 0.15
	singleCycleShiftReqsMin  = 15
	singleCycleShiftRatio    = 0.35
	twoCycleShiftDeltaMin    = 0.08
	twoCycleShiftReqsMin     = 8
	twoCycleShiftRatio       = 0.25
	postShiftDecayFactor     = 0.15
)

// GapSegment 记录两个远端检查点之间确认发生的跨端/断层配额跌幅区间。
type GapSegment struct {
	StartMs   int64   `json:"startMs"`
	EndMs     int64   `json:"endMs"`
	DeltaFrac float64 `json:"deltaFrac"`
	Kind      string  `json:"kind"` // remote_gap | suspected_remote_gap
}

func isShortWindowBucket(in QuotaBucketInput) bool {
	return strings.EqualFold(strings.TrimSpace(in.Period), "5h") || (in.WindowMs > 0 && in.WindowMs <= 6*3600*1000)
}

func resolveRemoteStartToleranceMs(in QuotaBucketInput) int64 {
	if isShortWindowBucket(in) {
		return remoteStartToleranceShortMs
	}
	return remoteStartToleranceLongMs
}

// blendShortWithCrossWindow 利用本账号高置信长窗（经双窗比例折算）反校低权重或偏斜的短窗记忆。
func blendShortWithCrossWindow(in QuotaBucketInput, selfUsd, selfWeight, prior float64) float64 {
	if isCreditBucket(in) || !isShortWindowBucket(in) || !in.CrossCheckAccountOwned ||
		in.CrossCheckBudgetUsd <= 0 || in.CrossCheckWeight < 0.35 || selfUsd <= 0 {
		return selfUsd
	}
	cross := math.Max(prior*sanityMinFactor, math.Min(prior*sanityMaxFactor, in.CrossCheckBudgetUsd))
	if cross < selfUsd*0.75 || cross > selfUsd*1.35 {
		return selfUsd
	}
	alpha := math.Min(0.65, in.CrossCheckWeight/(in.CrossCheckWeight+math.Max(0.15, selfWeight)))
	return round2((1.0-alpha)*selfUsd + alpha*cross)
}

type cleanCalibSeg struct {
	startMs int64
	endMs   int64
	dFrac   float64
	dCost   float64
	dTok    int64
	dReqs   int
	implied float64
}

func trimPostResetCheckpoints(pts []quotaCheckpoint) []quotaCheckpoint {
	startIdx := 0
	for i := 1; i < len(pts); i++ {
		if pts[i].Fraction-pts[i-1].Fraction >= 0.05 {
			// 若总积分增长（如签到/加量包）且已用积分未回落，不属于周期重置。
			if pts[i].CreditsTotal > pts[i-1].CreditsTotal+0.5 && pts[i].CreditsUsed >= pts[i-1].CreditsUsed-0.5 {
				continue
			}
			startIdx = i
		}
	}
	return pts[startIdx:]
}

func extractCleanCalibrationSegments(
	pts []quotaCheckpoint,
	minStepFrac, refBudget, prior float64,
	hasEmpRef, finePrec bool,
) ([]cleanCalibSeg, []GapSegment, bool) {
	var cleanSegs []cleanCalibSeg
	var gapSegs []GapSegment
	hasRemoteGap := false

	anchor := pts[0]
	for i := 1; i < len(pts); i++ {
		next := pts[i]
		if next.UnpricedRequests > anchor.UnpricedRequests {
			anchor = next
			continue
		}
		dFrac := anchor.Fraction - next.Fraction
		if anchor.CreditsTotal > 0 && next.CreditsTotal > 0 && math.Abs(next.CreditsTotal-anchor.CreditsTotal) > 0.5 {
			dCr := next.CreditsUsed - anchor.CreditsUsed
			if dCr <= 0 {
				anchor = next
				continue
			}
			dFrac = dCr / next.CreditsTotal
		}
		if dFrac < minStepFrac {
			continue
		}
		seg, gap, remoteDetected, accepted := classifyCheckpointStep(anchor, next, dFrac, refBudget, prior, hasEmpRef, finePrec)
		if remoteDetected {
			hasRemoteGap = true
		}
		if gap != nil {
			gapSegs = append(gapSegs, *gap)
		}
		if accepted {
			cleanSegs = append(cleanSegs, seg)
		}
		anchor = next
	}

	if len(cleanSegs) >= 2 {
		var extraGaps []GapSegment
		var extraRemote bool
		cleanSegs, extraGaps, extraRemote = filterUpperClusterOutliers(cleanSegs)
		if extraRemote {
			hasRemoteGap = true
		}
		gapSegs = append(gapSegs, extraGaps...)
	}
	return cleanSegs, gapSegs, hasRemoteGap
}

func isLowRatioRemoteGap(dFrac, dCost, refBudget float64, finePrec bool) bool {
	if refBudget <= 0 || dFrac <= 0 {
		return false
	}
	if dFrac >= 0.03 {
		return dCost/dFrac < refBudget*asymmetricLowFactor
	}
	if finePrec && dFrac >= 0.005 {
		effFrac := math.Max(0.002, dFrac-0.001)
		return dCost/effFrac < refBudget*asymmetricLowFactor
	}
	if !finePrec && dFrac >= 0.015 {
		effFrac := math.Max(0.005, dFrac-0.01)
		return dCost/effFrac < refBudget*asymmetricLowFactor
	}
	return false
}

func classifyCheckpointStep(
	anchor, next quotaCheckpoint,
	dFrac, refBudget, prior float64,
	hasEmpRef, finePrec bool,
) (cleanCalibSeg, *GapSegment, bool, bool) {
	dReqs := next.ObservedRequests - anchor.ObservedRequests
	dTok := next.ObservedTokens - anchor.ObservedTokens
	dCost := next.ObservedCost - anchor.ObservedCost

	if dReqs <= 0 || dTok <= 0 || dCost <= 0 {
		return cleanCalibSeg{}, &GapSegment{
			StartMs: anchor.AtMs, EndMs: next.AtMs, DeltaFrac: round4(dFrac), Kind: "remote_gap",
		}, true, false
	}
	implied := dCost / dFrac
	if isLowRatioRemoteGap(dFrac, dCost, refBudget, finePrec) {
		var gap *GapSegment
		estLocalFrac := math.Min(dFrac, dCost/math.Max(1, refBudget))
		if remGap := dFrac - estLocalFrac; remGap > 0.005 {
			gap = &GapSegment{
				StartMs: anchor.AtMs, EndMs: next.AtMs, DeltaFrac: round4(remGap), Kind: "suspected_remote_gap",
			}
		}
		return cleanCalibSeg{}, gap, true, false
	}
	highLimit := outlierHighFactor
	if dFrac >= 0.03 && dReqs >= 3 {
		highLimit = sanityMaxFactor
	}
	if (hasEmpRef && implied > refBudget*highLimit) || (!hasEmpRef && implied > prior*strongSanityMaxFactor) {
		return cleanCalibSeg{}, nil, false, false
	}
	return cleanCalibSeg{
		startMs: anchor.AtMs, endMs: next.AtMs,
		dFrac: dFrac, dCost: dCost, dTok: dTok, dReqs: dReqs, implied: implied,
	}, nil, false, true
}

func filterTwoSegmentOutlier(a, b cleanCalibSeg) ([]cleanCalibSeg, []GapSegment, bool) {
	lo, hi := a, b
	if lo.implied > hi.implied {
		lo, hi = b, a
	}
	if hi.implied <= 0 || lo.implied >= hi.implied*0.55 {
		return []cleanCalibSeg{a, b}, nil, false
	}
	if !((hi.dFrac >= 0.015 && hi.dReqs >= 2) || hi.dFrac >= lo.dFrac*0.5) {
		return []cleanCalibSeg{a, b}, nil, false
	}
	var gaps []GapSegment
	if lo.dFrac >= 0.01 {
		estLocalFrac := math.Min(lo.dFrac, lo.dCost/math.Max(1, hi.implied))
		if remGap := lo.dFrac - estLocalFrac; remGap > 0.005 {
			gaps = append(gaps, GapSegment{
				StartMs: lo.startMs, EndMs: lo.endMs, DeltaFrac: round4(remGap), Kind: "suspected_remote_gap",
			})
		}
	}
	return []cleanCalibSeg{hi}, gaps, true
}

func filterUpperClusterOutliers(cleanSegs []cleanCalibSeg) ([]cleanCalibSeg, []GapSegment, bool) {
	if len(cleanSegs) == 2 {
		return filterTwoSegmentOutlier(cleanSegs[0], cleanSegs[1])
	}
	upperConsensus := weightedQuantileImplied(cleanSegs, 0.65)
	if upperConsensus <= 0 {
		return cleanSegs, nil, false
	}
	var kept []cleanCalibSeg
	var gapSegs []GapSegment
	hasRemoteGap := false
	for _, s := range cleanSegs {
		if s.implied < upperConsensus*0.55 {
			if s.dFrac >= 0.01 {
				hasRemoteGap = true
				estLocalFrac := math.Min(s.dFrac, s.dCost/math.Max(1, upperConsensus))
				if remGap := s.dFrac - estLocalFrac; remGap > 0.005 {
					gapSegs = append(gapSegs, GapSegment{
						StartMs: s.startMs, EndMs: s.endMs, DeltaFrac: round4(remGap), Kind: "suspected_remote_gap",
					})
				}
			}
			continue
		}
		if s.implied > upperConsensus*2.2 {
			continue
		}
		kept = append(kept, s)
	}
	if len(kept) > 0 {
		return kept, gapSegs, hasRemoteGap
	}
	return cleanSegs, gapSegs, hasRemoteGap
}

func (c *QuotaCalibrator) upsertCycleLedgerDirectLocked(hid string, rec cycleLedgerRecord) {
	if c.cycleLedger == nil {
		c.cycleLedger = make(map[string][]cycleLedgerRecord)
	}
	list := c.cycleLedger[hid]
	for i := range list {
		if absInt64(list[i].ResetTimeMs-rec.ResetTimeMs) <= 10*60*1000 {
			list[i] = rec
			c.cycleLedger[hid] = list
			return
		}
	}
	list = append(list, rec)
	sort.Slice(list, func(i, j int) bool { return list[i].ResetTimeMs > list[j].ResetTimeMs })
	if len(list) > maxCycleHistory {
		list = list[:maxCycleHistory]
	}
	c.cycleLedger[hid] = list
}

func (c *QuotaCalibrator) updateTierPoolMemoryLocked(tk string, budgetUsd, deltaFrac float64, reqs int, confidence, tier, pricingMode string, nowMs int64) {
	tmem := c.tierMemories[tk]
	nextBud := budgetUsd
	nextW := deltaFrac
	if tmem.BudgetUsd > 0 {
		oldW := math.Max(0.08, tmem.SampleWeight)
		alpha := math.Max(0.12, math.Min(0.45, deltaFrac/(deltaFrac+oldW*0.7)))
		nextBud = alpha*budgetUsd + (1.0-alpha)*tmem.BudgetUsd
		nextW = math.Min(8.0, oldW*0.85+deltaFrac)
	}
	c.tierMemories[tk] = calibratedMemory{
		BudgetUsd:      round2(nextBud),
		UpdatedAt:      nowMs,
		Confidence:     higherConfidence(tmem.Confidence, confidence),
		SampleWeight:   round4(nextW),
		CleanDeltaFrac: round4(nextW),
		CleanRequests:  max(tmem.CleanRequests, reqs),
		Tier:           tier,
		PricingMode:    pricingMode,
	}
}
