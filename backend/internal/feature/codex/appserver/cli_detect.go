package appserver

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/process"
	"motehalo/backend/internal/feature/codex/proto"
)

var reCLIVersion = regexp.MustCompile(`(\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?)`)

type cliCandidate struct {
	path   string
	source string
}

type probedCandidate struct {
	cand       cliCandidate
	version    string
	compatible bool
	reason     string
}

func defaultCommandRunner(ctx context.Context, binary string, args []string, workDir string, extraEnv, removeEnv []string) (process.CaptureResult, error) {
	execBin, prefixArgs := resolveNativeExecution(binary)
	fullArgs := append(prefixArgs, args...)
	return process.RunCaptured(ctx, process.CaptureOptions{
		Name: "codex-cli-probe", Executable: execBin, Args: fullArgs, WorkDir: workDir,
		ExtraEnv: extraEnv, RemoveEnvKeys: removeEnv, MaxOutputBytes: 256 * 1024,
	})
}

// resolveNativeExecution 在 Windows 上尽力绕开 .cmd/.bat 壳直调原生 codex.exe（彻底避免 cmd.exe 参数引号破坏）。
func resolveNativeExecution(binary string) (string, []string) {
	if runtime.GOOS != "windows" {
		return binary, nil
	}
	low := strings.ToLower(strings.TrimSpace(binary))
	if !strings.HasSuffix(low, ".cmd") && !strings.HasSuffix(low, ".bat") {
		return binary, nil
	}
	if native := resolveNativeBesideShim(binary); native != "" {
		return native, nil
	}
	comspec := spi.NonEmptyOr(strings.TrimSpace(os.Getenv("COMSPEC")), "cmd.exe")
	return comspec, []string{"/d", "/c", binary}
}

func resolveNativeBesideShim(shimPath string) string {
	dir := filepath.Dir(shimPath)
	cands := []string{
		filepath.Join(dir, "node_modules", "@openai", "codex", "node_modules", "@openai", "codex-win32-arm64", "vendor", "aarch64-pc-windows-msvc", "bin", "codex.exe"),
		filepath.Join(dir, "node_modules", "@openai", "codex", "node_modules", "@openai", "codex-win32-x64", "vendor", "x86_64-pc-windows-msvc", "bin", "codex.exe"),
		filepath.Join(dir, "codex.exe"),
	}
	if runtime.GOARCH != "arm64" {
		cands = cands[1:]
	}
	for _, p := range cands {
		if hostenv.FileExistsRegular(p) {
			return p
		}
	}
	return ""
}

func (m *Manager) commandRunner() CommandRunnerFunc {
	if m.CommandRunner != nil {
		return m.CommandRunner
	}
	return defaultCommandRunner
}

// DetectCLI 探测本机全部官方 Codex CLI 候选路径，并在 MoteHalo 托管版与系统原生版之间择优选取版本号更高者。
func (m *Manager) DetectCLI(ctx context.Context) proto.CodexCLIStatus {
	cands := m.collectCLICandidates()
	if len(cands) == 0 {
		return proto.CodexCLIStatus{
			Available:  false,
			Compatible: false,
			CanUpgrade: codexNpmPlatformSuffix() != "",
			Message:    ErrCLIUnavailable.Error(),
		}
	}
	var best *probedCandidate
	var lastErr string
	for _, cand := range cands {
		probed, errMsg := m.probeCandidate(ctx, cand)
		if probed == nil {
			if errMsg != "" {
				lastErr = errMsg
			}
			continue
		}
		if best == nil || isBetterCandidate(*probed, *best) {
			cp := *probed
			best = &cp
		}
	}
	if best == nil {
		msg := "已发现 Codex CLI 候选路径，但无法正常运行 --version"
		if lastErr != "" {
			msg += "（" + lastErr + "）"
		}
		return proto.CodexCLIStatus{
			Available: false, Compatible: false, CanUpgrade: codexNpmPlatformSuffix() != "", Message: msg,
		}
	}
	msg := "官方 Codex CLI 已就绪"
	if !best.compatible {
		msg = spi.NonEmptyOr(best.reason, ErrCLIIncompatible.Error())
	}
	m.mu.Lock()
	latestVer := m.latestVerCache
	m.mu.Unlock()
	updateAvail := latestVer != "" && CompareSemver(latestVer, best.version) > 0
	return proto.CodexCLIStatus{
		Available:       true,
		Compatible:      best.compatible,
		CompatReason:    best.reason,
		BinaryPath:      best.cand.path,
		Version:         best.version,
		LatestVersion:   latestVer,
		UpdateAvailable: updateAvail,
		CanUpgrade:      codexNpmPlatformSuffix() != "",
		Source:          best.cand.source,
		Message:         msg,
	}
}

// RequireCompatibleCLI 校验官方 CLI 存在且兼容 app-server 协议，否则返回明确引导错误。
func (m *Manager) RequireCompatibleCLI(ctx context.Context) (proto.CodexCLIStatus, error) {
	cli := m.DetectCLI(ctx)
	if !cli.Available {
		return cli, errors.New(spi.NonEmptyOr(cli.Message, ErrCLIUnavailable.Error()))
	}
	if !cli.Compatible {
		return cli, errors.New(spi.NonEmptyOr(cli.CompatReason, ErrCLIIncompatible.Error()))
	}
	return cli, nil
}

// MarkIncompatibleIfMethodNotFound 当真实调用返回 JSON-RPC -32601 时将对应二进制标记为不兼容，驱动前端弹出升级引导。
func (m *Manager) MarkIncompatibleIfMethodNotFound(binaryPath string, err error) {
	var rpcErr *RPCError
	if !errors.As(err, &rpcErr) || !rpcErr.IsMethodNotFound {
		return
	}
	key := strings.ToLower(filepath.Clean(strings.TrimSpace(binaryPath)))
	if key == "" {
		return
	}
	reason := fmt.Sprintf("当前 Codex CLI 不支持 %s（-32601），请点击「一键升级 CLI」升级到最新版", spi.NonEmptyOr(rpcErr.Method, "app-server"))
	m.mu.Lock()
	if m.incompatPaths == nil {
		m.incompatPaths = make(map[string]string)
	}
	m.incompatPaths[key] = reason
	delete(m.compatCache, key)
	m.mu.Unlock()
}

func (m *Manager) clearCompatCache() {
	m.mu.Lock()
	m.compatCache = make(map[string]cachedCompat)
	m.incompatPaths = make(map[string]string)
	m.mu.Unlock()
}

func isBetterCandidate(a, b probedCandidate) bool {
	if a.cand.source == "override" && b.cand.source != "override" {
		return true
	}
	if b.cand.source == "override" && a.cand.source != "override" {
		return false
	}
	if a.compatible != b.compatible {
		return a.compatible
	}
	cmp := CompareSemver(a.version, b.version)
	if cmp != 0 {
		return cmp > 0
	}
	return a.cand.source == "motehalo_managed" && b.cand.source != "motehalo_managed"
}

func (m *Manager) probeCandidate(ctx context.Context, cand cliCandidate) (*probedCandidate, string) {
	key := strings.ToLower(filepath.Clean(cand.path))
	var mtime int64
	var size int64
	if st, err := os.Stat(cand.path); err == nil {
		mtime, size = st.ModTime().UnixNano(), st.Size()
	}

	m.mu.Lock()
	if runtimeReason, bad := m.incompatPaths[key]; bad {
		m.mu.Unlock()
		return &probedCandidate{cand: cand, compatible: false, reason: runtimeReason}, ""
	}
	if cached, ok := m.compatCache[key]; ok && m.CommandRunner == nil && cached.mtimeUnixNano == mtime && cached.size == size {
		m.mu.Unlock()
		return &probedCandidate{cand: cand, version: cached.version, compatible: cached.compatible, reason: cached.reason}, ""
	}
	m.mu.Unlock()

	ver, errMsg := m.probeVersion(ctx, cand.path)
	if errMsg != "" {
		return nil, errMsg
	}
	compat, reason := m.probeAppServerCompat(ctx, cand.path, ver)
	if m.CommandRunner == nil {
		m.mu.Lock()
		if m.compatCache == nil {
			m.compatCache = make(map[string]cachedCompat)
		}
		m.compatCache[key] = cachedCompat{mtimeUnixNano: mtime, size: size, version: ver, compatible: compat, reason: reason}
		m.mu.Unlock()
	}
	return &probedCandidate{cand: cand, version: ver, compatible: compat, reason: reason}, ""
}

func (m *Manager) probeVersion(ctx context.Context, binPath string) (string, string) {
	verCtx, cancel := context.WithTimeout(ctx, proto.CLIVersionTimeout)
	defer cancel()
	res, err := m.commandRunner()(verCtx, binPath, []string{"--version"}, "", []string{"NO_COLOR=1"}, nil)
	if err != nil || res.ExitCode != 0 {
		return "", fmt.Sprintf("%s 探测失败", filepath.Base(binPath))
	}
	combined := strings.TrimSpace(string(res.Stdout) + "\n" + string(res.Stderr))
	if match := reCLIVersion.FindStringSubmatch(combined); len(match) >= 2 {
		return match[1], ""
	}
	return "", ""
}

func (m *Manager) probeAppServerCompat(ctx context.Context, binPath, ver string) (bool, string) {
	if ver != "" && CompareSemver(ver, MinAppServerSemver) < 0 {
		return false, fmt.Sprintf("当前 Codex CLI 版本 v%s 过低（需 >= v%s 以支持 app-server 协议），请一键升级", ver, MinAppServerSemver)
	}
	if m.SessionFactory != nil && m.CommandRunner == nil {
		return true, ""
	}
	helpCtx, cancel := context.WithTimeout(ctx, proto.CLIVersionTimeout)
	defer cancel()
	res, err := m.commandRunner()(helpCtx, binPath, []string{"app-server", "--help"}, "", []string{"NO_COLOR=1"}, nil)
	if err != nil || res.ExitCode != 0 {
		return false, "当前 Codex CLI 不支持 app-server 子命令，请点击「一键升级 CLI」"
	}
	txt := string(res.Stdout) + "\n" + string(res.Stderr)
	if !strings.Contains(txt, "--listen") {
		return false, "当前 Codex CLI 的 app-server 缺少 --listen stdio:// 支持，请点击「一键升级 CLI」"
	}
	return true, ""
}

func (m *Manager) collectCLICandidates() []cliCandidate {
	var cands []cliCandidate
	seen := make(map[string]struct{})
	add := func(raw, source string) {
		clean := strings.TrimSpace(raw)
		if clean == "" {
			return
		}
		key := strings.ToLower(filepath.Clean(clean))
		if _, dup := seen[key]; dup || !hostenv.FileExistsRegular(clean) {
			return
		}
		seen[key] = struct{}{}
		cands = append(cands, cliCandidate{path: clean, source: source})
	}

	hasStub := m.CommandRunner != nil || m.SessionFactory != nil
	if ov := strings.TrimSpace(m.CodexCLIBinaryOverride); ov != "" {
		if hasStub {
			seen[strings.ToLower(ov)] = struct{}{}
			cands = append(cands, cliCandidate{path: ov, source: "override"})
		} else {
			add(ov, "override")
		}
	}
	if mp := m.managedCodexCLIPath(); mp != "" {
		add(mp, "motehalo_managed")
	}
	if m.deps.Svc.Host != nil && m.deps.Svc.Host.IsolatedHost() {
		return cands
	}
	if runtime.GOOS == "windows" {
		m.addWindowsCLICandidates(add)
	} else if m.deps.Svc.Host != nil {
		addUnixCLICandidates(m.deps.Svc.Host.HomeDir(), m.deps.Svc.Host.IsolatedHost(), add)
	}
	addPATHCLICandidates(add)
	return cands
}

func (m *Manager) addWindowsCLICandidates(add func(raw, source string)) {
	if m.deps.Svc.Host == nil {
		return
	}
	if appData := m.deps.Svc.Host.AppDataDir(); appData != "" {
		if runtime.GOARCH == "arm64" {
			add(filepath.Join(appData, "npm", "node_modules", "@openai", "codex", "node_modules", "@openai", "codex-win32-arm64", "vendor", "aarch64-pc-windows-msvc", "bin", "codex.exe"), "npm_native")
		}
		add(filepath.Join(appData, "npm", "node_modules", "@openai", "codex", "node_modules", "@openai", "codex-win32-x64", "vendor", "x86_64-pc-windows-msvc", "bin", "codex.exe"), "npm_native")
		add(filepath.Join(appData, "npm", "codex.exe"), "npm")
		add(filepath.Join(appData, "npm", "codex.cmd"), "npm")
	}
	if localApp := m.deps.Svc.Host.LocalAppDir(); localApp != "" {
		add(filepath.Join(localApp, "pnpm", "codex.exe"), "pnpm")
		add(filepath.Join(localApp, "pnpm", "codex.cmd"), "pnpm")
	}
	if homeDir := m.deps.Svc.Host.HomeDir(); homeDir != "" {
		add(filepath.Join(homeDir, ".cargo", "bin", "codex.exe"), "cargo")
		add(filepath.Join(homeDir, "scoop", "shims", "codex.exe"), "scoop")
		add(filepath.Join(homeDir, ".local", "bin", "codex.exe"), "local_bin")
	}
}

func addUnixCLICandidates(homeDir string, isolated bool, add func(raw, source string)) {
	for _, dir := range hostenv.ResolveUnixCLICandidateDirs(homeDir, isolated) {
		src := "unix_path"
		switch {
		case strings.Contains(dir, "homebrew"):
			src = "homebrew"
		case strings.Contains(dir, ".cargo"):
			src = "cargo"
		case strings.Contains(dir, ".local"):
			src = "local_bin"
		case strings.Contains(dir, ".npm-global"):
			src = "npm"
		case strings.Contains(dir, ".volta"):
			src = "volta"
		case strings.Contains(dir, ".bun"):
			src = "bun"
		}
		add(filepath.Join(dir, "codex"), src)
	}
	if runtime.GOOS == "darwin" {
		for _, appBin := range []string{
			"/Applications/ChatGPT.app/Contents/Resources/codex-cli/CodexCLI.app/Contents/MacOS/codex",
			"/Applications/Codex.app/Contents/Resources/codex-cli/CodexCLI.app/Contents/MacOS/codex",
			"/Applications/Codex.app/Contents/Resources/codex",
		} {
			add(appBin, "desktop_bundled")
		}
	}
}

func addPATHCLICandidates(add func(raw, source string)) {
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			continue
		}
		if runtime.GOOS == "windows" {
			add(filepath.Join(dir, "codex.exe"), "path")
			add(filepath.Join(dir, "codex.cmd"), "path")
		} else {
			add(filepath.Join(dir, "codex"), "path")
		}
	}
}

// CompareSemver 比较两个语义化版本号（返回 1 / 0 / -1；正式版高于同号预发布版）。
func CompareSemver(a, b string) int {
	pa, preA, okA := parseSemverParts(a)
	pb, preB, okB := parseSemverParts(b)
	if !okA && !okB {
		return 0
	}
	if !okA {
		return -1
	}
	if !okB {
		return 1
	}
	for i := 0; i < 3; i++ {
		if pa[i] != pb[i] {
			if pa[i] > pb[i] {
				return 1
			}
			return -1
		}
	}
	if preA == preB {
		return 0
	}
	if preA == "" {
		return 1
	}
	if preB == "" {
		return -1
	}
	return strings.Compare(preA, preB)
}

func parseSemverParts(raw string) ([3]int, string, bool) {
	s := strings.TrimPrefix(strings.TrimSpace(raw), "v")
	if s == "" {
		return [3]int{}, "", false
	}
	if idx := strings.IndexByte(s, '+'); idx >= 0 {
		s = s[:idx]
	}
	pre := ""
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		pre = s[idx+1:]
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	if len(parts) < 2 {
		return [3]int{}, "", false
	}
	var out [3]int
	for i := 0; i < min(3, len(parts)); i++ {
		n, err := strconv.Atoi(parts[i])
		if err != nil {
			return [3]int{}, "", false
		}
		out[i] = n
	}
	return out, pre, true
}

// CheckCLIUpdate 手动查询官方最新 Codex CLI 版本（不打扰默认状态探针，仅用户显式点击检查更新或准备升级时调用）。
func (m *Manager) CheckCLIUpdate(ctx context.Context) (proto.CodexCLIStatus, error) {
	base := m.GetCLIStatus(ctx)
	client := m.buildCodexInstallHTTPClient()
	asset, err := m.resolveCodexCLIReleaseAsset(ctx, client)
	if err != nil {
		return base, err
	}
	m.mu.Lock()
	m.latestVerCache = asset.Version
	m.latestCheckedAt = time.Now()
	m.mu.Unlock()
	base.LatestVersion = asset.Version
	base.UpdateAvailable = base.Version == "" || CompareSemver(asset.Version, base.Version) > 0
	return base, nil
}
