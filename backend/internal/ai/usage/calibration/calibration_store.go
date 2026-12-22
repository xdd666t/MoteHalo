package calibration

import (
	"math"
	"sort"
	"strings"
)

func normalizeTierTag(raw string) string {
	return strings.ReplaceAll(strings.ToUpper(strings.TrimSpace(raw)), " ", "_")
}

func normalizePricingTag(raw string) string {
	if p := strings.ToLower(strings.TrimSpace(raw)); p != "" {
		return p
	}
	return "standard"
}

// scopedHistoryID 在提供了套餐档位或定价口径时隔离校准记忆键，杜绝升/降级套餐或切价模式串记忆。
func scopedHistoryID(in QuotaBucketInput) string {
	base, tier, mode := strings.TrimSpace(in.HistoryID), normalizeTierTag(in.Tier), strings.ToLower(strings.TrimSpace(in.PricingMode))
	if tier == "" && mode == "" {
		return base
	}
	if tier == "" {
		tier = "DEFAULT"
	}
	if mode == "" {
		mode = "standard"
	}
	return base + "::t=" + tier + "::m=" + mode
}

func scopedTierPoolKey(in QuotaBucketInput) string {
	tk, mode := strings.TrimSpace(in.TierPoolKey), strings.ToLower(strings.TrimSpace(in.PricingMode))
	if tk == "" || mode == "" {
		return tk
	}
	return tk + "::m=" + mode
}

func lookupMemoryMap(m map[string]calibratedMemory, scopedKey, legacyKey, pricingMode string) (calibratedMemory, bool) {
	if scopedKey != "" {
		if mem, ok := m[scopedKey]; ok && mem.BudgetUsd > 0 {
			return mem, true
		}
	}
	if legacyKey != "" && legacyKey != scopedKey && normalizePricingTag(pricingMode) == "standard" {
		if mem, ok := m[legacyKey]; ok && mem.BudgetUsd > 0 {
			return mem, true
		}
	}
	return calibratedMemory{}, false
}

func scopedLegacyHistoryID(in QuotaBucketInput) string {
	legacy := strings.TrimSpace(in.LegacyHistoryID)
	if legacy == "" || legacy == strings.TrimSpace(in.HistoryID) {
		return ""
	}
	return scopedHistoryID(QuotaBucketInput{HistoryID: legacy, Tier: in.Tier, PricingMode: in.PricingMode})
}

func (c *QuotaCalibrator) lookupAccountMemoryLocked(scopedID, legacyID, pricingMode string) (calibratedMemory, bool) {
	return lookupMemoryMap(c.memories, scopedID, legacyID, pricingMode)
}

func (c *QuotaCalibrator) lookupAccountMemoryForInputLocked(in QuotaBucketInput, scopedID string) (calibratedMemory, bool) {
	if mem, ok := c.lookupAccountMemoryLocked(scopedID, in.HistoryID, in.PricingMode); ok {
		return mem, true
	}
	if legacyScoped := scopedLegacyHistoryID(in); legacyScoped != "" && legacyScoped != scopedID {
		return c.lookupAccountMemoryLocked(legacyScoped, in.LegacyHistoryID, in.PricingMode)
	}
	return calibratedMemory{}, false
}

func (c *QuotaCalibrator) lookupTierMemoryLocked(scopedTier, legacyTier, pricingMode string) (calibratedMemory, bool) {
	return lookupMemoryMap(c.tierMemories, scopedTier, legacyTier, pricingMode)
}

func isIdleCheckpoint(cp quotaCheckpoint) bool {
	return cp.Fraction >= 0.999 && cp.ObservedRequests == 0 && cp.ObservedCost <= 0
}

func isIdleSample(s quotaSample) bool {
	return !s.RemoteGapLocked && (len(s.Checkpoints) == 0 || (len(s.Checkpoints) == 1 && isIdleCheckpoint(s.Checkpoints[0])))
}

func sampleLastActivityMs(s quotaSample) int64 {
	if n := len(s.Checkpoints); n > 0 && s.Checkpoints[n-1].AtMs > 0 {
		return s.Checkpoints[n-1].AtMs
	}
	return s.CycleStartMs
}

func sampleEvictionTier(s quotaSample, nowMs int64) int {
	if isIdleSample(s) {
		return 0
	}
	if nowMs > 0 && s.ResetTimeMs > 0 && s.ResetTimeMs < nowMs-30*60*1000 {
		return 1
	}
	return 2
}

// compactCheckpoints 在单周期检查点超限时保留周期首个锚点、所有重置/断层边界点与尾部近期检查点，
// 仅对连续干净中段执行稀疏化，彻底杜绝旧版 FIFO 裁切丢失周期头部锚点的问题。
func compactCheckpoints(pts []quotaCheckpoint, maxKeep int) []quotaCheckpoint {
	if len(pts) <= maxKeep || maxKeep < 8 {
		return pts
	}
	keep := make([]bool, len(pts))
	keep[0] = true
	tailStart := len(pts) - maxKeep/2
	if tailStart < 1 {
		tailStart = 1
	}
	for i := tailStart; i < len(pts); i++ {
		keep[i] = true
	}
	// 强制保留任何重置跳升或零消费掉额断层的前后边界点
	for i := 1; i < tailStart; i++ {
		prev, cur := pts[i-1], pts[i]
		dFrac := prev.Fraction - cur.Fraction
		if dFrac <= -0.05 || (dFrac >= 0.005 && (cur.ObservedCost <= prev.ObservedCost || cur.ObservedRequests <= prev.ObservedRequests)) ||
			cur.UnpricedRequests != prev.UnpricedRequests {
			keep[i-1] = true
			keep[i] = true
		}
	}
	used := 0
	for _, k := range keep {
		if k {
			used++
		}
	}
	// 剩余名额在中间区域按跌幅跨度均匀抽样
	budget := maxKeep - used
	if budget > 0 && tailStart > 2 {
		step := float64(tailStart-1) / float64(budget+1)
		for k := 1; k <= budget; k++ {
			idx := int(math.Round(float64(k) * step))
			if idx >= 1 && idx < tailStart {
				keep[idx] = true
			}
		}
	}
	out := make([]quotaCheckpoint, 0, maxKeep)
	for i, pt := range pts {
		if keep[i] {
			out = append(out, pt)
		}
	}
	if len(out) > maxKeep {
		// 极端大量断层点时仍保证首点 + 最后 maxKeep-1 点
		trimmed := make([]quotaCheckpoint, 0, maxKeep)
		trimmed = append(trimmed, out[0])
		trimmed = append(trimmed, out[len(out)-(maxKeep-1):]...)
		return trimmed
	}
	return out
}

func (c *QuotaCalibrator) compactSamplesLocked(nowMs int64) {
	if len(c.samples) == 0 {
		return
	}
	latestIdleIdx := make(map[string]int)
	for i, s := range c.samples {
		if !isIdleSample(s) {
			continue
		}
		if prev, ok := latestIdleIdx[s.HistoryID]; !ok || sampleLastActivityMs(s) >= sampleLastActivityMs(c.samples[prev]) {
			latestIdleIdx[s.HistoryID] = i
		}
	}
	deduped := make([]quotaSample, 0, len(c.samples))
	for i, s := range c.samples {
		if isIdleSample(s) && latestIdleIdx[s.HistoryID] != i {
			continue
		}
		deduped = append(deduped, s)
	}
	c.samples = deduped
	c.trimSamplesLocked(maxQuotaSamples, nowMs)
}

func (c *QuotaCalibrator) trimSamplesLocked(limit int, nowMs int64) {
	if limit <= 0 || len(c.samples) <= limit {
		return
	}
	type rankedSample struct {
		idx  int
		tier int
		act  int64
	}
	ranked := make([]rankedSample, len(c.samples))
	for i, s := range c.samples {
		ranked[i] = rankedSample{
			idx:  i,
			tier: sampleEvictionTier(s, nowMs),
			act:  sampleLastActivityMs(s),
		}
	}
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].tier != ranked[j].tier {
			return ranked[i].tier < ranked[j].tier
		}
		if ranked[i].act != ranked[j].act {
			return ranked[i].act < ranked[j].act
		}
		return ranked[i].idx < ranked[j].idx
	})
	dropCount := len(c.samples) - limit
	dropSet := make(map[int]struct{}, dropCount)
	for i := 0; i < dropCount; i++ {
		dropSet[ranked[i].idx] = struct{}{}
	}
	kept := make([]quotaSample, 0, limit)
	for i, s := range c.samples {
		if _, drop := dropSet[i]; !drop {
			kept = append(kept, s)
		}
	}
	c.samples = kept
}

// RecordWindowPairRatio 记录同一消费区间内短窗（如 5h）与长窗（如 7d）的同步跌幅比例 R = dFracShort / dFracLong。
func (c *QuotaCalibrator) RecordWindowPairRatio(pairKey string, dFracShort, dFracLong float64, nowMs int64) {
	pk := strings.TrimSpace(pairKey)
	if c == nil || pk == "" || dFracShort < 0.01 || dFracLong < 0.004 {
		return
	}
	rawRatio := dFracShort / dFracLong
	if math.IsNaN(rawRatio) || math.IsInf(rawRatio, 0) || rawRatio < 1.2 || rawRatio > 20.0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pairRatios == nil {
		c.pairRatios = make(map[string]calibratedRatio)
	}
	prev := c.pairRatios[pk]
	if prev.Ratio > 0 && prev.SampleWeight >= 0.30 && dFracLong < 0.015 &&
		(rawRatio < prev.Ratio*0.72 || rawRatio > prev.Ratio*1.35) {
		return
	}
	nextRatio := rawRatio
	nextW := dFracShort
	if prev.Ratio > 0 {
		oldW := prev.SampleWeight
		if oldW <= 0 {
			oldW = 0.1
		}
		alpha := math.Max(0.10, math.Min(0.45, dFracShort/(dFracShort+oldW*0.8)))
		nextRatio = alpha*rawRatio + (1.0-alpha)*prev.Ratio
		nextW = math.Min(10.0, oldW+dFracShort)
	}
	c.pairRatios[pk] = calibratedRatio{
		Ratio:        round4(nextRatio),
		UpdatedAt:    nowMs,
		SampleWeight: round4(nextW),
	}
	c.scheduleSaveLocked()
}

// CrossWindowRef 描述伴随窗口经双窗比例映射后的交叉校验参考预算及其证据权重。
type CrossWindowRef struct {
	BudgetUsd    float64
	Source       string
	Weight       float64
	AccountOwned bool
}

// ResolveCrossWindowBudget 结合伴随窗口的实测记忆与同步跌幅比例，推导出目标窗口的交叉校验参考预算。
func (c *QuotaCalibrator) ResolveCrossWindowBudget(companionHistoryID, companionTierPoolKey, pairKey string, isShortTarget bool) (float64, string, bool) {
	return c.ResolveCrossWindowBudgetScoped(companionHistoryID, "", "", companionTierPoolKey, pairKey, isShortTarget)
}

// ResolveCrossWindowBudgetScoped 按套餐与定价模式隔离查找伴随窗口实测记忆。
func (c *QuotaCalibrator) ResolveCrossWindowBudgetScoped(companionHistoryID, tier, pricingMode, companionTierPoolKey, pairKey string, isShortTarget bool) (float64, string, bool) {
	ref, ok := c.ResolveCrossWindowRefScoped(companionHistoryID, tier, pricingMode, companionTierPoolKey, pairKey, isShortTarget)
	return ref.BudgetUsd, ref.Source, ok
}

// ResolveCrossWindowRefScoped 按套餐与定价模式隔离查找伴随窗口实测记忆，并返回证据权重与归属标记。
func (c *QuotaCalibrator) ResolveCrossWindowRefScoped(companionHistoryID, tier, pricingMode, companionTierPoolKey, pairKey string, isShortTarget bool) (CrossWindowRef, bool) {
	return c.ResolveCrossWindowRefScopedWithLegacy(companionHistoryID, "", tier, pricingMode, companionTierPoolKey, pairKey, isShortTarget)
}

// ResolveCrossWindowRefScopedWithLegacy 在同套餐、同定价模式隔离下查找伴随窗口实测记忆，
// 若带作用域账号键尚无记忆且提供了无歧义旧键，则平滑回退至同套餐旧键记忆。
func (c *QuotaCalibrator) ResolveCrossWindowRefScopedWithLegacy(companionHistoryID, legacyCompanionHistoryID, tier, pricingMode, companionTierPoolKey, pairKey string, isShortTarget bool) (CrossWindowRef, bool) {
	if c == nil || strings.TrimSpace(pairKey) == "" {
		return CrossWindowRef{}, false
	}
	compIn := QuotaBucketInput{HistoryID: companionHistoryID, LegacyHistoryID: legacyCompanionHistoryID, Tier: tier, PricingMode: pricingMode}
	scopedComp := scopedHistoryID(compIn)
	scopedTier := scopedTierPoolKey(QuotaBucketInput{TierPoolKey: companionTierPoolKey, PricingMode: pricingMode})

	c.mu.RLock()
	ratioRec, okR := c.pairRatios[strings.TrimSpace(pairKey)]
	compMem, okM := c.lookupAccountMemoryForInputLocked(compIn, scopedComp)
	var compTier calibratedMemory
	var okT bool
	if !okM {
		compTier, okT = c.lookupTierMemoryLocked(scopedTier, companionTierPoolKey, pricingMode)
	}
	c.mu.RUnlock()

	if !okR || ratioRec.Ratio < 1.2 || ratioRec.Ratio > 20.0 {
		return CrossWindowRef{}, false
	}
	compBud, effWeight, accountOwned := 0.0, 0.0, false
	if okM && compMem.BudgetUsd > 0 {
		compBud, accountOwned = compMem.BudgetUsd, true
		compW := compMem.CleanDeltaFrac
		if compW <= 0 {
			compW = compMem.SampleWeight
		}
		effWeight = round4(compW * ratioRec.Ratio * math.Min(1.0, math.Max(0, ratioRec.SampleWeight)/4.0))
	} else if okT && compTier.BudgetUsd > 0 {
		compBud = compTier.BudgetUsd
	}
	if compBud <= 0 {
		return CrossWindowRef{}, false
	}
	if isShortTarget {
		return CrossWindowRef{BudgetUsd: round2(compBud / ratioRec.Ratio), Source: "long_to_short_ratio", Weight: effWeight, AccountOwned: accountOwned}, true
	}
	return CrossWindowRef{BudgetUsd: round2(compBud * ratioRec.Ratio), Source: "short_to_long_ratio", Weight: effWeight, AccountOwned: accountOwned}, true
}

// 历史查询与跨机便携同步打包/合入见 calibration_portable.go。
