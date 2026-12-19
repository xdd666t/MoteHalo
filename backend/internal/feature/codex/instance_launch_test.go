package codex

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"motehalo/backend/internal/ai/hostenv"
	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/process"
)

type instanceStoreLauncher struct {
	hostenv.NoopClientLauncher
	appDir string
}

func (l instanceStoreLauncher) DetectStoreApp(_, _ []string, names []string) (process.StoreAppInfo, bool) {
	info := process.StoreAppInfo{AppUserModelID: "OpenAI.Codex_test!App"}
	for _, name := range names {
		if path := filepath.Join(l.appDir, name); hostenv.FileExistsRegular(path) {
			info.MainExePath = path
			break
		}
	}
	return info, true
}

func TestInstanceDesktopStoreEntry(t *testing.T) {
	home := t.TempDir()
	app := filepath.Join(home, "WindowsApps", "OpenAI.Codex_test", "app")
	if err := os.MkdirAll(app, 0o700); err != nil {
		t.Fatal(err)
	}
	legacy, desktop := filepath.Join(app, "Codex.exe"), filepath.Join(app, "ChatGPT.exe")
	custom := filepath.Join(home, "custom.exe")
	p := New()
	p.svc.Host = &hostenv.Env{Home: home, Isolated: true, ProcLauncher: instanceStoreLauncher{appDir: app}}
	for _, tc := range []struct{ create, configured, want string }{
		{legacy, "", legacy},
		{desktop, "", desktop},
		{"", legacy, desktop},
		{custom, custom, custom},
	} {
		if tc.create != "" {
			if err := os.WriteFile(tc.create, nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		spec, err := p.PrepareInstanceLaunch(t.Context(), spi.InstanceLaunchPrepReq{
			Instance:    spi.ManagedInstance{LaunchMode: "app", ProfileDir: t.TempDir()},
			CustomPaths: map[string]string{PlatformID: tc.configured},
		})
		if err != nil || spec.ExePath != tc.want {
			t.Errorf("configured %q: got %q, %v, want %q", tc.configured, spec.ExePath, err, tc.want)
		}
	}
}

func TestInstanceLaunchDataIsolation(t *testing.T) {
	home := t.TempDir()
	p := New()
	p.svc.Host = &hostenv.Env{Home: home, Isolated: true, ProcLauncher: instanceStoreLauncher{appDir: home}}
	if err := os.WriteFile(filepath.Join(home, "ChatGPT.exe"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	profile := filepath.Join(home, "独立 profile")
	data := filepath.Join(profile, "codex-app-data")
	req := spi.InstanceLaunchPrepReq{
		Instance: spi.ManagedInstance{LaunchMode: "app", ProfileDir: profile},
		ProxyEnv: []string{"HTTPS_PROXY=http://localhost:1234"},
	}
	spec, err := p.PrepareInstanceLaunch(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(spec.ExtraEnv, "CODEX_ELECTRON_USER_DATA_PATH="+data) ||
		!slices.Contains(spec.ExtraEnv, "CODEX_HOME="+profile) || !slices.Contains(spec.ExtraEnv, req.ProxyEnv[0]) ||
		!slices.Contains(spec.Args, "--user-data-dir="+data) || spec.FingerprintTargetDir != data {
		t.Fatalf("inconsistent desktop profile: %+v", spec)
	}
	if err := os.Remove(data); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(data, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := p.PrepareInstanceLaunch(t.Context(), req); err == nil {
		t.Fatal("desktop launch allowed with a file blocking the data directory")
	}
	req.Instance.LaunchMode = "cli"
	cli, err := p.PrepareInstanceLaunch(t.Context(), req)
	if err != nil || !cli.UseTerminal || !slices.Equal(cli.ExtraEnv, []string{"CODEX_HOME=" + profile, req.ProxyEnv[0]}) {
		t.Fatalf("unexpected CLI launch: %+v, %v", cli, err)
	}
}
