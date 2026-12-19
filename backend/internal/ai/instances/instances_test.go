package instances

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"motehalo/backend/internal/ai/fingerprint"
	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/proxy"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/store"
	"motehalo/backend/internal/core/foundation"
)

type stubInstPlugin struct{}

func (stubInstPlugin) Descriptor() spi.PlatformDescriptor {
	return spi.PlatformDescriptor{ID: "alpha", DisplayName: "Alpha", SupportsMulti: true}
}
func (stubInstPlugin) Init(_ spi.RuntimeServices) {}
func (stubInstPlugin) ProjectAccount(acc spi.StoredAccount, _ int64) spi.AccountProjection {
	return spi.AccountProjection{ID: acc.ID, Platform: "alpha", Title: acc.Identity}
}
func (stubInstPlugin) ProjectSummary(_ []spi.StoredAccount, _ string, _ int64) spi.PlatformSummary {
	return spi.PlatformSummary{Platform: "alpha"}
}
func (stubInstPlugin) RefreshAccount(_ context.Context, _ spi.StoredAccount, _ bool) (spi.AccountMutation, error) {
	return spi.AccountMutation{}, nil
}
func (stubInstPlugin) SwitchAccount(_ context.Context, _ spi.StoredAccount, _ spi.SwitchOptions) (spi.SwitchResult, error) {
	return spi.SwitchResult{}, nil
}
func (stubInstPlugin) ImportLocal(_ context.Context, _ string) ([]spi.UpsertAccountCmd, error) {
	return nil, nil
}
func (stubInstPlugin) ReconcileClient(_ context.Context, _ []spi.StoredAccount, _ string) (spi.ClientStatus, string) {
	return spi.ClientStatus{}, ""
}
func (stubInstPlugin) ResolveExecutable(_ map[string]string) spi.ExecutableTarget {
	return spi.ExecutableTarget{InstallKind: "exe", ExePath: `C:\Alpha\alpha.exe`}
}
func (stubInstPlugin) StopClient(_ context.Context, _ string) error   { return nil }
func (stubInstPlugin) LaunchClient(_ context.Context, _ string) error { return nil }
func (stubInstPlugin) HostDataRoots() []string                        { return nil }
func (stubInstPlugin) HostExtensionsDirs() []string                   { return nil }
func (stubInstPlugin) PreflightInstance(_ context.Context, _ spi.ManagedInstance, _ *spi.StoredAccount) []spi.InstancePreflightCheck {
	return nil
}
func (stubInstPlugin) PrepareInstanceLaunch(_ context.Context, _ spi.InstanceLaunchPrepReq) (spi.InstanceLaunchSpec, error) {
	return spi.InstanceLaunchSpec{}, nil
}
func (stubInstPlugin) ReconcileInstanceWriteback(_ context.Context, _ string, _ spi.StoredAccount) bool {
	return false
}
func (stubInstPlugin) IsInstanceLocalStateReady(_ string) bool { return false }
func (stubInstPlugin) ProcessImageNames(_ string) []string     { return []string{"Alpha.exe"} }

type stubRunningLauncher struct{ hostenv.NoopClientLauncher }

func (stubRunningLauncher) IsAnyImageRunning(images []string) bool { return len(images) > 0 }

type stubResolver struct{ p spi.PlatformPlugin }

func (r stubResolver) Plugin(id string) (spi.PlatformPlugin, bool) {
	if id == r.p.Descriptor().ID {
		return r.p, true
	}
	return nil, false
}
func (r stubResolver) NotifyChanged(_ string) {}

func TestInstancesPreflightWarningsAndResetProfileKeybindings(t *testing.T) {
	dir := t.TempDir()
	repo, err := store.NewRepository(nil, nil)
	if err != nil {
		t.Fatalf("new repo: %v", err)
	}
	defer repo.Close()
	env := &hostenv.Env{
		AppPaths:     foundation.AppPaths{DataDir: dir},
		Home:         dir,
		Isolated:     true,
		ProcLauncher: stubRunningLauncher{},
	}
	px := proxy.NewService(repo, env, nil, nil)
	fp := fingerprint.NewService(repo, nil)
	svc := NewService(repo, env, px, fp, stubResolver{p: stubInstPlugin{}})
	ctx := context.Background()

	acc, _, _ := repo.UpsertAccount(ctx, spi.UpsertAccountCmd{
		Platform: "alpha", Identity: "a@alpha.dev", SetActive: true,
	})
	inst, err := svc.Upsert(ctx, spi.ManagedInstanceInput{
		Platform:      "alpha",
		Name:          "Alpha 1",
		BindAccountID: acc.ID,
		Proxy:         &spi.ProxyBindingConfig{Mode: spi.ProxyModeProfile, ProfileID: "deleted-proxy-id", FailClosed: true},
	})
	if err != nil {
		t.Fatalf("upsert instance: %v", err)
	}
	inst.LastExitIP = "1.2.3.4"
	_ = repo.SaveInstance(ctx, inst)

	// 1. Preflight blocks when referenced proxy profile was deleted, and warns about host active account overlap.
	pf := svc.RunPreflight(ctx, inst, false)
	if pf.CanStart {
		t.Fatalf("expected preflight blocked for missing proxy profile: %+v", pf)
	}
	hasProxyBlock, hasHostWarn := false, false
	for _, c := range pf.Checks {
		if c.Key == "proxy" && c.Status == "block" {
			hasProxyBlock = true
		}
		if c.Key == "concurrency" && c.Status == "warn" {
			hasHostWarn = true
		}
	}
	if !hasProxyBlock || !hasHostWarn {
		t.Fatalf("expected proxy block and concurrency host warning, got %+v", pf.Checks)
	}

	// 2. ResetProfile preserves User/keybindings.json and clears LastExitIP in DB.
	userDir := filepath.Join(inst.ProfileDir, "User")
	_ = os.MkdirAll(userDir, 0o700)
	kbPath := filepath.Join(userDir, "keybindings.json")
	_ = os.WriteFile(kbPath, []byte(`[{"key":"ctrl+k"}]`), 0o600)
	_ = os.WriteFile(filepath.Join(inst.ProfileDir, "stale.tmp"), []byte("remove-me"), 0o600)

	if err := svc.ResetProfile(ctx, inst.ID, true); err != nil {
		t.Fatalf("ResetProfile: %v", err)
	}
	gotKB, err := os.ReadFile(kbPath)
	if err != nil || !strings.Contains(string(gotKB), "ctrl+k") {
		t.Fatalf("expected keybindings.json preserved, got err=%v content=%q", err, string(gotKB))
	}
	if _, err := os.Stat(filepath.Join(inst.ProfileDir, "stale.tmp")); !os.IsNotExist(err) {
		t.Fatalf("expected stale.tmp removed by ResetProfile")
	}
	after, found, _ := repo.GetInstance(ctx, inst.ID)
	if !found || after.LastExitIP != "" {
		t.Fatalf("expected ResetProfile to clear LastExitIP in DB, got %+v", after)
	}
}

type multiPIDLauncher struct {
	hostenv.NoopClientLauncher
	alivePIDs map[uint32]bool
	stopped   []uint32
	stubborn  map[uint32]bool
}

func (m *multiPIDLauncher) FindPIDsByImageAndCmdline(_ []string, _ string) []uint32 {
	var out []uint32
	for pid, ok := range m.alivePIDs {
		if ok {
			out = append(out, pid)
		}
	}
	return out
}

func (m *multiPIDLauncher) IsPIDRunning(pid uint32) bool {
	return m.alivePIDs[pid]
}

func (m *multiPIDLauncher) StopPIDs(_ context.Context, pids []uint32, _ bool, _ time.Duration) error {
	for _, pid := range pids {
		m.stopped = append(m.stopped, pid)
		if !m.stubborn[pid] {
			delete(m.alivePIDs, pid)
		}
	}
	if len(m.stubborn) > 0 {
		for _, pid := range pids {
			if m.stubborn[pid] {
				return errors.New("access denied")
			}
		}
	}
	return nil
}

func TestStopTerminatesAllMatchingPIDsAndReportsResidualProcess(t *testing.T) {
	dir := t.TempDir()
	repo, err := store.NewRepository(nil, nil)
	if err != nil {
		t.Fatalf("new repo: %v", err)
	}
	defer repo.Close()

	launcher := &multiPIDLauncher{
		alivePIDs: map[uint32]bool{1001: true, 1002: true},
		stubborn:  map[uint32]bool{},
	}
	env := &hostenv.Env{
		AppPaths:     foundation.AppPaths{DataDir: dir},
		Home:         dir,
		Isolated:     true,
		ProcLauncher: launcher,
	}
	px := proxy.NewService(repo, env, nil, nil)
	fp := fingerprint.NewService(repo, nil)
	svc := NewService(repo, env, px, fp, stubResolver{p: stubInstPlugin{}})
	ctx := context.Background()

	inst, err := svc.Upsert(ctx, spi.ManagedInstanceInput{
		Platform: "alpha",
		Name:     "Alpha Multi",
	})
	if err != nil {
		t.Fatalf("upsert instance: %v", err)
	}
	inst.LastPID = 1003
	launcher.alivePIDs[1003] = true
	_ = repo.SaveInstance(ctx, inst)

	if err = svc.Stop(ctx, inst.ID, false); err != nil {
		t.Fatalf("expected Stop to terminate all PIDs cleanly, got err=%v", err)
	}
	if len(launcher.alivePIDs) != 0 {
		t.Fatalf("expected all matching PIDs terminated, remaining=%v", launcher.alivePIDs)
	}
	view := svc.AnnotateForView(ctx, inst)
	if view.Running {
		t.Fatalf("expected instance view Running=false after Stop")
	}

	// Simulate an elevated/stubborn process that refuses to exit: Stop must return an error and keep Running=true.
	launcher.alivePIDs = map[uint32]bool{2001: true}
	launcher.stubborn = map[uint32]bool{2001: true}
	if err = svc.Stop(ctx, inst.ID, false); err == nil {
		t.Fatalf("expected Stop to return error when process remains alive")
	}
	got, _, _ := repo.GetInstance(ctx, inst.ID)
	if !got.Running || got.LastPID != 2001 {
		t.Fatalf("expected persisted instance state Running=true LastPID=2001 on failure, got %+v", got)
	}
}
