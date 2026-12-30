package engine

import "math"

// renderVectorShapeLayer evaluates resolution-independent parametric vector shapes
// (Ring/Ellipse, Rounded Rect, Polygon, Star, Crosshair) with separate Fill Color,
// Stroke Color, Stroke Width, Corner Radius, Points, Inner Ratio, and Trim Paths!
func renderVectorShapeLayer(px []byte, w, h int, ec *EvaluatedClip, t float64) {
	sp := ec.Shape
	if sp == nil {
		// Backward-compatible mapping for clips without explicit ShapeProps
		kind := "ring"
		switch int(math.Round(ec.ParamB)) {
		case 1:
			kind = "rect"
		case 2:
			kind = "crosshair"
		}
		sp = &ShapeProps{
			Kind:          kind,
			FillEnabled:   false,
			StrokeEnabled: true,
			StrokeWidth:   math.Max(2.0, (0.08+0.25*clamp01(ec.ParamA))*48.0),
			StrokeR:       ec.ColorR, StrokeG: ec.ColorG, StrokeB: ec.ColorB,
			CornerRadius:  0.08,
			Points:        5,
			InnerRatio:    0.45,
			TrimStart:     0,
			TrimEnd:       100,
		}
	}

	cx := float64(w)*0.5 + ec.PosX*float64(w)*0.5
	cy := float64(h)*0.5 + ec.PosY*float64(h)*0.5
	minDim := float64(minInt(w, h))
	resMul := float64(h) / 360.0
	radius := minDim * 0.25 * math.Max(0.05, ec.Scale)
	strokeW := math.Max(1.0, sp.StrokeWidth*math.Max(0.2, ec.Scale)*resMul)
	if sp.StrokeWidth <= 0 {
		strokeW = math.Max(2.0, radius*(0.08+0.25*clamp01(ec.ParamA)))
	}

	radAngle := ec.Rotation * math.Pi / 180.0
	cosA, sinA := math.Cos(radAngle), math.Sin(radAngle)

	fr, fg, fb := clamp01(ec.ColorR), clamp01(ec.ColorG), clamp01(ec.ColorB)
	sr, sg, sb := clamp01(sp.StrokeR), clamp01(sp.StrokeG), clamp01(sp.StrokeB)
	op := clamp01(ec.Opacity)

	trimActive := sp.TrimStart > 0.01 || sp.TrimEnd < 99.99
	trimS := clamp01(sp.TrimStart / 100.0)
	trimE := clamp01(sp.TrimEnd / 100.0)
	trimOff := math.Mod(sp.TrimOffset/360.0, 1.0)
	if trimOff < 0 {
		trimOff += 1.0
	}

	pad := int(radius*1.45+strokeW) + 8
	x0 := maxInt(0, int(cx)-pad)
	x1 := minInt(w-1, int(cx)+pad)
	y0 := maxInt(0, int(cy)-pad)
	y1 := minInt(h-1, int(cy)+pad)

	pts := sp.Points
	if pts < 3 {
		pts = 5
	}
	innerR := clamp01(sp.InnerRatio)
	if innerR < 0.15 {
		innerR = 0.45
	}
	cornerR := clamp01(sp.CornerRadius) * radius * 0.72

	for y := y0; y <= y1; y++ {
		dy := float64(y) - cy
		rowOff := y * w * 4
		for x := x0; x <= x1; x++ {
			dx := float64(x) - cx
			lx := dx*cosA + dy*sinA
			ly := -dx*sinA + dy*cosA

			var sdf float64
			switch sp.Kind {
			case "rect":
				// Signed distance to rounded square/rectangle
				bx := math.Abs(lx) - (radius*0.78 - cornerR)
				by := math.Abs(ly) - (radius*0.78 - cornerR)
				sdf = math.Hypot(math.Max(bx, 0), math.Max(by, 0)) + math.Min(math.Max(bx, by), 0) - cornerR
			case "polygon":
				sdf = sdRegularPolygon(lx, ly, radius*0.86, pts)
			case "star":
				sdf = sdStar(lx, ly, radius*0.92, pts, innerR)
			case "crosshair":
				arm := radius * 1.05
				thick := math.Max(2.0, strokeW*0.55)
				d1 := math.Max(math.Abs(lx)-arm, math.Abs(ly)-thick)
				d2 := math.Max(math.Abs(ly)-arm, math.Abs(lx)-thick)
				sdf = math.Min(d1, d2)
			default: // "ring" / ellipse
				sdf = math.Hypot(lx, ly) - radius
			}

			// 1. Interior Fill (when FillEnabled)
			if sp.FillEnabled && sdf < 1.0 {
				aa := clamp01(0.5 - sdf)
				if aa > 0.002 {
					blendPixel(px, rowOff+x*4, fr, fg, fb, op*aa, ec.Blend)
				}
			}

			// 2. Vector Stroke Outline (with real Trim Paths!)
			if sp.StrokeEnabled {
				strokeDist := math.Abs(sdf) - strokeW*0.5
				if strokeDist < 1.2 {
					inTrim := true
					if trimActive {
						ang := math.Atan2(ly, lx)/(2*math.Pi) + 0.5 // 0..1 around perimeter
						ang = math.Mod(ang-trimOff+1.0, 1.0)
						inTrim = ang >= trimS && ang <= trimE
					}
					if inTrim {
						aa := clamp01(1.0 - (strokeDist+0.5)/1.7)
						if aa > 0.002 {
							blendPixel(px, rowOff+x*4, sr, sg, sb, op*aa, ec.Blend)
						}
					}
				}
			}
		}
	}
	_ = t
}

func sdRegularPolygon(x, y, r float64, n int) float64 {
	an := math.Pi / float64(n)
	theta := math.Atan2(y, x)
	sector := math.Mod(theta+an, 2*an)
	if sector < 0 {
		sector += 2 * an
	}
	sector -= an
	d := math.Hypot(x, y)
	px := d * math.Cos(sector)
	py := d * math.Sin(sector)
	apothem := r * math.Cos(an)
	halfEdge := r * math.Sin(an)
	dx := px - apothem
	dy := math.Abs(py) - halfEdge
	if dx > 0 && dy > 0 {
		return math.Hypot(dx, dy)
	}
	return math.Max(dx, dy)
}

func sdStar(x, y, r float64, n int, innerRatio float64) float64 {
	an := math.Pi / float64(n)
	theta := math.Atan2(y, x)
	sector := math.Mod(theta+an, 2*an)
	if sector < 0 {
		sector += 2 * an
	}
	sector = math.Abs(sector - an) // 0..an (symmetric half-spike)
	d := math.Hypot(x, y)
	px := d * math.Cos(sector)
	py := d * math.Sin(sector)

	// Segment from outer tip (r, 0) to inner valley (r*innerRatio*cos(an), r*innerRatio*sin(an))
	ax, ay := r, 0.0
	bx, by := r*innerRatio*math.Cos(an), r*innerRatio*math.Sin(an)
	ex, ey := bx-ax, by-ay
	wx, wy := px-ax, py-ay
	eLen2 := ex*ex + ey*ey
	t := clamp01((wx*ex + wy*ey) / math.Max(1e-6, eLen2))
	cx, cy := wx-ex*t, wy-ey*t
	dist := math.Hypot(cx, cy)
	// Signed side test (cross product determines inside vs outside)
	if ex*wy-ey*wx > 0 {
		return -dist
	}
	return dist
}
