package graph

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"avvvi/internal/engine"
	"avvvi/internal/param"
)

// RigParamBinding maps a single exposed Rig parameter to an internal node's Param or Override.
type RigParamBinding struct {
	ExposedID  string `json:"exposed_id"`
	NodeID     string `json:"node_id"`
	TargetKey  string `json:"target_key"`
	IsOverride bool   `json:"is_override,omitempty"`
}

// RigBundle encapsulates a reusable subgraph + embedded Compositions as a black-box `.pvv-rig`
// package exposing ONLY its declared ParamSchema to Inspector, Live Graph, and Web Control Surface.
type RigBundle struct {
	Format       string            `json:"format"`
	Version      int               `json:"version"`
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	OutputNodeID string            `json:"output_node_id"`
	Schema       param.Schema      `json:"schema"`
	Bindings     []RigParamBinding `json:"bindings,omitempty"`
	Graph        *DAG              `json:"graph"`
	Comps        []*engine.Scene   `json:"comps,omitempty"`
}

// PackageRig builds a portable self-contained RigBundle from a subgraph and referenced Compositions.
func PackageRig(id, name, outputNodeID string, subGraph *DAG, comps []*engine.Scene, exposed param.Schema, bindings []RigParamBinding) (*RigBundle, error) {
	if subGraph == nil {
		return nil, fmt.Errorf("rig requires non-nil graph")
	}
	if _, err := subGraph.TopologicalOrder(); err != nil {
		return nil, fmt.Errorf("rig graph invalid: %w", err)
	}
	if err := exposed.Validate(); err != nil {
		return nil, fmt.Errorf("rig schema invalid: %w", err)
	}
	// Deep-clone via JSON so mutating the host project never mutates the packaged Rig.
	bundle := &RigBundle{
		Format:       "pvvviutls-rig",
		Version:      1,
		ID:           id,
		Name:         name,
		OutputNodeID: outputNodeID,
		Schema:       exposed,
		Bindings:     bindings,
		Graph:        subGraph,
		Comps:        comps,
	}
	raw, err := json.Marshal(bundle)
	if err != nil {
		return nil, err
	}
	var cloned RigBundle
	if err := json.Unmarshal(raw, &cloned); err != nil {
		return nil, err
	}
	return &cloned, nil
}

// SaveRigFile writes a RigBundle atomically to a `.pvv-rig` file on disk.
func SaveRigFile(path string, rig *RigBundle) error {
	if rig == nil {
		return fmt.Errorf("nil rig")
	}
	raw, err := json.MarshalIndent(rig, "", "  ")
	if err != nil {
		return err
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		_ = os.MkdirAll(dir, 0o755)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return os.WriteFile(path, raw, 0o644)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return os.WriteFile(path, raw, 0o644)
	}
	return nil
}

// LoadRigFile loads and validates a `.pvv-rig` package from disk.
func LoadRigFile(path string) (*RigBundle, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var rig RigBundle
	if err := json.Unmarshal(raw, &rig); err != nil {
		return nil, err
	}
	if rig.Format != "pvvviutls-rig" || rig.Graph == nil {
		return nil, fmt.Errorf("invalid .pvv-rig file")
	}
	if err := rig.Schema.Validate(); err != nil {
		return nil, err
	}
	return &rig, nil
}

// InstantiateNode wraps this RigBundle as a single black-box KindRigNode exposing ONLY rig.Schema.
func (r *RigBundle) InstantiateNode(nodeID string) *Node {
	inputs := make([]Port, 0, 2)
	for _, d := range r.Schema.Params {
		if d.Kind == param.KindMedia {
			inputs = append(inputs, Port{ID: d.ID, Name: d.Name, Family: FamilyTOP, Dynamic: true})
		}
	}
	return &Node{
		ID:        nodeID,
		Name:      r.Name,
		Kind:      KindRigNode,
		Inputs:    inputs,
		Outputs:   []Port{{ID: "out", Name: "Image", Family: FamilyTOP}},
		Schema:    r.Schema,
		Params:    r.Schema.Defaults(),
		Overrides: make(map[string]param.Value),
		Rig:       r,
	}
}

func (rt *Runtime) evaluateRigNode(n *Node, ctx engine.EvalContext, topInputs map[string]*engine.FrameBuffer) (*engine.FrameBuffer, CHOPFrame, error) {
	if n == nil || n.Rig == nil || n.Rig.Graph == nil {
		return nil, CHOPFrame{}, fmt.Errorf("rig node %q has empty bundle", n.ID)
	}
	rig := n.Rig
	// Build isolated self-contained Project view containing the Rig's embedded Comps
	// so dropping a .pvv-rig into a completely blank Project works with zero external dependencies!
	rigProj := &engine.Project{
		Name:           rig.Name,
		Width:          ctx.Width,
		Height:         ctx.Height,
		FPS:            ctx.FPS,
		DurationFrames: 300,
		Comps:          rig.Comps,
	}
	if len(rig.Comps) > 0 {
		rigProj.Scene = rig.Comps[0]
		rigProj.ActiveCompID = rig.Comps[0].ID
	}
	subRT := NewRuntime(rigProj, rt.Eval, rt.Bus)

	// Push RigNode's exposed parameter values into bound internal nodes.
	merged := rig.Schema.MergeOverrides(n.Params)
	for _, b := range rig.Bindings {
		val, ok := merged[b.ExposedID]
		if !ok {
			continue
		}
		if b.IsOverride {
			_ = rig.Graph.SetOverride(b.NodeID, b.TargetKey, val)
		} else {
			_ = rig.Graph.SetParam(b.NodeID, b.TargetKey, val)
		}
	}

	subCtx := ctx
	subCtx.MediaInputs = topInputs
	rig.Graph.BeginFrame()
	res, err := subRT.EvaluateNode(rig.Graph, rig.OutputNodeID, subCtx)
	if err != nil {
		return nil, CHOPFrame{}, err
	}
	return res.TOP, res.CHOP, nil
}
