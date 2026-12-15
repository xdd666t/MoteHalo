package runtime

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"mote/backend/internal/ai/spi"
	"mote/backend/internal/core/foundation"
	"mote/backend/internal/core/persistence"
	"mote/backend/internal/core/process"
)

func TestSwitchChildProcess(t *testing.T) {
	dir := os.Getenv("MOTE_TEST_CLIENT_DIR")
	if dir == "" {
		t.Skip("subprocess only")
	}
	mode := os.Getenv("MOTE_TEST_CLIENT_MODE")
	write := func(file, value string) {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if mode != "timeout" {
		write("ready", "running")
	}
	if mode == "bounce" {
		time.Sleep(400 * time.Millisecond)
		write("account", "old")
	}
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); {
		if _, err := os.Stat(filepath.Join(dir, "stop")); err == nil {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("test client did not receive shutdown")
}

type controlledClient struct {
	*fakePlugin
	dir string
}

func (p *controlledClient) ReconcileClient(context.Context, []spi.StoredAccount, string) (spi.ClientStatus, string) {
	b, err := os.ReadFile(filepath.Join(p.dir, "account"))
	_, ready := os.Stat(filepath.Join(p.dir, "ready"))
	return spi.ClientStatus{DiskMatched: err == nil, ActiveAccountID: string(b), Running: ready == nil}, string(b)
}

func TestIsolatedSwitchClient(t *testing.T) {
	for _, mode := range []string{"stable", "bounce", "timeout", "idle", "launch_error"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			write := func(name, value string) {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0600); err != nil {
					t.Fatal(err)
				}
			}
			write("account", "old")
			if mode != "idle" {
				write("ready", "running")
			}
			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			child := make(chan error, 1)
			started := false
			p := &controlledClient{fakePlugin: &fakePlugin{id: "alpha"}, dir: dir}
			p.switchHook = func(_ context.Context, a spi.StoredAccount, opts spi.SwitchOptions) (spi.SwitchResult, error) {
				if opts.ShouldRestartClient() != (mode != "idle") {
					t.Fatal("wrong idle decision")
				}
				if opts.ShouldRestartClient() {
					if err := os.Remove(filepath.Join(dir, "ready")); err != nil {
						t.Fatal(err)
					}
				}
				write("account", a.ID)
				started = opts.ShouldRestartClient() && mode != "launch_error"
				if started {
					go func() {
						subctx, cancel := context.WithTimeout(ctx, 20*time.Second)
						defer cancel()
						_, _, err := process.RunCaptureWithEnv(subctx, exe, []string{"-test.run=^TestSwitchChildProcess$"}, []string{"MOTE_TEST_CLIENT_DIR=" + dir, "MOTE_TEST_CLIENT_MODE=" + mode}, nil, 4096)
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
			for _, id := range []string{"old", "new"} {
				if _, _, err := rt.Repo.UpsertAccount(ctx, spi.UpsertAccountCmd{Platform: "alpha", ID: id, Identity: id, SetActive: id == "old"}); err != nil {
					t.Fatal(err)
				}
			}
			res, err := rt.SwitchAccount(ctx, "alpha", "new", spi.SwitchOptions{})
			if started {
				write("stop", "")
				if e := <-child; e != nil {
					t.Fatal(e)
				}
			}
			ok := mode == "stable" || mode == "idle"
			if (err == nil) != ok || res.ClientReady != (mode == "stable") || ok && !res.CredentialsVerified || mode == "bounce" && res.CredentialsVerified {
				t.Fatalf("result=%+v err=%v", res, err)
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
