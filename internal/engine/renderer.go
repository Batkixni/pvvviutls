package engine

import (
	"math"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"

	"avvvi/internal/param"
)

// parallelRows splits scanline loops across CPU cores when the frame is large enough
// to amortize goroutine fan-out (typically >= 64k pixels, e.g. 320x200+).
func parallelRows(w, h int, fn func(y0, y1 int)) {
	workers := runtime.NumCPU()
	if workers < 2 || w*h < 48000 || h < 32 {
		fn(0, h)
		return
	}
	if workers > 8 {
		workers = 8
	}
	var wg sync.WaitGroup
	wg.Add(workers)
	chunk := (h + workers - 1) / workers
	for i := 0; i < workers; i++ {
		y0 := i * chunk
		y1 := y0 + chunk
		if y0 >= h {
			wg.Done()
			continue
		}
		if y1 > h {
			y1 = h
		}
		go func(a, b int) {
			defer wg.Done()
			fn(a, b)
		}(y0, y1)
	}
	wg.Wait()
}

// FrameBuffer is a reusable RGBA pixel buffer pooled to keep the render hot-path allocation-free.
type FrameBuffer struct {
	Width  int
	Height int
	Pixels []byte // tightly packed RGBA, length = Width * Height * 4
}

// FramePool manages reusable FrameBuffers for zero-allocation 60fps+ rendering.
type FramePool struct {
	mu   sync.Mutex
	pool map[uint64]*sync.Pool
}

// NewFramePool constructs a FramePool.
func NewFramePool() *FramePool {
	return &FramePool{
		pool: make(map[uint64]*sync.Pool),
	}
}

func sizeKey(w, h int) uint64 {
	return (uint64(uint32(w)) << 32) | uint64(uint32(h))
}

func (fp *FramePool) getPool(w, h int) *sync.Pool {
	key := sizeKey(w, h)
	fp.mu.Lock()
	defer fp.mu.Unlock()
	p, ok := fp.pool[key]
	if !ok {
		need := w * h * 4
		p = &sync.Pool{
			New: func() any {
				return &FrameBuffer{
					Width:  w,
					Height: h,
					Pixels: make([]byte, need),
				}
			},
		}
		fp.pool[key] = p
	}
	return p
}

// Acquire returns a FrameBuffer of the given dimensions from the pool.
func (fp *FramePool) Acquire(w, h int) *FrameBuffer {
	if w <= 0 {
		w = 1
	}
	if h <= 0 {
		h = 1
	}
	fb := fp.getPool(w, h).Get().(*FrameBuffer)
	fb.Width = w
	fb.Height = h
	return fb
}

// Release returns a FrameBuffer to the pool for reuse.
func (fp *FramePool) Release(fb *FrameBuffer) {
	if fb == nil || fb.Width <= 0 || fb.Height <= 0 {
		return
	}
	fp.getPool(fb.Width, fb.Height).Put(fb)
}

// Reset drops all pooled FrameBuffers so Go GC + debug.FreeOSMemory can return RAM to Windows.
func (fp *FramePool) Reset() {
	fp.mu.Lock()
	fp.pool = make(map[uint64]*sync.Pool)
	fp.mu.Unlock()
}

// PluginRenderFunc executes an out-of-process .aex/.ofx/.ec effect on an RGBA8 frame.
type PluginRenderFunc func(nodeID, helper, pluginPath, effectID string, width, height int, timeSec, fps float64, params []EvaluatedPluginParam, src, dst []byte) error

// WebSourceRenderFunc renders a pvv-web.json Web Source offscreen into a transparent RGBA8 buffer.
type WebSourceRenderFunc func(clipID, manifestPath string, width, height, frame int, timeSec float64, params map[string]param.Value, dst []byte) error

// Evaluator evaluates the live DAG + Timeline deterministically and renders frames.
type Evaluator struct {
	Pool            *FramePool
	RenderPlugin    PluginRenderFunc
	RenderWebSource WebSourceRenderFunc
	activeProject   *Project // set transiently during RenderFrame / RenderInto for nested Pre-Comp lookup
	compDepth       int      // recursion guard for nested Pre-Comps (max 4)
}

// NewEvaluator creates a deterministic Evaluator with a shared FramePool.
func NewEvaluator() *Evaluator {
	return &Evaluator{Pool: NewFramePool()}
}

// evaluateSignalGraph walks the DAG in topological order and computes live float outputs
// for all signal operators — EVERY parameter supports keyframes via EvalParam(p, frame)!
func evaluateSignalGraph(g *NodeGraph, frame int, t float64) map[string]float64 {
	out := make(map[string]float64)
	if g == nil {
		return out
	}
	order, err := g.TopologicalOrder()
	if err != nil {
		order = g.Nodes
	}
	for _, nd := range order {
		if nd.Bypassed || !nd.IsSignalOperator() {
			continue
		}
		inVals := make(map[string]float64, 2)
		for _, e := range g.Edges {
			if e.ToNodeID == nd.ID {
				if v, ok := out[e.FromNodeID]; ok {
					inVals[e.ToPortID] = v
				}
			}
		}

		var val float64
		switch nd.Kind {
		case NodeLFO:
			freq := paramEvalOr(nd.Param("freq"), frame, 0.75)
			amp := paramEvalOr(nd.Param("amp"), frame, 0.25)
			off := paramEvalOr(nd.Param("offset"), frame, 0.0)
			wave := int(math.Round(paramEvalOr(nd.Param("wave"), frame, 0)))
			phase := math.Mod(t*freq, 1.0)
			if phase < 0 {
				phase += 1
			}
			var raw float64
			switch wave {
			case 1: // Triangle
				raw = 1.0 - 4.0*math.Abs(phase-0.5)
			case 2: // Sawtooth
				raw = 2.0*phase - 1.0
			case 3: // Pulse / Square
				if phase < 0.5 {
					raw = 1.0
				} else {
					raw = -1.0
				}
			default: // Sine
				raw = math.Sin(phase * math.Pi * 2.0)
			}
			val = off + raw*amp

		case NodeBeatClock:
			bpm := paramEvalOr(nd.Param("bpm"), frame, 120.0)
			if bpm < 20 {
				bpm = 20
			}
			beats := t * (bpm / 60.0)
			frac := beats - math.Floor(beats)
			val = math.Exp(-frac * 5.0)

		case NodeNoise1D:
			speed := paramEvalOr(nd.Param("speed"), frame, 1.2)
			amp := paramEvalOr(nd.Param("amp"), frame, 0.35)
			val = valueNoise1D(t*speed) * amp

		case NodeMathOp:
			a := inVals["a"]
			b := inVals["b"]
			scale := paramEvalOr(nd.Param("scale"), frame, 1.0)
			bias := paramEvalOr(nd.Param("bias"), frame, 0.0)
			mode := int(math.Round(paramEvalOr(nd.Param("mode"), frame, 0)))
			switch mode {
			case 1: // Multiply
				val = (a * b) * scale + bias
			case 2: // Clamp 0..1
				val = clamp01(a*scale + bias)
			default: // Add / Scale+Bias
				val = (a+b)*scale + bias
			}
		default:
			if v, ok := evaluateExtendedSignal(nd, frame, inVals); ok {
				val = v
			}
		}

		nd.LiveValue = val
		nd.PushHistory(val)
		out[nd.ID] = val
	}
	return out
}

func paramEvalOr(p *ParamSpec, frame int, fallback float64) float64 {
	if p == nil {
		return fallback
	}
	return EvalParam(p, frame)
}

func paramValOr(p *ParamSpec, fallback float64) float64 {
	if p == nil {
		return fallback
	}
	return p.Value
}

func valueNoise1D(x float64) float64 {
	xi := math.Floor(x)
	f := x - xi
	u := f * f * (3.0 - 2.0*f)
	h0 := hash1D(int(xi))
	h1 := hash1D(int(xi) + 1)
	return (h0 + (h1-h0)*u)*2.0 - 1.0
}

func hash1D(n int) float64 {
	x := math.Sin(float64(n)*127.1+311.7) * 43758.5453123
	return x - math.Floor(x)
}

// Evaluate computes the deterministic SceneState for a given frame, executing:
// 1. Live vvvv/TiXL signal DAG operators (LFO / BeatClock / Noise1D / MathOp)
// 2. Reachability check against Master Output (disconnecting a node actually hides it)
// 3. AviUtl Group Control parenting, 2.5D Camera perspective, Filter Objects & Scripts!
func buildExprLayerRef(c *Clip, localFrame int, fps float64, w, h int) ExprLayerRef {
	lr := ExprLayerRef{
		Name:     c.Name,
		Index:    c.LayerIndex + 1,
		InPoint:  float64(c.StartFrame) / fps,
		OutPoint: float64(c.EndFrame()) / fps,
		Width:    float64(w),
		Height:   float64(h),
		PosX:     evalOrDefault(c.Param("pos_x"), localFrame, 0),
		PosY:     evalOrDefault(c.Param("pos_y"), localFrame, 0),
		PosZ:     evalOrDefault(c.Param("pos_z"), localFrame, 0),
		Scale:    evalOrDefault(c.Param("scale"), localFrame, 1.0),
		Rotation: evalOrDefault(c.Param("rotation"), localFrame, 0),
		Opacity:  evalOrDefault(c.Param("opacity"), localFrame, 1.0),
		AnchorX:  c.AnchorX,
		AnchorY:  c.AnchorY,
	}
	if len(c.Effects) > 0 {
		lr.Effects = make(map[string]map[string]float64, len(c.Effects))
		for ei := range c.Effects {
			ef := &c.Effects[ei]
			pm := make(map[string]float64, len(ef.Params)*2)
			for pi := range ef.Params {
				v := EvalParam(&ef.Params[pi], localFrame)
				pm[strings.ToLower(ef.Params[pi].Key)] = v
				if ef.Params[pi].Label != "" {
					pm[strings.ToLower(ef.Params[pi].Label)] = v
				}
			}
			lr.Effects[ef.Name] = pm
		}
	}
	return lr
}

func evalClipParamEx(p *ParamSpec, c *Clip, sc *Scene, localFrame int, fps float64, proj *Project, allLayers []ExprLayerRef, selfRef *ExprLayerRef, fallback float64) float64 {
	if p == nil {
		return fallback
	}
	base := EvalParam(p, localFrame)
	if p.Expression == "" {
		return base
	}
	w, h := proj.Width, proj.Height
	compDur := float64(proj.DurationFrames) / fps
	compName := proj.Name
	numLayers := 0
	if sc != nil {
		if sc.Width > 0 && sc.Height > 0 {
			w, h = sc.Width, sc.Height
		}
		if sc.DurationFrames > 0 {
			compDur = float64(sc.DurationFrames) / fps
		}
		if sc.Name != "" {
			compName = sc.Name
		}
		numLayers = len(sc.Layers)
	}
	res, err := EvalExpression(p.Expression, ExprContext{
		Time:      float64(c.StartFrame+localFrame) / fps,
		Frame:     localFrame,
		FPS:       fps,
		Value:     base,
		Index:     c.LayerIndex + 1,
		LayerName: c.Name,
		CompName:  compName,
		Width:     float64(w),
		Height:    float64(h),
		Duration:  float64(c.Duration) / fps,
		CompDur:   compDur,
		InPoint:   float64(c.StartFrame) / fps,
		OutPoint:  float64(c.EndFrame()) / fps,
		NumLayers: numLayers,
		Param:     p,
		Seed:      c.LayerIndex*31 + len(p.Key)*7,
		LayerRef:  selfRef,
		AllLayers: allLayers,
	})
	if err != nil {
		return base
	}
	return res
}

func evalClipParam(p *ParamSpec, c *Clip, localFrame int, fps float64, proj *Project, fallback float64) float64 {
	return evalClipParamEx(p, c, proj.Scene, localFrame, fps, proj, nil, nil, fallback)
}

func (e *Evaluator) Evaluate(p *Project, frame int, dst *SceneState) SceneState {
	return e.EvaluateScene(p, p.Scene, frame, dst)
}

// EvaluateScene evaluates a specific Composition (*Scene) at frame (used by active comp AND nested Pre-Comps & Multi-Preview!).
func (e *Evaluator) EvaluateScene(p *Project, sc *Scene, frame int, dst *SceneState) SceneState {
	var state SceneState
	if dst != nil {
		state = *dst
		state.ActiveClips = state.ActiveClips[:0]
	}

	p.RLock()
	defer p.RUnlock()

	if sc == nil {
		sc = p.Scene
	}

	if frame < 0 {
		frame = 0
	}
	durFrames := p.DurationFrames
	if sc != nil && sc.DurationFrames > 0 {
		durFrames = sc.DurationFrames
	}
	if durFrames > 0 && frame >= durFrames {
		frame = frame % durFrames
	}

	fps := p.FPS
	if sc != nil && sc.FPS > 0 {
		fps = sc.FPS
	}
	if fps <= 0 {
		fps = 60
	}

	// Slow Shutter cadence stepping (works in BOTH 2D and 3D modes for stepped slow-shutter feel!)
	effectiveFrame := frame
	slowFPS := p.SlowShutterFPS
	if sc != nil && sc.SlowShutterFPS > 0 {
		slowFPS = sc.SlowShutterFPS
	}
	if slowFPS > 0 && slowFPS < fps {
		stepFrames := math.Max(1.0, math.Round(fps/slowFPS))
		effectiveFrame = int(math.Floor(float64(frame)/stepFrames) * stepFrames)
	}

	state.Frame = effectiveFrame
	state.TimeSeconds = float64(effectiveFrame) / fps
	state.Width = p.Width
	state.Height = p.Height
	if sc != nil && sc.Width > 0 && sc.Height > 0 {
		state.Width = sc.Width
		state.Height = sc.Height
	}
	state.FPS = fps
	state.SignalPulse = 0.5 + 0.5*math.Sin(state.TimeSeconds*math.Pi*2.0)
	shutter := p.ShutterAngle
	if sc != nil && sc.ShutterAngle > 0 {
		shutter = sc.ShutterAngle
	}
	if shutter <= 0 {
		shutter = 180
	}
	state.Camera = CameraState{
		FocalLength:    1.0,
		ShutterAngle:   shutter,
		SlowShutterFPS: slowFPS,
	}

	if sc == nil {
		return state
	}

	// Step 1: Evaluate live signal DAG (with keyframed node parameters!) & compute Master Output reachability.
	g := sc.Graph
	sigVals := evaluateSignalGraph(g, effectiveFrame, state.TimeSeconds)
	var reachable map[string]bool
	if g != nil && g.NodeByID("node-out") != nil {
		reachable = g.ReachableUpstream("node-out")
	}

	anySolo := false
	layerMuted := make([]bool, len(sc.Layers))
	layerSolo := make([]bool, len(sc.Layers))
	for i, l := range sc.Layers {
		layerMuted[i] = l.Muted
		layerSolo[i] = l.Solo
		if l.Solo {
			anySolo = true
		}
	}

	// Collect active Group Control & Camera Control clips first.
	type groupMod struct {
		startLayer, endLayer int
		dx, dy, dz           float64
		scale, rot, opacity  float64
	}
	var groups []groupMod

	for _, c := range sc.Clips {
		if !c.ContainsFrame(effectiveFrame) {
			continue
		}
		if c.LayerIndex >= 0 && c.LayerIndex < len(sc.Layers) {
			if layerMuted[c.LayerIndex] || (anySolo && !layerSolo[c.LayerIndex]) {
				continue
			}
		}
		lf := effectiveFrame - c.StartFrame
		if c.Kind == ClipKindCamera {
			camSlow := evalClipParam(c.Param("slow_shutter"), c, lf, fps, p, slowFPS)
			if camSlow > 0 && camSlow < fps {
				stepF := math.Max(1.0, math.Round(fps/camSlow))
				effectiveFrame = int(math.Floor(float64(frame)/stepF) * stepF)
				state.Frame = effectiveFrame
				state.TimeSeconds = float64(effectiveFrame) / fps
				lf = effectiveFrame - c.StartFrame
			}
			state.Camera = CameraState{
				Active:         true,
				X:              evalClipParam(c.Param("pos_x"), c, lf, fps, p, 0),
				Y:              evalClipParam(c.Param("pos_y"), c, lf, fps, p, 0),
				Z:              evalClipParam(c.Param("pos_z"), c, lf, fps, p, 0),
				RotX:           evalClipParam(c.Param("rot_x"), c, lf, fps, p, 0),
				RotY:           evalClipParam(c.Param("rot_y"), c, lf, fps, p, 0),
				FocalLength:    math.Max(0.25, evalClipParam(c.Param("scale"), c, lf, fps, p, 1.0)),
				DOF:            evalClipParam(c.Param("param_a"), c, lf, fps, p, 0),
				FocusDistance:  evalClipParam(c.Param("focus_dist"), c, lf, fps, p, 0),
				Aperture:       evalClipParam(c.Param("aperture"), c, lf, fps, p, 0.5),
				ShutterAngle:   evalClipParam(c.Param("shutter_angle"), c, lf, fps, p, shutter),
				SlowShutterFPS: camSlow,
			}
			continue
		}
		if c.Kind == ClipKindGroup {
			endL := len(sc.Layers) - 1
			if c.TargetRange > 0 && c.LayerIndex+c.TargetRange < endL {
				endL = c.LayerIndex + c.TargetRange
			}
			groups = append(groups, groupMod{
				startLayer: c.LayerIndex + 1,
				endLayer:   endL,
				dx:         evalClipParam(c.Param("pos_x"), c, lf, fps, p, 0),
				dy:         evalClipParam(c.Param("pos_y"), c, lf, fps, p, 0),
				dz:         evalClipParam(c.Param("pos_z"), c, lf, fps, p, 0),
				scale:      evalClipParam(c.Param("scale"), c, lf, fps, p, 1.0),
				rot:        evalClipParam(c.Param("rotation"), c, lf, fps, p, 0),
				opacity:    evalClipParam(c.Param("opacity"), c, lf, fps, p, 1.0),
			})
		}
	}

	// Pre-build lightweight layer snapshots only if any clip in this comp uses an expression
	hasAnyExpr := false
	for _, c := range sc.Clips {
		for pi := range c.Params {
			if c.Params[pi].Expression != "" {
				hasAnyExpr = true
				break
			}
		}
		if hasAnyExpr {
			break
		}
		for ei := range c.Effects {
			for pi := range c.Effects[ei].Params {
				if c.Effects[ei].Params[pi].Expression != "" {
					hasAnyExpr = true
					break
				}
			}
		}
		for mi := range c.Masks {
			for pi := range c.Masks[mi].Params {
				if c.Masks[mi].Params[pi].Expression != "" {
					hasAnyExpr = true
					break
				}
			}
		}
	}
	var allExprLayers []ExprLayerRef
	if hasAnyExpr {
		allExprLayers = make([]ExprLayerRef, 0, len(sc.Clips))
		for _, c := range sc.Clips {
			allExprLayers = append(allExprLayers, buildExprLayerRef(c, effectiveFrame-c.StartFrame, fps, state.Width, state.Height))
		}
	}

	// Evaluate visual, filter, shader, text, script, comp, and plugin clips.
	for _, c := range sc.Clips {
		if !c.ContainsFrame(effectiveFrame) || c.Kind == ClipKindGroup || c.Kind == ClipKindCamera {
			continue
		}
		if c.LayerIndex >= 0 && c.LayerIndex < len(sc.Layers) {
			if layerMuted[c.LayerIndex] {
				continue
			}
			if anySolo && !layerSolo[c.LayerIndex] {
				continue
			}
		}

		workerDead := false
		if g != nil && c.NodeID != "" {
			if node := g.NodeByID(c.NodeID); node != nil {
				if node.Bypassed {
					continue
				}
				// If a visual node was disconnected from Composite Out in Patch, skip rendering it!
				if reachable != nil && !reachable[node.ID] {
					continue
				}
				workerDead = node.WorkerStatus == WorkerCrashed
			}
		}

		localFrame := effectiveFrame - c.StartFrame
		progress := 0.0
		if c.Duration > 0 {
			progress = float64(localFrame) / float64(c.Duration)
		}

		// Evaluate optional keyframed RGB colors, Text props & Shape props per frame!
		var evalText *TextProps
		if c.Text != nil {
			tc := *c.Text
			if pr := c.Param("font_size"); pr != nil {
				tc.FontSize = EvalParam(pr, localFrame)
			}
			if pr := c.Param("tracking"); pr != nil {
				tc.Tracking = EvalParam(pr, localFrame)
			}
			if pr := c.Param("line_height"); pr != nil {
				tc.LineHeight = EvalParam(pr, localFrame)
			}
			if pr := c.Param("stroke_width"); pr != nil {
				tc.StrokeWidth = EvalParam(pr, localFrame)
			}
			if pr := c.Param("reveal"); pr != nil {
				tc.Reveal = EvalParam(pr, localFrame) / 100.0
			}
			if pr := c.Param("wave_amp"); pr != nil {
				tc.WaveAmp = EvalParam(pr, localFrame)
			}
			evalText = &tc
		}
		var evalShape *ShapeProps
		if c.Shape != nil {
			sc := *c.Shape
			if pr := c.Param("stroke_width"); pr != nil {
				sc.StrokeWidth = EvalParam(pr, localFrame)
			}
			if pr := c.Param("corner_radius"); pr != nil {
				sc.CornerRadius = EvalParam(pr, localFrame)
			}
			if pr := c.Param("points"); pr != nil {
				sc.Points = maxInt(3, int(math.Round(EvalParam(pr, localFrame))))
			}
			if pr := c.Param("inner_ratio"); pr != nil {
				sc.InnerRatio = EvalParam(pr, localFrame)
			}
			if pr := c.Param("trim_start"); pr != nil {
				sc.TrimStart = EvalParam(pr, localFrame)
			}
			if pr := c.Param("trim_end"); pr != nil {
				sc.TrimEnd = EvalParam(pr, localFrame)
			}
			if pr := c.Param("trim_offset"); pr != nil {
				sc.TrimOffset = EvalParam(pr, localFrame)
			}
			evalShape = &sc
		}

		cr, cg, cb := c.ColorR, c.ColorG, c.ColorB
		if pr := c.Param("color_r"); pr != nil {
			cr = EvalParam(pr, localFrame)
		}
		if pr := c.Param("color_g"); pr != nil {
			cg = EvalParam(pr, localFrame)
		}
		if pr := c.Param("color_b"); pr != nil {
			cb = EvalParam(pr, localFrame)
		}

		var selfRef *ExprLayerRef
		if hasAnyExpr {
			r := buildExprLayerRef(c, localFrame, fps, state.Width, state.Height)
			selfRef = &r
		}

		anchorX := evalClipParamEx(c.Param("anchor_x"), c, sc, localFrame, fps, p, allExprLayers, selfRef, c.AnchorX)
		anchorY := evalClipParamEx(c.Param("anchor_y"), c, sc, localFrame, fps, p, allExprLayers, selfRef, c.AnchorY)
		rotX := evalClipParamEx(c.Param("rot_x"), c, sc, localFrame, fps, p, allExprLayers, selfRef, 0)
		rotY := evalClipParamEx(c.Param("rot_y"), c, sc, localFrame, fps, p, allExprLayers, selfRef, 0)
		posZ := evalClipParamEx(c.Param("pos_z"), c, sc, localFrame, fps, p, allExprLayers, selfRef, 0)

		dofBlur := 0.0
		if state.Camera.Active && state.Camera.DOF > 0.01 && c.Is3D {
			dist := math.Abs(posZ - state.Camera.FocusDistance)
			dofBlur = clamp01(dist * state.Camera.Aperture * state.Camera.DOF * 1.4)
		}

		ec := EvaluatedClip{
			ClipID:         c.ID,
			Name:           c.Name,
			Kind:           c.Kind,
			LayerIndex:     c.LayerIndex,
			LocalFrame:     localFrame,
			Progress:       progress,
			Blend:          c.Blend,
			ColorR:         cr,
			ColorG:         cg,
			ColorB:         cb,
			NodeID:         c.NodeID,
			MediaFit:       c.MediaFit,
			GradientMode:   c.GradientMode,
			PluginPath:     c.PluginPath,
			PluginEffectID: c.PluginEffectID,
			PluginHelper:   c.PluginHelper,
			CompID:         c.CompID,
			Is3D:           c.Is3D,
			MotionBlur:     c.MotionBlur,
			AnchorX:        anchorX,
			AnchorY:        anchorY,
			RotX:           rotX + state.Camera.RotX,
			RotY:           rotY + state.Camera.RotY,
			DOFBlur:        dofBlur,
			PathPoints:     c.PathPoints,
			Text:           evalText,
			Shape:          evalShape,
			TargetRange:    c.TargetRange,
			TextContent:    c.TextContent,
			PosX:           evalClipParamEx(c.Param("pos_x"), c, sc, localFrame, fps, p, allExprLayers, selfRef, 0) - anchorX*0.25,
			PosY:           evalClipParamEx(c.Param("pos_y"), c, sc, localFrame, fps, p, allExprLayers, selfRef, 0) - anchorY*0.25,
			PosZ:           posZ,
			Scale:          evalClipParamEx(c.Param("scale"), c, sc, localFrame, fps, p, allExprLayers, selfRef, 1.0),
			Rotation:       evalClipParamEx(c.Param("rotation"), c, sc, localFrame, fps, p, allExprLayers, selfRef, 0),
			Opacity:        evalClipParamEx(c.Param("opacity"), c, sc, localFrame, fps, p, allExprLayers, selfRef, 1.0),
			ParamA:         evalClipParamEx(c.Param("param_a"), c, sc, localFrame, fps, p, allExprLayers, selfRef, 0),
			ParamB:         evalClipParamEx(c.Param("param_b"), c, sc, localFrame, fps, p, allExprLayers, selfRef, 0),
			ParamC:         evalClipParamEx(c.Param("param_c"), c, sc, localFrame, fps, p, allExprLayers, selfRef, 0),
			WorkerDead:     workerDead,
		}

		// Evaluate Web Source parameters (keyframeable numeric + string/color values)
		if c.Kind == ClipKindWeb && c.WebManifestPath != "" {
			ec.WebManifestPath = c.WebManifestPath
			wp := make(map[string]param.Value, len(c.WebStrings)+len(c.Params))
			for k, v := range c.WebStrings {
				if strings.HasPrefix(v, "#") {
					if col, cerr := param.ParseHexColor(v); cerr == nil {
						wp[k] = param.Value{Kind: param.KindColor, Color: col}
						continue
					}
				}
				wp[k] = param.StringValue(v)
			}
			for pi := range c.Params {
				ps := &c.Params[pi]
				if strings.HasPrefix(ps.Key, "web_") {
					id := strings.TrimPrefix(ps.Key, "web_")
					v := evalClipParamEx(ps, c, sc, localFrame, fps, p, allExprLayers, selfRef, ps.Value)
					switch param.Kind(ps.PluginType) {
					case param.KindInt:
						wp[id] = param.IntValue(int64(math.Round(v)))
					case param.KindBool:
						wp[id] = param.BoolValue(v >= 0.5)
					case param.KindSelect:
						idx := int(math.Round(v))
						lbl := ""
						if idx >= 0 && idx < len(ps.Options) {
							lbl = ps.Options[idx]
						}
						wp[id] = param.SelectValue(lbl, idx)
					default:
						wp[id] = param.FloatValue(v)
					}
				}
			}
			ec.WebParams = wp
		}

		// Evaluate stackable layer effects (both built-in FX & .aex/.ofx plugins!)
		for ei := range c.Effects {
			ef := &c.Effects[ei]
			if !ef.Enabled {
				continue
			}
			evEf := EvaluatedClipEffect{
				ID:             ef.ID,
				Name:           ef.Name,
				Kind:           ef.Kind,
				PluginPath:     ef.PluginPath,
				PluginEffectID: ef.PluginEffectID,
				PluginHelper:   ef.PluginHelper,
				Values:         make(map[string]float64, len(ef.Params)),
			}
			for pi := range ef.Params {
				prm := &ef.Params[pi]
				val := evalClipParamEx(prm, c, sc, localFrame, fps, p, allExprLayers, selfRef, prm.Default)
				evEf.Values[prm.Key] = val
				if ef.Kind == "plugin" && prm.IsPluginParam() &&
					prm.PluginType != "button" && prm.PluginAex != "button" &&
					prm.PluginType != "color" && prm.PluginAex != "color" &&
					prm.PluginType != "point" && prm.PluginAex != "point" {
					pv := val
					if prm.PluginAex == "int" || prm.PluginAex == "popup" {
						pv = math.Round(pv)
					}
					if prm.PluginAex == "checkbox" {
						if pv >= 0.5 {
							pv = 1.0
						} else {
							pv = 0.0
						}
					}
					evEf.PluginParams = append(evEf.PluginParams, EvaluatedPluginParam{
						ID:    prm.PluginParamID,
						Index: prm.PluginIndex,
						Aex:   prm.PluginAex,
						Type:  prm.PluginType,
						Value: pv,
					})
				}
			}
			ec.Effects = append(ec.Effects, evEf)
		}

		// Evaluate Studio per-layer local Sub-Patch node graph (no forced 1:1 global graph sync!)
		if c.SubPatch != nil && len(c.SubPatch.Nodes) > 0 {
			ec.SubPatchFX = collectLiveNodeFX(c.SubPatch, localFrame, nil, nil)
		}

		// Evaluate stackable layer masks
		for mi := range c.Masks {
			mk := &c.Masks[mi]
			ec.Masks = append(ec.Masks, EvaluatedMask{
				Mode:      mk.Mode,
				Inverted:  mk.Inverted,
				Shape:     mk.Shape,
				Points:    mk.Points,
				PosX:      evalClipParamEx(mk.Param("pos_x"), c, sc, localFrame, fps, p, allExprLayers, selfRef, 0),
				PosY:      evalClipParamEx(mk.Param("pos_y"), c, sc, localFrame, fps, p, allExprLayers, selfRef, 0),
				Width:     evalClipParamEx(mk.Param("width"), c, sc, localFrame, fps, p, allExprLayers, selfRef, 0.55),
				Height:    evalClipParamEx(mk.Param("height"), c, sc, localFrame, fps, p, allExprLayers, selfRef, 0.55),
				Feather:   evalClipParamEx(mk.Param("feather"), c, sc, localFrame, fps, p, allExprLayers, selfRef, 0),
				Opacity:   evalClipParamEx(mk.Param("opacity"), c, sc, localFrame, fps, p, allExprLayers, selfRef, 1.0),
				Expansion: evalClipParamEx(mk.Param("expansion"), c, sc, localFrame, fps, p, allExprLayers, selfRef, 0),
			})
		}

		if c.Kind == ClipKindPlugin && c.PluginPath != "" {
			for pi := range c.Params {
				prm := &c.Params[pi]
				if !prm.IsPluginParam() || prm.PluginType == "button" || prm.PluginAex == "button" {
					continue
				}
				val := EvalParam(prm, localFrame)
				// Allow Patch Signal wires to modulate plugin parameters dynamically!
				if g != nil && c.NodeID != "" {
					for _, edge := range g.Edges {
						if edge.ToNodeID == c.NodeID && (edge.ToPortID == prm.Key || (edge.ToPortID == "param_a" && pi == 0)) {
							if sig, ok := sigVals[edge.FromNodeID]; ok {
								span := prm.Max - prm.Min
								if span <= 0 {
									span = 1.0
								}
								val += sig * span * 0.25
								if prm.Max > prm.Min {
									val = math.Max(prm.Min, math.Min(prm.Max, val))
								}
							}
						}
					}
				}
				if prm.PluginAex == "int" || prm.PluginAex == "popup" {
					val = math.Round(val)
				}
				if prm.PluginAex == "checkbox" {
					if val >= 0.5 {
						val = 1.0
					} else {
						val = 0.0
					}
				}
				ec.PluginParams = append(ec.PluginParams, EvaluatedPluginParam{
					ID:    prm.PluginParamID,
					Index: prm.PluginIndex,
					Aex:   prm.PluginAex,
					Type:  prm.PluginType,
					Value: val,
				})
			}
		}

		if c.AssetID != "" {
			if asset := p.MediaByID(c.AssetID); asset != nil {
				if asset.Kind == MediaAudio {
					// Pure audio clips play through the real-time audio mixer and never draw visual overlays.
					continue
				}
				if asset.Kind == MediaVideo {
					if vw, vh, vpx := VideoFrameAt(asset, localFrame, fps); vw > 0 && vh > 0 && len(vpx) > 0 {
						ec.AssetW = vw
						ec.AssetH = vh
						ec.AssetPixels = vpx
					}
				} else if len(asset.Pixels) > 0 {
					ec.AssetW = asset.Width
					ec.AssetH = asset.Height
					ec.AssetPixels = asset.Pixels
				}
			}
		}

		// Inject live signal wires targeting this node's float ports!
		if g != nil && c.NodeID != "" {
			for _, edge := range g.Edges {
				if edge.ToNodeID != c.NodeID {
					continue
				}
				sig, ok := sigVals[edge.FromNodeID]
				if !ok {
					continue
				}
				switch edge.ToPortID {
				case "scale", "kf":
					ec.Scale = math.Max(0.05, ec.Scale+sig)
				case "rotation", "angle":
					ec.Rotation += sig * 180.0
				case "pos_x":
					ec.PosX += sig
				case "pos_y":
					ec.PosY += sig
				case "opacity":
					ec.Opacity = clamp01(ec.Opacity + sig)
				case "param_a":
					ec.ParamA = clamp01(ec.ParamA + sig)
				}
			}
		}

		// Apply AviUtl Group Control parenting to layers in range.
		for _, gm := range groups {
			if c.LayerIndex >= gm.startLayer && c.LayerIndex <= gm.endLayer {
				ec.PosX += gm.dx
				ec.PosY += gm.dy
				ec.PosZ += gm.dz
				ec.Scale *= gm.scale
				ec.Rotation += gm.rot
				ec.Opacity *= gm.opacity
			}
		}

		// Apply AviUtl 2.5D Camera perspective projection if a Camera Control is active.
		if state.Camera.Active && c.Kind != ClipKindSolid && c.Kind != ClipKindShader && c.Kind != ClipKindFilter && c.Kind != ClipKindPlugin {
			dz := (ec.PosZ - state.Camera.Z) + state.Camera.FocalLength
			if dz < 0.15 {
				dz = 0.15
			}
			persp := state.Camera.FocalLength / dz
			ec.PosX = (ec.PosX - state.Camera.X) * persp
			ec.PosY = (ec.PosY - state.Camera.Y) * persp
			ec.Scale *= persp
		}

		// Apply pure-Go AviUtl2 .anm2 script expression hooks if present.
		if c.Kind == ClipKindScript && c.ScriptCode != "" {
			applyScriptTransform(&ec, state.TimeSeconds, c.ScriptCode)
		}

		// Expand/transform Vector layers through any downstream VectorRepeat / VectorTransform nodes!
		expanded := applyVectorModifiers(g, frame, reachable, sigVals, ec)
		state.ActiveClips = append(state.ActiveClips, expanded...)
	}

	// Collect all live Image -> Image post-FX nodes in topological DAG order (keyframeable!)
	state.NodeFX = collectLiveNodeFX(g, frame, reachable, sigVals)

	// Sort layers: back-to-front by Z when 2.5D camera active, otherwise honoring Project.StackTopFirst preference!
	stackTop := p.StackTopFirst
	sort.Slice(state.ActiveClips, func(i, j int) bool {
		if (state.Camera.Active || state.ActiveClips[i].Is3D || state.ActiveClips[j].Is3D) && state.ActiveClips[i].PosZ != state.ActiveClips[j].PosZ {
			return state.ActiveClips[i].PosZ > state.ActiveClips[j].PosZ
		}
		if state.ActiveClips[i].LayerIndex == state.ActiveClips[j].LayerIndex {
			return state.ActiveClips[i].ClipID < state.ActiveClips[j].ClipID
		}
		if stackTop {
			// Top-on-top (AE order): Layer 1 draws LAST so it appears on top of Layer 2, 3...
			return state.ActiveClips[i].LayerIndex > state.ActiveClips[j].LayerIndex
		}
		// Bottom-on-top (AviUtl order): higher layer index draws LAST so it appears on top
		return state.ActiveClips[i].LayerIndex < state.ActiveClips[j].LayerIndex
	})

	if g != nil {
		for _, ec := range state.ActiveClips {
			if n := g.NodeByID(ec.NodeID); n != nil && !n.IsSignalOperator() {
				n.LiveValue = ec.Opacity * ec.Scale
			}
		}
	}

	return state
}

// applyScriptTransform evaluates common AviUtl2 obj.* transform expressions (obj.ox/oy/zoom/rz/alpha).
func applyScriptTransform(ec *EvaluatedClip, t float64, code string) {
	lower := strings.ToLower(code)
	amp := ec.ParamA
	if amp == 0 {
		amp = 0.25
	}
	speed := ec.ParamB
	if speed == 0 {
		speed = 2.0
	}
	if strings.Contains(lower, "obj.ox") {
		ec.PosX += math.Sin(t*speed*math.Pi) * amp
	}
	if strings.Contains(lower, "obj.oy") {
		ec.PosY += math.Cos(t*speed*math.Pi) * amp
	}
	if strings.Contains(lower, "obj.rz") {
		ec.Rotation += t * speed * 90.0
	}
	if strings.Contains(lower, "obj.zoom") {
		ec.Scale *= 1.0 + math.Sin(t*speed*math.Pi)*amp*0.5
	}
}

func evalOrDefault(p *ParamSpec, frame int, fallback float64) float64 {
	if p == nil {
		return fallback
	}
	return EvalParam(p, frame)
}

// RenderInto deterministically renders SceneState into the supplied FrameBuffer.
func (e *Evaluator) RenderInto(state *SceneState, fb *FrameBuffer) {
	w, h := fb.Width, fb.Height
	px := fb.Pixels
	total := w * h * 4
	if len(px) < total {
		return
	}

	parallelRows(w, h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			off := y * w * 4
			end := off + w*4
			for i := off; i < end; i += 4 {
				px[i] = 15
				px[i+1] = 15
				px[i+2] = 16
				px[i+3] = 255
			}
		}
	})

	drawCalibrationGrid(px, w, h)

	for i := range state.ActiveClips {
		ec := &state.ActiveClips[i]
		if ec.Opacity <= 0.001 {
			continue
		}
		if ec.WorkerDead {
			drawWorkerCrashedOverlay(px, w, h, state.TimeSeconds)
			continue
		}
		isVisualLayer := ec.Kind == ClipKindShape || ec.Kind == ClipKindText || ec.Kind == ClipKindMedia || ec.Kind == ClipKindSolid || ec.Kind == ClipKindComp || ec.Kind == ClipKindScript || ec.Kind == ClipKindWeb
		needs3DPass := ec.Is3D && (math.Abs(ec.RotX) > 0.5 || math.Abs(ec.RotY) > 0.5 || ec.DOFBlur > 0.02) && isVisualLayer
		needsIsolatedPass := isVisualLayer && (needs3DPass || len(ec.Effects) > 0 || len(ec.Masks) > 0 || len(ec.SubPatchFX) > 0)
		if needsIsolatedPass {
			layerFB := e.Pool.Acquire(w, h)
			clear(layerFB.Pixels[:w*h*4])
			savedOp := ec.Opacity
			savedBlend := ec.Blend
			ec.Opacity = 1.0
			ec.Blend = BlendNormal
			switch ec.Kind {
			case ClipKindSolid:
				renderSolidLayer(layerFB.Pixels, w, h, ec, state.TimeSeconds)
			case ClipKindShape, ClipKindScript:
				if len(ec.PathPoints) >= 2 {
					renderPenPathLayer(layerFB.Pixels, w, h, ec)
				} else {
					renderVectorShapeLayer(layerFB.Pixels, w, h, ec, state.TimeSeconds)
				}
			case ClipKindText:
				renderVectorTextLayer(layerFB.Pixels, w, h, ec, state.TimeSeconds)
			case ClipKindMedia:
				if len(ec.AssetPixels) > 0 && ec.AssetW > 0 && ec.AssetH > 0 {
					renderImageAssetLayer(layerFB.Pixels, w, h, ec)
				} else {
					renderProceduralMedia(layerFB.Pixels, w, h, ec, state.TimeSeconds)
				}
			case ClipKindWeb:
				if ec.WebManifestPath != "" && e.RenderWebSource != nil {
					webFB := e.Pool.Acquire(w, h)
					if err := e.RenderWebSource(ec.ClipID, ec.WebManifestPath, w, h, ec.LocalFrame, state.TimeSeconds, ec.WebParams, webFB.Pixels[:w*h*4]); err == nil {
						ec.AssetW = w
						ec.AssetH = h
						ec.AssetPixels = webFB.Pixels[:w*h*4]
						ec.MediaFit = "contain"
						renderImageAssetLayer(layerFB.Pixels, w, h, ec)
					}
					e.Pool.Release(webFB)
				}
			case ClipKindComp:
				if e.activeProject != nil && e.compDepth < 4 && ec.CompID != "" {
					e.activeProject.RLock()
					sub := e.activeProject.CompByID(ec.CompID)
					e.activeProject.RUnlock()
					if sub != nil {
						e.compDepth++
						subState := e.EvaluateScene(e.activeProject, sub, ec.LocalFrame, nil)
						e.RenderInto(&subState, layerFB)
						e.compDepth--
					}
				}
			}
			// Run stacked layer effects sequentially on this isolated layer!
			e.applyClipEffects(layerFB.Pixels, w, h, ec, state)
			// Apply stacked layer masks (Add / Subtract / Intersect / Feather / Expansion / Invert)!
			applyLayerMasks(layerFB.Pixels, w, h, ec)

			ec.Opacity = savedOp
			ec.Blend = savedBlend
			if needs3DPass {
				apply3DPlaneAndDOF(e.Pool, layerFB.Pixels, px, w, h, ec)
			} else {
				compositeIsolatedLayer(px, layerFB.Pixels, w, h, ec.Opacity, ec.Blend)
			}
			e.Pool.Release(layerFB)
			continue
		}

		switch ec.Kind {
		case ClipKindSolid:
			renderSolidLayer(px, w, h, ec, state.TimeSeconds)
		case ClipKindShape, ClipKindScript:
			if len(ec.PathPoints) >= 2 {
				renderPenPathLayer(px, w, h, ec)
			} else {
				renderVectorShapeLayer(px, w, h, ec, state.TimeSeconds)
			}
		case ClipKindText:
			renderVectorTextLayer(px, w, h, ec, state.TimeSeconds)
		case ClipKindWeb:
			if ec.WebManifestPath != "" && e.RenderWebSource != nil {
				webFB := e.Pool.Acquire(w, h)
				if err := e.RenderWebSource(ec.ClipID, ec.WebManifestPath, w, h, ec.LocalFrame, state.TimeSeconds, ec.WebParams, webFB.Pixels[:w*h*4]); err == nil {
					ec.AssetW = w
					ec.AssetH = h
					ec.AssetPixels = webFB.Pixels[:w*h*4]
					ec.MediaFit = "contain"
					renderImageAssetLayer(px, w, h, ec)
				}
				e.Pool.Release(webFB)
			}
		case ClipKindComp:
			if e.activeProject != nil && e.compDepth < 4 && ec.CompID != "" {
				e.activeProject.RLock()
				sub := e.activeProject.CompByID(ec.CompID)
				e.activeProject.RUnlock()
				if sub != nil {
					e.compDepth++
					subFB := e.Pool.Acquire(w, h)
					subState := e.EvaluateScene(e.activeProject, sub, ec.LocalFrame, nil)
					e.RenderInto(&subState, subFB)
					compositeRGBAOver(px, subFB.Pixels, w, h, w, h, ec)
					e.Pool.Release(subFB)
					e.compDepth--
				}
			}
		case ClipKindShader:
			renderShaderPass(px, w, h, ec, state.TimeSeconds)
		case ClipKindAdjustment:
			// Adjustment Layer captures the accumulated composite of ALL layers beneath it,
			// applies built-in adjustment + ALL stacked Effects (built-in FX & .aex/.ofx plugins) + Masks,
			// and composites back over the canvas!
			nbytes := w * h * 4
			adjFB := e.Pool.Acquire(w, h)
			copy(adjFB.Pixels[:nbytes], px[:nbytes])
			renderAdjustmentPass(adjFB.Pixels, w, h, ec)
			e.applyClipEffects(adjFB.Pixels, w, h, ec, state)
			applyLayerMasks(adjFB.Pixels, w, h, ec)
			if len(ec.Masks) == 0 && ec.Opacity >= 0.999 && ec.Blend == BlendNormal {
				copy(px[:nbytes], adjFB.Pixels[:nbytes])
			} else {
				compositeIsolatedLayer(px, adjFB.Pixels, w, h, ec.Opacity, ec.Blend)
			}
			e.Pool.Release(adjFB)
		case ClipKindFilter:
			renderAviUtlFilterPass(px, w, h, ec, state.TimeSeconds)
		case ClipKindMedia:
			if len(ec.AssetPixels) > 0 && ec.AssetW > 0 && ec.AssetH > 0 {
				renderImageAssetLayer(px, w, h, ec)
			} else {
				renderProceduralMedia(px, w, h, ec, state.TimeSeconds)
			}
		case ClipKindPlugin:
			if ec.PluginPath != "" && e.RenderPlugin != nil {
				tmp := e.Pool.Acquire(w, h)
				nbytes := w * h * 4
				err := e.RenderPlugin(ec.NodeID, ec.PluginHelper, ec.PluginPath, ec.PluginEffectID, w, h, state.TimeSeconds, state.FPS, ec.PluginParams, px[:nbytes], tmp.Pixels[:nbytes])
				if err == nil {
					wet := clamp01(ec.Opacity)
					dst := px[:nbytes]
					src := tmp.Pixels[:nbytes]
					if wet >= 0.999 && ec.Blend == BlendNormal {
						copy(dst, src)
					} else {
						parallelRows(w, h, func(y0, y1 int) {
							for y := y0; y < y1; y++ {
								row := y * w * 4
								for x := 0; x < w; x++ {
									off := row + x*4
									blendPixel(dst, off, float64(src[off])/255.0, float64(src[off+1])/255.0, float64(src[off+2])/255.0, wet, ec.Blend)
								}
							}
						})
					}
				}
				e.Pool.Release(tmp)
				if err != nil {
					// If native worker errored, keep host alive and render subtle fallback pass
					renderPluginFXPass(px, w, h, ec, state.TimeSeconds)
				}
			} else {
				renderPluginFXPass(px, w, h, ec, state.TimeSeconds)
			}
		}
	}

	// Execute live Image -> Image Patch Node Operators (zero-alloc via FramePool!)
	for _, fx := range state.NodeFX {
		renderNodeFXPass(e.Pool, px, w, h, fx, state.TimeSeconds)
	}
}

// RenderFrame acquires a FrameBuffer from the pool and renders the specified frame,
// supporting multi-sample temporal Motion Blur when Project.MotionBlurEnabled is active!
func (e *Evaluator) RenderFrame(p *Project, frame int, outW, outH int) (*FrameBuffer, SceneState) {
	return e.RenderCompFrame(p, p.Scene, frame, outW, outH)
}

// RenderCompFrame renders a specific Composition (*Scene) at frame (used by active comp, multi-Preview, and Export).
func (e *Evaluator) RenderCompFrame(p *Project, sc *Scene, frame int, outW, outH int) (*FrameBuffer, SceneState) {
	e.activeProject = p
	state := e.EvaluateScene(p, sc, frame, nil)
	if outW <= 0 {
		outW = state.Width
	}
	if outH <= 0 {
		outH = state.Height
	}
	fb := e.Pool.Acquire(outW, outH)

	p.RLock()
	mbOn := p.MotionBlurEnabled
	samples := p.ShutterSamples
	shutter := p.ShutterAngle
	p.RUnlock()

	if !mbOn || samples <= 1 || shutter <= 1 {
		e.RenderInto(&state, fb)
		return fb, state
	}
	if samples > 6 {
		samples = 6
	}
	// Multi-sample shutter accumulation across ShutterAngle/360 frames
	nbytes := outW * outH * 4
	acc := make([]uint32, nbytes)
	tmp := e.Pool.Acquire(outW, outH)
	span := math.Max(1.0, (shutter/360.0)*2.0)
	for sIdx := 0; sIdx < samples; sIdx++ {
		off := int(math.Round((float64(sIdx)/float64(samples-1) - 0.5) * span))
		sf := frame + off
		if sf < 0 {
			sf = 0
		}
		st := e.EvaluateScene(p, sc, sf, nil)
		e.RenderInto(&st, tmp)
		for i := 0; i < nbytes; i++ {
			acc[i] += uint32(tmp.Pixels[i])
		}
	}
	e.Pool.Release(tmp)
	div := uint32(samples)
	for i := 0; i < nbytes; i++ {
		fb.Pixels[i] = byte(acc[i] / div)
	}
	return fb, state
}

func drawCalibrationGrid(px []byte, w, h int) {
	step := w / 16
	if step < 16 {
		step = 16
	}
	for y := 0; y < h; y++ {
		isHLine := y%step == 0 || y == h/2
		rowOff := y * w * 4
		for x := 0; x < w; x++ {
			if isHLine || x%step == 0 || x == w/2 {
				off := rowOff + x*4
				delta := byte(7)
				if y == h/2 || x == w/2 {
					delta = 14
				}
				px[off] = satAdd(px[off], delta)
				px[off+1] = satAdd(px[off+1], delta)
				px[off+2] = satAdd(px[off+2], delta)
			}
		}
	}
}

func renderSolidLayer(px []byte, w, h int, ec *EvaluatedClip, t float64) {
	cr := clamp01(ec.ColorR)
	cg := clamp01(ec.ColorG)
	cb := clamp01(ec.ColorB)
	op := clamp01(ec.Opacity)
	gradAmt := clamp01(ec.ParamA)
	mode := ec.GradientMode
	if mode == "" {
		mode = "radial"
	}
	invW := 1.0 / float64(w)
	invH := 1.0 / float64(h)
	drift := math.Sin(t*0.8) * 0.12

	parallelRows(w, h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			ny := float64(y)*invH - 0.5
			ny2 := ny * ny
			rowOff := y * w * 4
			for x := 0; x < w; x++ {
				shade := 1.0
				switch mode {
				case "solid":
					shade = 1.0
				case "linear":
					lin := clamp01(float64(y)*invH)
					shade = (1.0 - gradAmt) + gradAmt*(0.30+0.70*(1.0-lin))
				default: // radial
					nx := float64(x)*invW - 0.5
					r2 := (nx*nx + ny2) * 2.1
					if r2 > 1.0 {
						r2 = 1.0
					}
					radial := 1.0 - r2
					shade = (1.0 - gradAmt) + gradAmt*(0.35+0.65*clamp01(radial+drift))
				}
				blendPixel(px, rowOff+x*4, cr*shade, cg*shade, cb*shade, op, ec.Blend)
			}
		}
	})
}

func renderShapeLayer(px []byte, w, h int, ec *EvaluatedClip, t float64) {
	cx := float64(w)*0.5 + ec.PosX*float64(w)*0.5
	cy := float64(h)*0.5 + ec.PosY*float64(h)*0.5
	minDim := float64(minInt(w, h))
	radius := minDim * 0.24 * math.Max(0.05, ec.Scale)
	ringThick := math.Max(2.0, radius*(0.08+0.25*clamp01(ec.ParamA)))
	radAngle := ec.Rotation * math.Pi / 180.0
	cosA := math.Cos(radAngle)
	sinA := math.Sin(radAngle)
	shapeMode := int(math.Round(ec.ParamB))
	cr, cg, cb := clamp01(ec.ColorR), clamp01(ec.ColorG), clamp01(ec.ColorB)
	op := clamp01(ec.Opacity)

	pad := int(radius*1.8) + 8
	x0 := maxInt(0, int(cx)-pad)
	x1 := minInt(w-1, int(cx)+pad)
	y0 := maxInt(0, int(cy)-pad)
	y1 := minInt(h-1, int(cy)+pad)

	for y := y0; y <= y1; y++ {
		dy := float64(y) - cy
		rowOff := y * w * 4
		for x := x0; x <= x1; x++ {
			dx := float64(x) - cx
			lx := dx*cosA + dy*sinA
			ly := -dx*sinA + dy*cosA

			var dist float64
			switch shapeMode {
			case 1: // Square frame
				bx := math.Abs(lx) - radius*0.75
				by := math.Abs(ly) - radius*0.75
				dist = math.Sqrt(math.Max(bx, 0)*math.Max(bx, 0)+math.Max(by, 0)*math.Max(by, 0)) + math.Min(math.Max(bx, by), 0)
				dist = math.Abs(dist) - ringThick*0.5
			case 2: // Orbital crosshair
				d1 := math.Max(math.Abs(lx)-radius*1.15, math.Abs(ly)-ringThick*0.45)
				d2 := math.Max(math.Abs(ly)-radius*1.15, math.Abs(lx)-ringThick*0.45)
				dist = math.Min(d1, d2)
			default: // Precision ring
				r := math.Sqrt(lx*lx + ly*ly)
				dist = math.Abs(r-radius) - ringThick*0.5
				if r < radius*0.22 {
					dist = math.Min(dist, r-radius*0.18)
				}
			}

			if dist < 1.5 {
				aa := clamp01(1.0 - (dist+0.5)/2.0)
				pulse := 0.88 + 0.12*math.Sin(t*6.0+lx*0.02)
				blendPixel(px, rowOff+x*4, cr*pulse, cg*pulse, cb*pulse, op*aa, ec.Blend)
			}
		}
	}
}

// renderAviUtlTextLayer renders kinetic glyph blocks supporting AviUtl inline tags (<#RRGGBB>, <sNN>).
func renderAviUtlTextLayer(px []byte, w, h int, ec *EvaluatedClip, t float64) {
	txt := ec.TextContent
	if txt == "" {
		txt = ec.Name
	}
	cr, cg, cb := clamp01(ec.ColorR), clamp01(ec.ColorG), clamp01(ec.ColorB)
	sizeScale := math.Max(0.3, ec.Scale)

	// Parse AviUtl color & size control tags (<#RRGGBB>, <sNN>).
	var clean []rune
	for i := 0; i < len(txt); i++ {
		if txt[i] == '<' {
			end := strings.IndexByte(txt[i:], '>')
			if end > 1 {
				tag := txt[i+1 : i+end]
				if strings.HasPrefix(tag, "#") && len(tag) == 7 {
					if rgb, err := strconv.ParseUint(tag[1:], 16, 32); err == nil {
						cr = float64((rgb>>16)&0xff) / 255.0
						cg = float64((rgb>>8)&0xff) / 255.0
						cb = float64(rgb&0xff) / 255.0
					}
				} else if strings.HasPrefix(tag, "s") {
					if sz, err := strconv.ParseFloat(tag[1:], 64); err == nil && sz > 0 {
						sizeScale = (sz / 32.0) * ec.Scale
					}
				}
				i += end
				continue
			}
		}
		clean = append(clean, rune(txt[i]))
	}
	if len(clean) == 0 {
		return
	}

	// Render per-character kinetic bars/dots (individual-object wave per AviUtl 個別オブジェクト!).
	op := clamp01(ec.Opacity)
	cx := float64(w)*0.5 + ec.PosX*float64(w)*0.5
	cy := float64(h)*0.5 + ec.PosY*float64(h)*0.5
	charW := 16.0 * sizeScale
	charH := 26.0 * sizeScale
	totalW := float64(len(clean)) * charW * 1.2
	startX := cx - totalW*0.5
	waveAmp := ec.ParamA * 18.0

	for idx, ch := range clean {
		if ch == ' ' {
			continue
		}
		ox := startX + float64(idx)*charW*1.2
		oy := cy + math.Sin(t*4.0+float64(idx)*0.55)*waveAmp
		x0, x1 := maxInt(0, int(ox)), minInt(w-1, int(ox+charW))
		y0, y1 := maxInt(0, int(oy-charH*0.5)), minInt(h-1, int(oy+charH*0.5))
		for y := y0; y <= y1; y++ {
			rowOff := y * w * 4
			for x := x0; x <= x1; x++ {
				if x-x0 < 3 || x1-x < 3 || y-y0 < 3 || y1-y < 3 {
					blendPixel(px, rowOff+x*4, cr, cg, cb, op, ec.Blend)
				}
			}
		}
	}
}

// renderAviUtlFilterPass implements classic AviUtl built-in filters (色ずれ/光柵/放射ブラー/ぼかし/剪裁/漸層對應).
func renderAviUtlFilterPass(px []byte, w, h int, ec *EvaluatedClip, t float64) {
	mode := int(math.Round(ec.ParamB))
	amt := clamp01(ec.ParamA) * clamp01(ec.Opacity)
	if amt <= 0.001 {
		return
	}
	switch mode {
	case 1: // ラスター (Raster sinusoidal horizontal wave)
		ampPx := amt * 18.0
		freq := 0.06 + ec.ParamC*0.12
		rowTmp := make([]byte, w*4)
		for y := 0; y < h; y++ {
			shift := int(math.Round(math.Sin(float64(y)*freq+t*5.0) * ampPx))
			rowOff := y * w * 4
			copy(rowTmp, px[rowOff:rowOff+w*4])
			for x := 0; x < w; x++ {
				sx := x + shift
				if sx < 0 {
					sx = 0
				} else if sx >= w {
					sx = w - 1
				}
				copy(px[rowOff+x*4:rowOff+x*4+4], rowTmp[sx*4:sx*4+4])
			}
		}
	case 2: // 放射ブラー (Fast 4-tap radial zoom blur)
		cx, cy := float64(w)*0.5, float64(h)*0.5
		strength := amt * 0.08
		for y := 0; y < h; y++ {
			rowOff := y * w * 4
			dy := float64(y) - cy
			for x := 0; x < w; x++ {
				dx := float64(x) - cx
				sx := int(float64(x) - dx*strength)
				sy := int(float64(y) - dy*strength)
				if sx >= 0 && sx < w && sy >= 0 && sy < h {
					dst := rowOff + x*4
					src := (sy*w + sx) * 4
					px[dst] = byte((int(px[dst])*2 + int(px[src])) / 3)
					px[dst+1] = byte((int(px[dst+1])*2 + int(px[src+1])) / 3)
					px[dst+2] = byte((int(px[dst+2])*2 + int(px[src+2])) / 3)
				}
			}
		}
	case 3: // ぼかし (Fast horizontal edge blur)
		rad := maxInt(1, int(amt*6))
		for y := 0; y < h; y++ {
			rowOff := y * w * 4
			for x := rad; x < w-rad; x++ {
				o := rowOff + x*4
				l := rowOff + (x-rad)*4
				r := rowOff + (x+rad)*4
				px[o] = byte((int(px[l]) + int(px[o])*2 + int(px[r])) / 4)
				px[o+1] = byte((int(px[l+1]) + int(px[o+1])*2 + int(px[r+1])) / 4)
				px[o+2] = byte((int(px[l+2]) + int(px[o+2])*2 + int(px[r+2])) / 4)
			}
		}
	case 4: // クリッピング (Letterbox/Crop)
		cropY := int(float64(h) * amt * 0.25)
		for y := 0; y < h; y++ {
			if y < cropY || y >= h-cropY {
				rowOff := y * w * 4
				for x := 0; x < w*4; x += 4 {
					px[rowOff+x] = 0
					px[rowOff+x+1] = 0
					px[rowOff+x+2] = 0
				}
			}
		}
	default: // 0: 色ずれ (AviUtl Classic Chromatic Shift)
		shift := maxInt(1, int(amt*14.0))
		for y := 0; y < h; y++ {
			rowOff := y * w * 4
			for x := w - 1; x >= shift; x-- {
				px[rowOff+x*4] = px[rowOff+(x-shift)*4]
			}
			for x := 0; x < w-shift; x++ {
				px[rowOff+x*4+2] = px[rowOff+(x+shift)*4+2]
			}
		}
	}
}

// renderImageAssetLayer composites a decoded PNG/JPEG still image onto the frame
// with full Position, Scale, Rotation, Opacity, and BlendMode (multi-core parallel!).
func renderImageAssetLayer(px []byte, w, h int, ec *EvaluatedClip) {
	sw, sh := ec.AssetW, ec.AssetH
	src := ec.AssetPixels
	if sw <= 0 || sh <= 0 || len(src) < sw*sh*4 {
		return
	}
	op := clamp01(ec.Opacity)
	if op <= 0.001 {
		return
	}
	// Fit image according to MediaFit (contain | cover | original) before applying layer Scale.
	var fit float64
	switch ec.MediaFit {
	case "cover":
		fit = math.Max(float64(w)/float64(sw), float64(h)/float64(sh))
	case "original":
		fit = float64(h) / 1080.0
	default: // contain
		fit = math.Min(float64(w)/float64(sw), float64(h)/float64(sh))
	}
	scale := fit * math.Max(0.05, ec.Scale)
	invScale := 1.0 / scale
	cx := float64(w)*0.5 + ec.PosX*float64(w)*0.5
	cy := float64(h)*0.5 + ec.PosY*float64(h)*0.5
	rad := -ec.Rotation * math.Pi / 180.0
	cosA, sinA := math.Cos(rad), math.Sin(rad)
	halfSW := float64(sw) * 0.5
	halfSH := float64(sh) * 0.5

	parallelRows(w, h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			dy := float64(y) - cy
			rowOff := y * w * 4
			for x := 0; x < w; x++ {
				dx := float64(x) - cx
				ux := (dx*cosA - dy*sinA)*invScale + halfSW
				uy := (dx*sinA + dy*cosA)*invScale + halfSH
				ix := int(ux)
				iy := int(uy)
				if ix < 0 || ix >= sw || iy < 0 || iy >= sh {
					continue
				}
				si := (iy*sw + ix) * 4
				sa := (float64(src[si+3]) / 255.0) * op
				if sa <= 0.002 {
					continue
				}
				blendPixel(px, rowOff+x*4,
					float64(src[si])/255.0,
					float64(src[si+1])/255.0,
					float64(src[si+2])/255.0,
					sa, ec.Blend)
			}
		}
	})
}

// renderAdjustmentPass applies Exposure/Contrast (param_a), Chromatic Shift (param_b),
// and Vignette (param_c) to all layers beneath this Adjustment Layer.
func renderAdjustmentPass(px []byte, w, h int, ec *EvaluatedClip) {
	op := clamp01(ec.Opacity)
	if op <= 0.001 {
		return
	}
	exposure := 1.0 + (ec.ParamA-0.35)*1.4*op // neutral ~0.35, higher brightens, lower darkens
	if exposure < 0.15 {
		exposure = 0.15
	}
	shift := int(math.Round(ec.ParamB * 6.0 * op))
	vig := clamp01(ec.ParamC) * op
	if shift > 0 {
		for y := 0; y < h; y++ {
			rowOff := y * w * 4
			for x := w - 1; x >= shift; x-- {
				px[rowOff+x*4] = px[rowOff+(x-shift)*4]
			}
		}
	}
	invW := 1.0 / float64(w)
	invH := 1.0 / float64(h)
	parallelRows(w, h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			ny := float64(y)*invH*2.0 - 1.0
			ny2 := ny * ny
			rowOff := y * w * 4
			for x := 0; x < w; x++ {
				nx := float64(x)*invW*2.0 - 1.0
				v := (nx*nx + ny2) * 0.45
				if v > 1.0 {
					v = 1.0
				}
				mul := exposure * (1.0 - vig*v)
				off := rowOff + x*4
				px[off] = clampByte(float64(px[off]) * mul)
				px[off+1] = clampByte(float64(px[off+1]) * mul)
				px[off+2] = clampByte(float64(px[off+2]) * mul)
			}
		}
	})
}

func renderProceduralMedia(px []byte, w, h int, ec *EvaluatedClip, t float64) {
	op := clamp01(ec.Opacity)
	bars := int(math.Max(8, math.Round(16+ec.ParamA*32)))
	cr, cg, cb := clamp01(ec.ColorR), clamp01(ec.ColorG), clamp01(ec.ColorB)
	cx := float64(w)*0.5 + ec.PosX*float64(w)*0.5
	cy := float64(h)*0.5 + ec.PosY*float64(h)*0.5
	bandW := float64(w) * 0.72 * math.Max(0.2, ec.Scale)
	barW := bandW / float64(bars)
	startX := cx - bandW*0.5

	for b := 0; b < bars; b++ {
		phase := float64(b)*0.45 + t*(2.5+ec.ParamB*3.0)
		amp := (0.18 + 0.82*math.Abs(math.Sin(phase)*math.Cos(phase*0.37+float64(b)*0.11))) * float64(h) * 0.28 * ec.Scale
		bx0 := maxInt(0, int(startX+float64(b)*barW+barW*0.18))
		bx1 := minInt(w-1, int(startX+float64(b+1)*barW-barW*0.18))
		by0 := maxInt(0, int(cy-amp))
		by1 := minInt(h-1, int(cy+amp))

		for y := by0; y <= by1; y++ {
			rowOff := y * w * 4
			for x := bx0; x <= bx1; x++ {
				blendPixel(px, rowOff+x*4, cr, cg, cb, op, ec.Blend)
			}
		}
	}
}

func renderShaderPass(px []byte, w, h int, ec *EvaluatedClip, t float64) {
	shift := int(math.Round(ec.ParamA * 10.0 * ec.Scale))
	scan := clamp01(ec.ParamB)
	vig := clamp01(ec.ParamC)
	op := clamp01(ec.Opacity)

	if shift > 0 {
		for y := 0; y < h; y++ {
			rowOff := y * w * 4
			for x := w - 1; x >= shift; x-- {
				dst := rowOff + x*4
				src := rowOff + (x-shift)*4
				r := float64(px[dst])*(1.0-op) + float64(px[src])*op
				px[dst] = clampByte(r)
			}
		}
	}

	invW := 1.0 / float64(w)
	invH := 1.0 / float64(h)
	parallelRows(w, h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			ny := float64(y)*invH*2.0 - 1.0
			ny2 := ny * ny
			scanMul := 1.0
			if scan > 0.01 && (y%2 == 0) {
				scanMul = 1.0 - scan*0.28*op
			}
			rowOff := y * w * 4
			for x := 0; x < w; x++ {
				nx := float64(x)*invW*2.0 - 1.0
				v := (nx*nx + ny2) * 0.45
				if v > 1.0 {
					v = 1.0
				}
				mul := scanMul * (1.0 - vig*op*v)
				if mul < 0.999 {
					off := rowOff + x*4
					px[off] = byte(float64(px[off]) * mul)
					px[off+1] = byte(float64(px[off+1]) * mul)
					px[off+2] = byte(float64(px[off+2]) * mul)
				}
			}
		}
	})
	_ = t
}

func renderPluginFXPass(px []byte, w, h int, ec *EvaluatedClip, t float64) {
	gain := clamp01(ec.ParamA) * clamp01(ec.Opacity)
	if gain <= 0.001 {
		return
	}
	pulse := 0.85 + 0.15*math.Sin(t*4.0)
	scaleR := gain * 160.0 * pulse * ec.ColorR
	scaleG := gain * 160.0 * pulse * ec.ColorG
	scaleB := gain * 160.0 * pulse * ec.ColorB
	parallelRows(w, h, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			rowOff := y * w * 4
			end := rowOff + w*4
			for i := rowOff; i < end; i += 4 {
				lum := (0.299*float64(px[i]) + 0.587*float64(px[i+1]) + 0.114*float64(px[i+2])) * (1.0 / 255.0)
				if lum > 0.35 {
					d := lum - 0.35
					px[i] = clampByte(float64(px[i]) + d*scaleR)
					px[i+1] = clampByte(float64(px[i+1]) + d*scaleG)
					px[i+2] = clampByte(float64(px[i+2]) + d*scaleB)
				}
			}
		}
	})
}

func drawWorkerCrashedOverlay(px []byte, w, h int, t float64) {
	border := 4
	pulse := 0.7 + 0.3*math.Sin(t*8.0)
	r := byte(230 * pulse)
	for y := 0; y < h; y++ {
		rowOff := y * w * 4
		for x := 0; x < w; x++ {
			if x < border || x >= w-border || y < border || y >= h-border {
				off := rowOff + x*4
				px[off] = r
				px[off+1] = 45
				px[off+2] = 45
			}
		}
	}
}

// blendPixel uses fast integer fixed-point arithmetic (0..255) for hot-path zero-alloc blending.
func blendPixel(px []byte, off int, sr, sg, sb, sa float64, mode BlendMode) {
	if sa <= 0.002 {
		return
	}
	a := int(sa*255.0 + 0.5)
	if a > 255 {
		a = 255
	}
	srI := int(sr*255.0 + 0.5)
	sgI := int(sg*255.0 + 0.5)
	sbI := int(sb*255.0 + 0.5)
	if srI > 255 {
		srI = 255
	}
	if sgI > 255 {
		sgI = 255
	}
	if sbI > 255 {
		sbI = 255
	}
	dr := int(px[off])
	dg := int(px[off+1])
	db := int(px[off+2])

	var or, og, ob int
	switch mode {
	case BlendAdd:
		or = dr + (srI*a)>>8
		og = dg + (sgI*a)>>8
		ob = db + (sbI*a)>>8
	case BlendScreen:
		invR := 255 - ((255-dr)*(255-srI))>>8
		invG := 255 - ((255-dg)*(255-sgI))>>8
		invB := 255 - ((255-db)*(255-sbI))>>8
		or = dr + ((invR-dr)*a)>>8
		og = dg + ((invG-dg)*a)>>8
		ob = db + ((invB-db)*a)>>8
	case BlendMultiply:
		mr := (dr * srI) >> 8
		mg := (dg * sgI) >> 8
		mb := (db * sbI) >> 8
		inv := 255 - a
		or = (dr*inv + mr*a) >> 8
		og = (dg*inv + mg*a) >> 8
		ob = (db*inv + mb*a) >> 8
	default:
		inv := 255 - a
		or = (dr*inv + srI*a) >> 8
		og = (dg*inv + sgI*a) >> 8
		ob = (db*inv + sbI*a) >> 8
	}

	if or > 255 {
		or = 255
	} else if or < 0 {
		or = 0
	}
	if og > 255 {
		og = 255
	} else if og < 0 {
		og = 0
	}
	if ob > 255 {
		ob = 255
	} else if ob < 0 {
		ob = 0
	}
	px[off] = byte(or)
	px[off+1] = byte(og)
	px[off+2] = byte(ob)
	px[off+3] = 255
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func clampByte(v float64) byte {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return byte(v)
}

func satAdd(a, b byte) byte {
	s := int(a) + int(b)
	if s > 255 {
		return 255
	}
	return byte(s)
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
