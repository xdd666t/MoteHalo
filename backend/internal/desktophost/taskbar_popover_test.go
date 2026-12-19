package desktophost

import (
	"testing"

	"motehalo/backend/internal/core/contract"
)

func TestTaskbarPopoverMultiModeToggleAndSwitch(t *testing.T) {
	mgr := NewTaskbarPopoverManager(true)
	anchorNet := contract.TaskbarAnchorRect{Left: 10, Top: 1032, Right: 70, Bottom: 1070, DPI: 96}
	anchorPerf := contract.TaskbarAnchorRect{Left: 80, Top: 1032, Right: 130, Bottom: 1070, DPI: 96}
	anchorAI := contract.TaskbarAnchorRect{Left: 140, Top: 1032, Right: 210, Bottom: 1070, DPI: 96}

	if err := mgr.TogglePopover("http://127.0.0.1:18180", anchorNet, contract.TaskbarPopoverTarget{Kind: "net"}); err != nil {
		t.Fatalf("open net popover failed: %v", err)
	}
	if !mgr.visible || mgr.activeTarget.Kind != "net" {
		t.Fatalf("expected visible net popover, got visible=%v target=%+v", mgr.visible, mgr.activeTarget)
	}
	if err := mgr.TogglePopover("http://127.0.0.1:18180", anchorPerf, contract.TaskbarPopoverTarget{Kind: "perf"}); err != nil {
		t.Fatalf("switch to perf popover failed: %v", err)
	}
	if !mgr.visible || mgr.activeTarget.Kind != "perf" {
		t.Fatalf("expected visible perf popover, got visible=%v target=%+v", mgr.visible, mgr.activeTarget)
	}
	if err := mgr.TogglePopover("http://127.0.0.1:18180", anchorAI, contract.TaskbarPopoverTarget{Kind: "ai", Platform: "antigravity"}); err != nil {
		t.Fatalf("switch to ai popover failed: %v", err)
	}
	if !mgr.visible || mgr.activeTarget.Kind != "ai" || mgr.activeTarget.Platform != "antigravity" {
		t.Fatalf("expected visible ai popover, got visible=%v target=%+v", mgr.visible, mgr.activeTarget)
	}
	if err := mgr.TogglePopover("http://127.0.0.1:18180", anchorAI, contract.TaskbarPopoverTarget{Kind: "ai", Platform: "antigravity"}); err != nil {
		t.Fatalf("toggle hide ai popover failed: %v", err)
	}
	if mgr.visible {
		t.Fatalf("expected popover hidden after same-target toggle")
	}

	opts := buildTaskbarPopoverWindowOptions("http://127.0.0.1:18180", contract.TaskbarPopoverTarget{Kind: "net"}, true)
	if opts.URL != "/?view=taskbar-net-popover" || opts.Width != popoverUnifiedW || opts.Height != popoverUnifiedH {
		t.Fatalf("unexpected net popover window opts: %+v", opts)
	}
	optsPerf := buildTaskbarPopoverWindowOptions("http://127.0.0.1:18180", contract.TaskbarPopoverTarget{Kind: "perf"}, true)
	if optsPerf.URL != "/?view=taskbar-perf-popover" || optsPerf.Width != popoverUnifiedW || optsPerf.Height != popoverUnifiedH {
		t.Fatalf("unexpected perf popover window opts: %+v", optsPerf)
	}
	optsAI := buildTaskbarPopoverWindowOptions("http://127.0.0.1:18180", contract.TaskbarPopoverTarget{Kind: "ai", Platform: "antigravity"}, true)
	if optsAI.Width != popoverUnifiedW || optsAI.Height != popoverUnifiedH {
		t.Fatalf("expected all 3 taskbar popovers to share identical size %dx%d, got %+v", popoverUnifiedW, popoverUnifiedH, optsAI)
	}
}
