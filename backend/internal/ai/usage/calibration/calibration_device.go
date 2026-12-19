package calibration

import (
	"math"
	"sort"
	"strings"

	"motehalo/backend/internal/ai/spi"
)

// RecordLocalCycleSummary 记录本机在当前活跃周期的轻量汇总，供 WebDAV/备份跨机无缝拼合（不修改任何校准记忆）。
func (c *QuotaCalibrator) RecordLocalCycleSummary(platform, accountKey, bucketKey, pricingMode string, resetTimeMs int64, costUsd float64, tokens int64, reqs int, firstEventMs, lastEventMs, nowMs int64) {
	if c == nil || resetTimeMs <= 0 || (costUsd <= 0 && reqs <= 0) {
		return
	}
	plat := strings.ToLower(strings.TrimSpace(platform))
	acc := strings.ToLower(strings.TrimSpace(accountKey))
	bkt := strings.TrimSpace(bucketKey)
	if plat == "" || acc == "" || bkt == "" {
		return
	}
	mode := normalizePricingTag(pricingMode)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.deviceLedgers == nil {
		c.deviceLedgers = make(map[string]spi.PortableDeviceCycleSummary)
	}
	k := deviceLedgerKey(c.localDeviceID, plat, acc, bkt, mode, resetTimeMs)
	if prev, ok := c.deviceLedgers[k]; ok {
		if prev.ObservedReqs == reqs && math.Abs(prev.ObservedCostUsd-round4(costUsd)) < 0.01 && prev.ObservedTokens == tokens {
			return
		}
	}
	c.deviceLedgers[k] = spi.PortableDeviceCycleSummary{
		DeviceID:        c.localDeviceID,
		DeviceName:      c.localDeviceName,
		Platform:        plat,
		AccountKey:      acc,
		BucketKey:       bkt,
		PricingMode:     mode,
		ResetTimeMs:     resetTimeMs,
		ObservedCostUsd: round4(costUsd),
		ObservedTokens:  tokens,
		ObservedReqs:    reqs,
		FirstEventMs:    firstEventMs,
		LastEventMs:     lastEventMs,
		UpdatedAt:       nowMs,
	}
	c.pruneDeviceLedgersLocked(nowMs)
	c.scheduleSaveLocked()
}

// ResetAccountCalibration 清除目标账号在本平台下的全部已学习校准记忆与周额历史（保留本机设备 ID 与其他账号）。
func (c *QuotaCalibrator) ResetAccountCalibration(platform, accountKey string) int {
	if c == nil {
		return 0
	}
	acc := strings.ToLower(strings.TrimSpace(accountKey))
	plat := strings.ToLower(strings.TrimSpace(platform))
	if acc == "" {
		return 0
	}
	matchesAccount := func(id, recAcc string) bool {
		if strings.EqualFold(strings.TrimSpace(recAcc), acc) {
			return true
		}
		low := strings.ToLower(id)
		return strings.Contains(low, ":"+acc+"::") || strings.HasSuffix(low, ":"+acc) || strings.HasPrefix(low, acc+"::")
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	removed := c.purgeAccountSamplesLocked(matchesAccount)
	touchedTiers, memRemoved := c.purgeAccountMemoriesLocked(matchesAccount)
	removed += memRemoved
	removed += c.purgeAccountCycleLedgerLocked(acc, plat, matchesAccount)
	removed += c.purgeAccountOfficialShiftsLocked(acc, plat)
	c.pruneOrphanedTierMemoriesLocked(touchedTiers)

	if removed > 0 {
		c.saveLocked()
	}
	return removed
}

func (c *QuotaCalibrator) purgeAccountSamplesLocked(matches func(id, recAcc string) bool) int {
	removed := 0
	kept := c.samples[:0]
	for _, s := range c.samples {
		if matches(s.HistoryID, "") {
			removed++
			continue
		}
		kept = append(kept, s)
	}
	c.samples = kept
	return removed
}

func (c *QuotaCalibrator) purgeAccountMemoriesLocked(matches func(id, recAcc string) bool) (map[string]bool, int) {
	touched := make(map[string]bool)
	removed := 0
	for k, m := range c.memories {
		if !matches(k, m.AccountKey) {
			continue
		}
		if m.Tier != "" {
			touched[strings.ToUpper(strings.TrimSpace(m.Tier))] = true
		}
		delete(c.memories, k)
		removed++
	}
	return touched, removed
}

func (c *QuotaCalibrator) purgeAccountCycleLedgerLocked(acc, plat string, matches func(id, recAcc string) bool) int {
	removed := 0
	for k, list := range c.cycleLedger {
		if matches(k, "") {
			delete(c.cycleLedger, k)
			removed += len(list)
			continue
		}
		kept := list[:0]
		for _, rec := range list {
			if strings.EqualFold(rec.AccountKey, acc) && (plat == "" || strings.EqualFold(rec.Platform, plat)) {
				removed++
				continue
			}
			kept = append(kept, rec)
		}
		if len(kept) == 0 {
			delete(c.cycleLedger, k)
		} else {
			c.cycleLedger[k] = kept
		}
	}
	return removed
}

func (c *QuotaCalibrator) purgeAccountOfficialShiftsLocked(acc, plat string) int {
	removed := 0
	kept := c.officialShifts[:0]
	for _, sh := range c.officialShifts {
		if strings.EqualFold(sh.AccountKey, acc) && (plat == "" || strings.EqualFold(sh.Platform, plat)) {
			removed++
			continue
		}
		kept = append(kept, sh)
	}
	c.officialShifts = kept
	return removed
}

func (c *QuotaCalibrator) pruneOrphanedTierMemoriesLocked(touchedTiers map[string]bool) {
	if len(c.memories) == 0 {
		clear(c.tierMemories)
		clear(c.creditRates)
		return
	}
	if len(touchedTiers) == 0 {
		return
	}
	for tk := range c.tierMemories {
		if c.shouldPruneTierKeyLocked(strings.ToUpper(tk), touchedTiers) {
			delete(c.tierMemories, tk)
		}
	}
}

func (c *QuotaCalibrator) shouldPruneTierKeyLocked(upperTK string, touchedTiers map[string]bool) bool {
	for t := range touchedTiers {
		if strings.Contains(upperTK, "::"+t+"::") && !c.hasActiveTierMemoryLocked(t) {
			return true
		}
	}
	return false
}

func (c *QuotaCalibrator) hasActiveTierMemoryLocked(tier string) bool {
	for _, m := range c.memories {
		if strings.EqualFold(normalizeTierTag(m.Tier), tier) && m.BudgetUsd > 0 {
			return true
		}
	}
	return false
}

func (c *QuotaCalibrator) findSampleIndexLocked(scopedID, legacyID string, resetTimeMs int64) int {
	for i := range c.samples {
		if c.samples[i].HistoryID == scopedID && absInt64(c.samples[i].ResetTimeMs-resetTimeMs) <= 10*60*1000 {
			return i
		}
	}
	if legacyID != "" && legacyID != scopedID {
		for i := range c.samples {
			if c.samples[i].HistoryID == legacyID && absInt64(c.samples[i].ResetTimeMs-resetTimeMs) <= 10*60*1000 {
				return i
			}
		}
	}
	return -1
}

func (c *QuotaCalibrator) upsertLocalDeviceLedgerLocked(in QuotaBucketInput, obsCost float64, obsTokens int64, obsReqs int, nowMs int64) {
	if c.deviceLedgers == nil {
		c.deviceLedgers = make(map[string]spi.PortableDeviceCycleSummary)
	}
	plat := strings.ToLower(strings.TrimSpace(in.Platform))
	acc := strings.ToLower(strings.TrimSpace(in.AccountKey))
	bkt := strings.TrimSpace(in.BucketKey)
	mode := normalizePricingTag(in.PricingMode)
	k := deviceLedgerKey(c.localDeviceID, plat, acc, bkt, mode, in.ResetTimeMs)
	c.deviceLedgers[k] = spi.PortableDeviceCycleSummary{
		DeviceID:        c.localDeviceID,
		DeviceName:      c.localDeviceName,
		Platform:        plat,
		AccountKey:      acc,
		BucketKey:       bkt,
		PricingMode:     mode,
		ResetTimeMs:     in.ResetTimeMs,
		ObservedCostUsd: round4(obsCost),
		ObservedTokens:  obsTokens,
		ObservedReqs:    obsReqs,
		FirstEventMs:    in.FirstLocalEventMs,
		LastEventMs:     nowMs,
		UpdatedAt:       nowMs,
	}
	c.pruneDeviceLedgersLocked(nowMs)
}

func (c *QuotaCalibrator) sumOtherDeviceSpendLocked(in QuotaBucketInput, _ int64) (float64, int) {
	if len(c.deviceLedgers) == 0 || in.ResetTimeMs <= 0 {
		return 0, 0
	}
	plat := strings.ToLower(strings.TrimSpace(in.Platform))
	acc := strings.ToLower(strings.TrimSpace(in.AccountKey))
	bkt := strings.TrimSpace(in.BucketKey)
	if plat == "" || acc == "" || bkt == "" {
		return 0, 0
	}
	mode := normalizePricingTag(in.PricingMode)
	byDev := make(map[string]float64)
	for _, rec := range c.deviceLedgers {
		if rec.DeviceID == "" || rec.DeviceID == c.localDeviceID {
			continue
		}
		if !strings.EqualFold(rec.Platform, plat) || !strings.EqualFold(rec.AccountKey, acc) || rec.BucketKey != bkt {
			continue
		}
		if normalizePricingTag(rec.PricingMode) != mode {
			continue
		}
		if absInt64(rec.ResetTimeMs-in.ResetTimeMs) > 10*60*1000 {
			continue
		}
		if rec.ObservedCostUsd > byDev[rec.DeviceID] {
			byDev[rec.DeviceID] = rec.ObservedCostUsd
		}
	}
	if len(byDev) == 0 {
		return 0, 0
	}
	var sum float64
	for _, v := range byDev {
		sum += v
	}
	return round4(sum), len(byDev)
}

func (c *QuotaCalibrator) pruneDeviceLedgersLocked(nowMs int64) {
	if nowMs <= 0 || len(c.deviceLedgers) == 0 {
		return
	}
	cutoff := nowMs - deviceLedgerMaxAge
	for k, rec := range c.deviceLedgers {
		if (rec.ResetTimeMs > 0 && rec.ResetTimeMs < cutoff) || (rec.UpdatedAt > 0 && rec.UpdatedAt < cutoff) {
			delete(c.deviceLedgers, k)
		}
	}
}

func deviceLedgerKey(devID, plat, acc, bucket, pricingMode string, resetMs int64) string {
	resetBucket := resetMs / (5 * 60 * 1000)
	return strings.Join([]string{
		strings.TrimSpace(devID),
		strings.ToLower(strings.TrimSpace(plat)),
		strings.ToLower(strings.TrimSpace(acc)),
		strings.TrimSpace(bucket),
		normalizePricingTag(pricingMode),
		strconvFormatInt64(resetBucket),
	}, "|")
}

func strconvFormatInt64(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [24]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func absInt64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

func sortHistoryEntriesDesc(list []spi.WeeklyBudgetHistoryEntry) {
	sort.Slice(list, func(i, j int) bool {
		if list[i].ResetTimeMs != list[j].ResetTimeMs {
			return list[i].ResetTimeMs > list[j].ResetTimeMs
		}
		return list[i].UpdatedAt > list[j].UpdatedAt
	})
}
