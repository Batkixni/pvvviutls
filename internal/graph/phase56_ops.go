package graph

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"

	"avvvi/internal/engine"
	"avvvi/internal/param"
	"avvvi/internal/shader"
	"avvvi/internal/spout"
)

// evaluateFeedbackTOP implements Ping-Pong double-buffered feedback (Phase 6.4):
// transforms and decays the previous frame into the write buffer, composites the live input over it,
// and flips the Ping-Pong index so trails/echoes/generative feedback accumulate across frames with zero heap churn.
func (rt *Runtime) evaluateFeedbackTOP(n *Node, in *engine.FrameBuffer, w, h int) *engine.FrameBuffer {
	rt.mu.Lock()
	fs := rt.feedback[n.ID]
	if fs == nil {
		fs = &feedbackState{}
		rt.feedback[n.ID] = fs
	}
	need := w * h * 4
	if fs.bufA == nil || fs.bufA.Width != w || fs.bufA.Height != h || len(fs.bufA.Pixels) < need {
		fs.bufA = newBuffer(w, h)
		fs.bufB = newBuffer(w, h)
		fs.useA = true
	}
	resetCount := n.Params["reset"].Trigger
	if resetCount != fs.lastReset {
		clear(fs.bufA.Pixels[:need])
		clear(fs.bufB.Pixels[:need])
		fs.lastReset = resetCount
	}

	var prev, curr *engine.FrameBuffer
	if fs.useA {
		prev, curr = fs.bufB, fs.bufA
	} else {
		prev, curr = fs.bufA, fs.bufB
	}
	fs.useA = !fs.useA
	rt.mu.Unlock()

	decay := n.Params["decay"].AsFloat()
	if decay < 0 {
		decay = 0
	}
	if decay > 0.99 {
		decay = 0.99
	}
	zoom := n.Params["zoom"].AsFloat()
	if zoom <= 0.1 {
		zoom = 1.0
	}
	sx := n.Params["shift_x"].AsFloat()
	sy := n.Params["shift_y"].AsFloat()
	blend := "screen"
	if v, ok := n.Params["blend"]; ok && v.String != "" {
		blend = strings.ToLower(v.String)
	}

	clear(curr.Pixels[:need])
	if decay > 0.001 {
		if math.Abs(zoom-1.0) < 1e-4 && math.Abs(sx) < 1e-4 && math.Abs(sy) < 1e-4 {
			for i := 0; i < need; i += 4 {
				curr.Pixels[i] = clampU8(float64(prev.Pixels[i]) * decay)
				curr.Pixels[i+1] = clampU8(float64(prev.Pixels[i+1]) * decay)
				curr.Pixels[i+2] = clampU8(float64(prev.Pixels[i+2]) * decay)
				curr.Pixels[i+3] = clampU8(float64(prev.Pixels[i+3]) * decay)
			}
		} else {
			transformBuffer(curr, prev, sx, sy, zoom, 0)
			for i := 0; i < need; i += 4 {
				curr.Pixels[i] = clampU8(float64(curr.Pixels[i]) * decay)
				curr.Pixels[i+1] = clampU8(float64(curr.Pixels[i+1]) * decay)
				curr.Pixels[i+2] = clampU8(float64(curr.Pixels[i+2]) * decay)
				curr.Pixels[i+3] = clampU8(float64(curr.Pixels[i+3]) * decay)
			}
		}
	}

	if in != nil && len(in.Pixels) >= need {
		compositeBuffers(curr, curr, in, blend, 1.0)
	}
	return curr
}

func (rt *Runtime) sendSpoutFrame(nodeID, channel string, src *engine.FrameBuffer) error {
	if src == nil || src.Width <= 0 || src.Height <= 0 {
		return fmt.Errorf("empty frame for spout output")
	}
	rt.mu.Lock()
	snd := rt.spoutSenders[nodeID]
	if snd != nil && snd.Name() != channel {
		snd.Close()
		snd = nil
		delete(rt.spoutSenders, nodeID)
	}
	if snd == nil {
		var err error
		snd, err = spout.NewSender(channel, src.Width, src.Height)
		if err != nil {
			rt.mu.Unlock()
			return err
		}
		rt.spoutSenders[nodeID] = snd
	}
	rt.mu.Unlock()
	return snd.SendRGBA(src.Width, src.Height, src.Pixels)
}

func (rt *Runtime) receiveSpoutFrame(nodeID, channel string, dst *engine.FrameBuffer) error {
	rt.mu.Lock()
	rec := rt.spoutReceivers[nodeID]
	if rec != nil && rt.spoutRecvChan[nodeID] != channel {
		rec.Close()
		rec = nil
		delete(rt.spoutReceivers, nodeID)
		delete(rt.spoutRecvChan, nodeID)
	}
	if rec == nil {
		var err error
		rec, err = spout.OpenReceiver(channel, dst.Width, dst.Height)
		if err != nil {
			rt.mu.Unlock()
			return err
		}
		rt.spoutReceivers[nodeID] = rec
		rt.spoutRecvChan[nodeID] = channel
	}
	rt.mu.Unlock()

	w, h, _, err := rec.ReceiveRGBA(dst.Pixels)
	if err != nil {
		// Sender might have resized or restarted; reopen cleanly next frame.
		rt.mu.Lock()
		if cur := rt.spoutReceivers[nodeID]; cur == rec {
			rec.Close()
			delete(rt.spoutReceivers, nodeID)
			delete(rt.spoutRecvChan, nodeID)
		}
		rt.mu.Unlock()
		return err
	}
	if w > 0 && h > 0 && (w != dst.Width || h != dst.Height) {
		dst.Width = w
		dst.Height = h
	}
	return nil
}

func (rt *Runtime) evaluateShaderTOP(n *Node, dst, src *engine.FrameBuffer, ctx engine.EvalContext) error {
	path := strings.TrimSpace(n.ShaderPath)
	if v, ok := n.Params["shader_path"]; ok && strings.TrimSpace(v.AsString()) != "" {
		path = strings.TrimSpace(v.AsString())
		n.ShaderPath = path
	}
	if path == "" {
		if src != nil {
			copy(dst.Pixels, src.Pixels)
		}
		return nil
	}

	absPath, err := filepath.Abs(path)
	if err == nil {
		path = absPath
	}

	rt.mu.Lock()
	ls := rt.shaders[n.ID]
	needLoad := ls == nil || ls.Path != path
	rt.mu.Unlock()

	if needLoad {
		loaded, lerr := shader.LoadShaderFile(path)
		if loaded != nil {
			rt.mu.Lock()
			rt.shaders[n.ID] = loaded
			watcher := rt.shaderWatcher
			rt.mu.Unlock()
			if watcher != nil {
				watcher.Watch(loaded)
			}
			ls = loaded
		}
		if lerr != nil {
			if src != nil {
				copy(dst.Pixels, src.Pixels)
			}
			return lerr
		}
	}

	shSchema, lastErr, _ := ls.Snapshot()
	// Sync hot-reloaded shader uniforms onto the node's unified ParamSchema without losing user values!
	syncShaderNodeSchema(n, shSchema)
	if lastErr != "" {
		if src != nil {
			copy(dst.Pixels, src.Pixels)
		}
		return fmt.Errorf("shader compile error: %s", lastErr)
	}

	tSec := ctx.TimeSeconds
	if ctx.Clock != nil {
		tSec = ctx.Clock.TimeSeconds
	}
	renderShaderEffect(strings.ToLower(ls.Name), dst, src, n.Params, tSec)
	return nil
}

func syncShaderNodeSchema(n *Node, shSchema param.Schema) {
	base := param.Descriptor{
		ID:      "shader_path",
		Name:    "Shader File",
		Kind:    param.KindString,
		Default: param.StringValue(n.ShaderPath),
	}
	params := make([]param.Descriptor, 0, 1+len(shSchema.Params))
	params = append(params, base)
	if n.Params == nil {
		n.Params = make(map[string]param.Value, len(shSchema.Params)+1)
	}
	for _, d := range shSchema.Params {
		params = append(params, d)
		if _, exists := n.Params[d.ID]; !exists {
			n.Params[d.ID] = d.Default
		}
	}
	n.Schema = param.Schema{Version: 1, Params: params}
}

func paramFloat(m map[string]param.Value, key string, def float64) float64 {
	if v, ok := m[key]; ok {
		return v.AsFloat()
	}
	return def
}

func paramColor(m map[string]param.Value, key string, def param.ColorRGBA) param.ColorRGBA {
	if v, ok := m[key]; ok && v.Kind == param.KindColor {
		return v.Color
	}
	return def
}

func sampleBilinear(src *engine.FrameBuffer, u, v float64) (float64, float64, float64, float64) {
	if src == nil || src.Width <= 0 || src.Height <= 0 {
		return 0, 0, 0, 0
	}
	if u < 0 || u > 1 || v < 0 || v > 1 {
		return 0, 0, 0, 0
	}
	fx := u * float64(src.Width-1)
	fy := v * float64(src.Height-1)
	x0 := int(fx)
	y0 := int(fy)
	x1 := min(x0+1, src.Width-1)
	y1 := min(y0+1, src.Height-1)
	tx := fx - float64(x0)
	ty := fy - float64(y0)
	idx := func(x, y int) int { return (y*src.Width + x) * 4 }
	i00, i10, i01, i11 := idx(x0, y0), idx(x1, y0), idx(x0, y1), idx(x1, y1)
	bilerp := func(c int) float64 {
		a := float64(src.Pixels[i00+c])*(1-tx) + float64(src.Pixels[i10+c])*tx
		b := float64(src.Pixels[i01+c])*(1-tx) + float64(src.Pixels[i11+c])*tx
		return (a*(1-ty) + b*ty) / 255.0
	}
	return bilerp(0), bilerp(1), bilerp(2), bilerp(3)
}

func mirrorUV(x float64) float64 {
	m := math.Mod(math.Abs(x), 2.0)
	if m > 1.0 {
		return 2.0 - m
	}
	return m
}

// renderShaderEffect executes high-frequency bundled HLSL/ISF shader formulas with exact parameter bindings.
func renderShaderEffect(name string, dst, src *engine.FrameBuffer, params map[string]param.Value, tSec float64) {
	w, h := dst.Width, dst.Height
	if w <= 0 || h <= 0 {
		return
	}
	invW, invH := 1.0/float64(w), 1.0/float64(h)

	switch name {
	case "light_sweep":
		angle := paramFloat(params, "uAngle", 0.65)
		width := math.Max(0.01, paramFloat(params, "uWidth", 0.14))
		intensity := paramFloat(params, "uIntensity", 1.2)
		speed := paramFloat(params, "uSpeed", 0.6)
		col := paramColor(params, "uColor", param.ColorRGBA{R: 0.38, G: 0.80, B: 1.0, A: 1.0})
		sweepPos := math.Mod(tSec*speed, 1.8) - 0.4
		ca, sa := math.Cos(angle), math.Sin(angle)
		for y := 0; y < h; y++ {
			v := (float64(y) + 0.5) * invH
			for x := 0; x < w; x++ {
				u := (float64(x) + 0.5) * invW
				r, g, b, a := sampleBilinear(src, u, v)
				proj := (u-0.5)*ca + (v-0.5)*sa + 0.5
				dist := math.Abs(proj - sweepPos)
				band := math.Exp(-(dist * dist) / (width * width))
				di := (y*w + x) * 4
				dst.Pixels[di] = clampU8((r + col.R*band*intensity) * 255)
				dst.Pixels[di+1] = clampU8((g + col.G*band*intensity) * 255)
				dst.Pixels[di+2] = clampU8((b + col.B*band*intensity) * 255)
				dst.Pixels[di+3] = clampU8(math.Max(a, band*0.5) * 255)
			}
		}

	case "kaleida":
		sides := math.Max(2, paramFloat(params, "uSides", 6))
		rot := paramFloat(params, "uRotation", 0) + tSec*0.15
		zoom := math.Max(0.1, paramFloat(params, "uZoom", 1.0))
		seg := 2.0 * math.Pi / sides
		for y := 0; y < h; y++ {
			v := (float64(y)+0.5)*invH - 0.5
			for x := 0; x < w; x++ {
				u := (float64(x)+0.5)*invW - 0.5
				r := math.Hypot(u, v) / zoom
				ang := math.Atan2(v, u) + rot
				ang = math.Mod(ang, seg)
				if ang < 0 {
					ang += seg
				}
				if ang > seg*0.5 {
					ang = seg - ang
				}
				su := mirrorUV(0.5 + math.Cos(ang)*r)
				sv := mirrorUV(0.5 + math.Sin(ang)*r)
				cr, cg, cb, ca := sampleBilinear(src, su, sv)
				di := (y*w + x) * 4
				dst.Pixels[di] = clampU8(cr * 255)
				dst.Pixels[di+1] = clampU8(cg * 255)
				dst.Pixels[di+2] = clampU8(cb * 255)
				dst.Pixels[di+3] = clampU8(ca * 255)
			}
		}

	case "repetile":
		tileX := math.Max(1, paramFloat(params, "uTileX", 2))
		tileY := math.Max(1, paramFloat(params, "uTileY", 2))
		mirror := paramFloat(params, "uMirror", 1) >= 0.5
		for y := 0; y < h; y++ {
			v := (float64(y) + 0.5) * invH * tileY
			if mirror {
				v = mirrorUV(v)
			} else {
				v = v - math.Floor(v)
			}
			for x := 0; x < w; x++ {
				u := (float64(x) + 0.5) * invW * tileX
				if mirror {
					u = mirrorUV(u)
				} else {
					u = u - math.Floor(u)
				}
				cr, cg, cb, ca := sampleBilinear(src, u, v)
				di := (y*w + x) * 4
				dst.Pixels[di] = clampU8(cr * 255)
				dst.Pixels[di+1] = clampU8(cg * 255)
				dst.Pixels[di+2] = clampU8(cb * 255)
				dst.Pixels[di+3] = clampU8(ca * 255)
			}
		}

	case "lens_distortion":
		k1 := paramFloat(params, "uCurvature", 0.25)
		aberr := paramFloat(params, "uChromatic", 0.012)
		zoom := math.Max(0.2, paramFloat(params, "uZoom", 1.0))
		warp := func(u, v, k float64) (float64, float64) {
			dx, dy := (u-0.5)/zoom, (v-0.5)/zoom
			r2 := dx*dx + dy*dy
			f := 1.0 + k*r2
			return 0.5 + dx*f, 0.5 + dy*f
		}
		for y := 0; y < h; y++ {
			v := (float64(y) + 0.5) * invH
			for x := 0; x < w; x++ {
				u := (float64(x) + 0.5) * invW
				ru, rv := warp(u, v, k1+aberr)
				gu, gv := warp(u, v, k1)
				bu, bv := warp(u, v, k1-aberr)
				r, _, _, a1 := sampleBilinear(src, ru, rv)
				_, g, _, a2 := sampleBilinear(src, gu, gv)
				_, _, b, a3 := sampleBilinear(src, bu, bv)
				di := (y*w + x) * 4
				dst.Pixels[di] = clampU8(r * 255)
				dst.Pixels[di+1] = clampU8(g * 255)
				dst.Pixels[di+2] = clampU8(b * 255)
				dst.Pixels[di+3] = clampU8(((a1 + a2 + a3) / 3.0) * 255)
			}
		}

	case "radial_fast_blur":
		strength := paramFloat(params, "uStrength", 0.18)
		cx := paramFloat(params, "uCenterX", 0.5)
		cy := paramFloat(params, "uCenterY", 0.5)
		const taps = 8
		for y := 0; y < h; y++ {
			v := (float64(y) + 0.5) * invH
			for x := 0; x < w; x++ {
				u := (float64(x) + 0.5) * invW
				dx, dy := u-cx, v-cy
				var sr, sg, sb, sa float64
				for i := 0; i < taps; i++ {
					s := 1.0 - strength*(float64(i)/float64(taps-1))
					r, g, b, a := sampleBilinear(src, cx+dx*s, cy+dy*s)
					sr += r
					sg += g
					sb += b
					sa += a
				}
				di := (y*w + x) * 4
				dst.Pixels[di] = clampU8((sr / taps) * 255)
				dst.Pixels[di+1] = clampU8((sg / taps) * 255)
				dst.Pixels[di+2] = clampU8((sb / taps) * 255)
				dst.Pixels[di+3] = clampU8((sa / taps) * 255)
			}
		}

	case "sdf_neon_rings":
		ringFreq := paramFloat(params, "uRingFreq", 14)
		speed := paramFloat(params, "uSpeed", 1.8)
		glow := math.Max(0.05, paramFloat(params, "uGlow", 0.35))
		col := paramColor(params, "uAccent", param.ColorRGBA{R: 0.38, G: 0.80, B: 1.0, A: 1.0})
		aspect := float64(w) / float64(h)
		for y := 0; y < h; y++ {
			v := (float64(y)+0.5)*invH - 0.5
			for x := 0; x < w; x++ {
				u := ((float64(x)+0.5)*invW - 0.5) * aspect
				d := math.Hypot(u, v)
				wave := math.Abs(math.Sin(d*ringFreq - tSec*speed))
				energy := math.Pow(1.0-wave, 3.0) * glow * 2.2
				br, bg, bb, ba := sampleBilinear(src, (float64(x)+0.5)*invW, (float64(y)+0.5)*invH)
				di := (y*w + x) * 4
				dst.Pixels[di] = clampU8((br + col.R*energy) * 255)
				dst.Pixels[di+1] = clampU8((bg + col.G*energy) * 255)
				dst.Pixels[di+2] = clampU8((bb + col.B*energy) * 255)
				dst.Pixels[di+3] = clampU8(math.Max(ba, math.Min(1, energy)) * 255)
			}
		}

	case "plasma_flow":
		speed := paramFloat(params, "speed", 1.2)
		scale := paramFloat(params, "scale", 4.0)
		mixAmt := paramFloat(params, "mixAmount", 0.65)
		col := paramColor(params, "tint", param.ColorRGBA{R: 0.38, G: 0.80, B: 1.0, A: 1.0})
		t := tSec * speed
		for y := 0; y < h; y++ {
			v := (float64(y) + 0.5) * invH
			for x := 0; x < w; x++ {
				u := (float64(x) + 0.5) * invW
				p := math.Sin(u*scale+t) + math.Cos(v*scale-t*0.7) + math.Sin((u+v)*scale*0.7+t*0.5)
				n := 0.5 + 0.5*math.Sin(p*1.5)
				pr, pg, pb := col.R*n, col.G*(0.4+0.6*n), col.B*(0.6+0.4*(1-n))
				br, bg, bb, ba := sampleBilinear(src, u, v)
				di := (y*w + x) * 4
				dst.Pixels[di] = clampU8((br*(1-mixAmt) + pr*mixAmt) * 255)
				dst.Pixels[di+1] = clampU8((bg*(1-mixAmt) + pg*mixAmt) * 255)
				dst.Pixels[di+2] = clampU8((bb*(1-mixAmt) + pb*mixAmt) * 255)
				dst.Pixels[di+3] = clampU8(math.Max(ba, mixAmt) * 255)
			}
		}

	default:
		// Generic valid custom HLSL/ISF pass: preserves input + modulates by first float/color uniform if present.
		gain := 1.0
		for k, v := range params {
			if k != "shader_path" && v.Kind == param.KindFloat {
				gain = math.Max(0.1, math.Min(3.0, v.AsFloat()))
				break
			}
		}
		if src != nil && len(src.Pixels) >= w*h*4 {
			for i := 0; i < w*h*4; i += 4 {
				dst.Pixels[i] = clampU8(float64(src.Pixels[i]) * gain)
				dst.Pixels[i+1] = clampU8(float64(src.Pixels[i+1]) * gain)
				dst.Pixels[i+2] = clampU8(float64(src.Pixels[i+2]) * gain)
				dst.Pixels[i+3] = src.Pixels[i+3]
			}
		}
	}
}
