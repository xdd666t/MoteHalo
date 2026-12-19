package automation

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"motehalo/backend/internal/ai/spi"
)

func allowsAutomaticRefresh(strategy spi.QuotaRefreshStrategySettings, desc spi.PlatformDescriptor, now time.Time) bool {
	return spi.IsPlatformAutoRefreshEnabledForDescriptor(strategy, desc) && !spi.IsTimeInQuietHours(strategy, now)
}

func liveProjectionEnabled(strategy spi.QuotaRefreshStrategySettings, platform string) bool {
	return strategy.Mode != "manual_only" && spi.IsPlatformLiveProjectionEnabled(strategy, platform)
}

type platformRefreshSchedule struct {
	lastRun time.Time
	running bool
}

func (s *platformRefreshSchedule) next(now time.Time, interval time.Duration) time.Time {
	if s.lastRun.IsZero() {
		s.lastRun = now
	}
	return s.lastRun.Add(interval)
}

type refreshInterval func(spi.PlatformPlugin, spi.QuotaRefreshStrategySettings) time.Duration

// Each loop owns its deadlines. A slow platform job never holds the timer
// or delays another platform, and settings wakeups preserve elapsed time.
func (c *Coordinator) runPlatformRefreshLoop(wake chan struct{}, interval refreshInterval, run func(context.Context, spi.PlatformPlugin)) {
	ctx := c.bgCtx
	schedules := make(map[string]*platformRefreshSchedule)
	completed := make(chan string)
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	defer timer.Stop()

	for ctx.Err() == nil {
		now := time.Now()
		wait := time.Hour
		settings := c.repo.GetGlobalSettings(ctx)
		for _, plug := range c.host.AllPlugins() {
			desc := plug.Descriptor()
			strategy, _ := spi.ResolvePlatformQuotaStrategy(settings, desc)
			every := interval(plug, strategy)
			schedule := schedules[desc.ID]
			if schedule != nil && schedule.running {
				continue
			}
			if every <= 0 {
				delete(schedules, desc.ID)
				continue
			}
			if schedule == nil {
				schedule = &platformRefreshSchedule{}
				schedules[desc.ID] = schedule
			}
			due := schedule.next(now, every)
			if !now.Before(due) {
				schedule.lastRun = now
				schedule.running = true
				c.spawn(func() {
					run(ctx, plug)
					select {
					case completed <- desc.ID:
					case <-ctx.Done():
					}
				})
				continue
			}
			wait = min(wait, due.Sub(now))
		}
		timer.Reset(wait)
		select {
		case <-ctx.Done():
		case <-wake:
		case id := <-completed:
			if s := schedules[id]; s != nil {
				s.running = false
			}
		case <-timer.C:
		}
		timer.Stop()
	}
}

func (c *Coordinator) runFullRefreshLoop() {
	c.runPlatformRefreshLoop(c.schedWake, func(plug spi.PlatformPlugin, strategy spi.QuotaRefreshStrategySettings) time.Duration {
		if !spi.IsPlatformAutoRefreshEnabledForDescriptor(strategy, plug.Descriptor()) {
			return 0
		}
		return time.Duration(strategy.AutoRefreshMinutes) * time.Minute
	}, func(ctx context.Context, plug spi.PlatformPlugin) {
		c.refreshAutomatically(ctx, plug, spi.RefreshSourceBackground)
	})
}

func (c *Coordinator) runActiveRefreshLoop() {
	c.runPlatformRefreshLoop(c.activeWake, func(plug spi.PlatformPlugin, strategy spi.QuotaRefreshStrategySettings) time.Duration {
		if !spi.IsPlatformAutoRefreshEnabledForDescriptor(strategy, plug.Descriptor()) {
			return 0
		}
		return time.Duration(strategy.ActiveRefreshMinutes) * time.Minute
	}, func(ctx context.Context, plug spi.PlatformPlugin) {
		c.refreshAutomatically(ctx, plug, spi.RefreshSourceActiveOnly)
	})
}

func (c *Coordinator) runLiveQuotaLoop() {
	c.runPlatformRefreshLoop(c.liveWk, func(plug spi.PlatformPlugin, strategy spi.QuotaRefreshStrategySettings) time.Duration {
		if spi.ResolveCapabilities(plug).LiveQuota.Projector == nil || strategy.Mode == "manual_only" {
			return 0
		}
		return time.Duration(strategy.LocalPollSeconds) * time.Second
	}, func(ctx context.Context, plug spi.PlatformPlugin) {
		c.processLiveQuotaForPlatform(ctx, plug, spi.ResolveCapabilities(plug).LiveQuota.Projector, time.Now().UnixMilli())
	})
}

// RefreshActiveOnForeground refreshes eligible active accounts in parallel.
func (c *Coordinator) RefreshActiveOnForeground(ctx context.Context, scope string) int {
	if c == nil || c.host == nil || c.repo == nil {
		return 0
	}
	return c.refreshAutomaticScope(ctx, strings.ToLower(strings.TrimSpace(scope)), spi.RefreshSourceForeground)
}

func (c *Coordinator) RefreshActiveAccountsOnly(ctx context.Context) {
	c.refreshAutomaticScope(ctx, "", spi.RefreshSourceActiveOnly)
}

func (c *Coordinator) RefreshAllBackground(ctx context.Context) {
	c.refreshAutomaticScope(ctx, "", spi.RefreshSourceBackground)
}

func (c *Coordinator) refreshAutomaticScope(ctx context.Context, scope, source string) int {
	var wg sync.WaitGroup
	var refreshed atomic.Int64
	for _, plug := range c.host.AllPlugins() {
		if scope != "" && scope != "all" && scope != plug.Descriptor().ID {
			continue
		}
		wg.Go(func() {
			if c.refreshAutomatically(ctx, plug, source) {
				refreshed.Add(1)
			}
		})
	}
	wg.Wait()
	return int(refreshed.Load())
}

func (c *Coordinator) refreshAutomatically(ctx context.Context, plug spi.PlatformPlugin, source string) bool {
	desc := plug.Descriptor()
	settings := c.repo.GetGlobalSettings(ctx)
	strategy, _ := spi.ResolvePlatformQuotaStrategy(settings, desc)
	now := time.Now()
	if !allowsAutomaticRefresh(strategy, desc, now) ||
		(source == spi.RefreshSourceForeground && !strategy.ForegroundRefreshEnabled) {
		return false
	}
	// Preserve the old local-first behavior for legacy scheduled settings.
	if source == spi.RefreshSourceBackground && strategy.Mode == "local_first" {
		if strategy.ActiveRefreshMinutes <= 0 {
			return false
		}
		source = spi.RefreshSourceActiveOnly
	}
	ctx = spi.WithQuotaOnlyRefresh(spi.WithAutoRefreshSource(ctx, source))
	if source == spi.RefreshSourceBackground {
		c.refreshBackgroundPool(ctx, plug, now)
		return false
	}
	active := c.repo.GetActiveAccountID(ctx, desc.ID)
	if active == "" {
		return false
	}
	account, found, err := c.repo.GetAccount(ctx, desc.ID, active)
	if err != nil || !found {
		return false
	}
	if _, ok := c.automaticRefreshTarget(ctx, plug, account, now); !ok {
		return false
	}
	err = c.host.RefreshAccount(ctx, desc.ID, active, false)
	c.afterGuardRefresh(ctx, desc.ID, active, err)
	return err == nil
}

func (c *Coordinator) refreshBackgroundPool(ctx context.Context, plug spi.PlatformPlugin, now time.Time) {
	plat := plug.Descriptor().ID
	accounts, err := c.repo.ListAccounts(ctx, plat)
	if err != nil {
		return
	}
	targets := make([]RefreshTarget, 0, len(accounts))
	for _, account := range accounts {
		if target, ok := c.automaticRefreshTarget(ctx, plug, account, now); ok {
			targets = append(targets, target)
		}
	}
	c.RunRefreshTargetsSync(ctx, "", "background", targets, false, true)
}

func (c *Coordinator) automaticRefreshTarget(ctx context.Context, plug spi.PlatformPlugin, account spi.StoredAccount, now time.Time) (RefreshTarget, bool) {
	if account.RequiresReauth || account.Status == "banned" || account.Status == "disabled" {
		return RefreshTarget{}, false
	}
	projected := plug.ProjectAccount(account, now.UnixMilli())
	if !projected.CanRefresh {
		return RefreshTarget{}, false
	}
	if filter := spi.ResolveCapabilities(plug).Meta.RefreshFilter; filter != nil && !filter.ShouldAutoRefreshAccount(ctx, account, false) {
		return RefreshTarget{}, false
	}
	plat := plug.Descriptor().ID
	if c.env != nil && c.env.RiskGuard != nil {
		guard := c.env.RiskGuard
		if spi.AutoRefreshSource(ctx) == spi.RefreshSourceForeground {
			if ok, _ := guard.CanForegroundRefreshAccount(plat, account.ID, now); !ok {
				return RefreshTarget{}, false
			}
			guard.MarkForegroundRefreshAttempt(plat, account.ID, now)
		} else {
			if ok, _ := guard.CanAutoRefreshAccount(plat, account.ID, now); !ok {
				return RefreshTarget{}, false
			}
			guard.MarkAutoRefreshAttempt(plat, account.ID, now)
		}
	}
	return RefreshTarget{Platform: plat, AccountID: account.ID, Label: spi.NonEmptyOr(projected.Title, account.Identity)}, true
}
