package analytics

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/persistence"
)

const (
	StandardPricingDate = "2026-12-01"
	fxRefreshURL        = "https://open.er-api.com/v6/latest/USD"
	fxFallbackURL       = "https://api.frankfurter.app/latest?from=USD&to=CNY,HKD,EUR,GBP,JPY,KRW,SGD"
)

var (
	reParenStrip     = regexp.MustCompile(`\s*\([^)]*\)`)
	reMultiSpace     = regexp.MustCompile(`[\s/]+`)
	reTrailingEffort = regexp.MustCompile(`-(?:high|medium|low|minimal|xhigh)$`)
	reDateSuffix     = regexp.MustCompile(`-(?:20\d{2}[-]?\d{2}[-]?\d{2}|\d{8})$`)
	reClaudeVerDot   = regexp.MustCompile(`(\d+)\.(\d+)`)

	normModelCache      sync.Map
	normModelCacheCount atomic.Int32
)

const maxNormModelCacheEntries = 4096

// ResolvedRate 表示经模型归一化与促销期解析后的单次计费费率（USD / 1M tokens）。
type ResolvedRate struct {
	Input  float64
	Cache  float64
	Output float64
}

// DefaultStandardLLMRates 提供跨供应商通用的参考模型单价表（USD / 1M tokens），零平台硬编码。
func DefaultStandardLLMRates() []spi.PricingRate {
	return []spi.PricingRate{
		{Model: "gpt-5.4", Input: 2.50, Cache: 0.25, Output: 15.00, Source: "reference", VerifiedAt: StandardPricingDate},
		{Model: "gpt-5", Input: 1.25, Cache: 0.125, Output: 10.00, Source: "reference", VerifiedAt: StandardPricingDate},
		{Model: "gpt-5-mini", Input: 0.25, Cache: 0.025, Output: 2.00, Source: "reference", VerifiedAt: StandardPricingDate},
		{Model: "gpt-5-nano", Input: 0.05, Cache: 0.005, Output: 0.40, Source: "reference", VerifiedAt: StandardPricingDate},
		{Model: "o3", Input: 2.00, Cache: 0.50, Output: 8.00, Source: "reference", VerifiedAt: StandardPricingDate},
		{Model: "o4-mini", Input: 1.10, Cache: 0.275, Output: 4.40, Source: "reference", VerifiedAt: StandardPricingDate},
		{Model: "gpt-4.1", Input: 2.00, Cache: 0.50, Output: 8.00, Source: "reference", VerifiedAt: StandardPricingDate},
		{Model: "gpt-4.1-mini", Input: 0.40, Cache: 0.10, Output: 1.60, Source: "reference", VerifiedAt: StandardPricingDate},
		{Model: "gpt-4o", Input: 2.50, Cache: 1.25, Output: 10.00, Source: "reference", VerifiedAt: StandardPricingDate},

		{Model: "claude-opus-4-6", Input: 5.00, Cache: 0.50, Output: 25.00, CacheWrite: 6.25, CacheWriteTTL: "5m", Source: "reference", VerifiedAt: StandardPricingDate},
		{Model: "claude-sonnet-4-6", Input: 3.00, Cache: 0.30, Output: 15.00, CacheWrite: 3.75, CacheWriteTTL: "5m", Source: "reference", VerifiedAt: StandardPricingDate},
		{Model: "claude-opus-4-5", Input: 5.00, Cache: 0.50, Output: 25.00, CacheWrite: 6.25, CacheWriteTTL: "5m", Source: "reference", VerifiedAt: StandardPricingDate},
		{Model: "claude-sonnet-4-5", Input: 3.00, Cache: 0.30, Output: 15.00, CacheWrite: 3.75, CacheWriteTTL: "5m", Source: "reference", VerifiedAt: StandardPricingDate},
		{Model: "claude-opus-4", Input: 15.00, Cache: 1.50, Output: 75.00, CacheWrite: 18.75, CacheWriteTTL: "5m", Source: "reference", VerifiedAt: StandardPricingDate},
		{Model: "claude-sonnet-4", Input: 3.00, Cache: 0.30, Output: 15.00, CacheWrite: 3.75, CacheWriteTTL: "5m", Source: "reference", VerifiedAt: StandardPricingDate},
		{Model: "claude-haiku-4-5", Input: 1.00, Cache: 0.10, Output: 5.00, CacheWrite: 1.25, CacheWriteTTL: "5m", Source: "reference", VerifiedAt: StandardPricingDate},
		{Model: "claude-3-7-sonnet", Input: 3.00, Cache: 0.30, Output: 15.00, Source: "reference", VerifiedAt: StandardPricingDate},
		{Model: "claude-3-5-sonnet", Input: 3.00, Cache: 0.30, Output: 15.00, Source: "reference", VerifiedAt: StandardPricingDate},

		{Model: "gemini-3-pro", Input: 2.00, Cache: 0.20, Output: 12.00, Source: "reference", VerifiedAt: StandardPricingDate},
		{Model: "gemini-2.5-pro", Input: 1.25, Cache: 0.31, Output: 10.00, Source: "reference", VerifiedAt: StandardPricingDate},
		{Model: "gemini-2.5-flash", Input: 0.30, Cache: 0.075, Output: 2.50, Source: "reference", VerifiedAt: StandardPricingDate},

		{Model: "deepseek-v4", Input: 0.40, Cache: 0.04, Output: 1.60, Source: "reference", VerifiedAt: StandardPricingDate},
		{Model: "deepseek-v3", Input: 0.28, Cache: 0.028, Output: 0.42, Source: "reference", VerifiedAt: StandardPricingDate},
		{Model: "deepseek-r1", Input: 0.55, Cache: 0.14, Output: 2.19, Source: "reference", VerifiedAt: StandardPricingDate},
		{Model: "deepseek-chat", Input: 0.28, Cache: 0.028, Output: 0.42, Source: "reference", VerifiedAt: StandardPricingDate},
		{Model: "deepseek-reasoner", Input: 0.55, Cache: 0.14, Output: 2.19, Source: "reference", VerifiedAt: StandardPricingDate},
		{Model: "qwen3-coder", Input: 0.30, Cache: 0.06, Output: 1.20, Source: "reference", VerifiedAt: StandardPricingDate},
		{Model: "qwen3-max", Input: 0.80, Cache: 0.16, Output: 3.20, Source: "reference", VerifiedAt: StandardPricingDate},
		{Model: "qwen-max", Input: 0.80, Cache: 0.16, Output: 3.20, Source: "reference", VerifiedAt: StandardPricingDate},
		{Model: "qwen-plus", Input: 0.25, Cache: 0.05, Output: 0.75, Source: "reference", VerifiedAt: StandardPricingDate},
		{Model: "glm-5", Input: 0.60, Cache: 0.12, Output: 2.40, Source: "reference", VerifiedAt: StandardPricingDate},
		{Model: "glm-4.7", Input: 0.40, Cache: 0.08, Output: 1.60, Source: "reference", VerifiedAt: StandardPricingDate},
		{Model: "glm-4.5", Input: 0.35, Cache: 0.07, Output: 1.40, Source: "reference", VerifiedAt: StandardPricingDate},
		{Model: "kimi-k2", Input: 0.60, Cache: 0.15, Output: 2.50, Source: "reference", VerifiedAt: StandardPricingDate},
		{Model: "minimax-m2", Input: 0.30, Cache: 0.03, Output: 1.20, Source: "reference", VerifiedAt: StandardPricingDate},
		{Model: "doubao-seed-code", Input: 0.30, Cache: 0.06, Output: 1.20, Source: "reference", VerifiedAt: StandardPricingDate},
		{Model: "hunyuan-t1", Input: 0.35, Cache: 0.07, Output: 1.40, Source: "reference", VerifiedAt: StandardPricingDate},
		{Model: "hunyuan-turbos", Input: 0.25, Cache: 0.05, Output: 0.90, Source: "reference", VerifiedAt: StandardPricingDate},
		{Model: "auto", Input: 1.50, Cache: 0.15, Output: 7.50, Source: "weighted-estimate", VerifiedAt: StandardPricingDate},
	}
}

// MergePricingRates 合并平台自定义费率与通用默认费率（平台声明优先）。
func MergePricingRates(primary, fallback []spi.PricingRate) []spi.PricingRate {
	out := make([]spi.PricingRate, 0, len(primary)+len(fallback))
	seen := make(map[string]struct{}, len(primary)+len(fallback))
	appendUnique := func(list []spi.PricingRate) {
		for _, r := range list {
			k := strings.ToLower(strings.TrimSpace(r.Model))
			if k == "" {
				continue
			}
			if _, dup := seen[k]; !dup {
				seen[k] = struct{}{}
				out = append(out, r)
			}
		}
	}
	appendUnique(primary)
	appendUnique(fallback)
	return out
}

// NormalizeModelID 将不同渠道或命名规范的模型名称归一化为标准聚合键（内置有界并发缓存，避免热路径反复跑正则）。
func NormalizeModelID(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if cached, ok := normModelCache.Load(s); ok {
		return cached.(string)
	}
	orig := s
	if idx := strings.IndexByte(s, '/'); idx > 0 && idx < len(s)-1 {
		s = s[idx+1:]
	}
	s = reParenStrip.ReplaceAllString(s, "")
	s = strings.TrimSpace(strings.ToLower(s))
	s = strings.ReplaceAll(s, "_", "-")
	s = reMultiSpace.ReplaceAllString(s, "-")
	s = reTrailingEffort.ReplaceAllString(s, "")
	s = reDateSuffix.ReplaceAllString(s, "")
	s = strings.TrimSuffix(s, "-thinking")
	s = strings.TrimSuffix(s, "-max")
	s = strings.TrimSuffix(s, "-latest")
	if strings.HasPrefix(s, "claude-") {
		s = reClaudeVerDot.ReplaceAllString(s, "$1-$2")
		s = normalizeClaudeAltOrder(s)
	}
	if normModelCacheCount.Load() < maxNormModelCacheEntries {
		if _, loaded := normModelCache.LoadOrStore(orig, s); !loaded {
			normModelCacheCount.Add(1)
		}
	}
	return s
}

// RateMatcher 预构建费率表哈希与前缀索引，避免聚合数万条事件时逐条线性扫描费率切片。
type RateMatcher struct {
	exact    map[string]*spi.PricingRate
	prefixes []ratePrefixEntry
	autoRate *spi.PricingRate
	resolved sync.Map
}

type ratePrefixEntry struct {
	lower string
	rate  *spi.PricingRate
}

func NewRateMatcher(rates []spi.PricingRate) *RateMatcher {
	rm := &RateMatcher{
		exact:    make(map[string]*spi.PricingRate, len(rates)),
		prefixes: make([]ratePrefixEntry, 0, len(rates)),
	}
	cp := append([]spi.PricingRate(nil), rates...)
	for i := range cp {
		low := strings.ToLower(cp[i].Model)
		if low == "" {
			continue
		}
		if _, dup := rm.exact[low]; !dup {
			rm.exact[low] = &cp[i]
		}
		if low == "auto" {
			if rm.autoRate == nil {
				rm.autoRate = &cp[i]
			}
			continue
		}
		rm.prefixes = append(rm.prefixes, ratePrefixEntry{lower: low, rate: &cp[i]})
	}
	return rm
}

func buildModelLookupCandidates(key string) []string {
	candidates := []string{key}
	if strings.Contains(key, ".") {
		return append(candidates, strings.ReplaceAll(key, ".", "-"))
	}
	if strings.HasPrefix(key, "claude-") {
		return candidates
	}
	parts := strings.Split(key, "-")
	if len(parts) < 3 || !isDigits(parts[1]) || !isDigits(parts[2]) {
		return candidates
	}
	dot := parts[0] + "-" + parts[1] + "." + parts[2]
	if len(parts) > 3 {
		dot += "-" + strings.Join(parts[3:], "-")
	}
	return append(candidates, dot)
}

func isAutoFallbackModelKey(key string) bool {
	return key == "auto" || strings.HasPrefix(key, "auto-") || key == "default" || key == "composer"
}

func matchRatePrefix(cand, rateLower string) bool {
	return strings.HasPrefix(cand, rateLower+"-") || (strings.HasPrefix(cand, rateLower) && len(rateLower) >= 5)
}

func (m *RateMatcher) matchModel(rawModel string) *spi.PricingRate {
	if m == nil {
		return nil
	}
	key := NormalizeModelID(rawModel)
	if key == "" {
		return nil
	}
	if cached, ok := m.resolved.Load(key); ok {
		return cached.(*spi.PricingRate)
	}
	candidates := buildModelLookupCandidates(key)
	matched := m.matchExactOrPrefix(candidates)
	if matched == nil && isAutoFallbackModelKey(key) {
		matched = m.autoRate
	}
	m.resolved.Store(key, matched)
	return matched
}

func (m *RateMatcher) matchExactOrPrefix(candidates []string) *spi.PricingRate {
	for _, cand := range candidates {
		if r, ok := m.exact[cand]; ok {
			return r
		}
	}
	var matched *spi.PricingRate
	for _, cand := range candidates {
		for _, p := range m.prefixes {
			if matchRatePrefix(cand, p.lower) && (matched == nil || len(p.lower) > len(matched.Model)) {
				matched = p.rate
			}
		}
	}
	return matched
}

func (m *RateMatcher) Resolve(ev spi.UsageEvent, modelKeyOverride, pricingMode string) (ResolvedRate, bool) {
	rawModel := ev.Model
	if strings.TrimSpace(modelKeyOverride) != "" {
		rawModel = modelKeyOverride
	}
	matched := m.matchModel(rawModel)
	if matched == nil {
		return ResolvedRate{}, false
	}
	return applyPricingSchedule(matched, ev.TimestampMs, pricingMode), true
}

func applyPricingSchedule(matched *spi.PricingRate, tsMs int64, pricingMode string) ResolvedRate {
	hasScheduled := matched.Until != "" && (matched.NextInput > 0 || matched.NextOutput > 0)
	if pricingMode == "standard" && hasScheduled {
		return ResolvedRate{Input: matched.NextInput, Cache: matched.NextCache, Output: matched.NextOutput}
	}
	if hasScheduled {
		day := time.Now().UTC().Format("2006-01-02")
		if tsMs > 0 {
			day = time.UnixMilli(tsMs).UTC().Format("2006-01-02")
		}
		if day >= matched.Until {
			return ResolvedRate{Input: matched.NextInput, Cache: matched.NextCache, Output: matched.NextOutput}
		}
	}
	return ResolvedRate{Input: matched.Input, Cache: matched.Cache, Output: matched.Output}
}

func normalizeClaudeAltOrder(s string) string {
	parts := strings.Split(s, "-")
	if len(parts) == 4 && parts[0] == "claude" && isDigits(parts[1]) && isDigits(parts[2]) &&
		(parts[3] == "sonnet" || parts[3] == "opus" || parts[3] == "haiku") {
		return "claude-" + parts[3] + "-" + parts[1] + "-" + parts[2]
	}
	if len(parts) == 3 && parts[0] == "claude" && strings.Contains(parts[1], ".") &&
		(parts[2] == "sonnet" || parts[2] == "opus" || parts[2] == "haiku") {
		return "claude-" + parts[2] + "-" + strings.ReplaceAll(parts[1], ".", "-")
	}
	return s
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, ch := range s {
		if ch < '0' || ch > '9' {
			return false
		}
	}
	return true
}

func ResolveRate(ev spi.UsageEvent, rates []spi.PricingRate, pricingMode string) (ResolvedRate, bool) {
	return ResolveRateWithKey(ev, "", rates, pricingMode)
}

func ResolveRateWithKey(ev spi.UsageEvent, modelKeyOverride string, rates []spi.PricingRate, pricingMode string) (ResolvedRate, bool) {
	rawModel := ev.Model
	if strings.TrimSpace(modelKeyOverride) != "" {
		rawModel = modelKeyOverride
	}
	key := NormalizeModelID(rawModel)
	if key == "" || len(rates) == 0 {
		return ResolvedRate{}, false
	}
	matched := findRateInSlice(key, buildModelLookupCandidates(key), rates)
	if matched == nil {
		return ResolvedRate{}, false
	}
	return applyPricingSchedule(matched, ev.TimestampMs, pricingMode), true
}

func findRateInSlice(key string, candidates []string, rates []spi.PricingRate) *spi.PricingRate {
	for _, cand := range candidates {
		for i := range rates {
			if strings.ToLower(rates[i].Model) == cand {
				return &rates[i]
			}
		}
	}
	var matched *spi.PricingRate
	for _, cand := range candidates {
		for i := range rates {
			rm := strings.ToLower(rates[i].Model)
			if rm == "auto" {
				continue
			}
			if matchRatePrefix(cand, rm) && (matched == nil || len(rm) > len(matched.Model)) {
				matched = &rates[i]
			}
		}
	}
	if matched == nil && isAutoFallbackModelKey(key) {
		for i := range rates {
			if strings.ToLower(rates[i].Model) == "auto" {
				return &rates[i]
			}
		}
	}
	return matched
}

func EstimateEventCost(ev spi.UsageEvent, rates []spi.PricingRate, pricingMode string) (float64, bool) {
	return EstimateEventCostWithKey(ev, "", rates, pricingMode)
}

func EstimateEventCostWithKey(ev spi.UsageEvent, modelKeyOverride string, rates []spi.PricingRate, pricingMode string) (float64, bool) {
	if ev.CostUsd != nil && !math.IsNaN(*ev.CostUsd) && !math.IsInf(*ev.CostUsd, 0) && *ev.CostUsd > 0 {
		return *ev.CostUsd, true
	}
	rate, ok := ResolveRateWithKey(ev, modelKeyOverride, rates, pricingMode)
	if !ok {
		return 0, false
	}
	cost := (float64(ev.InputTokens)*rate.Input + float64(ev.CacheReadTokens)*rate.Cache + float64(ev.OutputTokens)*rate.Output) / 1e6
	if math.IsNaN(cost) || math.IsInf(cost, 0) || cost < 0 {
		return 0, false
	}
	return cost, true
}

func EstimateCacheSavings(events []spi.UsageEvent, rates []spi.PricingRate, pricingMode string) float64 {
	return EstimateCacheSavingsWithKey(events, rates, pricingMode, nil)
}

func EstimateCacheSavingsWithKey(events []spi.UsageEvent, rates []spi.PricingRate, pricingMode string, keyResolver func(spi.UsageEvent) string) float64 {
	if len(events) == 0 || len(rates) == 0 {
		return 0
	}
	matcher := NewRateMatcher(rates)
	var total float64
	for _, ev := range events {
		if ev.CacheReadTokens <= 0 {
			continue
		}
		override := ""
		if keyResolver != nil {
			override = keyResolver(ev)
		}
		rate, ok := matcher.Resolve(ev, override, pricingMode)
		if !ok {
			continue
		}
		if delta := rate.Input - rate.Cache; delta > 0 {
			total += float64(ev.CacheReadTokens) * delta / 1e6
		}
	}
	return total
}

// --- 汇率缓存与联网刷新 ---

type fxDiskRecord struct {
	Rates     map[string]float64 `json:"rates"`
	UpdatedAt int64              `json:"updatedAt"`
	Source    string             `json:"source"`
}

type FXStore struct {
	mu        sync.RWMutex
	path      string
	rates     map[string]float64
	updatedAt int64
	source    string
}

func NewFXStore(cacheDir string) *FXStore {
	p := ""
	if strings.TrimSpace(cacheDir) != "" {
		p = filepath.Join(cacheDir, "ai_fx_rates_v1.json")
	}
	s := &FXStore{
		path:   p,
		rates:  defaultFxRates(),
		source: "builtin",
	}
	s.load()
	return s
}

func defaultFxRates() map[string]float64 {
	out := make(map[string]float64, len(spi.CurrencyCatalog))
	for code, meta := range spi.CurrencyCatalog {
		out[code] = meta.Fallback
	}
	return out
}

func (s *FXStore) load() {
	if s.path == "" {
		return
	}
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return
	}
	var rec fxDiskRecord
	if json.Unmarshal(raw, &rec) == nil && len(rec.Rates) > 0 {
		for code, v := range rec.Rates {
			if meta, ok := spi.CurrencyCatalog[code]; ok && v >= meta.Min && v <= meta.Max {
				s.rates[code] = v
			}
		}
		s.updatedAt = rec.UpdatedAt
		s.source = spi.NonEmptyOr(rec.Source, "cache")
	}
}

func (s *FXStore) RateFor(currency string) float64 {
	code := strings.ToUpper(strings.TrimSpace(currency))
	s.mu.RLock()
	defer s.mu.RUnlock()
	if v, ok := s.rates[code]; ok && v > 0 {
		return v
	}
	if meta, ok := spi.CurrencyCatalog[code]; ok {
		return meta.Fallback
	}
	return 1.0
}

func (s *FXStore) Snapshot() (map[string]float64, int64, string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cp := make(map[string]float64, len(s.rates))
	for k, v := range s.rates {
		cp[k] = v
	}
	return cp, s.updatedAt, s.source
}

func (s *FXStore) Refresh(ctx context.Context, client *http.Client) error {
	if client == nil {
		client = &http.Client{Timeout: 8 * time.Second}
	}
	sources := []struct {
		url   string
		label string
	}{
		{url: fxRefreshURL, label: "open.er-api.com"},
		{url: fxFallbackURL, label: "api.frankfurter.app"},
	}
	var lastErr error
	for _, src := range sources {
		rates, err := fetchFXPayload(ctx, client, src.url)
		if err != nil {
			lastErr = err
			continue
		}
		if s.applyFetchedFXRates(rates, src.label) {
			return nil
		}
	}
	return lastErr
}

func fetchFXPayload(ctx context.Context, client *http.Client, url string) (map[string]float64, error) {
	reqCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	var payload struct {
		Result string             `json:"result"`
		Rates  map[string]float64 `json:"rates"`
	}
	if decErr := json.NewDecoder(resp.Body).Decode(&payload); decErr != nil {
		return nil, decErr
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || len(payload.Rates) == 0 {
		return nil, nil
	}
	if payload.Result != "" && payload.Result != "success" {
		return nil, nil
	}
	return payload.Rates, nil
}

func (s *FXStore) applyFetchedFXRates(fetched map[string]float64, label string) bool {
	if len(fetched) == 0 {
		return false
	}
	updated := false
	s.mu.Lock()
	defer s.mu.Unlock()
	for code, meta := range spi.CurrencyCatalog {
		if code == "USD" {
			s.rates[code] = 1.0
			continue
		}
		if v, ok := fetched[code]; ok && v >= meta.Min && v <= meta.Max {
			s.rates[code] = math.Round(v*10000) / 10000
			updated = true
		}
	}
	if !updated {
		return false
	}
	s.updatedAt = time.Now().UnixMilli()
	s.source = label
	if s.path != "" {
		_ = os.MkdirAll(filepath.Dir(s.path), 0o700)
		if b, mErr := json.Marshal(fxDiskRecord{Rates: s.rates, UpdatedAt: s.updatedAt, Source: s.source}); mErr == nil {
			_ = persistence.AtomicWriteFile(s.path, b, 0o600)
		}
	}
	return true
}
