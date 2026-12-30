package engine

import "math"

// EvaluatedNodeFX holds a live Image -> Image operator node to execute in DAG topological order.
type EvaluatedNodeFX struct {
	NodeID string
	Kind   NodeKind
	P0     float64
	P1     float64
	P2     float64
	P3     float64
}

// evaluateExtendedSignal computes keyframe-evaluated values for RangeMap, Constant, and Smooth signal nodes.
func evaluateExtendedSignal(nd *Node, frame int, inVals map[string]float64) (float64, bool) {
	switch nd.Kind {
	case NodeConstant:
		return paramEvalOr(nd.Param("value"), frame, 0.5), true
	case NodeRangeMap:
		in := inVals["in"]
		inMin := paramEvalOr(nd.Param("in_min"), frame, -1.0)
		inMax := paramEvalOr(nd.Param("in_max"), frame, 1.0)
		outMin := paramEvalOr(nd.Param("out_min"), frame, 0.0)
		outMax := paramEvalOr(nd.Param("out_max"), frame, 1.0)
		span := inMax - inMin
		if math.Abs(span) < 1e-6 {
			span = 1.0
		}
		t := clamp01((in - inMin) / span)
		return outMin + t*(outMax-outMin), true
	case NodeSmooth:
		in := inVals["in"]
		alpha := clamp01(paramEvalOr(nd.Param("smooth"), frame, 0.25))
		if alpha < 0.02 {
			alpha = 0.02
		}
		return nd.LiveValue*(1.0-alpha) + in*alpha, true
	default:
		return 0, false
	}
}

// collectLiveNodeFX extracts all active, reachable Image -> Image operator nodes in topological order,
// evaluating keyframes AND live signal modulations wired into their float parameter sockets!
func collectLiveNodeFX(g *NodeGraph, frame int, reachable map[string]bool, sigVals map[string]float64) []EvaluatedNodeFX {
	if g == nil {
		return nil
	}
	order, err := g.TopologicalOrder()
	if err != nil {
		order = g.Nodes
	}
	var out []EvaluatedNodeFX
	for _, nd := range order {
		if nd.Bypassed || !nd.IsImageFXOperator() {
			continue
		}
		if reachable != nil && !reachable[nd.ID] {
			continue
		}
		// Evaluate keyframed param at frame + optional live signal modulation on that port!
		modParam := func(key string, def float64) float64 {
			v := paramEvalOr(nd.Param(key), frame, def)
			for _, e := range g.Edges {
				if e.ToNodeID == nd.ID && e.ToPortID == key {
					if sv, ok := sigVals[e.FromNodeID]; ok {
						v += sv
					}
				}
			}
			return v
		}
		fx := EvaluatedNodeFX{NodeID: nd.ID, Kind: nd.Kind}
		switch nd.Kind {
		case NodeColorGrade:
			fx.P0 = modParam("exposure", 1.0)
			fx.P1 = modParam("contrast", 1.0)
			fx.P2 = modParam("saturation", 1.0)
			fx.P3 = modParam("hue", 0.0)
		case NodeBlur:
			fx.P0 = math.Max(0, modParam("radius", 4.0))
			fx.P1 = clamp01(modParam("mix", 1.0))
		case NodeGlow:
			fx.P0 = clamp01(modParam("threshold", 0.45))
			fx.P1 = math.Max(0, modParam("intensity", 0.8))
			fx.P2 = math.Max(1, modParam("radius", 4.0))
		case NodeMirror:
			fx.P0 = math.Max(2, math.Round(modParam("segments", 4.0)))
			fx.P1 = modParam("angle", 0.0)
		case NodeDisplace:
			fx.P0 = modParam("amp", 14.0)
			fx.P1 = modParam("freq", 0.05)
			fx.P2 = modParam("speed", 4.0)
		case NodePixelate:
			fx.P0 = math.Max(2, math.Round(modParam("block", 8.0)))
			fx.P1 = clamp01(modParam("mix", 1.0))
		}
		out = append(out, fx)
	}
	return out
}

// applyVectorModifiers checks if any VectorModifier nodes (VectorRepeat / VectorTransform)
// sit downstream of ec.NodeID and expands/transforms ec accordingly!
func applyVectorModifiers(g *NodeGraph, frame int, reachable map[string]bool, sigVals map[string]float64, ec EvaluatedClip) []EvaluatedClip {
	if g == nil || ec.NodeID == "" || (ec.Kind != ClipKindShape && ec.Kind != ClipKindText) {
		return []EvaluatedClip{ec}
	}
	curList := []EvaluatedClip{ec}
	currID := ec.NodeID
	visited := map[string]bool{currID: true}

	for hop := 0; hop < 4; hop++ {
		var nextMod *Node
		for _, e := range g.Edges {
			if e.FromNodeID != currID {
				continue
			}
			cand := g.NodeByID(e.ToNodeID)
			if cand != nil && !cand.Bypassed && cand.IsVectorModifier() && !visited[cand.ID] {
				if reachable == nil || reachable[cand.ID] {
					nextMod = cand
					break
				}
			}
		}
		if nextMod == nil {
			break
		}
		visited[nextMod.ID] = true
		currID = nextMod.ID

		modParam := func(key string, def float64) float64 {
			v := paramEvalOr(nextMod.Param(key), frame, def)
			for _, e := range g.Edges {
				if e.ToNodeID == nextMod.ID && e.ToPortID == key {
					if sv, ok := sigVals[e.FromNodeID]; ok {
						v += sv
					}
				}
			}
			return v
		}

		switch nextMod.Kind {
		case NodeVectorTransform:
			dx := modParam("pos_x", 0)
			dy := modParam("pos_y", 0)
			sc := math.Max(0.05, modParam("scale", 1.0))
			rot := modParam("rotation", 0)
			for i := range curList {
				curList[i].PosX += dx
				curList[i].PosY += dy
				curList[i].Scale *= sc
				curList[i].Rotation += rot
			}
		case NodeVectorRepeat:
			cnt := int(math.Round(modParam("count", 6)))
			if cnt < 2 {
				cnt = 2
			}
			if cnt > 16 {
				cnt = 16
			}
			rad := modParam("radius", 0.28)
			angleStep := modParam("angle", 60.0)
			scaleDecay := clamp01(modParam("decay", 0.92))
			var expanded []EvaluatedClip
			for _, base := range curList {
				sc := base.Scale
				for k := 0; k < cnt; k++ {
					clone := base
					ang := (float64(k) * angleStep) * math.Pi / 180.0
					clone.PosX = base.PosX + math.Cos(ang)*rad
					clone.PosY = base.PosY + math.Sin(ang)*rad
					clone.Rotation = base.Rotation + float64(k)*angleStep
					clone.Scale = sc
					expanded = append(expanded, clone)
					sc *= math.Max(0.4, scaleDecay)
				}
			}
			curList = expanded
		}
	}
	return curList
}

// renderNodeFXPass executes a live Image -> Image post-FX node on the pixel buffer (multi-core, zero-alloc via FramePool!).
func renderNodeFXPass(pool *FramePool, px []byte, w, h int, fx EvaluatedNodeFX, t float64) {
	switch fx.Kind {
	case NodeColorGrade:
		exp, con, sat := fx.P0, fx.P1, fx.P2
		parallelRows(w, h, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				off := y * w * 4
				end := off + w*4
				for i := off; i < end; i += 4 {
					r := (float64(px[i])/255.0*exp - 0.5)*con + 0.5
					g := (float64(px[i+1])/255.0*exp - 0.5)*con + 0.5
					b := (float64(px[i+2])/255.0*exp - 0.5)*con + 0.5
					lum := 0.299*r + 0.587*g + 0.114*b
					r = lum + (r-lum)*sat
					g = lum + (g-lum)*sat
					b = lum + (b-lum)*sat
					px[i] = clampByte(r * 255.0)
					px[i+1] = clampByte(g * 255.0)
					px[i+2] = clampByte(b * 255.0)
				}
			}
		})

	case NodeBlur:
		rad := int(math.Round(fx.P0))
		if rad < 1 {
			return
		}
		if rad > 18 {
			rad = 18
		}
		tmpFB := pool.Acquire(w, h)
		defer pool.Release(tmpFB)
		tmp := tmpFB.Pixels
		// Horizontal pass
		parallelRows(w, h, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				row := y * w * 4
				for x := 0; x < w; x++ {
					xA := maxInt(0, x-rad)
					xB := minInt(w-1, x+rad)
					cnt := xB - xA + 1
					var sr, sg, sb int
					for xx := xA; xx <= xB; xx++ {
						o := row + xx*4
						sr += int(px[o])
						sg += int(px[o+1])
						sb += int(px[o+2])
					}
					d := row + x*4
					tmp[d] = byte(sr / cnt)
					tmp[d+1] = byte(sg / cnt)
					tmp[d+2] = byte(sb / cnt)
					tmp[d+3] = 255
				}
			}
		})
		// Vertical pass
		mix := fx.P1
		parallelRows(w, h, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				yA := maxInt(0, y-rad)
				yB := minInt(h-1, y+rad)
				cnt := yB - yA + 1
				row := y * w * 4
				for x := 0; x < w; x++ {
					var sr, sg, sb int
					for yy := yA; yy <= yB; yy++ {
						o := yy*w*4 + x*4
						sr += int(tmp[o])
						sg += int(tmp[o+1])
						sb += int(tmp[o+2])
					}
					d := row + x*4
					px[d] = byte(float64(px[d])*(1-mix) + float64(sr/cnt)*mix)
					px[d+1] = byte(float64(px[d+1])*(1-mix) + float64(sg/cnt)*mix)
					px[d+2] = byte(float64(px[d+2])*(1-mix) + float64(sb/cnt)*mix)
				}
			}
		})

	case NodeGlow:
		thresh, intensity := fx.P0, fx.P1
		rad := maxInt(2, minInt(12, int(math.Round(fx.P2))))
		brightFB := pool.Acquire(w, h)
		defer pool.Release(brightFB)
		bright := brightFB.Pixels
		clear(bright[:w*h*4])
		parallelRows(w, h, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				off := y * w * 4
				end := off + w*4
				for i := off; i < end; i += 4 {
					lum := (0.299*float64(px[i]) + 0.587*float64(px[i+1]) + 0.114*float64(px[i+2])) / 255.0
					if lum > thresh {
						s := (lum - thresh) / math.Max(0.05, 1.0-thresh)
						bright[i] = clampByte(float64(px[i]) * s)
						bright[i+1] = clampByte(float64(px[i+1]) * s)
						bright[i+2] = clampByte(float64(px[i+2]) * s)
					}
				}
			}
		})
		// Fast wide bloom spread + additive screen back
		parallelRows(w, h, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				row := y * w * 4
				yA, yB := maxInt(0, y-rad), minInt(h-1, y+rad)
				for x := 0; x < w; x++ {
					xA, xB := maxInt(0, x-rad), minInt(w-1, x+rad)
					var sr, sg, sb int
					samples := 0
					for yy := yA; yy <= yB; yy += 2 {
						rOff := yy * w * 4
						for xx := xA; xx <= xB; xx += 2 {
							o := rOff + xx*4
							sr += int(bright[o])
							sg += int(bright[o+1])
							sb += int(bright[o+2])
							samples++
						}
					}
					if samples > 0 {
						d := row + x*4
						px[d] = clampByte(float64(px[d]) + float64(sr/samples)*intensity)
						px[d+1] = clampByte(float64(px[d+1]) + float64(sg/samples)*intensity)
						px[d+2] = clampByte(float64(px[d+2]) + float64(sb/samples)*intensity)
					}
				}
			}
		})

	case NodeMirror:
		segs := fx.P0
		rotRad := fx.P1 * math.Pi / 180.0
		srcFB := pool.Acquire(w, h)
		defer pool.Release(srcFB)
		src := srcFB.Pixels
		copy(src, px[:w*h*4])
		cx, cy := float64(w)*0.5, float64(h)*0.5
		sector := (2.0 * math.Pi) / segs
		parallelRows(w, h, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				dy := float64(y) - cy
				row := y * w * 4
				for x := 0; x < w; x++ {
					dx := float64(x) - cx
					r := math.Hypot(dx, dy)
					a := math.Atan2(dy, dx) - rotRad
					a = math.Mod(a, sector)
					if a < 0 {
						a += sector
					}
					if a > sector*0.5 {
						a = sector - a
					}
					a += rotRad
					sx := int(cx + r*math.Cos(a))
					sy := int(cy + r*math.Sin(a))
					if sx < 0 {
						sx = 0
					} else if sx >= w {
						sx = w - 1
					}
					if sy < 0 {
						sy = 0
					} else if sy >= h {
						sy = h - 1
					}
					so := (sy*w + sx) * 4
					do := row + x*4
					px[do] = src[so]
					px[do+1] = src[so+1]
					px[do+2] = src[so+2]
				}
			}
		})

	case NodeDisplace:
		amp, freq, spd := fx.P0, fx.P1, fx.P2
		srcFB := pool.Acquire(w, h)
		defer pool.Release(srcFB)
		src := srcFB.Pixels
		copy(src, px[:w*h*4])
		parallelRows(w, h, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				shiftX := int(math.Round(math.Sin(float64(y)*freq+t*spd) * amp))
				row := y * w * 4
				for x := 0; x < w; x++ {
					sx := x + shiftX
					if sx < 0 {
						sx = 0
					} else if sx >= w {
						sx = w - 1
					}
					so := row + sx*4
					do := row + x*4
					px[do] = src[so]
					px[do+1] = src[so+1]
					px[do+2] = src[so+2]
				}
			}
		})

	case NodePixelate:
		blk := int(fx.P0)
		mix := fx.P1
		parallelRows(w, h, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				sy := (y / blk) * blk
				row := y * w * 4
				sRow := sy * w * 4
				for x := 0; x < w; x++ {
					sx := (x / blk) * blk
					so := sRow + sx*4
					do := row + x*4
					px[do] = byte(float64(px[do])*(1-mix) + float64(srcAt(px, so))*mix)
					px[do+1] = byte(float64(px[do+1])*(1-mix) + float64(srcAt(px, so+1))*mix)
					px[do+2] = byte(float64(px[do+2])*(1-mix) + float64(srcAt(px, so+2))*mix)
				}
			}
		})
	}
}

func srcAt(px []byte, idx int) byte {
	if idx < 0 || idx >= len(px) {
		return 0
	}
	return px[idx]
}
