package tasks

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/logging"
)

const (
	maxProgressFailures     = 5
	maxProgressReasonRunes  = 140
)

func appendProgressFailure(list []spi.ProgressFailureItem, tk RefreshTarget, err error) []spi.ProgressFailureItem {
	if err == nil || len(list) >= maxProgressFailures {
		return list
	}
	reason := strings.TrimSpace(logging.RedactSecrets(err.Error()))
	runes := []rune(reason)
	if len(runes) > maxProgressReasonRunes {
		reason = string(runes[:maxProgressReasonRunes-1]) + "…"
	}
	return append(list, spi.ProgressFailureItem{
		Label:  spi.NonEmptyOr(tk.Label, tk.AccountID),
		Reason: reason,
	})
}

func resolveRefreshFinishOutcome(total, succeeded, failed int) (status, message string) {
	if total > 0 && failed >= total {
		return "failed", i18n.T("ai.automation.rfAllFailedMsg", i18n.Vars{"total": total})
	}
	if failed > 0 {
		return "completed", i18n.T("ai.automation.rfPartialMsg", i18n.Vars{"ok": succeeded, "fail": failed})
	}
	return "completed", i18n.T("ai.automation.rfCompletedMsg", i18n.Vars{"total": total})
}

// RefreshRunner 统一管理批量/后台/分阶段配额刷新任务、防风控并发限速与任务取消。
type RefreshRunner struct {
	env       *hostenv.Env
	hostFn    func() HostPort
	spawnFn   func(func())
	evalGuard func(ctx context.Context, platformID string)
	bgCtx     context.Context
	tasks     hostenv.TaskRegistry
}

func NewRefreshRunner(
	env *hostenv.Env,
	hostFn func() HostPort,
	spawnFn func(func()),
	evalGuard func(ctx context.Context, platformID string),
	bgCtx context.Context,
) *RefreshRunner {
	return &RefreshRunner{
		env:       env,
		hostFn:    hostFn,
		spawnFn:   spawnFn,
		evalGuard: evalGuard,
		bgCtx:     bgCtx,
	}
}

func (r *RefreshRunner) currentHost() HostPort {
	if r == nil || r.hostFn == nil {
		return nil
	}
	return r.hostFn()
}

func (r *RefreshRunner) registerRefreshTask(parent context.Context, taskID string) (context.Context, func()) {
	return r.tasks.Register(parent, taskID)
}

// CancelRefresh 终止指定批量刷新任务：已在途的请求会被中断，尚未开始的账号不再刷新。
func (r *RefreshRunner) CancelRefresh(taskID string) bool {
	return r.tasks.Cancel(taskID)
}

func (r *RefreshRunner) broadcastRefreshCancelled(taskID, kind string, completed, total, succeeded, failed int) {
	host := r.currentHost()
	if taskID == "" || host == nil {
		return
	}
	host.BroadcastProgress(spi.ProgressEvent{
		TaskID: taskID, Kind: kind, Label: i18n.T("ai.automation.rfCancelledLabel"),
		Done: completed, Completed: completed, Total: total, Succeeded: succeeded, Failed: failed,
		Message: i18n.T("ai.automation.rfCancelledMsg", i18n.Vars{"done": completed, "total": total}), Status: "cancelled",
	})
}

// LaunchAsyncRefreshTargets 异步启动一批刷新任务并返回 taskID，同时通过 ai.progress 实时汇报进度。
func (r *RefreshRunner) LaunchAsyncRefreshTargets(kind string, targets []RefreshTarget, force bool) string {
	taskID := "rf_" + spi.RandomHex(6)
	host := r.currentHost()
	if len(targets) == 0 {
		if host != nil {
			host.BroadcastProgress(spi.ProgressEvent{
				TaskID: taskID, Kind: kind,
				Done: 0, Completed: 0, Total: 0,
				Status: "completed", Message: i18n.T("ai.automation.rfNoTargets"),
			})
		}
		return taskID
	}
	runCtx := r.bgCtx
	if runCtx == nil {
		runCtx = context.Background()
	}
	cp := append([]RefreshTarget(nil), targets...)
	r.spawnFn(func() {
		runtimeCtx, done := r.registerRefreshTask(runCtx, taskID)
		defer done()
		if kind == "refresh_all" || kind == "batch_refresh" || kind == "background" {
			runtimeCtx = spi.WithQuotaOnlyRefresh(runtimeCtx)
		}
		r.RunRefreshTargetsSync(runtimeCtx, taskID, kind, cp, force, false)
	})
	return taskID
}

type refreshProgressTracker struct {
	host      HostPort
	taskID    string
	kind      string
	total     int
	mu        sync.Mutex
	touched   map[string]bool
	completed int
	succeeded int
	failed    int
	aborted   bool
	failures  []spi.ProgressFailureItem
}

func (p *refreshProgressTracker) markAborted() {
	p.mu.Lock()
	p.aborted = true
	p.mu.Unlock()
}

func (p *refreshProgressTracker) record(t RefreshTarget, err error) {
	p.mu.Lock()
	if err == nil {
		p.succeeded++
		p.touched[t.Platform] = true
	} else {
		p.failed++
		p.failures = appendProgressFailure(p.failures, t, err)
	}
	p.completed++
	if p.taskID != "" && p.host != nil {
		curLabel := spi.NonEmptyOr(t.Label, t.AccountID)
		p.host.BroadcastProgress(spi.ProgressEvent{
			TaskID: p.taskID, Kind: p.kind, Platform: t.Platform,
			CurrentKey: t.Key(), CurrentLabel: curLabel, Label: curLabel,
			Done: p.completed, Completed: p.completed, Total: p.total, Succeeded: p.succeeded, Failed: p.failed,
			Message: fmt.Sprintf("%s (%d/%d)", curLabel, p.completed, p.total), Status: "running",
			Failures: append([]spi.ProgressFailureItem(nil), p.failures...),
		})
	}
	p.mu.Unlock()
}

// RunRefreshTargetsSync 同步执行一批刷新目标并向前端实时汇报进度。
func (r *RefreshRunner) RunRefreshTargetsSync(ctx context.Context, taskID, kind string, targets []RefreshTarget, force, gentle bool) {
	host := r.currentHost()
	total := len(targets)
	if total == 0 || host == nil {
		return
	}
	tracker := &refreshProgressTracker{
		host:    host,
		taskID:  taskID,
		kind:    kind,
		total:   total,
		touched: make(map[string]bool),
	}

	if kind == "batch_refresh" {
		if r.runBatchRefreshTargets(ctx, host, targets, force, func(t RefreshTarget, err error) bool {
			tracker.record(t, err)
			return true
		}) {
			tracker.markAborted()
		}
	} else {
		r.runGroupedPlatformRefresh(ctx, host, targets, force, gentle, tracker)
	}

	if tracker.aborted {
		r.broadcastRefreshCancelled(taskID, kind, tracker.completed, total, tracker.succeeded, tracker.failed)
		return
	}
	if r.evalGuard != nil {
		for p := range tracker.touched {
			r.evalGuard(ctx, p)
		}
	}
	if taskID != "" {
		status, msg := resolveRefreshFinishOutcome(total, tracker.succeeded, tracker.failed)
		host.BroadcastProgress(spi.ProgressEvent{
			TaskID: taskID, Kind: kind, Label: i18n.T("ai.automation.rfCompletedLabel"),
			Done: total, Completed: total, Total: total, Succeeded: tracker.succeeded, Failed: tracker.failed,
			Message: msg, Status: status,
			Failures: append([]spi.ProgressFailureItem(nil), tracker.failures...),
		})
	}
}

func groupTargetsByPlatform(targets []RefreshTarget) ([]string, map[string][]RefreshTarget) {
	platOrder := make([]string, 0, 4)
	byPlat := make(map[string][]RefreshTarget, 4)
	for _, t := range targets {
		p := strings.ToLower(strings.TrimSpace(t.Platform))
		if _, ok := byPlat[p]; !ok {
			platOrder = append(platOrder, p)
		}
		byPlat[p] = append(byPlat[p], t)
	}
	return platOrder, byPlat
}

func (r *RefreshRunner) runGroupedPlatformRefresh(
	ctx context.Context,
	host HostPort,
	targets []RefreshTarget,
	force, gentle bool,
	tracker *refreshProgressTracker,
) {
	platOrder, byPlat := groupTargetsByPlatform(targets)
	runPlat := func(list []RefreshTarget) {
		platID := ""
		if len(list) > 0 {
			platID = list[0].Platform
		}
		_, minMs, maxMs := r.resolveRefreshPacing(host, platID, gentle)
		for i, t := range list {
			if ctx.Err() != nil {
				tracker.markAborted()
				return
			}
			if i > 0 && r.env != nil && maxMs > 0 && !r.env.SleepWithJitter(ctx, minMs, maxMs) {
				tracker.markAborted()
				return
			}
			err := host.RefreshAccount(ctx, t.Platform, t.AccountID, force)
			if err != nil && ctx.Err() != nil {
				tracker.markAborted()
				return
			}
			tracker.record(t, err)
		}
	}
	if len(platOrder) <= 1 {
		runPlat(targets)
		return
	}
	var wg sync.WaitGroup
	wg.Add(len(platOrder))
	for _, p := range platOrder {
		items := byPlat[p]
		go func(list []RefreshTarget) {
			defer wg.Done()
			runPlat(list)
		}(items)
	}
	wg.Wait()
}

func (r *RefreshRunner) resolveRefreshPacing(host HostPort, platformID string, gentle bool) (maxConc, minMs, maxMs int) {
	maxConc = 0
	minMs, maxMs = 250, 600
	if gentle {
		maxMs = 900
	}
	if host == nil {
		return maxConc, minMs, maxMs
	}
	plug, ok := host.Plugin(strings.ToLower(strings.TrimSpace(platformID)))
	if !ok {
		return maxConc, minMs, maxMs
	}
	pac := spi.ResolveCapabilities(plug).Meta.RefreshPacing
	if pac == nil {
		return maxConc, minMs, maxMs
	}
	if mc := pac.RefreshMaxConcurrency(); mc > 0 {
		maxConc = mc
	}
	pMin, pMax := pac.RefreshSpacingMs()
	if pMax > 0 {
		if pMin < 0 {
			pMin = 0
		}
		if pMax < pMin {
			pMax = pMin
		}
		minMs, maxMs = pMin, pMax
	}
	return maxConc, minMs, maxMs
}

func (r *RefreshRunner) runBatchRefreshTargets(
	ctx context.Context,
	host HostPort,
	targets []RefreshTarget,
	force bool,
	onResult func(t RefreshTarget, err error) bool,
) bool {
	immediate, pacedOrder, pacedByPlat := r.splitBatchRefreshTargets(host, targets)

	var (
		abortedMu sync.Mutex
		aborted   bool
	)
	setAborted := func() {
		abortedMu.Lock()
		aborted = true
		abortedMu.Unlock()
	}

	var wg sync.WaitGroup
	if len(immediate) > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.runWorkerPoolTargets(ctx, host, immediate, min(3, len(immediate)), force, onResult, setAborted)
		}()
	}
	for _, plat := range pacedOrder {
		items := pacedByPlat[plat]
		maxConc, minMs, maxMs := r.resolveRefreshPacing(host, plat, false)
		workers := min(max(1, maxConc), len(items))
		wg.Add(1)
		go func(list []RefreshTarget, conc, jMin, jMax int) {
			defer wg.Done()
			if conc <= 1 {
				r.runSequentialPacedTargets(ctx, host, list, jMin, jMax, force, onResult, setAborted)
				return
			}
			r.runWorkerPoolTargets(ctx, host, list, conc, force, onResult, setAborted)
		}(items, workers, minMs, maxMs)
	}
	wg.Wait()
	abortedMu.Lock()
	defer abortedMu.Unlock()
	return aborted
}

func (r *RefreshRunner) splitBatchRefreshTargets(host HostPort, targets []RefreshTarget) (immediate []RefreshTarget, pacedOrder []string, pacedByPlat map[string][]RefreshTarget) {
	pacedOrder = make([]string, 0, 2)
	pacedByPlat = make(map[string][]RefreshTarget)
	for _, t := range targets {
		plat := strings.ToLower(strings.TrimSpace(t.Platform))
		if maxConc, _, _ := r.resolveRefreshPacing(host, plat, false); maxConc > 0 {
			if _, seen := pacedByPlat[plat]; !seen {
				pacedOrder = append(pacedOrder, plat)
			}
			pacedByPlat[plat] = append(pacedByPlat[plat], t)
			continue
		}
		immediate = append(immediate, t)
	}
	return immediate, pacedOrder, pacedByPlat
}

func (r *RefreshRunner) runSequentialPacedTargets(
	ctx context.Context,
	host HostPort,
	list []RefreshTarget,
	jMin, jMax int,
	force bool,
	onResult func(RefreshTarget, error) bool,
	setAborted func(),
) {
	for i, t := range list {
		if ctx.Err() != nil {
			setAborted()
			return
		}
		if i > 0 && r.env != nil && jMax > 0 && !r.env.SleepWithJitter(ctx, jMin, jMax) {
			setAborted()
			return
		}
		err := host.RefreshAccount(ctx, t.Platform, t.AccountID, force)
		if (err != nil && ctx.Err() != nil) || !onResult(t, err) {
			setAborted()
			return
		}
	}
}

func (r *RefreshRunner) runWorkerPoolTargets(
	ctx context.Context,
	host HostPort,
	list []RefreshTarget,
	workers int,
	force bool,
	onResult func(RefreshTarget, error) bool,
	setAborted func(),
) {
	jobs := make(chan RefreshTarget, len(list))
	for _, t := range list {
		jobs <- t
	}
	close(jobs)
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			for t := range jobs {
				if ctx.Err() != nil {
					setAborted()
					return
				}
				err := host.RefreshAccount(ctx, t.Platform, t.AccountID, force)
				if (err != nil && ctx.Err() != nil) || !onResult(t, err) {
					setAborted()
					return
				}
			}
		}()
	}
	wg.Wait()
}
