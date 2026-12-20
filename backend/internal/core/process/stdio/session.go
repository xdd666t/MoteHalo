package stdio

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/core/i18n"
	_ "motehalo/backend/internal/core/locales"
	"motehalo/backend/internal/core/process"
)

const (
	defaultStdioMaxLineBytes = 4 * 1024 * 1024
	stderrRingMaxBytes       = 32 * 1024
)

// Options 描述双向行协议（如 JSON-RPC over stdio）受管子进程的启动参数。
type Options struct {
	Name          string
	Executable    string
	Args          []string
	WorkDir       string
	ExtraEnv      []string
	RemoveEnvKeys []string
	MaxLineBytes  int
}

type stderrBuffer struct {
	mu  sync.Mutex
	buf []byte
}

func (b *stderrBuffer) Write(p []byte) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf = append(b.buf, p...)
	if len(b.buf) > stderrRingMaxBytes {
		b.buf = append([]byte(nil), b.buf[len(b.buf)-stderrRingMaxBytes:]...)
	}
}

func (b *stderrBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.buf)
}

// Session 封装隐藏窗口 + JobObject/PGID 进程树隔离的双向 stdio 子进程会话。
type Session struct {
	name       string
	cmd        *exec.Cmd
	guard      process.TreeGuard
	stdin      io.WriteCloser
	stdinMu    sync.Mutex
	stdinDone  bool
	stdoutCh   chan string
	stderrRing *stderrBuffer
	done       chan struct{}

	mu       sync.Mutex
	running  bool
	exitCode int
	exitErr  error
}

// Start 启动受管双向 stdio 子进程，独立按行流式转发 stdout，有界缓冲 stderr。
func Start(opts Options) (*Session, error) {
	if strings.TrimSpace(opts.Executable) == "" {
		return nil, fmt.Errorf("%s", i18n.T("core.process.emptySubprocessExe", opts.Name))
	}
	maxLine := opts.MaxLineBytes
	if maxLine <= 0 {
		maxLine = defaultStdioMaxLineBytes
	}

	cmd := exec.Command(opts.Executable, opts.Args...)
	process.ConfigureHiddenCommand(cmd)
	if strings.TrimSpace(opts.WorkDir) != "" {
		cmd.Dir = opts.WorkDir
	}
	cmd.Env = process.FilterEnv(os.Environ(), opts.RemoveEnvKeys, opts.ExtraEnv)

	stdinPipe, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdinPipe.Close()
		return nil, err
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		_ = stdinPipe.Close()
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		_ = stdinPipe.Close()
		return nil, fmt.Errorf("%s: %w", i18n.T("core.process.startSubprocessFailed", opts.Name), err)
	}

	sess := &Session{
		name:       opts.Name,
		cmd:        cmd,
		guard:      process.AttachTreeGuard(cmd.Process),
		stdin:      stdinPipe,
		stdoutCh:   make(chan string, 128),
		stderrRing: &stderrBuffer{},
		done:       make(chan struct{}),
		running:    true,
	}
	sess.startIO(stdoutPipe, stderrPipe, maxLine)
	return sess, nil
}

func (s *Session) startIO(stdoutPipe, stderrPipe io.ReadCloser, maxLine int) {
	var pipeWG sync.WaitGroup
	pipeWG.Add(2)
	go func() {
		defer pipeWG.Done()
		defer close(s.stdoutCh)
		readBoundedLines(stdoutPipe, maxLine, func(line string) {
			s.stdoutCh <- line
		})
	}()
	go func() {
		defer pipeWG.Done()
		buf := make([]byte, 8*1024)
		for {
			n, rErr := stderrPipe.Read(buf)
			if n > 0 {
				s.stderrRing.Write(buf[:n])
			}
			if rErr != nil {
				return
			}
		}
	}()
	go func() {
		pipeWG.Wait()
		waitErr := s.cmd.Wait()
		code := 0
		if waitErr != nil {
			var exitErr *exec.ExitError
			if errors.As(waitErr, &exitErr) {
				code = exitErr.ExitCode()
			} else {
				code = -1
			}
		}
		s.mu.Lock()
		s.running = false
		s.exitCode = code
		s.exitErr = waitErr
		guard := s.guard
		s.guard = process.TreeGuard{}
		s.mu.Unlock()
		guard.Release()
		close(s.done)
	}()
}

func readBoundedLines(r io.Reader, maxLine int, emit func(string)) {
	br := bufio.NewReaderSize(r, 64*1024)
	var lineBuf bytes.Buffer
	oversized := false
	for {
		chunk, isPrefix, err := br.ReadLine()
		if len(chunk) > 0 && !oversized {
			if lineBuf.Len()+len(chunk) > maxLine {
				oversized = true
				lineBuf.Reset()
			} else {
				_, _ = lineBuf.Write(chunk)
			}
		}
		if !isPrefix {
			if !oversized && lineBuf.Len() > 0 {
				emit(lineBuf.String())
			}
			lineBuf.Reset()
			oversized = false
		}
		if err != nil {
			return
		}
	}
}

// WriteLine 线程安全地向子进程 stdin 写入一行数据（自动附加换行符）。
func (s *Session) WriteLine(data []byte) error {
	s.stdinMu.Lock()
	defer s.stdinMu.Unlock()
	if s.stdinDone || s.stdin == nil {
		return errors.New(i18n.T("core.process.stdinClosed"))
	}
	payload := make([]byte, 0, len(data)+1)
	payload = append(payload, data...)
	payload = append(payload, '\n')
	_, err := s.stdin.Write(payload)
	return err
}

// CloseStdin 优雅关闭 stdin，通知子进程无后续请求。
func (s *Session) CloseStdin() {
	s.stdinMu.Lock()
	if !s.stdinDone && s.stdin != nil {
		s.stdinDone = true
		_ = s.stdin.Close()
	}
	s.stdinMu.Unlock()
}

func (s *Session) Stdout() <-chan string { return s.stdoutCh }
func (s *Session) Done() <-chan struct{} { return s.done }

func (s *Session) StderrRecent() string {
	if s == nil || s.stderrRing == nil {
		return ""
	}
	return s.stderrRing.String()
}

func (s *Session) ExitStatus() (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.exitCode, s.exitErr
}

// Close 按「关闭 stdin -> 宽限等待 -> 进程树强杀 -> 等待回收」优雅结束双向会话。
func (s *Session) Close(grace time.Duration) error {
	if s == nil {
		return nil
	}
	if grace <= 0 {
		grace = 800 * time.Millisecond
	}
	s.CloseStdin()
	select {
	case <-s.done:
		return nil
	case <-time.After(grace):
	}
	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return nil
	}
	proc := s.cmd.Process
	guard := s.guard
	s.mu.Unlock()
	_ = guard.Terminate(proc)
	select {
	case <-s.done:
		return nil
	case <-time.After(3 * time.Second):
		return fmt.Errorf("%s", i18n.T("core.process.waitSubprocessExitTimeout", s.name))
	}
}
