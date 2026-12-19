package usage

import (
	"math"
	"sort"
	"strings"

	"motehalo/backend/internal/ai/spi"
)

// EventSignature 是 O(1) 事件切片指纹，用于检测底层缓存切片是否变更（零拷贝、兼容测试直接注入）。
type EventSignature struct {
	Count   int
	HeadID  string
	HeadTs  int64
	TailID  string
	TailTs  int64
	MidID   string
	MidTs   int64
}

// ComputeEventsSignature 在 O(1) 时间内计算事件切片指纹。
func ComputeEventsSignature(events []spi.UsageEvent) EventSignature {
	n := len(events)
	if n == 0 {
		return EventSignature{}
	}
	mid := n / 2
	return EventSignature{
		Count: n, HeadID: events[0].ID, HeadTs: events[0].TimestampMs,
		MidID: events[mid].ID, MidTs: events[mid].TimestampMs,
		TailID: events[n-1].ID, TailTs: events[n-1].TimestampMs,
	}
}

func isEventsSortedDESC(events []spi.UsageEvent) bool {
	for i := 1; i < len(events); i++ {
		if prev, cur := events[i-1], events[i]; prev.TimestampMs < cur.TimestampMs || (prev.TimestampMs == cur.TimestampMs && prev.ID < cur.ID) {
			return false
		}
	}
	return true
}

// EnsureSortedDESC 保证切片按 (TimestampMs DESC, ID DESC) 严格降序；若已有序则零分配直接返回。
func EnsureSortedDESC(events []spi.UsageEvent) []spi.UsageEvent {
	if len(events) <= 1 || isEventsSortedDESC(events) {
		return events
	}
	cp := append([]spi.UsageEvent(nil), events...)
	sort.Slice(cp, func(i, j int) bool {
		if cp[i].TimestampMs != cp[j].TimestampMs {
			return cp[i].TimestampMs > cp[j].TimestampMs
		}
		return cp[i].ID > cp[j].ID
	})
	return cp
}

// EventIndex 是只读不可变的按账号分桶倒序事件索引，支持 O(log E + K) 二分时间窗查询。
type EventIndex struct {
	Sig              EventSignature
	AllDESC          []spi.UsageEvent
	ByAccountDESC    map[string][]spi.UsageEvent
	UnattributedDESC []spi.UsageEvent
	LatestByAccMs    map[string]int64
	MaxTimestampMs   int64
}

// BuildEventIndex 单趟构建按账号分桶的严格降序索引。
func BuildEventIndex(events []spi.UsageEvent) *EventIndex {
	desc := EnsureSortedDESC(events)
	idx := &EventIndex{
		Sig: ComputeEventsSignature(desc), AllDESC: desc,
		ByAccountDESC: make(map[string][]spi.UsageEvent, 8), LatestByAccMs: make(map[string]int64, 8),
	}
	if len(desc) > 0 {
		idx.MaxTimestampMs = desc[0].TimestampMs
	}
	for _, ev := range desc {
		ek := strings.ToLower(strings.TrimSpace(ev.AccountEmail))
		if ek == "" {
			idx.UnattributedDESC = append(idx.UnattributedDESC, ev)
			continue
		}
		idx.ByAccountDESC[ek] = append(idx.ByAccountDESC[ek], ev)
		if ev.TimestampMs > idx.LatestByAccMs[ek] {
			idx.LatestByAccMs[ek] = ev.TimestampMs
		}
	}
	return idx
}

// EstimateEventCostWithMatcher 使用预构建的 RateMatcher 计算单条事件估算费用（O(1) 缓存命中，无线性扫描）。
func EstimateEventCostWithMatcher(ev spi.UsageEvent, modelKeyOverride string, matcher *RateMatcher, pricingMode string) (float64, bool) {
	if ev.CostUsd != nil && !math.IsNaN(*ev.CostUsd) && !math.IsInf(*ev.CostUsd, 0) && *ev.CostUsd > 0 {
		return *ev.CostUsd, true
	}
	if matcher == nil {
		return 0, false
	}
	rate, ok := matcher.Resolve(ev, modelKeyOverride, pricingMode)
	if !ok {
		return 0, false
	}
	cost := (float64(ev.InputTokens)*rate.Input + float64(ev.CacheReadTokens)*rate.Cache + float64(ev.OutputTokens)*rate.Output) / 1e6
	if math.IsNaN(cost) || math.IsInf(cost, 0) || cost < 0 {
		return 0, false
	}
	return cost, true
}

const billingDurationCapMs = 10 * 60 * 1000

// EventBillingTimestampMs 返回事件完成扣费时刻（TimestampMs + DurationMs），缺失或异常耗时回退 TimestampMs。
func EventBillingTimestampMs(ev spi.UsageEvent) int64 {
	if ev.TimestampMs <= 0 {
		return 0
	}
	if ev.DurationMs != nil && !math.IsNaN(*ev.DurationMs) && !math.IsInf(*ev.DurationMs, 0) && *ev.DurationMs > 0 {
		if dur := int64(math.Round(*ev.DurationMs)); dur > 0 && dur <= billingDurationCapMs {
			return ev.TimestampMs + dur
		}
	}
	return ev.TimestampMs
}

// SumEventsWindowDESC 对按 TimestampMs DESC 排序的切片执行 O(log E + K) 时间窗统计 (afterMs, endMs]。
func SumEventsWindowDESC(descEvents []spi.UsageEvent, matchFn func(spi.UsageEvent) bool, keyFn func(spi.UsageEvent) string, afterMs, endMs int64, matcher *RateMatcher, pricingMode string) (float64, int64, int, int) {
	return sumEventsWindowDESCCore(descEvents, matchFn, keyFn, nil, 0, afterMs, endMs, matcher, pricingMode)
}

// SumEventsWindowDESCByBillingTime 按完成扣费时刻统计时间窗（适用于 TimestampMs 为开始时刻的平台）。
func SumEventsWindowDESCByBillingTime(descEvents []spi.UsageEvent, matchFn func(spi.UsageEvent) bool, keyFn func(spi.UsageEvent) string, afterMs, endMs int64, matcher *RateMatcher, pricingMode string) (float64, int64, int, int) {
	return sumEventsWindowDESCCore(descEvents, matchFn, keyFn, EventBillingTimestampMs, billingDurationCapMs, afterMs, endMs, matcher, pricingMode)
}

func sumEventsWindowDESCCore(descEvents []spi.UsageEvent, matchFn func(spi.UsageEvent) bool, keyFn func(spi.UsageEvent) string, timeFn func(spi.UsageEvent) int64, lookbackMs, afterMs, endMs int64, matcher *RateMatcher, pricingMode string) (cost float64, tokens int64, reqs, unpriced int) {
	if len(descEvents) == 0 {
		return 0, 0, 0, 0
	}
	startIdx := 0
	if endMs > 0 {
		startIdx = sort.Search(len(descEvents), func(i int) bool { return descEvents[i].TimestampMs <= endMs })
	}
	stopFloor := afterMs - lookbackMs
	for i := startIdx; i < len(descEvents); i++ {
		ev := descEvents[i]
		if ev.TimestampMs <= stopFloor {
			break
		}
		ts := ev.TimestampMs
		if timeFn != nil {
			ts = timeFn(ev)
		}
		if ts <= afterMs || (endMs > 0 && ts > endMs) || (matchFn != nil && !matchFn(ev)) {
			continue
		}
		tok := ev.InputTokens + ev.CacheReadTokens + ev.OutputTokens
		if tok <= 0 {
			continue
		}
		if ev.CostUsd != nil && *ev.CostUsd > 0 {
			cost += *ev.CostUsd
		} else {
			override := ""
			if keyFn != nil {
				override = keyFn(ev)
			}
			if c, ok := EstimateEventCostWithMatcher(ev, override, matcher, pricingMode); ok && c > 0 {
				cost += c
			} else if ev.Status != "error" {
				unpriced++
			}
		}
		tokens += tok
		reqs++
	}
	return cost, tokens, reqs, unpriced
}

// ResolveCrossResetWindowDESC 在旧 ResetAt 已过期后推算当前生效周期起算游标与下次重置时间。
func ResolveCrossResetWindowDESC(descEvents []spi.UsageEvent, matchFn func(spi.UsageEvent) bool, resetAtMs, winMs, nowMs int64, isWeekly bool) (int64, int64) {
	return resolveCrossResetWindowDESCCore(descEvents, matchFn, nil, 0, resetAtMs, winMs, nowMs, isWeekly)
}

// ResolveCrossResetWindowDESCByBillingTime 按事件完成扣费时刻推算跨重置后的活跃周期起算游标。
func ResolveCrossResetWindowDESCByBillingTime(descEvents []spi.UsageEvent, matchFn func(spi.UsageEvent) bool, resetAtMs, winMs, nowMs int64, isWeekly bool) (int64, int64) {
	return resolveCrossResetWindowDESCCore(descEvents, matchFn, EventBillingTimestampMs, billingDurationCapMs, resetAtMs, winMs, nowMs, isWeekly)
}

func resolveCrossResetWindowDESCCore(descEvents []spi.UsageEvent, matchFn func(spi.UsageEvent) bool, timeFn func(spi.UsageEvent) int64, lookbackMs, resetAtMs, winMs, nowMs int64, isWeekly bool) (int64, int64) {
	if resetAtMs <= 0 || winMs <= 0 || nowMs < resetAtMs {
		return resetAtMs, 0
	}
	if isWeekly {
		steps := (nowMs-resetAtMs)/winMs + 1
		nextReset := resetAtMs + steps*winMs
		return nextReset - winMs, nextReset
	}
	startIdx := sort.Search(len(descEvents), func(i int) bool { return descEvents[i].TimestampMs <= nowMs })
	endIdx := sort.Search(len(descEvents), func(i int) bool { return descEvents[i].TimestampMs <= resetAtMs-lookbackMs })
	var curStart, curEnd int64
	for i := endIdx - 1; i >= startIdx; i-- {
		ev := descEvents[i]
		ts := ev.TimestampMs
		if timeFn != nil {
			ts = timeFn(ev)
		}
		if ts <= resetAtMs || ts > nowMs || (matchFn != nil && !matchFn(ev)) || ev.InputTokens+ev.CacheReadTokens+ev.OutputTokens <= 0 {
			continue
		}
		if curEnd == 0 || ts >= curEnd {
			curStart, curEnd = ts, ts+winMs
		}
	}
	if curEnd > nowMs && curStart > 0 {
		return curStart - 1, curEnd
	}
	return nowMs, 0
}

// HasUnattributedEventsWindowDESC 对严格降序的未归属事件切片执行 O(log U + K) 二分查找。
func HasUnattributedEventsWindowDESC(unattrDESC []spi.UsageEvent, matchPoolFn func(spi.UsageEvent) bool, afterMs, endMs int64) bool {
	if len(unattrDESC) == 0 {
		return false
	}
	startIdx := 0
	if endMs > 0 {
		startIdx = sort.Search(len(unattrDESC), func(i int) bool { return unattrDESC[i].TimestampMs <= endMs })
	}
	for i := startIdx; i < len(unattrDESC); i++ {
		ev := unattrDESC[i]
		if ev.TimestampMs <= afterMs {
			break
		}
		if (matchPoolFn == nil || matchPoolFn(ev)) && ev.InputTokens+ev.CacheReadTokens+ev.OutputTokens > 0 {
			return true
		}
	}
	return false
}
