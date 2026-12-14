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

	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/runtime"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/foundation"
	"mote/backend/internal/core/persistence"
	"mote/backend/internal/core/process"
	"mote/backend/internal/feature/codex/proto"
	"mote/backend/internal/feature/codex/wakeup"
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

	var gotSubAccountQuery string
	var gotSubTargetPath string
	subMode := "paid"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/usage":
			_, _ = w.Write([]byte(`{"plan_type":"team","rate_limit":{"primary_window":{"used_percent":11,"limit_window_seconds":18000},"secondary_window":{"used_percent":29,"limit_window_seconds":604800}}}`))
		case "/check":
			if subMode == "free" {
				_, _ = w.Write([]byte(`{"accounts":{"ws-team-1":{"account":{"account_id":"ws-team-1","plan_type":"free","name":"个人"},"entitlement":{"subscription_plan":"free"}}}}`))
				return
			}
			_, _ = w.Write([]byte(`{"accounts":{"ws-team-1":{"account":{"account_id":"ws-team-1","plan_type":"team","name":"工作空间"},"entitlement":{"subscription_plan":"team","expires_at":"2027-01-10T00:00:00Z"}}}}`))
		case "/subscriptions":
			gotSubAccountQuery = r.URL.Query().Get("account_id")
			gotSubTargetPath = r.Header.Get("x-openai-target-path")
			_, _ = w.Write([]byte(`{"plan_type":"team","active_until":"2027-01-02T12:29:00Z"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	plug := New()
	plug.UsageURL = srv.URL + "/usage"
	plug.CheckURL = srv.URL + "/check"
	plug.SubscriptionsURL = srv.URL + "/subscriptions"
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
	if gotSubAccountQuery != "ws-team-1" || gotSubTargetPath != "/backend-api/subscriptions" {
		t.Fatalf("expected subscriptions query account_id=ws-team-1 and web headers, got query=%q path=%q", gotSubAccountQuery, gotSubTargetPath)
	}
	var plOut Payload
	_ = json.Unmarshal(mut.Payload, &plOut)
	if plOut.SubscriptionActiveUntil != "2027-01-02T12:29:00Z" {
		t.Fatalf("expected subscriptions active_until to take precedence over accounts/check entitlement, got %q", plOut.SubscriptionActiveUntil)
	}

	// 降级为确认 Free 且无有效订阅时应清除旧到期时间
	subMode = "free"
	acc.Payload = mut.Payload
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

func TestCodexWakeupAccountsDirectAPIAndSSE(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}

	jwtPayload := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`{"email":"wake@example.com","exp":%d,"https://api.openai.com/auth":{"chatgpt_account_id":"ws-wake-1","chatgpt_plan_type":"team"}}`, time.Now().Add(2*time.Hour).Unix())))
	jwtTok := "eyJhbGciOiJub25lIn0." + jwtPayload + ".sig"

	var gotAuth, gotAccountHdr, gotOriginator, gotModel, gotEffort, gotPrompt string
	var usageHits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/responses":
			gotAuth = r.Header.Get("Authorization")
			gotAccountHdr = r.Header.Get("ChatGPT-Account-Id")
			gotOriginator = r.Header.Get("Originator")
			var reqBody struct {
				Model     string `json:"model"`
				Reasoning struct {
					Effort string `json:"effort"`
				} `json:"reasoning"`
				Input []struct {
					Content []struct {
						Text string `json:"text"`
					} `json:"content"`
				} `json:"input"`
			}
			_ = json.NewDecoder(r.Body).Decode(&reqBody)
			gotModel = reqBody.Model
			gotEffort = reqBody.Reasoning.Effort
			if len(reqBody.Input) > 0 && len(reqBody.Input[0].Content) > 0 {
				gotPrompt = reqBody.Input[0].Content[0].Text
			}
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"Hello\"}\n\n" +
				"event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"!\"}\n\n" +
				"event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\"}}\n\n"))
		case "/usage":
			usageHits++
			_, _ = w.Write([]byte(`{"plan_type":"team","rate_limit":{"primary_window":{"used_percent":1,"limit_window_seconds":18000,"reset_after_seconds":17990},"secondary_window":{"used_percent":5,"limit_window_seconds":604800}}}`))
		case "/check":
			_, _ = w.Write([]byte(`{"accounts":{"ws-wake-1":{"account":{"account_id":"ws-wake-1","plan_type":"team","name":"工作空间"}}}}`))
		case "/subscriptions":
			_, _ = w.Write([]byte(`{"plan_type":"team","active_until":"2027-01-02T12:29:00Z"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	plug := New()
	plug.UsageURL = srv.URL + "/usage"
	plug.CheckURL = srv.URL + "/check"
	plug.SubscriptionsURL = srv.URL + "/subscriptions"
	plug.ResponsesURL = srv.URL + "/responses"
	plug.WakeupSkipJitter = true
	rt, err := runtime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	defer rt.Close()

	ctx := context.Background()
	oauthAcc, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		Platform: PlatformID, Identity: "wake@example.com", DisplayName: "工作空间",
		Payload:           hostenv.MustMarshalJSON(Payload{AuthMode: "oauth", AccountID: "ws-wake-1", AccountName: "工作空间", PlanType: "team"}),
		CredentialsSealed: hostenv.SealJSONMap(plug.svc.Host, map[string]any{"accessToken": jwtTok, "idToken": jwtTok}),
	})
	if err != nil {
		t.Fatalf("upsert oauth: %v", err)
	}
	apiKeyAcc, err := plug.UpsertAPIKey(ctx, APIKeyInput{Name: "Key Only", APIKey: "sk-test-wakeup-key"})
	if err != nil {
		t.Fatalf("upsert apikey: %v", err)
	}

	res, err := plug.WakeupAccounts(ctx, WakeupAccountsInput{
		AccountIDs:      []string{oauthAcc.ID, apiKeyAcc.ID},
		Engine:          WakeupEngineAPI,
		Model:           "gpt-6.3-astra",
		ReasoningEffort: "low",
		Prompt:          "ping",
	})
	if err != nil {
		t.Fatalf("WakeupAccounts: %v", err)
	}
	if res.Engine != WakeupEngineAPI || res.Total != 2 || res.SuccessCount != 1 || res.FailureCount != 1 {
		t.Fatalf("unexpected batch counts: %+v", res)
	}
	if !res.Records[0].Success || res.Records[0].Reply != "Hello!" || res.Records[0].Email != "wake@example.com" {
		t.Fatalf("unexpected oauth wakeup record: %+v", res.Records[0])
	}
	if res.Records[1].Success {
		t.Fatalf("expected apikey account to fail wakeup, got %+v", res.Records[1])
	}
	if gotAuth != "Bearer "+jwtTok || gotAccountHdr != "ws-wake-1" || gotOriginator != wakeup.WakeupOriginator {
		t.Fatalf("unexpected wakeup headers: auth=%q account=%q originator=%q", gotAuth, gotAccountHdr, gotOriginator)
	}
	if gotModel != "gpt-6.3-astra" || gotEffort != "low" || gotPrompt != "ping" {
		t.Fatalf("unexpected wakeup body: model=%q effort=%q prompt=%q", gotModel, gotEffort, gotPrompt)
	}
	if usageHits == 0 {
		t.Fatalf("expected quota refresh triggered after successful wakeup")
	}

	if err := plug.WakeupAccount(ctx, oauthAcc, ""); err != nil {
		t.Fatalf("WakeupAccount SPI: %v", err)
	}
}

func TestCodexWakeupAccountsOfficialCLIEngine(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}

	jwtPayload := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`{"email":"cli@example.com","exp":%d,"https://api.openai.com/auth":{"chatgpt_account_id":"ws-cli-1","chatgpt_plan_type":"pro"}}`, time.Now().Add(2*time.Hour).Unix())))
	jwtTok := "eyJhbGciOiJub25lIn0." + jwtPayload + ".sig"

	usageHits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/usage":
			usageHits++
			_, _ = w.Write([]byte(`{"plan_type":"pro","rate_limit":{"primary_window":{"used_percent":2,"limit_window_seconds":18000,"reset_after_seconds":17995},"secondary_window":{"used_percent":4,"limit_window_seconds":604800}}}`))
		case "/check":
			_, _ = w.Write([]byte(`{"accounts":{"ws-cli-1":{"account":{"account_id":"ws-cli-1","plan_type":"pro","name":"CLI Space"}}}}`))
		case "/subscriptions":
			_, _ = w.Write([]byte(`{"plan_type":"pro","active_until":"2027-02-01T00:00:00Z"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	var capturedArgs []string
	var capturedCodexHome string
	plug := New()
	plug.UsageURL = srv.URL + "/usage"
	plug.CheckURL = srv.URL + "/check"
	plug.SubscriptionsURL = srv.URL + "/subscriptions"
	plug.WakeupSkipJitter = true
	plug.CodexCLIBinaryOverride = "/fake/bin/codex.exe"
	plug.CodexCLIRunner = func(_ context.Context, _ string, args []string, _ string, extraEnv, _ []string) (process.CaptureResult, error) {
		if len(args) == 1 && args[0] == "--version" {
			return process.CaptureResult{Stdout: []byte("codex-cli 0.153.4\n"), ExitCode: 0}, nil
		}
		capturedArgs = append([]string(nil), args...)
		for _, kv := range extraEnv {
			if rest, ok := strings.CutPrefix(kv, "CODEX_HOME="); ok {
				capturedCodexHome = rest
			}
		}
		for i := 0; i+1 < len(args); i++ {
			if args[i] == "--output-last-message" {
				_ = os.WriteFile(args[i+1], []byte("CLI pong!\n"), 0o600)
			}
		}
		return process.CaptureResult{Stdout: []byte("ok"), ExitCode: 0}, nil
	}

	rt, err := runtime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	defer rt.Close()

	ctx := context.Background()
	status := plug.DetectCodexCLI(ctx)
	if !status.Available || status.Version != "0.153.4" {
		t.Fatalf("expected fake Codex CLI detected, got %+v", status)
	}

	acc, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		Platform: PlatformID, Identity: "cli@example.com", DisplayName: "CLI Space",
		Payload:           hostenv.MustMarshalJSON(Payload{AuthMode: "oauth", AccountID: "ws-cli-1", AccountName: "CLI Space", PlanType: "pro"}),
		CredentialsSealed: hostenv.SealJSONMap(plug.svc.Host, map[string]any{"accessToken": jwtTok, "idToken": jwtTok, "refreshToken": "rt-cli"}),
	})
	if err != nil {
		t.Fatalf("upsert cli acc: %v", err)
	}

	// 默认引擎应走官方 CLI 真机唤醒
	res, err := plug.WakeupAccounts(ctx, WakeupAccountsInput{
		AccountIDs:      []string{acc.ID},
		Model:           "gpt-6.3-astra",
		ReasoningEffort: "low",
		Prompt:          "hi",
	})
	if err != nil {
		t.Fatalf("WakeupAccounts CLI: %v", err)
	}
	if res.Engine != WakeupEngineCLI || res.SuccessCount != 1 || res.Records[0].Reply != "CLI pong!" {
		t.Fatalf("unexpected CLI wakeup result: %+v", res)
	}
	if capturedCodexHome == "" || !hostenv.FileExistsRegular(filepath.Join(capturedCodexHome, "auth.json")) {
		t.Fatalf("expected isolated CODEX_HOME auth.json written, got %q", capturedCodexHome)
	}
	if len(capturedArgs) == 0 || capturedArgs[0] != "exec" || !strings.Contains(strings.Join(capturedArgs, " "), `model="gpt-6.3-astra"`) {
		t.Fatalf("expected codex exec invocation, got args=%v", capturedArgs)
	}
	if usageHits == 0 {
		t.Fatalf("expected quota refresh triggered after CLI wakeup")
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

	suffix := wakeup.NpmPlatformSuffix()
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
	plug.CodexNpmRegistryBaseURL = srv.URL
	plug.CodexInstallAllowLoopback = true
	plug.CodexCLIRunner = func(_ context.Context, binary string, args []string, _ string, _, _ []string) (process.CaptureResult, error) {
		if len(args) == 1 && args[0] == "--version" && hostenv.FileExistsRegular(binary) {
			return process.CaptureResult{Stdout: []byte("codex-cli 0.174.0\n"), ExitCode: 0}, nil
		}
		return process.CaptureResult{ExitCode: 1}, fmt.Errorf("unexpected cli call: %s %v", binary, args)
	}

	rt, err := runtime.NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	defer rt.Close()

	ctx := context.Background()
	if st := plug.GetCLIStatus(ctx); st.Available {
		t.Fatalf("expected CLI unavailable before install, got %+v", st)
	}

	if _, err := plug.StartCLIInstall(); err != nil {
		t.Fatalf("StartCLIInstall: %v", err)
	}

	deadline := time.Now().Add(10 * time.Second)
	var final CodexCLIStatus
	for time.Now().Before(deadline) {
		final = plug.GetCLIStatus(ctx)
		if !final.Installing && final.InstallPhase != "checking" && final.InstallPhase != "downloading" && final.InstallPhase != "verifying" && final.InstallPhase != "installing" {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if !final.Available || final.Version != "0.174.0" || final.Source != "mote_managed" {
		t.Fatalf("expected managed Codex CLI installed, got %+v", final)
	}
	if !hostenv.FileExistsRegular(final.BinaryPath) {
		t.Fatalf("expected installed binary on disk at %q", final.BinaryPath)
	}
	if probed := plug.DetectCodexCLI(ctx); !probed.Available || probed.Version != "0.174.0" {
		t.Fatalf("expected DetectCodexCLI to discover managed binary, got %+v", probed)
	}
}

func TestCodexRemainingPctValidationAndOfficialUsing401Error(t *testing.T) {
	// 1. Missing / NaN / negative used_percent must NOT fabricate HourlyPresent=true with 100%
	nan := math.NaN()
	neg := -5.0
	valid := 24.4
	over := 115.0
	qBad := normalizeQuota(&usageResponse{
		RateLimit: &rateLimitInfo{
			PrimaryWindow:   &windowInfo{UsedPercent: nil},
			SecondaryWindow: &windowInfo{UsedPercent: &nan},
		},
		CodeReviewRateLimit: &rateLimitInfo{
			PrimaryWindow: &windowInfo{UsedPercent: &neg},
		},
	})
	if qBad.HourlyPresent || qBad.WeeklyPresent || qBad.CodeReviewPresent {
		t.Fatalf("expected invalid/missing used_percent to stay non-present, got %+v", qBad)
	}
	qGood := normalizeQuota(&usageResponse{
		RateLimit: &rateLimitInfo{
			PrimaryWindow:   &windowInfo{UsedPercent: &valid},
			SecondaryWindow: &windowInfo{UsedPercent: &over},
		},
	})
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
