package automation

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"motehalo/backend/internal/ai/spi"
)

const (
	adaptiveGuardTickInterval   = 15 * time.Second
	adaptiveGuardCriticalWindow = 30 * time.Second
	adaptiveGuardMidWindow      = 2 * time.Minute
	adaptiveGuardHealthyWindow  = 10 * time.Minute
	adaptiveGuardCriticalMargin = 15
	adaptiveGuardMidPctCeiling  = 50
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
		for _, p := range c.guard.Due(time.Now().UnixMilli()) {
			c.EvaluateAutoGuard(c.bgCtx, p)
		}
		c.TickAdaptiveAutoGuardRefresh(c.bgCtx)
		timer.Reset(adaptiveGuardTickInterval)
	}
}

type adaptiveGuardTarget struct {
	plat     string
	activeID string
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

	var due []adaptiveGuardTarget
	for _, plug := range c.host.AllPlugins() {
		if target, ok := c.evaluateAdaptiveGuardPlugin(ctx, settings, plug, runningChecker, hasRunningCheck, now, nowMs); ok {
			due = append(due, target)
		}
	}
	if len(due) == 0 {
		return 0
	}
	c.executeAdaptiveGuardTargets(ctx, due)
	return len(due)
}

func (c *Coordinator) evaluateAdaptiveGuardPlugin(
	ctx context.Context,
	settings spi.GlobalAISettings,
	plug spi.PlatformPlugin,
	runningChecker clientRunningChecker,
	hasRunningCheck bool,
	now time.Time,
	nowMs int64,
) (adaptiveGuardTarget, bool) {
	desc := plug.Descriptor()
	plat := desc.ID
	strat, _ := spi.ResolvePlatformQuotaStrategy(settings, desc)
	if desc.AutoSwitchUnsupported || !allowsAutomaticRefresh(strat, desc, now) {
		return adaptiveGuardTarget{}, false
	}
	if spi.ResolveCapabilities(plug).LiveQuota.Projector != nil && liveProjectionEnabled(strat, plat) {
		return adaptiveGuardTarget{}, false
	}
	enabled, threshold := extractAutoSwitchGuardSpec(c.repo.GetPlatformSettings(ctx, plat))
	if !enabled || (hasRunningCheck && !runningChecker.IsPlatformClientRunning(ctx, plat)) {
		return adaptiveGuardTarget{}, false
	}
	activeID := c.repo.GetActiveAccountID(ctx, plat)
	if activeID == "" {
		return adaptiveGuardTarget{}, false
	}
	acc, found, err := c.repo.GetAccount(ctx, plat, activeID)
	if err != nil || !found {
		return adaptiveGuardTarget{}, false
	}
	proj := plug.ProjectAccount(acc, nowMs)
	if broken, _ := spi.IsActiveAccountBroken(acc); broken {
		c.EvaluateAutoGuard(ctx, plat)
		return adaptiveGuardTarget{}, false
	}
	if !proj.CanRefresh || !proj.EligibleForAuto || proj.Unlimited {
		return adaptiveGuardTarget{}, false
	}
	if rf := spi.ResolveCapabilities(plug).Meta.RefreshFilter; rf != nil && !rf.ShouldAutoRefreshAccount(ctx, acc, false) {
		return adaptiveGuardTarget{}, false
	}
	if proj.RemainingPct != nil && *proj.RemainingPct <= threshold+adaptiveGuardCriticalMargin {
		c.prewarmAdaptiveCandidates(ctx, plug, plat, activeID, nowMs)
	}
	interval := computeAdaptiveGuardInterval(proj.RemainingPct, threshold)
	if !c.claimAdaptiveGuardSlot(plat, activeID, now, interval) {
		return adaptiveGuardTarget{}, false
	}
	return adaptiveGuardTarget{plat: plat, activeID: activeID}, true
}

func (c *Coordinator) prewarmAdaptiveCandidates(ctx context.Context, plug spi.PlatformPlugin, plat, activeID string, nowMs int64) {
	accs, lErr := c.repo.ListAccounts(ctx, plat)
	if lErr != nil || len(accs) < 2 {
		return
	}
	insp := c.inspectPlatformAutoGuard(ctx, plug, accs, activeID, nowMs)
	if !insp.Enabled || len(insp.RankedCandidates) == 0 {
		return
	}
	cids := make([]string, len(insp.RankedCandidates))
	for i, cand := range insp.RankedCandidates {
		cids[i] = cand.ID
	}
	c.TriggerStandbyPrewarm(plat, cids, c.loadGuardTunables(ctx, plat).FailQuarantineMinutes)
}

func (c *Coordinator) claimAdaptiveGuardSlot(plat, activeID string, now time.Time, interval time.Duration) bool {
	key := plat + ":" + activeID
	c.guardRefreshMu.Lock()
	last, seen := c.guardRefreshLast[key]
	c.guardRefreshMu.Unlock()
	if seen && now.Sub(last) < interval {
		return false
	}
	if c.env != nil && c.env.RiskGuard != nil {
		if ok, _ := c.env.RiskGuard.CanAdaptiveGuardRefresh(plat, activeID, now, interval); !ok {
			return false
		}
		c.env.RiskGuard.MarkAdaptiveGuardRefresh(plat, activeID, now)
	}
	c.guardRefreshMu.Lock()
	c.guardRefreshLast[key] = now
	c.guardRefreshMu.Unlock()
	return true
}

func (c *Coordinator) executeAdaptiveGuardTargets(ctx context.Context, due []adaptiveGuardTarget) {
	verifyCtx := spi.WithAutoVerifyRefresh(ctx)
	runTarget := func(t adaptiveGuardTarget) {
		err := c.host.RefreshAccount(verifyCtx, t.plat, t.activeID, false)
		c.afterGuardRefresh(ctx, t.plat, t.activeID, err)
	}
	if len(due) == 1 {
		runTarget(due[0])
		return
	}
	var wg sync.WaitGroup
	wg.Add(len(due))
	for _, t := range due {
		go func(item adaptiveGuardTarget) {
			defer wg.Done()
			runTarget(item)
		}(t)
	}
	wg.Wait()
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
