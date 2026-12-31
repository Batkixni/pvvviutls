package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestGoldenPVVCompatibilityAndRoundTrip(t *testing.T) {
	goldenPath := filepath.Join("testdata", "golden_v2.pvv")
	raw, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("read golden .pvv: %v", err)
	}

	proj, err := UnmarshalProjectJSON(raw)
	if err != nil {
		t.Fatalf("UnmarshalProjectJSON(golden_v2.pvv) failed: %v", err)
	}

	if proj.Name != "PVVVIUTLS Golden Fixture v2" {
		t.Fatalf("unexpected project name: %q", proj.Name)
	}
	if proj.Width != 1920 || proj.Height != 1080 || proj.FPS != 60 || proj.DurationFrames != 180 {
		t.Fatalf("unexpected project dims: %dx%d @ %v (%df)", proj.Width, proj.Height, proj.FPS, proj.DurationFrames)
	}
	if len(proj.Comps) != 2 {
		t.Fatalf("expected 2 comps (main + lower third), got %d", len(proj.Comps))
	}
	if len(proj.Notes) != 1 || proj.Notes[0].Content != "Intro beat at frame 24" {
		t.Fatalf("notes did not decode cleanly: %+v", proj.Notes)
	}
	if len(proj.Folders) != 1 || proj.Folders[0].Name != "Compositions" {
		t.Fatalf("folders did not decode cleanly: %+v", proj.Folders)
	}

	titleClip := proj.ClipByID("clip-title")
	if titleClip == nil {
		t.Fatalf("missing clip-title")
	}
	if !titleClip.Is3D || !titleClip.MotionBlur || titleClip.Text == nil || titleClip.Text.Content != "PVVVIUTLS" {
		t.Fatalf("title clip properties corrupted: %+v", titleClip)
	}
	if len(titleClip.Effects) != 1 || titleClip.Effects[0].Kind != "glow" {
		t.Fatalf("expected 1 glow effect, got %+v", titleClip.Effects)
	}
	if len(titleClip.Masks) != 1 || titleClip.Masks[0].Mode != MaskAdd {
		t.Fatalf("expected 1 add mask, got %+v", titleClip.Masks)
	}
	posX := titleClip.Param("pos_x")
	if posX == nil || len(posX.Keyframes) != 2 || posX.Keyframes[0].Easing != EasingBezier {
		t.Fatalf("keyframes did not preserve bezier data: %+v", posX)
	}
	scale := titleClip.Param("scale")
	if scale == nil || scale.Expression != "value + Math.sin(time * 2) * 0.05" {
		t.Fatalf("expression not preserved: %+v", scale)
	}

	// Verify the loaded golden project evaluates & renders deterministically without panics.
	eval := NewEvaluator()
	var st SceneState
	st = eval.Evaluate(proj, 30, &st)
	fb := eval.Pool.Acquire(320, 180)
	defer eval.Pool.Release(fb)
	eval.RenderInto(&st, fb)
	if len(st.ActiveClips) != 2 {
		t.Fatalf("expected 2 active clips at frame 30, got %d", len(st.ActiveClips))
	}

	// Round-trip marshal -> unmarshal preserves all golden properties.
	out, err := MarshalProjectJSON(proj)
	if err != nil {
		t.Fatalf("MarshalProjectJSON failed: %v", err)
	}
	proj2, err := UnmarshalProjectJSON(out)
	if err != nil {
		t.Fatalf("re-unmarshal failed: %v", err)
	}
	if c2 := proj2.ClipByID("clip-title"); c2 == nil || len(c2.Effects) != 1 || len(c2.Masks) != 1 || c2.Param("scale").Expression != scale.Expression {
		t.Fatalf("round-trip lost clip data: %+v", c2)
	}
}

func TestPVVForwardAndLegacyCompatibility(t *testing.T) {
	// 1. Future schema with extra unknown fields (Node/Web/Live/PSD) must still load cleanly.
	goldenPath := filepath.Join("testdata", "golden_v2.pvv")
	raw, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	var generic map[string]any
	if err := json.Unmarshal(raw, &generic); err != nil {
		t.Fatalf("unmarshal generic: %v", err)
	}
	projMap := generic["project"].(map[string]any)
	projMap["live_workspace_future"] = map[string]any{"bpm": 128, "cue_banks": []string{"intro", "drop"}}
	projMap["web_sources_future"] = []map[string]any{{"manifest": "pvv-web.json", "mode": "deterministic"}}
	projMap["psd_hot_reload_future"] = map[string]any{"watch": true, "layer_ids": []int{101, 102}}
	futureBytes, err := json.Marshal(generic)
	if err != nil {
		t.Fatalf("marshal future json: %v", err)
	}
	pFuture, err := UnmarshalProjectJSON(futureBytes)
	if err != nil {
		t.Fatalf("future .pvv failed to load: %v", err)
	}
	if pFuture.ClipByID("clip-title") == nil {
		t.Fatalf("future .pvv lost clip-title")
	}

	// 2. Legacy unwrapped v1 .pvv with zero dims/fps must hydrate defaults cleanly.
	legacyRaw := []byte(`{"Name":"Legacy v1","Scene":{"Layers":[],"Clips":[]}}`)
	pLegacy, err := UnmarshalProjectJSON(legacyRaw)
	if err != nil {
		t.Fatalf("legacy v1 .pvv failed to load: %v", err)
	}
	if pLegacy.Width != 640 || pLegacy.Height != 360 || pLegacy.FPS != 60 || pLegacy.DurationFrames != 300 {
		t.Fatalf("legacy defaults not applied: %+v", pLegacy)
	}
	if pLegacy.Scene.Graph == nil || len(pLegacy.Comps) != 1 {
		t.Fatalf("legacy scene graph/comps not ensured")
	}
}
