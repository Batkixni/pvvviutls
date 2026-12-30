package engine

import (
	"math"
	"testing"
)

func TestEvalParamBezierAndEasing(t *testing.T) {
	p := &ParamSpec{
		Key:   "scale",
		Value: 1.0,
		Keyframes: []Keyframe{
			{Frame: 0, Value: 0.0, Easing: EasingLinear},
			{Frame: 100, Value: 100.0, Easing: EasingEaseInOut},
			{Frame: 200, Value: 200.0, Easing: EasingBezier, Bezier: CubicBezier{0.25, 0.1, 0.25, 1.0}},
		},
	}

	if got := EvalParam(p, 50); math.Abs(got-50.0) > 1e-4 {
		t.Fatalf("linear midpoint: got %v want 50", got)
	}
	if got := EvalParam(p, 150); math.Abs(got-150.0) > 1e-2 {
		t.Fatalf("ease-in-out midpoint: got %v want ~150", got)
	}
	if got := EvalParam(p, -10); got != 0.0 {
		t.Fatalf("before first keyframe: got %v want 0", got)
	}
	if got := EvalParam(p, 250); got != 200.0 {
		t.Fatalf("after last keyframe: got %v want 200", got)
	}
}

func TestGraphTopologicalOrderAndCyclePrevention(t *testing.T) {
	proj := NewDemoProject()
	order, err := proj.Scene.Graph.TopologicalOrder()
	if err != nil {
		t.Fatalf("demo graph topological order failed: %v", err)
	}
	if len(order) != len(proj.Scene.Graph.Nodes) {
		t.Fatalf("expected %d nodes, got %d", len(proj.Scene.Graph.Nodes), len(order))
	}

	// Connecting output back to an upstream source must be rejected.
	if proj.Scene.Graph.CanConnect("node-out", "node-bg") {
		t.Fatalf("expected cycle detection for node-out -> node-bg")
	}
	if err := proj.Scene.Graph.AddEdge(Edge{ID: "bad", FromNodeID: "node-out", ToNodeID: "node-bg"}); err == nil {
		t.Fatalf("expected AddEdge to reject cycle")
	}
}

func TestDeterministicEvaluationAndRender(t *testing.T) {
	proj := NewDemoProject()
	eval := NewEvaluator()

	fb1, s1 := eval.RenderFrame(proj, 42, 160, 90)
	defer eval.Pool.Release(fb1)
	fb2, s2 := eval.RenderFrame(proj, 42, 160, 90)
	defer eval.Pool.Release(fb2)

	if s1.Frame != s2.Frame || len(s1.ActiveClips) != len(s2.ActiveClips) {
		t.Fatalf("non-deterministic evaluation state")
	}
	if len(fb1.Pixels) != 160*90*4 {
		t.Fatalf("unexpected pixel buffer size: %d", len(fb1.Pixels))
	}
	for i := range fb1.Pixels {
		if fb1.Pixels[i] != fb2.Pixels[i] {
			t.Fatalf("non-deterministic pixel at byte %d: %d vs %d", i, fb1.Pixels[i], fb2.Pixels[i])
		}
	}
}
