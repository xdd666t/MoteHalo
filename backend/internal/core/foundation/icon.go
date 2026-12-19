package foundation

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"sync"
)

var (
	iconPNG64Once  sync.Once
	iconPNG64Data  []byte
	iconPNG256Once sync.Once
	iconPNG256Data []byte
)

// RenderAppIconImage 生成抗锯齿高清 MoteHalo 品牌圆角图标 NRGBA 位图（四角透明无白底）。
func RenderAppIconImage(size int) *image.NRGBA {
	if size < 16 {
		size = 64
	}
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	fSize := float64(size)
	half := fSize / 2.0
	radius := fSize * 0.23
	boxHalf := fSize * 0.45

	// 几何 M 棱镜双翼折线坐标（归一化到 [-1, 1]）
	segs := [][4]float64{
		{-0.46, 0.40, -0.46, -0.38}, // 左竖柱
		{-0.46, -0.38, 0.00, 0.08},  // 左斜翼
		{0.00, 0.08, 0.46, -0.38},   // 右斜翼
		{0.46, -0.38, 0.46, 0.40},   // 右竖柱
	}
	strokeHalf := 0.115

	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			px := float64(x) + 0.5 - half
			py := float64(y) + 0.5 - half

			// 1. 圆角超椭圆外框 SDF
			dx := math.Abs(px) - (boxHalf - radius)
			dy := math.Abs(py) - (boxHalf - radius)
			outside := math.Hypot(math.Max(dx, 0), math.Max(dy, 0)) + math.Min(math.Max(dx, dy), 0) - radius
			bgAlpha := clamp01(0.5 - outside)
			if bgAlpha <= 0 {
				continue
			}

			// 2. 深空冷蓝渐变底色 (#1E3A8A -> #2563EB -> #0F172A)
			t := clamp01((float64(x)+float64(y))/(2.0*fSize)*1.1 - 0.05)
			r := lerp(37, 15, t)
			g := lerp(99, 23, t)
			b := lerp(235, 42, t)

			// 微妙顶部玻璃高光
			topGlow := clamp01(1.0 - float64(y)/(fSize*0.55))
			r = clamp255(r + topGlow*28)
			g = clamp255(g + topGlow*42)
			b = clamp255(b + topGlow*55)

			// 3. 白色锐利 M 几何标志
			nx := px / boxHalf
			ny := py / boxHalf
			minDist := 1e9
			for _, seg := range segs {
				d := distPointToSegment(nx, ny, seg[0], seg[1], seg[2], seg[3])
				if d < minDist {
					minDist = d
				}
			}
			// 顶部悬浮微尘光点（MoteHalo 意象）
			dotDist := math.Hypot(nx-0.0, ny-(-0.46)) - 0.095
			glyphDistPx := (minDist - strokeHalf) * boxHalf
			dotDistPx := dotDist * boxHalf
			glyphAlpha := math.Max(clamp01(0.65-glyphDistPx), clamp01(0.65-dotDistPx))

			if glyphAlpha > 0 {
				// 顶部光点用冰青高光 (#67E8F9)，主体用纯白
				gr, gg, gb := 255.0, 255.0, 255.0
				if dotDistPx < glyphDistPx {
					gr, gg, gb = 103.0, 232.0, 249.0
				}
				r = lerp(r, gr, glyphAlpha)
				g = lerp(g, gg, glyphAlpha)
				b = lerp(b, gb, glyphAlpha)
			}

			img.SetNRGBA(x, y, color.NRGBA{
				R: uint8(clamp255(r)),
				G: uint8(clamp255(g)),
				B: uint8(clamp255(b)),
				A: uint8(clamp255(bgAlpha * 255.0)),
			})
		}
	}

	return img
}

// BuildAppIconPNG 动态生成抗锯齿高清 MoteHalo 品牌圆角图标 PNG（64/256 常用尺寸自动缓存）。
func BuildAppIconPNG(size int) []byte {
	switch size {
	case 64:
		iconPNG64Once.Do(func() {
			iconPNG64Data = encodeAppIconPNG(64)
		})
		return iconPNG64Data
	case 256, 0:
		iconPNG256Once.Do(func() {
			iconPNG256Data = encodeAppIconPNG(256)
		})
		return iconPNG256Data
	default:
		return encodeAppIconPNG(size)
	}
}

func encodeAppIconPNG(size int) []byte {
	var buf bytes.Buffer
	_ = png.Encode(&buf, RenderAppIconImage(size))
	return buf.Bytes()
}

func distPointToSegment(px, py, ax, ay, bx, by float64) float64 {
	vx, vy := bx-ax, by-ay
	wx, wy := px-ax, py-ay
	c1 := vx*wx + vy*wy
	if c1 <= 0 {
		return math.Hypot(px-ax, py-ay)
	}
	c2 := vx*vx + vy*vy
	if c2 <= c1 {
		return math.Hypot(px-bx, py-by)
	}
	t := c1 / c2
	return math.Hypot(px-(ax+t*vx), py-(ay+t*vy))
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

func clamp255(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return v
}

func lerp(a, b, t float64) float64 {
	return a + (b-a)*t
}
