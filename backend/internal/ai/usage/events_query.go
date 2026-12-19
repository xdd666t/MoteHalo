package usage

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/usage/analytics"
)

// GetEvents 分页查询带缓存异常标注的请求事件明细。
func (e *Engine) GetEvents(ctx context.Context, q spi.UsageEventsQuery) (spi.UsageEventsPage, error) {
	plat := strings.ToLower(strings.TrimSpace(q.Platform))
	plug, uc, err := e.resolvePlugin(plat)
	if err != nil {
		return spi.UsageEventsPage{}, err
	}
	gs := e.repo.GetGlobalSettings(ctx)
	pricingMode := spi.ResolvePlatformPricingMode(gs, plat)
	rates := e.effectiveRates(uc)
	prevFP, hadPrev := e.currentScanCacheFP(plat)
	scan, err := e.scanEvents(ctx, plat, uc, q.ForceScan, false, pricingMode)
	if err != nil {
		return spi.UsageEventsPage{}, err
	}
	if hadPrev && scanEventsFingerprint(scan.events) != prevFP && e.host != nil {
		e.host.BroadcastUsageUpdated(plat)
	}
	var anomalies map[string]spi.CacheAnomaly
	if !q.ErrorsOnly {
		anomalies = scan.getAnomalies()
	}

	limit, offset := clampEventsPagination(q.Limit, q.Offset)
	sourceEvents := selectEventsByAccount(scan, strings.ToLower(strings.TrimSpace(q.AccountKey)))
	matchCommon := buildCommonEventMatcher(
		strings.ToLower(strings.TrimSpace(q.Model)),
		strings.ToLower(strings.TrimSpace(q.ModelGroup)),
		strings.ToLower(strings.TrimSpace(q.Query)),
		spi.ResolveCapabilities(plug).Usage.ModelGroup,
	)

	var total int
	var pageItems []spi.UsageEvent
	if q.ErrorsOnly {
		pageItems, total = collectErrorEventsPage(sourceEvents, matchCommon, offset, limit)
	} else {
		pageItems, total = collectStreamEventsPage(sourceEvents, anomalies, strings.ToLower(strings.TrimSpace(q.Status)), matchCommon, offset, limit)
	}
	backfillPageEventCosts(pageItems, rates, pricingMode, resolvePricingKeyFn(plug))

	currency := spi.ResolvePlatformDisplayCurrency(gs, plug.Descriptor())
	return spi.UsageEventsPage{
		Platform: plat, Capabilities: uc.UsageCapabilities(), UpdatedAtMs: time.Now().UnixMilli(),
		Total: total, Offset: offset, Limit: limit, HasMore: offset+limit < total,
		Currency: currency, FxRate: e.FX.RateFor(currency), PricingMode: pricingMode,
		AvailableAccounts: scan.availAccounts, AvailableModels: scan.availModels,
		HasUnattributed: scan.unattributedCount > 0, AnomalyCount: len(anomalies),
		SyncStatus: scan.syncStatus, SyncHint: scan.syncHint, Items: pageItems,
	}, nil
}

func clampEventsPagination(limit, offset int) (int, int) {
	if limit <= 0 {
		limit = 50
	} else if limit > 200 {
		limit = 200
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}

func selectEventsByAccount(scan *platformScanCache, accFilter string) []spi.UsageEvent {
	if accFilter == "" || accFilter == "all" {
		return scan.events
	}
	if isUnattributedSentinel(accFilter) {
		return scan.unattributed
	}
	return scan.byAccount[accFilter]
}

func buildCommonEventMatcher(modelFilter, modelGroupFilter, needle string, mgCapable spi.UsageModelGroupCapable) func(spi.UsageEvent) bool {
	return func(ev spi.UsageEvent) bool {
		if modelFilter != "" && modelFilter != "all" && NormalizeModelID(ev.Model) != modelFilter {
			return false
		}
		if modelGroupFilter != "" && modelGroupFilter != "all" && !matchEventModelGroup(ev.Model, modelGroupFilter, mgCapable) {
			return false
		}
		if needle != "" {
			hay := strings.ToLower(ev.Model + " " + ev.ProjectName + " " + ev.AccountEmail + " " + ev.Error + " " + ev.ConversationID)
			if !strings.Contains(hay, needle) {
				return false
			}
		}
		return true
	}
}

func matchEventModelGroup(model, groupFilter string, mgCapable spi.UsageModelGroupCapable) bool {
	if mgCapable != nil && strings.EqualFold(strings.TrimSpace(mgCapable.ResolveEventModelGroup(model)), groupFilter) {
		return true
	}
	return strings.Contains(strings.ToLower(NormalizeModelID(model)), groupFilter)
}

func collectErrorEventsPage(sourceEvents []spi.UsageEvent, matchCommon func(spi.UsageEvent) bool, offset, limit int) ([]spi.UsageEvent, int) {
	filtered := make([]spi.UsageEvent, 0, min(len(sourceEvents), 256))
	for _, ev := range sourceEvents {
		if (ev.Status == "error" || strings.TrimSpace(ev.Error) != "") && matchCommon(ev) {
			filtered = append(filtered, ev)
		}
		for _, reEv := range ExpandRetryErrorEvents(ev) {
			if matchCommon(reEv) {
				filtered = append(filtered, reEv)
			}
		}
	}
	sort.Slice(filtered, func(i, j int) bool {
		if filtered[i].TimestampMs != filtered[j].TimestampMs {
			return filtered[i].TimestampMs > filtered[j].TimestampMs
		}
		return filtered[i].ID > filtered[j].ID
	})
	total := len(filtered)
	lo := min(offset, total)
	hi := min(offset+limit, total)
	pageItems := make([]spi.UsageEvent, 0, hi-lo)
	return append(pageItems, filtered[lo:hi]...), total
}

func collectStreamEventsPage(
	sourceEvents []spi.UsageEvent,
	anomalies map[string]spi.CacheAnomaly,
	statusFilter string,
	matchCommon func(spi.UsageEvent) bool,
	offset, limit int,
) ([]spi.UsageEvent, int) {
	end := offset + limit
	total := 0
	pageItems := make([]spi.UsageEvent, 0, limit)
	for _, ev := range sourceEvents {
		if an, ok := anomalies[ev.ID]; ok {
			anCopy := an
			ev.CacheAnomaly = &anCopy
		}
		if !matchEventStatus(ev, statusFilter) || !matchCommon(ev) {
			continue
		}
		if total >= offset && total < end {
			pageItems = append(pageItems, ev)
		}
		total++
	}
	return pageItems, total
}

func matchEventStatus(ev spi.UsageEvent, statusFilter string) bool {
	if statusFilter == "" || statusFilter == "all" {
		return true
	}
	if statusFilter == "cache-drop" {
		return ev.CacheAnomaly != nil
	}
	return strings.ToLower(ev.Status) == statusFilter
}

func backfillPageEventCosts(pageItems []spi.UsageEvent, rates []spi.PricingRate, pricingMode string, keyResolver func(spi.UsageEvent) string) {
	matcher := NewRateMatcher(rates)
	for i := range pageItems {
		if pageItems[i].CostUsd != nil {
			continue
		}
		override := ""
		if keyResolver != nil {
			override = keyResolver(pageItems[i])
		}
		if rate, ok := matcher.Resolve(pageItems[i], override, pricingMode); ok {
			c := (float64(pageItems[i].InputTokens)*rate.Input + float64(pageItems[i].CacheReadTokens)*rate.Cache + float64(pageItems[i].OutputTokens)*rate.Output) / 1e6
			if c >= 0 {
				pageItems[i].CostUsd = &c
			}
		}
	}
}

func (e *Engine) GetPricing(ctx context.Context, platformID string) (spi.PricingState, error) {
	plat := strings.ToLower(strings.TrimSpace(platformID))
	plug, uc, err := e.resolvePlugin(plat)
	if err != nil {
		return spi.PricingState{}, err
	}
	gs := e.repo.GetGlobalSettings(ctx)
	fxRates, fxUpd, fxSrc := e.FX.Snapshot()
	checkedAt, source, status := analytics.StandardPricingDate, "plugin+standard", "ok"
	if pr := spi.ResolveCapabilities(plug).Usage.PricingRefresh; pr != nil {
		ca, src, st := pr.PricingMeta()
		checkedAt = spi.NonEmptyOr(ca, checkedAt)
		source = spi.NonEmptyOr(src, source)
		status = spi.NonEmptyOr(st, status)
	}
	return spi.PricingState{
		Platform:    plat,
		Rates:       e.effectiveRates(uc),
		CheckedAt:   checkedAt,
		Source:      source,
		Status:      status,
		Currency:    spi.ResolvePlatformDisplayCurrency(gs, plug.Descriptor()),
		PricingMode: spi.ResolvePlatformPricingMode(gs, plat),
		FxRates:     fxRates,
		FxUpdatedAt: fxUpd,
		FxSource:    fxSrc,
	}, nil
}

func (e *Engine) RefreshPricing(ctx context.Context, platformID string) (spi.PricingState, error) {
	var httpClient *http.Client
	if e.env != nil {
		httpClient = e.env.Client
	}
	if plug, _, err := e.resolvePlugin(platformID); err == nil {
		if pr := spi.ResolveCapabilities(plug).Usage.PricingRefresh; pr != nil && (e.env == nil || !e.env.Isolated) {
			_, _ = pr.RefreshPricing(ctx, httpClient)
		}
	}
	if e.env == nil || !e.env.Isolated {
		_ = e.FX.Refresh(ctx, httpClient)
	}
	return e.GetPricing(ctx, platformID)
}

func isUnattributedSentinel(raw string) bool {
	return raw == "unattributed" || raw == "__unattributed__"
}

func (e *Engine) TriggerScan(ctx context.Context, platformID string, forceReparse bool) error {
	plat := strings.ToLower(strings.TrimSpace(platformID))
	_, uc, err := e.resolvePlugin(plat)
	if err != nil {
		return err
	}
	gs := e.repo.GetGlobalSettings(ctx)
	if _, err = e.scanEvents(ctx, plat, uc, true, forceReparse, spi.ResolvePlatformPricingMode(gs, plat)); err != nil {
		return err
	}
	if e.host != nil {
		e.host.BroadcastUsageUpdated(plat)
	}
	return nil
}

func (e *Engine) OnQuotaUpdated(ctx context.Context, platformID string, acc spi.StoredAccount, prevQuota json.RawMessage, prevAnchorMs int64) {
	_, uc, err := e.resolvePlugin(platformID)
	if err != nil {
		return
	}
	uc.OnQuotaUpdated(ctx, acc, prevQuota, prevAnchorMs)
}

func mapKeysSorted(m map[string]struct{}) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
