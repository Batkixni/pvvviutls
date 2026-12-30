package engine

import "fmt"

// NodeKind identifies a built-in signal generator, visual layer, AviUtl filter/control,
// Lua script, or out-of-process plugin node in the vvvv/TiXL-inspired Patch DAG.
type NodeKind string

const (
	// Visual & Layer Nodes
	NodeSolidColor   NodeKind = "solid_color"
	NodeShapeGen     NodeKind = "shape_gen"
	NodeMediaInput   NodeKind = "media_input"
	NodeTextLayer    NodeKind = "text_layer"
	NodeTransform2D  NodeKind = "transform_2d"
	NodeBlendMode    NodeKind = "blend_mode"
	NodeBasicShader  NodeKind = "basic_shader"
	NodeMasterOutput NodeKind = "master_output"

	// Real-time Signal Operators
	NodeLFO       NodeKind = "lfo"
	NodeBeatClock NodeKind = "beat_clock"
	NodeNoise1D   NodeKind = "noise_1d"
	NodeMathOp    NodeKind = "math_op"
	NodeRangeMap  NodeKind = "range_map"
	NodeConstant  NodeKind = "constant"
	NodeSmooth    NodeKind = "smooth"

	// Vector Geometry Modifiers (Vector -> Vector)
	NodeVectorRepeat    NodeKind = "vector_repeat"
	NodeVectorTransform NodeKind = "vector_transform"

	// Real-time Image Post-FX Operators (Image -> Image)
	NodeColorGrade NodeKind = "color_grade"
	NodeBlur       NodeKind = "blur"
	NodeGlow       NodeKind = "glow"
	NodeMirror     NodeKind = "mirror"
	NodeDisplace   NodeKind = "displace"
	NodePixelate   NodeKind = "pixelate"

	// Native Control, Filter & Script Operators
	NodeGroupControl NodeKind = "group_control"
	NodeCamera25D    NodeKind = "camera_25d"
	NodeAviUtlFilter NodeKind = "aviutl_filter"
	NodeLuaScript    NodeKind = "lua_script"

	// Out-of-Process Plugin Workers
	NodePluginWorker NodeKind = "plugin_worker"
)

// WorkerStatus tracks the health of an out-of-process plugin node.
type WorkerStatus string

const (
	WorkerHealthy   WorkerStatus = "healthy"
	WorkerCrashed   WorkerStatus = "crashed"
	WorkerReloading WorkerStatus = "reloading"
)

// NodePort represents an input or output socket on a DAG node.
type NodePort struct {
	ID   string
	Name string
	Type string // "rgba", "float", "vec2"
}

// Node is a single live-evaluated operator in the vvvv/TiXL Patch graph.
type Node struct {
	ID           string
	Title        string
	Kind         NodeKind
	X            float64
	Y            float64
	Width        float64
	Inputs       []NodePort
	Outputs      []NodePort
	Params       []ParamSpec // Inline operator parameters (e.g. LFO freq/amp, BPM, Math scale)
	ClipID       string      // optional link back to a Timeline Clip
	PluginBinary string      // e.g. "aex-helper", "ofx-helper", "aviutl2-helper"
	WorkerStatus WorkerStatus
	WorkerError  string
	LiveValue    float64     // current scalar telemetry readout
	History      [24]float32 // rolling waveform samples for vvvv/TiXL live sparkline display
	HistCursor   int
	Bypassed     bool
}

// Param looks up an inline operator parameter by key.
func (n *Node) Param(key string) *ParamSpec {
	for i := range n.Params {
		if n.Params[i].Key == key {
			return &n.Params[i]
		}
	}
	return nil
}

// PushHistory records a live sample into the node's oscilloscope sparkline ring.
func (n *Node) PushHistory(v float64) {
	n.History[n.HistCursor%len(n.History)] = float32(v)
	n.HistCursor = (n.HistCursor + 1) % len(n.History)
}

// IsSignalOperator reports whether this node produces real-time control signals.
func (n *Node) IsSignalOperator() bool {
	switch n.Kind {
	case NodeLFO, NodeBeatClock, NodeNoise1D, NodeMathOp, NodeRangeMap, NodeConstant, NodeSmooth:
		return true
	default:
		return false
	}
}

// IsImageFXOperator reports whether this node executes a live Image -> Image post-FX pass in DAG order.
func (n *Node) IsImageFXOperator() bool {
	switch n.Kind {
	case NodeColorGrade, NodeBlur, NodeGlow, NodeMirror, NodeDisplace, NodePixelate:
		return true
	default:
		return false
	}
}

// IsVectorModifier reports whether this node transforms or clones upstream Vector layers.
func (n *Node) IsVectorModifier() bool {
	return n.Kind == NodeVectorRepeat || n.Kind == NodeVectorTransform
}

// Edge connects an output port of one node to an input port of another.
type Edge struct {
	ID         string
	FromNodeID string
	FromPortID string
	ToNodeID   string
	ToPortID   string
}

// NodeGraph is a Directed Acyclic Graph (DAG) representing the live signal & compositing pipeline.
type NodeGraph struct {
	Nodes []*Node
	Edges []Edge
}

// NodeByID finds a node by its ID.
func (g *NodeGraph) NodeByID(id string) *Node {
	if g == nil {
		return nil
	}
	for _, n := range g.Nodes {
		if n.ID == id {
			return n
		}
	}
	return nil
}

// TopologicalOrder returns nodes in execution order or an error if a cycle exists.
func (g *NodeGraph) TopologicalOrder() ([]*Node, error) {
	if g == nil {
		return nil, nil
	}
	inDegree := make(map[string]int, len(g.Nodes))
	adj := make(map[string][]string, len(g.Nodes))
	byID := make(map[string]*Node, len(g.Nodes))

	for _, n := range g.Nodes {
		inDegree[n.ID] = 0
		byID[n.ID] = n
	}
	for _, e := range g.Edges {
		if _, ok := byID[e.FromNodeID]; !ok {
			continue
		}
		if _, ok := byID[e.ToNodeID]; !ok {
			continue
		}
		adj[e.FromNodeID] = append(adj[e.FromNodeID], e.ToNodeID)
		inDegree[e.ToNodeID]++
	}

	queue := make([]string, 0, len(g.Nodes))
	for _, n := range g.Nodes {
		if inDegree[n.ID] == 0 {
			queue = append(queue, n.ID)
		}
	}

	order := make([]*Node, 0, len(g.Nodes))
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		order = append(order, byID[id])
		for _, next := range adj[id] {
			inDegree[next]--
			if inDegree[next] == 0 {
				queue = append(queue, next)
			}
		}
	}

	if len(order) != len(g.Nodes) {
		return nil, fmt.Errorf("cycle detected in patch graph")
	}
	return order, nil
}

// CanConnect validates that adding an edge does not introduce a cycle.
func (g *NodeGraph) CanConnect(fromNodeID, toNodeID string) bool {
	if fromNodeID == "" || toNodeID == "" || fromNodeID == toNodeID {
		return false
	}
	visited := make(map[string]bool, len(g.Nodes))
	stack := []string{toNodeID}
	for len(stack) > 0 {
		curr := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if curr == fromNodeID {
			return false
		}
		if visited[curr] {
			continue
		}
		visited[curr] = true
		for _, e := range g.Edges {
			if e.FromNodeID == curr {
				stack = append(stack, e.ToNodeID)
			}
		}
	}
	return true
}

// AddEdge appends a validated edge to the graph.
func (g *NodeGraph) AddEdge(e Edge) error {
	if !g.CanConnect(e.FromNodeID, e.ToNodeID) {
		return fmt.Errorf("cannot connect %s -> %s: would form a cycle", e.FromNodeID, e.ToNodeID)
	}
	g.Edges = append(g.Edges, e)
	return nil
}

// ReachableUpstream returns the set of all node IDs that have a directed path to targetNodeID.
// Used by the live evaluator so disconnecting a visual node actually mutes it from Preview!
func (g *NodeGraph) ReachableUpstream(targetNodeID string) map[string]bool {
	res := make(map[string]bool)
	if g == nil || targetNodeID == "" {
		return res
	}
	res[targetNodeID] = true
	stack := []string{targetNodeID}
	for len(stack) > 0 {
		curr := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, e := range g.Edges {
			if e.ToNodeID == curr && !res[e.FromNodeID] {
				res[e.FromNodeID] = true
				stack = append(stack, e.FromNodeID)
			}
		}
	}
	return res
}
