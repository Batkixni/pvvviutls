package graph

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"avvvi/internal/engine"
	"avvvi/internal/live"
	"avvvi/internal/param"
	"avvvi/internal/shader"
	"avvvi/internal/spout"
)

// NewCompTOP creates a CompTOP node bound to compID and syncs its exposed params & media TOP pins.
func NewCompTOP(id, name, compID string, sc *engine.Scene) *Node {
	n := &Node{
		ID:        id,
		Name:      name,
		Kind:      KindCompTOP,
		CompID:    compID,
		Outputs:   []Port{{ID: "out", Name: "Image", Family: FamilyTOP}},
		Overrides: make(map[string]param.Value),
	}
	if sc != nil {
		SyncCompTOPPins(n, sc)
	}
	return n
}

// SyncCompTOPPins mirrors sc.ExposedParams onto CompTOP's Schema and automatically
// generates TOP image input pins for every exposed parameter of KindMedia!
func SyncCompTOPPins(n *Node, sc *engine.Scene) {
	if n == nil || sc == nil {
		return
	}
	descs := make([]param.Descriptor, 0, len(sc.ExposedParams))
	inputs := make([]Port, 0, 4)
	for _, p := range n.Inputs {
		if !p.Dynamic {
			inputs = append(inputs, p)
		}
	}
	for _, exp := range sc.ExposedParams {
		descs = append(descs, exp.Descriptor)
		if exp.Descriptor.Kind == param.KindMedia {
			inputs = append(inputs, Port{
				ID:      exp.ID,
				Name:    exp.Descriptor.Name,
				Family:  FamilyTOP,
				Dynamic: true,
			})
		}
	}
	n.Schema = param.Schema{Version: 1, Params: descs}
	n.Inputs = inputs
}

// NewCompositeTOP creates a two-input image compositing TOP node.
func NewCompositeTOP(id, name string) *Node {
	schema := param.Schema{
		Version: 1,
		Params: []param.Descriptor{
			{ID: "blend", Name: "Blend Mode", Kind: param.KindSelect, Default: param.SelectValue("normal", 0), Options: []string{"normal", "add", "screen", "multiply"}},
			{ID: "opacity", Name: "Opacity", Kind: param.KindFloat, Default: param.FloatValue(1.0), Min: param.PtrFloat(0), Max: param.PtrFloat(1), Step: 0.01},
		},
	}
	return &Node{
		ID:      id,
		Name:    name,
		Kind:    KindCompositeTOP,
		Inputs:  []Port{{ID: "in_a", Name: "Base", Family: FamilyTOP}, {ID: "in_b", Name: "Over", Family: FamilyTOP}},
		Outputs: []Port{{ID: "out", Name: "Image", Family: FamilyTOP}},
		Schema:  schema,
		Params:  schema.Defaults(),
	}
}

// NewTransformTOP creates a 2D transform TOP node (translate, scale, rotate).
func NewTransformTOP(id, name string) *Node {
	schema := param.Schema{
		Version: 1,
		Params: []param.Descriptor{
			{ID: "tx", Name: "Translate X", Kind: param.KindFloat, Default: param.FloatValue(0), Min: param.PtrFloat(-2), Max: param.PtrFloat(2), Step: 0.01},
			{ID: "ty", Name: "Translate Y", Kind: param.KindFloat, Default: param.FloatValue(0), Min: param.PtrFloat(-2), Max: param.PtrFloat(2), Step: 0.01},
			{ID: "scale", Name: "Scale", Kind: param.KindFloat, Default: param.FloatValue(1), Min: param.PtrFloat(0.05), Max: param.PtrFloat(8), Step: 0.01},
			{ID: "rotate", Name: "Rotate", Kind: param.KindFloat, Unit: "deg", Default: param.FloatValue(0), Min: param.PtrFloat(-360), Max: param.PtrFloat(360), Step: 1},
		},
	}
	return &Node{
		ID:      id,
		Name:    name,
		Kind:    KindTransformTOP,
		Inputs:  []Port{{ID: "in", Name: "Image", Family: FamilyTOP}},
		Outputs: []Port{{ID: "out", Name: "Image", Family: FamilyTOP}},
		Schema:  schema,
		Params:  schema.Defaults(),
	}
}

// NewLFOCHOP creates a real-time oscillator CHOP node.
func NewLFOCHOP(id, name string) *Node {
	schema := param.Schema{
		Version: 1,
		Params: []param.Descriptor{
			{ID: "wave", Name: "Waveform", Kind: param.KindSelect, Default: param.SelectValue("sine", 0), Options: []string{"sine", "triangle", "saw", "square"}},
			{ID: "freq", Name: "Frequency", Kind: param.KindFloat, Unit: "Hz", Default: param.FloatValue(1.0), Min: param.PtrFloat(0.01), Max: param.PtrFloat(30), Step: 0.05},
			{ID: "amp", Name: "Amplitude", Kind: param.KindFloat, Default: param.FloatValue(1.0), Min: param.PtrFloat(0), Max: param.PtrFloat(10), Step: 0.05},
			{ID: "offset", Name: "Offset", Kind: param.KindFloat, Default: param.FloatValue(0.0), Min: param.PtrFloat(-10), Max: param.PtrFloat(10), Step: 0.05},
		},
	}
	return &Node{
		ID:      id,
		Name:    name,
		Kind:    KindLFOCHOP,
		Outputs: []Port{{ID: "out", Name: "Signal", Family: FamilyCHOP}},
		Schema:  schema,
		Params:  schema.Defaults(),
	}
}

// NewAudioFFTCHOP creates a real-time audio spectrum CHOP node (bass/mid/treble/rms/peak/beat).
func NewAudioFFTCHOP(id, name string) *Node {
	schema := param.Schema{
		Version: 1,
		Params: []param.Descriptor{
			{ID: "gain", Name: "Gain", Kind: param.KindFloat, Default: param.FloatValue(1.0), Min: param.PtrFloat(0), Max: param.PtrFloat(10), Step: 0.05},
			{ID: "smoothing", Name: "Smoothing", Kind: param.KindFloat, Default: param.FloatValue(0.6), Min: param.PtrFloat(0), Max: param.PtrFloat(0.98), Step: 0.02},
		},
	}
	return &Node{
		ID:      id,
		Name:    name,
		Kind:    KindAudioFFTCHOP,
		Outputs: []Port{{ID: "out", Name: "Spectrum", Family: FamilyCHOP}},
		Schema:  schema,
		Params:  schema.Defaults(),
	}
}

// NewOSCMIDICHOP creates an external OSC/MIDI controller CHOP node.
func NewOSCMIDICHOP(id, name string, udpPort int) *Node {
	if udpPort <= 0 {
		udpPort = 9000
	}
	schema := param.Schema{
		Version: 1,
		Params: []param.Descriptor{
			{ID: "port", Name: "UDP Port", Kind: param.KindInt, Default: param.IntValue(int64(udpPort)), Min: param.PtrFloat(1024), Max: param.PtrFloat(65535), Step: 1},
		},
	}
	return &Node{
		ID:      id,
		Name:    name,
		Kind:    KindOSCMIDICHOP,
		Outputs: []Port{{ID: "out", Name: "Control", Family: FamilyCHOP}},
		Schema:  schema,
		Params:  schema.Defaults(),
	}
}

// NewOutTOP creates the master Live output TOP node whose input renders directly to Preview & Spout.
func NewOutTOP(id, name string) *Node {
	if name == "" {
		name = "Master Out"
	}
	return &Node{
		ID:     id,
		Name:   name,
		Kind:   KindOutTOP,
		Inputs: []Port{{ID: "in", Name: "Image", Family: FamilyTOP}},
	}
}

// NewFeedbackTOP creates a Ping-Pong double-buffered real-time feedback node for trails, echoes, and generative visuals.
func NewFeedbackTOP(id, name string) *Node {
	if name == "" {
		name = "Feedback"
	}
	schema := param.Schema{
		Version: 1,
		Params: []param.Descriptor{
			{ID: "decay", Name: "Decay", Kind: param.KindFloat, Default: param.FloatValue(0.86), Min: param.PtrFloat(0), Max: param.PtrFloat(0.99), Step: 0.01},
			{ID: "zoom", Name: "Zoom", Kind: param.KindFloat, Default: param.FloatValue(1.01), Min: param.PtrFloat(0.85), Max: param.PtrFloat(1.15), Step: 0.005},
			{ID: "shift_x", Name: "Shift X", Kind: param.KindFloat, Default: param.FloatValue(0), Min: param.PtrFloat(-0.1), Max: param.PtrFloat(0.1), Step: 0.002},
			{ID: "shift_y", Name: "Shift Y", Kind: param.KindFloat, Default: param.FloatValue(0), Min: param.PtrFloat(-0.1), Max: param.PtrFloat(0.1), Step: 0.002},
			{ID: "blend", Name: "Blend Mode", Kind: param.KindSelect, Default: param.SelectValue("screen", 0), Options: []string{"screen", "add", "normal"}},
			{ID: "reset", Name: "Clear Buffer", Kind: param.KindTrigger, Default: param.TriggerValue(0)},
		},
	}
	return &Node{
		ID:      id,
		Name:    name,
		Kind:    KindFeedbackTOP,
		Inputs:  []Port{{ID: "in", Name: "Image", Family: FamilyTOP}},
		Outputs: []Port{{ID: "out", Name: "Image", Family: FamilyTOP}},
		Schema:  schema,
		Params:  schema.Defaults(),
	}
}

// NewWarpTOP creates an Arena-style 4-corner Homography + 4-edge blend projection mapping node.
func NewWarpTOP(id, name string) *Node {
	if name == "" {
		name = "Projection Warp"
	}
	schema := param.Schema{
		Version: 1,
		Params: []param.Descriptor{
			{ID: "tl_x", Name: "Top-Left X", Kind: param.KindFloat, Default: param.FloatValue(0), Min: param.PtrFloat(0), Max: param.PtrFloat(1), Step: 0.01},
			{ID: "tl_y", Name: "Top-Left Y", Kind: param.KindFloat, Default: param.FloatValue(0), Min: param.PtrFloat(0), Max: param.PtrFloat(1), Step: 0.01},
			{ID: "tr_x", Name: "Top-Right X", Kind: param.KindFloat, Default: param.FloatValue(1), Min: param.PtrFloat(0), Max: param.PtrFloat(1), Step: 0.01},
			{ID: "tr_y", Name: "Top-Right Y", Kind: param.KindFloat, Default: param.FloatValue(0), Min: param.PtrFloat(0), Max: param.PtrFloat(1), Step: 0.01},
			{ID: "br_x", Name: "Bottom-Right X", Kind: param.KindFloat, Default: param.FloatValue(1), Min: param.PtrFloat(0), Max: param.PtrFloat(1), Step: 0.01},
			{ID: "br_y", Name: "Bottom-Right Y", Kind: param.KindFloat, Default: param.FloatValue(1), Min: param.PtrFloat(0), Max: param.PtrFloat(1), Step: 0.01},
			{ID: "bl_x", Name: "Bottom-Left X", Kind: param.KindFloat, Default: param.FloatValue(0), Min: param.PtrFloat(0), Max: param.PtrFloat(1), Step: 0.01},
			{ID: "bl_y", Name: "Bottom-Left Y", Kind: param.KindFloat, Default: param.FloatValue(1), Min: param.PtrFloat(0), Max: param.PtrFloat(1), Step: 0.01},
			{ID: "blend_left", Name: "Edge Left", Kind: param.KindFloat, Default: param.FloatValue(0), Min: param.PtrFloat(0), Max: param.PtrFloat(0.45), Step: 0.01},
			{ID: "blend_right", Name: "Edge Right", Kind: param.KindFloat, Default: param.FloatValue(0), Min: param.PtrFloat(0), Max: param.PtrFloat(0.45), Step: 0.01},
			{ID: "blend_top", Name: "Edge Top", Kind: param.KindFloat, Default: param.FloatValue(0), Min: param.PtrFloat(0), Max: param.PtrFloat(0.45), Step: 0.01},
			{ID: "blend_bottom", Name: "Edge Bottom", Kind: param.KindFloat, Default: param.FloatValue(0), Min: param.PtrFloat(0), Max: param.PtrFloat(0.45), Step: 0.01},
			{ID: "blend_gamma", Name: "Blend Gamma", Kind: param.KindFloat, Default: param.FloatValue(2.2), Min: param.PtrFloat(1.0), Max: param.PtrFloat(3.5), Step: 0.05},
		},
	}
	return &Node{
		ID:      id,
		Name:    name,
		Kind:    KindWarpTOP,
		Inputs:  []Port{{ID: "in", Name: "Image", Family: FamilyTOP}},
		Outputs: []Port{{ID: "out", Name: "Image", Family: FamilyTOP}},
		Schema:  schema,
		Params:  schema.Defaults(),
	}
}

// NewSpoutOutTOP publishes zero-latency RGBA8+Alpha frames into a named Spout2 shared-memory channel.
func NewSpoutOutTOP(id, name, channel string) *Node {
	if name == "" {
		name = "Spout Output"
	}
	if channel == "" {
		channel = "PVVVIUTLS_Out"
	}
	schema := param.Schema{
		Version: 1,
		Params: []param.Descriptor{
			{ID: "channel", Name: "Channel Name", Kind: param.KindString, Default: param.StringValue(channel)},
		},
	}
	return &Node{
		ID:      id,
		Name:    name,
		Kind:    KindSpoutOutTOP,
		Inputs:  []Port{{ID: "in", Name: "Image", Family: FamilyTOP}},
		Outputs: []Port{{ID: "out", Name: "Image", Family: FamilyTOP}},
		Schema:  schema,
		Params:  schema.Defaults(),
	}
}

// NewSpoutInTOP reads zero-latency RGBA8+Alpha frames from a named Spout2 shared-memory channel.
func NewSpoutInTOP(id, name, channel string) *Node {
	if name == "" {
		name = "Spout Input"
	}
	if channel == "" {
		channel = "PVVVIUTLS_Out"
	}
	schema := param.Schema{
		Version: 1,
		Params: []param.Descriptor{
			{ID: "channel", Name: "Channel Name", Kind: param.KindString, Default: param.StringValue(channel)},
		},
	}
	return &Node{
		ID:      id,
		Name:    name,
		Kind:    KindSpoutInTOP,
		Outputs: []Port{{ID: "out", Name: "Image", Family: FamilyTOP}},
		Schema:  schema,
		Params:  schema.Defaults(),
	}
}

// NewShaderTOP creates a live-reloading HLSL (.hlsl) or ISF (.isf / .fs) shader node whose uniforms
// automatically populate the unified ParamSchema.
func NewShaderTOP(id, name, shaderPath string) *Node {
	if name == "" {
		if shaderPath != "" {
			name = strings.TrimSuffix(filepath.Base(shaderPath), filepath.Ext(shaderPath))
		} else {
			name = "Shader"
		}
	}
	schema := param.Schema{
		Version: 1,
		Params: []param.Descriptor{
			{ID: "shader_path", Name: "Shader File", Kind: param.KindString, Default: param.StringValue(shaderPath)},
		},
	}
	if shaderPath != "" {
		if ls, err := shader.LoadShaderFile(shaderPath); err == nil && ls != nil {
			shSchema, _, _ := ls.Snapshot()
			schema.Params = append(schema.Params, shSchema.Params...)
		}
	}
	return &Node{
		ID:         id,
		Name:       name,
		Kind:       KindShaderTOP,
		ShaderPath: shaderPath,
		Inputs:     []Port{{ID: "in", Name: "Image", Family: FamilyTOP}},
		Outputs:    []Port{{ID: "out", Name: "Image", Family: FamilyTOP}},
		Schema:     schema,
		Params:     schema.Defaults(),
	}
}

// NewDataCHOP creates a live JSON / HTTP POST / WebSocket data CHOP node.
func NewDataCHOP(id, name string) *Node {
	schema := param.Schema{
		Version: 1,
		Params: []param.Descriptor{
			{ID: "source", Name: "Data Endpoint", Kind: param.KindString, Default: param.StringValue("/data/" + id)},
		},
	}
	return &Node{
		ID:      id,
		Name:    name,
		Kind:    KindDataCHOP,
		Outputs: []Port{{ID: "out", Name: "Data", Family: FamilyCHOP}},
		Schema:  schema,
		Params:  schema.Defaults(),
	}
}

// LiveChannelBus holds thread-safe real-time external CHOP feeds (Audio FFT, OSC/MIDI, Data JSON)
// updated asynchronously off the render thread and read with zero I/O during graph evaluation.
type LiveChannelBus struct {
	mu       sync.RWMutex
	audioPCM []float32 // latest mono audio sample window (e.g. 512..1024 samples)
	osc      map[string]map[string]float64
	dataNum  map[string]map[string]float64
	dataStr  map[string]map[string]string
	oscConns map[string]net.PacketConn
}

// NewLiveChannelBus constructs a lock-free-friendly live external signal bus.
func NewLiveChannelBus() *LiveChannelBus {
	return &LiveChannelBus{
		osc:      make(map[string]map[string]float64),
		dataNum:  make(map[string]map[string]float64),
		dataStr:  make(map[string]map[string]string),
		oscConns: make(map[string]net.PacketConn),
	}
}

// PushAudioSamples updates the latest mono PCM audio window ([-1..1]) for AudioFFTCHOP.
func (b *LiveChannelBus) PushAudioSamples(samples []float32) {
	b.mu.Lock()
	if cap(b.audioPCM) < len(samples) {
		b.audioPCM = make([]float32, len(samples))
	} else {
		b.audioPCM = b.audioPCM[:len(samples)]
	}
	copy(b.audioPCM, samples)
	b.mu.Unlock()
}

// SetOSCChannel injects a scalar OSC/MIDI value for nodeID/channel.
func (b *LiveChannelBus) SetOSCChannel(nodeID, channel string, val float64) {
	b.mu.Lock()
	m := b.osc[nodeID]
	if m == nil {
		m = make(map[string]float64)
		b.osc[nodeID] = m
	}
	m[channel] = val
	b.mu.Unlock()
}

// StartOSCUDP starts a pure-Go UDP OSC listener feeding nodeID until Close() is called.
func (b *LiveChannelBus) StartOSCUDP(nodeID, addr string) (string, error) {
	pc, err := net.ListenPacket("udp", addr)
	if err != nil {
		return "", err
	}
	b.mu.Lock()
	if old := b.oscConns[nodeID]; old != nil {
		_ = old.Close()
	}
	b.oscConns[nodeID] = pc
	b.mu.Unlock()

	go func() {
		buf := make([]byte, 4096)
		for {
			n, _, rerr := pc.ReadFrom(buf)
			if rerr != nil {
				return
			}
			if address, vals, ok := ParseOSCPacket(buf[:n]); ok {
				for i, v := range vals {
					ch := address
					if i > 0 {
						ch = fmt.Sprintf("%s_%d", address, i)
					}
					b.SetOSCChannel(nodeID, ch, v)
				}
			}
		}
	}()
	return pc.LocalAddr().String(), nil
}

// Close closes any active UDP OSC sockets.
func (b *LiveChannelBus) Close() {
	b.mu.Lock()
	for id, pc := range b.oscConns {
		_ = pc.Close()
		delete(b.oscConns, id)
	}
	b.mu.Unlock()
}

// ParseOSCPacket decodes a standard Open Sound Control (OSC 1.0) message packet in pure Go.
func ParseOSCPacket(pkt []byte) (string, []float64, bool) {
	if len(pkt) < 4 || pkt[0] != '/' {
		return "", nil, false
	}
	addrEnd := 0
	for addrEnd < len(pkt) && pkt[addrEnd] != 0 {
		addrEnd++
	}
	if addrEnd == 0 || addrEnd >= len(pkt) {
		return "", nil, false
	}
	addr := string(pkt[:addrEnd])
	pos := (addrEnd + 4) &^ 3
	if pos >= len(pkt) || pkt[pos] != ',' {
		return addr, nil, true
	}
	tagEnd := pos + 1
	for tagEnd < len(pkt) && pkt[tagEnd] != 0 {
		tagEnd++
	}
	tags := string(pkt[pos+1 : tagEnd])
	pos = (tagEnd + 4) &^ 3

	vals := make([]float64, 0, len(tags))
	for _, t := range tags {
		switch t {
		case 'f':
			if pos+4 > len(pkt) {
				return addr, vals, true
			}
			bits := binary.BigEndian.Uint32(pkt[pos : pos+4])
			vals = append(vals, float64(math.Float32frombits(bits)))
			pos += 4
		case 'i':
			if pos+4 > len(pkt) {
				return addr, vals, true
			}
			v := int32(binary.BigEndian.Uint32(pkt[pos : pos+4]))
			vals = append(vals, float64(v))
			pos += 4
		case 'T':
			vals = append(vals, 1)
		case 'F':
			vals = append(vals, 0)
		}
	}
	return addr, vals, true
}

// IngestDataJSON parses a JSON object payload (from HTTP POST / WebSocket / local file)
// and flattens top-level & nested numeric/string fields into DataCHOP channels for nodeID.
func (b *LiveChannelBus) IngestDataJSON(nodeID string, raw []byte) error {
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return err
	}
	nums := make(map[string]float64)
	strs := make(map[string]string)
	var flatten func(prefix string, m map[string]any)
	flatten = func(prefix string, m map[string]any) {
		for k, v := range m {
			key := k
			if prefix != "" {
				key = prefix + "." + k
			}
			switch tv := v.(type) {
			case float64:
				nums[key] = tv
			case bool:
				if tv {
					nums[key] = 1
				} else {
					nums[key] = 0
				}
			case string:
				strs[key] = tv
			case map[string]any:
				flatten(key, tv)
			}
		}
	}
	flatten("", obj)

	b.mu.Lock()
	b.dataNum[nodeID] = nums
	b.dataStr[nodeID] = strs
	b.mu.Unlock()
	return nil
}

type feedbackState struct {
	bufA      *engine.FrameBuffer
	bufB      *engine.FrameBuffer
	useA      bool
	lastReset uint64
}

// Runtime evaluates a unified DAG in topological order with per-frame single-evaluation caching.
type Runtime struct {
	Project *engine.Project
	Eval    *engine.Evaluator
	Bus     *LiveChannelBus
	Budget  float64 // ms per frame budget (default 16.6667ms)

	mu             sync.Mutex
	feedback       map[string]*feedbackState
	spoutSenders   map[string]*spout.Sender
	spoutReceivers map[string]*spout.Receiver
	spoutRecvChan  map[string]string
	shaders        map[string]*shader.LoadedShader
	shaderWatcher  *shader.Watcher
	onShaderReload func(path string, err error)
}

// NewRuntime creates a DAG evaluator attached to Project and Evaluator.
func NewRuntime(proj *engine.Project, eval *engine.Evaluator, bus *LiveChannelBus) *Runtime {
	if eval == nil {
		eval = engine.NewEvaluator()
	}
	if bus == nil {
		bus = NewLiveChannelBus()
	}
	rt := &Runtime{
		Project:        proj,
		Eval:           eval,
		Bus:            bus,
		Budget:         engine.DefaultLiveBudgetMS,
		feedback:       make(map[string]*feedbackState),
		spoutSenders:   make(map[string]*spout.Sender),
		spoutReceivers: make(map[string]*spout.Receiver),
		spoutRecvChan:  make(map[string]string),
		shaders:        make(map[string]*shader.LoadedShader),
	}
	rt.shaderWatcher = shader.NewWatcher(func(ls *shader.LoadedShader, err error) {
		rt.mu.Lock()
		cb := rt.onShaderReload
		rt.mu.Unlock()
		if cb != nil && ls != nil {
			cb(ls.Path, err)
		}
	})
	return rt
}

// SetOnShaderReload registers an optional callback invoked whenever a watched HLSL/ISF file hot-reloads.
func (rt *Runtime) SetOnShaderReload(fn func(path string, err error)) {
	rt.mu.Lock()
	rt.onShaderReload = fn
	rt.mu.Unlock()
}

// Close releases all Spout2 shared-memory handles, feedback buffers, and stops the shader watcher cleanly.
func (rt *Runtime) Close() {
	if rt == nil {
		return
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.shaderWatcher != nil {
		rt.shaderWatcher.Stop()
	}
	for id, s := range rt.spoutSenders {
		if s != nil {
			s.Close()
		}
		delete(rt.spoutSenders, id)
	}
	for id, r := range rt.spoutReceivers {
		if r != nil {
			r.Close()
		}
		delete(rt.spoutReceivers, id)
		delete(rt.spoutRecvChan, id)
	}
	clear(rt.feedback)
	clear(rt.shaders)
}

// EvaluateNode evaluates targetNodeID (and any needed upstream dependencies) strictly ONCE
// within the current DAG frame sequence, returning the cached result on subsequent references!
func (rt *Runtime) EvaluateNode(g *DAG, targetNodeID string, ctx engine.EvalContext) (*NodeResult, error) {
	if g == nil {
		return nil, fmt.Errorf("nil graph")
	}
	if res, ok := g.CachedResult(targetNodeID); ok {
		return res, res.Err
	}
	n := g.NodeByID(targetNodeID)
	if n == nil {
		return nil, fmt.Errorf("node %q not found", targetNodeID)
	}
	if ctx.Width <= 0 {
		ctx.Width = 640
	}
	if ctx.Height <= 0 {
		ctx.Height = 360
	}

	// Recursively evaluate upstream dependencies first (memoized by CachedResult!).
	upEdges := g.UpstreamEdges(targetNodeID)
	topInputs := make(map[string]*engine.FrameBuffer, len(upEdges))
	chopInputs := make(map[string]CHOPFrame, len(upEdges))
	for _, e := range upEdges {
		upRes, err := rt.EvaluateNode(g, e.FromNodeID, ctx)
		if err != nil {
			continue
		}
		if upRes.TOP != nil {
			topInputs[e.ToPortID] = upRes.TOP
		}
		if len(upRes.CHOP.Channels) > 0 || len(upRes.CHOP.Strings) > 0 {
			chopInputs[e.ToPortID] = upRes.CHOP
		}
	}

	t0 := time.Now()
	res := &NodeResult{}

	switch n.Kind {
	case KindCompTOP:
		fb := newBuffer(ctx.Width, ctx.Height)
		cp := engine.NewCompProvider(rt.Project, n.CompID, rt.Eval)
		subCtx := ctx
		subCtx.Overrides = n.Overrides
		subCtx.MediaInputs = topInputs
		res.Err = cp.ProvideFrame(subCtx, fb)
		res.TOP = fb

	case KindCompositeTOP:
		fb := newBuffer(ctx.Width, ctx.Height)
		a := topInputs["in_a"]
		b := topInputs["in_b"]
		blend := "normal"
		if v, ok := n.Params["blend"]; ok && v.String != "" {
			blend = strings.ToLower(v.String)
		}
		op := 1.0
		if v, ok := n.Params["opacity"]; ok {
			op = v.AsFloat()
		}
		compositeBuffers(fb, a, b, blend, op)
		res.TOP = fb

	case KindTransformTOP:
		fb := newBuffer(ctx.Width, ctx.Height)
		src := topInputs["in"]
		if src != nil {
			tx := n.Params["tx"].AsFloat()
			ty := n.Params["ty"].AsFloat()
			sc := n.Params["scale"].AsFloat()
			if sc <= 0 {
				sc = 1.0
			}
			rot := n.Params["rotate"].AsFloat()
			transformBuffer(fb, src, tx, ty, sc, rot)
		}
		res.TOP = fb

	case KindFeedbackTOP:
		res.TOP = rt.evaluateFeedbackTOP(n, topInputs["in"], ctx.Width, ctx.Height)

	case KindWarpTOP:
		fb := newBuffer(ctx.Width, ctx.Height)
		if src := topInputs["in"]; src != nil {
			slices := n.WarpSlices
			if len(slices) == 0 {
				slices = []live.WarpSlice{{
					ID:      n.ID,
					Name:    n.Name,
					Enabled: true,
					SrcRect: [4]float64{0, 0, 1, 1},
					DstCorners: [4][2]float64{
						{n.Params["tl_x"].AsFloat(), n.Params["tl_y"].AsFloat()},
						{n.Params["tr_x"].AsFloat(), n.Params["tr_y"].AsFloat()},
						{n.Params["br_x"].AsFloat(), n.Params["br_y"].AsFloat()},
						{n.Params["bl_x"].AsFloat(), n.Params["bl_y"].AsFloat()},
					},
					BlendLeft:  n.Params["blend_left"].AsFloat(),
					BlendRight: n.Params["blend_right"].AsFloat(),
					BlendTop:   n.Params["blend_top"].AsFloat(),
					BlendBot:   n.Params["blend_bottom"].AsFloat(),
					BlendGamma: n.Params["blend_gamma"].AsFloat(),
				}}
			}
			res.Err = live.RenderWarpSlices(fb, src, slices)
		}
		res.TOP = fb

	case KindSpoutOutTOP:
		src := topInputs["in"]
		if src == nil {
			src = newBuffer(ctx.Width, ctx.Height)
		}
		ch := "PVVVIUTLS_Out"
		if v, ok := n.Params["channel"]; ok && strings.TrimSpace(v.AsString()) != "" {
			ch = strings.TrimSpace(v.AsString())
		}
		res.Err = rt.sendSpoutFrame(n.ID, ch, src)
		res.TOP = src

	case KindSpoutInTOP:
		fb := newBuffer(ctx.Width, ctx.Height)
		ch := "PVVVIUTLS_Out"
		if v, ok := n.Params["channel"]; ok && strings.TrimSpace(v.AsString()) != "" {
			ch = strings.TrimSpace(v.AsString())
		}
		res.Err = rt.receiveSpoutFrame(n.ID, ch, fb)
		res.TOP = fb

	case KindShaderTOP:
		fb := newBuffer(ctx.Width, ctx.Height)
		res.Err = rt.evaluateShaderTOP(n, fb, topInputs["in"], ctx)
		res.TOP = fb

	case KindLFOCHOP:
		tSec := ctx.TimeSeconds
		if ctx.Clock != nil {
			tSec = ctx.Clock.TimeSeconds
		}
		freq := n.Params["freq"].AsFloat()
		if freq <= 0 {
			freq = 1
		}
		amp := n.Params["amp"].AsFloat()
		off := n.Params["offset"].AsFloat()
		wave := n.Params["wave"].String
		phase := math.Mod(tSec*freq, 1.0)
		if phase < 0 {
			phase += 1.0
		}
		var raw float64
		switch wave {
		case "triangle":
			raw = 1.0 - 4.0*math.Abs(phase-0.5)
		case "saw":
			raw = 2.0*phase - 1.0
		case "square":
			if phase < 0.5 {
				raw = 1.0
			} else {
				raw = -1.0
			}
		default:
			raw = math.Sin(phase * 2.0 * math.Pi)
		}
		res.CHOP = CHOPFrame{
			Channels: map[string]float64{
				"out":   off + raw*amp,
				"phase": phase,
			},
		}

	case KindAudioFFTCHOP:
		gain := n.Params["gain"].AsFloat()
		if gain <= 0 {
			gain = 1
		}
		res.CHOP = CHOPFrame{Channels: rt.computeAudioBands(gain)}

	case KindOSCMIDICHOP:
		ch := make(map[string]float64)
		rt.Bus.mu.RLock()
		for k, v := range rt.Bus.osc[n.ID] {
			ch[k] = v
		}
		rt.Bus.mu.RUnlock()
		res.CHOP = CHOPFrame{Channels: ch}

	case KindDataCHOP:
		nums := make(map[string]float64)
		strs := make(map[string]string)
		rt.Bus.mu.RLock()
		for k, v := range rt.Bus.dataNum[n.ID] {
			nums[k] = v
		}
		for k, v := range rt.Bus.dataStr[n.ID] {
			strs[k] = v
		}
		rt.Bus.mu.RUnlock()
		res.CHOP = CHOPFrame{Channels: nums, Strings: strs}

	case KindRigNode:
		res.TOP, res.CHOP, res.Err = rt.evaluateRigNode(n, ctx, topInputs)

	case KindSubPatchIn:
		if in := topInputs["in"]; in != nil {
			res.TOP = in
		} else if ext := ctx.MediaInputs["in"]; ext != nil {
			res.TOP = ext
		} else {
			res.TOP = newBuffer(ctx.Width, ctx.Height)
		}

	case KindOutTOP, KindSubPatchOut:
		if in := topInputs["in"]; in != nil {
			res.TOP = in
		} else {
			res.TOP = newBuffer(ctx.Width, ctx.Height)
		}

	default:
		res.TOP = topInputs["in"]
	}

	res.EvalMS = measureElapsedMS(t0)
	g.storeResult(targetNodeID, res, rt.Budget)
	return res, res.Err
}

// EvaluateAll evaluates the entire DAG in topological order and publishes CHOP snapshots for goja.
func (rt *Runtime) EvaluateAll(g *DAG, ctx engine.EvalContext) error {
	if g == nil {
		return nil
	}
	order, err := g.TopologicalOrder()
	if err != nil {
		return err
	}
	g.BeginFrame()
	for _, n := range order {
		_, _ = rt.EvaluateNode(g, n.ID, ctx)
	}
	g.PublishCHOPSnapshot()
	return nil
}

func (rt *Runtime) computeAudioBands(gain float64) map[string]float64 {
	rt.Bus.mu.RLock()
	samples := append([]float32(nil), rt.Bus.audioPCM...)
	rt.Bus.mu.RUnlock()

	if len(samples) < 32 {
		return map[string]float64{"bass": 0, "mid": 0, "treble": 0, "rms": 0, "peak": 0}
	}
	n := len(samples)
	if n > 256 {
		n = 256
		samples = samples[len(samples)-256:]
	}
	var sumSq, peak float64
	for _, s := range samples {
		v := math.Abs(float64(s))
		sumSq += v * v
		if v > peak {
			peak = v
		}
	}
	rms := math.Sqrt(sumSq / float64(n))

	// Direct Goertzel/DFT energy across low (bass), mid, and high (treble) bins (zero allocations).
	binEnergy := func(kMin, kMax int) float64 {
		if kMax <= kMin {
			return 0
		}
		var total float64
		invN := 2.0 * math.Pi / float64(n)
		for k := kMin; k < kMax; k++ {
			var re, im float64
			w := invN * float64(k)
			for i := 0; i < n; i++ {
				ang := w * float64(i)
				x := float64(samples[i])
				re += x * math.Cos(ang)
				im -= x * math.Sin(ang)
			}
			total += math.Hypot(re, im) / float64(n)
		}
		return (total / float64(kMax-kMin)) * gain
	}

	return map[string]float64{
		"bass":   math.Min(1.5, binEnergy(1, 5)*2.5),
		"mid":    math.Min(1.5, binEnergy(5, 24)*3.0),
		"treble": math.Min(1.5, binEnergy(24, 64)*4.0),
		"rms":    math.Min(1.5, rms*gain),
		"peak":   math.Min(1.5, peak*gain),
	}
}

func newBuffer(w, h int) *engine.FrameBuffer {
	return &engine.FrameBuffer{Width: w, Height: h, Pixels: make([]byte, w*h*4)}
}

func compositeBuffers(dst, a, b *engine.FrameBuffer, blend string, opacity float64) {
	if dst == nil {
		return
	}
	n := dst.Width * dst.Height * 4
	if a != nil && len(a.Pixels) >= n {
		copy(dst.Pixels[:n], a.Pixels[:n])
	}
	if b == nil || len(b.Pixels) < n || opacity <= 0 {
		return
	}
	if opacity > 1 {
		opacity = 1
	}
	for i := 0; i < n; i += 4 {
		sa := (float64(b.Pixels[i+3]) / 255.0) * opacity
		if sa <= 0 {
			continue
		}
		dr := float64(dst.Pixels[i]) / 255.0
		dg := float64(dst.Pixels[i+1]) / 255.0
		db := float64(dst.Pixels[i+2]) / 255.0
		da := float64(dst.Pixels[i+3]) / 255.0

		sr := float64(b.Pixels[i]) / 255.0
		sg := float64(b.Pixels[i+1]) / 255.0
		sb := float64(b.Pixels[i+2]) / 255.0

		var br, bg, bb float64
		switch blend {
		case "add":
			br, bg, bb = math.Min(1, dr+sr), math.Min(1, dg+sg), math.Min(1, db+sb)
		case "screen":
			br, bg, bb = 1-(1-dr)*(1-sr), 1-(1-dg)*(1-sg), 1-(1-db)*(1-sb)
		case "multiply":
			br, bg, bb = dr*sr, dg*sg, db*sb
		default:
			br, bg, bb = sr, sg, sb
		}
		or := dr*(1-sa) + br*sa
		og := dg*(1-sa) + bg*sa
		ob := db*(1-sa) + bb*sa
		oa := sa + da*(1-sa)
		dst.Pixels[i] = clampU8(or * 255)
		dst.Pixels[i+1] = clampU8(og * 255)
		dst.Pixels[i+2] = clampU8(ob * 255)
		dst.Pixels[i+3] = clampU8(oa * 255)
	}
}

func transformBuffer(dst, src *engine.FrameBuffer, tx, ty, scale, rotDeg float64) {
	if dst == nil || src == nil || dst.Width <= 0 || dst.Height <= 0 || src.Width <= 0 || src.Height <= 0 {
		return
	}
	w, h := dst.Width, dst.Height
	sw, sh := src.Width, src.Height
	rad := -rotDeg * math.Pi / 180.0
	cosR, sinR := math.Cos(rad), math.Sin(rad)
	invScale := 1.0 / math.Max(0.01, scale)
	cx, cy := float64(w)*0.5, float64(h)*0.5
	scx, scy := float64(sw)*0.5, float64(sh)*0.5
	offX, offY := tx*float64(w)*0.5, ty*float64(h)*0.5

	for y := 0; y < h; y++ {
		dy := (float64(y) - cy - offY) * invScale
		for x := 0; x < w; x++ {
			dx := (float64(x) - cx - offX) * invScale
			sx := int(math.Round(dx*cosR - dy*sinR + scx))
			sy := int(math.Round(dx*sinR + dy*cosR + scy))
			if sx < 0 || sx >= sw || sy < 0 || sy >= sh {
				continue
			}
			si := (sy*sw + sx) * 4
			di := (y*w + x) * 4
			copy(dst.Pixels[di:di+4], src.Pixels[si:si+4])
		}
	}
}

func clampU8(v float64) byte {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return byte(v + 0.5)
}
