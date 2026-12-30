package engine

// NewEmptyProject builds a clean empty project with one empty Composition (no pre-populated demo clips).
func NewEmptyProject(name, compName string, w, h int, fps float64, dur int, stackTop bool) *Project {
	if name == "" {
		name = "Untitled Project"
	}
	if compName == "" {
		compName = "Main Comp"
	}
	if w <= 0 {
		w = 1920
	}
	if h <= 0 {
		h = 1080
	}
	if fps <= 0 {
		fps = 60
	}
	if dur <= 0 {
		dur = 300
	}
	g := &NodeGraph{
		Nodes: []*Node{
			{
				ID: "node-blend", Title: "Alpha Over", Kind: NodeBlendMode, X: 356, Y: 108, Width: 144, WorkerStatus: WorkerHealthy,
				Inputs:  []NodePort{{ID: "a", Name: "Image", Type: "rgba"}, {ID: "vec", Name: "Vector", Type: "vector"}},
				Outputs: []NodePort{{ID: "out", Name: "Image", Type: "rgba"}},
			},
			{
				ID: "node-out", Title: "Composite Out", Kind: NodeMasterOutput, X: 540, Y: 108, Width: 144, WorkerStatus: WorkerHealthy,
				Inputs: []NodePort{{ID: "in", Name: "Image", Type: "rgba"}},
			},
		},
		Edges: []Edge{
			{ID: "e-out", FromNodeID: "node-blend", FromPortID: "out", ToNodeID: "node-out", ToPortID: "in"},
		},
	}
	sc := &Scene{
		ID:             "comp-main",
		Name:           compName,
		Width:          w,
		Height:         h,
		FPS:            fps,
		DurationFrames: dur,
		ShutterAngle:   180,
		ShutterSamples: 4,
		Graph:          g,
	}
	return &Project{
		Name:           name,
		Width:          w,
		Height:         h,
		FPS:            fps,
		DurationFrames: dur,
		StackTopFirst:  stackTop,
		ShutterAngle:   180,
		ShutterSamples: 4,
		ActiveCompID:   sc.ID,
		Scene:          sc,
		Comps:          []*Scene{sc},
	}
}

// NewDemoProject builds a clean starter motion graphics + VJ project
// with 5 non-overlapping layers, keyframed animation curves, and a compact
// DAG patch graph positioned to fit cleanly inside the Patch viewport.
func NewDemoProject() *Project {
	layers := []Layer{
		{ID: "layer-0", Name: "Backdrop", Index: 0},
		{ID: "layer-1", Name: "Orbital Ring", Index: 1},
		{ID: "layer-2", Name: "Grid Frame", Index: 2},
		{ID: "layer-3", Name: "Audio Spectrum", Index: 3},
		{ID: "layer-4", Name: "Post & Plugins", Index: 4},
	}

	clips := []*Clip{
		{
			ID:         "clip-bg",
			Name:       "Studio Backdrop",
			Kind:       ClipKindSolid,
			LayerIndex: 0,
			StartFrame: 0,
			Duration:   300,
			Blend:      BlendNormal,
			ColorR:     0.12, ColorG: 0.14, ColorB: 0.17,
			NodeID:  "node-bg",
			Enabled: true,
			Params: []ParamSpec{
				{Key: "opacity", Label: "Opacity", Unit: "", Value: 1.0, Default: 1.0, Min: 0, Max: 1, Step: 0.01},
				{Key: "param_a", Label: "Vignette", Unit: "", Value: 0.72, Default: 0.72, Min: 0, Max: 1, Step: 0.01},
			},
		},
		{
			ID:         "clip-ring",
			Name:       "Orbital Ring",
			Kind:       ClipKindShape,
			LayerIndex: 1,
			StartFrame: 0,
			Duration:   300,
			Blend:      BlendAdd,
			ColorR:     0.38, ColorG: 0.80, ColorB: 1.0, // Fluent Cyan-Blue Accent
			NodeID:  "node-ring",
			Enabled: true,
			Shape: &ShapeProps{
				Kind: "ring", FillEnabled: false, StrokeEnabled: true, StrokeWidth: 7,
				StrokeR: 0.38, StrokeG: 0.80, StrokeB: 1.0,
				CornerRadius: 0.15, Points: 6, InnerRatio: 0.5, TrimStart: 0, TrimEnd: 100,
			},
			Params: []ParamSpec{
				{
					Key: "pos_x", Label: "Position X", Unit: "", Value: 0, Default: 0, Min: -1, Max: 1, Step: 0.01,
					Keyframes: []Keyframe{
						{Frame: 0, Value: -0.22, Easing: EasingEaseInOut},
						{Frame: 150, Value: 0.22, Easing: EasingEaseInOut},
						{Frame: 300, Value: -0.22, Easing: EasingLinear},
					},
				},
				{Key: "pos_y", Label: "Position Y", Unit: "", Value: 0, Default: 0, Min: -1, Max: 1, Step: 0.01},
				{
					Key: "scale", Label: "Scale", Unit: "×", Value: 1.0, Default: 1.0, Min: 0.1, Max: 3.0, Step: 0.02,
					Keyframes: []Keyframe{
						{Frame: 0, Value: 0.85, Easing: EasingBezier, Bezier: CubicBezier{0.22, 1, 0.36, 1}},
						{Frame: 150, Value: 1.25, Easing: EasingEaseInOut},
						{Frame: 300, Value: 0.85, Easing: EasingLinear},
					},
				},
				{
					Key: "rotation", Label: "Rotation", Unit: "°", Value: 0, Default: 0, Min: -360, Max: 360, Step: 1.0,
					Keyframes: []Keyframe{
						{Frame: 0, Value: 0, Easing: EasingLinear},
						{Frame: 300, Value: 360, Easing: EasingLinear},
					},
				},
				{Key: "opacity", Label: "Opacity", Unit: "", Value: 0.95, Default: 0.95, Min: 0, Max: 1, Step: 0.01},
				{Key: "param_a", Label: "Stroke", Unit: "", Value: 0.18, Default: 0.18, Min: 0.02, Max: 1.0, Step: 0.01},
				{Key: "param_b", Label: "Shape", Unit: "", Value: 0, Default: 0, Min: 0, Max: 2, Step: 1},
			},
		},
		{
			ID:         "clip-frame",
			Name:       "Grid Frame",
			Kind:       ClipKindShape,
			LayerIndex: 2,
			StartFrame: 30,
			Duration:   240,
			Blend:      BlendScreen,
			ColorR:     0.86, ColorG: 0.91, ColorB: 0.98,
			NodeID:  "node-frame",
			Enabled: true,
			Shape: &ShapeProps{
				Kind: "rect", FillEnabled: false, StrokeEnabled: true, StrokeWidth: 4,
				StrokeR: 0.86, StrokeG: 0.91, StrokeB: 0.98,
				CornerRadius: 0.12, Points: 4, InnerRatio: 0.5, TrimStart: 0, TrimEnd: 100,
			},
			Params: []ParamSpec{
				{Key: "pos_x", Label: "Position X", Unit: "", Value: 0, Default: 0, Min: -1, Max: 1, Step: 0.01},
				{Key: "pos_y", Label: "Position Y", Unit: "", Value: 0, Default: 0, Min: -1, Max: 1, Step: 0.01},
				{Key: "scale", Label: "Scale", Unit: "×", Value: 1.15, Default: 1.15, Min: 0.1, Max: 3.0, Step: 0.02},
				{
					Key: "rotation", Label: "Rotation", Unit: "°", Value: 45, Default: 45, Min: -360, Max: 360, Step: 1.0,
					Keyframes: []Keyframe{
						{Frame: 0, Value: 0, Easing: EasingEaseInOut},
						{Frame: 120, Value: 90, Easing: EasingEaseInOut},
						{Frame: 240, Value: 0, Easing: EasingLinear},
					},
				},
				{Key: "opacity", Label: "Opacity", Unit: "", Value: 0.55, Default: 0.55, Min: 0, Max: 1, Step: 0.01},
				{Key: "param_a", Label: "Stroke", Unit: "", Value: 0.08, Default: 0.08, Min: 0.02, Max: 1.0, Step: 0.01},
				{Key: "param_b", Label: "Shape", Unit: "", Value: 1, Default: 1, Min: 0, Max: 2, Step: 1},
			},
		},
		{
			ID:         "clip-bars",
			Name:       "Audio Spectrum",
			Kind:       ClipKindMedia,
			LayerIndex: 3,
			StartFrame: 15,
			Duration:   270,
			Blend:      BlendAdd,
			ColorR:     0.64, ColorG: 0.85, ColorB: 0.98,
			NodeID:  "node-bars",
			Enabled: true,
			Params: []ParamSpec{
				{Key: "pos_x", Label: "Position X", Unit: "", Value: 0, Default: 0, Min: -1, Max: 1, Step: 0.01},
				{Key: "pos_y", Label: "Position Y", Unit: "", Value: 0, Default: 0, Min: -1, Max: 1, Step: 0.01},
				{Key: "scale", Label: "Scale", Unit: "×", Value: 0.92, Default: 0.92, Min: 0.2, Max: 2.0, Step: 0.02},
				{Key: "opacity", Label: "Opacity", Unit: "", Value: 0.48, Default: 0.48, Min: 0, Max: 1, Step: 0.01},
				{Key: "param_a", Label: "Density", Unit: "", Value: 0.55, Default: 0.55, Min: 0, Max: 1, Step: 0.02},
				{Key: "param_b", Label: "Tempo", Unit: "Hz", Value: 0.65, Default: 0.65, Min: 0, Max: 3, Step: 0.05},
			},
		},
		{
			ID:         "clip-shader",
			Name:       "Chromatic Scanlines",
			Kind:       ClipKindShader,
			LayerIndex: 4,
			StartFrame: 0,
			Duration:   150,
			Blend:      BlendNormal,
			ColorR:     0.78, ColorG: 0.82, ColorB: 0.90,
			NodeID:  "node-shader",
			Enabled: true,
			Params: []ParamSpec{
				{Key: "scale", Label: "Intensity", Unit: "×", Value: 1.0, Default: 1.0, Min: 0, Max: 3, Step: 0.05},
				{Key: "opacity", Label: "Mix", Unit: "", Value: 0.85, Default: 0.85, Min: 0, Max: 1, Step: 0.01},
				{Key: "param_a", Label: "RGB Shift", Unit: "px", Value: 0.35, Default: 0.35, Min: 0, Max: 1, Step: 0.02},
				{Key: "param_b", Label: "Scanlines", Unit: "", Value: 0.40, Default: 0.40, Min: 0, Max: 1, Step: 0.02},
				{Key: "param_c", Label: "Vignette", Unit: "", Value: 0.45, Default: 0.45, Min: 0, Max: 1, Step: 0.02},
			},
		},
		{
			ID:         "clip-aexlo",
			Name:       "Glow.aex (aex-helper)",
			Kind:       ClipKindPlugin,
			LayerIndex: 4,
			StartFrame: 155,
			Duration:   145,
			Blend:      BlendAdd,
			ColorR:     0.98, ColorG: 0.62, ColorB: 0.28,
			NodeID:  "node-aexlo",
			Enabled: true,
			Params: []ParamSpec{
				{Key: "opacity", Label: "Wet Mix", Unit: "", Value: 0.60, Default: 0.60, Min: 0, Max: 1, Step: 0.01},
				{Key: "param_a", Label: "Bloom Gain", Unit: "", Value: 0.55, Default: 0.55, Min: 0, Max: 1, Step: 0.02},
			},
		},
	}

	// Live vvvv/TiXL Signal + Compositing DAG (LFO & BeatClock actively modulate Orbital Ring & Frame!).
	graph := &NodeGraph{
		Nodes: []*Node{
			{
				ID: "node-lfo", Title: "LFO Oscillator", Kind: NodeLFO,
				X: 16, Y: 18, Width: 140, WorkerStatus: WorkerHealthy,
				Outputs: []NodePort{{ID: "out", Name: "Value", Type: "float"}},
				Params: []ParamSpec{
					{Key: "freq", Label: "Freq", Unit: "Hz", Value: 0.80, Default: 0.80, Min: 0.05, Max: 8.0, Step: 0.05},
					{Key: "amp", Label: "Amp", Unit: "", Value: 0.18, Default: 0.18, Min: 0, Max: 1.5, Step: 0.02},
					{Key: "offset", Label: "Offset", Unit: "", Value: 0.0, Default: 0.0, Min: -1, Max: 1, Step: 0.02},
					{Key: "wave", Label: "Wave", Unit: "", Value: 0, Default: 0, Min: 0, Max: 3, Step: 1},
				},
			},
			{
				ID: "node-beat", Title: "Beat Clock (VJ)", Kind: NodeBeatClock,
				X: 16, Y: 158, Width: 140, WorkerStatus: WorkerHealthy,
				Outputs: []NodePort{{ID: "out", Name: "Pulse", Type: "float"}},
				Params: []ParamSpec{
					{Key: "bpm", Label: "BPM", Unit: "", Value: 120, Default: 120, Min: 40, Max: 240, Step: 1},
				},
			},
			{
				ID: "node-bg", Title: "Solid Backdrop", Kind: NodeSolidColor,
				X: 182, Y: 12, Width: 132, ClipID: "clip-bg", WorkerStatus: WorkerHealthy,
				Outputs: []NodePort{{ID: "out", Name: "Image", Type: "rgba"}},
			},
			{
				ID: "node-ring", Title: "Orbital Ring", Kind: NodeShapeGen,
				X: 182, Y: 82, Width: 132, ClipID: "clip-ring", WorkerStatus: WorkerHealthy,
				Inputs: []NodePort{
					{ID: "scale", Name: "Scale", Type: "float"},
					{ID: "rotation", Name: "Angle", Type: "float"},
				},
				Outputs: []NodePort{{ID: "out", Name: "Vector", Type: "vector"}},
			},
			{
				ID: "node-frame", Title: "Grid Frame", Kind: NodeTransform2D,
				X: 182, Y: 174, Width: 132, ClipID: "clip-frame", WorkerStatus: WorkerHealthy,
				Inputs:  []NodePort{{ID: "rotation", Name: "Angle", Type: "float"}},
				Outputs: []NodePort{{ID: "out", Name: "Vector", Type: "vector"}},
			},
			{
				ID: "node-bars", Title: "Audio Spectrum", Kind: NodeMediaInput,
				X: 182, Y: 254, Width: 132, ClipID: "clip-bars", WorkerStatus: WorkerHealthy,
				Inputs:  []NodePort{{ID: "scale", Name: "Boost", Type: "float"}},
				Outputs: []NodePort{{ID: "out", Name: "Image", Type: "rgba"}},
			},
			{
				ID: "node-blend", Title: "Alpha Over", Kind: NodeBlendMode,
				X: 344, Y: 106, Width: 118, WorkerStatus: WorkerHealthy,
				Inputs: []NodePort{
					{ID: "a", Name: "Image", Type: "rgba"},
					{ID: "vec", Name: "Vector", Type: "vector"},
				},
				Outputs: []NodePort{{ID: "out", Name: "Image", Type: "rgba"}},
			},
			{
				ID: "node-shader", Title: "Chromatic FX", Kind: NodeBasicShader,
				X: 486, Y: 112, Width: 122, ClipID: "clip-shader", WorkerStatus: WorkerHealthy,
				Inputs:  []NodePort{{ID: "in", Name: "Image", Type: "rgba"}},
				Outputs: []NodePort{{ID: "out", Name: "Image", Type: "rgba"}},
			},
			{
				ID: "node-aexlo", Title: "Glow.aex", Kind: NodePluginWorker,
				X: 632, Y: 102, Width: 126, ClipID: "clip-aexlo",
				PluginBinary: "aex-helper", WorkerStatus: WorkerHealthy,
				Inputs:  []NodePort{{ID: "in", Name: "Image", Type: "rgba"}},
				Outputs: []NodePort{{ID: "out", Name: "Image", Type: "rgba"}},
			},
			{
				ID: "node-out", Title: "Composite Out", Kind: NodeMasterOutput,
				X: 782, Y: 112, Width: 120, WorkerStatus: WorkerHealthy,
				Inputs: []NodePort{{ID: "in", Name: "Image", Type: "rgba"}},
			},
		},
		Edges: []Edge{
			{ID: "e0", FromNodeID: "node-lfo", FromPortID: "out", ToNodeID: "node-ring", ToPortID: "scale"},
			{ID: "e0b", FromNodeID: "node-beat", FromPortID: "out", ToNodeID: "node-bars", ToPortID: "scale"},
			{ID: "e1", FromNodeID: "node-bg", FromPortID: "out", ToNodeID: "node-blend", ToPortID: "a"},
			{ID: "e2", FromNodeID: "node-ring", FromPortID: "out", ToNodeID: "node-blend", ToPortID: "vec"},
			{ID: "e3", FromNodeID: "node-frame", FromPortID: "out", ToNodeID: "node-blend", ToPortID: "vec"},
			{ID: "e4", FromNodeID: "node-bars", FromPortID: "out", ToNodeID: "node-blend", ToPortID: "a"},
			{ID: "e5", FromNodeID: "node-blend", FromPortID: "out", ToNodeID: "node-shader", ToPortID: "in"},
			{ID: "e6", FromNodeID: "node-shader", FromPortID: "out", ToNodeID: "node-aexlo", ToPortID: "in"},
			{ID: "e7", FromNodeID: "node-aexlo", FromPortID: "out", ToNodeID: "node-out", ToPortID: "in"},
		},
	}

	return &Project{
		Name:           "Motion Study 01",
		Width:          640,
		Height:         360,
		FPS:            60,
		DurationFrames: 300,
		Scene: &Scene{
			ID:     "scene-main",
			Name:   "Main Composition",
			Layers: layers,
			Clips:  clips,
			Graph:  graph,
		},
	}
}
