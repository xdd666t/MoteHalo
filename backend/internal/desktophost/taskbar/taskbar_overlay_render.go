package taskbar

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/font/opentype"

	"mote/backend/internal/core/contract"
)

type overlayFontCache struct {
	once    sync.Once
	semi    *opentype.Font
	regular *opentype.Font
	mu      sync.Mutex
	faces   map[string]font.Face
}

var sharedOverlayFonts = &overlayFontCache{
	faces: make(map[string]font.Face),
}

func (c *overlayFontCache) loadOnce() {
	c.once.Do(func() {
		winDir := os.Getenv("SystemRoot")
		if winDir == "" {
			winDir = `C:\Windows`
		}
		fontsDir := filepath.Join(winDir, "Fonts")
		semiCandidates := []string{
			filepath.Join(fontsDir, "seguisb.ttf"),
			filepath.Join(fontsDir, "segoeuib.ttf"),
			filepath.Join(fontsDir, "segoeui.ttf"),
			filepath.Join(fontsDir, "arialbd.ttf"),
		}
		regCandidates := []string{
			filepath.Join(fontsDir, "segoeui.ttf"),
			filepath.Join(fontsDir, "seguisb.ttf"),
			filepath.Join(fontsDir, "arial.ttf"),
		}
		for _, p := range semiCandidates {
			if raw, err := os.ReadFile(p); err == nil {
				if parsed, pErr := opentype.Parse(raw); pErr == nil {
					c.semi = parsed
					break
				}
			}
		}
		for _, p := range regCandidates {
			if raw, err := os.ReadFile(p); err == nil {
				if parsed, pErr := opentype.Parse(raw); pErr == nil {
					c.regular = parsed
					break
				}
			}
		}
		if c.regular == nil {
			c.regular = c.semi
		}
		if c.semi == nil {
			c.semi = c.regular
		}
	})
}

func (c *overlayFontCache) face(semi bool, sizePt float64, dpi int) font.Face {
	c.loadOnce()
	f := c.regular
	if semi {
		f = c.semi
	}
	if f == nil {
		return basicfont.Face7x13
	}
	if dpi <= 0 {
		dpi = 96
	}
	key := fmt.Sprintf("%v:%.2f:%d", semi, sizePt, dpi)
	c.mu.Lock()
	defer c.mu.Unlock()
	if cached, ok := c.faces[key]; ok {
		return cached
	}
	fc, err := opentype.NewFace(f, &opentype.FaceOptions{
		Size:    sizePt,
		DPI:     float64(dpi),
		Hinting: font.HintingFull,
	})
	if err != nil {
		return basicfont.Face7x13
	}
	c.faces[key] = fc
	return fc
}

type surfaceColors struct {
	top      color.NRGBA
	bottom   color.NRGBA
	border   color.NRGBA
	topSheen color.NRGBA
}

type overlayPalette struct {
	slotHover     surfaceColors
	glassPlate    surfaceColors
	floatingPlate surfaceColors
	divider       color.NRGBA
	textMain      color.NRGBA
	textUnit      color.NRGBA
	textLabel     color.NRGBA
	upAccent      color.NRGBA
	downAccent    color.NRGBA
	ringTrack     color.NRGBA
	ringHealthy   color.NRGBA
	ringWarn      color.NRGBA
	ringCritical  color.NRGBA
	ringUnlimited color.NRGBA
	heatWarn      color.NRGBA
	heatHigh      color.NRGBA
}

// resolveOverlayPalette 采用 Windows 11 Fluent 中性半透明墨色体系：
// 次级文字、分隔线与圆环轨道全部使用中性黑白 Alpha 混合，自动吸收任意暖色/冷色/深色任务栏底色。
func resolveOverlayPalette(light bool) overlayPalette {
	if light {
		return overlayPalette{
			slotHover: surfaceColors{
				top:      color.NRGBA{255, 255, 255, 138},
				bottom:   color.NRGBA{255, 255, 255, 108},
				border:   color.NRGBA{0, 0, 0, 20},
				topSheen: color.NRGBA{255, 255, 255, 185},
			},
			glassPlate: surfaceColors{
				top:      color.NRGBA{255, 255, 255, 88},
				bottom:   color.NRGBA{255, 255, 255, 62},
				border:   color.NRGBA{0, 0, 0, 18},
				topSheen: color.NRGBA{255, 255, 255, 148},
			},
			floatingPlate: surfaceColors{
				top:      color.NRGBA{251, 252, 254, 232},
				bottom:   color.NRGBA{242, 245, 250, 224},
				border:   color.NRGBA{0, 0, 0, 26},
				topSheen: color.NRGBA{255, 255, 255, 215},
			},
			divider:       color.NRGBA{0, 0, 0, 26},
			textMain:      color.NRGBA{18, 20, 24, 242},
			textUnit:      color.NRGBA{18, 20, 24, 150},
			textLabel:     color.NRGBA{18, 20, 24, 148},
			upAccent:      color.NRGBA{79, 98, 216, 230},
			downAccent:    color.NRGBA{13, 138, 104, 234},
			ringTrack:     color.NRGBA{0, 0, 0, 28},
			ringHealthy:   color.NRGBA{13, 148, 106, 238},
			ringWarn:      color.NRGBA{202, 122, 0, 242},
			ringCritical:  color.NRGBA{202, 46, 32, 244},
			ringUnlimited: color.NRGBA{0, 103, 192, 238},
			heatWarn:      color.NRGBA{190, 108, 0, 242},
			heatHigh:      color.NRGBA{196, 43, 28, 245},
		}
	}
	return overlayPalette{
		slotHover: surfaceColors{
			top:      color.NRGBA{255, 255, 255, 34},
			bottom:   color.NRGBA{255, 255, 255, 22},
			border:   color.NRGBA{255, 255, 255, 34},
			topSheen: color.NRGBA{255, 255, 255, 58},
		},
		glassPlate: surfaceColors{
			top:      color.NRGBA{255, 255, 255, 22},
			bottom:   color.NRGBA{255, 255, 255, 13},
			border:   color.NRGBA{255, 255, 255, 26},
			topSheen: color.NRGBA{255, 255, 255, 44},
		},
		floatingPlate: surfaceColors{
			top:      color.NRGBA{32, 36, 44, 228},
			bottom:   color.NRGBA{24, 27, 34, 222},
			border:   color.NRGBA{255, 255, 255, 34},
			topSheen: color.NRGBA{255, 255, 255, 52},
		},
		divider:       color.NRGBA{255, 255, 255, 32},
		textMain:      color.NRGBA{255, 255, 255, 244},
		textUnit:      color.NRGBA{255, 255, 255, 156},
		textLabel:     color.NRGBA{255, 255, 255, 154},
		upAccent:      color.NRGBA{142, 154, 255, 238},
		downAccent:    color.NRGBA{52, 211, 153, 238},
		ringTrack:     color.NRGBA{255, 255, 255, 38},
		ringHealthy:   color.NRGBA{52, 211, 153, 242},
		ringWarn:      color.NRGBA{251, 191, 36, 244},
		ringCritical:  color.NRGBA{255, 123, 114, 246},
		ringUnlimited: color.NRGBA{96, 205, 255, 242},
		heatWarn:      color.NRGBA{252, 211, 77, 244},
		heatHigh:      color.NRGBA{255, 123, 114, 246},
	}
}

func parseHexColorNRGBA(hex string, alpha uint8) (color.NRGBA, bool) {
	s := strings.TrimPrefix(strings.TrimSpace(hex), "#")
	if len(s) != 6 {
		return color.NRGBA{}, false
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return color.NRGBA{}, false
	}
	return color.NRGBA{
		R: uint8((v >> 16) & 0xFF),
		G: uint8((v >> 8) & 0xFF),
		B: uint8(v & 0xFF),
		A: alpha,
	}, true
}

func platformBrandDotColorForQuota(q contract.TaskbarAIPlatformQuota, light bool) color.NRGBA {
	if light {
		if c, ok := parseHexColorNRGBA(q.BrandColorLight, 240); ok {
			return c
		}
		return color.NRGBA{0, 103, 192, 235}
	}
	if c, ok := parseHexColorNRGBA(q.BrandColorDark, 245); ok {
		return c
	}
	return color.NRGBA{96, 205, 255, 240}
}

// RenderTaskbarOverlayRGBA 兼容渲染入口（默认无 AI 快照、静息态）。
func RenderTaskbarOverlayRGBA(
	w, h, dpi int,
	cfg contract.TaskbarMonitorConfig,
	sample contract.SystemMetricsSample,
	systemLightTheme bool,
) *image.RGBA {
	plan := ComputeOverlayLayoutPlan(cfg, contract.TaskbarAIQuotaSnapshot{}, 0, dpi, h)
	plan.Width = w
	plan.Height = h
	return RenderTaskbarOverlayComposite(plan, dpi, cfg, sample, systemLightTheme, false, -1)
}

// RenderTaskbarOverlayComposite 按动态多模块布局、悬停分区与实时 AI 额度渲染预乘 Alpha 位图。
// 兼容旧调用签名：hoverAISlot >= 0 时自动构造对应 AI 分区高亮。
func RenderTaskbarOverlayComposite(
	plan OverlayLayoutPlan,
	dpi int,
	cfg contract.TaskbarMonitorConfig,
	sample contract.SystemMetricsSample,
	systemLightTheme bool,
	hovered bool,
	hoverAISlot int,
) *image.RGBA {
	zone := OverlayHitZone{AISlot: -1}
	if hovered && hoverAISlot >= 0 && hoverAISlot < len(plan.AISlots) {
		slot := plan.AISlots[hoverAISlot]
		zone = OverlayHitZone{Kind: "ai", AISlot: hoverAISlot, Left: slot.Left, Right: slot.Right}
	}
	return RenderTaskbarOverlayWithZone(plan, dpi, cfg, sample, systemLightTheme, hovered, zone)
}

// RenderTaskbarOverlayWithZone 按三区独立悬停态（网速 / CPU&RAM / AI 槽）渲染任务栏预乘 Alpha 位图。
func RenderTaskbarOverlayWithZone(
	plan OverlayLayoutPlan,
	dpi int,
	cfg contract.TaskbarMonitorConfig,
	sample contract.SystemMetricsSample,
	systemLightTheme bool,
	hovered bool,
	hoverZone OverlayHitZone,
) *image.RGBA {
	w, h := plan.Width, plan.Height
	if w < 16 {
		w = 16
	}
	if h < 16 {
		h = 16
	}
	if dpi <= 0 {
		dpi = 96
	}
	scale := float64(dpi) / 96.0
	px := func(v float64) float64 { return v * scale }

	isLight := systemLightTheme
	switch cfg.Theme {
	case "light":
		isLight = true
	case "dark":
		isLight = false
	}
	pal := resolveOverlayPalette(isLight)
	hasZoneHover := hovered && hoverZone.Kind != "" && hoverZone.Right > hoverZone.Left

	speedValFace := sharedOverlayFonts.face(true, 8.4, dpi)
	speedUnitFace := sharedOverlayFonts.face(false, 7.0, dpi)
	labelFace := sharedOverlayFonts.face(false, 7.0, dpi)
	pctFace := sharedOverlayFonts.face(true, 8.2, dpi)
	aiSubFace := sharedOverlayFonts.face(false, 6.9, dpi)
	microTagFace := sharedOverlayFonts.face(true, 6.1, dpi)

	row1Center := float64(h) * 0.335
	row2Center := float64(h) * 0.675
	topSpeedBase := baselineForCenter(speedValFace, row1Center)
	botSpeedBase := baselineForCenter(speedValFace, row2Center)
	topLabelBase := baselineForCenter(labelFace, row1Center)
	botLabelBase := baselineForCenter(labelFace, row2Center)
	topPctBase := baselineForCenter(pctFace, row1Center)
	botPctBase := baselineForCenter(pctFace, row2Center)
	botAISubBase := baselineForCenter(aiSubFace, row2Center)
	botMicroTagBase := baselineForCenter(microTagFace, row2Center)

	baseKey := buildOverlayBaseCacheKey(w, h, dpi, isLight, cfg, plan, hasZoneHover, hoverZone)
	baseLayer := sharedOverlayBaseCache.getOrBuild(baseKey, func() *image.RGBA {
		base := image.NewRGBA(image.Rect(0, 0, w, h))

		// Layer 0.1 整体背景材质与分区独立悬停底板
		surface := cfg.EffectiveSurface()
		if cfg.Dock == "floating" {
			radius := clampRadius(px(8.0), h)
			drawFluentPlate(base, 0.5, 0.5, float64(w)-1.0, float64(h)-1.0, radius, pal.floatingPlate)
		} else if surface == "glass" {
			radius := clampRadius(px(6.0), h)
			drawFluentPlate(base, 0.5, 0.5, float64(w)-1.0, float64(h)-1.0, radius, pal.glassPlate)
		} else if !cfg.ClickThrough {
			radius := clampRadius(px(5.0), h)
			drawRoundedRectFill(base, 0.5, 0.5, float64(w)-1.0, float64(h)-1.0, radius, color.NRGBA{0, 0, 0, 1})
		}

		if hasZoneHover {
			padX := px(3.5)
			padY := px(2.0)
			sx := math.Max(1.0, float64(hoverZone.Left)-padX)
			sr := math.Min(float64(w)-1.0, float64(hoverZone.Right)+padX)
			if sr > sx+4 {
				drawFluentPlate(base, sx, padY, sr-sx, float64(h)-padY*2, clampRadius(px(5.0), h), pal.slotHover)
			}
		}

		// Layer 0.2 静态网速矢量箭头
		if plan.ShowNet {
			arrowX := math.Floor(float64(plan.NetLeft)+px(4.5)) + 0.5
			arrowH := px(6.8)
			drawSlenderArrowUp(base, arrowX, row1Center, arrowH, scale, pal.upAccent)
			drawSlenderArrowDown(base, arrowX, row2Center, arrowH, scale, pal.downAccent)
		}

		// Layer 0.3 静态 CPU/RAM 分割线与文字标签
		if plan.ShowCpuRam {
			if plan.CpuDivX > 0 {
				drawVerticalDivider(base, plan.CpuDivX, h, scale, pal.divider)
			}
			drawTextLeft(base, labelFace, "CPU", plan.CpuLeft, topLabelBase, pal.textLabel)
			drawTextLeft(base, labelFace, "RAM", plan.CpuLeft, botLabelBase, pal.textLabel)
		}

		// Layer 0.4 低频 AI 额度圆环、4x4 超采样 SVG 徽标与文字（仅在配额/布局/主题变化时重绘）
		for _, slot := range plan.AISlots {
			if slot.DivX > 0 {
				drawVerticalDivider(base, slot.DivX, h, scale, pal.divider)
			}
			q := slot.Quota
			brandCol := platformBrandDotColorForQuota(q, isLight)
			ringCol := resolveQuotaRingColor(q, pal)

			textLeft := slot.Left
			if !plan.CompactAI {
				ringCx := float64(slot.Left) + px(10.2)
				ringCy := float64(h) * 0.50
				ringR := px(8.8)
				ringStroke := math.Max(1.6, px(1.85))
				drawMiniQuotaRing(base, ringCx, ringCy, ringR, ringStroke, q.PrimaryPct, q.Unlimited, ringCol, pal.ringTrack)
				drawPlatformVectorGlyph(base, q, ringCx, ringCy, px(4.3), scale, brandCol)
				textLeft = slot.Left + int(math.Round(px(23.5)))
			} else {
				glyphCx := float64(slot.Left) + px(6.8)
				drawPlatformVectorGlyph(base, q, glyphCx, row1Center, px(3.85), scale, brandCol)
				tagCol := brandCol
				tagCol.A = clampByte(float64(brandCol.A) * 0.85)
				drawTextCentered(base, microTagFace, platformMicroCodeForQuota(q), glyphCx, botMicroTagBase, tagCol)
				textLeft = slot.Left + int(math.Round(px(17.5)))
			}

			rightEdge := slot.Right
			valMinLeft := textLeft + int(math.Round(px(15.0)))

			pLabel := sanitizeOverlayText(q.PrimaryLabel)
			if pLabel == "" {
				pLabel = sanitizeOverlayText(q.ShortName)
			}
			pText := sanitizeOverlayText(q.PrimaryText)
			if pText == "" {
				pText = "--"
			}
			drawTextLeft(base, labelFace, pLabel, textLeft, topLabelBase, pal.textLabel)
			pValCol := resolveQuotaValueInk(q.PrimaryPct, q.Unlimited, q.HasAlert, pal)
			drawTextRight(base, pctFace, pText, valMinLeft, rightEdge, topPctBase, pValCol)

			sLabel := sanitizeOverlayText(q.SecondaryLabel)
			sText := sanitizeOverlayText(q.SecondaryText)
			if sText == "" {
				sText = sanitizeOverlayText(q.AccountLabel)
			}
			if sText == "" {
				sText = sanitizeOverlayText(q.PlanBadge)
			}
			if sLabel != "" {
				drawTextLeft(base, labelFace, sLabel, textLeft, botLabelBase, pal.textLabel)
				sValCol := pal.textUnit
				sFace := aiSubFace
				if q.SecondaryPct >= 0 {
					sFace = pctFace
					sValCol = resolveQuotaValueInk(q.SecondaryPct, false, q.SecondaryPct < 20, pal)
				}
				drawTextRight(base, sFace, truncateTextToWidth(sFace, sText, rightEdge-valMinLeft+4), valMinLeft, rightEdge, botPctBase, sValCol)
			} else if sText != "" {
				sub := truncateTextToWidth(aiSubFace, sText, rightEdge-textLeft)
				drawTextRight(base, aiSubFace, sub, textLeft, rightEdge, botAISubBase, pal.textUnit)
			}
		}
		return base
	})

	// Layer 1：拷贝静态底板像素后仅重绘每秒动态数值（网速 + CPU/RAM 百分比）
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	copy(img.Pix, baseLayer.Pix)

	if plan.ShowNet {
		upVal, upUnit := FormatCompactSpeedParts(sample.UploadBps, cfg.Unit)
		downVal, downUnit := FormatCompactSpeedParts(sample.DownloadBps, cfg.Unit)
		valMinLeft := plan.NetLeft + int(math.Round(px(10.0)))
		valRight := plan.NetLeft + int(math.Round(px(35.0)))
		unitLeft := plan.NetLeft + int(math.Round(px(37.5)))

		drawTextRight(img, speedValFace, upVal, valMinLeft, valRight, topSpeedBase, pal.textMain)
		drawTextLeft(img, speedUnitFace, upUnit, unitLeft, topSpeedBase, pal.textUnit)
		drawTextRight(img, speedValFace, downVal, valMinLeft, valRight, botSpeedBase, pal.textMain)
		drawTextLeft(img, speedUnitFace, downUnit, unitLeft, botSpeedBase, pal.textUnit)
	}

	if plan.ShowCpuRam {
		cpuPct := clampPercent(sample.CPUPercent)
		memPct := clampPercent(sample.MemPercent)
		cpuCol := resolveHeatInk(cpuPct, pal)
		memCol := resolveHeatInk(memPct, pal)

		drawTextRight(img, pctFace, fmt.Sprintf("%d%%", int(math.Round(cpuPct))), plan.CpuLeft+int(math.Round(px(21))), plan.CpuRight, topPctBase, cpuCol)
		drawTextRight(img, pctFace, fmt.Sprintf("%d%%", int(math.Round(memPct))), plan.CpuLeft+int(math.Round(px(21))), plan.CpuRight, botPctBase, memCol)
	}

	return img
}

func resolveQuotaValueInk(pct int, unlimited bool, alert bool, pal overlayPalette) color.NRGBA {
	if unlimited {
		return pal.textMain
	}
	if alert || (pct >= 0 && pct < 20) {
		return pal.ringCritical
	}
	if pct >= 0 && pct < 45 {
		return pal.heatWarn
	}
	return pal.textMain
}

func resolveHeatInk(pct float64, pal overlayPalette) color.NRGBA {
	if pct >= 88 {
		return pal.heatHigh
	}
	if pct >= 70 {
		return pal.heatWarn
	}
	return pal.textMain
}

func resolveQuotaRingColor(q contract.TaskbarAIPlatformQuota, pal overlayPalette) color.NRGBA {
	if q.Unlimited {
		return pal.ringUnlimited
	}
	if q.PrimaryPct < 0 {
		return pal.ringUnlimited
	}
	if q.PrimaryPct < 20 || q.HasAlert {
		return pal.ringCritical
	}
	if q.PrimaryPct < 45 {
		return pal.ringWarn
	}
	return pal.ringHealthy
}
