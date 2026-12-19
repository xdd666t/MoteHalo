package desktophost

import (
	"net/url"
	"testing"

	"motehalo/backend/internal/core/contract"
)

func TestBuildUsageWindowOptions(t *testing.T) {
	opts := buildUsageWindowOptions("http://127.0.0.1:18180/", contract.PlatformUsageWindowTarget{
		Platform:   "Antigravity",
		AccountKey: "hds666f@gmail.com",
		Tab:        "requests",
	}, false, false)
	if opts.AlwaysOnTop {
		t.Fatalf("expected usage window not to be AlwaysOnTop")
	}
	if !opts.Frameless || !opts.Hidden || opts.DisableMaximize {
		t.Fatalf("unexpected window flags: frameless=%v hidden=%v disableMax=%v", opts.Frameless, opts.Hidden, opts.DisableMaximize)
	}
	if opts.Width != 1080 || opts.Height != 740 {
		t.Fatalf("unexpected dimensions: %dx%d", opts.Width, opts.Height)
	}
	parsed, err := url.Parse(opts.URL)
	if err != nil {
		t.Fatalf("failed to parse URL %q: %v", opts.URL, err)
	}
	q := parsed.Query()
	if q.Get("view") != "platform-usage" || q.Get("platform") != "antigravity" || q.Get("account") != "hds666f@gmail.com" || q.Get("tab") != "requests" {
		t.Fatalf("unexpected query params: %v", q)
	}

	embedded := buildUsageWindowOptions("http://127.0.0.1:18180", contract.PlatformUsageWindowTarget{}, true, false)
	embParsed, err := url.Parse(embedded.URL)
	if err != nil {
		t.Fatalf("failed to parse embedded URL %q: %v", embedded.URL, err)
	}
	if embParsed.Scheme != "" || embParsed.Path != "/" {
		t.Fatalf("expected relative embedded URL, got %q", embedded.URL)
	}
	eq := embParsed.Query()
	if eq.Get("view") != "platform-usage" || eq.Get("platform") != "" || eq.Get("tab") != "" {
		t.Fatalf("unexpected default embedded query: %v", eq)
	}
}

func TestUsageWindowManagerHeadlessAndSafety(t *testing.T) {
	mgr := NewUsageWindowManager(true)
	var got contract.PlatformUsageWindowTarget
	mgr.SetTargetUpdatedCallback(func(target contract.PlatformUsageWindowTarget) {
		got = target
	})

	standalone, err := mgr.OpenUsageWindow("http://127.0.0.1:18180", contract.PlatformUsageWindowTarget{
		Platform:   "  CODEX ",
		AccountKey: "  dev@example.com ",
		Tab:        "",
	})
	if err != nil {
		t.Fatalf("OpenUsageWindow failed: %v", err)
	}
	if standalone {
		t.Fatalf("expected headless simulation to report standalone=false")
	}
	if got.Platform != "codex" || got.AccountKey != "dev@example.com" || got.Tab != "" {
		t.Fatalf("unexpected normalized target callback: %+v", got)
	}

	mgr.MinimizeUsageWindow()
	mgr.MaximizeUsageWindow()
	mgr.CloseUsageWindow()
	presentUsageWindow(nil)
	applyUsageWindowCorners(0)
}

func TestServiceWindowIsolation(t *testing.T) {
	opts := buildUsageWindowOptions("", contract.PlatformUsageWindowTarget{Tab: "pool"}, true, true)
	u, err := url.Parse(opts.URL)
	if err != nil || u.Query().Get("view") != "platform-service" || u.Query().Get("tab") != "pool" || opts.MinWidth != 560 || opts.StateKey == "motehalo_aihub_platform_usage" {
		t.Fatalf("service options: %+v", opts)
	}
}
