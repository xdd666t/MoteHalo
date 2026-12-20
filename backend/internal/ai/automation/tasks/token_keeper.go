package tasks

import (
	"context"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/store"
	"motehalo/backend/internal/core/i18n"
)

const (
	tokenKeeperStartupDelay       = 5 * time.Minute
	tokenKeeperTickInterval       = 60 * time.Second
	tokenKeeperIdleScanInterval   = 10 * time.Minute
	tokenKeeperActiveScanInterval = 60 * time.Second
	tokenKeeperMaxPerPlatform     = 3
	tokenKeeperDefaultFailBackoff = 15 * time.Minute
	tokenKeeperRequestTimeout     = 30 * time.Second
)

type accountProxyHost interface {
	WithAccountProxy(ctx context.Context, platformID, accountID string) context.Context
}

// TokenKeeper 负责后台静默 OAuth 令牌保活调度。
type TokenKeeper struct {
	repo   *store.Repository
	env    *hostenv.Env
	hostFn func() HostPort
	bgCtx  context.Context
	wakeCh chan struct{}

	mu          sync.Mutex
	nextAttempt map[string]time.Time
	nextScan    map[string]time.Time
	startupWait time.Duration
	tick        time.Duration
}

func NewTokenKeeper(repo *store.Repository, env *hostenv.Env, hostFn func() HostPort, bgCtx context.Context) *TokenKeeper {
	return &TokenKeeper{
		repo:        repo,
		env:         env,
		hostFn:      hostFn,
		bgCtx:       bgCtx,
		wakeCh:      make(chan struct{}, 1),
		nextAttempt: make(map[string]time.Time),
		nextScan:    make(map[string]time.Time),
		startupWait: tokenKeeperStartupDelay,
		tick:        tokenKeeperTickInterval,
	}
}

func (k *TokenKeeper) currentHost() HostPort {
	if k == nil || k.hostFn == nil {
		return nil
	}
	return k.hostFn()
}

func (k *TokenKeeper) WakeTokenKeepalive() {
	if k == nil {
		return
	}
	k.ResetTokenKeepaliveScanSchedule()
	wakeChan(k.wakeCh)
}

func (k *TokenKeeper) RunTokenKeepaliveLoop() {
	if k == nil || k.bgCtx == nil {
		return
	}
	startupWait := k.startupWait
	if startupWait <= 0 {
		startupWait = tokenKeeperStartupDelay
	}
	tick := k.tick
	if tick <= 0 {
		tick = tokenKeeperTickInterval
	}

	timer := time.NewTimer(startupWait)
	defer timer.Stop()
	select {
	case <-k.bgCtx.Done():
		return
	case <-k.wakeCh:
	case <-timer.C:
	}

	for k.bgCtx.Err() == nil {
		k.RunTokenKeepaliveCycle(k.bgCtx)
		timer.Reset(tick)
		select {
		case <-k.bgCtx.Done():
			return
		case <-k.wakeCh:
		case <-timer.C:
		}
		timer.Stop()
	}
}

func (k *TokenKeeper) ResetTokenKeepaliveScanSchedule() {
	if k == nil {
		return
	}
	k.mu.Lock()
	clear(k.nextScan)
	k.mu.Unlock()
}

func (k *TokenKeeper) allowPlatformScan(platform string, now time.Time) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	next, ok := k.nextScan[platform]
	return !ok || !now.Before(next)
}

func (k *TokenKeeper) markPlatformScan(platform string, updatedAny bool, now time.Time) {
	delay := tokenKeeperIdleScanInterval
	if updatedAny {
		delay = tokenKeeperActiveScanInterval
	}
	k.mu.Lock()
	if k.nextScan == nil {
		k.nextScan = make(map[string]time.Time)
	}
	k.nextScan[platform] = now.Add(delay)
	k.mu.Unlock()
}

func (k *TokenKeeper) allowAttempt(key string, now time.Time) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	next, ok := k.nextAttempt[key]
	return !ok || !now.Before(next)
}

func (k *TokenKeeper) clearBackoff(key string) {
	k.mu.Lock()
	delete(k.nextAttempt, key)
	k.mu.Unlock()
}

func (k *TokenKeeper) markFailure(key string, backoff time.Duration, now time.Time) {
	if backoff <= 0 {
		backoff = tokenKeeperDefaultFailBackoff
	}
	k.mu.Lock()
	if k.nextAttempt == nil {
		k.nextAttempt = make(map[string]time.Time)
	}
	k.nextAttempt[key] = now.Add(backoff)
	k.mu.Unlock()
}

// RunTokenKeepaliveCycle 执行一轮全平台后台 OAuth 令牌静默保活（仅处理实现 TokenKeepaliveCapable 且未关闭保活开关的平台）。
func (k *TokenKeeper) RunTokenKeepaliveCycle(ctx context.Context) bool {
	host := k.currentHost()
	if k == nil || host == nil || k.repo == nil || ctx.Err() != nil {
		return false
	}
	now := time.Now()
	settings := k.repo.GetGlobalSettings(ctx)
	updatedAny := false
	for _, plug := range host.AllPlugins() {
		if ctx.Err() != nil {
			break
		}
		keeper := spi.ResolveCapabilities(plug).Auth.TokenKeepalive
		if keeper == nil {
			continue
		}
		desc := plug.Descriptor()
		plat := strings.ToLower(strings.TrimSpace(desc.ID))
		if plat == "" {
			continue
		}
		strategy, _ := spi.ResolvePlatformQuotaStrategy(settings, desc)
		if !spi.IsTokenKeepaliveEnabled(strategy) || !k.allowPlatformScan(plat, now) {
			continue
		}
		platUpdated := k.runPlatformTokenKeepalive(ctx, host, plat, keeper, now)
		k.markPlatformScan(plat, platUpdated, time.Now())
		if platUpdated {
			updatedAny = true
		}
	}
	return updatedAny
}

func (k *TokenKeeper) runPlatformTokenKeepalive(ctx context.Context, host HostPort, plat string, keeper spi.TokenKeepaliveCapable, now time.Time) bool {
	accounts, err := k.repo.ListAccounts(ctx, plat)
	if err != nil || len(accounts) == 0 {
		return false
	}
	activeID := k.repo.GetActiveAccountID(ctx, plat)
	nowMs := now.UnixMilli()
	updatedAny := false
	attempted := 0

	for _, acc := range accounts {
		if ctx.Err() != nil || attempted >= tokenKeeperMaxPerPlatform {
			break
		}
		if acc.Status == "banned" || acc.Status == "disabled" || !keeper.IsTokenKeepaliveDue(ctx, acc, nowMs) {
			continue
		}
		attemptKey := plat + ":" + acc.ID
		if !k.allowAttempt(attemptKey, now) {
			continue
		}
		res, runErr := k.keepaliveSingleAccount(ctx, host, plat, acc.ID, activeID, keeper)
		if runErr != nil {
			attempted++
			k.markFailure(attemptKey, res.BackoffAfter, time.Now())
			if k.env != nil && k.env.Log != nil {
				k.env.Log.Warn("ai.token_keeper", "%s", i18n.T("ai.automation.tkFailLog", i18n.Vars{"plat": plat, "acc": acc.ID, "err": runErr}))
			}
			continue
		}
		k.clearBackoff(attemptKey)
		if res.Status == spi.TokenKeepaliveUpdated {
			attempted++
			updatedAny = true
			if k.env != nil && k.env.Log != nil {
				k.env.Log.Info("ai.token_keeper", "%s", i18n.T("ai.automation.tkOKLog", i18n.Vars{"plat": plat, "acc": acc.ID}))
			}
		}
	}
	if updatedAny {
		host.NotifyPlatformChanged(plat)
	}
	return updatedAny
}

func (k *TokenKeeper) keepaliveSingleAccount(
	ctx context.Context,
	host HostPort,
	plat, accountID, activeID string,
	keeper spi.TokenKeepaliveCapable,
) (spi.TokenKeepaliveResult, error) {
	if k.env != nil {
		mu := k.env.LockForAccount(plat, accountID)
		mu.Lock()
		defer mu.Unlock()
	}
	latest, found, err := k.repo.GetAccount(ctx, plat, accountID)
	if err != nil || !found {
		return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUnchanged}, err
	}
	if latest.Status == "banned" || latest.Status == "disabled" {
		return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUnchanged}, nil
	}
	nowMs := time.Now().UnixMilli()
	if !keeper.IsTokenKeepaliveDue(ctx, latest, nowMs) {
		return spi.TokenKeepaliveResult{Status: spi.TokenKeepaliveUnchanged}, nil
	}

	reqCtx, cancel := context.WithTimeout(ctx, tokenKeeperRequestTimeout)
	defer cancel()
	if ph, ok := host.(accountProxyHost); ok {
		reqCtx = ph.WithAccountProxy(reqCtx, plat, latest.ID)
	}
	isActive := activeID != "" && activeID == latest.ID
	res, keepErr := keeper.KeepaliveToken(reqCtx, latest, isActive, nowMs)
	if res.HasMutation {
		mut := res.Mutation
		if keepErr != nil {
			mut.Quota = nil
		}
		_, _ = k.repo.ApplyAccountMutation(ctx, plat, latest.ID, mut)
	}
	return res, keepErr
}
