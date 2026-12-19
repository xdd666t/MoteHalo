package overlay

import (
	"bytes"
	"testing"

	"motehalo/backend/internal/core/contract"
)

func TestTaskbarOverlayBaseCachePixelIdentical(t *testing.T) {
	cfg := contract.DefaultTaskbarMonitorConfig()
	cfg.Surface = "glass"
	aiSnap := contract.TaskbarAIQuotaSnapshot{
		Platforms: []contract.TaskbarAIPlatformQuota{
			{
				Platform:        "alpha",
				ShortName:       "Alpha",
				MicroCode:       "AL",
				PrimaryLabel:    "5h",
				PrimaryPct:      72,
				PrimaryText:     "72%",
				SecondaryLabel:  "7d",
				SecondaryPct:    88,
				SecondaryText:   "88%",
				BrandColorLight: "#2563EB",
				BrandColorDark:  "#60A5FA",
			},
		},
	}
	plan := ComputeOverlayLayoutPlan(cfg, aiSnap, 0, 144, 60)
	sample := contract.SystemMetricsSample{
		UploadBps:   128 * 1024,
		DownloadBps: 4.5 * 1024 * 1024,
		CPUPercent:  24,
		MemPercent:  51,
	}

	sharedOverlayBaseCache.mu.Lock()
	sharedOverlayBaseCache.img = nil
	sharedOverlayBaseCache.key = ""
	sharedOverlayBaseCache.mu.Unlock()

	cold := RenderTaskbarOverlayWithZone(plan, 144, cfg, sample, false, false, OverlayHitZone{AISlot: -1})
	warm := RenderTaskbarOverlayWithZone(plan, 144, cfg, sample, false, false, OverlayHitZone{AISlot: -1})
	if !bytes.Equal(cold.Pix, warm.Pix) {
		t.Fatalf("expected cached Layer 0 overlay render to be pixel-identical to cold render")
	}

	sample2 := sample
	sample2.DownloadBps = 9.2 * 1024 * 1024
	sample2.CPUPercent = 79
	warm2 := RenderTaskbarOverlayWithZone(plan, 144, cfg, sample2, false, false, OverlayHitZone{AISlot: -1})
	if bytes.Equal(warm.Pix, warm2.Pix) {
		t.Fatalf("expected dynamic speed/CPU update to repaint foreground pixels")
	}
}

func BenchmarkTaskbarOverlaySteadyStatePaint(b *testing.B) {
	cfg := contract.DefaultTaskbarMonitorConfig()
	cfg.Surface = "glass"
	aiSnap := contract.TaskbarAIQuotaSnapshot{
		Platforms: []contract.TaskbarAIPlatformQuota{
			{
				Platform:        "alpha",
				ShortName:       "Alpha",
				MicroCode:       "AL",
				PrimaryLabel:    "5h",
				PrimaryPct:      72,
				PrimaryText:     "72%",
				SecondaryLabel:  "7d",
				SecondaryPct:    88,
				SecondaryText:   "88%",
				BrandColorLight: "#2563EB",
				BrandColorDark:  "#60A5FA",
			},
		},
	}
	plan := ComputeOverlayLayoutPlan(cfg, aiSnap, 0, 144, 60)
	sample := contract.SystemMetricsSample{
		UploadBps:   128 * 1024,
		DownloadBps: 4.5 * 1024 * 1024,
		CPUPercent:  24,
		MemPercent:  51,
	}
	_ = RenderTaskbarOverlayWithZone(plan, 144, cfg, sample, false, false, OverlayHitZone{AISlot: -1})
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sample.CPUPercent = float64(20 + i%60)
		_ = RenderTaskbarOverlayWithZone(plan, 144, cfg, sample, false, false, OverlayHitZone{AISlot: -1})
	}
}
