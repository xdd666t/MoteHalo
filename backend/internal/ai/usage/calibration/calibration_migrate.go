package calibration

import "motehalo/backend/internal/ai/usage/calibration/pairratio"

func toLedgerEntry(r cycleLedgerRecord) pairratio.LedgerEntry {
	return pairratio.LedgerEntry{
		ResetTimeMs: r.ResetTimeMs, CleanCostUsd: r.CleanCostUsd, CleanDeltaFrac: r.CleanDeltaFrac,
		CleanRequests: r.CleanRequests, ImpliedBudgetUsd: r.ImpliedBudgetUsd, BaselineBeforeUsd: r.BaselineBeforeUsd,
		ShiftPct: r.ShiftPct, UpdatedAt: r.UpdatedAt, Tier: r.Tier, PricingMode: r.PricingMode, AccountKey: r.AccountKey,
	}
}

func (c *QuotaCalibrator) sanitizeCalibrationV5Locked() bool {
	changed := false
	for key, recs := range c.cycleLedger {
		var clean []cycleLedgerRecord
		var cleanEnt []pairratio.LedgerEntry
		for _, r := range recs {
			if e := toLedgerEntry(r); !pairratio.IsPoisonedSmallLedger(e) {
				clean, cleanEnt = append(clean, r), append(cleanEnt, e)
			}
		}
		if len(clean) == len(recs) {
			continue
		}
		changed = true
		if len(clean) == 0 {
			delete(c.cycleLedger, key)
			delete(c.memories, key)
			continue
		}
		c.cycleLedger[key] = clean
		if m, ok := pairratio.RebuildMemory(cleanEnt, cycleDecayHalfLifeWeeks); !ok {
			delete(c.memories, key)
		} else {
			c.memories[key] = calibratedMemory{BudgetUsd: m.BudgetUsd, UpdatedAt: m.UpdatedAt, Confidence: classifyEWMAConfidence(m.CleanDeltaFrac), SampleWeight: m.SampleWeight, CleanCostUsd: m.CleanCostUsd, CleanDeltaFrac: m.CleanDeltaFrac, CleanRequests: m.CleanRequests, CycleCount: m.CycleCount, Tier: m.Tier, PricingMode: m.PricingMode, AccountKey: m.AccountKey}
		}
	}
	samples := make([]pairratio.Sample, len(c.samples))
	for i, s := range c.samples {
		pts := make([]pairratio.Point, len(s.Checkpoints))
		for j, cp := range s.Checkpoints {
			pts[j] = pairratio.Point{AtMs: cp.AtMs, Fraction: cp.Fraction}
		}
		samples[i] = pairratio.Sample{
			HistoryID:    s.HistoryID,
			CycleStartMs: s.CycleStartMs,
			ResetTimeMs:  s.ResetTimeMs,
			Points:       pts,
		}
	}
	existing := make(map[string]float64, len(c.pairRatios))
	for pk, rec := range c.pairRatios {
		existing[pk] = rec.Ratio
	}
	for pk, med := range pairratio.HealPairRatios(samples, existing) {
		old := c.pairRatios[pk]
		old.Ratio = med
		c.pairRatios[pk] = old
		changed = true
	}
	return changed
}
