package codex

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/runtime"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/persistence"
)

func TestCodexAutoGuardFEFOResetRecoveryAndPreGuardBoundary(t *testing.T) {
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

	nowMs := int64(1_800_000_000_000)
	nowT := time.UnixMilli(nowMs).UTC()

	_ = rt.Repo.SavePlatformSettings(ctx, PlatformID, hostenv.MustMarshalJSON(Settings{
		AutoSwitch: AutoSwitchConfig{
			AutoSwitchEnabled:  true,
			PrimaryThreshold:   15,
			SecondaryThreshold: 10,
			ScopeMode:          "all",
			SelectionStrategy:  spi.AutoSwitchStrategyFEFO,
		},
	}))

	// 1. 活跃号 5h=5%、7d=100%（综合分 38.25）；候选 c_low_win 5h=40%、7d=30%（综合分 36.5 < 38.25）也必须被纳入合法候选！
	//    同时验证候选 c_reset_due（旧快照 5h=0%，但 HourlyResetAt 已过期）自动恢复为 100%，
	//    且正在倒计时 1h 后重置的 c_tick_1h 在 FEFO 下优先于 4h 后重置的 c_tick_4h 和未倒计时的 c_reset_due。
	active := spi.StoredAccount{
		ID: "c_active", Platform: PlatformID,
		Payload: hostenv.MustMarshalJSON(Payload{AuthMode: "oauth", SubscriptionActiveUntil: nowT.Add(18 * 24 * time.Hour).Format(time.RFC3339)}),
		Quota:   hostenv.MustMarshalJSON(Quota{HourlyPresent: true, HourlyPercentage: 5, WeeklyPresent: true, WeeklyPercentage: 100}),
	}
	cLowWin := spi.StoredAccount{
		ID: "c_low_win", Platform: PlatformID,
		Payload: hostenv.MustMarshalJSON(Payload{AuthMode: "oauth", SubscriptionActiveUntil: nowT.Add(20 * 24 * time.Hour).Format(time.RFC3339)}),
		Quota:   hostenv.MustMarshalJSON(Quota{HourlyPresent: true, HourlyPercentage: 40, WeeklyPresent: true, WeeklyPercentage: 30}),
	}
	cResetDue := spi.StoredAccount{
		ID: "c_reset_due", Platform: PlatformID,
		Payload: hostenv.MustMarshalJSON(Payload{AuthMode: "oauth", SubscriptionActiveUntil: nowT.Add(9 * 24 * time.Hour).Format(time.RFC3339)}),
		Quota:   hostenv.MustMarshalJSON(Quota{HourlyPresent: true, HourlyPercentage: 0, HourlyResetAt: nowMs - 5000, WeeklyPresent: true, WeeklyPercentage: 95}),
	}
	cTick4h := spi.StoredAccount{
		ID: "c_tick_4h", Platform: PlatformID,
		Payload: hostenv.MustMarshalJSON(Payload{AuthMode: "oauth", SubscriptionActiveUntil: nowT.Add(18 * 24 * time.Hour).Format(time.RFC3339)}),
		Quota:   hostenv.MustMarshalJSON(Quota{HourlyPresent: true, HourlyPercentage: 100, HourlyResetAt: nowMs + 4*3600*1000, WeeklyPresent: true, WeeklyPercentage: 99}),
	}
	cTick1h := spi.StoredAccount{
		ID: "c_tick_1h", Platform: PlatformID,
		Payload: hostenv.MustMarshalJSON(Payload{AuthMode: "oauth", SubscriptionActiveUntil: nowT.Add(18 * 24 * time.Hour).Format(time.RFC3339)}),
		Quota:   hostenv.MustMarshalJSON(Quota{HourlyPresent: true, HourlyPercentage: 93, HourlyResetAt: nowMs + 1*3600*1000, WeeklyPresent: true, WeeklyPercentage: 99}),
	}

	dec := plug.EvaluateAutoGuard(ctx, []spi.StoredAccount{active, cLowWin, cResetDue, cTick4h, cTick1h}, "c_active", nowMs)
	if !dec.ShouldSwitch || dec.CandidateID != "c_tick_1h" {
		t.Fatalf("expected FEFO to pick c_tick_1h first, got %+v", dec)
	}
	if len(dec.CandidateIDs) != 4 || dec.CandidateIDs[1] != "c_tick_4h" || dec.CandidateIDs[2] != "c_reset_due" || dec.CandidateIDs[3] != "c_low_win" {
		t.Fatalf("unexpected ranked Codex CandidateIDs: %v", dec.CandidateIDs)
	}

	// 2. 验证 NeedsLowQuotaPreGuardVerify 在恰好跌到 == 阈值(15%) 时即刻触发远端核验（修复原 < 边界漏判）
	remoteAnchor := 22
	exactThresholdAcc := spi.StoredAccount{
		ID: "c_exact", Platform: PlatformID,
		Payload: hostenv.MustMarshalJSON(Payload{AuthMode: "oauth"}),
		Quota: hostenv.MustMarshalJSON(Quota{
			HourlyPresent:          true,
			HourlyPercentage:       15,
			HourlyRemotePercentage: &remoteAnchor,
			HourlyLive:             &spi.LiveQuotaWindowMeta{Projected: true},
		}),
	}
	if _, needed := plug.NeedsLowQuotaPreGuardVerify(ctx, exactThresholdAcc, nowMs); !needed {
		t.Fatalf("expected NeedsLowQuotaPreGuardVerify true when projected pct == threshold (15%%)")
	}
}

func TestCodexTaskAutoResumeCaptureAndDualModeDispatch(t *testing.T) {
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

	// 1. 写入活跃未完结（带 account_scoped=true）rollout 文件，验证精确捕获上下文
	sessDir := filepath.Join(dir, ".codex", "sessions")
	_ = os.MkdirAll(sessDir, 0o700)
	rollout := strings.Join([]string{
		`{"type":"session_meta","payload":{"id":"thr-123456","cwd":"D:\\proj\\app","account_scoped":true}}`,
		`{"type":"event_msg","payload":{"type":"user_message","message":"重构自动切号引擎并跑全量单测"}}`,
		`{"type":"event_msg","payload":{"type":"agent_message","message":"已完成 SPI 定义，准备修改调度器"}}`,
		`{"type":"event_msg","payload":{"type":"turn_aborted","reason":"rate_limit_reached"}}`,
	}, "\n") + "\n"
	rollPath := filepath.Join(sessDir, "rollout-2026-12-08.jsonl")
	_ = os.WriteFile(rollPath, []byte(rollout), 0o600)

	captured, ok := plug.CaptureActiveTaskContext(ctx, time.Now().UnixMilli())
	if !ok || captured == nil || captured.SessionID != "thr-123456" || !captured.AccountScoped || captured.WorkspaceDir != `D:\proj\app` {
		t.Fatalf("unexpected captured codex task context: ok=%v ctx=%+v", ok, captured)
	}

	// 2. 验证 account_scoped=true 在 auto 模式下自动走 handoff_relay（codex exec --cd ...）
	attachFakeCodexCLI(plug, "0.174.0", nil)
	var gotArgs []string
	var gotDetached bool
	plug.TaskResumeRunner = func(_ context.Context, _ string, args []string, _ string, detached bool) (string, error) {
		gotArgs = append([]string(nil), args...)
		gotDetached = detached
		return "PID=4242", nil
	}
	res := plug.ResumeInterruptedTask(ctx, captured, spi.TaskResumeOptions{Mode: spi.TaskResumeModeAuto, IncludeGitStatus: false})
	if !res.Succeeded || res.Mode != "handoff_relay" || !gotDetached || len(gotArgs) < 3 || gotArgs[0] != "exec" || gotArgs[1] != "--cd" {
		t.Fatalf("expected account_scoped auto resume to use codex exec handoff, got res=%+v args=%v detached=%v", res, gotArgs, gotDetached)
	}

	// 3. 验证非 account_scoped 在 auto 模式下优先走 codex queue --thread ... --resume
	captured.AccountScoped = false
	resDirect := plug.ResumeInterruptedTask(ctx, captured, spi.TaskResumeOptions{Mode: spi.TaskResumeModeAuto})
	if !resDirect.Succeeded || resDirect.Mode != "direct_resume" || gotDetached || len(gotArgs) < 4 || gotArgs[0] != "queue" || gotArgs[2] != "thr-123456" {
		t.Fatalf("expected non-scoped auto resume to use codex queue direct_resume, got res=%+v args=%v detached=%v", resDirect, gotArgs, gotDetached)
	}
}
