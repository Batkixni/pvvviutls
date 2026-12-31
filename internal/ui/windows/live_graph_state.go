package windows

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"avvvi/internal/engine"
	"avvvi/internal/graph"
	"avvvi/internal/param"
)

// initLiveGraph initializes the unified TOP/CHOP Live DAG, Runtime, and LiveChannelBus on StudioState.
func (st *StudioState) initLiveGraph() {
	if st.LiveBus == nil {
		st.LiveBus = graph.NewLiveChannelBus()
	}
	if st.LiveGraph == nil {
		st.LiveGraph = graph.NewDAG()
		st.Project.RLock()
		sc := st.Project.Scene
		st.Project.RUnlock()
		out := graph.NewOutTOP("live-out", "Master Out")
		out.X, out.Y = 390, 80
		_ = st.LiveGraph.AddNode(out)
		if sc != nil {
			comp := graph.NewCompTOP("live-comp-main", sc.Name, sc.ID, sc)
			comp.X, comp.Y = 60, 80
			_ = st.LiveGraph.AddNode(comp)
			_ = st.LiveGraph.Connect(graph.Edge{
				FromNodeID: comp.ID, FromPortID: "out",
				ToNodeID: out.ID, ToPortID: "in",
			})
		}
		lfo := graph.NewLFOCHOP("live-lfo-1", "PulseLFO")
		lfo.X, lfo.Y = 60, 260
		_ = st.LiveGraph.AddNode(lfo)
	}
	if st.LiveRuntime == nil {
		st.LiveRuntime = graph.NewRuntime(st.Project, st.Evaluator, st.LiveBus)
		st.LiveRuntime.SetOnShaderReload(func(path string, err error) {
			if st.Manager != nil {
				st.Manager.RunOnMainAsync(func() {
					if err != nil {
						st.StatusSig.Set("Shader error: " + filepath.Base(path))
					} else {
						st.StatusSig.Set("Hot-reloaded shader: " + filepath.Base(path))
					}
					st.GraphRevSig.Update(func(v int) int { return v + 1 })
					st.RenderLiveGraphNow()
				})
			}
		})
	}
}

// resetLiveGraphForProject rebuilds the default Live TOP/CHOP network when a new project is created or opened.
func (st *StudioState) resetLiveGraphForProject() {
	if st.LiveRuntime != nil {
		st.LiveRuntime.Close()
	}
	st.LiveGraph = nil
	st.LiveRuntime = nil
	if st.SelectedLiveNodeSig != nil {
		st.SelectedLiveNodeSig.Set("")
	}
	st.initLiveGraph()
	st.LoadProjectionMappingFromProject()
}

// ListBundledShaders discovers compiling .hlsl, .isf, and .fs shaders in the workspace shaders/ folder.
func ListBundledShaders() []string {
	candidates := []string{"shaders"}
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), "shaders"))
	}
	seen := map[string]bool{}
	var out []string
	for _, dir := range candidates {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(e.Name()))
			if ext != ".hlsl" && ext != ".isf" && ext != ".fs" {
				continue
			}
			full := filepath.Join(dir, e.Name())
			abs, _ := filepath.Abs(full)
			if abs == "" {
				abs = full
			}
			if !seen[abs] {
				seen[abs] = true
				out = append(out, full)
			}
		}
	}
	sort.Strings(out)
	return out
}

// SelectLiveNode selects a unified TOP/CHOP node in Node Editor and opens its parameters/overrides in Inspector.
func (st *StudioState) SelectLiveNode(nodeID string) {
	if st.SelectedLiveNodeSig != nil {
		st.SelectedLiveNodeSig.Set(nodeID)
	}
	if nodeID != "" && st.InspectNodeOnlySig != nil {
		st.InspectNodeOnlySig.Set("")
	}
}

// SyncAllCompTOPs synchronizes every CompTOP node's Schema and dynamic Media TOP input pins
// with its source Composition's ExposedParams.
func (st *StudioState) SyncAllCompTOPs() {
	if st.LiveGraph == nil {
		return
	}
	st.Project.RLock()
	for _, n := range st.LiveGraph.Nodes {
		if n.Kind == graph.KindCompTOP {
			sc := st.Project.Scene
			if n.CompID != "" {
				if found := st.Project.CompByID(n.CompID); found != nil {
					sc = found
				}
			}
			if sc != nil {
				graph.SyncCompTOPPins(n, sc)
			}
		}
	}
	st.Project.RUnlock()
	st.GraphRevSig.Update(func(v int) int { return v + 1 })
}

// RenderLiveGraphNow evaluates the unified LiveGraph and pushes the OutTOP result straight to Preview!
func (st *StudioState) RenderLiveGraphNow() {
	if st.LiveGraph == nil || st.LiveRuntime == nil {
		return
	}
	proxy := st.ProxyScaleSig.Peek()
	pw, ph := st.proxyDims(proxy)
	snap := st.MasterClock.Snapshot()
	evalCtx := engine.EvalContext{
		Frame:       st.FrameSig.Peek(),
		TimeSeconds: snap.TimeSeconds,
		FPS:         st.Project.FPS,
		Width:       pw,
		Height:      ph,
		Clock:       &snap,
	}
	if err := st.LiveRuntime.EvaluateAll(st.LiveGraph, evalCtx); err != nil {
		return
	}
	var outFB *engine.FrameBuffer
	for _, n := range st.LiveGraph.Nodes {
		if n.Kind == graph.KindOutTOP {
			if res, ok := st.LiveGraph.CachedResult(n.ID); ok && res.TOP != nil {
				outFB = res.TOP
				break
			}
		}
	}
	if outFB == nil {
		if sel := st.SelectedLiveNodeSig.Peek(); sel != "" {
			if res, ok := st.LiveGraph.CachedResult(sel); ok && res.TOP != nil {
				outFB = res.TOP
			}
		}
	}
	if outFB != nil && outFB.Width > 0 && outFB.Height > 0 && len(outFB.Pixels) >= outFB.Width*outFB.Height*4 {
		dst := st.ensurePreviewRGBA(outFB.Width, outFB.Height)
		copy(dst, outFB.Pixels[:outFB.Width*outFB.Height*4])
		st.previewBitmap.Update(st.previewRGBA)
		st.RefreshProjectionOutput()
		st.PreviewRevSig.Update(func(v int) int { return v + 1 })
	}
}

// IsClipPropExposed reports whether (clipID, propKey) is exposed on the active Comp's ExposedParams.
func (st *StudioState) IsClipPropExposed(clipID, propKey string) bool {
	st.Project.RLock()
	defer st.Project.RUnlock()
	if st.Project.Scene == nil {
		return false
	}
	for _, ep := range st.Project.Scene.ExposedParams {
		if ep.ClipID == clipID && ep.PropKey == propKey {
			return true
		}
	}
	return false
}

// ToggleExposeClipPropToLive exposes or unexposes a layer property onto Comp.ExposedParams
// using the unified ParamSchema, and automatically syncs all CompTOP dynamic pins in LiveGraph.
func (st *StudioState) ToggleExposeClipPropToLive(clipID, propKey, label string, kind param.Kind) bool {
	if clipID == "" || propKey == "" {
		return false
	}
	if !kind.Valid() {
		kind = param.KindFloat
	}
	st.PushUndo()
	st.Project.Lock()
	sc := st.Project.Scene
	if sc == nil {
		st.Project.Unlock()
		return false
	}
	// If already exposed, unexpose cleanly.
	for i, ep := range sc.ExposedParams {
		if ep.ClipID == clipID && ep.PropKey == propKey {
			sc.ExposedParams = append(sc.ExposedParams[:i], sc.ExposedParams[i+1:]...)
			st.Project.Unlock()
			st.syncCompTOPsForScene(sc)
			st.EffectsRevSig.Update(func(v int) int { return v + 1 })
			st.GraphRevSig.Update(func(v int) int { return v + 1 })
			st.StatusSig.Set("Unexposed " + ep.Descriptor.Name)
			st.MarkDirty()
			return false
		}
	}

	cl := st.Project.ClipByID(clipID)
	if cl == nil {
		st.Project.Unlock()
		return false
	}
	if label == "" {
		label = cl.Name + " " + propKey
	}
	expID := strings.ToLower(strings.NewReplacer(" ", "_", ":", "_", ".", "_").Replace(clipID + "_" + propKey))
	var defVal param.Value
	switch kind {
	case param.KindString:
		txt := cl.TextContent
		if cl.Text != nil {
			txt = cl.Text.Content
		}
		defVal = param.StringValue(txt)
	case param.KindColor:
		defVal = param.ColorValue(cl.ColorR, cl.ColorG, cl.ColorB, 1.0)
	case param.KindMedia:
		defVal = param.MediaValue(cl.AssetID)
	case param.KindTrigger:
		defVal = param.TriggerValue(0)
	default:
		v := 0.0
		if p := cl.Param(propKey); p != nil {
			v = p.Value
		}
		defVal = param.FloatValue(v)
	}

	sc.ExposedParams = append(sc.ExposedParams, engine.ExposedParam{
		ID:      expID,
		ClipID:  clipID,
		PropKey: propKey,
		Descriptor: param.Descriptor{
			ID:      expID,
			Name:    label,
			Kind:    kind,
			Default: defVal,
		},
	})
	st.Project.Unlock()

	st.syncCompTOPsForScene(sc)
	st.EffectsRevSig.Update(func(v int) int { return v + 1 })
	st.GraphRevSig.Update(func(v int) int { return v + 1 })
	st.StatusSig.Set("Exposed to Live: " + label)
	st.MarkDirty()
	return true
}

func (st *StudioState) syncCompTOPsForScene(sc *engine.Scene) {
	if st.LiveGraph == nil || sc == nil {
		return
	}
	for _, n := range st.LiveGraph.Nodes {
		if n.Kind == graph.KindCompTOP && (n.CompID == sc.ID || n.CompID == "") {
			graph.SyncCompTOPPins(n, sc)
		}
	}
}

// AddSubPatchToClip attaches or toggles a local Studio Sub-Patch node graph on a single layer
// without forcing 1:1 synchronization of all Timeline layers into the global Live Patch.
func (st *StudioState) AddSubPatchToClip(clipID string) bool {
	clipID = st.resolveEffectTargetClip(clipID)
	if clipID == "" {
		return false
	}
	st.PushUndo()
	st.Project.Lock()
	cl := st.Project.ClipByID(clipID)
	if cl == nil {
		st.Project.Unlock()
		return false
	}
	if cl.SubPatch == nil {
		cl.SubPatch = &engine.NodeGraph{
			Nodes: []*engine.Node{
				{
					ID: "sp-grade", Title: "Sub-Patch Color", Kind: engine.NodeColorGrade, X: 60, Y: 60, Width: 144, WorkerStatus: engine.WorkerHealthy,
					Inputs:  []engine.NodePort{{ID: "in", Name: "Image", Type: "rgba"}},
					Outputs: []engine.NodePort{{ID: "out", Name: "Image", Type: "rgba"}},
					Params: []engine.ParamSpec{
						{Key: "exposure", Label: "Exposure", Value: 1.05, Default: 1.0, Min: 0.1, Max: 3, Step: 0.02},
						{Key: "contrast", Label: "Contrast", Value: 1.08, Default: 1.0, Min: 0.1, Max: 3, Step: 0.02},
						{Key: "saturation", Label: "Saturation", Value: 1.15, Default: 1.0, Min: 0, Max: 3, Step: 0.02},
					},
				},
				{
					ID: "sp-glow", Title: "Sub-Patch Glow", Kind: engine.NodeGlow, X: 240, Y: 60, Width: 144, WorkerStatus: engine.WorkerHealthy,
					Inputs:  []engine.NodePort{{ID: "in", Name: "Image", Type: "rgba"}},
					Outputs: []engine.NodePort{{ID: "out", Name: "Image", Type: "rgba"}},
					Params: []engine.ParamSpec{
						{Key: "threshold", Label: "Threshold", Value: 0.55, Default: 0.55, Min: 0, Max: 1, Step: 0.01},
						{Key: "intensity", Label: "Intensity", Value: 0.65, Default: 0.65, Min: 0, Max: 3, Step: 0.05},
						{Key: "radius", Label: "Radius", Value: 6, Default: 6, Min: 1, Max: 24, Step: 1},
					},
				},
			},
			Edges: []engine.Edge{
				{ID: "sp-e1", FromNodeID: "sp-grade", FromPortID: "out", ToNodeID: "sp-glow", ToPortID: "in"},
			},
		}
		st.StatusSig.Set("Attached Sub-Patch to " + cl.Name)
	} else {
		cl.SubPatch = nil
		st.StatusSig.Set("Removed Sub-Patch from " + cl.Name)
	}
	st.Project.Unlock()
	st.EffectsRevSig.Update(func(v int) int { return v + 1 })
	st.MarkDirty()
	return true
}

// AddLiveBridgeNode adds a Phase 2 TOP/CHOP bridge node (CompTOP, CompositeTOP, TransformTOP,
// AudioFFTCHOP, LFOCHOP, OSCMIDICHOP, DataCHOP) to StudioState.LiveGraph.
func (st *StudioState) AddLiveBridgeNode(kind graph.NodeKind, name, compID string) (*graph.Node, error) {
	st.initLiveGraph()
	st.nextID++
	id := fmt.Sprintf("live-%d", st.nextID)
	if name == "" {
		name = string(kind)
	}
	var nd *graph.Node
	switch kind {
	case graph.KindCompTOP:
		st.Project.RLock()
		sc := st.Project.Scene
		if compID != "" {
			if found := st.Project.CompByID(compID); found != nil {
				sc = found
			}
		}
		if sc != nil && compID == "" {
			compID = sc.ID
		}
		st.Project.RUnlock()
		nd = graph.NewCompTOP(id, name, compID, sc)
	case graph.KindCompositeTOP:
		nd = graph.NewCompositeTOP(id, name)
	case graph.KindTransformTOP:
		nd = graph.NewTransformTOP(id, name)
	case graph.KindFeedbackTOP:
		nd = graph.NewFeedbackTOP(id, name)
	case graph.KindWarpTOP:
		nd = graph.NewWarpTOP(id, name)
	case graph.KindSpoutOutTOP:
		nd = graph.NewSpoutOutTOP(id, name, compID)
	case graph.KindSpoutInTOP:
		nd = graph.NewSpoutInTOP(id, name, compID)
	case graph.KindShaderTOP:
		nd = graph.NewShaderTOP(id, name, compID)
	case graph.KindAudioFFTCHOP:
		nd = graph.NewAudioFFTCHOP(id, name)
	case graph.KindLFOCHOP:
		nd = graph.NewLFOCHOP(id, name)
	case graph.KindOSCMIDICHOP:
		nd = graph.NewOSCMIDICHOP(id, name, 9000)
	case graph.KindDataCHOP:
		nd = graph.NewDataCHOP(id, name)
	case graph.KindOutTOP:
		nd = graph.NewOutTOP(id, name)
	default:
		return nil, fmt.Errorf("unsupported live node kind: %s", kind)
	}
	// Stagger node coordinates nicely so newly added nodes never overlap on the canvas.
	count := len(st.LiveGraph.Nodes)
	nd.X = float64(60 + (count%4)*210)
	nd.Y = float64(70 + (count/4)*140)
	if err := st.LiveGraph.AddNode(nd); err != nil {
		return nil, err
	}
	st.GraphRevSig.Update(func(v int) int { return v + 1 })
	st.StatusSig.Set("Added Live node: " + nd.Name)
	return nd, nil
}

// PackageActiveCompAsRig exports the active Composition + its ExposedParams as a portable `.pvv-rig` bundle.
func (st *StudioState) PackageActiveCompAsRig(path, rigName string) error {
	st.Project.RLock()
	sc := st.Project.Scene
	st.Project.RUnlock()
	if sc == nil {
		return fmt.Errorf("no active composition")
	}
	if rigName == "" {
		rigName = sc.Name + " Rig"
	}
	sub := graph.NewDAG()
	compNode := graph.NewCompTOP("rig-comp", sc.Name, sc.ID, sc)
	_ = sub.AddNode(compNode)
	bindings := make([]graph.RigParamBinding, 0, len(sc.ExposedParams))
	for _, ep := range sc.ExposedParams {
		bindings = append(bindings, graph.RigParamBinding{
			ExposedID:  ep.ID,
			NodeID:     "rig-comp",
			TargetKey:  ep.ID,
			IsOverride: true,
		})
	}
	bundle, err := graph.PackageRig("rig-"+sc.ID, rigName, "rig-comp", sub, []*engine.Scene{sc}, compNode.Schema, bindings)
	if err != nil {
		return err
	}
	if err := graph.SaveRigFile(path, bundle); err != nil {
		return err
	}
	st.StatusSig.Set("Packaged Rig: " + rigName)
	return nil
}

// ImportRigFile loads a `.pvv-rig` file into LiveGraph as a single black-box RigNode.
func (st *StudioState) ImportRigFile(path string) (*graph.Node, error) {
	st.initLiveGraph()
	bundle, err := graph.LoadRigFile(path)
	if err != nil {
		return nil, err
	}
	st.nextID++
	nodeID := fmt.Sprintf("rig-%d", st.nextID)
	nd := bundle.InstantiateNode(nodeID)
	if err := st.LiveGraph.AddNode(nd); err != nil {
		return nil, err
	}
	st.GraphRevSig.Update(func(v int) int { return v + 1 })
	st.StatusSig.Set("Imported Rig: " + bundle.Name)
	return nd, nil
}
