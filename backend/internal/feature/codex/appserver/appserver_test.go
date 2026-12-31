package appserver

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/persistence"
	"motehalo/backend/internal/core/process"
	"motehalo/backend/internal/core/process/stdio"
	"motehalo/backend/internal/feature/codex/proto"
)

func TestAppServerHelperSubprocess(t *testing.T) {
	if os.Getenv("MOTEHALO_CODEX_AS_HELPER") != "1" {
		return
	}
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		var req map[string]any
		if json.Unmarshal(sc.Bytes(), &req) != nil {
			continue
		}
		method, _ := req["method"].(string)
		id := req["id"]
		switch method {
		case "initialize":
			ci, _ := req["params"].(map[string]any)["clientInfo"].(map[string]any)
			name, _ := ci["name"].(string)
			fmt.Printf(`{"jsonrpc":"2.0","id":%v,"result":{"userAgent":"%s/0.172.0"}}`+"\n", id, name)
		case "account/read":
			fmt.Printf(`{"jsonrpc":"2.0","id":%v,"result":{"account":{"type":"chatgpt","email":"cli@example.com","planType":"plus","workspaceName":"DevWS"},"userId":"user-cli-1","requiresOpenaiAuth":true}}`+"\n", id)
		case "account/rateLimits/read":
			fmt.Printf(`{"jsonrpc":"2.0","id":%v,"result":{"accountId":"ws-cli-1","ordinaryUsageAllowed":true,"rateLimits":{"limitId":"codex","planType":"plus","primary":{"usedPercent":15,"windowDurationMins":300,"resetsAt":1800000000},"secondary":{"usedPercent":25,"windowDurationMins":10080,"resetsAt":1800500000}},"rateLimitsByLimitId":{"code_review":{"limitId":"code_review","primary":{"usedPercent":10,"windowDurationMins":10080}}},"rateLimitResetCredits":{"availableCount":1,"credits":[{"id":"cr-1","status":"available","resetType":"codexRateLimits","grantedAt":1790000000,"expiresAt":1890000000}]}}}`+"\n", id)
		case "model/list":
			fmt.Printf(`{"jsonrpc":"2.0","id":%v,"result":{"data":[{"id":"gpt-6.3-astra","model":"gpt-6.3-astra","displayName":"GPT-6.3 Astra","defaultReasoningEffort":"medium","isDefault":true,"supportedReasoningEfforts":[{"reasoningEffort":"low"},{"reasoningEffort":"medium"},{"reasoningEffort":"high"}]}],"nextCursor":null}}`+"\n", id)
		case "account/rateLimitResetCredit/consume":
			fmt.Printf(`{"jsonrpc":"2.0","id":%v,"result":{"outcome":"reset"}}`+"\n", id)
		case "thread/start":
			fmt.Printf(`{"jsonrpc":"2.0","id":%v,"result":{"model":"gpt-6.3-astra","thread":{"id":"thr-1"}}}`+"\n", id)
		case "turn/start":
			fmt.Printf(`{"jsonrpc":"2.0","id":%v,"result":{"turn":{"id":"turn-1"}}}`+"\n", id)
			fmt.Println(`{"jsonrpc":"2.0","method":"turn/started","params":{"threadId":"thr-1"}}`)
			fmt.Println(`{"jsonrpc":"2.0","method":"model/rerouted","params":{"fromModel":"gpt-6.3-astra","toModel":"gpt-6.2-sol","reason":"capacity"}}`)
			fmt.Println(`{"jsonrpc":"2.0","method":"item/agentMessage/delta","params":{"delta":"Hello "}}`)
			fmt.Println(`{"jsonrpc":"2.0","method":"item/agentMessage/delta","params":{"delta":"World"}}`)
			fmt.Println(`{"jsonrpc":"2.0","method":"thread/tokenUsage/updated","params":{"tokenUsage":{"total":{"inputTokens":50,"cachedInputTokens":10,"outputTokens":20,"totalTokens":70}}}}`)
			fmt.Println(`{"jsonrpc":"2.0","method":"account/rateLimits/updated","params":{"rateLimits":{"planType":"plus","primary":{"usedPercent":18,"windowDurationMins":300,"resetsAt":1800000000}}}}`)
			fmt.Println(`{"jsonrpc":"2.0","method":"turn/completed","params":{"threadId":"thr-1","turn":{"id":"turn-1","status":"completed","items":[]}}}`)
		}
	}
	os.Exit(0)
}

func TestStdioSessionFullProtocolFlow(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	proc, err := stdio.Start(stdio.Options{
		Name: "codex-as-test", Executable: exe,
		Args:     []string{"-test.run=^TestAppServerHelperSubprocess$"},
		ExtraEnv: []string{"MOTEHALO_CODEX_AS_HELPER=1"},
	})
	if err != nil {
		t.Fatalf("StartStdioSession: %v", err)
	}
	sess := &stdioSession{proc: proc, cliVersion: "0.172.0"}
	defer func() { _ = sess.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := sess.Initialize(ctx); err != nil {
		t.Fatalf("Initialize: %v", err)
	}
	acc, err := sess.ReadAccount(ctx, false)
	if err != nil || acc.Email != "cli@example.com" || acc.WorkspaceName != "DevWS" || acc.UserID != "user-cli-1" {
		t.Fatalf("ReadAccount unexpected: %+v err=%v", acc, err)
	}
	rl, err := sess.ReadRateLimits(ctx)
	if err != nil || rl.AccountID != "ws-cli-1" || rl.Primary == nil || rl.Primary.UsedPercent != 15 || rl.CodeReview == nil || rl.ResetCreditsAvailable != 1 {
		t.Fatalf("ReadRateLimits unexpected: %+v err=%v", rl, err)
	}
	q := rl.ToQuota()
	if !q.HourlyPresent || q.HourlyPercentage != 85 || !q.WeeklyPresent || q.WeeklyPercentage != 75 || !q.CodeReviewPresent || q.CodeReviewPercentage != 90 || q.ResetCreditsAvailable != 1 {
		t.Fatalf("ToQuota unexpected: %+v", q)
	}
	models, err := sess.ListModels(ctx)
	if err != nil || len(models) != 1 || models[0].ID != "gpt-6.3-astra" || !models[0].IsDefault {
		t.Fatalf("ListModels unexpected: %+v err=%v", models, err)
	}
	consumed, err := sess.ConsumeResetCredit(ctx, "cr-1", "idem-1")
	if err != nil || consumed.Outcome != "reset" {
		t.Fatalf("ConsumeResetCredit unexpected: %+v err=%v", consumed, err)
	}

	var stages []string
	turnRes, err := sess.RunTurn(ctx, TurnRequest{
		Prompt: "ping", Model: "gpt-6.3-astra", Effort: "medium", WorkspaceDir: t.TempDir(),
		OnProgress: func(p TurnProgress) { stages = append(stages, p.Stage) },
	})
	if err != nil {
		t.Fatalf("RunTurn: %v", err)
	}
	if turnRes.Reply != "Hello World" || turnRes.ReroutedFrom != "gpt-6.3-astra" || turnRes.ResponseModel != "gpt-6.2-sol" {
		t.Fatalf("RunTurn result unexpected: %+v", turnRes)
	}
	if turnRes.Usage == nil || turnRes.Usage.TotalTokens != 70 || turnRes.RateLimits == nil || turnRes.RateLimits.Primary.UsedPercent != 18 {
		t.Fatalf("RunTurn telemetry unexpected: %+v", turnRes)
	}
	if len(stages) < 2 {
		t.Fatalf("expected streaming progress stages, got %v", stages)
	}
}

func TestSemverVersionBestDetectionAndMethodNotFoundMarking(t *testing.T) {
	if CompareSemver("0.174.0", "0.172.0") <= 0 || CompareSemver("0.172.0", "0.172.0-beta.1") <= 0 {
		t.Fatalf("CompareSemver failed")
	}
	dir := t.TempDir()
	vault, _ := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	env := &hostenv.Env{Home: dir, AppPaths: foundation.AppPaths{DataDir: dir}, Isolated: true, SecretVault: vault}

	managed := filepath.Join(dir, "tools", "codex", "codex")
	if os.PathSeparator == '\\' {
		managed += ".exe"
	}
	_ = os.MkdirAll(filepath.Dir(managed), 0o755)
	_ = os.WriteFile(managed, []byte("old"), 0o755)

	mgr := NewManager(Deps{Svc: spi.RuntimeServices{Host: env}})
	mgr.CommandRunner = func(_ context.Context, binary string, args []string, _ string, _, _ []string) (process.CaptureResult, error) {
		if len(args) > 0 && args[0] == "--version" {
			if strings.Contains(binary, "tools") {
				return process.CaptureResult{Stdout: []byte("codex-cli 0.170.0\n")}, nil
			}
			return process.CaptureResult{Stdout: []byte("codex-cli 0.175.0\n")}, nil
		}
		return process.CaptureResult{Stdout: []byte("Usage: codex app-server --listen <URL>\n")}, nil
	}

	st := mgr.DetectCLI(context.Background())
	if !st.Available || !st.Compatible || st.Version != "0.170.0" {
		t.Fatalf("expected compatible managed CLI, got %+v", st)
	}

	// 运行时触发 -32601 后应立刻标记不兼容，驱动前端升级提示
	mgr.MarkIncompatibleIfMethodNotFound(st.BinaryPath, &RPCError{Code: -32601, Method: "account/rateLimits/read", IsMethodNotFound: true})
	st2 := mgr.DetectCLI(context.Background())
	if !st2.Available || st2.Compatible || !strings.Contains(st2.CompatReason, "-32601") {
		t.Fatalf("expected incompatible after -32601, got %+v", st2)
	}
}

func makeTestJWT(exp time.Time) string {
	raw := fmt.Sprintf(`{"email":"u@example.com","exp":%d,"https://api.openai.com/auth":{"chatgpt_account_id":"ws-1"}}`, exp.Unix())
	return "eyJhbGciOiJub25lIn0." + base64.RawURLEncoding.EncodeToString([]byte(raw)) + ".sig"
}

func TestOfficialUsingOmitsRefreshTokenAndMigratesLegacySeed(t *testing.T) {
	dir := t.TempDir()
	vault, _ := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	env := &hostenv.Env{Home: dir, AppPaths: foundation.AppPaths{DataDir: dir}, Isolated: true, SecretVault: vault}

	// 准备旧版 codex_wakeup_homes 的 installation_id 种子
	legacyDir := filepath.Join(dir, "codex_wakeup_homes", "acc-1")
	_ = os.MkdirAll(legacyDir, 0o700)
	_ = os.WriteFile(filepath.Join(legacyDir, "installation_id"), []byte("stable-inst-id-123"), 0o600)

	freshJWT := makeTestJWT(time.Now().Add(time.Hour))
	expiredJWT := makeTestJWT(time.Now().Add(-time.Hour))
	var activeJWT string
	mgr := NewManager(Deps{
		Svc:             spi.RuntimeServices{Host: env},
		IsUsedByClient:  func(spi.StoredAccount, proto.Payload) bool { return true },
		OpenCredentials: func(spi.StoredAccount) proto.Credentials { return proto.Credentials{AccessToken: activeJWT, RefreshToken: "rt-live", IDToken: activeJWT} },
	})
	mgr.CodexCLIBinaryOverride = "/fake/codex"
	mgr.CommandRunner = func(_ context.Context, _ string, args []string, _ string, _, _ []string) (process.CaptureResult, error) {
		if len(args) > 0 && args[0] == "--version" {
			return process.CaptureResult{Stdout: []byte("codex-cli 0.172.0\n")}, nil
		}
		return process.CaptureResult{Stdout: []byte("--listen stdio://")}, nil
	}
	var capturedHome string
	mgr.SessionFactory = func(_ context.Context, cfg LaunchConfig) (Session, error) {
		capturedHome = cfg.CodexHome
		return &stubSession{}, nil
	}

	acc := spi.StoredAccount{ID: "acc-1", Identity: "u@example.com", Payload: hostenv.MustMarshalJSON(proto.Payload{AuthMode: "oauth", AccountID: "ws-1"})}

	// 1. 运行中客户端 + 未过期 access_token：隔离 auth.json 必须剥离 refresh_token，且继承旧 installation_id
	activeJWT = freshJWT
	opened, err := mgr.OpenAccountSession(context.Background(), acc, AccountSessionOptions{})
	if err != nil {
		t.Fatalf("OpenAccountSession fresh: %v", err)
	}
	authBytes, _ := os.ReadFile(filepath.Join(capturedHome, "auth.json"))
	if strings.Contains(string(authBytes), "rt-live") {
		t.Fatalf("expected refresh_token stripped when official client is running, got %s", string(authBytes))
	}
	instBytes, _ := os.ReadFile(filepath.Join(capturedHome, "installation_id"))
	if string(instBytes) != "stable-inst-id-123" {
		t.Fatalf("expected installation_id migrated from legacy wakeup home, got %q", string(instBytes))
	}
	opened.Close(context.Background())

	// 2. 运行中客户端 + 已过期 access_token：直接友好拦截，绝不与官方客户端抢刷 refresh_token
	activeJWT = expiredJWT
	if _, err := mgr.OpenAccountSession(context.Background(), acc, AccountSessionOptions{}); err == nil || !strings.Contains(err.Error(), "官方 Codex 客户端正在使用") {
		t.Fatalf("expected official client guard error, got %v", err)
	}
}

type stubSession struct{}

func (*stubSession) Initialize(context.Context) error { return nil }
func (*stubSession) ReadAccount(context.Context, bool) (AccountReadResult, error) {
	return AccountReadResult{}, nil
}
func (*stubSession) ReadRateLimits(context.Context) (RateLimitsResult, error) {
	return RateLimitsResult{}, nil
}
func (*stubSession) ListModels(context.Context) ([]proto.CodexModelOption, error) { return nil, nil }
func (*stubSession) ConsumeResetCredit(context.Context, string, string) (ConsumeResetResult, error) {
	return ConsumeResetResult{}, errors.New("unused")
}
func (*stubSession) RunTurn(context.Context, TurnRequest) (TurnResult, error) {
	return TurnResult{}, nil
}
func (*stubSession) Close() error { return nil }

func TestRealInstalledCodexAppServerSmoke(t *testing.T) {
	if os.Getenv("MOTEHALO_RUN_REAL_CODEX_SMOKE") != "1" {
		t.Skip("set MOTEHALO_RUN_REAL_CODEX_SMOKE=1 to run real codex.exe app-server handshake smoke test")
	}
	tmpDir := t.TempDir()
	env := &hostenv.Env{
		Home:     os.Getenv("USERPROFILE"),
		AppPaths: foundation.AppPaths{DataDir: tmpDir},
		Isolated: false,
	}
	mgr := NewManager(Deps{Svc: spi.RuntimeServices{Host: env}})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	st := mgr.DetectCLI(ctx)
	t.Logf("DetectCLI: available=%v compatible=%v version=%q source=%q path=%q",
		st.Available, st.Compatible, st.Version, st.Source, st.BinaryPath)
	if !st.Available || !st.Compatible {
		t.Fatalf("expected compatible local codex CLI, got %+v", st)
	}

	isoHome := filepath.Join(tmpDir, "home")
	isoWork := filepath.Join(tmpDir, "work")
	_ = os.MkdirAll(isoHome, 0o700)
	_ = os.MkdirAll(isoWork, 0o700)
	_ = os.WriteFile(filepath.Join(isoHome, "config.toml"), []byte("cli_auth_credentials_store = \"file\"\n"), 0o600)

	sess, err := StartStdioSession(ctx, LaunchConfig{
		BinaryPath: st.BinaryPath, Version: st.Version,
		CodexHome: isoHome, WorkDir: isoWork,
		ExtraEnv:  []string{"CODEX_HOME=" + isoHome, "NO_COLOR=1"},
		RemoveEnv: []string{"OPENAI_API_KEY"},
	})
	if err != nil {
		t.Fatalf("StartStdioSession: %v", err)
	}
	if err := sess.Initialize(ctx); err != nil {
		_ = sess.Close()
		t.Fatalf("Initialize: %v", err)
	}
	accRes, err := sess.ReadAccount(ctx, false)
	if err != nil {
		_ = sess.Close()
		t.Fatalf("ReadAccount: %v", err)
	}
	t.Logf("ReadAccount (empty isolated CODEX_HOME): type=%q requiresOpenAI=%v", accRes.AccountType, accRes.RequiresOpenAI)
	if err := sess.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

func TestTurnIdleTimeoutForEffort(t *testing.T) {
	cases := []struct {
		effort string
		want   time.Duration
	}{
		{"", DefaultTurnIdleTimeout},
		{"low", 120 * time.Second},
		{"medium", 120 * time.Second},
		{"high", 180 * time.Second},
		{"xhigh", 240 * time.Second},
		{"max", 300 * time.Second},
		{"ULTRA", 300 * time.Second},
	}
	for _, tc := range cases {
		if got := TurnIdleTimeoutForEffort(tc.effort); got != tc.want {
			t.Fatalf("TurnIdleTimeoutForEffort(%q) = %v, want %v", tc.effort, got, tc.want)
		}
	}
}

func TestTurnDiagnosticsStageRecoveryAndErrorDetails(t *testing.T) {
	var stages []string
	st := &turnLoopState{
		lastStage: "waiting",
		onProgress: func(p TurnProgress) {
			stages = append(stages, p.Stage)
		},
	}
	// 1. 未收到 turn/started 或推理增量前，不得误报为“模型思考中”
	if err := st.idleTimeoutErr(120 * time.Second); !strings.Contains(err.Error(), "等待模型响应") || strings.Contains(err.Error(), "模型思考中") {
		t.Fatalf("unexpected initial idle timeout stage: %v", err)
	}

	// 2. 收到可重试 error 后进入“重连重试中”，且保留结构化 CodexErrorInfo 与 AdditionalDetails
	retryErrPayload := json.RawMessage(`{"willRetry":true,"error":{"message":"Reconnecting... 1/5","codexErrorInfo":"network_error","additionalDetails":"ws closed"}}`)
	if done, _, err := st.handleNotification("error", retryErrPayload); done || err != nil {
		t.Fatalf("expected retryable error to keep waiting, done=%v err=%v", done, err)
	}
	msg := st.idleTimeoutErr(300 * time.Second).Error()
	for _, want := range []string{"5m0s", "重连重试中", "Reconnecting... 1/5", "[network_error]", "ws closed"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("expected %q in timeout diagnostic, got %q", want, msg)
		}
	}

	// 3. 收到推理增量说明已恢复，必须清空残留 lastErr 并切换为“模型思考中”
	if done, _, err := st.handleNotification("item/reasoning/summaryTextDelta", json.RawMessage(`{"delta":"step"}`)); done || err != nil {
		t.Fatalf("unexpected reasoning notification result: done=%v err=%v", done, err)
	}
	msg = st.idleTimeoutErr(300 * time.Second).Error()
	if !strings.Contains(msg, "模型思考中") || strings.Contains(msg, "Reconnecting... 1/5") {
		t.Fatalf("expected stale lastErr cleared after reasoning recovery, got %q", msg)
	}

	// 4. 再次重连后进入正文输出，同样清空残留 lastErr 并切换为“正文生成中”
	if done, _, err := st.handleNotification("error", retryErrPayload); done || err != nil {
		t.Fatalf("expected second retryable error to continue, done=%v err=%v", done, err)
	}
	if done, _, err := st.handleNotification("item/agentMessage/delta", json.RawMessage(`{"delta":"hello"}`)); done || err != nil {
		t.Fatalf("unexpected streaming delta result: done=%v err=%v", done, err)
	}
	msg = st.idleTimeoutErr(300 * time.Second).Error()
	if !strings.Contains(msg, "正文生成中") || strings.Contains(msg, "Reconnecting... 1/5") {
		t.Fatalf("expected stale lastErr cleared after streaming recovery, got %q", msg)
	}
	if got := strings.Join(stages, ","); got != "reconnecting,thinking,reconnecting,streaming" {
		t.Fatalf("unexpected stage transitions: %s", got)
	}
}
