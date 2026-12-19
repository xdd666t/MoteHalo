package overlay

import (
	"fmt"
	"math"
	"strings"

	"motehalo/backend/internal/core/contract"
)

// OverlayRect 表示屏幕像素坐标矩形。
type OverlayRect struct {
	Left   int
	Top    int
	Right  int
	Bottom int
}

func (r OverlayRect) Width() int  { return r.Right - r.Left }
func (r OverlayRect) Height() int { return r.Bottom - r.Top }

// OverlayAISlotLayout 描述单个 AI 额度槽位在叠加层局部像素坐标中的布局与命中区。
type OverlayAISlotLayout struct {
	Quota contract.TaskbarAIPlatformQuota
	DivX  int // >0 表示在该槽位左侧绘制分隔线
	Left  int
	Right int
}

// OverlayLayoutPlan 描述一次动态组合布局的精确像素划分（用于渲染与悬停/点击命中测试）。
type OverlayLayoutPlan struct {
	Width      int
	Height     int
	ShowNet    bool
	NetLeft    int
	NetRight   int
	ShowCpuRam bool
	CpuDivX    int
	CpuLeft    int
	CpuRight   int
	AISlots    []OverlayAISlotLayout
	CompactAI  bool
}

// ResolveVisibleAIPlatforms 根据配置、实时快照、弹层选中平台与滚轮偏移筛选当前显示的 AI 平台列表（0~2 个）。
func ResolveVisibleAIPlatforms(
	cfg contract.TaskbarMonitorConfig,
	snap contract.TaskbarAIQuotaSnapshot,
	cycleIndex int,
	preferredPlatform string,
) []contract.TaskbarAIPlatformQuota {
	norm := contract.NormalizeTaskbarMonitorConfig(cfg)
	if !norm.EffectiveShowAiQuota() {
		return nil
	}
	if len(snap.Platforms) == 0 {
		if !norm.EffectiveShowNet() && !norm.EffectiveShowCpuRam() {
			return []contract.TaskbarAIPlatformQuota{
				{
					Platform:       "ai",
					ShortName:      "AI",
					PrimaryLabel:   "AI",
					PrimaryPct:     -1,
					PrimaryText:    "--",
					SecondaryLabel: "",
					SecondaryPct:   -1,
					SecondaryText:  "SETUP",
				},
			}
		}
		return nil
	}

	// 1. 若用户刚刚在弹层主动切换了平台，单槽/自动模式下优先即时反馈到任务栏
	if preferredPlatform != "" && len(norm.AiPlatforms) <= 1 {
		for _, p := range snap.Platforms {
			if p.Platform == preferredPlatform {
				return []contract.TaskbarAIPlatformQuota{p}
			}
		}
	}

	if len(norm.AiPlatforms) > 0 {
		byID := make(map[string]contract.TaskbarAIPlatformQuota, len(snap.Platforms))
		for _, p := range snap.Platforms {
			byID[p.Platform] = p
		}
		out := make([]contract.TaskbarAIPlatformQuota, 0, len(norm.AiPlatforms))
		for _, want := range norm.AiPlatforms {
			if item, ok := byID[want]; ok {
				out = append(out, item)
			}
		}
		// 双槽固定模式下若弹层切到了未固定的平台，将其置入首槽即时反馈
		if preferredPlatform != "" && len(out) > 0 {
			found := false
			for _, o := range out {
				if o.Platform == preferredPlatform {
					found = true
					break
				}
			}
			if !found {
				if item, ok := byID[preferredPlatform]; ok {
					out[0] = item
				}
			}
		}
		if len(out) > 0 {
			return out
		}
	}

	n := len(snap.Platforms)
	idx := cycleIndex % n
	if idx < 0 {
		idx += n
	}
	return []contract.TaskbarAIPlatformQuota{snap.Platforms[idx]}
}

// ComputeOverlayLayoutPlan 按勾选模块与 AI 平台数动态计算紧凑布局与各分区命中矩形。
func ComputeOverlayLayoutPlan(
	cfg contract.TaskbarMonitorConfig,
	snap contract.TaskbarAIQuotaSnapshot,
	cycleIndex int,
	dpi int,
	maxHeightPx int,
) OverlayLayoutPlan {
	return ComputeOverlayLayoutPlanWithPlatform(cfg, snap, cycleIndex, "", dpi, maxHeightPx)
}

// ComputeOverlayLayoutPlanWithPlatform 支持指定当前弹层同步选中的优先展示平台。
func ComputeOverlayLayoutPlanWithPlatform(
	cfg contract.TaskbarMonitorConfig,
	snap contract.TaskbarAIQuotaSnapshot,
	cycleIndex int,
	preferredPlatform string,
	dpi int,
	maxHeightPx int,
) OverlayLayoutPlan {
	norm := contract.NormalizeTaskbarMonitorConfig(cfg)
	if dpi <= 0 {
		dpi = 96
	}
	scale := float64(dpi) / 96.0
	dip := func(v float64) int {
		return int(math.Round(v * scale))
	}

	h := dip(38)
	if maxHeightPx > 0 && h > maxHeightPx {
		h = maxHeightPx
		if h < dip(24) {
			h = dip(24)
		}
	}

	plan := OverlayLayoutPlan{
		Height:     h,
		ShowNet:    norm.EffectiveShowNet(),
		ShowCpuRam: norm.EffectiveShowCpuRam(),
		CompactAI:  norm.AiQuotaMode == "compact",
	}

	cursor := dip(8)
	hasPrev := false
	gapBeforeDiv := dip(6)
	gapAfterDiv := dip(7)

	if plan.ShowNet {
		plan.NetLeft = cursor
		cursor += dip(58)
		plan.NetRight = cursor
		hasPrev = true
	}

	if plan.ShowCpuRam {
		if hasPrev {
			cursor += gapBeforeDiv
			plan.CpuDivX = cursor
			cursor += gapAfterDiv
		}
		plan.CpuLeft = cursor
		cursor += dip(46)
		plan.CpuRight = cursor
		hasPrev = true
	}

	aiItems := ResolveVisibleAIPlatforms(norm, snap, cycleIndex, preferredPlatform)
	if len(aiItems) > 0 {
		slotDip := 68.0
		if plan.CompactAI {
			slotDip = 60.0
		}
		plan.AISlots = make([]OverlayAISlotLayout, 0, len(aiItems))
		for i, item := range aiItems {
			divX := 0
			if hasPrev {
				if i == 0 {
					cursor += gapBeforeDiv
					divX = cursor
					cursor += gapAfterDiv
				} else {
					cursor += dip(5)
					divX = cursor
					cursor += dip(5)
				}
			}
			left := cursor
			cursor += dip(slotDip + quotaExtraWidth(item))
			plan.AISlots = append(plan.AISlots, OverlayAISlotLayout{
				Quota: item,
				DivX:  divX,
				Left:  left,
				Right: cursor,
			})
			hasPrev = true
		}
	}

	cursor += dip(8)
	if cursor < dip(64) {
		cursor = dip(64)
	}
	plan.Width = cursor
	return plan
}

// 普通百分比已预留三位数字。汇总额度按上下两行中较长的一行扩宽，保留两行的右对齐。
func quotaExtraWidth(item contract.TaskbarAIPlatformQuota) float64 {
	extra := 0
	for _, text := range []string{item.PrimaryText, item.SecondaryText} {
		digits, ok := strings.CutSuffix(text, "%")
		if !ok || len(digits) <= 3 || strings.Trim(digits, "0123456789") != "" {
			continue
		}
		extra = max(extra, len(digits)-3)
	}
	return float64(extra) * 8
}

// OverlayLogicalSize 返回无 AI 快照下的默认逻辑宽高 (DIP)，兼容旧调用与测试。
func OverlayLogicalSize(style string) (w, h int) {
	cfg := contract.TaskbarMonitorConfig{Style: style}
	switch style {
	case "capsule":
		cfg.Surface = "glass"
		cfg.ShowNet = contract.BoolPtr(true)
		cfg.ShowCpuRam = contract.BoolPtr(false)
		cfg.ShowAiQuota = contract.BoolPtr(false)
	case "minimal":
		cfg.Surface = "seamless"
		cfg.ShowNet = contract.BoolPtr(true)
		cfg.ShowCpuRam = contract.BoolPtr(false)
		cfg.ShowAiQuota = contract.BoolPtr(false)
	default:
		cfg.Surface = "seamless"
		cfg.ShowNet = contract.BoolPtr(true)
		cfg.ShowCpuRam = contract.BoolPtr(true)
		cfg.ShowAiQuota = contract.BoolPtr(false)
	}
	p := ComputeOverlayLayoutPlan(cfg, contract.TaskbarAIQuotaSnapshot{}, 0, 96, 0)
	return p.Width, p.Height
}

// ComputeTaskbarOverlayRectWithPlan 根据动态布局计划、任务栏/托盘几何与 DPI 计算物理像素坐标。
func ComputeTaskbarOverlayRectWithPlan(
	cfg contract.TaskbarMonitorConfig,
	dpi int,
	plan OverlayLayoutPlan,
	taskbar OverlayRect,
	tray OverlayRect,
	monitor OverlayRect,
) OverlayRect {
	if dpi <= 0 {
		dpi = 96
	}
	scale := float64(dpi) / 96.0
	dip := func(v int) int {
		return int(math.Round(float64(v) * scale))
	}

	w := plan.Width
	h := plan.Height
	tbH := taskbar.Height()

	var x, y int
	switch cfg.Dock {
	case "floating":
		if cfg.FloatX == 0 && cfg.FloatY == 0 {
			x = monitor.Right - w - dip(20)
			if taskbar.Top > monitor.Top {
				y = taskbar.Top - h - dip(14)
			} else {
				y = monitor.Bottom - h - dip(64)
			}
		} else {
			x = cfg.FloatX
			y = cfg.FloatY
		}
		if monitor.Width() > w {
			if x < monitor.Left {
				x = monitor.Left
			}
			if x+w > monitor.Right {
				x = monitor.Right - w
			}
		}
		if monitor.Height() > h {
			if y < monitor.Top {
				y = monitor.Top
			}
			if y+h > monitor.Bottom {
				y = monitor.Bottom - h
			}
		}
	case "tray-left":
		offset := dip(cfg.OffsetX)
		if offset < dip(6) {
			offset = dip(6)
		}
		if tray.Width() > 0 && tray.Left > taskbar.Left+w {
			x = tray.Left - w - offset
		} else {
			x = taskbar.Right - w - dip(180) - offset
		}
		y = taskbar.Top + (tbH-h)/2
		if taskbar.Width() > w {
			if x < taskbar.Left+dip(4) {
				x = taskbar.Left + dip(4)
			}
			if x+w > taskbar.Right-dip(4) {
				x = taskbar.Right - w - dip(4)
			}
		}
	default: // "left"
		offset := dip(cfg.OffsetX)
		if offset < dip(6) {
			offset = dip(6)
		}
		x = taskbar.Left + offset
		y = taskbar.Top + (tbH-h)/2
		if taskbar.Width() > w && x+w > taskbar.Right-dip(4) {
			x = taskbar.Right - w - dip(4)
		}
	}

	return OverlayRect{
		Left:   x,
		Top:    y,
		Right:  x + w,
		Bottom: y + h,
	}
}

// ComputeTaskbarOverlayRect 兼容包装函数（无 AI 配额快照时使用）。
func ComputeTaskbarOverlayRect(
	cfg contract.TaskbarMonitorConfig,
	dpi int,
	taskbar OverlayRect,
	tray OverlayRect,
	monitor OverlayRect,
) OverlayRect {
	maxH := 0
	if tbH := taskbar.Height(); tbH > 0 {
		scale := float64(dpi) / 96.0
		if scale <= 0 {
			scale = 1
		}
		maxH = tbH - int(math.Round(4*scale))
	}
	plan := ComputeOverlayLayoutPlan(cfg, contract.TaskbarAIQuotaSnapshot{}, 0, dpi, maxH)
	return ComputeTaskbarOverlayRectWithPlan(cfg, dpi, plan, taskbar, tray, monitor)
}

// OverlayHitZone 描述任务栏叠加层中单个可悬停/点击交互分区的局部水平命中区。
type OverlayHitZone struct {
	Kind   string // "" | "net" | "perf" | "ai"
	AISlot int    // Kind=="ai" 时为 0..len(AISlots)-1，否则为 -1
	Left   int
	Right  int
}

// HitTestZone 返回局部横坐标 localX 命中的交互分区（网速 / CPU&RAM / AI 额度槽）。
func (p OverlayLayoutPlan) HitTestZone(localX int) OverlayHitZone {
	for i, s := range p.AISlots {
		if localX >= s.Left-4 && localX <= s.Right+4 {
			return OverlayHitZone{Kind: "ai", AISlot: i, Left: s.Left, Right: s.Right}
		}
	}
	if p.ShowCpuRam && localX >= p.CpuLeft-4 && localX <= p.CpuRight+4 {
		return OverlayHitZone{Kind: "perf", AISlot: -1, Left: p.CpuLeft, Right: p.CpuRight}
	}
	if p.ShowNet && localX >= p.NetLeft-4 && localX <= p.NetRight+4 {
		return OverlayHitZone{Kind: "net", AISlot: -1, Left: p.NetLeft, Right: p.NetRight}
	}
	return OverlayHitZone{AISlot: -1}
}

// HitTestAISlot 返回局部横坐标 localX 命中的 AI 槽位索引（未命中返回 -1）。
func (p OverlayLayoutPlan) HitTestAISlot(localX int) int {
	z := p.HitTestZone(localX)
	if z.Kind == "ai" {
		return z.AISlot
	}
	return -1
}

// FormatCompactSpeedParts 将每秒字节数拆分为数值与单位两部分，便于分列排版与防横向跳动。
func FormatCompactSpeedParts(bytesPerSec float64, unit string) (val, suffix string) {
	if bytesPerSec < 0 || math.IsNaN(bytesPerSec) || math.IsInf(bytesPerSec, 0) {
		bytesPerSec = 0
	}
	if unit == "bits" {
		bps := bytesPerSec * 8
		switch {
		case bps < 1000:
			return fmt.Sprintf("%.0f", bps), "bps"
		case bps < 1000*1000:
			v := bps / 1000
			if v >= 100 {
				return fmt.Sprintf("%.0f", v), "Kbps"
			}
			return fmt.Sprintf("%.1f", v), "Kbps"
		case bps < 1000*1000*1000:
			v := bps / (1000 * 1000)
			if v >= 100 {
				return fmt.Sprintf("%.0f", v), "Mbps"
			}
			return fmt.Sprintf("%.1f", v), "Mbps"
		default:
			return fmt.Sprintf("%.2f", bps/(1000*1000*1000)), "Gbps"
		}
	}

	switch {
	case bytesPerSec < 1024:
		return fmt.Sprintf("%.0f", bytesPerSec), "B/s"
	case bytesPerSec < 1024*1024:
		v := bytesPerSec / 1024
		if v >= 100 {
			return fmt.Sprintf("%.0f", v), "KB/s"
		}
		return fmt.Sprintf("%.1f", v), "KB/s"
	case bytesPerSec < 1024*1024*1024:
		v := bytesPerSec / (1024 * 1024)
		if v >= 100 {
			return fmt.Sprintf("%.0f", v), "MB/s"
		}
		return fmt.Sprintf("%.1f", v), "MB/s"
	default:
		return fmt.Sprintf("%.2f", bytesPerSec/(1024*1024*1024)), "GB/s"
	}
}

// FormatCompactSpeed 将每秒字节数格式化为紧凑网速字符串。
func FormatCompactSpeed(bytesPerSec float64, unit string) string {
	val, suffix := FormatCompactSpeedParts(bytesPerSec, unit)
	return fmt.Sprintf("%4s %s", val, suffix)
}
