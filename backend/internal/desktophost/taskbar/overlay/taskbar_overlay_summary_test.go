package overlay

import (
	"strings"
	"testing"

	"motehalo/backend/internal/core/contract"
)

func TestMenuBarFormattingAndUnixPopoverPosition(t *testing.T) {
	cfg := contract.DefaultTaskbarMonitorConfig()
	cfg.ShowAiQuota = contract.BoolPtr(true)
	cfg.ShowNet = contract.BoolPtr(true)
	snap := contract.TaskbarAIQuotaSnapshot{
		Platforms: []contract.TaskbarAIPlatformQuota{
			{
				Platform:     "alpha",
				ShortName:    "Alpha",
				MicroCode:    "AL",
				PrimaryLabel: "5h",
				PrimaryPct:   82,
				PrimaryText:  "82%",
				AccountCount: 2,
			},
		},
	}
	sample := contract.SystemMetricsSample{
		UploadBps:   256 * 1024,
		DownloadBps: 1536 * 1024,
		CPUPercent:  24,
		MemPercent:  58,
	}

	title := FormatCompactMenuBarTitle(cfg, sample, snap, "alpha")
	if !strings.Contains(title, "AL 82%") || !strings.Contains(title, "↓1.5M") {
		t.Fatalf("unexpected menu bar title: %q", title)
	}

	tip := FormatLinuxStatusTooltip(cfg, sample, snap, "alpha")
	if !strings.Contains(tip, "Alpha") || !strings.Contains(tip, "↓1.5M/s") {
		t.Fatalf("unexpected linux tooltip: %q", tip)
	}

	// macOS menu bar anchor near right edge should clamp inside work area and sit below anchor
	x, y := ComputeUnixPopoverPosition(0, 25, 1440, 875, contract.TaskbarAnchorRect{Left: 1380, Top: 0, Right: 1430, Bottom: 24}, 356, 480, true)
	if x+356 > 1440-12 || y < 25+12 {
		t.Fatalf("unexpected macOS popover coordinates: (%d, %d)", x, y)
	}

	// Linux fallback with empty anchor places neatly inside top-right work area
	lx, ly := ComputeUnixPopoverPosition(0, 0, 1920, 1040, contract.TaskbarAnchorRect{}, 356, 480, false)
	if lx <= 0 || lx+356 > 1920 || ly < 0 || ly+480 > 1040 {
		t.Fatalf("unexpected linux popover coordinates: (%d, %d)", lx, ly)
	}
}
