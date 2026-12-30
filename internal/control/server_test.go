package control

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"avvvi/internal/ui/windows"
)

func TestControlServerEndToEndRPC(t *testing.T) {
	st := windows.NewStudioState()
	defer st.Supervisor.ShutdownAll()
	_ = windows.NewWindowManager(st)

	srv := NewServer(st, "127.0.0.1:0")
	if err := srv.Start(); err != nil {
		t.Fatalf("failed to start control server: %v", err)
	}
	defer srv.Close()

	call := func(method string, params any) RPCResponse {
		var raw json.RawMessage
		if params != nil {
			b, _ := json.Marshal(params)
			raw = b
		}
		body, _ := json.Marshal(RPCRequest{Method: method, Params: raw})
		resp, err := http.Post("http://"+srv.Addr()+"/rpc", "application/json", bytes.NewReader(body))
		if err != nil {
			t.Fatalf("POST /rpc %s failed: %v", method, err)
		}
		defer resp.Body.Close()
		var out RPCResponse
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatalf("decode %s failed: %v", method, err)
		}
		if !out.OK {
			t.Fatalf("rpc %s returned error: %s", method, out.Error)
		}
		return out
	}

	call("status", nil)
	call("transport", map[string]any{"action": "seek", "frame": 30})
	call("param.set", map[string]any{"clip_id": "clip-ring", "key": "scale", "value": 1.45})
	call("keyframe.set", map[string]any{"clip_id": "clip-ring", "key": "rotation", "frame": 60, "value": 180, "easing": "ease_in_out"})
	call("curve.set", map[string]any{"clip_id": "clip-ring", "key": "rotation", "frame": 60, "x1": 0.2, "y1": 0.9, "x2": 0.8, "y2": 0.1})
	call("timeline.filter", map[string]any{"query": "Ring", "mode": "all"})
	call("timeline.batch", map[string]any{"action": "opacity_delta", "delta": -0.1})
	call("timeline.filter", map[string]any{"query": "", "mode": "all"})
	call("node.add_signal", map[string]any{"kind": "noise_1d"})
	call("node.param_set", map[string]any{"node_id": "node-lfo", "key": "freq", "value": 2.0})
	call("node.bypass", map[string]any{"node_id": "node-lfo"})
	call("node.bypass", map[string]any{"node_id": "node-lfo"})
	call("script.load", map[string]any{"name": "Wave.anm2", "source": "--track0:Amp,0,100,20,1\nobj.ox = obj.ox + obj.track0"})
	call("settings.set", map[string]any{"lang": "ja", "theme": "dark", "backdrop": "mica_alt"})
	call("clip.add", map[string]any{"title": "Agent Ring", "kind": "shape"})

	// Test .pvv project save & reload round-trip + workspace/proxy/plugins RPC
	projPath := filepath.Join(t.TempDir(), "test_save.pvv")
	call("project.save", map[string]any{"path": projPath})
	call("project.open", map[string]any{"path": projPath})
	call("preview.proxy", map[string]any{"scale": "half"})
	call("workspace.mode", map[string]any{"mode": "docked"})
	call("workspace.mode", map[string]any{"mode": "multi"})
	call("plugins.rescan", nil)

	// Test .exo import via RPC
	exoPath := filepath.Join(t.TempDir(), "sample.exo")
	_ = os.WriteFile(exoPath, []byte("[exedit]\nwidth=640\nheight=360\nrate=60\nlength=120\n[0]\nstart=1\nend=60\nlayer=1\n[0.0]\n_name=テキスト\nテキスト=Hello\n"), 0o644)
	call("import.exo", map[string]any{"path": exoPath})

	outPNG := filepath.Join(t.TempDir(), "frame30.png")
	call("render.frame", map[string]any{"frame": 30, "output_path": outPNG})
	fi, err := os.Stat(outPNG)
	if err != nil || fi.Size() == 0 {
		t.Fatalf("expected non-empty rendered PNG at %s: err=%v", outPNG, err)
	}
}
