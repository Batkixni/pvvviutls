package engine

import (
	"math"
)

// DefaultClipEffect builds a pre-configured stackable ClipEffect for built-in FX kinds.
func DefaultClipEffect(id, kind, name string) ClipEffect {
	ef := ClipEffect{
		ID:      id,
		Kind:    kind,
		Name:    name,
		Enabled: true,
	}
	switch kind {
	case "blur":
		if ef.Name == "" {
			ef.Name = "Gaussian Blur"
		}
		ef.Params = []ParamSpec{
			{Key: "radius", Label: "Blur Radius", Unit: "px", Value: 6, Default: 6, Min: 0, Max: 40, Step: 1},
			{Key: "mix", Label: "Mix", Unit: "", Value: 1.0, Default: 1.0, Min: 0, Max: 1, Step: 0.01},
		}
	case "glow":
		if ef.Name == "" {
			ef.Name = "Bloom Glow"
		}
		ef.Params = []ParamSpec{
			{Key: "threshold", Label: "Threshold", Unit: "", Value: 0.45, Default: 0.45, Min: 0, Max: 1, Step: 0.01},
			{Key: "intensity", Label: "Intensity", Unit: "", Value: 0.85, Default: 0.85, Min: 0, Max: 3, Step: 0.05},
			{Key: "radius", Label: "Radius", Unit: "px", Value: 6, Default: 6, Min: 1, Max: 24, Step: 1},
		}
	case "color_grade":
		if ef.Name == "" {
			ef.Name = "Color Grade"
		}
		ef.Params = []ParamSpec{
			{Key: "brightness", Label: "Brightness", Unit: "", Value: 0, Default: 0, Min: -1, Max: 1, Step: 0.01},
			{Key: "contrast", Label: "Contrast", Unit: "", Value: 1.0, Default: 1.0, Min: 0, Max: 3, Step: 0.02},
			{Key: "saturation", Label: "Saturation", Unit: "", Value: 1.0, Default: 1.0, Min: 0, Max: 3, Step: 0.02},
			{Key: "hue", Label: "Hue Shift", Unit: "°", Value: 0, Default: 0, Min: -180, Max: 180, Step: 1},
		}
	case "mirror":
		if ef.Name == "" {
			ef.Name = "Kaleidoscope"
		}
		ef.Params = []ParamSpec{
			{Key: "segments", Label: "Segments", Unit: "", Value: 6, Default: 6, Min: 2, Max: 16, Step: 1},
			{Key: "angle", Label: "Angle", Unit: "°", Value: 0, Default: 0, Min: -180, Max: 180, Step: 1},
		}
	case "displace":
		if ef.Name == "" {
			ef.Name = "Wave Displace"
		}
		ef.Params = []ParamSpec{
			{Key: "amount", Label: "Amount", Unit: "px", Value: 12, Default: 12, Min: 0, Max: 80, Step: 1},
			{Key: "freq", Label: "Frequency", Unit: "", Value: 6, Default: 6, Min: 0.5, Max: 30, Step: 0.25},
		}
	case "pixelate":
		if ef.Name == "" {
			ef.Name = "Pixelate"
		}
		ef.Params = []ParamSpec{
			{Key: "size", Label: "Block Size", Unit: "px", Value: 8, Default: 8, Min: 1, Max: 64, Step: 1},
		}
	case "chromatic":
		if ef.Name == "" {
			ef.Name = "Chromatic Aberration"
		}
		ef.Params = []ParamSpec{
			{Key: "shift", Label: "RGB Shift", Unit: "px", Value: 5, Default: 5, Min: 0, Max: 40, Step: 0.5},
			{Key: "angle", Label: "Angle", Unit: "°", Value: 0, Default: 0, Min: -180, Max: 180, Step: 1},
		}
	}
	return ef
}

// applyClipEffects runs every enabled stacked effect sequentially on an isolated layer RGBA buffer,
// followed by any local Studio Sub-Patch node effects attached exclusively to this layer.
func (e *Evaluator) applyClipEffects(layerPx []byte, w, h int, ec *EvaluatedClip, state *SceneState) {
	if len(ec.Effects) == 0 && len(ec.SubPatchFX) == 0 {
		return
	}
	nbytes := w * h * 4
	for idx := range ec.Effects {
		ef := &ec.Effects[idx]
		switch ef.Kind {
		case "plugin":
			if ef.PluginPath != "" && e.RenderPlugin != nil {
				tmp := e.Pool.Acquire(w, h)
				nodeKey := ec.ClipID + ":" + ef.ID
				err := e.RenderPlugin(nodeKey, ef.PluginHelper, ef.PluginPath, ef.PluginEffectID, w, h, state.TimeSeconds, state.FPS, ef.PluginParams, layerPx[:nbytes], tmp.Pixels[:nbytes])
				if err == nil {
					copy(layerPx[:nbytes], tmp.Pixels[:nbytes])
				}
				e.Pool.Release(tmp)
			}
		case "blur":
			rad := int(math.Round(ef.Values["radius"]))
			mix := ef.Values["mix"]
			if mix <= 0 {
				mix = 1.0
			}
			if rad >= 1 {
				if rad > 32 {
					rad = 32
				}
				tmp := e.Pool.Acquire(w, h)
				boxBlurRGBA(layerPx[:nbytes], tmp.Pixels[:nbytes], w, h, rad)
				if mix >= 0.999 {
					copy(layerPx[:nbytes], tmp.Pixels[:nbytes])
				} else {
					for i := 0; i < nbytes; i++ {
						layerPx[i] = clampByte(float64(layerPx[i])*(1-mix) + float64(tmp.Pixels[i])*mix)
					}
				}
				e.Pool.Release(tmp)
			}
		case "glow":
			renderNodeFXPass(e.Pool, layerPx[:nbytes], w, h, EvaluatedNodeFX{
				Kind: NodeGlow,
				P0:   ef.Values["threshold"],
				P1:   ef.Values["intensity"],
				P2:   ef.Values["radius"],
			}, state.TimeSeconds)
		case "color_grade":
			exp := 1.0 + ef.Values["brightness"]
			if exp < 0.05 {
				exp = 0.05
			}
			con := ef.Values["contrast"]
			if con <= 0 {
				con = 1.0
			}
			sat := ef.Values["saturation"]
			renderNodeFXPass(e.Pool, layerPx[:nbytes], w, h, EvaluatedNodeFX{
				Kind: NodeColorGrade,
				P0:   exp,
				P1:   con,
				P2:   sat,
			}, state.TimeSeconds)
		case "mirror":
			segs := math.Max(2, ef.Values["segments"])
			renderNodeFXPass(e.Pool, layerPx[:nbytes], w, h, EvaluatedNodeFX{
				Kind: NodeMirror,
				P0:   segs,
				P1:   ef.Values["angle"],
			}, state.TimeSeconds)
		case "displace":
			amt := ef.Values["amount"]
			freq := ef.Values["freq"]
			if freq <= 0 {
				freq = 0.05
			}
			renderNodeFXPass(e.Pool, layerPx[:nbytes], w, h, EvaluatedNodeFX{
				Kind: NodeDisplace,
				P0:   amt,
				P1:   freq * 0.02,
				P2:   3.0,
			}, state.TimeSeconds)
		case "pixelate":
			blk := math.Max(1, ef.Values["size"])
			renderNodeFXPass(e.Pool, layerPx[:nbytes], w, h, EvaluatedNodeFX{
				Kind: NodePixelate,
				P0:   blk,
				P1:   1.0,
			}, state.TimeSeconds)
		case "chromatic":
			shift := ef.Values["shift"]
			if shift > 0.1 {
				rad := ef.Values["angle"] * math.Pi / 180.0
				dx := int(math.Round(math.Cos(rad) * shift))
				dy := int(math.Round(math.Sin(rad) * shift))
				tmp := e.Pool.Acquire(w, h)
				copy(tmp.Pixels[:nbytes], layerPx[:nbytes])
				src := tmp.Pixels[:nbytes]
				parallelRows(w, h, func(y0, y1 int) {
					for y := y0; y < y1; y++ {
						ry := clampInt(y-dy, 0, h-1)
						by := clampInt(y+dy, 0, h-1)
						for x := 0; x < w; x++ {
							rx := clampInt(x-dx, 0, w-1)
							bx := clampInt(x+dx, 0, w-1)
							di := (y*w + x) * 4
							ri := (ry*w + rx) * 4
							bi := (by*w + bx) * 4
							layerPx[di] = src[ri]
							layerPx[di+1] = src[di+1]
							layerPx[di+2] = src[bi+2]
						}
					}
				})
				e.Pool.Release(tmp)
			}
		}
	}
	for _, sfx := range ec.SubPatchFX {
		renderNodeFXPass(e.Pool, layerPx[:nbytes], w, h, sfx, state.TimeSeconds)
	}
}

// applyLayerMasks evaluates all stackable masks (Add, Subtract, Intersect, Invert, Expansion, Feather, Opacity)
// and multiplies the isolated layer's alpha channel cleanly.
func applyLayerMasks(layerPx []byte, w, h int, ec *EvaluatedClip) {
	if len(ec.Masks) == 0 {
		return
	}
	hasActive := false
	for i := range ec.Masks {
		if ec.Masks[i].Mode != MaskNone {
			hasActive = true
			break
		}
	}
	if !hasActive {
		return
	}

	combined := make([]float32, w*h)
	initialized := false
	tmpMask := make([]float32, w*h)
	blurScratch := make([]float32, w*h)

	for i := range ec.Masks {
		m := &ec.Masks[i]
		if m.Mode == MaskNone {
			continue
		}
		rasterizeSingleMask(tmpMask, w, h, m)
		if m.Feather >= 0.5 {
			rad := int(math.Round(m.Feather * (float64(h) / 360.0)))
			if rad > 48 {
				rad = 48
			}
			if rad >= 1 {
				boxBlurMaskFloat(tmpMask, blurScratch, w, h, rad)
			}
		}
		if m.Inverted {
			for p := range tmpMask {
				tmpMask[p] = 1.0 - tmpMask[p]
			}
		}
		op := float32(clamp01(m.Opacity))

		if !initialized {
			initialized = true
			switch m.Mode {
			case MaskSubtract:
				for p := range combined {
					combined[p] = 1.0 - tmpMask[p]*op
				}
			default: // Add or Intersect as first mask
				for p := range combined {
					combined[p] = tmpMask[p] * op
				}
			}
			continue
		}

		switch m.Mode {
		case MaskAdd:
			for p := range combined {
				v := combined[p] + tmpMask[p]*op
				if v > 1 {
					v = 1
				}
				combined[p] = v
			}
		case MaskSubtract:
			for p := range combined {
				v := combined[p] - tmpMask[p]*op
				if v < 0 {
					v = 0
				}
				combined[p] = v
			}
		case MaskIntersect:
			for p := range combined {
				a := combined[p]
				b := tmpMask[p] * op
				if b < a {
					combined[p] = b
				}
			}
		}
	}

	if !initialized {
		return
	}

	parallelRows(w, h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			row := y * w
			for x := 0; x < w; x++ {
				mval := combined[row+x]
				off := (row + x) * 4
				if mval <= 0.001 {
					layerPx[off+3] = 0
				} else if mval < 0.999 {
					layerPx[off+3] = clampByte(float64(layerPx[off+3]) * float64(mval))
				}
			}
		}
	})
}

func rasterizeSingleMask(out []float32, w, h int, m *EvaluatedMask) {
	cx := float64(w)*0.5 + m.PosX*float64(w)*0.5
	cy := float64(h)*0.5 + m.PosY*float64(h)*0.5
	expPx := m.Expansion * (float64(h) / 360.0)
	halfW := math.Max(2.0, m.Width*float64(w)*0.5+expPx)
	halfH := math.Max(2.0, m.Height*float64(h)*0.5+expPx)

	switch m.Shape {
	case "ellipse":
		invRx := 1.0 / halfW
		invRy := 1.0 / halfH
		parallelRows(w, h, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				dy := (float64(y) + 0.5 - cy) * invRy
				dy2 := dy * dy
				row := y * w
				for x := 0; x < w; x++ {
					dx := (float64(x) + 0.5 - cx) * invRx
					d := math.Sqrt(dx*dx + dy2)
					edge := (1.0 - d) * math.Min(halfW, halfH)
					out[row+x] = float32(clamp01(edge + 0.5))
				}
			}
		})
	case "path":
		if len(m.Points) < 3 {
			// Fallback to rectangle if polygon has fewer than 3 vertices
			rasterizeRectMask(out, w, h, cx, cy, halfW, halfH)
			return
		}
		pts := make([][2]float64, len(m.Points))
		minD := math.Min(float64(w), float64(h))
		for i, pt := range m.Points {
			pts[i] = [2]float64{cx + pt[0]*minD, cy + pt[1]*minD}
		}
		parallelRows(w, h, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				fy := float64(y) + 0.5
				row := y * w
				for x := 0; x < w; x++ {
					fx := float64(x) + 0.5
					if pointInPolygon(fx, fy, pts) {
						out[row+x] = 1.0
					} else {
						out[row+x] = 0.0
					}
				}
			}
		})
	default: // "rect"
		rasterizeRectMask(out, w, h, cx, cy, halfW, halfH)
	}
}

func rasterizeRectMask(out []float32, w, h int, cx, cy, halfW, halfH float64) {
	parallelRows(w, h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			dy := math.Abs(float64(y)+0.5-cy) - halfH
			row := y * w
			for x := 0; x < w; x++ {
				dx := math.Abs(float64(x)+0.5-cx) - halfW
				d := math.Max(dx, dy)
				out[row+x] = float32(clamp01(0.5 - d))
			}
		}
	})
}

func pointInPolygon(px, py float64, pts [][2]float64) bool {
	inside := false
	j := len(pts) - 1
	for i := 0; i < len(pts); i++ {
		xi, yi := pts[i][0], pts[i][1]
		xj, yj := pts[j][0], pts[j][1]
		if ((yi > py) != (yj > py)) && (px < (xj-xi)*(py-yi)/(yj-yi+1e-12)+xi) {
			inside = !inside
		}
		j = i
	}
	return inside
}

func boxBlurMaskFloat(buf, scratch []float32, w, h, rad int) {
	inv := float32(1.0 / float64(rad*2+1))
	// Horizontal pass
	parallelRows(w, h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			row := y * w
			var acc float32
			for k := -rad; k <= rad; k++ {
				acc += buf[row+clampInt(k, 0, w-1)]
			}
			for x := 0; x < w; x++ {
				scratch[row+x] = acc * inv
				addX := clampInt(x+rad+1, 0, w-1)
				subX := clampInt(x-rad, 0, w-1)
				acc += buf[row+addX] - buf[row+subX]
			}
		}
	})
	// Vertical pass
	for x := 0; x < w; x++ {
		var acc float32
		for k := -rad; k <= rad; k++ {
			acc += scratch[clampInt(k, 0, h-1)*w+x]
		}
		for y := 0; y < h; y++ {
			buf[y*w+x] = acc * inv
			addY := clampInt(y+rad+1, 0, h-1)
			subY := clampInt(y-rad, 0, h-1)
			acc += scratch[addY*w+x] - scratch[subY*w+x]
		}
	}
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// compositeIsolatedLayer blends an isolated layer buffer (with effects & masks already applied) onto dst.
func compositeIsolatedLayer(dst, src []byte, w, h int, op float64, blend BlendMode) {
	op = clamp01(op)
	const inv255 = 1.0 / 255.0
	parallelRows(w, h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			row := y * w * 4
			for x := 0; x < w; x++ {
				off := row + x*4
				a := float64(src[off+3]) * inv255 * op
				if a <= 0.001 {
					continue
				}
				blendPixel(dst, off, float64(src[off])*inv255, float64(src[off+1])*inv255, float64(src[off+2])*inv255, a, blend)
			}
		}
	})
}
