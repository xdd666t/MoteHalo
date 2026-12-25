package antigravity

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"motehalo/backend/internal/ai/runtime"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/usage"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/feature/antigravity/convdb"
)

func projectionAccount(id string, now int64) spi.StoredAccount {
	q, err := json.Marshal(Quota{UpdatedAt: now - 3600000, Buckets: []QuotaBucket{
		{Key: "claude:5h", Period: "5h", Percentage: 81, ResetAt: now + 3600000},
		{Key: "claude:weekly", Period: "weekly", Percentage: 60, ResetAt: now + 3600000},
	}})
	if err != nil {
		panic(err)
	}
	return spi.StoredAccount{ID: id, Identity: id, Quota: q}
}

func TestLiveQuotaAttributionChange(t *testing.T) {
	for _, method := range []string{"manual", "timeline"} {
		t.Run(method, func(t *testing.T) {
			p, rt, _ := newTestAntigravityPlugin(t)
			ctx := context.Background()
			now := time.Now().UnixMilli()
			a := projectionAccount("test@example.org", now)
			p.Scanner.SeedCached(now, []spi.UsageEvent{{ID: "e", ConversationID: "c", TimestampMs: now - 1000, Model: "claude-opus-4-6", InputTokens: 200000, Status: "success"}})
			if _, changed := p.ProjectLiveQuota(ctx, a, now); changed {
				t.Fatal("unassigned event projected")
			}
			if method == "manual" {
				if _, err := rt.Repo.UpsertManualAttributions(ctx, PlatformID, []string{"c"}, a.Identity); err != nil {
					t.Fatal(err)
				}
			} else {
				rt.RecordUsageTimeline(PlatformID, a.Identity, now-2000, 2)
			}
			out, changed := p.ProjectLiveQuota(ctx, a, now)
			if !changed {
				t.Fatal("attribution did not invalidate projection")
			}
			a.Quota = out
			q := decodeQuota(a)
			if q == nil || len(q.Buckets) != 2 {
				t.Fatal("missing quota")
			}
			for _, b := range q.Buckets {
				if b.Live == nil || b.Live.DeltaRequests != 1 {
					t.Fatalf("wrong %s projection: %+v", b.Period, b.Live)
				}
			}
			if _, changed = p.ProjectLiveQuota(ctx, a, now); changed {
				t.Fatal("repeated charge")
			}
			if p.Scanner.CachedSnapshot()[0].AccountEmail != "" {
				t.Fatal("raw event was modified")
			}
		})
	}
}

func TestLiveQuotaReusesIndexAndRefreshesPrices(t *testing.T) {
	p, rt, _ := newTestAntigravityPlugin(t)
	ctx := context.Background()
	now := time.Now().UnixMilli()
	p.Scanner.SeedCached(now, []spi.UsageEvent{{ID: "e", ConversationID: "c", TimestampMs: now - 1000, Model: "claude-opus-4-6", InputTokens: 200000, Status: "success"}})
	a := projectionAccount("test@example.org", now)
	ids := []string{"c"}
	for i := range 775 {
		ids = append(ids, fmt.Sprint(i))
	}
	if _, err := rt.Repo.UpsertManualAttributions(ctx, PlatformID, ids, a.Identity); err != nil {
		t.Fatal(err)
	}
	out, changed := p.ProjectLiveQuota(ctx, a, now)
	if !changed {
		t.Fatal("missing initial charge")
	}
	a.Quota = out
	idx := p.LiveIndexRef()
	var wg sync.WaitGroup
	for i := range 19 {
		wg.Go(func() { p.ProjectLiveQuota(ctx, projectionAccount(fmt.Sprint(i), now), now) })
	}
	wg.Wait()
	if p.LiveIndexRef() != idx {
		t.Error("unchanged attribution rebuilt the index")
	}
	p.Pricing.MutateRates(func(rates []spi.PricingRate) {
		for i, r := range rates {
			if r.Model == "claude-opus-4-6" {
				rates[i].Input = 10
			}
		}
	})
	out, changed = p.ProjectLiveQuota(ctx, a, now)
	if !changed {
		t.Fatal("same-length price change ignored")
	}
	a.Quota = out
	if got := decodeQuota(a).Buckets[0].Live.DeltaCostUsd; got != 2 {
		t.Fatalf("updated cost=%v, want 2", got)
	}
	if p.LiveIndexRef() != idx {
		t.Error("pricing change rebuilt event index")
	}
}

func TestLiveQuotaTimeBoundaries(t *testing.T) {
	p, _, _ := newTestAntigravityPlugin(t)
	now := time.Now().UnixMilli()
	a := projectionAccount("future@example.org", now)
	ctx := context.Background()
	p.Scanner.SeedCached(now, []spi.UsageEvent{{ID: "future", AccountEmail: a.Identity, TimestampMs: now + 1000, Model: "claude-opus-4-6", InputTokens: 200000, Status: "success"}})
	if _, ok := p.ProjectLiveQuota(ctx, a, now); ok {
		t.Fatal("future event charged early")
	}
	idx := p.LiveIndexRef()
	out, ok := p.ProjectLiveQuota(ctx, a, now+1000)
	if !ok {
		t.Fatal("missed event at time boundary")
	}
	a.Quota = out
	if _, ok = p.ProjectLiveQuota(ctx, a, now+3599999); ok {
		t.Fatal("reset before deadline")
	}
	out, ok = p.ProjectLiveQuota(ctx, a, now+3600000)
	if !ok {
		t.Fatal("missed reset")
	}
	a.Quota = out
	if b := decodeQuota(a).Buckets[0]; b.Live == nil || !b.Live.AnchorFromReset || b.Live.DeltaRequests != 0 {
		t.Fatalf("after reset: %+v", b)
	}
	if p.LiveIndexRef() != idx {
		t.Fatal("time-only change rebuilt index")
	}
}

func TestLiveQuotaScannerRevisionAndWAL(t *testing.T) {
	p, _, root := newTestAntigravityPlugin(t)
	ctx := context.Background()
	s := p.Scanner
	now := time.Now().UnixMilli()
	a := projectionAccount("scan@example.org", now)
	dir := filepath.Join(root, ".gemini", "antigravity", "conversations")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "one.db")
	for _, name := range []string{path, path + "-wal"} {
		if err := os.WriteFile(name, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	key := strings.ToLower(filepath.ToSlash(path))
	ev := spi.UsageEvent{ID: "same", AccountEmail: a.Identity, TimestampMs: now - 1000, Model: "claude-opus-4-6", InputTokens: 200000, Status: "success"}
	publish := func() {
		s.SetFileCacheEntry(key, convdb.FileEntry{Stamp: convdb.FileStamp(path) + "|" + convdb.FileStamp(path+"-wal"), Events: []spi.UsageEvent{ev}})
	}
	publish()
	out, ok := p.ProjectLiveQuota(ctx, a, now)
	if !ok {
		t.Fatal("missing initial projection")
	}
	a.Quota = out
	idx := p.LiveIndexRef()
	events, found := s.ScanWithBoundDirs(ctx, true, false, nil)
	if !found || len(events) != 1 || s.Revision() != idx.Revision {
		t.Fatal("unchanged WAL snapshot was invalidated")
	}
	events[0].InputTokens = 0
	if s.CachedSnapshot()[0].InputTokens != 200000 {
		t.Fatal("mutable consumer shares raw events")
	}
	if err := os.Remove(path + "-wal"); err != nil {
		t.Fatal(err)
	}
	ev.InputTokens = 400000
	publish()
	s.ResetLastPruneAt()
	s.ScanWithBoundDirs(ctx, true, false, nil)
	out, ok = p.ProjectLiveQuota(ctx, a, now)
	if !ok {
		t.Fatal("same ID and timestamp hid new token counts")
	}
	a.Quota = out
	if b := decodeQuota(a).Buckets[0]; b.Live == nil || b.Live.DeltaCostUsd != 2 {
		t.Fatalf("replacement event: %+v", b)
	}
	if idx.AccountEvents(a.Identity)[0].InputTokens != 200000 {
		t.Fatal("published snapshot mutated")
	}
	old := s.Revision()
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	s.ScanWithBoundDirs(canceled, true, true, nil)
	if s.Revision() != old || len(s.CachedSnapshot()) != 1 {
		t.Fatal("cancelled scan replaced snapshot")
	}
}

func BenchmarkLiveQuotaUnchanged19Accounts(b *testing.B) {
	now := time.Now().UnixMilli()
	ctx := context.Background()
	accounts := make([]spi.StoredAccount, 19)
	for i := range accounts {
		accounts[i] = projectionAccount(fmt.Sprintf("user%d@example.org", i), now)
	}
	root := b.TempDir()
	p := New()
	rt, err := runtime.NewRuntimeWithHome(root, foundation.AppPaths{DataDir: root}, nil, nil, nil, nil, p)
	if err != nil {
		b.Fatal(err)
	}
	defer rt.Close()
	for _, a := range accounts {
		if _, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{ID: a.ID, Platform: PlatformID, Identity: a.Identity, Quota: a.Quota}); err != nil {
			b.Fatal(err)
		}
	}
	ids := make([]string, 776)
	for i := range ids {
		ids[i] = fmt.Sprint(i)
	}
	if n, err := rt.Repo.UpsertManualAttributions(ctx, PlatformID, ids, accounts[0].Identity); err != nil || n != len(ids) {
		b.Fatalf("assigned %d sessions: %v", n, err)
	}
	rt.RecordUsageTimeline(PlatformID, accounts[0].Identity, now, 1)
	s := p.Scanner
	events := make([]spi.UsageEvent, 67172)
	for i := range events {
		events[i] = spi.UsageEvent{
			ID: fmt.Sprint(i), ConversationID: fmt.Sprint(i % 958), TimestampMs: now - int64(i)*47400,
			Model: "claude-opus-4-6", InputTokens: 1000, CacheReadTokens: 8000, OutputTokens: 500, Status: "success",
		}
	}
	s.SetArchiveEvents("bench", events)
	for i, a := range accounts {
		if out, ok := p.ProjectLiveQuota(ctx, a, now); ok {
			accounts[i].Quota = out
		}
	}
	idx := p.LiveIndexRef()
	if got := len(idx.AccountEvents(accounts[0].Identity)); got != 67172 {
		b.Fatalf("indexed %d events", got)
	}
	b.ReportAllocs()
	for b.Loop() {
		for _, a := range accounts {
			if _, changed := p.ProjectLiveQuota(ctx, a, now); changed || p.LiveIndexRef() != idx {
				b.Fatal("unchanged data reprojected or reindexed")
			}
		}
	}
}

func TestLiveQuotaExpired5hFollowsOfficialResetEvenWhenWeeklyExhausted(t *testing.T) {
	p, _, _ := newTestAntigravityPlugin(t)
	ctx := context.Background()
	now := time.Now().UnixMilli()
	qBytes, err := json.Marshal(Quota{
		SubscriptionTier: "PRO",
		UpdatedAt:        now - 30*60*1000,
		Buckets: []QuotaBucket{
			{Key: "gemini:5h", Group: "gemini", Period: "5h", Percentage: 0, Exhausted: true, ResetAt: now - 5*60*1000},
			{Key: "gemini:weekly", Group: "gemini", Period: "weekly", Percentage: 0, Exhausted: true, ResetAt: now + 2*24*3600*1000},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	acc := spi.StoredAccount{ID: "wk-blocked", Identity: "wk-blocked@example.org", Quota: qBytes}
	p.Scanner.SeedCached(now, nil)

	out, changed := p.ProjectLiveQuota(ctx, acc, now)
	if !changed {
		t.Fatal("expected expired 5h bucket to reset to official 100% virtual anchor")
	}
	acc.Quota = out
	q := decodeQuota(acc)
	b5h, bWk := q.Buckets[0], q.Buckets[1]
	if b5h.Percentage != 100 || b5h.Exhausted || b5h.Live == nil || !b5h.Live.AnchorFromReset {
		t.Fatalf("expected expired 5h to display official 100%%, got %+v", b5h)
	}
	if bWk.Percentage != 0 || !bWk.Exhausted {
		t.Fatalf("expected active weekly bucket to remain exhausted at 0%%, got %+v", bWk)
	}
	proj := p.ProjectAccount(acc, now)
	if proj.Score != 0 || proj.RemainingPct == nil || *proj.RemainingPct != 0 {
		t.Fatalf("expected weekly-exhausted account to keep score=0 and RemainingPct=0, got %+v", proj)
	}
}

func TestLiveQuotaCLITimelineScopeInvalidation(t *testing.T) {
	p, rt, _ := newTestAntigravityPlugin(t)
	ctx := context.Background()
	now := time.Now().UnixMilli()
	cliA := projectionAccount("cli-a@example.org", now)
	cliB := projectionAccount("cli-b@example.org", now)

	// 桌面时间线归属 desktop，CLI 时间线归属 cli-a
	rt.RecordUsageTimeline(PlatformID, "desktop@example.org", now-10_000, 2)
	rt.RecordUsageTimeline(PlatformID+":cli", cliA.Identity, now-10_000, 2)
	p.Scanner.SeedCached(now, []spi.UsageEvent{{
		ID: "cli-ev-1", ConversationID: "cli-conv-1", TimestampMs: now - 1000,
		Model: "claude-opus-4-6", InputTokens: 200_000, Status: "success", SourceScope: "cli",
	}})

	outA, changedA := p.ProjectLiveQuota(ctx, cliA, now)
	if !changedA {
		t.Fatal("expected CLI event projected onto cli-a")
	}
	cliA.Quota = outA
	idx1 := p.LiveIndexRef()
	// 再次投影不得因 CLI 与桌面时间线不同而反复重建索引
	if _, changedAgain := p.ProjectLiveQuota(ctx, cliA, now); changedAgain || p.LiveIndexRef() != idx1 {
		t.Fatalf("CLI timeline steady state should reuse LiveIndex without thrashing")
	}

	// 仅变更 CLI 时间线指向 cli-b（桌面时间线不变）：必须触发重建并改归属给 cli-b
	rt.RecordUsageTimeline(PlatformID+":cli", cliB.Identity, now-5_000, 2)
	outB, changedB := p.ProjectLiveQuota(ctx, cliB, now)
	if !changedB || p.LiveIndexRef() == idx1 {
		t.Fatalf("expected CLI timeline change to invalidate LiveIndex and project onto cli-b")
	}
	cliB.Quota = outB
	if b := decodeQuota(cliB).Buckets[0]; b.Live == nil || b.Live.DeltaRequests != 1 {
		t.Fatalf("expected cli-b to receive 1 CLI request after CLI timeline switch, got %+v", b.Live)
	}
}

func TestAntigravityReconcileMulti5hWindowAndSummaryPostReset(t *testing.T) {
	p, rt, _ := newTestAntigravityPlugin(t)
	ctx := context.Background()
	gs := rt.Repo.GetGlobalSettings(ctx)
	gs.RefreshStrategy.LocalCalcDebugLog = true
	if gs.PlatformStrategies == nil {
		gs.PlatformStrategies = make(map[string]spi.PlatformQuotaStrategyEntry)
	}
	ent := gs.PlatformStrategies[PlatformID]
	ent.Strategy = gs.RefreshStrategy
	ent.PricingMode = "standard"
	gs.PlatformStrategies[PlatformID] = ent
	if err := rt.Repo.SaveGlobalSettings(ctx, gs); err != nil {
		t.Fatal(err)
	}

	now := time.Now().UnixMilli()
	accEmail := "multi5h@example.org"
	prevAnchorMs := now - 14*3600*1000
	prevResetMs := now - 12*3600*1000
	nextResetMs := now + 4*3600*1000
	cost3 := 3.0
	events := []spi.UsageEvent{
		{ID: "ev-cur", AccountEmail: accEmail, TimestampMs: now - 3600*1000, Model: "gemini-4-hydrogen-high", InputTokens: 100_000, CostUsd: &cost3, Status: "success"},
		{ID: "ev-mid", AccountEmail: accEmail, TimestampMs: now - 8*3600*1000, Model: "gemini-4-hydrogen-high", InputTokens: 100_000, CostUsd: &cost3, Status: "success"},
	}
	p.Scanner.SetArchiveEvents("test-multi5h", events)

	// 1. 验证 Bug #6：跨多轮过期 5h 重置后对账只统计当前周期 1 笔请求
	prevQ, _ := json.Marshal(Quota{
		SubscriptionTier: "PRO", UpdatedAt: prevAnchorMs,
		Buckets: []QuotaBucket{{Key: "gemini:5h", Group: "gemini", Period: "5h", Percentage: 20, ResetAt: prevResetMs}},
	})
	curQ, _ := json.Marshal(Quota{
		SubscriptionTier: "PRO", UpdatedAt: now,
		Buckets: []QuotaBucket{{Key: "gemini:5h", Group: "gemini", Period: "5h", Percentage: 90, ResetAt: nextResetMs}},
	})
	acc := spi.StoredAccount{ID: "acc-m5h", Identity: accEmail, Quota: curQ}
	p.OnQuotaUpdated(ctx, acc, prevQ, prevAnchorMs)

	logBytes, err := os.ReadFile(p.LiveLog.LogPath())
	if err != nil {
		t.Fatalf("read debug log: %v", err)
	}
	found := false
	for _, line := range strings.Split(strings.TrimSpace(string(logBytes)), "\n") {
		var rec usage.LiveQuotaLogRecord
		if json.Unmarshal([]byte(line), &rec) == nil && rec.Event == "reconcile" && rec.Bucket == "gemini:5h" {
			found = true
			if rec.DeltaReqs != 1 {
				t.Fatalf("expected Antigravity multi-5h reconcile to count only 1 current-cycle req, got %d", rec.DeltaReqs)
			}
		}
	}
	if !found {
		t.Fatalf("expected gemini:5h reconcile log entry")
	}

	// 2. 验证 Bug #8a：Summary 在旧 5h 锚点过期（Live==nil）后应跨重置按新周期重算（1.0 - $3/$30 = 0.90），而非从旧 20% 继续倒扣
	staleQ, _ := json.Marshal(Quota{
		SubscriptionTier: "PRO", UpdatedAt: now - 3*3600*1000,
		Buckets: []QuotaBucket{
			{Key: "gemini:5h", Group: "gemini", Period: "5h", Percentage: 20, ResetAt: now - 2*3600*1000},
			{Key: "gemini:weekly", Group: "gemini", Period: "weekly", Percentage: 80, ResetAt: now + 5*24*3600*1000},
		},
	})
	cost10 := 10.0
	sumEvents := []spi.UsageEvent{
		{ID: "ev-new", AccountEmail: accEmail, TimestampMs: now - 3600*1000, Model: "gemini-4-hydrogen-high", InputTokens: 100_000, CostUsd: &cost3, Status: "success"},
		{ID: "ev-old", AccountEmail: accEmail, TimestampMs: now - 4*3600*1000, Model: "gemini-4-hydrogen-high", InputTokens: 100_000, CostUsd: &cost10, Status: "success"},
	}
	sumAcc := spi.StoredAccount{ID: "acc-sum", Identity: accEmail, Quota: staleQ}
	sum := p.BuildAccountUsageSummary(ctx, sumAcc, sumEvents, p.PricingRates(), "standard", now)
	if len(sum.Buckets) == 0 || sum.Buckets[0].BucketKey != "gemini:5h" {
		t.Fatalf("missing gemini:5h bucket in summary: %+v", sum.Buckets)
	}
	b5h := sum.Buckets[0]
	if b5h.RemainingFraction < 0.85 || b5h.RemainingFraction > 0.95 {
		t.Fatalf("expected post-reset summary 5h remaining ~0.90 (1.0 - $3/$30), got %.4f (%+v)", b5h.RemainingFraction, b5h)
	}

	// 3. 验证 Bug #8a：当 b.Live.Projected 为最新投影（如封底至 0.05）且 anchorAt < nowMs 时，Summary 应同步对齐 Live 剩余比例
	liveRem := 0.05
	remotePct := 20
	remoteFrac := 0.20
	liveQ, _ := json.Marshal(Quota{
		SubscriptionTier: "PRO", UpdatedAt: now - 30*60*1000,
		Buckets: []QuotaBucket{{
			Key: "gemini:5h", Group: "gemini", Period: "5h",
			Percentage: 5, RemainingFraction: &liveRem,
			RemotePercentage: &remotePct, RemoteFraction: &remoteFrac,
			ResetAt: now + 3*3600*1000,
			Live:    &spi.LiveQuotaWindowMeta{Projected: true, FloorClamped: true, DeltaCostUsd: 10.0, BudgetUsd: 30.0},
		}},
	})
	liveEvents := []spi.UsageEvent{
		{ID: "ev-live-1", AccountEmail: accEmail, TimestampMs: now - 5*60*1000, Model: "gemini-4-hydrogen-high", InputTokens: 100_000, CostUsd: &cost10, Status: "success"},
	}
	liveSum := p.BuildAccountUsageSummary(ctx, spi.StoredAccount{ID: "acc-live", Identity: accEmail, Quota: liveQ}, liveEvents, p.PricingRates(), "standard", now)
	if len(liveSum.Buckets) == 0 || math.Abs(liveSum.Buckets[0].RemainingFraction-0.05) > 0.001 {
		t.Fatalf("expected summary to sync fresh floor-clamped live remaining 0.05 when anchorAt < nowMs, got %+v", liveSum.Buckets)
	}
}

func TestLiveQuotaIdleRollingPlaceholderReset(t *testing.T) {
	p, _, _ := newTestAntigravityPlugin(t)
	ctx := context.Background()
	fiveH := int64(5 * 3600 * 1000)
	anchorAt := int64(1_800_000_000_000)
	placeholderReset := anchorAt + fiveH - 2_000 // 官方满额未开窗返回的滚动占位：查询时刻 + 5h
	fullFrac := 1.0
	cost60 := 0.60

	makeIdleAcc := func(id, email string, resetAt int64, frac float64) spi.StoredAccount {
		f := frac
		q, err := json.Marshal(Quota{
			SubscriptionTier: "PRO",
			UpdatedAt:        anchorAt,
			Buckets: []QuotaBucket{{
				Key: "gemini:5h", Group: "gemini", Period: "5h", Label: "Gemini · 5h",
				Percentage: int(frac*100 + 0.5), RemainingFraction: &f, ResetAt: resetAt,
			}},
		})
		if err != nil {
			t.Fatal(err)
		}
		return spi.StoredAccount{ID: id, Identity: email, Quota: q}
	}

	// 1. 早上满额刷新后在 4h44m 时首次发起请求：倒计时应从首请求起算 (+5h)，不得停留在早上占位 resetAt。
	firstReqAt := anchorAt + 4*3600*1000 + 44*60*1000
	nowActive := firstReqAt + 60*1000
	midReqAt := anchorAt + 30*60*1000
	cost10 := 10.0
	p.Scanner.SetArchiveEvents("idle-rolling-fixture", []spi.UsageEvent{
		{
			ID: "ev-start", AccountEmail: "started@example.org", TimestampMs: firstReqAt,
			Model: "gemini-4-helium-high", InputTokens: 100_000, CostUsd: &cost60, Status: "success",
		},
		{
			ID: "ev-mid", AccountEmail: "mid@example.org", TimestampMs: midReqAt,
			Model: "gemini-4-helium-high", InputTokens: 100_000, CostUsd: &cost10, Status: "success",
		},
		{
			ID: "ev-wk", AccountEmail: "wk@example.org", TimestampMs: firstReqAt,
			Model: "gemini-4-helium-high", InputTokens: 100_000, CostUsd: &cost10, Status: "success",
		},
	})
	accStarted := makeIdleAcc("ag-started", "started@example.org", placeholderReset, fullFrac)
	outStarted, changed := p.ProjectLiveQuota(ctx, accStarted, nowActive)
	if !changed {
		t.Fatal("expected idle rolling bucket with first local event to project")
	}
	accStarted.Quota = outStarted
	bStarted := decodeQuota(accStarted).Buckets[0]
	wantReset := firstReqAt + fiveH
	if bStarted.Live == nil || bStarted.Live.EstimatedResetAtMs != wantReset || bStarted.Live.ResetUnstarted || bStarted.Live.AnchorFromReset {
		t.Fatalf("expected EstimatedResetAtMs=%d with ResetUnstarted=false AnchorFromReset=false, got %+v", wantReset, bStarted.Live)
	}
	if proj := p.ProjectAccount(accStarted, nowActive); proj.ResetAtMs != wantReset {
		t.Fatalf("expected ProjectAccount ResetAtMs=%d, got %d", wantReset, proj.ResetAtMs)
	}

	// 2. 早上满额刷新后仍零消耗：标记 ResetUnstarted，投影不再展示虚假的即将重置倒计时。
	accIdle := makeIdleAcc("ag-idle", "idle@example.org", placeholderReset, fullFrac)
	outIdle, changed := p.ProjectLiveQuota(ctx, accIdle, nowActive)
	if !changed {
		t.Fatal("expected untouched idle rolling bucket to mark ResetUnstarted")
	}
	accIdle.Quota = outIdle
	bIdle := decodeQuota(accIdle).Buckets[0]
	if bIdle.Percentage != 100 || bIdle.Live == nil || !bIdle.Live.ResetUnstarted || bIdle.Live.EstimatedResetAtMs != 0 {
		t.Fatalf("expected 100%% with ResetUnstarted=true and no estimated reset, got %+v", bIdle)
	}
	if proj := p.ProjectAccount(accIdle, nowActive); proj.ResetAtMs != 0 || proj.ResetHint != "" {
		t.Fatalf("expected idle unstarted bucket to clear ResetAtMs/ResetHint, got %d / %q", proj.ResetAtMs, proj.ResetHint)
	}

	// 3. 越过虚假占位 resetAt 但真实 5h 窗口尚未到期时，不得提前回满 100%；真实到期后应恢复 100% + ResetUnstarted。
	accMid := makeIdleAcc("ag-mid", "mid@example.org", placeholderReset, fullFrac)
	outMid, changed := p.ProjectLiveQuota(ctx, accMid, placeholderReset+10*60*1000)
	if !changed {
		t.Fatal("expected active window spanning past placeholder reset to keep projected spend")
	}
	accMid.Quota = outMid
	bMid := decodeQuota(accMid).Buckets[0]
	if bMid.Percentage >= 100 || bMid.Live == nil || bMid.Live.EstimatedResetAtMs != midReqAt+fiveH {
		t.Fatalf("expected bucket still active until %d (<100%%), got pct=%d live=%+v", midReqAt+fiveH, bMid.Percentage, bMid.Live)
	}
	outMidDone, changed := p.ProjectLiveQuota(ctx, accMid, midReqAt+fiveH+60*1000)
	if !changed {
		t.Fatal("expected bucket to reset once real 5h window elapsed")
	}
	accMid.Quota = outMidDone
	bMidDone := decodeQuota(accMid).Buckets[0]
	if bMidDone.Percentage != 100 || bMidDone.Live == nil || !bMidDone.Live.ResetUnstarted || bMidDone.Live.EstimatedResetAtMs != 0 {
		t.Fatalf("expected post-real-reset 100%% + ResetUnstarted, got pct=%d live=%+v", bMidDone.Percentage, bMidDone.Live)
	}

	// 4. 满额 weekly 滚动占位（查询时刻 + 7d）同样从首笔消费起算 7 天窗口。
	sevenD := int64(7 * 24 * 3600 * 1000)
	wkFrac := 1.0
	wkQ, _ := json.Marshal(Quota{
		SubscriptionTier: "PRO", UpdatedAt: anchorAt,
		Buckets: []QuotaBucket{{
			Key: "gemini:weekly", Group: "gemini", Period: "weekly", Label: "Gemini · Weekly",
			Percentage: 100, RemainingFraction: &wkFrac, ResetAt: anchorAt + sevenD - 27_000,
		}},
	})
	accWk := spi.StoredAccount{ID: "ag-wk", Identity: "wk@example.org", Quota: wkQ}
	outWk, changed := p.ProjectLiveQuota(ctx, accWk, nowActive)
	if !changed {
		t.Fatal("expected idle rolling weekly bucket with first local event to project")
	}
	accWk.Quota = outWk
	if bWk := decodeQuota(accWk).Buckets[0]; bWk.Live == nil || bWk.Live.EstimatedResetAtMs != firstReqAt+sevenD {
		t.Fatalf("expected weekly EstimatedResetAtMs=%d, got %+v", firstReqAt+sevenD, bWk.Live)
	}

	// 5. 远端已开始扣费 (<1.0) 或满额但 resetAt 远早于 anchorAt+5h 时，不得误判为滚动占位。
	accStartedRemote := makeIdleAcc("ag-rem", "rem@example.org", anchorAt+fiveH-60_000, 0.99)
	if _, changed := p.ProjectLiveQuota(ctx, accStartedRemote, nowActive); changed {
		t.Fatal("expected started remote bucket (<1.0) not treated as idle rolling placeholder")
	}
	accEarlyReset := makeIdleAcc("ag-early", "early@example.org", anchorAt+3*3600*1000, fullFrac)
	if _, changed := p.ProjectLiveQuota(ctx, accEarlyReset, anchorAt+2*3600*1000); changed {
		t.Fatal("expected full bucket with earlier committed resetAt not treated as idle rolling placeholder")
	}
}
