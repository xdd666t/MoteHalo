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
)

const defaultMaxCaptureBytes = 256 * 1024

// ErrIdleTimeout 表示受管子进程在 IdleTimeout 窗口内完全没有任何 stdout/stderr 输出。
var ErrIdleTimeout = errors.New("子进程长时间无输出超时")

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

// RunCaptured 以隐藏窗口 + 进程树隔离（JobObject/PGID）运行一次性 CLI，独立捕获有界 stdout/stderr。
func RunCaptured(ctx context.Context, opts CaptureOptions) (CaptureResult, error) {
	if strings.TrimSpace(opts.Executable) == "" {
		return CaptureResult{}, fmt.Errorf("子进程可执行文件路径为空 (%s)", opts.Name)
	}
	limit := opts.MaxOutputBytes
	if limit <= 0 {
		limit = defaultMaxCaptureBytes
	}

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
			return CaptureResult{}, sErr
		}
	} else if len(opts.Stdin) > 0 {
		cmd.Stdin = bytes.NewReader(opts.Stdin)
	}

	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		closeStdin()
		return CaptureResult{}, err
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		closeStdin()
		return CaptureResult{}, err
	}

	if err = cmd.Start(); err != nil {
		closeStdin()
		return CaptureResult{}, fmt.Errorf("启动子进程 %s 失败: %w", opts.Name, err)
	}
	defer closeStdin()
	if opts.KeepStdinOpen && len(opts.Stdin) > 0 {
		go func() {
			_, _ = stdinPipe.Write(opts.Stdin)
		}()
	}

	jobHandle := attachProcessTreeGuard(cmd.Process)
	defer releaseProcessTreeGuard(jobHandle)

	var stdoutBuf, stderrBuf bytes.Buffer
	var readErrMu sync.Mutex
	var overflowErr error
	var pipeWG sync.WaitGroup
	pipeWG.Add(2)

	var activityCh chan struct{}
	var idleTimer *time.Timer
	var idleC <-chan time.Time
	if opts.IdleTimeout > 0 {
		activityCh = make(chan struct{}, 1)
		idleTimer = time.NewTimer(opts.IdleTimeout)
		defer idleTimer.Stop()
		idleC = idleTimer.C
	}

	var stoppedByMarker atomic.Bool
	var stopMarkerCh chan struct{}
	if opts.StopWhenStdout != nil {
		stopMarkerCh = make(chan struct{}, 1)
	}

	readBounded := func(r io.Reader, dst *bytes.Buffer, isStdout bool) {
		defer pipeWG.Done()
		buf := make([]byte, 32*1024)
		var total int64
		for {
			n, rErr := r.Read(buf)
			if n > 0 {
				if activityCh != nil {
					select {
					case activityCh <- struct{}{}:
					default:
					}
				}
				remaining := limit - total
				if remaining > 0 {
					toWrite := int64(n)
					if toWrite > remaining {
						toWrite = remaining
					}
					_, _ = dst.Write(buf[:toWrite])
					if isStdout && opts.StopWhenStdout != nil && !stoppedByMarker.Load() && opts.StopWhenStdout(dst.Bytes()) {
						stoppedByMarker.Store(true)
						closeStdin()
						select {
						case stopMarkerCh <- struct{}{}:
						default:
						}
					}
				}
				total += int64(n)
				if total > limit {
					readErrMu.Lock()
					if overflowErr == nil {
						overflowErr = fmt.Errorf("子进程 %s 输出超过上限 %d 字节", opts.Name, limit)
					}
					readErrMu.Unlock()
					return
				}
			}
			if rErr != nil {
				return
			}
		}
	}
	go readBounded(stdoutPipe, &stdoutBuf, true)
	go readBounded(stderrPipe, &stderrBuf, false)

	waitCh := make(chan error, 1)
	go func() {
		pipeWG.Wait()
		waitCh <- cmd.Wait()
	}()

	var stopGraceTimer *time.Timer
	var stopGraceC <-chan time.Time
	defer func() {
		if stopGraceTimer != nil {
			stopGraceTimer.Stop()
		}
	}()

	var waitErr error
	for done := false; !done; {
		select {
		case waitErr = <-waitCh:
			done = true
		case <-stopMarkerCh:
			if stopGraceTimer == nil {
				stopGraceTimer = time.NewTimer(1500 * time.Millisecond)
				stopGraceC = stopGraceTimer.C
			}
		case <-stopGraceC:
			_ = terminateProcessTree(cmd.Process, jobHandle)
			<-waitCh //nolint:errcheck // process already terminated; drain exit waiter
			return CaptureResult{
				Stdout:   stdoutBuf.Bytes(),
				Stderr:   stderrBuf.Bytes(),
				ExitCode: 0,
			}, overflowErr
		case <-activityCh:
			if idleTimer != nil {
				if !idleTimer.Stop() {
					select {
					case <-idleTimer.C:
					default:
					}
				}
				idleTimer.Reset(opts.IdleTimeout)
			}
		case <-idleC:
			_ = terminateProcessTree(cmd.Process, jobHandle)
			<-waitCh //nolint:errcheck // process already terminated; drain exit waiter
			return CaptureResult{
				Stdout:   stdoutBuf.Bytes(),
				Stderr:   stderrBuf.Bytes(),
				ExitCode: -1,
			}, fmt.Errorf("%w (%s 超过 %s 无输出)", ErrIdleTimeout, opts.Name, opts.IdleTimeout)
		case <-ctx.Done():
			_ = terminateProcessTree(cmd.Process, jobHandle)
			<-waitCh //nolint:errcheck // process already terminated; drain exit waiter
			return CaptureResult{
				Stdout:   stdoutBuf.Bytes(),
				Stderr:   stderrBuf.Bytes(),
				ExitCode: -1,
			}, ctx.Err()
		}
	}

	res := CaptureResult{
		Stdout:   stdoutBuf.Bytes(),
		Stderr:   stderrBuf.Bytes(),
		ExitCode: 0,
	}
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
