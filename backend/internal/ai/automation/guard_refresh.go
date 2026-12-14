package automation

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"mote/backend/internal/ai/spi"
)

const (
	adaptiveGuardTickInterval    = 15 * time.Second
	adaptiveGuardCriticalWindow  = 30 * time.Second
	adaptiveGuardMidWindow       = 2 * time.Minute
	adaptiveGuardHealthyWindow   = 10 * time.Minute
	adaptiveGuardCriticalMargin  = 15
	adaptiveGuardMidPctCeiling   = 50
)

type clientRunningChecker interface {
	IsPlatformClientRunning(ctx context.Context, platformID string) bool
}

func (c *Coordinator) runAdaptiveGuardLoop() {
	timer := time.NewTimer(adaptiveGuardTickInterval)
	defer timer.Stop()
	for {
		select {
		case <-c.bgCtx.Done():
			return
		case <-c.guardWake:
		case <-timer.C:
		}
		c.TickAdaptiveAutoGuardRefresh(c.bgCtx)
		timer.Reset(adaptiveGuardTickInterval)
	}
}

// TickAdaptiveAutoGuardRefresh 为所有已开启自动切号且本机客户端正在运行的非实时推算平台提供自适应活跃号巡检：
//   - 余量 > 50%：10 分钟刷新一次
//   - 余量 25%~50%：3 分钟刷新一次
//   - 余量 <= 阈值+15%：60 秒高频监测（紧贴 429 风控护栏）
//   - 客户端未运行或未开启自动切号：0 网络请求
func (c *Coordinator) TickAdaptiveAutoGuardRefresh(ctx context.Context) int {
	if c == nil || c.host == nil || c.repo == nil {
		return 0
	}
	settings := c.repo.GetGlobalSettings(ctx)
	now := time.Now()
	nowMs := now.UnixMilli()
	runningChecker, hasRunningCheck := c.host.(clientRunningChecker)

	type guardTarget struct {
		plat     string
		activeID string
	}
	var due []guardTarget
	for _, plug := range c.host.AllPlugins() {
		desc := plug.Descriptor()
		plat := desc.ID
		strat, _ := spi.ResolvePlatformQuotaStrategy(settings, desc)
		if desc.AutoSwitchUnsupported || !allowsAutomaticRefresh(strat, desc, now) {
			continue
		}
		// 已启用本地实时配额推算的平台由 20s LiveQuotaLoop + LowQuotaPreGuardVerify 负责，不重复轮询。
		if spi.ResolveCapabilities(plug).LiveQuota.Projector != nil && liveProjectionEnabled(strat, plat) {
			continue
		}
		enabled, threshold := extractAutoSwitchGuardSpec(c.repo.GetPlatformSettings(ctx, plat))
		if !enabled {
			continue
		}
		if hasRunningCheck && !runningChecker.IsPlatformClientRunning(ctx, plat) {
			continue
		}
		activeID := c.repo.GetActiveAccountID(ctx, plat)
		if activeID == "" {
			continue
		}
		acc, found, err := c.repo.GetAccount(ctx, plat, activeID)
		if err != nil || !found {
			continue
		}
		proj := plug.ProjectAccount(acc, nowMs)
		// 活跃号已处于失效/封禁/异常态时，不再傻等刷新，直接触发故障接管评估。
		if broken, _ := spi.IsActiveAccountBroken(acc, proj); broken {
			c.EvaluateAutoGuard(ctx, plat)
			continue
		}
		if !proj.CanRefresh || !proj.EligibleForAuto || proj.Unlimited {
			continue
		}
		if rf := spi.ResolveCapabilities(plug).Meta.RefreshFilter; rf != nil && !rf.ShouldAutoRefreshAccount(ctx, acc, false) {
			continue
		}

		interval := computeAdaptiveGuardInterval(proj.RemainingPct, threshold)
		// 非实时推算平台进入黄区（余量 ≤ 阈值+15%）时同样提前预热备用号，消除切号关键路径网络 RTT。
		if proj.RemainingPct != nil && *proj.RemainingPct <= threshold+adaptiveGuardCriticalMargin {
			if accs, lErr := c.repo.ListAccounts(ctx, plat); lErr == nil && len(accs) >= 2 {
				insp := c.inspectPlatformAutoGuard(ctx, plug, accs, activeID, nowMs)
				if insp.Enabled && len(insp.RankedCandidates) > 0 {
					cids := make([]string, len(insp.RankedCandidates))
					for i, cand := range insp.RankedCandidates {
						cids[i] = cand.ID
					}
					c.TriggerStandbyPrewarm(plat, cids, c.loadGuardTunables(ctx, plat).FailQuarantineMinutes)
				}
			}
		}
		key := plat + ":" + activeID
		c.guardRefreshMu.Lock()
		last, seen := c.guardRefreshLast[key]
		c.guardRefreshMu.Unlock()
		if seen && now.Sub(last) < interval {
			continue
		}
		if c.env != nil && c.env.RiskGuard != nil {
			if ok, _ := c.env.RiskGuard.CanAdaptiveGuardRefresh(plat, activeID, now, interval); !ok {
				continue
			}
			c.env.RiskGuard.MarkAdaptiveGuardRefresh(plat, activeID, now)
		}
		c.guardRefreshMu.Lock()
		c.guardRefreshLast[key] = now
		c.guardRefreshMu.Unlock()
		due = append(due, guardTarget{plat: plat, activeID: activeID})
	}
	if len(due) == 0 {
		return 0
	}

	verifyCtx := spi.WithAutoVerifyRefresh(ctx)
	runTarget := func(t guardTarget) {
		_ = c.host.RefreshAccount(verifyCtx, t.plat, t.activeID, false)
		// 无论刷新成功还是返回 401/403/封禁错误，统一评估守卫以支持死号自动故障接管。
		c.EvaluateAutoGuard(ctx, t.plat)
	}
	if len(due) == 1 {
		runTarget(due[0])
		return 1
	}
	var wg sync.WaitGroup
	wg.Add(len(due))
	for _, t := range due {
		go func(item guardTarget) {
			defer wg.Done()
			runTarget(item)
		}(t)
	}
	wg.Wait()
	return len(due)
}

func computeAdaptiveGuardInterval(remainingPct *int, threshold int) time.Duration {
	if remainingPct == nil {
		return adaptiveGuardHealthyWindow
	}
	pct := *remainingPct
	if threshold <= 0 || threshold > 100 {
		threshold = 15
	}
	if pct <= threshold+adaptiveGuardCriticalMargin {
		return adaptiveGuardCriticalWindow
	}
	if pct <= adaptiveGuardMidPctCeiling {
		return adaptiveGuardMidWindow
	}
	return adaptiveGuardHealthyWindow
}

// extractAutoSwitchGuardSpec 平台无关地从平台设置 JSON 提取自动切号开关与百分比预警阈值。
func extractAutoSwitchGuardSpec(raw json.RawMessage) (enabled bool, threshold int) {
	if len(raw) == 0 {
		return false, 15
	}
	var wrap struct {
		AutoSwitch *struct {
			AutoSwitchEnabled  bool `json:"autoSwitchEnabled"`
			Threshold          int  `json:"threshold"`
			PrimaryThreshold   int  `json:"primaryThreshold"`
			SecondaryThreshold int  `json:"secondaryThreshold"`
			ClaudeThreshold    int  `json:"claudeThreshold"`
			GeminiThreshold    int  `json:"geminiThreshold"`
		} `json:"autoSwitch"`
		Alert *struct {
			AutoSwitchEnabled bool `json:"autoSwitchEnabled"`
		} `json:"alert"`
	}
	if json.Unmarshal(raw, &wrap) != nil {
		return false, 15
	}
	if wrap.AutoSwitch != nil && wrap.AutoSwitch.AutoSwitchEnabled {
		best := 0
		for _, v := range []int{
			wrap.AutoSwitch.Threshold,
			wrap.AutoSwitch.PrimaryThreshold,
			wrap.AutoSwitch.SecondaryThreshold,
			wrap.AutoSwitch.ClaudeThreshold,
			wrap.AutoSwitch.GeminiThreshold,
		} {
			if v > 0 && v <= 100 && v > best {
				best = v
			}
		}
		if best == 0 {
			best = 15
		}
		return true, best
	}
	if wrap.Alert != nil && wrap.Alert.AutoSwitchEnabled {
		return true, 15
	}
	return false, 15
}
