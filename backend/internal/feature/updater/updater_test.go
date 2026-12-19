package updater

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/persistence"
)

type mockDesktopProvider struct {
	enabled      bool
	checkFn      func(ctx context.Context) (*contract.DesktopReleaseInfo, error)
	relaunchCnt  atomic.Int32
	cleanupCnt   atomic.Int32
	relaunchDone chan struct{}
}

func (m *mockDesktopProvider) Enabled() bool { return m.enabled }
func (m *mockDesktopProvider) Check(ctx context.Context) (*contract.DesktopReleaseInfo, error) {
	if m.checkFn != nil {
		return m.checkFn(ctx)
	}
	return nil, nil
}
func (m *mockDesktopProvider) Relaunch() {
	m.relaunchCnt.Add(1)
	if m.relaunchDone != nil {
		select {
		case m.relaunchDone <- struct{}{}:
		default:
		}
	}
}
func (m *mockDesktopProvider) CleanupLeftovers() {
	m.cleanupCnt.Add(1)
}

func openTestStore(t *testing.T) *persistence.Store {
	t.Helper()
	st, err := persistence.OpenStore(filepath.Join(t.TempDir(), "updater-test.db"))
	if err != nil {
		t.Fatalf("open test store failed: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestUpdaterDisabledModeBehavior(t *testing.T) {
	rt := NewRuntime("0.1.0", nil, nil, nil)
	rt.SetDesktopUpdateProvider(&mockDesktopProvider{enabled: false})

	autoSt, err := rt.CheckAndPrepareUpdate(context.Background(), false)
	if err != nil {
		t.Fatalf("auto check failed: %v", err)
	}
	if autoSt.Phase != "Idle" || autoSt.UpdateEnabled {
		t.Fatalf("expected silent Idle in dev mode, got %+v", autoSt)
	}

	manualSt, err := rt.CheckAndPrepareUpdate(context.Background(), true)
	if err != nil {
		t.Fatalf("manual check failed: %v", err)
	}
	if manualSt.Phase != "Unsupported" || manualSt.UpdateEnabled {
		t.Fatalf("expected Unsupported on manual check in dev mode, got %+v", manualSt)
	}
}

func TestUpdaterCheckDownloadReadyReuseAndRelaunch(t *testing.T) {
	var installCalls atomic.Int32
	var mu sync.Mutex
	var phases []string

	rt := NewRuntime("0.1.0", openTestStore(t), nil, func(topic string, payload any) {
		if topic != "updater.status" {
			return
		}
		if st, ok := payload.(Status); ok {
			mu.Lock()
			phases = append(phases, st.Phase)
			mu.Unlock()
		}
	})
	rt.relaunchDelay = 5 * time.Millisecond

	provider := &mockDesktopProvider{
		enabled:      true,
		relaunchDone: make(chan struct{}, 1),
		checkFn: func(ctx context.Context) (*contract.DesktopReleaseInfo, error) {
			return &contract.DesktopReleaseInfo{
				Version:     "0.1.1",
				Notes:       "- 优化更新体验",
				ForceUpdate: false,
				Install: func(ctx context.Context, onProgress func(downloaded, total int64)) error {
					installCalls.Add(1)
					onProgress(50, 100)
					onProgress(100, 100)
					return nil
				},
			}, nil
		},
	}
	rt.SetDesktopUpdateProvider(provider)

	st, err := rt.CheckAndPrepareUpdate(context.Background(), false)
	if err != nil {
		t.Fatalf("check failed: %v", err)
	}
	if !st.HasUpdate || !st.ReadyToInstall || st.Phase != "Ready" || st.LatestVersion != "0.1.1" || st.ProgressPercent != 100 {
		t.Fatalf("unexpected ready status: %+v", st)
	}
	if installCalls.Load() != 1 {
		t.Fatalf("expected 1 install call, got %d", installCalls.Load())
	}

	// 同版本再次检查应直接复用已就绪态，不重复下载
	st2, err := rt.CheckAndPrepareUpdate(context.Background(), false)
	if err != nil {
		t.Fatalf("second check failed: %v", err)
	}
	if !st2.ReadyToInstall || st2.Phase != "Ready" || installCalls.Load() != 1 {
		t.Fatalf("expected ready reuse without re-download, got %+v, calls=%d", st2, installCalls.Load())
	}

	instSt := rt.InstallAndRestart()
	if instSt.Phase != "Installing" {
		t.Fatalf("expected Installing phase, got %+v", instSt)
	}
	select {
	case <-provider.relaunchDone:
	case <-time.After(2 * time.Second):
		t.Fatal("expected provider.Relaunch to be called")
	}
	if provider.relaunchCnt.Load() != 1 {
		t.Fatalf("expected 1 relaunch, got %d", provider.relaunchCnt.Load())
	}
}

func TestUpdaterSkipVersionAndForceUpdateGuard(t *testing.T) {
	store := openTestStore(t)
	rt := NewRuntime("0.1.0", store, nil, nil)
	var installCalls atomic.Int32
	force := false
	rt.SetDesktopUpdateProvider(&mockDesktopProvider{
		enabled: true,
		checkFn: func(ctx context.Context) (*contract.DesktopReleaseInfo, error) {
			return &contract.DesktopReleaseInfo{
				Version:     "0.1.2",
				Notes:       "- 测试版本",
				ForceUpdate: force,
				Install: func(ctx context.Context, onProgress func(downloaded, total int64)) error {
					installCalls.Add(1)
					return nil
				},
			}, nil
		},
	})

	skipped := rt.SkipVersion(context.Background(), "v0.1.2")
	if skipped.SkippedVersion != "0.1.2" {
		t.Fatalf("expected skipped 0.1.2, got %+v", skipped)
	}
	if got := store.ReadTrace(skippedVersionTraceKey); got != "0.1.2" {
		t.Fatalf("expected trace persisted 0.1.2, got %q", got)
	}

	// 自动检查应忽略已跳过版本
	stAuto, err := rt.CheckAndPrepareUpdate(context.Background(), false)
	if err != nil {
		t.Fatalf("auto check failed: %v", err)
	}
	if stAuto.HasUpdate || installCalls.Load() != 0 {
		t.Fatalf("expected skipped version ignored on auto-check, got %+v calls=%d", stAuto, installCalls.Load())
	}

	// 开启强制更新后：自动检查必须触发且不可跳过
	force = true
	stForce, err := rt.CheckAndPrepareUpdate(context.Background(), false)
	if err != nil {
		t.Fatalf("force check failed: %v", err)
	}
	if !stForce.HasUpdate || !stForce.ForceUpdate || !stForce.ReadyToInstall || installCalls.Load() != 1 {
		t.Fatalf("expected force update to bypass skip, got %+v", stForce)
	}
	afterSkipAttempt := rt.SkipVersion(context.Background(), "0.1.2")
	if !afterSkipAttempt.HasUpdate || !afterSkipAttempt.ForceUpdate {
		t.Fatalf("force update must not be skippable, got %+v", afterSkipAttempt)
	}
}

func TestUpdaterManualCheckErrorAndSilentAutoError(t *testing.T) {
	rt := NewRuntime("0.1.0", nil, nil, nil)
	rt.SetDesktopUpdateProvider(&mockDesktopProvider{
		enabled: true,
		checkFn: func(ctx context.Context) (*contract.DesktopReleaseInfo, error) {
			return nil, errors.New("network unreachable")
		},
	})

	autoSt, err := rt.CheckAndPrepareUpdate(context.Background(), false)
	if err != nil || autoSt.Phase != "Idle" {
		t.Fatalf("auto check error should stay silent Idle, got st=%+v err=%v", autoSt, err)
	}

	manualSt, err := rt.CheckAndPrepareUpdate(context.Background(), true)
	if err == nil || manualSt.Phase != "Failed" {
		t.Fatalf("manual check error should surface Failed, got st=%+v err=%v", manualSt, err)
	}
}

func TestCompareSemver(t *testing.T) {
	cases := [][3]any{
		{"0.1.0", "0.1.1", -1},
		{"v0.1.2", "0.1.2", 0},
		{"0.2.0", "0.1.99", 1},
		{"1.0.0-beta.2", "1.0.0-beta.10", -1},
		{"1.0.0-beta.1", "1.0.0", -1},
	}
	for _, tc := range cases {
		got := CompareSemver(tc[0].(string), tc[1].(string))
		if got != tc[2].(int) {
			t.Fatalf("CompareSemver(%v, %v) = %d, want %d", tc[0], tc[1], got, tc[2])
		}
	}
}

type mockRelaunchErrProvider struct {
	mockDesktopProvider
	relaunchErr error
}

func (m *mockRelaunchErrProvider) RelaunchWithError() error {
	m.relaunchCnt.Add(1)
	if m.relaunchDone != nil {
		select {
		case m.relaunchDone <- struct{}{}:
		default:
		}
	}
	return m.relaunchErr
}

func TestUpdaterRelaunchWithErrorReportsFailure(t *testing.T) {
	rt := NewRuntime("0.2.31", nil, nil, nil)
	rt.relaunchDelay = 5 * time.Millisecond

	provider := &mockRelaunchErrProvider{
		mockDesktopProvider: mockDesktopProvider{
			enabled:      true,
			relaunchDone: make(chan struct{}, 1),
			checkFn: func(ctx context.Context) (*contract.DesktopReleaseInfo, error) {
				return &contract.DesktopReleaseInfo{
					Version: "0.2.38",
					Install: func(ctx context.Context, onProgress func(downloaded, total int64)) error {
						return nil
					},
				}, nil
			},
		},
		relaunchErr: errors.New("已取消管理员授权"),
	}
	rt.SetDesktopUpdateProvider(provider)

	st, err := rt.CheckAndPrepareUpdate(context.Background(), true)
	if err != nil || !st.ReadyToInstall {
		t.Fatalf("expected ready status, got st=%+v err=%v", st, err)
	}

	rt.InstallAndRestart()
	select {
	case <-provider.relaunchDone:
	case <-time.After(2 * time.Second):
		t.Fatal("expected RelaunchWithError to be invoked")
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		snap := rt.StatusSnapshot()
		if snap.Phase == "Failed" {
			if snap.ReadyToInstall {
				t.Fatalf("expected ReadyToInstall=false after relaunch failure, got %+v", snap)
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("expected Failed status after RelaunchWithError, got %+v", rt.StatusSnapshot())
}

func TestUpdaterMacOSPreservesStagedUpdateOnRelaunchAndShutdown(t *testing.T) {
	rt := NewRuntime("0.1.88", nil, nil, nil)
	rt.goos = "darwin"
	rt.relaunchDelay = 5 * time.Millisecond

	provider := &mockDesktopProvider{
		enabled:      true,
		relaunchDone: make(chan struct{}, 1),
		checkFn: func(ctx context.Context) (*contract.DesktopReleaseInfo, error) {
			return &contract.DesktopReleaseInfo{
				Version: "0.1.90",
				Install: func(ctx context.Context, onProgress func(downloaded, total int64)) error {
					return nil
				},
			}, nil
		},
	}
	rt.SetDesktopUpdateProvider(provider)

	st, err := rt.CheckAndPrepareUpdate(context.Background(), false)
	if err != nil || !st.ReadyToInstall {
		t.Fatalf("expected ready update, got st=%+v err=%v", st, err)
	}
	if provider.cleanupCnt.Load() != 0 {
		t.Fatalf("expected 0 cleanups after darwin stage, got %d", provider.cleanupCnt.Load())
	}

	rt.InstallAndRestart()
	select {
	case <-provider.relaunchDone:
	case <-time.After(2 * time.Second):
		t.Fatal("expected provider.Relaunch to be called")
	}
	// 等待 finishInstallAndRelaunch goroutine 完全退出（确保原本的 defer CleanupLeftovers 路径也被覆测）
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if rt.checkMu.TryLock() {
			rt.checkMu.Unlock()
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if provider.cleanupCnt.Load() != 0 {
		t.Fatalf("expected 0 cleanups during darwin InstallAndRestart, got %d", provider.cleanupCnt.Load())
	}

	if err := rt.Shutdown(context.Background()); err != nil {
		t.Fatalf("shutdown failed: %v", err)
	}
	if provider.cleanupCnt.Load() != 0 {
		t.Fatalf("expected 0 cleanups during darwin Shutdown with staged update, got %d", provider.cleanupCnt.Load())
	}
}
