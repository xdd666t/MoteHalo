package usage

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"mote/backend/internal/ai/spi"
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
	strongSanityMinFactor    = 0.05
	strongSanityMaxFactor    = 25.0
	remoteStartToleranceMs   = 15 * 60 * 1000
	cycleDecayHalfLifeWeeks  = 6.0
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

// PresetShortLabel 返回账号卡片底部用量条的前置时段短标签。
func PresetShortLabel(preset string) string {
	switch strings.TrimSpace(preset) {
	case "today":
		return "今日"
	case "24h":
		return "24h"
	case "yesterday":
		return "昨日"
	case "week":
		return "本周"
	case "30d":
		return "30天"
	case "all":
		return "累计"
	default:
		return "本轮"
	}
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

// 辅助函数（分位统计、时间线归并、跨周期聚合、断层区间统计与窗口锚点指纹匹配）见 gap_helpers.go。

// computeEstimateLocked 执行统一的多周期累积统计校准、物理不对称防污染过滤、双层跨机拼合与官方暗改检测。
func (c *QuotaCalibrator) computeEstimateLocked(
	in QuotaBucketInput, scopedID string, cycleStartMs, nowMs int64,
	cur quotaCheckpoint, history []quotaCheckpoint, remoteGapLocked bool,
	syncedOtherUsd float64, syncedDevCount int, allowWrite bool,
) (spi.BucketEstimate, bool, []GapSegment) {
	prior := in.PriorBudgetUsd
	if prior <= 0 {
		prior = 50.0
	}
	hist := c.aggregateHistoryCyclesLocked(scopedID, in.HistoryID, in.PricingMode, in.ResetTimeMs)
	refBudget, hasEmpRef := c.resolveEmpiricalRefLocked(in, scopedID, hist, prior)

	frac := clamp01(in.RemainingFraction)
	delta := 1.0 - frac
	hasRemoteGap := remoteGapLocked
	var gapSegs []GapSegment

	pts := mergeTimelineCheckpoints(history, in.ExtraCheckpoints, cur, cycleStartMs)
	// 若历史中出现重置跳升，仅保留最近一次重置后的检查点序列。
	startIdx := 0
	for i := 1; i < len(pts); i++ {
		if pts[i].Fraction-pts[i-1].Fraction >= 0.05 {
			startIdx = i
		}
	}
	pts = pts[startIdx:]
	hasFullStart := len(pts) > 0 && pts[0].Fraction >= 0.995
	finePrec := hasFinePrecision(pts)
	minStepFrac := 0.005
	minEmpDelta := 0.03
	if finePrec {
		minStepFrac = 0.002
		minEmpDelta = 0.02
	}

	// 物理证据：若本机记录到的首条事件晚于官方窗口起点 15 分钟以上，说明周期在他机启动，严禁整周期盲除。
	startedRemotely := in.FirstLocalEventMs > 0 && cycleStartMs > 0 && in.FirstLocalEventMs-cycleStartMs > remoteStartToleranceMs
	if !hasFullStart && len(pts) > 0 && pts[0].Fraction < 0.995 && pts[0].ObservedRequests == 0 && syncedOtherUsd <= 0 {
		hasRemoteGap = true
	}
	if startedRemotely && syncedOtherUsd <= 0 && delta >= 0.01 {
		hasRemoteGap = true
	}

	var cleanSegs []cleanCalibSeg
	if delta > 0 && len(pts) >= 2 {
		// 使用 stepAnchor 游标累积步长，彻底解决每次请求仅跌 0.2% 时相邻对比被阈值吞掉的漏洞。
		anchor := pts[0]
		for i := 1; i < len(pts); i++ {
			next := pts[i]
			if next.UnpricedRequests > anchor.UnpricedRequests {
				anchor = next
				continue
			}
			dFrac := anchor.Fraction - next.Fraction
			if dFrac < minStepFrac {
				continue
			}
			dReqs := next.ObservedRequests - anchor.ObservedRequests
			dTok := next.ObservedTokens - anchor.ObservedTokens
			dCost := next.ObservedCost - anchor.ObservedCost

			// 1. 纯跨端断层：远端掉额但本机零增量消费
			if dReqs <= 0 || dTok <= 0 || dCost <= 0 {
				hasRemoteGap = true
				gapSegs = append(gapSegs, GapSegment{
					StartMs: anchor.AtMs, EndMs: next.AtMs, DeltaFrac: round4(dFrac), Kind: "remote_gap",
				})
				anchor = next
				continue
			}

			implied := dCost / dFrac
			// 2. 物理不对称性初筛：远端并发消耗只会导致 implied 异常偏低
			if dFrac >= 0.03 && implied < refBudget*asymmetricLowFactor {
				hasRemoteGap = true
				estLocalFrac := math.Min(dFrac, dCost/math.Max(1, refBudget))
				if remGap := dFrac - estLocalFrac; remGap > 0.005 {
					gapSegs = append(gapSegs, GapSegment{
						StartMs: anchor.AtMs, EndMs: next.AtMs, DeltaFrac: round4(remGap), Kind: "suspected_remote_gap",
					})
				}
				anchor = next
				continue
			}

			// 3. 极端上界毛刺过滤
			highLimit := outlierHighFactor
			if dFrac >= 0.03 && dReqs >= 3 {
				highLimit = sanityMaxFactor
			}
			if (hasEmpRef && implied > refBudget*highLimit) || (!hasEmpRef && implied > prior*strongSanityMaxFactor) {
				anchor = next
				continue
			}

			cleanSegs = append(cleanSegs, cleanCalibSeg{
				startMs: anchor.AtMs, endMs: next.AtMs,
				dFrac: dFrac, dCost: dCost, dTok: dTok, dReqs: dReqs, implied: implied,
			})
			anchor = next
		}

		// 4. 多段物理不对称上集群离群过滤：采用 65% 上偏加权分位数，保护纯净单机段不被双机并发段拖低
		if len(cleanSegs) >= 3 {
			upperConsensus := weightedQuantileImplied(cleanSegs, 0.65)
			if upperConsensus > 0 {
				var kept []cleanCalibSeg
				for _, s := range cleanSegs {
					if s.implied < upperConsensus*0.55 {
						if s.dFrac >= 0.02 {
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
					cleanSegs = kept
				}
			}
		}
	}

	var segDelta, segCost float64
	segReqs := 0
	for _, s := range cleanSegs {
		segDelta += s.dFrac
		segCost += s.dCost
		segReqs += s.dReqs
	}
	cleanSegCount := len(cleanSegs)
	curCleanDelta := segDelta
	curCleanCost := segCost
	curCleanReqs := segReqs
	usedWholeFallback := false

	// 5. 整周期交叉验证放行：
	//    - 观测到 100% 满额起点且无断档时，整周期数据干净可靠；
	//    - 未观测到 100% 起点但未在他机启动（或已由他机同步账本补齐），且与增量分段/历史一致时允许合并提升精度。
	combinedCost := cur.ObservedCost + syncedOtherUsd
	wholeEligible := delta >= 0.01 && cur.ObservedRequests >= 3 && cur.ObservedTokens > 0 && cur.UnpricedRequests == 0 && !in.HistoryTruncated && combinedCost > 0
	if wholeEligible {
		rawWhole := combinedCost / delta
		admitWhole := false
		if !hasRemoteGap && (hasFullStart || (!startedRemotely && syncedOtherUsd == 0)) {
			lowFactor := asymmetricLowFactor
			if !hasFullStart {
				lowFactor = wholeCycleLowFactor
			}
			wholeHigh := outlierHighFactor
			if delta >= 0.05 && cur.ObservedRequests >= 6 {
				wholeHigh = sanityMaxFactor
			}
			if segDelta >= minEmpDelta && segCost > 0 {
				segImplied := segCost / segDelta
				// 只有整周期比值与增量纯净段高度一致（±25%）才放行整周期，否则证明前面存在隐藏断档！
				if rawWhole >= segImplied*0.75 && rawWhole <= segImplied*1.35 {
					admitWhole = true
				} else if rawWhole < segImplied*0.75 {
					hasRemoteGap = true
				}
			} else if delta >= 0.03 && rawWhole < refBudget*lowFactor {
				hasRemoteGap = true
			} else if rawWhole <= refBudget*wholeHigh {
				admitWhole = true
			}
		} else if syncedOtherUsd > 0 && segDelta >= minEmpDelta && segCost > 0 {
			// 双层协同验证：本机实测 + 已同步他机实测若与增量单价吻合（±25%），说明跨机全量已无缝拼齐！
			segImplied := segCost / segDelta
			if rawWhole >= segImplied*0.75 && rawWhole <= segImplied*1.35 {
				admitWhole = true
			}
		}

		if admitWhole && delta > curCleanDelta+0.005 {
			curCleanDelta = delta
			curCleanCost = combinedCost
			curCleanReqs = cur.ObservedRequests
			if cleanSegCount == 0 {
				cleanSegCount = 1
			}
			usedWholeFallback = !hasFullStart && segDelta < minEmpDelta
		}
	}

	// 6. 官方暗改（Regime-Shift）检测与多周期融合
	hasCurClean := curCleanDelta >= minEmpDelta && curCleanReqs >= 3 && curCleanCost > 0
	// 若已有历史周期记忆，允许本周期较小纯净增量（≥1%）立即参与平滑更新
	if !hasCurClean && hist.weightDelta >= 0.05 && curCleanDelta >= 0.01 && curCleanReqs >= 3 && curCleanCost > 0 {
		hasCurClean = true
	}

	shiftKind := ""
	shiftPct := 0.0
	baselineBefore := hist.baselineUsd
	effHistCost := hist.weightCost
	effHistDelta := hist.weightDelta

	if hasCurClean && hist.baselineUsd > 0 && hist.weightDelta >= 0.15 {
		curImplied := curCleanCost / curCleanDelta
		relDiff := (curImplied - hist.baselineUsd) / hist.baselineUsd
		absDiff := math.Abs(relDiff)

		singleShift := curCleanDelta >= singleCycleShiftDeltaMin && curCleanReqs >= singleCycleShiftReqsMin && absDiff > singleCycleShiftRatio
		twoCycleShift := false
		if !singleShift && curCleanDelta >= twoCycleShiftDeltaMin && curCleanReqs >= twoCycleShiftReqsMin &&
			hist.latestPrev != nil && hist.latestPrev.CleanDeltaFrac >= twoCycleShiftDeltaMin && hist.olderBaseline > 0 {
			prevRel := (hist.latestPrev.ImpliedBudgetUsd - hist.olderBaseline) / hist.olderBaseline
			curVsOld := (curImplied - hist.olderBaseline) / hist.olderBaseline
			if math.Abs(prevRel) > twoCycleShiftRatio && math.Abs(curVsOld) > twoCycleShiftRatio &&
				((prevRel > 0 && curVsOld > 0) || (prevRel < 0 && curVsOld < 0)) {
				twoCycleShift = true
				baselineBefore = hist.olderBaseline
				relDiff = curVsOld
			}
		}

		if singleShift || twoCycleShift {
			if relDiff < 0 {
				shiftKind = "shrink"
			} else {
				shiftKind = "expand"
			}
			shiftPct = math.Round(relDiff*1000) / 10
			effHistCost *= postShiftDecayFactor
			effHistDelta *= postShiftDecayFactor
		}
	}

	// 7. 计算融合周总额与快速脱钩先验收缩
	totalEmpCost := effHistCost
	totalEmpDelta := effHistDelta
	totalEmpReqs := hist.totalReqs
	cycleCount := hist.cycleCount
	if hasCurClean {
		totalEmpCost += curCleanCost
		totalEmpDelta += curCleanDelta
		totalEmpReqs += curCleanReqs
		cycleCount++
	}

	confidence, source, predicted := "prior", "prior", prior
	tierPoolSource := false
	ratioHintSrc := ""
	loSanity, hiSanity := prior*sanityMinFactor, prior*sanityMaxFactor
	if totalEmpDelta >= 0.25 && totalEmpReqs >= 15 {
		loSanity, hiSanity = prior*strongSanityMinFactor, prior*strongSanityMaxFactor
	}

	if hasCurClean {
		rawEmp := totalEmpCost / totalEmpDelta
		// 已有真实历史周期时直接由累积充分统计量主导；仅首周冷启动小样本用二次脱钩收缩平滑，随 ΔF 增大快速归零
		estUsd := rawEmp
		if effHistDelta < 0.03 {
			k0 := coarseShrinkageK
			if finePrec {
				k0 = fineShrinkageK
			}
			effK := k0 / (1.0 + math.Pow(totalEmpDelta/decoupleScaleDelta, 2))
			w := totalEmpDelta / (totalEmpDelta + effK)
			estUsd = w*rawEmp + (1.0-w)*refBudget
		}
		predicted = math.Max(loSanity, math.Min(hiSanity, estUsd))
		source = "calibrated"
		switch {
		case usedWholeFallback && !hasFullStart && hist.cycleCount == 0:
			confidence = "low"
		case totalEmpDelta >= 0.15 && totalEmpReqs >= 12:
			confidence = "high"
		case totalEmpDelta >= 0.05 && totalEmpReqs >= 6:
			confidence = "medium"
		default:
			confidence = "low"
		}
	} else if hist.baselineUsd > 0 && hist.weightDelta >= 0.03 {
		predicted = math.Max(loSanity, math.Min(hiSanity, hist.baselineUsd))
		source = "ewma"
		switch {
		case hist.weightDelta >= 0.20:
			confidence = "high"
		case hist.weightDelta >= 0.06:
			confidence = "medium"
		default:
			confidence = "low"
		}
	} else if in.CrossCheckBudgetUsd > 0 {
		predicted = math.Max(loSanity, math.Min(hiSanity, in.CrossCheckBudgetUsd))
		source = "cross_window"
		confidence = "medium"
		ratioHintSrc = spi.NonEmptyOr(in.CrossCheckSource, "pair_ratio")
	} else if tmem, ok := c.lookupTierMemoryLocked(scopedTierPoolKey(in), in.TierPoolKey, in.PricingMode); ok && tmem.BudgetUsd > 0 {
		predicted = math.Max(loSanity, math.Min(hiSanity, tmem.BudgetUsd))
		source = "tier_pool"
		confidence = "medium"
		tierPoolSource = true
	}

	// 8. 三段当前周期已用构成：本机实测 + 已同步他机 + 动态断档弥补
	//    纯先验冷启动阶段绝不拿硬编码先验伪造断档美元金额，仅标 HasRemoteGap 等待实测校准后自动动态补算。
	predictedRounded := round2(predicted)
	knownObserved := cur.ObservedCost + syncedOtherUsd
	var estGapUsd, gapFrac float64
	if source != "prior" && delta >= 0.01 && predictedRounded > 0 {
		impliedUsedUsd := predictedRounded * delta
		deadband := math.Max(gapDeadbandMinUsd, predictedRounded*gapDeadbandRatio)
		if impliedUsedUsd-knownObserved > deadband {
			estGapUsd = round2(impliedUsedUsd - knownObserved)
			gapFrac = round4(clamp01(estGapUsd / predictedRounded))
			hasRemoteGap = true
		}
	} else if delta >= 0.01 && knownObserved <= 0 {
		hasRemoteGap = true
	}
	estTotalUsd := round2(knownObserved + estGapUsd)

	// 9. 写回周期唯一统计桶、账号摘要记忆、同套餐实测池与官方暗改事件（零单周重复计权！）
	if allowWrite && hasCurClean && (confidence == "high" || confidence == "medium") {
		curImplied := round2(curCleanCost / curCleanDelta)
		if in.ResetTimeMs > 0 {
			// 检测相对上一周期是否属于套餐/定价切换（而非官方暗改）
			recShiftKind := shiftKind
			recShiftPct := shiftPct
			if recShiftKind == "" && baselineBefore > 0 {
				recShiftPct = math.Round((curImplied-baselineBefore)/baselineBefore*1000) / 10
			}
			rec := cycleLedgerRecord{
				HistoryID:         scopedID,
				Platform:          strings.ToLower(strings.TrimSpace(in.Platform)),
				AccountKey:        strings.ToLower(strings.TrimSpace(in.AccountKey)),
				BucketKey:         in.BucketKey,
				PoolKey:           in.PoolKey,
				Period:            in.Period,
				Label:             in.Label,
				Tier:              normalizeTierTag(in.Tier),
				PricingMode:       normalizePricingTag(in.PricingMode),
				CycleStartMs:      cycleStartMs,
				ResetTimeMs:       in.ResetTimeMs,
				CleanCostUsd:      round2(curCleanCost),
				CleanDeltaFrac:    round4(curCleanDelta),
				CleanRequests:     curCleanReqs,
				CleanSegments:     cleanSegCount,
				ImpliedBudgetUsd:  curImplied,
				FinalBudgetUsd:    predictedRounded,
				BaselineBeforeUsd: round2(baselineBefore),
				ShiftKind:         recShiftKind,
				ShiftPct:          recShiftPct,
				Confidence:        confidence,
				HasRemoteGap:      hasRemoteGap,
				ObservedLocalUsd:  round2(cur.ObservedCost),
				SyncedOtherUsd:    round2(syncedOtherUsd),
				EstimatedGapUsd:   estGapUsd,
				UpdatedAt:         nowMs,
			}
			c.upsertCycleLedgerDirectLocked(scopedID, rec)
		}

		c.memories[scopedID] = calibratedMemory{
			BudgetUsd:      predictedRounded,
			UpdatedAt:      nowMs,
			Confidence:     confidence,
			SampleWeight:   round4(math.Min(6.0, totalEmpDelta)),
			CleanCostUsd:   round2(totalEmpCost),
			CleanDeltaFrac: round4(totalEmpDelta),
			CleanRequests:  totalEmpReqs,
			CycleCount:     max(1, cycleCount),
			Tier:           normalizeTierTag(in.Tier),
			PricingMode:    normalizePricingTag(in.PricingMode),
			AccountKey:     strings.ToLower(strings.TrimSpace(in.AccountKey)),
		}

		if tk := scopedTierPoolKey(in); tk != "" && c.tierMemories != nil {
			c.updateTierPoolMemoryLocked(tk, predictedRounded, curCleanDelta, curCleanReqs, confidence, normalizeTierTag(in.Tier), normalizePricingTag(in.PricingMode), nowMs)
		}

		if (shiftKind == "shrink" || shiftKind == "expand") && !strings.EqualFold(in.Period, "5h") && in.ResetTimeMs > 0 {
			evID := fmt.Sprintf("shift|%s|%d", scopedID, in.ResetTimeMs)
			actionText := "缩水"
			if shiftKind == "expand" {
				actionText = "扩容"
			}
			c.upsertOfficialShiftLocked(spi.OfficialQuotaShiftEvent{
				ID:                evID,
				Platform:          strings.ToLower(strings.TrimSpace(in.Platform)),
				AccountKey:        strings.ToLower(strings.TrimSpace(in.AccountKey)),
				BucketKey:         in.BucketKey,
				PoolKey:           in.PoolKey,
				Label:             in.Label,
				Tier:              normalizeTierTag(in.Tier),
				PricingMode:       normalizePricingTag(in.PricingMode),
				CycleStartMs:      cycleStartMs,
				ResetTimeMs:       in.ResetTimeMs,
				DetectedAtMs:      nowMs,
				Kind:              shiftKind,
				BaselineBeforeUsd: round2(baselineBefore),
				NewBudgetUsd:      curImplied,
				ShiftPct:          shiftPct,
				CleanDeltaFrac:    round4(curCleanDelta),
				CleanRequests:     curCleanReqs,
				Evidence:          fmt.Sprintf("同套餐实测疑似%s（纯净覆盖 %.1f%% · %d 次请求）", actionText, curCleanDelta*100.0, curCleanReqs),
			})
		}
	}

	var expectedPace *float64
	if in.WindowMs > 0 && in.ResetTimeMs > nowMs {
		remRatio := clamp01(float64(in.ResetTimeMs-nowMs) / float64(in.WindowMs))
		v := math.Round(remRatio*1000) / 10
		expectedPace = &v
	}
	return spi.BucketEstimate{
		BucketKey:             in.BucketKey,
		PoolKey:               in.PoolKey,
		Period:                in.Period,
		Label:                 in.Label,
		RemainingFraction:     frac,
		CycleStartMs:          cycleStartMs,
		ResetTimeMs:           in.ResetTimeMs,
		PredictedTotalUsd:     predictedRounded,
		RemainingUsd:          round2(predictedRounded * frac),
		ObservedCostUsd:       round4(cur.ObservedCost),
		SyncedOtherCostUsd:    round2(syncedOtherUsd),
		SyncedDeviceCount:     syncedDevCount,
		EstimatedGapCostUsd:   estGapUsd,
		EstimatedTotalCostUsd: estTotalUsd,
		GapFraction:           gapFrac,
		ObservedTokens:        cur.ObservedTokens,
		ObservedRequests:      cur.ObservedRequests,
		CleanDeltaFraction:    round4(curCleanDelta),
		CleanSegmentCount:     cleanSegCount,
		CleanObservedCostUsd:  round2(curCleanCost),
		CleanRequests:         curCleanReqs,
		TotalCleanDeltaFrac:   round4(totalEmpDelta),
		CalibratedCycleCount:  cycleCount,
		RatioHintSource:       ratioHintSrc,
		Confidence:            confidence,
		Source:                source,
		TierPoolSource:        tierPoolSource,
		HasRemoteGap:          hasRemoteGap,
		ExpectedPacePct:       expectedPace,
	}, hasRemoteGap, gapSegs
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

// EstimateWindowGapCost、FormatBucketCalibrationNote 与 MatchWindowStartAnchors 位于 gap_helpers.go。
