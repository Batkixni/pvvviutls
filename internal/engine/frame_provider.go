package engine

import (
	"fmt"

	"avvvi/internal/param"
)

// EvalContext carries frame, time, live clock, parameter overrides, and external TOP media inputs
// into any FrameProvider (Timeline Pull or Live Graph Push).
type EvalContext struct {
	Frame       int
	TimeSeconds float64
	FPS         float64
	Width       int
	Height      int
	Clock       *ClockSnapshot
	Overrides   map[string]param.Value
	MediaInputs map[string]*FrameBuffer
}

// FrameProvider is the unified evaluable image source interface shared by Compositions,
// Live Graph TOPs, Web Sources, and Rigs so both Pull (Studio Timeline) and Push (LiveTicker)
// execution paths evaluate them identically.
type FrameProvider interface {
	ProviderID() string
	ProvideFrame(ctx EvalContext, dst *FrameBuffer) error
}

// CompProvider wraps a Composition (Scene) inside a Project as a FrameProvider.
type CompProvider struct {
	Project *Project
	CompID  string
	Eval    *Evaluator
}

// NewCompProvider creates a FrameProvider targeting compID (empty targets ActiveComp/Scene).
func NewCompProvider(proj *Project, compID string, eval *Evaluator) *CompProvider {
	if eval == nil {
		eval = NewEvaluator()
	}
	return &CompProvider{
		Project: proj,
		CompID:  compID,
		Eval:    eval,
	}
}

// ProviderID returns the target Composition ID.
func (cp *CompProvider) ProviderID() string {
	if cp.CompID != "" {
		return cp.CompID
	}
	if cp.Project != nil && cp.Project.Scene != nil {
		return cp.Project.Scene.ID
	}
	return "comp-main"
}

// ProvideFrame evaluates the target Composition at ctx.Frame (or derived from ctx.TimeSeconds)
// and renders it into dst. Supports CompInstance Overrides and MediaInputs transparently.
func (cp *CompProvider) ProvideFrame(ctx EvalContext, dst *FrameBuffer) error {
	if cp == nil || cp.Project == nil || dst == nil {
		return fmt.Errorf("comp provider: nil project or destination buffer")
	}
	if cp.Eval == nil {
		cp.Eval = NewEvaluator()
	}

	cp.Project.RLock()
	sc := cp.Project.Scene
	if cp.CompID != "" {
		if found := cp.Project.CompByID(cp.CompID); found != nil {
			sc = found
		}
	}
	if sc == nil {
		cp.Project.RUnlock()
		return fmt.Errorf("comp provider: composition %q not found", cp.CompID)
	}
	fps := ctx.FPS
	if fps <= 0 {
		fps = sc.FPS
	}
	if fps <= 0 {
		fps = cp.Project.FPS
	}
	if fps <= 0 {
		fps = 60
	}
	frame := ctx.Frame
	if frame == 0 && ctx.TimeSeconds > 0 {
		dur := sc.DurationFrames
		if dur <= 0 {
			dur = cp.Project.DurationFrames
		}
		frame = int(ctx.TimeSeconds * fps)
		if dur > 0 {
			frame = frame % dur
		}
	}
	// Create a lightweight shallow Project view pointing at the target composition so
	// concurrent Live evaluation of secondary comps never mutates Project.Scene!
	view := Project{
		Name:              cp.Project.Name,
		Width:             sc.Width,
		Height:            sc.Height,
		FPS:               fps,
		DurationFrames:    sc.DurationFrames,
		StackTopFirst:     cp.Project.StackTopFirst,
		MotionBlurEnabled: sc.MotionBlurEnabled,
		ShutterAngle:      sc.ShutterAngle,
		ShutterSamples:    sc.ShutterSamples,
		SlowShutterFPS:    sc.SlowShutterFPS,
		ActiveCompID:      sc.ID,
		Scene:             sc,
		Comps:             cp.Project.Comps,
		Media:             cp.Project.Media,
	}
	if view.Width <= 0 {
		view.Width = cp.Project.Width
	}
	if view.Height <= 0 {
		view.Height = cp.Project.Height
	}
	if view.DurationFrames <= 0 {
		view.DurationFrames = cp.Project.DurationFrames
	}
	cp.Project.RUnlock()

	var st SceneState
	st = cp.Eval.Evaluate(&view, frame, &st)
	if len(ctx.Overrides) > 0 || len(ctx.MediaInputs) > 0 {
		applyCompOverrides(&st, sc, ctx.Overrides, ctx.MediaInputs)
	}
	cp.Eval.RenderInto(&st, dst)
	return nil
}

// applyCompOverrides applies per-instance ExposedParams overrides and TOP media pin inputs
// onto an evaluated SceneState without mutating the source Composition template!
func applyCompOverrides(st *SceneState, sc *Scene, overrides map[string]param.Value, mediaInputs map[string]*FrameBuffer) {
	if st == nil || sc == nil {
		return
	}
	for _, exp := range sc.ExposedParams {
		ov, hasOv := overrides[exp.ID]
		topIn := mediaInputs[exp.ID]
		if !hasOv && topIn == nil {
			continue
		}
		for i := range st.ActiveClips {
			ec := &st.ActiveClips[i]
			if ec.ClipID != exp.ClipID {
				continue
			}
			if topIn != nil && topIn.Width > 0 && topIn.Height > 0 && len(topIn.Pixels) >= topIn.Width*topIn.Height*4 {
				ec.Kind = ClipKindMedia
				ec.AssetW = topIn.Width
				ec.AssetH = topIn.Height
				ec.AssetPixels = topIn.Pixels
				if ec.MediaFit == "" {
					ec.MediaFit = "cover"
				}
				continue
			}
			if !hasOv {
				continue
			}
			switch exp.PropKey {
			case "text", "text.content":
				txt := ov.AsString()
				ec.TextContent = txt
				if ec.Text != nil {
					cloned := *ec.Text
					cloned.Content = txt
					ec.Text = &cloned
				}
			case "color":
				if ov.Kind == param.KindColor {
					ec.ColorR = ov.Color.R
					ec.ColorG = ov.Color.G
					ec.ColorB = ov.Color.B
				}
			case "pos_x":
				ec.PosX = ov.AsFloat()
			case "pos_y":
				ec.PosY = ov.AsFloat()
			case "pos_z":
				ec.PosZ = ov.AsFloat()
			case "scale":
				ec.Scale = ov.AsFloat()
			case "rotation":
				ec.Rotation = ov.AsFloat()
			case "opacity":
				ec.Opacity = ov.AsFloat()
			case "media":
				// Handled via topIn or asset resolution when bound to a MediaAsset ID.
			}
		}
	}
}
