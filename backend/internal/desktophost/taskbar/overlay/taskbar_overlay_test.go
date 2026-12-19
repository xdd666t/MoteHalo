package overlay

import (
	"math"
	"strings"
	"testing"

	"motehalo/backend/internal/core/contract"
)

func TestComputeTaskbarOverlayRectAndFormat(t *testing.T) {
	tb := OverlayRect{Left: 0, Top: 1032, Right: 1920, Bottom: 1080}
	tray := OverlayRect{Left: 1680, Top: 1032, Right: 1920, Bottom: 1080}
	mon := OverlayRect{Left: 0, Top: 0, Right: 1920, Bottom: 1080}

	// 1. 默认网速 + 极简无进度条 CPU/RAM（无 AI 账号时紧凑 133x38）
	cfg := contract.DefaultTaskbarMonitorConfig()
	rLeft := ComputeTaskbarOverlayRect(cfg, 96, tb, tray, mon)
	if rLeft.Left != 10 || rLeft.Width() != 133 || rLeft.Height() != 38 {
		t.Fatalf("unexpected left dock rect without AI accounts: %+v", rLeft)
	}
	if rLeft.Top != 1032+5 {
		t.Fatalf("expected vertical center at 1037, got %d", rLeft.Top)
	}

	// 2. 带 AI 额度时动态扩展宽度并准确提供 AI 槽位命中区
	quota := contract.TaskbarAIQuotaSnapshot{
		Platforms: []contract.TaskbarAIPlatformQuota{
			{Platform: "codex", ShortName: "Codex", PrimaryPct: 86, PrimaryText: "86%", SecondaryText: "7d 64%"},
			{Platform: "antigravity", ShortName: "AG", PrimaryPct: 92, PrimaryText: "92%", SecondaryText: "C92·G100"},
		},
	}
	plan1 := ComputeOverlayLayoutPlan(cfg, quota, 0, 96, 44)
	if len(plan1.AISlots) != 1 || plan1.Width <= rLeft.Width() {
		t.Fatalf("expected 1 AI slot and wider bar, got plan=%+v", plan1)
	}
	if hit := plan1.HitTestAISlot((plan1.AISlots[0].Left + plan1.AISlots[0].Right) / 2); hit != 0 {
		t.Fatalf("expected HitTestAISlot=0, got %d", hit)
	}
	if hit := plan1.HitTestAISlot(plan1.NetLeft + 4); hit != -1 {
		t.Fatalf("expected HitTestAISlot=-1 on net area, got %d", hit)
	}
	if z := plan1.HitTestZone((plan1.NetLeft + plan1.NetRight) / 2); z.Kind != "net" || z.AISlot != -1 {
		t.Fatalf("expected net zone hit, got %+v", z)
	}
	if z := plan1.HitTestZone((plan1.CpuLeft + plan1.CpuRight) / 2); z.Kind != "perf" || z.AISlot != -1 {
		t.Fatalf("expected perf zone hit, got %+v", z)
	}
	if z := plan1.HitTestZone((plan1.AISlots[0].Left + plan1.AISlots[0].Right) / 2); z.Kind != "ai" || z.AISlot != 0 {
		t.Fatalf("expected ai zone hit, got %+v", z)
	}

	// 3. 固定 2 个 AI 平台并排显示
	cfg.AiPlatforms = []string{"codex", "antigravity"}
	plan2 := ComputeOverlayLayoutPlan(cfg, quota, 0, 96, 44)
	if len(plan2.AISlots) != 2 || plan2.Width <= plan1.Width {
		t.Fatalf("expected 2 pinned AI slots, got plan=%+v", plan2)
	}

	// 4. 托盘左侧停靠（150% DPI = 144）
	cfg.Dock = "tray-left"
	cfg.ShowCpuRam = contract.BoolPtr(false)
	cfg.ShowAiQuota = contract.BoolPtr(false)
	rTray := ComputeTaskbarOverlayRect(cfg, 144, tb, tray, mon)
	if rTray.Right >= tray.Left {
		t.Fatalf("tray-left should stay to the left of tray: rect=%+v tray=%+v", rTray, tray)
	}

	// 5. 自由悬浮边界夹紧
	cfg.Dock = "floating"
	cfg.FloatX = 9999
	cfg.FloatY = -200
	rFloat := ComputeTaskbarOverlayRect(cfg, 96, tb, tray, mon)
	if rFloat.Right > mon.Right || rFloat.Top < mon.Top {
		t.Fatalf("floating rect not clamped to monitor: %+v", rFloat)
	}

	// 6. 速率拆分与格式化
	val, unit := FormatCompactSpeedParts(1536*1024, "bytes")
	if val != "1.5" || unit != "MB/s" {
		t.Fatalf("expected (1.5, MB/s), got (%q, %q)", val, unit)
	}
	if got := strings.TrimSpace(FormatCompactSpeed(1536*1024, "bytes")); got != "1.5 MB/s" {
		t.Fatalf("expected 1.5 MB/s, got %q", got)
	}
	if got := strings.TrimSpace(FormatCompactSpeed(125000, "bits")); got != "1.0 Mbps" {
		t.Fatalf("expected 1.0 Mbps, got %q", got)
	}
}

func TestRenderTaskbarOverlayCompositeWithAIQuota(t *testing.T) {
	sample := contract.SystemMetricsSample{
		UploadBps:   18.5 * 1024,
		DownloadBps: 84.4 * 1024,
		CPUPercent:  12,
		MemPercent:  51,
	}
	quota := contract.TaskbarAIQuotaSnapshot{
		Platforms: []contract.TaskbarAIPlatformQuota{
			{Platform: "codex", ShortName: "Codex", PrimaryPct: 86, PrimaryText: "86%", SecondaryText: "7d 64%"},
			{Platform: "cursor", ShortName: "Cursor", PrimaryPct: 14, PrimaryText: "14%", SecondaryText: "dev", HasAlert: true},
		},
	}

	for _, mode := range []string{"ring", "compact"} {
		for _, light := range []bool{true, false} {
			for _, hoverSlot := range []int{-1, 0} {
				cfg := contract.DefaultTaskbarMonitorConfig()
				cfg.AiQuotaMode = mode
				plan := ComputeOverlayLayoutPlan(cfg, quota, 0, 144, 66)
				img := RenderTaskbarOverlayComposite(plan, 144, cfg, sample, light, hoverSlot >= 0, hoverSlot)
				nonZero := 0
				for i := 3; i < len(img.Pix); i += 4 {
					if img.Pix[i] > 0 {
						nonZero++
					}
				}
				if nonZero == 0 {
					t.Fatalf("rendered overlay is completely transparent: mode=%s light=%v hoverSlot=%d", mode, light, hoverSlot)
				}
				if hoverSlot == -1 {
					off := img.PixOffset(plan.Width/2, 3)
					if a := img.Pix[off+3]; a != 1 {
						t.Fatalf("expected seamless idle hitbox alpha=1 at top-center, got %d", a)
					}
				}
			}
		}
	}

	// 回归校验：鼠标停在边角/间隙（hovered=true 但未命中具体分区）时，绝不绘制整条高亮底板
	cfg := contract.DefaultTaskbarMonitorConfig()
	plan := ComputeOverlayLayoutPlan(cfg, quota, 0, 144, 66)
	edgeImg := RenderTaskbarOverlayWithZone(plan, 144, cfg, sample, true, true, OverlayHitZone{AISlot: -1})
	off := edgeImg.PixOffset(plan.Width/2, 3)
	if a := edgeImg.Pix[off+3]; a != 1 {
		t.Fatalf("expected edge hover to keep seamless alpha=1 without full-bar highlight, got %d", a)
	}
}

func TestTaskbarOverlayResolvePreservesPreferredPlatform(t *testing.T) {
	cfg := contract.DefaultTaskbarMonitorConfig()
	quota := contract.TaskbarAIQuotaSnapshot{
		Platforms: []contract.TaskbarAIPlatformQuota{
			{Platform: "codex", ShortName: "Codex", PrimaryPct: 89},
			{Platform: "antigravity", ShortName: "AG", PrimaryPct: 95},
		},
	}
	vis := ResolveVisibleAIPlatforms(cfg, quota, 0, "antigravity")
	if len(vis) != 1 || vis[0].Platform != "antigravity" {
		t.Fatalf("expected preferred platform antigravity on taskbar, got %+v", vis)
	}
}

func TestTaskbarOverlayAISlotLayoutScaling(t *testing.T) {
	quota := contract.TaskbarAIQuotaSnapshot{
		Platforms: []contract.TaskbarAIPlatformQuota{
			{Platform: "antigravity", ShortName: "AG", PrimaryLabel: "5h", PrimaryPct: 41, PrimaryText: "41%", SecondaryLabel: "7d", SecondaryPct: 5, SecondaryText: "5%"},
		},
	}
	for _, mode := range []string{"compact", "ring"} {
		cfg := contract.DefaultTaskbarMonitorConfig()
		cfg.AiQuotaMode = mode
		textLeftDip := 23.5
		if mode == "compact" {
			textLeftDip = 17.5
		}
		prevSlotW := 0
		for _, dpi := range []int{96, 120, 144, 168, 192} {
			scale := float64(dpi) / 96.0
			textLeftOffset := int(math.Round(textLeftDip * scale))
			valMinOffset := textLeftOffset + int(math.Round(15.0*scale))

			plan := ComputeOverlayLayoutPlan(cfg, quota, 0, dpi, 0)
			if len(plan.AISlots) != 1 {
				t.Fatalf("mode=%s dpi=%d expected 1 AI slot, got %d", mode, dpi, len(plan.AISlots))
			}
			slot := plan.AISlots[0]
			slotW := slot.Right - slot.Left
			if slotW <= prevSlotW {
				t.Fatalf("mode=%s dpi=%d expected slotW (%d) > prevSlotW (%d)", mode, dpi, slotW, prevSlotW)
			}
			prevSlotW = slotW
			if avail := slotW - valMinOffset; avail < int(math.Round(24.0*scale)) {
				t.Fatalf("mode=%s dpi=%d availForVal=%d too narrow (slotW=%d valMinOffset=%d)", mode, dpi, avail, slotW, valMinOffset)
			}
		}
	}
}

func TestAggregatePercentageFitsBothRows(t *testing.T) {
	for _, mode := range []string{"compact", "ring"} {
		cfg := contract.DefaultTaskbarMonitorConfig()
		cfg.AiQuotaMode = mode
		for _, dpi := range []int{96, 120, 144, 168, 192} {
			for _, value := range []string{"195%", "1295%", "10295%"} {
				item := contract.TaskbarAIPlatformQuota{Platform: "test", PrimaryText: "100%", SecondaryText: value, PrimaryLabel: "5h", SecondaryLabel: "7d", SecondaryPct: 70}
				plan := ComputeOverlayLayoutPlan(cfg, contract.TaskbarAIQuotaSnapshot{Platforms: []contract.TaskbarAIPlatformQuota{item}}, 0, dpi, 0)
				slot := plan.AISlots[0]
				offset := 23.5
				if mode == "compact" {
					offset = 17.5
				}
				rc := newOverlayRenderContext(plan.Width, plan.Height, dpi, cfg, true)
				width := slot.Right - slot.Left - int(math.Round(rc.px(offset))) - int(math.Round(rc.px(15)))
				if got := truncateTextToWidth(rc.pctFace, value, width+4); got != value {
					t.Fatalf("%s at %d DPI: %s truncated to %s", mode, dpi, value, got)
				}
				item.PrimaryText, item.SecondaryText = item.SecondaryText, item.PrimaryText
				mirrored := ComputeOverlayLayoutPlan(cfg, contract.TaskbarAIQuotaSnapshot{Platforms: []contract.TaskbarAIPlatformQuota{item}}, 0, dpi, 0)
				if plan.Width != mirrored.Width {
					t.Fatal("width changed on row swap")
				}
			}
		}
	}
}
