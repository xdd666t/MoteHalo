package automation

import (
	"context"
	"strings"
	"time"

	"mote/backend/internal/ai/spi"
)

const (
	prewarmFreshTTLMs        = 5 * 60 * 1000
	prewarmMinRetryGapMs     = 90 * 1000
	prewarmQuotaStaleMs      = 10 * 60 * 1000
	prewarmMaxCandidatesTry  = 2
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
	hasPrewarm := prewarmer != nil
	nowMs := time.Now().UnixMilli()
	quarantineMs := spi.EffectiveAutoFailQuarantineMs(quarantineMin)

	tried := 0
	for _, cid := range candidateIDs {
		if ctx.Err() != nil || tried >= prewarmMaxCandidatesTry {
			return
		}
		if c.isAutoFailQuarantined(plat, cid, nowMs) {
			continue
		}
		key := plat + ":" + cid
		c.prewarmMu.Lock()
		ent := c.prewarmCache[key]
		c.prewarmMu.Unlock()
		if ent.ready && nowMs-ent.warmedAtMs < prewarmFreshTTLMs {
			// #1 已经热就绪，直接结束零额外请求。
			return
		}
		if nowMs-ent.lastAttemptMs < prewarmMinRetryGapMs {
			continue
		}

		acc, found, err := c.repo.GetAccount(ctx, plat, cid)
		if err != nil || !found {
			continue
		}
		tried++
		pCtx, cancel := context.WithTimeout(ctx, 15*time.Second)

		// 1. 优先预热临期 OAuth 令牌
		if hasPrewarm {
			mut, changed, pErr := prewarmer.PrewarmCandidate(pCtx, acc, nowMs)
			if pErr != nil {
				cancel()
				c.markPrewarmResult(plat, cid, false, nowMs)
				c.markAutoFailQuarantine(plat, cid, nowMs, quarantineMs)
				if c.env != nil && c.env.Log != nil {
					c.env.Log.Warn("ai.prewarm", "备用号预热令牌失败，已临时隔离并顺位预热下一候选 platform=%s candidate=%s err=%v", plat, cid, pErr)
				}
				continue
			}
			if changed {
				_, _ = c.repo.ApplyAccountMutation(pCtx, plat, cid, mut)
			}
		}

		// 2. 若备用号配额缓存超过 10 分钟未核验，在风控允许范围内静默快刷一次真余额。
		if acc.LastRefreshedAt == 0 || nowMs-acc.LastRefreshedAt >= prewarmQuotaStaleMs {
			allow := true
			if c.env != nil && c.env.RiskGuard != nil {
				if okRG, _ := c.env.RiskGuard.CanForegroundRefreshAccount(plat, cid, time.UnixMilli(nowMs)); !okRG {
					allow = false
				}
			}
			if allow {
				if rErr := c.host.RefreshAccount(spi.WithAutoVerifyRefresh(pCtx), plat, cid, false); rErr != nil {
					cancel()
					c.markPrewarmResult(plat, cid, false, nowMs)
					// 若刷新后账号进入异常态则隔离并顺位预热 #2
					if latest, f, _ := c.repo.GetAccount(ctx, plat, cid); f {
						if broken, _ := spi.IsActiveAccountBroken(latest, plug.ProjectAccount(latest, nowMs)); broken {
							c.markAutoFailQuarantine(plat, cid, nowMs, quarantineMs)
							continue
						}
					}
					return
				}
			}
		}
		cancel()

		c.markPrewarmResult(plat, cid, true, nowMs)
		c.host.NotifyPlatformChanged(plat)
		if c.env != nil && c.env.Log != nil {
			c.env.Log.Info("ai.prewarm", "顺位备用号预热就绪 platform=%s candidate=%s", plat, cid)
		}
		return
	}
}
