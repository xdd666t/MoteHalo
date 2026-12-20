package process

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"motehalo/backend/internal/core/i18n"
	_ "motehalo/backend/internal/core/locales"
)

const defaultMaxCaptureBytes = 256 * 1024

type localizedError string

func (e localizedError) Error() string { return i18n.T(string(e)) }

// ErrIdleTimeout 表示受管子进程在 IdleTimeout 窗口内完全没有任何 stdout/stderr 输出。
var ErrIdleTimeout error = localizedError("core.process.idleTimeout")

// CaptureOptions 描述短时 CLI 子进程的隔离运行与输出捕获参数。
type CaptureOptions struct {
	Name           string
	Executable     string
	Args           []string
	WorkDir        string
	ExtraEnv       []string
	RemoveEnvKeys  []string
	Stdin          []byte
	KeepStdinOpen  bool
	StopWhenStdout func(stdoutSoFar []byte) bool
	MaxOutputBytes int64
	IdleTimeout    time.Duration
}

// CaptureResult 记录分离后的 stdout/stderr 字节流与退出码。
type CaptureResult struct {
	Stdout   []byte
	Stderr   []byte
	ExitCode int
}

type capturedProcSession struct {
	cmd        *exec.Cmd
	stdoutPipe io.ReadCloser
	stderrPipe io.ReadCloser
	closeStdin func()
	jobHandle  platformJobHandle
}

func startCapturedCommand(opts CaptureOptions) (*capturedProcSession, error) {
	cmd := exec.Command(opts.Executable, opts.Args...)
	configurePlatformCommand(cmd)
	if strings.TrimSpace(opts.WorkDir) != "" {
		cmd.Dir = opts.WorkDir
	}
	cmd.Env = filterAndAppendEnv(os.Environ(), opts.RemoveEnvKeys, opts.ExtraEnv)

	var stdinPipe io.WriteCloser
	var closeStdinOnce sync.Once
	closeStdin := func() {
		closeStdinOnce.Do(func() {
			if stdinPipe != nil {
				_ = stdinPipe.Close()
			}
		})
	}
	if opts.KeepStdinOpen {
		var sErr error
		stdinPipe, sErr = cmd.StdinPipe()
		if sErr != nil {
			return nil, sErr
		}
	} else if len(opts.Stdin) > 0 {
		cmd.Stdin = bytes.NewReader(opts.Stdin)
	}

	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		closeStdin()
		return nil, err
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		closeStdin()
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		closeStdin()
		return nil, fmt.Errorf("%s: %w", i18n.T("core.process.startSubprocessFailed", opts.Name), err)
	}
	if opts.KeepStdinOpen && len(opts.Stdin) > 0 {
		go func() { _, _ = stdinPipe.Write(opts.Stdin) }()
	}
	return &capturedProcSession{
		cmd:        cmd,
		stdoutPipe: stdoutPipe,
		stderrPipe: stderrPipe,
		closeStdin: closeStdin,
		jobHandle:  attachProcessTreeGuard(cmd.Process),
	}, nil
}

type boundedPipeReader struct {
	name            string
	limit           int64
	stopWhenStdout  func([]byte) bool
	closeStdin      func()
	activityCh      chan struct{}
	stopMarkerCh    chan struct{}
	stoppedByMarker *atomic.Bool
	readErrMu       *sync.Mutex
	overflowErr     *error
}

func (b *boundedPipeReader) readLoop(r io.Reader, dst *bytes.Buffer, isStdout bool, wg *sync.WaitGroup) {
	defer wg.Done()
	buf := make([]byte, 32*1024)
	var total int64
	for {
		n, rErr := r.Read(buf)
		if n > 0 {
			b.signalActivity()
			b.appendChunk(dst, buf[:n], total, isStdout)
			total += int64(n)
			if total > b.limit {
				b.recordOverflow()
				return
			}
		}
		if rErr != nil {
			return
		}
	}
}

func (b *boundedPipeReader) signalActivity() {
	if b.activityCh == nil {
		return
	}
	select {
	case b.activityCh <- struct{}{}:
	default:
	}
}

func (b *boundedPipeReader) appendChunk(dst *bytes.Buffer, chunk []byte, total int64, isStdout bool) {
	remaining := b.limit - total
	if remaining <= 0 {
		return
	}
	toWrite := int64(len(chunk))
	if toWrite > remaining {
		toWrite = remaining
	}
	_, _ = dst.Write(chunk[:toWrite])
	if !isStdout || b.stopWhenStdout == nil || b.stoppedByMarker.Load() || !b.stopWhenStdout(dst.Bytes()) {
		return
	}
	b.stoppedByMarker.Store(true)
	b.closeStdin()
	select {
	case b.stopMarkerCh <- struct{}{}:
	default:
	}
}

func (b *boundedPipeReader) recordOverflow() {
	b.readErrMu.Lock()
	if *b.overflowErr == nil {
		*b.overflowErr = fmt.Errorf("%s", i18n.T("core.process.subprocessOutputExceeded", b.name, b.limit))
	}
	b.readErrMu.Unlock()
}

func resetTimerSafe(t *time.Timer, d time.Duration) {
	if t == nil {
		return
	}
	if !t.Stop() {
		select {
		case <-t.C:
		default:
		}
	}
	t.Reset(d)
}

func waitCapturedLoop(
	ctx context.Context,
	opts CaptureOptions,
	sess *capturedProcSession,
	waitCh <-chan error,
	activityCh <-chan struct{},
	stopMarkerCh <-chan struct{},
	stdoutBuf, stderrBuf *bytes.Buffer,
	overflowErr *error,
) (waitErr error, earlyRes *CaptureResult, earlyErr error) {
	var idleTimer, stopGraceTimer *time.Timer
	var idleC, stopGraceC <-chan time.Time
	if opts.IdleTimeout > 0 {
		idleTimer = time.NewTimer(opts.IdleTimeout)
		defer idleTimer.Stop()
		idleC = idleTimer.C
	}
	defer func() {
		if stopGraceTimer != nil {
			stopGraceTimer.Stop()
		}
	}()
	for {
		select {
		case waitErr = <-waitCh:
			return waitErr, nil, nil
		case <-stopMarkerCh:
			if stopGraceTimer == nil {
				stopGraceTimer = time.NewTimer(1500 * time.Millisecond)
				stopGraceC = stopGraceTimer.C
			}
		case <-stopGraceC:
			_ = terminateProcessTree(sess.cmd.Process, sess.jobHandle)
			<-waitCh //nolint:errcheck // process already terminated; drain exit waiter
			res := CaptureResult{Stdout: stdoutBuf.Bytes(), Stderr: stderrBuf.Bytes(), ExitCode: 0}
			return nil, &res, *overflowErr
		case <-activityCh:
			resetTimerSafe(idleTimer, opts.IdleTimeout)
		case <-idleC:
			_ = terminateProcessTree(sess.cmd.Process, sess.jobHandle)
			<-waitCh //nolint:errcheck // process already terminated; drain exit waiter
			res := CaptureResult{Stdout: stdoutBuf.Bytes(), Stderr: stderrBuf.Bytes(), ExitCode: -1}
			return nil, &res, fmt.Errorf("%w (%s)", ErrIdleTimeout, i18n.T("core.process.idleTimeoutDetail", opts.Name, opts.IdleTimeout))
		case <-ctx.Done():
			_ = terminateProcessTree(sess.cmd.Process, sess.jobHandle)
			<-waitCh //nolint:errcheck // process already terminated; drain exit waiter
			res := CaptureResult{Stdout: stdoutBuf.Bytes(), Stderr: stderrBuf.Bytes(), ExitCode: -1}
			return nil, &res, ctx.Err()
		}
	}
}

// RunCaptured 以隐藏窗口 + 进程树隔离（JobObject/PGID）运行一次性 CLI，独立捕获有界 stdout/stderr。
func RunCaptured(ctx context.Context, opts CaptureOptions) (CaptureResult, error) {
	if strings.TrimSpace(opts.Executable) == "" {
		return CaptureResult{}, fmt.Errorf("%s", i18n.T("core.process.emptySubprocessExe", opts.Name))
	}
	limit := opts.MaxOutputBytes
	if limit <= 0 {
		limit = defaultMaxCaptureBytes
	}
	sess, err := startCapturedCommand(opts)
	if err != nil {
		return CaptureResult{}, err
	}
	defer sess.closeStdin()
	defer releaseProcessTreeGuard(sess.jobHandle)

	var stdoutBuf, stderrBuf bytes.Buffer
	var readErrMu sync.Mutex
	var overflowErr error
	var stoppedByMarker atomic.Bool
	var activityCh, stopMarkerCh chan struct{}
	if opts.IdleTimeout > 0 {
		activityCh = make(chan struct{}, 1)
	}
	if opts.StopWhenStdout != nil {
		stopMarkerCh = make(chan struct{}, 1)
	}
	reader := &boundedPipeReader{
		name: opts.Name, limit: limit, stopWhenStdout: opts.StopWhenStdout,
		closeStdin: sess.closeStdin, activityCh: activityCh, stopMarkerCh: stopMarkerCh,
		stoppedByMarker: &stoppedByMarker, readErrMu: &readErrMu, overflowErr: &overflowErr,
	}
	var pipeWG sync.WaitGroup
	pipeWG.Add(2)
	go reader.readLoop(sess.stdoutPipe, &stdoutBuf, true, &pipeWG)
	go reader.readLoop(sess.stderrPipe, &stderrBuf, false, &pipeWG)

	waitCh := make(chan error, 1)
	go func() {
		pipeWG.Wait()
		waitCh <- sess.cmd.Wait()
	}()

	waitErr, earlyRes, earlyErr := waitCapturedLoop(ctx, opts, sess, waitCh, activityCh, stopMarkerCh, &stdoutBuf, &stderrBuf, &overflowErr)
	if earlyRes != nil {
		return *earlyRes, earlyErr
	}
	res := CaptureResult{Stdout: stdoutBuf.Bytes(), Stderr: stderrBuf.Bytes(), ExitCode: 0}
	if waitErr != nil {
		if stoppedByMarker.Load() {
			return res, overflowErr
		}
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			res.ExitCode = exitErr.ExitCode()
		} else {
			res.ExitCode = -1
		}
	}
	if overflowErr != nil {
		return res, overflowErr
	}
	return res, waitErr
}

// ConfigureHiddenCommand 为受管子进程应用隐藏窗口与进程组隔离属性，供 core/process 子包复用。
func ConfigureHiddenCommand(cmd *exec.Cmd) { configurePlatformCommand(cmd) }

// FilterEnv 过滤需剥离的环境变量并追加隔离覆盖项，供 core/process 子包复用。
func FilterEnv(base, removeKeys, extra []string) []string {
	return filterAndAppendEnv(base, removeKeys, extra)
}

// TreeGuard 封装平台级 JobObject / PGID 进程树句柄，确保父进程或会话结束时整棵子进程树无孤儿残留。
type TreeGuard struct{ handle platformJobHandle }

func AttachTreeGuard(proc *os.Process) TreeGuard {
	return TreeGuard{handle: attachProcessTreeGuard(proc)}
}
func (g *TreeGuard) Release() {
	releaseProcessTreeGuard(g.handle)
	g.handle = zeroJobHandle()
}
func (g *TreeGuard) Terminate(proc *os.Process) error {
	return terminateProcessTree(proc, g.handle)
}
