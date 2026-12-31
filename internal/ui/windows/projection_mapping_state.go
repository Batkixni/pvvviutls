package windows

import (
	"encoding/json"
	"fmt"
	"image"
	"math"

	"github.com/egoist/mygo/ui"

	"avvvi/internal/engine"
	"avvvi/internal/live"
)

// initProjectionMapping initializes Arena / TouchDesigner KantanMapper-style
// projection mapping state, signals, and reusable output warp bitmap (zero per-frame alloc).
func (st *StudioState) initProjectionMapping() {
	if st.WarpSelectedSliceSig == nil {
		st.WarpSelectedSliceSig = ui.NewSignal("slice-1")
	}
	if st.WarpRevSig == nil {
		st.WarpRevSig = ui.NewSignal(0)
	}
	if st.WarpGridSig == nil {
		st.WarpGridSig = ui.NewSignal(true)
	}
	if st.WarpTestPatternSig == nil {
		st.WarpTestPatternSig = ui.NewSignal(false)
	}
	if st.WarpBypassSig == nil {
		st.WarpBypassSig = ui.NewSignal(false)
	}
	if st.WarpBlackoutSig == nil {
		st.WarpBlackoutSig = ui.NewSignal(false)
	}
	if st.WarpEditOnOutSig == nil {
		st.WarpEditOnOutSig = ui.NewSignal(true)
	}
	if st.ProjMapVisSig == nil {
		st.ProjMapVisSig = ui.NewSignal(false)
	}
	if st.ProjMapTopSig == nil {
		st.ProjMapTopSig = ui.NewSignal(false)
	}
	if st.ProjOutputRevSig == nil {
		st.ProjOutputRevSig = ui.NewSignal(0)
	}
	if st.projectionRGBA == nil {
		w, h := 640, 360
		if st.previewRGBA != nil && st.previewRGBA.Bounds().Dx() > 0 && st.previewRGBA.Bounds().Dy() > 0 {
			w, h = st.previewRGBA.Bounds().Dx(), st.previewRGBA.Bounds().Dy()
		}
		st.projectionRGBA = image.NewRGBA(image.Rect(0, 0, w, h))
		st.projectionBitmap = ui.NewBitmap(st.projectionRGBA)
	}
	st.LoadProjectionMappingFromProject()
}

// LoadProjectionMappingFromProject restores persisted Arena/TD WarpSlices from Project.ProjectionMapping.
func (st *StudioState) LoadProjectionMappingFromProject() {
	if st.Project != nil && len(st.Project.ProjectionMapping) > 0 {
		var loaded []live.WarpSlice
		if err := json.Unmarshal(st.Project.ProjectionMapping, &loaded); err == nil && len(loaded) > 0 {
			st.WarpSlices = loaded
			if st.WarpSelectedSliceSig != nil {
				st.WarpSelectedSliceSig.Set(loaded[0].ID)
			}
			if st.WarpRevSig != nil {
				st.WarpRevSig.Update(func(v int) int { return v + 1 })
			}
			return
		}
	}
	if len(st.WarpSlices) == 0 {
		st.WarpSlices = []live.WarpSlice{live.DefaultWarpSlice("slice-1", "Slice 1")}
	}
	if st.WarpSelectedSliceSig != nil && st.WarpSelectedSliceSig.Peek() == "" && len(st.WarpSlices) > 0 {
		st.WarpSelectedSliceSig.Set(st.WarpSlices[0].ID)
	}
}

func (st *StudioState) syncProjectionMappingToProject() {
	if st.Project == nil {
		return
	}
	raw, err := json.Marshal(st.WarpSlices)
	if err != nil {
		return
	}
	st.Project.Lock()
	st.Project.ProjectionMapping = raw
	st.Project.Unlock()
	st.ScheduleAutoSave()
}

// IsProjectionActive reports whether either the Projection Mapping editor or fullscreen Projection
// Output window is currently visible (avoids unnecessary CPU warping when closed!).
func (st *StudioState) IsProjectionActive() bool {
	if st.ProjMapVisSig != nil && st.ProjMapVisSig.Peek() {
		return true
	}
	if st.Manager != nil && st.Manager.IsProjectionOpen() {
		return true
	}
	return false
}

// RefreshProjectionOutput renders all active Arena/TD WarpSlices from the latest Preview frame
// into the reusable projectionBitmap with zero per-frame allocations!
func (st *StudioState) RefreshProjectionOutput() {
	if !st.IsProjectionActive() {
		return
	}
	st.ForceRefreshProjectionOutput()
}

// ForceRefreshProjectionOutput always updates projectionBitmap immediately (used when opening
// Projection Output or Mapping Editor, or dragging handles).
func (st *StudioState) ForceRefreshProjectionOutput() {
	if st.previewRGBA == nil || st.WarpSelectedSliceSig == nil {
		return
	}
	w := st.previewRGBA.Bounds().Dx()
	h := st.previewRGBA.Bounds().Dy()
	if w <= 0 || h <= 0 {
		return
	}
	if st.projectionRGBA == nil || st.projectionRGBA.Bounds().Dx() != w || st.projectionRGBA.Bounds().Dy() != h {
		st.projectionRGBA = image.NewRGBA(image.Rect(0, 0, w, h))
		st.projectionBitmap = ui.NewBitmap(st.projectionRGBA)
	}
	st.projWarpSrc = engine.FrameBuffer{Width: w, Height: h, Pixels: st.previewRGBA.Pix}
	st.projWarpDst = engine.FrameBuffer{Width: w, Height: h, Pixels: st.projectionRGBA.Pix}

	opts := live.WarpRenderOptions{
		Bypass:        st.WarpBypassSig.Peek(),
		Blackout:      st.WarpBlackoutSig.Peek(),
		ShowGrid:      st.WarpGridSig.Peek(),
		TestPattern:   st.WarpTestPatternSig.Peek(),
		ActiveSliceID: st.WarpSelectedSliceSig.Peek(),
		GridSubdiv:    4,
	}
	_ = live.RenderWarpSlicesWithOptions(&st.projWarpDst, &st.projWarpSrc, st.WarpSlices, opts)
	st.projectionBitmap.Update(st.projectionRGBA)
	st.ProjOutputRevSig.Update(func(v int) int { return v + 1 })
}

// WarpSliceByID returns a pointer to the WarpSlice matching id inside StudioState.WarpSlices.
func (st *StudioState) WarpSliceByID(id string) *live.WarpSlice {
	for i := range st.WarpSlices {
		if st.WarpSlices[i].ID == id {
			return &st.WarpSlices[i]
		}
	}
	return nil
}

// SelectedWarpSlice returns the currently active WarpSlice (or the first slice if none selected).
func (st *StudioState) SelectedWarpSlice() *live.WarpSlice {
	if len(st.WarpSlices) == 0 {
		return nil
	}
	if st.WarpSelectedSliceSig != nil {
		if sl := st.WarpSliceByID(st.WarpSelectedSliceSig.Peek()); sl != nil {
			return sl
		}
	}
	return &st.WarpSlices[0]
}

// AddWarpSlice creates a new slightly-inset mapping slice (Arena/KantanMapper style) and selects it.
func (st *StudioState) AddWarpSlice() *live.WarpSlice {
	st.nextID++
	idx := len(st.WarpSlices) + 1
	id := fmt.Sprintf("slice-%d", st.nextID)
	sl := live.DefaultWarpSlice(id, fmt.Sprintf("Slice %d", idx))
	// Offset slightly so the new slice is immediately visible on top of Slice 1
	off := math.Min(0.22, float64(len(st.WarpSlices))*0.06)
	sl.DstCorners = [4][2]float64{
		{0.10 + off, 0.10 + off},
		{0.90 - off*0.4, 0.10 + off},
		{0.90 - off*0.4, 0.90 - off*0.4},
		{0.10 + off, 0.90 - off*0.4},
	}
	st.WarpSlices = append(st.WarpSlices, sl)
	st.WarpSelectedSliceSig.Set(id)
	st.syncProjectionMappingToProject()
	st.WarpRevSig.Update(func(v int) int { return v + 1 })
	st.ForceRefreshProjectionOutput()
	st.StatusSig.Set("Added Projection Slice: " + sl.Name)
	return &st.WarpSlices[len(st.WarpSlices)-1]
}

// DuplicateWarpSlice clones an existing mapping slice with a slight corner shift.
func (st *StudioState) DuplicateWarpSlice(id string) *live.WarpSlice {
	src := st.WarpSliceByID(id)
	if src == nil {
		return st.AddWarpSlice()
	}
	st.nextID++
	cp := *src
	cp.ID = fmt.Sprintf("slice-%d", st.nextID)
	cp.Name = src.Name + " Copy"
	for i := range cp.DstCorners {
		cp.DstCorners[i][0] = clampWarpCoord(cp.DstCorners[i][0] + 0.04)
		cp.DstCorners[i][1] = clampWarpCoord(cp.DstCorners[i][1] + 0.04)
	}
	st.WarpSlices = append(st.WarpSlices, cp)
	st.WarpSelectedSliceSig.Set(cp.ID)
	st.syncProjectionMappingToProject()
	st.WarpRevSig.Update(func(v int) int { return v + 1 })
	st.ForceRefreshProjectionOutput()
	return &st.WarpSlices[len(st.WarpSlices)-1]
}

// DeleteWarpSlice removes a slice (always retaining at least 1 active slice).
func (st *StudioState) DeleteWarpSlice(id string) {
	if len(st.WarpSlices) <= 1 {
		st.ResetWarpSliceCorners(id)
		return
	}
	out := st.WarpSlices[:0]
	for _, sl := range st.WarpSlices {
		if sl.ID != id {
			out = append(out, sl)
		}
	}
	st.WarpSlices = out
	if st.WarpSelectedSliceSig.Peek() == id && len(st.WarpSlices) > 0 {
		st.WarpSelectedSliceSig.Set(st.WarpSlices[0].ID)
	}
	st.syncProjectionMappingToProject()
	st.WarpRevSig.Update(func(v int) int { return v + 1 })
	st.ForceRefreshProjectionOutput()
}

// ResetWarpSliceCorners resets the selected slice back to full-frame [0..1] rectangle.
func (st *StudioState) ResetWarpSliceCorners(id string) {
	sl := st.WarpSliceByID(id)
	if sl == nil {
		return
	}
	sl.DstCorners = [4][2]float64{{0, 0}, {1, 0}, {1, 1}, {0, 1}}
	sl.BlendLeft, sl.BlendRight, sl.BlendTop, sl.BlendBot = 0, 0, 0, 0
	sl.BlendGamma = 2.2
	sl.FlipH, sl.FlipV = false, false
	sl.Opacity = 1.0
	st.syncProjectionMappingToProject()
	st.WarpRevSig.Update(func(v int) int { return v + 1 })
	st.ForceRefreshProjectionOutput()
}

// ApplyWarpCropPreset applies quick Arena-style input source crop regions (Full, Left/Right Half, Quarters).
func (st *StudioState) ApplyWarpCropPreset(id, preset string) {
	sl := st.WarpSliceByID(id)
	if sl == nil {
		return
	}
	switch preset {
	case "left":
		sl.SrcRect = [4]float64{0, 0, 0.5, 1}
	case "right":
		sl.SrcRect = [4]float64{0.5, 0, 1, 1}
	case "top":
		sl.SrcRect = [4]float64{0, 0, 1, 0.5}
	case "bottom":
		sl.SrcRect = [4]float64{0, 0.5, 1, 1}
	case "tl":
		sl.SrcRect = [4]float64{0, 0, 0.5, 0.5}
	case "tr":
		sl.SrcRect = [4]float64{0.5, 0, 1, 0.5}
	case "bl":
		sl.SrcRect = [4]float64{0, 0.5, 0.5, 1}
	case "br":
		sl.SrcRect = [4]float64{0.5, 0.5, 1, 1}
	default:
		sl.SrcRect = [4]float64{0, 0, 1, 1}
	}
	st.syncProjectionMappingToProject()
	st.WarpRevSig.Update(func(v int) int { return v + 1 })
	st.ForceRefreshProjectionOutput()
}

// MoveWarpCorner moves cornerIdx (0=TL, 1=TR, 2=BR, 3=BL) in real time and updates projector output.
func (st *StudioState) MoveWarpCorner(id string, cornerIdx int, x, y float64) {
	sl := st.WarpSliceByID(id)
	if sl == nil || cornerIdx < 0 || cornerIdx > 3 {
		return
	}
	sl.DstCorners[cornerIdx][0] = clampWarpCoord(x)
	sl.DstCorners[cornerIdx][1] = clampWarpCoord(y)
	st.ForceRefreshProjectionOutput()
}

// TranslateWarpSlice shifts all 4 corners of a slice by (dx, dy) together.
func (st *StudioState) TranslateWarpSlice(id string, orig [4][2]float64, dx, dy float64) {
	sl := st.WarpSliceByID(id)
	if sl == nil {
		return
	}
	for i := 0; i < 4; i++ {
		sl.DstCorners[i][0] = clampWarpCoord(orig[i][0] + dx)
		sl.DstCorners[i][1] = clampWarpCoord(orig[i][1] + dy)
	}
	st.ForceRefreshProjectionOutput()
}

// CommitWarpEdit persists updated slices to the project and refreshes inspector scrubbers.
func (st *StudioState) CommitWarpEdit() {
	st.syncProjectionMappingToProject()
	st.WarpRevSig.Update(func(v int) int { return v + 1 })
	st.ForceRefreshProjectionOutput()
}

// SetWarpSlices replaces the projection mapping slices atomically (used by RPC/MCP/preset load).
func (st *StudioState) SetWarpSlices(slices []live.WarpSlice) {
	if len(slices) == 0 {
		slices = []live.WarpSlice{live.DefaultWarpSlice("slice-1", "Slice 1")}
	}
	st.WarpSlices = slices
	if st.WarpSelectedSliceSig != nil {
		st.WarpSelectedSliceSig.Set(slices[0].ID)
	}
	st.syncProjectionMappingToProject()
	if st.WarpRevSig != nil {
		st.WarpRevSig.Update(func(v int) int { return v + 1 })
	}
	st.ForceRefreshProjectionOutput()
}

func clampWarpCoord(v float64) float64 {
	if v < -0.25 {
		return -0.25
	}
	if v > 1.25 {
		return 1.25
	}
	return math.Round(v*10000) / 10000
}
