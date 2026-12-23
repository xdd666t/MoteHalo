package runtime

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"motehalo/backend/internal/ai/automation/safety"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/persistence"
	"motehalo/backend/internal/core/process"
)

func TestSwitchChildProcess(t *testing.T) {
	dir := os.Getenv("MOTEHALO_TEST_CLIENT_DIR")
	if dir == "" {
		t.Skip("subprocess only")
	}
	mode := os.Getenv("MOTEHALO_TEST_CLIENT_MODE")
	write := func(file, value string) {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if mode != "timeout" {
		write("ready", "running")
	}
	if mode == "bounce" {
		// Wait deterministically until parent has observed "ready" before bouncing account back.
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
			if _, err := os.Stat(filepath.Join(dir, "bounce_now")); err == nil {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		write("account", "old")
	}
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); {
		if _, err := os.Stat(filepath.Join(dir, "stop")); err == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("test client did not receive shutdown")
}

type controlledClient struct {
	*fakePlugin
	dir        string
	bounceOnce bool
}

func (p *controlledClient) ReconcileClient(context.Context, []spi.StoredAccount, string) (spi.ClientStatus, string) {
	b, err := os.ReadFile(filepath.Join(p.dir, "account"))
	_, ready := os.Stat(filepath.Join(p.dir, "ready"))
	if p.bounceOnce && ready == nil && string(b) == "new" {
		p.bounceOnce = false
		_ = os.WriteFile(filepath.Join(p.dir, "bounce_now"), []byte("1"), 0o600)
	}
	return spi.ClientStatus{DiskMatched: err == nil, ActiveAccountID: string(b), Running: ready == nil}, string(b)
}

func TestIsolatedSwitchClient(t *testing.T) {
	for _, mode := range []string{"stable", "cold_start", "idle_write_only", "cli_target", "bounce", "timeout", "launch_error"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			write := func(name, value string) {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0600); err != nil {
					t.Fatal(err)
				}
			}
			write("account", "old")
			initiallyRunning := mode == "stable" || mode == "bounce" || mode == "timeout" || mode == "launch_error"
			if initiallyRunning {
				write("ready", "running")
			}
			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			child := make(chan error, 1)
			spawnedChild := false
			p := &controlledClient{fakePlugin: &fakePlugin{id: "alpha"}, dir: dir, bounceOnce: mode == "bounce"}
			p.switchHook = func(_ context.Context, a spi.StoredAccount, opts spi.SwitchOptions) (spi.SwitchResult, error) {
				wantRestart := mode != "idle_write_only"
				if opts.ShouldRestartClient() != wantRestart {
					t.Fatalf("mode=%s: expected ShouldRestartClient=%v, got %v", mode, wantRestart, opts.ShouldRestartClient())
				}
				if opts.ShouldRestartClient() && initiallyRunning {
					if err := os.Remove(filepath.Join(dir, "ready")); err != nil {
						t.Fatal(err)
					}
				}
				write("account", a.ID)
				started := opts.ShouldRestartClient() && mode != "launch_error"
				if started && mode != "cli_target" {
					spawnedChild = true
					go func() {
						subctx, cancel := context.WithTimeout(ctx, 20*time.Second)
						defer cancel()
						_, _, err := process.RunCaptureWithEnv(subctx, exe, []string{"-test.run=^TestSwitchChildProcess$"}, []string{"MOTEHALO_TEST_CLIENT_DIR=" + dir, "MOTEHALO_TEST_CLIENT_MODE=" + mode}, nil, 4096)
						child <- err
					}()
				}
				return spi.SwitchResult{Platform: "alpha", AccountID: a.ID, Restarted: started}, nil
			}
			vault, err := persistence.OpenSecretVault(filepath.Join(dir, "vault.key"))
			if err != nil {
				t.Fatal(err)
			}
			rt, err := NewRuntimeWithHome(dir, foundation.AppPaths{DataDir: dir}, nil, vault, nil, nil, p)
			if err != nil {
				t.Fatal(err)
			}
			defer rt.Close()
			if mode == "timeout" {
				rt.Automation.Safety.SetVerifyTimingsForTest(safety.VerifyTimings{
					Deadline:           300 * time.Millisecond,
					StableWindow:       60 * time.Millisecond,
					PollInterval:       10 * time.Millisecond,
					StablePollInterval: 15 * time.Millisecond,
				})
			} else if mode == "bounce" {
				rt.Automation.Safety.SetVerifyTimingsForTest(safety.VerifyTimings{
					Deadline:           3 * time.Second,
					StableWindow:       250 * time.Millisecond,
					PollInterval:       10 * time.Millisecond,
					StablePollInterval: 20 * time.Millisecond,
				})
			}
			for _, id := range []string{"old", "new"} {
				if _, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{Platform: "alpha", ID: id, Identity: id, SetActive: id == "old"}); err != nil {
					t.Fatal(err)
				}
			}
			switchOpts := spi.SwitchOptions{}
			if mode == "idle_write_only" {
				switchOpts.AutoIdleWriteOnly = true
			}
			if mode == "cli_target" {
				switchOpts.Target = "cli"
			}
			res, err := rt.SwitchAccount(ctx, "alpha", "new", switchOpts)
			if spawnedChild {
				write("stop", "")
				if e := <-child; e != nil {
					t.Fatal(e)
				}
			}
			ok := mode == "stable" || mode == "cold_start" || mode == "idle_write_only" || mode == "cli_target"
			wantReady := mode == "stable" || mode == "cold_start" || mode == "cli_target"
			if (err == nil) != ok || res.ClientReady != wantReady || ok && !res.CredentialsVerified || mode == "bounce" && res.CredentialsVerified {
				t.Fatalf("mode=%s result=%+v err=%v", mode, res, err)
			}
			if mode == "cold_start" && res.Message != "已核对目标凭据，客户端已重新启动" {
				t.Fatalf("expected cold_start launch message, got %q", res.Message)
			}
			if mode == "idle_write_only" && res.Message != "已核对目标凭据，未重启客户端" {
				t.Fatalf("expected idle_write_only message, got %q", res.Message)
			}
			rt.ReconcilePlatform(ctx, "alpha")
			if (rt.Repo.GetActiveAccountID(ctx, "alpha") == "new") != ok {
				t.Fatal("incorrect active account")
			}
			history, e := rt.Automation.Safety.ListHistory(ctx, "alpha")
			if e != nil || len(history) != 1 || history[0].Outcome == "" || history[0].ID != res.OperationID {
				t.Fatalf("history=%+v err=%v", history, e)
			}
		})
	}
}
