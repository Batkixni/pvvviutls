package engine

import (
	"testing"
	"time"
)

func TestFrameCacheAndProxyRenderSpeed(t *testing.T) {
	proj := NewDemoProject()
	proj.Width, proj.Height = 1920, 1080
	eval := NewEvaluator()
	cache := NewFrameCache(128)
	gen := cache.Generation()

	// Measure 1080p Full vs Half vs Quarter parallel render speed + RAM cache hit latency
	tFull0 := time.Now()
	fbFull, _ := eval.RenderFrame(proj, 15, 1920, 1080)
	dFull := time.Since(tFull0)
	eval.Pool.Release(fbFull)

	tHalf0 := time.Now()
	fbHalf, _ := eval.RenderFrame(proj, 15, 960, 540)
	dHalf := time.Since(tHalf0)
	cache.Put(15, ProxyHalf, gen, 960, 540, fbHalf.Pixels)
	eval.Pool.Release(fbHalf)

	tQtr0 := time.Now()
	fbQtr, _ := eval.RenderFrame(proj, 15, 480, 270)
	dQtr := time.Since(tQtr0)
	eval.Pool.Release(fbQtr)

	tHit0 := time.Now()
	w, h, px, ok := cache.Get(15, ProxyHalf, gen)
	dHit := time.Since(tHit0)
	if !ok || w != 960 || h != 540 || len(px) != 960*540*4 {
		t.Fatalf("expected valid RAM cache hit, got ok=%v %dx%d", ok, w, h)
	}

	// Verify generation invalidation immediately clears stale cache
	nextGen := cache.Invalidate()
	if cache.Has(15, ProxyHalf, nextGen) {
		t.Fatalf("expected invalidated cache to miss on new gen")
	}

	t.Logf("1080p Full=%v | Half(1/2)=%v | Quarter(1/4)=%v | RAM Cache Hit=%v", dFull, dHalf, dQtr, dHit)
}

func TestAllParamsAndNodeKeyframingAndDraftSpeed(t *testing.T) {
	proj := NewDemoProject()
	eval := NewEvaluator()

	// 1. Keyframe a pure Patch Node parameter (node-lfo.freq) from 1.0 -> 8.0 across frames 0..60
	lfo := proj.Scene.Graph.NodeByID("node-lfo")
	if lfo == nil {
		t.Fatal("expected node-lfo in demo project")
	}
	fp := lfo.Param("freq")
	if fp == nil {
		t.Fatal("expected freq param on node-lfo")
	}
	fp.Keyframes = []Keyframe{
		{Frame: 0, Value: 1.0, Easing: EasingLinear},
		{Frame: 60, Value: 8.0, Easing: EasingLinear},
	}
	s0 := eval.Evaluate(proj, 0, nil)
	s30 := eval.Evaluate(proj, 30, nil)
	s60 := eval.Evaluate(proj, 60, nil)
	if len(s0.ActiveClips) == 0 || len(s30.ActiveClips) == 0 || len(s60.ActiveClips) == 0 {
		t.Fatal("expected evaluated clips")
	}
	// Verify EvalParam interpolates node freq cleanly
	if got := EvalParam(fp, 30); got < 4.4 || got > 4.6 {
		t.Fatalf("expected node-lfo.freq at frame 30 to be ~4.5, got %.3f", got)
	}

	// 2. Keyframe Text & Shape & Color properties on clips via EnsureParam
	ring := proj.ClipByID("clip-ring")
	if ring == nil {
		t.Fatal("expected clip-ring")
	}
	te := ring.EnsureParam("trim_end", "Trim End", "", 1.0, 1.0, 0, 1, 0.01)
	te.Keyframes = []Keyframe{
		{Frame: 0, Value: 0.2, Easing: EasingLinear},
		{Frame: 60, Value: 1.0, Easing: EasingLinear},
	}
	cr := ring.EnsureParam("color_r", "Color R", "", 0.2, 0.2, 0, 1, 0.01)
	cr.Keyframes = []Keyframe{
		{Frame: 0, Value: 0.1, Easing: EasingLinear},
		{Frame: 60, Value: 0.9, Easing: EasingLinear},
	}
	ev0 := eval.Evaluate(proj, 0, nil)
	ev60 := eval.Evaluate(proj, 60, nil)
	var r0, r60 *EvaluatedClip
	for i := range ev0.ActiveClips {
		if ev0.ActiveClips[i].ClipID == "clip-ring" {
			r0 = &ev0.ActiveClips[i]
		}
	}
	for i := range ev60.ActiveClips {
		if ev60.ActiveClips[i].ClipID == "clip-ring" {
			r60 = &ev60.ActiveClips[i]
		}
	}
	if r0 == nil || r60 == nil {
		t.Fatal("missing evaluated clip-ring")
	}
	if r0.Shape == nil || r60.Shape == nil {
		t.Fatal("expected Shape on clip-ring")
	}
	if r0.Shape.TrimEnd >= 0.25 || r60.Shape.TrimEnd <= 0.95 {
		t.Fatalf("expected keyframed Shape.TrimEnd 0.2->1.0, got %.2f->%.2f", r0.Shape.TrimEnd, r60.Shape.TrimEnd)
	}
	if r0.ColorR >= 0.15 || r60.ColorR <= 0.85 {
		t.Fatalf("expected keyframed ColorR 0.1->0.9, got %.2f->%.2f", r0.ColorR, r60.ColorR)
	}

	// 3. Measure fast interactive draft render (360x202) — must be ultra-snappy for 60Hz dragging!
	t0 := time.Now()
	fb, _ := eval.RenderFrame(proj, 15, 360, 202)
	dur := time.Since(t0)
	eval.Pool.Release(fb)
	t.Logf("Interactive Draft (360x202) render = %v", dur)
}

func TestAEExpressionsOptics3DAndCollectFiles(t *testing.T) {
	// 1. Verify AE-compatible expressions (wiggle, linear, ease, loopOut, posterizeTime)
	ctx := ExprContext{Time: 1.5, Frame: 90, FPS: 60, Value: 1.0, Index: 2, Width: 1920, Height: 1080}
	vLin, err := EvalExpression("linear(time, 0, 3, 0, 100)", ctx)
	if err != nil || vLin < 49.9 || vLin > 50.1 {
		t.Fatalf("linear() failed: val=%.3f err=%v", vLin, err)
	}
	vWig0, err := EvalExpression("wiggle(4, 0.5)", ctx)
	if err != nil {
		t.Fatalf("wiggle() failed: %v", err)
	}
	ctx2 := ctx
	ctx2.Time = 2.1
	vWig1, _ := EvalExpression("wiggle(4, 0.5)", ctx2)
	if vWig0 == vWig1 {
		t.Fatalf("expected wiggle() to vary over time, got %.4f == %.4f", vWig0, vWig1)
	}

	// Verify loopOut("pingpong")
	prm := &ParamSpec{
		Key: "scale",
		Keyframes: []Keyframe{
			{Frame: 0, Value: 0.0, Easing: EasingLinear},
			{Frame: 10, Value: 10.0, Easing: EasingLinear},
		},
	}
	lpCtx := ExprContext{Time: 15.0 / 60.0, Frame: 15, FPS: 60, Value: 10, Param: prm}
	vLoop, err := EvalExpression(`loopOut("pingpong")`, lpCtx)
	if err != nil || vLoop < 4.9 || vLoop > 5.1 {
		t.Fatalf("loopOut(pingpong) at frame 15 expected ~5.0, got %.3f (err=%v)", vLoop, err)
	}

	// 2. Verify StackTopFirst + 3D perspective + Motion Blur + Slow Shutter render cleanly
	proj := NewDemoProject()
	proj.EnsureComps()
	proj.StackTopFirst = true
	proj.MotionBlurEnabled = true
	proj.ShutterAngle = 180
	proj.ShutterSamples = 3
	proj.SlowShutterFPS = 12
	if ring := proj.ClipByID("clip-ring"); ring != nil {
		ring.Is3D = true
		ring.EnsureParam("rot_x", "Rotation X", "°", 30, 0, -360, 360, 1)
		ring.EnsureParam("rot_y", "Rotation Y", "°", -25, 0, -360, 360, 1)
		if sc := ring.Param("scale"); sc != nil {
			sc.Expression = "wiggle(3, 0.15)"
		}
	}
	eval := NewEvaluator()
	fb, _ := eval.RenderFrame(proj, 24, 320, 180)
	if len(fb.Pixels) != 320*180*4 {
		t.Fatalf("unexpected 3D+MB framebuffer size %d", len(fb.Pixels))
	}
	eval.Pool.Release(fb)

	// 3. Verify CollectProjectFiles packages project cleanly
	dest := t.TempDir()
	rep, err := CollectProjectFiles(dest, proj)
	if err != nil || rep.ProjectFile == "" {
		t.Fatalf("CollectProjectFiles failed: %v", err)
	}
	reloaded, err := LoadProjectFile(rep.ProjectFile)
	if err != nil || len(reloaded.Comps) == 0 {
		t.Fatalf("LoadProjectFile on collected package failed: %v", err)
	}
}
