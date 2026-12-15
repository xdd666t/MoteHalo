package usage

import (
	"math"
	"testing"
)

func TestCreditsLedgerPackageAwareDeltaAndStats(t *testing.T) {
	dir := t.TempDir()
	ledger := NewCreditsLedger(dir)
	now := int64(1_760_000_000_000)
	resetAt := now + 10*24*3600*1000

	// 1. 首次基线快照：即使账号历史已耗 1840 积分，基线 Delta 必须为 0，绝不伪造当日消耗
	d0 := ledger.Observe(CreditSnapshotInput{
		Platform: "plat", AccountID: "acc-1", AccountKey: "user@test", AccountLabel: "User",
		CreditsUsed: 1840, CreditsTotal: 7500, RemainingPercent: 75, ResetAtMs: resetAt,
		Packages: []CreditPackageSnapshot{
			{ID: "pkg-base", Used: 0, Total: 500},
			{ID: "pkg-bonus-1", Used: 1840, Total: 7000},
		},
	}, now-24*3600*1000)
	if d0 != 0 {
		t.Fatalf("expected baseline delta=0, got %.2f", d0)
	}

	// 2. 新增签到包 +100（Used=0），同时旧包真实消耗 45.5 积分：Delta 必须精确为 45.5
	d1 := ledger.Observe(CreditSnapshotInput{
		Platform: "plat", AccountID: "acc-1", AccountKey: "user@test", AccountLabel: "User",
		CreditsUsed: 1885.5, CreditsTotal: 7600, RemainingPercent: 75, ResetAtMs: resetAt,
		Packages: []CreditPackageSnapshot{
			{ID: "pkg-base", Used: 0, Total: 500},
			{ID: "pkg-bonus-1", Used: 1885.5, Total: 7000},
			{ID: "pkg-checkin", Used: 0, Total: 100},
		},
	}, now-12*3600*1000)
	if math.Abs(d1-45.5) > 0.01 {
		t.Fatalf("expected delta=45.5 with new checkin pack, got %.2f", d1)
	}

	// 3. 旧包 pkg-bonus-1 到期消失，同时 pkg-checkin 消耗 14.5 积分：Delta 必须精确为 14.5，不被过期包污染
	d2 := ledger.Observe(CreditSnapshotInput{
		Platform: "plat", AccountID: "acc-1", AccountKey: "user@test", AccountLabel: "User",
		CreditsUsed: 14.5, CreditsTotal: 600, RemainingPercent: 98, ResetAtMs: resetAt,
		Packages: []CreditPackageSnapshot{
			{ID: "pkg-base", Used: 0, Total: 500},
			{ID: "pkg-checkin", Used: 14.5, Total: 100},
		},
	}, now)
	if math.Abs(d2-14.5) > 0.01 {
		t.Fatalf("expected delta=14.5 after expired pack dropped, got %.2f", d2)
	}

	sum, ok := ledger.SumDelta("user@test", now-24*3600*1000, now)
	if !ok || math.Abs(sum-60.0) > 0.01 {
		t.Fatalf("expected 24h SumDelta=60.0, got %.2f (ok=%v)", sum, ok)
	}

	burn, days, hasBurn := ledger.BurnStats("user@test", 14.5, 585.5, resetAt, now)
	if !hasBurn || math.Abs(burn-60.0) > 0.2 || days < 9.0 || days > 10.5 {
		t.Fatalf("unexpected BurnStats: burn=%.2f days=%.2f ok=%v", burn, days, hasBurn)
	}

	// 4. 重启后从磁盘恢复一致
	reloaded := NewCreditsLedger(dir)
	if entries := reloaded.Query("user@test", 0, 0); len(entries) != 3 {
		t.Fatalf("expected 3 persisted entries after reload, got %d", len(entries))
	}
}
