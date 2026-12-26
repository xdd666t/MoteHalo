package checkpoint

import "math"

type SamplePoint struct {
	Fraction         float64
	ObservedCost     float64
	ObservedRequests int
	UnpricedRequests int
}

// SelectKeepIndices 在单周期检查点超限时保留周期首个锚点、所有重置/断层边界点与尾部近期检查点。
func SelectKeepIndices(pts []SamplePoint, maxKeep int) []int {
	if len(pts) <= maxKeep || maxKeep < 8 {
		return nil
	}
	keep := make([]bool, len(pts))
	keep[0] = true
	tailStart := max(1, len(pts)-maxKeep/2)
	for i := tailStart; i < len(pts); i++ {
		keep[i] = true
	}
	for i := 1; i < tailStart; i++ {
		prev, cur := pts[i-1], pts[i]
		dFrac := prev.Fraction - cur.Fraction
		if dFrac <= -0.05 || (dFrac >= 0.005 && (cur.ObservedCost <= prev.ObservedCost || cur.ObservedRequests <= prev.ObservedRequests)) ||
			cur.UnpricedRequests != prev.UnpricedRequests {
			keep[i-1], keep[i] = true, true
		}
	}
	used := 0
	for _, k := range keep {
		if k {
			used++
		}
	}
	if budget := maxKeep - used; budget > 0 && tailStart > 2 {
		step := float64(tailStart-1) / float64(budget+1)
		for k := 1; k <= budget; k++ {
			if idx := int(math.Round(float64(k) * step)); idx >= 1 && idx < tailStart {
				keep[idx] = true
			}
		}
	}
	out := make([]int, 0, maxKeep)
	for i, k := range keep {
		if k {
			out = append(out, i)
		}
	}
	if len(out) > maxKeep {
		trimmed := make([]int, 0, maxKeep)
		trimmed = append(trimmed, out[0])
		return append(trimmed, out[len(out)-(maxKeep-1):]...)
	}
	return out
}
