package importer

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/transform"

	"avvvi/internal/engine"
)

// EXOImportReport summarizes an imported AviUtl .exo / .object file.
type EXOImportReport struct {
	SourcePath string `json:"source_path"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	FPS        float64 `json:"fps"`
	Duration   int    `json:"duration_frames"`
	ObjectCount int   `json:"object_count"`
	Midpoints   int   `json:"midpoints"`
}

type exoObject struct {
	ID         int
	Start      int
	End        int
	Layer      int
	Chain      bool // AviUtl midpoint continuation (chain=1)
	PrimaryTag string
	Props      map[string]string
}

// ImportEXO parses an AviUtl .exo or .object snippet (UTF-8 or Shift-JIS encoded)
// and converts objects, midpoints (chain=1), group controls, cameras, text, and
// classic AviUtl filters into an AVVVI Project.
func ImportEXO(path string) (*engine.Project, *EXOImportReport, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	return ParseEXOBytes(path, raw)
}

// ParseEXOBytes decodes UTF-8 or Shift-JIS .exo/.object bytes into an AVVVI Project.
func ParseEXOBytes(sourceName string, raw []byte) (*engine.Project, *EXOImportReport, error) {
	text := decodeShiftJISOrUTF8(raw)
	width, height := 1920, 1080
	fps := 60.0
	duration := 300

	objs := make(map[int]*exoObject)
	var curSec string
	sc := bufio.NewScanner(strings.NewReader(text))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			curSec = line[1 : len(line)-1]
			continue
		}
		eq := strings.IndexByte(line, '=')
		if eq <= 0 {
			continue
		}
		k := strings.TrimSpace(line[:eq])
		v := strings.TrimSpace(line[eq+1:])

		if curSec == "exedit" {
			switch k {
			case "width":
				if n, err := strconv.Atoi(v); err == nil && n > 0 {
					width = n
				}
			case "height":
				if n, err := strconv.Atoi(v); err == nil && n > 0 {
					height = n
				}
			case "rate":
				if n, err := strconv.ParseFloat(v, 64); err == nil && n > 0 {
					fps = n
				}
			case "length":
				if n, err := strconv.Atoi(v); err == nil && n > 0 {
					duration = n
				}
			}
			continue
		}

		// Object header [N] or effect sub-section [N.M]
		dot := strings.IndexByte(curSec, '.')
		objIDStr := curSec
		subIdx := -1
		if dot > 0 {
			objIDStr = curSec[:dot]
			subIdx, _ = strconv.Atoi(curSec[dot+1:])
		}
		objID, err := strconv.Atoi(objIDStr)
		if err != nil {
			continue
		}
		obj := objs[objID]
		if obj == nil {
			obj = &exoObject{ID: objID, Layer: 1, Props: make(map[string]string)}
			objs[objID] = obj
		}

		if subIdx < 0 {
			switch k {
			case "start":
				obj.Start, _ = strconv.Atoi(v)
			case "end":
				obj.End, _ = strconv.Atoi(v)
			case "layer":
				obj.Layer, _ = strconv.Atoi(v)
			case "chain":
				obj.Chain = v == "1"
			}
		} else {
			if k == "_name" && (obj.PrimaryTag == "" || subIdx == 0) {
				obj.PrimaryTag = v
			}
			obj.Props[k] = v
		}
	}

	ids := make([]int, 0, len(objs))
	for id := range objs {
		ids = append(ids, id)
	}
	sort.Ints(ids)

	maxLayer := 1
	for _, id := range ids {
		if objs[id].Layer > maxLayer {
			maxLayer = objs[id].Layer
		}
	}

	layers := make([]engine.Layer, maxLayer)
	for i := 0; i < maxLayer; i++ {
		layers[i] = engine.Layer{ID: fmt.Sprintf("layer-%d", i), Name: fmt.Sprintf("Layer %d", i+1), Index: i}
	}

	graph := &engine.NodeGraph{
		Nodes: []*engine.Node{
			{
				ID: "node-blend", Title: "Alpha Over", Kind: engine.NodeBlendMode,
				X: 280, Y: 100, Width: 132, WorkerStatus: engine.WorkerHealthy,
				Inputs:  []engine.NodePort{{ID: "a", Name: "Image", Type: "rgba"}},
				Outputs: []engine.NodePort{{ID: "out", Name: "Image", Type: "rgba"}},
			},
			{
				ID: "node-out", Title: "Composite Out", Kind: engine.NodeMasterOutput,
				X: 480, Y: 100, Width: 124, WorkerStatus: engine.WorkerHealthy,
				Inputs: []engine.NodePort{{ID: "in", Name: "Image", Type: "rgba"}},
			},
		},
		Edges: []engine.Edge{
			{ID: "e-master", FromNodeID: "node-blend", FromPortID: "out", ToNodeID: "node-out", ToPortID: "in"},
		},
	}

	var clips []*engine.Clip
	lastByLayer := make(map[int]*engine.Clip)
	midpointCount := 0

	for _, id := range ids {
		o := objs[id]
		startF := maxInt(0, o.Start-1)
		endF := maxInt(startF+1, o.End)
		dur := endF - startF
		if endF > duration {
			duration = endF
		}
		layerIdx := maxInt(0, o.Layer-1)

		// AviUtl chain=1 merges into the previous clip on the same layer as a Midpoint (中間點)!
		if o.Chain {
			if prev, ok := lastByLayer[layerIdx]; ok {
				midLocal := startF - prev.StartFrame
				if midLocal > 0 {
					prev.Midpoints = append(prev.Midpoints, midLocal)
					midpointCount++
				}
				prev.Duration = endF - prev.StartFrame
				applyEXOTrackParams(prev, o.Props, midLocal, prev.Duration, width, height)
				continue
			}
		}

		kind, filterMode := classifyEXOTag(o.PrimaryTag)
		title := o.PrimaryTag
		if title == "" {
			title = fmt.Sprintf("Object %d", o.ID)
		}
		if layers[layerIdx].Name == fmt.Sprintf("Layer %d", layerIdx+1) {
			layers[layerIdx].Name = title
		}

		cid := fmt.Sprintf("exo-clip-%d", o.ID)
		nid := fmt.Sprintf("exo-node-%d", o.ID)
		params := defaultClipParams()
		if kind == engine.ClipKindFilter {
			for i := range params {
				if params[i].Key == "param_b" {
					params[i].Value = float64(filterMode)
				}
			}
		}

		cl := &engine.Clip{
			ID: cid, Name: title, Kind: kind, LayerIndex: layerIdx,
			StartFrame: startF, Duration: dur, Blend: engine.BlendNormal,
			ColorR: 0.38, ColorG: 0.80, ColorB: 1.0,
			NodeID: nid, Enabled: true, TextContent: title,
			Params: params,
		}
		applyEXOTrackParams(cl, o.Props, 0, dur, width, height)
		clips = append(clips, cl)
		lastByLayer[layerIdx] = cl

		graph.Nodes = append(graph.Nodes, &engine.Node{
			ID: nid, Title: title, Kind: nodeKindForClipKind(kind),
			X: 24, Y: float64(16 + len(clips)*68), Width: 152, ClipID: cid, WorkerStatus: engine.WorkerHealthy,
			Inputs:  []engine.NodePort{{ID: "scale", Name: "Scale", Type: "float"}},
			Outputs: []engine.NodePort{{ID: "out", Name: "Image", Type: "rgba"}},
		})
		graph.Edges = append(graph.Edges, engine.Edge{
			ID: fmt.Sprintf("e-exo-%d", o.ID), FromNodeID: nid, FromPortID: "out", ToNodeID: "node-blend", ToPortID: "a",
		})
	}

	name := strings.TrimSuffix(filepath.Base(sourceName), filepath.Ext(sourceName))
	if name == "" {
		name = "Imported EXO"
	}

	proj := &engine.Project{
		Name:           name,
		Width:          width,
		Height:         height,
		FPS:            fps,
		DurationFrames: duration,
		Scene: &engine.Scene{
			ID:     "scene-exo",
			Name:   name,
			Layers: layers,
			Clips:  clips,
			Graph:  graph,
		},
	}
	rep := &EXOImportReport{
		SourcePath:  sourceName,
		Width:       width,
		Height:      height,
		FPS:         fps,
		Duration:    duration,
		ObjectCount: len(clips),
		Midpoints:   midpointCount,
	}
	return proj, rep, nil
}

func classifyEXOTag(tag string) (engine.ClipKind, int) {
	switch {
	case strings.Contains(tag, "グループ制御"), strings.Contains(strings.ToLower(tag), "group"):
		return engine.ClipKindGroup, 0
	case strings.Contains(tag, "カメラ制御"), strings.Contains(strings.ToLower(tag), "camera"):
		return engine.ClipKindCamera, 0
	case strings.Contains(tag, "テキスト"), strings.Contains(strings.ToLower(tag), "text"):
		return engine.ClipKindText, 0
	case strings.Contains(tag, "色ずれ"):
		return engine.ClipKindFilter, 0
	case strings.Contains(tag, "ラスター"):
		return engine.ClipKindFilter, 1
	case strings.Contains(tag, "放射ブラー"):
		return engine.ClipKindFilter, 2
	case strings.Contains(tag, "ぼかし"):
		return engine.ClipKindFilter, 3
	case strings.Contains(tag, "クリッピング"):
		return engine.ClipKindFilter, 4
	case strings.Contains(tag, "アニメーション効果"):
		return engine.ClipKindScript, 0
	default:
		return engine.ClipKindShape, 0
	}
}

// applyEXOTrackParams parses AviUtl static ("100.0") or moving ("0.0,100.0,1") track values.
func applyEXOTrackParams(cl *engine.Clip, props map[string]string, segStart, segEnd, w, h int) {
	parseTrack := func(raw string, norm func(float64) float64, paramKey string) {
		if raw == "" {
			return
		}
		p := cl.Param(paramKey)
		if p == nil {
			return
		}
		parts := strings.Split(raw, ",")
		v0, err := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
		if err != nil {
			return
		}
		n0 := norm(v0)
		p.Value = n0
		if len(parts) >= 2 {
			if v1, err := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64); err == nil {
				n1 := norm(v1)
				ease := engine.EasingLinear
				if len(parts) >= 3 && strings.TrimSpace(parts[2]) != "1" {
					ease = engine.EasingEaseInOut
				}
				p.Keyframes = append(p.Keyframes,
					engine.Keyframe{Frame: segStart, Value: n0, Easing: ease},
					engine.Keyframe{Frame: segEnd, Value: n1, Easing: engine.EasingLinear},
				)
			}
		}
	}

	parseTrack(props["X"], func(v float64) float64 { return v / (float64(w) * 0.5) }, "pos_x")
	parseTrack(props["Y"], func(v float64) float64 { return v / (float64(h) * 0.5) }, "pos_y")
	parseTrack(props["Z"], func(v float64) float64 { return v / 500.0 }, "pos_z")
	parseTrack(props["拡大率"], func(v float64) float64 { return v / 100.0 }, "scale")
	parseTrack(props["回転"], func(v float64) float64 { return v }, "rotation")
	parseTrack(props["透明度"], func(v float64) float64 { return 1.0 - v/100.0 }, "opacity")
}

func decodeShiftJISOrUTF8(raw []byte) string {
	// Strip UTF-8 BOM if present
	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	if utf8.Valid(raw) {
		return string(raw)
	}
	decoded, _, err := transform.Bytes(japanese.ShiftJIS.NewDecoder(), raw)
	if err != nil {
		return string(raw)
	}
	return string(decoded)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
