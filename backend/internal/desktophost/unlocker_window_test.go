package desktophost

import "testing"

func TestBuildUnlockerWindowOptionsAlwaysOnTop(t *testing.T) {
	opts := buildUnlockerWindowOptions("http://127.0.0.1:18180/", `D:\Docs\locked.txt`, false)
	if !opts.AlwaysOnTop {
		t.Fatalf("expected unlocker standalone window to enable AlwaysOnTop by default")
	}
	if opts.Title != "MoteHalo 文件解除占用" {
		t.Fatalf("unexpected title: %q", opts.Title)
	}
	if opts.URL != "http://127.0.0.1:18180/?view=file-unlocker&target=D%3A%5CDocs%5Clocked.txt" {
		t.Fatalf("unexpected http load URL: %q", opts.URL)
	}
	if !opts.Frameless || !opts.Hidden || !opts.DisableMaximize {
		t.Fatalf("unexpected window flags: frameless=%v hidden=%v disableMax=%v", opts.Frameless, opts.Hidden, opts.DisableMaximize)
	}

	embedded := buildUnlockerWindowOptions("http://127.0.0.1:18180", "", true)
	if !embedded.AlwaysOnTop {
		t.Fatalf("expected embedded unlocker window to enable AlwaysOnTop by default")
	}
	if embedded.URL != "/?view=file-unlocker" {
		t.Fatalf("unexpected embedded load URL: %q", embedded.URL)
	}
}

func TestUnlockerWindowManagerHeadlessAndForegroundSafety(t *testing.T) {
	mgr := NewUnlockerWindowManager(true)
	var gotTarget string
	mgr.SetTargetUpdatedCallback(func(targetPath string) {
		gotTarget = targetPath
	})

	if err := mgr.OpenUnlocker("http://127.0.0.1:18180", "  D:\\Temp\\a.log  "); err != nil {
		t.Fatalf("OpenUnlocker failed: %v", err)
	}
	if gotTarget != `D:\Temp\a.log` {
		t.Fatalf("expected trimmed target callback, got %q", gotTarget)
	}

	mgr.CloseUnlocker()
	// 零句柄安全保护：不应 panic。
	bringWindowToFront(0, true)
	presentUnlockerWindow(nil)
}
