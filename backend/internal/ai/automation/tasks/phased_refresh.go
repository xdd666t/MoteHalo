package tasks

import (
	"context"
	"sync"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

// LaunchPhasedRefresh 异步启动双轨分阶段批量刷新：先按序刷新当前筛选可见项，再按序刷新已筛选隐藏项。
// 当目标总数为 0 时立刻广播 completed 事件，避免前端刷新态永久转圈。
func (r *RefreshRunner) LaunchPhasedRefresh(kind string, visibleTargets, hiddenTargets []RefreshTarget, force bool) string {
	taskID := "rf_" + spi.RandomHex(6)
	host := r.currentHost()
	if len(visibleTargets)+len(hiddenTargets) == 0 {
		if host != nil {
			host.BroadcastProgress(spi.ProgressEvent{
				TaskID:    taskID,
				Kind:      kind,
				Done:      0,
				Completed: 0,
				Total:     0,
				Status:    "completed",
				Message:   i18n.T("ai.automation.rfNoTargets"),
				Tracks: []spi.ProgressTrack{
					{Key: "visible", Label: i18n.T("ai.automation.rfTrackVisible"), Status: "skipped", Total: 0},
					{Key: "hidden", Label: i18n.T("ai.automation.rfTrackHidden"), Status: "skipped", Total: 0},
				},
			})
		}
		return taskID
	}
	runCtx := r.bgCtx
	if runCtx == nil {
		runCtx = context.Background()
	}
	visCopy := append([]RefreshTarget(nil), visibleTargets...)
	hidCopy := append([]RefreshTarget(nil), hiddenTargets...)
	r.spawnFn(func() {
		runtimeCtx, done := r.registerRefreshTask(runCtx, taskID)
		defer done()
		runtimeCtx = spi.WithQuotaOnlyRefresh(runtimeCtx)
		r.runPhasedOrderedRefreshSync(runtimeCtx, taskID, kind, visCopy, hidCopy, force)
	})
	return taskID
}

type phasedRefreshState struct {
	runner       *RefreshRunner
	host         HostPort
	taskID       string
	kind         string
	total        int
	visibleTrack spi.ProgressTrack
	hiddenTrack  spi.ProgressTrack

	mu        sync.Mutex
	completed int
	succeeded int
	failed    int
	touched   map[string]bool
	failures  []spi.ProgressFailureItem
}

func newPhasedRefreshState(runner *RefreshRunner, host HostPort, taskID, kind string, visCount, hidCount int) *phasedRefreshState {
	visStatus := "pending"
	if visCount == 0 {
		visStatus = "skipped"
	}
	hidStatus := "pending"
	if hidCount == 0 {
		hidStatus = "skipped"
	}
	return &phasedRefreshState{
		runner:       runner,
		host:         host,
		taskID:       taskID,
		kind:         kind,
		total:        visCount + hidCount,
		visibleTrack: spi.ProgressTrack{Key: "visible", Label: i18n.T("ai.automation.rfTrackVisible"), Status: visStatus, Total: visCount},
		hiddenTrack:  spi.ProgressTrack{Key: "hidden", Label: i18n.T("ai.automation.rfTrackHidden"), Status: hidStatus, Total: hidCount},
		touched:      make(map[string]bool),
	}
}

func (s *phasedRefreshState) emitLocked(status, activeTrack, currentKey, currentLabel string) {
	s.host.BroadcastProgress(spi.ProgressEvent{
		TaskID:       s.taskID,
		Kind:         s.kind,
		Status:       status,
		Done:         s.completed,
		Completed:    s.completed,
		Total:        s.total,
		Succeeded:    s.succeeded,
		Failed:       s.failed,
		CurrentKey:   currentKey,
		CurrentLabel: currentLabel,
		Label:        currentLabel,
		Message:      currentLabel,
		ActiveTrack:  activeTrack,
		Tracks:       []spi.ProgressTrack{s.visibleTrack, s.hiddenTrack},
		Failures:     append([]spi.ProgressFailureItem(nil), s.failures...),
	})
}

func (s *phasedRefreshState) cancelLocked() {
	for _, t := range []*spi.ProgressTrack{&s.visibleTrack, &s.hiddenTrack} {
		if t.Status == "running" || t.Status == "pending" {
			t.Status = "cancelled"
			t.CurrentKey, t.CurrentLabel = "", ""
		}
	}
	s.emitLocked("cancelled", "", "", i18n.T("ai.automation.rfCancelledLabel"))
}

func (s *phasedRefreshState) runPhase(ctx context.Context, track *spi.ProgressTrack, phaseTargets []RefreshTarget, force bool) bool {
	if len(phaseTargets) == 0 {
		return true
	}
	firstLabel := spi.NonEmptyOr(phaseTargets[0].Label, phaseTargets[0].AccountID)
	s.mu.Lock()
	track.Status = "running"
	track.CurrentKey = phaseTargets[0].Key()
	track.CurrentLabel = firstLabel
	s.emitLocked("running", track.Key, phaseTargets[0].Key(), firstLabel)
	s.mu.Unlock()

	platOrder, byPlat := groupTargetsByPlatform(phaseTargets)
	aborted := false
	runOnePlat := func(list []RefreshTarget) {
		if !s.runPhasePlatformList(ctx, track, list, force) {
			s.mu.Lock()
			aborted = true
			s.mu.Unlock()
		}
	}
	if len(platOrder) <= 1 {
		runOnePlat(phaseTargets)
	} else {
		var wg sync.WaitGroup
		wg.Add(len(platOrder))
		for _, p := range platOrder {
			items := byPlat[p]
			go func(list []RefreshTarget) {
				defer wg.Done()
				runOnePlat(list)
			}(items)
		}
		wg.Wait()
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if aborted {
		return false
	}
	track.Status = "completed"
	track.CurrentKey = ""
	track.CurrentLabel = ""
	return true
}

func (s *phasedRefreshState) runPhasePlatformList(ctx context.Context, track *spi.ProgressTrack, list []RefreshTarget, force bool) bool {
	platID := ""
	if len(list) > 0 {
		platID = list[0].Platform
	}
	_, minMs, maxMs := s.runner.resolveRefreshPacing(s.host, platID, false)
	for idx, tk := range list {
		if ctx.Err() != nil {
			return false
		}
		if idx > 0 && s.runner.env != nil && maxMs > 0 && !s.runner.env.SleepWithJitter(ctx, minMs, maxMs) {
			return false
		}
		err := s.host.RefreshAccount(ctx, tk.Platform, tk.AccountID, force)
		if err != nil && ctx.Err() != nil {
			return false
		}
		s.recordPhaseResult(track, list, idx, tk, err)
	}
	return true
}

func (s *phasedRefreshState) recordPhaseResult(track *spi.ProgressTrack, list []RefreshTarget, idx int, tk RefreshTarget, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.failed++
		track.Failed++
		s.failures = appendProgressFailure(s.failures, tk, err)
	} else {
		s.succeeded++
		track.Succeeded++
		s.touched[tk.Platform] = true
	}
	s.completed++
	track.Completed++
	track.Done = track.Completed
	if idx+1 < len(list) {
		next := list[idx+1]
		nextLabel := spi.NonEmptyOr(next.Label, next.AccountID)
		track.CurrentKey = next.Key()
		track.CurrentLabel = nextLabel
		s.emitLocked("running", track.Key, next.Key(), nextLabel)
	} else if track.Completed < track.Total {
		curLabel := spi.NonEmptyOr(tk.Label, tk.AccountID)
		s.emitLocked("running", track.Key, tk.Key(), curLabel)
	} else {
		track.CurrentKey = ""
		track.CurrentLabel = ""
	}
}

func (r *RefreshRunner) runPhasedOrderedRefreshSync(
	ctx context.Context,
	taskID, kind string,
	visibleTargets, hiddenTargets []RefreshTarget,
	force bool,
) {
	host := r.currentHost()
	total := len(visibleTargets) + len(hiddenTargets)
	if total == 0 || host == nil {
		return
	}
	state := newPhasedRefreshState(r, host, taskID, kind, len(visibleTargets), len(hiddenTargets))
	if !state.runPhase(ctx, &state.visibleTrack, visibleTargets, force) {
		state.mu.Lock()
		state.cancelLocked()
		state.mu.Unlock()
		return
	}
	if len(hiddenTargets) > 0 && !state.runPhase(ctx, &state.hiddenTrack, hiddenTargets, force) {
		state.mu.Lock()
		state.cancelLocked()
		state.mu.Unlock()
		return
	}
	if r.evalGuard != nil {
		for p := range state.touched {
			r.evalGuard(ctx, p)
		}
	}
	state.mu.Lock()
	status, msg := resolveRefreshFinishOutcome(total, state.succeeded, state.failed)
	state.emitLocked(status, "", "", msg)
	state.mu.Unlock()
}
