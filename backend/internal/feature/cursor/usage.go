package cursor

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/usage"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
)

const (
	cursorUsageSyncCooldownMs = 180 * 1000
	cursorUsageMaxPages       = 4
	cursorUsagePageSize       = 100
	cursorArchiveRetMs        = 90 * 24 * 60 * 60 * 1000
	cursorSevenDaysMs         = 7 * 24 * 60 * 60 * 1000
)

type cloudAccountCache struct {
	AccountID  string           `json:"accountId"`
	AccountKey string           `json:"accountKey"`
	LastSyncAt int64            `json:"lastSyncAt"`
	SyncStatus string           `json:"syncStatus"`
	SyncHint   string           `json:"syncHint,omitempty"`
	Events     []spi.UsageEvent `json:"events"`
}

// cursorUsageFetcher 三路回退按需同步 Cursor 云端明细（V2 Billing -> Filtered Events -> CSV）并本地归档。
type cursorUsageFetcher struct {
	mu       sync.RWMutex
	path     string
	accounts map[string]cloudAccountCache
}

func newCursorUsageFetcher(cacheDir string) *cursorUsageFetcher {
	p := ""
	if cacheDir != "" {
		p = filepath.Join(cacheDir, "cursor_usage_archive_v2.json")
	}
	f := &cursorUsageFetcher{path: p, accounts: map[string]cloudAccountCache{}}
	if p != "" {
		if raw, err := os.ReadFile(p); err == nil {
			var disk struct {
				Version  int                          `json:"version"`
				Accounts map[string]cloudAccountCache `json:"accounts"`
			}
			if json.Unmarshal(raw, &disk) == nil && disk.Version == 2 && disk.Accounts != nil {
				f.accounts = disk.Accounts
			}
		}
	}
	return f
}

func (f *cursorUsageFetcher) saveLocked() {
	if f.path == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(f.path), 0o700)
	if b, err := json.Marshal(struct {
		Version  int                          `json:"version"`
		Accounts map[string]cloudAccountCache `json:"accounts"`
	}{Version: 2, Accounts: f.accounts}); err == nil {
		_ = persistence.AtomicWriteFile(f.path, b, 0o600)
	}
}

func (f *cursorUsageFetcher) cachedEvents() []spi.UsageEvent {
	f.mu.RLock()
	defer f.mu.RUnlock()
	var all []spi.UsageEvent
	for _, c := range f.accounts {
		all = append(all, c.Events...)
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].TimestampMs != all[j].TimestampMs {
			return all[i].TimestampMs > all[j].TimestampMs
		}
		return all[i].ID < all[j].ID
	})
	return all
}

func (f *cursorUsageFetcher) accountStatus(accountID string) (string, string) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	if c, ok := f.accounts[accountID]; ok {
		if c.SyncStatus != "" {
			return c.SyncStatus, c.SyncHint
		}
		if len(c.Events) > 0 {
			return "ready", ""
		}
	}
	return "cloud_unfetched", i18n.T("cursor.syncPrompt")
}

func (p *Plugin) syncAccountUsage(ctx context.Context, acc spi.StoredAccount, force bool) error {
	nowMs := time.Now().UnixMilli()
	p.fetcher.mu.RLock()
	prev := p.fetcher.accounts[acc.ID]
	p.fetcher.mu.RUnlock()
	if !force && prev.LastSyncAt > 0 && nowMs-prev.LastSyncAt < cursorUsageSyncCooldownMs {
		return nil
	}
	if p.svc.Proxy != nil {
		ctx = p.svc.Proxy.WithAccountProxy(ctx, PlatformID, acc.ID)
	}
	cookie := sessionCookieHeader(strings.TrimSpace(p.openCredentials(acc).AccessToken))
	if cookie == "" {
		return nil
	}
	acctKey := p.UsageAccountKey(acc)
	startMs := nowMs - 30*24*3600*1000
	if q := decodeQuota(acc); q != nil && q.AllowanceResetAt > nowMs {
		span := int64(30 * 24 * 3600 * 1000)
		if q.AllowancePeriod == "weekly" {
			span = cursorSevenDaysMs
		}
		if cand := q.AllowanceResetAt - span; cand < startMs {
			startMs = cand
		}
	}

	var fetched []spi.UsageEvent
	var errs []string
	succeeded := false

	if evs, ok, err := p.fetchBillingItemsV2(ctx, cookie, acc.ID, acctKey, startMs, nowMs); err == nil && ok {
		fetched, succeeded = evs, true
	} else if err != nil {
		errs = append(errs, "V2:"+err.Error())
	}
	if !succeeded || len(fetched) == 0 {
		if evs, ok, err := p.fetchFilteredUsageEvents(ctx, cookie, acc.ID, acctKey, startMs, nowMs); err == nil && ok {
			if len(evs) > 0 || !succeeded {
				fetched, succeeded = evs, true
			}
		} else if err != nil {
			errs = append(errs, "Events:"+err.Error())
		}
	}
	if !succeeded || len(fetched) == 0 {
		if evs, ok, err := p.fetchUsageCSV(ctx, cookie, acc.ID, acctKey, startMs, nowMs); err == nil && ok {
			if len(evs) > 0 || !succeeded {
				fetched, succeeded = evs, true
			}
		} else if err != nil {
			errs = append(errs, "CSV:"+err.Error())
		}
	}

	p.fetcher.mu.Lock()
	defer p.fetcher.mu.Unlock()
	merged := mergeArchivedEvents(p.fetcher.accounts[acc.ID].Events, fetched, nowMs-cursorArchiveRetMs)
	status, hint := "ready", ""
	if !succeeded {
		if len(merged) == 0 {
			status = "cloud_unavailable"
		}
		hint = i18n.T("cursor.cloudDetailsFallbackPrefix") + strings.Join(errs, " / ")
	}
	p.fetcher.accounts[acc.ID] = cloudAccountCache{
		AccountID: acc.ID, AccountKey: acctKey, LastSyncAt: nowMs,
		SyncStatus: status, SyncHint: hint, Events: merged,
	}
	p.fetcher.saveLocked()
	if !succeeded && len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}

func mergeArchivedEvents(existing, fetched []spi.UsageEvent, cutoffMs int64) []spi.UsageEvent {
	m := map[string]spi.UsageEvent{}
	for _, ev := range existing {
		if ev.TimestampMs >= cutoffMs {
			m[ev.ID] = ev
		}
	}
	for _, ev := range fetched {
		if ev.TimestampMs >= cutoffMs {
			m[ev.ID] = ev
		}
	}
	out := make([]spi.UsageEvent, 0, len(m))
	for _, ev := range m {
		out = append(out, ev)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].TimestampMs != out[j].TimestampMs {
			return out[i].TimestampMs > out[j].TimestampMs
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func (p *Plugin) fetchBillingItemsV2(ctx context.Context, cookie, accID, acctKey string, startMs, endMs int64) ([]spi.UsageEvent, bool, error) {
	u, err := url.Parse(p.webBase() + "/api/dashboard/v2/query-billing-items")
	if err != nil {
		return nil, false, err
	}
	q := u.Query()
	q.Set("scope", "user")
	q.Set("startTime", time.UnixMilli(startMs).UTC().Format(time.RFC3339))
	q.Set("endTime", time.UnixMilli(endMs).UTC().Format(time.RFC3339))
	q.Set("pageSize", strconv.Itoa(cursorUsagePageSize))
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("Cookie", cookie)
	req.Header.Set("Accept", "application/json")
	resp, err := p.svc.Host.HTTPClient().Do(req)
	if err != nil {
		return nil, false, err
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, false, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if isLikelyHTML(raw) {
		return nil, false, errors.New("CF/HTML")
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil || doc == nil {
		return nil, false, errors.New("invalid JSON")
	}
	items := extractEventObjects(doc)
	if len(items) == 0 {
		return nil, len(doc) > 0, nil
	}
	return parseEventObjects(items, accID, acctKey, endMs), true, nil
}

func (p *Plugin) fetchFilteredUsageEvents(ctx context.Context, cookie, accID, acctKey string, startMs, endMs int64) ([]spi.UsageEvent, bool, error) {
	endpoint := p.webBase() + "/api/dashboard/get-filtered-usage-events"
	var all []spi.UsageEvent
	for page := 1; page <= cursorUsageMaxPages; page++ {
		body, _ := json.Marshal(map[string]any{
			"startDate": strconv.FormatInt(startMs, 10), "endDate": strconv.FormatInt(endMs, 10),
			"page": page, "pageSize": cursorUsagePageSize,
		})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
		if err != nil {
			return nil, false, err
		}
		req.Header.Set("Cookie", cookie)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")
		resp, err := p.svc.Host.HTTPClient().Do(req)
		if err != nil {
			return nil, false, err
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		_ = resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, false, fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		if isLikelyHTML(raw) {
			return nil, false, errors.New("CF/HTML")
		}
		var doc map[string]any
		if err := json.Unmarshal(raw, &doc); err != nil || doc == nil {
			return nil, false, errors.New("invalid JSON")
		}
		items := extractEventObjects(doc)
		if len(items) == 0 {
			if page == 1 && len(doc) == 0 {
				return nil, false, nil
			}
			break
		}
		all = append(all, parseEventObjects(items, accID, acctKey, endMs)...)
		if len(items) < cursorUsagePageSize {
			break
		}
	}
	return all, true, nil
}

func (p *Plugin) fetchUsageCSV(ctx context.Context, cookie, accID, acctKey string, startMs, endMs int64) ([]spi.UsageEvent, bool, error) {
	u, err := url.Parse(p.webBase() + "/api/dashboard/export-usage-events-csv")
	if err != nil {
		return nil, false, err
	}
	q := u.Query()
	q.Set("startDate", strconv.FormatInt(startMs, 10))
	q.Set("endDate", strconv.FormatInt(endMs, 10))
	q.Set("strategy", "tokens")
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("Cookie", cookie)
	req.Header.Set("Accept", "text/csv, text/plain, */*")
	resp, err := p.svc.Host.HTTPClient().Do(req)
	if err != nil {
		return nil, false, err
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, false, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if isLikelyHTML(raw) {
		return nil, false, errors.New("CF/HTML")
	}
	evs, ok := parseUsageCSVBytes(raw, accID, acctKey)
	return evs, ok, nil
}

func isLikelyHTML(raw []byte) bool {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return false
	}
	n := len(trimmed)
	if n > 64 {
		n = 64
	}
	low := strings.ToLower(string(trimmed[:n]))
	return strings.HasPrefix(low, "<!doctype html") || strings.HasPrefix(low, "<html")
}

func extractEventObjects(doc map[string]any) []map[string]any {
	for _, k := range []string{"usageEventsDisplay", "events", "items", "billingItems", "data"} {
		if arr, ok := doc[k].([]any); ok {
			out := make([]map[string]any, 0, len(arr))
			for _, it := range arr {
				if m, ok := it.(map[string]any); ok {
					out = append(out, m)
				}
			}
			return out
		}
	}
	return nil
}

func stableCursorEventID(accID, explicitID string, tsMs int64, modelName string, inTok, cacheRead, outTok int64, occ map[string]int) string {
	if trimmed := strings.TrimSpace(explicitID); trimmed != "" {
		return fmt.Sprintf("cursor:%s:id:%s", accID, trimmed)
	}
	base := fmt.Sprintf("cursor:%s:%d:%s:%d:%d:%d", accID, tsMs, strings.ToLower(strings.TrimSpace(modelName)), inTok, cacheRead, outTok)
	occ[base]++
	if occ[base] == 1 {
		return base
	}
	return fmt.Sprintf("%s#%d", base, occ[base])
}

func cursorEventStatus(kind string) (string, string) {
	low := strings.ToLower(strings.TrimSpace(kind))
	if strings.Contains(low, "error") || strings.Contains(low, "failed") {
		return "error", strings.TrimSpace(kind)
	}
	return "success", ""
}

func parseEventObjects(items []map[string]any, accID, acctKey string, fallbackMs int64) []spi.UsageEvent {
	out := make([]spi.UsageEvent, 0, len(items))
	occ := make(map[string]int, len(items))
	for i, m := range items {
		tsMs := hostenv.ParseTimestampMs(m["timestamp"])
		if tsMs <= 0 {
			tsMs = hostenv.ParseTimestampMs(m["createdAt"])
		}
		if tsMs <= 0 {
			tsMs = fallbackMs
		}
		modelName := spi.NonEmptyOr(hostenv.FirstString(m, "model", "modelName", "modelIntent"), "auto")
		tokObj, _ := m["tokenUsage"].(map[string]any)
		if tokObj == nil {
			tokObj, _ = m["tokens"].(map[string]any)
		}
		var inTok, cacheRead, outTok int64
		if tokObj != nil {
			f := func(ks ...string) int64 {
				for _, k := range ks {
					if v, ok := hostenv.AnyFloat(tokObj[k]); ok && v > 0 {
						return int64(v)
					}
				}
				return 0
			}
			inTok = f("inputTokens", "input") + f("cacheWriteTokens", "cacheWrite")
			cacheRead = f("cacheReadTokens", "cacheRead")
			outTok = f("outputTokens", "output")
		}
		var costPtr *float64
		for _, v := range []any{m["chargedCents"], m["totalCents"]} {
			if cents, ok := hostenv.AnyFloat(v); ok && cents > 0 {
				usd := cents / 100.0
				costPtr = &usd
				break
			}
		}
		if costPtr == nil && tokObj != nil {
			if cents, ok := hostenv.AnyFloat(tokObj["totalCents"]); ok && cents > 0 {
				usd := cents / 100.0
				costPtr = &usd
			}
		}
		kind := hostenv.FirstString(m, "kind", "billingKind")
		status, errMsg := cursorEventStatus(kind)
		if inTok == 0 && cacheRead == 0 && outTok == 0 && costPtr == nil && status != "error" {
			continue
		}
		var hitPct *float64
		if tot := inTok + cacheRead; tot > 0 {
			v := math.Round((float64(cacheRead)/float64(tot)*100)*10) / 10
			hitPct = &v
		}
		explicitID := hostenv.FirstString(m, "id", "eventId", "requestId", "uuid", "billingItemId")
		out = append(out, spi.UsageEvent{
			ID: stableCursorEventID(accID, explicitID, tsMs, modelName, inTok, cacheRead, outTok, occ),
			ConversationID: "cursor:" + accID, StepIndex: i + 1, TimestampMs: tsMs,
			Model: modelName, Kind: kind, AccountEmail: acctKey,
			InputTokens: inTok, CacheReadTokens: cacheRead, OutputTokens: outTok, CacheHitPercent: hitPct, CostUsd: costPtr, Status: status, Error: errMsg,
		})
	}
	return out
}

func parseUsageCSVBytes(raw []byte, accID, acctKey string) ([]spi.UsageEvent, bool) {
	r := csv.NewReader(bytes.NewReader(raw))
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err != nil || len(rows) == 0 {
		return nil, false
	}
	header := make(map[string]int, len(rows[0]))
	for i, col := range rows[0] {
		header[strings.ToLower(strings.TrimSpace(strings.TrimPrefix(col, "\ufeff")))] = i
	}
	findCol := func(names ...string) int {
		for _, n := range names {
			if idx, ok := header[n]; ok {
				return idx
			}
		}
		return -1
	}
	dateCol, kindCol, modelCol := findCol("date", "timestamp"), findCol("kind"), findCol("model")
	inWithCWCol := findCol("input (w/ cache write)", "input with cache write")
	inNoCWCol := findCol("input (w/o cache write)", "input without cache write", "input", "input tokens")
	cacheReadCol, outCol := findCol("cache read", "cache read tokens"), findCol("output tokens", "output")
	costCol := findCol("cost", "cost (usd)")
	if dateCol < 0 || modelCol < 0 {
		return nil, false
	}
	cell := func(row []string, idx int) string {
		if idx < 0 || idx >= len(row) {
			return ""
		}
		return strings.TrimSpace(row[idx])
	}
	parseInt := func(s string) int64 {
		s = strings.ReplaceAll(strings.TrimSpace(s), ",", "")
		if n, err := strconv.ParseInt(s, 10, 64); err == nil && n > 0 {
			return n
		}
		if f, err := strconv.ParseFloat(s, 64); err == nil && f > 0 {
			return int64(f)
		}
		return 0
	}
	var out []spi.UsageEvent
	occ := make(map[string]int, len(rows))
	for idx, row := range rows[1:] {
		tsMs := hostenv.ParseTimestampMs(cell(row, dateCol))
		if tsMs <= 0 {
			continue
		}
		modelName := spi.NonEmptyOr(cell(row, modelCol), "auto")
		inTok := parseInt(cell(row, inNoCWCol)) + parseInt(cell(row, inWithCWCol))
		cacheRead, outTok := parseInt(cell(row, cacheReadCol)), parseInt(cell(row, outCol))
		var costPtr *float64
		if v, err := strconv.ParseFloat(strings.TrimPrefix(cell(row, costCol), "$"), 64); err == nil && v > 0 {
			costPtr = &v
		}
		kind := cell(row, kindCol)
		status, errMsg := cursorEventStatus(kind)
		if inTok == 0 && cacheRead == 0 && outTok == 0 && costPtr == nil && status != "error" {
			continue
		}
		var hitPct *float64
		if tot := inTok + cacheRead; tot > 0 {
			v := math.Round((float64(cacheRead)/float64(tot)*100)*10) / 10
			hitPct = &v
		}
		out = append(out, spi.UsageEvent{
			ID: stableCursorEventID(accID, "", tsMs, modelName, inTok, cacheRead, outTok, occ),
			ConversationID: "cursor:" + accID, StepIndex: idx + 1, TimestampMs: tsMs,
			Model: modelName, Kind: kind, AccountEmail: acctKey,
			InputTokens: inTok, CacheReadTokens: cacheRead, OutputTokens: outTok, CacheHitPercent: hitPct, CostUsd: costPtr, Status: status, Error: errMsg,
		})
	}
	return out, true
}

// --- UsageCapable ---

func (p *Plugin) UsageCapabilities() spi.UsageCapabilities {
	return spi.UsageCapabilities{
		Platform: PlatformID, Mode: "token_conditional", SourceKind: "cloud", SourceLabel: i18n.T("cursor.sourceCloudBilling"),
		HasCacheMetrics: true, HasBucketPrediction: true, HasPricingTable: true, CanManualSync: true,
		DataSourceHint: i18n.T("cursor.sourceCloudBillingDesc"),
	}
}

func (p *Plugin) PricingRates() []spi.PricingRate { return usage.DefaultStandardLLMRates() }

func (p *Plugin) UsageAccountKey(acc spi.StoredAccount) string {
	pl := decodePayload(acc)
	return strings.ToLower(strings.TrimSpace(spi.NonEmptyOr(acc.Identity, spi.NonEmptyOr(pl.Name, spi.NonEmptyOr(pl.AuthID, acc.ID)))))
}

func (p *Plugin) ScanOrFetchEvents(ctx context.Context, req spi.UsageScanReq) (spi.UsageScanResult, error) {
	if p.fetcher == nil {
		return spi.UsageScanResult{SyncStatus: "ok"}, nil
	}
	if req.ForceReparseAll || req.BypassThrottle {
		p.syncRequestedUsageTargets(ctx, req)
	}
	return spi.UsageScanResult{Events: p.fetcher.cachedEvents(), SyncStatus: "ok"}, nil
}

func (p *Plugin) syncRequestedUsageTargets(ctx context.Context, req spi.UsageScanReq) {
	accs, err := p.svc.Store.ListAccounts(ctx)
	if err != nil {
		return
	}
	var targets []spi.StoredAccount
	for _, a := range accs {
		if req.AccountID == "" || req.AccountID == a.ID {
			targets = append(targets, a)
		}
	}
	if len(targets) == 0 {
		return
	}
	if len(targets) == 1 {
		_ = p.syncAccountUsage(ctx, targets[0], req.ForceReparseAll)
		return
	}
	sem := make(chan struct{}, 3)
	var wg sync.WaitGroup
	for _, acc := range targets {
		a := acc
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			_ = p.syncAccountUsage(ctx, a, req.ForceReparseAll)
		}()
	}
	wg.Wait()
}
