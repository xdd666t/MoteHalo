package automation

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"motehalo/backend/internal/ai/automation/safety"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/platform/fswatch"
)

const (
	watchDebounceDuration = 120 * time.Millisecond
	watchResyncInterval   = 60 * time.Second

	signalVerifyCooldownMs = 15_000
)

// runLocalActivityWatcherLoop 启动 OS 内核级文件监听（Windows ReadDirectoryChangesW / Linux inotify / macOS kqueue），
// 空闲时 0% CPU，一旦活跃会话落盘即在 < 50ms~150ms 内唤醒增量推算、429 嗅探与回合边界放行。
func (c *Coordinator) runLocalActivityWatcherLoop() {
	if c == nil || c.host == nil || c.bgCtx == nil {
		return
	}
	fw, err := fswatch.NewFileWatcher(watchDebounceDuration, func(paths []string) {
		c.handleWatchedFilesChanged(paths)
	})
	if err != nil {
		return
	}
	c.watchMu.Lock()
	c.watcher = fw
	c.watchMu.Unlock()
	defer func() {
		_ = fw.Close()
		c.watchMu.Lock()
		if c.watcher == fw {
			c.watcher = nil
		}
		for k := range c.watcherActive {
			c.watcherActive[k] = false
		}
		c.watchMu.Unlock()
	}()

	c.syncWatchTargets(fw)
	timer := time.NewTimer(watchResyncInterval)
	defer timer.Stop()
	for {
		select {
		case <-c.bgCtx.Done():
			return
		case <-c.watchWk:
			c.syncWatchTargets(fw)
		case <-timer.C:
			c.syncWatchTargets(fw)
			timer.Reset(watchResyncInterval)
		}
	}
}

func (c *Coordinator) syncWatchTargets(fw *fswatch.FileWatcher) {
	if c == nil || c.host == nil || fw == nil {
		return
	}
	var allTargets []fswatch.WatchTarget
	specsByPlat := make(map[string][]spi.WatchDirSpec)
	activeByPlat := make(map[string]bool)

	for _, plug := range c.host.AllPlugins() {
		if plug.Descriptor().AutoSwitchUnsupported {
			continue
		}
		watcherCap := spi.ResolveCapabilities(plug).LiveQuota.ActivityWatch
		ok := watcherCap != nil
		if !ok {
			continue
		}
		plat := plug.Descriptor().ID
		specs := watcherCap.WatchTargets(c.bgCtx)
		if len(specs) == 0 {
			continue
		}
		specsByPlat[plat] = specs
		hasExisting := false
		for _, sp := range specs {
			if st, err := os.Stat(sp.Dir); err == nil && st.IsDir() {
				hasExisting = true
			}
			allTargets = append(allTargets, fswatch.WatchTarget{
				Dir:       sp.Dir,
				Recursive: sp.Recursive,
				Suffixes:  sp.Suffixes,
			})
		}
		if hasExisting {
			activeByPlat[plat] = true
		}
	}
	_ = fw.SetTargets(allTargets)
	fwActive := fw.Active()

	c.watchMu.Lock()
	c.watchSpecs = specsByPlat
	for k := range c.watcherActive {
		delete(c.watcherActive, k)
	}
	if fwActive {
		for plat, ok := range activeByPlat {
			c.watcherActive[plat] = ok
		}
	}
	c.watchMu.Unlock()
}

func (c *Coordinator) isRealtimeWatcherActive(platformID string) bool {
	if c == nil {
		return false
	}
	c.watchMu.Lock()
	defer c.watchMu.Unlock()
	return c.watcherActive[strings.ToLower(strings.TrimSpace(platformID))]
}

func (c *Coordinator) lastLocalSignalAgeMs(platformID string, nowMs int64) int64 {
	if c == nil {
		return 0
	}
	c.watchMu.Lock()
	ts := c.lastSignalAt[strings.ToLower(strings.TrimSpace(platformID))]
	c.watchMu.Unlock()
	if ts <= 0 || nowMs < ts {
		return 0
	}
	return nowMs - ts
}

func (c *Coordinator) isTurnInProgress(platformID string, nowMs int64) bool {
	if c == nil {
		return false
	}
	c.watchMu.Lock()
	active := c.activeTurns[strings.ToLower(strings.TrimSpace(platformID))]
	c.watchMu.Unlock()
	return active
}

func (c *Coordinator) setTurnProgressState(platformID string, inProgress, completed bool, nowMs int64) {
	plat := strings.ToLower(strings.TrimSpace(platformID))
	c.watchMu.Lock()
	c.lastSignalAt[plat] = nowMs
	if inProgress {
		c.activeTurns[plat] = true
	} else if completed {
		delete(c.activeTurns, plat)
	}
	c.watchMu.Unlock()
}

func (c *Coordinator) handleWatchedFilesChanged(paths []string) {
	if c == nil || c.host == nil || len(paths) == 0 {
		return
	}
	ctx := c.bgCtx
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return
	}
	nowMs := time.Now().UnixMilli()

	c.watchMu.Lock()
	specsCopy := make(map[string][]spi.WatchDirSpec, len(c.watchSpecs))
	for k, v := range c.watchSpecs {
		specsCopy[k] = append([]spi.WatchDirSpec(nil), v...)
	}
	c.watchMu.Unlock()

	byPlat := make(map[string][]string)
	for _, raw := range paths {
		clean := filepath.Clean(raw)
		low := strings.ToLower(clean)
		for plat, specs := range specsCopy {
			for _, sp := range specs {
				dirLow := strings.ToLower(filepath.Clean(sp.Dir))
				if dirLow == "" {
					continue
				}
				if low == dirLow || strings.HasPrefix(low, dirLow+string(filepath.Separator)) {
					byPlat[plat] = append(byPlat[plat], clean)
					break
				}
			}
		}
	}

	for plat, matched := range byPlat {
		plug, ok := c.host.Plugin(plat)
		if !ok {
			continue
		}
		watchCap := spi.ResolveCapabilities(plug).LiveQuota.ActivityWatch
		if watchCap == nil {
			continue
		}
		sig := watchCap.OnLocalActivity(ctx, matched, nowMs)
		c.HandleLocalActivitySignal(ctx, plug, sig)
	}
}

// HandleLocalActivitySignal 统一消化平台增量信号（远端核验为唯一切号依据）：
// 1. AutoSwitchUnsupported 平台（如高风控平台）严格忽略一切自动切号/远端核验信号；
// 2. 回合完成 -> 放行挂起的回合边界切号并重新做远端权威评估；
// 3. 命中本地 429 / 401 -> 绝不盲切，仅按 15s 防抖触发一次活跃号远端核验刷新，由远端结果决定是否切号；
// 4. 有新用量 -> 纯本地增量推算，触阈时仅发起受风控保护的远端核验。
func (c *Coordinator) HandleLocalActivitySignal(ctx context.Context, plug spi.PlatformPlugin, sig spi.LocalActivitySignal) {
	if c == nil || plug == nil {
		return
	}
	desc := plug.Descriptor()
	if desc.AutoSwitchUnsupported {
		return
	}
	plat := desc.ID
	nowMs := sig.ObservedAtMs
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	c.setTurnProgressState(plat, sig.TurnInProgress, sig.TurnCompleted, nowMs)

	if sig.TurnCompleted && !sig.TurnInProgress && (sig.AuthErrorHit || sig.RateLimitHit) {
		c.clearPendingTurnSwitch(plat)
	}
	if sig.AuthErrorHit {
		msg := spi.NonEmptyOr(strings.TrimSpace(sig.AuthErrorMsg), i18n.T("ai.automation.watchAuthFailed"))
		c.triggerSignalRemoteVerify(ctx, plat, i18n.T("ai.automation.watchAuthReason", i18n.Vars{"msg": msg}), nowMs)
		return
	}
	if sig.RateLimitHit {
		msg := spi.NonEmptyOr(strings.TrimSpace(sig.RateLimitMsg), i18n.T("ai.automation.watchRateLimit"))
		c.triggerSignalRemoteVerify(ctx, plat, i18n.T("ai.automation.watchRateLimitReason", i18n.Vars{"msg": msg}), nowMs)
		return
	}
	if sig.TurnCompleted && !sig.TurnInProgress {
		c.releasePendingTurnSwitch(ctx, plat, i18n.T("ai.automation.turnEndedRelease"))
	}
	if sig.UsageChanged {
		if inv, okI := c.host.(interface{ InvalidateUsageCache(string) }); okI {
			inv.InvalidateUsageCache(plat)
		}
		platChanged := false
		if lq := spi.ResolveCapabilities(plug).LiveQuota.Projector; lq != nil {
			platChanged = c.processLiveQuotaForPlatformActiveOnly(ctx, plug, lq, nowMs)
		}
		if !platChanged {
			if ub, okU := c.host.(interface{ BroadcastUsageUpdated(string) }); okU {
				ub.BroadcastUsageUpdated(plat)
			}
		}
	}
}

func (c *Coordinator) triggerSignalRemoteVerify(ctx context.Context, plat, reason string, nowMs int64) {
	if c == nil || c.host == nil || c.repo == nil {
		return
	}
	enabled, _ := extractAutoSwitchGuardSpec(c.repo.GetPlatformSettings(ctx, plat))
	if !enabled {
		return
	}
	c.signalVerifyMu.Lock()
	if last := c.signalVerifyLast[plat]; last > 0 && nowMs-last < signalVerifyCooldownMs {
		c.signalVerifyMu.Unlock()
		return
	}
	c.signalVerifyLast[plat] = nowMs
	c.signalVerifyMu.Unlock()

	activeID := c.repo.GetActiveAccountID(ctx, plat)
	if activeID == "" {
		return
	}
	c.emitAutoSwitchDebug(ctx, plat, safety.AutoSwitchDebugRecord{
		Event: "signal_verify", ActiveID: activeID, Reason: reason,
		Detail: i18n.T("ai.automation.watchSignalDetail"),
	})
	vCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if !c.guardRefreshAllowed(ctx, plat, activeID) {
		return
	}
	err := c.host.RefreshAccount(spi.WithAutoVerifyRefresh(spi.WithQuotaOnlyRefresh(vCtx)), plat, activeID, false)
	c.afterGuardRefresh(ctx, plat, activeID, err)
}
