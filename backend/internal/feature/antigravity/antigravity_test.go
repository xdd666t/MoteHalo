package antigravity

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/runtime"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/usage"
	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/persistence"
	"motehalo/backend/internal/core/process"
	"motehalo/backend/internal/feature/antigravity/agcli"
	"motehalo/backend/internal/feature/antigravity/convdb"
	"motehalo/backend/internal/feature/antigravity/proto"
	"motehalo/backend/internal/feature/antigravity/telemetry"
)

func newTestAntigravityPlugin(t *testing.T) (*Plugin, *runtime.Runtime, string) {
	t.Helper()
	root := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(root, "vault.key"))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}
	p := New()
	rt, err := runtime.NewRuntimeWithHome(root, foundation.AppPaths{DataDir: root}, nil, vault, nil, nil, p)
	if err != nil {
		t.Fatalf("runtime: %v", err)
	}
	t.Cleanup(func() {
		rt.Close()
		if p.Scanner != nil {
			p.Scanner.CloseAllROConns()
			p.Scanner.FlushPendingDelta()
		}
	})
	return p, rt, root
}

func TestProtobufUnifiedOAuthRoundTrip(t *testing.T) {
	info := agCreateOAuthInfo("ya29.access", "1//refresh-test", time.Now().Unix()+3600, false, "id.tok", "dev@gmail.com")
	topic := agCreateUnifiedTopicEntry(proto.OAuthTokenSentinelKey, info)
	got := agExtractRefreshTokenFromUnifiedOAuth(topic)
	if got != "1//refresh-test" {
		t.Fatalf("expected 1//refresh-test, got %q", got)
	}
	removed, err := agRemoveUnifiedTopicEntry(topic, proto.OAuthTokenSentinelKey)
	if err != nil || agExtractRefreshTokenFromUnifiedOAuth(removed) != "" {
		t.Fatalf("expected removed sentinel, err=%v", err)
	}
	userTopic := agCreateUnifiedTopicEntry(proto.UserStatusSentinelKey, agCreateMinimalUserStatusPayload("dev@gmail.com"))
	if email := agExtractUserStatusEmail(userTopic); email != "dev@gmail.com" {
		t.Fatalf("expected dev@gmail.com, got %q", email)
	}
}

func TestParseCLIUsageAndProjectAccount(t *testing.T) {
	raw := []byte(`{
		"status": "SUCCESS",
		"command": {
			"name": "/usage",
			"data": {
				"groups": [{
					"buckets": [
						{"id": "gemini-carbon-5h", "window": "5h", "remaining_fraction": 0.72, "reset_time": "2099-01-01T00:00:00Z"},
						{"id": "3p-weekly", "window": "weekly", "remaining_fraction": 0.45, "reset_time": "2099-01-07T00:00:00Z"}
					]
				}]
			}
		}
	}`)
	q, qErr := parseAgyCLIUsageOutput(raw, nil, true)
	if qErr != nil || q == nil || len(q.Buckets) != 2 {
		t.Fatalf("parseAgyCLIUsageOutput failed: q=%+v err=%+v", q, qErr)
	}
	p, _, _ := newTestAntigravityPlugin(t)
	q.SubscriptionTier = "PRO"
	acc := spi.StoredAccount{
		ID: "ag_1", Platform: PlatformID, Identity: "dev@gmail.com", DisplayName: "小呆呆a",
		CredentialsSealed: p.sealCredentials(Credentials{RefreshToken: "1//ag_rt_1"}),
		Quota:             hostenv.MustMarshalJSON(q),
	}
	proj := p.ProjectAccount(acc, time.Now().UnixMilli())
	if proj.PlanLabel != "PRO" || proj.RemainingPct == nil || *proj.RemainingPct != 72 || proj.PrimaryMetric != "72%" {
		t.Fatalf("unexpected projection (should ignore Claude/3p when Gemini/carbon bucket exists): %+v", proj)
	}
	if proj.Title != "dev@gmail.com" || proj.Subtitle != "小呆呆a" {
		t.Fatalf("expected email-first Title=dev@gmail.com Subtitle=小呆呆a, got title=%q subtitle=%q", proj.Title, proj.Subtitle)
	}
	if matchedID, matchedLabel := p.matchAccountByRefreshToken([]spi.StoredAccount{acc}, "1//ag_rt_1"); matchedID != "ag_1" || matchedLabel != "dev@gmail.com" {
		t.Fatalf("expected email-first matchedLabel=dev@gmail.com, got id=%q label=%q", matchedID, matchedLabel)
	}
	noIdentityProj := p.ProjectAccount(spi.StoredAccount{ID: "ag_2", Platform: PlatformID, DisplayName: "FallbackName"}, time.Now().UnixMilli())
	if noIdentityProj.Title != "FallbackName" || noIdentityProj.Subtitle != "" {
		t.Fatalf("expected fallback to DisplayName when Identity empty, got title=%q subtitle=%q", noIdentityProj.Title, noIdentityProj.Subtitle)
	}
}

func TestTaskbarQuotaAndProjectionIgnoreClaudeWhenGeminiPresent(t *testing.T) {
	p, _, _ := newTestAntigravityPlugin(t)
	nowMs := int64(1_800_000_000_000)
	claudeReset := nowMs + 30*60*1000
	gemini5hReset := nowMs + 2*60*60*1000
	geminiWkReset := nowMs + 6*24*60*60*1000

	acc := spi.StoredAccount{
		ID:       "ag_ultra_1",
		Platform: PlatformID,
		Identity: "ultra@outlook.com",
		Quota: hostenv.MustMarshalJSON(Quota{
			SubscriptionTier: "ULTRA LITE",
			Buckets: []QuotaBucket{
				{Key: "gemini:5h", Group: "gemini", Period: "5h", Label: "Gemini · 5h", Percentage: 100, ResetAt: gemini5hReset},
				{Key: "gemini:weekly", Group: "gemini", Period: "weekly", Label: "Gemini · Weekly", Percentage: 99, ResetAt: geminiWkReset},
				{Key: "claude:5h", Group: "claude", Period: "5h", Label: "Claude · 5h", Percentage: 0, ResetAt: claudeReset, Exhausted: true},
				{Key: "claude:weekly", Group: "claude", Period: "weekly", Label: "Claude · Weekly", Percentage: 12, ResetAt: claudeReset},
			},
		}),
	}

	proj := p.ProjectAccount(acc, nowMs)
	if proj.PlanLabel != "ULTRA 5X" {
		t.Fatalf("expected PlanLabel=ULTRA 5X, got %q", proj.PlanLabel)
	}
	if proj.PrimaryMetric != "100%/99%" || proj.RemainingPct == nil || *proj.RemainingPct != 99 {
		t.Fatalf("expected Gemini-only projection 100%%/99%% (remaining=99), got metric=%q remaining=%v", proj.PrimaryMetric, proj.RemainingPct)
	}
	if proj.RecommendReason != "5h 100% · 7d 99%" || proj.Score != 99.6 || proj.SecondaryScore != 99 {
		t.Fatalf("expected Gemini-only score/reason, got score=%v sec=%v reason=%q", proj.Score, proj.SecondaryScore, proj.RecommendReason)
	}
	if proj.ResetAtMs != gemini5hReset {
		t.Fatalf("expected ResetAtMs from Gemini (%d), not Claude (%d), got %d", gemini5hReset, claudeReset, proj.ResetAtMs)
	}

	tb := p.FormatTaskbarQuota(contract.TaskbarAIPlatformQuota{Platform: PlatformID}, acc, proj, nowMs)
	if tb.PrimaryLabel != "5h" || tb.PrimaryPct != 100 || tb.PrimaryText != "100%" ||
		tb.SecondaryLabel != "7d" || tb.SecondaryPct != 99 || tb.SecondaryText != "99%" || tb.HasAlert {
		t.Fatalf("expected taskbar quota to ignore Claude and stay alert-free, got %+v", tb)
	}

	// 仅存在 Claude 桶时平滑回退，避免显示 --
	claudeOnlyAcc := spi.StoredAccount{
		ID:       "ag_claude_only",
		Platform: PlatformID,
		Identity: "claude-only@outlook.com",
		Quota: hostenv.MustMarshalJSON(Quota{
			SubscriptionTier: "PRO",
			Buckets: []QuotaBucket{
				{Key: "claude:5h", Group: "claude", Period: "5h", Label: "Claude · 5h", Percentage: 40, ResetAt: claudeReset},
				{Key: "claude:weekly", Group: "claude", Period: "weekly", Label: "Claude · Weekly", Percentage: 10, ResetAt: claudeReset},
			},
		}),
	}
	claudeOnlyProj := p.ProjectAccount(claudeOnlyAcc, nowMs)
	if claudeOnlyProj.PrimaryMetric != "40%/10%" || claudeOnlyProj.RemainingPct == nil || *claudeOnlyProj.RemainingPct != 10 {
		t.Fatalf("expected fallback to Claude buckets when no Gemini buckets exist, got %+v", claudeOnlyProj)
	}
	claudeOnlyTB := p.FormatTaskbarQuota(contract.TaskbarAIPlatformQuota{Platform: PlatformID}, claudeOnlyAcc, claudeOnlyProj, nowMs)
	if claudeOnlyTB.PrimaryPct != 40 || claudeOnlyTB.SecondaryPct != 10 || !claudeOnlyTB.HasAlert {
		t.Fatalf("expected fallback taskbar quota with alert, got %+v", claudeOnlyTB)
	}
}

func TestClaimImportItemAndValidationURL(t *testing.T) {
	p, _, _ := newTestAntigravityPlugin(t)
	cmd, ok, err := p.ClaimImportItem(map[string]any{
		"email": "User@Gmail.com", "refresh_token": "1//0gABCDEF", "project_id": "proj-123",
	}, "")
	if err != nil || !ok || cmd.Identity != "user@gmail.com" {
		t.Fatalf("ClaimImportItem failed: ok=%v err=%v cmd=%+v", ok, err, cmd)
	}
	u := formatGoogleValidationURL("https://accounts.google.com/v3/signin/challenge?authuser=0", "user@gmail.com")
	if u == "" || u == "https://accounts.google.com/v3/signin/challenge?authuser=0" {
		t.Fatalf("expected authuser/login_hint injected, got %q", u)
	}
}

func TestRefreshAccountViaMockCLI(t *testing.T) {
	p, _, root := newTestAntigravityPlugin(t)
	fakeBin := filepath.Join(root, "agy.exe")
	_ = os.WriteFile(fakeBin, []byte("fake"), 0o755)
	p.AgyBinaryOverride = fakeBin
	p.AgyRunner = func(_ context.Context, _ string, args []string, workDir string, _ []string, _ []string) (process.CaptureResult, error) {
		if len(args) > 0 && args[0] == "--version" {
			return process.CaptureResult{ExitCode: 0, Stdout: []byte("agy 1.5.25\n")}, nil
		}
		if len(args) > 0 && args[0] == "usage" {
			logPath := filepath.Join(workDir, ".gemini", "antigravity-cli", "cli.log")
			_ = os.WriteFile(logPath, []byte("composite_token_storage.go:12 Using file-based token storage\nserver_oauth.go:99 applyAuthResult: email=dev@gmail.com\n"), 0o600)
			out := `{"status":"SUCCESS","command":{"name":"/usage","data":{"groups":[{"buckets":[{"id":"gemini-5h","window":"5h","remaining_fraction":0.85,"reset_time":"2099-01-01T00:00:00Z"}]}]}}}`
			return process.CaptureResult{ExitCode: 0, Stdout: []byte(out)}, nil
		}
		return process.CaptureResult{ExitCode: 1}, nil
	}
	acc := spi.StoredAccount{
		ID: "ag_1", Platform: PlatformID, Identity: "dev@gmail.com",
		CredentialsSealed: p.sealCredentials(Credentials{AccessToken: "at", RefreshToken: "1//rt"}),
	}
	mut, err := p.RefreshAccount(context.Background(), acc, true)
	if err != nil {
		t.Fatalf("RefreshAccount via mock CLI failed: %v", err)
	}
	var q Quota
	if err := json.Unmarshal(mut.Quota, &q); err != nil || len(q.Buckets) != 1 || q.Buckets[0].Percentage != 85 {
		t.Fatalf("unexpected quota: %s", string(mut.Quota))
	}
}

func TestSmartRefreshConservativePresetsAndFloor(t *testing.T) {
	def := DefaultSettings().SmartRefresh
	if def.Enabled || def.Profile != "conservative" || def.MinCooldownSeconds != 600 || def.MaxHourlyRefreshes != 4 ||
		def.UltraLite5hDropPct != 25 || def.UltraLiteWeeklyDropPct != 8 ||
		def.Ultra5hDropPct != 15 || def.UltraWeeklyDropPct != 5 ||
		def.Pro5hDropPct != 30 || def.ProWeeklyDropPct != 12 ||
		def.Free5hDropPct != 35 || def.FreeWeeklyDropPct != 15 || def.LowQuotaAccelerate {
		t.Fatalf("unexpected conservative defaults: %+v", def)
	}

	bal := PresetSmartRefreshSettings("balanced")
	if bal.Profile != "balanced" || bal.MinCooldownSeconds != 300 || bal.MaxHourlyRefreshes != 6 ||
		bal.UltraLite5hDropPct != 15 || bal.UltraLiteWeeklyDropPct != 5 ||
		bal.Ultra5hDropPct != 10 || bal.UltraWeeklyDropPct != 3 ||
		bal.Pro5hDropPct != 20 || bal.ProWeeklyDropPct != 8 || !bal.LowQuotaAccelerate {
		t.Fatalf("unexpected balanced preset: %+v", bal)
	}

	cons := PresetSmartRefreshSettings("conservative")
	if cons.MinCooldownSeconds != 600 || cons.MaxHourlyRefreshes != 4 ||
		cons.UltraLite5hDropPct != 25 || cons.UltraLiteWeeklyDropPct != 8 ||
		cons.Ultra5hDropPct != 15 || cons.UltraWeeklyDropPct != 5 ||
		cons.Pro5hDropPct != 30 || cons.ProWeeklyDropPct != 12 || cons.LowQuotaAccelerate {
		t.Fatalf("unexpected conservative preset: %+v", cons)
	}

	sens := PresetSmartRefreshSettings("sensitive")
	if sens.MinCooldownSeconds != 180 || sens.MaxHourlyRefreshes != 10 ||
		sens.UltraLite5hDropPct != 10 || sens.UltraLiteWeeklyDropPct != 3 ||
		sens.Ultra5hDropPct != 6 || sens.UltraWeeklyDropPct != 2 ||
		sens.Pro5hDropPct != 15 || sens.ProWeeklyDropPct != 5 || !sens.LowQuotaAccelerate {
		t.Fatalf("unexpected sensitive preset: %+v", sens)
	}

	normCustom := NormalizeSettings(Settings{
		SmartRefresh: SmartRefreshSettings{
			Enabled: true, Profile: "custom", MinCooldownSeconds: 60, MaxHourlyRefreshes: 99,
		},
	}).SmartRefresh
	if normCustom.MinCooldownSeconds != 180 || normCustom.MaxHourlyRefreshes != 20 {
		t.Fatalf("expected custom cooldown clamped to 180 and hourly cap to 20, got %+v", normCustom)
	}

	// 验证 EvaluateSmartRefresh 按套餐阈值、保守关闭低额加速与冷却硬底线生效
	p, _, _ := newTestAntigravityPlugin(t)
	_ = p.svc.Store.SavePlatformSettings(context.Background(), hostenv.MustMarshalJSON(Settings{
		SmartRefresh: cons,
	}))
	nowMs := int64(1_800_000_000_000)
	lowRem := 0.15
	acc := spi.StoredAccount{
		ID: "ag_1", Platform: PlatformID, Identity: "dev@gmail.com",
		Quota: hostenv.MustMarshalJSON(Quota{
			SubscriptionTier: "ULTRA LITE",
			Buckets: []QuotaBucket{{
				Key: "gemini:5h", Group: "gemini", Period: "5h", Percentage: 15, RemainingFraction: &lowRem,
				Live: &spi.LiveQuotaWindowMeta{Projected: true, EstimatedDropPct: 20},
			}},
		}),
	}
	if ok, _ := p.EvaluateSmartRefresh(context.Background(), acc, nowMs); ok {
		t.Fatalf("conservative preset should not trigger at 20%% drop for 5X ULTRA (threshold 25%%, lowQuotaAccelerate=false)")
	}
	acc.Quota = hostenv.MustMarshalJSON(Quota{
		SubscriptionTier: "ULTRA LITE",
		Buckets: []QuotaBucket{{
			Key: "gemini:5h", Group: "gemini", Period: "5h", Percentage: 15, RemainingFraction: &lowRem,
			Live: &spi.LiveQuotaWindowMeta{Projected: true, EstimatedDropPct: 25},
		}},
	})
	if ok, reason := p.EvaluateSmartRefresh(context.Background(), acc, nowMs); !ok || reason != "5h_drop_threshold" {
		t.Fatalf("expected trigger at 25%% drop, got ok=%v reason=%q", ok, reason)
	}
	if ok, _ := p.EvaluateSmartRefresh(context.Background(), acc, nowMs+300*1000); ok {
		t.Fatalf("expected cooldown block at 300s < 600s")
	}
}

func TestRefreshAccountEnforcesAgyCLIOnlyWithoutHTTPFallback(t *testing.T) {
	p, _, root := newTestAntigravityPlugin(t)
	ctx := context.Background()

	// 1. Descriptor 与接口实现：彻底下线自动切号、任务续跑与唤醒能力
	desc := p.Descriptor()
	if !desc.AutoSwitchUnsupported || desc.SupportsWakeup || desc.SupportsTaskResume {
		t.Fatalf("expected AutoSwitchUnsupported=true, SupportsWakeup=false, SupportsTaskResume=false, got %+v", desc)
	}
	var anyPlug any = p
	if _, ok := anyPlug.(spi.AutoGuardCapable); ok {
		t.Fatalf("antigravity Plugin must not implement AutoGuardCapable")
	}
	if _, ok := anyPlug.(spi.AutoGuardInspectCapable); ok {
		t.Fatalf("antigravity Plugin must not implement AutoGuardInspectCapable")
	}
	if _, ok := anyPlug.(spi.CandidatePrewarmCapable); ok {
		t.Fatalf("antigravity Plugin must not implement CandidatePrewarmCapable")
	}
	if _, ok := anyPlug.(spi.LivePreGuardSignalCapable); ok {
		t.Fatalf("antigravity Plugin must not implement LivePreGuardSignalCapable")
	}
	if _, ok := anyPlug.(spi.LocalActivityWatchCapable); ok {
		t.Fatalf("antigravity Plugin must not implement LocalActivityWatchCapable")
	}
	if _, ok := anyPlug.(spi.TaskResumeCapable); ok {
		t.Fatalf("antigravity Plugin must not implement TaskResumeCapable")
	}
	if _, ok := anyPlug.(spi.WakeupCapable); ok {
		t.Fatalf("antigravity Plugin must not implement WakeupCapable")
	}

	// 2. 即使缺少 SubscriptionTier、带 WithAutoVerifyRefresh 或 agy CLI 失败/缺失，也绝不发起任何 Token/HTTP 回退请求
	var httpCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpCalls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	p.TokenURL = srv.URL + "/token"
	p.UserURL = srv.URL + "/userinfo"

	acc := spi.StoredAccount{
		ID: "ag_cli_only", Platform: PlatformID, Identity: "cli@outlook.com",
		CredentialsSealed: p.sealCredentials(Credentials{AccessToken: "ya29.valid", RefreshToken: "1//rt"}),
		Payload:           hostenv.MustMarshalJSON(Payload{TokenExpirySec: time.Now().Unix() + 3600}),
	}

	// 2a. 缺少 agy CLI：直接报错，零 HTTP 请求
	p.AgyBinaryOverride = filepath.Join(root, "missing-agy.exe")
	if _, err := p.RefreshAccount(ctx, acc, true); err == nil {
		t.Fatalf("expected error when agy CLI binary is missing")
	}
	if httpCalls.Load() != 0 {
		t.Fatalf("expected zero HTTP calls when agy binary missing, got %d", httpCalls.Load())
	}

	// 2b. agy CLI 执行失败：直接报错，不回退 HTTP
	fakeBin := filepath.Join(root, "agy.exe")
	_ = os.WriteFile(fakeBin, []byte("fake"), 0o755)
	p.AgyBinaryOverride = fakeBin
	p.AgyRunner = func(_ context.Context, _ string, args []string, _ string, _ []string, _ []string) (process.CaptureResult, error) {
		if len(args) > 0 && args[0] == "--version" {
			return process.CaptureResult{ExitCode: 0, Stdout: []byte("agy 1.5.25\n")}, nil
		}
		return process.CaptureResult{ExitCode: 1, Stderr: []byte("AGY_ERROR: upstream failed")}, nil
	}
	if _, err := p.RefreshAccount(spi.WithAutoVerifyRefresh(ctx), acc, true); err == nil {
		t.Fatalf("expected error when agy usage fails")
	}
	if httpCalls.Load() != 0 {
		t.Fatalf("expected zero HTTP calls when agy usage fails, got %d", httpCalls.Load())
	}

	// 2c. agy CLI 正常返回：不补充调用 loadCodeAssist，零 HTTP 请求
	p.AgyRunner = func(_ context.Context, _ string, args []string, workDir string, _ []string, _ []string) (process.CaptureResult, error) {
		if len(args) > 0 && args[0] == "--version" {
			return process.CaptureResult{ExitCode: 0, Stdout: []byte("agy 1.5.25\n")}, nil
		}
		if len(args) > 0 && args[0] == "usage" {
			logPath := filepath.Join(workDir, ".gemini", "antigravity-cli", "cli.log")
			_ = os.WriteFile(logPath, []byte("composite_token_storage.go:12 Using file-based token storage\nserver_oauth.go:99 applyAuthResult: email=cli@outlook.com\n"), 0o600)
			out := `{"status":"SUCCESS","command":{"name":"/usage","data":{"groups":[{"buckets":[{"id":"gemini-5h","window":"5h","remaining_fraction":0.80,"reset_time":"2099-01-01T00:00:00Z"},{"id":"3p-weekly","window":"weekly","remaining_fraction":1.0,"reset_time":"2099-01-07T00:00:00Z"}]}]}}}`
			return process.CaptureResult{ExitCode: 0, Stdout: []byte(out)}, nil
		}
		return process.CaptureResult{ExitCode: 1}, nil
	}
	mut, err := p.RefreshAccount(spi.WithAutoVerifyRefresh(ctx), acc, false)
	if err != nil {
		t.Fatalf("RefreshAccount via agy CLI failed: %v", err)
	}
	var q Quota
	if err := json.Unmarshal(mut.Quota, &q); err != nil || len(q.Buckets) != 2 {
		t.Fatalf("unexpected quota from agy CLI: %s", string(mut.Quota))
	}
	if httpCalls.Load() != 0 {
		t.Fatalf("expected zero HTTP calls during agy CLI refresh, got %d", httpCalls.Load())
	}
}

func TestClaimImportItemExtractsAndNormalizesTier(t *testing.T) {
	p, _, _ := newTestAntigravityPlugin(t)
	cmd, ok, err := p.ClaimImportItem(map[string]any{
		"email":         "tier-top@outlook.com",
		"refresh_token": "1//0gTIERTOP",
		"tier_id":       "g1-ultra-lite-tier",
	}, "antigravity")
	if err != nil || !ok {
		t.Fatalf("ClaimImportItem failed: ok=%v err=%v", ok, err)
	}
	var q Quota
	if err := json.Unmarshal(cmd.Quota, &q); err != nil || q.SubscriptionTier != "ULTRA LITE" || q.TierID != "g1-ultra-lite-tier" {
		t.Fatalf("expected normalized ULTRA LITE from top-level tier_id, got %s", string(cmd.Quota))
	}
}

func TestAntigravityLiveProjectionIdempotentAndClearAndRefreshFilter(t *testing.T) {
	p, rt, _ := newTestAntigravityPlugin(t)
	ctx := context.Background()

	// ShouldAutoRefreshAccount 自动跳过 PendingOAuth 与 Disabled
	if p.ShouldAutoRefreshAccount(ctx, spi.StoredAccount{ID: "p1", Payload: hostenv.MustMarshalJSON(Payload{PendingOAuth: true})}, false) {
		t.Fatalf("expected PendingOAuth skipped from auto refresh")
	}
	if p.ShouldAutoRefreshAccount(ctx, spi.StoredAccount{ID: "p2", Status: "disabled"}, false) {
		t.Fatalf("expected disabled account skipped from auto refresh")
	}
	if !p.ShouldAutoRefreshAccount(ctx, spi.StoredAccount{ID: "p3", Identity: "ok@gmail.com"}, false) {
		t.Fatalf("expected normal account allowed for auto refresh")
	}

	nowMs := time.Now().UnixMilli()
	anchorAt := nowMs - 10*60*1000
	resetAt := nowMs + 4*3600*1000
	rem := 0.80
	qInit := Quota{
		SubscriptionTier: "PRO",
		UpdatedAt:        anchorAt,
		Buckets: []QuotaBucket{{
			Key: "gemini:5h", Label: "Gemini · 5h", Group: "gemini", Period: "5h",
			Percentage: 80, RemainingFraction: &rem, ResetAt: resetAt,
		}},
	}
	acc, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		Platform: PlatformID, Identity: "live@gmail.com", Quota: hostenv.MustMarshalJSON(qInit), SetActive: true,
	})
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}

	// 注入锚点之后的本地消费事件并重复调用 ProjectLiveQuota 两次，确认幂等且不叠加扣减
	cost := 6.0 // PRO 5h 先验 $30 -> 约扣减 20%，80% -> ~60%
	ev := spi.UsageEvent{
		ID: "ev1", AccountEmail: "live@gmail.com",
		TimestampMs: nowMs - 60_000, Model: "gemini-2.5-pro",
		InputTokens: 10000, OutputTokens: 2000, CostUsd: &cost, Status: "success",
	}
	p.Scanner.SeedCached(nowMs, []spi.UsageEvent{ev})
	p.Scanner.SetArchiveEvents("test-conv", []spi.UsageEvent{ev})

	qBytes1, changed1 := p.ProjectLiveQuota(ctx, acc, nowMs)
	if !changed1 {
		t.Fatalf("first ProjectLiveQuota expected changed=true")
	}
	var q1 Quota
	_ = json.Unmarshal(qBytes1, &q1)
	if len(q1.Buckets) != 1 || q1.Buckets[0].Percentage >= 80 || q1.Buckets[0].RemotePercentage == nil || *q1.Buckets[0].RemotePercentage != 80 {
		t.Fatalf("expected projected pct < 80 with preserved RemotePercentage=80, got %+v", q1.Buckets)
	}

	// 第二次使用首次输出再次推算：幂等不变（changed=false 或百分比严格一致，零叠加扣减 Bug）
	acc.Quota = qBytes1
	qBytes2, changed2 := p.ProjectLiveQuota(ctx, acc, nowMs+1000)
	if changed2 {
		var q2 Quota
		_ = json.Unmarshal(qBytes2, &q2)
		if len(q2.Buckets) != 1 || q2.Buckets[0].Percentage != q1.Buckets[0].Percentage {
			t.Fatalf("non-idempotent double subtraction detected: first=%d second=%+v", q1.Buckets[0].Percentage, q2.Buckets)
		}
	}

	// ClearLiveQuota 恢复原始远端基准 80%
	clearedBytes, cleared := p.ClearLiveQuota(ctx, acc)
	if !cleared {
		t.Fatalf("expected ClearLiveQuota to clear projection")
	}
	var qCleared Quota
	_ = json.Unmarshal(clearedBytes, &qCleared)
	if qCleared.Buckets[0].Percentage != 80 || qCleared.Buckets[0].Live != nil {
		t.Fatalf("expected restored pct=80 and nil Live, got %+v", qCleared.Buckets[0])
	}
}

func TestAntigravityLive5hProjectionDoesNotInflateBudgetWithPostAnchorSpend(t *testing.T) {
	p, rt, _ := newTestAntigravityPlugin(t)
	ctx := context.Background()

	nowMs := time.Now().UnixMilli()
	anchorAt := nowMs - 15*60*1000
	resetAt := nowMs + 4*3600*1000 + 45*60*1000
	rem := 0.9899 // 刚重置不久，锚点处仅消耗 1.01%（$1.515 @ $150 5h 预算）
	qInit := Quota{
		SubscriptionTier: "ULTRA LITE",
		UpdatedAt:        anchorAt,
		Buckets: []QuotaBucket{{
			Key: "gemini:5h", Label: "Gemini · 5h", Group: "gemini", Period: "5h",
			Percentage: 98, RemainingFraction: &rem, ResetAt: resetAt,
		}},
	}
	acc, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		Platform: PlatformID, Identity: "ultralite@gmail.com", Quota: hostenv.MustMarshalJSON(qInit), SetActive: true,
	})
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}

	// 锚点前 5 条消费合计 $1.515（与 1.01% 远端跌幅精确对齐 $150），
	// 锚点后新增 10 条消费合计 $6.00（真实应扣 4.00%，严禁混入预算分母把 $150 拉爆到 $300！）
	var events []spi.UsageEvent
	for i := 0; i < 5; i++ {
		c := 0.303
		events = append(events, spi.UsageEvent{
			ID: fmt.Sprintf("pre-%d", i), AccountEmail: "ultralite@gmail.com",
			TimestampMs: anchorAt - int64(5-i)*60_000, Model: "Gemini 4 Neon (High)",
			InputTokens: 50000, OutputTokens: 10000, CostUsd: &c, Status: "success",
		})
	}
	for i := 0; i < 10; i++ {
		c := 0.60
		events = append(events, spi.UsageEvent{
			ID: fmt.Sprintf("post-%d", i), AccountEmail: "ultralite@gmail.com",
			TimestampMs: anchorAt + int64(i+1)*60_000, Model: "Gemini 4 Neon (High)",
			InputTokens: 50000, OutputTokens: 10000, CostUsd: &c, Status: "success",
		})
	}
	p.Scanner.SeedCached(nowMs, events)
	p.Scanner.SetArchiveEvents("test-conv", events)

	qBytes, changed := p.ProjectLiveQuota(ctx, acc, nowMs)
	if !changed {
		t.Fatalf("expected ProjectLiveQuota changed=true")
	}
	var qOut Quota
	_ = json.Unmarshal(qBytes, &qOut)
	b := qOut.Buckets[0]
	if b.Live == nil {
		t.Fatalf("expected non-nil Live metadata")
	}
	if b.Live.BudgetUsd < 145 || b.Live.BudgetUsd > 155 {
		t.Fatalf("post-anchor spend inflated 5h budget! expected ~$150, got $%.2f (live=%+v)", b.Live.BudgetUsd, b.Live)
	}
	if b.Live.EstimatedDropPct < 3.8 || b.Live.EstimatedDropPct > 4.2 {
		t.Fatalf("expected ~4.0%% drop for $6/$150, got %.2f%% (live=%+v)", b.Live.EstimatedDropPct, b.Live)
	}
	if b.Percentage != 95 {
		t.Fatalf("expected projected 5h percentage 95%% (98.99%% - 4.00%%), got %d%%", b.Percentage)
	}
}

func TestAntigravityMultiPoolSummaryDoesNotLetUnusedClaudeOverrideGemini(t *testing.T) {
	p, rt, _ := newTestAntigravityPlugin(t)
	ctx := context.Background()
	nowMs := time.Now().UnixMilli()
	anchorAt := nowMs - 5*60*1000
	resetWk := nowMs + 5*24*3600*1000

	// 预先为 PRO::gemini::weekly 写入实测校准记忆 $90（低于先验 $120）
	peerIn := usage.QuotaBucketInput{
		HistoryID: "peer@gmail.com::gemini:weekly", TierPoolKey: telemetry.TierPoolKey("PRO", "weekly", "gemini"),
		BucketKey: "gemini:weekly", PoolKey: "gemini", Period: "weekly", Label: "Gemini · Weekly",
		ResetTimeMs: resetWk, WindowMs: telemetry.SevenDaysMs, PriorBudgetUsd: 120,
	}
	peerIn.RemainingFraction = 1.0
	p.Calibrator.ObserveAndEstimate(peerIn, 0, 0, 0, 0, anchorAt-2*3600*1000)
	peerIn.RemainingFraction = 0.80
	p.Calibrator.ObserveAndEstimate(peerIn, 18.0, 600_000, 15, 0, anchorAt-3600*1000)

	// 1. 单池活跃场景：Gemini 已消耗 25%（75% 剩余），Claude 100% 未使用（先验 $120）；
	// 卡片周额分母必须是 Gemini 的实测/群体基准（~$90-$95），严禁被未使用的 Claude 先验 $120 覆盖！
	remGem := 0.75
	remCla := 1.00
	qSingle := Quota{
		SubscriptionTier: "PRO",
		UpdatedAt:        anchorAt,
		Buckets: []QuotaBucket{
			{Key: "gemini:weekly", Group: "gemini", Period: "weekly", Label: "Gemini · Weekly", Percentage: 75, RemainingFraction: &remGem, ResetAt: resetWk},
			{Key: "claude:weekly", Group: "claude", Period: "weekly", Label: "Claude · Weekly", Percentage: 100, RemainingFraction: &remCla, ResetAt: resetWk},
		},
	}
	acc, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		Platform: PlatformID, Identity: "target@gmail.com", Quota: hostenv.MustMarshalJSON(qSingle), SetActive: true,
	})
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}
	sumSingle := p.BuildAccountUsageSummary(ctx, acc, nil, p.PricingRates(), "standard", nowMs)
	if sumSingle.PredictedWeeklyUsd >= 115 || sumSingle.PredictionSource != "tier_pool" {
		t.Fatalf("unused Claude prior ($120) overrode active Gemini tier_pool (~$94)! got pred=$%.2f src=%s scope=%q",
			sumSingle.PredictedWeeklyUsd, sumSingle.PredictionSource, sumSingle.BudgetScopeLabel)
	}
	if sumSingle.BudgetScopeLabel != "Gemini 周额" || sumSingle.CalibrationNote == "" {
		t.Fatalf("expected Gemini scope & calibration note, got scope=%q note=%q", sumSingle.BudgetScopeLabel, sumSingle.CalibrationNote)
	}
	// 分子（断层估算）与分母（预测周额）必须严格同源：25% 消耗 => gap / pred ≈ 0.25
	ratio := sumSingle.EstimatedGapCostUsd / sumSingle.PredictedWeeklyUsd
	if ratio < 0.23 || ratio > 0.27 {
		t.Fatalf("numerator/denominator mismatch! gap=$%.2f / pred=$%.2f = %.3f (expected ~0.25)",
			sumSingle.EstimatedGapCostUsd, sumSingle.PredictedWeeklyUsd, ratio)
	}

	// 2. 双池均活跃场景：Claude 也消耗了 20%（80% 剩余）=> 合并双池周额总额并标注 "Gemini + Claude 周额"
	remClaUsed := 0.80
	qBoth := qSingle
	qBoth.Buckets = []QuotaBucket{
		{Key: "gemini:weekly", Group: "gemini", Period: "weekly", Label: "Gemini · Weekly", Percentage: 75, RemainingFraction: &remGem, ResetAt: resetWk},
		{Key: "claude:weekly", Group: "claude", Period: "weekly", Label: "Claude · Weekly", Percentage: 80, RemainingFraction: &remClaUsed, ResetAt: resetWk},
	}
	acc.Quota = hostenv.MustMarshalJSON(qBoth)
	sumBoth := p.BuildAccountUsageSummary(ctx, acc, nil, p.PricingRates(), "standard", nowMs)
	if sumBoth.PredictedWeeklyUsd < 140 || sumBoth.PredictedWeeklyUsd > 175 || sumBoth.BudgetScopeLabel != "Gemini + Claude 周额" {
		t.Fatalf("expected combined dual-pool weekly budget (~$152 with PRO Claude $60 prior) and dual scope, got pred=$%.2f scope=%q",
			sumBoth.PredictedWeeklyUsd, sumBoth.BudgetScopeLabel)
	}
}

func TestAntigravityCLIAuthMarkersAndRedaction(t *testing.T) {
	// 1. New auth-required stderr markers ("not authenticated" / "you are not logged into antigravity")
	for _, stderr := range []string{"Error: Not authenticated with Antigravity", "You are not logged into Antigravity. Run agy login."} {
		_, qErr := parseAgyCLIUsageOutput(nil, []byte(stderr), false)
		if qErr == nil || qErr.Code != "ANTIGRAVITY_QUOTA_AUTH_REQUIRED" {
			t.Fatalf("expected ANTIGRAVITY_QUOTA_AUTH_REQUIRED for %q, got %+v", stderr, qErr)
		}
	}

	// 2. Redaction scrubs raw JWT, ya29, 1//, proxy creds, and extra runtime secrets
	sample := "failed with eyJhbGciOiJSUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.sig12345 via http://alice:s3cr3t@10.0.0.1:8080 and custom_secret_token_99"
	clean := sanitizeAgyDiagnosticText(sample, "custom_secret_token_99")
	for _, leaked := range []string{"eyJhbGciOi", "alice:s3cr3t", "custom_secret_token_99"} {
		if strings.Contains(clean, leaked) {
			t.Fatalf("sanitizeAgyDiagnosticText leaked %q in %q", leaked, clean)
		}
	}
}

func TestMacOSAppBundleOAuthDiscoveryAndImportLocal(t *testing.T) {
	p, rt, root := newTestAntigravityPlugin(t)
	ctx := context.Background()

	// 1. 构造典型 macOS Antigravity.app 结构（Contents/Resources/app.asar + language_server_macos_arm）
	appBundle := filepath.Join(root, "Applications", "Antigravity.app")
	resDir := filepath.Join(appBundle, "Contents", "Resources")
	binDir := filepath.Join(resDir, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	wantCID := "123456789012-abcdefghijklmnopqrstuvwx" + ".apps.googleusercontent.com"
	otherCID := "999999999999-zzzzzzzzzzzzzzzzzzzzzzzz" + ".apps.googleusercontent.com"
	badSecret := "GOCSPX" + "-" + strings.Repeat("a", 28)
	wantSecret := "GOCSPX" + "-" + strings.Repeat("b", 28)

	asarPayload := otherCID + strings.Repeat(" ", 8192) + wantCID + " " + proto.AICodeScopeMarker
	if err := os.WriteFile(filepath.Join(resDir, "app.asar"), []byte(asarPayload), 0o600); err != nil {
		t.Fatal(err)
	}
	lsBin := filepath.Join(binDir, "language_server_macos_arm")
	if err := os.WriteFile(lsBin, []byte(otherCID+"\x00"+wantCID+"\x00"+badSecret+"\x00"+wantSecret), 0o755); err != nil {
		t.Fatal(err)
	}

	// 验证 installRootsForOS 在 darwin 下能自动发现 ~/Applications/Antigravity.app 且自定义 .app 路径不被误剥离为父目录
	darwinRoots := installRootsForOS("darwin", root, "", true, nil)
	if len(darwinRoots) != 1 || filepath.Clean(darwinRoots[0]) != filepath.Clean(appBundle) {
		t.Fatalf("expected darwin installRoots=[%s], got %v", appBundle, darwinRoots)
	}
	customRoots := installRootsForOS("darwin", "", "", true, map[string]string{PlatformID: appBundle})
	if len(customRoots) != 1 || filepath.Clean(customRoots[0]) != filepath.Clean(appBundle) {
		t.Fatalf("expected custom .app root=[%s], got %v", appBundle, customRoots)
	}

	// 在当前宿主（可能是 Windows）下通过 CustomClientPaths 指向 .app 目录，端到端验证 resolveOAuthCandidates + ImportLocal
	gs := rt.Repo.GetGlobalSettings(ctx)
	if gs.CustomClientPaths == nil {
		gs.CustomClientPaths = map[string]string{}
	}
	gs.CustomClientPaths[PlatformID] = appBundle
	if err := rt.Repo.SaveGlobalSettings(ctx, gs); err != nil {
		t.Fatalf("SaveGlobalSettings: %v", err)
	}

	var tokenAttempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			tokenAttempts.Add(1)
			_ = r.ParseForm()
			if r.FormValue("client_id") == wantCID && r.FormValue("client_secret") == wantSecret && r.FormValue("refresh_token") == "1//mac-rt-001" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"access_token": "ya29.mac-ok",
					"expires_in":   3600,
				})
				return
			}
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"invalid_client"}`))
		case "/userinfo":
			if r.Header.Get("Authorization") != "Bearer ya29.mac-ok" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"email": "macuser@gmail.com", "name": "Mac User"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	p.TokenURL = srv.URL + "/token"
	p.UserURL = srv.URL + "/userinfo"

	// 写入 ~/.gemini/antigravity-cli/antigravity-oauth-token，验证 CLI 凭据也可被检测与导入
	cliTokPath := p.cliSessionPath()
	if err := os.MkdirAll(filepath.Dir(cliTokPath), 0o700); err != nil {
		t.Fatal(err)
	}
	credJSON := `{"token":{"access_token":"old","refresh_token":"1//mac-rt-001"},"auth_method":"consumer"}`
	if err := os.WriteFile(cliTokPath, []byte(credJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	found, foundPath := p.detectLocalCredential()
	if !found || filepath.Clean(foundPath) != filepath.Clean(cliTokPath) {
		t.Fatalf("expected detectLocalCredential to find CLI session %s, got found=%v path=%q", cliTokPath, found, foundPath)
	}

	cmds, err := p.ImportLocal(ctx, "")
	if err != nil {
		t.Fatalf("ImportLocal from macOS .app OAuth discovery failed: %v", err)
	}
	if len(cmds) != 1 || cmds[0].Identity != "macuser@gmail.com" {
		t.Fatalf("unexpected ImportLocal cmds: %+v", cmds)
	}
	if tokenAttempts.Load() < 2 {
		t.Fatalf("expected secret fallback retry past invalid_client, attempts=%d", tokenAttempts.Load())
	}
}

func TestOAuthDiscoveryFallsBackToAgyCLIAndMultiClientID(t *testing.T) {
	p, _, root := newTestAntigravityPlugin(t)
	ctx := context.Background()

	cid1 := "111111111111-aaaaaaaaaaaaaaaaaaaaaaaa" + ".apps.googleusercontent.com"
	cid2 := "222222222222-bbbbbbbbbbbbbbbbbbbbbbbb" + ".apps.googleusercontent.com"
	sec1 := "GOCSPX" + "-" + strings.Repeat("1", 28)
	sec2 := "GOCSPX" + "-" + strings.Repeat("2", 28)

	agyPath := filepath.Join(root, ".gemini", "bin", "agy")
	if err := os.MkdirAll(filepath.Dir(agyPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(agyPath, []byte(cid1+"\x00"+cid2+"\x00"+sec1+"\x00"+sec2), 0o755); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.FormValue("client_id") == cid2 && r.FormValue("client_secret") == sec2 {
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "ya29.cli-ok", "expires_in": 3600})
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid_client"}`))
	}))
	defer srv.Close()
	p.TokenURL = srv.URL

	tok, code, err := p.refreshToken(ctx, "1//rt-cli")
	if err != nil || code != "" || tok.AccessToken != "ya29.cli-ok" {
		t.Fatalf("expected fallback to ~/.gemini/bin/agy & multi-clientID retry to succeed, got tok=%+v code=%q err=%v", tok, code, err)
	}
}

func TestParseSystemRefreshTokenSupportsBase64AndMacOSRawHex(t *testing.T) {
	rawJSON := "{\n  \"token\": {\"refresh_token\": \"1//mac-hex-rt\"}\n}"
	b64Payload := "go-keyring-base64:" + base64.StdEncoding.EncodeToString([]byte(rawJSON))
	rawHexJSON := hex.EncodeToString([]byte(rawJSON))
	rawHexB64 := hex.EncodeToString([]byte(b64Payload))

	for name, input := range map[string]string{
		"plain":   rawJSON,
		"b64":     b64Payload,
		"hexJSON": rawHexJSON,
		"hexB64":  rawHexB64,
	} {
		if got := parseSystemRefreshToken([]byte(input)); got != "1//mac-hex-rt" {
			t.Fatalf("case %s: expected 1//mac-hex-rt, got %q", name, got)
		}
	}
}

func TestRefreshAccountClassifiesPleaseSignInAndQuotaErrorAsAbnormal(t *testing.T) {
	p, _, root := newTestAntigravityPlugin(t)
	ctx := context.Background()
	fakeBin := filepath.Join(root, "agy.exe")
	_ = os.WriteFile(fakeBin, []byte("fake"), 0o755)
	p.AgyBinaryOverride = fakeBin

	acc := spi.StoredAccount{
		ID: "ag_sign_in", Platform: PlatformID, Identity: "signin@gmail.com", Status: "active",
		CredentialsSealed: p.sealCredentials(Credentials{AccessToken: "at", RefreshToken: "1//rt"}),
	}

	// 1. stderr "Please sign in..." 无 invalid_grant 日志 -> ANTIGRAVITY_QUOTA_AUTH_REQUIRED + RequiresReauth=true
	p.AgyRunner = func(_ context.Context, _ string, args []string, workDir string, _ []string, _ []string) (process.CaptureResult, error) {
		if len(args) > 0 && args[0] == "--version" {
			return process.CaptureResult{ExitCode: 0, Stdout: []byte("agy 1.5.25\n")}, nil
		}
		logPath := filepath.Join(workDir, ".gemini", "antigravity-cli", "cli.log")
		_ = os.WriteFile(logPath, []byte("cache.go:269 Singleflight refresh failed: You are not logged into Antigravity.\n"), 0o600)
		return process.CaptureResult{
			ExitCode: 1,
			Stderr:   []byte("Error: Please sign in to view account usage. Launch the CLI without arguments to sign in."),
		}, nil
	}
	mutAuth, err := p.RefreshAccount(ctx, acc, true)
	if err == nil || mutAuth.RequiresReauth == nil || !*mutAuth.RequiresReauth {
		t.Fatalf("expected RequiresReauth=true on please sign in error, got mut=%+v err=%v", mutAuth, err)
	}
	if mutAuth.QuotaError == nil || *mutAuth.QuotaError != "Error: Please sign in to view account usage. Launch the CLI without arguments to sign in." {
		t.Fatalf("expected original CLI error, got %+v", mutAuth.QuotaError)
	}
	var plAuth Payload
	_ = json.Unmarshal(mutAuth.Payload, &plAuth)
	if plAuth.ErrorReason != "ANTIGRAVITY_QUOTA_AUTH_REQUIRED" {
		t.Fatalf("expected ANTIGRAVITY_QUOTA_AUTH_REQUIRED, got %q", plAuth.ErrorReason)
	}

	// 2. stderr "Please sign in..." 且 cli.log 含 invalid_grant -> 升级为 INVALID_GRANT + disabled
	p.AgyRunner = func(_ context.Context, _ string, args []string, workDir string, _ []string, _ []string) (process.CaptureResult, error) {
		if len(args) > 0 && args[0] == "--version" {
			return process.CaptureResult{ExitCode: 0, Stdout: []byte("agy 1.5.25\n")}, nil
		}
		logPath := filepath.Join(workDir, ".gemini", "antigravity-cli", "cli.log")
		_ = os.WriteFile(logPath, []byte("browser.go:258 token refresh failed: oauth2: \"invalid_grant\" \"Bad Request\"\n"), 0o600)
		return process.CaptureResult{
			ExitCode: 1,
			Stderr:   []byte("Error: Please sign in to view account usage. Launch the CLI without arguments to sign in."),
		}, nil
	}
	mutInvalid, err := p.RefreshAccount(ctx, acc, true)
	if err == nil || mutInvalid.RequiresReauth == nil || !*mutInvalid.RequiresReauth || mutInvalid.Status == nil || *mutInvalid.Status != "disabled" {
		t.Fatalf("expected INVALID_GRANT to mark disabled & RequiresReauth=true, got mut=%+v err=%v", mutInvalid, err)
	}
	if mutInvalid.QuotaError == nil || *mutInvalid.QuotaError != "Error: Please sign in to view account usage. Launch the CLI without arguments to sign in." {
		t.Fatalf("expected original CLI error after log classification, got %+v", mutInvalid.QuotaError)
	}
	var plInvalid Payload
	_ = json.Unmarshal(mutInvalid.Payload, &plInvalid)
	if plInvalid.ErrorReason != "INVALID_GRANT" || plInvalid.QuotaErrorCode != http.StatusForbidden {
		t.Fatalf("expected INVALID_GRANT/403, got %+v", plInvalid)
	}

	// 3. 存量仅含 QuotaError（如旧版 ANTIGRAVITY_QUOTA_CLI_FAILED）且 RequiresReauth=false 的账号，ProjectAccount 归类为 abnormal
	legacyErrAcc := spi.StoredAccount{
		ID: "ag_legacy_err", Platform: PlatformID, Identity: "legacy@gmail.com", Status: "active",
		QuotaError: "Error: Please sign in to view account usage. Launch the CLI without arguments to sign in.",
		Payload:    hostenv.MustMarshalJSON(Payload{ErrorReason: "ANTIGRAVITY_QUOTA_CLI_FAILED"}),
		Quota:      hostenv.MustMarshalJSON(Quota{SubscriptionTier: "FREE", Buckets: []QuotaBucket{{Key: "gemini:weekly", Label: "Gemini · Weekly", Group: "gemini", Period: "weekly", Percentage: 100}}}),
	}
	proj := p.ProjectAccount(legacyErrAcc, time.Now().UnixMilli())
	if proj.Health != "abnormal" || proj.EligibleForAuto || proj.StatusWarning != legacyErrAcc.QuotaError {
		t.Fatalf("expected QuotaError account projected as abnormal and ineligible for auto, got %+v", proj)
	}
}

func TestRefreshAccountUpdatesSubscriptionTierAndModelsViaACPMetadata(t *testing.T) {
	p, _, root := newTestAntigravityPlugin(t)
	ctx := context.Background()
	fakeBin := filepath.Join(root, "agy.exe")
	_ = os.WriteFile(fakeBin, []byte("fake"), 0o755)
	p.AgyBinaryOverride = fakeBin

	var currentTierID atomic.Value
	currentTierID.Store("g1-pro-tier")

	p.AgyRunner = func(_ context.Context, _ string, args []string, workDir string, _ []string, _ []string) (process.CaptureResult, error) {
		if len(args) > 0 && args[0] == "--version" {
			return process.CaptureResult{ExitCode: 0, Stdout: []byte("agy 1.5.25\n")}, nil
		}
		if len(args) > 0 && args[0] == "usage" {
			logPath := filepath.Join(workDir, ".gemini", "antigravity-cli", "cli.log")
			_ = os.WriteFile(logPath, []byte("composite_token_storage.go:12 Using file-based token storage\nserver_oauth.go:99 applyAuthResult: email=upgraded@gmail.com\n"), 0o600)
			out := `{"status":"SUCCESS","command":{"name":"/usage","data":{"groups":[{"buckets":[{"id":"gemini-5h","window":"5h","remaining_fraction":0.95,"reset_time":"2099-01-01T00:00:00Z"},{"id":"3p-weekly","window":"weekly","remaining_fraction":1.0,"reset_time":"2099-01-07T00:00:00Z"}]}]}}}`
			return process.CaptureResult{ExitCode: 0, Stdout: []byte(out)}, nil
		}
		if len(args) >= 2 && args[0] == "-p" && args[1] == "/credits" {
			return process.CaptureResult{ExitCode: 0, Stdout: []byte(`{"status":"SUCCESS","command":{"name":"/credits","data":{"remaining_credits":120}}}`)}, nil
		}
		if len(args) >= 2 && args[0] == "acp" && args[1] == "--stdio" {
			logPath := ""
			for i := 2; i+1 < len(args); i++ {
				if args[i] == "--log-file" {
					logPath = args[i+1]
					break
				}
			}
			expectedLog := filepath.Join(workDir, ".gemini", "antigravity-cli", "cli.log")
			if logPath != expectedLog {
				t.Fatalf("expected acp --log-file %q, got %q (args=%v)", expectedLog, logPath, args)
			}
			_ = os.WriteFile(logPath, []byte("composite_token_storage.go:234 Using file-based token storage because AGY_CLI_FORCE_FILE_TOKEN_STORAGE is set\nserver_oauth.go:221 applyAuthResult: email=upgraded@gmail.com, authMethod=consumer\n"+strings.Repeat("I1210 10:43:59.052330 43 padding_log_line\n", 2000)), 0o600)
			if !verifyAgyCLIProfileIdentity(filepath.Dir(logPath), "upgraded@gmail.com") {
				t.Fatalf("expected verifyAgyCLIProfileIdentity to accept ACP cli.log >64KB")
			}
			tid := currentTierID.Load().(string)
			line1 := `{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":1}}`
			line2 := fmt.Sprintf(`{"jsonrpc":"2.0","id":2,"result":{"sessionId":"s1","models":{"availableModels":[{"modelId":"gemini-4-hydrogen-high","name":"Gemini 4 Hydrogen (High)"},{"modelId":"claude-opus-5-5-high","name":"Claude Opus 5.5 (High)"}]},"_meta":{"antigravity":{"tier":{"id":%q,"name":"Google AI"}}}}}`, tid)
			return process.CaptureResult{ExitCode: 0, Stdout: []byte(line1 + "\n" + line2 + "\n")}, nil
		}
		return process.CaptureResult{ExitCode: 1}, nil
	}

	acc := spi.StoredAccount{
		ID: "ag_upgrade", Platform: PlatformID, Identity: "upgraded@gmail.com",
		CredentialsSealed: p.sealCredentials(Credentials{AccessToken: "at", RefreshToken: "1//rt"}),
		Quota: hostenv.MustMarshalJSON(Quota{
			SubscriptionTier: "FREE",
			TierID:           "free-tier",
			Buckets:          []QuotaBucket{{Key: "gemini:weekly", Label: "Gemini · Weekly", Group: "gemini", Period: "weekly", Percentage: 100}},
		}),
	}

	// 1. FREE 升级为 PRO：手动刷新卡片必须同步更新 SubscriptionTier/TierID/Models/Credits 与 ProjectAccount.PlanLabel
	mutPro, err := p.RefreshAccount(ctx, acc, true)
	if err != nil {
		t.Fatalf("RefreshAccount PRO upgrade failed: %v", err)
	}
	var qPro Quota
	if err := json.Unmarshal(mutPro.Quota, &qPro); err != nil {
		t.Fatalf("unmarshal PRO quota: %v", err)
	}
	if qPro.SubscriptionTier != "PRO" || qPro.TierID != "g1-pro-tier" || len(qPro.Models) != 2 || len(qPro.Credits) != 1 || qPro.Credits[0].Amount != "120" {
		t.Fatalf("expected PRO tier, 2 models, 120 credits, got %+v", qPro)
	}
	if qPro.Models[0].Percentage != 95 || qPro.Models[1].Percentage != 100 {
		t.Fatalf("expected model percentages aligned to pool buckets (95/100), got %+v", qPro.Models)
	}
	acc.Quota = mutPro.Quota
	acc.Payload = mutPro.Payload
	if proj := p.ProjectAccount(acc, time.Now().UnixMilli()); proj.PlanLabel != "PRO" || proj.TierKey != "PRO" {
		t.Fatalf("expected ProjectAccount PlanLabel=PRO TierKey=PRO, got %+v", proj)
	}

	// 2. 继续升级为 ULTRA 5X：再次刷新立即可见 ULTRA 5X
	currentTierID.Store("g1-ultra-lite-tier")
	mutUltra, err := p.RefreshAccount(ctx, acc, true)
	if err != nil {
		t.Fatalf("RefreshAccount ULTRA 5X upgrade failed: %v", err)
	}
	acc.Quota = mutUltra.Quota
	if proj := p.ProjectAccount(acc, time.Now().UnixMilli()); proj.PlanLabel != "ULTRA 5X" {
		t.Fatalf("expected ProjectAccount PlanLabel=ULTRA 5X, got %+v", proj)
	}

	// 3. 当 tier.id 不含标准关键词时，回退解析 tier.name
	if meta := parseAGACPSessionNewOutput([]byte(`{"jsonrpc":"2.0","id":2,"result":{"_meta":{"antigravity":{"tier":{"id":"custom-tier-1","name":"Google AI Pro"}}}}}`)); meta == nil || meta.SubscriptionTier != "PRO" || meta.TierID != "custom-tier-1" {
		t.Fatalf("expected fallback to tier.name PRO, got %+v", meta)
	}
}

func TestIngestChangedPathsDetectsInPlaceTailGenMetadataUpdate(t *testing.T) {
	root := t.TempDir()
	convDir := filepath.Join(root, ".gemini", "antigravity", "conversations")
	if err := os.MkdirAll(convDir, 0o755); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(convDir, "conv-tail.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, stmt := range []string{
		`CREATE TABLE steps (idx INTEGER PRIMARY KEY, step_type INTEGER, status INTEGER, metadata BLOB)`,
		`CREATE TABLE gen_metadata (idx INTEGER PRIMARY KEY, data BLOB)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}

	encodeBytes := func(field int, val []byte) []byte {
		var b []byte
		tag := uint64((field << 3) | 2)
		for tag >= 0x80 {
			b = append(b, byte(tag)|0x80)
			tag >>= 7
		}
		b = append(b, byte(tag))
		l := uint64(len(val))
		for l >= 0x80 {
			b = append(b, byte(l)|0x80)
			l >>= 7
		}
		b = append(b, byte(l))
		return append(b, val...)
	}
	encodeVarintField := func(field int, val uint64) []byte {
		var b []byte
		tag := uint64(field << 3)
		for tag >= 0x80 {
			b = append(b, byte(tag)|0x80)
			tag >>= 7
		}
		b = append(b, byte(tag))
		for val >= 0x80 {
			b = append(b, byte(val)|0x80)
			val >>= 7
		}
		return append(b, byte(val))
	}
	buildGenBlob := func(inTok, outTok uint64) []byte {
		var usage []byte
		if inTok > 0 {
			usage = append(usage, encodeVarintField(2, inTok)...)
		}
		if outTok > 0 {
			usage = append(usage, encodeVarintField(3, outTok)...)
		}
		reqEntry := append(encodeBytes(1, []byte("request_id")), encodeBytes(2, []byte("req-tail-1"))...)
		var chat []byte
		chat = append(chat, encodeBytes(21, []byte("gemini-4-hydrogen-high"))...)
		chat = append(chat, encodeBytes(4, usage)...)
		chat = append(chat, encodeBytes(20, reqEntry)...)
		var gen []byte
		gen = append(gen, encodeBytes(1, chat)...)
		gen = append(gen, encodeVarintField(2, 0)...)
		return gen
	}

	if _, err := db.Exec(`INSERT INTO steps(idx, step_type, status, metadata) VALUES (0, 1, 2, X'')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO gen_metadata(idx, data) VALUES (0, ?)`, buildGenBlob(0, 0)); err != nil {
		t.Fatal(err)
	}

	scanner := convdb.NewScanner(root, filepath.Join(root, "cache"), true)
	defer scanner.CloseAllROConns()

	nowMs := time.Now().UnixMilli()
	new1, _, _, _ := scanner.IngestChangedPaths([]string{dbPath}, nowMs)
	if len(new1) != 1 || new1[0].InputTokens != 0 {
		t.Fatalf("expected initial 0-token event, got %+v", new1)
	}

	// 模拟流式回合完成时在同 idx=0 原地补写 Token
	if _, err := db.Exec(`UPDATE gen_metadata SET data = ? WHERE idx = 0`, buildGenBlob(411000, 3000)); err != nil {
		t.Fatal(err)
	}
	new2, _, _, _ := scanner.IngestChangedPaths([]string{dbPath}, nowMs+1000)
	if len(new2) != 1 || new2[0].InputTokens != 411000 || new2[0].OutputTokens != 3000 {
		t.Fatalf("expected updated tail gen_metadata tokens (411000/3000), got %+v", new2)
	}
	cachedSnap := scanner.CachedSnapshot()
	if len(cachedSnap) != 1 || cachedSnap[0].InputTokens != 411000 {
		t.Fatalf("expected scanner.cached updated in-place, got %+v", cachedSnap)
	}
}

func TestAntigravityQuotaOnlyRefreshPersistentHomeAndDefaultPollingOff(t *testing.T) {
	p, rt, root := newTestAntigravityPlugin(t)
	ctx := context.Background()

	fakeBin := filepath.Join(root, "agy.exe")
	_ = os.WriteFile(fakeBin, []byte("fake"), 0o755)
	p.AgyBinaryOverride = fakeBin

	var seenWorkDirs []string
	var acpCalls, creditsCalls, usageCalls atomic.Int32
	var seenClientInfo bool
	p.AgyRunner = func(_ context.Context, _ string, args []string, workDir string, _ []string, _ []string) (process.CaptureResult, error) {
		if len(args) > 0 && args[0] == "--version" {
			return process.CaptureResult{ExitCode: 0, Stdout: []byte("agy 1.5.25\n")}, nil
		}
		if len(args) > 0 && args[0] == "usage" {
			usageCalls.Add(1)
			seenWorkDirs = append(seenWorkDirs, workDir)
			logPath := filepath.Join(workDir, ".gemini", "antigravity-cli", "cli.log")
			_ = os.WriteFile(logPath, []byte("composite_token_storage.go:12 Using file-based token storage\nserver_oauth.go:99 applyAuthResult: email=safe@gmail.com\n"), 0o600)
			// 验证首次运行后的持久状态文件会保留至下次运行，不会被清空目录
			_ = os.WriteFile(filepath.Join(workDir, ".gemini", "antigravity-cli", "state-marker"), []byte("keep"), 0o600)
			out := `{"status":"SUCCESS","command":{"name":"/usage","data":{"groups":[{"buckets":[{"id":"gemini-5h","window":"5h","remaining_fraction":0.90,"reset_time":"2099-01-01T00:00:00Z"}]}]}}}`
			return process.CaptureResult{ExitCode: 0, Stdout: []byte(out)}, nil
		}
		if len(args) >= 2 && args[0] == "-p" && args[1] == "/credits" {
			creditsCalls.Add(1)
			return process.CaptureResult{ExitCode: 0, Stdout: []byte(`{"status":"SUCCESS","command":{"name":"/credits","data":{"remaining_credits":77}}}`)}, nil
		}
		if len(args) >= 2 && args[0] == "acp" && args[1] == "--stdio" {
			acpCalls.Add(1)
			return process.CaptureResult{ExitCode: 1}, nil
		}
		return process.CaptureResult{ExitCode: 1}, nil
	}

	acc := spi.StoredAccount{
		ID: "ag_safe_1", Platform: PlatformID, Identity: "safe@gmail.com",
		CredentialsSealed: p.sealCredentials(Credentials{AccessToken: "at", RefreshToken: "1//rt"}),
		Quota: hostenv.MustMarshalJSON(Quota{
			SubscriptionTier: "PRO",
			UpdatedAt:        time.Now().UnixMilli(),
			Buckets:          []QuotaBucket{{Key: "gemini:5h", Group: "gemini", Period: "5h", Percentage: 100}},
		}),
	}

	// 1. QuotaOnlyRefresh (即使 force=true，如「全部刷新」) 绝不触发 ACP 或 /credits
	if _, err := p.RefreshAccount(spi.WithQuotaOnlyRefresh(ctx), acc, true); err != nil {
		t.Fatalf("WithQuotaOnlyRefresh failed: %v", err)
	}
	// 60s 内存缓存命中：紧接的 force=false 不应再调 CLI
	if _, err := p.RefreshAccount(ctx, acc, false); err != nil {
		t.Fatalf("cached non-force RefreshAccount failed: %v", err)
	}
	if usageCalls.Load() != 1 {
		t.Fatalf("expected 60s cache hit on immediate force=false, got usageCalls=%d", usageCalls.Load())
	}
	// 绕过内存缓存后再次执行 force=false：仍绝不触发 ACP 或 /credits
	p.cacheMu.Lock()
	delete(p.qCache, acc.Identity)
	p.cacheMu.Unlock()
	if _, err := p.RefreshAccount(ctx, acc, false); err != nil {
		t.Fatalf("non-force RefreshAccount failed: %v", err)
	}
	if usageCalls.Load() != 2 || acpCalls.Load() != 0 || creditsCalls.Load() != 0 {
		t.Fatalf("expected 2 usage calls and 0 acp/credits calls, got usage=%d acp=%d credits=%d",
			usageCalls.Load(), acpCalls.Load(), creditsCalls.Load())
	}

	// 2. 两次执行复用同一持久化账号隔离 HOME 目录，且每次运行前自动清理旧 cli.log
	if len(seenWorkDirs) != 2 || seenWorkDirs[0] != seenWorkDirs[1] || !strings.Contains(filepath.ToSlash(seenWorkDirs[0]), "/agy_profiles/") {
		t.Fatalf("expected persistent per-account agy_profiles dir reused across runs, got %v", seenWorkDirs)
	}
	if _, err := os.Stat(filepath.Join(seenWorkDirs[0], ".gemini", "antigravity-cli", "state-marker")); err != nil {
		t.Fatalf("expected persistent CLI profile state preserved across runs: %v", err)
	}

	// 3. ACP initialize 载荷严禁包含 clientInfo（既不冒充 Zed，也不暴露自定义名称）
	stdinBytes := agcli.BuildACPProbeStdin(seenWorkDirs[0])
	if strings.Contains(string(stdinBytes), "clientInfo") {
		seenClientInfo = true
	}
	if seenClientInfo {
		t.Fatalf("expected ACP initialize payload to omit clientInfo, got: %s", string(stdinBytes))
	}

	// 4. 默认 BackgroundPoolRefresh=false：后台/活跃/前台巡检与重置核验全部跳过，仅手动刷新允许
	nowMs := time.Now().UnixMilli()
	staleAcc := acc
	staleAcc.LastRefreshedAt = nowMs - 2*3600*1000
	if DefaultSettings().BackgroundPoolRefresh {
		t.Fatalf("expected BackgroundPoolRefresh default false")
	}
	for _, src := range []string{spi.RefreshSourceBackground, spi.RefreshSourceActiveOnly, spi.RefreshSourceForeground} {
		if p.ShouldAutoRefreshAccount(spi.WithAutoRefreshSource(ctx, src), staleAcc, false) {
			t.Fatalf("expected source=%s blocked when BackgroundPoolRefresh=false", src)
		}
	}
	if !p.ShouldAutoRefreshAccount(spi.WithAutoRefreshSource(ctx, spi.RefreshSourceManualAll), staleAcc, true) {
		t.Fatalf("expected manual_all force=true allowed")
	}
	expiredAcc := staleAcc
	expiredAcc.Quota = hostenv.MustMarshalJSON(Quota{
		Buckets: []QuotaBucket{{Key: "gemini:5h", Group: "gemini", Period: "5h", Percentage: 40, ResetAt: nowMs - 60_000}},
	})
	if _, _, due := p.FindResetDueWindow(ctx, expiredAcc, nowMs, 20_000); due {
		t.Fatalf("expected FindResetDueWindow disabled when BackgroundPoolRefresh=false")
	}

	// 5. 为 Antigravity 单独开启前台/定时/到期核验后：受 60m 后台 / 15m 前台节拍、且自动跳过 100% 满额闲置备用号
	_, _ = rt.Repo.UpdateGlobalSettings(ctx, func(gs *spi.GlobalAISettings) {
		if gs.PlatformStrategies == nil {
			gs.PlatformStrategies = make(map[string]spi.PlatformQuotaStrategyEntry)
		}
		strat := spi.DefaultGlobalAISettings().RefreshStrategy
		strat.Mode = "custom"
		strat.ForegroundRefreshEnabled = true
		strat.ActiveRefreshMinutes = 15
		strat.AutoRefreshMinutes = 60
		strat.ResetDueAutoVerify = true
		strat.PlatformAutoRefresh = map[string]bool{PlatformID: true}
		gs.PlatformStrategies[PlatformID] = spi.PlatformQuotaStrategyEntry{
			Strategy:    strat,
			PricingMode: "standard",
		}
	})
	recentAcc := acc
	recentAcc.LastRefreshedAt = nowMs - 20*60*1000
	if p.ShouldAutoRefreshAccount(spi.WithAutoRefreshSource(ctx, spi.RefreshSourceBackground), recentAcc, false) {
		t.Fatalf("expected <60m cooldown in background even when BackgroundPoolRefresh=true")
	}
	// 满额 100% 且 2h 前刚刷新的闲置号 -> 12h 内跳过
	if p.ShouldAutoRefreshAccount(spi.WithAutoRefreshSource(ctx, spi.RefreshSourceBackground), staleAcc, false) {
		t.Fatalf("expected idle 100%% standby account skipped within 12h")
	}
	// 非满额 (<100%) 且超过 60m -> 允许刷新
	partialAcc := staleAcc
	partialAcc.Quota = hostenv.MustMarshalJSON(Quota{
		Buckets: []QuotaBucket{{Key: "gemini:5h", Group: "gemini", Period: "5h", Percentage: 40, ResetAt: nowMs - 60_000}},
	})
	if !p.ShouldAutoRefreshAccount(spi.WithAutoRefreshSource(ctx, spi.RefreshSourceBackground), partialAcc, false) {
		t.Fatalf("expected non-100%% account past 60m allowed when BackgroundPoolRefresh=true")
	}
	if _, _, due := p.FindResetDueWindow(ctx, expiredAcc, nowMs, 20_000); !due {
		t.Fatalf("expected FindResetDueWindow enabled when BackgroundPoolRefresh=true")
	}

	// 6. 串行并发上限与防风控间隔声明，以及 OAuth token 最小刷新余量 (120s) 与无伪装 UA
	if p.RefreshMaxConcurrency() != 1 {
		t.Fatalf("expected RefreshMaxConcurrency=1, got %d", p.RefreshMaxConcurrency())
	}
	minJ, maxJ := p.RefreshSpacingMs()
	if minJ < 2000 || maxJ < minJ {
		t.Fatalf("expected conservative RefreshSpacingMs >= 2000ms, got (%d, %d)", minJ, maxJ)
	}
	var gotUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA = r.Header.Get("User-Agent")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "ya29.fresh", "expires_in": 3600})
	}))
	defer srv.Close()
	p.TokenURL = srv.URL
	p.OAuthClientID = "cid"
	p.OAuthClientSecret = "csec"
	// 距过期还有 5 分钟 (>120s)：直接复用旧 accessToken，不发 OAuth HTTP 请求
	at, _, _, _, err := p.ensureFreshToken(ctx, acc, Payload{TokenExpirySec: time.Now().Unix() + 300}, Credentials{AccessToken: "ya29.reused", RefreshToken: "1//rt"})
	if err != nil || at != "ya29.reused" || gotUA != "" {
		t.Fatalf("expected token with >120s remaining reused with 0 HTTP calls, got at=%q ua=%q err=%v", at, gotUA, err)
	}
	// 已过期时刷一次，且不再发送伪造 Antigravity/VSCode User-Agent
	_, _, _, _, err = p.ensureFreshToken(ctx, acc, Payload{TokenExpirySec: time.Now().Unix() - 10}, Credentials{AccessToken: "ya29.old", RefreshToken: "1//rt"})
	if err != nil || strings.Contains(strings.ToLower(gotUA), "antigravity") || strings.Contains(strings.ToLower(gotUA), "vscode") {
		t.Fatalf("expected no spoofed vscode/antigravity UA on token refresh, got ua=%q err=%v", gotUA, err)
	}
}

type agTestRPCReg struct {
	handlers map[string]func(context.Context, json.RawMessage) (any, error)
}

func (r *agTestRPCReg) Register(method string, fn func(context.Context, json.RawMessage) (any, error)) {
	r.handlers[method] = fn
}
func (r *agTestRPCReg) RegisterHTTPHandler(_ string, _ http.HandlerFunc) {}
func (r *agTestRPCReg) CheckAuth(_ *http.Request) bool                   { return true }
func (r *agTestRPCReg) BaseURL() string                                  { return "http://127.0.0.1:0" }
func (r *agTestRPCReg) AllowCORSHeaders(_ ...string)                     {}

func TestAntigravityRuntimeEndToEndPollingOffAndRefreshAllUsageOnly(t *testing.T) {
	p, rt, root := newTestAntigravityPlugin(t)
	ctx := context.Background()

	fakeBin := filepath.Join(root, "agy.exe")
	_ = os.WriteFile(fakeBin, []byte("fake"), 0o755)
	p.AgyBinaryOverride = fakeBin

	var usageCalls, acpCalls, creditsCalls atomic.Int32
	readProfileEmail := func(workDir string) string {
		raw, err := os.ReadFile(filepath.Join(workDir, ".gemini", "antigravity-cli", agCLISessionFileName))
		if err != nil {
			return "unknown@gmail.com"
		}
		var doc map[string]any
		_ = json.Unmarshal(raw, &doc)
		if em, ok := doc["id_token_email"].(string); ok && em != "" {
			return em
		}
		return "unknown@gmail.com"
	}
	p.AgyRunner = func(_ context.Context, _ string, args []string, workDir string, _ []string, _ []string) (process.CaptureResult, error) {
		if len(args) > 0 && args[0] == "--version" {
			return process.CaptureResult{ExitCode: 0, Stdout: []byte("agy 1.5.25\n")}, nil
		}
		if len(args) > 0 && args[0] == "usage" {
			usageCalls.Add(1)
			em := readProfileEmail(workDir)
			logPath := filepath.Join(workDir, ".gemini", "antigravity-cli", "cli.log")
			_ = os.WriteFile(logPath, []byte("composite_token_storage.go:12 Using file-based token storage\nserver_oauth.go:99 applyAuthResult: email="+em+"\n"), 0o600)
			out := `{"status":"SUCCESS","command":{"name":"/usage","data":{"groups":[{"buckets":[{"id":"gemini-5h","window":"5h","remaining_fraction":0.75,"reset_time":"2099-01-01T00:00:00Z"}]}]}}}`
			return process.CaptureResult{ExitCode: 0, Stdout: []byte(out)}, nil
		}
		if len(args) >= 2 && args[0] == "-p" && args[1] == "/credits" {
			creditsCalls.Add(1)
			return process.CaptureResult{ExitCode: 0, Stdout: []byte(`{"status":"SUCCESS","command":{"name":"/credits","data":{"remaining_credits":88}}}`)}, nil
		}
		if len(args) >= 2 && args[0] == "acp" && args[1] == "--stdio" {
			acpCalls.Add(1)
			em := readProfileEmail(workDir)
			logPath := filepath.Join(workDir, ".gemini", "antigravity-cli", "cli.log")
			_ = os.WriteFile(logPath, []byte("composite_token_storage.go:12 Using file-based token storage\nserver_oauth.go:99 applyAuthResult: email="+em+"\n"), 0o600)
			l1 := `{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":1}}`
			l2 := `{"jsonrpc":"2.0","id":2,"result":{"sessionId":"s1","models":{"availableModels":[{"modelId":"gemini-4-hydrogen-high","name":"Gemini 4 Hydrogen (High)"}]},"_meta":{"antigravity":{"tier":{"id":"g1-pro-tier","name":"Google AI Pro"}}}}}`
			return process.CaptureResult{ExitCode: 0, Stdout: []byte(l1 + "\n" + l2 + "\n")}, nil
		}
		return process.CaptureResult{ExitCode: 1}, nil
	}

	_, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "ag_e2e_1", Platform: PlatformID, Identity: "e2e1@gmail.com", SetActive: true,
		CredentialsSealed: p.sealCredentials(Credentials{AccessToken: "at", RefreshToken: "1//rt1"}),
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "ag_e2e_2", Platform: PlatformID, Identity: "e2e2@gmail.com",
		CredentialsSealed: p.sealCredentials(Credentials{AccessToken: "at2", RefreshToken: "1//rt2"}),
	})
	if err != nil {
		t.Fatal(err)
	}

	reg := &agTestRPCReg{handlers: make(map[string]func(context.Context, json.RawMessage) (any, error))}
	// 适配 runtime.RegisterRPC 接口 (contract.RPCRegistrar)
	rt.RegisterRPC(&agContractAdapter{reg}, runtime.RPCDeps{})

	// 1. 默认关闭后台全池巡检与切回前台刷新：均产生 0 次 CLI 调用
	rt.Automation.RefreshAllBackground(ctx)
	rt.Automation.RefreshActiveAccountsOnly(ctx)
	if _, err := reg.handlers["ai.refreshActiveOnForeground"](ctx, json.RawMessage(`{"scope":"all"}`)); err != nil {
		t.Fatalf("ai.refreshActiveOnForeground: %v", err)
	}
	if usageCalls.Load() != 0 || acpCalls.Load() != 0 || creditsCalls.Load() != 0 {
		t.Fatalf("expected 0 CLI calls during default background/foreground cycles, got usage=%d acp=%d credits=%d",
			usageCalls.Load(), acpCalls.Load(), creditsCalls.Load())
	}

	// 2. 点击「全部刷新」(ai.refreshAll)：仅走 agy usage --json，0 ACP / 0 credits
	if _, err := reg.handlers["ai.refreshAll"](ctx, json.RawMessage(`{"scope":"antigravity"}`)); err != nil {
		t.Fatalf("ai.refreshAll: %v", err)
	}
	rt.BackgroundWG().Wait()
	if usageCalls.Load() != 2 || acpCalls.Load() != 0 || creditsCalls.Load() != 0 {
		t.Fatalf("expected ai.refreshAll to run 2 usage calls with 0 acp/credits, got usage=%d acp=%d credits=%d",
			usageCalls.Load(), acpCalls.Load(), creditsCalls.Load())
	}

	// 3. 单卡手动刷新 (ai.refreshAccount)：同步更新 Tier、模型列表与 Credits
	if _, err := reg.handlers["ai.refreshAccount"](ctx, json.RawMessage(`{"platform":"antigravity","id":"ag_e2e_1","force":true}`)); err != nil {
		t.Fatalf("ai.refreshAccount: %v", err)
	}
	rt.BackgroundWG().Wait()
	if usageCalls.Load() != 3 || acpCalls.Load() != 1 || creditsCalls.Load() != 1 {
		t.Fatalf("expected single-card manual refresh to run usage+acp+credits, got usage=%d acp=%d credits=%d",
			usageCalls.Load(), acpCalls.Load(), creditsCalls.Load())
	}
	got, _, _ := rt.Repo.GetAccount(ctx, PlatformID, "ag_e2e_1")
	q := decodeQuota(got)
	if q == nil || q.SubscriptionTier != "PRO" || len(q.Models) != 1 || len(q.Credits) != 1 || q.Credits[0].Amount != "88" {
		t.Fatalf("expected PRO tier + 1 model + 88 credits after single-card manual refresh, got %+v", q)
	}
}

func TestMatchesDarwinTargetProcHandlesCustomBundleAndExcludesIsolatedInstances(t *testing.T) {
	customPrefix := darwinCustomBundlePrefix("/Users/dev/Apps/Antigravity Beta.app")
	if customPrefix != "/users/dev/apps/antigravity beta.app/" {
		t.Fatalf("unexpected custom bundle prefix: %q", customPrefix)
	}
	if !matchesDarwinTargetProc(process.ProcessSnapshotEntry{
		Exe:     "/Applications/Antigravity.app/Contents/MacOS/Electron",
		Cmdline: "/Applications/Antigravity.app/Contents/MacOS/Electron --remote-debugging-port=0",
	}, "desktop", "") {
		t.Fatal("expected standard Antigravity.app process to match desktop target")
	}
	if !matchesDarwinTargetProc(process.ProcessSnapshotEntry{
		Exe:     "/Users/dev/Apps/Antigravity Beta.app/Contents/MacOS/Electron",
		Cmdline: "/Users/dev/Apps/Antigravity Beta.app/Contents/MacOS/Electron",
	}, "desktop", customPrefix) {
		t.Fatal("expected custom .app bundle process to match desktop target")
	}
	if matchesDarwinTargetProc(process.ProcessSnapshotEntry{
		Exe:     "/Applications/Antigravity.app/Contents/MacOS/Electron",
		Cmdline: "/Applications/Antigravity.app/Contents/MacOS/Electron --user-data-dir=/Users/dev/Library/Application Support/MoteHalo/ai_instances/inst1",
	}, "desktop", customPrefix) {
		t.Fatal("expected isolated /ai_instances/ process not to match main desktop target")
	}
}

func TestParseAgyCLIUsageOutputRoundsPercentageHalfUp(t *testing.T) {
	raw := []byte(`{
		"status": "SUCCESS",
		"command": {
			"name": "/usage",
			"data": {
				"groups": [{
					"buckets": [
						{"id": "gemini-carbon-5h", "window": "5h", "remaining_fraction": 0.1666, "reset_time": "2099-01-01T00:00:00Z"},
						{"id": "gemini-carbon-weekly", "window": "weekly", "remaining_fraction": 0.478, "reset_time": "2099-01-07T00:00:00Z"}
					]
				}]
			}
		}
	}`)
	q, qErr := parseAgyCLIUsageOutput(raw, nil, true)
	if qErr != nil || q == nil || len(q.Buckets) != 2 {
		t.Fatalf("parseAgyCLIUsageOutput failed: q=%+v err=%+v", q, qErr)
	}
	if q.Buckets[0].Percentage != 17 || q.Buckets[1].Percentage != 48 {
		t.Fatalf("expected half-up rounded percentages 17%%/48%%, got %d%%/%d%%", q.Buckets[0].Percentage, q.Buckets[1].Percentage)
	}
}

type agContractAdapter struct {
	inner *agTestRPCReg
}

func (a *agContractAdapter) Register(method string, handler contract.HandlerFunc) {
	a.inner.Register(method, func(ctx context.Context, params json.RawMessage) (any, error) {
		return handler(ctx, params)
	})
}
func (a *agContractAdapter) RegisterHTTPHandler(p string, h http.HandlerFunc) {
	a.inner.RegisterHTTPHandler(p, h)
}
func (a *agContractAdapter) CheckAuth(r *http.Request) bool { return a.inner.CheckAuth(r) }
func (a *agContractAdapter) BaseURL() string              { return a.inner.BaseURL() }
func (a *agContractAdapter) AllowCORSHeaders(h ...string) { a.inner.AllowCORSHeaders(h...) }
