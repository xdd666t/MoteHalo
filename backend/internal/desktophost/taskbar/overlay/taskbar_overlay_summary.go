package overlay

import (
	"fmt"
	"math"
	"strings"

	"motehalo/backend/internal/core/contract"
	"motehalo/backend/internal/core/i18n"
)

func formatCompactRateBytes(bps float64) string {
	if bps < 0 || math.IsNaN(bps) {
		bps = 0
	}
	switch {
	case bps >= 1024*1024*1024:
		return fmt.Sprintf("%.1fG", bps/(1024*1024*1024))
	case bps >= 1024*1024:
		return fmt.Sprintf("%.1fM", bps/(1024*1024))
	case bps >= 1024:
		return fmt.Sprintf("%.0fK", bps/1024)
	default:
		return fmt.Sprintf("%.0fB", bps)
	}
}

func selectActiveQuotaItem(snap contract.TaskbarAIQuotaSnapshot, selectedPlatform string) (contract.TaskbarAIPlatformQuota, bool) {
	if len(snap.Platforms) == 0 {
		return contract.TaskbarAIPlatformQuota{}, false
	}
	want := strings.ToLower(strings.TrimSpace(selectedPlatform))
	if want != "" {
		for _, item := range snap.Platforms {
			if strings.EqualFold(item.Platform, want) {
				return item, true
			}
		}
	}
	for _, item := range snap.Platforms {
		if item.AccountCount > 0 {
			return item, true
		}
	}
	return snap.Platforms[0], true
}

// FormatCompactMenuBarTitle 生成 macOS 顶部菜单栏 / Linux 状态栏精简实时标题（零平台硬编码）。
func FormatCompactMenuBarTitle(cfg contract.TaskbarMonitorConfig, sample contract.SystemMetricsSample, snap contract.TaskbarAIQuotaSnapshot, selectedPlatform string) string {
	var parts []string
	showAI := cfg.EffectiveShowAiQuota()
	showNet := cfg.EffectiveShowNet()
	showPerf := cfg.EffectiveShowCpuRam()
	if showAI {
		if item, ok := selectActiveQuotaItem(snap, selectedPlatform); ok {
			code := strings.TrimSpace(item.MicroCode)
			if code == "" {
				code = strings.TrimSpace(item.ShortName)
			}
			val := strings.TrimSpace(item.PrimaryText)
			if val == "" && item.PrimaryPct >= 0 {
				val = fmt.Sprintf("%d%%", item.PrimaryPct)
			}
			if val == "" {
				val = "--"
			}
			if code != "" {
				parts = append(parts, code+" "+val)
			}
		}
	}
	if showNet {
		parts = append(parts, "↓"+formatCompactRateBytes(sample.DownloadBps))
	}
	if showPerf && (!showAI || !showNet) {
		parts = append(parts, fmt.Sprintf("CPU %.0f%%", sample.CPUPercent))
	}
	if len(parts) == 0 && showPerf {
		parts = append(parts, fmt.Sprintf("RAM %.0f%%", sample.MemPercent))
	}
	return strings.Join(parts, " · ")
}

// FormatLinuxStatusTooltip 生成 Linux 托盘悬停多行实时监控摘要。
func FormatLinuxStatusTooltip(cfg contract.TaskbarMonitorConfig, sample contract.SystemMetricsSample, snap contract.TaskbarAIQuotaSnapshot, selectedPlatform string) string {
	lines := []string{i18n.T("taskbar_overlay.linuxTooltipTitle")}
	if cfg.EffectiveShowAiQuota() {
		if item, ok := selectActiveQuotaItem(snap, selectedPlatform); ok {
			label := strings.TrimSpace(item.ShortName)
			if label == "" {
				label = item.Platform
			}
			val := strings.TrimSpace(item.PrimaryText)
			if val == "" && item.PrimaryPct >= 0 {
				val = fmt.Sprintf("%d%%", item.PrimaryPct)
			}
			lines = append(lines, fmt.Sprintf("AI (%s): %s %s", label, item.PrimaryLabel, val))
		}
	}
	if cfg.EffectiveShowNet() {
		lines = append(lines, i18n.T("taskbar_overlay.linuxNet", formatCompactRateBytes(sample.UploadBps), formatCompactRateBytes(sample.DownloadBps)))
	}
	if cfg.EffectiveShowCpuRam() {
		lines = append(lines, i18n.T("taskbar_overlay.linuxPerf", sample.CPUPercent, sample.MemPercent))
	}
	return strings.Join(lines, "\n")
}

// ComputeUnixPopoverPosition 计算 macOS 菜单栏正下方或 Linux 悬浮卡片的安全屏幕坐标。
func ComputeUnixPopoverPosition(workX, workY, workW, workH int, anchor contract.TaskbarAnchorRect, popW, popH int, isDarwin bool) (int, int) {
	if workW <= 0 {
		workW = 1440
	}
	if workH <= 0 {
		workH = 900
	}
	const margin = 12
	const gap = 6

	hasAnchor := anchor.Right > anchor.Left || anchor.Bottom > anchor.Top
	var x, y int
	if hasAnchor {
		centerX := (anchor.Left + anchor.Right) / 2
		x = centerX - popW/2
		if isDarwin || anchor.Top < workY+workH/2 {
			y = anchor.Bottom + gap
		} else {
			y = anchor.Top - popH - gap
		}
	} else {
		x = workX + workW - popW - margin
		if isDarwin {
			y = workY + margin
		} else {
			y = workY + margin + 24
		}
	}

	if x < workX+margin {
		x = workX + margin
	}
	if x+popW > workX+workW-margin {
		x = workX + workW - margin - popW
	}
	if y < workY+margin {
		y = workY + margin
	}
	if y+popH > workY+workH-margin {
		y = workY + workH - margin - popH
	}
	return x, y
}
