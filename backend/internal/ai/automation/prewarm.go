package automation

import (
	"context"
	"strings"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

const (
	prewarmFreshTTLMs       = 5 * 60 * 1000
	prewarmMinRetryGapMs    = 90 * 1000
	prewarmQuotaStaleMs     = 10 * 60 * 1000
	prewarmMaxCandidatesTry = 2
)

type prewarmEntry struct {
	ready         bool
	warmedAtMs    int64
	lastAttemptMs int64
}

func (c *Coordinator) getPrewarmInfo(platformID, accountID string, nowMs int64) (ready bool, warmedAtMs int64) {
	if c == nil {
		return false, 0
	}
	key := strings.ToLower(strings.TrimSpace(platformID)) + ":" + accountID
	c.prewarmMu.Lock()
	ent, ok := c.prewarmCache[key]
	c.prewarmMu.Unlock()
	if !ok || !ent.ready || nowMs-ent.warmedAtMs > prewarmFreshTTLMs {
		return false, 0
	}
	return true, ent.warmedAtMs
}

func (c *Coordinator) markPrewarmResult(platformID, accountID string, ready bool, nowMs int64) {
	if c == nil {
		return
	}
	key := strings.ToLower(strings.TrimSpace(platformID)) + ":" + accountID
	c.prewarmMu.Lock()
	if c.prewarmCache == nil {
		c.prewarmCache = make(map[string]prewarmEntry)
	}
	ent := c.prewarmCache[key]
	ent.ready = ready
	ent.lastAttemptMs = nowMs
	if ready {
		ent.warmedAtMs = nowMs
	}
	c.prewarmCache[key] = ent
	c.prewarmMu.Unlock()
}

// TriggerStandbyPrewarm 在活跃号进入黄区预警带时异步预热顺位 #1 备用号：
// 提前刷新临期 OAuth 令牌并核验陈旧配额；若 #1 预热失败则立刻隔离并顺位预热 #2，
// 把 1–5s 网络 RTT 完全移出切号关键路径。
func (c *Coordinator) TriggerStandbyPrewarm(platformID string, candidateIDs []string, quarantineMin int) {
	if c == nil || c.host == nil || c.repo == nil || len(candidateIDs) == 0 {
		return
	}
	plat := strings.ToLower(strings.TrimSpace(platformID))
	c.prewarmMu.Lock()
	if c.prewarmInFlight[plat] {
		c.prewarmMu.Unlock()
		return
	}
	c.prewarmInFlight[plat] = true
	c.prewarmMu.Unlock()

	cands := append([]string(nil), candidateIDs...)
	runCtx := c.bgCtx
	if runCtx == nil {
		runCtx = context.Background()
	}
	c.spawn(func() {
		defer func() {
			c.prewarmMu.Lock()
			delete(c.prewarmInFlight, plat)
			c.prewarmMu.Unlock()
		}()
		c.runStandbyPrewarmSync(runCtx, plat, cands, quarantineMin)
	})
}

func (c *Coordinator) runStandbyPrewarmSync(ctx context.Context, plat string, candidateIDs []string, quarantineMin int) {
	plug, ok := c.host.Plugin(plat)
	if !ok {
		return
	}
	prewarmer := spi.ResolveCapabilities(plug).AutoGuard.Prewarm
	nowMs := time.Now().UnixMilli()
	quarantineMs := spi.EffectiveAutoFailQuarantineMs(quarantineMin)

	tried := 0
	for _, cid := range candidateIDs {
		if ctx.Err() != nil || tried >= prewarmMaxCandidatesTry {
			return
		}
		if c.guard != nil && c.guard.IsFailQuarantined(plat, cid, nowMs) {
			continue
		}
		status := c.checkPrewarmCacheStatus(plat, cid, nowMs)
		if status == "ready" {
			return
		}
		if status == "backoff" {
			continue
		}
		acc, found, err := c.repo.GetAccount(ctx, plat, cid)
		if err != nil || !found {
			continue
		}
		tried++
		if done := c.prewarmSingleCandidate(ctx, plug, prewarmer, plat, acc, nowMs, quarantineMs); done {
			return
		}
	}
}

func (c *Coordinator) checkPrewarmCacheStatus(plat, cid string, nowMs int64) string {
	key := plat + ":" + cid
	c.prewarmMu.Lock()
	ent := c.prewarmCache[key]
	c.prewarmMu.Unlock()
	if ent.ready && nowMs-ent.warmedAtMs < prewarmFreshTTLMs {
		return "ready"
	}
	if nowMs-ent.lastAttemptMs < prewarmMinRetryGapMs {
		return "backoff"
	}
	return "due"
}

func (c *Coordinator) prewarmSingleCandidate(
	ctx context.Context,
	plug spi.PlatformPlugin,
	prewarmer spi.CandidatePrewarmCapable,
	plat string,
	acc spi.StoredAccount,
	nowMs, quarantineMs int64,
) bool {
	pCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	if prewarmer != nil {
		mut, changed, pErr := prewarmer.PrewarmCandidate(pCtx, acc, nowMs)
		if pErr != nil {
			c.markPrewarmResult(plat, acc.ID, false, nowMs)
			if c.guard != nil {
				c.guard.MarkFailQuarantine(plat, acc.ID, nowMs, quarantineMs)
			}
			if c.env != nil && c.env.Log != nil {
				c.env.Log.Warn("ai.prewarm", "%s", i18n.T("ai.automation.prewarmFailLog", i18n.Vars{"plat": plat, "cid": acc.ID, "err": pErr}))
			}
			return false
		}
		if changed {
			_, _ = c.repo.ApplyAccountMutation(pCtx, plat, acc.ID, mut)
		}
	}
	if stop, tryNext := c.refreshStaleStandbyQuota(ctx, pCtx, plug, plat, acc, nowMs, quarantineMs); stop || tryNext {
		return stop
	}

	c.markPrewarmResult(plat, acc.ID, true, nowMs)
	c.host.NotifyPlatformChanged(plat)
	if c.env != nil && c.env.Log != nil {
		c.env.Log.Info("ai.prewarm", "%s", i18n.T("ai.automation.prewarmOKLog", i18n.Vars{"plat": plat, "cid": acc.ID}))
	}
	return true
}

func (c *Coordinator) refreshStaleStandbyQuota(
	ctx, pCtx context.Context,
	plug spi.PlatformPlugin,
	plat string,
	acc spi.StoredAccount,
	nowMs, quarantineMs int64,
) (stop, tryNext bool) {
	if acc.LastRefreshedAt != 0 && nowMs-acc.LastRefreshedAt < prewarmQuotaStaleMs {
		return false, false
	}
	if c.env != nil && c.env.RiskGuard != nil {
		if okRG, _ := c.env.RiskGuard.CanForegroundRefreshAccount(plat, acc.ID, time.UnixMilli(nowMs)); !okRG {
			return false, false
		}
	}
	if rErr := c.host.RefreshAccount(spi.WithAutoVerifyRefresh(pCtx), plat, acc.ID, false); rErr == nil {
		return false, false
	}
	c.markPrewarmResult(plat, acc.ID, false, nowMs)
	if latest, f, _ := c.repo.GetAccount(ctx, plat, acc.ID); f {
		if broken, _ := spi.IsActiveAccountBroken(latest); broken {
			if c.guard != nil {
				c.guard.MarkFailQuarantine(plat, acc.ID, nowMs, quarantineMs)
			}
			return false, true
		}
	}
	return true, false
}
