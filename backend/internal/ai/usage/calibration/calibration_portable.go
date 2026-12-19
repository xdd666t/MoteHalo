package calibration

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"motehalo/backend/internal/ai/spi"
)

// GetWeeklyBudgetHistory 返回该平台（及可选指定账号）的历史周额实测记录与官方疑似暗改事件。
func (c *QuotaCalibrator) GetWeeklyBudgetHistory(platform, accountKey string) spi.WeeklyBudgetHistoryResult {
	plat := strings.ToLower(strings.TrimSpace(platform))
	acc := strings.ToLower(strings.TrimSpace(accountKey))
	if acc == "all" {
		acc = ""
	}
	res := spi.WeeklyBudgetHistoryResult{
		Platform:       plat,
		AccountKey:     spi.NonEmptyOr(acc, "all"),
		Entries:        []spi.WeeklyBudgetHistoryEntry{},
		OfficialShifts: []spi.OfficialQuotaShiftEvent{},
	}
	if c == nil {
		return res
	}
	c.mu.RLock()
	defer c.mu.RUnlock()

	for _, list := range c.cycleLedger {
		for _, rec := range list {
			if strings.EqualFold(rec.Period, "5h") {
				continue
			}
			if plat != "" && rec.Platform != "" && !strings.EqualFold(rec.Platform, plat) {
				continue
			}
			if acc != "" && !strings.EqualFold(rec.AccountKey, acc) {
				continue
			}
			res.Entries = append(res.Entries, cycleLedgerToPublic(rec))
		}
	}
	sortHistoryEntriesDesc(res.Entries)
	if len(res.Entries) > maxCycleHistory {
		res.Entries = res.Entries[:maxCycleHistory]
	}

	for _, sh := range c.officialShifts {
		if plat != "" && sh.Platform != "" && !strings.EqualFold(sh.Platform, plat) {
			continue
		}
		if acc != "" && !strings.EqualFold(sh.AccountKey, acc) {
			continue
		}
		res.OfficialShifts = append(res.OfficialShifts, sh)
	}
	sort.Slice(res.OfficialShifts, func(i, j int) bool {
		if res.OfficialShifts[i].DetectedAtMs != res.OfficialShifts[j].DetectedAtMs {
			return res.OfficialShifts[i].DetectedAtMs > res.OfficialShifts[j].DetectedAtMs
		}
		return res.OfficialShifts[i].ResetTimeMs > res.OfficialShifts[j].ResetTimeMs
	})
	return res
}

func cycleLedgerToPublic(rec cycleLedgerRecord) spi.WeeklyBudgetHistoryEntry {
	return spi.WeeklyBudgetHistoryEntry{
		ID:                fmt.Sprintf("%s|%d", rec.HistoryID, rec.ResetTimeMs),
		Platform:          rec.Platform,
		AccountKey:        rec.AccountKey,
		BucketKey:         rec.BucketKey,
		PoolKey:           rec.PoolKey,
		Label:             rec.Label,
		Tier:              rec.Tier,
		PricingMode:       rec.PricingMode,
		CycleStartMs:      rec.CycleStartMs,
		ResetTimeMs:       rec.ResetTimeMs,
		ImpliedBudgetUsd:  round2(rec.ImpliedBudgetUsd),
		FinalBudgetUsd:    round2(rec.FinalBudgetUsd),
		BaselineBeforeUsd: round2(rec.BaselineBeforeUsd),
		ShiftKind:         rec.ShiftKind,
		ShiftPct:          rec.ShiftPct,
		CleanCostUsd:      round2(rec.CleanCostUsd),
		CleanDeltaFrac:    round4(rec.CleanDeltaFrac),
		CleanRequests:     rec.CleanRequests,
		CleanSegments:     rec.CleanSegments,
		ObservedLocalUsd:  round2(rec.ObservedLocalUsd),
		SyncedOtherUsd:    round2(rec.SyncedOtherUsd),
		EstimatedGapUsd:   round2(rec.EstimatedGapUsd),
		HasRemoteGap:      rec.HasRemoteGap,
		CreditsUsed:       round2(rec.CreditsUsed),
		CreditsTotal:      round2(rec.CreditsTotal),
		CleanDeltaCredits: round2(rec.CleanDeltaCredits),
		UsdPer100Credits:  round4(rec.UsdPer100Credits),
		Confidence:        rec.Confidence,
		UpdatedAt:         rec.UpdatedAt,
	}
}

// ExportPortableBundle 导出单平台全部轻量跨机校准同步数据（充分统计量、双窗比、按设备周期账本与周额历史）。
func (c *QuotaCalibrator) ExportPortableBundle(platform string) spi.PortableCalibrationBundle {
	var out spi.PortableCalibrationBundle
	if c == nil {
		return out
	}
	plat := strings.ToLower(strings.TrimSpace(platform))
	c.mu.RLock()
	defer c.mu.RUnlock()

	out.Memories = c.exportPortableMemoriesLocked(plat)

	for _, rec := range c.deviceLedgers {
		if rec.DeviceID == "" || rec.ResetTimeMs <= 0 {
			continue
		}
		if plat != "" && rec.Platform != "" && !strings.EqualFold(rec.Platform, plat) {
			continue
		}
		cp := rec
		if cp.Platform == "" {
			cp.Platform = plat
		}
		out.DeviceLedgers = append(out.DeviceLedgers, cp)
	}
	sort.Slice(out.DeviceLedgers, func(i, j int) bool {
		if out.DeviceLedgers[i].ResetTimeMs != out.DeviceLedgers[j].ResetTimeMs {
			return out.DeviceLedgers[i].ResetTimeMs > out.DeviceLedgers[j].ResetTimeMs
		}
		return out.DeviceLedgers[i].DeviceID < out.DeviceLedgers[j].DeviceID
	})

	for _, list := range c.cycleLedger {
		for _, rec := range list {
			if strings.EqualFold(rec.Period, "5h") {
				continue
			}
			e := cycleLedgerToPublic(rec)
			if e.Platform == "" {
				e.Platform = plat
			}
			out.WeeklyHistory = append(out.WeeklyHistory, e)
		}
	}
	sortHistoryEntriesDesc(out.WeeklyHistory)
	if len(out.WeeklyHistory) > maxCycleHistory {
		out.WeeklyHistory = out.WeeklyHistory[:maxCycleHistory]
	}

	for _, sh := range c.officialShifts {
		cp := sh
		if cp.Platform == "" {
			cp.Platform = plat
		}
		out.OfficialShifts = append(out.OfficialShifts, cp)
	}
	return out
}

func (c *QuotaCalibrator) exportPortableMemoriesLocked(plat string) []spi.PortableCalibrationMemory {
	var out []spi.PortableCalibrationMemory
	for k, m := range c.memories {
		if m.BudgetUsd <= 0 {
			continue
		}
		out = append(out, spi.PortableCalibrationMemory{
			Platform: plat, Key: k, Kind: "account",
			BudgetUsd: round2(m.BudgetUsd), UsdPer100Credits: round4(m.UsdPer100Credits), Confidence: m.Confidence,
			SampleWeight: round4(m.SampleWeight), CleanCostUsd: round2(m.CleanCostUsd),
			CleanDeltaFrac: round4(m.CleanDeltaFrac), CleanDeltaCredits: round2(m.CleanDeltaCredits), CleanRequests: m.CleanRequests,
			CycleCount: m.CycleCount, Tier: m.Tier, PricingMode: m.PricingMode, UpdatedAt: m.UpdatedAt,
		})
	}
	for k, m := range c.tierMemories {
		if m.BudgetUsd <= 0 {
			continue
		}
		out = append(out, spi.PortableCalibrationMemory{
			Platform: plat, Key: k, Kind: "tier_pool",
			BudgetUsd: round2(m.BudgetUsd), Confidence: m.Confidence,
			SampleWeight: round4(m.SampleWeight), CleanCostUsd: round2(m.CleanCostUsd),
			CleanDeltaFrac: round4(m.CleanDeltaFrac), CleanRequests: m.CleanRequests,
			CycleCount: m.CycleCount, Tier: m.Tier, PricingMode: m.PricingMode, UpdatedAt: m.UpdatedAt,
		})
	}
	for k, r := range c.creditRates {
		if r.UsdPer100Credits <= 0 {
			continue
		}
		out = append(out, spi.PortableCalibrationMemory{
			Platform: plat, Key: k, Kind: "credit_rate",
			UsdPer100Credits: round4(r.UsdPer100Credits), Confidence: r.Confidence,
			SampleWeight: round2(r.SampleWeight), CleanCostUsd: round2(r.CleanCostUsd),
			CleanDeltaCredits: round2(r.CleanDeltaCredits), CleanRequests: r.CleanRequests,
			PricingMode: r.PricingMode, UpdatedAt: r.UpdatedAt,
		})
	}
	for k, r := range c.pairRatios {
		if r.Ratio <= 0 {
			continue
		}
		out = append(out, spi.PortableCalibrationMemory{
			Platform: plat, Key: k, Kind: "pair_ratio",
			PairRatio: round4(r.Ratio), SampleWeight: round4(r.SampleWeight), UpdatedAt: r.UpdatedAt,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return out[i].Key < out[j].Key
	})
	return out
}

// ImportPortableBundle 将备份或 WebDAV 云同步的校准数据包按统计学规则幂等合入本机（始终保留本机 LocalDeviceID）。
func (c *QuotaCalibrator) ImportPortableBundle(bundle spi.PortableCalibrationBundle, mode string) int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if mode == "replace" {
		c.resetPortableStateForReplaceLocked()
	}

	applied := 0
	for _, it := range bundle.Memories {
		if c.importPortableMemoryEntryLocked(it, mode) {
			applied++
		}
	}
	applied += c.importPortableDeviceLedgersLocked(bundle.DeviceLedgers)
	applied += c.importPortableWeeklyHistoryLocked(bundle.WeeklyHistory)
	for _, sh := range bundle.OfficialShifts {
		if strings.TrimSpace(sh.ID) != "" && sh.ResetTimeMs > 0 && c.upsertOfficialShiftLocked(sh) {
			applied++
		}
	}

	if applied > 0 || mode == "replace" {
		c.saveLocked()
	}
	return applied
}

func (c *QuotaCalibrator) resetPortableStateForReplaceLocked() {
	c.memories = make(map[string]calibratedMemory)
	c.tierMemories = make(map[string]calibratedMemory)
	c.creditRates = make(map[string]calibratedCreditRate)
	c.pairRatios = make(map[string]calibratedRatio)
	c.cycleLedger = make(map[string][]cycleLedgerRecord)
	c.officialShifts = nil
	for k, rec := range c.deviceLedgers {
		if rec.DeviceID != c.localDeviceID {
			delete(c.deviceLedgers, k)
		}
	}
}

func (c *QuotaCalibrator) importPortableMemoryEntryLocked(it spi.PortableCalibrationMemory, mode string) bool {
	k := strings.TrimSpace(it.Key)
	if k == "" {
		return false
	}
	if it.Kind == "pair_ratio" {
		return c.importPortablePairRatioLocked(k, it, mode)
	}
	if it.Kind == "credit_rate" {
		return c.importPortableCreditRateLocked(k, it, mode)
	}
	if it.BudgetUsd <= 0 {
		return false
	}
	dst := c.memories
	if it.Kind == "tier_pool" {
		dst = c.tierMemories
	}
	cur, exists := dst[k]
	if mode == "replace" || !exists || cur.BudgetUsd <= 0 {
		dst[k] = calibratedMemory{
			BudgetUsd: round2(it.BudgetUsd), UsdPer100Credits: round4(it.UsdPer100Credits), UpdatedAt: it.UpdatedAt,
			Confidence: spi.NonEmptyOr(it.Confidence, "medium"), SampleWeight: round4(it.SampleWeight),
			CleanCostUsd: round2(it.CleanCostUsd), CleanDeltaFrac: round4(it.CleanDeltaFrac),
			CleanDeltaCredits: round2(it.CleanDeltaCredits),
			CleanRequests: it.CleanRequests, CycleCount: it.CycleCount, Tier: it.Tier, PricingMode: it.PricingMode,
		}
		return true
	}
	if cur.UpdatedAt == it.UpdatedAt && math.Abs(cur.BudgetUsd-it.BudgetUsd) < 0.01 {
		return false
	}
	wCur := math.Max(0.05, math.Max(cur.CleanDeltaFrac, cur.SampleWeight))
	wIn := math.Max(0.05, math.Max(it.CleanDeltaFrac, it.SampleWeight))
	if it.UpdatedAt > cur.UpdatedAt {
		wIn *= 1.15
	} else {
		wCur *= 1.15
	}
	mergedBudget := round2((cur.BudgetUsd*wCur + it.BudgetUsd*wIn) / (wCur + wIn))
	mergedDelta := round4(math.Max(cur.CleanDeltaFrac, it.CleanDeltaFrac))
	if it.UpdatedAt != cur.UpdatedAt && cur.CycleCount > 0 && it.CycleCount > 0 {
		mergedDelta = round4(math.Min(6.0, math.Max(cur.CleanDeltaFrac, it.CleanDeltaFrac)+0.35*math.Min(cur.CleanDeltaFrac, it.CleanDeltaFrac)))
	}
	dst[k] = calibratedMemory{
		BudgetUsd: mergedBudget, UpdatedAt: max(cur.UpdatedAt, it.UpdatedAt),
		Confidence: higherConfidence(cur.Confidence, it.Confidence),
		SampleWeight: round4(math.Max(cur.SampleWeight, it.SampleWeight)),
		CleanCostUsd: round2(mergedBudget * mergedDelta), CleanDeltaFrac: mergedDelta,
		CleanRequests: max(cur.CleanRequests, it.CleanRequests), CycleCount: max(cur.CycleCount, it.CycleCount),
		Tier: spi.NonEmptyOr(it.Tier, cur.Tier), PricingMode: spi.NonEmptyOr(it.PricingMode, cur.PricingMode),
		AccountKey: cur.AccountKey,
	}
	return true
}

func (c *QuotaCalibrator) importPortablePairRatioLocked(k string, it spi.PortableCalibrationMemory, mode string) bool {
	if it.PairRatio < 1.2 || it.PairRatio > 20.0 {
		return false
	}
	if c.pairRatios == nil {
		c.pairRatios = make(map[string]calibratedRatio)
	}
	cur, exists := c.pairRatios[k]
	if mode == "replace" || !exists || cur.Ratio <= 0 {
		c.pairRatios[k] = calibratedRatio{Ratio: round4(it.PairRatio), SampleWeight: round4(it.SampleWeight), UpdatedAt: it.UpdatedAt}
		return true
	}
	if it.SampleWeight <= 0 || it.UpdatedAt == cur.UpdatedAt {
		return false
	}
	w1, w2 := math.Max(0.1, cur.SampleWeight), math.Max(0.1, it.SampleWeight)
	c.pairRatios[k] = calibratedRatio{
		Ratio:        round4((cur.Ratio*w1 + it.PairRatio*w2) / (w1 + w2)),
		SampleWeight: round4(math.Min(10.0, math.Max(w1, w2)+0.5*math.Min(w1, w2))),
		UpdatedAt:    max(cur.UpdatedAt, it.UpdatedAt),
	}
	return true
}

func (c *QuotaCalibrator) importPortableDeviceLedgersLocked(ledgers []spi.PortableDeviceCycleSummary) int {
	if c.deviceLedgers == nil {
		c.deviceLedgers = make(map[string]spi.PortableDeviceCycleSummary)
	}
	applied := 0
	for _, dl := range ledgers {
		if strings.TrimSpace(dl.DeviceID) == "" || dl.ResetTimeMs <= 0 || dl.DeviceID == c.localDeviceID {
			continue
		}
		k := deviceLedgerKey(dl.DeviceID, dl.Platform, dl.AccountKey, dl.BucketKey, dl.PricingMode, dl.ResetTimeMs)
		if cur, exists := c.deviceLedgers[k]; exists && cur.UpdatedAt >= dl.UpdatedAt && cur.ObservedCostUsd >= dl.ObservedCostUsd {
			continue
		}
		c.deviceLedgers[k] = dl
		applied++
	}
	return applied
}

func (c *QuotaCalibrator) importPortableWeeklyHistoryLocked(history []spi.WeeklyBudgetHistoryEntry) int {
	if c.cycleLedger == nil {
		c.cycleLedger = make(map[string][]cycleLedgerRecord)
	}
	applied := 0
	for _, wh := range history {
		if wh.ResetTimeMs <= 0 || wh.FinalBudgetUsd <= 0 {
			continue
		}
		hid := strings.Split(wh.ID, "|")[0]
		if strings.TrimSpace(hid) == "" {
			hid = scopedHistoryID(QuotaBucketInput{
				HistoryID:   strings.ToLower(wh.Platform) + ":" + wh.BucketKey + ":" + strings.ToLower(wh.AccountKey),
				Tier:        wh.Tier,
				PricingMode: wh.PricingMode,
			})
		}
		rec := cycleLedgerRecord{
			HistoryID: hid, Platform: strings.ToLower(strings.TrimSpace(wh.Platform)),
			AccountKey: strings.ToLower(strings.TrimSpace(wh.AccountKey)), BucketKey: wh.BucketKey,
			PoolKey: wh.PoolKey, Period: "weekly", Label: wh.Label, Tier: wh.Tier,
			PricingMode: normalizePricingTag(wh.PricingMode), CycleStartMs: wh.CycleStartMs, ResetTimeMs: wh.ResetTimeMs,
			CleanCostUsd: wh.CleanCostUsd, CleanDeltaFrac: wh.CleanDeltaFrac, CleanRequests: wh.CleanRequests,
			CleanSegments: wh.CleanSegments, ImpliedBudgetUsd: wh.ImpliedBudgetUsd, FinalBudgetUsd: wh.FinalBudgetUsd,
			BaselineBeforeUsd: wh.BaselineBeforeUsd, ShiftKind: wh.ShiftKind, ShiftPct: wh.ShiftPct,
			Confidence: spi.NonEmptyOr(wh.Confidence, "medium"), HasRemoteGap: wh.HasRemoteGap,
			ObservedLocalUsd: wh.ObservedLocalUsd, SyncedOtherUsd: wh.SyncedOtherUsd,
			EstimatedGapUsd: wh.EstimatedGapUsd, CreditsUsed: wh.CreditsUsed, CreditsTotal: wh.CreditsTotal,
			CleanDeltaCredits: wh.CleanDeltaCredits, UsdPer100Credits: wh.UsdPer100Credits, UpdatedAt: wh.UpdatedAt,
		}
		if c.mergeCycleLedgerRecordLocked(hid, rec) {
			applied++
		}
	}
	return applied
}

func higherConfidence(a, b string) string {
	rank := func(s string) int {
		switch s {
		case "high":
			return 3
		case "medium":
			return 2
		case "low":
			return 1
		default:
			return 0
		}
	}
	if rank(b) > rank(a) {
		return b
	}
	return spi.NonEmptyOr(a, "medium")
}

func (c *QuotaCalibrator) mergeCycleLedgerRecordLocked(hid string, rec cycleLedgerRecord) bool {
	list := c.cycleLedger[hid]
	for i := range list {
		if absInt64(list[i].ResetTimeMs-rec.ResetTimeMs) <= 10*60*1000 {
			if rec.CleanDeltaFrac > list[i].CleanDeltaFrac+0.005 || (math.Abs(rec.CleanDeltaFrac-list[i].CleanDeltaFrac) <= 0.005 && rec.UpdatedAt > list[i].UpdatedAt) {
				list[i] = rec
				c.cycleLedger[hid] = list
				return true
			}
			return false
		}
	}
	list = append(list, rec)
	sort.Slice(list, func(i, j int) bool { return list[i].ResetTimeMs > list[j].ResetTimeMs })
	if len(list) > maxCycleHistory {
		list = list[:maxCycleHistory]
	}
	c.cycleLedger[hid] = list
	return true
}

func (c *QuotaCalibrator) upsertOfficialShiftLocked(ev spi.OfficialQuotaShiftEvent) bool {
	for i := range c.officialShifts {
		if c.officialShifts[i].ID == ev.ID ||
			(strings.EqualFold(c.officialShifts[i].Platform, ev.Platform) &&
				strings.EqualFold(c.officialShifts[i].AccountKey, ev.AccountKey) &&
				c.officialShifts[i].BucketKey == ev.BucketKey &&
				absInt64(c.officialShifts[i].ResetTimeMs-ev.ResetTimeMs) <= 10*60*1000) {
			if ev.CleanDeltaFrac >= c.officialShifts[i].CleanDeltaFrac || ev.DetectedAtMs > c.officialShifts[i].DetectedAtMs {
				c.officialShifts[i] = ev
				return true
			}
			return false
		}
	}
	c.officialShifts = append(c.officialShifts, ev)
	sort.Slice(c.officialShifts, func(i, j int) bool {
		return c.officialShifts[i].DetectedAtMs > c.officialShifts[j].DetectedAtMs
	})
	if len(c.officialShifts) > maxOfficialShifts {
		c.officialShifts = c.officialShifts[:maxOfficialShifts]
	}
	return true
}
