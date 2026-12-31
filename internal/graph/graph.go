package graph

import (
	"fmt"
	"sync"
	"time"

	"avvvi/internal/engine"
	"avvvi/internal/live"
	"avvvi/internal/param"
)

// PortFamily strictly separates texture operators (TOP) from control/data channels (CHOP).
type PortFamily string

const (
	FamilyTOP  PortFamily = "TOP"
	FamilyCHOP PortFamily = "CHOP"
)

// NodeKind identifies every unified Live/Sub-Patch operator node.
type NodeKind string

const (
	KindCompTOP      NodeKind = "CompTOP"
	KindCompositeTOP NodeKind = "CompositeTOP"
	KindTransformTOP NodeKind = "TransformTOP"
	KindFeedbackTOP  NodeKind = "FeedbackTOP"
	KindWarpTOP      NodeKind = "WarpTOP"
	KindSpoutOutTOP  NodeKind = "SpoutOutTOP"
	KindSpoutInTOP   NodeKind = "SpoutInTOP"
	KindShaderTOP    NodeKind = "ShaderTOP"
	KindBlurTOP      NodeKind = "BlurTOP"
	KindColorTOP     NodeKind = "ColorTOP"
	KindAudioFFTCHOP NodeKind = "AudioFFTCHOP"
	KindLFOCHOP      NodeKind = "LFOCHOP"
	KindOSCMIDICHOP  NodeKind = "OSCMIDICHOP"
	KindDataCHOP     NodeKind = "DataCHOP"
	KindRigNode      NodeKind = "RigNode"
	KindOutTOP       NodeKind = "OutTOP"
	KindSubPatchIn   NodeKind = "SubPatchIn"
	KindSubPatchOut  NodeKind = "SubPatchOut"
)

// Port represents an input or output socket on a unified DAG node.
type Port struct {
	ID      string     `json:"id"`
	Name    string     `json:"name"`
	Family  PortFamily `json:"family"`
	Dynamic bool       `json:"dynamic,omitempty"`
}

// CHOPFrame holds evaluated numeric, string, and trigger channels produced by a CHOP node.
type CHOPFrame struct {
	Channels map[string]float64 `json:"channels,omitempty"`
	Strings  map[string]string  `json:"strings,omitempty"`
	Triggers map[string]uint64  `json:"triggers,omitempty"`
}

// NodeResult holds the cached output of a single node for the current evaluation sequence.
type NodeResult struct {
	FrameSeq uint64
	TOP      *engine.FrameBuffer
	CHOP     CHOPFrame
	EvalMS   float64
	Err      error
}

// Node is a unified TOP / CHOP / Rig operator in the DAG.
type Node struct {
	ID        string                 `json:"id"`
	Name      string                 `json:"name"`
	Kind      NodeKind               `json:"kind"`
	X         float64                `json:"x"`
	Y         float64                `json:"y"`
	Bypassed  bool                   `json:"bypassed,omitempty"`
	Inputs    []Port                 `json:"inputs,omitempty"`
	Outputs   []Port                 `json:"outputs,omitempty"`
	Schema    param.Schema           `json:"schema,omitempty"`
	Params    map[string]param.Value `json:"params,omitempty"`
	CompID     string                 `json:"comp_id,omitempty"`     // For CompTOP
	Overrides  map[string]param.Value `json:"overrides,omitempty"`   // Per-instance CompInstance overrides
	Rig        *RigBundle             `json:"rig,omitempty"`         // For KindRigNode
	ShaderPath string                 `json:"shader_path,omitempty"` // For KindShaderTOP (.hlsl / .isf)
	WarpSlices []live.WarpSlice       `json:"warp_slices,omitempty"` // Optional multi-slice override for KindWarpTOP

	// Runtime telemetry (excluded from JSON serialization)
	Dirty       bool    `json:"-"`
	LastEvalMS  float64 `json:"-"`
	OverBudget  bool    `json:"-"`
	LastError   string  `json:"-"`
	EvalCount   uint64  `json:"-"` // Monotonic counter for cache hit verification
}

// Edge connects an output port to a compatible input port.
type Edge struct {
	ID         string `json:"id"`
	FromNodeID string `json:"from_node_id"`
	FromPortID string `json:"from_port_id"`
	ToNodeID   string `json:"to_node_id"`
	ToPortID   string `json:"to_port_id"`
}

// DAG is the unified TOP/CHOP Directed Acyclic Graph with cycle rejection,
// downstream dirty propagation, and per-frame single-evaluation memoization.
type DAG struct {
	mu    sync.RWMutex
	Nodes []*Node `json:"nodes"`
	Edges []Edge  `json:"edges"`

	// Runtime frame evaluation cache (keyed by node ID, invalidated by FrameSeq or Dirty).
	cache    map[string]*NodeResult
	frameSeq uint64
	order    []*Node
	orderRev uint64
	topoRev  uint64
}

// NewDAG creates an empty unified node graph.
func NewDAG() *DAG {
	return &DAG{
		Nodes: make([]*Node, 0, 16),
		Edges: make([]Edge, 0, 16),
		cache: make(map[string]*NodeResult, 16),
	}
}

// AddNode inserts a node into the DAG and marks it dirty.
func (g *DAG) AddNode(n *Node) error {
	if n == nil || n.ID == "" {
		return fmt.Errorf("invalid node")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, ex := range g.Nodes {
		if ex.ID == n.ID {
			return fmt.Errorf("duplicate node id %q", n.ID)
		}
	}
	if n.Params == nil {
		n.Params = n.Schema.Defaults()
	}
	if n.Overrides == nil {
		n.Overrides = make(map[string]param.Value)
	}
	n.Dirty = true
	g.Nodes = append(g.Nodes, n)
	g.topoRev++
	return nil
}

// RemoveNode removes a node and all incident edges.
func (g *DAG) RemoveNode(id string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	filtered := g.Nodes[:0]
	for _, n := range g.Nodes {
		if n.ID != id {
			filtered = append(filtered, n)
		}
	}
	g.Nodes = filtered
	edges := g.Edges[:0]
	for _, e := range g.Edges {
		if e.FromNodeID != id && e.ToNodeID != id {
			edges = append(edges, e)
		}
	}
	g.Edges = edges
	delete(g.cache, id)
	g.topoRev++
}

// NodeByID returns the node with matching ID, or nil.
func (g *DAG) NodeByID(id string) *Node {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.nodeByIDLocked(id)
}

func (g *DAG) nodeByIDLocked(id string) *Node {
	for _, n := range g.Nodes {
		if n.ID == id {
			return n
		}
	}
	return nil
}

func findPort(ports []Port, id string) (Port, bool) {
	for _, p := range ports {
		if p.ID == id {
			return p, true
		}
	}
	return Port{}, false
}

// CanConnect checks that fromNode -> toNode does not create a cycle.
func (g *DAG) CanConnect(fromNodeID, toNodeID string) bool {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.canConnectLocked(fromNodeID, toNodeID)
}

func (g *DAG) canConnectLocked(fromNodeID, toNodeID string) bool {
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

// Connect adds a validated edge enforcing Cycle Detection and TOP/CHOP port family matching.
func (g *DAG) Connect(edge Edge) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	src := g.nodeByIDLocked(edge.FromNodeID)
	dst := g.nodeByIDLocked(edge.ToNodeID)
	if src == nil || dst == nil {
		return fmt.Errorf("connect: unknown node (%q -> %q)", edge.FromNodeID, edge.ToNodeID)
	}
	sp, ok1 := findPort(src.Outputs, edge.FromPortID)
	dp, ok2 := findPort(dst.Inputs, edge.ToPortID)
	if !ok1 {
		return fmt.Errorf("connect: source output port %q not found on %q", edge.FromPortID, src.ID)
	}
	if !ok2 {
		return fmt.Errorf("connect: target input port %q not found on %q", edge.ToPortID, dst.ID)
	}
	if sp.Family != dp.Family {
		return fmt.Errorf("connect: port family mismatch (%s -> %s)", sp.Family, dp.Family)
	}
	if !g.canConnectLocked(edge.FromNodeID, edge.ToNodeID) {
		return fmt.Errorf("connect: cycle detected (%s -> %s)", edge.FromNodeID, edge.ToNodeID)
	}
	if edge.ID == "" {
		edge.ID = fmt.Sprintf("%s:%s->%s:%s", edge.FromNodeID, edge.FromPortID, edge.ToNodeID, edge.ToPortID)
	}
	// Replace any existing connection targeting the exact same input port.
	kept := g.Edges[:0]
	for _, ex := range g.Edges {
		if ex.ToNodeID == edge.ToNodeID && ex.ToPortID == edge.ToPortID {
			continue
		}
		kept = append(kept, ex)
	}
	g.Edges = append(kept, edge)
	g.topoRev++
	g.markDirtyLocked(edge.ToNodeID)
	return nil
}

// Disconnect removes an edge by ID and marks downstream nodes dirty.
func (g *DAG) Disconnect(edgeID string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	kept := g.Edges[:0]
	for _, e := range g.Edges {
		if e.ID == edgeID {
			g.markDirtyLocked(e.ToNodeID)
			continue
		}
		kept = append(kept, e)
	}
	g.Edges = kept
	g.topoRev++
}

// MarkDirty marks nodeID and all downstream dependent nodes dirty.
func (g *DAG) MarkDirty(nodeID string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.markDirtyLocked(nodeID)
}

func (g *DAG) markDirtyLocked(nodeID string) {
	visited := make(map[string]bool, len(g.Nodes))
	stack := []string{nodeID}
	for len(stack) > 0 {
		curr := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if visited[curr] {
			continue
		}
		visited[curr] = true
		if n := g.nodeByIDLocked(curr); n != nil {
			n.Dirty = true
		}
		for _, e := range g.Edges {
			if e.FromNodeID == curr {
				stack = append(stack, e.ToNodeID)
			}
		}
	}
}

// TopologicalOrder returns all nodes in valid upstream-before-downstream order, or an error on cycle.
func (g *DAG) TopologicalOrder() ([]*Node, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.topologicalOrderLocked()
}

func (g *DAG) topologicalOrderLocked() ([]*Node, error) {
	if g.order != nil && g.orderRev == g.topoRev {
		return g.order, nil
	}
	inDeg := make(map[string]int, len(g.Nodes))
	adj := make(map[string][]string, len(g.Nodes))
	byID := make(map[string]*Node, len(g.Nodes))
	for _, n := range g.Nodes {
		inDeg[n.ID] = 0
		byID[n.ID] = n
	}
	for _, e := range g.Edges {
		if byID[e.FromNodeID] == nil || byID[e.ToNodeID] == nil {
			continue
		}
		adj[e.FromNodeID] = append(adj[e.FromNodeID], e.ToNodeID)
		inDeg[e.ToNodeID]++
	}
	queue := make([]string, 0, len(g.Nodes))
	for _, n := range g.Nodes {
		if inDeg[n.ID] == 0 {
			queue = append(queue, n.ID)
		}
	}
	order := make([]*Node, 0, len(g.Nodes))
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		order = append(order, byID[id])
		for _, next := range adj[id] {
			inDeg[next]--
			if inDeg[next] == 0 {
				queue = append(queue, next)
			}
		}
	}
	if len(order) != len(g.Nodes) {
		return nil, fmt.Errorf("cycle detected in DAG")
	}
	g.order = order
	g.orderRev = g.topoRev
	return order, nil
}

// BeginFrame advances the graph's frame sequence so each node evaluates at most ONCE per frame
// even when referenced by multiple downstream consumers.
func (g *DAG) BeginFrame() uint64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.frameSeq++
	return g.frameSeq
}

// CachedResult returns a node's memoized result if it was already evaluated in the current frameSeq.
func (g *DAG) CachedResult(nodeID string) (*NodeResult, bool) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	if g.cache == nil {
		return nil, false
	}
	r, ok := g.cache[nodeID]
	if !ok || r.FrameSeq != g.frameSeq {
		return nil, false
	}
	return r, true
}

func (g *DAG) storeResult(nodeID string, res *NodeResult, budgetMS float64) {
	g.mu.Lock()
	if g.cache == nil {
		g.cache = make(map[string]*NodeResult, len(g.Nodes))
	}
	res.FrameSeq = g.frameSeq
	g.cache[nodeID] = res
	if n := g.nodeByIDLocked(nodeID); n != nil {
		n.Dirty = false
		n.LastEvalMS = res.EvalMS
		n.OverBudget = budgetMS > 0 && res.EvalMS > budgetMS
		if res.Err != nil {
			n.LastError = res.Err.Error()
		} else {
			n.LastError = ""
		}
		n.EvalCount++
	}
	g.mu.Unlock()
}

// SetParam updates a node parameter using ParamSchema clamping and propagates Dirty downstream.
func (g *DAG) SetParam(nodeID, paramID string, val param.Value) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	n := g.nodeByIDLocked(nodeID)
	if n == nil {
		return fmt.Errorf("node %q not found", nodeID)
	}
	if n.Params == nil {
		n.Params = make(map[string]param.Value)
	}
	if d := n.Schema.Find(paramID); d != nil {
		val = d.Clamp(val)
	}
	n.Params[paramID] = val
	g.markDirtyLocked(nodeID)
	return nil
}

// SetOverride updates a CompTOP CompInstance override value and marks downstream nodes dirty.
func (g *DAG) SetOverride(nodeID, exposedID string, val param.Value) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	n := g.nodeByIDLocked(nodeID)
	if n == nil {
		return fmt.Errorf("node %q not found", nodeID)
	}
	if n.Overrides == nil {
		n.Overrides = make(map[string]param.Value)
	}
	if d := n.Schema.Find(exposedID); d != nil {
		val = d.Clamp(val)
	}
	n.Overrides[exposedID] = val
	g.markDirtyLocked(nodeID)
	return nil
}

// UpstreamEdges returns all edges targeting nodeID.
func (g *DAG) UpstreamEdges(nodeID string) []Edge {
	g.mu.RLock()
	defer g.mu.RUnlock()
	var out []Edge
	for _, e := range g.Edges {
		if e.ToNodeID == nodeID {
			out = append(out, e)
		}
	}
	return out
}

// PublishCHOPSnapshot publishes all evaluated CHOP node channels into the global lock-free
// snapshot store so `goja` expressions (`chop(nodeName, channel)`) can read them with zero locks.
func (g *DAG) PublishCHOPSnapshot() {
	g.mu.RLock()
	snap := make(map[string]map[string]float64, len(g.Nodes))
	for _, n := range g.Nodes {
		if res, ok := g.cache[n.ID]; ok && len(res.CHOP.Channels) > 0 {
			chCopy := make(map[string]float64, len(res.CHOP.Channels))
			for k, v := range res.CHOP.Channels {
				chCopy[k] = v
			}
			snap[n.Name] = chCopy
			if n.ID != n.Name {
				snap[n.ID] = chCopy
			}
		}
	}
	g.mu.RUnlock()
	engine.SetGlobalCHOPSnapshot(snap)
}

// measureElapsedMS computes elapsed milliseconds since t0.
func measureElapsedMS(t0 time.Time) float64 {
	return float64(time.Since(t0).Nanoseconds()) / 1e6
}
