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

	"motehalo/backend/internal/ai/automation/safety"
	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/store"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/persistence"
)

type v2TestPlugin struct {
	mu                    sync.Mutex
	id                    string
	autoSwitchUnsupported bool
	prewarmErrByID        map[string]error
	prewarmCalls          []string
	preGuardState         spi.PreGuardCheckResult
	liveChanged           bool
	refreshErr            error
	refreshCalls          []string
}

func (p *v2TestPlugin) Descriptor() spi.PlatformDescriptor {
	return spi.PlatformDescriptor{ID: p.id, DisplayName: "DemoV2", SupportsLive: true, AutoSwitchUnsupported: p.autoSwitchUnsupported}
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
func (p *v2TestPlugin) ResolveExecutable(map[string]string) spi.ExecutableTarget {
	return spi.ExecutableTarget{}
}
func (p *v2TestPlugin) StopClient(context.Context, string) error   { return nil }
func (p *v2TestPlugin) LaunchClient(context.Context, string) error { return nil }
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
	mu           sync.Mutex
	repo         *store.Repository
	plug         *v2TestPlugin
	guiRunning   bool
	switchedTo   []string
	switchedOpts []spi.SwitchOptions
	refreshCalls []string
	refreshHook  func(ctx context.Context, plat, id string) error
	switchDelay  time.Duration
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
	hook := h.refreshHook
	h.mu.Unlock()
	if hook != nil {
		return hook(ctx, plat, id)
	}
	acc, found, _ := h.repo.GetAccount(ctx, plat, id)
	if !found {
		return errors.New("not found")
	}
	_, err := h.plug.RefreshAccount(ctx, acc, force)
	if err == nil {
		_, err = h.repo.ApplyAccountMutation(ctx, plat, id, spi.AccountMutation{TouchedRefreshed: true})
	}
	return err
}
func (h *v2TestHost) SwitchAccountLocked(ctx context.Context, plat, id string, opts spi.SwitchOptions) (spi.SwitchResult, error) {
	h.mu.Lock()
	delay := h.switchDelay
	h.mu.Unlock()
	if delay > 0 {
		time.Sleep(delay)
	}
	h.mu.Lock()
	h.switchedTo = append(h.switchedTo, id)
	h.switchedOpts = append(h.switchedOpts, opts)
	h.mu.Unlock()
	_ = h.repo.SetActiveAccountID(ctx, plat, id)
	return h.plug.SwitchAccount(ctx, spi.StoredAccount{ID: id, Platform: plat, Identity: id + "@test"}, opts)
}
func (h *v2TestHost) NotifyPlatformChanged(string)              {}
func (h *v2TestHost) InvalidateReconcileCache()                 {}
func (h *v2TestHost) ReconcilePlatform(context.Context, string) {}
func (h *v2TestHost) BroadcastProgress(spi.ProgressEvent)       {}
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
	if !coord.guard.IsFailQuarantined("demov2", "bad1", nowMs) {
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

func TestLocalPreGuardOnlyVerifiesRemotelyNeverBlindSwitches(t *testing.T) {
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
		Quota: json.RawMessage(`{"pct":30}`), LastRefreshedAt: time.Now().UnixMilli(), SetActive: true,
	})
	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "a2", Platform: "demov2", Identity: "a2@test",
		Quota: json.RawMessage(`{"pct":95}`), LastRefreshedAt: time.Now().UnixMilli(),
	})

	// 1. 推算归零(Urgent=true)时绕过 90s 核验冷却发起远端核验；若远端仍显示 30% > 15%，绝不盲切！
	nowMs := time.Now().UnixMilli()
	coord.markLiveVerify("demov2:a1", nowMs-10_000)
	plug.preGuardState = spi.PreGuardCheckResult{Needed: true, Urgent: true, HighConfidenceDirect: true, Reason: "本地推算已归零"}
	coord.processLiveQuotaForPlatform(ctx, plug, plug, nowMs)
	host.mu.Lock()
	refCount := len(host.refreshCalls)
	swCount := len(host.switchedTo)
	host.mu.Unlock()
	if refCount != 1 {
		t.Fatalf("expected urgent pre-guard verify to bypass 90s cooldown, got refreshCalls=%d", refCount)
	}
	if swCount != 0 {
		t.Fatalf("expected NO blind switch when authoritative remote quota is still 30%%, got switched=%d", swCount)
	}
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

	baseNow := time.Now().UnixMilli()
	// 1. 首次紧急切号：a1 -> a2（重启 GUI）
	dec1 := spi.AutoSwitchDecision{
		ShouldSwitch: true, CandidateID: "a2", CandidateIDs: []string{"a2", "a3", "a4"},
		Reason: "a1=0%", ExecutionMode: spi.AutoSwitchExecImmediateRestart, Urgent: true, CooldownSec: 30,
	}
	coord.executeAutoSwitchDecision(ctx, plug, "demov2", "a1", dec1, baseNow)
	if len(host.switchedTo) != 1 || host.switchedTo[0] != "a2" {
		t.Fatalf("expected 1st switch to a2, got %v", host.switchedTo)
	}

	// 2. 10 秒后 a2 立即耗尽（Urgent=true）-> 必须被 30s 客户端重启地板拦住！
	_, _ = repo.ApplyAccountMutation(ctx, "demov2", "a2", spi.AccountMutation{Quota: json.RawMessage(`{"pct":0}`), TouchedRefreshed: true})
	dec2 := spi.AutoSwitchDecision{
		ShouldSwitch: true, CandidateID: "a1", CandidateIDs: []string{"a1", "a3", "a4"},
		Reason: "a2=0%", ExecutionMode: spi.AutoSwitchExecImmediateRestart, Urgent: true, CooldownSec: 30,
	}
	coord.executeAutoSwitchDecision(ctx, plug, "demov2", "a2", dec2, baseNow+10_000)
	if len(host.switchedTo) != 1 {
		t.Fatalf("expected urgent switch within 30s restart floor to be blocked, got %v", host.switchedTo)
	}

	// 3. 35 秒后重试：虽然 a1 排在第 1 位，但 a1 处于 10 分钟防乒乓切出冷却中，必须跳过 a1 直接切往 a3！
	coord.executeAutoSwitchDecision(ctx, plug, "demov2", "a2", dec2, baseNow+35_000)
	if len(host.switchedTo) != 2 || host.switchedTo[1] != "a3" {
		t.Fatalf("expected bounce-back to departed a1 skipped and switched to a3, got %v", host.switchedTo)
	}

	// 4. 70 秒后 a3 再次耗尽尝试重启切往 a4 -> 10 分钟内已重启 2 次，必须触发第 1 档（10m）指数退避熔断阻断第 3 次重启！
	_, _ = repo.ApplyAccountMutation(ctx, "demov2", "a3", spi.AccountMutation{Quota: json.RawMessage(`{"pct":0}`), TouchedRefreshed: true})
	dec3 := spi.AutoSwitchDecision{
		ShouldSwitch: true, CandidateID: "a4", CandidateIDs: []string{"a4"},
		Reason: "a3=0%", ExecutionMode: spi.AutoSwitchExecImmediateRestart, Urgent: true, CooldownSec: 30,
	}
	coord.executeAutoSwitchDecision(ctx, plug, "demov2", "a3", dec3, baseNow+70_000)
	if len(host.switchedTo) != 2 {
		t.Fatalf("expected 3rd restart within 10m to trip storm circuit breaker, got %v", host.switchedTo)
	}
	if remSec, active, lvl, _ := coord.guard.RestartGuardStatus("demov2", baseNow+71_000); !active || lvl != 1 || remSec < 500 {
		t.Fatalf("expected level-1 10m storm backoff, got active=%v lvl=%d remSec=%d", active, lvl, remSec)
	}

	// 5. 手动解除熔断后，熔断器与退避档位被干净重置
	coord.ResetAutoSwitchGuard(ctx, "demov2")
	coord.executeAutoSwitchDecision(ctx, plug, "demov2", "a3", dec3, baseNow+72_000)
	if len(host.switchedTo) != 3 || host.switchedTo[2] != "a4" {
		t.Fatalf("expected ResetAutoSwitchGuard to reset storm breaker, got %v", host.switchedTo)
	}
}

func TestLocal429SignalOnlyTriggersRemoteVerifyAndCandidatePreVerify(t *testing.T) {
	coord, repo, plug, host := newV2TestHarness(t)
	ctx := context.Background()
	nowMs := time.Now().UnixMilli()
	_ = repo.SavePlatformSettings(ctx, "demov2", hostenv.MustMarshalJSON(map[string]any{
		"autoSwitch": spi.PercentAutoSwitchConfig{
			AutoSwitchEnabled: true, Threshold: 15, ScopeMode: "all",
			ExecutionMode: spi.AutoSwitchExecImmediateRestart, DebugLogEnabled: true,
		},
	}))
	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "u1", Platform: "demov2", Identity: "u1@test",
		Quota: json.RawMessage(`{"pct":80}`), LastRefreshedAt: nowMs, SetActive: true,
	})
	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "stale_bad", Platform: "demov2", Identity: "bad@test",
		Quota: json.RawMessage(`{"pct":95}`), LastRefreshedAt: nowMs - 10*60*1000,
	})
	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "verified_good", Platform: "demov2", Identity: "good@test",
		Quota: json.RawMessage(`{"pct":88}`), LastRefreshedAt: nowMs,
	})

	// 1. 本地 429 线索到来但远端刷新后 u1 仍为 80% -> 仅核验绝不盲切！
	coord.HandleLocalActivitySignal(ctx, plug, spi.LocalActivitySignal{
		RateLimitHit: true, RateLimitMsg: "rate_limit_reached", ObservedAtMs: nowMs,
	})
	if len(host.switchedTo) != 0 || len(host.refreshCalls) != 1 || host.refreshCalls[0] != "u1" {
		t.Fatalf("expected 429 signal to only refresh active u1 without switching, refresh=%v switched=%v", host.refreshCalls, host.switchedTo)
	}

	// 2. 15s 防抖窗口内再次收到 429 -> 不重复刷新
	coord.HandleLocalActivitySignal(ctx, plug, spi.LocalActivitySignal{
		RateLimitHit: true, RateLimitMsg: "rate_limit_reached", ObservedAtMs: nowMs + 2000,
	})
	if len(host.refreshCalls) != 1 {
		t.Fatalf("expected 15s signal verify debounce, got refreshCalls=%v", host.refreshCalls)
	}

	// 3. 当远端核验确认 u1=5% 且 stale_bad 切前远端验活其实为 10%（不达标）时：
	// stale_bad 必须在停启客户端前被隔离跳过，仅对 verified_good 执行 1 次切号与重启！
	host.refreshHook = func(ctx context.Context, plat, id string) error {
		switch id {
		case "u1":
			_, _ = repo.ApplyAccountMutation(ctx, plat, id, spi.AccountMutation{Quota: json.RawMessage(`{"pct":5}`), TouchedRefreshed: true})
		case "stale_bad":
			_, _ = repo.ApplyAccountMutation(ctx, plat, id, spi.AccountMutation{Quota: json.RawMessage(`{"pct":10}`), TouchedRefreshed: true})
		}
		return nil
	}
	coord.HandleLocalActivitySignal(ctx, plug, spi.LocalActivitySignal{
		RateLimitHit: true, RateLimitMsg: "rate_limit_reached", ObservedAtMs: nowMs + 20_000,
	})
	if len(host.switchedTo) != 1 || host.switchedTo[0] != "verified_good" {
		t.Fatalf("expected stale_bad rejected before switch and verified_good chosen cleanly, got %v", host.switchedTo)
	}
	if !coord.guard.IsFailQuarantined("demov2", "stale_bad", time.Now().UnixMilli()) {
		t.Fatalf("expected stale_bad to be quarantined after failing pre-switch verify")
	}
	// 验证开启 DebugLogEnabled 时已写入排障 JSONL 日志文件
	rawLog, err := os.ReadFile(coord.AutoSwitchDebugLogPath())
	if err != nil || !strings.Contains(string(rawLog), `"candidate_verify_fail"`) || !strings.Contains(string(rawLog), `"switch_ok"`) {
		t.Fatalf("expected autoswitch debug jsonl records, err=%v content=%s", err, string(rawLog))
	}
}

func TestConcurrentEvaluateAutoGuardPreventsDoubleRestartAndUnsupportedIsolation(t *testing.T) {
	coord, repo, plug, host := newV2TestHarness(t)
	ctx := context.Background()
	nowMs := time.Now().UnixMilli()
	host.switchDelay = 40 * time.Millisecond

	_ = repo.SavePlatformSettings(ctx, "demov2", hostenv.MustMarshalJSON(map[string]any{
		"autoSwitch": spi.PercentAutoSwitchConfig{
			AutoSwitchEnabled: true, Threshold: 15, ScopeMode: "all",
			ExecutionMode: spi.AutoSwitchExecImmediateRestart, DebugLogEnabled: false,
		},
	}))
	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "c1", Platform: "demov2", Identity: "c1@test",
		Quota: json.RawMessage(`{"pct":5}`), LastRefreshedAt: nowMs, SetActive: true,
	})
	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		ID: "c2", Platform: "demov2", Identity: "c2@test",
		Quota: json.RawMessage(`{"pct":90}`), LastRefreshedAt: nowMs,
	})

	var wg sync.WaitGroup
	for range 100 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			coord.EvaluateAutoGuard(ctx, "demov2")
		}()
	}
	wg.Wait()
	if len(host.switchedTo) != 1 || host.switchedTo[0] != "c2" {
		t.Fatalf("expected platform in-flight lock to allow strictly 1 switch, got %v", host.switchedTo)
	}
	// 默认关闭 debugLogEnabled 时绝不落盘排障日志文件
	if _, err := os.Stat(coord.AutoSwitchDebugLogPath()); err == nil {
		t.Fatalf("expected zero debug log file written when debugLogEnabled=false")
	}

	// AutoSwitchUnsupported=true 平台（如 Antigravity）收到任何本地 429/401 信号都必须 0 刷新 0 切号
	plug.autoSwitchUnsupported = true
	beforeRef := len(host.refreshCalls)
	coord.HandleLocalActivitySignal(ctx, plug, spi.LocalActivitySignal{
		RateLimitHit: true, AuthErrorHit: true, RateLimitMsg: "too many requests", ObservedAtMs: nowMs + 60_000,
	})
	if len(host.refreshCalls) != beforeRef || len(host.switchedTo) != 1 {
		t.Fatalf("expected AutoSwitchUnsupported platform to completely ignore local activity signals")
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

func TestGuardRefreshFailureCannotSwitchFromStaleQuota(t *testing.T) {
	c, repo, plug, h := newV2TestHarness(t)
	ctx := context.Background()
	_ = repo.SavePlatformSettings(ctx, plug.id, json.RawMessage(`{"autoSwitch":{"autoSwitchEnabled":true,"threshold":15}}`))
	for id, q := range map[string]string{"a": `{"pct":3}`, "b": `{"pct":93}`} {
		_, _, err := repo.UpsertAccount(ctx, spi.UpsertAccountCmd{Platform: plug.id, ID: id, Identity: id + "@test", Quota: json.RawMessage(q), SetActive: id == "a", LastRefreshedAt: time.Now().UnixMilli()})
		if err != nil {
			t.Fatal(err)
		}
	}
	h.refreshHook = func(_ context.Context, _, id string) error {
		if id == "a" {
			return errors.New("HTTP 429")
		}
		return nil
	}
	c.HandleLocalActivitySignal(ctx, plug, spi.LocalActivitySignal{RateLimitHit: true})
	if len(h.switchedTo) != 0 {
		t.Fatal("stale quota triggered switch", h.switchedTo)
	}
}
func TestSilentTurnMustStayProtected(t *testing.T) {
	c, _, _, _ := newV2TestHarness(t)
	c.setTurnProgressState("demov2", true, false, 1000)
	if !c.isTurnInProgress("demov2", 302000) {
		t.Fatal("silence is not completion")
	}
}

func TestDurableRestartIncident(t *testing.T) {
	_, repo, plug, _ := newV2TestHarness(t)
	p := plug.id
	load := func() *safety.GuardTracker { g := safety.NewGuardTracker(); g.Restore(repo); return g }
	g := load()
	now := time.Now().UnixMilli()
	if n, ok := g.Reserve(p, "source", "first", 0, true, now); !ok || n != 1 {
		t.Fatal("first reservation")
	}
	// Simulate termination between closing the application and committing the result.
	g = load()
	x, _, _ := g.Status(p)
	if x.Pending || x.Paused || x.Attempt != 1 || x.RetryAt != now+600000 {
		t.Fatalf("lost cooldown %+v", x)
	}
	if _, ok := g.Reserve(p, "source", "second", 0, true, x.RetryAt-1); ok {
		t.Fatal("early retry")
	}
	if n, ok := g.Reserve(p, "source", "second", 0, true, x.RetryAt); !ok || n != 2 {
		t.Fatal("retry")
	}
	if !g.Finish(p, "bounce", x.RetryAt) {
		t.Fatal("persist")
	}
	g = load()
	x, _, _ = g.Status(p)
	if !x.Paused || x.Detail != "bounce" {
		t.Fatalf("lost pause %+v", x)
	}
	if _, ok := g.Reserve(p, "source", "third", 0, true, x.RetryAt+3600000); ok {
		t.Fatal("unbounded retries")
	}
	if !g.ResetPlatform(p) {
		t.Fatal("explicit reset")
	}
}

func TestManualWinsDuringVerificationAndUnreachableCandidatesNeverRestart(t *testing.T) {
	for _, manual := range []bool{true, false} {
		c, repo, plug, h := newV2TestHarness(t)
		ctx := context.Background()
		p := plug.id
		if err := repo.SavePlatformSettings(ctx, p, json.RawMessage(`{"autoSwitch":{"autoSwitchEnabled":true,"threshold":15}}`)); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{"a", "b", "c", "d", "e", "f"} {
			q := `{"pct":93}`
			var ts int64
			if id == "a" {
				q = `{"pct":1}`
				ts = time.Now().UnixMilli()
			}
			_, _, err := repo.UpsertAccount(ctx, spi.UpsertAccountCmd{Platform: p, ID: id, Identity: id + "@test", Quota: json.RawMessage(q), SetActive: id == "a", LastRefreshedAt: ts})
			if err != nil {
				t.Fatal(err)
			}
		}
		h.guiRunning = true
		h.refreshHook = func(ctx context.Context, p, id string) error {
			if !manual {
				return errors.New("unreachable")
			}
			done := c.BeginManual(p)
			defer done()
			if err := repo.SetActiveAccountID(ctx, p, "f"); err != nil {
				t.Fatal(err)
			}
			c.OnManualSwitch(p, "f")
			_, err := repo.ApplyAccountMutation(ctx, p, id, spi.AccountMutation{TouchedRefreshed: true})
			return err
		}
		c.EvaluateAutoGuard(ctx, p)
		if len(h.switchedTo) > 0 || manual && repo.GetActiveAccountID(ctx, p) != "f" || !manual && len(h.refreshCalls) != 5 {
			t.Fatalf("manual=%v refreshed=%v switches=%v", manual, h.refreshCalls, h.switchedTo)
		}
	}
}

func TestPendingTurnSwitchTimeoutReleasesStateAndAllowsNextWait(t *testing.T) {
	coord, _, _, _ := newV2TestHarness(t)
	ctx := context.Background()
	plat := "demov2"
	nowMs := time.Now().UnixMilli()

	// 1. 回合持续活跃并触发延迟等待
	coord.setTurnProgressState(plat, true, false, nowMs)
	coord.schedulePendingTurnSwitch(ctx, plat, "a2", "Account 2", "low quota", nowMs)
	if _, _, active := coord.getPendingTurnSwitch(plat); !active {
		t.Fatalf("expected pending turn switch to be active")
	}

	// 2. 模拟等待超 5 分钟后轮询触发超时分支
	coord.turnMu.Lock()
	if pt := coord.pendingTurns[plat]; pt != nil {
		if pt.timer != nil {
			pt.timer.Stop()
		}
		pt.deadlineMs = nowMs - 1
	}
	coord.turnMu.Unlock()

	coord.pollPendingTurnSwitch(plat)
	if _, _, active := coord.getPendingTurnSwitch(plat); active {
		t.Fatalf("expected pending turn switch cleared after timeout")
	}
	coord.turnMu.Lock()
	_, stillExists := coord.pendingTurns[plat]
	coord.turnMu.Unlock()
	if stillExists {
		t.Fatalf("expected pendingTurns map entry deleted after timeout")
	}

	// 3. 验证状态机释放后可正常进入下一轮等待，不死锁
	coord.schedulePendingTurnSwitch(ctx, plat, "a3", "Account 3", "retry low quota", time.Now().UnixMilli())
	target, _, active := coord.getPendingTurnSwitch(plat)
	if !active || target != "Account 3" {
		t.Fatalf("expected new pending turn switch active for Account 3, got active=%v target=%q", active, target)
	}
	coord.clearPendingTurnSwitch(plat)
}
