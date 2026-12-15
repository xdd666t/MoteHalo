package wakeup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/proxy"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/logging"
	"mote/backend/internal/core/persistence"
	"mote/backend/internal/core/process"
	"mote/backend/internal/feature/codex/proto"
)

var reCodexCLIVersion = regexp.MustCompile(`(\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?)`)

func defaultCodexCLIRunner(ctx context.Context, binary string, args []string, workDir string, extraEnv, removeEnv []string) (process.CaptureResult, error) {
	execBin, execArgs := binary, args
	if runtime.GOOS == "windows" {
		low := strings.ToLower(binary)
		if strings.HasSuffix(low, ".cmd") || strings.HasSuffix(low, ".bat") {
			comspec := spi.NonEmptyOr(strings.TrimSpace(os.Getenv("COMSPEC")), "cmd.exe")
			execBin = comspec
			execArgs = append([]string{"/d", "/c", binary}, args...)
		}
	}
	return process.RunCaptured(ctx, process.CaptureOptions{
		Name: "codex-cli", Executable: execBin, Args: execArgs, WorkDir: workDir,
		ExtraEnv: extraEnv, RemoveEnvKeys: removeEnv, MaxOutputBytes: 512 * 1024,
	})
}

func (m *Manager) getCodexCLIRunner() CodexCLIRunnerFunc {
	if m.CodexCLIRunner != nil {
		return m.CodexCLIRunner
	}
	return defaultCodexCLIRunner
}

type cliCandidate struct {
	path   string
	source string
}

// DetectCodexCLI 探测本机可用的官方 Codex CLI（优先原生二进制，其次 npm/PATH 入口，并通过 --version 验真）。
func (m *Manager) DetectCodexCLI(ctx context.Context) proto.CodexCLIStatus {
	cands := m.collectCLICandidates()
	if len(cands) == 0 {
		return proto.CodexCLIStatus{
			Available: false,
			Message:   "未检测到本机官方 Codex CLI，请先执行 npm install -g @openai/codex 安装，或切换为「API 直连」备选模式",
		}
	}
	runner := m.getCodexCLIRunner()
	if m.CodexCLIRunner == nil && m.deps.FallbackCLIRunner != nil {
		if fb := m.deps.FallbackCLIRunner(); fb != nil {
			runner = fb
		}
	}
	var lastErr string
	for _, cand := range cands {
		verCtx, cancel := context.WithTimeout(ctx, proto.CLIVersionTimeout)
		res, err := runner(verCtx, cand.path, []string{"--version"}, "", []string{"NO_COLOR=1"}, nil)
		cancel()
		combined := strings.TrimSpace(string(res.Stdout) + "\n" + string(res.Stderr))
		if err != nil || res.ExitCode != 0 {
			lastErr = fmt.Sprintf("%s 探测失败", filepath.Base(cand.path))
			continue
		}
		ver := ""
		if match := reCodexCLIVersion.FindStringSubmatch(combined); len(match) >= 2 {
			ver = match[1]
		}
		return proto.CodexCLIStatus{Available: true, BinaryPath: cand.path, Version: ver, Source: cand.source, Message: "官方 Codex CLI 已就绪"}
	}
	msg := "已发现 Codex CLI 候选路径，但无法正常运行 --version"
	if lastErr != "" {
		msg += "（" + lastErr + "）"
	}
	return proto.CodexCLIStatus{Available: false, Message: msg}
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

	hasStubRunner := m.CodexCLIRunner != nil || (m.deps.FallbackCLIRunner != nil && m.deps.FallbackCLIRunner() != nil)
	if ov := strings.TrimSpace(m.CodexCLIBinaryOverride); ov != "" {
		if hasStubRunner {
			seen[strings.ToLower(ov)] = struct{}{}
			cands = append(cands, cliCandidate{path: ov, source: "override"})
		} else {
			add(ov, "override")
		}
	}
	if mp := m.managedCodexCLIPath(); mp != "" {
		add(mp, "mote_managed")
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

func (m *Manager) wakeupManagedHomeDir(accountID string) (string, bool, error) {
	safeID := proto.SafeAccountDirKey(accountID)
	if m.deps.Svc.Host != nil && strings.TrimSpace(m.deps.Svc.Host.Paths().DataDir) != "" {
		dir := filepath.Join(m.deps.Svc.Host.Paths().DataDir, "codex_wakeup_homes", safeID)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", false, fmt.Errorf("创建隔离 CODEX_HOME 失败: %w", err)
		}
		return dir, false, nil
	}
	tmp, err := os.MkdirTemp("", "mote-codex-wakeup-"+safeID+"-*")
	if err != nil {
		return "", false, fmt.Errorf("创建临时 CODEX_HOME 失败: %w", err)
	}
	return tmp, true, nil
}

func (m *Manager) wakeupSingleAccountCLI(ctx context.Context, cli proto.CodexCLIStatus, acc spi.StoredAccount, model, effort, prompt string, refreshAfter bool) WakeupAccountResult {
	startedAt := time.Now()
	pl := proto.DecodePayload(acc)
	rec := WakeupAccountResult{
		AccountID: acc.ID, Email: spi.NonEmptyOr(acc.Identity, acc.DisplayName),
		WorkspaceName: pl.AccountName, Engine: proto.WakeupEngineCLI, Model: model, ReasoningEffort: effort,
	}
	finish := func(errMsg string) WakeupAccountResult {
		rec.DurationMs = time.Since(startedAt).Milliseconds()
		if errMsg != "" {
			rec.Error = logging.RedactSecrets(errMsg)
		}
		return rec
	}
	acc, pl, creds, preErr := m.validateWakeupCLIAccount(ctx, cli, acc, pl)
	if preErr != "" {
		return finish(preErr)
	}
	if _, busy := m.wakeupHomes.LoadOrStore(acc.ID, struct{}{}); busy {
		return finish("该账号正在执行 CLI 唤醒")
	}
	defer m.wakeupHomes.Delete(acc.ID)

	managedHome, workspaceDir, lastMsgPath, cleanupHome, prepErr := m.prepareWakeupCLISandbox(acc.ID, pl, creds)
	if prepErr != "" {
		return finish(prepErr)
	}
	defer cleanupHome()

	extraEnv, removeEnv, closeBridge, envErr := m.buildWakeupCLIEnv(acc.ID, managedHome)
	if envErr != "" {
		return finish(envErr)
	}
	defer closeBridge()

	args := buildWakeupCLIArgs(workspaceDir, lastMsgPath, model, effort, prompt)
	runRes, runErr := m.getCodexCLIRunner()(ctx, cli.BinaryPath, args, workspaceDir, extraEnv, removeEnv)
	if m.deps.ReconcileWriteback != nil {
		_ = m.deps.ReconcileWriteback(ctx, managedHome, acc)
	}
	reply, errMsg := m.interpretWakeupCLIResult(ctx, acc, pl, lastMsgPath, runRes, runErr)
	if errMsg != "" {
		return finish(errMsg)
	}
	rec.Success = true
	rec.Reply = proto.TruncateRunes(reply, 240)
	if refreshAfter {
		rec.QuotaRefreshError = m.refreshAccountAfterWakeup(ctx, acc)
	}
	return finish("")
}

func (m *Manager) validateWakeupCLIAccount(ctx context.Context, cli proto.CodexCLIStatus, acc spi.StoredAccount, pl proto.Payload) (spi.StoredAccount, proto.Payload, proto.Credentials, string) {
	if pl.AuthMode == "apikey" {
		return acc, pl, proto.Credentials{}, "Codex CLI 唤醒仅支持 OAuth 账号（API Key 账号不支持）"
	}
	if acc.RequiresReauth || acc.Status == "disabled" || acc.Status == "banned" || pl.DeviceRestricted || pl.TokenRevoked {
		return acc, pl, proto.Credentials{}, "账号当前状态不可唤醒，请先检查或重新授权"
	}
	if !cli.Available || strings.TrimSpace(cli.BinaryPath) == "" {
		return acc, pl, proto.Credentials{}, spi.NonEmptyOr(cli.Message, "未检测到本机官方 Codex CLI")
	}
	if m.deps.SyncFromLocal != nil {
		if synced, changed := m.deps.SyncFromLocal(ctx, acc); changed {
			acc, pl = synced, proto.DecodePayload(synced)
		}
	}
	creds := m.deps.OpenCredentials(acc)
	if mismatchMsg := proto.CheckCredentialIdentityMismatch(acc, pl, creds); mismatchMsg != "" {
		if m.deps.RecordAuthError != nil {
			m.deps.RecordAuthError(ctx, acc, pl, mismatchMsg, true, false)
		}
		return acc, pl, creds, mismatchMsg
	}
	if strings.TrimSpace(creds.AccessToken) == "" && strings.TrimSpace(creds.RefreshToken) == "" {
		return acc, pl, creds, "账号缺少有效 OAuth 凭据，请先重新授权"
	}
	return acc, pl, creds, ""
}

func (m *Manager) prepareWakeupCLISandbox(accID string, pl proto.Payload, creds proto.Credentials) (managedHome, workspaceDir, lastMsgPath string, cleanup func(), errMsg string) {
	authPayload, err := proto.BuildAuthPayload(pl, creds)
	if err != nil {
		return "", "", "", func() {}, "构建隔离 auth.json 失败: " + err.Error()
	}
	managedHome, shouldRemove, err := m.wakeupManagedHomeDir(accID)
	if err != nil {
		return "", "", "", func() {}, err.Error()
	}
	workspaceDir = filepath.Join(managedHome, "workspace")
	if err = os.MkdirAll(workspaceDir, 0o700); err != nil {
		if shouldRemove {
			_ = os.RemoveAll(managedHome)
		}
		return "", "", "", func() {}, "创建唤醒沙盒工作目录失败: " + err.Error()
	}
	authPath := filepath.Join(managedHome, "auth.json")
	merged := proto.MergeAuthJSON(authPath, authPayload)
	enc, _ := json.MarshalIndent(merged, "", "  ")
	if err = persistence.AtomicWriteFile(authPath, append(enc, '\n'), 0o600); err != nil {
		if shouldRemove {
			_ = os.RemoveAll(managedHome)
		}
		return "", "", "", func() {}, "写入隔离 auth.json 失败: " + err.Error()
	}
	lastMsgPath = filepath.Join(managedHome, "last_message.txt")
	_ = os.Remove(lastMsgPath)
	cleanup = func() {
		_ = os.Remove(lastMsgPath)
		if shouldRemove {
			_ = os.RemoveAll(managedHome)
		}
	}
	return managedHome, workspaceDir, lastMsgPath, cleanup, ""
}

func (m *Manager) buildWakeupCLIEnv(accID, managedHome string) (extraEnv, removeEnv []string, closeBridge func(), errMsg string) {
	extraEnv = []string{"CODEX_HOME=" + managedHome, "NO_COLOR=1"}
	removeEnv = []string{"OPENAI_API_KEY", "OPENAI_BASE_URL", "OPENAI_ORG_ID", "OPENAI_PROJECT_ID"}
	closeBridge = func() {}
	if m.deps.Svc.Proxy == nil {
		return extraEnv, removeEnv, closeBridge, ""
	}
	proxySpec := m.deps.Svc.Proxy.ResolveEffectiveForAccount(proto.PlatformID, accID)
	if proxySpec.FailClosed && proxySpec.Mode == spi.ProxyModeProfile && proxySpec.Host == "" {
		return nil, nil, closeBridge, "已开启 Fail-Closed 但绑定代理档案不存在"
	}
	bridgeURL := ""
	if proxySpec.NeedsLocalBridge() {
		br, brErr := proxy.StartLocalProxyBridge(proxySpec)
		if brErr != nil {
			return nil, nil, closeBridge, "启动本地代理桥失败: " + brErr.Error()
		}
		closeBridge = br.Close
		bridgeURL = br.ProxyURL()
	}
	_, proxyEnv, proxyRemoveEnv := proxy.BuildLaunchArtifacts(proxySpec, bridgeURL)
	return append(extraEnv, proxyEnv...), append(removeEnv, proxyRemoveEnv...), closeBridge, ""
}

func buildWakeupCLIArgs(workspaceDir, lastMsgPath, model, effort, prompt string) []string {
	args := []string{"exec", "--skip-git-repo-check", "--color", "never", "--output-last-message", lastMsgPath, "-C", workspaceDir}
	if model != "" {
		args = append(args, "-c", fmt.Sprintf(`model=%q`, model))
	}
	if effort != "" {
		args = append(args, "-c", fmt.Sprintf(`model_reasoning_effort=%q`, effort))
	}
	return append(args, prompt)
}

func (m *Manager) interpretWakeupCLIResult(ctx context.Context, acc spi.StoredAccount, pl proto.Payload, lastMsgPath string, runRes process.CaptureResult, runErr error) (string, string) {
	if errors.Is(runErr, context.Canceled) {
		return "", "已取消唤醒"
	}
	if errors.Is(runErr, context.DeadlineExceeded) {
		return "", "官方 Codex CLI 唤醒超时"
	}
	lastMsg := ""
	if raw, rErr := os.ReadFile(lastMsgPath); rErr == nil {
		lastMsg = strings.TrimSpace(string(raw))
	}
	if runErr != nil || runRes.ExitCode != 0 {
		combined := strings.TrimSpace(string(runRes.Stderr) + "\n" + string(runRes.Stdout))
		if proto.IsDeviceLimitMessage([]byte(combined)) {
			pl.DeviceRestricted = true
			pl.DeviceRestrictedReason = proto.DeviceLimitMsg
			if m.deps.Svc.Store != nil {
				_, _ = m.deps.Svc.Store.ApplyAccountMutation(ctx, acc.ID, spi.AccountMutation{
					Payload: hostenv.MustMarshalJSON(pl), QuotaError: hostenv.StrPtr(proto.DeviceLimitMsg),
				})
			}
			return "", proto.DeviceLimitMsg
		}
		detail := proto.SummarizeCLIError(runRes.Stderr, runRes.Stdout, runErr, runRes.ExitCode)
		return "", "Codex CLI 唤醒失败: " + detail
	}
	return spi.NonEmptyOr(lastMsg, spi.NonEmptyOr(strings.TrimSpace(string(runRes.Stdout)), "Codex CLI 已完成唤醒")), ""
}
