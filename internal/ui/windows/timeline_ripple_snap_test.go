package windows

import (
	"testing"

	"avvvi/internal/engine"
)

func TestRippleCutLeftRightAndRippleDelete(t *testing.T) {
	st := NewStudioStateEmpty()
	st.Project.Lock()
	st.Project.Scene.Layers = []engine.Layer{{ID: "l0", Name: "Track 1", Index: 0}}
	clipA := &engine.Clip{
		ID: "clip-a", Name: "Clip A", Kind: engine.ClipKindSolid, LayerIndex: 0,
		StartFrame: 0, Duration: 60, Blend: engine.BlendNormal, Enabled: true,
		Params: []engine.ParamSpec{
			{Key: "opacity", Value: 1, Keyframes: []engine.Keyframe{{Frame: 0, Value: 0}, {Frame: 30, Value: 1}}},
		},
	}
	clipB := &engine.Clip{
		ID: "clip-b", Name: "Clip B", Kind: engine.ClipKindSolid, LayerIndex: 0,
		StartFrame: 60, Duration: 40, Blend: engine.BlendNormal, Enabled: true,
	}
	st.Project.Scene.Clips = []*engine.Clip{clipA, clipB}
	st.Project.Unlock()

	// 1. Ripple Cut Left (Q) at frame 20 -> Clip A keeps [0..40], Clip B pulls left to start=40!
	st.SelectClip("clip-a")
	st.FrameSig.Set(20)
	st.RippleCutLeftAtPlayhead()

	if clipA.StartFrame != 0 || clipA.Duration != 40 {
		t.Fatalf("after RippleCutLeft: expected Clip A [0, dur=40], got [%d, dur=%d]", clipA.StartFrame, clipA.Duration)
	}
	if clipB.StartFrame != 40 {
		t.Fatalf("after RippleCutLeft: expected Clip B pulled to start=40, got %d", clipB.StartFrame)
	}
	if len(clipA.Params[0].Keyframes) != 1 || clipA.Params[0].Keyframes[0].Frame != 10 {
		t.Fatalf("expected Clip A keyframe shifted left by 20 frames to 10, got %+v", clipA.Params[0].Keyframes)
	}

	// 2. Ripple Cut Right (W) at frame 25 -> Clip A shrinks to dur=25, Clip B pulls left to start=25!
	st.SelectClip("clip-a")
	st.FrameSig.Set(25)
	st.RippleCutRightAtPlayhead()

	if clipA.Duration != 25 || clipB.StartFrame != 25 {
		t.Fatalf("after RippleCutRight: expected A dur=25 & B start=25, got A dur=%d B start=%d", clipA.Duration, clipB.StartFrame)
	}

	// 3. Ripple Delete (Shift+Del) on Clip A -> Clip A removed, Clip B pulls flush to frame 0!
	st.SelectClip("clip-a")
	st.RippleDeleteSelected()

	st.Project.RLock()
	defer st.Project.RUnlock()
	if len(st.Project.Scene.Clips) != 1 || st.Project.Scene.Clips[0].ID != "clip-b" {
		t.Fatalf("expected only clip-b remaining after RippleDelete, got %d clips", len(st.Project.Scene.Clips))
	}
	if st.Project.Scene.Clips[0].StartFrame != 0 {
		t.Fatalf("expected clip-b pulled to frame 0 after RippleDelete, got %d", st.Project.Scene.Clips[0].StartFrame)
	}
}

func TestMagneticSnappingClipEdgesAndPlayhead(t *testing.T) {
	st := NewStudioStateEmpty()
	st.Project.Lock()
	st.Project.Scene.Layers = []engine.Layer{{ID: "l0", Name: "Track 1", Index: 0}}
	st.Project.Scene.Clips = []*engine.Clip{
		{ID: "c1", Name: "A", Kind: engine.ClipKindSolid, LayerIndex: 0, StartFrame: 0, Duration: 50, Enabled: true},
		{ID: "c2", Name: "B", Kind: engine.ClipKindSolid, LayerIndex: 0, StartFrame: 120, Duration: 30, Enabled: true},
	}
	st.Project.Unlock()
	st.FrameSig.Set(95)
	st.TimelineSnapSig.Set(true)

	// Leading edge near c1.EndFrame() (50) snaps flush to 50!
	start, guide, ok := st.SnapClipMove(52, 30, 2.0, map[string]bool{"c2": true})
	if !ok || start != 50 || guide != 50 {
		t.Fatalf("expected snap to c1 end=50, got start=%d guide=%d ok=%v", start, guide, ok)
	}

	// Trailing edge (desiredStart=63, dur=30 -> end=93) near playhead (95) snaps end flush to 95 (start=65)!
	start2, guide2, ok2 := st.SnapClipMove(63, 30, 2.0, map[string]bool{"c1": true, "c2": true})
	if !ok2 || start2 != 65 || guide2 != 95 {
		t.Fatalf("expected trailing edge snap to playhead=95 (start=65), got start=%d guide=%d ok=%v", start2, guide2, ok2)
	}

	// Turning Snap OFF disables magnetic snapping cleanly!
	st.TimelineSnapSig.Set(false)
	start3, _, ok3 := st.SnapClipMove(52, 30, 2.0, map[string]bool{"c2": true})
	if ok3 || start3 != 52 {
		t.Fatalf("expected no snap when TimelineSnapSig=false, got start=%d ok=%v", start3, ok3)
	}
}

func TestProjectionMappingSliceOperationsAndPersistence(t *testing.T) {
	st := NewStudioStateEmpty()
	if len(st.WarpSlices) != 1 {
		t.Fatalf("expected 1 default WarpSlice, got %d", len(st.WarpSlices))
	}
	s2 := st.AddWarpSlice()
	if len(st.WarpSlices) != 2 || s2 == nil {
		t.Fatalf("expected 2 WarpSlices after AddWarpSlice")
	}
	st.MoveWarpCorner(s2.ID, 0, 0.12, 0.18)
	st.ApplyWarpCropPreset(s2.ID, "right")
	if s2.SrcRect[0] != 0.5 || s2.SrcRect[2] != 1.0 {
		t.Fatalf("expected right-half SrcRect [0.5,0,1,1], got %v", s2.SrcRect)
	}
	st.CommitWarpEdit()
	if len(st.Project.ProjectionMapping) == 0 {
		t.Fatalf("expected ProjectionMapping persisted into Project JSON")
	}
	// Reload from Project verifies exact persistence!
	st.WarpSlices = nil
	st.LoadProjectionMappingFromProject()
	if len(st.WarpSlices) != 2 || st.WarpSlices[1].SrcRect[0] != 0.5 {
		t.Fatalf("expected restored 2 WarpSlices with crop, got %+v", st.WarpSlices)
	}
}
