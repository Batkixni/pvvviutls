package control

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"avvvi/internal/ui/windows"
)

func TestPhases1To5EndToEndControlAndWebRemote(t *testing.T) {
	st := windows.NewStudioState()
	defer st.ShutdownWebWorkers()
	defer func() {
		if st.LiveTicker != nil {
			st.LiveTicker.Stop()
		}
		if st.LiveBus != nil {
			st.LiveBus.Close()
		}
	}()

	srv := NewServer(st, "127.0.0.1:0")
	if err := srv.Start(); err != nil {
		t.Fatalf("Start control server failed: %v", err)
	}
	defer srv.Close()

	baseURL := "http://" + srv.Addr()
	callRPC := func(method string, params any) map[string]any {
		t.Helper()
		rawP, _ := json.Marshal(params)
		body, _ := json.Marshal(map[string]any{"method": method, "params": json.RawMessage(rawP)})
		resp, err := http.Post(baseURL+"/rpc", "application/json", bytes.NewReader(body))
		if err != nil {
			t.Fatalf("POST /rpc %s failed: %v", method, err)
		}
		defer resp.Body.Close()
		var out struct {
			OK     bool            `json:"ok"`
			Error  string          `json:"error"`
			Result json.RawMessage `json:"result"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatalf("decode /rpc %s: %v", method, err)
		}
		if !out.OK {
			t.Fatalf("RPC %s returned error: %s", method, out.Error)
		}
		var res map[string]any
		_ = json.Unmarshal(out.Result, &res)
		return res
	}

	// 1. Phase 1: Dual-mode Studio <-> Live toggle & MasterClock BPM
	rLive := callRPC("workspace.profile", map[string]any{"profile": "live"})
	if rLive["profile"] != "live" || rLive["live_running"] != true {
		t.Fatalf("expected live mode running, got %+v", rLive)
	}
	rClk := callRPC("live.clock", map[string]any{"bpm": 128})
	if rClk["bpm"].(float64) != 128 {
		t.Fatalf("expected bpm=128, got %+v", rClk)
	}
	rStudio := callRPC("workspace.profile", map[string]any{"profile": "studio"})
	if rStudio["profile"] != "studio" || rStudio["live_running"] != false {
		t.Fatalf("expected studio mode stopped live ticker, got %+v", rStudio)
	}

	// 2. Phase 2: Expose clip property -> Live & Sub-Patch & DataCHOP HTTP ingest & Rig packaging
	st.Project.RLock()
	firstClipID := st.Project.Scene.Clips[0].ID
	st.Project.RUnlock()

	rExp := callRPC("comp.expose", map[string]any{
		"clip_id": firstClipID, "prop_key": "color", "label": "Theme Color", "kind": "color",
	})
	if rExp["exposed"] != true {
		t.Fatalf("expected exposed=true, got %+v", rExp)
	}
	rSub := callRPC("clip.subpatch", map[string]any{"clip_id": firstClipID})
	if rSub["ok"] != true {
		t.Fatalf("expected subpatch attached, got %+v", rSub)
	}

	// HTTP POST /data/match1 -> DataCHOP bus
	dataResp, err := http.Post(baseURL+"/data/match1", "application/json", strings.NewReader(`{"score":7,"team":"GEN"}`))
	if err != nil || dataResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /data/match1 failed: err=%v status=%v", err, dataResp)
	}
	dataResp.Body.Close()

	// Package active Comp as .pvv-rig & re-import as black-box RigNode!
	rigPath := filepath.Join(t.TempDir(), "test.pvv-rig")
	callRPC("rig.package", map[string]any{"path": rigPath, "name": "Test Rig"})
	rRig := callRPC("rig.import", map[string]any{"path": rigPath})
	if rRig["kind"] != "RigNode" {
		t.Fatalf("expected imported RigNode, got %+v", rRig)
	}

	// 3. Phase 5: Web Control Surface HTML at /control & Broadcast Cue TAKE / OFF
	ctrlResp, err := http.Get(baseURL + "/control")
	if err != nil || ctrlResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /control failed: err=%v", err)
	}
	htmlBytes, _ := io.ReadAll(ctrlResp.Body)
	ctrlResp.Body.Close()
	if !strings.Contains(string(htmlBytes), "PVVVIUTLS CONTROL") || !strings.Contains(string(htmlBytes), "TAKE") {
		t.Fatalf("unexpected /control HTML content")
	}

	rTake := callRPC("cue.control", map[string]any{"action": "take"})
	if rTake["state"] != "in" {
		t.Fatalf("expected cue state 'in' after take, got %+v", rTake)
	}
	rOff := callRPC("cue.control", map[string]any{"action": "off"})
	if rOff["state"] != "out" {
		t.Fatalf("expected cue state 'out' after off, got %+v", rOff)
	}
}
