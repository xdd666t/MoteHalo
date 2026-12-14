package taskbar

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

type svgLayer struct {
	edges   []svgEdge
	opacity float64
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

func flattenSVGPath(d string) []svgEdge {
	p := &svgPathParser{s: d}
	var edges []svgEdge
	var cx, cy float64
	var sx, sy float64
	var prevCtrlX, prevCtrlY float64
	var prevCmd byte
	var cmd byte

	addEdge := func(x1, y1, x2, y2 float64) {
		if math.Abs(x2-x1) < 1e-6 && math.Abs(y2-y1) < 1e-6 {
			return
		}
		edges = append(edges, svgEdge{x1: x1, y1: y1, x2: x2, y2: y2})
	}

	addCubic := func(x0, y0, x1, y1, x2, y2, x3, y3 float64) {
		const steps = 10
		px, py := x0, y0
		for i := 1; i <= steps; i++ {
			t := float64(i) / float64(steps)
			mt := 1 - t
			nx := mt*mt*mt*x0 + 3*mt*mt*t*x1 + 3*mt*t*t*x2 + t*t*t*x3
			ny := mt*mt*mt*y0 + 3*mt*mt*t*y1 + 3*mt*t*t*y2 + t*t*t*y3
			addEdge(px, py, nx, ny)
			px, py = nx, ny
		}
	}

	addQuad := func(x0, y0, x1, y1, x2, y2 float64) {
		const steps = 8
		px, py := x0, y0
		for i := 1; i <= steps; i++ {
			t := float64(i) / float64(steps)
			mt := 1 - t
			nx := mt*mt*x0 + 2*mt*t*x1 + t*t*x2
			ny := mt*mt*y0 + 2*mt*t*y1 + t*t*y2
			addEdge(px, py, nx, ny)
			px, py = nx, ny
		}
	}

	addArc := func(x1, y1, rx, ry, phiDeg float64, largeArc, sweep bool, x2, y2 float64) {
		if math.Hypot(x2-x1, y2-y1) < 1e-6 {
			return
		}
		rx = math.Abs(rx)
		ry = math.Abs(ry)
		if rx < 1e-6 || ry < 1e-6 {
			addEdge(x1, y1, x2, y2)
			return
		}
		phi := phiDeg * math.Pi / 180.0
		cosPhi, sinPhi := math.Cos(phi), math.Sin(phi)
		dx2 := (x1 - x2) / 2.0
		dy2 := (y1 - y2) / 2.0
		x1p := cosPhi*dx2 + sinPhi*dy2
		y1p := -sinPhi*dx2 + cosPhi*dy2

		lambda := (x1p*x1p)/(rx*rx) + (y1p*y1p)/(ry*ry)
		if lambda > 1.0 {
			s := math.Sqrt(lambda)
			rx *= s
			ry *= s
		}
		rx2, ry2 := rx*rx, ry*ry
		x1p2, y1p2 := x1p*x1p, y1p*y1p
		num := rx2*ry2 - rx2*y1p2 - ry2*x1p2
		den := rx2*y1p2 + ry2*x1p2
		if num < 0 {
			num = 0
		}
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

		vecAngle := func(ux, uy, vx, vy float64) float64 {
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
		ux, uy := (x1p-cxp)/rx, (y1p-cyp)/ry
		vx, vy := (-x1p-cxp)/rx, (-y1p-cyp)/ry
		theta1 := vecAngle(1, 0, ux, uy)
		dTheta := vecAngle(ux, uy, vx, vy)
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
			addEdge(px, py, nx, ny)
			px, py = nx, ny
		}
	}

	for p.hasMore() {
		if p.peekIsCommand() {
			cmd = p.readCommand()
		} else if cmd == 0 {
			break
		}
		switch cmd {
		case 'M', 'm':
			x, ok1 := p.readFloat()
			y, ok2 := p.readFloat()
			if !ok1 || !ok2 {
				return edges
			}
			if cmd == 'm' {
				x += cx
				y += cy
			}
			cx, cy = x, y
			sx, sy = x, y
			prevCmd = cmd
			if cmd == 'M' {
				cmd = 'L'
			} else {
				cmd = 'l'
			}
		case 'L', 'l':
			x, ok1 := p.readFloat()
			y, ok2 := p.readFloat()
			if !ok1 || !ok2 {
				return edges
			}
			if cmd == 'l' {
				x += cx
				y += cy
			}
			addEdge(cx, cy, x, y)
			cx, cy = x, y
			prevCmd = cmd
		case 'H', 'h':
			x, ok := p.readFloat()
			if !ok {
				return edges
			}
			if cmd == 'h' {
				x += cx
			}
			addEdge(cx, cy, x, cy)
			cx = x
			prevCmd = cmd
		case 'V', 'v':
			y, ok := p.readFloat()
			if !ok {
				return edges
			}
			if cmd == 'v' {
				y += cy
			}
			addEdge(cx, cy, cx, y)
			cy = y
			prevCmd = cmd
		case 'C', 'c':
			x1, ok1 := p.readFloat()
			y1, ok2 := p.readFloat()
			x2, ok3 := p.readFloat()
			y2, ok4 := p.readFloat()
			x, ok5 := p.readFloat()
			y, ok6 := p.readFloat()
			if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || !ok6 {
				return edges
			}
			if cmd == 'c' {
				x1 += cx
				y1 += cy
				x2 += cx
				y2 += cy
				x += cx
				y += cy
			}
			addCubic(cx, cy, x1, y1, x2, y2, x, y)
			prevCtrlX, prevCtrlY = x2, y2
			cx, cy = x, y
			prevCmd = cmd
		case 'S', 's':
			x2, ok1 := p.readFloat()
			y2, ok2 := p.readFloat()
			x, ok3 := p.readFloat()
			y, ok4 := p.readFloat()
			if !ok1 || !ok2 || !ok3 || !ok4 {
				return edges
			}
			x1, y1 := cx, cy
			if prevCmd == 'C' || prevCmd == 'c' || prevCmd == 'S' || prevCmd == 's' {
				x1 = 2*cx - prevCtrlX
				y1 = 2*cy - prevCtrlY
			}
			if cmd == 's' {
				x2 += cx
				y2 += cy
				x += cx
				y += cy
			}
			addCubic(cx, cy, x1, y1, x2, y2, x, y)
			prevCtrlX, prevCtrlY = x2, y2
			cx, cy = x, y
			prevCmd = cmd
		case 'Q', 'q':
			x1, ok1 := p.readFloat()
			y1, ok2 := p.readFloat()
			x, ok3 := p.readFloat()
			y, ok4 := p.readFloat()
			if !ok1 || !ok2 || !ok3 || !ok4 {
				return edges
			}
			if cmd == 'q' {
				x1 += cx
				y1 += cy
				x += cx
				y += cy
			}
			addQuad(cx, cy, x1, y1, x, y)
			prevCtrlX, prevCtrlY = x1, y1
			cx, cy = x, y
			prevCmd = cmd
		case 'A', 'a':
			rx, ok1 := p.readFloat()
			ry, ok2 := p.readFloat()
			rot, ok3 := p.readFloat()
			largeArc, ok4 := p.readFlag()
			sweep, ok5 := p.readFlag()
			x, ok6 := p.readFloat()
			y, ok7 := p.readFloat()
			if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || !ok6 || !ok7 {
				return edges
			}
			if cmd == 'a' {
				x += cx
				y += cy
			}
			addArc(cx, cy, rx, ry, rot, largeArc, sweep, x, y)
			cx, cy = x, y
			prevCmd = cmd
		case 'Z', 'z':
			addEdge(cx, cy, sx, sy)
			cx, cy = sx, sy
			prevCmd = cmd
			cmd = 0
		default:
			return edges
		}
	}
	return edges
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
		if x1 < minX {
			minX = x1
		}
		if x2 < minX {
			minX = x2
		}
		if x1 > maxX {
			maxX = x1
		}
		if x2 > maxX {
			maxX = x2
		}
		if y1 < minY {
			minY = y1
		}
		if y2 < minY {
			minY = y2
		}
		if y1 > maxY {
			maxY = y1
		}
		if y2 > maxY {
			maxY = y2
		}
		scaled = append(scaled, svgEdge{x1: x1, y1: y1, x2: x2, y2: y2})
	}
	if len(scaled) == 0 {
		return
	}
	b := img.Bounds()
	xStart := maxInt(b.Min.X, int(math.Floor(minX)))
	xEnd := minInt(b.Max.X, int(math.Ceil(maxX)))
	yStart := maxInt(b.Min.Y, int(math.Floor(minY)))
	yEnd := minInt(b.Max.Y, int(math.Ceil(maxY)))
	if xStart >= xEnd || yStart >= yEnd {
		return
	}

	const ss = 4
	rowHits := make([]uint8, xEnd-xStart)
	var xs []float64
	for py := yStart; py < yEnd; py++ {
		for i := range rowHits {
			rowHits[i] = 0
		}
		for syIdx := 0; syIdx < ss; syIdx++ {
			sy := float64(py) + (float64(syIdx)+0.5)/float64(ss)
			xs = xs[:0]
			for _, e := range scaled {
				if (e.y1 <= sy && e.y2 > sy) || (e.y2 <= sy && e.y1 > sy) {
					t := (sy - e.y1) / (e.y2 - e.y1)
					xs = append(xs, e.x1+t*(e.x2-e.x1))
				}
			}
			if len(xs) < 2 {
				continue
			}
			sort.Float64s(xs)
			for k := 0; k+1 < len(xs); k += 2 {
				left, right := xs[k], xs[k+1]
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
		}
		for idx, hits := range rowHits {
			if hits == 0 {
				continue
			}
			cov := (float64(hits) / float64(ss*ss)) * layerOpacity
			c := col
			c.A = uint8(math.Round(float64(col.A) * cov))
			if c.A > 0 {
				blendPixel(img, xStart+idx, py, c)
			}
		}
	}
}
