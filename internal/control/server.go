package control

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"avvvi/internal/engine"
	"avvvi/internal/i18n"
	"avvvi/internal/ipc"
	"avvvi/internal/live"
	"avvvi/internal/ui/windows"
)

// DefaultAddr is the default localhost RPC control endpoint for avvvi-cli and avvvi-mcp.
const DefaultAddr = "127.0.0.1:47821"

// RPCRequest is the JSON request envelope accepted by POST /rpc.
type RPCRequest struct {
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

// RPCResponse is the JSON response envelope returned by POST /rpc.
type RPCResponse struct {
	OK     bool   `json:"ok"`
	Result any    `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`
}

// Server exposes a local localhost-only JSON RPC control plane so avvvi-cli and
// avvvi-mcp can inspect and mutate a live AVVVI session safely on the UI thread.
type Server struct {
	state *windows.StudioState
	addr  string
	srv   *http.Server
	ln    net.Listener
}

// NewServer constructs a Control Server bound to addr (or AVVVI_ADDR / DefaultAddr).
func NewServer(state *windows.StudioState, addr string) *Server {
	if addr == "" {
		addr = os.Getenv("AVVVI_ADDR")
	}
	if addr == "" {
		addr = DefaultAddr
	}
	state.ControlAddr = addr
	return &Server{state: state, addr: addr}
}

// Addr returns the actual bound TCP address (useful when binding ":0" in tests).
func (s *Server) Addr() string {
	if s.ln != nil {
		return s.ln.Addr().String()
	}
	return s.addr
}

// Start begins listening on localhost in a background goroutine.
func (s *Server) Start() error {
	ln, err := net.Listen("tcp", s.addr)
	if err != nil {
		return err
	}
	s.ln = ln
	s.state.ControlAddr = ln.Addr().String()

	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, RPCResponse{OK: true, Result: map[string]any{"status": "ok", "addr": s.Addr(), "mcp": "http://" + s.Addr() + "/mcp"}})
	})
	mux.HandleFunc("/rpc", s.handleRPC)
	mux.HandleFunc("/mcp", s.handleMCPHTTP)
	mux.HandleFunc("/data/", s.handleDataIngest)
	mux.HandleFunc("/control", s.handleWebControlSurface)

	s.srv = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		_ = s.srv.Serve(ln)
	}()
	return nil
}

// Close shuts down the HTTP control server cleanly.
func (s *Server) Close() {
	if s.srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = s.srv.Shutdown(ctx)
	}
}

func (s *Server) handleRPC(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, RPCResponse{OK: false, Error: "POST required"})
		return
	}
	var req RPCRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, RPCResponse{OK: false, Error: "invalid json: " + err.Error()})
		return
	}
	res, err := s.Dispatch(req.Method, req.Params)
	if err != nil {
		writeJSON(w, http.StatusOK, RPCResponse{OK: false, Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, RPCResponse{OK: true, Result: res})
}

// Dispatch executes any AVVVI RPC method on the UI main thread and returns the result.
func (s *Server) Dispatch(method string, raw json.RawMessage) (any, error) {
	var (
		out any
		err error
	)
	run := func(fn func() (any, error)) {
		if s.state.Manager != nil {
			s.state.Manager.RunOnMain(func() {
				out, err = fn()
			})
		} else {
			out, err = fn()
		}
	}

	switch strings.TrimSpace(method) {
	case "ping", "status":
		run(func() (any, error) { return s.cmdStatus(), nil })
	case "project.set":
		run(func() (any, error) { return s.cmdProjectSet(raw) })
	case "project.save":
		run(func() (any, error) { return s.cmdProjectSave(raw) })
	case "project.open":
		run(func() (any, error) { return s.cmdProjectOpen(raw) })
	case "workspace.mode":
		run(func() (any, error) { return s.cmdWorkspaceMode(raw) })
	case "workspace.profile":
		run(func() (any, error) { return s.cmdWorkspaceProfile(raw) })
	case "live.clock":
		run(func() (any, error) { return s.cmdLiveClock(raw) })
	case "preview.proxy":
		run(func() (any, error) { return s.cmdPreviewProxy(raw) })
	case "cache.purge":
		run(func() (any, error) { s.state.PurgeRAMCache(); return map[string]any{"purged": true}, nil })
	case "plugins.list":
		run(func() (any, error) { return s.state.Plugins.Items, nil })
	case "plugins.rescan":
		run(func() (any, error) { n := s.state.RescanPlugins(); return map[string]any{"count": n, "items": s.state.Plugins.Items}, nil })
	case "transport":
		run(func() (any, error) { return s.cmdTransport(raw) })
	case "timeline.list":
		run(func() (any, error) { return s.cmdTimelineList(), nil })
	case "clip.add":
		run(func() (any, error) { return s.cmdClipAdd(raw) })
	case "clip.update":
		run(func() (any, error) { return s.cmdClipUpdate(raw) })
	case "clip.delete":
		run(func() (any, error) { return s.cmdClipDelete(raw) })
	case "clip.select":
		run(func() (any, error) { return s.cmdClipSelect(raw) })
	case "param.set":
		run(func() (any, error) { return s.cmdParamSet(raw) })
	case "keyframe.set":
		run(func() (any, error) { return s.cmdKeyframeSet(raw) })
	case "keyframe.toggle":
		run(func() (any, error) { return s.cmdKeyframeToggle(raw) })
	case "curve.set":
		run(func() (any, error) { return s.cmdCurveSet(raw) })
	case "timeline.filter":
		run(func() (any, error) { return s.cmdTimelineFilter(raw) })
	case "timeline.batch":
		run(func() (any, error) { return s.cmdTimelineBatch(raw) })
	case "graph.get":
		run(func() (any, error) { return s.cmdGraphGet(), nil })
	case "node.add_signal":
		run(func() (any, error) { return s.cmdNodeAddSignal(raw) })
	case "node.param_set":
		run(func() (any, error) { return s.cmdNodeParamSet(raw) })
	case "node.bypass":
		run(func() (any, error) { return s.cmdNodeBypass(raw) })
	case "node.delete":
		run(func() (any, error) { return s.cmdNodeDelete(raw) })
	case "node.move":
		run(func() (any, error) { return s.cmdNodeMove(raw) })
	case "node.connect":
		run(func() (any, error) { return s.cmdNodeConnect(raw) })
	case "node.disconnect":
		run(func() (any, error) { return s.cmdNodeDisconnect(raw) })
	case "import.aep":
		run(func() (any, error) { return s.cmdImportAEP(raw) })
	case "import.exo":
		run(func() (any, error) { return s.cmdImportEXO(raw) })
	case "import.psd":
		run(func() (any, error) { return s.cmdImportPSD(raw) })
	case "import.svg":
		run(func() (any, error) { return s.cmdImportSVG(raw) })
	case "script.load":
		run(func() (any, error) { return s.cmdScriptLoad(raw) })
	case "worker.control":
		run(func() (any, error) { return s.cmdWorkerControl(raw) })
	case "window.control":
		run(func() (any, error) { return s.cmdWindowControl(raw) })
	case "projection.list":
		run(func() (any, error) { return live.EnumDisplayMonitors(), nil })
	case "projection.open":
		run(func() (any, error) { return s.cmdProjectionOpen(raw) })
	case "projection.mapping.get":
		run(func() (any, error) { return s.cmdProjectionMappingGet(), nil })
	case "projection.mapping.set":
		run(func() (any, error) { return s.cmdProjectionMappingSet(raw) })
	case "settings.set":
		run(func() (any, error) { return s.cmdSettingsSet(raw) })
	case "render.frame":
		run(func() (any, error) { return s.cmdRenderFrame(raw) })
	case "export.mp4":
		run(func() (any, error) { return s.cmdExportMP4(raw) })
	case "export.advanced":
		run(func() (any, error) { return s.cmdExportAdvanced(raw) })
	case "comp.list":
		run(func() (any, error) { return s.cmdCompList(), nil })
	case "comp.create":
		run(func() (any, error) { return s.cmdCompCreate(raw) })
	case "comp.select":
		run(func() (any, error) { return s.cmdCompSelect(raw) })
	case "comp.precompose":
		run(func() (any, error) { return s.cmdCompPrecompose(raw) })
	case "comp.settings":
		run(func() (any, error) { return s.cmdCompSettings(raw) })
	case "comp.expose":
		run(func() (any, error) { return s.cmdCompExpose(raw) })
	case "clip.subpatch":
		run(func() (any, error) { return s.cmdClipSubPatch(raw) })
	case "live.graph":
		run(func() (any, error) { return s.cmdLiveGraph(raw) })
	case "rig.package":
		run(func() (any, error) { return s.cmdRigPackage(raw) })
	case "rig.import":
		run(func() (any, error) { return s.cmdRigImport(raw) })
	case "web.import":
		run(func() (any, error) { return s.cmdWebImport(raw) })
	case "web.trigger":
		run(func() (any, error) { return s.cmdWebTrigger(raw) })
	case "cue.control":
		run(func() (any, error) { return s.cmdCueControl(raw) })
	case "obs.control":
		run(func() (any, error) { return s.cmdOBSControl(raw) })
	case "exposed.list":
		run(func() (any, error) { return s.cmdExposedList(), nil })
	case "exposed.set":
		run(func() (any, error) { return s.cmdExposedSet(raw) })
	case "clip.effect_add":
		run(func() (any, error) { return s.cmdClipEffectAdd(raw) })
	case "clip.effect_param":
		run(func() (any, error) { return s.cmdClipEffectParam(raw) })
	case "clip.mask_add":
		run(func() (any, error) { return s.cmdClipMaskAdd(raw) })
	case "preview.new":
		run(func() (any, error) { return s.cmdPreviewNew(raw) })
	case "layer.reorder":
		run(func() (any, error) { return s.cmdLayerReorder(raw) })
	case "layer.set_3d":
		run(func() (any, error) { return s.cmdLayerSet3D(raw) })
	case "layer.anchor_align":
		run(func() (any, error) { return s.cmdLayerAnchorAlign(raw) })
	case "param.expression":
		run(func() (any, error) { return s.cmdParamExpression(raw) })
	case "plugin.load":
		run(func() (any, error) { return s.cmdPluginLoad(raw) })
	case "plugins.scan_ofx":
		run(func() (any, error) {
			s.state.ScanGlobalOFXAsync()
			return map[string]any{"scanning": true, "current_count": len(s.state.Plugins.Items)}, nil
		})
	case "camera.optics":
		run(func() (any, error) { return s.cmdCameraOptics(raw) })
	case "project.collect":
		run(func() (any, error) { return s.cmdProjectCollect(raw) })
	case "workspace.preset":
		run(func() (any, error) { return s.cmdWorkspacePreset(raw) })
	default:
		return nil, fmt.Errorf("unknown method %q", method)
	}
	return out, err
}

func (s *Server) cmdStatus() map[string]any {
	st := s.state
	f := st.FrameSig.Peek()
	themeName := "dark"
	if !st.DarkThemeSig.Peek() {
		themeName = "light"
	}
	return map[string]any{
		"project": map[string]any{
			"name":            st.Project.Name,
			"width":           st.Project.Width,
			"height":          st.Project.Height,
			"fps":             st.Project.FPS,
			"duration_frames": st.Project.DurationFrames,
		},
		"transport": map[string]any{
			"playing":    st.PlayingSig.Peek(),
			"frame":      f,
			"timecode":   windows.FormatTimecode(f, st.Project.FPS),
			"work_start": st.WorkStartSig.Peek(),
			"work_end":   st.WorkEndSig.Peek(),
		},
		"selection": map[string]any{
			"clip_id":      st.SelectedClipSig.Peek(),
			"node_id":      st.SelectedNodeSig.Peek(),
			"pinned_clips": st.PinnedClipIDs,
		},
		"settings": map[string]any{
			"lang":     string(st.LangSig.Peek()),
			"theme":    themeName,
			"backdrop": string(st.BackdropSig.Peek()),
		},
		"windows": map[string]bool{
			"preview":   st.PreviewVisSig.Peek(),
			"patch":     st.PatchVisSig.Peek(),
			"inspector": st.InspectorVisSig.Peek(),
			"settings":  st.SettingsVisSig.Peek(),
		},
		"export":   st.Exporter.Progress(),
		"endpoint": "http://" + st.ControlAddr + "/rpc",
	}
}

func (s *Server) cmdProjectSet(raw json.RawMessage) (any, error) {
	var p struct {
		Name     string  `json:"name"`
		Width    int     `json:"width"`
		Height   int     `json:"height"`
		FPS      float64 `json:"fps"`
		Duration int     `json:"duration"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	w := s.state.Project.Width
	h := s.state.Project.Height
	fps := s.state.Project.FPS
	dur := s.state.Project.DurationFrames
	if p.Width > 0 {
		w = p.Width
	}
	if p.Height > 0 {
		h = p.Height
	}
	if p.FPS > 0 {
		fps = p.FPS
	}
	if p.Duration > 0 {
		dur = p.Duration
	}
	if p.Name != "" {
		s.state.Project.Lock()
		s.state.Project.Name = p.Name
		s.state.Project.Unlock()
	}
	s.state.SetComposition(w, h, fps, dur)
	return s.cmdStatus()["project"], nil
}

func (s *Server) cmdProjectSave(raw json.RawMessage) (any, error) {
	var p struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	if p.Path == "" {
		p.Path = s.state.ProjectPathSig.Peek()
	}
	if p.Path == "" {
		p.Path = "project.pvv"
	}
	if err := s.state.SaveProjectTo(p.Path); err != nil {
		return nil, err
	}
	return map[string]any{"saved": true, "path": s.state.ProjectPathSig.Peek()}, nil
}

func (s *Server) cmdProjectOpen(raw json.RawMessage) (any, error) {
	var p struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	if err := s.state.OpenProjectFile(p.Path); err != nil {
		return nil, err
	}
	if s.state.Manager != nil {
		s.state.Manager.EnterEditor()
	}
	return map[string]any{"opened": true, "path": s.state.ProjectPathSig.Peek(), "project": s.cmdStatus()["project"]}, nil
}

func (s *Server) cmdWorkspaceMode(raw json.RawMessage) (any, error) {
	var p struct {
		Mode string `json:"mode"` // multi | docked
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	if s.state.Manager != nil {
		s.state.Manager.EnterEditor()
		s.state.Manager.SetWorkspaceMode(p.Mode)
	} else {
		s.state.WorkspaceModeSig.Set(p.Mode)
	}
	return map[string]any{"workspace": s.state.WorkspaceModeSig.Peek()}, nil
}

func (s *Server) cmdPreviewProxy(raw json.RawMessage) (any, error) {
	var p struct {
		Scale string `json:"scale"` // full | half | quarter
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	switch strings.ToLower(p.Scale) {
	case "half", "1/2", "2":
		s.state.SetProxyScale(engine.ProxyHalf)
	case "quarter", "1/4", "4":
		s.state.SetProxyScale(engine.ProxyQuarter)
	default:
		s.state.SetProxyScale(engine.ProxyFull)
	}
	return map[string]any{"proxy": s.state.ProxyScaleSig.Peek().Label()}, nil
}

func (s *Server) cmdTransport(raw json.RawMessage) (any, error) {
	var p struct {
		Action string `json:"action"` // play, pause, toggle, seek, step
		Frame  int    `json:"frame"`
		Delta  int    `json:"delta"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	switch p.Action {
	case "play":
		s.state.PlayingSig.Set(true)
	case "pause":
		s.state.PlayingSig.Set(false)
	case "toggle":
		s.state.TogglePlay()
	case "seek":
		s.state.SeekFrame(p.Frame)
	case "step":
		if p.Delta == 0 {
			p.Delta = 1
		}
		s.state.StepFrame(p.Delta)
	default:
		return nil, fmt.Errorf("unsupported transport action %q (use play|pause|toggle|seek|step)", p.Action)
	}
	return s.cmdStatus()["transport"], nil
}

func (s *Server) cmdTimelineList() map[string]any {
	s.state.Project.RLock()
	defer s.state.Project.RUnlock()
	return map[string]any{
		"layers": s.state.Project.Scene.Layers,
		"clips":  s.state.Project.Scene.Clips,
	}
}

func (s *Server) cmdClipAdd(raw json.RawMessage) (any, error) {
	var p struct {
		Title  string `json:"title"`
		Kind   string `json:"kind"`   // solid, shape, media, shader, plugin
		Helper string `json:"helper"` // aex-helper, ofx-helper
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	if p.Title == "" {
		p.Title = "New Layer"
	}
	ck := engine.ClipKindShape
	nk := engine.NodeShapeGen
	hk := ipc.HelperKind("")
	switch p.Kind {
	case "solid":
		ck, nk = engine.ClipKindSolid, engine.NodeSolidColor
	case "media":
		ck, nk = engine.ClipKindMedia, engine.NodeMediaInput
	case "shader":
		ck, nk = engine.ClipKindShader, engine.NodeBasicShader
	case "group":
		ck, nk = engine.ClipKindGroup, engine.NodeGroupControl
	case "filter":
		ck, nk = engine.ClipKindFilter, engine.NodeAviUtlFilter
	case "camera":
		ck, nk = engine.ClipKindCamera, engine.NodeCamera25D
	case "text":
		ck, nk = engine.ClipKindText, engine.NodeTextLayer
	case "script":
		ck, nk = engine.ClipKindScript, engine.NodeLuaScript
	case "plugin":
		ck, nk = engine.ClipKindPlugin, engine.NodePluginWorker
		if p.Helper == "ofx-helper" {
			hk = ipc.HelperOFX
		} else {
			hk = ipc.HelperAEX
		}
	}
	cid, nid := s.state.AddQuickNode(p.Title, nk, ck, hk)
	return map[string]any{"clip_id": cid, "node_id": nid, "title": p.Title}, nil
}

func (s *Server) cmdClipUpdate(raw json.RawMessage) (any, error) {
	var p struct {
		ClipID     string  `json:"clip_id"`
		Name       *string `json:"name"`
		StartFrame *int    `json:"start_frame"`
		Duration   *int    `json:"duration"`
		Blend      *string `json:"blend"`
		Enabled    *bool   `json:"enabled"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	s.state.Project.Lock()
	cl := s.state.Project.ClipByID(p.ClipID)
	if cl == nil {
		s.state.Project.Unlock()
		return nil, fmt.Errorf("clip not found: %s", p.ClipID)
	}
	if p.Name != nil {
		cl.Name = *p.Name
	}
	if p.StartFrame != nil && *p.StartFrame >= 0 {
		cl.StartFrame = *p.StartFrame
	}
	if p.Duration != nil && *p.Duration >= 1 {
		cl.Duration = *p.Duration
	}
	if p.Blend != nil {
		cl.Blend = engine.BlendMode(strings.ToLower(*p.Blend))
	}
	if p.Enabled != nil {
		cl.Enabled = *p.Enabled
	}
	snap := *cl
	s.state.Project.Unlock()
	s.state.MarkDirty()
	return snap, nil
}

func (s *Server) cmdClipDelete(raw json.RawMessage) (any, error) {
	var p struct {
		ClipID string `json:"clip_id"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	s.state.Project.Lock()
	clips := s.state.Project.Scene.Clips
	found := false
	kept := clips[:0]
	for _, c := range clips {
		if c.ID == p.ClipID {
			found = true
			continue
		}
		kept = append(kept, c)
	}
	s.state.Project.Scene.Clips = kept
	s.state.Project.Unlock()
	if !found {
		return nil, fmt.Errorf("clip not found: %s", p.ClipID)
	}
	s.state.GraphRevSig.Update(func(v int) int { return v + 1 })
	s.state.MarkDirty()
	return map[string]any{"deleted": p.ClipID}, nil
}

func (s *Server) cmdClipSelect(raw json.RawMessage) (any, error) {
	var p struct {
		ClipID string `json:"clip_id"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	s.state.SelectClip(p.ClipID)
	return map[string]any{"selected_clip": s.state.SelectedClipSig.Peek(), "selected_node": s.state.SelectedNodeSig.Peek()}, nil
}

func (s *Server) cmdParamSet(raw json.RawMessage) (any, error) {
	var p struct {
		ClipID string  `json:"clip_id"`
		Key    string  `json:"key"`
		Value  float64 `json:"value"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	s.state.Project.Lock()
	cl := s.state.Project.ClipByID(p.ClipID)
	if cl == nil {
		s.state.Project.Unlock()
		return nil, fmt.Errorf("clip not found: %s", p.ClipID)
	}
	prm := cl.Param(p.Key)
	if prm == nil {
		s.state.Project.Unlock()
		return nil, fmt.Errorf("param not found: %s.%s", p.ClipID, p.Key)
	}
	prm.Value = p.Value
	s.state.Project.Unlock()
	s.state.MarkDirty()
	return map[string]any{"clip_id": p.ClipID, "key": p.Key, "value": p.Value}, nil
}

func (s *Server) cmdKeyframeSet(raw json.RawMessage) (any, error) {
	var p struct {
		ClipID string  `json:"clip_id"`
		Key    string  `json:"key"`
		Frame  int     `json:"frame"`
		Value  float64 `json:"value"`
		Easing string  `json:"easing"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	if err := s.state.SetKeyframe(p.ClipID, p.Key, p.Frame, p.Value, engine.EasingType(p.Easing)); err != nil {
		return nil, err
	}
	return map[string]any{"clip_id": p.ClipID, "key": p.Key, "frame": p.Frame, "value": p.Value}, nil
}

func (s *Server) cmdKeyframeToggle(raw json.RawMessage) (any, error) {
	var p struct {
		ClipID string `json:"clip_id"`
		Key    string `json:"key"`
		Frame  int    `json:"frame"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	s.state.ToggleKeyframe(p.ClipID, p.Key, p.Frame)
	return map[string]any{"toggled": true, "clip_id": p.ClipID, "key": p.Key, "frame": p.Frame}, nil
}

func (s *Server) cmdCurveSet(raw json.RawMessage) (any, error) {
	var p struct {
		ClipID string   `json:"clip_id"`
		Key    string   `json:"key"`
		Frame  int      `json:"frame"`
		Value  *float64 `json:"value"`
		Easing string   `json:"easing"`
		X1     *float64 `json:"x1"`
		Y1     *float64 `json:"y1"`
		X2     *float64 `json:"x2"`
		Y2     *float64 `json:"y2"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	s.state.Project.Lock()
	cl := s.state.Project.ClipByID(p.ClipID)
	if cl == nil {
		s.state.Project.Unlock()
		return nil, fmt.Errorf("clip not found: %s", p.ClipID)
	}
	prm := cl.Param(p.Key)
	if prm == nil {
		s.state.Project.Unlock()
		return nil, fmt.Errorf("param not found: %s.%s", p.ClipID, p.Key)
	}
	found := false
	for i := range prm.Keyframes {
		if prm.Keyframes[i].Frame == p.Frame {
			if p.Value != nil {
				prm.Keyframes[i].Value = *p.Value
			}
			if p.Easing != "" {
				prm.Keyframes[i].Easing = engine.EasingType(p.Easing)
			}
			if p.X1 != nil && p.Y1 != nil && p.X2 != nil && p.Y2 != nil {
				prm.Keyframes[i].Easing = engine.EasingBezier
				prm.Keyframes[i].Bezier = engine.CubicBezier{X1: *p.X1, Y1: *p.Y1, X2: *p.X2, Y2: *p.Y2}
			}
			found = true
			break
		}
	}
	if !found {
		val := prm.Value
		if p.Value != nil {
			val = *p.Value
		}
		kf := engine.Keyframe{Frame: p.Frame, Value: val, Easing: engine.EasingType(p.Easing)}
		if kf.Easing == "" {
			kf.Easing = engine.EasingEaseInOut
		}
		if p.X1 != nil && p.Y1 != nil && p.X2 != nil && p.Y2 != nil {
			kf.Easing = engine.EasingBezier
			kf.Bezier = engine.CubicBezier{X1: *p.X1, Y1: *p.Y1, X2: *p.X2, Y2: *p.Y2}
		}
		prm.Keyframes = append(prm.Keyframes, kf)
	}
	s.state.Project.Unlock()
	s.state.MarkDirty()
	return map[string]any{"clip_id": p.ClipID, "key": p.Key, "frame": p.Frame, "updated": true}, nil
}

func (s *Server) cmdTimelineFilter(raw json.RawMessage) (any, error) {
	var p struct {
		Query *string `json:"query"`
		Mode  *string `json:"mode"` // all, animated, fx
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	if p.Query != nil {
		s.state.TimelineFilterSig.Set(*p.Query)
	}
	if p.Mode != nil {
		s.state.TimelineFilterModeSig.Set(strings.ToLower(*p.Mode))
	}
	return map[string]any{
		"query": s.state.TimelineFilterSig.Peek(),
		"mode":  s.state.TimelineFilterModeSig.Peek(),
	}, nil
}

func (s *Server) cmdTimelineBatch(raw json.RawMessage) (any, error) {
	var p struct {
		Action string  `json:"action"` // opacity_delta, scale_delta, shift_frames, blend, mute
		Delta  float64 `json:"delta"`
		Blend  string  `json:"blend"`
		Query  *string `json:"query"`
		Mode   *string `json:"mode"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	if p.Query != nil {
		s.state.TimelineFilterSig.Set(*p.Query)
	}
	if p.Mode != nil {
		s.state.TimelineFilterModeSig.Set(strings.ToLower(*p.Mode))
	}
	count := s.state.BatchModifyFiltered(p.Action, p.Delta, engine.BlendMode(strings.ToLower(p.Blend)))
	return map[string]any{"action": p.Action, "affected": count}, nil
}

func (s *Server) cmdNodeAddSignal(raw json.RawMessage) (any, error) {
	var p struct {
		Kind string `json:"kind"` // lfo, beat_clock, noise_1d, math_op
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	nk := engine.NodeLFO
	switch strings.ToLower(p.Kind) {
	case "beat_clock", "beat":
		nk = engine.NodeBeatClock
	case "noise_1d", "noise":
		nk = engine.NodeNoise1D
	case "math_op", "math":
		nk = engine.NodeMathOp
	}
	nid := s.state.AddSignalOperator(nk)
	return map[string]any{"node_id": nid, "kind": string(nk)}, nil
}

func (s *Server) cmdNodeParamSet(raw json.RawMessage) (any, error) {
	var p struct {
		NodeID string  `json:"node_id"`
		Key    string  `json:"key"`
		Value  float64 `json:"value"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	s.state.Project.Lock()
	nd := s.state.Project.Scene.Graph.NodeByID(p.NodeID)
	if nd == nil {
		s.state.Project.Unlock()
		return nil, fmt.Errorf("node not found: %s", p.NodeID)
	}
	prm := nd.Param(p.Key)
	if prm == nil {
		s.state.Project.Unlock()
		return nil, fmt.Errorf("node param not found: %s.%s", p.NodeID, p.Key)
	}
	prm.Value = p.Value
	s.state.Project.Unlock()
	s.state.GraphRevSig.Update(func(v int) int { return v + 1 })
	s.state.MarkDirty()
	return map[string]any{"node_id": p.NodeID, "key": p.Key, "value": p.Value}, nil
}

func (s *Server) cmdNodeBypass(raw json.RawMessage) (any, error) {
	var p struct {
		NodeID string `json:"node_id"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	s.state.ToggleNodeBypass(p.NodeID)
	return map[string]any{"node_id": p.NodeID, "toggled": true}, nil
}

func (s *Server) cmdNodeDelete(raw json.RawMessage) (any, error) {
	var p struct {
		NodeID string `json:"node_id"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	s.state.DeleteNode(p.NodeID)
	return map[string]any{"deleted": p.NodeID}, nil
}

func (s *Server) cmdImportAEP(raw json.RawMessage) (any, error) {
	var p struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	if p.Path == "" {
		return nil, fmt.Errorf("path is required")
	}
	return s.state.ImportAEPFile(p.Path)
}

func (s *Server) cmdImportEXO(raw json.RawMessage) (any, error) {
	var p struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	if p.Path == "" {
		return nil, fmt.Errorf("path is required")
	}
	return s.state.ImportEXOFile(p.Path)
}

func (s *Server) cmdScriptLoad(raw json.RawMessage) (any, error) {
	var p struct {
		Name   string `json:"name"`
		Source string `json:"source"`
		Path   string `json:"path"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	src := p.Source
	name := p.Name
	if p.Path != "" {
		b, err := os.ReadFile(p.Path)
		if err != nil {
			return nil, err
		}
		src = string(b)
		if name == "" {
			name = p.Path
		}
	}
	if name == "" {
		name = "Script.anm2"
	}
	cid, nid := s.state.LoadLuaScript(name, src)
	return map[string]any{"clip_id": cid, "node_id": nid, "name": name}, nil
}

func (s *Server) cmdGraphGet() map[string]any {
	s.state.Project.RLock()
	defer s.state.Project.RUnlock()
	return map[string]any{
		"nodes": s.state.Project.Scene.Graph.Nodes,
		"edges": s.state.Project.Scene.Graph.Edges,
	}
}

func (s *Server) cmdNodeMove(raw json.RawMessage) (any, error) {
	var p struct {
		NodeID string  `json:"node_id"`
		X      float64 `json:"x"`
		Y      float64 `json:"y"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	s.state.Project.Lock()
	nd := s.state.Project.Scene.Graph.NodeByID(p.NodeID)
	if nd == nil {
		s.state.Project.Unlock()
		return nil, fmt.Errorf("node not found: %s", p.NodeID)
	}
	nd.X = p.X
	nd.Y = p.Y
	s.state.Project.Unlock()
	s.state.GraphRevSig.Update(func(v int) int { return v + 1 })
	return map[string]any{"node_id": p.NodeID, "x": p.X, "y": p.Y}, nil
}

func (s *Server) cmdNodeConnect(raw json.RawMessage) (any, error) {
	var p struct {
		FromNode string `json:"from_node"`
		FromPort string `json:"from_port"`
		ToNode   string `json:"to_node"`
		ToPort   string `json:"to_port"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	if p.FromPort == "" {
		p.FromPort = "out"
	}
	if p.ToPort == "" {
		p.ToPort = "in"
	}
	if err := s.state.ConnectNodes(p.FromNode, p.FromPort, p.ToNode, p.ToPort); err != nil {
		return nil, err
	}
	return map[string]any{"connected": true, "from": p.FromNode, "to": p.ToNode}, nil
}

func (s *Server) cmdNodeDisconnect(raw json.RawMessage) (any, error) {
	var p struct {
		NodeID string `json:"node_id"`
		PortID string `json:"port_id"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	n := s.state.DisconnectNodeInput(p.NodeID, p.PortID)
	return map[string]any{"removed": n}, nil
}

func (s *Server) cmdWorkerControl(raw json.RawMessage) (any, error) {
	var p struct {
		NodeID string `json:"node_id"`
		Action string `json:"action"` // status, reload, simulate_crash
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	if p.NodeID == "" {
		p.NodeID = "node-aexlo"
	}
	switch p.Action {
	case "", "status":
		if w := s.state.Supervisor.Worker(p.NodeID); w != nil {
			ws, errStr, restarts := w.State()
			return map[string]any{"node_id": p.NodeID, "state": ws.String(), "error": errStr, "restarts": restarts, "binary": w.BinaryPath}, nil
		}
		return map[string]any{"node_id": p.NodeID, "state": "NONE"}, nil
	case "reload":
		s.state.ReloadPluginWorker(p.NodeID)
		return map[string]any{"node_id": p.NodeID, "reloaded": true}, nil
	case "simulate_crash":
		s.state.SimulatePluginCrash(p.NodeID)
		return map[string]any{"node_id": p.NodeID, "crashed": true}, nil
	default:
		return nil, fmt.Errorf("unknown worker action %q", p.Action)
	}
}

func (s *Server) cmdWindowControl(raw json.RawMessage) (any, error) {
	var p struct {
		Window      string `json:"window"` // preview, timeline, patch, inspector, settings
		Visible     *bool  `json:"visible"`
		AlwaysOnTop *bool  `json:"always_on_top"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	wid := windows.WindowID(strings.ToLower(p.Window))
	if s.state.Manager != nil {
		if p.Visible != nil {
			s.state.Manager.SetVisible(wid, *p.Visible)
		}
		if p.AlwaysOnTop != nil {
			if w := s.state.Manager.Window(wid); w != nil {
				w.SetAlwaysOnTop(*p.AlwaysOnTop)
			}
		}
	}
	return s.cmdStatus()["windows"], nil
}

func (s *Server) cmdSettingsSet(raw json.RawMessage) (any, error) {
	var p struct {
		Lang     string `json:"lang"`     // zh-TW, en, ja
		Theme    string `json:"theme"`    // dark, light
		Backdrop string `json:"backdrop"` // mica, mica_alt, acrylic, none
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	if p.Lang != "" {
		s.state.SetLang(i18n.Lang(p.Lang))
	}
	if p.Theme != "" {
		s.state.SetDarkTheme(strings.ToLower(p.Theme) != "light")
	}
	if p.Backdrop != "" {
		switch strings.ToLower(p.Backdrop) {
		case "mica_alt", "tabbed", "alt":
			s.state.SetBackdrop(mygo.VibrancyTabbed)
		case "acrylic":
			s.state.SetBackdrop(mygo.VibrancyAcrylic)
		case "none", "solid":
			s.state.SetBackdrop(mygo.VibrancyNone)
		default:
			s.state.SetBackdrop(mygo.VibrancyMica)
		}
	}
	return s.cmdStatus()["settings"], nil
}

func (s *Server) cmdRenderFrame(raw json.RawMessage) (any, error) {
	var p struct {
		Frame      int    `json:"frame"`
		OutputPath string `json:"output_path"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	if p.OutputPath == "" {
		p.OutputPath = "avvvi_frame.png"
	}
	if err := s.state.RenderFrameToPNG(p.Frame, p.OutputPath); err != nil {
		return nil, err
	}
	return map[string]any{"frame": p.Frame, "output_path": p.OutputPath, "width": s.state.Project.Width, "height": s.state.Project.Height}, nil
}

func (s *Server) cmdExportMP4(raw json.RawMessage) (any, error) {
	var p struct {
		Action     string `json:"action"` // start, status, cancel
		OutputPath string `json:"output_path"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	switch p.Action {
	case "", "start":
		if err := s.state.StartExport(p.OutputPath); err != nil {
			return nil, err
		}
		return s.state.Exporter.Progress(), nil
	case "cancel":
		s.state.Exporter.Cancel()
		return s.state.Exporter.Progress(), nil
	case "status":
		return s.state.Exporter.Progress(), nil
	default:
		return nil, fmt.Errorf("unknown export action %q", p.Action)
	}
}

func (s *Server) cmdProjectionOpen(raw json.RawMessage) (any, error) {
	var p struct {
		Monitor int  `json:"monitor"`
		Close   bool `json:"close"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, err
		}
	}
	if s.state.Manager == nil {
		return nil, fmt.Errorf("window manager unavailable")
	}
	if p.Close {
		s.state.Manager.CloseProjectionWindow()
		return map[string]any{"open": false}, nil
	}
	if err := s.state.Manager.OpenProjectionWindow(p.Monitor); err != nil {
		return nil, err
	}
	return map[string]any{"open": true, "monitor": p.Monitor}, nil
}

func (s *Server) cmdProjectionMappingGet() map[string]any {
	return map[string]any{
		"slices":         s.state.WarpSlices,
		"show_grid":      s.state.WarpGridSig.Peek(),
		"test_pattern":   s.state.WarpTestPatternSig.Peek(),
		"bypass":         s.state.WarpBypassSig.Peek(),
		"blackout":       s.state.WarpBlackoutSig.Peek(),
		"edit_on_screen": s.state.WarpEditOnOutSig.Peek(),
	}
}

func (s *Server) cmdProjectionMappingSet(raw json.RawMessage) (any, error) {
	var p struct {
		Slices       []live.WarpSlice `json:"slices,omitempty"`
		ShowGrid     *bool            `json:"show_grid,omitempty"`
		TestPattern  *bool            `json:"test_pattern,omitempty"`
		Bypass       *bool            `json:"bypass,omitempty"`
		Blackout     *bool            `json:"blackout,omitempty"`
		EditOnScreen *bool            `json:"edit_on_screen,omitempty"`
		OpenEditor   *bool            `json:"open_editor,omitempty"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, err
		}
	}
	if p.ShowGrid != nil {
		s.state.WarpGridSig.Set(*p.ShowGrid)
	}
	if p.TestPattern != nil {
		s.state.WarpTestPatternSig.Set(*p.TestPattern)
	}
	if p.Bypass != nil {
		s.state.WarpBypassSig.Set(*p.Bypass)
	}
	if p.Blackout != nil {
		s.state.WarpBlackoutSig.Set(*p.Blackout)
	}
	if p.EditOnScreen != nil {
		s.state.WarpEditOnOutSig.Set(*p.EditOnScreen)
	}
	if len(p.Slices) > 0 {
		s.state.SetWarpSlices(p.Slices)
	} else {
		s.state.ForceRefreshProjectionOutput()
	}
	if p.OpenEditor != nil && s.state.Manager != nil {
		s.state.Manager.SetVisible(windows.WinProjectionMap, *p.OpenEditor)
	}
	return s.cmdProjectionMappingGet(), nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
