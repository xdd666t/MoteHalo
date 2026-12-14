package automation

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"mote/backend/internal/ai/automation/safety"
	"mote/backend/internal/ai/hostenv"
	"mote/backend/internal/ai/spi"
	"mote/backend/internal/ai/store"
	"mote/backend/internal/core/foundation"
	"mote/backend/internal/core/persistence"
)

type v2TestPlugin struct {
	mu              sync.Mutex
	id              string
	prewarmErrByID  map[string]error
	prewarmCalls    []string
	preGuardState   spi.PreGuardCheckResult
	liveChanged     bool
	refreshErr      error
	refreshCalls    []string
}

func (p *v2TestPlugin) Descriptor() spi.PlatformDescriptor {
	return spi.PlatformDescriptor{ID: p.id, DisplayName: "DemoV2", SupportsLive: true}
}
func (p *v2TestPlugin) Init(spi.RuntimeServices) {}
func (p *v2TestPlugin) ProjectAccount(acc spi.StoredAccount, _ int64) spi.AccountProjection {
	pct := 80
	if len(acc.Quota) > 0 {
		var q struct {
			Pct int `json:"pct"`
		}
		if json.Unmarshal(acc.Quota, &q) == nil {
			pct = q.Pct
		}
	}
	health := "healthy"
	eligible := true
	if acc.RequiresReauth || acc.Status == "banned" || acc.Status == "disabled" {
		health = "abnormal"
		eligible = false
	}
	return spi.AccountProjection{
		ID: acc.ID, Platform: p.id, Title: spi.NonEmptyOr(acc.DisplayName, acc.Identity),
		PlanLabel: "PRO", Health: health, Score: float64(pct), RemainingPct: &pct,
		PrimaryMetric: "PRO", CanRefresh: true, CanSwitch: eligible, EligibleForAuto: eligible,
	}
}
func (p *v2TestPlugin) ProjectSummary(accs []spi.StoredAccount, activeID string, nowMs int64) spi.PlatformSummary {
	return spi.PlatformSummary{Platform: p.id, Total: len(accs)}
}
func (p *v2TestPlugin) RefreshAccount(_ context.Context, acc spi.StoredAccount, _ bool) (spi.AccountMutation, error) {
	p.mu.Lock()
	p.refreshCalls = append(p.refreshCalls, acc.ID)
	err := p.refreshErr
	p.mu.Unlock()
	return spi.AccountMutation{}, err
}
func (p *v2TestPlugin) SwitchAccount(_ context.Context, acc spi.StoredAccount, opts spi.SwitchOptions) (spi.SwitchResult, error) {
	return spi.SwitchResult{Platform: p.id, AccountID: acc.ID, AccountLabel: acc.Identity, Restarted: opts.ShouldRestartClient()}, nil
}
func (p *v2TestPlugin) ImportLocal(context.Context, string) ([]spi.UpsertAccountCmd, error) {
	return nil, nil
}
func (p *v2TestPlugin) ReconcileClient(context.Context, []spi.StoredAccount, string) (spi.ClientStatus, string) {
	return spi.ClientStatus{Platform: p.id}, ""
}
func (p *v2TestPlugin) ResolveExecutable(map[string]string) spi.ExecutableTarget { return spi.ExecutableTarget{} }
func (p *v2TestPlugin) StopClient(context.Context, string) error                  { return nil }
func (p *v2TestPlugin) LaunchClient(context.Context, string) error                { return nil }
func (p *v2TestPlugin) ProjectLiveQuota(_ context.Context, acc spi.StoredAccount, _ int64) (json.RawMessage, bool) {
	return acc.Quota, p.liveChanged
}
func (p *v2TestPlugin) EvaluateSmartRefresh(context.Context, spi.StoredAccount, int64) (bool, string) {
	return false, ""
}
func (p *v2TestPlugin) InspectPreGuardState(context.Context, spi.StoredAccount, int64) spi.PreGuardCheckResult {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.preGuardState
}
func (p *v2TestPlugin) PrewarmCandidate(_ context.Context, acc spi.StoredAccount, _ int64) (spi.AccountMutation, bool, error) {
	p.mu.Lock()
	p.prewarmCalls = append(p.prewarmCalls, acc.ID)
	err := p.prewarmErrByID[acc.ID]
	p.mu.Unlock()
	if err != nil {
		return spi.AccountMutation{}, false, err
	}
	return spi.AccountMutation{}, false, nil
}

type v2TestHost struct {
	mu            sync.Mutex
	repo          *store.Repository
	plug          *v2TestPlugin
	guiRunning    bool
	switchedTo    []string
	switchedOpts  []spi.SwitchOptions
	refreshCalls  []string
}

func (h *v2TestHost) AllPlugins() []spi.PlatformPlugin { return []spi.PlatformPlugin{h.plug} }
func (h *v2TestHost) Plugin(id string) (spi.PlatformPlugin, bool) {
	if id == h.plug.id {
		return h.plug, true
	}
	return nil, false
}
func (h *v2TestHost) RefreshAccount(ctx context.Context, plat, id string, force bool) error {
	h.mu.Lock()
	h.refreshCalls = append(h.refreshCalls, id)
	h.mu.Unlock()
	acc, found, _ := h.repo.GetAccount(ctx, plat, id)
	if !found {
		return errors.New("not found")
	}
	_, err := h.plug.RefreshAccount(ctx, acc, force)
	return err
}
func (h *v2TestHost) SwitchAccount(ctx context.Context, plat, id string, opts spi.SwitchOptions) (spi.SwitchResult, error) {
	h.mu.Lock()
	h.switchedTo = append(h.switchedTo, id)
	h.switchedOpts = append(h.switchedOpts, opts)
	h.mu.Unlock()
	_ = h.repo.SetActiveAccountID(ctx, plat, id)
	return h.plug.SwitchAccount(ctx, spi.StoredAccount{ID: id, Platform: plat, Identity: id + "@test"}, opts)
}
func (h *v2TestHost) NotifyPlatformChanged(string)               {}
func (h *v2TestHost) InvalidateReconcileCache()                  {}
func (h *v2TestHost) ReconcilePlatform(context.Context, string)  {}
func (h *v2TestHost) BroadcastProgress(spi.ProgressEvent)        {}
func (h *v2TestHost) IsPlatformClientRunning(context.Context, string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.guiRunning
}

func newV2TestHarness(t *testing.T) (*Coordinator, *store.Repository, *v2TestPlugin, *v2TestHost) {
	t.Helper()
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatalf("vault: %v", err)
	}
	repo, err := store.NewRepository(nil, nil)
	if err != nil {
		t.Fatalf("repo: %v", err)
	}
	t.Cleanup(func() { _ = repo.Close() })
	env := &hostenv.Env{
		AppPaths:    foundation.AppPaths{DataDir: dir},
		Home:        dir,
		Isolated:    true,
		SecretVault: vault,
		CredStore:   hostenv.NewMemoryCredentialStore(),
	}
	plug := &v2TestPlugin{id: "demov2", prewarmErrByID: map[string]error{}}
	host := &v2TestHost{repo: repo, plug: plug, guiRunning: true}
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	coord := NewCoordinator(repo, env, host, ctx, &wg)
	t.Cleanup(func() {
		cancel()
		wg.Wait()
		coord.Safety.WaitPending()
	})
	return coord, repo, plug, host
}

func TestAutoGuardDeadAccountFailoverEvenWithHighStalePct(t *testing.T) {
	coord, repo, _, host := newV2TestHarness(t)
	ctx := context.Background()

	_ = repo.SavePlatformSettings(ctx, "demov2", hostenv.MustMarshalJSON(map[string]any{
		"autoSwitch": spi.PercentAutoSwitchConfig{
			AutoSwitchEnabled: true, Threshold: 15, ScopeMode: "all",
			ExecutionMode: spi.AutoSwitchExecImmediateRestart,
		},
	}))
	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "dead_active", Platform: "demov2", Identity: "dead@test",
		RequiresReauth: true, ReauthReason: "401 token revoked",
		Quota: json.RawMessage(`{"pct":88}`), SetActive: true,
	})
	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "healthy_standby", Platform: "demov2", Identity: "ok@test",
		Quota: json.RawMessage(`{"pct":60}`),
	})

	coord.EvaluateAutoGuard(ctx, "demov2")

	host.mu.Lock()
	defer host.mu.Unlock()
	if len(host.switchedTo) != 1 || host.switchedTo[0] != "healthy_standby" {
		t.Fatalf("expected dead account to trigger urgent failover to healthy_standby, got %v", host.switchedTo)
	}
}

func TestTurnBoundaryDefersActiveTurnAndReleasesOnCompletionOr429(t *testing.T) {
	coord, repo, plug, host := newV2TestHarness(t)
	ctx := context.Background()

	_ = repo.SavePlatformSettings(ctx, "demov2", hostenv.MustMarshalJSON(map[string]any{
		"autoSwitch": spi.PercentAutoSwitchConfig{
			AutoSwitchEnabled: true, Threshold: 15, ScopeMode: "all",
			ExecutionMode: spi.AutoSwitchExecTurnBoundary,
		},
	}))
	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "a1", Platform: "demov2", Identity: "a1@test",
		Quota: json.RawMessage(`{"pct":10}`), SetActive: true,
	})
	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "a2", Platform: "demov2", Identity: "a2@test",
		Quota: json.RawMessage(`{"pct":95}`),
	})

	// 1. 标记当前 AI 回合正在生成中 -> 非归零低额（10%）应挂起等待回合边界，而非暴力重启！
	nowMs := time.Now().UnixMilli()
	coord.HandleLocalActivitySignal(ctx, plug, spi.LocalActivitySignal{
		TurnInProgress: true, ObservedAtMs: nowMs,
	})
	coord.EvaluateAutoGuard(ctx, "demov2")

	host.mu.Lock()
	switchedCount := len(host.switchedTo)
	host.mu.Unlock()
	if switchedCount != 0 {
		t.Fatalf("expected switch to defer while turn in progress, got switched=%d", switchedCount)
	}
	if _, waitSec, waiting := coord.getPendingTurnSwitch("demov2"); !waiting || waitSec <= 0 {
		t.Fatalf("expected pending turn-boundary switch state, got waiting=%v waitSec=%d", waiting, waitSec)
	}

	// 2. 回合自然结束信号到达 -> 毫秒级放行切号！
	coord.HandleLocalActivitySignal(ctx, plug, spi.LocalActivitySignal{
		TurnCompleted: true, ObservedAtMs: nowMs + 500,
	})

	host.mu.Lock()
	if len(host.switchedTo) != 1 || host.switchedTo[0] != "a2" {
		t.Fatalf("expected pending switch to release on TurnCompleted to a2, got %v", host.switchedTo)
	}
	if !host.switchedOpts[0].ShouldRestartClient() {
		t.Fatalf("expected GUI running turn_boundary switch to restart cleanly")
	}
	host.mu.Unlock()
}

func TestGUINotRunningAutoSkipsPopupLaunch(t *testing.T) {
	coord, repo, _, host := newV2TestHarness(t)
	ctx := context.Background()
	host.guiRunning = false // 未开桌面客户端

	_ = repo.SavePlatformSettings(ctx, "demov2", hostenv.MustMarshalJSON(map[string]any{
		"autoSwitch": spi.PercentAutoSwitchConfig{
			AutoSwitchEnabled: true, Threshold: 15, ScopeMode: "all",
			ExecutionMode: spi.AutoSwitchExecTurnBoundary,
		},
	}))
	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "a1", Platform: "demov2", Identity: "a1@test",
		Quota: json.RawMessage(`{"pct":5}`), SetActive: true,
	})
	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "a2", Platform: "demov2", Identity: "a2@test",
		Quota: json.RawMessage(`{"pct":90}`),
	})

	coord.EvaluateAutoGuard(ctx, "demov2")

	host.mu.Lock()
	defer host.mu.Unlock()
	if len(host.switchedTo) != 1 || host.switchedTo[0] != "a2" {
		t.Fatalf("expected switch to a2, got %v", host.switchedTo)
	}
	if host.switchedOpts[0].ShouldRestartClient() {
		t.Fatalf("expected AutoIdleWriteOnly=true when GUI is not running, got %+v", host.switchedOpts[0])
	}
}

func TestStandbyPrewarmQuarantinesBrokenFirstAndWarmsSecond(t *testing.T) {
	coord, repo, plug, _ := newV2TestHarness(t)
	ctx := context.Background()

	_ = repo.SavePlatformSettings(ctx, "demov2", hostenv.MustMarshalJSON(map[string]any{
		"autoSwitch": spi.PercentAutoSwitchConfig{
			AutoSwitchEnabled: true, Threshold: 15, ScopeMode: "all",
		},
	}))
	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "active", Platform: "demov2", Identity: "active@test",
		Quota: json.RawMessage(`{"pct":22}`), LastRefreshedAt: time.Now().UnixMilli(), SetActive: true,
	})
	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "bad1", Platform: "demov2", Identity: "bad1@test",
		Quota: json.RawMessage(`{"pct":100}`), LastRefreshedAt: time.Now().UnixMilli(),
	})
	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "good2", Platform: "demov2", Identity: "good2@test",
		Quota: json.RawMessage(`{"pct":90}`), LastRefreshedAt: time.Now().UnixMilli(),
	})
	plug.prewarmErrByID["bad1"] = errors.New("401 invalid_grant")

	coord.runStandbyPrewarmSync(ctx, "demov2", []string{"bad1", "good2"}, 5)

	nowMs := time.Now().UnixMilli()
	if !coord.isAutoFailQuarantined("demov2", "bad1", nowMs) {
		t.Fatalf("expected bad1 to be quarantined after prewarm auth failure")
	}
	if ready, _ := coord.getPrewarmInfo("demov2", "good2", nowMs); !ready {
		t.Fatalf("expected good2 to be promoted and marked prewarmed")
	}

	// 验证 BuildAutoSwitchRuntimeView + DryRunAutoSwitch 真值反映隔离与预热状态
	accs, _ := repo.ListAccounts(ctx, "demov2")
	view := coord.BuildAutoSwitchRuntimeView(ctx, "demov2", accs, "active", nowMs)
	if view == nil || len(view.Candidates) != 1 || view.Candidates[0].ID != "good2" || !view.Candidates[0].Prewarmed {
		t.Fatalf("unexpected RuntimeView candidates: %+v", view)
	}
	if view.QuarantinedCount != 1 {
		t.Fatalf("expected QuarantinedCount=1, got %+v", view)
	}
	dry, err := coord.DryRunAutoSwitch(ctx, "demov2")
	if err != nil || dry.NextCandidate == nil || dry.NextCandidate.ID != "good2" || !dry.NextCandidate.Prewarmed {
		t.Fatalf("unexpected DryRun result: %+v err=%v", dry, err)
	}
}

func TestHighConfidenceDirectSwitchAndUrgentBypass90sVerifyCooldown(t *testing.T) {
	coord, repo, plug, host := newV2TestHarness(t)
	ctx := context.Background()

	_ = repo.SavePlatformSettings(ctx, "demov2", hostenv.MustMarshalJSON(map[string]any{
		"autoSwitch": spi.PercentAutoSwitchConfig{
			AutoSwitchEnabled: true, Threshold: 15, ScopeMode: "all",
			ExecutionMode: spi.AutoSwitchExecImmediateRestart,
		},
	}))
	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "a1", Platform: "demov2", Identity: "a1@test",
		Quota: json.RawMessage(`{"pct":30}`), SetActive: true,
	})
	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "a2", Platform: "demov2", Identity: "a2@test",
		Quota: json.RawMessage(`{"pct":95}`),
	})

	// 1. 先验证非高置信但归零 (Urgent=true) 时，即便刚触发过核验（处于 90s 冷却内）也必须绕过冷却立即核验（修复 B5）
	nowMs := time.Now().UnixMilli()
	coord.markLiveVerify("demov2:a1", nowMs-10_000)
	plug.preGuardState = spi.PreGuardCheckResult{Needed: true, Urgent: true, Reason: "推算已归零"}
	coord.processLiveQuotaForPlatform(ctx, plug, plug, nowMs)
	host.mu.Lock()
	refCount := len(host.refreshCalls)
	host.mu.Unlock()
	if refCount != 1 {
		t.Fatalf("expected urgent 0%% pre-guard verify to bypass 90s cooldown, got refreshCalls=%d", refCount)
	}

	// 2. 再验证 HighConfidenceDirect=true 时零 RTT 直接切换至 a2（不阻塞等待远端核验）
	plug.preGuardState = spi.PreGuardCheckResult{Needed: true, HighConfidenceDirect: true, Reason: "5h 估算 14% <= 15%"}
	coord.processLiveQuotaForPlatform(ctx, plug, plug, nowMs+1000)
	host.mu.Lock()
	if len(host.switchedTo) != 1 || host.switchedTo[0] != "a2" {
		t.Fatalf("expected 0-RTT high-confidence direct switch to a2, got %v", host.switchedTo)
	}
	host.mu.Unlock()
}

func TestAutoSwitchAntiPingPongRestartFloorAndStormBreaker(t *testing.T) {
	coord, repo, plug, host := newV2TestHarness(t)
	ctx := context.Background()

	_ = repo.SavePlatformSettings(ctx, "demov2", hostenv.MustMarshalJSON(map[string]any{
		"autoSwitch": spi.PercentAutoSwitchConfig{
			AutoSwitchEnabled: true, Threshold: 15, ScopeMode: "all",
			ExecutionMode: spi.AutoSwitchExecImmediateRestart, CooldownSeconds: 30,
		},
	}))
	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "a1", Platform: "demov2", Identity: "a1@test",
		Quota: json.RawMessage(`{"pct":0}`), SetActive: true,
	})
	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "a2", Platform: "demov2", Identity: "a2@test",
		Quota: json.RawMessage(`{"pct":80}`),
	})
	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "a3", Platform: "demov2", Identity: "a3@test",
		Quota: json.RawMessage(`{"pct":70}`),
	})
	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "a4", Platform: "demov2", Identity: "a4@test",
		Quota: json.RawMessage(`{"pct":60}`),
	})

	baseNow := int64(1_800_000_000_000)
	// 1. 首次紧急切号：a1 -> a2（重启 GUI）
	dec1 := spi.AutoSwitchDecision{
		ShouldSwitch: true, CandidateID: "a2", CandidateIDs: []string{"a2", "a3", "a4"},
		Reason: "a1=0%", ExecutionMode: spi.AutoSwitchExecImmediateRestart, Urgent: true, CooldownSec: 30,
	}
	coord.executeAutoSwitchDecision(ctx, plug, "demov2", "a1", dec1, baseNow)
	if len(host.switchedTo) != 1 || host.switchedTo[0] != "a2" {
		t.Fatalf("expected 1st switch to a2, got %v", host.switchedTo)
	}

	// 2. 10 秒后 a2 立即报警（Urgent=true）-> 必须被 25s 客户端重启地板拦住！
	dec2 := spi.AutoSwitchDecision{
		ShouldSwitch: true, CandidateID: "a1", CandidateIDs: []string{"a1", "a3", "a4"},
		Reason: "a2=0%", ExecutionMode: spi.AutoSwitchExecImmediateRestart, Urgent: true, CooldownSec: 30,
	}
	coord.executeAutoSwitchDecision(ctx, plug, "demov2", "a2", dec2, baseNow+10_000)
	if len(host.switchedTo) != 1 {
		t.Fatalf("expected urgent switch within 25s restart floor to be blocked, got %v", host.switchedTo)
	}

	// 3. 30 秒后重试：虽然 a1 排在第 1 位，但 a1 处于防乒乓切出冷却中，必须跳过 a1 直接切往 a3！
	coord.executeAutoSwitchDecision(ctx, plug, "demov2", "a2", dec2, baseNow+30_000)
	if len(host.switchedTo) != 2 || host.switchedTo[1] != "a3" {
		t.Fatalf("expected bounce-back to departed a1 skipped and switched to a3, got %v", host.switchedTo)
	}

	// 4. 60 秒后 a3 再次尝试重启切往 a4 -> 3 分钟内已重启 2 次，必须触发风暴熔断阻断第 3 次重启！
	dec3 := spi.AutoSwitchDecision{
		ShouldSwitch: true, CandidateID: "a4", CandidateIDs: []string{"a4"},
		Reason: "a3=0%", ExecutionMode: spi.AutoSwitchExecImmediateRestart, Urgent: true, CooldownSec: 30,
	}
	coord.executeAutoSwitchDecision(ctx, plug, "demov2", "a3", dec3, baseNow+60_000)
	if len(host.switchedTo) != 2 {
		t.Fatalf("expected 3rd restart within 3m to trip storm circuit breaker, got %v", host.switchedTo)
	}

	// 5. 用户手动切号后，熔断器与目标账号防乒乓隔离被干净重置
	coord.OnManualSwitch("demov2", "a1")
	coord.executeAutoSwitchDecision(ctx, plug, "demov2", "a3", dec3, baseNow+61_000)
	if len(host.switchedTo) != 3 || host.switchedTo[2] != "a4" {
		t.Fatalf("expected OnManualSwitch to reset storm breaker, got %v", host.switchedTo)
	}
}

func TestTriggerSignalAutoSwitchHonorsUrgentBypassDisabled(t *testing.T) {
	coord, repo, _, host := newV2TestHarness(t)
	ctx := context.Background()
	bypassOff := false
	_ = repo.SavePlatformSettings(ctx, "demov2", hostenv.MustMarshalJSON(map[string]any{
		"autoSwitch": spi.PercentAutoSwitchConfig{
			AutoSwitchEnabled: true, Threshold: 15, ScopeMode: "all",
			ExecutionMode: spi.AutoSwitchExecImmediateRestart, CooldownSeconds: 180,
			UrgentBypassCooldown: &bypassOff,
		},
	}))
	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "u1", Platform: "demov2", Identity: "u1@test",
		Quota: json.RawMessage(`{"pct":10}`), SetActive: true,
	})
	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "u2", Platform: "demov2", Identity: "u2@test",
		Quota: json.RawMessage(`{"pct":90}`),
	})

	// 平台处于冷却中且用户显式关闭了 urgentBypassCooldown：非异常 429 信号不得强行旁路冷却！
	coord.markAutoSwitch("demov2", time.Now().UnixMilli()-5_000)
	coord.TriggerSignalAutoSwitch(ctx, "demov2", "本机捕获限流信号: 429", true, false)
	if len(host.switchedTo) != 0 {
		t.Fatalf("expected TriggerSignalAutoSwitch to honor urgentBypassCooldown=false during cooldown, got %v", host.switchedTo)
	}
}

func TestKeyLevelSQLiteSnapshotTinyAndAtomicRollback(t *testing.T) {
	coord, _, _, _ := newV2TestHarness(t)
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "state.vscdb")

	// 写入 128KB 无关编辑器状态 + 2 个待切号凭据键（第 3 个键切前不存在）
	unrelated := strings.Repeat("EDITOR_STATE_PAYLOAD_", 6000)
	tokOld := "old_oauth_token_value"
	userOld := "old@example.com"
	if err := hostenv.WriteSQLiteItemTable(dbPath, map[string]*string{
		"workbench.panel.largeBlob": &unrelated,
		"auth.oauthToken":           &tokOld,
		"auth.userStatus":           &userOld,
	}); err != nil {
		t.Fatalf("seed state.vscdb: %v", err)
	}

	keys := []string{"auth.oauthToken", "auth.userStatus", "auth.enterprisePrefs"}
	snapID := coord.Safety.CaptureSnapshotEx("demov2", nil, nil, []spi.SQLiteKeyBackupSpec{
		{DBPath: dbPath, Table: "ItemTable", Keys: keys},
	})
	if snapID == "" {
		t.Fatalf("expected non-empty snapshot ID")
	}
	coord.Safety.WaitPending()

	// 验证落盘 manifest 极小（< 8KB），未把 128KB 无关状态整库加密拷贝！
	manPath := filepath.Join(coord.Safety.SnapshotsDir(), snapID, "manifest.json")
	st, err := os.Stat(manPath)
	if err != nil {
		t.Fatalf("manifest missing: %v", err)
	}
	if st.Size() > 8*1024 {
		t.Fatalf("expected key-level snapshot manifest < 8KB, got %d bytes", st.Size())
	}

	// 模拟切号覆写 2 个旧键 + 新增第 3 个键
	tokNew := "new_oauth_token_value"
	userNew := "new@example.com"
	entNew := "gcp-proj-123"
	if err := hostenv.WriteSQLiteItemTable(dbPath, map[string]*string{
		"auth.oauthToken":      &tokNew,
		"auth.userStatus":      &userNew,
		"auth.enterprisePrefs": &entNew,
	}); err != nil {
		t.Fatalf("mutate state.vscdb: %v", err)
	}

	// 执行原子回滚：2 个旧键还原，第 3 个新增键被删除，128KB 无关数据毫发无损！
	if _, err := coord.Safety.RollbackSnapshot(ctx, snapID); err != nil {
		t.Fatalf("RollbackSnapshot failed: %v", err)
	}
	after, err := hostenv.ReadSQLiteItemTable(dbPath, append(keys, "workbench.panel.largeBlob"))
	if err != nil {
		t.Fatalf("read after rollback: %v", err)
	}
	if after["auth.oauthToken"] != tokOld || after["auth.userStatus"] != userOld {
		t.Fatalf("expected old auth keys restored, got %+v", after)
	}
	if _, stillThere := after["auth.enterprisePrefs"]; stillThere {
		t.Fatalf("expected previously absent key to be deleted on rollback")
	}
	if after["workbench.panel.largeBlob"] != unrelated {
		t.Fatalf("expected unrelated 128KB ItemTable data preserved intact")
	}
}

func BenchmarkKeyLevelSQLiteSnapshot_vs_FullFile(b *testing.B) {
	dir := b.TempDir()
	vault, _ := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	repo, _ := store.NewRepository(nil, nil)
	defer repo.Close()
	env := &hostenv.Env{
		AppPaths:    foundation.AppPaths{DataDir: dir},
		Home:        dir,
		Isolated:    true,
		SecretVault: vault,
		CredStore:   hostenv.NewMemoryCredentialStore(),
	}
	safety := safety.NewSwitchSafety(repo, env)

	dbPath := filepath.Join(dir, "state.vscdb")
	big := strings.Repeat("X", 2*1024*1024) // 2MB state.vscdb 模拟
	tok := "token_payload_200_bytes"
	_ = hostenv.WriteSQLiteItemTable(dbPath, map[string]*string{
		"workbench.big":   &big,
		"auth.oauthToken": &tok,
	})

	b.Run("KeyLevel_4KB", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			safety.CaptureSnapshotEx("bench", nil, nil, []spi.SQLiteKeyBackupSpec{
				{DBPath: dbPath, Table: "ItemTable", Keys: []string{"auth.oauthToken"}},
			})
		}
		safety.WaitPending()
	})
	b.Run("FullFile_2MB", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			safety.CaptureSnapshot("bench", []string{dbPath}, nil)
		}
		safety.WaitPending()
	})
}
