package rollout

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/process"
	_ "motehalo/backend/internal/feature/codex/locales"
	"motehalo/backend/internal/feature/codex/proto"
)

const (
	codexActiveSessionWindowMs = 15 * 60 * 1000
	codexResumeHeadReadBytes   = 64 * 1024
	codexResumeTailReadBytes   = 128 * 1024
	codexResumeSummaryMaxRunes = 420
)

// TaskResumeRunnerFunc 允许单测注入无副作用的续跑执行桩（生产环境走官方 codex CLI）。
type TaskResumeRunnerFunc func(ctx context.Context, binary string, args []string, workDir string, detached bool) (string, error)

type ResumeDeps struct {
	Svc       spi.RuntimeServices
	DetectCLI func(ctx context.Context) proto.CodexCLIStatus
}

type TaskResumer struct {
	deps             ResumeDeps
	TaskResumeRunner TaskResumeRunnerFunc
}

func NewTaskResumer(deps ResumeDeps) *TaskResumer {
	return &TaskResumer{deps: deps}
}

func (r *TaskResumer) UpdateDeps(deps ResumeDeps) {
	r.deps = deps
}

// CaptureActiveTaskContext 在自动切号前快速定位最近 15 分钟内仍活跃且未完结的 Codex 本地会话。
func (r *TaskResumer) CaptureActiveTaskContext(_ context.Context, nowMs int64) (*spi.TaskResumeContext, bool) {
	if r == nil || r.deps.Svc.Host == nil {
		return nil, false
	}
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	sessionsDir := filepath.Join(r.deps.Svc.Host.HomeDir(), ".codex", "sessions")
	newestPath, newestModMs := findNewestActiveRollout(sessionsDir, nowMs)
	if newestPath == "" {
		return nil, false
	}
	return parseCodexRolloutForResume(newestPath, newestModMs)
}

func findNewestActiveRollout(sessionsDir string, nowMs int64) (string, int64) {
	newestPath := ""
	newestModMs := int64(0)
	_ = filepath.WalkDir(sessionsDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d == nil || d.IsDir() {
			return nil
		}
		name := strings.ToLower(d.Name())
		if !strings.HasPrefix(name, "rollout-") || !strings.HasSuffix(name, ".jsonl") {
			return nil
		}
		info, iErr := d.Info()
		if iErr != nil {
			return nil
		}
		modMs := info.ModTime().UnixMilli()
		if nowMs-modMs > codexActiveSessionWindowMs {
			return nil
		}
		if modMs > newestModMs {
			newestModMs = modMs
			newestPath = path
		}
		return nil
	})
	return newestPath, newestModMs
}

type resumeRolloutRow struct {
	Type    string `json:"type"`
	Payload struct {
		ID            string `json:"id"`
		SessionID     string `json:"session_id"`
		Cwd           string `json:"cwd"`
		Workspace     string `json:"workspace"`
		AccountScoped bool   `json:"account_scoped"`
		Type          string `json:"type"`
		Message       string `json:"message"`
		Error         string `json:"error"`
		Reason        string `json:"reason"`
	} `json:"payload"`
}

func parseCodexRolloutForResume(path string, modMs int64) (*spi.TaskResumeContext, bool) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size() <= 0 {
		return nil, false
	}

	res := &spi.TaskResumeContext{ActiveAtMs: modMs}
	headSize := min(st.Size(), int64(codexResumeHeadReadBytes))
	headBuf := make([]byte, headSize)
	if n, _ := f.ReadAt(headBuf, 0); n > 0 {
		parseRolloutResumeChunk(res, headBuf[:n], st.Size() <= codexResumeTailReadBytes)
	}
	completed := readResumeTailCompleted(f, st.Size(), headBuf[:headSize], res)
	if completed && res.InterruptedHint == "" {
		return nil, false
	}
	if res.SessionID == "" && res.WorkspaceDir == "" {
		return nil, false
	}
	return res, true
}

func readResumeTailCompleted(f *os.File, fileSize int64, headBuf []byte, res *spi.TaskResumeContext) bool {
	if fileSize <= codexResumeTailReadBytes {
		if len(headBuf) == 0 {
			return false
		}
		return parseRolloutResumeChunk(res, headBuf, true)
	}
	tailBuf := make([]byte, codexResumeTailReadBytes)
	n, rErr := f.ReadAt(tailBuf, fileSize-codexResumeTailReadBytes)
	if n <= 0 || (rErr != nil && rErr != io.EOF) {
		return false
	}
	chunk := tailBuf[:n]
	if nl := strings.IndexByte(string(chunk), '\n'); nl >= 0 && nl+1 < len(chunk) {
		chunk = chunk[nl+1:]
	}
	return parseRolloutResumeChunk(res, chunk, true)
}

func parseRolloutResumeChunk(res *spi.TaskResumeContext, raw []byte, isTail bool) bool {
	completed := false
	sc := bufio.NewScanner(strings.NewReader(string(raw)))
	sc.Buffer(make([]byte, 0, 64*1024), 2*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || !strings.HasPrefix(line, "{") {
			continue
		}
		var row resumeRolloutRow
		if json.Unmarshal([]byte(line), &row) != nil {
			continue
		}
		completed = applyResumeRolloutRow(res, &row, isTail, completed)
	}
	return completed
}

func applyResumeRolloutRow(res *spi.TaskResumeContext, row *resumeRolloutRow, isTail, completed bool) bool {
	switch row.Type {
	case "session_meta":
		if id := spi.NonEmptyOr(row.Payload.ID, row.Payload.SessionID); id != "" {
			res.SessionID = id
		}
		if cwd := spi.NonEmptyOr(row.Payload.Cwd, row.Payload.Workspace); cwd != "" {
			res.WorkspaceDir = cwd
		}
		if row.Payload.AccountScoped {
			res.AccountScoped = true
		}
	case "event_msg":
		if !isTail {
			return completed
		}
		return applyResumeEventMsg(res, row, completed)
	}
	return completed
}

func applyResumeEventMsg(res *spi.TaskResumeContext, row *resumeRolloutRow, completed bool) bool {
	switch row.Payload.Type {
	case "user_message":
		if m := strings.TrimSpace(row.Payload.Message); m != "" {
			res.LastUserGoal = truncateEllipsis(m, codexResumeSummaryMaxRunes)
			return false
		}
	case "agent_message":
		if m := strings.TrimSpace(row.Payload.Message); m != "" {
			res.LastProgress = truncateEllipsis(m, codexResumeSummaryMaxRunes)
		}
	case "error", "turn_aborted":
		msg := spi.NonEmptyOr(row.Payload.Message, spi.NonEmptyOr(row.Payload.Error, row.Payload.Reason))
		if msg != "" {
			res.InterruptedHint = truncateEllipsis(msg, 220)
		}
		return false
	case "task_complete":
		return true
	}
	return completed
}

// ResumeInterruptedTask 在 Codex 自动切号完成后执行双模续跑。
func (r *TaskResumer) ResumeInterruptedTask(ctx context.Context, prev *spi.TaskResumeContext, opts spi.TaskResumeOptions) spi.TaskResumeResult {
	nowMs := time.Now().UnixMilli()
	if prev == nil {
		return spi.TaskResumeResult{Attempted: false, Succeeded: true, Mode: "skipped", ExecutedAtMs: nowMs}
	}
	cli := r.deps.DetectCLI(ctx)
	if !cli.Available || strings.TrimSpace(cli.BinaryPath) == "" {
		return failedResumeResult(prev, i18n.T("codex.resumeNoCLI"), nowMs)
	}
	mode := spi.NormalizeTaskResumeMode(opts.Mode)
	runner := r.runCodexResumeCommand
	if r.TaskResumeRunner != nil {
		runner = r.TaskResumeRunner
	}
	if res, done := r.tryDirectResume(ctx, runner, cli.BinaryPath, prev, opts, mode); done {
		return res
	}
	return r.runHandoffRelay(ctx, runner, cli.BinaryPath, prev, opts)
}

func (r *TaskResumer) tryDirectResume(
	ctx context.Context,
	runner TaskResumeRunnerFunc,
	binary string,
	prev *spi.TaskResumeContext,
	opts spi.TaskResumeOptions,
	mode string,
) (spi.TaskResumeResult, bool) {
	tryDirect := mode == spi.TaskResumeModeDirectOnly ||
		(mode == spi.TaskResumeModeAuto && !prev.AccountScoped && strings.TrimSpace(prev.SessionID) != "")
	if !tryDirect || strings.TrimSpace(prev.SessionID) == "" {
		return spi.TaskResumeResult{}, false
	}
	directPrompt := spi.NonEmptyOr(strings.TrimSpace(opts.Prompt), spi.DefaultTaskResumePrompt())
	args := []string{"queue", "--thread", prev.SessionID, "--message", directPrompt, "--resume"}
	out, err := runner(ctx, binary, args, prev.WorkspaceDir, false)
	if err == nil && hasCodexResumeFailureWarning(out) {
		err = errors.New(i18n.T("codex.resumeQueueWarn", truncateEllipsis(out, 160)))
	}
	if err == nil {
		return spi.TaskResumeResult{
			Attempted: true, Succeeded: true, Mode: "direct_resume",
			SessionID: prev.SessionID, WorkspaceDir: prev.WorkspaceDir,
			Message:      i18n.T("codex.resumeDirectOk", shortID(prev.SessionID)),
			ExecutedAtMs: time.Now().UnixMilli(),
		}, true
	}
	if mode == spi.TaskResumeModeDirectOnly {
		return failedResumeResult(prev, i18n.T("codex.resumeDirectFail", err.Error()), time.Now().UnixMilli()), true
	}
	return spi.TaskResumeResult{}, false
}

func (r *TaskResumer) runHandoffRelay(
	ctx context.Context,
	runner TaskResumeRunnerFunc,
	binary string,
	prev *spi.TaskResumeContext,
	opts spi.TaskResumeOptions,
) spi.TaskResumeResult {
	gitSummary := ""
	if opts.IncludeGitStatus && strings.TrimSpace(prev.WorkspaceDir) != "" && r.TaskResumeRunner == nil {
		gitSummary = collectWorkspaceGitStatus(ctx, prev.WorkspaceDir)
	}
	handoffPrompt := spi.BuildTaskHandoffPrompt(prev, opts, gitSummary)
	args := []string{"exec"}
	if strings.TrimSpace(prev.WorkspaceDir) != "" {
		args = append(args, "--cd", prev.WorkspaceDir)
	}
	args = append(args, "--sandbox", "workspace-write", handoffPrompt)
	detail, err := runner(ctx, binary, args, prev.WorkspaceDir, true)
	if err != nil {
		return failedResumeResult(prev, i18n.T("codex.resumeHandoffFail", err.Error()), time.Now().UnixMilli())
	}
	msg := i18n.T("codex.resumeHandoffOk")
	if prev.AccountScoped {
		msg = i18n.T("codex.resumeHandoffScopedOk")
	}
	if detail != "" {
		msg += i18n.WrapParens(detail)
	}
	return spi.TaskResumeResult{
		Attempted: true, Succeeded: true, Mode: "handoff_relay",
		SessionID: prev.SessionID, WorkspaceDir: prev.WorkspaceDir,
		Message: msg, ExecutedAtMs: time.Now().UnixMilli(),
	}
}

func failedResumeResult(prev *spi.TaskResumeContext, errMsg string, nowMs int64) spi.TaskResumeResult {
	return spi.TaskResumeResult{
		Attempted: true, Succeeded: false, Mode: "failed",
		SessionID: prev.SessionID, WorkspaceDir: prev.WorkspaceDir,
		Error: errMsg, ExecutedAtMs: nowMs,
	}
}

func (r *TaskResumer) runCodexResumeCommand(ctx context.Context, binary string, args []string, workDir string, detached bool) (string, error) {
	if detached {
		if r.deps.Svc.Host == nil || r.deps.Svc.Host.Launcher() == nil {
			return "", errors.New(i18n.T("codex.resumeMissingLauncher"))
		}
		pid, err := r.deps.Svc.Host.Launcher().LaunchDetachedWithEnv(binary, args, nil, workDir)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("PID=%d", pid), nil
	}
	runCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	res, err := process.RunCaptured(runCtx, process.CaptureOptions{
		Name: "codex-resume", Executable: binary, Args: args, WorkDir: workDir, MaxOutputBytes: 64 * 1024,
	})
	if err != nil {
		return "", err
	}
	combined := strings.TrimSpace(strings.TrimSpace(string(res.Stdout)) + "\n" + strings.TrimSpace(string(res.Stderr)))
	if res.ExitCode != 0 {
		msg := spi.NonEmptyOr(strings.TrimSpace(string(res.Stderr)), strings.TrimSpace(string(res.Stdout)))
		return combined, fmt.Errorf("exit %d: %s", res.ExitCode, truncateEllipsis(msg, 180))
	}
	return combined, nil
}

func hasCodexResumeFailureWarning(out string) bool {
	low := strings.ToLower(strings.TrimSpace(out))
	if low == "" {
		return false
	}
	for _, kw := range []string{
		"warning:",
		"failed to resume",
		"could not resume",
		"cannot resume",
		"thread not found",
		"session not found",
		"unable to resume",
	} {
		if strings.Contains(low, kw) {
			return true
		}
	}
	return false
}

func collectWorkspaceGitStatus(ctx context.Context, dir string) string {
	gCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	res, err := process.RunCaptured(gCtx, process.CaptureOptions{
		Name: "git-status", Executable: "git", Args: []string{"status", "--short"}, WorkDir: dir, MaxOutputBytes: 8 * 1024,
	})
	if err != nil || res.ExitCode != 0 {
		return ""
	}
	return truncateEllipsis(strings.TrimSpace(string(res.Stdout)), 600)
}

func truncateEllipsis(s string, maxLen int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxLen {
		return string(r)
	}
	return string(r[:maxLen]) + "…"
}

func shortID(id string) string {
	if len(id) <= 12 {
		return id
	}
	return id[:12]
}
