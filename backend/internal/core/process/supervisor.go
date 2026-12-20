package process

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/core/i18n"
)

const maxRingBufferBytes = 16 * 1024

type ringBuffer struct {
	mu  sync.Mutex
	buf []byte
}

func (r *ringBuffer) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.buf = append(r.buf, p...)
	if len(r.buf) > maxRingBufferBytes {
		r.buf = append([]byte(nil), r.buf[len(r.buf)-maxRingBufferBytes:]...)
	}
	return len(p), nil
}

func (r *ringBuffer) String() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return strings.TrimSpace(string(r.buf))
}

// StartOptions 描述受管子进程启动参数。
type StartOptions struct {
	Name       string
	Executable string
	Args       []string
	WorkDir    string
	ExtraEnv   []string
	OnLine     func(line string)
	OnExit     func(exitCode int, err error)
}

// ManagedProcess 统一封装常驻或长时子进程生命周期、有界日志、JobObject/PGID 进程树强杀。
type ManagedProcess struct {
	mu       sync.Mutex
	name     string
	cmd      *exec.Cmd
	job      platformJobHandle
	running  bool
	pid      int
	ring     *ringBuffer
	done     chan struct{}
	exitCode int
	exitErr  error
}

// StartProcess 启动受管子进程并立即绑定操作系统级进程树隔离（Windows Job Object / POSIX PGID）。
func StartProcess(opts StartOptions) (*ManagedProcess, error) {
	if strings.TrimSpace(opts.Executable) == "" {
		return nil, fmt.Errorf("%s", i18n.T("core.process.emptySubprocessExe", opts.Name))
	}
	cmd := exec.Command(opts.Executable, opts.Args...)
	configurePlatformCommand(cmd)
	if strings.TrimSpace(opts.WorkDir) != "" {
		cmd.Dir = opts.WorkDir
	}
	if len(opts.ExtraEnv) > 0 {
		cmd.Env = append(os.Environ(), opts.ExtraEnv...)
	}

	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}

	if err = cmd.Start(); err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.T("core.process.startSubprocessFailed", opts.Name), err)
	}

	jobHandle := attachProcessTreeGuard(cmd.Process)
	ring := &ringBuffer{}
	mp := &ManagedProcess{
		name:    opts.Name,
		cmd:     cmd,
		job:     jobHandle,
		running: true,
		pid:     cmd.Process.Pid,
		ring:    ring,
		done:    make(chan struct{}),
	}

	var pipeWG sync.WaitGroup
	pipeWG.Add(2)
	consumePipe := func(r io.Reader) {
		defer pipeWG.Done()
		scanner := bufio.NewScanner(r)
		scanner.Buffer(make([]byte, 4096), 256*1024)
		for scanner.Scan() {
			line := scanner.Text()
			_, _ = ring.Write([]byte(line + "\n"))
			if opts.OnLine != nil {
				opts.OnLine(line)
			}
		}
	}
	go consumePipe(stdoutPipe)
	go consumePipe(stderrPipe)

	go func() {
		pipeWG.Wait()
		waitErr := cmd.Wait()
		code := 0
		if waitErr != nil {
			if exitErr, ok := waitErr.(*exec.ExitError); ok {
				code = exitErr.ExitCode()
			} else {
				code = -1
			}
		}
		mp.mu.Lock()
		mp.running = false
		mp.exitCode = code
		mp.exitErr = waitErr
		job := mp.job
		mp.job = zeroJobHandle()
		mp.mu.Unlock()

		releaseProcessTreeGuard(job)
		close(mp.done)
		if opts.OnExit != nil {
			opts.OnExit(code, waitErr)
		}
	}()

	return mp, nil
}

func (mp *ManagedProcess) PID() int {
	mp.mu.Lock()
	defer mp.mu.Unlock()
	return mp.pid
}

func (mp *ManagedProcess) IsRunning() bool {
	mp.mu.Lock()
	defer mp.mu.Unlock()
	return mp.running
}

func (mp *ManagedProcess) RecentLogs() string {
	if mp == nil || mp.ring == nil {
		return ""
	}
	return mp.ring.String()
}

func (mp *ManagedProcess) Done() <-chan struct{} {
	return mp.done
}

// Stop 按「优雅中断 -> 宽限等待 -> 进程树强杀 -> 等待回收」顺序关闭子进程树。
func (mp *ManagedProcess) Stop(grace time.Duration) error {
	if mp == nil {
		return nil
	}
	if grace <= 0 {
		grace = 2 * time.Second
	}
	mp.mu.Lock()
	if !mp.running {
		mp.mu.Unlock()
		return nil
	}
	proc := mp.cmd.Process
	job := mp.job
	mp.mu.Unlock()

	if sendGracefulStopSignal(proc) {
		select {
		case <-mp.done:
			return nil
		case <-time.After(grace):
		}
	}

	_ = terminateProcessTree(proc, job)
	select {
	case <-mp.done:
		return nil
	case <-time.After(3 * time.Second):
		return fmt.Errorf("%s", i18n.T("core.process.waitSubprocessPIDExitTimeout", mp.name, mp.PID()))
	}
}

// RunOneShot 执行短生命周期 CLI 任务并支持 context 取消（取消时自动强杀整棵后代进程树）。
func RunOneShot(ctx context.Context, opts StartOptions) (string, error) {
	mp, err := StartProcess(opts)
	if err != nil {
		return "", err
	}
	select {
	case <-mp.Done():
		mp.mu.Lock()
		waitErr := mp.exitErr
		mp.mu.Unlock()
		return mp.RecentLogs(), waitErr
	case <-ctx.Done():
		_ = mp.Stop(500 * time.Millisecond)
		return mp.RecentLogs(), ctx.Err()
	}
}

// ManagedTerminalCommand 在宿主 shell 中保留可重识别的标识，参数逐个引用。
func ManagedTerminalCommand(marker, exe string, args []string) string {
	win := runtime.GOOS == "windows"
	quote := func(v string) string {
		escape := "'\\''"
		if win {
			escape = "''"
		}
		return "'" + strings.ReplaceAll(v, "'", escape) + "'"
	}
	words := []string{quote(exe)}
	for _, arg := range args {
		words = append(words, quote(arg))
	}
	cmd := strings.Join(words, " ")
	if win {
		return "$env:MOTEHALO_INSTANCE=" + quote(marker) + "; & " + cmd + "; exit $LASTEXITCODE"
	}
	return "MOTEHALO_INSTANCE=" + quote(marker) + "; " + cmd + "; exit $?"
}
