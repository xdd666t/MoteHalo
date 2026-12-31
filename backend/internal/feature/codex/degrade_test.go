package codex

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/runtime"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/persistence"
	"motehalo/backend/internal/feature/codex/appserver"
	"motehalo/backend/internal/feature/codex/degrade"
)

func makeTestCodexJWT(email, accountID, plan string) string {
	payload := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(
		`{"email":%q,"exp":%d,"https://api.openai.com/auth":{"chatgpt_account_id":%q,"chatgpt_plan_type":%q}}`,
		email, time.Now().Add(2*time.Hour).Unix(), accountID, plan,
	)))
	return "eyJhbGciOiJub25lIn0." + payload + ".sig"
}

func TestDegradeCheckFiveConcurrentAccounts(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatal(err)
	}
	plug := New()
	plug.DegradeSkipJitter = true
	entered, release := make(chan struct{}, 6), make(chan struct{}, 6)
	attachFakeCodexCLI(plug, "0.172.0", func(context.Context, appserver.LaunchConfig) (appserver.Session, error) {
		return &fakeAppServerSession{
			runTurnFn: func(ctx context.Context, _ appserver.TurnRequest) (appserver.TurnResult, error) {
				entered <- struct{}{}
				select {
				case <-release:
					return appserver.TurnResult{Reply: "ok"}, nil
				case <-ctx.Done():
					return appserver.TurnResult{}, ctx.Err()
				}
			},
		}, nil
	})
	rt, err := runtime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	defer close(release)

	ctx := t.Context()
	in := DegradeStartInput{BenchmarkID: "milk", Prompt: "测试并发", Model: "gpt-6.3-astra"}
	for i := range 6 {
		email, workspace := fmt.Sprintf("test%d@example.com", i), fmt.Sprintf("ws-%d", i)
		token := makeTestCodexJWT(email, workspace, "team")
		acc, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
			Platform: PlatformID, Identity: email, DisplayName: workspace,
			Payload:           hostenv.MustMarshalJSON(Payload{AuthMode: "oauth", AccountID: workspace, PlanType: "team"}),
			CredentialsSealed: hostenv.SealJSONMap(plug.svc.Host, map[string]any{"accessToken": token, "idToken": token}),
		})
		if err != nil {
			t.Fatal(err)
		}
		in.AccountIDs = append(in.AccountIDs, acc.ID)
	}
	for _, n := range []int{4, 6} {
		in.Concurrency = n
		if _, err := plug.StartDegradeCheck(ctx, in); err == nil {
			t.Fatalf("应拒绝未提供的并发档位 %d", n)
		}
	}
	in.Concurrency = 5
	if _, err := plug.StartDegradeCheck(ctx, in); err != nil {
		t.Fatal(err)
	}

	// 先阻塞五次模拟调用，再释放一个名额，验证排队的账号补位。账号启动顺序不固定。
	for i := 1; i <= 6; i++ {
		select {
		case <-entered:
		case <-time.After(5 * time.Second):
			t.Fatalf("等待第 %d 个账号开始检测超时", i)
		}
		if i == 5 {
			counts := make(map[string]int)
			for _, item := range plug.ActiveDegradeBatch().Items {
				counts[item.Status]++
			}
			if counts[DegradeItemRunning] != 5 || counts[DegradeItemQueued] != 1 {
				t.Fatalf("预期五个运行、一个排队，实际为 %v", counts)
			}
			release <- struct{}{}
		}
	}
	for range 5 {
		release <- struct{}{}
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		batch := plug.ActiveDegradeBatch()
		if batch.Status == DegradeStatusCompleted {
			for _, item := range batch.Items {
				if item.Status != DegradeItemCompleted {
					t.Fatalf("账号检测未成功：%s %s", item.Status, item.Error)
				}
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("等待检测结束超时")
}

func TestDegradeCheckAppServerSandboxStreamingAndHTMLArtifact(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}

	var capturedCfg appserver.LaunchConfig
	var capturedTurnReq appserver.TurnRequest

	plug := New()
	plug.DegradeSkipJitter = true
	attachFakeCodexCLI(plug, "0.172.0", func(_ context.Context, cfg appserver.LaunchConfig) (appserver.Session, error) {
		capturedCfg = cfg
		return &fakeAppServerSession{
			runTurnFn: func(_ context.Context, req appserver.TurnRequest) (appserver.TurnResult, error) {
				capturedTurnReq = req
				if req.OnProgress != nil {
					req.OnProgress(appserver.TurnProgress{Stage: "thinking"})
					req.OnProgress(appserver.TurnProgress{Stage: "streaming", Delta: "<html>", AccumulatedChars: 6, Preview: "<html>"})
				}
				// 模拟官方 CLI 轮换了 auth.json 中的 refresh_token
				rotJWT := makeTestCodexJWT("sandbox@example.com", "ws-deg-1", "team")
				rotAuth := fmt.Sprintf(`{"last_refresh":%q,"tokens":{"access_token":%q,"refresh_token":"rt-rotated","id_token":%q,"account_id":"ws-deg-1"}}`,
					time.Now().Add(time.Minute).UTC().Format(time.RFC3339), rotJWT, rotJWT)
				_ = persistence.AtomicWriteFile(filepath.Join(cfg.CodexHome, "auth.json"), []byte(rotAuth), 0o600)
				return appserver.TurnResult{
					Reply:         "```html\n<!doctype html><html><body><svg><circle r=\"5\"/></svg></body></html>\n```",
					ResponseModel: "gpt-6.3-astra",
					ReroutedFrom:  "gpt-6.2-sol",
					Usage:         &appserver.TokenUsage{InputTokens: 120, CachedInputTokens: 20, OutputTokens: 340, TotalTokens: 460},
				}, nil
			},
		}, nil
	})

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
		Model:           "gpt-6.2-sol",
		ReasoningEffort: "medium",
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
	if item.Status != DegradeItemCompleted || !item.HasHTML || item.ResponseModel != "gpt-6.3-astra" || item.ReroutedFrom != "gpt-6.2-sol" {
		t.Fatalf("unexpected item: %+v", item)
	}
	if item.Usage == nil || item.Usage.InputTokens != 120 || item.Usage.OutputTokens != 340 || item.Usage.TotalTokens != 460 {
		t.Fatalf("unexpected usage: %+v", item.Usage)
	}
	if capturedTurnReq.Prompt != "draw pelican svg" || !strings.Contains(capturedTurnReq.DeveloperInstructions, "Do not use external tools") {
		t.Fatalf("unexpected turn request: %+v", capturedTurnReq)
	}
	if capturedTurnReq.Model != "gpt-6.2-sol" || capturedTurnReq.Effort != "medium" {
		t.Fatalf("手动选择未生效：%s / %s", capturedTurnReq.Model, capturedTurnReq.Effort)
	}
	if capturedTurnReq.IdleTimeout != 120*time.Second {
		t.Fatalf("expected medium effort idle timeout 120s, got %v", capturedTurnReq.IdleTimeout)
	}
	if !strings.Contains(capturedCfg.CodexHome, "codex_cli_homes") {
		t.Fatalf("expected unified isolated CODEX_HOME, got %q", capturedCfg.CodexHome)
	}
	if !slices.Contains(capturedCfg.RemoveEnv, "OPENAI_API_KEY") {
		t.Fatalf("expected OPENAI_API_KEY stripped, got %v", capturedCfg.RemoveEnv)
	}

	art, err := plug.GetDegradeArtifact(batch.ID, item.ID)
	if err != nil || !strings.Contains(art.HTML, "<!doctype html>") {
		t.Fatalf("expected extracted html, got err=%v art=%+v", err, art)
	}

	updatedAcc, ok, _ := rt.Repo.GetAccount(ctx, PlatformID, acc.ID)
	if !ok {
		t.Fatalf("account disappeared")
	}
	if gotCreds := plug.openCredentials(updatedAcc); gotCreds.RefreshToken != "rt-rotated" {
		t.Fatalf("expected rotated refresh token reconciled, got %q", gotCreds.RefreshToken)
	}
}

func TestDegradeModelTraceSingleSessionReuseAndRetryAndRefresh(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}

	var sessionsOpened atomic.Int32
	var turnsRun atomic.Int32
	var rateLimitsRead atomic.Int32
	plug := New()
	plug.DegradeSkipJitter = true
	attachFakeCodexCLI(plug, "0.172.0", func(_ context.Context, _ appserver.LaunchConfig) (appserver.Session, error) {
		n := sessionsOpened.Add(1)
		return &fakeAppServerSession{
			runTurnFn: func(_ context.Context, req appserver.TurnRequest) (appserver.TurnResult, error) {
				if req.Model != "gpt-6.3-astra" || req.Effort != "high" {
					t.Errorf("默认检测请求参数错误：%s / %s", req.Model, req.Effort)
				}
				if n == 1 {
					return appserver.TurnResult{}, errors.New("Bearer secret-access-tok-xyz999 failed")
				}
				turnsRun.Add(1)
				return appserver.TurnResult{
					Reply:         "12, 45, 78, 123, 211",
					ResponseModel: "gpt-6.3-astra",
					Usage:         &appserver.TokenUsage{InputTokens: 10, OutputTokens: 20, TotalTokens: 30},
				}, nil
			},
			readLimitsFn: func(_ context.Context) (appserver.RateLimitsResult, error) {
				rateLimitsRead.Add(1)
				return appserver.RateLimitsResult{
					AccountID: "ws-mt-1", PlanType: "plus",
					Primary: &appserver.RateLimitWindow{UsedPercent: 12, WindowDurationMins: 300, ResetsAtSec: time.Now().Add(4 * time.Hour).Unix()},
				}, nil
			},
		}, nil
	})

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

	// 单条目重测：ModelTrace 3 轮 + 测后查额度必须复用 1 个 app-server 进程
	if _, err := plug.RetryDegradeItem(ctx, batch.ID, firstDone.Items[0].ID); err != nil {
		t.Fatalf("RetryDegradeItem: %v", err)
	}
	retried := waitDone()
	if retried.Status != DegradeStatusCompleted || retried.Items[0].Status != DegradeItemCompleted {
		t.Fatalf("expected completed after retry, got %+v", retried)
	}
	if sessionsOpened.Load() != 2 || turnsRun.Load() != 3 || rateLimitsRead.Load() != 1 {
		t.Fatalf("expected 1 reused session for 3 turns + 1 rateLimits read on retry, got sessions=%d turns=%d rl=%d",
			sessionsOpened.Load(), turnsRun.Load(), rateLimitsRead.Load())
	}
	if retried.Items[0].Usage == nil || retried.Items[0].Usage.TotalTokens != 90 {
		t.Fatalf("expected 3 rounds aggregated usage (3*30=90), got %+v", retried.Items[0].Usage)
	}
	if retried.Items[0].Quota == nil || retried.Items[0].Quota.ConsumedPercent == nil || *retried.Items[0].Quota.ConsumedPercent != 2 {
		t.Fatalf("expected 2%% consumed (90%% -> 88%%), got %+v", retried.Items[0].Quota)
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
		Status: DegradeStatusCompleted, BenchmarkID: "milk", Model: "gpt-6.3-astra",
		Items: []DegradeItem{{ID: degrade.NewUUIDv4(), AccountID: "a1", Status: DegradeItemCompleted}},
	})
	_ = store.SaveBatch(&DegradeBatch{
		ID: freshID, Revision: 1, CreatedAt: nowTs, FinishedAt: nowTs,
		Status: DegradeStatusCompleted, BenchmarkID: "milk", Model: "gpt-6.3-astra",
		Items: []DegradeItem{{ID: degrade.NewUUIDv4(), AccountID: "a2", Status: DegradeItemCompleted}},
	})
	_ = store.SaveBatch(&DegradeBatch{
		ID: staleID, Revision: 1, CreatedAt: nowTs - 1000,
		Status: DegradeStatusRunning, BenchmarkID: "milk", Model: "gpt-6.3-astra",
		Items: []DegradeItem{{ID: degrade.NewUUIDv4(), AccountID: "a3", Status: DegradeItemRunning}},
	})

	reopened := degrade.NewStore(dir)
	recovered, err := reopened.GetBatch(staleID)
	if err != nil {
		t.Fatalf("GetBatch recovered: %v", err)
	}
	if recovered.Status != DegradeStatusInterrupted || recovered.Items[0].Status != DegradeItemInterrupted {
		t.Fatalf("expected interrupted after recovery, got %+v", recovered)
	}

	if _, err := reopened.GetBatch("../escape"); err == nil {
		t.Fatalf("expected traversal error")
	}
	if _, err := reopened.GetArtifact(freshID, "../evil"); err == nil {
		t.Fatalf("expected artifact traversal error")
	}

	deleted, err := reopened.CleanupExpired(time.Now())
	if err != nil || deleted != 1 {
		t.Fatalf("expected 1 expired deleted, got deleted=%d err=%v", deleted, err)
	}
	hist, err := reopened.History(0, 20)
	if err != nil || hist.Total != 2 {
		t.Fatalf("expected 2 remaining in history, got %+v err=%v", hist, err)
	}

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

func TestDegradeCheckIdleTimeoutAndSecretRedaction(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}

	var mode atomic.Int32
	plug := New()
	plug.DegradeSkipJitter = true
	attachFakeCodexCLI(plug, "0.172.0", func(_ context.Context, _ appserver.LaunchConfig) (appserver.Session, error) {
		return &fakeAppServerSession{
			runTurnFn: func(_ context.Context, _ appserver.TurnRequest) (appserver.TurnResult, error) {
				if mode.Add(1) == 1 {
					return appserver.TurnResult{}, &appserver.RPCError{
						Message: "Reconnecting... 3/5 (Bearer tok-secret-abc123456)",
					}
				}
				return appserver.TurnResult{}, &appserver.RPCError{
					IsIdleTimeout: true,
					Message:       "Codex app-server 响应空闲超时（120s 无新事件）",
				}
			},
		}, nil
	})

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
	if !strings.Contains(err1, "Reconnecting... 3/5") {
		t.Fatalf("expected structured error preserved, got %q", err1)
	}
	if strings.Contains(err1, "tok-secret-abc123456") {
		t.Fatalf("secret leaked in error diagnostic: %q", err1)
	}

	if _, err := plug.RetryDegradeItem(ctx, batch.ID, res1.Items[0].ID); err != nil {
		t.Fatalf("RetryDegradeItem: %v", err)
	}
	res2 := waitDone()
	if !strings.Contains(res2.Items[0].Error, "空闲超时") {
		t.Fatalf("expected idle timeout message, got %q", res2.Items[0].Error)
	}
}

func TestDegradeCheckMaxEffortUsesExtendedIdleTimeout(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}

	var singleIdle, traceIdle time.Duration
	plug := New()
	plug.DegradeSkipJitter = true
	attachFakeCodexCLI(plug, "0.172.0", func(_ context.Context, _ appserver.LaunchConfig) (appserver.Session, error) {
		return &fakeAppServerSession{
			runTurnFn: func(_ context.Context, req appserver.TurnRequest) (appserver.TurnResult, error) {
				if strings.Contains(req.Prompt, "draw pelican") {
					singleIdle = req.IdleTimeout
				} else {
					traceIdle = req.IdleTimeout
				}
				return appserver.TurnResult{Reply: "1, 2, 3", ResponseModel: req.Model}, nil
			},
		}, nil
	})

	rt, err := runtime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	defer rt.Close()

	ctx := context.Background()
	jwtTok := makeTestCodexJWT("max@example.com", "ws-max-1", "team")
	acc, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		Platform: PlatformID, Identity: "max@example.com", DisplayName: "Max WS",
		Payload:           hostenv.MustMarshalJSON(Payload{AuthMode: "oauth", AccountID: "ws-max-1", PlanType: "team"}),
		CredentialsSealed: hostenv.SealJSONMap(plug.svc.Host, map[string]any{"accessToken": jwtTok, "idToken": jwtTok}),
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

	b1, err := plug.StartDegradeCheck(ctx, DegradeStartInput{
		AccountIDs: []string{acc.ID}, BenchmarkID: "animation", Prompt: "draw pelican",
		Model: "gpt-6.2-sol", ReasoningEffort: "max", Concurrency: 1,
	})
	if err != nil {
		t.Fatalf("StartDegradeCheck single max: %v", err)
	}
	waitDone()
	if singleIdle != 300*time.Second {
		t.Fatalf("expected max single-prompt idle timeout 300s, got %v", singleIdle)
	}
	_ = plug.DismissDegradeBatch(b1.ID)

	if _, err := plug.StartDegradeCheck(ctx, DegradeStartInput{
		AccountIDs: []string{acc.ID}, BenchmarkID: "modeltrace",
		Model: "gpt-6.2-sol", ReasoningEffort: "max", Concurrency: 1,
	}); err != nil {
		t.Fatalf("StartDegradeCheck modeltrace max: %v", err)
	}
	waitDone()
	if traceIdle != 300*time.Second {
		t.Fatalf("expected max modeltrace idle timeout 300s, got %v", traceIdle)
	}
}
