package cliutil

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	_ "motehalo/backend/internal/cli/cliutil/locales"
	"motehalo/backend/internal/core/i18n"
)

// FindRepoRoot 向上查找包含 version.properties 与 backend/go.mod 的 MoteHalo 仓库根目录。
func FindRepoRoot(explicit string) (string, error) {
	if strings.TrimSpace(explicit) != "" {
		return filepath.Abs(explicit)
	}
	candidates := []string{}
	if wd, err := os.Getwd(); err == nil {
		candidates = append(candidates, wd)
	}
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Dir(exe))
	}
	for _, start := range candidates {
		dir := start
		for {
			if FileExists(filepath.Join(dir, "version.properties")) && FileExists(filepath.Join(dir, "backend", "go.mod")) {
				return dir, nil
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	wd, _ := os.Getwd()
	return "", fmt.Errorf("%s", i18n.T("cli.common.repoRootNotFound", wd))
}

func FileExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

func DirExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

// SetupToolPaths 将本机常见的 Go / Node / pnpm / Git / Inno Setup 路径补充到 PATH 中，保障双击 .bat 一致性。
func SetupToolPaths(_ string) {
	if runtime.GOOS != "windows" {
		return
	}
	candidates := []string{
		`D:\Develop\SDK\go_sdk\bin`,
		`D:\Develop\SDK\git_sdk\cmd`,
		`D:\Develop\SDK\node_js`,
		`C:\Program Files\nodejs`,
		`C:\Program Files (x86)\Inno Setup 6`,
		`C:\Program Files\Inno Setup 6`,
	}
	if appData := strings.TrimSpace(os.Getenv("APPDATA")); appData != "" {
		candidates = append(candidates, filepath.Join(appData, "npm"))
	}
	if localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localAppData != "" {
		candidates = append(candidates,
			filepath.Join(localAppData, "pnpm"),
			filepath.Join(localAppData, "Programs", "Inno Setup 6"),
		)
	}
	if home, err := os.UserHomeDir(); err == nil {
		toolchainGlob := filepath.Join(home, "go", "pkg", "mod", "golang.org", "toolchain@*")
		if matches, globErr := filepath.Glob(toolchainGlob); globErr == nil {
			for i := len(matches) - 1; i >= 0; i-- {
				binDir := filepath.Join(matches[i], "bin")
				if DirExists(binDir) {
					candidates = append([]string{binDir}, candidates...)
				}
			}
		}
	}

	var extraDirs []string
	for _, d := range candidates {
		if DirExists(d) {
			extraDirs = append(extraDirs, d)
		}
	}
	if len(extraDirs) == 0 {
		return
	}
	cur := os.Getenv("PATH")
	joined := strings.Join(extraDirs, string(os.PathListSeparator))
	if cur != "" {
		joined = joined + string(os.PathListSeparator) + cur
	}
	_ = os.Setenv("PATH", joined)
}

// ResolveBinary 在 PATH 中解析可执行文件，Windows 下自动补全 .cmd/.exe/.bat 后缀。
func ResolveBinary(name string) string {
	if runtime.GOOS == "windows" {
		lower := strings.ToLower(name)
		if !strings.HasSuffix(lower, ".exe") && !strings.HasSuffix(lower, ".cmd") && !strings.HasSuffix(lower, ".bat") {
			for _, ext := range []string{".exe", ".cmd", ".bat"} {
				if p, err := exec.LookPath(name + ext); err == nil {
					return p
				}
			}
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	return name
}

// RunStreaming 在指定工作目录执行外部命令并将输出实时转发至终端。
func RunStreaming(cwd string, env map[string]string, name string, args ...string) error {
	return RunStreamingContext(context.Background(), cwd, env, name, args...)
}

// RunStreamingContext 支持上下文取消的流式命令执行；在 Windows 下取消时主动清理整个子进程树以实现快速失败。
func RunStreamingContext(ctx context.Context, cwd string, env map[string]string, name string, args ...string) error {
	bin := ResolveBinary(name)
	cmd := exec.CommandContext(ctx, bin, args...)
	if cwd != "" {
		cmd.Dir = cwd
	}
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	if len(env) > 0 {
		merged := os.Environ()
		for k, v := range env {
			merged = append(merged, fmt.Sprintf("%s=%s", k, v))
		}
		cmd.Env = merged
	}
	cmd.WaitDelay = 2 * time.Second
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		if runtime.GOOS == "windows" {
			_ = exec.Command("taskkill", "/F", "/T", "/PID", strconv.Itoa(cmd.Process.Pid)).Run()
		}
		return cmd.Process.Kill()
	}
	return cmd.Run()
}

// RunCaptureResult 保存捕获后的命令输出与退出码。
type RunCaptureResult struct {
	Stdout   string
	Stderr   string
	ExitCode int
}

// RunCapture 执行外部命令并捕获标准输出、标准错误和退出码。
func RunCapture(cwd string, env map[string]string, name string, args ...string) (RunCaptureResult, error) {
	bin := ResolveBinary(name)
	cmd := exec.Command(bin, args...)
	if cwd != "" {
		cmd.Dir = cwd
	}
	if len(env) > 0 {
		merged := os.Environ()
		for k, v := range env {
			merged = append(merged, fmt.Sprintf("%s=%s", k, v))
		}
		cmd.Env = merged
	}
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	code := 0
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			code = exitErr.ExitCode()
		} else {
			code = 1
		}
	}
	return RunCaptureResult{
		Stdout:   outBuf.String(),
		Stderr:   errBuf.String(),
		ExitCode: code,
	}, err
}

// Sha256File 计算文件的 64 位小写 SHA-256 十六进制摘要。
func Sha256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return strings.ToLower(hex.EncodeToString(h.Sum(nil))), nil
}

// CopyFile 复制单个文件并自动创建父目录。
func CopyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

// CopyDirRecursive 递归复制目录内容。
func CopyDirRecursive(srcDir, dstDir string) error {
	return filepath.WalkDir(srcDir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(srcDir, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dstDir, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		return CopyFile(p, target)
	})
}

// ReadPropertiesFile 解析简单的 key=value 属性文件。
func ReadPropertiesFile(path string) (map[string]string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	props := make(map[string]string)
	for _, line := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		idx := strings.IndexByte(trimmed, '=')
		if idx <= 0 {
			continue
		}
		props[strings.TrimSpace(trimmed[:idx])] = strings.TrimSpace(trimmed[idx+1:])
	}
	return props, nil
}

// ParsedFlags 保存解析后的 CLI 布尔/值参数与位置参数。
type ParsedFlags struct {
	Bools       map[string]bool
	Strings     map[string]string
	Positionals []string
}

// ParseArgsFlexible 兼容 --flag、--flag=value 与 --flag value 参数形式。
func ParseArgsFlexible(args []string, valueFlags map[string]bool) ParsedFlags {
	res := ParsedFlags{
		Bools:   make(map[string]bool),
		Strings: make(map[string]string),
	}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "--") {
			res.Positionals = append(res.Positionals, arg)
			continue
		}
		trimmed := strings.TrimPrefix(arg, "--")
		if eqIdx := strings.IndexByte(trimmed, '='); eqIdx >= 0 {
			k := trimmed[:eqIdx]
			v := trimmed[eqIdx+1:]
			res.Strings[k] = v
			res.Bools[k] = v != "false" && v != "0"
			continue
		}
		if valueFlags[trimmed] && i+1 < len(args) {
			res.Strings[trimmed] = args[i+1]
			i++
			continue
		}
		res.Bools[trimmed] = true
	}
	return res
}
