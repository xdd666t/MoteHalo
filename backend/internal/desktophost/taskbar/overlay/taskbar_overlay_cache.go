package overlay

import (
	"fmt"
	"image"
	"strings"
	"sync"

	"motehalo/backend/internal/core/contract"
)

// overlayBaseCache 缓存任务栏胶囊的 Layer 0 静态+低频底图（Fluent 底板、悬停高亮、矢量箭头、分割线、
// CPU/RAM 标签与全部 AI 平台 4x4 超采样 SVG 徽标及配额圆环），使每秒网速/CPU/RAM 刷新仅执行一次内存拷贝与 4 组数字重绘。
type overlayBaseCache struct {
	mu  sync.Mutex
	key string
	img *image.RGBA
}

var sharedOverlayBaseCache = &overlayBaseCache{}

func buildOverlayBaseCacheKey(
	w, h, dpi int,
	isLight bool,
	cfg contract.TaskbarMonitorConfig,
	plan OverlayLayoutPlan,
	hasZoneHover bool,
	hoverZone OverlayHitZone,
) string {
	var b strings.Builder
	b.Grow(192)
	fmt.Fprintf(&b, "%dx%d@%d|l=%t|s=%s|d=%s|ct=%t|hz=%t:%s:%d:%d|net=%t:%d|cpu=%t:%d:%d:%d|cmp=%t",
		w, h, dpi, isLight, cfg.EffectiveSurface(), cfg.Dock, cfg.ClickThrough,
		hasZoneHover, hoverZone.Kind, hoverZone.Left, hoverZone.Right,
		plan.ShowNet, plan.NetLeft,
		plan.ShowCpuRam, plan.CpuLeft, plan.CpuRight, plan.CpuDivX,
		plan.CompactAI,
	)
	for _, slot := range plan.AISlots {
		q := slot.Quota
		fmt.Fprintf(&b, "|%d:%d:%d:%s:%s:%s:%s:%s:%d:%s:%s:%d:%s:%t:%t:%s:%s",
			slot.Left, slot.Right, slot.DivX,
			q.Platform, q.ShortName, q.MicroCode, q.GlyphKind, q.BrandColorLight,
			q.PrimaryPct, q.PrimaryLabel, q.PrimaryText,
			q.SecondaryPct, q.SecondaryLabel, q.Unlimited, q.HasAlert,
			q.SecondaryText, q.AccountLabel,
		)
	}
	return b.String()
}

func (c *overlayBaseCache) getOrBuild(key string, buildFn func() *image.RGBA) *image.RGBA {
	c.mu.Lock()
	if c.img != nil && c.key == key {
		base := c.img
		c.mu.Unlock()
		return base
	}
	c.mu.Unlock()

	built := buildFn()

	c.mu.Lock()
	c.key = key
	c.img = built
	c.mu.Unlock()
	return built
}
