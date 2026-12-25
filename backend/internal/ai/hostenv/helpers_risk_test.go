package hostenv

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"motehalo/backend/internal/ai/spi"
)

func TestFirstStringOrNumberAndJSONHelpers(t *testing.T) {
	doc := map[string]any{
		"empty":    "   ",
		"strVal":   "  abc  ",
		"floatInt": float64(9876543210),
		"floatDec": float64(12.5),
		"jsonNum":  json.Number("1234567890123456789"),
		"uintVal":  uint64(42),
		"nanVal":   math.NaN(),
		"tags":     []any{"Alpha", "alpha", "  Beta ", 123, ""},
	}
	if got := FirstStringOrNumber(doc, "empty", "floatInt"); got != "9876543210" {
		t.Fatalf("expected 9876543210, got %q", got)
	}
	if got := FirstStringOrNumber(doc, "nanVal", "jsonNum"); got != "1234567890123456789" {
		t.Fatalf("expected json.Number exact string, got %q", got)
	}
	if got := FirstStringOrNumber(doc, "floatDec"); got != "12.5" {
		t.Fatalf("expected 12.5, got %q", got)
	}
	if got := FirstStringOrNumber(doc, "uintVal"); got != "42" {
		t.Fatalf("expected 42, got %q", got)
	}
	if got := FirstStringOrNumber(doc, "strVal"); got != "abc" {
		t.Fatalf("expected trimmed abc, got %q", got)
	}
	if got := FirstStringOrNumber(nil, "strVal"); got != "" {
		t.Fatalf("expected empty for nil map, got %q", got)
	}

	// Ensure original FirstString ignores numeric fields
	if got := FirstString(doc, "floatInt", "strVal"); got != "abc" {
		t.Fatalf("FirstString should skip numbers and pick strVal, got %q", got)
	}

	tags := ExtractStringSlice(doc, "tags")
	if len(tags) != 2 || tags[0] != "Alpha" || tags[1] != "Beta" {
		t.Fatalf("unexpected deduped tags: %#v", tags)
	}

	if v, ok := AnyFloat(json.Number("3.14")); !ok || math.Abs(v-3.14) > 1e-9 {
		t.Fatalf("AnyFloat(json.Number) = %v, %v", v, ok)
	}
	if v, ok := AnyFloat(" 42.5 "); !ok || v != 42.5 {
		t.Fatalf("AnyFloat(string) = %v, %v", v, ok)
	}
	if _, ok := AnyFloat("not-a-number"); ok {
		t.Fatalf("AnyFloat should fail on invalid string")
	}

	// ParseTimestampMs: seconds vs milliseconds vs RFC3339
	if got := ParseTimestampMs(float64(1700000000)); got != 1700000000000 {
		t.Fatalf("expected sec->ms conversion, got %d", got)
	}
	if got := ParseTimestampMs(int64(1700000000123)); got != 1700000000123 {
		t.Fatalf("expected ms passthrough, got %d", got)
	}
	if got := ParseTimestampMs("2026-01-02T03:04:05Z"); got <= 0 {
		t.Fatalf("expected RFC3339 ms > 0, got %d", got)
	}

	// JWT payload decoding + exp extraction
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"u1","exp":1893456000}`))
	jwt := "eyJhbGciOiJub25lIn0." + payload + ".sig"
	if exp := JWTExpUnix(jwt); exp != 1893456000 {
		t.Fatalf("expected JWT exp 1893456000, got %d", exp)
	}
	if DecodeJWTPayload("broken") != nil {
		t.Fatalf("expected nil on broken jwt")
	}

	if !IsAccountStatusBanned("active", "Account TEMPORARILY_SUSPENDED") {
		t.Fatalf("expected suspended reason to flag banned")
	}
	if IsAccountStatusBanned("active", "ok") {
		t.Fatalf("active/ok should not flag banned")
	}
}

func TestRiskGuardStateBackoffAndCooldowns(t *testing.T) {
	rg := NewRiskGuardState()
	now := time.Now()

	// Fresh account is allowed
	if ok, reason := rg.CanAutoRefreshAccount("alpha", "a1", now); !ok || reason != "" {
		t.Fatalf("expected initial auto refresh allowed, got ok=%v reason=%q", ok, reason)
	}
	rg.MarkAutoRefreshAttempt("alpha", "a1", now)
	if ok, reason := rg.CanAutoRefreshAccount("alpha", "a1", now.Add(time.Minute)); ok || reason != "min_interval" {
		t.Fatalf("expected min_interval block, got ok=%v reason=%q", ok, reason)
	}
	if ok, _ := rg.CanAutoRefreshAccount("alpha", "a1", now.Add(MinAutoAccountRefreshInterval+time.Second)); !ok {
		t.Fatalf("expected allowed after MinAutoAccountRefreshInterval")
	}

	// Foreground cooldown
	rg.MarkForegroundRefreshAttempt("alpha", "a1", now)
	if ok, reason := rg.CanForegroundRefreshAccount("alpha", "a1", now.Add(10*time.Second)); ok || reason != "foreground_cooldown" {
		t.Fatalf("expected foreground_cooldown, got ok=%v reason=%q", ok, reason)
	}
	if ok, _ := rg.CanForegroundRefreshAccount("alpha", "a1", now.Add(MinForegroundActiveRefreshInterval+time.Second)); !ok {
		t.Fatalf("expected foreground allowed after cooldown")
	}

	// Exponential backoff: 2m -> 5m -> 15m -> 30m cap, plus Retry-After override
	d1 := rg.RecordRateLimitOrRisk("alpha", "a1", 0, "http_429", false)
	d2 := rg.RecordRateLimitOrRisk("alpha", "a1", 0, "http_429", false)
	d3 := rg.RecordRateLimitOrRisk("alpha", "a1", 20*time.Minute, "http_429", true)
	d4 := rg.RecordRateLimitOrRisk("alpha", "a1", 2*time.Hour, "http_429", false)
	if d1 != 2*time.Minute || d2 != 5*time.Minute || d3 != 20*time.Minute || d4 != MaxRiskBackoffDuration {
		t.Fatalf("unexpected backoff progression: %v, %v, %v, %v", d1, d2, d3, d4)
	}

	// Platform-wide backoff should block sibling account a2 on auto/foreground refresh,
	// while AccountBackoffRemaining only reflects the target account's own rate-limit backoff.
	if ok, reason := rg.CanAutoRefreshAccount("alpha", "a2", time.Now()); ok || reason != "http_429" {
		t.Fatalf("expected platformWide backoff to block sibling a2, got ok=%v reason=%q", ok, reason)
	}
	if rem, _ := rg.AccountBackoffRemaining("alpha", "a2", time.Now()); rem != 0 {
		t.Fatalf("expected sibling a2 AccountBackoffRemaining=0, got %v", rem)
	}
	if rem, reason := rg.AccountBackoffRemaining("alpha", "a1", time.Now()); rem <= 0 || reason != "http_429" {
		t.Fatalf("expected a1 AccountBackoffRemaining>0 with reason http_429, got rem=%v reason=%q", rem, reason)
	}
	// Clear resets both account and platform backoff
	rg.ClearAccountBackoff("alpha", "a1")
	if ok, reason := rg.CanAutoRefreshAccount("alpha", "a2", time.Now()); !ok {
		t.Fatalf("expected sibling unblocked after clear, got reason=%q", reason)
	}
	if rem, _ := rg.AccountBackoffRemaining("alpha", "a1", time.Now()); rem != 0 {
		t.Fatalf("expected a1 AccountBackoffRemaining=0 after clear, got %v", rem)
	}
	rg.MarkForegroundRefreshAttempt("alpha", "a2", time.Now())
	if rem, _ := rg.AccountBackoffRemaining("alpha", "a2", time.Now()); rem != 0 {
		t.Fatalf("expected foreground_cooldown not to trigger AccountBackoffRemaining, got %v", rem)
	}

	// Retry-After header parsing (seconds & HTTP-date)
	h := http.Header{}
	h.Set("Retry-After", "90")
	if dur := ParseRetryAfterDuration(h); dur != 90*time.Second {
		t.Fatalf("expected 90s Retry-After, got %v", dur)
	}
	futureDate := time.Now().Add(45 * time.Second).UTC().Format(http.TimeFormat)
	h.Set("Retry-After", futureDate)
	if dur := ParseRetryAfterDuration(h); dur < 30*time.Second || dur > 50*time.Second {
		t.Fatalf("expected ~45s HTTP-date Retry-After, got %v", dur)
	}
}

func TestAccountRefreshFlightSingleflightAndCancel(t *testing.T) {
	flight := NewAccountRefreshFlight()
	var calls atomic.Int32
	gate := make(chan struct{})
	started := make(chan struct{})

	const workers = 5
	errs := make([]error, workers)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		errs[0] = flight.Do(context.Background(), "Alpha:Acc1", func() error {
			calls.Add(1)
			close(started)
			<-gate
			return errors.New("upstream_boom")
		})
	}()

	// Wait until leader has registered the flight entry before launching followers
	<-started
	for i := 1; i < workers; i++ {
		idx := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[idx] = flight.Do(context.Background(), "alpha:acc1", func() error {
				calls.Add(1)
				return nil
			})
		}()
	}
	time.Sleep(30 * time.Millisecond)

	// Cancelled waiter returns context.Canceled immediately without executing fn
	cancelCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := flight.Do(cancelCtx, "alpha:acc1", func() error {
		t.Error("cancelled waiter should not execute fn")
		return nil
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled for cancelled waiter, got %v", err)
	}

	close(gate)
	wg.Wait()

	if calls.Load() != 1 {
		t.Fatalf("expected singleflight fn to run exactly once, ran %d times", calls.Load())
	}
	for i, err := range errs {
		if err == nil || err.Error() != "upstream_boom" {
			t.Fatalf("worker %d got unexpected err: %v", i, err)
		}
	}
}

func TestBuildStandardSummarySkipsIneligibleAutoAccounts(t *testing.T) {
	accs := []spi.StoredAccount{
		{ID: "active"},
		{ID: "apikey-high"},
		{ID: "pro-eligible"},
	}
	sum := BuildStandardSummary("demo", accs, "active", func(a spi.StoredAccount) spi.AccountProjection {
		switch a.ID {
		case "active":
			return spi.AccountProjection{ID: a.ID, Health: "healthy", Score: 20, CanSwitch: true, EligibleForAuto: true}
		case "apikey-high":
			return spi.AccountProjection{ID: a.ID, Health: "healthy", Score: 99, CanSwitch: true, EligibleForAuto: false}
		default:
			return spi.AccountProjection{ID: a.ID, Health: "healthy", Score: 75, CanSwitch: true, EligibleForAuto: true}
		}
	})
	if sum.Recommended == nil || sum.Recommended.ID != "pro-eligible" {
		t.Fatalf("expected pro-eligible recommended, got %#v", sum.Recommended)
	}
}
