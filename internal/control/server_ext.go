package control

import (
	"encoding/json"
	"fmt"
	"net/http"

	"avvvi/internal/export"
)

func (s *Server) cmdCompList() any {
	st := s.state
	st.Project.RLock()
	defer st.Project.RUnlock()
	type item struct {
		ID             string  `json:"id"`
		Name           string  `json:"name"`
		Width          int     `json:"width"`
		Height         int     `json:"height"`
		FPS            float64 `json:"fps"`
		DurationFrames int     `json:"duration_frames"`
		Active         bool    `json:"active"`
		LayerCount     int     `json:"layer_count"`
	}
	out := make([]item, 0, len(st.Project.Comps))
	for _, c := range st.Project.Comps {
		out = append(out, item{
			ID: c.ID, Name: c.Name, Width: c.Width, Height: c.Height,
			FPS: c.FPS, DurationFrames: c.DurationFrames,
			Active: c.ID == st.Project.ActiveCompID, LayerCount: len(c.Layers),
		})
	}
	return out
}

func (s *Server) cmdCompCreate(raw json.RawMessage) (any, error) {
	var p struct {
		Name     string  `json:"name"`
		FolderID string  `json:"folder_id"`
		Width    int     `json:"width"`
		Height   int     `json:"height"`
		FPS      float64 `json:"fps"`
		Duration int     `json:"duration"`
		SwitchTo bool    `json:"switch_to"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	id := s.state.CreateComp(p.Name, p.FolderID, p.Width, p.Height, p.FPS, p.Duration, p.SwitchTo)
	return map[string]any{"comp_id": id}, nil
}

func (s *Server) cmdCompSelect(raw json.RawMessage) (any, error) {
	var p struct {
		CompID string `json:"comp_id"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	if !s.state.SelectComp(p.CompID) {
		return nil, fmt.Errorf("comp not found: %s", p.CompID)
	}
	return map[string]any{"active_comp_id": p.CompID}, nil
}

func (s *Server) cmdCompPrecompose(raw json.RawMessage) (any, error) {
	var p struct {
		Name string `json:"name"`
	}
	_ = json.Unmarshal(raw, &p)
	cid, err := s.state.PreComposeSelected(p.Name)
	if err != nil {
		return nil, err
	}
	return map[string]any{"comp_id": cid}, nil
}

func (s *Server) cmdCompSettings(raw json.RawMessage) (any, error) {
	var p struct {
		CompID         string  `json:"comp_id"`
		Name           string  `json:"name"`
		Width          int     `json:"width"`
		Height         int     `json:"height"`
		FPS            float64 `json:"fps"`
		Duration       int     `json:"duration"`
		MotionBlur     bool    `json:"motion_blur"`
		ShutterAngle   float64 `json:"shutter_angle"`
		SlowShutterFPS float64 `json:"slow_shutter_fps"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	if p.CompID == "" {
		p.CompID = s.state.ActiveCompSig.Peek()
	}
	if !s.state.UpdateCompSettings(p.CompID, p.Name, p.Width, p.Height, p.FPS, p.Duration, p.MotionBlur, p.ShutterAngle, p.SlowShutterFPS) {
		return nil, fmt.Errorf("comp not found: %s", p.CompID)
	}
	return map[string]any{"comp_id": p.CompID, "updated": true}, nil
}

func (s *Server) cmdClipEffectAdd(raw json.RawMessage) (any, error) {
	var p struct {
		ClipID         string `json:"clip_id"`
		Kind           string `json:"kind"`
		Name           string `json:"name"`
		PluginPath     string `json:"plugin_path"`
		PluginEffectID string `json:"plugin_effect_id"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	if p.PluginPath != "" {
		if err := s.state.AddPluginEffectToClip(p.ClipID, p.PluginPath, p.PluginEffectID); err != nil {
			return nil, err
		}
		return map[string]any{"clip_id": p.ClipID, "plugin_path": p.PluginPath, "stacked": true}, nil
	}
	id := s.state.AddBuiltinEffectToClip(p.ClipID, p.Kind, p.Name)
	if id == "" {
		return nil, fmt.Errorf("failed to add effect to clip")
	}
	return map[string]any{"clip_id": p.ClipID, "effect_id": id}, nil
}

func (s *Server) cmdClipEffectParam(raw json.RawMessage) (any, error) {
	var p struct {
		ClipID     string   `json:"clip_id"`
		EffectID   string   `json:"effect_id"`
		Key        string   `json:"key"`
		Value      *float64 `json:"value"`
		Expression *string  `json:"expression"`
		ToggleKey  bool     `json:"toggle_keyframe"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	if p.Value != nil {
		s.state.SetClipEffectParam(p.ClipID, p.EffectID, p.Key, *p.Value, false)
	}
	if p.Expression != nil {
		s.state.SetClipEffectParamExpression(p.ClipID, p.EffectID, p.Key, *p.Expression)
	}
	if p.ToggleKey {
		s.state.ToggleClipEffectParamKeyframe(p.ClipID, p.EffectID, p.Key)
	}
	return map[string]any{"ok": true}, nil
}

func (s *Server) cmdClipMaskAdd(raw json.RawMessage) (any, error) {
	var p struct {
		ClipID string `json:"clip_id"`
		Shape  string `json:"shape"` // "rect" | "ellipse" | "path"
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	id := s.state.AddMaskToClip(p.ClipID, p.Shape)
	if id == "" {
		return nil, fmt.Errorf("failed to add mask")
	}
	return map[string]any{"clip_id": p.ClipID, "mask_id": id}, nil
}

func (s *Server) cmdPreviewNew(raw json.RawMessage) (any, error) {
	var p struct {
		Target string `json:"target"`
	}
	_ = json.Unmarshal(raw, &p)
	if s.state.Manager == nil {
		return map[string]any{"window_id": "headless"}, nil
	}
	id := s.state.Manager.OpenNewPreviewWindow(p.Target)
	return map[string]any{"window_id": string(id), "extra_previews": s.state.Manager.ExtraPreviewCount()}, nil
}

func (s *Server) cmdLayerReorder(raw json.RawMessage) (any, error) {
	var p struct {
		From int `json:"from"`
		To   int `json:"to"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	s.state.MoveLayer(p.From, p.To)
	return map[string]any{"from": p.From, "to": p.To}, nil
}

func (s *Server) cmdLayerSet3D(raw json.RawMessage) (any, error) {
	var p struct {
		ClipID     string `json:"clip_id"`
		Is3D       *bool  `json:"is_3d"`
		MotionBlur *bool  `json:"motion_blur"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	if p.ClipID == "" {
		p.ClipID = s.state.SelectedClipSig.Peek()
	}
	s.state.Project.Lock()
	cl := s.state.Project.ClipByID(p.ClipID)
	if cl == nil {
		s.state.Project.Unlock()
		return nil, fmt.Errorf("clip not found: %s", p.ClipID)
	}
	if p.Is3D != nil {
		cl.Is3D = *p.Is3D
		if cl.Is3D {
			cl.EnsureParam("pos_z", "Position Z", "", 0, 0, -2, 2, 0.02)
			cl.EnsureParam("rot_x", "Rotation X", "°", 0, 0, -360, 360, 1)
			cl.EnsureParam("rot_y", "Rotation Y", "°", 0, 0, -360, 360, 1)
		}
	}
	if p.MotionBlur != nil {
		cl.MotionBlur = *p.MotionBlur
	}
	s.state.Project.Unlock()
	s.state.MarkDirty()
	return map[string]any{"clip_id": p.ClipID, "is_3d": cl.Is3D, "motion_blur": cl.MotionBlur}, nil
}

func (s *Server) cmdLayerAnchorAlign(raw json.RawMessage) (any, error) {
	var p struct {
		AnchorX *float64 `json:"anchor_x"`
		AnchorY *float64 `json:"anchor_y"`
		Align   string   `json:"align"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	if p.AnchorX != nil || p.AnchorY != nil {
		ax, ay := 0.0, 0.0
		if p.AnchorX != nil {
			ax = *p.AnchorX
		}
		if p.AnchorY != nil {
			ay = *p.AnchorY
		}
		s.state.SnapSelectedAnchor(ax, ay)
	}
	if p.Align != "" {
		s.state.AlignSelectedLayers(p.Align)
	}
	return map[string]any{"ok": true}, nil
}

func (s *Server) cmdParamExpression(raw json.RawMessage) (any, error) {
	var p struct {
		ClipID     string `json:"clip_id"`
		NodeID     string `json:"node_id"`
		Key        string `json:"key"`
		Expression string `json:"expression"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	if err := s.state.SetParamExpression(p.ClipID, p.NodeID, p.Key, p.Expression); err != nil {
		return nil, err
	}
	return map[string]any{"key": p.Key, "expression": p.Expression}, nil
}

func (s *Server) cmdPluginLoad(raw json.RawMessage) (any, error) {
	var p struct {
		ClipID   string `json:"clip_id"`
		Path     string `json:"path"`
		EffectID string `json:"effect_id"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	if p.ClipID == "" {
		p.ClipID, _ = s.state.CreateLayerPreset("plugin_aex")
	}
	if err := s.state.LoadPluginIntoClip(p.ClipID, p.Path, p.EffectID); err != nil {
		return nil, err
	}
	return map[string]any{"clip_id": p.ClipID, "path": p.Path}, nil
}

func (s *Server) cmdCameraOptics(raw json.RawMessage) (any, error) {
	var p struct {
		MotionBlur     *bool    `json:"motion_blur"`
		ShutterAngle   *float64 `json:"shutter_angle"`
		ShutterSamples *int     `json:"shutter_samples"`
		SlowShutterFPS *float64 `json:"slow_shutter_fps"`
		StackTopFirst  *bool    `json:"stack_top_first"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	mb := s.state.Project.MotionBlurEnabled
	sh := s.state.Project.ShutterAngle
	sm := s.state.Project.ShutterSamples
	sl := s.state.Project.SlowShutterFPS
	if p.MotionBlur != nil {
		mb = *p.MotionBlur
	}
	if p.ShutterAngle != nil {
		sh = *p.ShutterAngle
	}
	if p.ShutterSamples != nil {
		sm = *p.ShutterSamples
	}
	if p.SlowShutterFPS != nil {
		sl = *p.SlowShutterFPS
	}
	s.state.SetCameraOptics(mb, sh, sm, sl)
	if p.StackTopFirst != nil {
		s.state.SetStackTopFirst(*p.StackTopFirst)
	}
	return map[string]any{
		"motion_blur":     mb,
		"shutter_angle":   sh,
		"shutter_samples": sm,
		"slow_shutter_fps": sl,
		"stack_top_first": s.state.Project.StackTopFirst,
	}, nil
}

func (s *Server) cmdProjectCollect(raw json.RawMessage) (any, error) {
	var p struct {
		DestDir string `json:"dest_dir"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	return s.state.CollectFilesTo(p.DestDir)
}

func (s *Server) cmdWorkspacePreset(raw json.RawMessage) (any, error) {
	var p struct {
		Action string `json:"action"` // "list" | "apply" | "save"
		Name   string `json:"name"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	switch p.Action {
	case "apply":
		if !s.state.ApplyWorkspacePreset(p.Name) {
			return nil, fmt.Errorf("preset not found: %s", p.Name)
		}
		return map[string]any{"applied": p.Name}, nil
	case "save":
		s.state.SaveCurrentWorkspacePreset(p.Name)
		return map[string]any{"saved": p.Name}, nil
	default:
		return s.state.LayoutPresets, nil
	}
}

func (s *Server) cmdExportAdvanced(raw json.RawMessage) (any, error) {
	var p struct {
		OutputPath  string  `json:"output_path"`
		Codec       string  `json:"codec"`
		Width       int     `json:"width"`
		Height      int     `json:"height"`
		FPS         float64 `json:"fps"`
		StartFrame  int     `json:"start_frame"`
		EndFrame    int     `json:"end_frame"`
		CRF         int     `json:"crf"`
		BitrateKbps int     `json:"bitrate_kbps"`
		MotionBlur  bool    `json:"motion_blur"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	err := s.state.StartExportWithOptions(export.Options{
		OutputPath:  p.OutputPath,
		Codec:       p.Codec,
		Width:       p.Width,
		Height:      p.Height,
		FPS:         p.FPS,
		StartFrame:  p.StartFrame,
		EndFrame:    p.EndFrame,
		CRF:         p.CRF,
		BitrateKbps: p.BitrateKbps,
		MotionBlur:  p.MotionBlur,
		ChannelCap:  4,
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"started": true, "output_path": p.OutputPath}, nil
}

// handleMCPHTTP exposes a live JSON-RPC 2.0 MCP endpoint directly at http://127.0.0.1:47821/mcp
// the instant PVVVIUTLS starts (zero separate daemon required!).
func (s *Server) handleMCPHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "POST required"})
		return
	}
	var req struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      any             `json:"id,omitempty"`
		Method  string          `json:"method"`
		Params  json.RawMessage `json:"params,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"jsonrpc": "2.0", "error": map[string]any{"code": -32700, "message": err.Error()}})
		return
	}
	switch req.Method {
	case "initialize":
		writeJSON(w, http.StatusOK, map[string]any{
			"jsonrpc": "2.0", "id": req.ID,
			"result": map[string]any{
				"protocolVersion": "2024-11-05",
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": "pvvviutls-embedded-mcp", "version": "2.0.0"},
			},
		})
	case "tools/call":
		var call struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &call); err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"jsonrpc": "2.0", "id": req.ID, "error": map[string]any{"code": -32602, "message": err.Error()}})
			return
		}
		rpcName := call.Name
		if len(rpcName) > 6 && rpcName[:6] == "avvvi_" {
			// Accept direct RPC names or avvvi_* tool names
			rpcName = rpcName[6:]
		}
		res, err := s.Dispatch(rpcName, call.Arguments)
		if err != nil {
			res, err = s.Dispatch(call.Name, call.Arguments)
		}
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{"isError": true, "content": []map[string]any{{"type": "text", "text": err.Error()}}}})
			return
		}
		b, _ := json.MarshalIndent(res, "", "  ")
		writeJSON(w, http.StatusOK, map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{"content": []map[string]any{{"type": "text", "text": string(b)}}}})
	default:
		res, err := s.Dispatch(req.Method, req.Params)
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"jsonrpc": "2.0", "id": req.ID, "error": map[string]any{"code": -32601, "message": err.Error()}})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": res})
	}
}
