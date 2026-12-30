package windows

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"avvvi/internal/ui/theme"
)

func TestDumpWindowScreenshots(t *testing.T) {
	outDir := os.Getenv("AVVVI_SNAP_DIR")
	if outDir == "" {
		return
	}
	st := NewStudioState()
	defer st.Supervisor.ShutdownAll()
	_ = NewWindowManager(st)
	// Evaluate several frames so LFO / BeatClock sparkline histories are populated.
	for f := 0; f <= 36; f += 2 {
		st.FrameSig.Set(f)
		st.RenderPreviewFrame()
	}
	myTheme := theme.BuildMyGoTheme()

	cases := []struct {
		name  string
		w, h  int
		setup func()
		view  func()
	}{
		{"preview", 640, 360, nil, func() {
			ui.Current().SetTheme(myTheme)
			renderPreviewWindow(st, func() *mygo.Window { return nil })
		}},
		{"timeline", 1040, 420, func() {
			st.CurveModeSig.Set(false)
			st.ExpandedLayers[1] = true
			st.ExpandedRevSig.Update(func(v int) int { return v + 1 })
		}, func() {
			ui.Current().SetTheme(myTheme)
			renderTimelineWindow(st, func() *mygo.Window { return nil })
		}},
		{"timeline_curves", 1040, 420, func() {
			st.CurveModeSig.Set(true)
			st.CurveParamKeySig.Set("scale")
			st.SelectedClipSig.Set("clip-ring")
			// Set a diagonal custom cubic-bezier so we visually verify the diagonal tangent lever!
			st.Project.Lock()
			if cl := st.Project.ClipByID("clip-ring"); cl != nil {
				if prm := cl.Param("scale"); prm != nil && len(prm.Keyframes) >= 2 {
					prm.Keyframes[0].Easing = "bezier"
					prm.Keyframes[0].Bezier.X1 = 0.28
					prm.Keyframes[0].Bezier.Y1 = 0.82
					prm.Keyframes[0].Bezier.X2 = 0.72
					prm.Keyframes[0].Bezier.Y2 = 0.18
				}
			}
			st.Project.Unlock()
		}, func() {
			ui.Current().SetTheme(myTheme)
			renderTimelineWindow(st, func() *mygo.Window { return nil })
		}},
		{"patch", 920, 440, nil, func() {
			ui.Current().SetTheme(myTheme)
			renderPatchWindow(st, func() *mygo.Window { return nil })
		}},
		{"inspector", 364, 680, func() {
			st.SelectClip("clip-ring")
		}, func() {
			ui.Current().SetTheme(myTheme)
			renderInspectorWindow(st, func() *mygo.Window { return nil })
		}},
		{"inspector_text", 364, 680, func() {
			cid, _ := st.CreateLayerPreset("text")
			st.Project.Lock()
			if cl := st.Project.ClipByID(cid); cl != nil && cl.Text != nil {
				cl.Text.Content = "PVVVIUTLS Vector Text"
				cl.Text.FontSize = 44
				cl.Text.StrokeWidth = 2.5
			}
			st.Project.Unlock()
			st.SelectClip(cid)
			st.MarkDirty()
		}, func() {
			ui.Current().SetTheme(myTheme)
			renderInspectorWindow(st, func() *mygo.Window { return nil })
		}},
		{"preview_text", 640, 360, nil, func() {
			ui.Current().SetTheme(myTheme)
			renderPreviewWindow(st, func() *mygo.Window { return nil })
		}},
		{"inspector_plugin", 364, 720, func() {
			// Load REAL AEPixelSorter2.aex if present in workspace plugins/
			if aexPath, err := filepath.Abs(filepath.Join("..", "..", "..", "plugins", "AEPixelSorter2.aex")); err == nil {
				if _, serr := os.Stat(aexPath); serr == nil {
					cid, _ := st.AddQuickNode("AEPixelSorter2", "plugin_worker", "plugin", "aex-helper")
					if lerr := st.LoadPluginIntoClip(cid, aexPath, ""); lerr == nil {
						st.ToggleKeyframe(cid, "fx_12", 0) // Angle keyframe
						_ = st.SetKeyframe(cid, "fx_12", 60, 135.0, "ease_in_out")
						st.ToggleKeyframe(cid, "fx_13", 0) // Threshold keyframe
						_ = st.SetKeyframe(cid, "fx_13", 60, 0.25, "ease_in_out")
						st.SelectClip(cid)
						st.FrameSig.Set(30)
						st.RenderPreviewFrame()
					}
				}
			}
		}, func() {
			ui.Current().SetTheme(myTheme)
			renderInspectorWindow(st, func() *mygo.Window { return nil })
		}},
		{"preview_plugin", 640, 360, nil, func() {
			ui.Current().SetTheme(myTheme)
			renderPreviewWindow(st, func() *mygo.Window { return nil })
		}},
		{"inspector_node", 364, 520, func() {
			st.ToggleNodeKeyframe("node-lfo", "freq", 0)
			_ = st.SetKeyframe("node-lfo", "freq", 60, 6.0, "ease_in_out")
			st.SelectNode("node-lfo")
		}, func() {
			ui.Current().SetTheme(myTheme)
			renderInspectorWindow(st, func() *mygo.Window { return nil })
		}},
		{"timeline_node_kf", 1040, 460, func() {
			st.CurveModeSig.Set(false)
			st.ExpandedLayers[1] = false
			for ni, nd := range st.Project.Scene.Graph.Nodes {
				if nd.ID == "node-lfo" {
					st.ExpandedLayers[-(ni + 1)] = true
				}
			}
			st.ExpandedRevSig.Update(func(v int) int { return v + 1 })
			st.TimelineScrollYSig.Set(110)
		}, func() {
			ui.Current().SetTheme(myTheme)
			renderTimelineWindow(st, func() *mygo.Window { return nil })
		}},
		{"patch_fx", 960, 460, func() {
			st.AddOperatorNode("mirror")
			st.AddOperatorNode("vector_repeat")
		}, func() {
			ui.Current().SetTheme(myTheme)
			renderPatchWindow(st, func() *mygo.Window { return nil })
		}},
		{"mediabin", 340, 440, nil, func() {
			ui.Current().SetTheme(myTheme)
			renderMediaBinWindow(st, func() *mygo.Window { return nil })
		}},
		{"settings", 560, 620, nil, func() {
			ui.Current().SetTheme(myTheme)
			renderSettingsWindow(st, func() *mygo.Window { return nil })
		}},
		{"docked_ae", 1280, 780, func() {
			st.CurveModeSig.Set(false)
			st.ApplyWorkspacePreset("Standard")
		}, func() {
			ui.Current().SetTheme(myTheme)
			renderDockedWindow(st, func() *mygo.Window { return nil })
		}},
		{"flux_panel", 300, 440, nil, func() {
			ui.Current().SetTheme(myTheme)
			renderFluxWindow(st, func() *mygo.Window { return nil })
		}},
		{"effects_panel", 280, 460, nil, func() {
			ui.Current().SetTheme(myTheme)
			renderEffectsWindow(st, func() *mygo.Window { return nil })
		}},
		{"welcome_screen", 560, 580, func() {
			st.RecentProjects = []RecentProjectEntry{
				{Name: "MV_TitleSequence", Path: `D:\Projects\MV_TitleSequence.pvv`, UpdatedAt: "2026-12-30 22:15"},
				{Name: "Kinetic_Opener", Path: `D:\Projects\Kinetic_Opener.pvv`, UpdatedAt: "2026-12-29 18:40"},
			}
			st.RecentRevSig.Update(func(v int) int { return v + 1 })
		}, func() {
			ui.Current().SetTheme(myTheme)
			renderWelcomeWindow(st, func() *mygo.Window { return nil })
		}},
		{"comp_settings", 480, 520, func() {
			st.CompDialogCreateSig.Set(false)
			st.CompDialogTargetSig.Set("comp-main")
			st.CompDialogRevSig.Update(func(v int) int { return v + 1 })
		}, func() {
			ui.Current().SetTheme(myTheme)
			renderCompSettingsWindow(st, func() *mygo.Window { return nil })
		}},
		{"character_panel", 300, 440, nil, func() {
			ui.Current().SetTheme(myTheme)
			renderCharacterWindow(st, func() *mygo.Window { return nil })
		}},
		{"inspector_effects_masks", 376, 620, func() {
			st.SelectClip("clip-ring")
			st.AddBuiltinEffectToClip("clip-ring", "blur", "Gaussian Blur")
			st.AddBuiltinEffectToClip("clip-ring", "glow", "Bloom Glow")
			st.AddMaskToClip("clip-ring", "ellipse")
		}, func() {
			ui.Current().SetTheme(myTheme)
			renderInspectorWindow(st, func() *mygo.Window { return nil })
		}},
		{"preview_mask", 640, 410, func() {
			st.SelectClip("clip-ring")
			st.RenderPreviewFrame()
		}, func() {
			ui.Current().SetTheme(myTheme)
			renderPreviewWindow(st, func() *mygo.Window { return nil })
		}},
		{"export_window", 500, 500, nil, func() {
			ui.Current().SetTheme(myTheme)
			renderExportWindow(st, func() *mygo.Window { return nil })
		}},
		{"preview_3d_gizmo", 640, 410, func() {
			st.SelectClip("clip-ring")
			st.ToggleClip3D("clip-ring")
			st.RenderPreviewFrame()
		}, func() {
			ui.Current().SetTheme(myTheme)
			renderPreviewWindow(st, func() *mygo.Window { return nil })
		}},
	}

	_ = os.MkdirAll(outDir, 0o755)
	for _, tc := range cases {
		if tc.setup != nil {
			tc.setup()
		}
		img := ui.Render(tc.view, tc.w, tc.h, 1.5)
		f, err := os.Create(filepath.Join(outDir, tc.name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		_ = png.Encode(f, img)
		_ = f.Close()
	}
}

func TestRealAEXPluginKeyframeRenderAndLayerReorder(t *testing.T) {
	st := NewStudioState()
	defer st.Supervisor.ShutdownAll()

	// 1. Default language MUST be English
	if st.LangSig.Peek() != "en" {
		t.Fatalf("expected default language 'en', got %q", st.LangSig.Peek())
	}

	// 2. Test Timeline Layer Reordering (MoveLayer)
	origName1 := st.Project.Scene.Layers[1].Name
	st.MoveLayer(1, 3)
	if st.Project.Scene.Layers[3].Name != origName1 {
		t.Fatalf("expected layer '%s' moved to index 3, got '%s'", origName1, st.Project.Scene.Layers[3].Name)
	}
	ring := st.Project.ClipByID("clip-ring")
	if ring == nil || ring.LayerIndex != 3 {
		t.Fatalf("expected clip-ring LayerIndex remapped to 3, got %v", ring)
	}

	// 3. Test real AEPixelSorter2.aex discovery, keyframing & out-of-process pixel rendering via aex-helper!
	aexPath, err := filepath.Abs(filepath.Join("..", "..", "..", "plugins", "AEPixelSorter2.aex"))
	if err != nil {
		t.Skip("no AEPixelSorter2.aex")
	}
	if _, err := os.Stat(aexPath); err != nil {
		t.Skip("AEPixelSorter2.aex not present")
	}

	// Render baseline frame without plugin
	fbBase, _ := st.Evaluator.RenderFrame(st.Project, 30, 320, 180)
	baseCopy := append([]byte(nil), fbBase.Pixels...)
	st.Evaluator.Pool.Release(fbBase)

	cid, _ := st.AddQuickNode("AEPixelSorter2", "plugin_worker", "plugin", "aex-helper")
	if err := st.LoadPluginIntoClip(cid, aexPath, ""); err != nil {
		t.Fatalf("LoadPluginIntoClip failed: %v", err)
	}
	cl := st.Project.ClipByID(cid)
	if cl == nil || len(cl.Params) < 15 {
		t.Fatalf("expected AEPixelSorter2 real params (>=15), got %d", len(cl.Params))
	}
	// Keyframe Angle (fx_12) and Threshold (fx_13) across frames 0..60!
	if err := st.SetKeyframe(cid, "fx_12", 0, 0.0, "linear"); err != nil {
		t.Fatalf("SetKeyframe fx_12@0: %v", err)
	}
	if err := st.SetKeyframe(cid, "fx_12", 60, 90.0, "linear"); err != nil {
		t.Fatalf("SetKeyframe fx_12@60: %v", err)
	}
	if err := st.SetKeyframe(cid, "fx_13", 0, 0.15, "linear"); err != nil {
		t.Fatalf("SetKeyframe fx_13@0: %v", err)
	}
	if err := st.SetKeyframe(cid, "fx_13", 60, 0.75, "linear"); err != nil {
		t.Fatalf("SetKeyframe fx_13@60: %v", err)
	}

	fb0, _ := st.Evaluator.RenderFrame(st.Project, 0, 320, 180)
	px0 := append([]byte(nil), fb0.Pixels...)
	st.Evaluator.Pool.Release(fb0)

	fb30, _ := st.Evaluator.RenderFrame(st.Project, 30, 320, 180)
	px30 := append([]byte(nil), fb30.Pixels...)
	st.Evaluator.Pool.Release(fb30)

	diffBase := 0
	diffAnim := 0
	for i := 0; i < len(px30); i += 4 {
		if px30[i] != baseCopy[i] || px30[i+1] != baseCopy[i+1] || px30[i+2] != baseCopy[i+2] {
			diffBase++
		}
		if px30[i] != px0[i] || px30[i+1] != px0[i+1] || px30[i+2] != px0[i+2] {
			diffAnim++
		}
	}
	if diffBase == 0 {
		t.Fatalf("expected AEPixelSorter2 to actually process pixels (diffBase=0)")
	}
	if diffAnim == 0 {
		t.Fatalf("expected keyframed AEPixelSorter2 params to change pixels across frames (diffAnim=0)")
	}
	t.Logf("REAL AEPixelSorter2.aex verified: %d params discovered | diffVsBase=%d px | diffKeyframed=%d px", len(cl.Params), diffBase, diffAnim)
}
