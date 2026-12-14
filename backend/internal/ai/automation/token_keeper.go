package automation

import (
	"context"
	"strings"
	"time"

	"mote/backend/internal/ai/spi"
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

func (c *Coordinator) runTokenKeepaliveLoop() {
	if c == nil || c.bgCtx == nil {
		return
	}
	startupWait := c.keepaliveStartupWait
	if startupWait <= 0 {
		startupWait = tokenKeeperStartupDelay
	}
	tick := c.keepaliveTick
	if tick <= 0 {
		tick = tokenKeeperTickInterval
	}

	timer := time.NewTimer(startupWait)
	defer timer.Stop()
	select {
	case <-c.bgCtx.Done():
		return
	case <-c.keepaliveWk:
	case <-timer.C:
	}

	for c.bgCtx.Err() == nil {
		c.RunTokenKeepaliveCycle(c.bgCtx)
		timer.Reset(tick)
		select {
		case <-c.bgCtx.Done():
			return
		case <-c.keepaliveWk:
		case <-timer.C:
		}
		timer.Stop()
	}
}

func (c *Coordinator) resetTokenKeepaliveScanSchedule() {
	if c == nil {
		return
	}
	c.keepaliveMu.Lock()
	clear(c.keepaliveNextScan)
	c.keepaliveMu.Unlock()
}

func (c *Coordinator) allowTokenKeepalivePlatformScan(platform string, now time.Time) bool {
	c.keepaliveMu.Lock()
	defer c.keepaliveMu.Unlock()
	next, ok := c.keepaliveNextScan[platform]
	return !ok || !now.Before(next)
}

func (c *Coordinator) markTokenKeepalivePlatformScan(platform string, updatedAny bool, now time.Time) {
	delay := tokenKeeperIdleScanInterval
	if updatedAny {
		delay = tokenKeeperActiveScanInterval
	}
	c.keepaliveMu.Lock()
	if c.keepaliveNextScan == nil {
		c.keepaliveNextScan = make(map[string]time.Time)
	}
	c.keepaliveNextScan[platform] = now.Add(delay)
	c.keepaliveMu.Unlock()
}

func (c *Coordinator) allowTokenKeepaliveAttempt(key string, now time.Time) bool {
	c.keepaliveMu.Lock()
	defer c.keepaliveMu.Unlock()
	next, ok := c.keepaliveNextAttempt[key]
	return !ok || !now.Before(next)
}

func (c *Coordinator) clearTokenKeepaliveBackoff(key string) {
	c.keepaliveMu.Lock()
	delete(c.keepaliveNextAttempt, key)
	c.keepaliveMu.Unlock()
}

func (c *Coordinator) markTokenKeepaliveFailure(key string, backoff time.Duration, now time.Time) {
	if backoff <= 0 {
		backoff = tokenKeeperDefaultFailBackoff
	}
	c.keepaliveMu.Lock()
	if c.keepaliveNextAttempt == nil {
		c.keepaliveNextAttempt = make(map[string]time.Time)
	}
	c.keepaliveNextAttempt[key] = now.Add(backoff)
	c.keepaliveMu.Unlock()
}

// RunTokenKeepaliveCycle 执行一轮全平台后台 OAuth 令牌静默保活（仅处理实现 TokenKeepaliveCapable 且未关闭保活开关的平台）。
func (c *Coordinator) RunTokenKeepaliveCycle(ctx context.Context) bool {
	if c == nil || c.host == nil || c.repo == nil || ctx.Err() != nil {
		return false
	}
	now := time.Now()
	settings := c.repo.GetGlobalSettings(ctx)
	updatedAny := false
	for _, plug := range c.host.AllPlugins() {
		if ctx.Err() != nil {
			break
		}
		keeper := spi.ResolveCapabilities(plug).Auth.TokenKeepalive
		ok := keeper != nil
		if !ok {
			continue
		}
		desc := plug.Descriptor()
		plat := strings.ToLower(strings.TrimSpace(desc.ID))
		if plat == "" {
			continue
		}
		strategy, _ := spi.ResolvePlatformQuotaStrategy(settings, desc)
		if !spi.IsTokenKeepaliveEnabled(strategy) {
			continue
		}
		if !c.allowTokenKeepalivePlatformScan(plat, now) {
			continue
		}
		platUpdated := c.runPlatformTokenKeepalive(ctx, plat, keeper, now)
		c.markTokenKeepalivePlatformScan(plat, platUpdated, time.Now())
		if platUpdated {
			updatedAny = true
		}
	}
	return updatedAny
}

func (c *Coordinator) runPlatformTokenKeepalive(ctx context.Context, plat string, keeper spi.TokenKeepaliveCapable, now time.Time) bool {
	accounts, err := c.repo.ListAccounts(ctx, plat)
	if err != nil || len(accounts) == 0 {
		return false
	}
	activeID := c.repo.GetActiveAccountID(ctx, plat)
	nowMs := now.UnixMilli()
	updatedAny := false
	attempted := 0

	for _, acc := range accounts {
		if ctx.Err() != nil || attempted >= tokenKeeperMaxPerPlatform {
			break
		}
		if acc.Status == "banned" || acc.Status == "disabled" {
			continue
		}
		if !keeper.IsTokenKeepaliveDue(ctx, acc, nowMs) {
			continue
		}
		attemptKey := plat + ":" + acc.ID
		if !c.allowTokenKeepaliveAttempt(attemptKey, now) {
			continue
		}

		res, runErr := c.keepaliveSingleAccount(ctx, plat, acc.ID, activeID, keeper)
		if runErr != nil {
			attempted++
			c.markTokenKeepaliveFailure(attemptKey, res.BackoffAfter, time.Now())
			if c.env != nil && c.env.Log != nil {
				c.env.Log.Warn("ai.token_keeper", "后台 OAuth 令牌保活失败，已进入退避 platform=%s account=%s err=%v", plat, acc.ID, runErr)
			}
			continue
		}
		switch res.Status {
		case spi.TokenKeepaliveDeferred:
			c.clearTokenKeepaliveBackoff(attemptKey)
		case spi.TokenKeepaliveUpdated:
			attempted++
			c.clearTokenKeepaliveBackoff(attemptKey)
			updatedAny = true
			if c.env != nil && c.env.Log != nil {
				c.env.Log.Info("ai.token_keeper", "后台 OAuth 令牌保活成功 platform=%s account=%s", plat, acc.ID)
			}
		default:
			c.clearTokenKeepaliveBackoff(attemptKey)
		}
	}
	if updatedAny {
		c.host.NotifyPlatformChanged(plat)
	}
	return updatedAny
}

func (c *Coordinator) keepaliveSingleAccount(
	ctx context.Context,
	plat, accountID, activeID string,
	keeper spi.TokenKeepaliveCapable,
) (spi.TokenKeepaliveResult, error) {
	if c.env != nil {
		mu := c.env.LockForAccount(plat, accountID)
		mu.Lock()
		defer mu.Unlock()
	}

	latest, found, err := c.repo.GetAccount(ctx, plat, accountID)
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
	if ph, ok := c.host.(accountProxyHost); ok {
		reqCtx = ph.WithAccountProxy(reqCtx, plat, latest.ID)
	}

	isActive := activeID != "" && activeID == latest.ID
	res, keepErr := keeper.KeepaliveToken(reqCtx, latest, isActive, nowMs)
	if res.HasMutation {
		mut := res.Mutation
		if keepErr != nil {
			mut.Quota = nil
		}
		_, _ = c.repo.ApplyAccountMutation(ctx, plat, latest.ID, mut)
	}
	return res, keepErr
}
