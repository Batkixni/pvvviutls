package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"time"

	"avvvi/internal/control"
)

func main() {
	addr := flag.String("addr", envOr("AVVVI_ADDR", control.DefaultAddr), "AVVVI control RPC host:port")
	flag.Parse()
	args := flag.Args()
	if len(args) == 0 {
		printUsage()
		os.Exit(1)
	}

	var (
		method string
		params any
	)

	switch args[0] {
	case "status", "ping":
		method = "status"
	case "play":
		method, params = "transport", map[string]any{"action": "play"}
	case "pause":
		method, params = "transport", map[string]any{"action": "pause"}
	case "seek":
		requireArgs(args, 2, "seek <frame>")
		f, _ := strconv.Atoi(args[1])
		method, params = "transport", map[string]any{"action": "seek", "frame": f}
	case "step":
		d := 1
		if len(args) >= 2 {
			d, _ = strconv.Atoi(args[1])
		}
		method, params = "transport", map[string]any{"action": "step", "delta": d}
	case "timeline":
		method = "timeline.list"
	case "graph":
		method = "graph.get"
	case "clip":
		requireArgs(args, 2, "clip add|select|delete|update ...")
		switch args[1] {
		case "add":
			requireArgs(args, 4, "clip add <kind:solid|shape|media|shader|plugin> <title>")
			method, params = "clip.add", map[string]any{"kind": args[2], "title": args[3]}
		case "select":
			requireArgs(args, 3, "clip select <clip_id>")
			method, params = "clip.select", map[string]any{"clip_id": args[2]}
		case "delete":
			requireArgs(args, 3, "clip delete <clip_id>")
			method, params = "clip.delete", map[string]any{"clip_id": args[2]}
		case "update":
			requireArgs(args, 5, "clip update <clip_id> <start_frame> <duration>")
			sf, _ := strconv.Atoi(args[3])
			dur, _ := strconv.Atoi(args[4])
			method, params = "clip.update", map[string]any{"clip_id": args[2], "start_frame": sf, "duration": dur}
		default:
			fatalf("unknown clip subcommand %q", args[1])
		}
	case "param":
		requireArgs(args, 5, "param set|expr <clip_id> <key> <value|expression>")
		if args[1] == "expr" || args[1] == "expression" {
			method, params = "param.expression", map[string]any{"clip_id": args[2], "key": args[3], "expression": args[4]}
		} else {
			v, err := strconv.ParseFloat(args[4], 64)
			if err != nil {
				fatalf("invalid value: %v", err)
			}
			method, params = "param.set", map[string]any{"clip_id": args[2], "key": args[3], "value": v}
		}
	case "comp":
		requireArgs(args, 2, "comp list|create|select|precompose ...")
		switch args[1] {
		case "list":
			method = "comp.list"
		case "create":
			name := "New Comp"
			if len(args) >= 3 {
				name = args[2]
			}
			method, params = "comp.create", map[string]any{"name": name, "switch_to": true}
		case "select":
			requireArgs(args, 3, "comp select <comp_id>")
			method, params = "comp.select", map[string]any{"comp_id": args[2]}
		case "precompose":
			name := ""
			if len(args) >= 3 {
				name = args[2]
			}
			method, params = "comp.precompose", map[string]any{"name": name}
		}
	case "layer":
		requireArgs(args, 2, "layer reorder|3d|align ...")
		switch args[1] {
		case "reorder":
			requireArgs(args, 4, "layer reorder <from_idx> <to_idx>")
			f, _ := strconv.Atoi(args[2])
			t, _ := strconv.Atoi(args[3])
			method, params = "layer.reorder", map[string]any{"from": f, "to": t}
		case "3d":
			requireArgs(args, 4, "layer 3d <clip_id> <true|false>")
			on := args[3] == "true" || args[3] == "1"
			method, params = "layer.set_3d", map[string]any{"clip_id": args[2], "is_3d": on}
		case "align":
			requireArgs(args, 3, "layer align <left|center_h|right|top|center_v|bottom|center>")
			method, params = "layer.anchor_align", map[string]any{"align": args[2]}
		}
	case "plugin-load":
		requireArgs(args, 2, "plugin-load <path.aex|path.ofx> [clip_id]")
		cid := ""
		if len(args) >= 3 {
			cid = args[2]
		}
		method, params = "plugin.load", map[string]any{"path": args[1], "clip_id": cid}
	case "collect":
		requireArgs(args, 2, "collect <dest_folder>")
		method, params = "project.collect", map[string]any{"dest_dir": args[1]}
	case "optics":
		mb := true
		shutter := 180.0
		slow := 0.0
		if len(args) >= 2 {
			mb = args[1] == "true" || args[1] == "1" || args[1] == "on"
		}
		if len(args) >= 3 {
			shutter, _ = strconv.ParseFloat(args[2], 64)
		}
		if len(args) >= 4 {
			slow, _ = strconv.ParseFloat(args[3], 64)
		}
		method, params = "camera.optics", map[string]any{"motion_blur": mb, "shutter_angle": shutter, "slow_shutter_fps": slow}
	case "preset":
		requireArgs(args, 2, "preset list|apply|save [name]")
		name := ""
		if len(args) >= 3 {
			name = args[2]
		}
		method, params = "workspace.preset", map[string]any{"action": args[1], "name": name}
	case "keyframe":
		requireArgs(args, 5, "keyframe set <clip_id> <key> <frame> <value> [easing]")
		if args[1] == "toggle" {
			f, _ := strconv.Atoi(args[4])
			method, params = "keyframe.toggle", map[string]any{"clip_id": args[2], "key": args[3], "frame": f}
		} else {
			requireArgs(args, 6, "keyframe set <clip_id> <key> <frame> <value> [easing]")
			f, _ := strconv.Atoi(args[4])
			v, _ := strconv.ParseFloat(args[5], 64)
			ease := "ease_in_out"
			if len(args) >= 7 {
				ease = args[6]
			}
			method, params = "keyframe.set", map[string]any{"clip_id": args[2], "key": args[3], "frame": f, "value": v, "easing": ease}
		}
	case "node":
		requireArgs(args, 2, "node add-signal|param|bypass|delete|move|connect|disconnect ...")
		switch args[1] {
		case "add-signal":
			requireArgs(args, 3, "node add-signal <lfo|beat_clock|noise_1d|math_op>")
			method, params = "node.add_signal", map[string]any{"kind": args[2]}
		case "param":
			requireArgs(args, 5, "node param <node_id> <key> <value>")
			v, _ := strconv.ParseFloat(args[4], 64)
			method, params = "node.param_set", map[string]any{"node_id": args[2], "key": args[3], "value": v}
		case "bypass":
			requireArgs(args, 3, "node bypass <node_id>")
			method, params = "node.bypass", map[string]any{"node_id": args[2]}
		case "delete":
			requireArgs(args, 3, "node delete <node_id>")
			method, params = "node.delete", map[string]any{"node_id": args[2]}
		case "move":
			requireArgs(args, 5, "node move <node_id> <x> <y>")
			x, _ := strconv.ParseFloat(args[3], 64)
			y, _ := strconv.ParseFloat(args[4], 64)
			method, params = "node.move", map[string]any{"node_id": args[2], "x": x, "y": y}
		case "connect":
			requireArgs(args, 4, "node connect <from_node> <to_node> [from_port] [to_port]")
			fp, tp := "out", "in"
			if len(args) >= 5 {
				fp = args[4]
			}
			if len(args) >= 6 {
				tp = args[5]
			}
			method, params = "node.connect", map[string]any{"from_node": args[2], "from_port": fp, "to_node": args[3], "to_port": tp}
		case "disconnect":
			requireArgs(args, 3, "node disconnect <node_id> [port_id]")
			pid := ""
			if len(args) >= 4 {
				pid = args[3]
			}
			method, params = "node.disconnect", map[string]any{"node_id": args[2], "port_id": pid}
		default:
			fatalf("unknown node subcommand %q", args[1])
		}
	case "curve":
		requireArgs(args, 6, "curve <clip_id> <key> <frame> <easing|bezier> [x1 y1 x2 y2]")
		f, _ := strconv.Atoi(args[3])
		p := map[string]any{"clip_id": args[1], "key": args[2], "frame": f, "easing": args[4]}
		if len(args) >= 9 {
			x1, _ := strconv.ParseFloat(args[5], 64)
			y1, _ := strconv.ParseFloat(args[6], 64)
			x2, _ := strconv.ParseFloat(args[7], 64)
			y2, _ := strconv.ParseFloat(args[8], 64)
			p["x1"], p["y1"], p["x2"], p["y2"] = x1, y1, x2, y2
		}
		method, params = "curve.set", p
	case "filter":
		q, m := "", "all"
		if len(args) >= 2 {
			q = args[1]
		}
		if len(args) >= 3 {
			m = args[2]
		}
		method, params = "timeline.filter", map[string]any{"query": q, "mode": m}
	case "batch":
		requireArgs(args, 2, "batch <opacity_delta|scale_delta|shift_frames|mute|blend> [delta|blend]")
		p := map[string]any{"action": args[1]}
		if len(args) >= 3 {
			if args[1] == "blend" {
				p["blend"] = args[2]
			} else {
				d, _ := strconv.ParseFloat(args[2], 64)
				p["delta"] = d
			}
		}
		method, params = "timeline.batch", p
	case "save":
		path := "project.pvv"
		if len(args) >= 2 {
			path = args[1]
		}
		method, params = "project.save", map[string]any{"path": path}
	case "open":
		requireArgs(args, 2, "open <file.pvv>")
		method, params = "project.open", map[string]any{"path": args[1]}
	case "workspace":
		requireArgs(args, 2, "workspace <multi|docked>")
		method, params = "workspace.mode", map[string]any{"mode": args[1]}
	case "proxy":
		requireArgs(args, 2, "proxy <full|half|quarter>")
		method, params = "preview.proxy", map[string]any{"scale": args[1]}
	case "purge-cache":
		method = "cache.purge"
	case "plugins":
		if len(args) >= 2 && args[1] == "rescan" {
			method = "plugins.rescan"
		} else {
			method = "plugins.list"
		}
	case "import-aep":
		requireArgs(args, 2, "import-aep <file.aep|file.aepx>")
		method, params = "import.aep", map[string]any{"path": args[1]}
	case "import-exo":
		requireArgs(args, 2, "import-exo <file.exo|file.object>")
		method, params = "import.exo", map[string]any{"path": args[1]}
	case "load-script":
		requireArgs(args, 2, "load-script <file.anm2>")
		method, params = "script.load", map[string]any{"path": args[1]}
	case "worker":
		requireArgs(args, 2, "worker status|reload|crash [node_id]")
		nid := "node-aexlo"
		if len(args) >= 3 {
			nid = args[2]
		}
		act := args[1]
		if act == "crash" {
			act = "simulate_crash"
		}
		method, params = "worker.control", map[string]any{"node_id": nid, "action": act}
	case "settings":
		requireArgs(args, 3, "settings <lang|theme|backdrop> <value>")
		method, params = "settings.set", map[string]any{args[1]: args[2]}
	case "window":
		requireArgs(args, 3, "window <preview|patch|inspector|settings> <show|hide>")
		vis := args[2] == "show" || args[2] == "true"
		method, params = "window.control", map[string]any{"window": args[1], "visible": vis}
	case "render-frame":
		requireArgs(args, 3, "render-frame <frame> <out.png>")
		f, _ := strconv.Atoi(args[1])
		method, params = "render.frame", map[string]any{"frame": f, "output_path": args[2]}
	case "export":
		act := "start"
		out := "avvvi_export.mp4"
		if len(args) >= 2 {
			if args[1] == "status" || args[1] == "cancel" {
				act = args[1]
			} else if args[1] == "start" && len(args) >= 3 {
				out = args[2]
			} else {
				out = args[1]
			}
		}
		method, params = "export.mp4", map[string]any{"action": act, "output_path": out}
	case "rpc":
		requireArgs(args, 2, "rpc <method> [json_params]")
		method = args[1]
		if len(args) >= 3 {
			var raw json.RawMessage = []byte(args[2])
			params = raw
		}
	default:
		printUsage()
		os.Exit(1)
	}

	resp, err := callRPC(*addr, method, params)
	if err != nil {
		fatalf("rpc error: %v", err)
	}
	pretty, _ := json.MarshalIndent(resp, "", "  ")
	fmt.Println(string(pretty))
	if !resp.OK {
		os.Exit(1)
	}
}

func callRPC(addr, method string, params any) (*control.RPCResponse, error) {
	var rawParams json.RawMessage
	if params != nil {
		b, err := json.Marshal(params)
		if err != nil {
			return nil, err
		}
		rawParams = b
	}
	body, err := json.Marshal(control.RPCRequest{Method: method, Params: rawParams})
	if err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: 15 * time.Second}
	res, err := client.Post("http://"+addr+"/rpc", "application/json", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("cannot reach running AVVVI at %s (%w)", addr, err)
	}
	defer res.Body.Close()
	var out control.RPCResponse
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		return nil, err
	}
	return &out, nil
}

func envOr(k, fallback string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return fallback
}

func requireArgs(args []string, n int, usage string) {
	if len(args) < n {
		fatalf("usage: avvvi-cli %s", usage)
	}
}

func fatalf(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "avvvi-cli: "+format+"\n", a...)
	os.Exit(1)
}

func printUsage() {
	fmt.Println(`avvvi-cli — Control a live AVVVI Studio instance via local RPC

Usage:
  avvvi-cli [-addr 127.0.0.1:47821] <command> [args...]

Commands:
  status                                           Show project, playback, settings, and window state
  play | pause | seek <frame> | step [delta]       Control timeline transport
  timeline                                         List all layers, clips, parameters, and keyframes
  clip add <solid|shape|media|shader|plugin> <name>Add a new layer + clip + DAG node
  clip update <clip_id> <start> <duration>         Move or trim a clip
  clip select <clip_id> | clip delete <clip_id>    Select or delete a clip
  param set <clip_id> <key> <value>                Set a parameter value
  keyframe set <clip_id> <key> <frame> <val> [ease]Set/update a keyframe
  keyframe toggle <clip_id> <key> <frame>          Toggle a keyframe at global frame
  curve <clip> <key> <frame> <ease> [x1 y1 x2 y2]  Edit keyframe curve / cubic-bezier handles
  filter [query] [all|animated|fx]                 Filter timeline layers
  batch <opacity_delta|scale_delta|shift_frames|mute|blend> [val]  Batch-modify filtered layers
  save [file.pvv] | open <file.pvv>                Save or open a native .pvv project
  workspace <multi|docked>                         Switch AviUtl Multi-Window or AE Single-Window mode
  proxy <full|half|quarter>                        Set preview proxy quality (Full / Half / Quarter)
  purge-cache                                      Clear AE RAM Preview Cache
  plugins [rescan]                                 List or rescan plugins/ and scripts/ extensions
  import-aep <file.aep|aepx>                       Import After Effects project
  import-exo <file.exo|object>                     Import AviUtl .exo / .object
  load-script <file.anm2>                          Load AviUtl/AviUtl2 script with auto-params
  graph                                            Inspect vvvv/TiXL/Blender DAG nodes and edges
  node add-signal <lfo|beat_clock|noise_1d|math_op>Spawn a live signal operator node
  node param <node_id> <key> <value>               Set an operator inline parameter (e.g. freq/bpm)
  node bypass <node_id> | node delete <node_id>    Bypass or delete an operator node
  node move <node_id> <x> <y>                      Reposition a node
  node connect <from> <to> [from_port] [to_port]   Connect two node sockets
  node disconnect <node_id> [port_id]              Disconnect incoming wires
  worker status|reload|crash [node_id]             Inspect or reload fx-helpers worker
  window <preview|patch|inspector|settings> show|hide
  settings <lang|theme|backdrop> <value>           Change zh-TW/en/ja, dark/light, mica/mica_alt/acrylic
  render-frame <frame> <out.png>                   Render a deterministic PNG for inspection
  export [out.mp4|status|cancel]                   Start/check/cancel FFmpeg MP4 export
  rpc <method> '<json>'                            Call raw RPC method`)
}
