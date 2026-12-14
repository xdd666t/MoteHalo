package hostenv

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	MinAutoAccountRefreshInterval      = 5 * time.Minute
	MinForegroundActiveRefreshInterval = 60 * time.Second
	MinAdaptiveGuardRefreshInterval    = 30 * time.Second
	MaxRiskBackoffDuration             = 30 * time.Minute
)

type RiskCooldownEntry struct {
	Until       time.Time
	Consecutive int
	Reason      string
}

type RiskGuardState struct {
	mu                sync.Mutex
	accountCooldown   map[string]RiskCooldownEntry
	platformBackoff   map[string]RiskCooldownEntry
	lastAutoRefresh   map[string]time.Time
	lastForegroundRef map[string]time.Time
	lastAdaptiveGuard map[string]time.Time
}

func NewRiskGuardState() *RiskGuardState {
	return &RiskGuardState{
		accountCooldown:   make(map[string]RiskCooldownEntry),
		platformBackoff:   make(map[string]RiskCooldownEntry),
		lastAutoRefresh:   make(map[string]time.Time),
		lastForegroundRef: make(map[string]time.Time),
		lastAdaptiveGuard: make(map[string]time.Time),
	}
}

func (g *RiskGuardState) accountKey(platformID, accountID string) string {
	return strings.ToLower(strings.TrimSpace(platformID)) + ":" + strings.TrimSpace(accountID)
}

func (g *RiskGuardState) CanAutoRefreshAccount(platformID, accountID string, now time.Time) (bool, string) {
	if g == nil {
		return true, ""
	}
	plat := strings.ToLower(strings.TrimSpace(platformID))
	key := g.accountKey(plat, accountID)
	g.mu.Lock()
	defer g.mu.Unlock()

	if p, ok := g.platformBackoff[plat]; ok && now.Before(p.Until) {
		return false, p.Reason
	}
	if a, ok := g.accountCooldown[key]; ok && now.Before(a.Until) {
		return false, a.Reason
	}
	if last, ok := g.lastAutoRefresh[key]; ok && now.Sub(last) < MinAutoAccountRefreshInterval {
		return false, "min_interval"
	}
	return true, ""
}

func (g *RiskGuardState) MarkAutoRefreshAttempt(platformID, accountID string, now time.Time) {
	if g == nil {
		return
	}
	key := g.accountKey(platformID, accountID)
	g.mu.Lock()
	g.lastAutoRefresh[key] = now
	g.mu.Unlock()
}

func (g *RiskGuardState) CanForegroundRefreshAccount(platformID, accountID string, now time.Time) (bool, string) {
	if g == nil {
		return true, ""
	}
	plat := strings.ToLower(strings.TrimSpace(platformID))
	key := g.accountKey(plat, accountID)
	g.mu.Lock()
	defer g.mu.Unlock()

	if p, ok := g.platformBackoff[plat]; ok && now.Before(p.Until) {
		return false, p.Reason
	}
	if a, ok := g.accountCooldown[key]; ok && now.Before(a.Until) {
		return false, a.Reason
	}
	if last, ok := g.lastForegroundRef[key]; ok && now.Sub(last) < MinForegroundActiveRefreshInterval {
		return false, "foreground_cooldown"
	}
	return true, ""
}

func (g *RiskGuardState) MarkForegroundRefreshAttempt(platformID, accountID string, now time.Time) {
	if g == nil {
		return
	}
	key := g.accountKey(platformID, accountID)
	g.mu.Lock()
	g.lastForegroundRef[key] = now
	g.mu.Unlock()
}

// CanAdaptiveGuardRefresh 检查自适应自动切号守卫是否允许执行活跃号刷新：
// 严格遵守平台级与账号级限流退避（429/风控绝不旁路），允许在低额临界区下探至 30s 间隔。
func (g *RiskGuardState) CanAdaptiveGuardRefresh(platformID, accountID string, now time.Time, minInterval time.Duration) (bool, string) {
	if g == nil {
		return true, ""
	}
	if minInterval < MinAdaptiveGuardRefreshInterval {
		minInterval = MinAdaptiveGuardRefreshInterval
	}
	plat := strings.ToLower(strings.TrimSpace(platformID))
	key := g.accountKey(plat, accountID)
	g.mu.Lock()
	defer g.mu.Unlock()

	if p, ok := g.platformBackoff[plat]; ok && now.Before(p.Until) {
		return false, p.Reason
	}
	if a, ok := g.accountCooldown[key]; ok && now.Before(a.Until) {
		return false, a.Reason
	}
	if last, ok := g.lastAdaptiveGuard[key]; ok && now.Sub(last) < minInterval {
		return false, "adaptive_guard_interval"
	}
	return true, ""
}

func (g *RiskGuardState) MarkAdaptiveGuardRefresh(platformID, accountID string, now time.Time) {
	if g == nil {
		return
	}
	key := g.accountKey(platformID, accountID)
	g.mu.Lock()
	g.lastAdaptiveGuard[key] = now
	g.mu.Unlock()
}

// AccountBackoffRemaining 返回指定账号自身因 429/风控触发的退避剩余时长与原因；
// 不受前台自动刷新 60s 防抖（foreground_cooldown）或同平台其他账号退避的影响，供用户显式单账号操作校验。
func (g *RiskGuardState) AccountBackoffRemaining(platformID, accountID string, now time.Time) (time.Duration, string) {
	if g == nil {
		return 0, ""
	}
	key := g.accountKey(platformID, accountID)
	g.mu.Lock()
	defer g.mu.Unlock()
	if a, ok := g.accountCooldown[key]; ok && now.Before(a.Until) {
		return a.Until.Sub(now), a.Reason
	}
	return 0, ""
}

func (g *RiskGuardState) RecordRateLimitOrRisk(platformID, accountID string, retryAfter time.Duration, reason string, platformWide bool) time.Duration {
	if g == nil {
		return 0
	}
	plat := strings.ToLower(strings.TrimSpace(platformID))
	key := g.accountKey(plat, accountID)
	now := time.Now()

	g.mu.Lock()
	defer g.mu.Unlock()

	cur := g.accountCooldown[key]
	cur.Consecutive++
	backoff := CalcExponentialBackoff(cur.Consecutive, retryAfter)
	cur.Until = now.Add(backoff)
	if strings.TrimSpace(reason) == "" {
		cur.Reason = "rate_limited"
	} else {
		cur.Reason = strings.TrimSpace(reason)
	}
	g.accountCooldown[key] = cur

	if platformWide {
		pCur := g.platformBackoff[plat]
		pCur.Consecutive++
		pDur := CalcExponentialBackoff(pCur.Consecutive, retryAfter)
		pCur.Until = now.Add(pDur)
		pCur.Reason = cur.Reason
		g.platformBackoff[plat] = pCur
	}
	return backoff
}

func (g *RiskGuardState) ClearAccountBackoff(platformID, accountID string) {
	if g == nil {
		return
	}
	plat := strings.ToLower(strings.TrimSpace(platformID))
	key := g.accountKey(plat, accountID)
	g.mu.Lock()
	delete(g.accountCooldown, key)
	delete(g.platformBackoff, plat)
	g.mu.Unlock()
}

func CalcExponentialBackoff(consecutive int, retryAfter time.Duration) time.Duration {
	var base time.Duration
	switch {
	case consecutive <= 1:
		base = 2 * time.Minute
	case consecutive == 2:
		base = 5 * time.Minute
	case consecutive == 3:
		base = 15 * time.Minute
	default:
		base = MaxRiskBackoffDuration
	}
	if retryAfter > base {
		base = retryAfter
	}
	if base > MaxRiskBackoffDuration {
		base = MaxRiskBackoffDuration
	}
	return base
}

func ParseRetryAfterDuration(h http.Header) time.Duration {
	if h == nil {
		return 0
	}
	raw := strings.TrimSpace(h.Get("Retry-After"))
	if raw == "" {
		return 0
	}
	if secs, err := strconv.Atoi(raw); err == nil && secs > 0 {
		return time.Duration(secs) * time.Second
	}
	if t, err := http.ParseTime(raw); err == nil {
		if d := time.Until(t); d > 0 {
			return d
		}
	}
	return 0
}

func CryptoRandIntn(n int) int {
	if n <= 1 {
		return 0
	}
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return int(time.Now().UnixNano() % int64(n))
	}
	return int(binary.LittleEndian.Uint64(buf[:]) % uint64(n))
}

func SleepWithJitter(ctx context.Context, isolatedHost bool, minMs, maxMs int) bool {
	if isolatedHost || maxMs <= 0 {
		return true
	}
	if minMs < 0 {
		minMs = 0
	}
	delayMs := minMs
	if maxMs > minMs {
		delayMs += CryptoRandIntn(maxMs - minMs + 1)
	}
	if delayMs <= 0 {
		return true
	}
	timer := time.NewTimer(time.Duration(delayMs) * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

type refreshFlightCall struct {
	done chan struct{}
	err  error
}

type AccountRefreshFlight struct {
	mu    sync.Mutex
	calls map[string]*refreshFlightCall
}

func NewAccountRefreshFlight() *AccountRefreshFlight {
	return &AccountRefreshFlight{
		calls: make(map[string]*refreshFlightCall),
	}
}

func (f *AccountRefreshFlight) Do(ctx context.Context, key string, fn func() error) error {
	if f == nil {
		return fn()
	}
	normKey := strings.ToLower(strings.TrimSpace(key))
	f.mu.Lock()
	if existing, ok := f.calls[normKey]; ok {
		f.mu.Unlock()
		select {
		case <-existing.done:
			return existing.err
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	call := &refreshFlightCall{done: make(chan struct{})}
	f.calls[normKey] = call
	f.mu.Unlock()

	defer func() {
		f.mu.Lock()
		delete(f.calls, normKey)
		f.mu.Unlock()
		close(call.done)
	}()

	call.err = fn()
	return call.err
}
