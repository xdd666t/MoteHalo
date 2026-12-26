package pairratio

import (
	"math"
	"testing"
)

func TestHealPairRatiosAndPoisonedLedger(t *testing.T) {
	if !IsPoisonedSmallLedger(LedgerEntry{CleanDeltaFrac: 0.0109, ImpliedBudgetUsd: 44.39, BaselineBeforeUsd: 140.69, ShiftPct: -68.4}) {
		t.Fatal("expected poisoned small ledger entry detected")
	}
	if IsPoisonedSmallLedger(LedgerEntry{CleanDeltaFrac: 0.01, ImpliedBudgetUsd: 138.69, BaselineBeforeUsd: 141.52, ShiftPct: -2.0}) {
		t.Fatal("expected clean steady-state entry accepted")
	}
	samples := []Sample{
		{HistoryID: "a::pool:5h::t=ULTRA_LITE::m=standard", Points: []Point{{1000, 1.0}, {2000, 0.96}, {3000, 0.92}, {4000, 0.88}}},
		{HistoryID: "a::pool:weekly::t=ULTRA_LITE::m=standard", Points: []Point{{1500, 1.0}, {2500, 0.99}, {3500, 0.98}, {4500, 0.966}}},
	}
	updates := HealPairRatios(samples, map[string]float64{"nova::ULTRA LITE::pool": 3.8245})
	if got := updates["nova::ULTRA LITE::pool"]; math.Abs(got-4.0) > 0.001 {
		t.Fatalf("expected healed median 4.0, got %.4f", got)
	}
}

func TestHealPairRatiosRejectsCrossCycleAndResetBounces(t *testing.T) {
	// 跨长周期 ResetTimeMs 且短周期发生重置跳升，必须全部过滤
	crossLong := []Sample{
		{HistoryID: "a::pool:5h::t=PRO::m=standard", ResetTimeMs: 10000, Points: []Point{{1000, 0.80}, {2000, 0.40}}},
		{HistoryID: "a::pool:weekly::t=PRO::m=standard", ResetTimeMs: 50000, Points: []Point{{1000, 0.80}}},
		{HistoryID: "a::pool:weekly::t=PRO::m=standard", ResetTimeMs: 99000, Points: []Point{{2000, 0.70}}},
	}
	if up := HealPairRatios(crossLong, map[string]float64{"p::PRO::pool": 4.0}); len(up) != 0 {
		t.Fatalf("expected cross long-window ResetTimeMs rejected, got %+v", up)
	}
	// 短周期回弹跳升 (0.40 -> 0.90) 或非满值跨短周期重置 (0.80 -> 0.50) 必须拒绝
	crossShortPartial := []Sample{
		{HistoryID: "a::pool:5h::t=PRO::m=standard", ResetTimeMs: 10000, Points: []Point{{1000, 0.80}}},
		{HistoryID: "a::pool:5h::t=PRO::m=standard", ResetTimeMs: 28000, Points: []Point{{2000, 0.50}}},
		{HistoryID: "a::pool:weekly::t=PRO::m=standard", ResetTimeMs: 90000, Points: []Point{{1000, 0.80}, {2000, 0.725}}},
	}
	if up := HealPairRatios(crossShortPartial, map[string]float64{"p::PRO::pool": 4.0}); len(up) != 0 {
		t.Fatalf("expected partial cross short-window reset rejected, got %+v", up)
	}
	bounceUp := []Sample{
		{HistoryID: "a::pool:5h::t=PRO::m=standard", ResetTimeMs: 10000, Points: []Point{{1000, 0.40}, {2000, 0.90}}},
		{HistoryID: "a::pool:weekly::t=PRO::m=standard", ResetTimeMs: 90000, Points: []Point{{1000, 0.80}, {2000, 0.78}}},
	}
	if up := HealPairRatios(bounceUp, map[string]float64{"p::PRO::pool": 4.0}); len(up) != 0 {
		t.Fatalf("expected bounce-up pair rejected, got %+v", up)
	}
	// 同长周期且从满值 1.0 开始的短周期跨段对依然有效
	freshShort := []Sample{
		{HistoryID: "a::pool:5h::t=PRO::m=standard", ResetTimeMs: 10000, Points: []Point{{1000, 1.00}}},
		{HistoryID: "a::pool:5h::t=PRO::m=standard", ResetTimeMs: 28000, Points: []Point{{2000, 0.60}}},
		{HistoryID: "a::pool:5h::t=PRO::m=standard", ResetTimeMs: 46000, Points: []Point{{3000, 1.00}}},
		{HistoryID: "a::pool:5h::t=PRO::m=standard", ResetTimeMs: 64000, Points: []Point{{4000, 0.20}}},
		{HistoryID: "a::pool:weekly::t=PRO::m=standard", ResetTimeMs: 90000, Points: []Point{{1000, 0.80}, {2000, 0.70}, {3000, 0.70}, {4000, 0.50}}},
	}
	if up := HealPairRatios(freshShort, map[string]float64{"p::PRO::pool": 3.5}); math.Abs(up["p::PRO::pool"]-4.0) > 0.001 {
		t.Fatalf("expected clean fresh-start pairs healed to 4.0, got %+v", up)
	}
}
