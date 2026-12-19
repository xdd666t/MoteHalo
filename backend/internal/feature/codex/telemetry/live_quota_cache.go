package telemetry

import (
	"context"
	"fmt"
	"hash/fnv"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/usage"
	"motehalo/backend/internal/feature/codex/proto"
)

type projWatermark struct {
	indexEpoch  uint64
	evSig       usage.EventSignature
	accountKey  string
	anchorAt    int64
	quotaHash   uint64
	pricingMode string
	budgetMode  string
	floorClamp  int
	crossReset  bool
}

type projCacheEntry struct {
	wm          projWatermark
	nextResetAt int64
}

type liveQuotaCache struct {
	mu           sync.Mutex
	epoch        atomic.Uint64
	lastRawSig   usage.EventSignature
	lastBuiltAt  time.Time
	index        *usage.EventIndex
	rates        []spi.PricingRate
	matcher      *usage.RateMatcher
	projMarks    map[string]projCacheEntry
}

func hashCodexBytes(b []byte) uint64 {
	h := fnv.New64a()
	_, _ = h.Write(b)
	return h.Sum64()
}

func (e *Engine) getLiveQuotaIndex(ctx context.Context, pricingMode string) (*usage.EventIndex, *usage.RateMatcher, error) {
	res, err := e.ScanOrFetchEvents(ctx, spi.UsageScanReq{PricingMode: pricingMode})
	if err != nil {
		return nil, nil, err
	}
	sig := usage.ComputeEventsSignature(res.Events)
	e.liveCache.mu.Lock()
	if e.liveCache.index != nil && e.liveCache.lastRawSig == sig && time.Since(e.liveCache.lastBuiltAt) < 10*time.Second {
		idx, m := e.liveCache.index, e.liveCache.matcher
		e.liveCache.mu.Unlock()
		return idx, m, nil
	}
	e.liveCache.mu.Unlock()

	idx := usage.BuildEventIndex(res.Events)
	rates := usage.MergePricingRates(e.PricingRates(), usage.DefaultStandardLLMRates())
	e.liveCache.mu.Lock()
	matcher := e.liveCache.matcher
	if matcher == nil || !slices.Equal(e.liveCache.rates, rates) {
		matcher = usage.NewRateMatcher(rates)
		e.liveCache.matcher = matcher
		e.liveCache.rates = rates
		e.liveCache.epoch.Add(1)
	}
	e.liveCache.lastRawSig = sig
	e.liveCache.lastBuiltAt = time.Now()
	e.liveCache.index = idx
	e.liveCache.mu.Unlock()
	return idx, matcher, nil
}

func (e *Engine) shouldSkipLiveProjection(accID string, wm projWatermark, nowMs int64) bool {
	e.liveCache.mu.Lock()
	defer e.liveCache.mu.Unlock()
	ent, ok := e.liveCache.projMarks[accID]
	if !ok || ent.wm != wm {
		return false
	}
	return ent.nextResetAt == 0 || nowMs < ent.nextResetAt
}

func (e *Engine) recordLiveProjection(accID string, wm projWatermark, nextResetAt int64) {
	e.liveCache.mu.Lock()
	if e.liveCache.projMarks == nil {
		e.liveCache.projMarks = make(map[string]projCacheEntry, 16)
	}
	e.liveCache.projMarks[accID] = projCacheEntry{wm: wm, nextResetAt: nextResetAt}
	e.liveCache.mu.Unlock()
}

func normalizeCodexAccountKey(key string) string {
	return strings.ToLower(strings.TrimSpace(key))
}

func (e *Engine) updateSmartRefreshDrift(q, prevQ *proto.Quota) {
	if prevQ == nil || (!prevQ.HourlyPresent && !prevQ.WeeklyPresent) {
		return
	}
	prevH := proto.RemoteAnchorPct(prevQ.HourlyPercentage, prevQ.HourlyRemotePercentage, prevQ.HourlyLive)
	prevW := proto.RemoteAnchorPct(prevQ.WeeklyPercentage, prevQ.WeeklyRemotePercentage, prevQ.WeeklyLive)
	changedRemote := (q.HourlyPresent && prevQ.HourlyPresent && prevH != q.HourlyPercentage) ||
		(q.WeeklyPresent && prevQ.WeeklyPresent && prevW != q.WeeklyPercentage)
	e.smartMu.Lock()
	if changedRemote {
		e.smartStatus.DriftMultiplier = 1.0
	} else {
		switch {
		case e.smartStatus.DriftMultiplier < 1.4:
			e.smartStatus.DriftMultiplier = 1.5
		case e.smartStatus.DriftMultiplier < 1.9:
			e.smartStatus.DriftMultiplier = 2.0
		default:
			e.smartStatus.DriftMultiplier = 3.0
		}
	}
	e.smartMu.Unlock()
}

func (e *Engine) EvaluateSmartRefresh(ctx context.Context, acc spi.StoredAccount, nowMs int64) (bool, string) {
	pl := proto.DecodePayload(acc)
	q := proto.DecodeQuota(acc)
	cfg := e.deps.LoadSettings(ctx).SmartRefresh
	if !cfg.Enabled || pl.AuthMode == "apikey" || q == nil {
		return false, ""
	}
	e.smartMu.Lock()
	defer e.smartMu.Unlock()

	kept := e.pruneSmartHistoryLocked(nowMs)
	st := e.updateSmartStatusSnapshotLocked(acc, pl, q, cfg, len(kept), nowMs)
	if len(kept) >= cfg.MaxHourlyRefreshes {
		st.LastSkipReason = "hourly_cap"
		return false, ""
	}
	cooldownSec := max(proto.MinCodexSmartRefreshCooldownSec, cfg.MinCooldownSeconds)
	effectiveCooldownSec := max(cooldownSec, int(float64(cooldownSec)*st.DriftMultiplier))
	if st.LastTriggeredAtMs > 0 && nowMs-st.LastTriggeredAtMs < int64(effectiveCooldownSec)*1000 {
		st.CooldownRemainingS = int((int64(effectiveCooldownSec)*1000 - (nowMs - st.LastTriggeredAtMs)) / 1000)
		st.LastSkipReason = "cooldown"
		return false, ""
	}
	st.CooldownRemainingS = 0
	return e.triggerSmartRefreshIfDueLocked(q, cfg, st, nowMs)
}

func (e *Engine) pruneSmartHistoryLocked(nowMs int64) []int64 {
	cutoff := nowMs - 3600*1000
	kept := e.smartHistory[:0]
	for _, ts := range e.smartHistory {
		if ts > cutoff {
			kept = append(kept, ts)
		}
	}
	e.smartHistory = kept
	return kept
}

func (e *Engine) updateSmartStatusSnapshotLocked(acc spi.StoredAccount, pl proto.Payload, q *proto.Quota, cfg proto.CodexSmartRefreshSettings, used int, nowMs int64) *spi.SmartRefreshStatus {
	st := &e.smartStatus
	st.Enabled, st.Profile = true, "custom"
	st.ActiveAccountID, st.ActiveEmail, st.Tier, st.ActivePool = acc.ID, acc.Identity, spi.NonEmptyOr(pl.PlanType, "FREE"), "codex"
	st.Threshold5hPct, st.ThresholdWeeklyPct = cfg.Drop5hPct, cfg.DropWeeklyPct
	st.HourlyRefreshesUsed, st.HourlyRefreshesMax, st.LastCheckAtMs = used, cfg.MaxHourlyRefreshes, nowMs
	if st.DriftMultiplier <= 0 {
		st.DriftMultiplier = 1.0
	}
	st.EstDrop5hPct, st.EstDropWeeklyPct, st.Budget5hUsd, st.BudgetWeeklyUsd, st.DeltaCostUsd, st.DeltaRequests = 0, 0, 0, 0, 0, 0
	if q.HourlyLive != nil {
		st.EstDrop5hPct, st.Budget5hUsd, st.DeltaCostUsd, st.DeltaRequests = q.HourlyLive.EstimatedDropPct, q.HourlyLive.BudgetUsd, q.HourlyLive.DeltaCostUsd, q.HourlyLive.DeltaRequests
	}
	if q.WeeklyLive != nil {
		st.EstDropWeeklyPct, st.BudgetWeeklyUsd = q.WeeklyLive.EstimatedDropPct, q.WeeklyLive.BudgetUsd
	}
	return st
}

func (e *Engine) triggerSmartRefreshIfDueLocked(q *proto.Quota, cfg proto.CodexSmartRefreshSettings, st *spi.SmartRefreshStatus, nowMs int64) (bool, string) {
	if q.HourlyPresent && q.HourlyLive != nil && q.HourlyLive.Projected && q.HourlyLive.EstimatedDropPct >= cfg.Drop5hPct {
		reason := fmt.Sprintf("Codex 5h 估算消耗 %.1f%% (>= %.1f%%)", q.HourlyLive.EstimatedDropPct, cfg.Drop5hPct)
		st.LastTriggeredAtMs, st.LastTriggerReason, st.LastSkipReason = nowMs, reason, ""
		e.smartHistory = append(e.smartHistory, nowMs)
		return true, reason
	}
	if q.WeeklyPresent && q.WeeklyLive != nil && q.WeeklyLive.Projected && q.WeeklyLive.EstimatedDropPct >= cfg.DropWeeklyPct {
		reason := fmt.Sprintf("Codex 周额度估算消耗 %.1f%% (>= %.1f%%)", q.WeeklyLive.EstimatedDropPct, cfg.DropWeeklyPct)
		st.LastTriggeredAtMs, st.LastTriggerReason, st.LastSkipReason = nowMs, reason, ""
		e.smartHistory = append(e.smartHistory, nowMs)
		return true, reason
	}
	return false, ""
}

func (e *Engine) SmartRefreshTelemetry() *spi.SmartRefreshStatus {
	e.smartMu.Lock()
	cp := e.smartStatus
	e.smartMu.Unlock()
	if !cp.Enabled && cp.LastCheckAtMs == 0 {
		return nil
	}
	return &cp
}
