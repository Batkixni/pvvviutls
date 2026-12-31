package graph

import (
	"bytes"
	"encoding/binary"
	"math"
	"net"
	"path/filepath"
	"testing"

	"avvvi/internal/engine"
	"avvvi/internal/param"
)

func TestDAGCycleDetectionAndPortFamilyValidation(t *testing.T) {
	g := NewDAG()
	a := NewTransformTOP("a", "Transform A")
	b := NewTransformTOP("b", "Transform B")
	lfo := NewLFOCHOP("lfo", "Pulse")
	_ = g.AddNode(a)
	_ = g.AddNode(b)
	_ = g.AddNode(lfo)

	// Valid TOP -> TOP connection
	if err := g.Connect(Edge{FromNodeID: "a", FromPortID: "out", ToNodeID: "b", ToPortID: "in"}); err != nil {
		t.Fatalf("expected A->B to succeed: %v", err)
	}
	// Cycle B -> A MUST be rejected!
	if err := g.Connect(Edge{FromNodeID: "b", FromPortID: "out", ToNodeID: "a", ToPortID: "in"}); err == nil {
		t.Fatalf("expected cycle B->A to be rejected")
	}
	// Family mismatch CHOP -> TOP MUST be rejected!
	if err := g.Connect(Edge{FromNodeID: "lfo", FromPortID: "out", ToNodeID: "a", ToPortID: "in"}); err == nil {
		t.Fatalf("expected CHOP->TOP port mismatch to be rejected")
	}
}

func TestCompTOPSharedCacheAndDualInstanceOverrides(t *testing.T) {
	proj := engine.NewEmptyProject("Esports Broadcast", "Player Card", 320, 180, 60, 120, true)
	proj.Scene.Layers = []engine.Layer{
		{ID: "l0", Name: "Card BG", Index: 0},
		{ID: "l1", Name: "Player Name", Index: 1},
		{ID: "l2", Name: "Player Cam", Index: 2},
	}
	bgClip := &engine.Clip{
		ID: "c-bg", Name: "Card BG", Kind: engine.ClipKindSolid, LayerIndex: 0,
		StartFrame: 0, Duration: 120, Blend: engine.BlendNormal, Enabled: true,
		ColorR: 0.1, ColorG: 0.2, ColorB: 0.8,
		Params: []engine.ParamSpec{
			{Key: "opacity", Label: "Opacity", Value: 1, Default: 1, Min: 0, Max: 1},
		},
	}
	nameClip := &engine.Clip{
		ID: "c-name", Name: "Player Name", Kind: engine.ClipKindText, LayerIndex: 1,
		StartFrame: 0, Duration: 120, Blend: engine.BlendNormal, Enabled: true,
		ColorR: 1, ColorG: 1, ColorB: 1,
		Text: engine.DefaultTextProps("DEFAULT"),
		Params: []engine.ParamSpec{
			{Key: "opacity", Label: "Opacity", Value: 1, Default: 1, Min: 0, Max: 1},
			{Key: "pos_x", Label: "Position X", Value: 0, Default: 0, Min: -1, Max: 1, Keyframes: []engine.Keyframe{
				{Frame: 0, Value: -0.3, Easing: engine.EasingLinear},
				{Frame: 60, Value: 0.3, Easing: engine.EasingLinear},
			}},
		},
	}
	camClip := &engine.Clip{
		ID: "c-cam", Name: "Player Cam", Kind: engine.ClipKindSolid, LayerIndex: 2,
		StartFrame: 0, Duration: 120, Blend: engine.BlendNormal, Enabled: true,
		ColorR: 0.2, ColorG: 0.2, ColorB: 0.2,
		Params: []engine.ParamSpec{
			{Key: "scale", Label: "Scale", Value: 0.5, Default: 0.5, Min: 0.05, Max: 4},
			{Key: "opacity", Label: "Opacity", Value: 1, Default: 1, Min: 0, Max: 1},
		},
	}
	proj.Scene.Clips = []*engine.Clip{bgClip, nameClip, camClip}
	proj.Scene.ExposedParams = []engine.ExposedParam{
		{ID: "team_color", ClipID: "c-bg", PropKey: "color", Descriptor: param.Descriptor{ID: "team_color", Name: "Team Color", Kind: param.KindColor, Default: param.ColorValue(0.1, 0.2, 0.8, 1)}},
		{ID: "player_name", ClipID: "c-name", PropKey: "text", Descriptor: param.Descriptor{ID: "player_name", Name: "Player Name", Kind: param.KindString, Default: param.StringValue("DEFAULT")}},
		{ID: "cam_feed", ClipID: "c-cam", PropKey: "media", Descriptor: param.Descriptor{ID: "cam_feed", Name: "Camera Feed", Kind: param.KindMedia}},
	}

	g := NewDAG()
	p1 := NewCompTOP("comp-p1", "Player 1 Card", proj.Scene.ID, proj.Scene)
	p2 := NewCompTOP("comp-p2", "Player 2 Card", proj.Scene.ID, proj.Scene)
	// Verify media ExposedParam automatically created a TOP input pin on CompTOP!
	if _, ok := findPort(p1.Inputs, "cam_feed"); !ok {
		t.Fatalf("expected dynamic TOP input pin 'cam_feed' on CompTOP")
	}

	_ = g.AddNode(p1)
	_ = g.AddNode(p2)
	// Two downstream consumers referencing the EXACT same CompTOP p1 must evaluate p1 ONLY ONCE per frame!
	t1 := NewTransformTOP("xform-1", "Left Branch")
	t2 := NewTransformTOP("xform-2", "Right Branch")
	mix := NewCompositeTOP("mix", "Final Mix")
	_ = g.AddNode(t1)
	_ = g.AddNode(t2)
	_ = g.AddNode(mix)
	_ = g.Connect(Edge{FromNodeID: "comp-p1", FromPortID: "out", ToNodeID: "xform-1", ToPortID: "in"})
	_ = g.Connect(Edge{FromNodeID: "comp-p1", FromPortID: "out", ToNodeID: "xform-2", ToPortID: "in"})
	_ = g.Connect(Edge{FromNodeID: "xform-1", FromPortID: "out", ToNodeID: "mix", ToPortID: "in_a"})
	_ = g.Connect(Edge{FromNodeID: "xform-2", FromPortID: "out", ToNodeID: "mix", ToPortID: "in_b"})

	// Set distinct per-instance overrides for Player 1 (Red) vs Player 2 (Green)
	_ = g.SetOverride("comp-p1", "team_color", param.ColorValue(0.9, 0.1, 0.1, 1))
	_ = g.SetOverride("comp-p1", "player_name", param.StringValue("FAKER"))
	_ = g.SetOverride("comp-p2", "team_color", param.ColorValue(0.1, 0.85, 0.2, 1))
	_ = g.SetOverride("comp-p2", "player_name", param.StringValue("CHOVY"))

	rt := NewRuntime(proj, engine.NewEvaluator(), NewLiveChannelBus())
	ctx := engine.EvalContext{Frame: 30, Width: 160, Height: 90, FPS: 60}
	if err := rt.EvaluateAll(g, ctx); err != nil {
		t.Fatalf("EvaluateAll failed: %v", err)
	}

	// Single-evaluation cache check: p1 fed BOTH xform-1 and xform-2, yet must have EvalCount == 1!
	if p1.EvalCount != 1 {
		t.Fatalf("expected p1 to evaluate strictly ONCE per frame, got EvalCount=%d", p1.EvalCount)
	}

	r1, _ := g.CachedResult("comp-p1")
	r2, _ := g.CachedResult("comp-p2")
	if bytes.Equal(r1.TOP.Pixels, r2.TOP.Pixels) {
		t.Fatalf("expected distinct pixels for Player 1 (red) vs Player 2 (green) instances")
	}
	// Corner pixel (0,0) reflects Card BG color override: p1 is red-dominant, p2 is green-dominant!
	if r1.TOP.Pixels[0] <= r1.TOP.Pixels[1] || r2.TOP.Pixels[1] <= r2.TOP.Pixels[0] {
		t.Fatalf("override colors did not apply cleanly: p1=(%d,%d,%d) p2=(%d,%d,%d)",
			r1.TOP.Pixels[0], r1.TOP.Pixels[1], r1.TOP.Pixels[2],
			r2.TOP.Pixels[0], r2.TOP.Pixels[1], r2.TOP.Pixels[2])
	}
}

func TestCHOPNodesAndGojaBridge(t *testing.T) {
	bus := NewLiveChannelBus()
	defer bus.Close()

	// Feed a 200Hz sine wave into AudioFFTCHOP
	pcm := make([]float32, 256)
	for i := range pcm {
		pcm[i] = float32(math.Sin(float64(i) * 2.0 * math.Pi * 3.0 / 256.0))
	}
	bus.PushAudioSamples(pcm)

	// Feed JSON into DataCHOP
	if err := bus.IngestDataJSON("data1", []byte(`{"score":{"home":3,"away":1},"team":"T1"}`)); err != nil {
		t.Fatalf("IngestDataJSON failed: %v", err)
	}

	// Test real UDP OSC packet parsing into OSCMIDICHOP
	addr, err := bus.StartOSCUDP("osc1", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("StartOSCUDP failed: %v", err)
	}
	var oscPkt bytes.Buffer
	oscPkt.WriteString("/fader/1\x00\x00\x00\x00") // 12 bytes (4-byte aligned)
	oscPkt.WriteString(",f\x00\x00")               // 4 bytes
	_ = binary.Write(&oscPkt, binary.BigEndian, float32(0.75))
	conn, err := net.Dial("udp", addr)
	if err == nil {
		_, _ = conn.Write(oscPkt.Bytes())
		_ = conn.Close()
	}

	g := NewDAG()
	_ = g.AddNode(NewLFOCHOP("lfo1", "PulseLFO"))
	_ = g.AddNode(NewAudioFFTCHOP("fft1", "AudioFFT"))
	_ = g.AddNode(NewDataCHOP("data1", "MatchData"))
	_ = g.AddNode(NewOSCMIDICHOP("osc1", "Controller", 9000))

	rt := NewRuntime(engine.NewDemoProject(), engine.NewEvaluator(), bus)
	if err := rt.EvaluateAll(g, engine.EvalContext{TimeSeconds: 0.25, FPS: 60}); err != nil {
		t.Fatalf("EvaluateAll failed: %v", err)
	}

	// Verify `goja` expression engine can read live CHOP signals via `chop(nodeName, channel)`!
	val, err := engine.EvalExpression(`chop("PulseLFO", "out") + chop("MatchData", "score.home")`, engine.ExprContext{
		Time: 0.25, Frame: 15, FPS: 60, Value: 0,
	})
	if err != nil {
		t.Fatalf("EvalExpression chop() failed: %v", err)
	}
	// At t=0.25s, 1Hz sine is +1.0; MatchData score.home is 3.0 => total 4.0!
	if math.Abs(val-4.0) > 0.05 {
		t.Fatalf("expected chop('PulseLFO','out') + chop('MatchData','score.home') == 4.0, got %.4f", val)
	}
	fftRes, _ := g.CachedResult("fft1")
	if fftRes.CHOP.Channels["bass"] <= 0.1 {
		t.Fatalf("expected strong bass bin from AudioFFTCHOP, got %+v", fftRes.CHOP.Channels)
	}
}

func TestRigPackagingRoundTripInEmptyProject(t *testing.T) {
	// Create a template Comp with an exposed Color parameter
	srcProj := engine.NewEmptyProject("Rig Authoring", "Badge Comp", 160, 90, 60, 60, true)
	srcProj.Scene.Layers = []engine.Layer{{ID: "l0", Name: "Badge", Index: 0}}
	srcProj.Scene.Clips = []*engine.Clip{{
		ID: "c0", Name: "Badge", Kind: engine.ClipKindSolid, LayerIndex: 0,
		StartFrame: 0, Duration: 60, Blend: engine.BlendNormal, Enabled: true,
		ColorR: 0.2, ColorG: 0.4, ColorB: 0.9,
		Params: []engine.ParamSpec{{Key: "opacity", Label: "Opacity", Value: 1, Default: 1, Min: 0, Max: 1}},
	}}
	srcProj.Scene.ExposedParams = []engine.ExposedParam{
		{ID: "tint", ClipID: "c0", PropKey: "color", Descriptor: param.Descriptor{ID: "tint", Name: "Tint", Kind: param.KindColor, Default: param.ColorValue(0.2, 0.4, 0.9, 1)}},
	}

	subGraph := NewDAG()
	_ = subGraph.AddNode(NewCompTOP("inner-comp", "Badge", srcProj.Scene.ID, srcProj.Scene))
	schema := param.Schema{
		Version: 1,
		Params: []param.Descriptor{
			{ID: "accent", Name: "Accent Color", Kind: param.KindColor, Default: param.ColorValue(0.2, 0.4, 0.9, 1)},
		},
	}
	bundle, err := PackageRig("rig-badge", "Score Badge Rig", "inner-comp", subGraph, []*engine.Scene{srcProj.Scene}, schema, []RigParamBinding{
		{ExposedID: "accent", NodeID: "inner-comp", TargetKey: "tint", IsOverride: true},
	})
	if err != nil {
		t.Fatalf("PackageRig failed: %v", err)
	}

	rigPath := filepath.Join(t.TempDir(), "score_badge.pvv-rig")
	if err := SaveRigFile(rigPath, bundle); err != nil {
		t.Fatalf("SaveRigFile failed: %v", err)
	}

	// Load .pvv-rig into a brand-new completely EMPTY project!
	loaded, err := LoadRigFile(rigPath)
	if err != nil {
		t.Fatalf("LoadRigFile failed: %v", err)
	}
	emptyProj := engine.NewEmptyProject("Blank Project", "Main", 160, 90, 60, 60, true)
	hostGraph := NewDAG()
	rigNode := loaded.InstantiateNode("rig-inst-1")
	if len(rigNode.Schema.Params) != 1 || rigNode.Schema.Params[0].ID != "accent" {
		t.Fatalf("expected black-box RigNode to expose ONLY 'accent', got %+v", rigNode.Schema.Params)
	}
	_ = hostGraph.AddNode(rigNode)
	_ = hostGraph.SetParam("rig-inst-1", "accent", param.ColorValue(0.95, 0.8, 0.1, 1))

	rt := NewRuntime(emptyProj, engine.NewEvaluator(), NewLiveChannelBus())
	if err := rt.EvaluateAll(hostGraph, engine.EvalContext{Frame: 5, Width: 160, Height: 90, FPS: 60}); err != nil {
		t.Fatalf("EvaluateAll rig in empty project failed: %v", err)
	}
	res, ok := hostGraph.CachedResult("rig-inst-1")
	if !ok || res.TOP == nil || res.TOP.Pixels[0] < 200 || res.TOP.Pixels[1] < 160 {
		t.Fatalf("expected RigNode output tinted yellow-gold (R>200,G>160), got ok=%v px=%v", ok, res.TOP.Pixels[:4])
	}
}
