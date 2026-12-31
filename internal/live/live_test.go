package live

import (
	"math"
	"testing"

	"avvvi/internal/engine"
)

func TestBroadcastCueMachineTakeLoopOffAndStingerCutOffset(t *testing.T) {
	cm := NewCueMachine(CuePoints{
		InFrame:     0,
		LoopStart:   10,
		LoopEnd:     20,
		OutEnd:      30,
		CutPoint:    6,
		CutOffsetMS: -33.33, // 2 frames early at 60fps => fires at frame 4!
	})

	cm.Take()
	cutAt := -1
	// Step 25 frames -> enters In (0..10), fires CutPoint at frame 4, loops cleanly inside [10,20)!
	for i := 0; i < 25; i++ {
		f, cut := cm.Step(60)
		if cut {
			if cutAt >= 0 {
				t.Fatalf("cut point fired twice!")
			}
			cutAt = f
		}
	}
	if cutAt != 4 {
		t.Fatalf("expected CutOffsetMS=-33.33ms at 60fps to fire cut at frame 4, got %d", cutAt)
	}
	st, curF, _ := cm.Status()
	if st != CueLooping || curF < 10 || curF >= 20 {
		t.Fatalf("expected CueLooping in [10,20), got state=%s frame=%d", st, curF)
	}

	// Trigger Off -> plays seamlessly through OutEnd (30) and stops at CueIdle!
	cm.Off()
	for i := 0; i < 15; i++ {
		_, _ = cm.Step(60)
	}
	st, _, _ = cm.Status()
	if st != CueIdle {
		t.Fatalf("expected CueIdle after Out playback finished, got %s", st)
	}
}

func TestOBSAuthHashDeterministic(t *testing.T) {
	// Standard OBS WebSocket v5 auth vector check (deterministic non-empty base64 SHA256)
	got := ComputeOBSAuth("supersecret", "salt123", "challenge456")
	if len(got) != 44 || got != ComputeOBSAuth("supersecret", "salt123", "challenge456") {
		t.Fatalf("unexpected OBS auth hash: %q", got)
	}
}

func TestHomographyWarpAndEdgeBlending(t *testing.T) {
	const w, h = 100, 100
	src := &engine.FrameBuffer{Width: w, Height: h, Pixels: make([]byte, w*h*4)}
	for i := 0; i < len(src.Pixels); i += 4 {
		src.Pixels[i], src.Pixels[i+1], src.Pixels[i+2], src.Pixels[i+3] = 200, 150, 255, 255
	}
	dst := &engine.FrameBuffer{Width: w, Height: h, Pixels: make([]byte, w*h*4)}

	// Keystone trapezoid occupying center of output with left edge blend
	sl := DefaultWarpSlice("s1", "Left Projector")
	sl.DstCorners = [4][2]float64{
		{0.2, 0.2}, // TL
		{0.8, 0.25}, // TR
		{0.85, 0.8}, // BR
		{0.15, 0.8}, // BL
	}
	sl.BlendLeft = 0.25

	if err := RenderWarpSlices(dst, src, []WarpSlice{sl}); err != nil {
		t.Fatalf("RenderWarpSlices failed: %v", err)
	}

	// Pixel (5,5) outside trapezoid must remain black/transparent
	if dst.Pixels[(5*w+5)*4+3] != 0 {
		t.Fatalf("expected outside pixel (5,5) alpha=0, got %d", dst.Pixels[(5*w+5)*4+3])
	}
	// Center pixel (50,50) inside trapezoid must be bright
	centerR := dst.Pixels[(50*w+50)*4]
	if math.Abs(float64(centerR)-200) > 2 {
		t.Fatalf("expected center warped pixel R~200, got %d", centerR)
	}
	// Pixel near left edge blend (22, 50) must be smoothly attenuated (< centerR and > 0)
	blendR := dst.Pixels[(50*w+22)*4]
	if blendR == 0 || blendR >= centerR {
		t.Fatalf("expected smooth edge blend at x=22 (0 < %d < %d)", blendR, centerR)
	}
}

func TestProjectionMappingOptionsGridBlackoutTestPatternAndHitTest(t *testing.T) {
	const w, h = 120, 80
	src := &engine.FrameBuffer{Width: w, Height: h, Pixels: make([]byte, w*h*4)}
	for i := 0; i < len(src.Pixels); i += 4 {
		src.Pixels[i], src.Pixels[i+1], src.Pixels[i+2], src.Pixels[i+3] = 20, 20, 20, 255
	}
	dst := &engine.FrameBuffer{Width: w, Height: h, Pixels: make([]byte, w*h*4)}

	sl := DefaultWarpSlice("s1", "Wall 1")
	sl.DstCorners = [4][2]float64{{0.1, 0.1}, {0.9, 0.15}, {0.85, 0.9}, {0.15, 0.85}}

	// 1. PointInQuad & ApplyHomography round-trip
	if !PointInQuad(0.5, 0.5, sl.DstCorners) {
		t.Fatalf("expected (0.5,0.5) inside warped quad")
	}
	if PointInQuad(0.02, 0.02, sl.DstCorners) {
		t.Fatalf("expected (0.02,0.02) outside warped quad")
	}
	unit := [4][2]float64{{0, 0}, {1, 0}, {1, 1}, {0, 1}}
	H, err := SolveHomography(unit, sl.DstCorners)
	if err != nil {
		t.Fatalf("SolveHomography: %v", err)
	}
	tx, ty := ApplyHomography(H, 1.0, 0.0)
	if math.Abs(tx-0.9) > 1e-4 || math.Abs(ty-0.15) > 1e-4 {
		t.Fatalf("ApplyHomography TR mismatch: got (%.4f, %.4f)", tx, ty)
	}

	// 2. TestPattern + Calibration Grid draws crisp cyan (#60CDFF) alignment lines even without video
	if err := RenderWarpSlicesWithOptions(dst, nil, []WarpSlice{sl}, WarpRenderOptions{
		TestPattern: true,
		ShowGrid:    true,
	}); err != nil {
		t.Fatalf("RenderWarpSlicesWithOptions TestPattern+Grid failed: %v", err)
	}
	cyanPixels := 0
	for i := 0; i < len(dst.Pixels); i += 4 {
		if dst.Pixels[i+2] > 200 && dst.Pixels[i+1] > 160 && dst.Pixels[i] < 130 {
			cyanPixels++
		}
	}
	if cyanPixels < 80 {
		t.Fatalf("expected cyan #60CDFF calibration grid pixels, got %d", cyanPixels)
	}

	// 3. Blackout mode zeroes RGB across the entire projector frame
	if err := RenderWarpSlicesWithOptions(dst, src, []WarpSlice{sl}, WarpRenderOptions{Blackout: true}); err != nil {
		t.Fatalf("Blackout failed: %v", err)
	}
	for i := 0; i < len(dst.Pixels); i += 4 {
		if dst.Pixels[i] != 0 || dst.Pixels[i+1] != 0 || dst.Pixels[i+2] != 0 {
			t.Fatalf("expected pure black pixel in blackout mode, got RGB=(%d,%d,%d)", dst.Pixels[i], dst.Pixels[i+1], dst.Pixels[i+2])
		}
	}
}
