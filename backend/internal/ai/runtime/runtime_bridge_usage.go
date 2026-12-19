package runtime

import (
	"context"
	"strings"
	"time"

	"motehalo/backend/internal/ai/spi"
)

// 事件广播、用量时间线与手工归因的 Runtime 桥接方法。

func (r *Runtime) BroadcastProgress(ev spi.ProgressEvent) {
	// 部分任务只填 Done；前端以 completed 优先显示，统一补齐避免进度停在 0/N。
	if ev.Completed == 0 && ev.Done > 0 {
		ev.Completed = ev.Done
	}
	if r.Env != nil {
		r.Env.Broadcast("ai.progress", ev)
	}
}

func (r *Runtime) BroadcastUsageUpdated(platformID string) {
	if r.Env != nil {
		r.Env.Broadcast("ai.usageUpdated", map[string]any{
			"platform":    strings.ToLower(strings.TrimSpace(platformID)),
			"updatedAtMs": time.Now().UnixMilli(),
		})
	}
}

func (r *Runtime) InvalidateUsageCache(platformID string) {
	if r.Usage != nil {
		r.Usage.InvalidateScanCache(platformID)
	}
}

func (r *Runtime) BroadcastUsagePrefsUpdated(pref spi.AccountUsagePref) {
	if r.Env != nil {
		r.Env.Broadcast("ai.usagePrefsUpdated", pref)
	}
}

func (r *Runtime) RecordUsageTimeline(scope, accountKey string, tsMs int64, totalAccounts int) {
	if r.Usage != nil && r.Usage.Timeline != nil {
		r.Usage.Timeline.Record(scope, accountKey, tsMs, totalAccounts)
	}
}

func (r *Runtime) RecordUsageTimelineHints(scope string, hints []spi.UsageTimelineHint) {
	if r.Usage != nil && r.Usage.Timeline != nil {
		_ = r.Usage.Timeline.MergeHints(scope, hints)
	}
}

func (r *Runtime) LookupUsageTimeline(scope string, tsMs int64) string {
	if r.Usage != nil && r.Usage.Timeline != nil {
		return r.Usage.Timeline.KeyAt(scope, tsMs)
	}
	return ""
}

func (r *Runtime) LookupUsageTimelineBatch(scope string) func(tsMs int64) string {
	if r.Usage != nil && r.Usage.Timeline != nil {
		return r.Usage.Timeline.LookupFunc(scope)
	}
	return func(int64) string { return "" }
}

func (r *Runtime) RecordUsageDrift(scope string, tsMs int64) {
	if r.Usage != nil && r.Usage.Timeline != nil {
		r.Usage.Timeline.RecordDrift(scope, tsMs)
	}
}

func (r *Runtime) HasUsageDriftInWindow(scope string, startMs, endMs int64) bool {
	if r.Usage != nil && r.Usage.Timeline != nil {
		return r.Usage.Timeline.HasDriftInWindow(scope, startMs, endMs)
	}
	return false
}

func (r *Runtime) LookupManualAttribution(platformID, convID string) string {
	if r.Repo == nil || strings.TrimSpace(convID) == "" {
		return ""
	}
	return r.Repo.LookupManualAttribution(context.Background(), platformID, convID)
}

func (r *Runtime) ListManualAttributions(platformID string) map[string]string {
	if r.Repo == nil {
		return nil
	}
	return r.Repo.ListManualAttributions(context.Background(), platformID)
}

// ScheduleSilentUsageRecovery 防抖调度后台静默本地用量扫描与额度校准，避免弹出前景确认窗打扰用户。
func (r *Runtime) ScheduleSilentUsageRecovery(scope string, delay time.Duration) {
	if r == nil || r.Usage == nil {
		return
	}
	sc := strings.ToLower(strings.TrimSpace(scope))
	if sc == "" {
		sc = "all"
	}
	if sc != "all" && r.Usage.IsPlatformBootstrapped(sc) {
		return
	}
	r.bgMu.Lock()
	active := r.bgStarted && !r.bgClosed
	r.bgMu.Unlock()
	if !active {
		return
	}
	if delay <= 0 {
		delay = 100 * time.Millisecond
	}
	r.silentRecoveryMu.Lock()
	if r.silentRecoveryScope == "" || r.silentRecoveryScope == sc {
		r.silentRecoveryScope = sc
	} else {
		r.silentRecoveryScope = "all"
	}
	if r.silentRecoveryTimer != nil {
		r.silentRecoveryTimer.Reset(delay)
		r.silentRecoveryMu.Unlock()
		return
	}
	r.silentRecoveryTimer = time.AfterFunc(delay, func() {
		r.silentRecoveryMu.Lock()
		targetScope := r.silentRecoveryScope
		r.silentRecoveryScope = ""
		r.silentRecoveryTimer = nil
		r.silentRecoveryMu.Unlock()
		r.spawnBg(func(ctx context.Context) {
			if ctx.Err() != nil {
				return
			}
			r.Usage.RunSilentBootstrapIfNeeded(ctx, targetScope)
		})
	})
	r.silentRecoveryMu.Unlock()
}

func (r *Runtime) stopSilentUsageRecoveryTimer() {
	r.silentRecoveryMu.Lock()
	if r.silentRecoveryTimer != nil {
		r.silentRecoveryTimer.Stop()
		r.silentRecoveryTimer = nil
	}
	r.silentRecoveryScope = ""
	r.silentRecoveryMu.Unlock()
}
