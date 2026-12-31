package live

import (
	"fmt"
	"math"

	"avvvi/internal/engine"
)

// WarpSlice defines a single Arena / KantanMapper-style projection mapping slice with:
// - Input Source Crop (SrcRect [u0, v0, u1, v1])
// - Output 4-Point Perspective Homography corners (DstCorners: TL, TR, BR, BL in [0..1])
// - 4-Edge Smoothstep Gamma Edge Blending (BlendLeft/Right/Top/Bot + BlendGamma)
// - FlipH / FlipV / Opacity & Blackout/Grid support
type WarpSlice struct {
	ID         string        `json:"id"`
	Name       string        `json:"name"`
	Enabled    bool          `json:"enabled"`
	SrcRect    [4]float64    `json:"src_rect"`    // [u0, v0, u1, v1] crop in source [0..1]
	DstCorners [4][2]float64 `json:"dst_corners"` // TL, TR, BR, BL in destination [0..1]
	BlendLeft  float64       `json:"blend_left,omitempty"`
	BlendRight float64       `json:"blend_right,omitempty"`
	BlendTop   float64       `json:"blend_top,omitempty"`
	BlendBot   float64       `json:"blend_bottom,omitempty"`
	BlendGamma float64       `json:"blend_gamma,omitempty"` // default 2.2
	FlipH      bool          `json:"flip_h,omitempty"`
	FlipV      bool          `json:"flip_v,omitempty"`
	Opacity    float64       `json:"opacity,omitempty"` // 0 treated as 1.0 for backwards compat
}

// WarpRenderOptions configures live projector output modes (Bypass, Blackout, Calibration Grid, Test Pattern).
type WarpRenderOptions struct {
	Bypass        bool   // Bypass warping and output raw source directly
	Blackout      bool   // Output pure black to projector
	ShowGrid      bool   // Draw perspective calibration grid + crosshairs onto warped slices
	TestPattern   bool   // Render crisp built-in projection alignment grid instead of video source
	ActiveSliceID string // Selected slice highlighted brighter in calibration grid
	GridSubdiv    int    // Perspective grid subdivisions (default 4)
}

// DefaultWarpSlice creates a full-frame identity projection slice.
func DefaultWarpSlice(id, name string) WarpSlice {
	return WarpSlice{
		ID:         id,
		Name:       name,
		Enabled:    true,
		SrcRect:    [4]float64{0, 0, 1, 1},
		DstCorners: [4][2]float64{{0, 0}, {1, 0}, {1, 1}, {0, 1}},
		BlendGamma: 2.2,
		Opacity:    1.0,
	}
}

// ApplyHomography maps a 2D point (u, v) through 3x3 row-major homography H.
func ApplyHomography(H [9]float64, u, v float64) (float64, float64) {
	w := H[6]*u + H[7]*v + H[8]
	if math.Abs(w) < 1e-9 {
		return u, v
	}
	return (H[0]*u + H[1]*v + H[2]) / w, (H[3]*u + H[4]*v + H[5]) / w
}

// PointInQuad tests whether (px, py) lies inside the 4-corner slice polygon using ray casting.
func PointInQuad(px, py float64, corners [4][2]float64) bool {
	inside := false
	j := 3
	for i := 0; i < 4; i++ {
		xi, yi := corners[i][0], corners[i][1]
		xj, yj := corners[j][0], corners[j][1]
		if ((yi > py) != (yj > py)) && (px < (xj-xi)*(py-yi)/(yj-yi+1e-12)+xi) {
			inside = !inside
		}
		j = i
	}
	return inside
}

// SolveHomography computes the 3x3 projective homography matrix H mapping 4 source points -> 4 dest points.
// Returned in row-major order [h00, h01, h02, h10, h11, h12, h20, h21, 1].
func SolveHomography(src, dst [4][2]float64) ([9]float64, error) {
	var A [8][9]float64
	for i := 0; i < 4; i++ {
		x, y := src[i][0], src[i][1]
		u, v := dst[i][0], dst[i][1]
		r1 := i * 2
		r2 := r1 + 1
		A[r1] = [9]float64{x, y, 1, 0, 0, 0, -u * x, -u * y, u}
		A[r2] = [9]float64{0, 0, 0, x, y, 1, -v * x, -v * y, v}
	}

	// Gaussian elimination with partial pivoting
	for col := 0; col < 8; col++ {
		pivot := col
		maxVal := math.Abs(A[col][col])
		for r := col + 1; r < 8; r++ {
			if av := math.Abs(A[r][col]); av > maxVal {
				maxVal = av
				pivot = r
			}
		}
		if maxVal < 1e-12 {
			return [9]float64{}, fmt.Errorf("degenerate quad for homography")
		}
		if pivot != col {
			A[col], A[pivot] = A[pivot], A[col]
		}
		div := A[col][col]
		for c := col; c < 9; c++ {
			A[col][c] /= div
		}
		for r := 0; r < 8; r++ {
			if r == col {
				continue
			}
			f := A[r][col]
			for c := col; c < 9; c++ {
				A[r][c] -= f * A[col][c]
			}
		}
	}
	return [9]float64{
		A[0][8], A[1][8], A[2][8],
		A[3][8], A[4][8], A[5][8],
		A[6][8], A[7][8], 1.0,
	}, nil
}

// RenderWarpSlices renders one or more 4-point Homography projection slices with smooth
// gamma-corrected Edge Blending from src into dst!
func RenderWarpSlices(dst, src *engine.FrameBuffer, slices []WarpSlice) error {
	return RenderWarpSlicesWithOptions(dst, src, slices, WarpRenderOptions{})
}

// RenderWarpSlicesWithOptions renders Arena/TD-style multi-slice Homography warping with
// optional Bypass, Blackout, Test Pattern, and Perspective Calibration Grid Overlay.
func RenderWarpSlicesWithOptions(dst, src *engine.FrameBuffer, slices []WarpSlice, opts WarpRenderOptions) error {
	if dst == nil || dst.Width <= 0 || dst.Height <= 0 {
		return fmt.Errorf("invalid warp destination buffer")
	}
	dw, dh := dst.Width, dst.Height
	need := dw * dh * 4
	if len(dst.Pixels) < need {
		return fmt.Errorf("warp destination buffer too small")
	}

	if opts.Blackout {
		for i := 0; i < need; i += 4 {
			dst.Pixels[i] = 0
			dst.Pixels[i+1] = 0
			dst.Pixels[i+2] = 0
			dst.Pixels[i+3] = 255
		}
		return nil
	}

	if opts.Bypass && !opts.TestPattern {
		if src != nil && src.Width == dw && src.Height == dh && len(src.Pixels) >= need {
			copy(dst.Pixels[:need], src.Pixels[:need])
			return nil
		}
	}

	if src == nil && !opts.TestPattern {
		return fmt.Errorf("invalid warp source buffer")
	}
	if !opts.TestPattern && (src.Width <= 0 || src.Height <= 0) {
		return fmt.Errorf("invalid warp source dimensions")
	}

	// Clear output to transparent black so WarpTOP preserves clean Alpha outside warped slices
	// (and fullscreen projector windows display pure black backdrop behind the bitmap).
	clear(dst.Pixels[:need])

	sw, sh := dw, dh
	if src != nil && src.Width > 0 && src.Height > 0 {
		sw, sh = src.Width, src.Height
	}
	unitQuad := [4][2]float64{{0, 0}, {1, 0}, {1, 1}, {0, 1}}
	subdiv := opts.GridSubdiv
	if subdiv <= 0 {
		subdiv = 4
	}

	for _, sl := range slices {
		if !sl.Enabled {
			continue
		}
		invH, err := SolveHomography(sl.DstCorners, unitQuad)
		if err != nil {
			continue
		}
		gamma := sl.BlendGamma
		if gamma <= 0 {
			gamma = 2.2
		}
		op := sl.Opacity
		if op <= 0 {
			op = 1.0
		}
		if op > 1.0 {
			op = 1.0
		}
		u0, v0, u1, v1 := sl.SrcRect[0], sl.SrcRect[1], sl.SrcRect[2], sl.SrcRect[3]
		if u1 <= u0 {
			u0, u1 = 0, 1
		}
		if v1 <= v0 {
			v0, v1 = 0, 1
		}

		// Tight destination bounding box around the 4 warped corners.
		minX, maxX := dw-1, 0
		minY, maxY := dh-1, 0
		for _, c := range sl.DstCorners {
			px := int(math.Floor(c[0] * float64(dw)))
			py := int(math.Floor(c[1] * float64(dh)))
			if px < minX {
				minX = px
			}
			if px+1 > maxX {
				maxX = px + 1
			}
			if py < minY {
				minY = py
			}
			if py+1 > maxY {
				maxY = py + 1
			}
		}
		if minX < 0 {
			minX = 0
		}
		if minY < 0 {
			minY = 0
		}
		if maxX >= dw {
			maxX = dw - 1
		}
		if maxY >= dh {
			maxY = dh - 1
		}

		isActive := opts.ActiveSliceID == "" || opts.ActiveSliceID == sl.ID
		gridThick := 0.008
		if isActive {
			gridThick = 0.011
		}

		for y := minY; y <= maxY; y++ {
			ny := (float64(y) + 0.5) / float64(dh)
			for x := minX; x <= maxX; x++ {
				nx := (float64(x) + 0.5) / float64(dw)
				denom := invH[6]*nx + invH[7]*ny + invH[8]
				if math.Abs(denom) < 1e-9 {
					continue
				}
				lu := (invH[0]*nx + invH[1]*ny + invH[2]) / denom
				lv := (invH[3]*nx + invH[4]*ny + invH[5]) / denom
				if lu < 0 || lu > 1 || lv < 0 || lv > 1 {
					continue
				}

				// Edge blending feather attenuation on all 4 sides
				att := op
				if sl.BlendLeft > 0 && lu < sl.BlendLeft {
					att *= edgeRamp(lu/sl.BlendLeft, gamma)
				}
				if sl.BlendRight > 0 && (1-lu) < sl.BlendRight {
					att *= edgeRamp((1-lu)/sl.BlendRight, gamma)
				}
				if sl.BlendTop > 0 && lv < sl.BlendTop {
					att *= edgeRamp(lv/sl.BlendTop, gamma)
				}
				if sl.BlendBot > 0 && (1-lv) < sl.BlendBot {
					att *= edgeRamp((1-lv)/sl.BlendBot, gamma)
				}

				sampleU, sampleV := lu, lv
				if sl.FlipH {
					sampleU = 1.0 - sampleU
				}
				if sl.FlipV {
					sampleV = 1.0 - sampleV
				}

				var r, g, b, a float64
				if opts.TestPattern {
					r, g, b, a = sampleTestPattern(sampleU, sampleV, subdiv)
				} else {
					su := (u0 + sampleU*(u1-u0)) * float64(sw-1)
					sv := (v0 + sampleV*(v1-v0)) * float64(sh-1)
					sx := int(math.Round(su))
					sy := int(math.Round(sv))
					if sx < 0 || sx >= sw || sy < 0 || sy >= sh {
						continue
					}
					si := (sy*sw + sx) * 4
					r = float64(src.Pixels[si])
					g = float64(src.Pixels[si+1])
					b = float64(src.Pixels[si+2])
					a = float64(src.Pixels[si+3])
				}

				r *= att
				g *= att
				b *= att
				a *= att

				// Optional Arena/KantanMapper perspective calibration wireframe overlay (#60CDFF cyan!)
				if opts.ShowGrid {
					if onGrid, border := evalSliceGridLine(lu, lv, subdiv, gridThick); onGrid {
						blendAmt := 0.72
						if border {
							blendAmt = 0.96
						}
						if !isActive {
							blendAmt *= 0.45
						}
						// Unified #60CDFF (96, 205, 255) accent wireframe — zero yellow!
						r = r*(1-blendAmt) + 96.0*blendAmt
						g = g*(1-blendAmt) + 205.0*blendAmt
						b = b*(1-blendAmt) + 255.0*blendAmt
						a = 255
					}
				}

				di := (y*dw + x) * 4
				if a >= 254.5 {
					dst.Pixels[di] = clampB(r)
					dst.Pixels[di+1] = clampB(g)
					dst.Pixels[di+2] = clampB(b)
					dst.Pixels[di+3] = 255
				} else {
					sa := a / 255.0
					dst.Pixels[di] = clampB(float64(dst.Pixels[di])*(1-sa) + r)
					dst.Pixels[di+1] = clampB(float64(dst.Pixels[di+1])*(1-sa) + g)
					dst.Pixels[di+2] = clampB(float64(dst.Pixels[di+2])*(1-sa) + b)
					dst.Pixels[di+3] = clampB(float64(dst.Pixels[di+3])*(1-sa) + a)
				}
			}
		}
	}
	return nil
}

// evalSliceGridLine returns (isOnLine, isOuterBorder) for perspective-correct wireframe,
// diagonal alignment X, and center crosshair in slice UV space [0..1].
func evalSliceGridLine(u, v float64, subdiv int, thick float64) (bool, bool) {
	if u <= thick*1.4 || u >= 1-thick*1.4 || v <= thick*1.4 || v >= 1-thick*1.4 {
		return true, true
	}
	// Perspective grid subdivisions
	fu := math.Mod(u*float64(subdiv), 1.0)
	fv := math.Mod(v*float64(subdiv), 1.0)
	gt := thick * float64(subdiv) * 0.55
	if fu < gt || fu > 1-gt || fv < gt || fv > 1-gt {
		return true, false
	}
	// Corner-to-corner X diagonals for quick wall centering
	if math.Abs(u-v) < thick*0.75 || math.Abs((1-u)-v) < thick*0.75 {
		return true, false
	}
	// Center alignment circle (radius 0.14)
	distC := math.Hypot(u-0.5, v-0.5)
	if math.Abs(distC-0.14) < thick*0.75 {
		return true, false
	}
	return false, false
}

// sampleTestPattern generates an Arena/TD-style high-contrast dark slate calibration checkerboard
// with cyan #60CDFF geometry lines & corner markers for physical projector alignment.
func sampleTestPattern(u, v float64, subdiv int) (float64, float64, float64, float64) {
	cells := subdiv * 2
	cx := int(math.Floor(u * float64(cells)))
	cy := int(math.Floor(v * float64(cells)))
	if (cx+cy)%2 == 0 {
		return 34, 38, 46, 255
	}
	return 20, 23, 29, 255
}

func edgeRamp(t, gamma float64) float64 {
	if t <= 0 {
		return 0
	}
	if t >= 1 {
		return 1
	}
	// Smoothstep * gamma curve for perceptually linear projector overlap
	s := t * t * (3 - 2*t)
	return math.Pow(s, 1.0/gamma)
}

func clampB(v float64) byte {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return byte(v + 0.5)
}
