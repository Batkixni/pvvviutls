package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"avvvi/internal/control"
	"avvvi/internal/ui/windows"
)

// avvvi-mcp is a pure-Go (Zero-CGO) Model Context Protocol (MCP) stdio server
// allowing AI agents to inspect and control a live AVVVI Studio instance
// (or fall back automatically to an in-process headless session if GUI isn't open).

type jsonRPCReq struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type jsonRPCResp struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *jsonRPCErr     `json:"error,omitempty"`
}

type jsonRPCErr struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type mcpTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

type mcpServer struct {
	addr         string
	client       *http.Client
	headlessCtrl *control.Server
}

func newMCPServer(addr string) *mcpServer {
	if addr == "" {
		addr = os.Getenv("AVVVI_ADDR")
	}
	if addr == "" {
		addr = control.DefaultAddr
	}
	return &mcpServer{
		addr:   addr,
		client: &http.Client{Timeout: 15 * time.Second},
	}
}

func (m *mcpServer) ensureHeadless() *control.Server {
	if m.headlessCtrl == nil {
		st := windows.NewStudioState()
		m.headlessCtrl = control.NewServer(st, "")
	}
	return m.headlessCtrl
}

// callBackend forwards to a live AVVVI GUI instance if reachable; otherwise executes
// deterministically in an in-process headless StudioState so agents always succeed!
func (m *mcpServer) callBackend(method string, params json.RawMessage) (any, string, error) {
	body, _ := json.Marshal(control.RPCRequest{Method: method, Params: params})
	resp, err := m.client.Post("http://"+m.addr+"/rpc", "application/json", bytes.NewReader(body))
	if err == nil {
		defer resp.Body.Close()
		var out control.RPCResponse
		if decErr := json.NewDecoder(resp.Body).Decode(&out); decErr != nil {
			return nil, "live", decErr
		}
		if !out.OK {
			return nil, "live", fmt.Errorf("%s", out.Error)
		}
		return out.Result, "live", nil
	}

	// Headless fallback when GUI app isn't open.
	res, herr := m.ensureHeadless().Dispatch(method, params)
	return res, "headless", herr
}

func toolSchema(props map[string]any, req ...string) map[string]any {
	s := map[string]any{
		"type":       "object",
		"properties": props,
	}
	if len(req) > 0 {
		s["required"] = req
	}
	return s
}

func (m *mcpServer) tools() []mcpTool {
	return []mcpTool{
		{Name: "avvvi_status", Description: "Get live AVVVI studio status (project, playback frame/timecode, selection, language/theme/backdrop, windows, export).", InputSchema: toolSchema(map[string]any{})},
		{Name: "avvvi_project_set", Description: "Configure composition name, width, height, FPS, and duration frames.", InputSchema: toolSchema(map[string]any{
			"name": map[string]any{"type": "string"}, "width": map[string]any{"type": "integer"}, "height": map[string]any{"type": "integer"},
			"fps": map[string]any{"type": "number"}, "duration": map[string]any{"type": "integer"},
		})},
		{Name: "avvvi_project_save", Description: "Save the current PVVVIUTLS project to a .pvv JSON file on disk.", InputSchema: toolSchema(map[string]any{
			"path": map[string]any{"type": "string"},
		})},
		{Name: "avvvi_project_open", Description: "Open a saved .pvv project file from disk.", InputSchema: toolSchema(map[string]any{
			"path": map[string]any{"type": "string"},
		}, "path")},
		{Name: "avvvi_workspace_mode", Description: "Switch workspace between multi (default AviUtl multi-window) and docked (AE unified single-window).", InputSchema: toolSchema(map[string]any{
			"mode": map[string]any{"type": "string", "enum": []string{"multi", "docked"}},
		}, "mode")},
		{Name: "avvvi_preview_proxy", Description: "Set preview proxy resolution (full, half, quarter) for high-FPS RAM preview.", InputSchema: toolSchema(map[string]any{
			"scale": map[string]any{"type": "string", "enum": []string{"full", "half", "quarter"}},
		}, "scale")},
		{Name: "avvvi_plugins_rescan", Description: "Rescan plugins/ and scripts/ directories for drop-in .aex, .ofx, .auf2, .anm2, and .pvvfx.json extensions.", InputSchema: toolSchema(map[string]any{})},
		{Name: "avvvi_transport", Description: "Control playback transport: play, pause, toggle, seek (frame), or step (delta).", InputSchema: toolSchema(map[string]any{
			"action": map[string]any{"type": "string", "enum": []string{"play", "pause", "toggle", "seek", "step"}},
			"frame":  map[string]any{"type": "integer"}, "delta": map[string]any{"type": "integer"},
		}, "action")},
		{Name: "avvvi_timeline_list", Description: "List all After Effects-style layers, clips, parameters, and keyframes.", InputSchema: toolSchema(map[string]any{})},
		{Name: "avvvi_clip_add", Description: "Add a new layer + timeline clip + paired DAG node (supports solid, shape, media, shader, plugin, group, filter, camera, text, script).", InputSchema: toolSchema(map[string]any{
			"title":  map[string]any{"type": "string"},
			"kind":   map[string]any{"type": "string", "enum": []string{"solid", "shape", "media", "shader", "plugin", "group", "filter", "camera", "text", "script"}},
			"helper": map[string]any{"type": "string", "enum": []string{"aex-helper", "ofx-helper"}},
		}, "title", "kind")},
		{Name: "avvvi_clip_update", Description: "Update clip timing (start_frame, duration), blend mode, enabled state, or name.", InputSchema: toolSchema(map[string]any{
			"clip_id": map[string]any{"type": "string"}, "name": map[string]any{"type": "string"},
			"start_frame": map[string]any{"type": "integer"}, "duration": map[string]any{"type": "integer"},
			"blend": map[string]any{"type": "string", "enum": []string{"normal", "add", "screen", "multiply"}}, "enabled": map[string]any{"type": "boolean"},
		}, "clip_id")},
		{Name: "avvvi_clip_delete", Description: "Delete a clip by ID.", InputSchema: toolSchema(map[string]any{"clip_id": map[string]any{"type": "string"}}, "clip_id")},
		{Name: "avvvi_clip_select", Description: "Select a clip (syncs Timeline, Patch, and Inspector).", InputSchema: toolSchema(map[string]any{"clip_id": map[string]any{"type": "string"}}, "clip_id")},
		{Name: "avvvi_param_set", Description: "Set a numeric parameter on a clip (e.g. pos_x, pos_y, scale, rotation, opacity, param_a).", InputSchema: toolSchema(map[string]any{
			"clip_id": map[string]any{"type": "string"}, "key": map[string]any{"type": "string"}, "value": map[string]any{"type": "number"},
		}, "clip_id", "key", "value")},
		{Name: "avvvi_keyframe_set", Description: "Insert or update a keyframe with easing (linear, ease_in, ease_out, ease_in_out, hold) on a clip parameter.", InputSchema: toolSchema(map[string]any{
			"clip_id": map[string]any{"type": "string"}, "key": map[string]any{"type": "string"},
			"frame": map[string]any{"type": "integer"}, "value": map[string]any{"type": "number"}, "easing": map[string]any{"type": "string"},
		}, "clip_id", "key", "frame", "value")},
		{Name: "avvvi_curve_set", Description: "Edit keyframe interpolation easing or cubic-bezier tangent handles (x1,y1,x2,y2) for Timeline Graph Editor.", InputSchema: toolSchema(map[string]any{
			"clip_id": map[string]any{"type": "string"}, "key": map[string]any{"type": "string"},
			"frame": map[string]any{"type": "integer"}, "value": map[string]any{"type": "number"},
			"easing": map[string]any{"type": "string"},
			"x1":     map[string]any{"type": "number"}, "y1": map[string]any{"type": "number"},
			"x2":     map[string]any{"type": "number"}, "y2": map[string]any{"type": "number"},
		}, "clip_id", "key", "frame")},
		{Name: "avvvi_timeline_filter", Description: "Filter timeline layers by fuzzy text query and/or mode (all, animated, fx).", InputSchema: toolSchema(map[string]any{
			"query": map[string]any{"type": "string"}, "mode": map[string]any{"type": "string", "enum": []string{"all", "animated", "fx"}},
		})},
		{Name: "avvvi_timeline_batch", Description: "Batch-modify all timeline layers matching the current or provided filter (opacity_delta, scale_delta, shift_frames, blend, mute).", InputSchema: toolSchema(map[string]any{
			"action": map[string]any{"type": "string", "enum": []string{"opacity_delta", "scale_delta", "shift_frames", "blend", "mute"}},
			"delta":  map[string]any{"type": "number"}, "blend": map[string]any{"type": "string"},
			"query":  map[string]any{"type": "string"}, "mode": map[string]any{"type": "string"},
		}, "action")},
		{Name: "avvvi_graph_get", Description: "Inspect the vvvv/TiXL/Blender DAG node graph (signal operators, visual nodes, typed ports, edges, worker health).", InputSchema: toolSchema(map[string]any{})},
		{Name: "avvvi_node_add_signal", Description: "Spawn a live evaluated vvvv/TiXL signal operator node (lfo, beat_clock, noise_1d, math_op).", InputSchema: toolSchema(map[string]any{
			"kind": map[string]any{"type": "string", "enum": []string{"lfo", "beat_clock", "noise_1d", "math_op"}},
		}, "kind")},
		{Name: "avvvi_node_param_set", Description: "Set an inline parameter on a Patch operator node (e.g. LFO freq/amp/offset/wave, BeatClock bpm).", InputSchema: toolSchema(map[string]any{
			"node_id": map[string]any{"type": "string"}, "key": map[string]any{"type": "string"}, "value": map[string]any{"type": "number"},
		}, "node_id", "key", "value")},
		{Name: "avvvi_node_bypass", Description: "Toggle bypass (mute) on a Patch operator node.", InputSchema: toolSchema(map[string]any{
			"node_id": map[string]any{"type": "string"},
		}, "node_id")},
		{Name: "avvvi_node_delete", Description: "Delete a Patch operator node and its incident wires.", InputSchema: toolSchema(map[string]any{
			"node_id": map[string]any{"type": "string"},
		}, "node_id")},
		{Name: "avvvi_import_aep", Description: "Import an After Effects .aep or .aepx project into AVVVI.", InputSchema: toolSchema(map[string]any{
			"path": map[string]any{"type": "string"},
		}, "path")},
		{Name: "avvvi_import_exo", Description: "Import an AviUtl .exo or .object file (Shift-JIS/UTF-8, midpoints, group control, camera, classic filters).", InputSchema: toolSchema(map[string]any{
			"path": map[string]any{"type": "string"},
		}, "path")},
		{Name: "avvvi_load_script", Description: "Load an AviUtl/AviUtl2 .anm2 Lua script (by path or source) with automatic --track/--check parameter generation.", InputSchema: toolSchema(map[string]any{
			"name": map[string]any{"type": "string"}, "source": map[string]any{"type": "string"}, "path": map[string]any{"type": "string"},
		})},
		{Name: "avvvi_node_move", Description: "Move a node in the Patch graph to (x, y).", InputSchema: toolSchema(map[string]any{
			"node_id": map[string]any{"type": "string"}, "x": map[string]any{"type": "number"}, "y": map[string]any{"type": "number"},
		}, "node_id", "x", "y")},
		{Name: "avvvi_node_connect", Description: "Connect an output socket to an input socket in the Patch DAG (with cycle check).", InputSchema: toolSchema(map[string]any{
			"from_node": map[string]any{"type": "string"}, "from_port": map[string]any{"type": "string"},
			"to_node": map[string]any{"type": "string"}, "to_port": map[string]any{"type": "string"},
		}, "from_node", "to_node")},
		{Name: "avvvi_node_disconnect", Description: "Disconnect incoming wires on a node socket.", InputSchema: toolSchema(map[string]any{
			"node_id": map[string]any{"type": "string"}, "port_id": map[string]any{"type": "string"},
		}, "node_id")},
		{Name: "avvvi_worker_control", Description: "Inspect, reload, or simulate crash on an out-of-process fx-helpers plugin worker.", InputSchema: toolSchema(map[string]any{
			"node_id": map[string]any{"type": "string"},
			"action":  map[string]any{"type": "string", "enum": []string{"status", "reload", "simulate_crash"}},
		}, "action")},
		{Name: "avvvi_settings_set", Description: "Change AVVVI UI language (zh-TW, en, ja), theme (dark, light), or Windows 11 backdrop (mica, mica_alt, acrylic, none).", InputSchema: toolSchema(map[string]any{
			"lang": map[string]any{"type": "string"}, "theme": map[string]any{"type": "string"}, "backdrop": map[string]any{"type": "string"},
		})},
		{Name: "avvvi_window_control", Description: "Show/hide or set always-on-top for any independent window (preview, timeline, patch, inspector, settings).", InputSchema: toolSchema(map[string]any{
			"window": map[string]any{"type": "string"}, "visible": map[string]any{"type": "boolean"}, "always_on_top": map[string]any{"type": "boolean"},
		}, "window")},
		{Name: "avvvi_render_frame", Description: "Deterministically render a frame to a PNG file on disk so an agent can inspect the visual output.", InputSchema: toolSchema(map[string]any{
			"frame": map[string]any{"type": "integer"}, "output_path": map[string]any{"type": "string"},
		}, "frame", "output_path")},
		{Name: "avvvi_export_mp4", Description: "Start, check status, or cancel deterministic FFmpeg MP4 export.", InputSchema: toolSchema(map[string]any{
			"action": map[string]any{"type": "string", "enum": []string{"start", "status", "cancel"}}, "output_path": map[string]any{"type": "string"},
		})},
		{Name: "avvvi_export_advanced", Description: "Start multi-codec deterministic export (h264, vp9, prores, gif, png_seq) with resolution, CRF/bitrate, range, and motion blur.", InputSchema: toolSchema(map[string]any{
			"output_path": map[string]any{"type": "string"}, "codec": map[string]any{"type": "string"},
			"width": map[string]any{"type": "integer"}, "height": map[string]any{"type": "integer"},
			"crf": map[string]any{"type": "integer"}, "bitrate_kbps": map[string]any{"type": "integer"},
			"motion_blur": map[string]any{"type": "boolean"},
		}, "output_path")},
		{Name: "avvvi_comp_list", Description: "List all compositions in the Project panel.", InputSchema: toolSchema(map[string]any{})},
		{Name: "avvvi_comp_create", Description: "Create a new composition in the Project panel.", InputSchema: toolSchema(map[string]any{
			"name": map[string]any{"type": "string"}, "width": map[string]any{"type": "integer"},
			"height": map[string]any{"type": "integer"}, "fps": map[string]any{"type": "number"},
			"duration": map[string]any{"type": "integer"}, "switch_to": map[string]any{"type": "boolean"},
		}, "name")},
		{Name: "avvvi_comp_select", Description: "Switch the active Timeline composition.", InputSchema: toolSchema(map[string]any{
			"comp_id": map[string]any{"type": "string"},
		}, "comp_id")},
		{Name: "avvvi_comp_precompose", Description: "Pre-compose currently selected layers into a nested composition.", InputSchema: toolSchema(map[string]any{
			"name": map[string]any{"type": "string"},
		})},
		{Name: "avvvi_layer_reorder", Description: "Reorder a timeline layer from index `from` to index `to`.", InputSchema: toolSchema(map[string]any{
			"from": map[string]any{"type": "integer"}, "to": map[string]any{"type": "integer"},
		}, "from", "to")},
		{Name: "avvvi_layer_set_3d", Description: "Enable/disable independent 2.5D/3D spatial mode or motion blur on a layer.", InputSchema: toolSchema(map[string]any{
			"clip_id": map[string]any{"type": "string"}, "is_3d": map[string]any{"type": "boolean"}, "motion_blur": map[string]any{"type": "boolean"},
		})},
		{Name: "avvvi_layer_anchor_align", Description: "Snap anchor point (-0.5..0.5) and/or align selected layer(s) (left, center_h, right, top, center_v, bottom, center).", InputSchema: toolSchema(map[string]any{
			"anchor_x": map[string]any{"type": "number"}, "anchor_y": map[string]any{"type": "number"}, "align": map[string]any{"type": "string"},
		})},
		{Name: "avvvi_param_expression", Description: "Set or clear an AE-compatible expression (wiggle, loopOut, linear, ease, posterizeTime, time) on a Clip or Node parameter.", InputSchema: toolSchema(map[string]any{
			"clip_id": map[string]any{"type": "string"}, "node_id": map[string]any{"type": "string"},
			"key": map[string]any{"type": "string"}, "expression": map[string]any{"type": "string"},
		}, "key", "expression")},
		{Name: "avvvi_plugin_load", Description: "Load a real .aex or .ofx plugin via out-of-process fx-helpers, discovering all keyframeable parameters.", InputSchema: toolSchema(map[string]any{
			"path": map[string]any{"type": "string"}, "clip_id": map[string]any{"type": "string"}, "effect_id": map[string]any{"type": "string"},
		}, "path")},
		{Name: "avvvi_plugins_scan_ofx", Description: "Trigger system-wide OpenFX plugin scan via ofx-helper.", InputSchema: toolSchema(map[string]any{})},
		{Name: "avvvi_camera_optics", Description: "Configure Motion Blur, Shutter Angle, Shutter Samples, Slow-Shutter FPS, and Timeline Layer Stacking Order.", InputSchema: toolSchema(map[string]any{
			"motion_blur": map[string]any{"type": "boolean"}, "shutter_angle": map[string]any{"type": "number"},
			"shutter_samples": map[string]any{"type": "integer"}, "slow_shutter_fps": map[string]any{"type": "number"},
			"stack_top_first": map[string]any{"type": "boolean"},
		})},
		{Name: "avvvi_project_collect", Description: "Package the .pvv project, footage, and plugins into a portable folder (Collect Files).", InputSchema: toolSchema(map[string]any{
			"dest_dir": map[string]any{"type": "string"},
		}, "dest_dir")},
		{Name: "avvvi_workspace_preset", Description: "List, apply, or save customizable Single-Window workspace layout presets.", InputSchema: toolSchema(map[string]any{
			"action": map[string]any{"type": "string", "enum": []string{"list", "apply", "save"}}, "name": map[string]any{"type": "string"},
		}, "action")},
	}
}

var toolToRPC = map[string]string{
	"avvvi_status":          "status",
	"avvvi_project_set":     "project.set",
	"avvvi_project_save":    "project.save",
	"avvvi_project_open":    "project.open",
	"avvvi_workspace_mode":  "workspace.mode",
	"avvvi_preview_proxy":   "preview.proxy",
	"avvvi_plugins_rescan":  "plugins.rescan",
	"avvvi_transport":       "transport",
	"avvvi_timeline_list":   "timeline.list",
	"avvvi_clip_add":        "clip.add",
	"avvvi_clip_update":     "clip.update",
	"avvvi_clip_delete":     "clip.delete",
	"avvvi_clip_select":     "clip.select",
	"avvvi_param_set":       "param.set",
	"avvvi_keyframe_set":    "keyframe.set",
	"avvvi_curve_set":       "curve.set",
	"avvvi_timeline_filter": "timeline.filter",
	"avvvi_timeline_batch":  "timeline.batch",
	"avvvi_graph_get":       "graph.get",
	"avvvi_node_add_signal": "node.add_signal",
	"avvvi_node_param_set":  "node.param_set",
	"avvvi_node_bypass":     "node.bypass",
	"avvvi_node_delete":     "node.delete",
	"avvvi_node_move":       "node.move",
	"avvvi_node_connect":    "node.connect",
	"avvvi_node_disconnect": "node.disconnect",
	"avvvi_import_aep":      "import.aep",
	"avvvi_import_exo":      "import.exo",
	"avvvi_load_script":     "script.load",
	"avvvi_worker_control":  "worker.control",
	"avvvi_settings_set":    "settings.set",
	"avvvi_window_control":  "window.control",
	"avvvi_render_frame":       "render.frame",
	"avvvi_export_mp4":         "export.mp4",
	"avvvi_export_advanced":    "export.advanced",
	"avvvi_comp_list":          "comp.list",
	"avvvi_comp_create":        "comp.create",
	"avvvi_comp_select":        "comp.select",
	"avvvi_comp_precompose":    "comp.precompose",
	"avvvi_layer_reorder":      "layer.reorder",
	"avvvi_layer_set_3d":       "layer.set_3d",
	"avvvi_layer_anchor_align": "layer.anchor_align",
	"avvvi_param_expression":   "param.expression",
	"avvvi_plugin_load":        "plugin.load",
	"avvvi_plugins_scan_ofx":   "plugins.scan_ofx",
	"avvvi_camera_optics":      "camera.optics",
	"avvvi_project_collect":    "project.collect",
	"avvvi_workspace_preset":   "workspace.preset",
}

func (m *mcpServer) handle(req jsonRPCReq) *jsonRPCResp {
	switch req.Method {
	case "initialize":
		return &jsonRPCResp{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": "2024-11-05",
				"capabilities": map[string]any{
					"tools":     map[string]any{},
					"resources": map[string]any{},
				},
				"serverInfo": map[string]any{
					"name":    "pvvviutls-mcp",
					"version": "0.3.0",
				},
			},
		}
	case "notifications/initialized":
		return nil
	case "ping":
		return &jsonRPCResp{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{}}
	case "tools/list":
		return &jsonRPCResp{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{"tools": m.tools()}}
	case "tools/call":
		var call struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &call); err != nil {
			return &jsonRPCResp{JSONRPC: "2.0", ID: req.ID, Error: &jsonRPCErr{Code: -32602, Message: err.Error()}}
		}
		rpcMethod, ok := toolToRPC[call.Name]
		if !ok {
			return &jsonRPCResp{JSONRPC: "2.0", ID: req.ID, Error: &jsonRPCErr{Code: -32601, Message: "unknown tool: " + call.Name}}
		}
		res, mode, err := m.callBackend(rpcMethod, call.Arguments)
		if err != nil {
			return &jsonRPCResp{
				JSONRPC: "2.0",
				ID:      req.ID,
				Result: map[string]any{
					"isError": true,
					"content": []map[string]any{{"type": "text", "text": err.Error()}},
				},
			}
		}
		payload, _ := json.MarshalIndent(map[string]any{"mode": mode, "result": res}, "", "  ")
		return &jsonRPCResp{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"content": []map[string]any{{"type": "text", "text": string(payload)}},
			},
		}
	case "resources/list":
		return &jsonRPCResp{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"resources": []map[string]any{
					{"uri": "avvvi://status", "name": "Studio Status", "mimeType": "application/json"},
					{"uri": "avvvi://timeline", "name": "Timeline Layers & Clips", "mimeType": "application/json"},
					{"uri": "avvvi://graph", "name": "Patch Node Graph", "mimeType": "application/json"},
				},
			},
		}
	case "resources/read":
		var p struct {
			URI string `json:"uri"`
		}
		_ = json.Unmarshal(req.Params, &p)
		rpcMethod := "status"
		switch p.URI {
		case "avvvi://timeline":
			rpcMethod = "timeline.list"
		case "avvvi://graph":
			rpcMethod = "graph.get"
		}
		res, _, err := m.callBackend(rpcMethod, nil)
		if err != nil {
			return &jsonRPCResp{JSONRPC: "2.0", ID: req.ID, Error: &jsonRPCErr{Code: -32000, Message: err.Error()}}
		}
		raw, _ := json.MarshalIndent(res, "", "  ")
		return &jsonRPCResp{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"contents": []map[string]any{{"uri": p.URI, "mimeType": "application/json", "text": string(raw)}},
			},
		}
	default:
		if len(req.ID) == 0 {
			return nil
		}
		return &jsonRPCResp{JSONRPC: "2.0", ID: req.ID, Error: &jsonRPCErr{Code: -32601, Message: "method not found: " + req.Method}}
	}
}

func main() {
	srv := newMCPServer("")
	reader := bufio.NewScanner(os.Stdin)
	reader.Buffer(make([]byte, 64*1024), 16*1024*1024)
	writer := bufio.NewWriter(os.Stdout)

	for reader.Scan() {
		line := bytes.TrimSpace(reader.Bytes())
		if len(line) == 0 {
			continue
		}
		var req jsonRPCReq
		if err := json.Unmarshal(line, &req); err != nil {
			continue
		}
		resp := srv.handle(req)
		if resp == nil {
			continue
		}
		b, _ := json.Marshal(resp)
		_, _ = writer.Write(b)
		_ = writer.WriteByte('\n')
		_ = writer.Flush()
	}
	if err := reader.Err(); err != nil && err != io.EOF {
		fmt.Fprintf(os.Stderr, "avvvi-mcp: %v\n", err)
		os.Exit(1)
	}
}
