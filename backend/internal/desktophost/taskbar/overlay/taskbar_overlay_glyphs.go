package overlay

import (
	"image"
	"image/color"
	"math"
	"strings"
	"sync"

	"motehalo/backend/internal/core/contract"
)

var svgEdgeCache sync.Map // string(svgPath) -> []svgEdge

func cachedFlattenSVGPath(path string) []svgEdge {
	p := strings.TrimSpace(path)
	if p == "" {
		return nil
	}
	if v, ok := svgEdgeCache.Load(p); ok {
		return v.([]svgEdge)
	}
	edges := flattenSVGPath(p)
	svgEdgeCache.Store(p, edges)
	return edges
}

// drawPlatformVectorGlyph 根据平台自声明的 SVG 矢量路径在任务栏微圆环与紧凑角标处绘制品牌图标（4×4 超采样抗锯齿，零平台硬编码）。
func drawPlatformVectorGlyph(img *image.RGBA, q contract.TaskbarAIPlatformQuota, cx, cy, radius, scale float64, col color.NRGBA) {
	if len(q.GlyphLayers) == 0 {
		drawFilledCircle(img, cx, cy, math.Max(1.8, radius*0.48), col)
		return
	}
	ratio := q.GlyphScale
	if ratio <= 0 {
		ratio = 2.15
	}
	scaleFactor := (radius * ratio) / 24.0
	drawn := false
	for _, layer := range q.GlyphLayers {
		edges := cachedFlattenSVGPath(layer.Path)
		if len(edges) == 0 {
			continue
		}
		opacity := layer.Opacity
		if opacity <= 0 {
			opacity = 1.0
		}
		rasterizeSVGLayerEvenOdd(img, edges, cx, cy, scaleFactor, col, opacity)
		drawn = true
	}
	if !drawn {
		drawFilledCircle(img, cx, cy, math.Max(1.8, radius*0.48), col)
	}
}
