package safety

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"strings"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
)

const (
	switchCooldownMinMs = 3000
	switchCooldownMaxMs = 5000
)

type switchProgressRun struct {
	taskID        string
	platform      string
	accountID     string
	label         string
	trigger       string
	expectRestart bool
	steps         []spi.SwitchProgressStep
	stepStarts    map[string]time.Time
	activePhase   string
}

func defaultSwitchSteps(expectRestart bool) []spi.SwitchProgressStep {
	stopStatus := "pending"
	cooldownStatus := "pending"
	launchStatus := "pending"
	if !expectRestart {
		stopStatus = "skipped"
		cooldownStatus = "skipped"
		launchStatus = "skipped"
	}
	return []spi.SwitchProgressStep{
		{Key: "prepare", Title: i18n.T("ai.automation.stepPrepare"), Status: "running", Detail: i18n.T("ai.automation.stepPrepareDetail")},
		{Key: "stop_client", Title: i18n.T("ai.automation.stepStop"), Status: stopStatus},
		{Key: "write_creds", Title: i18n.T("ai.automation.stepWrite"), Status: "pending"},
		{Key: "cooldown", Title: i18n.T("ai.automation.stepCooldown"), Status: cooldownStatus},
		{Key: "launch_client", Title: i18n.T("ai.automation.stepLaunch"), Status: launchStatus},
		{Key: "verify", Title: i18n.T("ai.automation.stepVerify"), Status: "pending"},
	}
}

func (s *SwitchSafety) beginSwitchProgress(taskID, plat, accountID, label, trigger string, expectRestart bool) {
	if s == nil || s.env == nil || strings.TrimSpace(taskID) == "" {
		return
	}
	now := time.Now()
	run := &switchProgressRun{
		taskID:        taskID,
		platform:      plat,
		accountID:     accountID,
		label:         label,
		trigger:       trigger,
		expectRestart: expectRestart,
		steps:         defaultSwitchSteps(expectRestart),
		stepStarts:    map[string]time.Time{"prepare": now},
		activePhase:   "prepare",
	}
	s.runsMu.Lock()
	if s.runs == nil {
		s.runs = make(map[string]*switchProgressRun)
	}
	s.runs[taskID] = run
	ev := run.buildEventLocked("running", i18n.T("ai.automation.stepPrepareDetail"), 0)
	s.runsMu.Unlock()
	s.env.Broadcast("ai.progress", ev)
}

// BeginCustomSwitchProgress 为平台自定义切换流程（如本地网关接管/恢复）开启完整的分步进度会话。
func (s *SwitchSafety) BeginCustomSwitchProgress(taskID, plat, accountID, label, trigger string, steps []spi.SwitchProgressStep) {
	if s == nil || s.env == nil || strings.TrimSpace(taskID) == "" {
		return
	}
	copied := make([]spi.SwitchProgressStep, len(steps))
	copy(copied, steps)
	if len(copied) == 0 {
		copied = defaultSwitchSteps(true)
	}
	now := time.Now()
	activePhase := ""
	stepStarts := make(map[string]time.Time, len(copied))
	initialMsg := ""
	for i := range copied {
		if copied[i].Status == "running" {
			activePhase = copied[i].Key
			stepStarts[copied[i].Key] = now
			initialMsg = copied[i].Detail
			break
		}
	}
	if activePhase == "" {
		for i := range copied {
			if copied[i].Status != "skipped" {
				copied[i].Status = "running"
				activePhase = copied[i].Key
				stepStarts[copied[i].Key] = now
				initialMsg = copied[i].Detail
				break
			}
		}
	}
	run := &switchProgressRun{
		taskID:        taskID,
		platform:      plat,
		accountID:     accountID,
		label:         label,
		trigger:       trigger,
		expectRestart: true,
		steps:         copied,
		stepStarts:    stepStarts,
		activePhase:   activePhase,
	}
	s.runsMu.Lock()
	if s.runs == nil {
		s.runs = make(map[string]*switchProgressRun)
	}
	s.runs[taskID] = run
	ev := run.buildEventLocked("running", initialMsg, 0)
	s.runsMu.Unlock()
	s.env.Broadcast("ai.progress", ev)
}

// FinishCustomSwitchProgress 结束平台自定义切换流程并广播终态（completed 或 failed），确保前端进度永不卡住。
func (s *SwitchSafety) FinishCustomSwitchProgress(taskID, plat, accountID, label, trigger, message, warning string, err error) {
	s.finishSwitchProgress(taskID, plat, accountID, label, trigger, message, warning, err)
}

func (s *SwitchSafety) EmitStage(taskID string, step, total int, label, message string) {
	if s == nil || s.env == nil {
		return
	}
	phase := mapLegacyStageToPhase(step, total, message)
	s.emitPhaseInternal(taskID, phase, label, message, 0)
}

func (s *SwitchSafety) EmitPhase(taskID, phase, label, detail string) {
	if s == nil || s.env == nil {
		return
	}
	s.emitPhaseInternal(taskID, strings.TrimSpace(phase), label, detail, 0)
}

// WaitSwitchCooldown 在写盘后与重启前执行 3–5 秒随机自然冷却，并持续推送倒计时进度；
// 隔离测试环境自动跳过真实等待，保持单测毫秒级完成。
func (s *SwitchSafety) WaitSwitchCooldown(ctx context.Context, taskID, label string) error {
	if s == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if s.env != nil && s.env.IsolatedHost() {
		s.emitPhaseInternal(taskID, "cooldown", label, i18n.T("ai.automation.cooldownDoneInstant"), 0)
		return nil
	}
	totalMs := randomRangeInt(switchCooldownMinMs, switchCooldownMaxMs)
	totalDur := time.Duration(totalMs) * time.Millisecond
	started := time.Now()
	deadline := started.Add(totalDur)

	for {
		rem := time.Until(deadline)
		if rem <= 0 {
			s.emitPhaseInternal(taskID, "cooldown", label, i18n.T("ai.automation.cooldownDone", i18n.Vars{"sec": fmt.Sprintf("%.1f", totalDur.Seconds())}), int64(totalMs))
			return nil
		}
		detail := i18n.T("ai.automation.cooldownTick", i18n.Vars{"sec": fmt.Sprintf("%.1f", rem.Seconds())})
		s.emitPhaseInternal(taskID, "cooldown", label, detail, int64(totalMs))
		wait := min(rem, 250*time.Millisecond)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
}

func (s *SwitchSafety) finishSwitchProgress(taskID, plat, accountID, label, trigger, message, warning string, err error) {
	if s == nil || s.env == nil {
		return
	}
	s.runsMu.Lock()
	run := s.runs[taskID]
	delete(s.runs, taskID)
	if run == nil {
		s.runsMu.Unlock()
		ev := spi.ProgressEvent{
			TaskID: taskID, Kind: "switch_account", Platform: plat, AccountID: accountID,
			Trigger: trigger, Label: label, Done: 1, Completed: 1, Total: 1,
			Message: message, CurrentLabel: message, Status: "completed", Succeeded: 1,
		}
		if err != nil {
			ev.Status, ev.Succeeded, ev.Failed = "failed", 0, 1
		}
		s.env.Broadcast("ai.progress", ev)
		return
	}
	now := time.Now()
	if label != "" {
		run.label = label
	}
	if err != nil {
		run.markFailedLocked(now, message)
		ev := run.buildEventLocked("failed", message, 0)
		ev.Failed = 1
		s.runsMu.Unlock()
		s.env.Broadcast("ai.progress", ev)
		return
	}
	run.markCompletedLocked(now, message, warning)
	ev := run.buildEventLocked("completed", message, 0)
	ev.Succeeded = 1
	s.runsMu.Unlock()
	s.env.Broadcast("ai.progress", ev)
}

func (s *SwitchSafety) emitPhaseInternal(taskID, phase, label, detail string, cooldownMs int64) {
	s.runsMu.Lock()
	run := s.runs[taskID]
	if run == nil {
		s.runsMu.Unlock()
		if strings.TrimSpace(taskID) == "" {
			return
		}
		curLabel := spi.NonEmptyOr(detail, label)
		s.env.Broadcast("ai.progress", spi.ProgressEvent{
			TaskID: taskID, Kind: "switch_account", Phase: phase, Detail: detail,
			CooldownMs: cooldownMs, Label: label, CurrentLabel: curLabel,
			Done: 1, Completed: 1, Total: 6, Message: detail, Status: "running",
		})
		return
	}
	if label != "" {
		run.label = label
	}
	run.transitionToLocked(time.Now(), phase, detail)
	ev := run.buildEventLocked("running", detail, cooldownMs)
	s.runsMu.Unlock()
	s.env.Broadcast("ai.progress", ev)
}

func (r *switchProgressRun) transitionToLocked(now time.Time, phase, detail string) {
	targetIdx := -1
	for i := range r.steps {
		if r.steps[i].Key == phase {
			targetIdx = i
			break
		}
	}
	if targetIdx < 0 {
		return
	}
	for i := 0; i < targetIdx; i++ {
		if r.steps[i].Status == "running" {
			r.steps[i].Status = "done"
			if st, ok := r.stepStarts[r.steps[i].Key]; ok {
				r.steps[i].ElapsedMs = max(1, now.Sub(st).Milliseconds())
			}
		} else if r.steps[i].Status == "pending" {
			r.steps[i].Status = "skipped"
		}
	}
	cur := &r.steps[targetIdx]
	if cur.Status != "running" {
		r.stepStarts[cur.Key] = now
	}
	cur.Status = "running"
	if strings.TrimSpace(detail) != "" {
		cur.Detail = detail
	}
	r.activePhase = phase
}

func (r *switchProgressRun) markFailedLocked(now time.Time, errText string) {
	marked := false
	for i := range r.steps {
		if r.steps[i].Status == "running" {
			r.steps[i].Status = "failed"
			r.steps[i].Detail = errText
			if st, ok := r.stepStarts[r.steps[i].Key]; ok {
				r.steps[i].ElapsedMs = max(1, now.Sub(st).Milliseconds())
			}
			marked = true
			break
		}
	}
	if !marked && len(r.steps) > 0 {
		last := &r.steps[len(r.steps)-1]
		last.Status = "failed"
		last.Detail = errText
	}
}

func (r *switchProgressRun) markCompletedLocked(now time.Time, message, warning string) {
	for i := range r.steps {
		if r.steps[i].Status == "running" {
			r.steps[i].Status = "done"
			if st, ok := r.stepStarts[r.steps[i].Key]; ok {
				r.steps[i].ElapsedMs = max(1, now.Sub(st).Milliseconds())
			}
		} else if r.steps[i].Status == "pending" {
			r.steps[i].Status = "done"
		}
	}
	if len(r.steps) > 0 {
		last := &r.steps[len(r.steps)-1]
		if strings.TrimSpace(warning) != "" {
			last.Status = "warning"
			last.Detail = warning
		} else if strings.TrimSpace(message) != "" {
			last.Detail = message
		}
	}
}

func (r *switchProgressRun) buildEventLocked(status, message string, cooldownMs int64) spi.ProgressEvent {
	stepsCopy := make([]spi.SwitchProgressStep, len(r.steps))
	copy(stepsCopy, r.steps)
	activeTotal := 0
	completed := 0
	for _, st := range stepsCopy {
		if st.Status == "skipped" {
			continue
		}
		activeTotal++
		if st.Status == "done" || st.Status == "warning" {
			completed++
		}
	}
	if activeTotal == 0 {
		activeTotal = len(stepsCopy)
	}
	return spi.ProgressEvent{
		TaskID:       r.taskID,
		Kind:         "switch_account",
		Platform:     r.platform,
		AccountID:    r.accountID,
		Trigger:      r.trigger,
		Phase:        r.activePhase,
		Detail:       message,
		CooldownMs:   cooldownMs,
		Done:         completed,
		Completed:    completed,
		Total:        activeTotal,
		Label:        r.label,
		CurrentLabel: spi.NonEmptyOr(message, r.label),
		Message:      message,
		Status:       status,
		Steps:        stepsCopy,
	}
}

func mapLegacyStageToPhase(step, total int, msg string) string {
	low := strings.ToLower(strings.TrimSpace(msg))
	switch {
	// @i18n-ignore: legacy stage keyword matching
	case strings.Contains(low, "冷却") || strings.Contains(low, "cooldown"):
		return "cooldown"
	// @i18n-ignore: legacy stage keyword matching
	case strings.Contains(low, "核验") || strings.Contains(low, "verify"):
		return "verify"
	// @i18n-ignore: legacy stage keyword matching
	case strings.Contains(low, "关闭") || strings.Contains(low, "退出") || strings.Contains(low, "停"):
		return "stop_client"
	// @i18n-ignore: legacy stage keyword matching
	case strings.Contains(low, "启动") || strings.Contains(low, "重启") || strings.Contains(low, "拉起"):
		return "launch_client"
	// @i18n-ignore: legacy stage keyword matching
	case strings.Contains(low, "写入") || strings.Contains(low, "注入") || strings.Contains(low, "同步") || strings.Contains(low, "回写"):
		return "write_creds"
	}
	if step <= 1 {
		return "prepare"
	}
	if total <= 2 {
		return "write_creds"
	}
	switch step {
	case 2:
		return "stop_client"
	case 3:
		return "write_creds"
	case 4:
		return "launch_client"
	default:
		return "verify"
	}
}

func randomRangeInt(minVal, maxVal int) int {
	if maxVal <= minVal {
		return minVal
	}
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return (minVal + maxVal) / 2
	}
	span := uint64(maxVal - minVal + 1)
	return minVal + int(binary.LittleEndian.Uint64(b[:])%span)
}
