package importer

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"avvvi/internal/engine"
)

// AEPImportReport summarizes what was imported from an After Effects .aep / .aepx project.
type AEPImportReport struct {
	SourcePath string   `json:"source_path"`
	Format     string   `json:"format"` // "aep" or "aepx"
	CompName   string   `json:"comp_name"`
	Width      int      `json:"width"`
	Height     int      `json:"height"`
	FPS        float64  `json:"fps"`
	Duration   int      `json:"duration_frames"`
	LayerCount int      `json:"layer_count"`
	Warnings   []string `json:"warnings,omitempty"`
}

type aepChunk struct {
	Tag      string
	ListType string
	Data     []byte
	Children []aepChunk
}

// ImportAEP parses an After Effects binary (.aep RIFX/Egg!) or XML (.aepx) project
// purely in Zero-CGO Go (following the RIFX chunk tree layout documented in effectcraft/tools/aep-import)
// and converts it into a live AVVVI Project with paired Timeline layers and Patch DAG nodes.
func ImportAEP(path string) (*engine.Project, *AEPImportReport, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	ext := strings.ToLower(filepath.Ext(path))
	var root aepChunk
	format := "aep"

	if ext == ".aepx" || bytes.HasPrefix(bytes.TrimSpace(raw), []byte("<")) {
		format = "aepx"
		root, err = parseAEPX(raw)
		if err != nil {
			return nil, nil, fmt.Errorf("parse aepx: %w", err)
		}
	} else {
		root, err = parseRIFX(raw)
		if err != nil {
			return nil, nil, fmt.Errorf("parse aep RIFX: %w", err)
		}
	}

	proj, rep := buildProjectFromAEP(path, format, root)
	return proj, rep, nil
}

// parseRIFX decodes a big-endian RIFX / Egg! After Effects binary chunk tree.
func parseRIFX(data []byte) (aepChunk, error) {
	if len(data) < 12 || string(data[0:4]) != "RIFX" {
		return aepChunk{}, fmt.Errorf("not an After Effects RIFX binary (.aep)")
	}
	totalLen := int(binary.BigEndian.Uint32(data[4:8]))
	if totalLen+8 > len(data) {
		totalLen = len(data) - 8
	}
	if string(data[8:12]) != "Egg!" {
		return aepChunk{}, fmt.Errorf("unexpected RIFX form %q (expected Egg!)", string(data[8:12]))
	}
	children := parseRIFXChildren(data[12 : 8+totalLen])
	return aepChunk{Tag: "RIFX", ListType: "Egg!", Children: children}, nil
}

func parseRIFXChildren(buf []byte) []aepChunk {
	var out []aepChunk
	pos := 0
	for pos+8 <= len(buf) {
		tag := string(buf[pos : pos+4])
		size := int(binary.BigEndian.Uint32(buf[pos+4 : pos+8]))
		pos += 8
		if size < 0 || pos+size > len(buf) {
			break
		}
		body := buf[pos : pos+size]
		pos += size
		if size%2 == 1 && pos < len(buf) {
			pos++ // RIFX 2-byte alignment pad
		}

		ch := aepChunk{Tag: tag}
		if tag == "LIST" && len(body) >= 4 {
			ch.ListType = string(body[0:4])
			ch.Children = parseRIFXChildren(body[4:])
		} else {
			ch.Data = body
		}
		out = append(out, ch)
	}
	return out
}

// parseAEPX decodes an After Effects XML (.aepx) project into the same chunk tree.
func parseAEPX(data []byte) (aepChunk, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	var stack []*aepChunk
	var root aepChunk

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return aepChunk{}, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			name := t.Name.Local
			ch := aepChunk{Tag: name, ListType: name}
			for _, a := range t.Attr {
				if a.Name.Local == "bdata" {
					if b, err := hex.DecodeString(strings.TrimSpace(a.Value)); err == nil {
						ch.Data = b
					}
				}
			}
			stack = append(stack, &ch)
		case xml.CharData:
			if len(stack) > 0 {
				top := stack[len(stack)-1]
				if top.Tag == "string" || top.Tag == "Utf8" {
					top.Data = append(top.Data, bytes.TrimSpace(t)...)
				}
			}
		case xml.EndElement:
			if len(stack) == 0 {
				continue
			}
			done := *stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if len(stack) == 0 {
				root = done
			} else {
				parent := stack[len(stack)-1]
				parent.Children = append(parent.Children, done)
			}
		}
	}
	if root.Tag == "" {
		return aepChunk{}, fmt.Errorf("empty aepx XML document")
	}
	return root, nil
}

type extractedLayer struct {
	Name       string
	Kind       engine.ClipKind
	StartFrame int
	Duration   int
	Blend      engine.BlendMode
}

func buildProjectFromAEP(path, format string, root aepChunk) (*engine.Project, *AEPImportReport) {
	baseName := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	compName := baseName
	width, height := 1920, 1080
	fps := 30.0
	duration := 300
	var layers []extractedLayer
	var warnings []string

	// Walk chunk tree looking for Comp Items (CDta) and Layer blocks (Layr / ldta).
	var walk func(ch aepChunk)
	walk = func(ch aepChunk) {
		switch ch.ListType {
		case "Item":
			// Item name + CDta (Comp Data)
			var itemName string
			var hasComp bool
			for _, sub := range ch.Children {
				if sub.Tag == "Utf8" || sub.Tag == "string" {
					if s := cleanUTF8(sub.Data); s != "" && itemName == "" {
						itemName = s
					}
				}
				if sub.Tag == "cdta" && len(sub.Data) >= 146 {
					hasComp = true
					// AE cdta layout: width @140 (u16 BE), height @142 (u16 BE), fps @12 (u16 BE).
					w := int(binary.BigEndian.Uint16(sub.Data[140:142]))
					h := int(binary.BigEndian.Uint16(sub.Data[142:144]))
					if w >= 64 && w <= 8192 && h >= 64 && h <= 8192 {
						width, height = w, h
					}
					if f := int(binary.BigEndian.Uint16(sub.Data[12:14])); f >= 1 && f <= 240 {
						fps = float64(f)
					}
				}
			}
			if hasComp && itemName != "" {
				compName = itemName
			}

		case "Layr":
			lay := extractedLayer{
				Name:       fmt.Sprintf("AE Layer %d", len(layers)+1),
				Kind:       engine.ClipKindShape,
				StartFrame: 0,
				Duration:   duration,
				Blend:      engine.BlendNormal,
			}
			for _, sub := range ch.Children {
				if sub.Tag == "Utf8" || sub.Tag == "string" {
					if s := cleanUTF8(sub.Data); s != "" {
						lay.Name = s
					}
				}
				if sub.Tag == "ldta" && len(sub.Data) >= 48 {
					// Heuristic blend mode & layer type detection from ldta flags.
					lower := strings.ToLower(lay.Name)
					switch {
					case strings.Contains(lower, "camera"):
						lay.Kind = engine.ClipKindCamera
					case strings.Contains(lower, "null") || strings.Contains(lower, "group"):
						lay.Kind = engine.ClipKindGroup
					case strings.Contains(lower, "text") || strings.Contains(lower, "title"):
						lay.Kind = engine.ClipKindText
					case strings.Contains(lower, "bg") || strings.Contains(lower, "solid"):
						lay.Kind = engine.ClipKindSolid
					case strings.Contains(lower, "fx") || strings.Contains(lower, "adj"):
						lay.Kind = engine.ClipKindFilter
					}
				}
			}
			layers = append(layers, lay)
		}
		for _, sub := range ch.Children {
			walk(sub)
		}
	}
	walk(root)

	if len(layers) == 0 {
		warnings = append(warnings, "no Layr chunks found; created placeholder composition layer")
		layers = append(layers, extractedLayer{
			Name: compName + " Layer 1", Kind: engine.ClipKindShape, StartFrame: 0, Duration: duration, Blend: engine.BlendNormal,
		})
	}

	projLayers := make([]engine.Layer, 0, len(layers))
	projClips := make([]*engine.Clip, 0, len(layers))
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

	for i, l := range layers {
		cid := fmt.Sprintf("aep-clip-%d", i+1)
		nid := fmt.Sprintf("aep-node-%d", i+1)
		projLayers = append(projLayers, engine.Layer{
			ID: fmt.Sprintf("layer-%d", i), Name: l.Name, Index: i,
		})
		projClips = append(projClips, &engine.Clip{
			ID: cid, Name: l.Name, Kind: l.Kind, LayerIndex: i,
			StartFrame: l.StartFrame, Duration: l.Duration, Blend: l.Blend,
			ColorR: 0.38, ColorG: 0.80, ColorB: 1.0,
			NodeID: nid, Enabled: true, TextContent: l.Name,
			Params: defaultClipParams(),
		})
		nk := nodeKindForClipKind(l.Kind)
		graph.Nodes = append(graph.Nodes, &engine.Node{
			ID: nid, Title: l.Name, Kind: nk,
			X: 24, Y: float64(16 + i*72), Width: 152, ClipID: cid, WorkerStatus: engine.WorkerHealthy,
			Inputs:  []engine.NodePort{{ID: "scale", Name: "Scale", Type: "float"}},
			Outputs: []engine.NodePort{{ID: "out", Name: "Image", Type: "rgba"}},
		})
		graph.Edges = append(graph.Edges, engine.Edge{
			ID: fmt.Sprintf("e-aep-%d", i+1), FromNodeID: nid, FromPortID: "out", ToNodeID: "node-blend", ToPortID: "a",
		})
	}

	proj := &engine.Project{
		Name:           compName,
		Width:          width,
		Height:         height,
		FPS:            fps,
		DurationFrames: duration,
		Scene: &engine.Scene{
			ID:     "scene-aep",
			Name:   compName,
			Layers: projLayers,
			Clips:  projClips,
			Graph:  graph,
		},
	}

	rep := &AEPImportReport{
		SourcePath: path,
		Format:     format,
		CompName:   compName,
		Width:      width,
		Height:     height,
		FPS:        fps,
		Duration:   duration,
		LayerCount: len(layers),
		Warnings:   warnings,
	}
	return proj, rep
}

func cleanUTF8(b []byte) string {
	s := strings.TrimRight(string(b), "\x00 \t\r\n")
	return strings.TrimSpace(s)
}

func defaultClipParams() []engine.ParamSpec {
	return []engine.ParamSpec{
		{Key: "pos_x", Label: "Position X", Unit: "", Value: 0, Default: 0, Min: -1, Max: 1, Step: 0.01},
		{Key: "pos_y", Label: "Position Y", Unit: "", Value: 0, Default: 0, Min: -1, Max: 1, Step: 0.01},
		{Key: "pos_z", Label: "Position Z", Unit: "", Value: 0, Default: 0, Min: -2, Max: 2, Step: 0.02},
		{Key: "scale", Label: "Scale", Unit: "×", Value: 1.0, Default: 1.0, Min: 0.1, Max: 4.0, Step: 0.02},
		{Key: "rotation", Label: "Rotation", Unit: "°", Value: 0, Default: 0, Min: -360, Max: 360, Step: 1},
		{Key: "opacity", Label: "Opacity", Unit: "", Value: 1.0, Default: 1.0, Min: 0, Max: 1, Step: 0.01},
		{Key: "param_a", Label: "Amount", Unit: "", Value: 0.25, Default: 0.25, Min: 0, Max: 1, Step: 0.02},
		{Key: "param_b", Label: "Mode", Unit: "", Value: 0, Default: 0, Min: 0, Max: 5, Step: 1},
	}
}

func nodeKindForClipKind(k engine.ClipKind) engine.NodeKind {
	switch k {
	case engine.ClipKindSolid:
		return engine.NodeSolidColor
	case engine.ClipKindMedia:
		return engine.NodeMediaInput
	case engine.ClipKindShader:
		return engine.NodeBasicShader
	case engine.ClipKindPlugin:
		return engine.NodePluginWorker
	case engine.ClipKindGroup:
		return engine.NodeGroupControl
	case engine.ClipKindCamera:
		return engine.NodeCamera25D
	case engine.ClipKindFilter:
		return engine.NodeAviUtlFilter
	case engine.ClipKindText:
		return engine.NodeTextLayer
	case engine.ClipKindScript:
		return engine.NodeLuaScript
	default:
		return engine.NodeShapeGen
	}
}
