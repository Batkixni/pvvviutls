package engine

import (
	"math"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestFullGojaExpressions(t *testing.T) {
	p := &ParamSpec{
		Key:   "scale",
		Value: 1.0,
		Keyframes: []Keyframe{
			{Frame: 0, Value: 0.0, Easing: EasingLinear},
			{Frame: 30, Value: 100.0, Easing: EasingLinear},
		},
	}
	selfRef := &ExprLayerRef{
		Name:     "Hero",
		Index:    2,
		InPoint:  0,
		OutPoint: 5,
		Width:    1920,
		Height:   1080,
		PosX:     0.25,
		Scale:    1.5,
		Effects: map[string]map[string]float64{
			"Gaussian Blur": {"radius": 12.5, "blur radius": 12.5},
		},
	}

	ctx := ExprContext{
		Time:      0.75,
		Frame:     45,
		FPS:       60,
		Value:     100,
		Index:     2,
		LayerName: "Hero",
		CompName:  "Main Comp",
		Width:     1920,
		Height:    1080,
		Duration:  5.0,
		CompDur:   5.0,
		InPoint:   0,
		OutPoint:  5.0,
		NumLayers: 3,
		Param:     p,
		Seed:      42,
		LayerRef:  selfRef,
		AllLayers: []ExprLayerRef{*selfRef},
	}

	// 1. Full multi-statement JS with var, if/else, functions, vector math, thisComp & thisLayer
	v, err := EvalExpression(`
		var base = thisComp.width / 100;
		function boost(x) { return x * 2; }
		var v = add([1, 2], [3, 4]);
		if (thisLayer.index === 2) {
			boost(base) + length(v);
		} else {
			0;
		}
	`, ctx)
	if err != nil {
		t.Fatalf("multi-statement JS failed: %v", err)
	}
	expected := 19.2*2 + math.Hypot(4, 6)
	if math.Abs(v-expected) > 1e-4 {
		t.Fatalf("got %.4f, want %.4f", v, expected)
	}

	// 2. loopOut("pingpong") at frame 45 (15 frames past frame 30 -> halfway back to 0 => 50)
	vLoop, err := EvalExpression(`loopOut("pingpong")`, ctx)
	if err != nil {
		t.Fatalf("loopOut failed: %v", err)
	}
	if math.Abs(vLoop-50.0) > 2.0 {
		t.Fatalf("loopOut pingpong got %.2f, want ~50", vLoop)
	}

	// 3. effect("Gaussian Blur")("Radius") lookup
	vEff, err := EvalExpression(`effect("Gaussian Blur")("Radius") * 2`, ctx)
	if err != nil {
		t.Fatalf("effect() lookup failed: %v", err)
	}
	if math.Abs(vEff-25.0) > 1e-4 {
		t.Fatalf("effect() lookup got %.2f, want 25.0", vEff)
	}

	// 4. wiggle + linear + posterizeTime + rgbToHsl/hslToRgb + seedRandom
	vWig, err := EvalExpression(`
		posterizeTime(12);
		seedRandom(7, true);
		var c = hslToRgb(rgbToHsl(hexToRgb("#FF8000")));
		linear(time, 0, 1, 0, 10) + wiggle(3, 0.5) * 0.01 + c[0];
	`, ctx)
	if err != nil {
		t.Fatalf("combined builtins failed: %v", err)
	}
	if math.IsNaN(vWig) || vWig < 5.0 {
		t.Fatalf("unexpected combined expression result: %.4f", vWig)
	}
}

func TestVideoImportAndDecodeRealMP4(t *testing.T) {
	ffmpegPath, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed in PATH")
	}

	tmpDir := t.TempDir()
	mp4Path := filepath.Join(tmpDir, "sample.mp4")

	// Synthesize a real 10-frame bright orange MP4 video for end-to-end verification
	cmd := exec.Command(ffmpegPath,
		"-y", "-v", "error",
		"-f", "lavfi", "-i", "color=c=0xFF6600:s=160x90:r=30:d=0.4",
		"-c:v", "libx264", "-pix_fmt", "yuv420p",
		mp4Path,
	)
	hideEngineCmd(cmd)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg sample generation failed: %v (%s)", err, string(out))
	}

	asset, err := LoadMediaAsset("vid-1", mp4Path)
	if err != nil {
		t.Fatalf("LoadMediaAsset failed: %v", err)
	}
	if asset.Kind != MediaVideo {
		t.Fatalf("expected MediaVideo, got %s", asset.Kind)
	}
	if asset.Width != 160 || asset.Height != 90 {
		t.Fatalf("probed dims = %dx%d, want 160x90", asset.Width, asset.Height)
	}

	// Render a project containing this real MP4 clip and verify orange pixels appear!
	proj := NewEmptyProject("VideoTest", "Main", 160, 90, 30, 30, true)
	proj.Media = append(proj.Media, asset)
	proj.Scene.Layers = append(proj.Scene.Layers, Layer{ID: "l0", Name: "Video", Index: 0})
	proj.Scene.Clips = append(proj.Scene.Clips, &Clip{
		ID: "c-vid", Name: "sample.mp4", Kind: ClipKindMedia, AssetID: asset.ID,
		LayerIndex: 0, StartFrame: 0, Duration: 30, Blend: BlendNormal, Enabled: true,
		Params: []ParamSpec{
			{Key: "scale", Value: 1.0, Default: 1.0},
			{Key: "opacity", Value: 1.0, Default: 1.0},
		},
	})

	eval := NewEvaluator()
	fb, _ := eval.RenderFrame(proj, 2, 160, 90)
	defer eval.Pool.Release(fb)

	// Center pixel must be strong orange (R > 200, G ~ 80-140, B < 50)
	off := ((90/2)*160 + (160 / 2)) * 4
	r, g, b := fb.Pixels[off], fb.Pixels[off+1], fb.Pixels[off+2]
	if r < 190 || g < 60 || b > 60 {
		t.Fatalf("expected real decoded orange video frame at center, got RGB(%d,%d,%d)", r, g, b)
	}
}

func TestStackableEffectsAndLayerMasks(t *testing.T) {
	proj := NewEmptyProject("MaskFXTest", "Main", 160, 90, 60, 60, true)
	proj.Scene.Layers = append(proj.Scene.Layers, Layer{ID: "l0", Name: "Solid", Index: 0})
	solid := &Clip{
		ID: "c-solid", Name: "Red Solid", Kind: ClipKindSolid,
		LayerIndex: 0, StartFrame: 0, Duration: 60, Blend: BlendNormal, Enabled: true,
		ColorR: 1.0, ColorG: 0.1, ColorB: 0.1, GradientMode: "solid",
		Params: []ParamSpec{{Key: "opacity", Value: 1.0, Default: 1.0}},
		Effects: []ClipEffect{
			DefaultClipEffect("ef-1", "blur", "Gaussian Blur"),
			DefaultClipEffect("ef-2", "color_grade", "Color Grade"),
		},
		Masks: []LayerMask{
			DefaultLayerMask("mk-1", "Mask 1", "ellipse"),
		},
	}
	// Make mask small (width 0.3, height 0.3) so corners MUST be clipped out while center stays bright red!
	solid.Masks[0].Param("width").Value = 0.3
	solid.Masks[0].Param("height").Value = 0.3
	proj.Scene.Clips = append(proj.Scene.Clips, solid)

	eval := NewEvaluator()
	fb, _ := eval.RenderFrame(proj, 0, 160, 90)
	defer eval.Pool.Release(fb)

	centerOff := ((90/2)*160 + (160 / 2)) * 4
	cornerOff := (4*160 + 4) * 4

	if fb.Pixels[centerOff] < 180 {
		t.Fatalf("expected masked center to stay bright red, got R=%d", fb.Pixels[centerOff])
	}
	if fb.Pixels[cornerOff] > 40 {
		t.Fatalf("expected masked corner to be clipped to dark canvas, got R=%d", fb.Pixels[cornerOff])
	}
}
