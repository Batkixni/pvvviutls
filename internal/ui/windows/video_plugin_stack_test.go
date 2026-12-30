package windows

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"avvvi/internal/engine"
)

func TestStackRealAEXAndOFXOnVideoLayer(t *testing.T) {
	ffmpegPath, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not available")
	}

	st := NewStudioStateEmpty()
	defer st.Supervisor.ShutdownAll()
	st.CreateNewProject("VideoFXTest", "Main", 320, 180, 30, 60, true)

	// 1. Create a real gradient/testsrc MP4 video and import onto Timeline
	mp4Path := filepath.Join(t.TempDir(), "clip.mp4")
	cmd := exec.Command(ffmpegPath,
		"-y", "-v", "error",
		"-f", "lavfi", "-i", "testsrc=size=320x180:rate=30:duration=0.5",
		"-c:v", "libx264", "-pix_fmt", "yuv420p",
		mp4Path,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg sample failed: %v (%s)", err, string(out))
	}

	if n := st.ImportMediaFiles([]string{mp4Path}, true); n != 1 {
		t.Fatalf("expected 1 imported video, got %d", n)
	}
	vidClipID := st.SelectedClipSig.Peek()
	if vidClipID == "" {
		t.Fatal("expected imported video clip to be selected")
	}

	// Render baseline frame of the raw video
	fbBase, _ := st.Evaluator.RenderFrame(st.Project, 2, 320, 180)
	basePx := append([]byte(nil), fbBase.Pixels...)
	st.Evaluator.Pool.Release(fbBase)

	// 2. Stack real AEPixelSorter2.aex directly onto the MP4 video layer!
	aexPx := basePx
	aexPath, _ := filepath.Abs(filepath.Join("..", "..", "..", "plugins", "AEPixelSorter2.aex"))
	if _, err := os.Stat(aexPath); err == nil {
		if err := st.AddPluginEffectToClip(vidClipID, aexPath, ""); err != nil {
			t.Fatalf("AddPluginEffectToClip(.aex) failed: %v", err)
		}
		st.Project.RLock()
		cl := st.Project.ClipByID(vidClipID)
		if len(cl.Effects) != 1 || len(cl.Effects[0].Params) < 10 {
			st.Project.RUnlock()
			t.Fatalf("expected stacked AEX effect with real params on video clip, got %d effects", len(cl.Effects))
		}
		st.Project.RUnlock()

		fbAEX, _ := st.Evaluator.RenderFrame(st.Project, 2, 320, 180)
		aexPx = append([]byte(nil), fbAEX.Pixels...)
		st.Evaluator.Pool.Release(fbAEX)

		if bytes.Equal(basePx, aexPx) {
			t.Fatalf("AEX plugin stacked on video layer produced identical pixels to raw video (effect did not render!)")
		}
		// Ensure compositing did NOT blow out the frame to pure white (the 0..255 vs 0..1 blendPixel bug!)
		whiteCount := 0
		totalPix := 320 * 180
		for i := 0; i < totalPix*4; i += 4 {
			if aexPx[i] == 255 && aexPx[i+1] == 255 && aexPx[i+2] == 255 {
				whiteCount++
			}
		}
		if float64(whiteCount)/float64(totalPix) > 0.45 {
			t.Fatalf("stacked effect compositing blew out to white: %.1f%% pure white pixels", float64(whiteCount)*100/float64(totalPix))
		}
		t.Logf("AEPixelSorter2.aex stacked & rendered onto MP4 video layer cleanly (white=%.1f%%)!", float64(whiteCount)*100/float64(totalPix))
	}

	// 3. Stack real system OpenFX .ofx.bundle directly onto the SAME MP4 video layer!
	ofxBundle := `C:\Program Files\Common Files\OFX\Plugins\BorisFX\Continuum\BCCPlus\BCC+.ofx.bundle`
	if _, err := os.Stat(ofxBundle); err == nil {
		if err := st.AddPluginEffectToClip(vidClipID, ofxBundle, "com.borisfx.bcc_dft.ofx.borders"); err != nil {
			t.Fatalf("AddPluginEffectToClip(.ofx.bundle) failed: %v", err)
		}
		st.Project.RLock()
		cl := st.Project.ClipByID(vidClipID)
		effCount := len(cl.Effects)
		st.Project.RUnlock()
		if effCount < 2 {
			t.Fatalf("expected 2 stacked effects on video clip, got %d", effCount)
		}

		fbOFX, _ := st.Evaluator.RenderFrame(st.Project, 2, 320, 180)
		ofxPx := append([]byte(nil), fbOFX.Pixels...)
		st.Evaluator.Pool.Release(fbOFX)

		if bytes.Equal(aexPx, ofxPx) {
			t.Fatalf("OFX bundle stacked on video layer produced identical pixels to pre-OFX frame (OFX did not render!)")
		}
		t.Logf("BCC+Borders (.ofx.bundle) stacked & rendered onto MP4 video layer successfully!")
	}
}

func TestAdjustmentLayerEffectsCopyPasteAndMediaBox(t *testing.T) {
	st := NewStudioStateEmpty()
	defer st.Supervisor.ShutdownAll()
	st.CreateNewProject("AdjTest", "Main", 160, 90, 60, 120, true) // Top Layer on Top!

	// 1. Add a Shape layer (will sit at Layer 1 once Adjustment is placed above it on Layer 0)
	shapeCID, _ := st.CreateLayerPreset("shape")
	adjCID, _ := st.CreateLayerPreset("adjustment")
	// Move Adjustment Layer to index 0 (TOP layer in StackTopFirst=true -> draws LAST over layers beneath!)
	st.MoveLayer(1, 0)

	fbBefore, _ := st.Evaluator.RenderFrame(st.Project, 0, 160, 90)
	beforePx := append([]byte(nil), fbBefore.Pixels...)
	st.Evaluator.Pool.Release(fbBefore)

	// Stack Pixelate + Color Grade directly onto the Adjustment Layer!
	efID := st.AddBuiltinEffectToClip(adjCID, "color_grade", "Color Grade")
	st.SetClipEffectParam(adjCID, efID, "brightness", 0.5, false)

	fbAfter, _ := st.Evaluator.RenderFrame(st.Project, 0, 160, 90)
	afterPx := append([]byte(nil), fbAfter.Pixels...)
	st.Evaluator.Pool.Release(fbAfter)

	if bytes.Equal(beforePx, afterPx) {
		t.Fatal("Adjustment Layer stacked effect did NOT affect layer beneath it!")
	}

	// 2. Test Ctrl+C / Ctrl+V Copy-Paste preserves stacked Effects & Masks
	st.SelectClip(adjCID)
	st.AddMaskToClip(adjCID, "rect")
	st.CopySelected()
	beforeCount := len(st.Project.Scene.Clips)
	st.PasteClipboard()
	if len(st.Project.Scene.Clips) != beforeCount+1 {
		t.Fatalf("expected PasteClipboard to add 1 clip, got %d -> %d", beforeCount, len(st.Project.Scene.Clips))
	}
	pasted := st.Project.ClipByID(st.SelectedClipSig.Peek())
	if pasted == nil || len(pasted.Effects) != 1 || len(pasted.Masks) != 1 {
		t.Fatalf("expected pasted clip to deep-clone Effects(1) & Masks(1), got %+v", pasted)
	}

	// 3. Test clipScreenBox matches exact 16:9 media dimensions
	st.Project.Lock()
	st.Project.Media = append(st.Project.Media, &engine.MediaAsset{ID: "m1", Kind: engine.MediaVideo, Width: 1920, Height: 1080})
	cl := st.Project.ClipByID(shapeCID)
	cl.Kind = engine.ClipKindMedia
	cl.AssetID = "m1"
	cl.Param("scale").Value = 1.0
	dst := ui.Rect{X: 0, Y: 0, W: 640, H: 360}
	_, _, _, _, hw, hh, _ := clipScreenBox(st.Project, cl, 0, dst)
	st.Project.Unlock()
	if hw < 319 || hw > 321 || hh < 179 || hh > 181 {
		t.Fatalf("expected 16:9 media box halfW=320 halfH=180, got halfW=%.1f halfH=%.1f", hw, hh)
	}

	// 4. Test H:M:S duration conversion
	if got := durationHMSToFrames(1, 2, 3, 60); got != 223380 {
		t.Fatalf("durationHMSToFrames(1,2,3,60) = %d, want 223380", got)
	}
}

func TestDeleteLayerAutoSaveAndPreviewPanZoom(t *testing.T) {
	st := NewStudioStateEmpty()
	defer st.Supervisor.ShutdownAll()
	st.CreateNewProject("AutoSaveTest", "Main", 640, 360, 60, 300, true)

	// 1. Delete clip automatically cleans up empty layer row, and DeleteLayer deletes empty rows directly
	c1, _ := st.CreateLayerPreset("shape")
	_, _ = st.CreateLayerPreset("text")
	if len(st.Project.Scene.Layers) != 2 {
		t.Fatalf("expected 2 layers, got %d", len(st.Project.Scene.Layers))
	}
	st.SelectClip(c1)
	st.DeleteSelectedKeyframesOrClip()
	if len(st.Project.Scene.Layers) != 1 {
		t.Fatalf("expected empty layer to be auto-removed after deleting clip, got %d layers", len(st.Project.Scene.Layers))
	}
	// Explicitly add an empty layer and delete it via DeleteLayer
	st.Project.Lock()
	st.Project.Scene.Layers = append(st.Project.Scene.Layers, engine.Layer{ID: "empty-l", Name: "Empty", Index: 1})
	st.Project.Unlock()
	st.DeleteLayer(1)
	if len(st.Project.Scene.Layers) != 1 {
		t.Fatalf("expected DeleteLayer to remove empty layer, got %d", len(st.Project.Scene.Layers))
	}

	// 2. Continuous Auto-Save after first save
	pvvPath := filepath.Join(t.TempDir(), "autosave.pvv")
	if err := st.SaveProjectTo(pvvPath); err != nil {
		t.Fatalf("initial SaveProjectTo failed: %v", err)
	}
	// Make a brand-new edit WITHOUT calling SaveProject()!
	_, _ = st.CreateLayerPreset("solid")
	st.FlushAutoSave()

	reloaded, err := engine.LoadProjectFile(pvvPath)
	if err != nil {
		t.Fatalf("LoadProjectFile failed: %v", err)
	}
	if len(reloaded.Scene.Layers) != 2 {
		t.Fatalf("expected auto-saved project to contain 2 layers, got %d", len(reloaded.Scene.Layers))
	}

	// 3. Preview Pan & Zoom math
	st.PreviewZoomSig.Set(1.5)
	st.PreviewPanXSig.Set(40)
	st.PreviewPanYSig.Set(-25)
	dst := computePreviewDstRect(st, ui.Rect{X: 0, Y: 36, W: 640, H: 360})
	if dst.W != 960 || dst.H != 540 {
		t.Fatalf("expected zoomed 1.5x dims 960x540, got %.0fx%.0f", dst.W, dst.H)
	}
	if dst.X != -160+40 || dst.Y != 36-90-25 {
		t.Fatalf("unexpected panned origin: (%.1f, %.1f)", dst.X, dst.Y)
	}
}

func TestTypographySystemFontsNotes3DAndMaskPath(t *testing.T) {
	// 1. System font discovery & TrueType resolution
	fonts := engine.ListSystemFonts()
	if len(fonts) < 5 {
		t.Fatalf("expected >= 5 system fonts on Windows, got %d", len(fonts))
	}
	if p := engine.SystemFontPath(fonts[0].Family); p == "" {
		t.Fatalf("expected non-empty SystemFontPath for %q", fonts[0].Family)
	}

	st := NewStudioStateEmpty()
	defer st.Supervisor.ShutdownAll()
	st.CreateNewProject("PolishTest", "Main", 320, 180, 60, 180, true)

	// 2. Multi-line Notes persistence inside .pvv project
	st.ensureProjectNote("note-1", "Notes")
	st.updateProjectNote("note-1", "Line 1\nLine 2\nShot timing 00:01:15")
	pvvPath := filepath.Join(t.TempDir(), "notes.pvv")
	if err := st.SaveProjectTo(pvvPath); err != nil {
		t.Fatalf("SaveProjectTo failed: %v", err)
	}
	loaded, err := engine.LoadProjectFile(pvvPath)
	if err != nil {
		t.Fatalf("LoadProjectFile failed: %v", err)
	}
	if len(loaded.Notes) != 1 || loaded.Notes[0].Content != "Line 1\nLine 2\nShot timing 00:01:15" {
		t.Fatalf("expected persisted multi-line note, got %+v", loaded.Notes)
	}

	// 3. ToggleClip3D populates 3D transform params and bumps EffectsRevSig for Inspector rebuild
	cid, _ := st.CreateLayerPreset("solid")
	beforeRev := st.EffectsRevSig.Peek()
	st.ToggleClip3D(cid)
	if st.EffectsRevSig.Peek() <= beforeRev {
		t.Fatalf("ToggleClip3D must bump EffectsRevSig so Inspector immediately renders 3D controls")
	}
	st.Project.RLock()
	cl := st.Project.ClipByID(cid)
	if !cl.Is3D || cl.Param("pos_z") == nil || cl.Param("rot_x") == nil || cl.Param("rot_y") == nil || cl.Param("rotation") == nil {
		st.Project.RUnlock()
		t.Fatalf("expected Is3D=true and pos_z/rot_x/rot_y/rotation params after ToggleClip3D")
	}
	st.Project.RUnlock()

	// Verify Timeline rows immediately expose pos_z, rot_x, rot_y right in the layer!
	rows3D := buildAERows(st)
	seenKeys := map[string]bool{}
	for _, r := range rows3D {
		if r.isProp && r.clip != nil && r.clip.ID == cid && r.param != nil {
			seenKeys[r.param.Key] = true
		}
	}
	for _, want := range []string{"pos_z", "rot_x", "rot_y", "rotation"} {
		if !seenKeys[want] {
			t.Fatalf("expected Timeline rows to include 3D param %q when Is3D=true, got %v", want, seenKeys)
		}
	}

	// 4. Mask auto-selection, path vertex manipulation, and cleanup on removal
	mid := st.AddMaskToClip(cid, "path")
	if st.SelectedMaskID.Peek() != mid {
		t.Fatalf("expected newly added mask %q to be auto-selected in Preview, got %q", mid, st.SelectedMaskID.Peek())
	}
	fb1, _ := st.Evaluator.RenderFrame(st.Project, 0, 160, 90)
	px1 := append([]byte(nil), fb1.Pixels...)
	st.Evaluator.Pool.Release(fb1)

	st.Project.Lock()
	cl = st.Project.ClipByID(cid)
	cl.Masks[0].Points[0] = [2]float64{-0.65, -0.55}
	cl.Masks[0].Points[2] = [2]float64{0.65, 0.55}
	st.Project.Unlock()

	fb2, _ := st.Evaluator.RenderFrame(st.Project, 0, 160, 90)
	px2 := append([]byte(nil), fb2.Pixels...)
	st.Evaluator.Pool.Release(fb2)
	if bytes.Equal(px1, px2) {
		t.Fatalf("expected dragging mask path vertices to change rendered output")
	}

	st.RemoveClipMask(cid, 0)
	if st.SelectedMaskID.Peek() != "" {
		t.Fatalf("expected SelectedMaskID to clear after removing active mask, got %q", st.SelectedMaskID.Peek())
	}
}
