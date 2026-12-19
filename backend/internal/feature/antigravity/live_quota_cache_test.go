package antigravity

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"motehalo/backend/internal/ai/runtime"
	"motehalo/backend/internal/ai/spi"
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
