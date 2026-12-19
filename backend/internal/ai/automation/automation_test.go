package automation

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"motehalo/backend/internal/ai/automation/safety"
	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/store"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/persistence"
	"motehalo/backend/internal/core/platform"
)

func TestEvaluatePercentGuardPartitionIsolationAndScopes(t *testing.T) {
	low := 5
	highCN := 80
	highIntl := 95
	accs := []spi.StoredAccount{
		{ID: "a1", Platform: "demo", PartitionKey: "cn", GroupID: "g1", Tags: []string{"prod"}},
		{ID: "a2", Platform: "demo", PartitionKey: "intl", GroupID: "g1", Tags: []string{"prod"}},
		{ID: "a3", Platform: "demo", PartitionKey: "cn", GroupID: "g2", Tags: []string{"backup"}},
	}
	projs := []spi.AccountProjection{
		{ID: "a1", PartitionKey: "cn", RemainingPct: &low, Score: 5, CanSwitch: true, EligibleForAuto: true, Health: "healthy"},
		{ID: "a2", PartitionKey: "intl", RemainingPct: &highIntl, Score: 95, CanSwitch: true, EligibleForAuto: true, Health: "healthy"},
		{ID: "a3", PartitionKey: "cn", RemainingPct: &highCN, Score: 80, CanSwitch: true, EligibleForAuto: true, Health: "healthy"},
	}
	dec := safety.EvaluatePercentGuard(spi.PercentAutoSwitchConfig{AutoSwitchEnabled: true, Threshold: 15}, accs, projs, "a1")
	if !dec.ShouldSwitch || dec.CandidateID != "a3" {
		t.Fatalf("expected partition-isolated switch to a3, got %+v", dec)
	}

	// Group scope filtering rejects a3 because a3 is in g2, not g1
	decGroup := safety.EvaluatePercentGuard(spi.PercentAutoSwitchConfig{
		AutoSwitchEnabled: true, Threshold: 15, ScopeMode: "group", CandidateGroupID: "g1",
	}, accs, projs, "a1")
	if decGroup.ShouldSwitch {
		t.Fatalf("expected group scope g1 to exclude g2/intl candidates, got %+v", decGroup)
	}

	// Selected scope picks a3 explicitly
	decSel := safety.EvaluatePercentGuard(spi.PercentAutoSwitchConfig{
		AutoSwitchEnabled: true, Threshold: 15, ScopeMode: "selected", CandidateAccountIDs: []string{"a3"},
	}, accs, projs, "a1")
	if !decSel.ShouldSwitch || decSel.CandidateID != "a3" {
		t.Fatalf("expected selected scope to pick a3, got %+v", decSel)
	}

	// MatchAccountScope checks group + case-insensitive tag match
	if !safety.MatchAccountScope("g1", []string{"Prod", "VIP"}, "g1", []string{"vip"}) {
		t.Fatalf("expected MatchAccountScope true for matching group and tag")
	}
	if safety.MatchAccountScope("g2", []string{"VIP"}, "g1", []string{"vip"}) {
		t.Fatalf("expected MatchAccountScope false on group mismatch")
	}
	if safety.MatchAccountScope("g1", []string{"other"}, "g1", []string{"vip"}) {
		t.Fatalf("expected MatchAccountScope false on tag mismatch")
	}
}

func TestSwitchSafetyCaptureAndRollback(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatalf("open vault: %v", err)
	}
	repo, err := store.NewRepository(nil, nil)
	if err != nil {
		t.Fatalf("new repo: %v", err)
	}
	defer repo.Close()

	env := &hostenv.Env{
		AppPaths:    foundation.AppPaths{DataDir: dir},
		Home:        dir,
		Isolated:    true,
		SecretVault: vault,
		CredStore:   hostenv.NewMemoryCredentialStore(),
	}
	safety := safety.NewSwitchSafety(repo, env)
	defer safety.WaitPending()

	targetFile := filepath.Join(dir, "auth.json")
	if err := os.WriteFile(targetFile, []byte(`{"user":"before"}`), 0o600); err != nil {
		t.Fatalf("write before: %v", err)
	}
	specBefore := platform.CredentialSpec{Service: "demo/cred", Account: "alice", WindowsTarget: "demo/cred", ClearServiceBeforeWrite: true}
	_ = env.CredStore.Write(specBefore, []byte("secret-before"))

	snapID := safety.CaptureSnapshot("demo", []string{targetFile}, []platform.CredentialSpec{{Service: "demo/cred", WindowsTarget: "demo/cred", ClearServiceBeforeWrite: true}})
	if snapID == "" {
		t.Fatalf("expected non-empty snapshot id")
	}

	_ = os.WriteFile(targetFile, []byte(`{"user":"after"}`), 0o600)
	_ = env.CredStore.Write(platform.CredentialSpec{Service: "demo/cred", Account: "bob", WindowsTarget: "demo/cred", ClearServiceBeforeWrite: true}, []byte("secret-after"))

	plat, err := safety.RollbackSnapshot(context.Background(), snapID)
	if err != nil || plat != "demo" {
		t.Fatalf("rollback failed: plat=%s err=%v", plat, err)
	}
	afterRaw, _ := os.ReadFile(targetFile)
	if string(afterRaw) != `{"user":"before"}` {
		t.Fatalf("file not restored: %s", string(afterRaw))
	}
	userAfter, credRaw, ok, _ := env.CredStore.ReadWithUser(platform.CredentialSpec{Service: "demo/cred", WindowsTarget: "demo/cred"})
	if !ok || userAfter != "alice" || string(credRaw) != "secret-before" {
		t.Fatalf("cred not restored: ok=%v user=%s val=%s", ok, userAfter, string(credRaw))
	}
}

type fakeAutoPlugin struct {
	id      string
	pctByID map[string]int
}

func (p *fakeAutoPlugin) Descriptor() spi.PlatformDescriptor {
	return spi.PlatformDescriptor{ID: p.id, DisplayName: p.id}
}
func (p *fakeAutoPlugin) Init(spi.RuntimeServices) {}
func (p *fakeAutoPlugin) ProjectAccount(acc spi.StoredAccount, _ int64) spi.AccountProjection {
	pct := p.pctByID[acc.ID]
	return spi.AccountProjection{
		ID: acc.ID, Platform: p.id, Title: acc.Identity,
		RemainingPct: &pct, Score: float64(pct),
		CanRefresh: true, CanSwitch: true, EligibleForAuto: true, Health: "healthy",
	}
}
func (p *fakeAutoPlugin) ProjectSummary([]spi.StoredAccount, string, int64) spi.PlatformSummary {
	return spi.PlatformSummary{Platform: p.id}
}
func (p *fakeAutoPlugin) RefreshAccount(context.Context, spi.StoredAccount, bool) (spi.AccountMutation, error) {
	return spi.AccountMutation{}, nil
}
func (p *fakeAutoPlugin) SwitchAccount(context.Context, spi.StoredAccount, spi.SwitchOptions) (spi.SwitchResult, error) {
	return spi.SwitchResult{}, nil
}
func (p *fakeAutoPlugin) ImportLocal(context.Context, string) ([]spi.UpsertAccountCmd, error) {
	return nil, nil
}
func (p *fakeAutoPlugin) ReconcileClient(context.Context, []spi.StoredAccount, string) (spi.ClientStatus, string) {
	return spi.ClientStatus{}, ""
}
func (p *fakeAutoPlugin) ResolveExecutable(map[string]string) spi.ExecutableTarget {
	return spi.ExecutableTarget{}
}
func (p *fakeAutoPlugin) StopClient(context.Context, string) error   { return nil }
func (p *fakeAutoPlugin) LaunchClient(context.Context, string) error { return nil }

type fakeHostPort struct {
	repo            *store.Repository
	mu              sync.Mutex
	plugins         map[string]spi.PlatformPlugin
	refreshed       []string
	refreshedVerify []bool
	failRefresh     map[string]error
	failSwitch      map[string]error
	switched        []spi.SwitchOptions
	progressEvts    []spi.ProgressEvent
	runningByPlat   map[string]bool
	hasRunningCheck bool
}

func (h *fakeHostPort) AllPlugins() []spi.PlatformPlugin {
	out := make([]spi.PlatformPlugin, 0, len(h.plugins))
	for _, p := range h.plugins {
		out = append(out, p)
	}
	return out
}
func (h *fakeHostPort) Plugin(id string) (spi.PlatformPlugin, bool) {
	p, ok := h.plugins[id]
	return p, ok
}
func (h *fakeHostPort) RefreshAccount(ctx context.Context, plat, accID string, _ bool) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	key := plat + ":" + accID
	h.refreshed = append(h.refreshed, key)
	h.refreshedVerify = append(h.refreshedVerify, spi.IsAutoVerifyRefresh(ctx))
	if err, ok := h.failRefresh[key]; ok {
		return err
	}
	if h.repo != nil {
		_, err := h.repo.ApplyAccountMutation(ctx, plat, accID, spi.AccountMutation{TouchedRefreshed: true})
		return err
	}
	return nil
}
func (h *fakeHostPort) SwitchAccountLocked(_ context.Context, plat, accID string, opts spi.SwitchOptions) (spi.SwitchResult, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.switched = append(h.switched, opts)
	if err, ok := h.failSwitch[plat+":"+accID]; ok {
		return spi.SwitchResult{}, err
	}
	return spi.SwitchResult{Platform: opts.Platform, AccountID: opts.AccountID}, nil
}
func (h *fakeHostPort) IsPlatformClientRunning(_ context.Context, plat string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.hasRunningCheck {
		return true
	}
	return h.runningByPlat[plat]
}
func (h *fakeHostPort) NotifyPlatformChanged(string)              {}
func (h *fakeHostPort) InvalidateReconcileCache()                 {}
func (h *fakeHostPort) ReconcilePlatform(context.Context, string) {}
func (h *fakeHostPort) BroadcastProgress(ev spi.ProgressEvent) {
	h.mu.Lock()
	h.progressEvts = append(h.progressEvts, ev)
	h.mu.Unlock()
}
func (h *fakeHostPort) setRunning(plat string, running bool) {
	h.mu.Lock()
	if h.runningByPlat == nil {
		h.runningByPlat = make(map[string]bool)
	}
	h.runningByPlat[plat] = running
	h.mu.Unlock()
}
func (h *fakeHostPort) refreshedSnapshot() ([]string, []bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	ids := append([]string(nil), h.refreshed...)
	verify := append([]bool(nil), h.refreshedVerify...)
	return ids, verify
}

func TestCoordinatorAutoGuardCooldownAndRefreshStrategies(t *testing.T) {
	ctx := context.Background()
	repo, err := store.NewRepository(nil, nil)
	if err != nil {
		t.Fatalf("NewRepository: %v", err)
	}
	defer repo.Close()

	plug := &fakeAutoPlugin{
		id:      "alpha",
		pctByID: map[string]int{"a1": 8, "a2": 90},
	}
	host := &fakeHostPort{repo: repo,
		plugins:     map[string]spi.PlatformPlugin{"alpha": plug},
		failRefresh: map[string]error{},
	}
	env := &hostenv.Env{
		Isolated:  true,
		RiskGuard: hostenv.NewRiskGuardState(),
	}
	var bgWG sync.WaitGroup
	coord := NewCoordinator(repo, env, host, ctx, &bgWG)

	// Seed 2 accounts and enable auto-switch threshold=15
	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{ID: "a1", Platform: "alpha", Identity: "a1@test", MarkRefreshed: true})
	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{ID: "a2", Platform: "alpha", Identity: "a2@test"})
	_ = repo.SetActiveAccountID(ctx, "alpha", "a1")
	_ = repo.SavePlatformSettings(ctx, "alpha", json.RawMessage(`{"autoSwitch":{"autoSwitchEnabled":true,"threshold":15,"restartOnAutoSwitch":true}}`))

	// First EvaluateAutoGuard triggers pre-switch candidate verify + switch to a2; second call within cooldown must NOT trigger again
	coord.EvaluateAutoGuard(ctx, "alpha")
	coord.EvaluateAutoGuard(ctx, "alpha")
	if len(host.switched) != 1 || host.switched[0].AccountID != "a2" || host.switched[0].Trigger != "auto" {
		t.Fatalf("expected exactly 1 auto-switch to a2 (second blocked by cooldown), got %+v", host.switched)
	}
	if len(host.refreshed) != 1 || host.refreshed[0] != "alpha:a2" {
		t.Fatalf("expected pre-switch candidate verification to refresh a2 once, got %v", host.refreshed)
	}
	host.refreshed = nil

	// manual_only mode skips RefreshAllBackground
	gs := spi.DefaultGlobalAISettings()
	gs.RefreshStrategy.Mode = "manual_only"
	_ = repo.SaveGlobalSettings(ctx, gs)
	coord.RefreshAllBackground(ctx)
	if len(host.refreshed) != 0 {
		t.Fatalf("manual_only should skip background refresh, got %v", host.refreshed)
	}

	// local_first mode with ActiveRefreshMinutes > 0 refreshes ONLY active account (a1)
	gs.RefreshStrategy.Mode = "local_first"
	gs.RefreshStrategy.ActiveRefreshMinutes = 15
	_ = repo.SaveGlobalSettings(ctx, gs)
	coord.RefreshAllBackground(ctx)
	if len(host.refreshed) != 1 || host.refreshed[0] != "alpha:a1" {
		t.Fatalf("local_first should refresh active account a1 only, got %v", host.refreshed)
	}

	// RiskGuard cooldown should block immediate re-refresh of a1, but hybrid mode still refreshes a2
	gs.RefreshStrategy.Mode = "hybrid"
	_ = repo.SaveGlobalSettings(ctx, gs)
	coord.RefreshAllBackground(ctx)
	if len(host.refreshed) != 2 || host.refreshed[1] != "alpha:a2" {
		t.Fatalf("expected RiskGuard to skip a1 and refresh a2, got %v", host.refreshed)
	}

	// Quiet hours skips RefreshActiveAccountsOnly even after clearing RiskGuard
	env.RiskGuard = hostenv.NewRiskGuardState()
	now := time.Now()
	gs.RefreshStrategy.QuietHoursEnabled = true
	gs.RefreshStrategy.QuietHoursStart = now.Add(-1 * time.Hour).Format("15:04")
	gs.RefreshStrategy.QuietHoursEnd = now.Add(1 * time.Hour).Format("15:04")
	_ = repo.SaveGlobalSettings(ctx, gs)
	prevLen := len(host.refreshed)
	coord.RefreshActiveAccountsOnly(ctx)
	if len(host.refreshed) != prevLen {
		t.Fatalf("quiet hours should skip RefreshActiveAccountsOnly")
	}

	// LaunchAsyncRefreshTargets batch_refresh runs concurrently and broadcasts final completed progress
	host.failRefresh["alpha:a2"] = errors.New("quota 500")
	taskID := coord.LaunchAsyncRefreshTargets("batch_refresh", []RefreshTarget{
		{Platform: "alpha", AccountID: "a1", Label: "A1"},
		{Platform: "alpha", AccountID: "a2", Label: "A2"},
	}, true)
	bgWG.Wait()
	if taskID == "" || len(host.progressEvts) == 0 {
		t.Fatalf("expected progress events for batch_refresh")
	}
	last := host.progressEvts[len(host.progressEvts)-1]
	if last.Status != "completed" || last.Total != 2 || last.Succeeded != 1 || last.Failed != 1 {
		t.Fatalf("unexpected final batch_refresh progress: %+v", last)
	}
}

func TestEvaluatePercentGuardBoundariesResetRecoveryAndMultiCandidateFailover(t *testing.T) {
	nowMs := int64(1_800_000_000_000)
	pct15 := 15
	pct16 := 16
	pct0 := 0
	pct80 := 80

	// 1. 严格阈值边界：当前 == 15% 触发，跳过 == 15% 的 a2，选中 > 15% 的 a3 与本地重置恢复的 a4
	accs := []spi.StoredAccount{
		{ID: "a1", Priority: 1},
		{ID: "a2", Priority: 2},
		{ID: "a3", Priority: 3},
		{ID: "a4", Priority: 4},
	}
	projs := []spi.AccountProjection{
		{ID: "a1", RemainingPct: &pct15, Score: 15, CanSwitch: true, EligibleForAuto: true, Health: "healthy"},
		{ID: "a2", RemainingPct: &pct15, Score: 15, CanSwitch: true, EligibleForAuto: true, Health: "healthy"},
		{ID: "a3", RemainingPct: &pct16, Score: 16, CanSwitch: true, EligibleForAuto: true, Health: "healthy"},
		{ID: "a4", RemainingPct: &pct0, ResetAtMs: nowMs - 1000, Score: 0, CanSwitch: true, EligibleForAuto: true, Health: "healthy"},
	}
	cfg := spi.PercentAutoSwitchConfig{AutoSwitchEnabled: true, Threshold: 15}
	dec := safety.EvaluatePercentGuardAt(cfg, accs, projs, "a1", nowMs)
	if !dec.ShouldSwitch || dec.CandidateID != "a4" || len(dec.CandidateIDs) != 2 || dec.CandidateIDs[1] != "a3" {
		t.Fatalf("expected a4 (reset recovered) then a3, got %+v", dec)
	}

	// 2. 当前剩余 > 阈值时不得触发
	projs[0].RemainingPct = &pct16
	if decAbove := safety.EvaluatePercentGuardAt(cfg, accs, projs, "a1", nowMs); decAbove.ShouldSwitch {
		t.Fatalf("expected no switch when active > threshold, got %+v", decAbove)
	}

	// 3. Coordinator 多候选 Failover：开始操作客户端后，即使失败也不能连续停启
	ctx := context.Background()
	repo, err := store.NewRepository(nil, nil)
	if err != nil {
		t.Fatalf("NewRepository: %v", err)
	}
	defer repo.Close()

	plug := &fakeAutoPlugin{
		id:      "beta",
		pctByID: map[string]int{"b1": 5, "b2": 95, "b3": pct80},
	}
	host := &fakeHostPort{repo: repo,
		plugins:    map[string]spi.PlatformPlugin{"beta": plug},
		failSwitch: map[string]error{"beta:b2": errors.New("token revoked")},
	}
	env := &hostenv.Env{Isolated: true, RiskGuard: hostenv.NewRiskGuardState()}
	var wg sync.WaitGroup
	coord := NewCoordinator(repo, env, host, ctx, &wg)

	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{ID: "b1", Platform: "beta", Identity: "b1@test"})
	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{ID: "b2", Platform: "beta", Identity: "b2@test"})
	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{ID: "b3", Platform: "beta", Identity: "b3@test"})
	_ = repo.SetActiveAccountID(ctx, "beta", "b1")
	_ = repo.SavePlatformSettings(ctx, "beta", json.RawMessage(`{"autoSwitch":{"autoSwitchEnabled":true,"threshold":15,"selectionStrategy":"max_quota"}}`))

	coord.EvaluateAutoGuard(ctx, "beta")
	if len(host.switched) != 1 || host.switched[0].AccountID != "b2" {
		t.Fatalf("one client operation per round, got %+v", host.switched)
	}
	coord2 := NewCoordinator(repo, env, host, ctx, &wg)
	coord2.EvaluateAutoGuard(ctx, "beta")
	if len(host.switched) != 1 {
		t.Fatal("restart lost protection")
	}
}

func TestAdaptiveAutoGuardRefreshSkipsIdleAndRefreshesRunning(t *testing.T) {
	ctx := context.Background()
	repo, err := store.NewRepository(nil, nil)
	if err != nil {
		t.Fatalf("NewRepository: %v", err)
	}
	defer repo.Close()

	plug := &fakeAutoPlugin{
		id:      "gamma",
		pctByID: map[string]int{"g1": 22, "g2": 90},
	}
	host := &fakeHostPort{repo: repo,
		plugins:         map[string]spi.PlatformPlugin{"gamma": plug},
		runningByPlat:   map[string]bool{"gamma": false},
		hasRunningCheck: true,
	}
	env := &hostenv.Env{Isolated: true, RiskGuard: hostenv.NewRiskGuardState()}
	var wg sync.WaitGroup
	defer wg.Wait()
	coord := NewCoordinator(repo, env, host, ctx, &wg)

	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{ID: "g1", Platform: "gamma", Identity: "g1@test"})
	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{ID: "g2", Platform: "gamma", Identity: "g2@test", LastRefreshedAt: time.Now().UnixMilli()})
	_ = repo.SetActiveAccountID(ctx, "gamma", "g1")
	_ = repo.SavePlatformSettings(ctx, "gamma", json.RawMessage(`{"autoSwitch":{"autoSwitchEnabled":true,"threshold":15}}`))

	// 客户端未运行时：0 网络刷新
	n := coord.TickAdaptiveAutoGuardRefresh(ctx)
	wg.Wait()
	refreshed, _ := host.refreshedSnapshot()
	if n != 0 || len(refreshed) != 0 {
		t.Fatalf("expected 0 refreshes when client not running, got n=%d refreshed=%v", n, refreshed)
	}

	// 客户端运行中且处于低额临界区（22% <= 15%+15%）：触发 1 次带 AutoVerifyRefresh 标记的刷新
	host.setRunning("gamma", true)
	n = coord.TickAdaptiveAutoGuardRefresh(ctx)
	wg.Wait()
	refreshed, refreshedVerify := host.refreshedSnapshot()
	if n != 1 || len(refreshed) != 1 || !refreshedVerify[0] {
		t.Fatalf("expected 1 auto-verify refresh when running, got n=%d refreshed=%v verify=%v", n, refreshed, refreshedVerify)
	}

	// 立即再次 tick 命中 60s 自适应间隔冷却，不重复刷
	if n := coord.TickAdaptiveAutoGuardRefresh(ctx); n != 0 {
		t.Fatalf("expected immediate second tick skipped by adaptive interval, got %d", n)
	}
}

type fakeResumablePlugin struct {
	fakeAutoPlugin
	captured  *spi.TaskResumeContext
	resumeCnt int
	lastOpts  spi.TaskResumeOptions
	mu        sync.Mutex
}

func (p *fakeResumablePlugin) CaptureActiveTaskContext(_ context.Context, _ int64) (*spi.TaskResumeContext, bool) {
	if p.captured == nil {
		return nil, false
	}
	return p.captured, true
}

func (p *fakeResumablePlugin) ResumeInterruptedTask(_ context.Context, prev *spi.TaskResumeContext, opts spi.TaskResumeOptions) spi.TaskResumeResult {
	p.mu.Lock()
	p.resumeCnt++
	p.lastOpts = opts
	p.mu.Unlock()
	return spi.TaskResumeResult{
		Attempted:    true,
		Succeeded:    true,
		Mode:         "handoff_relay",
		SessionID:    prev.SessionID,
		WorkspaceDir: prev.WorkspaceDir,
		Message:      "ok",
	}
}

func TestCoordinatorAutoResumeAndCircuitBreaker(t *testing.T) {
	ctx := context.Background()
	repo, err := store.NewRepository(nil, nil)
	if err != nil {
		t.Fatalf("NewRepository: %v", err)
	}
	defer repo.Close()

	plug := &fakeResumablePlugin{
		fakeAutoPlugin: fakeAutoPlugin{
			id:      "delta",
			pctByID: map[string]int{"d1": 0, "d2": 90},
		},
		captured: &spi.TaskResumeContext{
			SessionID:    "sess-42",
			WorkspaceDir: `D:\work\demo`,
			LastUserGoal: "修复自动切号",
		},
	}
	host := &fakeHostPort{repo: repo, plugins: map[string]spi.PlatformPlugin{"delta": plug}}
	env := &hostenv.Env{Isolated: true, RiskGuard: hostenv.NewRiskGuardState()}
	var wg sync.WaitGroup
	coord := NewCoordinator(repo, env, host, ctx, &wg)

	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{ID: "d1", Platform: "delta", Identity: "d1@test"})
	_, _, _ = repo.UpsertAccount(ctx, spi.UpsertAccountCmd{ID: "d2", Platform: "delta", Identity: "d2@test"})
	_ = repo.SetActiveAccountID(ctx, "delta", "d1")
	_ = repo.SavePlatformSettings(ctx, "delta", json.RawMessage(`{"autoSwitch":{"autoSwitchEnabled":true,"threshold":15,"restartOnAutoSwitch":false,"autoResumeEnabled":true,"autoResumeMode":"auto","autoResumeMaxRelays":2}}`))

	// Exercise the relay budget separately from the restart floor
	coord.ResetAutoSwitchGuard(ctx, "delta")
	coord.EvaluateAutoGuard(ctx, "delta")
	wg.Wait()
	coord.ResetAutoSwitchGuard(ctx, "delta")
	coord.EvaluateAutoGuard(ctx, "delta")
	wg.Wait()
	if plug.resumeCnt != 2 {
		t.Fatalf("expected 2 auto-resumes before breaker, got %d", plug.resumeCnt)
	}
	lastOK := coord.LastTaskResume("delta")
	if lastOK == nil || !lastOK.Succeeded || lastOK.Mode != "handoff_relay" || lastOK.RelayCount != 2 {
		t.Fatalf("unexpected LastTaskResume after 2nd relay: %+v", lastOK)
	}

	// 3rd switch within 30m hits circuit breaker (maxRelays=2) -> Mode=circuit_open and no extra resume spawn
	coord.ResetAutoSwitchGuard(ctx, "delta")
	coord.EvaluateAutoGuard(ctx, "delta")
	wg.Wait()
	if plug.resumeCnt != 2 {
		t.Fatalf("expected circuit breaker to block 3rd resume, got %d", plug.resumeCnt)
	}
	lastBroken := coord.LastTaskResume("delta")
	if lastBroken == nil || lastBroken.Mode != "circuit_open" || lastBroken.Succeeded {
		t.Fatalf("expected circuit_open LastTaskResume, got %+v", lastBroken)
	}
}

func TestRecoveredGuardOnlyRetriesWhenStillNecessary(t *testing.T) {
	for _, pct := range []int{5, 95} {
		ctx := context.Background()
		repo, err := store.NewRepository(nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = repo.Close() })
		plug := &fakeAutoPlugin{id: "beta", pctByID: map[string]int{"b1": pct, "b2": 90}}
		host := &fakeHostPort{repo: repo, plugins: map[string]spi.PlatformPlugin{"beta": plug}, failSwitch: map[string]error{"beta:b2": errors.New("launch failed")}}
		for _, id := range []string{"b1", "b2"} {
			if _, _, err := repo.UpsertAccount(ctx, spi.UpsertAccountCmd{Platform: "beta", ID: id, Identity: id + "@test", SetActive: id == "b1"}); err != nil {
				t.Fatal(err)
			}
		}
		if err := repo.SavePlatformSettings(ctx, "beta", json.RawMessage(`{"autoSwitch":{"autoSwitchEnabled":true,"threshold":15}}`)); err != nil {
			t.Fatal(err)
		}
		g := safety.NewGuardTracker()
		g.Restore(repo)
		past := time.Now().Add(-11 * time.Minute).UnixMilli()
		if _, ok := g.Reserve("beta", "b1", "b2", 0, true, past); !ok || !g.Finish("beta", "launch failed", past) {
			t.Fatal("failed to simulate initial incident")
		}
		env := &hostenv.Env{Isolated: true, RiskGuard: hostenv.NewRiskGuardState()}
		coord := NewCoordinator(repo, env, host, ctx, &sync.WaitGroup{})
		due := coord.guard.Due(time.Now().UnixMilli())
		if len(due) != 1 || due[0] != "beta" {
			t.Fatal("retry not scheduled", due)
		}
		coord.EvaluateAutoGuard(ctx, "beta")
		coord = NewCoordinator(repo, env, host, ctx, &sync.WaitGroup{})
		coord.EvaluateAutoGuard(ctx, "beta")
		view, _, _ := coord.guard.Status("beta")
		if pct == 5 && (len(host.switched) != 1 || host.switched[0].Attempt != 2 || !view.Paused) {
			t.Fatalf("missing retry or pause %+v %+v", host.switched, view)
		}
		if pct == 95 && (len(host.switched) != 0 || view.Attempt != 0) {
			t.Fatalf("replayed after quota recovery %+v %+v", host.switched, view)
		}
	}
}
