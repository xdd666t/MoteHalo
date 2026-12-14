package usage

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"time"

	"mote/backend/internal/ai/spi"
)

// GetEvents 分页查询带缓存异常标注的请求事件明细。
func (e *Engine) GetEvents(ctx context.Context, q spi.UsageEventsQuery) (spi.UsageEventsPage, error) {
	plat := strings.ToLower(strings.TrimSpace(q.Platform))
	plug, uc, err := e.resolvePlugin(plat)
	if err != nil {
		return spi.UsageEventsPage{}, err
	}
	gs := e.repo.GetGlobalSettings(ctx)
	rates := e.effectiveRates(uc)
	prevFP, hadPrev := e.currentScanCacheFP(plat)
	scan, err := e.scanEvents(ctx, plat, uc, q.ForceScan, false, spi.ResolvePlatformPricingMode(gs, plat))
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

	needle := strings.ToLower(strings.TrimSpace(q.Query))
	accFilter := strings.ToLower(strings.TrimSpace(q.AccountKey))
	modelFilter := strings.ToLower(strings.TrimSpace(q.Model))
	modelGroupFilter := strings.ToLower(strings.TrimSpace(q.ModelGroup))
	statusFilter := strings.ToLower(strings.TrimSpace(q.Status))
	mgCapable := spi.ResolveCapabilities(plug).Usage.ModelGroup
	var keyResolver func(spi.UsageEvent) string
	if mr := spi.ResolveCapabilities(plug).Usage.PricingResolver; mr != nil {
		keyResolver = mr.ResolvePricingModelKey
	}

	sourceEvents := scan.events
	if accFilter != "" && accFilter != "all" {
		if isUnattributedSentinel(accFilter) {
			sourceEvents = scan.unattributed
		} else {
			sourceEvents = scan.byAccount[accFilter]
		}
	}

	matchCommonFilters := func(ev spi.UsageEvent) bool {
		if modelFilter != "" && modelFilter != "all" && NormalizeModelID(ev.Model) != modelFilter {
			return false
		}
		if modelGroupFilter != "" && modelGroupFilter != "all" {
			matched := false
			if mgCapable != nil {
				matched = strings.EqualFold(strings.TrimSpace(mgCapable.ResolveEventModelGroup(ev.Model)), modelGroupFilter)
			}
			if !matched {
				matched = strings.Contains(strings.ToLower(NormalizeModelID(ev.Model)), modelGroupFilter)
			}
			if !matched {
				return false
			}
		}
		if needle != "" {
			hay := strings.ToLower(ev.Model + " " + ev.ProjectName + " " + ev.AccountEmail + " " + ev.Error + " " + ev.ConversationID)
			if !strings.Contains(hay, needle) {
				return false
			}
		}
		return true
	}

	limit := q.Limit
	if limit <= 0 {
		limit = 50
	} else if limit > 200 {
		limit = 200
	}
	offset := q.Offset
	if offset < 0 {
		offset = 0
	}
	end := offset + limit

	var total int
	pageItems := make([]spi.UsageEvent, 0, limit)
	if q.ErrorsOnly {
		filtered := make([]spi.UsageEvent, 0, min(len(sourceEvents), 256))
		for _, ev := range sourceEvents {
			if ev.Status == "error" || strings.TrimSpace(ev.Error) != "" {
				if matchCommonFilters(ev) {
					filtered = append(filtered, ev)
				}
			}
			for _, reEv := range ExpandRetryErrorEvents(ev) {
				if matchCommonFilters(reEv) {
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
		total = len(filtered)
		lo, hi := offset, end
		if lo > total {
			lo = total
		}
		if hi > total {
			hi = total
		}
		pageItems = append(pageItems, filtered[lo:hi]...)
	} else {
		// sourceEvents 已在 buildPlatformScanCache 预排为 (TimestampMs DESC, ID DESC)，流式单趟零拷贝分页。
		for _, ev := range sourceEvents {
			if an, ok := anomalies[ev.ID]; ok {
				anCopy := an
				ev.CacheAnomaly = &anCopy
			}
			if statusFilter != "" && statusFilter != "all" {
				if statusFilter == "cache-drop" {
					if ev.CacheAnomaly == nil {
						continue
					}
				} else if strings.ToLower(ev.Status) != statusFilter {
					continue
				}
			}
			if !matchCommonFilters(ev) {
				continue
			}
			if total >= offset && total < end {
				pageItems = append(pageItems, ev)
			}
			total++
		}
	}

	// 仅对当前分页可见条目（最多 50~200 条）补算 CostUsd，避免为全量数万条不可见事件空跑计价。
	matcher := NewRateMatcher(rates)
	for i := range pageItems {
		if pageItems[i].CostUsd != nil {
			continue
		}
		override := ""
		if keyResolver != nil {
			override = keyResolver(pageItems[i])
		}
		if rate, ok := matcher.Resolve(pageItems[i], override, spi.ResolvePlatformPricingMode(gs, plat)); ok {
			c := (float64(pageItems[i].InputTokens)*rate.Input + float64(pageItems[i].CacheReadTokens)*rate.Cache + float64(pageItems[i].OutputTokens)*rate.Output) / 1e6
			if c >= 0 {
				pageItems[i].CostUsd = &c
			}
		}
	}

	return spi.UsageEventsPage{
		Platform:          plat,
		Capabilities:      uc.UsageCapabilities(),
		UpdatedAtMs:       time.Now().UnixMilli(),
		Total:             total,
		Offset:            offset,
		Limit:             limit,
		HasMore:           end < total,
		Currency:          gs.DisplayCurrency,
		FxRate:            e.FX.RateFor(gs.DisplayCurrency),
		PricingMode:       spi.ResolvePlatformPricingMode(gs, plat),
		AvailableAccounts: scan.availAccounts,
		AvailableModels:   scan.availModels,
		HasUnattributed:   scan.unattributedCount > 0,
		AnomalyCount:      len(anomalies),
		SyncStatus:        scan.syncStatus,
		SyncHint:          scan.syncHint,
		Items:             pageItems,
	}, nil
}

func (e *Engine) GetPricing(ctx context.Context, platformID string) (spi.PricingState, error) {
	plat := strings.ToLower(strings.TrimSpace(platformID))
	plug, uc, err := e.resolvePlugin(plat)
	if err != nil {
		return spi.PricingState{}, err
	}
	gs := e.repo.GetGlobalSettings(ctx)
	fxRates, fxUpd, fxSrc := e.FX.Snapshot()
	checkedAt, source, status := standardPricingDate, "plugin+standard", "ok"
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
		Currency:    gs.DisplayCurrency,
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
