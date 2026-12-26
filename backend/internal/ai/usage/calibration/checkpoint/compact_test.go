package checkpoint

import "testing"

func TestSelectKeepIndicesPreservesAnchorAndBoundaries(t *testing.T) {
	pts := make([]SamplePoint, 20)
	for i := range pts {
		pts[i] = SamplePoint{Fraction: 1.0 - float64(i)*0.02, ObservedCost: float64(i), ObservedRequests: i}
	}
	pts[4].UnpricedRequests = 1 // 制造断层边界
	keep := SelectKeepIndices(pts, 10)
	if len(keep) != 10 || keep[0] != 0 || keep[len(keep)-1] != 19 {
		t.Fatalf("expected 10 indices preserving head/tail, got %v", keep)
	}
	hasBoundary := false
	for _, idx := range keep {
		if idx == 4 {
			hasBoundary = true
		}
	}
	if !hasBoundary {
		t.Fatalf("expected discontinuity boundary index 4 preserved, got %v", keep)
	}
}
