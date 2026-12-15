package degrade

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/proxy"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/persistence"
	"mote/backend/internal/core/process"
	"mote/backend/internal/feature/codex/proto"
)

const codexDegradeDeliveryInstructions = "Follow the output format requested by the user. For HTML or SVG creation tasks, return a complete standalone HTML document without Markdown fences or external dependencies. For other tasks, answer directly in the requested format; do not wrap plain text or JSON in HTML. Do not use external tools or search."

func defaultDegradeCLIRunner(ctx context.Context, binary string, args []string, workDir string, stdin []byte, extraEnv, removeEnv []string) (process.CaptureResult, error) {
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
		Name: "codex-degrade-cli", Executable: execBin, Args: execArgs, WorkDir: workDir,
		ExtraEnv: extraEnv, RemoveEnvKeys: removeEnv, Stdin: stdin,
		MaxOutputBytes: MaxDegradeArtifactBytes, IdleTimeout: codexDegradeCLIIdleTimeout,
	})
}

func (e *Engine) getCLIRunner() DegradeCLIRunnerFunc {
	if e.DegradeCLIRunner != nil {
		return e.DegradeCLIRunner
	}
	return defaultDegradeCLIRunner
}

func (e *Engine) probeCLICapabilities(ctx context.Context, binary string) DegradeCLICapabilities {
	if e.DegradeCLICapsOverride != nil {
		return *e.DegradeCLICapsOverride
	}
	if e.DegradeCLIRunner != nil {
		return DegradeCLICapabilities{Ephemeral: true, IgnoreUserConfig: true, IgnoreRules: true, JSON: true}
	}
	e.capsMu.Lock()
	if cached, ok := e.capsCache[binary]; ok {
		e.capsMu.Unlock()
		return cached
	}
	e.capsMu.Unlock()

	helpCtx, cancel := context.WithTimeout(ctx, proto.CLIVersionTimeout)
	defer cancel()
	res, err := defaultDegradeCLIRunner(helpCtx, binary, []string{"exec", "--help"}, "", nil, []string{"NO_COLOR=1"}, nil)
	caps := DegradeCLICapabilities{}
	if err == nil && res.ExitCode == 0 {
		txt := string(res.Stdout) + "\n" + string(res.Stderr)
		caps.Ephemeral = strings.Contains(txt, "--ephemeral")
		caps.IgnoreUserConfig = strings.Contains(txt, "--ignore-user-config")
		caps.IgnoreRules = strings.Contains(txt, "--ignore-rules")
		caps.JSON = strings.Contains(txt, "--json")
	}
	e.capsMu.Lock()
	if e.capsCache == nil {
		e.capsCache = make(map[string]DegradeCLICapabilities)
	}
	e.capsCache[binary] = caps
	e.capsMu.Unlock()
	return caps
}

func (e *Engine) managedHomeDir(accountID string) (string, bool, error) {
	safeID := proto.SafeAccountDirKey(accountID)
	if e.deps.Svc.Host != nil && strings.TrimSpace(e.deps.Svc.Host.Paths().DataDir) != "" {
		dir := filepath.Join(e.deps.Svc.Host.Paths().DataDir, "codex_degrade_homes", safeID)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", false, fmt.Errorf("创建隔离检测目录失败: %w", err)
		}
		return dir, false, nil
	}
	tmp, err := os.MkdirTemp("", "mote-codex-degrade-"+safeID+"-*")
	if err != nil {
		return "", false, fmt.Errorf("创建临时检测目录失败: %w", err)
	}
	return tmp, true, nil
}

type degradeCLISingleRun struct {
	Reply         string
	ResponseModel string
	Usage         *DegradeTokenUsage
	DeviceLimited bool
	Error         string
}

func (e *Engine) runDegradeCLISinglePrompt(ctx context.Context, cli proto.CodexCLIStatus, caps DegradeCLICapabilities, acc spi.StoredAccount, model, effort, prompt string) degradeCLISingleRun {
	if e.deps.Svc.Host != nil {
		lk := e.deps.Svc.Host.LockForAccount(proto.PlatformID, acc.ID)
		lk.Lock()
		defer lk.Unlock()
	}
	if e.deps.SyncFromLocal != nil {
		if synced, changed := e.deps.SyncFromLocal(ctx, acc); changed {
			acc = synced
		}
	}
	pl, creds, preErr := e.validateDegradeAccount(acc)
	if preErr != "" {
		return degradeCLISingleRun{Error: preErr}
	}
	managedHome, workspaceDir, lastMsgPath, cleanupHome, prepErr := e.prepareDegradeSandbox(acc.ID, pl, creds)
	if prepErr != "" {
		return degradeCLISingleRun{Error: prepErr}
	}
	defer cleanupHome()

	extraEnv, removeEnv, closeBridge, envErr := e.buildDegradeCLIEnv(acc.ID, managedHome, creds)
	if envErr != "" {
		return degradeCLISingleRun{Error: envErr}
	}
	defer closeBridge()

	args := buildDegradeCLIArgs(workspaceDir, lastMsgPath, caps, model, effort)
	runRes, runErr := e.getCLIRunner()(ctx, cli.BinaryPath, args, workspaceDir, []byte(prompt), extraEnv, removeEnv)
	reconcileCtx, cancelReconcile := e.reconcileContext(ctx)
	defer cancelReconcile()
	if e.deps.ReconcileWriteback != nil {
		_ = e.deps.ReconcileWriteback(reconcileCtx, managedHome, acc)
	}
	return e.interpretDegradeCLIResult(ctx, reconcileCtx, acc, pl, creds, caps, lastMsgPath, runRes, runErr)
}

func (e *Engine) validateDegradeAccount(acc spi.StoredAccount) (proto.Payload, proto.Credentials, string) {
	pl := proto.DecodePayload(acc)
	if pl.AuthMode == "apikey" {
		return pl, proto.Credentials{}, "降智检测仅支持 OAuth 账号（API Key 账号不参与）"
	}
	if acc.RequiresReauth || acc.Status == "disabled" || acc.Status == "banned" || pl.DeviceRestricted || pl.TokenRevoked {
		return pl, proto.Credentials{}, "账号当前状态不可检测，请先检查或重新授权"
	}
	var creds proto.Credentials
	if e.deps.OpenCredentials != nil {
		creds = e.deps.OpenCredentials(acc)
	}
	if mismatchMsg := proto.CheckCredentialIdentityMismatch(acc, pl, creds); mismatchMsg != "" {
		return pl, creds, mismatchMsg
	}
	if strings.TrimSpace(creds.AccessToken) == "" && strings.TrimSpace(creds.RefreshToken) == "" {
		return pl, creds, "账号缺少有效 OAuth 凭据，请先重新授权"
	}
	return pl, creds, ""
}

func (e *Engine) prepareDegradeSandbox(accID string, pl proto.Payload, creds proto.Credentials) (managedHome, workspaceDir, lastMsgPath string, cleanup func(), errMsg string) {
	authPayload, err := proto.BuildAuthPayload(pl, creds)
	if err != nil {
		return "", "", "", func() {}, redactDegradeError(creds, "构建隔离 auth.json 失败: "+err.Error())
	}
	managedHome, shouldRemove, err := e.managedHomeDir(accID)
	if err != nil {
		return "", "", "", func() {}, redactDegradeError(creds, err.Error())
	}
	workspaceDir = filepath.Join(managedHome, "workspace")
	if err = os.MkdirAll(workspaceDir, 0o700); err != nil {
		if shouldRemove {
			_ = os.RemoveAll(managedHome)
		}
		return "", "", "", func() {}, redactDegradeError(creds, "创建只读沙盒工作区失败: "+err.Error())
	}
	authPath := filepath.Join(managedHome, "auth.json")
	merged := proto.MergeAuthJSON(authPath, authPayload)
	enc, _ := json.MarshalIndent(merged, "", "  ")
	if err = persistence.AtomicWriteFile(authPath, append(enc, '\n'), 0o600); err != nil {
		if shouldRemove {
			_ = os.RemoveAll(managedHome)
		}
		return "", "", "", func() {}, redactDegradeError(creds, "写入隔离 auth.json 失败: "+err.Error())
	}
	lastMsgPath = filepath.Join(managedHome, "last_degrade_message.txt")
	_ = os.Remove(lastMsgPath)
	cleanup = func() {
		_ = os.Remove(lastMsgPath)
		if shouldRemove {
			_ = os.RemoveAll(managedHome)
		}
	}
	return managedHome, workspaceDir, lastMsgPath, cleanup, ""
}

func (e *Engine) buildDegradeCLIEnv(accID, managedHome string, creds proto.Credentials) (extraEnv, removeEnv []string, closeBridge func(), errMsg string) {
	extraEnv = []string{"CODEX_HOME=" + managedHome, "NO_COLOR=1"}
	removeEnv = []string{"OPENAI_API_KEY", "OPENAI_BASE_URL", "OPENAI_ORG_ID", "OPENAI_PROJECT_ID"}
	closeBridge = func() {}
	if e.deps.Svc.Proxy == nil {
		return extraEnv, removeEnv, closeBridge, ""
	}
	proxySpec := e.deps.Svc.Proxy.ResolveEffectiveForAccount(proto.PlatformID, accID)
	if proxySpec.FailClosed && proxySpec.Mode == spi.ProxyModeProfile && proxySpec.Host == "" {
		return nil, nil, closeBridge, "已开启 Fail-Closed 但绑定代理档案不存在"
	}
	bridgeURL := ""
	if proxySpec.NeedsLocalBridge() {
		br, brErr := proxy.StartLocalProxyBridge(proxySpec)
		if brErr != nil {
			return nil, nil, closeBridge, redactDegradeError(creds, "启动本地代理桥失败: "+brErr.Error())
		}
		closeBridge = br.Close
		bridgeURL = br.ProxyURL()
	}
	_, proxyEnv, proxyRemoveEnv := proxy.BuildLaunchArtifacts(proxySpec, bridgeURL)
	return append(extraEnv, proxyEnv...), append(removeEnv, proxyRemoveEnv...), closeBridge, ""
}

func buildDegradeCLIArgs(workspaceDir, lastMsgPath string, caps DegradeCLICapabilities, model, effort string) []string {
	args := []string{
		"exec", "--sandbox", "read-only", "--skip-git-repo-check",
		"--color", "never", "--output-last-message", lastMsgPath, "-C", workspaceDir,
	}
	if caps.Ephemeral {
		args = append(args, "--ephemeral")
	}
	if caps.IgnoreUserConfig {
		args = append(args, "--ignore-user-config")
	}
	if caps.IgnoreRules {
		args = append(args, "--ignore-rules")
	}
	if caps.JSON {
		args = append(args, "--json")
	}
	args = append(args, "-c", `web_search="disabled"`, "-c", fmt.Sprintf(`developer_instructions=%q`, codexDegradeDeliveryInstructions))
	if model != "" {
		args = append(args, "-c", fmt.Sprintf(`model=%q`, model))
	}
	if effort != "" {
		args = append(args, "-c", fmt.Sprintf(`model_reasoning_effort=%q`, effort))
	}
	return append(args, "-")
}

func (e *Engine) reconcileContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx.Err() == nil {
		return ctx, func() {}
	}
	return context.WithTimeout(e.backgroundContext(), 5*time.Second)
}

func (e *Engine) interpretDegradeCLIResult(ctx, reconcileCtx context.Context, acc spi.StoredAccount, pl proto.Payload, creds proto.Credentials, caps DegradeCLICapabilities, lastMsgPath string, runRes process.CaptureResult, runErr error) degradeCLISingleRun {
	if errors.Is(runErr, context.Canceled) {
		return degradeCLISingleRun{Error: "已取消检测"}
	}
	if errors.Is(runErr, context.DeadlineExceeded) || errors.Is(runErr, process.ErrIdleTimeout) {
		if e.markDeviceLimitedIfMatched(reconcileCtx, acc.ID, pl, runRes) {
			return degradeCLISingleRun{DeviceLimited: true, Error: proto.DeviceLimitMsg}
		}
		summary := SummarizeDegradeCLITimeout(runRes.Stdout, runRes.Stderr, errors.Is(runErr, process.ErrIdleTimeout))
		return degradeCLISingleRun{Error: redactDegradeError(creds, summary)}
	}
	lastMsg := ""
	if raw, rErr := os.ReadFile(lastMsgPath); rErr == nil {
		lastMsg = strings.TrimSpace(string(raw))
	}
	jsonReply, respModel, usage := ParseDegradeCLIJSONL(runRes.Stdout)
	if runErr != nil || runRes.ExitCode != 0 {
		if e.markDeviceLimitedIfMatched(ctx, acc.ID, pl, runRes) {
			return degradeCLISingleRun{DeviceLimited: true, Error: proto.DeviceLimitMsg}
		}
		detail := proto.SummarizeCLIError(runRes.Stderr, runRes.Stdout, runErr, runRes.ExitCode)
		return degradeCLISingleRun{Error: redactDegradeError(creds, "Codex CLI 执行失败: "+detail)}
	}
	reply := spi.NonEmptyOr(lastMsg, jsonReply)
	if reply == "" && !caps.JSON {
		reply = strings.TrimSpace(string(runRes.Stdout))
	}
	if reply == "" {
		return degradeCLISingleRun{ResponseModel: respModel, Usage: usage, Error: "官方 Codex CLI 未返回有效正文"}
	}
	return degradeCLISingleRun{Reply: reply, ResponseModel: respModel, Usage: usage}
}

func (e *Engine) markDeviceLimitedIfMatched(ctx context.Context, accID string, pl proto.Payload, runRes process.CaptureResult) bool {
	combined := strings.TrimSpace(string(runRes.Stderr) + "\n" + string(runRes.Stdout))
	if !proto.IsDeviceLimitMessage([]byte(combined)) {
		return false
	}
	pl.DeviceRestricted = true
	pl.DeviceRestrictedReason = proto.DeviceLimitMsg
	if e.deps.Svc.Store != nil {
		_, _ = e.deps.Svc.Store.ApplyAccountMutation(ctx, accID, spi.AccountMutation{
			Payload: hostenv.MustMarshalJSON(pl), QuotaError: hostenv.StrPtr(proto.DeviceLimitMsg),
		})
	}
	return true
}

func decodeAccountQuota(acc spi.StoredAccount) *proto.Quota {
	if len(acc.Quota) == 0 || string(acc.Quota) == "null" {
		return nil
	}
	var q proto.Quota
	if json.Unmarshal(acc.Quota, &q) != nil {
		return nil
	}
	return &q
}

func (e *Engine) snapshotItemQuotaAfterRun(ctx context.Context, acc spi.StoredAccount, before *proto.Quota) *DegradeQuotaSnapshot {
	refreshCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if e.deps.Svc.Events != nil {
		_ = e.deps.Svc.Events.TriggerRefreshAccount(refreshCtx, proto.PlatformID, acc.ID, true)
	} else if e.deps.RefreshAccount != nil {
		_, _ = e.deps.RefreshAccount(refreshCtx, acc, true)
	}
	if e.deps.Svc.Store == nil {
		return buildDegradeQuotaSnapshot(before, nil)
	}
	latest, ok, err := e.deps.Svc.Store.GetAccount(ctx, acc.ID)
	if err != nil || !ok {
		return buildDegradeQuotaSnapshot(before, nil)
	}
	return buildDegradeQuotaSnapshot(before, decodeAccountQuota(latest))
}
