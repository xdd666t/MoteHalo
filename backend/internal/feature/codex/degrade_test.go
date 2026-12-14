package codex

import (
	"context"
	"encoding/base64"
	"fmt"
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
	"mote/backend/internal/feature/codex/degrade"
)

func makeTestCodexJWT(email, accountID, plan string) string {
	payload := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(
		`{"email":%q,"exp":%d,"https://api.openai.com/auth":{"chatgpt_account_id":%q,"chatgpt_plan_type":%q}}`,
		email, time.Now().Add(2*time.Hour).Unix(), accountID, plan,
	)))
	return "eyJhbGciOiJub25lIn0." + payload + ".sig"
}

func TestDegradeCheckCLISandboxAndHTMLArtifact(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}

	var capturedArgs []string
	var capturedStdin string
	var capturedHome string
	var capturedRemoveEnv []string

	plug := New()
	plug.DegradeSkipJitter = true
	plug.CodexCLIBinaryOverride = "/fake/bin/codex"
	plug.DegradeCLIRunner = func(_ context.Context, _ string, args []string, _ string, stdin []byte, extraEnv, removeEnv []string) (process.CaptureResult, error) {
		if len(args) == 1 && args[0] == "--version" {
			return process.CaptureResult{Stdout: []byte("codex-cli 0.172.0\n"), ExitCode: 0}, nil
		}
		capturedArgs = append([]string(nil), args...)
		capturedStdin = string(stdin)
		capturedRemoveEnv = append([]string(nil), removeEnv...)
		for _, kv := range extraEnv {
			if rest, ok := strings.CutPrefix(kv, "CODEX_HOME="); ok {
				capturedHome = rest
			}
		}
		for i := 0; i+1 < len(args); i++ {
			if args[i] == "--output-last-message" {
				_ = os.WriteFile(args[i+1], []byte("```html\n<!doctype html><html><body><svg><circle r=\"5\"/></svg></body></html>\n```"), 0o600)
			}
		}
		// 模拟官方 CLI 轮换了 auth.json 中的 refresh_token（保留匹配的 account_id / id_token 与更新的 last_refresh）
		rotJWT := makeTestCodexJWT("sandbox@example.com", "ws-deg-1", "team")
		rotAuth := fmt.Sprintf(`{"last_refresh":%q,"tokens":{"access_token":%q,"refresh_token":"rt-rotated","id_token":%q,"account_id":"ws-deg-1"}}`,
			time.Now().Add(time.Minute).UTC().Format(time.RFC3339), rotJWT, rotJWT)
		_ = persistence.AtomicWriteFile(filepath.Join(capturedHome, "auth.json"), []byte(rotAuth), 0o600)
		jsonl := `{"type":"turn.started","model":"gpt-6-astra"}` + "\n" +
			`{"type":"turn.completed","usage":{"input_tokens":120,"cached_input_tokens":20,"output_tokens":340}}` + "\n"
		return process.CaptureResult{Stdout: []byte(jsonl), ExitCode: 0}, nil
	}

	rt, err := runtime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	defer rt.Close()

	ctx := context.Background()
	jwtTok := makeTestCodexJWT("sandbox@example.com", "ws-deg-1", "team")
	acc, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		Platform: PlatformID, Identity: "sandbox@example.com", DisplayName: "Sandbox WS",
		Payload:           hostenv.MustMarshalJSON(Payload{AuthMode: "oauth", AccountID: "ws-deg-1", AccountName: "Sandbox WS", PlanType: "team"}),
		CredentialsSealed: hostenv.SealJSONMap(plug.svc.Host, map[string]any{"accessToken": jwtTok, "idToken": jwtTok, "refreshToken": "rt-orig"}),
	})
	if err != nil {
		t.Fatalf("upsert acc: %v", err)
	}

	batch, err := plug.StartDegradeCheck(ctx, DegradeStartInput{
		AccountIDs:      []string{acc.ID},
		BenchmarkID:     "animation",
		Prompt:          "draw pelican svg",
		Model:           "gpt-6-astra",
		ReasoningEffort: "high",
		Concurrency:     1,
	})
	if err != nil {
		t.Fatalf("StartDegradeCheck: %v", err)
	}
	if batch.Transport != DegradeTransportCLI || len(batch.Items) != 1 {
		t.Fatalf("unexpected batch: %+v", batch)
	}

	deadline := time.Now().Add(5 * time.Second)
	var finalBatch *DegradeBatch
	for time.Now().Before(deadline) {
		cur := plug.ActiveDegradeBatch()
		if cur != nil && !degrade.IsBatchRunningStatus(cur.Status) {
			finalBatch = cur
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if finalBatch == nil || finalBatch.Status != DegradeStatusCompleted {
		t.Fatalf("expected completed batch, got %+v", finalBatch)
	}
	item := finalBatch.Items[0]
	if item.Status != DegradeItemCompleted || !item.HasHTML || item.ResponseModel != "gpt-6-astra" {
		t.Fatalf("unexpected item: %+v", item)
	}
	if item.Usage == nil || item.Usage.InputTokens != 120 || item.Usage.OutputTokens != 340 || item.Usage.TotalTokens != 460 {
		t.Fatalf("unexpected usage: %+v", item.Usage)
	}

	// 验证沙盒隔离参数
	for _, required := range []string{"exec", "--sandbox", "read-only", "--ephemeral", "--ignore-user-config", "--ignore-rules", "--json", "-"} {
		if !slices.Contains(capturedArgs, required) {
			t.Fatalf("missing required sandbox arg %q in %v", required, capturedArgs)
		}
	}
	hasDeliveryInstructions := false
	for _, arg := range capturedArgs {
		if strings.HasPrefix(arg, "developer_instructions=") && strings.Contains(arg, "Do not use external tools or search") {
			hasDeliveryInstructions = true
			break
		}
	}
	if !hasDeliveryInstructions {
		t.Fatalf("expected developer_instructions delivery constraint in args, got %v", capturedArgs)
	}
	if capturedStdin != "draw pelican svg" {
		t.Fatalf("expected prompt delivered via stdin, got %q", capturedStdin)
	}
	if !strings.Contains(capturedHome, "codex_degrade_homes") {
		t.Fatalf("expected isolated CODEX_HOME, got %q", capturedHome)
	}
	if !slices.Contains(capturedRemoveEnv, "OPENAI_API_KEY") {
		t.Fatalf("expected OPENAI_API_KEY stripped, got %v", capturedRemoveEnv)
	}

	// 验证产物已完整落盘
	art, err := plug.GetDegradeArtifact(batch.ID, item.ID)
	if err != nil {
		t.Fatalf("GetDegradeArtifact: %v", err)
	}
	if !strings.Contains(art.HTML, "<!doctype html>") {
		t.Fatalf("expected extracted html, got %q", art.HTML)
	}

	// 验证轮换 Token 已回采至保险箱
	updatedAcc, ok, _ := rt.Repo.GetAccount(ctx, PlatformID, acc.ID)
	if !ok {
		t.Fatalf("account disappeared")
	}
	if gotCreds := plug.openCredentials(updatedAcc); gotCreds.RefreshToken != "rt-rotated" {
		t.Fatalf("expected rotated refresh token reconciled, got %q", gotCreds.RefreshToken)
	}
}

func TestDegradeModelTraceAndRetryAndRefresh(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}

	var usageHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/usage":
			usageHits.Add(1)
			_, _ = w.Write([]byte(`{"plan_type":"plus","rate_limit":{"primary_window":{"used_percent":12,"limit_window_seconds":18000,"reset_after_seconds":17000}}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	var callCount atomic.Int32
	plug := New()
	plug.UsageURL = srv.URL + "/usage"
	plug.DegradeSkipJitter = true
	plug.CodexCLIBinaryOverride = "/fake/bin/codex"
	plug.DegradeCLIRunner = func(_ context.Context, _ string, args []string, _ string, stdin []byte, _ []string, _ []string) (process.CaptureResult, error) {
		if len(args) == 1 && args[0] == "--version" {
			return process.CaptureResult{Stdout: []byte("codex-cli 0.172.0\n"), ExitCode: 0}, nil
		}
		n := callCount.Add(1)
		// 第一次调用故意失败，验证重试与错误脱敏
		if n == 1 {
			return process.CaptureResult{Stderr: []byte("Bearer secret-access-tok-xyz999 failed"), ExitCode: 1}, nil
		}
		for i := 0; i+1 < len(args); i++ {
			if args[i] == "--output-last-message" {
				_ = os.WriteFile(args[i+1], []byte("12, 45, 78, 123, 211"), 0o600)
			}
		}
		return process.CaptureResult{Stdout: []byte(`{"type":"turn.completed","usage":{"input_tokens":10,"output_tokens":20}}`), ExitCode: 0}, nil
	}

	rt, err := runtime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	defer func() {
		rt.Close()
		if _, err := os.Stat(filepath.Join(dir, "ai_usage", PlatformID, "ai_quota_calibration_v1.json")); err != nil {
			t.Errorf("runtime returned before platform calibration was flushed: %v", err)
		}
	}()

	ctx := context.Background()
	jwtTok := makeTestCodexJWT("trace@example.com", "ws-mt-1", "plus")
	acc, _, _ := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		Platform: PlatformID, Identity: "trace@example.com", DisplayName: "MT",
		Payload:           hostenv.MustMarshalJSON(Payload{AuthMode: "oauth", AccountID: "ws-mt-1", PlanType: "plus"}),
		CredentialsSealed: hostenv.SealJSONMap(plug.svc.Host, map[string]any{"accessToken": "secret-access-tok-xyz999", "idToken": jwtTok}),
		Quota:             hostenv.MustMarshalJSON(Quota{HourlyPercentage: 90, HourlyPresent: true, HourlyResetAt: time.Now().Add(4 * time.Hour).UnixMilli()}),
	})

	batch, err := plug.StartDegradeCheck(ctx, DegradeStartInput{
		AccountIDs:   []string{acc.ID},
		BenchmarkID:  "modeltrace",
		Model:        "gpt-5.6-luna",
		RefreshAfter: true,
	})
	if err != nil {
		t.Fatalf("StartDegradeCheck modeltrace: %v", err)
	}

	waitDone := func() DegradeBatch {
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if cur := plug.ActiveDegradeBatch(); cur != nil && !degrade.IsBatchRunningStatus(cur.Status) {
				return *cur
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("timeout waiting degrade batch")
		return DegradeBatch{}
	}

	firstDone := waitDone()
	if firstDone.Items[0].Status != DegradeItemFailed {
		t.Fatalf("expected failed on first run, got %+v", firstDone.Items[0])
	}
	if strings.Contains(firstDone.Items[0].Error, "secret-access-tok-xyz999") {
		t.Fatalf("secret leaked in item error: %q", firstDone.Items[0].Error)
	}

	// 单条目重测，ModelTrace 应连续跑完 3 轮并计算配额消耗差
	if _, err := plug.RetryDegradeItem(ctx, batch.ID, firstDone.Items[0].ID); err != nil {
		t.Fatalf("RetryDegradeItem: %v", err)
	}
	retried := waitDone()
	if retried.Status != DegradeStatusCompleted || retried.Items[0].Status != DegradeItemCompleted {
		t.Fatalf("expected completed after retry, got %+v", retried)
	}
	if retried.Items[0].Usage == nil || retried.Items[0].Usage.TotalTokens != 90 {
		t.Fatalf("expected 3 rounds aggregated usage (3*(10+20)=90), got %+v", retried.Items[0].Usage)
	}
	if retried.Items[0].Quota == nil || retried.Items[0].Quota.ConsumedPercent == nil || *retried.Items[0].Quota.ConsumedPercent != 2 {
		t.Fatalf("expected 2%% consumed (90%% -> 88%%), got %+v", retried.Items[0].Quota)
	}
	if usageHits.Load() == 0 {
		t.Fatalf("expected usage endpoint queried on refreshAfter")
	}
	art, err := plug.GetDegradeArtifact(batch.ID, retried.Items[0].ID)
	if err != nil || len(art.SubReplies) != 3 || len(art.SubExpectedCounts) != 3 {
		t.Fatalf("expected 3 subReplies in artifact, got err=%v art=%+v", err, art)
	}
}

func TestDegradeStoreRetentionRecoveryAndSecurity(t *testing.T) {
	dir := t.TempDir()
	store := degrade.NewStore(dir)

	oldID := degrade.NewUUIDv4()
	freshID := degrade.NewUUIDv4()
	staleID := degrade.NewUUIDv4()
	oldTs := time.Now().Add(-10 * 24 * time.Hour).UnixMilli()
	nowTs := time.Now().UnixMilli()

	_ = store.SaveBatch(&DegradeBatch{
		ID: oldID, Revision: 1, CreatedAt: oldTs, FinishedAt: oldTs,
		Status: DegradeStatusCompleted, BenchmarkID: "milk", Model: "gpt-5.6-luna",
		Items: []DegradeItem{{ID: degrade.NewUUIDv4(), AccountID: "a1", Status: DegradeItemCompleted}},
	})
	_ = store.SaveBatch(&DegradeBatch{
		ID: freshID, Revision: 1, CreatedAt: nowTs, FinishedAt: nowTs,
		Status: DegradeStatusCompleted, BenchmarkID: "milk", Model: "gpt-5.6-luna",
		Items: []DegradeItem{{ID: degrade.NewUUIDv4(), AccountID: "a2", Status: DegradeItemCompleted}},
	})
	_ = store.SaveBatch(&DegradeBatch{
		ID: staleID, Revision: 1, CreatedAt: nowTs - 1000,
		Status: DegradeStatusRunning, BenchmarkID: "milk", Model: "gpt-5.6-luna",
		Items: []DegradeItem{{ID: degrade.NewUUIDv4(), AccountID: "a3", Status: DegradeItemRunning}},
	})

	// 模拟进程重启恢复：遗留 running 批次应自动转为 interrupted
	reopened := degrade.NewStore(dir)
	recovered, err := reopened.GetBatch(staleID)
	if err != nil {
		t.Fatalf("GetBatch recovered: %v", err)
	}
	if recovered.Status != DegradeStatusInterrupted || recovered.Items[0].Status != DegradeItemInterrupted {
		t.Fatalf("expected interrupted after recovery, got %+v", recovered)
	}

	// 路径穿越校验
	if _, err := reopened.GetBatch("../escape"); err == nil {
		t.Fatalf("expected traversal error")
	}
	if _, err := reopened.GetArtifact(freshID, "../evil"); err == nil {
		t.Fatalf("expected artifact traversal error")
	}

	// 清理超 7 天记录
	deleted, err := reopened.CleanupExpired(time.Now())
	if err != nil || deleted != 1 {
		t.Fatalf("expected 1 expired deleted, got deleted=%d err=%v", deleted, err)
	}
	hist, err := reopened.History(0, 20)
	if err != nil || hist.Total != 2 {
		t.Fatalf("expected 2 remaining in history, got %+v err=%v", hist, err)
	}

	// 验证保留天数边界与提取器截断拒绝
	if _, err := reopened.SetRetention(0); err == nil {
		t.Fatalf("expected invalid retention error")
	}
	if doc := degrade.ExtractDegradeHTML("```html\n<html><body>incomplete"); doc != "" {
		t.Fatalf("expected unclosed fenced html rejected, got %q", doc)
	}
	if doc := degrade.ExtractDegradeHTML("<svg viewBox=\"0 0 10 10\"></svg>"); doc == "" {
		t.Fatalf("expected valid svg extracted")
	}
}

func TestDegradeCheckCLITimeoutPreservesStageDiagnosticsAndRedactsSecrets(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}

	var mode atomic.Int32
	plug := New()
	plug.DegradeSkipJitter = true
	plug.CodexCLIBinaryOverride = "/fake/bin/codex"
	plug.DegradeCLIRunner = func(_ context.Context, _ string, args []string, _ string, _ []byte, _ []string, _ []string) (process.CaptureResult, error) {
		if len(args) == 1 && args[0] == "--version" {
			return process.CaptureResult{Stdout: []byte("codex-cli 0.172.0\n"), ExitCode: 0}, nil
		}
		if mode.Add(1) == 1 {
			partial := `{"type":"thread.started","thread_id":"t1"}` + "\n" +
				`{"type":"turn.started"}` + "\n" +
				`{"type":"error","message":"Reconnecting... 3/5 (Bearer tok-secret-abc123456)"}` + "\n"
			return process.CaptureResult{Stdout: []byte(partial), ExitCode: -1}, context.DeadlineExceeded
		}
		return process.CaptureResult{
			Stdout:   []byte(`{"type":"turn.started"}` + "\n"),
			ExitCode: -1,
		}, process.ErrIdleTimeout
	}

	rt, err := runtime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	defer rt.Close()

	ctx := context.Background()
	jwtTok := makeTestCodexJWT("timeout@example.com", "ws-to-1", "team")
	acc, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		Platform: PlatformID, Identity: "timeout@example.com", DisplayName: "Timeout WS",
		Payload:           hostenv.MustMarshalJSON(Payload{AuthMode: "oauth", AccountID: "ws-to-1", PlanType: "team"}),
		CredentialsSealed: hostenv.SealJSONMap(plug.svc.Host, map[string]any{"accessToken": "tok-secret-abc123456", "idToken": jwtTok}),
	})
	if err != nil {
		t.Fatalf("upsert acc: %v", err)
	}

	waitDone := func() DegradeBatch {
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if cur := plug.ActiveDegradeBatch(); cur != nil && !degrade.IsBatchRunningStatus(cur.Status) {
				return *cur
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("timeout waiting degrade batch")
		return DegradeBatch{}
	}

	batch, err := plug.StartDegradeCheck(ctx, DegradeStartInput{
		AccountIDs:  []string{acc.ID},
		BenchmarkID: "animation",
		Prompt:      "draw pelican",
		Model:       "gpt-6.2-sol",
	})
	if err != nil {
		t.Fatalf("StartDegradeCheck: %v", err)
	}
	res1 := waitDone()
	err1 := res1.Items[0].Error
	if !strings.Contains(err1, "官方 Codex CLI 沙盒执行超时") ||
		!strings.Contains(err1, "Reconnecting... 3/5") ||
		!strings.Contains(err1, "已接收=") {
		t.Fatalf("expected stage/last error diagnostics on deadline timeout, got %q", err1)
	}
	if strings.Contains(err1, "tok-secret-abc123456") {
		t.Fatalf("secret leaked in timeout diagnostic: %q", err1)
	}

	if _, err := plug.RetryDegradeItem(ctx, batch.ID, res1.Items[0].ID); err != nil {
		t.Fatalf("RetryDegradeItem: %v", err)
	}
	res2 := waitDone()
	err2 := res2.Items[0].Error
	if !strings.Contains(err2, "官方 Codex CLI 沙盒空闲无输出超时") ||
		!strings.Contains(err2, "turn.started") {
		t.Fatalf("expected idle timeout stage diagnostics, got %q", err2)
	}
}
