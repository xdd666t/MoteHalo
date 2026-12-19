package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	aiproxy "motehalo/backend/internal/ai/proxy"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/persistence"
)

type fakePlugin struct {
	id           string
	order        int
	svc          spi.RuntimeServices
	switched     string
	refreshHook  func(ctx context.Context, acc spi.StoredAccount, force bool) (spi.AccountMutation, error)
	switchHook   func(ctx context.Context, acc spi.StoredAccount, opts spi.SwitchOptions) (spi.SwitchResult, error)
	onQuotaHook  func(ctx context.Context, acc spi.StoredAccount)
	refreshCalls []bool
	mu           sync.Mutex
}

func (f *fakePlugin) Descriptor() spi.PlatformDescriptor {
	return spi.PlatformDescriptor{
		ID: f.id, DisplayName: "Fake " + f.id, ShortName: f.id, MicroCode: "FK",
		BrandColorLight: "#2563EB", BrandColorDark: "#60A5FA", Order: f.order,
	}
}
func (f *fakePlugin) Init(svc spi.RuntimeServices) { f.svc = svc }
func (f *fakePlugin) ProjectAccount(acc spi.StoredAccount, _ int64) spi.AccountProjection {
	pct := 75
	return spi.AccountProjection{
		ID: acc.ID, Platform: f.id, Title: spi.NonEmptyOr(acc.DisplayName, acc.Identity),
		PlanLabel: "PRO", Health: "healthy", Score: 75, RemainingPct: &pct,
		PrimaryMetric: "75%", CanRefresh: true, CanSwitch: true, EligibleForAuto: true,
	}
}
func (f *fakePlugin) ProjectSummary(accs []spi.StoredAccount, activeID string, nowMs int64) spi.PlatformSummary {
	sum := spi.PlatformSummary{Platform: f.id, Total: len(accs), Healthy: len(accs)}
	for _, a := range accs {
		if a.ID == activeID {
			p := f.ProjectAccount(a, nowMs)
			sum.ActiveAccount = &p
		}
	}
	return sum
}
func (f *fakePlugin) RefreshAccount(ctx context.Context, acc spi.StoredAccount, force bool) (spi.AccountMutation, error) {
	f.mu.Lock()
	f.refreshCalls = append(f.refreshCalls, force)
	hook := f.refreshHook
	f.mu.Unlock()
	if hook != nil {
		return hook(ctx, acc, force)
	}
	return spi.AccountMutation{Quota: json.RawMessage(`{"pct":90}`), TouchedRefreshed: true}, nil
}

func (f *fakePlugin) UsageCapabilities() spi.UsageCapabilities     { return spi.UsageCapabilities{} }
func (f *fakePlugin) PricingRates() []spi.PricingRate              { return nil }
func (f *fakePlugin) UsageAccountKey(acc spi.StoredAccount) string { return acc.Identity }
func (f *fakePlugin) ScanOrFetchEvents(_ context.Context, _ spi.UsageScanReq) (spi.UsageScanResult, error) {
	return spi.UsageScanResult{}, nil
}
func (f *fakePlugin) BuildAccountUsageSummary(_ context.Context, acc spi.StoredAccount, _ []spi.UsageEvent, _ []spi.PricingRate, _ string, _ int64) spi.AccountUsageSummary {
	return spi.AccountUsageSummary{AccountID: acc.ID}
}
func (f *fakePlugin) OnQuotaUpdated(ctx context.Context, acc spi.StoredAccount, _ json.RawMessage, _ int64) {
	f.mu.Lock()
	hook := f.onQuotaHook
	f.mu.Unlock()
	if hook != nil {
		hook(ctx, acc)
	}
}
func (f *fakePlugin) CreditsLedger(_ context.Context, _ string) []spi.CreditsDeltaEntry { return nil }
func (f *fakePlugin) SmartRefreshTelemetry() *spi.SmartRefreshStatus                    { return nil }
func (f *fakePlugin) SwitchAccount(ctx context.Context, acc spi.StoredAccount, opts spi.SwitchOptions) (spi.SwitchResult, error) {
	f.mu.Lock()
	f.switched = acc.ID
	hook := f.switchHook
	f.mu.Unlock()
	if hook != nil {
		return hook(ctx, acc, opts)
	}
	return spi.SwitchResult{Platform: f.id, AccountID: acc.ID, AccountLabel: acc.Identity, Restarted: true}, nil
}
func (f *fakePlugin) ImportLocal(_ context.Context, _ string) ([]spi.UpsertAccountCmd, error) {
	return []spi.UpsertAccountCmd{{Platform: f.id, Identity: f.id + "@local.test", DisplayName: "Local " + f.id}}, nil
}
func (f *fakePlugin) ReconcileClient(_ context.Context, _ []spi.StoredAccount, activeID string) (spi.ClientStatus, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return spi.ClientStatus{Platform: f.id, DisplayName: f.id, Detected: true, DiskMatched: f.switched != "", ActiveAccountID: f.switched, Running: f.switched != ""}, f.switched
}
func (f *fakePlugin) ResolveExecutable(_ map[string]string) spi.ExecutableTarget {
	return spi.ExecutableTarget{}
}
func (f *fakePlugin) StopClient(_ context.Context, _ string) error   { return nil }
func (f *fakePlugin) LaunchClient(_ context.Context, _ string) error { return nil }

func (f *fakePlugin) Contract() contract.FeatureContract {
	return contract.FeatureContract{
		ID:          f.id,
		RPCPrefixes: []string{f.id + "."},
		RPCSchemas:  []contract.RPCSchemaEntry{{Method: f.id + ".ping", ReqTS: "void", RespTS: "{ pong: boolean }"}},
	}
}
func (f *fakePlugin) RegisterRPC(reg contract.RPCRegistrar) {
	reg.Register(f.id+".ping", func(_ context.Context, _ json.RawMessage) (any, error) {
		return map[string]any{"pong": true}, nil
	})
}

type fakeRegistrar struct {
	handlers map[string]contract.HandlerFunc
}

func (r *fakeRegistrar) Register(method string, fn contract.HandlerFunc)  { r.handlers[method] = fn }
func (r *fakeRegistrar) RegisterHTTPHandler(_ string, _ http.HandlerFunc) {}
func (r *fakeRegistrar) CheckAuth(_ *http.Request) bool                   { return true }
func (r *fakeRegistrar) BaseURL() string                                  { return "http://127.0.0.1:0" }
func (r *fakeRegistrar) AllowCORSHeaders(_ ...string)                     {}

func TestRuntimeMicrokernelEndToEnd(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatalf("open vault: %v", err)
	}
	var mu sync.Mutex
	var topics []string
	pA := &fakePlugin{id: "alpha", order: 1}
	pB := &fakePlugin{id: "beta", order: 2}
	rt, err := NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir, BackupsDir: filepath.Join(dir, "backups")}, nil, vault, nil, func(topic string, _ any) {
		mu.Lock()
		topics = append(topics, topic)
		mu.Unlock()
	}, pA, pB)
	if err != nil {
		t.Fatalf("NewRuntimeWithHome: %v", err)
	}
	defer rt.Close()

	ctx := context.Background()
	reg := &fakeRegistrar{handlers: make(map[string]contract.HandlerFunc)}
	rt.RegisterRPC(reg, RPCDeps{})

	// Custom RPC auto-mounted
	if _, ok := reg.handlers["alpha.ping"]; !ok {
		t.Fatalf("expected custom plugin RPC alpha.ping to be mounted")
	}
	if len(AllContracts(rt.AllPlugins())) != 3 {
		t.Fatalf("expected 3 contracts (core + 2 plugins), got %d", len(AllContracts(rt.AllPlugins())))
	}

	// ImportLocal + Switch + Refresh + Sharded Snapshot isolation
	accs, err := rt.ImportLocal(ctx, "alpha", "")
	if err != nil || len(accs) != 1 {
		t.Fatalf("ImportLocal alpha failed: %v", err)
	}
	if _, err := rt.SwitchAccount(ctx, "alpha", accs[0].ID, spi.SwitchOptions{}); err != nil {
		t.Fatalf("SwitchAccount failed: %v", err)
	}
	if err := rt.RefreshAccount(ctx, "alpha", accs[0].ID, true); err != nil {
		t.Fatalf("RefreshAccount failed: %v", err)
	}
	snapA, err := rt.BuildPlatformSnapshot(ctx, "alpha")
	if err != nil || len(snapA.Accounts) != 1 || snapA.ActiveAccountID != accs[0].ID {
		t.Fatalf("BuildPlatformSnapshot alpha unexpected: %+v err=%v", snapA, err)
	}
	snapB, err := rt.BuildPlatformSnapshot(ctx, "beta")
	if err != nil || len(snapB.Accounts) != 0 || snapB.Revision != 0 {
		t.Fatalf("platform isolation broken for beta: %+v err=%v", snapB, err)
	}
	ov := rt.BuildOverview(ctx)
	if ov.TotalAccounts != 1 || len(ov.Platforms) != 2 || ov.DetectedClients != 2 {
		t.Fatalf("BuildOverview unexpected: %+v", ov)
	}
	tb := rt.BuildTaskbarQuotaSnapshot()
	if len(tb.Platforms) != 1 || tb.Platforms[0].Platform != "alpha" || tb.Platforms[0].PrimaryPct != 75 {
		t.Fatalf("BuildTaskbarQuotaSnapshot unexpected: %+v", tb)
	}
}

func TestManualRefreshAccountImmediateAndForceFlightIsolation(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatalf("open vault: %v", err)
	}
	onQuotaRelease := make(chan struct{})
	onQuotaEntered := make(chan struct{}, 4)
	pA := &fakePlugin{
		id:    "alpha",
		order: 1,
		onQuotaHook: func(_ context.Context, _ spi.StoredAccount) {
			select {
			case onQuotaEntered <- struct{}{}:
			default:
			}
			<-onQuotaRelease
		},
	}
	rt, err := NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir, BackupsDir: filepath.Join(dir, "backups")}, nil, vault, nil, nil, pA)
	if err != nil {
		t.Fatalf("NewRuntimeWithHome: %v", err)
	}
	var releaseOnce sync.Once
	releaseQuota := func() { releaseOnce.Do(func() { close(onQuotaRelease) }) }
	defer func() {
		releaseQuota()
		rt.Close()
	}()

	ctx := context.Background()
	reg := &fakeRegistrar{handlers: make(map[string]contract.HandlerFunc)}
	rt.RegisterRPC(reg, RPCDeps{})

	accs, err := rt.ImportLocal(ctx, "alpha", "")
	if err != nil || len(accs) != 1 {
		t.Fatalf("ImportLocal failed: %v", err)
	}

	// 1. ai.refreshAccount 未传 force 时默认 force=true，且不被慢速 OnQuotaUpdated 阻塞
	start := time.Now()
	rawRes, err := reg.handlers["ai.refreshAccount"](ctx, json.RawMessage(`{"platform":"alpha","id":"`+accs[0].ID+`"}`))
	if err != nil {
		t.Fatalf("ai.refreshAccount failed: %v", err)
	}
	if elapsed := time.Since(start); elapsed >= 2*time.Second {
		t.Fatalf("expected immediate return without waiting for OnQuotaUpdated, took %v", elapsed)
	}
	snap, ok := rawRes.(spi.PlatformSnapshot)
	if !ok || snap.Platform != "alpha" || len(snap.Accounts) != 1 {
		t.Fatalf("unexpected PlatformSnapshot result: %#v", rawRes)
	}
	pA.mu.Lock()
	if len(pA.refreshCalls) != 1 || !pA.refreshCalls[0] {
		pA.mu.Unlock()
		t.Fatalf("expected ai.refreshAccount to default force=true, calls=%v", pA.refreshCalls)
	}
	pA.mu.Unlock()

	// 2. 后台非强制刷新进行中时，手动强制刷新不得被单飞合并吞掉
	releaseQuota()
	bgStarted := make(chan struct{})
	bgRelease := make(chan struct{})
	pA.mu.Lock()
	pA.onQuotaHook = nil
	pA.refreshCalls = nil
	pA.refreshHook = func(_ context.Context, _ spi.StoredAccount, force bool) (spi.AccountMutation, error) {
		if !force {
			close(bgStarted)
			<-bgRelease
		}
		return spi.AccountMutation{Quota: json.RawMessage(`{"pct":95}`), TouchedRefreshed: true}, nil
	}
	pA.mu.Unlock()

	bgDone := make(chan error, 1)
	go func() {
		bgDone <- rt.RefreshAccount(ctx, "alpha", accs[0].ID, false)
	}()
	<-bgStarted

	manualDone := make(chan error, 1)
	go func() {
		_, rErr := rt.RefreshAccountImmediate(ctx, "alpha", accs[0].ID, true)
		manualDone <- rErr
	}()
	close(bgRelease)

	if err := <-manualDone; err != nil {
		t.Fatalf("manual refresh failed: %v", err)
	}
	if err := <-bgDone; err != nil {
		t.Fatalf("background refresh failed: %v", err)
	}
	pA.mu.Lock()
	sawForce := false
	for _, f := range pA.refreshCalls {
		if f {
			sawForce = true
		}
	}
	calls := append([]bool(nil), pA.refreshCalls...)
	pA.mu.Unlock()
	if !sawForce || len(calls) < 2 {
		t.Fatalf("expected manual force=true refresh to execute independently of in-flight force=false, calls=%v", calls)
	}
}

func TestRuntimeCloseWithContextRespectsDeadline(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(dir)
	if err != nil {
		t.Fatalf("OpenSecretVault: %v", err)
	}
	rt, err := NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir, BackupsDir: filepath.Join(dir, "backups")}, nil, vault, nil, nil, &fakePlugin{id: "alpha", order: 1})
	if err != nil {
		t.Fatalf("NewRuntimeWithHome: %v", err)
	}

	release := make(chan struct{})
	rt.BackgroundWG().Add(1)
	go func() {
		defer rt.BackgroundWG().Done()
		<-release
	}()
	defer close(release)

	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	start := time.Now()
	rt.CloseWithContext(ctx)
	elapsed := time.Since(start)
	if elapsed > 500*time.Millisecond {
		t.Fatalf("CloseWithContext blocked past deadline: %v", elapsed)
	}
}

type fakeRecoveryPlugin struct {
	*fakePlugin
	rebuildCh chan struct{}
}

func (f *fakeRecoveryPlugin) ProbeLocalUsageSources(_ context.Context) spi.UsageSourceProbe {
	return spi.UsageSourceProbe{HasLocalData: true, CandidateFiles: 1, TotalBytes: 512, SourceLabel: "Fake Local"}
}

func (f *fakeRecoveryPlugin) ReconstructHistoricalAttribution(_ context.Context, _ []spi.StoredAccount, _ string, _ []spi.UsageEvent) spi.UsageAttributionReport {
	return spi.UsageAttributionReport{}
}

func (f *fakeRecoveryPlugin) RebuildUsageCalibration(_ context.Context, accs []spi.StoredAccount, _ []spi.UsageEvent, _ []spi.PricingRate, _ string, _ int64) int {
	select {
	case f.rebuildCh <- struct{}{}:
	default:
	}
	return len(accs)
}

func TestRuntimeSilentUsageRecoveryRunsInBackgroundWithoutProgressPopup(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(dir)
	if err != nil {
		t.Fatalf("OpenSecretVault: %v", err)
	}
	var mu sync.Mutex
	progressTopics := 0
	usageUpdated := 0
	plug := &fakeRecoveryPlugin{
		fakePlugin: &fakePlugin{id: "alpha", order: 1},
		rebuildCh:  make(chan struct{}, 1),
	}
	rt, err := NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir, BackupsDir: filepath.Join(dir, "backups")}, nil, vault, nil, func(topic string, _ any) {
		mu.Lock()
		defer mu.Unlock()
		if topic == "ai.progress" {
			progressTopics++
		}
		if topic == "ai.usageUpdated" {
			usageUpdated++
		}
	}, plug)
	if err != nil {
		t.Fatalf("NewRuntimeWithHome: %v", err)
	}
	defer rt.Close()

	rt.bgMu.Lock()
	rt.bgStarted = true
	rt.bgMu.Unlock()

	if _, err := rt.ImportLocal(context.Background(), "alpha", ""); err != nil {
		t.Fatalf("ImportLocal: %v", err)
	}
	rt.ScheduleSilentUsageRecovery("alpha", 20*time.Millisecond)

	select {
	case <-plug.rebuildCh:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for silent background usage recovery")
	}

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if rt.Usage.IsPlatformBootstrapped("alpha") {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !rt.Usage.IsPlatformBootstrapped("alpha") {
		t.Fatalf("expected alpha platform to be marked bootstrapped")
	}
	mu.Lock()
	gotProgress, gotUsage := progressTopics, usageUpdated
	mu.Unlock()
	if gotProgress != 0 {
		t.Fatalf("expected 0 ai.progress broadcasts during silent recovery, got %d", gotProgress)
	}
	if gotUsage == 0 {
		t.Fatalf("expected ai.usageUpdated broadcast after silent recovery")
	}
}

func TestRefreshAccountErrorPreservesRotationAndPriorQuota(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatalf("OpenSecretVault: %v", err)
	}
	pA := &fakePlugin{id: "alpha", order: 1}
	rt, err := NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir, BackupsDir: filepath.Join(dir, "backups")}, nil, vault, nil, nil, pA)
	if err != nil {
		t.Fatalf("NewRuntimeWithHome: %v", err)
	}
	defer rt.Close()

	ctx := context.Background()
	accs, err := rt.ImportLocal(ctx, "alpha", "")
	if err != nil || len(accs) != 1 {
		t.Fatalf("ImportLocal: %v", err)
	}
	if err := rt.RefreshAccount(ctx, "alpha", accs[0].ID, true); err != nil {
		t.Fatalf("initial RefreshAccount: %v", err)
	}

	reauth := true
	reauthReason := "token revoked"
	rotatedBlob := "rotated-secret-blob"
	pA.mu.Lock()
	pA.refreshHook = func(_ context.Context, _ spi.StoredAccount, _ bool) (spi.AccountMutation, error) {
		return spi.AccountMutation{
			CredentialsSealed: &rotatedBlob,
			RequiresReauth:    &reauth,
			ReauthReason:      &reauthReason,
			Quota:             json.RawMessage(`{"pct":0}`), // 失败返回不得覆盖旧配额
		}, errors.New("upstream 401")
	}
	pA.mu.Unlock()

	if err := rt.RefreshAccount(ctx, "alpha", accs[0].ID, true); err == nil {
		t.Fatalf("expected refresh error")
	}
	got, ok, err := rt.Repo.GetAccount(ctx, "alpha", accs[0].ID)
	if err != nil || !ok {
		t.Fatalf("GetAccount: ok=%v err=%v", ok, err)
	}
	if got.CredentialsSealed != "rotated-secret-blob" {
		t.Fatalf("expected rotated CredentialsSealed to be persisted on error, got %q", got.CredentialsSealed)
	}
	if !got.RequiresReauth || got.ReauthReason != reauthReason {
		t.Fatalf("expected RequiresReauth=%v reason=%q, got %v/%q", true, reauthReason, got.RequiresReauth, got.ReauthReason)
	}
	if string(got.Quota) != `{"pct":90}` {
		t.Fatalf("expected prior quota preserved on refresh error, got %s", string(got.Quota))
	}
	if got.QuotaError == "" {
		t.Fatalf("expected QuotaError to be recorded")
	}
}

func TestSwitchAccountPersistsAfterRequestCancellation(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatal(err)
	}
	parent := context.Background()
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	clientFile := filepath.Join(dir, "client-account.txt")
	plug := &fakePlugin{id: "alpha", switchHook: func(_ context.Context, a spi.StoredAccount, _ spi.SwitchOptions) (spi.SwitchResult, error) {
		if err := os.WriteFile(clientFile, []byte(a.ID), 0o600); err != nil {
			return spi.SwitchResult{}, err
		}
		cancel()
		return spi.SwitchResult{AccountID: a.ID, Restarted: true}, nil
	}}
	rt, err := NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, plug)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	if _, _, err = rt.Repo.UpsertAccount(parent, spi.UpsertAccountCmd{Platform: "alpha", Identity: "old", SetActive: true}); err != nil {
		t.Fatal(err)
	}
	target, _, err := rt.Repo.UpsertAccount(parent, spi.UpsertAccountCmd{Platform: "alpha", Identity: "new"})
	if err != nil {
		t.Fatal(err)
	}
	res, err := rt.SwitchAccount(ctx, "alpha", target.ID, spi.SwitchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	written, err := os.ReadFile(clientFile)
	if err != nil || string(written) != res.AccountID || rt.Repo.GetActiveAccountID(parent, "alpha") != res.AccountID {
		t.Fatalf("client and local active account should agree after a successful switch, file=%q result=%+v err=%v", written, res, err)
	}
	account, ok, err := rt.Repo.GetAccount(parent, "alpha", target.ID)
	if err != nil || !ok || account.LastSwitchedAt == 0 {
		t.Fatalf("missing switch timestamp, account=%+v err=%v", account, err)
	}
}

func TestSwitchAccountPropagatesAccountProxyContext(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatalf("OpenSecretVault: %v", err)
	}
	var gotSpec spi.ResolvedProxySpec
	var gotHasProxy bool
	pA := &fakePlugin{
		id:    "alpha",
		order: 1,
		switchHook: func(ctx context.Context, acc spi.StoredAccount, _ spi.SwitchOptions) (spi.SwitchResult, error) {
			gotSpec, gotHasProxy = aiproxy.ResolvedProxyFromContext(ctx)
			return spi.SwitchResult{Platform: "alpha", AccountID: acc.ID, Restarted: true}, nil
		},
	}
	rt, err := NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir, BackupsDir: filepath.Join(dir, "backups")}, nil, vault, nil, nil, pA)
	if err != nil {
		t.Fatalf("NewRuntimeWithHome: %v", err)
	}
	defer rt.Close()

	ctx := context.Background()
	accs, err := rt.ImportLocal(ctx, "alpha", "")
	if err != nil || len(accs) != 1 {
		t.Fatalf("ImportLocal: %v", err)
	}
	if err := rt.Proxy.SetAccountBinding(ctx, "alpha", accs[0].ID, spi.ProxyBindingConfig{Mode: spi.ProxyModeDirect}); err != nil {
		t.Fatalf("SetAccountBinding: %v", err)
	}
	if _, err := rt.SwitchAccount(ctx, "alpha", accs[0].ID, spi.SwitchOptions{}); err != nil {
		t.Fatalf("SwitchAccount: %v", err)
	}
	if !gotHasProxy || gotSpec.Mode != spi.ProxyModeDirect {
		t.Fatalf("expected SwitchAccount ctx to carry account proxy direct, got has=%v spec=%+v", gotHasProxy, gotSpec)
	}
}

func TestCommitImportRefreshesOnlyImportedAccounts(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
	if err != nil {
		t.Fatalf("OpenSecretVault: %v", err)
	}
	var (
		refreshedMu  sync.Mutex
		refreshedIDs []string
	)
	doneCh := make(chan string, 4)
	pA := &fakePlugin{
		id:    "alpha",
		order: 1,
		refreshHook: func(_ context.Context, acc spi.StoredAccount, _ bool) (spi.AccountMutation, error) {
			refreshedMu.Lock()
			refreshedIDs = append(refreshedIDs, acc.ID)
			refreshedMu.Unlock()
			doneCh <- acc.ID
			return spi.AccountMutation{Quota: json.RawMessage(`{"pct":88}`), TouchedRefreshed: true}, nil
		},
	}
	rt, err := NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir, BackupsDir: filepath.Join(dir, "backups")}, nil, vault, nil, nil, pA)
	if err != nil {
		t.Fatalf("NewRuntimeWithHome: %v", err)
	}
	defer rt.Close()

	ctx := context.Background()
	old1, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{Platform: "alpha", Identity: "old1@alpha.test"})
	if err != nil {
		t.Fatalf("seed old1: %v", err)
	}
	old2, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{Platform: "alpha", Identity: "old2@alpha.test"})
	if err != nil {
		t.Fatalf("seed old2: %v", err)
	}

	bundleJSON := `{"schema":"motehalo.ai.bundle.v2","platform":"alpha","accounts":[{"id":"imp_only_1","platform":"alpha","identity":"imported@alpha.test"}]}`
	prev, err := rt.Transfer.PreviewImportBytes(ctx, "single.json", []byte(bundleJSON), "alpha", "")
	if err != nil {
		t.Fatalf("PreviewImportBytes: %v", err)
	}
	if _, err := rt.Transfer.CommitImport(ctx, spi.ImportCommitInput{
		PreviewID:    prev.PreviewID,
		Platforms:    []string{"alpha"},
		ImportGroups: false,
		RefreshAfter: true,
	}); err != nil {
		t.Fatalf("CommitImport: %v", err)
	}

	select {
	case id := <-doneCh:
		if id != "imp_only_1" {
			t.Fatalf("expected only imp_only_1 to be refreshed, got %s", id)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for imported account refresh")
	}

	// Ensure neither of the two pre-existing accounts gets refreshed.
	select {
	case extra := <-doneCh:
		t.Fatalf("unexpected refresh of non-imported account %s (old1=%s old2=%s)", extra, old1.ID, old2.ID)
	case <-time.After(250 * time.Millisecond):
	}
	refreshedMu.Lock()
	defer refreshedMu.Unlock()
	if len(refreshedIDs) != 1 || refreshedIDs[0] != "imp_only_1" {
		t.Fatalf("expected exactly [imp_only_1] refreshed, got %v", refreshedIDs)
	}
}

func TestUpdatePlatformQuotaStrategyCurrencyBroadcastsAndIsolates(t *testing.T) {
	dir := t.TempDir()
	vault, err := persistence.OpenSecretVault(dir)
	if err != nil {
		t.Fatalf("OpenSecretVault: %v", err)
	}
	var mu sync.Mutex
	var usageBroadcasts []string
	onBroadcast := func(topic string, payload any) {
		if topic != "ai.usageUpdated" {
			return
		}
		if m, ok := payload.(map[string]any); ok {
			if p, ok := m["platform"].(string); ok {
				mu.Lock()
				usageBroadcasts = append(usageBroadcasts, p)
				mu.Unlock()
			}
		}
	}
	pAlpha := &fakePlugin{id: "alpha", order: 1}
	pBeta := &fakePlugin{id: "beta", order: 2}
	rt, err := NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir, BackupsDir: filepath.Join(dir, "backups")}, nil, vault, nil, onBroadcast, pAlpha, pBeta)
	if err != nil {
		t.Fatalf("NewRuntimeWithHome: %v", err)
	}
	defer rt.Close()

	ctx := context.Background()
	gs, err := rt.handleUpdatePlatformQuotaStrategy(ctx, updateQuotaStrategyReq{
		Platform:        "alpha",
		DisplayCurrency: "CNY",
	})
	if err != nil {
		t.Fatalf("handleUpdatePlatformQuotaStrategy currency failed: %v", err)
	}
	if gs.PlatformStrategies["alpha"].DisplayCurrency != "CNY" {
		t.Fatalf("expected alpha displayCurrency CNY, got %+v", gs.PlatformStrategies["alpha"])
	}
	if gs.PlatformStrategies["beta"].DisplayCurrency != "" {
		t.Fatalf("expected beta displayCurrency unaffected, got %+v", gs.PlatformStrategies["beta"])
	}

	// 保存刷新策略 Entry 且未显式传 DisplayCurrency 时，必须保留既有币种覆写
	gs2, err := rt.handleUpdatePlatformQuotaStrategy(ctx, updateQuotaStrategyReq{
		Platform: "alpha",
		Entry: &spi.PlatformQuotaStrategyEntry{
			Strategy:    spi.QuotaRefreshStrategySettings{Mode: "manual_only"},
			PricingMode: "promo",
		},
	})
	if err != nil {
		t.Fatalf("handleUpdatePlatformQuotaStrategy entry failed: %v", err)
	}
	if gs2.PlatformStrategies["alpha"].DisplayCurrency != "CNY" || gs2.PlatformStrategies["alpha"].PricingMode != "promo" {
		t.Fatalf("expected alpha DisplayCurrency preserved as CNY with promo pricing, got %+v", gs2.PlatformStrategies["alpha"])
	}

	mu.Lock()
	gotBroadcasts := append([]string(nil), usageBroadcasts...)
	mu.Unlock()
	if len(gotBroadcasts) < 2 || gotBroadcasts[0] != "alpha" {
		t.Fatalf("expected ai.usageUpdated broadcast for alpha on currency switch, got %v", gotBroadcasts)
	}
}
