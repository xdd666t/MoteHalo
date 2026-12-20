package convdb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/usage"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/persistence"
	_ "motehalo/backend/internal/feature/antigravity/locales"
	"motehalo/backend/internal/feature/antigravity/proto"
)

const (
	agOfficialPricingURL = "https://aistudio.google.com/docs/pricing"
	agPartnerPricingURL  = "https://cloud.google.com/model-garden/partner-models/pricing"
	agPricingVerifiedAt  = "2026-12-07"
)

var (
	reAGOrchClaude      = regexp.MustCompile(`(?i)claude[\s-]*(opus|sonnet|haiku)[\s-]*(\d+)[.-](\d+)`)
	reAGOrchGeminiFlash = regexp.MustCompile(`(?i)gemini[\s-]*(\d+(?:\.\d+)?)[\s-]*flash`)
	reAGGeminiElement   = regexp.MustCompile(`^gemini-(?:4-)?(helium|hydrogen|neon|argon|carbon)(?:-|$)`)
	reAGOfficialModelID = regexp.MustCompile(`(?i)id="(gemini-[^"]+)"`)
	reAGPriceDollar     = regexp.MustCompile(`\$([\d.]+)`)
	reAGFutureStart     = regexp.MustCompile(`(?i)starting ([A-Z][a-z]+ \d{1,2}, \d{4})`)
)

func DefaultPricingRates() []spi.PricingRate {
	return []spi.PricingRate{
		{
			Model: "gemini-4-carbon", Input: 2.0, Cache: 0.1, Output: 10.0,
			Until: "2026-12-01", NextInput: 4.0, NextCache: 0.2, NextOutput: 20.0,
			Source: agOfficialPricingURL, VerifiedAt: agPricingVerifiedAt,
		},
		{
			Model: "gemini-4-argon", Input: 2.0, Cache: 0.1, Output: 10.0,
			Until: "2026-12-01", NextInput: 4.0, NextCache: 0.2, NextOutput: 20.0,
			Source: agOfficialPricingURL, VerifiedAt: agPricingVerifiedAt,
		},
		{
			Model: "gemini-4-neon", Input: 3.0, Cache: 0.15, Output: 15.0,
			Until: "2027-01-12", NextInput: 3.0, NextCache: 0.15, NextOutput: 15.0, NextCacheWrite: 3.75,
			Source: agOfficialPricingURL, VerifiedAt: agPricingVerifiedAt,
		},
		{
			Model: "gemini-4-hydrogen", Input: 1.5, Cache: 0.075, Output: 7.5,
			Until: "2027-01-12", NextInput: 1.5, NextCache: 0.075, NextOutput: 7.5, NextCacheWrite: 1.875,
			Source: agOfficialPricingURL, VerifiedAt: agPricingVerifiedAt,
		},
		{
			Model: "gemini-helium", Input: 1.5, Cache: 0.075, Output: 7.5,
			Until: "2027-01-12", NextInput: 1.5, NextCache: 0.075, NextOutput: 7.5, NextCacheWrite: 1.875,
			Source: agOfficialPricingURL, VerifiedAt: "2026-12-19",
		},
		{
			Model: "gemini-3.8-flash", Input: 0.75, Cache: 0.075, Output: 3.75,
			Until: "2027-01-01", NextInput: 1.5, NextCache: 0.15, NextOutput: 7.5,
			Source: agOfficialPricingURL, VerifiedAt: agPricingVerifiedAt,
		},
		{
			Model: "gemini-3.6-flash", Input: 0.75, Cache: 0.075, Output: 3.75,
			Until: "2027-01-01", NextInput: 1.5, NextCache: 0.15, NextOutput: 7.5,
			Source: agOfficialPricingURL, VerifiedAt: "2026-12-06",
		},
		{
			Model: "gemini-3.1-pro", Input: 2.0, Cache: 0.2, Output: 12.0,
			CacheWrite: 2.0, Source: agOfficialPricingURL, VerifiedAt: agPricingVerifiedAt,
		},
		{
			Model: "gemini-2.5-pro", Input: 1.25, Cache: 0.125, Output: 10.0,
			CacheWrite: 1.25, Source: agOfficialPricingURL, VerifiedAt: agPricingVerifiedAt,
		},
		{
			Model: "gemini-3.1-flash", Input: 0.5, Cache: 0.05, Output: 3.0,
			CacheWrite: 0.5, Source: agOfficialPricingURL, VerifiedAt: agPricingVerifiedAt,
		},
		{
			Model: "gemini-3.1-flash-lite", Input: 0.25, Cache: 0.025, Output: 1.5,
			CacheWrite: 0.25, Source: agOfficialPricingURL, VerifiedAt: agPricingVerifiedAt,
		},
		{
			Model: "gemini-2.5-flash-lite", Input: 0.1, Cache: 0.01, Output: 0.4,
			CacheWrite: 0.1, Source: agOfficialPricingURL, VerifiedAt: agPricingVerifiedAt,
		},
		{
			Model: "gpt-oss-120b", Input: 0.15, Cache: 0.075, Output: 0.6,
			CacheWrite: 0.15, Source: agPartnerPricingURL, VerifiedAt: agPricingVerifiedAt,
		},
		{
			Model: "claude-opus-5-5", Input: 4.0, Cache: 0.2, Output: 20.0,
			CacheWrite: 5.0, CacheWriteTTL: "5m", Source: agPartnerPricingURL, VerifiedAt: agPricingVerifiedAt,
		},
		{
			Model: "claude-sonnet-5-5", Input: 2.0, Cache: 0.1, Output: 10.0,
			CacheWrite: 2.5, CacheWriteTTL: "5m", Source: agPartnerPricingURL, VerifiedAt: agPricingVerifiedAt,
		},
		{
			Model: "claude-opus-4-6", Input: 5.0, Cache: 0.5, Output: 25.0,
			CacheWrite: 6.25, CacheWriteTTL: "5m", Source: agPartnerPricingURL, VerifiedAt: agPricingVerifiedAt,
		},
		{
			Model: "claude-opus-4-1", Input: 15.0, Cache: 1.5, Output: 75.0,
			CacheWrite: 18.75, CacheWriteTTL: "5m", Source: agPartnerPricingURL, VerifiedAt: agPricingVerifiedAt,
		},
		{
			Model: "claude-sonnet-4-6", Input: 3.0, Cache: 0.3, Output: 15.0,
			CacheWrite: 3.75, CacheWriteTTL: "5m", Source: agPartnerPricingURL, VerifiedAt: agPricingVerifiedAt,
		},
		{
			Model: "claude-haiku-4-5", Input: 1.0, Cache: 0.1, Output: 5.0,
			CacheWrite: 1.25, CacheWriteTTL: "5m", Source: agPartnerPricingURL, VerifiedAt: agPricingVerifiedAt,
		},
	}
}

func canonicalAGPricingModelID(raw string) string {
	norm := usage.NormalizeModelID(raw)
	if norm == "" {
		return ""
	}
	if m := reAGGeminiElement.FindStringSubmatch(norm); len(m) == 2 {
		if m[1] == "helium" {
			return "gemini-helium"
		}
		return "gemini-4-" + m[1]
	}
	if norm == "gemini-flash" || strings.HasPrefix(norm, "gemini-flash-worker") {
		return "gemini-4-hydrogen"
	}
	return ""
}

func pricingDateKey(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) >= 10 {
		return s[:10]
	}
	return s
}

func fillMissingCacheWriteFields(dst *spi.PricingRate, src spi.PricingRate) {
	if dst.CacheWrite == 0 && src.CacheWrite > 0 {
		dst.CacheWrite = src.CacheWrite
	}
	if dst.CacheWriteTTL == "" && src.CacheWriteTTL != "" {
		dst.CacheWriteTTL = src.CacheWriteTTL
	}
	if dst.NextCacheWrite == 0 && src.NextCacheWrite > 0 {
		dst.NextCacheWrite = src.NextCacheWrite
	}
}

func mergeAGPricingRates(primary, defaults []spi.PricingRate) []spi.PricingRate {
	defByKey := make(map[string]spi.PricingRate, len(defaults))
	for _, r := range defaults {
		if k := strings.ToLower(strings.TrimSpace(r.Model)); k != "" {
			defByKey[k] = r
		}
	}
	out := make([]spi.PricingRate, 0, len(primary)+len(defaults))
	idxByKey := make(map[string]int, len(primary)+len(defaults))
	for _, r := range primary {
		if canon := canonicalAGPricingModelID(r.Model); canon != "" {
			r.Model = canon
		}
		k := strings.ToLower(strings.TrimSpace(r.Model))
		if k == "" {
			continue
		}
		if def, hasDef := defByKey[k]; hasDef {
			if pricingDateKey(def.VerifiedAt) > pricingDateKey(r.VerifiedAt) {
				r = def
			} else {
				fillMissingCacheWriteFields(&r, def)
			}
		}
		if prevIdx, dup := idxByKey[k]; dup {
			if pricingDateKey(r.VerifiedAt) >= pricingDateKey(out[prevIdx].VerifiedAt) {
				out[prevIdx] = r
			}
			continue
		}
		idxByKey[k] = len(out)
		out = append(out, r)
	}
	for _, r := range defaults {
		k := strings.ToLower(strings.TrimSpace(r.Model))
		if k == "" {
			continue
		}
		if _, dup := idxByKey[k]; !dup {
			idxByKey[k] = len(out)
			out = append(out, r)
		}
	}
	return out
}

func ResolvePricingKey(ev spi.UsageEvent) string {
	raw := strings.TrimSpace(ev.Model)
	lower := strings.ToLower(raw)
	if !strings.Contains(lower, "orchestrator") {
		return canonicalAGPricingModelID(raw)
	}
	if ev.Role == "execution" && strings.HasPrefix(lower, "orchestrator") {
		return "gemini-4-hydrogen"
	}
	if m := reAGOrchClaude.FindStringSubmatch(raw); len(m) == 4 {
		return fmt.Sprintf("claude-%s-%s-%s", strings.ToLower(m[1]), m[2], m[3])
	}
	if m := reAGOrchGeminiFlash.FindStringSubmatch(raw); len(m) == 2 {
		return fmt.Sprintf("gemini-%s-flash", m[1])
	}
	switch {
	case strings.Contains(lower, "helium"):
		return "gemini-helium"
	case strings.Contains(lower, "hydrogen"):
		return "gemini-4-hydrogen"
	case strings.Contains(lower, "neon"):
		return "gemini-4-neon"
	case strings.Contains(lower, "argon"):
		return "gemini-4-argon"
	case strings.Contains(lower, "carbon"):
		return "gemini-4-carbon"
	case ev.Role == "execution":
		return "gemini-4-hydrogen"
	default:
		return "gemini-4-carbon"
	}
}

type pricingDiskRecord struct {
	Rates     []spi.PricingRate `json:"rates"`
	CheckedAt string            `json:"checkedAt"`
	Source    string            `json:"source"`
	Status    string            `json:"status"`
}

type PricingStore struct {
	mu        sync.RWMutex
	dir       string
	rates     []spi.PricingRate
	checkedAt string
	source    string
	status    string
}

func NewPricingStore(dir string) *PricingStore {
	s := &PricingStore{
		dir:       dir,
		rates:     DefaultPricingRates(),
		checkedAt: agPricingVerifiedAt,
		source:    agOfficialPricingURL,
		status:    "snapshot",
	}
	if dir == "" {
		return s
	}
	raw, err := os.ReadFile(filepath.Join(dir, "pricing_v1.json"))
	if err != nil || len(raw) > 512*1024 {
		return s
	}
	var rec pricingDiskRecord
	if json.Unmarshal(raw, &rec) == nil && len(rec.Rates) > 0 {
		s.rates = mergeAGPricingRates(rec.Rates, DefaultPricingRates())
		s.checkedAt = spi.NonEmptyOr(rec.CheckedAt, s.checkedAt)
		s.source = spi.NonEmptyOr(rec.Source, s.source)
		s.status = spi.NonEmptyOr(rec.Status, s.status)
	}
	return s
}

func (s *PricingStore) Rates() []spi.PricingRate {
	if s == nil {
		return DefaultPricingRates()
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]spi.PricingRate(nil), s.rates...)
}

func (s *PricingStore) MutateRates(fn func([]spi.PricingRate)) {
	if s == nil || fn == nil {
		return
	}
	s.mu.Lock()
	fn(s.rates)
	s.mu.Unlock()
}

func (s *PricingStore) Meta() (checkedAt, source, status string) {
	if s == nil {
		return agPricingVerifiedAt, agOfficialPricingURL, "snapshot"
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.checkedAt, s.source, s.status
}

func (s *PricingStore) Refresh(ctx context.Context, client *http.Client) ([]spi.PricingRate, error) {
	if s == nil || client == nil {
		return DefaultPricingRates(), nil
	}
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, agOfficialPricingURL, nil)
	if err != nil {
		return s.Rates(), err
	}
	req.Header.Set("Accept", "text/markdown")
	resp, err := client.Do(req)
	if err != nil {
		return s.Rates(), err
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return s.Rates(), errors.New(i18n.T("antigravity.officialPricingHTTP", resp.StatusCode))
	}
	parsed := parseOfficialAGPricingMarkdown(string(raw), time.Now().UTC().Format("2006-01-02"))
	if len(parsed) == 0 {
		return s.Rates(), nil
	}
	merged := mergeAGPricingRates(parsed, DefaultPricingRates())
	checkedAt := time.Now().UTC().Format(time.RFC3339)
	s.mu.Lock()
	s.rates, s.checkedAt, s.source, s.status = merged, checkedAt, agOfficialPricingURL, "live"
	rec := pricingDiskRecord{Rates: merged, CheckedAt: s.checkedAt, Source: s.source, Status: s.status}
	s.mu.Unlock()
	if s.dir != "" {
		_ = os.MkdirAll(s.dir, 0o700)
		if b, mErr := json.Marshal(rec); mErr == nil {
			_ = persistence.AtomicWriteFile(filepath.Join(s.dir, "pricing_v1.json"), b, 0o600)
		}
	}
	return merged, nil
}

func parseOfficialAGPricingMarkdown(markdown, verifiedDate string) []spi.PricingRate {
	sections := strings.Split(markdown, "\n## ")
	if len(sections) <= 1 {
		return nil
	}
	var out []spi.PricingRate
	for _, sec := range sections[1:] {
		if rate, ok := parseOfficialPricingSection(sec, verifiedDate); ok {
			out = append(out, rate)
		}
	}
	return out
}

func parseOfficialPricingSection(sec, verifiedDate string) (spi.PricingRate, bool) {
	mID := reAGOfficialModelID.FindStringSubmatch(sec)
	if len(mID) < 2 {
		return spi.PricingRate{}, false
	}
	id := strings.ToLower(strings.TrimSpace(mID[1]))
	if canon := canonicalAGPricingModelID(id); canon != "" {
		id = canon
	}
	for _, skip := range []string{"image", "live", "tts", "embedding", "robotics"} {
		if strings.Contains(id, skip) {
			return spi.PricingRate{}, false
		}
	}
	tabIdx := strings.Index(sec, `tab title="Standard"`)
	if tabIdx < 0 {
		return spi.PricingRate{}, false
	}
	standard := sec[tabIdx:]
	if endIdx := strings.Index(standard, `{% /tab %}`); endIdx >= 0 {
		standard = standard[:endIdx]
	}
	inP := extractMarkdownPrices(standard, "Input price")
	outP := extractMarkdownPrices(standard, "Output price")
	cacheP := extractMarkdownPrices(standard, "Context caching price")
	if len(inP) == 0 || len(outP) == 0 || len(cacheP) == 0 {
		return spi.PricingRate{}, false
	}
	rate := spi.PricingRate{
		Model: id, Input: inP[0], Output: outP[0], Cache: cacheP[0],
		Source: agOfficialPricingURL, VerifiedAt: verifiedDate,
	}
	if fut := reAGFutureStart.FindStringSubmatch(standard); len(fut) == 2 && len(inP) > 1 && len(outP) > 1 && len(cacheP) > 1 {
		if t, err := time.Parse("January 2, 2006", fut[1]); err == nil {
			rate.Until = t.UTC().Format("2006-01-02")
			rate.NextInput, rate.NextOutput, rate.NextCache = inP[1], outP[1], cacheP[1]
		}
	}
	if rate.Until == "" && (len(inP) > 1 || len(outP) > 1 || len(cacheP) > 1) {
		return spi.PricingRate{}, false
	}
	return rate, true
}

func extractMarkdownPrices(standard, label string) []float64 {
	re := regexp.MustCompile(`(?i)\* ` + regexp.QuoteMeta(label) + `[^\n]*\n`)
	loc := re.FindStringIndex(standard)
	if loc == nil {
		return nil
	}
	chunk := standard[loc[1]:]
	if sep := strings.Index(chunk, "\n---"); sep >= 0 {
		chunk = chunk[:sep]
	}
	matches := reAGPriceDollar.FindAllStringSubmatch(chunk, -1)
	vals := make([]float64, 0, len(matches))
	for _, m := range matches {
		if v, err := strconv.ParseFloat(m[1], 64); err == nil {
			vals = append(vals, v)
		}
	}
	return vals
}

type ResolvedSpeed = usage.ResolvedSpeed

func ResolveRequestSpeed(outTok int64, ttftMs, streamingMs, durationMs *float64) ResolvedSpeed {
	return usage.ResolveRequestSpeed(outTok, ttftMs, streamingMs, durationMs)
}

func PositiveElapsedMs(start, end *float64) *float64 {
	if start == nil || end == nil || *end <= *start {
		return nil
	}
	v := *end - *start
	return &v
}

func classifyCheckpoint(payload []byte, status int, hasStatus, hasPayload bool) bool {
	if len(payload) > 0 {
		msg := proto.DecodeMessage(payload)
		if msg.FirstInt(1, 0) > 0 || msg.FirstInt(2, 0) > 0 || len(msg.FirstBytes(3)) > 0 {
			return true
		}
		if s := strings.ToLower(string(payload)); strings.Contains(s, "compact") || strings.Contains(s, "summar") {
			return true
		}
	}
	return hasStatus && !hasPayload && status == 3
}

type StepTiming struct {
	Created   *float64
	Viewable  *float64
	Finished  *float64
	Completed *float64
	Started   *float64
}

type CheckpointRow struct {
	Idx    int
	Status int
	Meta   proto.Message
	Timing StepTiming
}

func ExtractCheckpointEvents(
	db *sql.DB,
	cpRows []CheckpointRow,
	coveredSteps map[int]struct{},
	coveredReqIDs map[string]struct{},
	resolveModel func(stepIdx int, mEnum int64) string,
	conversationID, projName, projPath string,
	hasStatus, hasPayload bool,
) []spi.UsageEvent {
	var out []spi.UsageEvent
	for _, cp := range cpRows {
		if _, covered := coveredSteps[cp.Idx]; covered {
			continue
		}
		if ev, ok := buildCheckpointEvent(db, cp, coveredReqIDs, resolveModel, conversationID, projName, projPath, hasStatus, hasPayload); ok {
			out = append(out, ev)
		}
	}
	return out
}

func buildCheckpointEvent(
	db *sql.DB,
	cp CheckpointRow,
	coveredReqIDs map[string]struct{},
	resolveModel func(stepIdx int, mEnum int64) string,
	conversationID, projName, projPath string,
	hasStatus, hasPayload bool,
) (spi.UsageEvent, bool) {
	u := cp.Meta.Nested(9)
	if len(u) == 0 || (u.FirstInt(2, 0) <= 0 && u.FirstInt(3, 0) <= 0 && u.FirstInt(5, 0) <= 0) {
		u = cp.Meta.Nested(28).Nested(2)
	}
	if len(u) == 0 {
		return spi.UsageEvent{}, false
	}
	inTok, outTok, cacheTok := max(int64(0), u.FirstInt(2, 0)), max(int64(0), u.FirstInt(3, 0)), max(int64(0), u.FirstInt(5, 0))
	if inTok == 0 && outTok == 0 && cacheTok == 0 {
		return spi.UsageEvent{}, false
	}
	reqID := spi.NonEmptyOr(u.FirstString(7), spi.NonEmptyOr(u.FirstString(11), cp.Meta.FirstString(35)))
	if reqID != "" {
		if _, dup := coveredReqIDs[reqID]; dup {
			return spi.UsageEvent{}, false
		}
		coveredReqIDs[reqID] = struct{}{}
	}
	var payload []byte
	if hasPayload {
		_ = db.QueryRow("SELECT step_payload FROM steps WHERE idx = ?", cp.Idx).Scan(&payload)
	}
	kind := "checkpoint"
	if classifyCheckpoint(payload, cp.Status, hasStatus, hasPayload) {
		kind = "compaction"
	}
	startAnchor, endAnchor := cp.Timing.Created, cp.Timing.Completed
	if startAnchor == nil {
		startAnchor = cp.Timing.Started
	}
	if endAnchor == nil {
		endAnchor = cp.Timing.Finished
	}
	durMs := PositiveElapsedMs(startAnchor, endAnchor)
	var tsMs int64
	if startAnchor != nil {
		tsMs = int64(*startAnchor)
	} else if endAnchor != nil {
		tsMs = int64(*endAnchor)
	}
	spd := ResolveRequestSpeed(outTok, nil, nil, durMs)
	hitPct := computeCacheHitPercent(inTok, cacheTok)
	status := "recorded"
	if outTok > 0 {
		status = "success"
	}
	evID := spi.NonEmptyOr(reqID, fmt.Sprintf("checkpoint:%s:%d:%d", conversationID, cp.Idx, tsMs))
	return spi.UsageEvent{
		ID: evID, ConversationID: conversationID, StepIndex: cp.Idx, ProjectName: projName, ProjectPath: projPath,
		TimestampMs: tsMs, Model: resolveModel(cp.Idx, u.FirstInt(1, 0)), Role: kind, Kind: kind,
		InputTokens: inTok, CacheReadTokens: cacheTok, OutputTokens: outTok,
		ThinkingTokens: max(int64(0), u.FirstInt(9, 0)), ResponseTokens: max(int64(0), u.FirstInt(10, 0)),
		CacheHitPercent: hitPct, DurationMs: spd.DurationMs, TPSDurationMs: spd.TPSDurationMs,
		TPS: spd.TPS, WholeTPS: spd.WholeTPS, TPSMode: spd.TPSMode, Status: status,
	}, true
}

func computeCacheHitPercent(inTok, cacheTok int64) *float64 {
	tot := inTok + cacheTok
	if tot <= 0 {
		return nil
	}
	v := math.Round((float64(cacheTok)/float64(tot)*100.0)*10) / 10
	return &v
}
