package engine

import (
	"math"
)

// renderPenPathLayer draws an anti-aliased vector polyline / polygon created by the Pen Tool.
func renderPenPathLayer(px []byte, w, h int, ec *EvaluatedClip) {
	pts := ec.PathPoints
	if len(pts) < 2 {
		return
	}
	sc := math.Max(0.05, ec.Scale)
	rot := ec.Rotation * math.Pi / 180.0
	cosR, sinR := math.Cos(rot), math.Sin(rot)
	cx := float64(w)*0.5 + ec.PosX*float64(w)*0.5
	cy := float64(h)*0.5 + ec.PosY*float64(h)*0.5
	minD := math.Min(float64(w), float64(h))

	screenPts := make([][2]float64, len(pts))
	for i, pt := range pts {
		lx := (pt[0] - ec.AnchorX) * minD * sc
		ly := (pt[1] - ec.AnchorY) * minD * sc
		rx := lx*cosR - ly*sinR
		ry := lx*sinR + ly*cosR
		screenPts[i] = [2]float64{cx + rx, cy + ry}
	}

	strokeW := 4.0
	sr, sg, sb := clamp01(ec.ColorR), clamp01(ec.ColorG), clamp01(ec.ColorB)
	if ec.Shape != nil {
		if ec.Shape.StrokeWidth > 0 {
			strokeW = ec.Shape.StrokeWidth * (float64(h) / 360.0)
		}
		sr, sg, sb = clamp01(ec.Shape.StrokeR), clamp01(ec.Shape.StrokeG), clamp01(ec.Shape.StrokeB)
	}
	halfW := math.Max(1.0, strokeW*0.5)
	op := clamp01(ec.Opacity)

	// Draw smooth capsule segments between consecutive vertices
	for i := 0; i < len(screenPts)-1; i++ {
		x0, y0 := screenPts[i][0], screenPts[i][1]
		x1, y1 := screenPts[i+1][0], screenPts[i+1][1]
		dx, dy := x1-x0, y1-y0
		l2 := dx*dx + dy*dy
		if l2 < 1e-6 {
			continue
		}
		bx0 := maxInt(0, int(math.Floor(math.Min(x0, x1)-halfW-2)))
		bx1 := minInt(w-1, int(math.Ceil(math.Max(x0, x1)+halfW+2)))
		by0 := maxInt(0, int(math.Floor(math.Min(y0, y1)-halfW-2)))
		by1 := minInt(h-1, int(math.Ceil(math.Max(y0, y1)+halfW+2)))
		for y := by0; y <= by1; y++ {
			fy := float64(y) + 0.5
			row := y * w * 4
			for x := bx0; x <= bx1; x++ {
				fx := float64(x) + 0.5
				t := ((fx-x0)*dx + (fy-y0)*dy) / l2
				if t < 0 {
					t = 0
				} else if t > 1 {
					t = 1
				}
				px0 := x0 + t*dx
				py0 := y0 + t*dy
				d := math.Hypot(fx-px0, fy-py0)
				if d < halfW+1.2 {
					cov := clamp01(halfW + 0.6 - d)
					blendPixel(px, row+x*4, sr, sg, sb, cov*op, ec.Blend)
				}
			}
		}
	}
}

// apply3DPlaneAndDOF warps a rendered layer buffer using 2.5D/3D RotX/RotY perspective homography
// and optional Camera Depth-of-Field blur, then composites it into dst.
func apply3DPlaneAndDOF(pool *FramePool, layerPx, dst []byte, w, h int, ec *EvaluatedClip) {
	// Optional DOF box blur if layer is out of focus
	src := layerPx
	if ec.DOFBlur > 0.02 {
		rad := int(math.Round(ec.DOFBlur * 8.0))
		if rad > 12 {
			rad = 12
		}
		if rad >= 1 {
			blurred := pool.Acquire(w, h)
			boxBlurRGBA(src, blurred.Pixels, w, h, rad)
			copy(src[:w*h*4], blurred.Pixels[:w*h*4])
			pool.Release(blurred)
		}
	}

	rx := ec.RotX * math.Pi / 180.0
	ry := ec.RotY * math.Pi / 180.0
	cosX, sinX := math.Cos(rx), math.Sin(rx)
	cosY, sinY := math.Cos(ry), math.Sin(ry)

	// Guard against edge-on division by zero
	if math.Abs(cosX) < 0.04 {
		if cosX >= 0 {
			cosX = 0.04
		} else {
			cosX = -0.04
		}
	}
	if math.Abs(cosY) < 0.04 {
		if cosY >= 0 {
			cosY = 0.04
		} else {
			cosY = -0.04
		}
	}

	cx := float64(w)*0.5 + ec.PosX*float64(w)*0.5
	cy := float64(h)*0.5 + ec.PosY*float64(h)*0.5
	focal := math.Max(float64(w), float64(h)) * 1.15
	op := clamp01(ec.Opacity)
	blend := ec.Blend

	parallelRows(w, h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			dy := float64(y) - cy
			rowOff := y * w * 4
			for x := 0; x < w; x++ {
				dx := float64(x) - cx
				// Inverse perspective projection of a 3D plane tilted by (RotX, RotY)
				denom := 1.0 - (dx*sinY+dy*sinX)/focal
				if denom <= 0.12 {
					continue
				}
				ux := (dx / denom) / cosY
				uy := (dy / denom) / cosX
				sx := int(math.Round(cx + ux))
				sy := int(math.Round(cy + uy))
				if sx < 0 || sx >= w || sy < 0 || sy >= h {
					continue
				}
				soff := (sy*w + sx) * 4
				a := float64(src[soff+3]) / 255.0
				if a <= 0.002 {
					continue
				}
				blendPixel(dst, rowOff+x*4, float64(src[soff])/255.0, float64(src[soff+1])/255.0, float64(src[soff+2])/255.0, a*op, blend)
			}
		}
	})
}

func boxBlurRGBA(src, dst []byte, w, h, rad int) {
	if rad <= 0 {
		copy(dst[:w*h*4], src[:w*h*4])
		return
	}
	inv := 1.0 / float64(rad*2+1)
	parallelRows(w, h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			row := y * w * 4
			for x := 0; x < w; x++ {
				var r, g, b, a float64
				for k := -rad; k <= rad; k++ {
					sx := x + k
					if sx < 0 {
						sx = 0
					} else if sx >= w {
						sx = w - 1
					}
					o := row + sx*4
					r += float64(src[o])
					g += float64(src[o+1])
					b += float64(src[o+2])
					a += float64(src[o+3])
				}
				o := row + x*4
				dst[o] = byte(r * inv)
				dst[o+1] = byte(g * inv)
				dst[o+2] = byte(b * inv)
				dst[o+3] = byte(a * inv)
			}
		}
	})
}

// compositeRGBAOver scales/rotates an RGBA buffer (e.g. a rendered Nested Pre-Comp) onto dst.
func compositeRGBAOver(dst, src []byte, sw, sh, dw, dh int, ec *EvaluatedClip) {
	sc := math.Max(0.05, ec.Scale)
	rot := -ec.Rotation * math.Pi / 180.0
	cosR, sinR := math.Cos(rot), math.Sin(rot)
	cx := float64(dw)*0.5 + ec.PosX*float64(dw)*0.5
	cy := float64(dh)*0.5 + ec.PosY*float64(dh)*0.5
	ax := ec.AnchorX * float64(sw)
	ay := ec.AnchorY * float64(sh)
	invScale := 1.0 / sc
	op := clamp01(ec.Opacity)
	blend := ec.Blend

	parallelRows(dw, dh, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			dy := (float64(y) - cy) * invScale
			row := y * dw * 4
			for x := 0; x < dw; x++ {
				dx := (float64(x) - cx) * invScale
				rx := dx*cosR - dy*sinR + float64(sw)*0.5 + ax
				ry := dx*sinR + dy*cosR + float64(sh)*0.5 + ay
				sx := int(math.Round(rx))
				sy := int(math.Round(ry))
				if sx < 0 || sx >= sw || sy < 0 || sy >= sh {
					continue
				}
				so := (sy*sw + sx) * 4
				a := float64(src[so+3]) / 255.0
				if a <= 0.002 {
					continue
				}
				blendPixel(dst, row+x*4, float64(src[so])/255.0, float64(src[so+1])/255.0, float64(src[so+2])/255.0, a*op, blend)
			}
		}
	})
}

