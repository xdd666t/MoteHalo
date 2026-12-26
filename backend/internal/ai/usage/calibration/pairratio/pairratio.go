package pairratio

import (
	"math"
	"sort"
	"strings"
)

type Point struct {
	AtMs     int64
	Fraction float64
}

type Sample struct {
	HistoryID    string
	CycleStartMs int64
	ResetTimeMs  int64
	Points       []Point
}

type cyclePoint struct {
	AtMs         int64
	Fraction     float64
	CycleStartMs int64
	ResetTimeMs  int64
}

type LedgerEntry struct {
	ResetTimeMs       int64
	CleanCostUsd      float64
	CleanDeltaFrac    float64
	CleanRequests     int
	ImpliedBudgetUsd  float64
	BaselineBeforeUsd float64
	ShiftPct          float64
	UpdatedAt         int64
	Tier              string
	PricingMode       string
	AccountKey        string
}

type RebuiltMemory struct {
	BudgetUsd      float64
	UpdatedAt      int64
	SampleWeight   float64
	CleanCostUsd   float64
	CleanDeltaFrac float64
	CleanRequests  int
	CycleCount     int
	Tier           string
	PricingMode    string
	AccountKey     string
}

func normalizeTier(raw string) string {
	return strings.ReplaceAll(strings.ToUpper(strings.TrimSpace(raw)), " ", "_")
}

func round4(v float64) float64 { return math.Round(v*10000) / 10000 }
func round2(v float64) float64 { return math.Round(v*100) / 100 }
func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

func IsPoisonedSmallLedger(r LedgerEntry) bool {
	return r.CleanDeltaFrac > 0 && r.CleanDeltaFrac < 0.03 &&
		(r.ShiftPct <= -35 || (r.BaselineBeforeUsd > 0 && r.ImpliedBudgetUsd > 0 && r.ImpliedBudgetUsd < r.BaselineBeforeUsd*0.55))
}

func RebuildMemory(clean []LedgerEntry, halfLifeWeeks float64) (RebuiltMemory, bool) {
	var valid []LedgerEntry
	for _, r := range clean {
		if r.CleanDeltaFrac >= 0.01 && r.CleanCostUsd > 0 {
			valid = append(valid, r)
		}
	}
	if len(valid) == 0 {
		return RebuiltMemory{}, false
	}
	sort.Slice(valid, func(i, j int) bool { return valid[i].ResetTimeMs > valid[j].ResetTimeMs })
	newest, wCost, wDelta, reqs := valid[0], 0.0, 0.0, 0
	for _, r := range valid {
		ageW := 1.0
		if newest.ResetTimeMs > r.ResetTimeMs && r.ResetTimeMs > 0 {
			ageW = math.Pow(0.5, float64(newest.ResetTimeMs-r.ResetTimeMs)/float64(7*24*3600*1000*halfLifeWeeks))
		}
		wCost += ageW * r.CleanCostUsd
		wDelta += ageW * r.CleanDeltaFrac
		reqs += r.CleanRequests
	}
	if wDelta <= 0 {
		return RebuiltMemory{}, false
	}
	return RebuiltMemory{
		BudgetUsd: round2(wCost / wDelta), UpdatedAt: newest.UpdatedAt,
		SampleWeight: round4(math.Min(6.0, wDelta)), CleanCostUsd: round2(wCost),
		CleanDeltaFrac: round4(wDelta), CleanRequests: reqs, CycleCount: len(valid),
		Tier: newest.Tier, PricingMode: newest.PricingMode, AccountKey: newest.AccountKey,
	}, true
}

func splitPairSampleKey(hid string) (tier, basePair, poolHint, period string, ok bool) {
	base, rest, hasTier := strings.Cut(hid, "::t=")
	if !hasTier {
		return "", "", "", "", false
	}
	tierPart, _, _ := strings.Cut(rest, "::m=")
	tier = normalizeTier(tierPart)
	for _, tok := range []struct{ pfx, per string }{{":5h", "short"}, {":weekly", "long"}, {":7d", "long"}} {
		if idx := strings.Index(base, tok.pfx); idx >= 0 && (idx+len(tok.pfx) == len(base) || base[idx+len(tok.pfx)] == ':') {
			basePair = base[:idx] + ":PAIR" + base[idx+len(tok.pfx):]
			low := strings.ToLower(base)
			if i := strings.LastIndex(low[:idx], "::"); i >= 0 {
				poolHint = low[i+2 : idx]
			} else if i := strings.IndexByte(low, ':'); i > 0 {
				poolHint = low[:i]
			}
			return tier, basePair, poolHint, tok.per, true
		}
	}
	return "", "", "", "", false
}

func isValidCyclePair(prevS, curS, prevL, curL float64, prevSReset, curSReset, prevLReset, curLReset int64) bool {
	if prevS < curS || prevL < curL {
		return false
	}
	if prevLReset > 0 && curLReset > 0 && prevLReset != curLReset {
		return false
	}
	if prevSReset > 0 && curSReset > 0 && prevSReset != curSReset && prevS < 0.9999 {
		return false
	}
	return true
}

func collectRatiosForGroup(sp, lp []cyclePoint) []float64 {
	if len(sp) == 0 || len(lp) == 0 {
		return nil
	}
	sort.Slice(sp, func(i, j int) bool { return sp[i].AtMs < sp[j].AtMs })
	sort.Slice(lp, func(i, j int) bool { return lp[i].AtMs < lp[j].AtMs })
	type pairPt struct {
		s, l           float64
		sReset, lReset int64
	}
	var matched []pairPt
	j := 0
	for _, p := range sp {
		for j+1 < len(lp) && abs64(lp[j+1].AtMs-p.AtMs) <= abs64(lp[j].AtMs-p.AtMs) {
			j++
		}
		if abs64(lp[j].AtMs-p.AtMs) <= 5000 {
			matched = append(matched, pairPt{p.Fraction, lp[j].Fraction, p.ResetTimeMs, lp[j].ResetTimeMs})
		}
	}
	var out []float64
	for i := 1; i < len(matched); i++ {
		prev, cur := matched[i-1], matched[i]
		if !isValidCyclePair(prev.s, cur.s, prev.l, cur.l, prev.sReset, cur.sReset, prev.lReset, cur.lReset) {
			continue
		}
		ds, dl := prev.s-cur.s, prev.l-cur.l
		if dl <= 0 {
			continue
		}
		if r := ds / dl; ds >= 0.01 && dl >= 0.004 && r >= 1.2 && r <= 20.0 {
			out = append(out, r)
		}
	}
	return out
}

func HealPairRatios(samples []Sample, existing map[string]float64) map[string]float64 {
	type gk struct{ tier, basePair, pool string }
	shortPts, longPts := make(map[gk][]cyclePoint), make(map[gk][]cyclePoint)
	for _, s := range samples {
		tier, basePair, pool, per, ok := splitPairSampleKey(s.HistoryID)
		if !ok {
			continue
		}
		k := gk{tier, basePair, pool}
		dst := make([]cyclePoint, len(s.Points))
		for i, pt := range s.Points {
			dst[i] = cyclePoint{AtMs: pt.AtMs, Fraction: pt.Fraction, CycleStartMs: s.CycleStartMs, ResetTimeMs: s.ResetTimeMs}
		}
		if per == "short" {
			shortPts[k] = append(shortPts[k], dst...)
		} else {
			longPts[k] = append(longPts[k], dst...)
		}
	}
	byTierPool := make(map[string][]float64)
	for k, sp := range shortPts {
		if rs := collectRatiosForGroup(sp, longPts[k]); len(rs) > 0 {
			byTierPool[k.tier+"::"+k.pool] = append(byTierPool[k.tier+"::"+k.pool], rs...)
		}
	}
	updates := make(map[string]float64)
	for pk, oldRatio := range existing {
		parts := strings.Split(pk, "::")
		if len(parts) < 3 {
			continue
		}
		rs := byTierPool[normalizeTier(parts[1])+"::"+strings.ToLower(strings.TrimSpace(parts[2]))]
		if len(rs) < 2 {
			continue
		}
		sort.Float64s(rs)
		med := rs[len(rs)/2]
		if len(rs)%2 == 0 {
			med = (rs[len(rs)/2-1] + rs[len(rs)/2]) / 2
		}
		if med >= 1.2 && med <= 20.0 && math.Abs(round4(med)-oldRatio) > 0.0001 {
			updates[pk] = round4(med)
		}
	}
	return updates
}
