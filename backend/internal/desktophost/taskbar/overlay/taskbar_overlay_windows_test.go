//go:build windows

package overlay

import (
	"math"
	"testing"

	"golang.org/x/image/font"

	"motehalo/backend/internal/core/contract"
)

// TestTaskbarOverlayAISlotGapAndFit 校验 Windows 原生任务栏叠加层在 Segoe UI TrueType 字体下的紧凑排布与防溢出。
// 非 Windows 宿主不包含 C:\Windows\Fonts 下的 Segoe UI，仅回退到等宽 7x13 位图字体，因此本测试限定在 Windows 运行。
func TestTaskbarOverlayAISlotGapAndFit(t *testing.T) {
	sharedOverlayFonts.loadOnce()
	if sharedOverlayFonts.semi == nil || sharedOverlayFonts.regular == nil {
		t.Fatalf("expected Windows TrueType overlay fonts to load on windows host")
	}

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
		for _, dpi := range []int{96, 120, 144, 168, 192} {
			labelFace := sharedOverlayFonts.face(false, 7.0, dpi)
			pctFace := sharedOverlayFonts.face(true, 8.2, dpi)
			scale := float64(dpi) / 96.0
			textLeftOffset := int(math.Round(textLeftDip * scale))
			valMinOffset := textLeftOffset + int(math.Round(15.0*scale))

			plan := ComputeOverlayLayoutPlan(cfg, quota, 0, dpi, 0)
			if len(plan.AISlots) != 1 {
				t.Fatalf("mode=%s dpi=%d expected 1 AI slot, got %d", mode, dpi, len(plan.AISlots))
			}
			slot := plan.AISlots[0]
			slotW := slot.Right - slot.Left
			availForVal := slotW - valMinOffset

			for _, sample := range []string{"41%", "100%", "MAX", "Key"} {
				w := font.MeasureString(pctFace, sample).Round()
				if w > availForVal {
					t.Fatalf("mode=%s dpi=%d text=%q width=%d exceeds availForVal=%d (slotW=%d)", mode, dpi, sample, w, availForVal, slotW)
				}
			}
			lblW := font.MeasureString(labelFace, "5h").Round()
			valW := font.MeasureString(pctFace, "41%").Round()
			gap := slotW - textLeftOffset - lblW - valW
			t.Logf("mode=%s dpi=%d slotW=%d textLeftOff=%d lblW=%d valW=%d gap=%d", mode, dpi, slotW, textLeftOffset, lblW, valW, gap)
			if gap <= 0 {
				t.Fatalf("mode=%s dpi=%d expected positive gap between 5h and 41%%, got %d", mode, dpi, gap)
			}
		}
	}
}
