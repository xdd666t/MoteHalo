package tasks

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/store"
	"motehalo/backend/internal/core/i18n"
)

// WakeupRunner 负责通用定时唤醒任务的持久化管理、定时巡检与并发执行。
type WakeupRunner struct {
	repo    *store.Repository
	env     *hostenv.Env
	hostFn  func() HostPort
	spawnFn func(func())
	bgCtx   context.Context
	wakeCh  chan struct{}

	mu      sync.Mutex
	running map[string]bool
}

func NewWakeupRunner(repo *store.Repository, env *hostenv.Env, hostFn func() HostPort, spawnFn func(func()), bgCtx context.Context) *WakeupRunner {
	return &WakeupRunner{
		repo:    repo,
		env:     env,
		hostFn:  hostFn,
		spawnFn: spawnFn,
		bgCtx:   bgCtx,
		wakeCh:  make(chan struct{}, 1),
		running: make(map[string]bool),
	}
}

func (w *WakeupRunner) currentHost() HostPort {
	if w == nil || w.hostFn == nil {
		return nil
	}
	return w.hostFn()
}

func (w *WakeupRunner) WakeWakeupLoop() {
	if w != nil {
		wakeChan(w.wakeCh)
	}
}

func (w *WakeupRunner) RunWakeupLoop() {
	if w == nil || w.bgCtx == nil {
		return
	}
	slots := make(chan struct{}, 4)
	var queued sync.Map
	dispatch := func(id string, run func()) {
		if _, ok := queued.LoadOrStore(id, struct{}{}); ok {
			return
		}
		w.spawnFn(func() {
			defer queued.Delete(id)
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
				run()
			case <-w.bgCtx.Done():
			}
		})
	}
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	for {
		select {
		case <-w.bgCtx.Done():
			return
		case <-w.wakeCh:
		case <-timer.C:
		}
		timer.Reset(w.TickWakeupTasks(w.bgCtx, dispatch))
	}
}

func (w *WakeupRunner) UpsertWakeupTask(ctx context.Context, in spi.WakeupTaskInput) (spi.WakeupTask, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	plat := strings.ToLower(strings.TrimSpace(in.Platform))
	if plat == "" {
		return spi.WakeupTask{}, errors.New(i18n.T("ai.automation.wkPlatformRequired"))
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
		old, err := w.lookupWakeup(ctx, task.ID)
		if err != nil {
			return task, err
		}
		if old.Platform != plat {
			return task, errors.New(i18n.T("ai.automation.wkCannotChangePlatform"))
		}
		task.CreatedAt, task.LastRunAt, task.LastStatus, task.LastSummary = old.CreatedAt, old.LastRunAt, old.LastStatus, old.LastSummary
	}
	if mode == "schedule" {
		normalized, err := normalizeWakeupScheduleTimes(in.Times, task.Enabled)
		if err != nil {
			return task, err
		}
		task.Times = normalized
	}
	if task.Name == "" {
		task.Name = i18n.T("ai.automation.wkDefaultName", i18n.Vars{"plat": plat})
	}
	if err := w.repo.SaveWakeupTask(ctx, task); err != nil {
		return spi.WakeupTask{}, err
	}
	w.WakeWakeupLoop()
	return task, nil
}

func normalizeWakeupScheduleTimes(rawTimes []string, enabled bool) ([]string, error) {
	var times []string
	for _, raw := range rawTimes {
		tm, err := time.Parse("15:04", strings.TrimSpace(raw))
		if err != nil {
			return nil, errors.New(i18n.T("ai.automation.wkInvalidTime", i18n.Vars{"raw": raw}))
		}
		normalized := tm.Format("15:04")
		if !slices.Contains(times, normalized) {
			times = append(times, normalized)
		}
	}
	if enabled && len(times) == 0 {
		return nil, errors.New(i18n.T("ai.automation.wkNeedTime"))
	}
	return times, nil
}

func (w *WakeupRunner) DeleteWakeupTask(ctx context.Context, id string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.repo.DeleteWakeupTask(ctx, id)
}

func (w *WakeupRunner) ListWakeupHistory(ctx context.Context, platform string) ([]spi.WakeupHistoryEntry, error) {
	return w.repo.ListWakeupHistory(ctx, platform)
}

func (w *WakeupRunner) lookupWakeup(ctx context.Context, id string) (spi.WakeupTask, error) {
	tasks, err := w.repo.ListWakeupTasks(ctx, "all")
	if err != nil {
		return spi.WakeupTask{}, err
	}
	for _, t := range tasks {
		if t.ID == id {
			return t, nil
		}
	}
	return spi.WakeupTask{}, errors.New(i18n.T("ai.automation.wkNotFound"))
}

func (w *WakeupRunner) RunWakeupTaskNow(ctx context.Context, id string) (spi.WakeupHistoryEntry, error) {
	return w.executeWakeupTask(ctx, id, "manual", time.Now())
}

// 休眠恢复只补最近五分钟内的最后一个时间点，避免集中消耗额度。
func ScheduleDue(t spi.WakeupTask, now time.Time) bool {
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

func (w *WakeupRunner) TickWakeupTasks(ctx context.Context, dispatch func(string, func())) time.Duration {
	interval := 30 * time.Second
	host := w.currentHost()
	tasks, err := w.repo.ListWakeupTasks(ctx, "all")
	if err != nil || len(tasks) == 0 || host == nil {
		return interval
	}
	now := time.Now()
	for _, t := range tasks {
		if !t.Enabled {
			continue
		}
		plug, ok := host.Plugin(t.Platform)
		if !ok || !plug.Descriptor().SupportsWakeup || spi.ResolveCapabilities(plug).AutoGuard.Wakeup == nil {
			continue
		}
		if t.Mode == "on_reset" {
			interval = time.Duration(ResetDueGraceMs/2) * time.Millisecond
		} else if !ScheduleDue(t, now) {
			continue
		}
		taskID := t.ID
		dispatch(taskID, func() {
			if _, err := w.executeWakeupTask(ctx, taskID, "scheduled", now); err != nil && ctx.Err() == nil && w.env != nil && w.env.Log != nil {
				w.env.Log.Warn("ai.wakeup", "%s", i18n.T("ai.automation.wkRunFailLog", i18n.Vars{"id": taskID, "err": err}))
			}
		})
	}
	return interval
}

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

type wakeupPlan struct {
	task    spi.WakeupTask
	entry   spi.WakeupHistoryEntry
	host    HostPort
	wc      spi.WakeupCapable
	matched []spi.StoredAccount
	startMs int64
	skip    bool
}

func (w *WakeupRunner) executeWakeupTask(ctx context.Context, id, trigger string, now time.Time) (spi.WakeupHistoryEntry, error) {
	plan, err := w.prepareWakeupPlan(ctx, id, trigger, now)
	if err != nil || plan.skip {
		return plan.entry, err
	}
	defer func() {
		w.mu.Lock()
		delete(w.running, id)
		w.mu.Unlock()
	}()

	plan.entry.Total = len(plan.matched)
	plan.entry.Succeeded, plan.entry.Failed = runWakeupBatch(ctx, plan.wc, plan.matched, plan.task.Model)
	return w.finishWakeupPlan(ctx, plan)
}

func (w *WakeupRunner) prepareWakeupPlan(ctx context.Context, id, trigger string, now time.Time) (wakeupPlan, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	var plan wakeupPlan
	if w.running[id] {
		return plan, errors.New(i18n.T("ai.automation.wkAlreadyRunning"))
	}
	task, err := w.lookupWakeup(ctx, id)
	if err != nil {
		return plan, err
	}
	resetCutoff, skip := resolveWakeupScheduleCutoff(task, trigger, now)
	if skip {
		plan.skip = true
		return plan, nil
	}
	host := w.currentHost()
	if host == nil {
		return plan, errors.New(i18n.T("ai.automation.wkServiceUnavailable"))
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
	plug, wc, capErr := w.resolveWakeupPlugin(ctx, host, &entry, task.Platform, startMs)
	if capErr != nil {
		plan.entry = entry
		return plan, capErr
	}
	matched, err := w.selectWakeupTargets(ctx, plug, task, resetCutoff)
	if err != nil {
		plan.entry = entry
		return plan, err
	}
	if resetCutoff > 0 && len(matched) == 0 {
		plan.entry = entry
		plan.skip = true
		return plan, nil
	}
	task.LastRunAt = startMs
	if resetCutoff > 0 {
		task.LastRunAt = resetCutoff
	}
	task.LastStatus = "running"
	task.LastSummary = i18n.T("ai.automation.wkRunning")
	if err := w.repo.SaveWakeupTask(ctx, task); err != nil {
		plan.entry = entry
		return plan, err
	}
	if w.running == nil {
		w.running = make(map[string]bool)
	}
	w.running[id] = true
	return wakeupPlan{task: task, entry: entry, host: host, wc: wc, matched: matched, startMs: startMs}, nil
}

func resolveWakeupScheduleCutoff(task spi.WakeupTask, trigger string, now time.Time) (resetCutoff int64, skip bool) {
	if trigger != "scheduled" {
		return 0, false
	}
	if !task.Enabled {
		return 0, true
	}
	if task.Mode == "on_reset" {
		return now.UnixMilli(), false
	}
	if !ScheduleDue(task, now) {
		return 0, true
	}
	return 0, false
}

func (w *WakeupRunner) resolveWakeupPlugin(
	ctx context.Context,
	host HostPort,
	entry *spi.WakeupHistoryEntry,
	platform string,
	startMs int64,
) (spi.PlatformPlugin, spi.WakeupCapable, error) {
	plug, ok := host.Plugin(platform)
	if !ok {
		entry.Summary = i18n.T("ai.automation.wkPlatformUnregistered")
		entry.DurationMs = time.Now().UnixMilli() - startMs
		return nil, nil, errors.Join(errors.New(entry.Summary), w.repo.AppendWakeupHistory(ctx, *entry))
	}
	wc := spi.ResolveCapabilities(plug).AutoGuard.Wakeup
	if wc == nil {
		entry.Summary = i18n.T("ai.automation.wkUnsupported")
		entry.DurationMs = time.Now().UnixMilli() - startMs
		return nil, nil, errors.Join(errors.New(entry.Summary), w.repo.AppendWakeupHistory(ctx, *entry))
	}
	return plug, wc, nil
}

func (w *WakeupRunner) selectWakeupTargets(
	ctx context.Context,
	plug spi.PlatformPlugin,
	task spi.WakeupTask,
	resetCutoff int64,
) ([]spi.StoredAccount, error) {
	accs, err := w.repo.ListAccounts(ctx, task.Platform)
	if err != nil {
		return nil, err
	}
	idFilter := make(map[string]bool, len(task.AccountIDs))
	for _, aid := range task.AccountIDs {
		idFilter[aid] = true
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
	return matched, nil
}

func runWakeupBatch(ctx context.Context, wc spi.WakeupCapable, matched []spi.StoredAccount, model string) (succeeded, failed int) {
	if len(matched) <= 1 {
		for _, a := range matched {
			if err := wc.WakeupAccount(ctx, a, model); err != nil {
				failed++
			} else {
				succeeded++
			}
		}
		return succeeded, failed
	}
	workers := min(3, len(matched))
	jobs := make(chan spi.StoredAccount, len(matched))
	for _, a := range matched {
		jobs <- a
	}
	close(jobs)
	var mu sync.Mutex
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			for a := range jobs {
				err := wc.WakeupAccount(ctx, a, model)
				mu.Lock()
				if err != nil {
					failed++
				} else {
					succeeded++
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return succeeded, failed
}

func (w *WakeupRunner) finishWakeupPlan(ctx context.Context, plan wakeupPlan) (spi.WakeupHistoryEntry, error) {
	entry := plan.entry
	task := plan.task
	entry.DurationMs = time.Now().UnixMilli() - plan.startMs
	entry.Summary = i18n.T("ai.automation.wkResultSummary", i18n.Vars{"ok": entry.Succeeded, "fail": entry.Failed})

	task.LastStatus = "ok"
	if entry.Total == 0 {
		task.LastStatus = "failed"
		entry.Summary = i18n.T("ai.automation.wkNoTargets")
	} else if entry.Failed > 0 && entry.Succeeded == 0 {
		task.LastStatus = "failed"
	} else if entry.Failed > 0 {
		task.LastStatus = "partial"
	}
	task.LastSummary = entry.Summary

	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	w.mu.Lock()
	err := w.repo.FinishWakeupTask(finishCtx, task)
	w.mu.Unlock()
	err = errors.Join(err, w.repo.AppendWakeupHistory(finishCtx, entry))
	plan.host.NotifyPlatformChanged(task.Platform)
	return entry, err
}
