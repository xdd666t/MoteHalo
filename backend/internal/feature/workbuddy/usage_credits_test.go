package workbuddy

import (
	"context"
	"fmt"
	"math"
	"testing"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/usage"
	"motehalo/backend/internal/feature/workbuddy/codec"
)

func makeTestWBAccount(id, email string, planResetAt, nextExpiryAt int64, leftCr, checkinUsed, ancientTotal, ancientUsed float64) spi.StoredAccount {
	checkinTotal := 3000.0
	checkinLeft := math.Max(0, checkinTotal-checkinUsed)
	ancientLeft := math.Max(0, ancientTotal-ancientUsed)
	pkgs := []CreditPackage{
		{ID: id + "_base", PackageCode: wbPkgProMon, GroupKind: "planBase", Name: "套餐基础", Total: 500, Used: 0, Left: 500, RefreshAt: planResetAt},
	}
	remUse := checkinUsed
	for i := 0; i < 30; i++ {
		u := math.Min(100, remUse)
		remUse -= u
		pkgs = append(pkgs, CreditPackage{
			ID: fmt.Sprintf("%s_chk_%d", id, i), PackageCode: wbPkgActivity, GroupKind: "benefit", Name: "每日签到",
			Total: 100, Used: u, Left: 100 - u, ExpireAt: nextExpiryAt + int64(i)*24*3600*1000,
		})
	}
	if ancientTotal > 0 {
		pkgs = append(pkgs, CreditPackage{
			ID: id + "_promo", PackageCode: wbPkgActivity, GroupKind: "benefit", Name: "活动赠送",
			Total: ancientTotal, Used: ancientUsed, Left: ancientLeft, ExpireAt: planResetAt + 180*24*3600*1000,
		})
	}
	benefitTotal := checkinTotal + ancientTotal
	benefitLeft := checkinLeft + ancientLeft
	benefitUsed := checkinUsed + ancientUsed
	q := Quota{
		PlanBadge: "FREE", PlanLabel: "免费版", HasTotalLeft: true, TotalLeft: leftCr,
		NextExpiryAt: nextExpiryAt, Expiring24h: 100,
		Groups: []CreditGroup{
			{Kind: "planBase", Label: "套餐基础", Total: 500, Used: 0, Left: 500, RemainPct: 100, TimeMs: planResetAt},
			{Kind: "benefit", Label: "奖励权益", Total: benefitTotal, Used: benefitUsed, Left: benefitLeft, TimeMs: nextExpiryAt, UsesExpiry: true},
		},
		Packages: pkgs,
	}
	return spi.StoredAccount{
		ID: id, Platform: PlatformID, Identity: email,
		Payload: hostenv.MustMarshalJSON(Payload{UID: id, Nickname: email}),
		Quota:   hostenv.MustMarshalJSON(q),
	}
}

func makeTestWBEvents(email string, startMs int64, count int, totalCost float64) []spi.UsageEvent {
	perCost := totalCost / float64(count)
	evs := make([]spi.UsageEvent, 0, count)
	for i := 0; i < count; i++ {
		c := perCost
		evs = append(evs, spi.UsageEvent{
			ID: fmt.Sprintf("ev_%s_%d", email, i), TimestampMs: startMs + int64(i)*60_000,
			Model: "claude-sonnet-4-6", AccountEmail: email, Status: "success",
			InputTokens: 1000, CacheReadTokens: 200_000, OutputTokens: 500, CostUsd: &c,
		})
	}
	return evs
}

func TestWorkBuddyUntouchedAccountsScaleByAvailableCreditsWithoutFakeGap(t *testing.T) {
	dir := t.TempDir()
	plug := New()
	plug.calibrator = usage.NewQuotaCalibrator(dir)
	plug.ledger = usage.NewCreditsLedger(dir)

	nowMs := int64(1_797_300_000_000)
	planResetAt := nowMs + 16*24*3600*1000 + 17*3600*1000
	nextExpiryAt := nowMs + 16*3600*1000

	// 账号 1（当前使用）：总可用 3147.7（500 + 2647.7/3000，已用 352.3），本地实测 $4.06
	acc1 := makeTestWBAccount("wb1", "acc1@wb.test", planResetAt, nextExpiryAt, 3147.7, 352.3, 0, 0)
	// 账号 2~6（本轮未使用，但含历史长期活动包 4000，历史残留已用各异，可用总积分分别为 3500 / 5659.6 / 6435.2 / 4301.3 / 3500）
	acc2 := makeTestWBAccount("wb2", "acc2@wb.test", planResetAt, nextExpiryAt, 3500.0, 0, 4000, 4000)
	acc3 := makeTestWBAccount("wb3", "acc3@wb.test", planResetAt, nextExpiryAt, 5659.6, 0, 4000, 1840.4)
	acc4 := makeTestWBAccount("wb4", "acc4@wb.test", planResetAt, nextExpiryAt, 6435.2, 0, 4000, 1064.8)
	acc5 := makeTestWBAccount("wb5", "acc5@wb.test", planResetAt, nextExpiryAt, 4301.3, 0, 4000, 3198.7)
	acc6 := makeTestWBAccount("wb6", "acc6@wb.test", planResetAt, nextExpiryAt, 3500.0, 0, 4000, 4000)

	events := makeTestWBEvents("acc1@wb.test", nowMs-2*3600*1000, 20, 4.06)
	rates := plug.PricingRates()
	ctx := context.Background()

	sum1 := plug.BuildAccountUsageSummary(ctx, acc1, events, rates, "standard", nowMs)
	if sum1.PredictionSource != "calibrated" || sum1.UsdPer100Credits == nil {
		t.Fatalf("expected acc1 calibrated with credit rate, got %+v", sum1)
	}
	if math.Abs(sum1.PredictedWeeklyUsd-40.37) > 3.0 {
		t.Fatalf("expected acc1 predicted budget ~$40.37, got %.2f", sum1.PredictedWeeklyUsd)
	}
	if sum1.WindowResetMs != planResetAt {
		t.Fatalf("expected planBase resetAt (%d), not daily expiry (%d), got %d", planResetAt, nextExpiryAt, sum1.WindowResetMs)
	}
	if sum1.EstimatedGapCostUsd != 0 {
		t.Fatalf("expected zero gap on acc1, got %.2f", sum1.EstimatedGapCostUsd)
	}

	rate := *sum1.UsdPer100Credits
	cases := []struct {
		name string
		acc  spi.StoredAccount
		left float64
	}{
		{"acc2", acc2, 3500.0},
		{"acc3", acc3, 5659.6},
		{"acc4", acc4, 6435.2},
		{"acc5", acc5, 4301.3},
		{"acc6", acc6, 3500.0},
	}
	for _, tc := range cases {
		s := plug.BuildAccountUsageSummary(ctx, tc.acc, events, rates, "standard", nowMs)
		if s.EstimatedGapCostUsd != 0 || s.HasRemoteGap {
			t.Fatalf("%s untouched account must NOT fabricate remote gap, got gap=%.2f hasGap=%v", tc.name, s.EstimatedGapCostUsd, s.HasRemoteGap)
		}
		if s.EstimatedTotalCostUsd != 0 || s.ObservedCostUsd != 0 {
			t.Fatalf("%s untouched account must report $0 spent, got obs=%.2f est=%.2f", tc.name, s.ObservedCostUsd, s.EstimatedTotalCostUsd)
		}
		if s.CreditsUsed == nil || *s.CreditsUsed != 0 || s.CreditsTotal == nil || math.Abs(*s.CreditsTotal-tc.left) > 0.01 {
			t.Fatalf("%s expected cycle credits 0/%.1f, got %v/%v", tc.name, tc.left, s.CreditsUsed, s.CreditsTotal)
		}
		if s.DailyBurnCredits != nil {
			t.Fatalf("%s untouched account must not report daily burn, got %v", tc.name, *s.DailyBurnCredits)
		}
		wantBudget := math.Round((rate*tc.left/100.0)*100) / 100
		if math.Abs(s.PredictedWeeklyUsd-wantBudget) > 1.0 {
			t.Fatalf("%s expected budget scaled to available %.1f credits (~$%.2f), got $%.2f", tc.name, tc.left, wantBudget, s.PredictedWeeklyUsd)
		}
		if math.Abs(s.RemainingWeeklyUsd-s.PredictedWeeklyUsd) > 0.02 {
			t.Fatalf("%s untouched remaining should equal predicted, got rem=%.2f pred=%.2f", tc.name, s.RemainingWeeklyUsd, s.PredictedWeeklyUsd)
		}
	}
}

func TestWorkBuddySubsequentUsageAfterBaselineIsolatesAncientPackages(t *testing.T) {
	dir := t.TempDir()
	plug := New()
	plug.calibrator = usage.NewQuotaCalibrator(dir)
	plug.ledger = usage.NewCreditsLedger(dir)

	nowMs := int64(1_797_300_000_000)
	planResetAt := nowMs + 16*24*3600*1000
	nextExpiryAt := nowMs + 16*3600*1000
	rates := plug.PricingRates()
	ctx := context.Background()

	// 先由 acc1 建立共享单价（~$1.15/100 积分）
	acc1 := makeTestWBAccount("wb1", "acc1@wb.test", planResetAt, nextExpiryAt, 3147.7, 352.3, 0, 0)
	ev1 := makeTestWBEvents("acc1@wb.test", nowMs-2*3600*1000, 20, 4.06)
	plug.BuildAccountUsageSummary(ctx, acc1, ev1, rates, "standard", nowMs)

	// 账号 3 初次观测建立账本锚点（含 1840.4 历史活动包残留已用，可用 5659.6）
	acc3Init := makeTestWBAccount("wb3", "acc3@wb.test", planResetAt, nextExpiryAt, 5659.6, 0, 4000, 1840.4)
	sInit := plug.BuildAccountUsageSummary(ctx, acc3Init, ev1, rates, "standard", nowMs)
	if sInit.EstimatedGapCostUsd != 0 || *sInit.CreditsUsed != 0 {
		t.Fatalf("expected clean baseline on acc3, got %+v", sInit)
	}

	// 场景 A：2 小时后切到 acc3 并在本机真实消耗 200 积分（$2.30），旧的 1840.4 绝不得混入
	tLater := nowMs + 2*3600*1000
	acc3Local := makeTestWBAccount("wb3", "acc3@wb.test", planResetAt, nextExpiryAt, 5459.6, 200, 4000, 1840.4)
	rawLater := codec.ExtractRawCredits(decodeQuota(acc3Local), tLater)
	plug.ledger.Observe(usage.CreditSnapshotInput{
		Platform: PlatformID, AccountID: acc3Local.ID, AccountKey: "acc3@wb.test",
		CreditsUsed: rawLater.RawUsedCr, CreditsTotal: rawLater.LeftCr + rawLater.RawUsedCr,
		RemainingPercent: 72, ResetAtMs: planResetAt, Packages: wbLedgerPackages(rawLater.Pkgs),
	}, tLater)
	ev3 := append(ev1, makeTestWBEvents("acc3@wb.test", nowMs+30*60*1000, 15, 2.30)...)
	sLocal := plug.BuildAccountUsageSummary(ctx, acc3Local, ev3, rates, "standard", tLater)
	if sLocal.CreditsUsed == nil || math.Abs(*sLocal.CreditsUsed-200) > 0.01 {
		t.Fatalf("expected exact 200 cycle credits used (excluding 1840.4 ancient), got %v", sLocal.CreditsUsed)
	}
	if sLocal.CreditsTotal == nil || math.Abs(*sLocal.CreditsTotal-5659.6) > 0.01 {
		t.Fatalf("expected cycle total 5659.6, got %v", sLocal.CreditsTotal)
	}
	if sLocal.EstimatedGapCostUsd != 0 {
		t.Fatalf("expected zero gap when local spend matches 200 credits, got %.2f", sLocal.EstimatedGapCostUsd)
	}

	// 场景 B：账号 4 在建立锚点后仅在他机消耗 200 积分（本机 0 日志），应精准按 200 积分而非历史 1064.8 弥补断档
	acc4Init := makeTestWBAccount("wb4", "acc4@wb.test", planResetAt, nextExpiryAt, 6435.2, 0, 4000, 1064.8)
	plug.BuildAccountUsageSummary(ctx, acc4Init, ev1, rates, "standard", nowMs)
	acc4Remote := makeTestWBAccount("wb4", "acc4@wb.test", planResetAt, nextExpiryAt, 6235.2, 200, 4000, 1064.8)
	raw4 := codec.ExtractRawCredits(decodeQuota(acc4Remote), tLater)
	plug.ledger.Observe(usage.CreditSnapshotInput{
		Platform: PlatformID, AccountID: acc4Remote.ID, AccountKey: "acc4@wb.test",
		CreditsUsed: raw4.RawUsedCr, CreditsTotal: raw4.LeftCr + raw4.RawUsedCr,
		RemainingPercent: 83, ResetAtMs: planResetAt, Packages: wbLedgerPackages(raw4.Pkgs),
	}, tLater)
	sRemote := plug.BuildAccountUsageSummary(ctx, acc4Remote, ev1, rates, "standard", tLater)
	if sRemote.CreditsUsed == nil || math.Abs(*sRemote.CreditsUsed-200) > 0.01 {
		t.Fatalf("expected 200 observed remote credits, got %v", sRemote.CreditsUsed)
	}
	if sRemote.EstimatedGapCostUsd < 1.5 || sRemote.EstimatedGapCostUsd > 3.5 {
		t.Fatalf("expected remote gap ~$2.30 for 200 credits (not ~$12 for ancient 1064.8), got %.2f", sRemote.EstimatedGapCostUsd)
	}
}

func TestWorkBuddyColdStartHybridAccountExcludesAncientLongLivedPacks(t *testing.T) {
	dir := t.TempDir()
	plug := New()
	plug.calibrator = usage.NewQuotaCalibrator(dir)
	plug.ledger = usage.NewCreditsLedger(dir)

	nowMs := int64(1_797_300_000_000)
	planResetAt := nowMs + 16*24*3600*1000
	nextExpiryAt := nowMs + 16*3600*1000

	// 冷启动场景：账号既有 352.3 近期签到消耗，又有 4000 历史长效活动包已耗尽残留
	accHybrid := makeTestWBAccount("wbH", "hybrid@wb.test", planResetAt, nextExpiryAt, 3147.7, 352.3, 4000, 4000)
	events := makeTestWBEvents("hybrid@wb.test", nowMs-2*3600*1000, 20, 4.06)
	sum := plug.BuildAccountUsageSummary(context.Background(), accHybrid, events, plug.PricingRates(), "standard", nowMs)
	if sum.CreditsUsed == nil || math.Abs(*sum.CreditsUsed-352.3) > 0.01 {
		t.Fatalf("expected cold-start recent credits 352.3 (excluding ancient 4000), got %v", sum.CreditsUsed)
	}
	if sum.UsdPer100Credits == nil || *sum.UsdPer100Credits < 0.8 || *sum.UsdPer100Credits > 1.4 {
		t.Fatalf("expected unpolluted ~$1.15/100cr rate, got %v", sum.UsdPer100Credits)
	}
}
