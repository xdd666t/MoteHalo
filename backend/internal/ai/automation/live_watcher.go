package automation

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/platform/fswatch"
)

const (
	watchDebounceDuration   = 120 * time.Millisecond
	watchResyncInterval     = 60 * time.Second
	turnInProgressLeaseMs   = 15_000
	signalBurstDedupMs      = 2_500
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
	until := c.turnActiveUntil[strings.ToLower(strings.TrimSpace(platformID))]
	c.watchMu.Unlock()
	return until > nowMs
}

func (c *Coordinator) setTurnProgressState(platformID string, inProgress, completed bool, nowMs int64) {
	plat := strings.ToLower(strings.TrimSpace(platformID))
	c.watchMu.Lock()
	c.lastSignalAt[plat] = nowMs
	if completed {
		c.turnActiveUntil[plat] = 0
	} else if inProgress {
		c.turnActiveUntil[plat] = nowMs + turnInProgressLeaseMs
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

// HandleLocalActivitySignal 统一消化平台增量信号（供内核监听与单测直接复用）：
// 1. 回合完成 -> 立即放行挂起的回合边界切号；
// 2. 命中本地 429 / 401 -> 绕过冷却与等待直接抢占切号；
// 3. 有新用量 -> 毫秒级重算实时配额并推进黄区预热 / 红区零 RTT 直切。
func (c *Coordinator) HandleLocalActivitySignal(ctx context.Context, plug spi.PlatformPlugin, sig spi.LocalActivitySignal) {
	if c == nil || plug == nil {
		return
	}
	plat := plug.Descriptor().ID
	nowMs := sig.ObservedAtMs
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	c.setTurnProgressState(plat, sig.TurnInProgress, sig.TurnCompleted, nowMs)

	if sig.AuthErrorHit {
		msg := spi.NonEmptyOr(strings.TrimSpace(sig.AuthErrorMsg), "鉴权失败")
		c.TriggerSignalAutoSwitch(ctx, plat, "本机捕获鉴权失效信号: "+msg, true, true)
		return
	}
	if sig.RateLimitHit {
		msg := spi.NonEmptyOr(strings.TrimSpace(sig.RateLimitMsg), "429 限流")
		c.TriggerSignalAutoSwitch(ctx, plat, "本机捕获限流/配额耗尽信号: "+msg, true, false)
		return
	}
	if sig.TurnCompleted {
		c.releasePendingTurnSwitch(ctx, plat, "本轮生成已结束")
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
