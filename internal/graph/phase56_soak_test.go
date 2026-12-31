package graph

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"avvvi/internal/engine"
	"avvvi/internal/param"
)

func TestFeedbackWarpSpoutAndShaderNodes(t *testing.T) {
	proj := engine.NewEmptyProject("Phase56Test", "Main", 160, 90, 60, 120, true)
	proj.Scene.Layers = []engine.Layer{{ID: "l0", Name: "Box", Index: 0}}
	proj.Scene.Clips = append(proj.Scene.Clips, &engine.Clip{
		ID: "box-1", Name: "Box", Kind: engine.ClipKindSolid,
		LayerIndex: 0, StartFrame: 0, Duration: 120, Blend: engine.BlendNormal, Enabled: true,
		ColorR: 0.38, ColorG: 0.80, ColorB: 1.0,
		Params: []engine.ParamSpec{
			{Key: "pos_x", Value: 0}, {Key: "pos_y", Value: 0},
			{Key: "scale", Value: 0.5}, {Key: "opacity", Value: 1},
		},
	})

	g := NewDAG()
	rt := NewRuntime(proj, engine.NewEvaluator(), NewLiveChannelBus())
	defer rt.Close()

	// 1. Ping-Pong FeedbackTOP accumulates trails across frames and resets on trigger!
	comp := NewCompTOP("comp-1", "MainComp", proj.Scene.ID, proj.Scene)
	fb := NewFeedbackTOP("fb-1", "Feedback")
	_ = g.AddNode(comp)
	_ = g.AddNode(fb)
	if err := g.Connect(Edge{FromNodeID: comp.ID, FromPortID: "out", ToNodeID: fb.ID, ToPortID: "in"}); err != nil {
		t.Fatalf("connect comp->fb: %v", err)
	}
	_ = g.SetParam(fb.ID, "decay", param.FloatValue(0.90))
	_ = g.SetParam(fb.ID, "zoom", param.FloatValue(1.04))

	ctx := engine.EvalContext{Frame: 0, TimeSeconds: 0.1, FPS: 60, Width: 160, Height: 90}
	g.BeginFrame()
	r1, err := rt.EvaluateNode(g, fb.ID, ctx)
	if err != nil || r1.TOP == nil {
		t.Fatalf("feedback frame 1 failed: %v", err)
	}
	// Disable clip on frame 2; feedback buffer MUST still retain decayed previous trail!
	proj.Scene.Clips[0].Enabled = false
	ctx.Frame = 1
	ctx.TimeSeconds = 0.2
	g.BeginFrame()
	r2, err := rt.EvaluateNode(g, fb.ID, ctx)
	if err != nil || r2.TOP == nil {
		t.Fatalf("feedback frame 2 failed: %v", err)
	}
	nonZeroTrail := 0
	for i := 0; i < len(r2.TOP.Pixels); i += 4 {
		if r2.TOP.Pixels[i+2] > 80 {
			nonZeroTrail++
		}
	}
	if nonZeroTrail < 50 {
		t.Fatalf("expected Ping-Pong FeedbackTOP trail pixels when input cleared, got %d", nonZeroTrail)
	}
	// Trigger reset -> trail must clear to zero!
	_ = g.SetParam(fb.ID, "reset", param.TriggerValue(1))
	g.BeginFrame()
	r3, _ := rt.EvaluateNode(g, fb.ID, ctx)
	afterReset := 0
	for i := 0; i < len(r3.TOP.Pixels); i += 4 {
		if r3.TOP.Pixels[i+2] > 80 {
			afterReset++
		}
	}
	if afterReset != 0 {
		t.Fatalf("expected FeedbackTOP reset trigger to clear history, still had %d lit pixels", afterReset)
	}
	proj.Scene.Clips[0].Enabled = true

	// 2. Projection WarpTOP warps into trapezoid + edge blend
	warp := NewWarpTOP("warp-1", "Warp")
	_ = g.AddNode(warp)
	_ = g.Connect(Edge{FromNodeID: comp.ID, FromPortID: "out", ToNodeID: warp.ID, ToPortID: "in"})
	_ = g.SetParam(warp.ID, "tl_x", param.FloatValue(0.15))
	_ = g.SetParam(warp.ID, "tr_x", param.FloatValue(0.85))
	_ = g.SetParam(warp.ID, "blend_left", param.FloatValue(0.15))
	g.BeginFrame()
	rw, err := rt.EvaluateNode(g, warp.ID, ctx)
	if err != nil || rw.TOP == nil {
		t.Fatalf("warp eval failed: %v", err)
	}
	// Top-left corner (0,0) is outside warped quad -> must be transparent
	if rw.TOP.Pixels[3] != 0 {
		t.Fatalf("expected warped corner (0,0) alpha=0, got %d", rw.TOP.Pixels[3])
	}

	// 3. Spout2 Output -> Spout2 Input zero-copy RGBA+Alpha round-trip
	chanName := fmt.Sprintf("PVV_GraphTest_%d", time.Now().UnixNano())
	spOut := NewSpoutOutTOP("spout-out", "Spout Out", chanName)
	spIn := NewSpoutInTOP("spout-in", "Spout In", chanName)
	_ = g.AddNode(spOut)
	_ = g.AddNode(spIn)
	_ = g.Connect(Edge{FromNodeID: comp.ID, FromPortID: "out", ToNodeID: spOut.ID, ToPortID: "in"})

	g.BeginFrame()
	if _, err := rt.EvaluateNode(g, spOut.ID, ctx); err != nil {
		t.Fatalf("SpoutOutTOP eval failed: %v", err)
	}
	rIn, err := rt.EvaluateNode(g, spIn.ID, ctx)
	if err != nil || rIn.TOP == nil {
		t.Fatalf("SpoutInTOP eval failed: %v", err)
	}
	centerIdx := ((45 * 160) + 80) * 4
	if rIn.TOP.Pixels[centerIdx+3] < 200 || rIn.TOP.Pixels[centerIdx+2] < 200 {
		t.Fatalf("SpoutInTOP did not receive expected RGBA+Alpha pixel: %v", rIn.TOP.Pixels[centerIdx:centerIdx+4])
	}

	// 4. ShaderTOP loads HLSL, exposes ParamSchema, renders pixels, and isolates syntax error cleanly
	tmpDir := t.TempDir()
	shaderFile := filepath.Join(tmpDir, "light_sweep.hlsl")
	origShader, err := os.ReadFile(filepath.Join("..", "..", "shaders", "light_sweep.hlsl"))
	if err != nil {
		t.Fatalf("read bundled light_sweep.hlsl: %v", err)
	}
	if err := os.WriteFile(shaderFile, origShader, 0o644); err != nil {
		t.Fatalf("write temp shader: %v", err)
	}
	shNode := NewShaderTOP("sh-1", "Light Sweep", shaderFile)
	_ = g.AddNode(shNode)
	_ = g.Connect(Edge{FromNodeID: comp.ID, FromPortID: "out", ToNodeID: shNode.ID, ToPortID: "in"})

	g.BeginFrame()
	rSh, err := rt.EvaluateNode(g, shNode.ID, ctx)
	if err != nil || rSh.TOP == nil {
		t.Fatalf("ShaderTOP eval failed: %v", err)
	}
	if shNode.Schema.Find("uIntensity") == nil {
		t.Fatalf("ShaderTOP missing cbuffer uniform uIntensity in unified ParamSchema")
	}

	// Inject syntax error -> must NOT crash and must set LastError cleanly
	_ = os.WriteFile(shaderFile, []byte("float4 PSMain() : SV_Target { BROKEN_SYNTAX ??? }"), 0o644)
	time.Sleep(80 * time.Millisecond)
	g.BeginFrame()
	_, err = rt.EvaluateNode(g, shNode.ID, ctx)
	if err == nil || shNode.LastError == "" {
		t.Fatalf("expected ShaderTOP to isolate HLSL syntax error into LastError")
	}
}

func TestLiveGraphHighLoadSoakStability(t *testing.T) {
	proj := engine.NewEmptyProject("SoakTest", "Main", 320, 180, 60, 600, true)
	proj.Scene.Layers = []engine.Layer{{ID: "l0", Name: "Badge", Index: 0}}
	proj.Scene.Clips = append(proj.Scene.Clips, &engine.Clip{
		ID: "s1", Name: "Badge", Kind: engine.ClipKindSolid,
		LayerIndex: 0, StartFrame: 0, Duration: 600, Blend: engine.BlendNormal, Enabled: true,
		ColorR: 0.38, ColorG: 0.80, ColorB: 1.0,
		Params: []engine.ParamSpec{
			{Key: "pos_x", Value: 0}, {Key: "pos_y", Value: 0},
			{Key: "scale", Value: 0.5}, {Key: "opacity", Value: 1},
		},
	})

	g := NewDAG()
	bus := NewLiveChannelBus()
	pcm := make([]float32, 256)
	for i := range pcm {
		pcm[i] = float32(0.5 * math.Sin(float64(i)*0.25))
	}
	bus.PushAudioSamples(pcm)

	rt := NewRuntime(proj, engine.NewEvaluator(), bus)
	defer rt.Close()
	defer bus.Close()

	c1 := NewCompTOP("c1", "Comp A", proj.Scene.ID, proj.Scene)
	c2 := NewCompTOP("c2", "Comp B", proj.Scene.ID, proj.Scene)
	mix := NewCompositeTOP("mix", "Mix")
	fb := NewFeedbackTOP("fb", "Trails")
	sh := NewShaderTOP("sh", "LightSweep", filepath.Join("..", "..", "shaders", "light_sweep.hlsl"))
	warp := NewWarpTOP("warp", "Projector")
	spOut := NewSpoutOutTOP("spout", "OBS Spout", fmt.Sprintf("PVV_Soak_%d", time.Now().UnixNano()))
	out := NewOutTOP("out", "Master Out")
	fft := NewAudioFFTCHOP("fft", "AudioFFT")
	lfo := NewLFOCHOP("lfo", "PulseLFO")

	for _, n := range []*Node{c1, c2, mix, fb, sh, warp, spOut, out, fft, lfo} {
		_ = g.AddNode(n)
	}
	_ = g.Connect(Edge{FromNodeID: c1.ID, FromPortID: "out", ToNodeID: mix.ID, ToPortID: "in_a"})
	_ = g.Connect(Edge{FromNodeID: c2.ID, FromPortID: "out", ToNodeID: mix.ID, ToPortID: "in_b"})
	_ = g.Connect(Edge{FromNodeID: mix.ID, FromPortID: "out", ToNodeID: fb.ID, ToPortID: "in"})
	_ = g.Connect(Edge{FromNodeID: fb.ID, FromPortID: "out", ToNodeID: sh.ID, ToPortID: "in"})
	_ = g.Connect(Edge{FromNodeID: sh.ID, FromPortID: "out", ToNodeID: warp.ID, ToPortID: "in"})
	_ = g.Connect(Edge{FromNodeID: warp.ID, FromPortID: "out", ToNodeID: spOut.ID, ToPortID: "in"})
	_ = g.Connect(Edge{FromNodeID: spOut.ID, FromPortID: "out", ToNodeID: out.ID, ToPortID: "in"})

	// Warmup
	for f := 0; f < 5; f++ {
		_ = rt.EvaluateAll(g, engine.EvalContext{Frame: f, TimeSeconds: float64(f) / 60.0, FPS: 60, Width: 320, Height: 180})
	}
	runtime.GC()
	var mBefore runtime.MemStats
	runtime.ReadMemStats(&mBefore)

	const totalFrames = 240
	t0 := time.Now()
	for f := 0; f < totalFrames; f++ {
		err := rt.EvaluateAll(g, engine.EvalContext{
			Frame: f, TimeSeconds: float64(f) / 60.0, FPS: 60, Width: 320, Height: 180,
		})
		if err != nil {
			t.Fatalf("soak frame %d failed: %v", f, err)
		}
		if res, ok := g.CachedResult(out.ID); !ok || res.TOP == nil {
			t.Fatalf("soak frame %d produced empty Master Out", f)
		}
	}
	elapsed := time.Since(t0)
	avgMS := float64(elapsed.Milliseconds()) / float64(totalFrames)

	runtime.GC()
	var mAfter runtime.MemStats
	runtime.ReadMemStats(&mAfter)
	heapDeltaMB := float64(int64(mAfter.HeapAlloc)-int64(mBefore.HeapAlloc)) / (1024 * 1024)
	t.Logf("Live Graph Soak (%d frames, 10 nodes incl. 2xComp+Feedback+HLSL+Warp+Spout+FFT): avg=%.2fms/frame, heapDelta=%.2f MB",
		totalFrames, avgMS, heapDeltaMB)

	if heapDeltaMB > 40.0 {
		t.Fatalf("soak test heap growth too high: %.2f MB", heapDeltaMB)
	}
}
