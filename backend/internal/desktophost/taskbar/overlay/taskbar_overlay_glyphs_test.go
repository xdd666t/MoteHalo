package overlay

import (
	"image"
	"image/color"
	"testing"

	"motehalo/backend/internal/core/contract"
)

func TestDrawPlatformVectorGlyphDynamicSVG(t *testing.T) {
	ink := color.NRGBA{R: 37, G: 99, B: 235, A: 255}
	q := contract.TaskbarAIPlatformQuota{
		Platform:   "demo",
		GlyphScale: 2.15,
		GlyphLayers: []contract.GlyphLayerSpec{
			{Path: "M12 2L22 20H2Z", Opacity: 1.0},
		},
	}
	img := image.NewRGBA(image.Rect(0, 0, 32, 32))
	drawPlatformVectorGlyph(img, q, 16, 16, 7.5, 1.5, ink)

	nonZero := 0
	for i := 3; i < len(img.Pix); i += 4 {
		if img.Pix[i] > 0 {
			nonZero++
		}
	}
	if nonZero < 20 {
		t.Fatalf("expected >=20 rasterized pixels for dynamic SVG glyph, got %d", nonZero)
	}

	// Fallback dot when no SVG layers provided
	imgDot := image.NewRGBA(image.Rect(0, 0, 32, 32))
	drawPlatformVectorGlyph(imgDot, contract.TaskbarAIPlatformQuota{Platform: "plain"}, 16, 16, 7.5, 1.5, ink)
	dotPx := 0
	for i := 3; i < len(imgDot.Pix); i += 4 {
		if imgDot.Pix[i] > 0 {
			dotPx++
		}
	}
	if dotPx < 10 {
		t.Fatalf("expected fallback dot pixels, got %d", dotPx)
	}
}
