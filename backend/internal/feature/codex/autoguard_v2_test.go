package codex

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/runtime"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/foundation"
	"mote/backend/internal/core/persistence"
	"mote/backend/internal/core/process"
	"mote/backend/internal/feature/codex/proto"
)

func TestCodexTaskResumeWarningTriggersHandoffWithWorkspaceWriteSandbox(t *testing.T) {
	dir := t.TempDir()
	vault, _ := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	plug := New()
	rt, err := runtime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	defer rt.Close()

	plug.CodexCLIBinaryOverride = "codex.exe"
	plug.CodexCLIRunner = func(_ context.Context, _ string, _ []string, _ string, _ []string, _ []string) (process.CaptureResult, error) {
		return process.CaptureResult{ExitCode: 0, Stdout: []byte("codex-cli 0.172.0\n")}, nil
	}

	var calls [][]string
	plug.TaskResumeRunner = func(_ context.Context, _ string, args []string, _ string, detached bool) (string, error) {
		calls = append(calls, append([]string(nil), args...))
		if len(args) > 0 && args[0] == "queue" {
			// 复现真实 codex-cli 行为：退出码 0（err == nil），但输出含 warning: failed to resume！
			return "Queued message\nwarning: failed to resume thread thr-999 on local daemon", nil
		}
		return "PID=9001", nil
	}

	captured := &spi.TaskResumeContext{
		SessionID:    "thr-999",
		WorkspaceDir: dir,
		LastUserGoal: "修复自动切号续跑假成功",
	}
	res := plug.ResumeInterruptedTask(context.Background(), captured, spi.TaskResumeOptions{
		Mode:             spi.TaskResumeModeAuto,
		IncludeGitStatus: false,
	})
	if !res.Succeeded || res.Mode != "handoff_relay" {
		t.Fatalf("expected warning output from codex queue --resume to fall back to handoff_relay, got %+v", res)
	}
	if len(calls) != 2 {
		t.Fatalf("expected 2 CLI calls (queue -> exec fallback), got %d: %v", len(calls), calls)
	}
	execArgs := calls[1]
	if !slices.Contains(execArgs, "--sandbox") || !slices.Contains(execArgs, "workspace-write") {
		t.Fatalf("expected handoff exec to pass --sandbox workspace-write, got %v", execArgs)
	}
}

func TestCodexAutoVerifyRefreshSkipsAccountCheckAndSubscriptions(t *testing.T) {
	var checkCalls atomic.Int32
	var subCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "usage"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"plan_type":"plus","rate_limit":{"primary_window":{"used_percent":88,"limit_window_seconds":18000,"reset_at":4102444800}}}`))
		case strings.Contains(r.URL.Path, "accounts/check"):
			checkCalls.Add(1)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		case strings.Contains(r.URL.Path, "subscriptions"):
			subCalls.Add(1)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	vault, _ := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	plug := New()
	plug.UsageURL = srv.URL + "/wham/usage"
	plug.CheckURL = srv.URL + "/accounts/check"
	plug.SubscriptionsURL = srv.URL + "/subscriptions"
	rt, err := runtime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	defer rt.Close()
	rt.Env.Client = srv.Client()

	acc := spi.StoredAccount{
		ID: "cx1", Platform: PlatformID, Identity: "cx@test",
		CredentialsSealed: plug.sealCredentials(Credentials{AccessToken: "eyJhbGciOiJub25lIn0.eyJleHAiOjQxMDI0NDQ4MDB9."}),
		Payload:           hostenv.MustMarshalJSON(Payload{AuthMode: "oauth", PlanType: "plus", LastAccountCheckAt: 0}),
	}
	if _, err := plug.RefreshAccount(spi.WithAutoVerifyRefresh(context.Background()), acc, false); err != nil {
		t.Fatalf("auto-verify refresh failed: %v", err)
	}
	if checkCalls.Load() != 0 || subCalls.Load() != 0 {
		t.Fatalf("expected IsAutoVerifyRefresh to skip accounts/check and subscriptions, got check=%d sub=%d", checkCalls.Load(), subCalls.Load())
	}
}

func TestCodexLocalActivitySniffsTurnBoundaryAndRateLimit(t *testing.T) {
	dir := t.TempDir()
	vault, _ := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	plug := New()
	rt, err := runtime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	defer rt.Close()

	sessDir := filepath.Join(dir, ".codex", "sessions")
	_ = os.MkdirAll(sessDir, 0o700)
	rollPath := filepath.Join(sessDir, "rollout-live.jsonl")

	// 1. 写入进行中的回合行
	_ = os.WriteFile(rollPath, []byte(
		`{"timestamp":"2026-12-08T10:00:00Z","type":"event_msg","payload":{"type":"user_message","message":"hi"}}`+"\n"+
			`{"timestamp":"2026-12-08T10:00:01Z","type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":100,"output_tokens":50}}}}`+"\n",
	), 0o600)

	sig1 := plug.OnLocalActivity(context.Background(), []string{rollPath}, time.Now().UnixMilli())
	if !sig1.UsageChanged || !sig1.TurnInProgress || sig1.TurnCompleted {
		t.Fatalf("expected UsageChanged + TurnInProgress, got %+v", sig1)
	}

	// 2. 追加回合完成 + 429 错误行，验证增量续读精确感知回合结束与 429 信号
	f, _ := os.OpenFile(rollPath, os.O_APPEND|os.O_WRONLY, 0o600)
	_, _ = f.WriteString(`{"timestamp":"2026-12-08T10:00:05Z","type":"event_msg","payload":{"type":"turn_aborted","reason":"rate_limit_reached"}}` + "\n")
	_ = f.Close()

	sig2 := plug.OnLocalActivity(context.Background(), []string{rollPath}, time.Now().UnixMilli()+5000)
	if !sig2.TurnCompleted || !sig2.RateLimitHit {
		t.Fatalf("expected TurnCompleted + RateLimitHit on turn_aborted rate_limit_reached, got %+v", sig2)
	}

	// 3. 冷启动首次见到历史旧 rollout 文件中的陈旧 429 错误，不得重放触发 RateLimitHit
	oldPath := filepath.Join(sessDir, "rollout-old.jsonl")
	_ = os.WriteFile(oldPath, []byte(
		`{"timestamp":"2025-01-01T10:00:00Z","type":"event_msg","payload":{"type":"turn_aborted","reason":"rate_limit_reached"}}`+"\n",
	), 0o600)
	sigOld := plug.OnLocalActivity(context.Background(), []string{oldPath}, time.Now().UnixMilli())
	if sigOld.RateLimitHit || sigOld.AuthErrorHit {
		t.Fatalf("expected historical baseline rollout errors NOT to trigger live signal, got %+v", sigOld)
	}

	// 4. 默认配置下切后自动续跑默认关闭，且 RawMatchesAccount 严格区分同邮箱不同工作区 AccountID
	defCfg := proto.DefaultSettings()
	if defCfg.AutoSwitch.AutoResumeEnabled == nil || *defCfg.AutoSwitch.AutoResumeEnabled {
		t.Fatalf("expected Codex AutoResumeEnabled default=false, got %v", defCfg.AutoSwitch.AutoResumeEnabled)
	}
	raw := []byte(`{"tokens":{"account_id":"acct_new","access_token":"tok"}}`)
	oldAcc := spi.StoredAccount{ID: "old", Identity: "same@test"}
	if proto.RawMatchesAccount(raw, oldAcc, proto.Payload{AccountID: "acct_old"}, proto.Credentials{}) {
		t.Fatalf("expected RawMatchesAccount to reject mismatched AccountID even with same email")
	}
	if proto.RawMatchesAccount(raw, oldAcc, proto.Payload{AccountID: "acct_new"}, proto.Credentials{}) {
		t.Fatal("shared workspace alone cannot prove member identity")
	}
	if !proto.RawMatchesAccount(raw, oldAcc, proto.Payload{AccountID: "acct_new"}, proto.Credentials{AccessToken: "tok"}) {
		t.Fatal("expected matching credentials and workspace")
	}
}

func TestSwitchRequiresPermanentAuthEvidence(t *testing.T) {
	p := New()
	for _, tc := range []struct {
		code      int
		msg       string
		permanent bool
	}{
		{401, "HTTP 401", false}, {429, "HTTP 429", false}, {0, "context deadline exceeded", false}, {401, "token_revoked", true},
	} {
		mut := p.handleUsageFetchFailure(context.Background(), &refreshFlowState{}, tc.code, 0, errors.New(tc.msg))
		if mut.QuotaError == nil || (mut.RequiresReauth != nil && *mut.RequiresReauth) != tc.permanent {
			t.Errorf("wrong classification for %q", tc.msg)
		}
	}
}
