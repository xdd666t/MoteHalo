package codex

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/runtime"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/persistence"
	"motehalo/backend/internal/core/process"
	"motehalo/backend/internal/feature/codex/appserver"
	"motehalo/backend/internal/feature/codex/proto"
)

func TestCodexLiveProjectionSmartRefreshPlanFilterAndWindowBudgets(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}
	plug := New()
	rt, err := runtime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	defer rt.Close()
	ctx := context.Background()

	// 1. RefreshPlanFilter + 跳过 API Key / DeviceRestricted / TokenRevoked
	_ = rt.Repo.SavePlatformSettings(ctx, PlatformID, hostenv.MustMarshalJSON(Settings{
		RefreshPlanFilter: []string{"PRO", "PLUS"},
		SmartRefresh: CodexSmartRefreshSettings{
			Enabled: true, Drop5hPct: 10, DropWeeklyPct: 5, MinCooldownSeconds: 90, MaxHourlyRefreshes: 10,
		},
	}))
	if plug.ShouldAutoRefreshAccount(ctx, spi.StoredAccount{ID: "k1", Payload: hostenv.MustMarshalJSON(Payload{AuthMode: "apikey"})}, false) {
		t.Fatalf("expected apikey skipped")
	}
	if plug.ShouldAutoRefreshAccount(ctx, spi.StoredAccount{ID: "f1", Payload: hostenv.MustMarshalJSON(Payload{AuthMode: "oauth", PlanType: "free"})}, false) {
		t.Fatalf("expected free skipped when RefreshPlanFilter=[PRO,PLUS]")
	}
	if !plug.ShouldAutoRefreshAccount(ctx, spi.StoredAccount{ID: "p1", Payload: hostenv.MustMarshalJSON(Payload{AuthMode: "oauth", PlanType: "plus"})}, false) {
		t.Fatalf("expected plus allowed when RefreshPlanFilter=[PRO,PLUS]")
	}

	// 2. 5h/7d 独立统计，周额只用远端快照之前的 $120 / 10%（贴近周期起点的 6 笔干净请求），不混入之后的 $12。
	nowMs := time.Now().UnixMilli()
	c5h, cOld := 12.0, 20.0
	wkReset := nowMs + 5*24*3600*1000
	wkStart := wkReset - proto.SevenDaysMs
	proAcc := spi.StoredAccount{
		ID: "pro1", Platform: PlatformID, Identity: "pro@codex.dev",
		Payload: hostenv.MustMarshalJSON(Payload{AuthMode: "oauth", PlanType: "pro"}),
		Quota: hostenv.MustMarshalJSON(Quota{
			HourlyPresent: true, HourlyPercentage: 80, HourlyResetAt: nowMs + 3*3600*1000,
			WeeklyPresent: true, WeeklyPercentage: 90, WeeklyResetAt: wkReset,
			UpdatedAt: nowMs - 30*60*1000,
		}),
	}
	events := []spi.UsageEvent{
		{ID: "e5h", AccountEmail: "pro@codex.dev", TimestampMs: nowMs - 10*60*1000, Model: "gpt-5.3-codex", InputTokens: 5000, OutputTokens: 1000, CostUsd: &c5h, Status: "success"},
	}
	for i := range 6 {
		events = append(events, spi.UsageEvent{
			ID: fmt.Sprintf("e7d-%d", i), AccountEmail: "pro@codex.dev",
			TimestampMs: wkStart + int64(i+1)*60_000, Model: "gpt-5.3-codex",
			InputTokens: 9000, OutputTokens: 2000, CostUsd: &cOld, Status: "success",
		})
	}
	sum := plug.BuildAccountUsageSummary(ctx, proAcc, events, plug.PricingRates(), "standard", nowMs)
	if sum.PredictionSource != "calibrated" || sum.PredictedWeeklyUsd < 1100 || sum.PredictedWeeklyUsd > 1300 || sum.ObservedCostUsd != 132 {
		t.Fatalf("expected calibrated weekly budget ~$1200 (not mixing post-anchor $12) and spend $132, got %.2f (%s) and %.2f", sum.PredictedWeeklyUsd, sum.PredictionSource, sum.ObservedCostUsd)
	}
	if len(sum.Buckets) < 2 {
		t.Fatalf("expected 5h and 7d bucket estimates, got %+v", sum.Buckets)
	}
	var est5h, est7d *spi.BucketEstimate
	for i := range sum.Buckets {
		if sum.Buckets[i].BucketKey == "5h" {
			est5h = &sum.Buckets[i]
		} else if sum.Buckets[i].BucketKey == "7d" {
			est7d = &sum.Buckets[i]
		}
	}
	if est5h == nil || est7d == nil || est5h.ObservedCostUsd >= est7d.ObservedCostUsd {
		t.Fatalf("expected independent 5h ($12) < 7d ($42) observed cost, got 5h=%+v 7d=%+v", est5h, est7d)
	}

	// 3. ProjectLiveQuota 幂等 + ClearLiveQuota + EvaluateSmartRefresh 触发与冷却
	savedAcc, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		Platform: PlatformID, Identity: "plus@codex.dev",
		Payload: hostenv.MustMarshalJSON(Payload{AuthMode: "oauth", PlanType: "plus"}),
		Quota: hostenv.MustMarshalJSON(Quota{
			HourlyPresent: true, HourlyPercentage: 80, HourlyResetAt: nowMs + 3*3600*1000,
			WeeklyPresent: true, WeeklyPercentage: 90, WeeklyResetAt: nowMs + 5*24*3600*1000,
			UpdatedAt: nowMs - 30*60*1000,
		}),
		SetActive: true,
	})
	if err != nil {
		t.Fatalf("upsert plus: %v", err)
	}
	// 写入真实 rollout JSONL + 时间线归因，模拟 PLUS 账号 5h 约 $4.8 消费（20% 跌幅，超 10% 阈值）
	rt.Usage.Timeline.Record(PlatformID, "plus@codex.dev", nowMs-30*60*1000, 1)
	sessDir := filepath.Join(dir, ".codex", "sessions")
	_ = os.MkdirAll(sessDir, 0o700)
	ts1 := time.UnixMilli(nowMs - 120_000).UTC().Format(time.RFC3339)
	ts2 := time.UnixMilli(nowMs - 60_000).UTC().Format(time.RFC3339)
	// output_tokens=400_000 @ $12/M = $4.80 (PLUS 5h prior $24 -> 20% drop)
	rollout := `{"type":"session_meta","timestamp":"` + ts1 + `","payload":{"id":"s-live","model":"gpt-5.3-codex"}}` + "\n" +
		`{"type":"event_msg","timestamp":"` + ts2 + `","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":10000,"cached_input_tokens":0,"output_tokens":400000}}}}` + "\n"
	if err := os.WriteFile(filepath.Join(sessDir, "rollout-live.jsonl"), []byte(rollout), 0o600); err != nil {
		t.Fatalf("write rollout: %v", err)
	}

	q1Bytes, changed1 := plug.ProjectLiveQuota(ctx, savedAcc, nowMs)
	if !changed1 {
		t.Fatalf("first codex ProjectLiveQuota expected changed=true")
	}
	var q1 Quota
	_ = json.Unmarshal(q1Bytes, &q1)
	if q1.HourlyPercentage >= 80 || q1.HourlyRemotePercentage == nil || *q1.HourlyRemotePercentage != 80 {
		t.Fatalf("expected codex 5h projected < 80 with HourlyRemotePercentage=80, got %+v", q1)
	}
	savedAcc.Quota = q1Bytes
	q2Bytes, changed2 := plug.ProjectLiveQuota(ctx, savedAcc, nowMs+1000)
	if changed2 {
		var q2 Quota
		_ = json.Unmarshal(q2Bytes, &q2)
		if q2.HourlyPercentage != q1.HourlyPercentage {
			t.Fatalf("codex double-subtraction bug: first=%d second=%d", q1.HourlyPercentage, q2.HourlyPercentage)
		}
	}

	// EvaluateSmartRefresh 应触发并在 90s 冷却内拦截二次触发
	if ok, _ := plug.EvaluateSmartRefresh(ctx, savedAcc, nowMs); !ok {
		t.Fatalf("expected Codex EvaluateSmartRefresh trigger at ~20%% drop (threshold 10%%)")
	}
	if ok, _ := plug.EvaluateSmartRefresh(ctx, savedAcc, nowMs+30*1000); ok {
		t.Fatalf("expected Codex EvaluateSmartRefresh blocked within 90s cooldown")
	}

	// ClearLiveQuota 还原 80%
	clrBytes, clrOk := plug.ClearLiveQuota(ctx, savedAcc)
	if !clrOk {
		t.Fatalf("expected ClearLiveQuota=true")
	}
	var qClr Quota
	_ = json.Unmarshal(clrBytes, &qClr)
	if qClr.HourlyPercentage != 80 || qClr.HourlyLive != nil {
		t.Fatalf("expected restored HourlyPercentage=80, got %+v", qClr)
	}
}

func TestCodexLive5hProjectionDoesNotInflateBudgetWithPostAnchorSpend(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}
	plug := New()
	rt, err := runtime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	defer rt.Close()
	ctx := context.Background()

	nowMs := time.Now().UnixMilli()
	anchorAt := nowMs - 15*60*1000
	acc, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		Platform: PlatformID, Identity: "plus5h@codex.dev",
		Payload: hostenv.MustMarshalJSON(Payload{AuthMode: "oauth", PlanType: "plus"}),
		Quota: hostenv.MustMarshalJSON(Quota{
			HourlyPresent: true, HourlyPercentage: 95, HourlyResetAt: nowMs + 4*3600*1000,
			WeeklyPresent: true, WeeklyPercentage: 98, WeeklyResetAt: nowMs + 6*24*3600*1000,
			UpdatedAt: anchorAt,
		}),
		SetActive: true,
	})
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}
	rt.Usage.Timeline.Record(PlatformID, "plus5h@codex.dev", anchorAt-60*60*1000, 1)

	sessDir := filepath.Join(dir, ".codex", "sessions")
	_ = os.MkdirAll(sessDir, 0o700)
	// gpt-5.3-codex output = $12/M:
	// 锚点前 4 条累计 100k output = $1.20（与 5% 远端消耗精确对齐 $24 5h 预算）；
	// 锚点后 4 条新增 400k output = $4.80（真实应扣 20%，严禁混入锚点前估算把 $24 拉爆到 $60+）。
	var lines string
	lines += fmt.Sprintf(`{"type":"session_meta","timestamp":"%s","payload":{"id":"s-align","model":"gpt-5.3-codex"}}`+"\n",
		time.UnixMilli(anchorAt-10*60*1000).UTC().Format(time.RFC3339))
	cumOut := 0
	for i := 0; i < 4; i++ {
		cumOut += 25_000
		lines += fmt.Sprintf(`{"type":"event_msg","timestamp":"%s","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":0,"cached_input_tokens":0,"output_tokens":%d}}}}`+"\n",
			time.UnixMilli(anchorAt-int64(4-i)*60_000).UTC().Format(time.RFC3339), cumOut)
	}
	for i := 0; i < 4; i++ {
		cumOut += 100_000
		lines += fmt.Sprintf(`{"type":"event_msg","timestamp":"%s","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":0,"cached_input_tokens":0,"output_tokens":%d}}}}`+"\n",
			time.UnixMilli(anchorAt+int64(i+1)*60_000).UTC().Format(time.RFC3339), cumOut)
	}
	if err := os.WriteFile(filepath.Join(sessDir, "rollout-align.jsonl"), []byte(lines), 0o600); err != nil {
		t.Fatalf("write rollout: %v", err)
	}

	qBytes, changed := plug.ProjectLiveQuota(ctx, acc, nowMs)
	if !changed {
		t.Fatalf("expected codex ProjectLiveQuota changed=true")
	}
	var qOut Quota
	_ = json.Unmarshal(qBytes, &qOut)
	if qOut.HourlyLive == nil {
		t.Fatalf("expected non-nil HourlyLive")
	}
	if qOut.HourlyLive.BudgetUsd < 22 || qOut.HourlyLive.BudgetUsd > 26 {
		t.Fatalf("post-anchor spend inflated codex 5h budget! expected ~$24, got $%.2f (live=%+v)", qOut.HourlyLive.BudgetUsd, qOut.HourlyLive)
	}
	if qOut.HourlyLive.EstimatedDropPct < 18.5 || qOut.HourlyLive.EstimatedDropPct > 21.5 {
		t.Fatalf("expected ~20%% drop for $4.80/$24, got %.2f%% (live=%+v)", qOut.HourlyLive.EstimatedDropPct, qOut.HourlyLive)
	}
	if qOut.HourlyPercentage != 75 {
		t.Fatalf("expected projected 5h percentage 75%% (95%% - 20%%), got %d%%", qOut.HourlyPercentage)
	}
}

func TestCodexSubscriptionResolutionAndJWTExtraction(t *testing.T) {
	claims := map[string]any{
		"email": "team@example.com",
		"exp":   time.Now().Add(2 * time.Hour).Unix(),
		"https://api.openai.com/auth": map[string]any{
			"chatgpt_account_id":                "ws-team-1",
			"chatgpt_plan_type":                 "team",
			"chatgpt_subscription_active_until": "2027-01-02T04:29:00Z",
		},
	}
	rawClaims, _ := json.Marshal(claims)
	jwtTok := "eyJhbGciOiJub25lIn0." + base64.RawURLEncoding.EncodeToString(rawClaims) + ".sig"
	ident := ExtractIdentity(jwtTok, "")
	if ident.SubscriptionActiveUntil != "2027-01-02T04:29:00Z" || ident.AccountID != "ws-team-1" {
		t.Fatalf("unexpected extracted identity: %+v", ident)
	}

	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}

	subMode := "paid"
	plug := New()
	attachFakeCodexCLI(plug, "0.172.0", func(_ context.Context, _ appserver.LaunchConfig) (appserver.Session, error) {
		return &fakeAppServerSession{
			readAccFn: func(_ context.Context, _ bool) (appserver.AccountReadResult, error) {
				if subMode == "free" {
					return appserver.AccountReadResult{AccountType: "chatgpt", PlanType: "free", WorkspaceName: "个人"}, nil
				}
				return appserver.AccountReadResult{AccountType: "chatgpt", PlanType: "team", WorkspaceName: "工作空间"}, nil
			},
			readLimitsFn: func(_ context.Context) (appserver.RateLimitsResult, error) {
				if subMode == "free" {
					return appserver.RateLimitsResult{
						AccountID: "ws-team-1", PlanType: "free",
						Primary: &appserver.RateLimitWindow{UsedPercent: 0, WindowDurationMins: 300},
					}, nil
				}
				return appserver.RateLimitsResult{
					AccountID: "ws-team-1", PlanType: "team",
					Primary:   &appserver.RateLimitWindow{UsedPercent: 11, WindowDurationMins: 300},
					Secondary: &appserver.RateLimitWindow{UsedPercent: 29, WindowDurationMins: 10080},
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
	acc, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		Platform: PlatformID, Identity: "team@example.com",
		Payload:           hostenv.MustMarshalJSON(Payload{AuthMode: "oauth", AccountID: "ws-team-1", PlanType: "team"}),
		CredentialsSealed: hostenv.SealJSONMap(plug.svc.Host, map[string]any{"accessToken": jwtTok, "idToken": jwtTok}),
	})
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}

	mut, err := plug.RefreshAccount(ctx, acc, true)
	if err != nil {
		t.Fatalf("RefreshAccount paid: %v", err)
	}
	var plOut Payload
	_ = json.Unmarshal(mut.Payload, &plOut)
	if plOut.SubscriptionActiveUntil != "2027-01-02T04:29:00Z" || plOut.AccountName != "工作空间" {
		t.Fatalf("expected JWT subscription expiry and app-server workspaceName, got %+v", plOut)
	}

	// 降级为确认 Free 且 JWT 无订阅到期时应清除旧到期时间
	subMode = "free"
	freeJWT := makeTestCodexJWT("team@example.com", "ws-team-1", "free")
	acc.Payload = mut.Payload
	acc.CredentialsSealed = hostenv.SealJSONMap(plug.svc.Host, map[string]any{"accessToken": freeJWT, "idToken": freeJWT})
	mutFree, err := plug.RefreshAccount(ctx, acc, true)
	if err != nil {
		t.Fatalf("RefreshAccount free: %v", err)
	}
	var plFree Payload
	_ = json.Unmarshal(mutFree.Payload, &plFree)
	if plFree.SubscriptionActiveUntil != "" {
		t.Fatalf("expected stale SubscriptionActiveUntil cleared on confirmed free downgrade, got %q", plFree.SubscriptionActiveUntil)
	}
}

func TestCodexProjectAccountEmailFirstAndWorkspaceSubtitle(t *testing.T) {
	plug := New()
	proj := plug.ProjectAccount(spi.StoredAccount{
		ID:          "acc_team_1",
		Platform:    PlatformID,
		Identity:    "alice@example.com",
		DisplayName: "dsa的工作空间",
		Payload:     hostenv.MustMarshalJSON(Payload{AuthMode: "oauth", PlanType: "team", AccountName: "dsa的工作空间"}),
	}, time.Now().UnixMilli())
	if proj.Title != "alice@example.com" {
		t.Fatalf("expected email as Title, got %q", proj.Title)
	}
	if proj.Subtitle != "dsa的工作空间" {
		t.Fatalf("expected workspace name as Subtitle, got %q", proj.Subtitle)
	}
}

func TestCodexWakeupAccountsOfficialAppServerSingleTrack(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}

	jwtPayload := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`{"email":"cli@example.com","exp":%d,"https://api.openai.com/auth":{"chatgpt_account_id":"ws-cli-1","chatgpt_plan_type":"pro"}}`, time.Now().Add(2*time.Hour).Unix())))
	jwtTok := "eyJhbGciOiJub25lIn0." + jwtPayload + ".sig"

	var capturedCodexHome string
	var gotModel, gotEffort, gotPrompt string
	rateLimitsReads := 0
	plug := New()
	plug.WakeupSkipJitter = true
	attachFakeCodexCLI(plug, "0.172.0", func(_ context.Context, cfg appserver.LaunchConfig) (appserver.Session, error) {
		capturedCodexHome = cfg.CodexHome
		return &fakeAppServerSession{
			runTurnFn: func(_ context.Context, req appserver.TurnRequest) (appserver.TurnResult, error) {
				gotModel, gotEffort, gotPrompt = req.Model, req.Effort, req.Prompt
				return appserver.TurnResult{Reply: "CLI pong!", ResponseModel: req.Model}, nil
			},
			readLimitsFn: func(_ context.Context) (appserver.RateLimitsResult, error) {
				rateLimitsReads++
				return appserver.RateLimitsResult{
					AccountID: "ws-cli-1", PlanType: "pro",
					Primary:   &appserver.RateLimitWindow{UsedPercent: 2, WindowDurationMins: 300, ResetsAtSec: time.Now().Add(5 * time.Hour).Unix()},
					Secondary: &appserver.RateLimitWindow{UsedPercent: 4, WindowDurationMins: 10080},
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
	status := plug.AppServer.DetectCLI(ctx)
	if !status.Available || !status.Compatible || status.Version != "0.172.0" {
		t.Fatalf("expected compatible Codex CLI detected, got %+v", status)
	}

	acc, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		Platform: PlatformID, Identity: "cli@example.com", DisplayName: "CLI Space",
		Payload:           hostenv.MustMarshalJSON(Payload{AuthMode: "oauth", AccountID: "ws-cli-1", AccountName: "CLI Space", PlanType: "pro"}),
		CredentialsSealed: hostenv.SealJSONMap(plug.svc.Host, map[string]any{"accessToken": jwtTok, "idToken": jwtTok, "refreshToken": "rt-cli"}),
	})
	if err != nil {
		t.Fatalf("upsert cli acc: %v", err)
	}
	apiKeyAcc, err := plug.UpsertAPIKey(ctx, APIKeyInput{Name: "Key Only", APIKey: "sk-test-wakeup-key"})
	if err != nil {
		t.Fatalf("upsert apikey: %v", err)
	}

	res, err := plug.WakeupAccounts(ctx, WakeupAccountsInput{
		AccountIDs:      []string{acc.ID, apiKeyAcc.ID},
		Model:           "gpt-6.3-astra",
		ReasoningEffort: "low",
		Prompt:          "hi",
	})
	if err != nil {
		t.Fatalf("WakeupAccounts CLI: %v", err)
	}
	if res.Engine != WakeupEngineCLI || res.Total != 2 || res.SuccessCount != 1 || res.FailureCount != 1 {
		t.Fatalf("unexpected batch counts: %+v", res)
	}
	if !res.Records[0].Success || res.Records[0].Reply != "CLI pong!" {
		t.Fatalf("unexpected CLI wakeup record: %+v", res.Records[0])
	}
	if res.Records[1].Success {
		t.Fatalf("expected apikey account to fail wakeup, got %+v", res.Records[1])
	}
	if gotModel != "gpt-6.3-astra" || gotEffort != "low" || gotPrompt != "hi" {
		t.Fatalf("unexpected wakeup turn params: model=%q effort=%q prompt=%q", gotModel, gotEffort, gotPrompt)
	}
	if capturedCodexHome == "" || !hostenv.FileExistsRegular(filepath.Join(capturedCodexHome, "auth.json")) {
		t.Fatalf("expected isolated CODEX_HOME auth.json written, got %q", capturedCodexHome)
	}
	if rateLimitsReads == 0 {
		t.Fatalf("expected same-session ReadRateLimits after wakeup")
	}
	if err := plug.WakeupAccount(ctx, acc, ""); err != nil {
		t.Fatalf("WakeupAccount SPI: %v", err)
	}

	// 验证动态模型列表拉取与本地缓存
	cat := plug.AppServer.GetModelCatalog(ctx, acc.ID, true)
	if cat.Source != "live" || len(cat.Models) == 0 || cat.DefaultModel == "" {
		t.Fatalf("expected live model catalog, got %+v", cat)
	}
	cat2 := plug.AppServer.GetModelCatalog(ctx, acc.ID, false)
	if cat2.Source != "cache" {
		t.Fatalf("expected cached model catalog, got %+v", cat2)
	}
}

func TestCodexCLIOneClickInstallWithSHA512AndProbe(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}

	// 构造真实 .tar.gz（含 codex.exe / codex）与对应 SHA-512 integrity
	binName := "package/vendor/x86_64-pc-windows-msvc/codex/codex.exe"
	if goruntime.GOOS != "windows" {
		binName = "package/vendor/codex/codex"
	}
	var archiveBuf bytes.Buffer
	gzw := gzip.NewWriter(&archiveBuf)
	tw := tar.NewWriter(gzw)
	fakeBin := []byte("FAKE_CODEX_CLI_BINARY_PAYLOAD")
	if err := tw.WriteHeader(&tar.Header{Name: binName, Mode: 0o755, Size: int64(len(fakeBin))}); err != nil {
		t.Fatalf("tar header: %v", err)
	}
	if _, err := tw.Write(fakeBin); err != nil {
		t.Fatalf("tar write: %v", err)
	}
	_ = tw.Close()
	_ = gzw.Close()
	archiveBytes := archiveBuf.Bytes()
	sum512 := sha512.Sum512(archiveBytes)
	integrity := "sha512-" + base64.StdEncoding.EncodeToString(sum512[:])

	suffix := appserver.NpmPlatformSuffix()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/@openai/codex/latest":
			_, _ = w.Write([]byte(`{"version":"0.174.0"}`))
		case "/@openai/codex/0.174.0-" + suffix:
			_, _ = fmt.Fprintf(w, `{"dist":{"tarball":"%s/tarball.tgz","integrity":"%s"}}`, srv.URL, integrity)
		case "/tarball.tgz":
			w.Header().Set("Content-Type", "application/gzip")
			_, _ = w.Write(archiveBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	plug := New()
	plug.AppServer.CodexNpmRegistryBaseURL = srv.URL
	plug.AppServer.CodexInstallAllowLoopback = true
	plug.AppServer.CommandRunner = func(_ context.Context, binary string, args []string, _ string, _, _ []string) (process.CaptureResult, error) {
		if len(args) == 1 && args[0] == "--version" && hostenv.FileExistsRegular(binary) {
			return process.CaptureResult{Stdout: []byte("codex-cli 0.174.0\n"), ExitCode: 0}, nil
		}
		if len(args) >= 2 && args[0] == "app-server" && strings.Contains(args[1], "help") {
			return process.CaptureResult{Stdout: []byte("Run Codex app-server --listen stdio://\n"), ExitCode: 0}, nil
		}
		return process.CaptureResult{ExitCode: 1}, fmt.Errorf("unexpected cli call: %s %v", binary, args)
	}

	rt, err := runtime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	defer rt.Close()

	ctx := context.Background()
	if st := plug.AppServer.GetCLIStatus(ctx); st.Available {
		t.Fatalf("expected CLI unavailable before install, got %+v", st)
	}

	if _, err := plug.AppServer.StartCLIInstall(); err != nil {
		t.Fatalf("StartCLIInstall: %v", err)
	}

	deadline := time.Now().Add(10 * time.Second)
	var final CodexCLIStatus
	for time.Now().Before(deadline) {
		final = plug.AppServer.GetCLIStatus(ctx)
		if !final.Installing && final.InstallPhase != "checking" && final.InstallPhase != "downloading" && final.InstallPhase != "verifying" && final.InstallPhase != "installing" {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if !final.Available || !final.Compatible || final.Version != "0.174.0" || final.Source != "motehalo_managed" {
		t.Fatalf("expected managed Codex CLI installed and compatible, got %+v", final)
	}
	if !hostenv.FileExistsRegular(final.BinaryPath) {
		t.Fatalf("expected installed binary on disk at %q", final.BinaryPath)
	}
	if probed := plug.AppServer.DetectCLI(ctx); !probed.Available || !probed.Compatible || probed.Version != "0.174.0" {
		t.Fatalf("expected DetectCLI to discover managed binary, got %+v", probed)
	}
}

func TestCodexRemainingPctValidationAndOfficialUsing401Error(t *testing.T) {
	// 1. Missing / NaN / negative used_percent must NOT fabricate HourlyPresent=true with 100%
	qBad := (&appserver.RateLimitsResult{
		Primary:    nil,
		Secondary:  &appserver.RateLimitWindow{UsedPercent: math.NaN()},
		CodeReview: &appserver.RateLimitWindow{UsedPercent: -5.0},
	}).ToQuota()
	if qBad.HourlyPresent || qBad.WeeklyPresent || qBad.CodeReviewPresent {
		t.Fatalf("expected invalid/missing used_percent to stay non-present, got %+v", qBad)
	}
	qGood := (&appserver.RateLimitsResult{
		Primary:   &appserver.RateLimitWindow{UsedPercent: 24.4},
		Secondary: &appserver.RateLimitWindow{UsedPercent: 115.0},
	}).ToQuota()
	if !qGood.HourlyPresent || qGood.HourlyPercentage != 76 || !qGood.WeeklyPresent || qGood.WeeklyPercentage != 0 {
		t.Fatalf("unexpected valid quota calculation: %+v", qGood)
	}
}

func TestCodexStartOAuthAlwaysUsesBrowserFlow(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}
	plug := New()
	plug.OAuthClientID = "app_test12345678901234567890"
	plug.AuthBaseURL = "https://auth.example.test"

	rt, err := runtime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	defer rt.Close()

	ctx := context.Background()
	view, err := plug.StartOAuth(ctx, spi.StartOAuthReq{Platform: PlatformID, Mode: "device"})
	if err != nil {
		t.Fatalf("StartOAuth: %v", err)
	}
	defer rt.OAuth.Cancel(view.LoginID)

	if view.Mode != "browser" {
		t.Fatalf("expected browser mode even when device mode requested, got %q", view.Mode)
	}
	if view.UserCode != "" {
		t.Fatalf("expected no device userCode, got %q", view.UserCode)
	}
	if !strings.HasPrefix(view.AuthURL, "https://auth.example.test/oauth/authorize?") {
		t.Fatalf("expected browser authorize URL, got %q", view.AuthURL)
	}
	if strings.Contains(view.CallbackHint, "设备码") {
		t.Fatalf("expected callback hint not to mention device code, got %q", view.CallbackHint)
	}
}

func makeTestCodexSubJWT(email, accountID, planType, subUntil string, exp time.Time) string {
	auth := map[string]any{
		"chatgpt_account_id": accountID,
		"chatgpt_plan_type":  planType,
	}
	if subUntil != "" {
		auth["chatgpt_subscription_active_until"] = subUntil
	}
	claims := map[string]any{
		"email":                       email,
		"exp":                         exp.Unix(),
		"https://api.openai.com/auth": auth,
	}
	raw, _ := json.Marshal(claims)
	return "eyJhbGciOiJub25lIn0." + base64.RawURLEncoding.EncodeToString(raw) + ".sig"
}

func TestCodexReadOnlySubscriptionLookupNoRTRotationAndLocalSync(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}

	expiredSub := time.Now().Add(-7 * 24 * time.Hour).UTC().Format(time.RFC3339)
	checkSub := time.Now().Add(20 * 24 * time.Hour).UTC().Format(time.RFC3339)
	renewedSub := time.Now().Add(28 * 24 * time.Hour).UTC().Format(time.RFC3339)
	oldJWT := makeTestCodexSubJWT("renewed@example.com", "ws-renew-1", "team", expiredSub, time.Now().Add(2*time.Hour))
	newJWT := makeTestCodexSubJWT("renewed@example.com", "ws-renew-1", "team", renewedSub, time.Now().Add(24*time.Hour))

	var checkHits, subHits int
	subStatus := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "accounts/check"):
			checkHits++
			if subStatus != http.StatusOK {
				w.WriteHeader(subStatus)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"accounts": map[string]any{
					"ws-renew-1": map[string]any{
						"account":     map[string]any{"account_id": "ws-renew-1", "plan_type": "team", "name": "TeamWS", "structure": "workspace"},
						"entitlement": map[string]any{"subscription_plan": "team", "expires_at": checkSub},
					},
				},
			})
		case strings.Contains(r.URL.Path, "subscriptions"):
			subHits++
			if subStatus != http.StatusOK {
				w.WriteHeader(subStatus)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"plan_type":    "team",
				"active_until": renewedSub,
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	var refreshFlags []bool
	plug := New()
	plug.CheckURL = srv.URL + "/backend-api/accounts/check/v4-2023-04-27"
	plug.SubscriptionsURL = srv.URL + "/backend-api/subscriptions"
	attachFakeCodexCLI(plug, "0.172.0", func(_ context.Context, _ appserver.LaunchConfig) (appserver.Session, error) {
		return &fakeAppServerSession{
			readAccFn: func(_ context.Context, refreshToken bool) (appserver.AccountReadResult, error) {
				refreshFlags = append(refreshFlags, refreshToken)
				return appserver.AccountReadResult{AccountType: "chatgpt", PlanType: "team", WorkspaceName: "TeamWS"}, nil
			},
			readLimitsFn: func(_ context.Context) (appserver.RateLimitsResult, error) {
				return appserver.RateLimitsResult{
					AccountID: "ws-renew-1", PlanType: "team",
					Primary:   &appserver.RateLimitWindow{UsedPercent: 12, WindowDurationMins: 300},
					Secondary: &appserver.RateLimitWindow{UsedPercent: 20, WindowDurationMins: 10080},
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
	acc, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		Platform: PlatformID, Identity: "renewed@example.com",
		Payload: hostenv.MustMarshalJSON(Payload{
			AuthMode: "oauth", AccountID: "ws-renew-1", PlanType: "team",
			SubscriptionActiveUntil: expiredSub,
		}),
		CredentialsSealed: hostenv.SealJSONMap(plug.svc.Host, map[string]any{
			"accessToken": oldJWT, "idToken": oldJWT, "refreshToken": "rt-initial-1",
		}),
	})
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}

	// 1. QuotaOnlyRefresh 不发订阅 HTTP 请求，且绝不轮换 refresh_token。
	if _, err := plug.RefreshAccount(spi.WithQuotaOnlyRefresh(ctx), acc, true); err != nil {
		t.Fatalf("quota-only refresh: %v", err)
	}
	if checkHits != 0 || subHits != 0 || len(refreshFlags) != 1 || refreshFlags[0] {
		t.Fatalf("expected zero sub HTTP and refreshToken=false on quota-only, got check=%d sub=%d flags=%v", checkHits, subHits, refreshFlags)
	}

	// 2. 付费账号订阅已到期时，只用现有 access_token 发只读 GET 拿到 /subscriptions 真实续费日，且 refreshToken=false。
	refreshFlags = nil
	mut, err := plug.RefreshAccount(ctx, acc, true)
	if err != nil {
		t.Fatalf("stale-sub manual refresh: %v", err)
	}
	if len(refreshFlags) != 1 || refreshFlags[0] {
		t.Fatalf("expected zero RT rotation (refreshToken=false), got %v", refreshFlags)
	}
	if checkHits != 1 || subHits != 1 {
		t.Fatalf("expected 1 check + 1 subscriptions call, got check=%d sub=%d", checkHits, subHits)
	}
	var plOut Payload
	_ = json.Unmarshal(mut.Payload, &plOut)
	if plOut.SubscriptionActiveUntil != renewedSub || plOut.LastAccountCheckAt <= 0 {
		t.Fatalf("expected renewed subscription %q from /subscriptions, got %+v", renewedSub, plOut)
	}
	updatedAcc, err := plug.svc.Store.ApplyAccountMutation(ctx, acc.ID, mut)
	if err != nil {
		t.Fatalf("apply mutation: %v", err)
	}

	// 3. 拿到未来到期日后，再次手动刷新（即使本地 JWT 仍携带旧日期）：
	//    不回退旧日期、0 次订阅 HTTP 请求、0 次 refresh_token 轮换。
	refreshFlags = nil
	mutAgain, err := plug.RefreshAccount(ctx, updatedAcc, true)
	if err != nil {
		t.Fatalf("active-sub manual refresh: %v", err)
	}
	var plAgain Payload
	_ = json.Unmarshal(mutAgain.Payload, &plAgain)
	if plAgain.SubscriptionActiveUntil != renewedSub {
		t.Fatalf("expected newer subscription %q not regressed by old JWT, got %q", renewedSub, plAgain.SubscriptionActiveUntil)
	}
	if checkHits != 1 || subHits != 1 || len(refreshFlags) != 1 || refreshFlags[0] {
		t.Fatalf("expected 0 extra sub HTTP and refreshToken=false for healthy sub, got check=%d sub=%d flags=%v", checkHits, subHits, refreshFlags)
	}

	// 4. 订阅接口失败（如 403/500）时静默降级不影响配额刷新，且后台刷新遵守 24h TTL。
	oldJWT2 := makeTestCodexSubJWT("fallback@example.com", "ws-renew-1", "team", expiredSub, time.Now().Add(2*time.Hour))
	newJWT2 := makeTestCodexSubJWT("fallback@example.com", "ws-renew-1", "team", renewedSub, time.Now().Add(24*time.Hour))
	acc2, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		Platform: PlatformID, Identity: "fallback@example.com",
		Payload: hostenv.MustMarshalJSON(Payload{
			AuthMode: "oauth", AccountID: "ws-renew-1", PlanType: "team",
			SubscriptionActiveUntil: expiredSub,
		}),
		CredentialsSealed: hostenv.SealJSONMap(plug.svc.Host, map[string]any{
			"accessToken": oldJWT2, "idToken": oldJWT2, "refreshToken": "rt-fb-1",
		}),
	})
	if err != nil {
		t.Fatalf("upsert acc2: %v", err)
	}
	subStatus = http.StatusForbidden
	checkHits, subHits = 0, 0
	mut2, err := plug.RefreshAccount(ctx, acc2, false)
	if err != nil {
		t.Fatalf("expected silent fallback when sub endpoint returns 403, got err=%v", err)
	}
	if checkHits != 1 || subHits != 1 {
		t.Fatalf("expected 1 read-only attempt before 403 fallback, got check=%d sub=%d", checkHits, subHits)
	}
	acc2Updated, err := plug.svc.Store.ApplyAccountMutation(ctx, acc2.ID, mut2)
	if err != nil {
		t.Fatalf("apply mut2: %v", err)
	}
	if _, err := plug.RefreshAccount(ctx, acc2Updated, false); err != nil {
		t.Fatalf("background TTL refresh: %v", err)
	}
	if checkHits != 1 || subHits != 1 {
		t.Fatalf("expected 24h TTL to suppress background retry, got check=%d sub=%d", checkHits, subHits)
	}

	// 5. syncAccountFromLocalAuthority 采纳本机更新的 auth.json 时应同步更新 SubscriptionActiveUntil。
	localAuthPath := filepath.Join(dir, ".codex", "auth.json")
	if err := os.MkdirAll(filepath.Dir(localAuthPath), 0o700); err != nil {
		t.Fatalf("mkdir .codex: %v", err)
	}
	localAuthDoc := map[string]any{
		"auth_mode":    "chatgpt",
		"last_refresh": time.Now().Add(time.Minute).UTC().Format(time.RFC3339),
		"tokens": map[string]any{
			"id_token":      newJWT2,
			"access_token":  newJWT2,
			"refresh_token": "rt-local-new",
			"account_id":    "ws-renew-1",
		},
	}
	rawLocal, _ := json.Marshal(localAuthDoc)
	if err := os.WriteFile(localAuthPath, rawLocal, 0o600); err != nil {
		t.Fatalf("write local auth: %v", err)
	}
	syncedAcc, changed := plug.syncAccountFromLocalAuthority(ctx, acc2Updated)
	if !changed {
		t.Fatalf("expected local authority sync to adopt fresher token")
	}
	if got := proto.DecodePayload(syncedAcc).SubscriptionActiveUntil; got != renewedSub {
		t.Fatalf("expected local sync to update SubscriptionActiveUntil to %q, got %q", renewedSub, got)
	}
	_ = newJWT
}

func TestCodexWindowLabelsForFreeMonthlyAndStandardPlans(t *testing.T) {
	nowMs := time.Date(2026, 12, 19, 8, 0, 0, 0, time.UTC).UnixMilli()
	plug := New()

	freeMonthly := spi.StoredAccount{
		ID: "free_30d", Platform: PlatformID, Identity: "free@example.com",
		Payload: hostenv.MustMarshalJSON(Payload{AuthMode: "oauth", PlanType: "free"}),
		Quota: hostenv.MustMarshalJSON(Quota{
			HourlyPresent: true, HourlyPercentage: 100, HourlyWindowMinutes: 43200,
			HourlyResetAt: nowMs + 30*24*3600*1000 - 3600*1000, UpdatedAt: nowMs,
		}),
	}
	projFree := plug.ProjectAccount(freeMonthly, nowMs)
	if projFree.PrimaryMetric != "30d 100%" || projFree.RecommendReason != "30d 100%" {
		t.Fatalf("expected 30d label for free monthly window, got primary=%q reason=%q", projFree.PrimaryMetric, projFree.RecommendReason)
	}
	if len(projFree.QuotaChips) != 1 || projFree.QuotaChips[0].Label != "30d" || projFree.QuotaChips[0].Key != "30d" {
		t.Fatalf("expected single 30d chip, got %+v", projFree.QuotaChips)
	}
	tbFree := plug.FormatTaskbarQuota(contract.TaskbarAIPlatformQuota{Platform: PlatformID}, freeMonthly, projFree, nowMs)
	if tbFree.PrimaryLabel != "30d" || tbFree.PrimaryText != "100%" || tbFree.SecondaryLabel != "RST" {
		t.Fatalf("expected taskbar 30d 100%% + RST for free monthly window, got %+v", tbFree)
	}

	// 旧快照缺失 HourlyWindowMinutes 时，按重置跨度推断 29d23h -> 30d，避免误标 5h
	legacyFree := spi.StoredAccount{
		ID: "free_legacy", Platform: PlatformID, Identity: "legacy@example.com",
		Payload: hostenv.MustMarshalJSON(Payload{AuthMode: "oauth", PlanType: "free"}),
		Quota: hostenv.MustMarshalJSON(Quota{
			HourlyPresent: true, HourlyPercentage: 92, HourlyWindowMinutes: 0,
			HourlyResetAt: nowMs + 29*24*3600*1000 + 23*3600*1000, UpdatedAt: nowMs,
		}),
	}
	if got := plug.ProjectAccount(legacyFree, nowMs).PrimaryMetric; got != "30d 92%" {
		t.Fatalf("expected inferred 30d metric for legacy snapshot, got %q", got)
	}

	// 标准 Team/Plus 账号仍保持 5h / 7d 标签
	paidAcc := spi.StoredAccount{
		ID: "team_std", Platform: PlatformID, Identity: "team@example.com",
		Payload: hostenv.MustMarshalJSON(Payload{AuthMode: "oauth", PlanType: "team"}),
		Quota: hostenv.MustMarshalJSON(Quota{
			HourlyPresent: true, HourlyPercentage: 66, HourlyWindowMinutes: 300,
			WeeklyPresent: true, WeeklyPercentage: 76, WeeklyWindowMinutes: 10080,
			UpdatedAt: nowMs,
		}),
	}
	projPaid := plug.ProjectAccount(paidAcc, nowMs)
	if projPaid.RecommendReason != "5h 66% · 7d 76%" {
		t.Fatalf("expected 5h/7d for standard team account, got %q", projPaid.RecommendReason)
	}
	if got := proto.FormatWindowShortLabel(10080); got != "7d" {
		t.Fatalf("expected 7d, got %q", got)
	}
	if got := proto.FormatWindowShortLabel(1440); got != "1d" {
		t.Fatalf("expected 1d, got %q", got)
	}
}
