package overlay

import (
	"image"
	"image/color"
	"math"
	"sort"
	"strconv"
)

type svgEdge struct {
	x1, y1 float64
	x2, y2 float64
}

type svgPathParser struct {
	s string
	i int
}

func (p *svgPathParser) skipSeparators() {
	for p.i < len(p.s) {
		c := p.s[p.i]
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == ',' {
			p.i++
			continue
		}
		break
	}
}

func (p *svgPathParser) hasMore() bool {
	p.skipSeparators()
	return p.i < len(p.s)
}

func (p *svgPathParser) peekIsCommand() bool {
	p.skipSeparators()
	if p.i >= len(p.s) {
		return false
	}
	c := p.s[p.i]
	return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
}

func (p *svgPathParser) readCommand() byte {
	p.skipSeparators()
	c := p.s[p.i]
	p.i++
	return c
}

// readFlag 按 W3C SVG 1.1 规范读取弧线单比特标志（兼容 SVGO 压缩写法如 013.046）。
func (p *svgPathParser) readFlag() (bool, bool) {
	p.skipSeparators()
	if p.i >= len(p.s) {
		return false, false
	}
	c := p.s[p.i]
	if c == '0' {
		p.i++
		return false, true
	}
	if c == '1' {
		p.i++
		return true, true
	}
	return false, false
}

// readFloat 读取一个 SVG 数值（兼容无空格紧邻负号或小数点如 12.5.135 / 1.2-3.4）。
func (p *svgPathParser) readFloat() (float64, bool) {
	p.skipSeparators()
	if p.i >= len(p.s) {
		return 0, false
	}
	start := p.i
	if p.s[p.i] == '+' || p.s[p.i] == '-' {
		p.i++
	}
	hasDigits := false
	for p.i < len(p.s) && p.s[p.i] >= '0' && p.s[p.i] <= '9' {
		p.i++
		hasDigits = true
	}
	if p.i < len(p.s) && p.s[p.i] == '.' {
		p.i++
		for p.i < len(p.s) && p.s[p.i] >= '0' && p.s[p.i] <= '9' {
			p.i++
			hasDigits = true
		}
	}
	if !hasDigits {
		p.i = start
		return 0, false
	}
	if p.i < len(p.s) && (p.s[p.i] == 'e' || p.s[p.i] == 'E') {
		expPos := p.i
		p.i++
		if p.i < len(p.s) && (p.s[p.i] == '+' || p.s[p.i] == '-') {
			p.i++
		}
		expDigits := false
		for p.i < len(p.s) && p.s[p.i] >= '0' && p.s[p.i] <= '9' {
			p.i++
			expDigits = true
		}
		if !expDigits {
			p.i = expPos
		}
	}
	v, err := strconv.ParseFloat(p.s[start:p.i], 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

type svgPathFlattener struct {
	p          *svgPathParser
	edges      []svgEdge
	cx, cy     float64
	sx, sy     float64
	prevCtrlX  float64
	prevCtrlY  float64
	prevCmd    byte
	cmd        byte
}

func (f *svgPathFlattener) addEdge(x1, y1, x2, y2 float64) {
	if math.Abs(x2-x1) < 1e-6 && math.Abs(y2-y1) < 1e-6 {
		return
	}
	f.edges = append(f.edges, svgEdge{x1: x1, y1: y1, x2: x2, y2: y2})
}

func (f *svgPathFlattener) addCubic(x0, y0, x1, y1, x2, y2, x3, y3 float64) {
	const steps = 10
	px, py := x0, y0
	for i := 1; i <= steps; i++ {
		t := float64(i) / float64(steps)
		mt := 1 - t
		nx := mt*mt*mt*x0 + 3*mt*mt*t*x1 + 3*mt*t*t*x2 + t*t*t*x3
		ny := mt*mt*mt*y0 + 3*mt*mt*t*y1 + 3*mt*t*t*y2 + t*t*t*y3
		f.addEdge(px, py, nx, ny)
		px, py = nx, ny
	}
}

func (f *svgPathFlattener) addQuad(x0, y0, x1, y1, x2, y2 float64) {
	const steps = 8
	px, py := x0, y0
	for i := 1; i <= steps; i++ {
		t := float64(i) / float64(steps)
		mt := 1 - t
		nx := mt*mt*x0 + 2*mt*t*x1 + t*t*x2
		ny := mt*mt*y0 + 2*mt*t*y1 + t*t*y2
		f.addEdge(px, py, nx, ny)
		px, py = nx, ny
	}
}

func svgVecAngle(ux, uy, vx, vy float64) float64 {
	dot := ux*vx + uy*vy
	lenProd := math.Hypot(ux, uy) * math.Hypot(vx, vy)
	if lenProd < 1e-12 {
		return 0
	}
	cosA := math.Max(-1, math.Min(1, dot/lenProd))
	ang := math.Acos(cosA)
	if ux*vy-uy*vx < 0 {
		ang = -ang
	}
	return ang
}

func (f *svgPathFlattener) addArc(x1, y1, rx, ry, phiDeg float64, largeArc, sweep bool, x2, y2 float64) {
	if math.Hypot(x2-x1, y2-y1) < 1e-6 {
		return
	}
	rx, ry = math.Abs(rx), math.Abs(ry)
	if rx < 1e-6 || ry < 1e-6 {
		f.addEdge(x1, y1, x2, y2)
		return
	}
	phi := phiDeg * math.Pi / 180.0
	cosPhi, sinPhi := math.Cos(phi), math.Sin(phi)
	dx2, dy2 := (x1-x2)/2.0, (y1-y2)/2.0
	x1p := cosPhi*dx2 + sinPhi*dy2
	y1p := -sinPhi*dx2 + cosPhi*dy2

	if lambda := (x1p*x1p)/(rx*rx) + (y1p*y1p)/(ry*ry); lambda > 1.0 {
		s := math.Sqrt(lambda)
		rx *= s
		ry *= s
	}
	rx2, ry2 := rx*rx, ry*ry
	x1p2, y1p2 := x1p*x1p, y1p*y1p
	num := math.Max(0, rx2*ry2-rx2*y1p2-ry2*x1p2)
	den := rx2*y1p2 + ry2*x1p2
	coef := 0.0
	if den > 1e-12 {
		coef = math.Sqrt(num / den)
	}
	if largeArc == sweep {
		coef = -coef
	}
	cxp := coef * (rx * y1p / ry)
	cyp := coef * (-ry * x1p / rx)
	acx := cosPhi*cxp - sinPhi*cyp + (x1+x2)/2.0
	acy := sinPhi*cxp + cosPhi*cyp + (y1+y2)/2.0

	ux, uy := (x1p-cxp)/rx, (y1p-cyp)/ry
	vx, vy := (-x1p-cxp)/rx, (-y1p-cyp)/ry
	theta1 := svgVecAngle(1, 0, ux, uy)
	dTheta := svgVecAngle(ux, uy, vx, vy)
	if !sweep && dTheta > 0 {
		dTheta -= 2 * math.Pi
	} else if sweep && dTheta < 0 {
		dTheta += 2 * math.Pi
	}

	steps := int(math.Ceil(math.Abs(dTheta) / (math.Pi / 12.0)))
	if steps < 4 {
		steps = 4
	}
	px, py := x1, y1
	for i := 1; i <= steps; i++ {
		th := theta1 + dTheta*float64(i)/float64(steps)
		cosT, sinT := math.Cos(th), math.Sin(th)
		nx := cosPhi*(rx*cosT) - sinPhi*(ry*sinT) + acx
		ny := sinPhi*(rx*cosT) + cosPhi*(ry*sinT) + acy
		f.addEdge(px, py, nx, ny)
		px, py = nx, ny
	}
}

func (f *svgPathFlattener) stepCurveCommand() bool {
	switch f.cmd {
	case 'C', 'c':
		x1, ok1 := f.p.readFloat()
		y1, ok2 := f.p.readFloat()
		x2, ok3 := f.p.readFloat()
		y2, ok4 := f.p.readFloat()
		x, ok5 := f.p.readFloat()
		y, ok6 := f.p.readFloat()
		if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || !ok6 {
			return false
		}
		if f.cmd == 'c' {
			x1, y1, x2, y2, x, y = x1+f.cx, y1+f.cy, x2+f.cx, y2+f.cy, x+f.cx, y+f.cy
		}
		f.addCubic(f.cx, f.cy, x1, y1, x2, y2, x, y)
		f.prevCtrlX, f.prevCtrlY, f.cx, f.cy, f.prevCmd = x2, y2, x, y, f.cmd
		return true
	case 'S', 's':
		x2, ok1 := f.p.readFloat()
		y2, ok2 := f.p.readFloat()
		x, ok3 := f.p.readFloat()
		y, ok4 := f.p.readFloat()
		if !ok1 || !ok2 || !ok3 || !ok4 {
			return false
		}
		x1, y1 := f.cx, f.cy
		if f.prevCmd == 'C' || f.prevCmd == 'c' || f.prevCmd == 'S' || f.prevCmd == 's' {
			x1, y1 = 2*f.cx-f.prevCtrlX, 2*f.cy-f.prevCtrlY
		}
		if f.cmd == 's' {
			x2, y2, x, y = x2+f.cx, y2+f.cy, x+f.cx, y+f.cy
		}
		f.addCubic(f.cx, f.cy, x1, y1, x2, y2, x, y)
		f.prevCtrlX, f.prevCtrlY, f.cx, f.cy, f.prevCmd = x2, y2, x, y, f.cmd
		return true
	case 'Q', 'q':
		x1, ok1 := f.p.readFloat()
		y1, ok2 := f.p.readFloat()
		x, ok3 := f.p.readFloat()
		y, ok4 := f.p.readFloat()
		if !ok1 || !ok2 || !ok3 || !ok4 {
			return false
		}
		if f.cmd == 'q' {
			x1, y1, x, y = x1+f.cx, y1+f.cy, x+f.cx, y+f.cy
		}
		f.addQuad(f.cx, f.cy, x1, y1, x, y)
		f.prevCtrlX, f.prevCtrlY, f.cx, f.cy, f.prevCmd = x1, y1, x, y, f.cmd
		return true
	case 'A', 'a':
		rx, ok1 := f.p.readFloat()
		ry, ok2 := f.p.readFloat()
		rot, ok3 := f.p.readFloat()
		largeArc, ok4 := f.p.readFlag()
		sweep, ok5 := f.p.readFlag()
		x, ok6 := f.p.readFloat()
		y, ok7 := f.p.readFloat()
		if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || !ok6 || !ok7 {
			return false
		}
		if f.cmd == 'a' {
			x, y = x+f.cx, y+f.cy
		}
		f.addArc(f.cx, f.cy, rx, ry, rot, largeArc, sweep, x, y)
		f.cx, f.cy, f.prevCmd = x, y, f.cmd
		return true
	}
	return false
}

func (f *svgPathFlattener) step() bool {
	switch f.cmd {
	case 'M', 'm':
		x, ok1 := f.p.readFloat()
		y, ok2 := f.p.readFloat()
		if !ok1 || !ok2 {
			return false
		}
		if f.cmd == 'm' {
			x, y = x+f.cx, y+f.cy
		}
		f.cx, f.cy, f.sx, f.sy, f.prevCmd = x, y, x, y, f.cmd
		if f.cmd == 'M' {
			f.cmd = 'L'
		} else {
			f.cmd = 'l'
		}
		return true
	case 'L', 'l':
		x, ok1 := f.p.readFloat()
		y, ok2 := f.p.readFloat()
		if !ok1 || !ok2 {
			return false
		}
		if f.cmd == 'l' {
			x, y = x+f.cx, y+f.cy
		}
		f.addEdge(f.cx, f.cy, x, y)
		f.cx, f.cy, f.prevCmd = x, y, f.cmd
		return true
	case 'H', 'h':
		x, ok := f.p.readFloat()
		if !ok {
			return false
		}
		if f.cmd == 'h' {
			x += f.cx
		}
		f.addEdge(f.cx, f.cy, x, f.cy)
		f.cx, f.prevCmd = x, f.cmd
		return true
	case 'V', 'v':
		y, ok := f.p.readFloat()
		if !ok {
			return false
		}
		if f.cmd == 'v' {
			y += f.cy
		}
		f.addEdge(f.cx, f.cy, f.cx, y)
		f.cy, f.prevCmd = y, f.cmd
		return true
	case 'Z', 'z':
		f.addEdge(f.cx, f.cy, f.sx, f.sy)
		f.cx, f.cy, f.prevCmd, f.cmd = f.sx, f.sy, f.cmd, 0
		return true
	default:
		return f.stepCurveCommand()
	}
}

func flattenSVGPath(d string) []svgEdge {
	f := &svgPathFlattener{p: &svgPathParser{s: d}}
	for f.p.hasMore() {
		if f.p.peekIsCommand() {
			f.cmd = f.p.readCommand()
		} else if f.cmd == 0 {
			break
		}
		if !f.step() {
			return f.edges
		}
	}
	return f.edges
}

func scaleSVGEdges(edges []svgEdge, cx, cy, scaleFactor float64) ([]svgEdge, float64, float64, float64, float64) {
	scaled := make([]svgEdge, 0, len(edges))
	minX, maxX := math.Inf(1), math.Inf(-1)
	minY, maxY := math.Inf(1), math.Inf(-1)
	for _, e := range edges {
		x1 := cx + (e.x1-12.0)*scaleFactor
		y1 := cy + (e.y1-12.0)*scaleFactor
		x2 := cx + (e.x2-12.0)*scaleFactor
		y2 := cy + (e.y2-12.0)*scaleFactor
		if math.Abs(y2-y1) < 1e-7 {
			continue
		}
		minX = math.Min(minX, math.Min(x1, x2))
		maxX = math.Max(maxX, math.Max(x1, x2))
		minY = math.Min(minY, math.Min(y1, y2))
		maxY = math.Max(maxY, math.Max(y1, y2))
		scaled = append(scaled, svgEdge{x1: x1, y1: y1, x2: x2, y2: y2})
	}
	return scaled, minX, maxX, minY, maxY
}

func accumulateEvenOddSpan(rowHits []uint8, xStart, xEnd, ss int, left, right float64) {
	px0 := maxInt(xStart, int(math.Floor(left)))
	px1 := minInt(xEnd, int(math.Ceil(right)))
	for px := px0; px < px1; px++ {
		for sxIdx := 0; sxIdx < ss; sxIdx++ {
			sx := float64(px) + (float64(sxIdx)+0.5)/float64(ss)
			if sx >= left && sx < right {
				rowHits[px-xStart]++
			}
		}
	}
}

// rasterizeSVGLayerEvenOdd 以 4×4 超采样奇偶规则（Even-Odd）光栅化 24×24 SVG 边表。
func rasterizeSVGLayerEvenOdd(
	img *image.RGBA,
	edges []svgEdge,
	cx, cy, scaleFactor float64,
	col color.NRGBA,
	layerOpacity float64,
) {
	if len(edges) == 0 || col.A == 0 || layerOpacity <= 0 {
		return
	}
	scaled, minX, maxX, minY, maxY := scaleSVGEdges(edges, cx, cy, scaleFactor)
	if len(scaled) == 0 {
		return
	}
	b := img.Bounds()
	xStart, xEnd := maxInt(b.Min.X, int(math.Floor(minX))), minInt(b.Max.X, int(math.Ceil(maxX)))
	yStart, yEnd := maxInt(b.Min.Y, int(math.Floor(minY))), minInt(b.Max.Y, int(math.Ceil(maxY)))
	if xStart >= xEnd || yStart >= yEnd {
		return
	}

	const ss = 4
	rowHits := make([]uint8, xEnd-xStart)
	var xs []float64
	for py := yStart; py < yEnd; py++ {
		clear(rowHits)
		for syIdx := 0; syIdx < ss; syIdx++ {
			sy := float64(py) + (float64(syIdx)+0.5)/float64(ss)
			xs = collectScanlineIntersections(xs[:0], scaled, sy)
			if len(xs) < 2 {
				continue
			}
			sort.Float64s(xs)
			for k := 0; k+1 < len(xs); k += 2 {
				accumulateEvenOddSpan(rowHits, xStart, xEnd, ss, xs[k], xs[k+1])
			}
		}
		blendSVGScanlineRow(img, py, xStart, rowHits, ss*ss, col, layerOpacity)
	}
}

func collectScanlineIntersections(xs []float64, scaled []svgEdge, sy float64) []float64 {
	for _, e := range scaled {
		if (e.y1 <= sy && e.y2 > sy) || (e.y2 <= sy && e.y1 > sy) {
			t := (sy - e.y1) / (e.y2 - e.y1)
			xs = append(xs, e.x1+t*(e.x2-e.x1))
		}
	}
	return xs
}

func blendSVGScanlineRow(img *image.RGBA, py, xStart int, rowHits []uint8, totalSamples int, col color.NRGBA, layerOpacity float64) {
	for idx, hits := range rowHits {
		if hits == 0 {
			continue
		}
		cov := (float64(hits) / float64(totalSamples)) * layerOpacity
		c := col
		c.A = uint8(math.Round(float64(col.A) * cov))
		if c.A > 0 {
			blendPixel(img, xStart+idx, py, c)
		}
	}
}
