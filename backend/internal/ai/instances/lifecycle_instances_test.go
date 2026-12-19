package instances

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"motehalo/backend/internal/ai/fingerprint"
	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/proxy"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/ai/store"
	"motehalo/backend/internal/core/foundation"
	"motehalo/backend/internal/core/process"
)

type auditLauncher struct {
	*multiPIDLauncher
	calls   int
	matched bool
}

func (l *auditLauncher) FindPIDsByImageAndCmdline([]string, string) []uint32 {
	if l.matched {
		return []uint32{123, 124}
	}
	return nil
}
func (l *auditLauncher) LaunchDetachedWithOptions(process.LaunchDetachedOptions) (int, error) {
	l.calls++
	l.matched = true
	return 123, nil
}
func TestAuditInstance(t *testing.T) {
	for _, mode := range []string{"delete", "reuse", "restart", "cli", "parallel", "focus"} {
		t.Run(mode, func(t *testing.T) {
			ctx := context.Background()
			r, e := store.NewRepository(nil, nil)
			if e != nil {
				t.Fatal(e)
			}
			defer r.Close()
			l := &auditLauncher{&multiPIDLauncher{alivePIDs: map[uint32]bool{123: true}, stubborn: map[uint32]bool{123: true}}, 0, mode != "reuse" && mode != "cli" && mode != "parallel"}
			dir := t.TempDir()
			env := &hostenv.Env{AppPaths: foundation.AppPaths{DataDir: dir}, Home: dir, Isolated: true, ProcLauncher: l}
			s := NewService(r, env, proxy.NewService(r, env, nil, nil), fingerprint.NewService(r, nil), stubResolver{p: stubInstPlugin{}})
			i, e := s.Upsert(ctx, spi.ManagedInstanceInput{Platform: "alpha", Name: "audit"})
			if e != nil {
				t.Fatal(e)
			}

			if mode == "parallel" {
				results := make(chan error, 2)
				for range 2 {
					go func() { _, err := s.Start(ctx, i.ID); results <- err }()
				}
				first, second := <-results, <-results
				if (first == nil) == (second == nil) || l.calls != 1 {
					t.Fatalf("starts=%d errors=%v %v", l.calls, first, second)
				}
				if _, err := s.Upsert(ctx, spi.ManagedInstanceInput{ID: i.ID, Platform: i.Platform, Name: "edit", BindAccountID: "next"}); err == nil {
					t.Fatal("edited running instance")
				}
				l.matched = false
				if _, err := s.Upsert(ctx, spi.ManagedInstanceInput{ID: i.ID, Platform: i.Platform, Name: "edit", BindAccountID: "next"}); err == nil {
					t.Fatal("reused existing session")
				}
				if err := s.ResetProfile(ctx, i.ID, false); err != nil {
					t.Fatal(err)
				}
				if _, err := s.Upsert(ctx, spi.ManagedInstanceInput{ID: i.ID, Platform: i.Platform, Name: "edit", BindAccountID: "next"}); err != nil {
					t.Fatal(err)
				}
				return
			}
			if mode == "focus" {
				if ok, err := s.FocusWindow(ctx, i.ID); !ok || err != nil {
					t.Fatalf("focus fallback: %v", err)
				}
				return
			}
			if mode == "cli" {
				s = NewService(r, env, proxy.NewService(r, env, nil, nil), fingerprint.NewService(r, nil), stubResolver{p: auditCLI{}})
				i.LaunchMode = "cli"
				if e = r.SaveInstance(ctx, i); e != nil {
					t.Fatal(e)
				}
				v, e := s.Start(ctx, i.ID)
				if e != nil || l.calls != 1 {
					t.Fatalf("setup %v calls %d", e, l.calls)
				}
				if !v.Running || v.LastPID == 0 || s.ResetProfile(ctx, i.ID, false) == nil {
					t.Errorf("terminal is not protected")
				}
				return
			}
			i.LastPID = 123
			if e = r.SaveInstance(ctx, i); e != nil {
				t.Fatal(e)
			}
			switch mode {
			case "delete":
				if e = os.MkdirAll(i.ProfileDir, 0700); e != nil {
					t.Fatal(e)
				}
				f := filepath.Join(i.ProfileDir, "marker")
				if e = os.WriteFile(f, []byte("data"), 0600); e != nil {
					t.Fatal(e)
				}
				e = s.Delete(ctx, i.ID)
				_, found, _ := r.GetInstance(ctx, i.ID)
				_, stat := os.Stat(f)
				if !found || stat != nil || e == nil {
					t.Errorf("delete err=%v found=%v file=%v alive=%v", e, found, stat == nil, l.alivePIDs)
				}
			case "reuse":
				s.Stop(ctx, i.ID, false)
				if len(l.stopped) > 0 {
					t.Errorf("no matching process, stop sent to %v", l.stopped)
				}
			case "restart":
				_, e = s.Start(ctx, i.ID)
				if e == nil || l.calls > 0 {
					t.Errorf("already running launched again, err=%v", e)
				}
			}
		})
	}
}

type auditCLI struct{ stubInstPlugin }

func (auditCLI) PrepareInstanceLaunch(context.Context, spi.InstanceLaunchPrepReq) (spi.InstanceLaunchSpec, error) {
	return spi.InstanceLaunchSpec{UseTerminal: true, ExePath: "audit"}, nil
}
func (l *auditLauncher) LaunchInTerminalWithRemoveEnv(string, string, []string, []string) error {
	l.calls++
	l.matched = true
	return nil
}

func (l *auditLauncher) FocusWindowByPID(pid uint32) bool { return pid == 124 }
