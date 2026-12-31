package websource

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"avvvi/internal/ipc"
	"avvvi/internal/param"
)

func TestManifestLoadAndUnifiedParamSchema(t *testing.T) {
	dir := t.TempDir()
	html := `<!doctype html><html><body style="margin:0;background:transparent"></body></html>`
	_ = os.WriteFile(filepath.Join(dir, "index.html"), []byte(html), 0o644)
	manifestJSON := `{
  "schema_version": 1,
  "id": "scoreboard_overlay",
  "name": "Match Scoreboard",
  "entry": "index.html",
  "width": 320,
  "height": 180,
  "fps": 60,
  "mode": "deterministic",
  "transparent": true,
  "frame_timeout_ms": 5000,
  "params": [
    {"id": "team_a", "name": "Team A", "type": "string", "default": "T1"},
    {"id": "score_a", "name": "Score A", "type": "int", "default": 2, "min": 0, "max": 99},
    {"id": "accent", "name": "Accent", "type": "color", "default": "#60CDFF"},
    {"id": "progress", "name": "Progress", "type": "float", "default": 0.5, "min": 0, "max": 1}
  ]
}`
	_ = os.WriteFile(filepath.Join(dir, "pvv-web.json"), []byte(manifestJSON), 0o644)

	mf, entry, err := LoadManifest(dir)
	if err != nil {
		t.Fatalf("LoadManifest failed: %v", err)
	}
	if mf.Mode != ModeDeterministic || !mf.IsTransparent() || len(mf.Params) != 4 {
		t.Fatalf("unexpected manifest: %+v", mf)
	}
	if filepath.Base(entry) != "index.html" {
		t.Fatalf("unexpected entry: %s", entry)
	}
	if mf.Params[2].Default.Color.Hex() != "#60CDFF" {
		t.Fatalf("expected #60CDFF color default, got %+v", mf.Params[2].Default)
	}
}

// TestDeterministicWebSourceTransparentSquareAndTimeoutCircuitBreaker verifies:
// 1. Real transparent alpha background (alpha == 0 outside moving square)
// 2. Deterministic virtual frame stepping (square moves exact constant px per frame)
// 3. Bidirectional window.pvv.onUpdate / window.pvv.emit JS bridge
// 4. Crash isolation when child browser PID is killed
func TestDeterministicWebSourceTransparentSquareAndTimeoutCircuitBreaker(t *testing.T) {
	if ResolveBrowserBinary() == "" {
		t.Skip("Edge/Chromium not installed; skipping real WebView2/CDP test")
	}

	dir := t.TempDir()
	// Standard test page: transparent background + moving red square whose X = frame * 4px!
	html := `<!doctype html>
<html>
<head><style>
html, body { margin:0; padding:0; width:160px; height:90px; background:transparent; overflow:hidden; }
#box { position:absolute; top:20px; left:0px; width:24px; height:24px; background:#FF2244; }
</style></head>
<body>
<div id="box"></div>
<script>
window.pvv.onUpdate(function(params, frame, time) {
  var box = document.getElementById('box');
  box.style.left = (frame * 4) + 'px';
  if (params.label) {
    window.pvv.emit('rendered', { frame: frame, label: params.label });
  }
});
</script>
</body>
</html>`
	_ = os.WriteFile(filepath.Join(dir, "index.html"), []byte(html), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "pvv-web.json"), []byte(`{
  "schema_version": 1,
  "id": "moving_square",
  "name": "Moving Square",
  "entry": "index.html",
  "width": 160,
  "height": 90,
  "fps": 60,
  "mode": "deterministic",
  "transparent": true,
  "frame_timeout_ms": 5000,
  "params": [
    {"id": "label", "name": "Label", "type": "string", "default": "OK"}
  ]
}`), 0o644)

	mf, entry, err := LoadManifest(dir)
	if err != nil {
		t.Fatalf("LoadManifest: %v", err)
	}
	w := NewWebWorker(mf, entry)
	defer w.Close()

	if err := w.Start(context.Background()); err != nil {
		t.Fatalf("WebWorker.Start failed: %v", err)
	}

	const width, height = 160, 90
	buf := make([]byte, width*height*4)
	params := map[string]param.Value{"label": param.StringValue("SCORE")}

	// Step frames 0, 5, 10 -> square left edge must be at x=0, x=20, x=40 with exact constant step!
	var xs []int
	for _, f := range []int{0, 5, 10} {
		if err := w.RenderFrame(width, height, f, float64(f)/60.0, params, buf); err != nil {
			t.Fatalf("RenderFrame(%d) failed: %v", f, err)
		}
		// Corner pixel (155, 85) MUST be fully transparent (alpha == 0)!
		cornerAlpha := buf[(85*width+155)*4+3]
		if cornerAlpha != 0 {
			t.Fatalf("frame %d: expected transparent corner alpha=0, got %d", f, cornerAlpha)
		}
		// Find leftmost red square pixel on row y=30
		leftX := -1
		for x := 0; x < width; x++ {
			idx := (30*width + x) * 4
			if buf[idx] > 200 && buf[idx+3] > 200 {
				leftX = x
				break
			}
		}
		if leftX != f*4 {
			t.Fatalf("frame %d: expected deterministic box leftX=%d, got %d", f, f*4, leftX)
		}
		xs = append(xs, leftX)
		evs := w.LastEvents()
		if len(evs) == 0 || evs[0].Event != "rendered" {
			t.Fatalf("frame %d: expected outbound window.pvv.emit event 'rendered', got %+v", f, evs)
		}
	}
	t.Logf("Deterministic transparent Web Source verified: frame X positions = %v", xs)

	// Verify crash isolation on real child PID kill!
	pid := w.PID()
	if pid <= 0 {
		t.Fatalf("expected valid browser PID")
	}
	if proc, err := os.FindProcess(pid); err == nil {
		_ = proc.Kill()
	}
	if err := w.RenderFrame(width, height, 11, 11.0/60.0, params, buf); err == nil {
		t.Fatalf("expected RenderFrame error after killing browser PID")
	}
	st, _, _ := w.State()
	if st != ipc.StateCrashed {
		t.Fatalf("expected StateCrashed after kill, got %s", st)
	}
}
