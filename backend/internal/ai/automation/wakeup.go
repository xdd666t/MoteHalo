package automation

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"mote/backend/internal/ai/spi"
)

// --- 通用定时唤醒管理 ---

func (c *Coordinator) UpsertWakeupTask(ctx context.Context, in spi.WakeupTaskInput) (spi.WakeupTask, error) {
	c.wakeMu.Lock()
	defer c.wakeMu.Unlock()
	plat := strings.ToLower(strings.TrimSpace(in.Platform))
	if plat == "" {
		return spi.WakeupTask{}, errors.New("平台标识不能为空")
	}
	mode := strings.ToLower(strings.TrimSpace(in.Mode))
	if mode != "on_reset" {
		mode = "schedule"
	}
	task := spi.WakeupTask{
		ID:         strings.TrimSpace(in.ID),
		Platform:   plat,
		Name:       strings.TrimSpace(in.Name),
		Enabled:    in.Enabled,
		Mode:       mode,
		Times:      in.Times,
		AccountIDs: in.AccountIDs,
		Model:      strings.TrimSpace(in.Model),
		CreatedAt:  time.Now().UnixMilli(),
	}
	if task.ID == "" {
		task.ID = "wk_" + spi.RandomHex(6)
	} else {
		old, err := c.lookupWakeup(ctx, task.ID)
		if err != nil {
			return task, err
		}
		if old.Platform != plat {
			return task, errors.New("不能更改唤醒任务平台")
		}
		task.CreatedAt, task.LastRunAt, task.LastStatus, task.LastSummary = old.CreatedAt, old.LastRunAt, old.LastStatus, old.LastSummary
	}
	if mode == "schedule" {
		task.Times = nil
		for _, raw := range in.Times {
			tm, err := time.Parse("15:04", strings.TrimSpace(raw))
			if err != nil {
				return task, fmt.Errorf("无效的唤醒时间 %q", raw)
			}
			normalized := tm.Format("15:04")
			if !slices.Contains(task.Times, normalized) {
				task.Times = append(task.Times, normalized)
			}
		}
		if task.Enabled && len(task.Times) == 0 {
			return task, errors.New("请至少设置一个唤醒时间")
		}
	}
	if task.Name == "" {
		task.Name = plat + " 定时唤醒"
	}
	if err := c.repo.SaveWakeupTask(ctx, task); err != nil {
		return spi.WakeupTask{}, err
	}
	c.WakeWakeupLoop()
	return task, nil
}

func (c *Coordinator) DeleteWakeupTask(ctx context.Context, id string) error {
	c.wakeMu.Lock()
	defer c.wakeMu.Unlock()
	return c.repo.DeleteWakeupTask(ctx, id)
}

func (c *Coordinator) ListWakeupHistory(ctx context.Context, platform string) ([]spi.WakeupHistoryEntry, error) {
	return c.repo.ListWakeupHistory(ctx, platform)
}

func (c *Coordinator) lookupWakeup(ctx context.Context, id string) (spi.WakeupTask, error) {
	tasks, err := c.repo.ListWakeupTasks(ctx, "all")
	if err != nil {
		return spi.WakeupTask{}, err
	}
	for _, t := range tasks {
		if t.ID == id {
			return t, nil
		}
	}
	return spi.WakeupTask{}, errors.New("未找到指定的唤醒任务")
}

func (c *Coordinator) RunWakeupTaskNow(ctx context.Context, id string) (spi.WakeupHistoryEntry, error) {
	return c.executeWakeupTask(ctx, id, "manual", time.Now())
}

// 休眠恢复只补最近五分钟内的最后一个时间点，避免集中消耗额度。
func scheduleDue(t spi.WakeupTask, now time.Time) bool {
	for n := 0; n <= 5; n++ {
		slot := now.Truncate(time.Minute).Add(-time.Duration(n) * time.Minute)
		if slot.UnixMilli() <= t.LastRunAt || slot.Add(time.Minute).UnixMilli() <= t.CreatedAt {
			return false
		}
		for _, raw := range t.Times {
			tm, err := time.Parse("15:04", strings.TrimSpace(raw))
			if err == nil && tm.Format("15:04") == slot.Format("15:04") {
				return true
			}
		}
	}
	return false
}

func (c *Coordinator) tickWakeupTasks(ctx context.Context, dispatch func(string, func())) time.Duration {
	interval := 30 * time.Second
	tasks, err := c.repo.ListWakeupTasks(ctx, "all")
	if err != nil || len(tasks) == 0 || c.host == nil {
		return interval
	}
	now := time.Now()

	for _, t := range tasks {
		if !t.Enabled {
			continue
		}
		plug, ok := c.host.Plugin(t.Platform)
		if !ok || !plug.Descriptor().SupportsWakeup {
			continue
		}
		if spi.ResolveCapabilities(plug).AutoGuard.Wakeup == nil {
			continue
		}
		if t.Mode == "on_reset" {
			// 到期核验可能改写窗口时间，先在核验宽限期内扫描。
			interval = time.Duration(resetDueGraceMs/2) * time.Millisecond
		} else if !scheduleDue(t, now) {
			continue
		}
		dispatch(t.ID, func() {
			if _, err := c.executeWakeupTask(ctx, t.ID, "scheduled", now); err != nil && ctx.Err() == nil && c.env != nil && c.env.Log != nil {
				c.env.Log.Warn("ai.wakeup", "定时任务 %s 执行失败: %v", t.ID, err)
			}
		})
	}
	return interval
}

// 倒计时只展示未来的重置点，窗口明细仍保留刚到期的时间。
func resetDue(proj spi.AccountProjection, after, now int64) bool {
	due := func(at int64) bool { return at > after && at <= now }
	if due(proj.ResetAtMs) {
		return true
	}
	for _, chip := range proj.QuotaChips {
		if due(chip.ResetAtMs) {
			return true
		}
	}
	return false
}

func (c *Coordinator) executeWakeupTask(ctx context.Context, id, trigger string, now time.Time) (spi.WakeupHistoryEntry, error) {
	c.wakeMu.Lock()
	locked := true
	defer func() {
		if locked {
			c.wakeMu.Unlock()
		}
	}()
	var empty spi.WakeupHistoryEntry
	if c.wakeRunning[id] {
		return empty, errors.New("该任务正在唤醒中")
	}
	task, err := c.lookupWakeup(ctx, id)
	if err != nil {
		return empty, err
	}
	var resetCutoff int64
	if trigger == "scheduled" {
		if !task.Enabled {
			return empty, nil
		}
		if task.Mode == "on_reset" {
			resetCutoff = now.UnixMilli()
		} else if !scheduleDue(task, now) {
			return empty, nil
		}
	}
	if c.host == nil {
		return empty, errors.New("唤醒服务不可用")
	}
	startMs := time.Now().UnixMilli()
	entry := spi.WakeupHistoryEntry{
		ID:         "wh_" + spi.RandomHex(6),
		TaskID:     task.ID,
		TaskName:   task.Name,
		Platform:   task.Platform,
		Trigger:    trigger,
		ExecutedAt: startMs,
	}
	plug, ok := c.host.Plugin(task.Platform)
	if !ok {
		entry.Summary = "平台未注册"
		entry.DurationMs = time.Now().UnixMilli() - startMs
		return entry, errors.Join(errors.New(entry.Summary), c.repo.AppendWakeupHistory(ctx, entry))
	}
	wc := spi.ResolveCapabilities(plug).AutoGuard.Wakeup
	if wc == nil {
		entry.Summary = "当前平台不支持唤醒请求"
		entry.DurationMs = time.Now().UnixMilli() - startMs
		return entry, errors.Join(errors.New(entry.Summary), c.repo.AppendWakeupHistory(ctx, entry))
	}
	accs, err := c.repo.ListAccounts(ctx, task.Platform)
	if err != nil {
		return entry, err
	}
	idFilter := make(map[string]bool, len(task.AccountIDs))
	for _, id := range task.AccountIDs {
		idFilter[id] = true
	}
	var matched []spi.StoredAccount
	for _, a := range accs {
		if len(idFilter) > 0 && !idFilter[a.ID] {
			continue
		}
		if resetCutoff > 0 && !resetDue(plug.ProjectAccount(a, resetCutoff), max(task.CreatedAt, task.LastRunAt), resetCutoff) {
			continue
		}
		matched = append(matched, a)
	}
	if resetCutoff > 0 && len(matched) == 0 {
		return entry, nil
	}
	task.LastRunAt = startMs
	if resetCutoff > 0 {
		task.LastRunAt = resetCutoff
	}
	task.LastStatus = "running"
	task.LastSummary = "唤醒中"
	if err := c.repo.SaveWakeupTask(ctx, task); err != nil {
		return entry, err
	}
	if c.wakeRunning == nil {
		c.wakeRunning = make(map[string]bool)
	}
	c.wakeRunning[id] = true
	locked = false
	c.wakeMu.Unlock()
	defer func() { c.wakeMu.Lock(); delete(c.wakeRunning, id); c.wakeMu.Unlock() }()
	entry.Total = len(matched)
	if len(matched) <= 1 {
		for _, a := range matched {
			if err := wc.WakeupAccount(ctx, a, task.Model); err != nil {
				entry.Failed++
			} else {
				entry.Succeeded++
			}
		}
	} else {
		workers := 3
		if len(matched) < workers {
			workers = len(matched)
		}
		jobs := make(chan spi.StoredAccount, len(matched))
		for _, a := range matched {
			jobs <- a
		}
		close(jobs)
		var wkMu sync.Mutex
		var wkWG sync.WaitGroup
		wkWG.Add(workers)
		for w := 0; w < workers; w++ {
			go func() {
				defer wkWG.Done()
				for a := range jobs {
					err := wc.WakeupAccount(ctx, a, task.Model)
					wkMu.Lock()
					if err != nil {
						entry.Failed++
					} else {
						entry.Succeeded++
					}
					wkMu.Unlock()
				}
			}()
		}
		wkWG.Wait()
	}
	nowMs := time.Now().UnixMilli()
	entry.DurationMs = nowMs - startMs
	entry.Summary = fmt.Sprintf("成功 %d / 失败 %d", entry.Succeeded, entry.Failed)

	task.LastStatus = "ok"
	if entry.Total == 0 {
		task.LastStatus = "failed"
		entry.Summary = "没有可唤醒的目标账号"
	} else if entry.Failed > 0 && entry.Succeeded == 0 {
		task.LastStatus = "failed"
	} else if entry.Failed > 0 {
		task.LastStatus = "partial"
	}
	task.LastSummary = entry.Summary
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	c.wakeMu.Lock()
	err = c.repo.FinishWakeupTask(finishCtx, task)
	c.wakeMu.Unlock()
	err = errors.Join(err, c.repo.AppendWakeupHistory(finishCtx, entry))
	c.host.NotifyPlatformChanged(task.Platform)
	return entry, err
}
