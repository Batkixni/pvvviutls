package engine

import (
	"encoding/json"
	"sync"

	"avvvi/internal/param"
)

// EasingType defines how a keyframe interpolates to the next keyframe.
type EasingType string

const (
	EasingLinear    EasingType = "linear"
	EasingEaseIn    EasingType = "ease_in"
	EasingEaseOut   EasingType = "ease_out"
	EasingEaseInOut EasingType = "ease_in_out"
	EasingBezier    EasingType = "bezier"
	EasingHold      EasingType = "hold"
)

// CubicBezier defines CSS/AE-style cubic-bezier control points (x1, y1, x2, y2).
type CubicBezier struct {
	X1, Y1 float64
	X2, Y2 float64
}

// Keyframe stores a value at a specific frame along with outgoing easing/bezier handles.
type Keyframe struct {
	Frame  int
	Value  float64
	Easing EasingType
	Bezier CubicBezier
}

// ParamSpec describes a numeric parameter with optional keyframes, AE expressions, and native plugin bindings.
type ParamSpec struct {
	Key           string
	Label         string
	Unit          string
	Value         float64
	Default       float64
	Min           float64
	Max           float64
	Step          float64
	Keyframes     []Keyframe
	Expression    string   `json:"expression,omitempty"`      // AE-compatible expression (wiggle, loopOut, time, linear, ease...)
	PluginGroup   string   `json:"plugin_group,omitempty"`
	PluginType    string   `json:"plugin_type,omitempty"`     // slider | angle | popup | checkbox | color | point | button
	PluginAex     string   `json:"plugin_aex,omitempty"`      // float | int | angle | popup | checkbox | color | point | button
	PluginIndex   int      `json:"plugin_index,omitempty"`    // aex-helper PF_ParamIndex
	PluginParamID string   `json:"plugin_param_id,omitempty"` // ofx-helper parameter ID
	Options       []string `json:"options,omitempty"`         // popup choices
}

// IsPluginParam reports whether this ParamSpec maps to a live fx-helpers plugin parameter.
func (p ParamSpec) IsPluginParam() bool {
	return p.PluginIndex > 0 || p.PluginParamID != "" || p.PluginType != ""
}

// BlendMode determines how a layer composites onto layers beneath it.
type BlendMode string

const (
	BlendNormal   BlendMode = "normal"
	BlendAdd      BlendMode = "add"
	BlendScreen   BlendMode = "screen"
	BlendMultiply BlendMode = "multiply"
	BlendOverlay  BlendMode = "overlay"
)

// ClipKind classifies what a timeline clip generates or controls (AE + AviUtl semantics).
type ClipKind string

const (
	ClipKindSolid      ClipKind = "solid"
	ClipKindShape      ClipKind = "shape"
	ClipKindShader     ClipKind = "shader"
	ClipKindMedia      ClipKind = "media"
	ClipKindPlugin     ClipKind = "plugin"
	ClipKindGroup      ClipKind = "group"
	ClipKindFilter     ClipKind = "filter"
	ClipKindAdjustment ClipKind = "adjustment"
	ClipKindCamera     ClipKind = "camera"
	ClipKindText       ClipKind = "text"
	ClipKindScript     ClipKind = "script"
	ClipKindComp       ClipKind = "comp"
	ClipKindWeb        ClipKind = "web"
)

// TextProps holds dedicated typographic settings for Text Layers (vector TrueType glyphs).
type TextProps struct {
	Content     string  `json:"content"`
	FontFamily  string  `json:"font_family"` // 微軟正黑體, Segoe UI, 游ゴシック, Consolas, Arial, Georgia
	FontSize    float64 `json:"font_size"`   // px at reference 360p/1080p height
	Tracking    float64 `json:"tracking"`    // extra letter spacing (px)
	LineHeight  float64 `json:"line_height"` // multiplier (default 1.25)
	Align       string  `json:"align"`       // left | center | right
	StrokeWidth float64 `json:"stroke_width"`
	StrokeR     float64 `json:"stroke_r"`
	StrokeG     float64 `json:"stroke_g"`
	StrokeB     float64 `json:"stroke_b"`
	Reveal      float64 `json:"reveal"`   // 0..1 typewriter reveal
	WaveAmp     float64 `json:"wave_amp"` // per-character wave amplitude (px)
}

// ShapeProps holds dedicated parametric vector geometry settings for Shape Layers.
type ShapeProps struct {
	Kind          string  `json:"kind"` // ring | rect | polygon | star | crosshair
	FillEnabled   bool    `json:"fill_enabled"`
	StrokeEnabled bool    `json:"stroke_enabled"`
	StrokeWidth   float64 `json:"stroke_width"` // px
	StrokeR       float64 `json:"stroke_r"`
	StrokeG       float64 `json:"stroke_g"`
	StrokeB       float64 `json:"stroke_b"`
	CornerRadius  float64 `json:"corner_radius"` // 0..1
	Points        int     `json:"points"`        // 3..16
	InnerRatio    float64 `json:"inner_ratio"`   // 0.15..0.95
	TrimStart     float64 `json:"trim_start"`    // 0..100 %
	TrimEnd       float64 `json:"trim_end"`      // 0..100 %
	TrimOffset    float64 `json:"trim_offset"`   // degrees
}

// DefaultTextProps returns sensible typography defaults for a new Text Layer.
func DefaultTextProps(text string) *TextProps {
	if text == "" {
		text = "PVVVIUTLS"
	}
	return &TextProps{
		Content:     text,
		FontFamily:  "微軟正黑體",
		FontSize:    52,
		Tracking:    2,
		LineHeight:  1.25,
		Align:       "center",
		StrokeWidth: 2,
		StrokeR:     0.06, StrokeG: 0.08, StrokeB: 0.12,
		Reveal:  1.0,
		WaveAmp: 0,
	}
}

// DefaultShapeProps returns sensible parametric vector defaults for a Shape Layer.
func DefaultShapeProps(kind string) *ShapeProps {
	if kind == "" {
		kind = "ring"
	}
	return &ShapeProps{
		Kind:          kind,
		FillEnabled:   false,
		StrokeEnabled: true,
		StrokeWidth:   6,
		StrokeR:       0.38, StrokeG: 0.80, StrokeB: 1.0,
		CornerRadius:  0.18,
		Points:        5,
		InnerRatio:    0.45,
		TrimStart:     0,
		TrimEnd:       100,
		TrimOffset:    0,
	}
}

// MaskMode controls how a LayerMask combines with previous masks on the same layer.
type MaskMode string

const (
	MaskAdd       MaskMode = "add"
	MaskSubtract  MaskMode = "subtract"
	MaskIntersect MaskMode = "intersect"
	MaskNone      MaskMode = "none"
)

// LayerMask represents a single stackable vector mask on a layer (Rectangle, Ellipse, or Polygon Path).
type LayerMask struct {
	ID       string       `json:"id"`
	Name     string       `json:"name"`
	Mode     MaskMode     `json:"mode"`
	Inverted bool         `json:"inverted,omitempty"`
	Shape    string       `json:"shape"` // "rect" | "ellipse" | "path"
	Points   [][2]float64 `json:"points,omitempty"`
	Params   []ParamSpec  `json:"params,omitempty"` // pos_x, pos_y, width, height, feather, opacity, expansion
}

// Param returns a pointer to the named mask parameter, or nil if absent.
func (m *LayerMask) Param(key string) *ParamSpec {
	for i := range m.Params {
		if m.Params[i].Key == key {
			return &m.Params[i]
		}
	}
	return nil
}

// DefaultLayerMask creates a ready-to-use keyframeable mask on a layer.
func DefaultLayerMask(id, name, shape string) LayerMask {
	if shape == "" {
		shape = "rect"
	}
	if name == "" {
		name = "Mask 1"
	}
	return LayerMask{
		ID:    id,
		Name:  name,
		Mode:  MaskAdd,
		Shape: shape,
		Params: []ParamSpec{
			{Key: "pos_x", Label: "Mask X", Unit: "", Value: 0, Default: 0, Min: -1, Max: 1, Step: 0.01},
			{Key: "pos_y", Label: "Mask Y", Unit: "", Value: 0, Default: 0, Min: -1, Max: 1, Step: 0.01},
			{Key: "width", Label: "Mask Width", Unit: "", Value: 0.55, Default: 0.55, Min: 0.02, Max: 2.0, Step: 0.01},
			{Key: "height", Label: "Mask Height", Unit: "", Value: 0.55, Default: 0.55, Min: 0.02, Max: 2.0, Step: 0.01},
			{Key: "feather", Label: "Mask Feather", Unit: "px", Value: 0, Default: 0, Min: 0, Max: 80, Step: 1},
			{Key: "opacity", Label: "Mask Opacity", Unit: "", Value: 1.0, Default: 1.0, Min: 0, Max: 1, Step: 0.01},
			{Key: "expansion", Label: "Mask Expansion", Unit: "px", Value: 0, Default: 0, Min: -120, Max: 120, Step: 1},
		},
	}
}

// ClipEffect is a stackable effect applied directly to a layer (built-in FX or .aex/.ofx plugin via fx-helpers).
type ClipEffect struct {
	ID              string      `json:"id"`
	Name            string      `json:"name"`
	Kind            string      `json:"kind"` // "blur" | "glow" | "color_grade" | "mirror" | "displace" | "pixelate" | "chromatic" | "plugin"
	Enabled         bool        `json:"enabled"`
	PluginPath      string      `json:"plugin_path,omitempty"`
	PluginEffectID  string      `json:"plugin_effect_id,omitempty"`
	PluginHelper    string      `json:"plugin_helper,omitempty"`
	PluginHasDialog bool        `json:"plugin_has_dialog,omitempty"`
	Params          []ParamSpec `json:"params,omitempty"`
}

// Param returns a pointer to the named effect parameter, or nil if absent.
func (ef *ClipEffect) Param(key string) *ParamSpec {
	for i := range ef.Params {
		if ef.Params[i].Key == key {
			return &ef.Params[i]
		}
	}
	return nil
}

// Clip is a timed element on a Timeline layer that maps to a DAG sub-patch node.
type Clip struct {
	ID           string
	Name         string
	Kind         ClipKind
	LayerIndex   int
	StartFrame   int
	Duration     int
	Blend        BlendMode
	ColorR       float64
	ColorG       float64
	ColorB       float64
	NodeID       string
	AssetID         string // Optional MediaAsset ID for real image/media layers
	MediaFit        string // contain | cover | original
	GradientMode    string // solid | radial | linear (for ClipKindSolid)
	PluginPath      string       `json:"plugin_path,omitempty"`       // Absolute path to .aex / .ofx binary
	PluginEffectID  string       `json:"plugin_effect_id,omitempty"`  // Effect ID (for multi-effect OFX bundles)
	PluginHelper    string       `json:"plugin_helper,omitempty"`     // "aex-helper" | "ofx-helper"
	PluginHasDialog bool         `json:"plugin_has_dialog,omitempty"` // Whether plugin exposes native Options dialog
	CompID           string            `json:"comp_id,omitempty"`           // Nested Composition ID for ClipKindComp (Pre-Comp)
	TrackMatteClipID string            `json:"track_matte_clip_id,omitempty"` // Alpha Track Matte base clip (e.g. PSD Clipping Mask)
	Is3D             bool              `json:"is_3d,omitempty"`             // Independent per-layer 2.5D/3D mode toggle
	MotionBlur      bool         `json:"motion_blur,omitempty"`       // Per-layer motion blur toggle
	AnchorX         float64      `json:"anchor_x,omitempty"`          // Normalized pivot X (-0.5..+0.5)
	AnchorY         float64      `json:"anchor_y,omitempty"`          // Normalized pivot Y (-0.5..+0.5)
	PathPoints      [][2]float64 `json:"path_points,omitempty"`       // Pen Tool vector vertices in [-0.5..0.5]
	Text            *TextProps
	Shape           *ShapeProps
	Effects         []ClipEffect `json:"effects,omitempty"` // Stackable layer effects
	Masks           []LayerMask  `json:"masks,omitempty"`   // Stackable layer masks
	SubPatch        *NodeGraph        `json:"sub_patch,omitempty"`         // Optional Studio per-layer local node sub-patch
	WebManifestPath string            `json:"web_manifest_path,omitempty"` // Folder or pvv-web.json path for ClipKindWeb
	WebStrings      map[string]string `json:"web_strings,omitempty"`       // Non-numeric string/color/media params for ClipKindWeb
	Params          []ParamSpec
	Enabled         bool
	Midpoints       []int
	TargetRange     int
	TextContent     string
	ScriptCode      string
}

// EndFrame returns the exclusive end frame of the clip.
func (c *Clip) EndFrame() int {
	return c.StartFrame + c.Duration
}

// ContainsFrame reports whether frame falls inside [StartFrame, EndFrame).
func (c *Clip) ContainsFrame(frame int) bool {
	return c.Enabled && frame >= c.StartFrame && frame < c.StartFrame+c.Duration
}

// Param returns a pointer to the named parameter, or nil if absent.
func (c *Clip) Param(key string) *ParamSpec {
	for i := range c.Params {
		if c.Params[i].Key == key {
			return &c.Params[i]
		}
	}
	return nil
}

// EnsureParam returns an existing ParamSpec by key or appends a new keyframeable ParamSpec.
func (c *Clip) EnsureParam(key, label, unit string, val, def, minV, maxV, step float64) *ParamSpec {
	if p := c.Param(key); p != nil {
		return p
	}
	c.Params = append(c.Params, ParamSpec{
		Key: key, Label: label, Unit: unit,
		Value: val, Default: def, Min: minV, Max: maxV, Step: step,
	})
	return &c.Params[len(c.Params)-1]
}

// AddMidpoint splits this Clip at localFrame (AviUtl Midpoint semantics) and records a
// segment keyframe on every existing parameter so each segment can carry an independent easing curve.
func (c *Clip) AddMidpoint(localFrame int) bool {
	if c == nil || localFrame <= 0 || localFrame >= c.Duration {
		return false
	}
	for _, m := range c.Midpoints {
		if m == localFrame {
			return false
		}
	}
	c.Midpoints = append(c.Midpoints, localFrame)
	// Sort midpoints ascending
	for i := len(c.Midpoints) - 1; i > 0 && c.Midpoints[i] < c.Midpoints[i-1]; i-- {
		c.Midpoints[i], c.Midpoints[i-1] = c.Midpoints[i-1], c.Midpoints[i]
	}
	// Stamp interpolated segment keyframe on every animated or transform parameter
	for pi := range c.Params {
		pr := &c.Params[pi]
		has := false
		for _, kf := range pr.Keyframes {
			if kf.Frame == localFrame {
				has = true
				break
			}
		}
		if has {
			continue
		}
		val := EvalParam(pr, localFrame)
		if len(pr.Keyframes) == 0 && (pr.Key == "pos_x" || pr.Key == "pos_y" || pr.Key == "scale" || pr.Key == "rotation" || pr.Key == "opacity") {
			pr.Keyframes = append(pr.Keyframes,
				Keyframe{Frame: 0, Value: pr.Value, Easing: EasingEaseInOut},
				Keyframe{Frame: localFrame, Value: val, Easing: EasingEaseInOut},
				Keyframe{Frame: max(1, c.Duration-1), Value: pr.Value, Easing: EasingLinear},
			)
		} else if len(pr.Keyframes) > 0 {
			pr.Keyframes = append(pr.Keyframes, Keyframe{Frame: localFrame, Value: val, Easing: EasingEaseInOut})
			for i := len(pr.Keyframes) - 1; i > 0 && pr.Keyframes[i].Frame < pr.Keyframes[i-1].Frame; i-- {
				pr.Keyframes[i], pr.Keyframes[i-1] = pr.Keyframes[i-1], pr.Keyframes[i]
			}
		}
	}
	return true
}

// Layer is a single horizontal track in the Timeline.
type Layer struct {
	ID     string
	Name   string
	Index  int
	Muted  bool
	Solo   bool
	Locked bool
}

// ProjectFolder organizes MediaAssets and Compositions inside the Project panel.
type ProjectFolder struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	ParentID string `json:"parent_id,omitempty"`
	Expanded bool   `json:"expanded"`
}

// ExposedParam binds an internal layer property of a Composition to the unified
// ParamSchema so Live CompTOP instances, Web Control Surface, and MCP can override
// it per-instance (and `media` bindings automatically create TOP image input pins).
type ExposedParam struct {
	ID         string           `json:"id"`
	ClipID     string           `json:"clip_id"`
	PropKey    string           `json:"prop_key"` // "text" | "color" | "media" | "pos_x" | "pos_y" | "scale" | "rotation" | "opacity" | "trigger" | effect param key
	Descriptor param.Descriptor `json:"descriptor"`
}

// Scene holds layers, clips, optics, exposed Live parameters, and the associated live DAG patch graph for one Composition.
type Scene struct {
	ID                string  `json:"id"`
	Name              string  `json:"name"`
	FolderID          string  `json:"folder_id,omitempty"`
	Width             int     `json:"width,omitempty"`
	Height            int     `json:"height,omitempty"`
	FPS               float64 `json:"fps,omitempty"`
	DurationFrames    int     `json:"duration_frames,omitempty"`
	MotionBlurEnabled bool    `json:"motion_blur_enabled,omitempty"`
	ShutterAngle      float64 `json:"shutter_angle,omitempty"`
	ShutterSamples    int     `json:"shutter_samples,omitempty"`
	SlowShutterFPS    float64 `json:"slow_shutter_fps,omitempty"`
	Layers            []Layer
	Clips             []*Clip
	ExposedParams     []ExposedParam `json:"exposed_params,omitempty"`
	Graph             *NodeGraph
}

// ProjectNote stores a plain-text user note persisted inside the .pvv project file.
type ProjectNote struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Content string `json:"content"`
}

// Project is the root document state shared across all windows and RPC/MCP clients.
type Project struct {
	mu sync.RWMutex

	Name              string
	Width             int
	Height            int
	FPS               float64
	DurationFrames    int
	StackTopFirst     bool    `json:"stack_top_first,omitempty"`     // false=Bottom-on-top (AviUtl), true=Top-on-top (AE)
	MotionBlurEnabled bool    `json:"motion_blur_enabled,omitempty"` // Master comp motion blur switch
	ShutterAngle      float64 `json:"shutter_angle,omitempty"`       // 0..360 deg (default 180)
	ShutterSamples    int     `json:"shutter_samples,omitempty"`     // Sub-frame samples (2..8)
	SlowShutterFPS    float64 `json:"slow_shutter_fps,omitempty"`    // 0=off; e.g. 12/8 for slow-shutter stepped frame feel
	ActiveCompID      string  `json:"active_comp_id,omitempty"`
	Scene             *Scene
	Comps             []*Scene        `json:"comps,omitempty"`
	Folders           []ProjectFolder `json:"folders,omitempty"`
	Notes             []ProjectNote   `json:"notes,omitempty"`
	Media             []*MediaAsset
	ProjectionMapping json.RawMessage `json:"projection_mapping,omitempty"` // Persisted Arena/TD WarpSlices JSON
}

// RLock acquires a read lock on the project.
func (p *Project) RLock() { p.mu.RLock() }

// RUnlock releases the read lock on the project.
func (p *Project) RUnlock() { p.mu.RUnlock() }

// Lock acquires a write lock on the project.
func (p *Project) Lock() { p.mu.Lock() }

// Unlock releases the write lock on the project.
func (p *Project) Unlock() { p.mu.Unlock() }

// ClipByID finds a clip by ID (caller holds at least RLock).
func (p *Project) ClipByID(id string) *Clip {
	if p.Scene == nil {
		return nil
	}
	for _, c := range p.Scene.Clips {
		if c.ID == id {
			return c
		}
	}
	return nil
}

// CameraState holds evaluated 2.5D/3D camera & optical parameters (DOF, Aperture, Shutter).
type CameraState struct {
	Active         bool
	X, Y, Z        float64
	RotX, RotY     float64
	FocalLength    float64
	DOF            float64 // Blur level 0..1
	FocusDistance  float64 // Focal plane Z distance
	Aperture       float64 // Optical aperture f-stop spread (0..2)
	ShutterAngle   float64 // Degrees 0..360
	SlowShutterFPS float64 // Stepped shutter cadence (0=off)
}

// EvaluatedPluginParam carries a single frame-evaluated plugin parameter value to fx-helpers.
type EvaluatedPluginParam struct {
	ID    string
	Index int
	Aex   string
	Type  string
	Value float64
}

// EvaluatedClipEffect holds the frame-evaluated values for one stacked effect on a layer.
type EvaluatedClipEffect struct {
	ID             string
	Name           string
	Kind           string
	PluginPath     string
	PluginEffectID string
	PluginHelper   string
	PluginParams   []EvaluatedPluginParam
	Values         map[string]float64
}

// EvaluatedMask holds the frame-evaluated geometry & softness for one stacked mask on a layer.
type EvaluatedMask struct {
	Mode      MaskMode
	Inverted  bool
	Shape     string
	Points    [][2]float64
	PosX      float64
	PosY      float64
	Width     float64
	Height    float64
	Feather   float64
	Opacity   float64
	Expansion float64
}

// EvaluatedClip holds the deterministic parameter values for a clip at a given frame.
type EvaluatedClip struct {
	ClipID          string
	Name            string
	Kind            ClipKind
	LayerIndex      int
	LocalFrame      int
	Progress        float64
	Blend           BlendMode
	ColorR          float64
	ColorG          float64
	ColorB          float64
	NodeID          string
	AssetW          int
	AssetH          int
	AssetPixels     []byte
	MediaFit        string
	GradientMode    string
	PluginPath      string
	PluginEffectID  string
	PluginHelper    string
	PluginParams    []EvaluatedPluginParam
	Effects         []EvaluatedClipEffect
	Masks           []EvaluatedMask
	SubPatchFX      []EvaluatedNodeFX
	WebManifestPath string
	WebParams       map[string]param.Value
	CompID          string
	Is3D            bool
	MotionBlur      bool
	AnchorX         float64
	AnchorY         float64
	RotX            float64
	RotY            float64
	DOFBlur         float64
	PathPoints      [][2]float64
	Text            *TextProps
	Shape           *ShapeProps
	TargetRange     int
	TextContent     string

	PosX       float64
	PosY       float64
	PosZ       float64
	Scale      float64
	Rotation   float64
	Opacity    float64
	ParamA     float64
	ParamB     float64
	ParamC     float64
	WorkerDead bool
}

// SceneState is the deterministic result of Evaluate(frame).
type SceneState struct {
	Frame       int
	TimeSeconds float64
	Width       int
	Height      int
	FPS         float64
	Camera      CameraState
	ActiveClips []EvaluatedClip
	NodeFX      []EvaluatedNodeFX
	SignalPulse float64
}
