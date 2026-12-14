package taskbar

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"

	"mote/backend/internal/core/contract"
)

func clampRadius(r float64, h int) float64 {
	maxR := float64(h)/2 - 1
	if r > maxR {
		return maxR
	}
	if r < 1 {
		return 1
	}
	return r
}

func baselineForCenter(fc font.Face, centerY float64) int {
	ascent := float64(fc.Metrics().Ascent) / 64.0
	if ascent <= 0 {
		ascent = 10
	}
	return int(math.Round(centerY + ascent*0.35))
}

func clampPercent(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func drawVerticalDivider(img *image.RGBA, x, h int, scale float64, col color.NRGBA) {
	pad := int(math.Round(9.0 * scale))
	for y := pad; y < h-pad; y++ {
		blendPixel(img, x, y, col)
	}
}

func drawFluentPlate(img *image.RGBA, x, y, w, h, r float64, surf surfaceColors) {
	if w <= 0 || h <= 0 {
		return
	}
	minX := maxInt(img.Bounds().Min.X, int(math.Floor(x-1)))
	maxX := minInt(img.Bounds().Max.X, int(math.Ceil(x+w+1)))
	minY := maxInt(img.Bounds().Min.Y, int(math.Floor(y-1)))
	maxY := minInt(img.Bounds().Max.Y, int(math.Ceil(y+h+1)))
	cx := x + w/2
	cy := y + h/2
	hx := w/2 - r
	hy := h/2 - r
	for py := minY; py < maxY; py++ {
		t := float64(py-minY) / math.Max(1, float64(maxY-minY-1))
		fill := lerpNRGBA(surf.top, surf.bottom, t)
		for px := minX; px < maxX; px++ {
			fx := math.Abs(float64(px)+0.5-cx) - hx
			fy := math.Abs(float64(py)+0.5-cy) - hy
			dist := math.Hypot(math.Max(fx, 0), math.Max(fy, 0)) + math.Min(math.Max(fx, fy), 0) - r

			cov := clamp01(0.5 - dist)
			if cov <= 0 {
				continue
			}
			c := fill
			c.A = uint8(math.Round(float64(c.A) * cov))
			blendPixel(img, px, py, c)

			borderCov := clamp01(1.0 - math.Abs(dist+0.5))
			if borderCov > 0 {
				bc := surf.border
				if float64(py) < y+2.0 {
					bc = lerpNRGBA(surf.topSheen, surf.border, 0.55)
				}
				bc.A = uint8(math.Round(float64(bc.A) * borderCov))
				blendPixel(img, px, py, bc)
			}
		}
	}
}

// drawMiniQuotaRing 使用解析 SDF 与平滑圆头端帽绘制任意 DPI 无锯齿的 360° 矢量微圆环。
func drawMiniQuotaRing(
	img *image.RGBA,
	cx, cy, r, stroke float64,
	pct int,
	unlimited bool,
	fillCol, trackCol color.NRGBA,
) {
	hs := stroke / 2.0
	outer := r + hs + 1.5
	minX := maxInt(img.Bounds().Min.X, int(math.Floor(cx-outer)))
	maxX := minInt(img.Bounds().Max.X, int(math.Ceil(cx+outer)))
	minY := maxInt(img.Bounds().Min.Y, int(math.Floor(cy-outer)))
	maxY := minInt(img.Bounds().Max.Y, int(math.Ceil(cy+outer)))

	var ratio float64
	switch {
	case unlimited:
		ratio = 1.0
	case pct < 0:
		ratio = 0.0
	case pct > 100:
		ratio = 1.0
	default:
		ratio = float64(pct) / 100.0
	}
	sweep := 2 * math.Pi * ratio
	startCapX, startCapY := cx, cy-r
	endCapX, endCapY := cx+r*math.Sin(sweep), cy-r*math.Cos(sweep)

	for py := minY; py < maxY; py++ {
		dy := float64(py) + 0.5 - cy
		for px := minX; px < maxX; px++ {
			dx := float64(px) + 0.5 - cx
			d := math.Hypot(dx, dy)
			ringCov := clamp01(0.5 - (math.Abs(d-r) - hs))
			if ringCov > 0 {
				tc := trackCol
				tc.A = uint8(math.Round(float64(tc.A) * ringCov))
				blendPixel(img, px, py, tc)
			}
			if ratio <= 0.005 {
				continue
			}

			var arcCov float64
			if ratio >= 0.995 {
				arcCov = ringCov
			} else {
				ang := math.Atan2(dx, -dy)
				if ang < 0 {
					ang += 2 * math.Pi
				}
				if ang <= sweep {
					arcCov = ringCov
				}
				// 起止圆头端帽 SDF，彻底消除任意角度边界锯齿
				c1 := clamp01(0.5 - (math.Hypot(float64(px)+0.5-startCapX, float64(py)+0.5-startCapY) - hs))
				c2 := clamp01(0.5 - (math.Hypot(float64(px)+0.5-endCapX, float64(py)+0.5-endCapY) - hs))
				if c1 > arcCov {
					arcCov = c1
				}
				if c2 > arcCov {
					arcCov = c2
				}
			}
			if arcCov > 0 {
				fc := fillCol
				fc.A = uint8(math.Round(float64(fc.A) * arcCov))
				blendPixel(img, px, py, fc)
			}
		}
	}
}

func drawFilledCircle(img *image.RGBA, cx, cy, r float64, col color.NRGBA) {
	outer := r + 1.2
	minX := maxInt(img.Bounds().Min.X, int(math.Floor(cx-outer)))
	maxX := minInt(img.Bounds().Max.X, int(math.Ceil(cx+outer)))
	minY := maxInt(img.Bounds().Min.Y, int(math.Floor(cy-outer)))
	maxY := minInt(img.Bounds().Max.Y, int(math.Ceil(cy+outer)))
	for py := minY; py < maxY; py++ {
		dy := float64(py) + 0.5 - cy
		for px := minX; px < maxX; px++ {
			dx := float64(px) + 0.5 - cx
			cov := clamp01(0.5 - (math.Hypot(dx, dy) - r))
			if cov <= 0 {
				continue
			}
			c := col
			c.A = uint8(math.Round(float64(c.A) * cov))
			blendPixel(img, px, py, c)
		}
	}
}

func drawRoundedRectFill(img *image.RGBA, x, y, w, h, r float64, col color.NRGBA) {
	if w <= 0 || h <= 0 {
		return
	}
	if r > w/2 {
		r = w / 2
	}
	if r > h/2 {
		r = h / 2
	}
	minX := maxInt(img.Bounds().Min.X, int(math.Floor(x-1)))
	maxX := minInt(img.Bounds().Max.X, int(math.Ceil(x+w+1)))
	minY := maxInt(img.Bounds().Min.Y, int(math.Floor(y-1)))
	maxY := minInt(img.Bounds().Max.Y, int(math.Ceil(y+h+1)))
	cx := x + w/2
	cy := y + h/2
	hx := w/2 - r
	hy := h/2 - r
	for py := minY; py < maxY; py++ {
		for px := minX; px < maxX; px++ {
			fx := math.Abs(float64(px)+0.5-cx) - hx
			fy := math.Abs(float64(py)+0.5-cy) - hy
			dist := math.Hypot(math.Max(fx, 0), math.Max(fy, 0)) + math.Min(math.Max(fx, fy), 0) - r
			cov := clamp01(0.5 - dist)
			if cov <= 0 {
				continue
			}
			c := col
			c.A = uint8(math.Round(float64(c.A) * cov))
			blendPixel(img, px, py, c)
		}
	}
}

func drawSlenderArrowUp(img *image.RGBA, cx, cy, height, scale float64, col color.NRGBA) {
	b := img.Bounds()
	ras := vector.NewRasterizer(b.Dx(), b.Dy())
	top := float32(cy - height*0.50)
	bot := float32(cy + height*0.50)
	mid := float32(cx)
	headW := float32(2.65 * scale)
	headH := float32(2.75 * scale)
	stemHalf := float32(math.Max(0.55, 0.62*scale))

	ras.MoveTo(mid, top)
	ras.LineTo(mid+headW, top+headH)
	ras.LineTo(mid+stemHalf, top+headH)
	ras.LineTo(mid+stemHalf, bot)
	ras.LineTo(mid-stemHalf, bot)
	ras.LineTo(mid-stemHalf, top+headH)
	ras.LineTo(mid-headW, top+headH)
	ras.ClosePath()
	ras.Draw(img, b, image.NewUniform(col), image.Point{})
}

func drawSlenderArrowDown(img *image.RGBA, cx, cy, height, scale float64, col color.NRGBA) {
	b := img.Bounds()
	ras := vector.NewRasterizer(b.Dx(), b.Dy())
	top := float32(cy - height*0.50)
	bot := float32(cy + height*0.50)
	mid := float32(cx)
	headW := float32(2.65 * scale)
	headH := float32(2.75 * scale)
	stemHalf := float32(math.Max(0.55, 0.62*scale))

	ras.MoveTo(mid-stemHalf, top)
	ras.LineTo(mid+stemHalf, top)
	ras.LineTo(mid+stemHalf, bot-headH)
	ras.LineTo(mid+headW, bot-headH)
	ras.LineTo(mid, bot)
	ras.LineTo(mid-headW, bot-headH)
	ras.LineTo(mid-stemHalf, bot-headH)
	ras.ClosePath()
	ras.Draw(img, b, image.NewUniform(col), image.Point{})
}

func drawMiniChevronDown(img *image.RGBA, cx, cy, size, scale float64, col color.NRGBA) {
	b := img.Bounds()
	ras := vector.NewRasterizer(b.Dx(), b.Dy())
	hw := float32(size * 0.85)
	hh := float32(size * 0.45)
	t := float32(math.Max(0.8, 0.9*scale))
	mid := float32(cx)
	top := float32(cy) - hh*0.5
	bot := float32(cy) + hh*0.8

	ras.MoveTo(mid-hw, top)
	ras.LineTo(mid, bot)
	ras.LineTo(mid+hw, top)
	ras.LineTo(mid+hw, top+t)
	ras.LineTo(mid, bot+t)
	ras.LineTo(mid-hw, top+t)
	ras.ClosePath()
	ras.Draw(img, b, image.NewUniform(col), image.Point{})
}

func drawTextLeft(img *image.RGBA, fc font.Face, text string, x, baseline int, col color.NRGBA) {
	d := &font.Drawer{
		Dst:  img,
		Src:  image.NewUniform(col),
		Face: fc,
		Dot:  fixed.P(x, baseline),
	}
	d.DrawString(text)
}

func drawTextRight(img *image.RGBA, fc font.Face, text string, minLeft, rightEdge, baseline int, col color.NRGBA) {
	adv := font.MeasureString(fc, text).Round()
	x := rightEdge - adv
	if x < minLeft {
		x = minLeft
	}
	drawTextLeft(img, fc, text, x, baseline, col)
}

func drawTextCentered(img *image.RGBA, fc font.Face, text string, cx float64, baseline int, col color.NRGBA) {
	adv := float64(font.MeasureString(fc, text)) / 64.0
	x := int(math.Round(cx - adv/2.0))
	drawTextLeft(img, fc, text, x, baseline, col)
}

func platformMicroCodeForQuota(q contract.TaskbarAIPlatformQuota) string {
	if code := strings.ToUpper(strings.TrimSpace(q.MicroCode)); code != "" {
		if len(code) > 2 {
			return code[:2]
		}
		return code
	}
	src := strings.TrimSpace(q.ShortName)
	if src == "" {
		src = strings.TrimSpace(q.Platform)
	}
	var ascii []byte
	for i := 0; i < len(src) && len(ascii) < 2; i++ {
		c := src[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
			ascii = append(ascii, c)
		}
	}
	if len(ascii) > 0 {
		return strings.ToUpper(string(ascii))
	}
	return "AI"
}

func sanitizeOverlayText(text string) string {
	if text == "" {
		return ""
	}
	out := make([]rune, 0, len(text))
	for _, r := range text {
		// Segoe UI 稳定覆盖 ASCII 与常见标点/省略号，过滤 CJK 避免出现豆腐块 []
		if (r >= 0x20 && r <= 0x7E) || r == '…' || r == '·' {
			out = append(out, r)
		}
	}
	return string(out)
}

func truncateTextToWidth(fc font.Face, text string, maxW int) string {
	text = sanitizeOverlayText(text)
	if maxW <= 8 || text == "" {
		return ""
	}
	if font.MeasureString(fc, text).Round() <= maxW {
		return text
	}
	runes := []rune(text)
	for n := len(runes) - 1; n > 0; n-- {
		cand := string(runes[:n]) + "…"
		if font.MeasureString(fc, cand).Round() <= maxW {
			return cand
		}
	}
	return ""
}

func lerpNRGBA(a, b color.NRGBA, t float64) color.NRGBA {
	t = clamp01(t)
	lerp := func(x, y uint8) uint8 {
		return uint8(math.Round(float64(x)*(1-t) + float64(y)*t))
	}
	return color.NRGBA{
		R: lerp(a.R, b.R),
		G: lerp(a.G, b.G),
		B: lerp(a.B, b.B),
		A: lerp(a.A, b.A),
	}
}

func blendPixel(img *image.RGBA, x, y int, src color.NRGBA) {
	if !image.Pt(x, y).In(img.Bounds()) || src.A == 0 {
		return
	}
	off := img.PixOffset(x, y)
	sa := float64(src.A) / 255.0
	sr := float64(src.R) * sa
	sg := float64(src.G) * sa
	sb := float64(src.B) * sa

	inv := 1.0 - sa
	dr := float64(img.Pix[off+0])
	dg := float64(img.Pix[off+1])
	db := float64(img.Pix[off+2])
	da := float64(img.Pix[off+3])

	img.Pix[off+0] = clampByte(sr + dr*inv)
	img.Pix[off+1] = clampByte(sg + dg*inv)
	img.Pix[off+2] = clampByte(sb + db*inv)
	img.Pix[off+3] = clampByte(float64(src.A) + da*inv)
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func clampByte(v float64) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(math.Round(v))
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// rgbaToPremultipliedBGRA 将 image.RGBA (已预乘 Alpha) 复制为 Win32 UpdateLayeredWindow 所需的 BGRA 字节序列。
func rgbaToPremultipliedBGRA(img *image.RGBA, dst []byte) {
	src := img.Pix
	n := len(src)
	if len(dst) < n {
		n = len(dst)
	}
	for i := 0; i+3 < n; i += 4 {
		dst[i+0] = src[i+2] // B
		dst[i+1] = src[i+1] // G
		dst[i+2] = src[i+0] // R
		dst[i+3] = src[i+3] // A
	}
}

var _ = draw.Over
