package telemetry

import (
	"context"
	"maps"
	"math"
	"slices"
	"sync"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/usage"
	"motehalo/backend/internal/feature/antigravity/convdb"
	"motehalo/backend/internal/feature/antigravity/proto"
)

type agProjWatermark struct {
	indexEpoch  uint64
	accountKey  string
	anchorAt    int64
	quota       string
	pricingMode string
	budgetMode  string
	floorClamp  int
	crossReset  bool
}

type agProjCacheEntry struct {
	wm         agProjWatermark
	checkedAt  int64
	validUntil int64
}

// LiveIndex 只保留投影实际读取的分桶，释放全平台排序副本。
type LiveIndex struct {
	Revision     uint64
	manual       map[string]string
	fallback     string
	timeline     []agTimelineCheck
	byAccount    map[string][]spi.UsageEvent
	unattributed []spi.UsageEvent
}

func (idx *LiveIndex) AccountEvents(key string) []spi.UsageEvent {
	if idx == nil {
		return nil
	}
	return idx.byAccount[key]
}

type liveQuotaCache struct {
	mu        sync.Mutex
	index     *LiveIndex
	rates     []spi.PricingRate
	matcher   *usage.RateMatcher
	epoch     uint64
	projMarks map[string]agProjCacheEntry
}

func (c *LiveIndex) sameAttribution(a agAttribution) bool {
	if c.fallback != a.fallback || !maps.Equal(c.manual, a.manual) {
		return false
	}
	for _, row := range c.timeline {
		if a.atTimeForScope(row.timestamp, row.scope) != row.key {
			return false
		}
	}
	return true
}

func (c *liveQuotaCache) invalidateProjections() {
	c.epoch++
	clear(c.projMarks)
}

func (e *Engine) InvalidateCalibration() {
	e.liveCache.mu.Lock()
	e.liveCache.invalidateProjections()
	e.liveCache.mu.Unlock()
}

func (e *Engine) LiveIndexRef() *LiveIndex {
	e.liveCache.mu.Lock()
	defer e.liveCache.mu.Unlock()
	return e.liveCache.index
}

func (e *Engine) getLiveQuotaIndex(ctx context.Context) (*LiveIndex, *usage.RateMatcher, uint64) {
	s := e.Scanner
	s.Refresh(ctx, false, false, e.boundInstanceScanDirs(ctx))
	c := &e.liveCache
	c.mu.Lock()
	defer c.mu.Unlock()
	a := e.attribution(ctx)
	same := c.index != nil && c.index.sameAttribution(a)
	var curRev uint64
	if c.index != nil {
		curRev = c.index.Revision
	}
	revision, events, rebuild := s.SnapshotIfChanged(curRev, !same)
	if rebuild {
		checks := a.apply(events, true)
		idx := usage.BuildEventIndex(events)
		c.index = &LiveIndex{
			Revision: revision, manual: a.manual, fallback: a.fallback, timeline: checks,
			byAccount: idx.ByAccountDESC, unattributed: idx.UnattributedDESC,
		}
		c.invalidateProjections()
	}
	rates := e.PricingRates()
	if c.matcher == nil || !slices.Equal(c.rates, rates) {
		c.rates = rates
		c.matcher = usage.NewRateMatcher(rates)
		c.invalidateProjections()
	}
	return c.index, c.matcher, c.epoch
}

func (e *Engine) shouldSkipLiveProjection(accID string, wm agProjWatermark, nowMs int64) bool {
	e.liveCache.mu.Lock()
	defer e.liveCache.mu.Unlock()
	ent, ok := e.liveCache.projMarks[accID]
	if !ok || ent.wm != wm {
		return false
	}
	return nowMs >= ent.checkedAt && (ent.validUntil == 0 || nowMs < ent.validUntil)
}

func (e *Engine) recordLiveProjection(accID string, wm agProjWatermark, nowMs, validUntil int64) {
	e.liveCache.mu.Lock()
	defer e.liveCache.mu.Unlock()
	if wm.indexEpoch != e.liveCache.epoch || e.liveCache.projMarks[accID].checkedAt > nowMs {
		return
	}
	if e.liveCache.projMarks == nil {
		e.liveCache.projMarks = make(map[string]agProjCacheEntry, 16)
	}
	e.liveCache.projMarks[accID] = agProjCacheEntry{wm: wm, checkedAt: nowMs, validUntil: validUntil}
}

func measurePoolWindowDESC(descEvents []spi.UsageEvent, pool string, startMs, endMs int64, matcher *usage.RateMatcher, mode string) (float64, int64, int, int) {
	return usage.SumEventsWindowDESCByBillingTime(
		descEvents,
		func(ev spi.UsageEvent) bool { return proto.EventPoolKey(ev.Model) == pool },
		convdb.ResolvePricingKey,
		startMs,
		endMs,
		matcher,
		mode,
	)
}

func countInflightAt(events []spi.UsageEvent, pool string, anchorMs int64) int {
	if anchorMs <= 0 {
		return 0
	}
	count := 0
	for _, ev := range events {
		if ev.TimestampMs <= 0 || ev.TimestampMs > anchorMs || proto.EventPoolKey(ev.Model) != pool {
			continue
		}
		if ev.DurationMs != nil && *ev.DurationMs > 0 && ev.TimestampMs+int64(math.Ceil(*ev.DurationMs)) >= anchorMs {
			count++
		}
	}
	return count
}
