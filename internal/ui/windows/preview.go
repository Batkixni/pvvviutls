package windows

import (
	"fmt"
	"image"
	"math"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"avvvi/internal/engine"
	"avvvi/internal/ui/components"
	"avvvi/internal/ui/theme"
)

type previewGizmoMode uint8

const (
	gizmoNone previewGizmoMode = iota
	gizmoMove
	gizmoScale
	gizmoRotate
	gizmoOrbit3D
	gizmoPan
	gizmoMaskVertex
	gizmoMaskResize
	gizmoMaskMove
)

func previewPointInPoly(px, py float32, pts [][2]float32) bool {
	n := len(pts)
	if n < 3 {
		return false
	}
	inside := false
	j := n - 1
	for i := 0; i < n; i++ {
		xi, yi := pts[i][0], pts[i][1]
		xj, yj := pts[j][0], pts[j][1]
		if ((yi > py) != (yj > py)) && (px < (xj-xi)*(py-yi)/(yj-yi+1e-6)+xi) {
			inside = !inside
		}
		j = i
	}
	return inside
}

func distToSegF32(px, py, ax, ay, bx, by float32) float64 {
	dx, dy := bx-ax, by-ay
	l2 := dx*dx + dy*dy
	if l2 < 1e-6 {
		return math.Hypot(float64(px-ax), float64(py-ay))
	}
	t := ((px-ax)*dx + (py-ay)*dy) / l2
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	return math.Hypot(float64(px-(ax+t*dx)), float64(py-(ay+t*dy)))
}

func rotatedPt(cx, cy, lx, ly, rotDeg float32) (float32, float32) {
	rad := float64(rotDeg) * math.Pi / 180.0
	c, sn := float32(math.Cos(rad)), float32(math.Sin(rad))
	return cx + lx*c - ly*sn, cy + lx*sn + ly*c
}

// computePreviewDstRect maps the composition aspect ratio cleanly into the viewport rect
// honoring scroll-wheel zoom and middle-mouse pan offset!
func computePreviewDstRect(st *StudioState, r ui.Rect) ui.Rect {
	zoom := st.PreviewZoomSig.Peek()
	panX := st.PreviewPanXSig.Peek()
	panY := st.PreviewPanYSig.Peek()
	cw := float32(max(1, st.Project.Width))
	ch := float32(max(1, st.Project.Height))
	if zoom <= 0 {
		scale := min(r.W/cw, r.H/ch)
		w := cw * scale
		h := ch * scale
		return ui.Rect{X: r.X + (r.W-w)*0.5 + panX, Y: r.Y + (r.H-h)*0.5 + panY, W: w, H: h}
	}
	w := cw * float32(zoom)
	h := ch * float32(zoom)
	return ui.Rect{X: r.X + (r.W-w)*0.5 + panX, Y: r.Y + (r.H-h)*0.5 + panY, W: w, H: h}
}

func clipScreenBox(proj *engine.Project, cl *engine.Clip, frame int, dst ui.Rect) (cx, cy, ax, ay, halfW, halfH, rotDeg float32) {
	lf := frame - cl.StartFrame
	px := engine.EvalParam(cl.Param("pos_x"), lf)
	py := engine.EvalParam(cl.Param("pos_y"), lf)
	sc := 1.0
	if p := cl.Param("scale"); p != nil {
		sc = engine.EvalParam(p, lf)
	}
	if sc < 0.05 {
		sc = 0.05
	}
	rot := engine.EvalParam(cl.Param("rotation"), lf)

	cx = dst.X + dst.W*0.5 + float32(px)*dst.W*0.5
	cy = dst.Y + dst.H*0.5 + float32(py)*dst.H*0.5
	minDim := min(dst.W, dst.H)

	switch cl.Kind {
	case engine.ClipKindText:
		txtLen := 6
		fSize := 48.0
		if cl.Text != nil {
			if n := len([]rune(cl.Text.Content)); n > 0 {
				txtLen = n
			}
			if cl.Text.FontSize > 8 {
				fSize = cl.Text.FontSize
			}
		}
		resMul := float64(dst.H) / 360.0
		halfH = float32(fSize * sc * resMul * 0.72)
		halfW = float32(math.Max(float64(halfH*1.5), float64(txtLen)*fSize*sc*resMul*0.42))
	case engine.ClipKindSolid, engine.ClipKindComp, engine.ClipKindAdjustment:
		halfW = dst.W * 0.5 * float32(sc)
		halfH = dst.H * 0.5 * float32(sc)
	case engine.ClipKindMedia:
		var sw, sh int
		if proj != nil && cl.AssetID != "" {
			if asset := proj.MediaByID(cl.AssetID); asset != nil && asset.Width > 0 && asset.Height > 0 {
				sw, sh = asset.Width, asset.Height
			}
		}
		if sw > 0 && sh > 0 {
			// Exact same MediaFit math as renderImageAssetLayer in internal/engine/renderer.go!
			var fit float64
			switch cl.MediaFit {
			case "cover":
				fit = math.Max(float64(dst.W)/float64(sw), float64(dst.H)/float64(sh))
			case "original":
				fit = float64(dst.H) / 1080.0
			default: // contain
				fit = math.Min(float64(dst.W)/float64(sw), float64(dst.H)/float64(sh))
			}
			halfW = float32(float64(sw) * fit * sc * 0.5)
			halfH = float32(float64(sh) * fit * sc * 0.5)
		} else {
			halfW = dst.W * 0.5 * float32(sc)
			halfH = dst.H * 0.5 * float32(sc)
		}
	default:
		r := minDim * 0.27 * float32(sc)
		halfW = r
		halfH = r
	}
	halfW = clampF32(halfW, 12, dst.W*4)
	halfH = clampF32(halfH, 12, dst.H*4)
	ax = cx + float32(cl.AnchorX)*halfW*2
	ay = cy + float32(cl.AnchorY)*halfH*2
	return cx, cy, ax, ay, halfW, halfH, float32(rot)
}

func isManipulableClip(proj *engine.Project, cl *engine.Clip) bool {
	if cl == nil || !cl.Enabled {
		return false
	}
	if cl.Kind == engine.ClipKindMedia && proj != nil && cl.AssetID != "" {
		if a := proj.MediaByID(cl.AssetID); a != nil && a.Kind == engine.MediaAudio {
			return false
		}
	}
	switch cl.Kind {
	case engine.ClipKindText, engine.ClipKindShape, engine.ClipKindMedia, engine.ClipKindScript, engine.ClipKindSolid, engine.ClipKindComp:
		return true
	default:
		return false
	}
}

// renderPreviewViewport renders the live GPU preview surface WITH:
// - Always-visible selection bounding box & Anchor Point crosshair for the selected Timeline layer
// - Interactive 2.5D/3D RGB Orbital Gizmo when layer Is3D == true (drag center rings to tilt RotX/RotY!)
// - Direct Move / Scale / Rotate / Double-Click Inline Text Edit
// - Pen Tool vertex creation when ToolMode == "pen"
// - Independent Comp / Media target rendering (for Multi-Preview windows!)
func renderPreviewViewport(st *StudioState) {
	renderPreviewViewportFor(st, st.Preview1TargetSig)
}

func renderPreviewViewportFor(st *StudioState, targetSig *ui.Signal[string]) {
	inlineEditSig := ui.NewSignal(false)
	inlineTextSig := ui.NewSignal("")
	gizmoInfoSig := ui.NewSignal("")

	// Independent bitmap cache when viewing a secondary Comp or Media asset
	var altRGBA *image.RGBA
	var altBitmap *ui.Bitmap

	var drag struct {
		mode          previewGizmoMode
		clipID        string
		maskID        string
		maskVertexIdx int
		maskHandle    int // 0=TL,1=TR,2=BL,3=BR,4=L,5=R,6=T,7=B
		startX        float32
		startY        float32
		origPanX      float32
		origPanY      float32
		origPosX      float64
		origPosY      float64
		origScale     float64
		origRot       float64
		origRotX      float64
		origRotY      float64
		origDist      float64
		origAngle     float64
		origMaskX     float64
		origMaskY     float64
		origMaskW     float64
		origMaskH     float64
		centerX       float32
		centerY       float32
		lastRect      ui.Rect
	}

	ui.Box().Style(theme.StyleFill, s.Overflow(s.Clip)).Children(func() {
		viewport := ui.Box().Style(
			theme.StyleFill,
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Cursor(s.CursorPointer),
		)

		// Scroll-wheel zoom smoothly anchored around the mouse cursor!
		viewport.OnScroll(func(ev ui.ScrollEvent) bool {
			r := drag.lastRect
			if r.W <= 0 || r.H <= 0 || ev.DY == 0 {
				return false
			}
			cw := float64(max(1, st.Project.Width))
			ch := float64(max(1, st.Project.Height))
			oldZoom := st.PreviewZoomSig.Peek()
			if oldZoom <= 0 {
				oldZoom = math.Min(float64(r.W)/cw, float64(r.H)/ch)
			}
			factor := 1.12
			if ev.DY > 0 {
				factor = 1.0 / 1.12
			}
			newZoom := math.Max(0.08, math.Min(8.0, oldZoom*factor))
			ratio := float32(newZoom / oldZoom)

			// Keep canvas point under cursor stationary while zooming
			curX := ev.X - r.W*0.5
			curY := ev.Y - r.H*0.5
			oldPanX := st.PreviewPanXSig.Peek()
			oldPanY := st.PreviewPanYSig.Peek()
			st.PreviewPanXSig.Set(curX - (curX-oldPanX)*ratio)
			st.PreviewPanYSig.Set(curY - (curY-oldPanY)*ratio)
			st.PreviewZoomSig.Set(newZoom)
			return true
		})

		viewport.OnPointer(func(ev ui.PointerEvent) {
			r := drag.lastRect
			if r.W <= 0 || r.H <= 0 {
				return
			}
			// Use window-space pointer coordinates (matches drag.lastRect 1:1 with zero titlebar Y offset!)
			wx, wy := ev.Window.X, ev.Window.Y

			// Middle Mouse Button (Button == 2): Pan Preview viewport in any view!
			if ev.Kind == ui.PointerPress && ev.Button == 2 {
				drag.mode = gizmoPan
				drag.startX, drag.startY = wx, wy
				drag.origPanX = st.PreviewPanXSig.Peek()
				drag.origPanY = st.PreviewPanYSig.Peek()
				return
			}
			if drag.mode == gizmoPan {
				switch ev.Kind {
				case ui.PointerMove:
					st.PreviewPanXSig.Set(drag.origPanX + (wx - drag.startX))
					st.PreviewPanYSig.Set(drag.origPanY + (wy - drag.startY))
				case ui.PointerRelease, ui.PointerCancel:
					drag.mode = gizmoNone
				}
				return
			}

			// Only allow direct layer gizmo manipulation when viewing the active composition!
			if targetSig != nil && targetSig.Peek() != "" && targetSig.Peek() != "comp:"+st.ActiveCompSig.Peek() {
				return
			}

			dst := computePreviewDstRect(st, r)
			frame := st.FrameSig.Peek()

			switch ev.Kind {
			case ui.PointerPress:
				// Right-click on a Mask Path vertex removes that vertex (when > 3 vertices remain).
				if ev.Button == 1 {
					selID := st.SelectedClipSig.Peek()
					selMaskID := st.SelectedMaskID.Peek()
					st.Project.Lock()
					sel := st.Project.ClipByID(selID)
					if sel != nil && sel.ContainsFrame(frame) && len(sel.Masks) > 0 {
						lf := frame - sel.StartFrame
						minD := min(dst.W, dst.H)
						for mi := range sel.Masks {
							mk := &sel.Masks[mi]
							if mk.Mode == engine.MaskNone || mk.Shape != "path" || len(mk.Points) <= 3 {
								continue
							}
							if selMaskID != "" && mk.ID != selMaskID {
								continue
							}
							mx := dst.X + dst.W*0.5 + float32(engine.EvalParam(mk.Param("pos_x"), lf))*dst.W*0.5
							my := dst.Y + dst.H*0.5 + float32(engine.EvalParam(mk.Param("pos_y"), lf))*dst.H*0.5
							for pi, pt := range mk.Points {
								vx := mx + float32(pt[0])*minD
								vy := my + float32(pt[1])*minD
								if math.Hypot(float64(wx-vx), float64(wy-vy)) <= 14 {
									mk.Points = append(mk.Points[:pi], mk.Points[pi+1:]...)
									st.Project.Unlock()
									st.StatusSig.Set("Removed mask path vertex")
									st.MarkDirty()
									return
								}
							}
						}
					}
					st.Project.Unlock()
					return
				}

				if ev.Button != 0 {
					return
				}

				// Pen Tool: click directly on Preview to append a new vertex to the selected Pen Path!
				if st.ToolModeSig.Peek() == "pen" {
					cid := st.SelectedClipSig.Peek()
					minD := min(dst.W, dst.H)
					if minD > 10 {
						nx := float64((wx - (dst.X + dst.W*0.5)) / minD)
						ny := float64((wy - (dst.Y + dst.H*0.5)) / minD)
						st.PushUndo()
						st.Project.Lock()
						cl := st.Project.ClipByID(cid)
						if cl != nil && cl.Kind == engine.ClipKindShape {
							cl.PathPoints = append(cl.PathPoints, [2]float64{nx, ny})
						}
						st.Project.Unlock()
						st.MarkDirty()
						return
					}
				}

				selID := st.SelectedClipSig.Peek()
				selMaskID := st.SelectedMaskID.Peek()
				st.Project.RLock()
				sel := st.Project.ClipByID(selID)

				// 0. HIGHEST PRIORITY: Direct Mask Path / Box / Handle manipulation in Preview!
				// When a mask is selected, its vertices, handles, and interior ALWAYS take priority
				// over moving/scaling the underlying layer.
				if sel != nil && sel.ContainsFrame(frame) && len(sel.Masks) > 0 {
					lf := frame - sel.StartFrame
					minD := max(1, min(dst.W, dst.H))

					// Check selected mask first, then remaining active masks (for direct handle grabs)
					order := make([]int, 0, len(sel.Masks))
					for mi := range sel.Masks {
						if sel.Masks[mi].ID == selMaskID {
							order = append(order, mi)
						}
					}
					for mi := range sel.Masks {
						if sel.Masks[mi].ID != selMaskID {
							order = append(order, mi)
						}
					}

					for _, mi := range order {
						mk := &sel.Masks[mi]
						if mk.Mode == engine.MaskNone {
							continue
						}
						isSelectedMask := mk.ID == selMaskID
						mpx := engine.EvalParam(mk.Param("pos_x"), lf)
						mpy := engine.EvalParam(mk.Param("pos_y"), lf)
						mpw := engine.EvalParam(mk.Param("width"), lf)
						mph := engine.EvalParam(mk.Param("height"), lf)
						mx := dst.X + dst.W*0.5 + float32(mpx)*dst.W*0.5
						my := dst.Y + dst.H*0.5 + float32(mpy)*dst.H*0.5
						mw := max(4, float32(mpw)*dst.W*0.5)
						mh := max(4, float32(mph)*dst.H*0.5)

						if mk.Shape == "path" {
							// 0a. Path vertex hit test (always active, prioritized for selected mask)
							for pi, pt := range mk.Points {
								vx := mx + float32(pt[0])*minD
								vy := my + float32(pt[1])*minD
								if math.Hypot(float64(wx-vx), float64(wy-vy)) <= 14 {
									mid := mk.ID
									st.Project.RUnlock()
									st.SelectedMaskID.Set(mid)
									drag.mode = gizmoMaskVertex
									drag.clipID = sel.ID
									drag.maskID = mid
									drag.maskVertexIdx = pi
									drag.startX, drag.startY = wx, wy
									drag.origMaskX, drag.origMaskY = mpx, mpy
									st.BeginInteractiveDrag()
									return
								}
							}
							// 0b. Shift+Click on selected path mask inserts a new vertex along the nearest edge!
							if isSelectedMask && ev.Mods&ui.Shift != 0 && len(mk.Points) >= 2 {
								mid := mk.ID
								nx := float64((wx - mx) / minD)
								ny := float64((wy - my) / minD)
								bestIdx := len(mk.Points)
								bestDist := 1e9
								for pi := range mk.Points {
									pj := (pi + 1) % len(mk.Points)
									ax := mx + float32(mk.Points[pi][0])*minD
									ay := my + float32(mk.Points[pi][1])*minD
									bx := mx + float32(mk.Points[pj][0])*minD
									by := my + float32(mk.Points[pj][1])*minD
									d := distToSegF32(wx, wy, ax, ay, bx, by)
									if d < bestDist {
										bestDist = d
										bestIdx = pi + 1
									}
								}
								st.Project.RUnlock()
								st.BeginInteractiveDrag()
								st.Project.Lock()
								if cl := st.Project.ClipByID(sel.ID); cl != nil {
									for k := range cl.Masks {
										if cl.Masks[k].ID == mid {
											pts := cl.Masks[k].Points
											if bestIdx >= len(pts) {
												pts = append(pts, [2]float64{nx, ny})
												bestIdx = len(pts) - 1
											} else {
												pts = append(pts[:bestIdx], append([][2]float64{{nx, ny}}, pts[bestIdx:]...)...)
											}
											cl.Masks[k].Points = pts
											break
										}
									}
								}
								st.Project.Unlock()
								drag.mode = gizmoMaskVertex
								drag.clipID = sel.ID
								drag.maskID = mid
								drag.maskVertexIdx = bestIdx
								drag.startX, drag.startY = wx, wy
								st.MarkInteractiveDirty()
								return
							}
							// 0c. Clicking inside the selected path polygon drags the whole mask position!
							if isSelectedMask && len(mk.Points) >= 3 {
								spts := make([][2]float32, len(mk.Points))
								for pi, pt := range mk.Points {
									spts[pi] = [2]float32{mx + float32(pt[0])*minD, my + float32(pt[1])*minD}
								}
								if previewPointInPoly(wx, wy, spts) {
									mid := mk.ID
									st.Project.RUnlock()
									drag.mode = gizmoMaskMove
									drag.clipID = sel.ID
									drag.maskID = mid
									drag.startX, drag.startY = wx, wy
									drag.origMaskX, drag.origMaskY = mpx, mpy
									st.BeginInteractiveDrag()
									return
								}
							}
						} else {
							// Rect or Ellipse Mask: 8 box handles (4 corners + 4 edge midpoints)
							handles := [8][2]float32{
								{mx - mw, my - mh}, // 0: TL
								{mx + mw, my - mh}, // 1: TR
								{mx - mw, my + mh}, // 2: BL
								{mx + mw, my + mh}, // 3: BR
								{mx - mw, my},      // 4: Left
								{mx + mw, my},      // 5: Right
								{mx, my - mh},      // 6: Top
								{mx, my + mh},      // 7: Bottom
							}
							for hi, hp := range handles {
								if math.Hypot(float64(wx-hp[0]), float64(wy-hp[1])) <= 14 {
									mid := mk.ID
									st.Project.RUnlock()
									st.SelectedMaskID.Set(mid)
									drag.mode = gizmoMaskResize
									drag.clipID = sel.ID
									drag.maskID = mid
									drag.maskHandle = hi
									drag.startX, drag.startY = wx, wy
									drag.origMaskX, drag.origMaskY = mpx, mpy
									drag.origMaskW, drag.origMaskH = mpw, mph
									st.BeginInteractiveDrag()
									return
								}
							}
							// Clicking inside the selected Rect/Ellipse mask moves the mask!
							if isSelectedMask {
								inside := false
								if mk.Shape == "ellipse" {
									ex := (wx - mx) / mw
									ey := (wy - my) / mh
									inside = ex*ex+ey*ey <= 1.05
								} else {
									inside = wx >= mx-mw && wx <= mx+mw && wy >= my-mh && wy <= my+mh
								}
								if inside {
									mid := mk.ID
									st.Project.RUnlock()
									drag.mode = gizmoMaskMove
									drag.clipID = sel.ID
									drag.maskID = mid
									drag.startX, drag.startY = wx, wy
									drag.origMaskX, drag.origMaskY = mpx, mpy
									st.BeginInteractiveDrag()
									return
								}
							}
						}
					}
				}

				if sel != nil && isManipulableClip(st.Project, sel) && sel.ContainsFrame(frame) {
					cx, cy, ax, ay, hw, hh, rotDeg := clipScreenBox(st.Project, sel, frame, dst)
					lf := frame - sel.StartFrame

					// 1. 3D Orbital Ring hit test (if Is3D is enabled on this layer!)
					if sel.Is3D {
						d3 := math.Hypot(float64(wx-ax), float64(wy-ay))
						if d3 >= 12 && d3 <= 36 {
							drag.mode = gizmoOrbit3D
							drag.clipID = sel.ID
							drag.startX, drag.startY = wx, wy
							drag.origRotX = engine.EvalParam(sel.Param("rot_x"), lf)
							drag.origRotY = engine.EvalParam(sel.Param("rot_y"), lf)
							st.Project.RUnlock()
							st.BeginInteractiveDrag()
							return
						}
					}

					// 2. Rotation handle (rotated top lollipop + just outside corners!)
					rotHX, rotHY := rotatedPt(cx, cy, 0, -hh-18, rotDeg)
					if math.Hypot(float64(wx-rotHX), float64(wy-rotHY)) <= 14 {
						drag.mode = gizmoRotate
						drag.clipID = sel.ID
						drag.centerX, drag.centerY = cx, cy
						drag.origRot = engine.EvalParam(sel.Param("rotation"), lf)
						drag.origAngle = math.Atan2(float64(wy-cy), float64(wx-cx))
						st.Project.RUnlock()
						st.BeginInteractiveDrag()
						return
					}

					// 3. Scale corner handles (rotated with layer!)
					localCorners := [4][2]float32{{-hw, -hh}, {hw, -hh}, {-hw, hh}, {hw, hh}}
					for _, lc := range localCorners {
						cnx, cny := rotatedPt(cx, cy, lc[0], lc[1], rotDeg)
						if math.Hypot(float64(wx-cnx), float64(wy-cny)) <= 14 {
							drag.mode = gizmoScale
							drag.clipID = sel.ID
							drag.centerX, drag.centerY = cx, cy
							drag.origScale = 1.0
							if p := sel.Param("scale"); p != nil {
								drag.origScale = engine.EvalParam(p, lf)
							}
							drag.origDist = math.Max(12, math.Hypot(float64(wx-cx), float64(wy-cy)))
							st.Project.RUnlock()
							st.BeginInteractiveDrag()
							return
						}
					}
				}

				// 4. Hit test top-most manipulable layer under cursor (accounting for rotation!)
				var hit *engine.Clip
				clips := st.Project.Scene.Clips
				for i := len(clips) - 1; i >= 0; i-- {
					cl := clips[i]
					if !isManipulableClip(st.Project, cl) || !cl.ContainsFrame(frame) {
						continue
					}
					cx, cy, _, _, hw, hh, rotDeg := clipScreenBox(st.Project, cl, frame, dst)
					lx, ly := rotatedPt(0, 0, wx-cx, wy-cy, -rotDeg)
					if lx >= -hw && lx <= hw && ly >= -hh && ly <= hh {
						hit = cl
						break
					}
				}

				if hit != nil {
					if ev.Clicks >= 2 && hit.Kind == engine.ClipKindText {
						txt := hit.TextContent
						if hit.Text != nil {
							txt = hit.Text.Content
						}
						st.Project.RUnlock()
						st.SelectClip(hit.ID)
						inlineTextSig.Set(txt)
						inlineEditSig.Set(true)
						return
					}
					lf := frame - hit.StartFrame
					drag.mode = gizmoMove
					drag.clipID = hit.ID
					drag.startX, drag.startY = wx, wy
					drag.origPosX = engine.EvalParam(hit.Param("pos_x"), lf)
					drag.origPosY = engine.EvalParam(hit.Param("pos_y"), lf)
					st.Project.RUnlock()
					st.SelectClip(hit.ID)
					st.BeginInteractiveDrag()
					inlineEditSig.Set(false)
					return
				}
				st.Project.RUnlock()
				inlineEditSig.Set(false)

			case ui.PointerMove:
				if drag.mode == gizmoNone {
					return
				}
				st.Project.Lock()
				cl := st.Project.ClipByID(drag.clipID)
				if cl == nil {
					st.Project.Unlock()
					return
				}
				lf := max(0, frame-cl.StartFrame)
				switch drag.mode {
				case gizmoMove:
					nx := drag.origPosX + float64(wx-drag.startX)/float64(max(1, dst.W*0.5))
					ny := drag.origPosY + float64(wy-drag.startY)/float64(max(1, dst.H*0.5))
					nx = math.Max(-2.5, math.Min(2.5, nx))
					ny = math.Max(-2.5, math.Min(2.5, ny))
					if ev.Mods&ui.Shift != 0 {
						if math.Abs(nx-drag.origPosX) >= math.Abs(ny-drag.origPosY) {
							ny = drag.origPosY
						} else {
							nx = drag.origPosX
						}
					}
					px := cl.EnsureParam("pos_x", "Position X", "", 0, 0, -2, 2, 0.01)
					py := cl.EnsureParam("pos_y", "Position Y", "", 0, 0, -2, 2, 0.01)
					writeClipParamLocked(px, lf, nx)
					writeClipParamLocked(py, lf, ny)
					gizmoInfoSig.Set(fmt.Sprintf("Pos  %.2f, %.2f", nx, ny))

				case gizmoScale:
					curD := math.Max(6, math.Hypot(float64(wx-drag.centerX), float64(wy-drag.centerY)))
					ns := math.Max(0.05, math.Min(8.0, drag.origScale*(curD/drag.origDist)))
					sp := cl.EnsureParam("scale", "Scale", "×", 1.0, 1.0, 0.05, 8.0, 0.02)
					writeClipParamLocked(sp, lf, ns)
					gizmoInfoSig.Set(fmt.Sprintf("Scale  %.2f×", ns))

				case gizmoRotate:
					curA := math.Atan2(float64(wy-drag.centerY), float64(wx-drag.centerX))
					deg := drag.origRot + (curA-drag.origAngle)*180.0/math.Pi
					if ev.Mods&ui.Shift != 0 {
						deg = math.Round(deg/15.0) * 15.0
					}
					rp := cl.EnsureParam("rotation", "Rotation", "°", 0, 0, -3600, 3600, 1)
					writeClipParamLocked(rp, lf, deg)
					gizmoInfoSig.Set(fmt.Sprintf("Rot  %.1f°", deg))

				case gizmoOrbit3D:
					nry := drag.origRotY + float64(wx-drag.startX)*0.65
					nrx := drag.origRotX + float64(wy-drag.startY)*0.65
					rxp := cl.EnsureParam("rot_x", "Rotation X", "°", 0, 0, -360, 360, 1)
					ryp := cl.EnsureParam("rot_y", "Rotation Y", "°", 0, 0, -360, 360, 1)
					writeClipParamLocked(rxp, lf, nrx)
					writeClipParamLocked(ryp, lf, nry)
					gizmoInfoSig.Set(fmt.Sprintf("3D Orbit  X:%.0f° Y:%.0f°", nrx, nry))

				case gizmoMaskVertex:
					minD := max(1, min(dst.W, dst.H))
					for mi := range cl.Masks {
						mk := &cl.Masks[mi]
						if mk.ID == drag.maskID && drag.maskVertexIdx >= 0 && drag.maskVertexIdx < len(mk.Points) {
							mx := dst.X + dst.W*0.5 + float32(engine.EvalParam(mk.Param("pos_x"), lf))*dst.W*0.5
							my := dst.Y + dst.H*0.5 + float32(engine.EvalParam(mk.Param("pos_y"), lf))*dst.H*0.5
							nx := math.Max(-1.5, math.Min(1.5, float64((wx-mx)/minD)))
							ny := math.Max(-1.5, math.Min(1.5, float64((wy-my)/minD)))
							mk.Points[drag.maskVertexIdx] = [2]float64{nx, ny}
							gizmoInfoSig.Set(fmt.Sprintf("Mask Point %d  %.2f, %.2f", drag.maskVertexIdx+1, nx, ny))
							break
						}
					}

				case gizmoMaskMove:
					dx := float64(wx-drag.startX) / float64(max(1, dst.W*0.5))
					dy := float64(wy-drag.startY) / float64(max(1, dst.H*0.5))
					nx := math.Max(-1.5, math.Min(1.5, drag.origMaskX+dx))
					ny := math.Max(-1.5, math.Min(1.5, drag.origMaskY+dy))
					if ev.Mods&ui.Shift != 0 {
						if math.Abs(dx) >= math.Abs(dy) {
							ny = drag.origMaskY
						} else {
							nx = drag.origMaskX
						}
					}
					for mi := range cl.Masks {
						mk := &cl.Masks[mi]
						if mk.ID == drag.maskID {
							writeClipParamLocked(mk.Param("pos_x"), lf, nx)
							writeClipParamLocked(mk.Param("pos_y"), lf, ny)
							gizmoInfoSig.Set(fmt.Sprintf("Mask Pos  %.2f, %.2f", nx, ny))
							break
						}
					}

				case gizmoMaskResize:
					dx := float64(wx-drag.startX) / float64(max(1, dst.W*0.5))
					dy := float64(wy-drag.startY) / float64(max(1, dst.H*0.5))
					left := drag.origMaskX - drag.origMaskW
					right := drag.origMaskX + drag.origMaskW
					top := drag.origMaskY - drag.origMaskH
					bottom := drag.origMaskY + drag.origMaskH

					switch drag.maskHandle {
					case 0: // TL
						left = math.Min(right-0.04, left+dx)
						top = math.Min(bottom-0.04, top+dy)
					case 1: // TR
						right = math.Max(left+0.04, right+dx)
						top = math.Min(bottom-0.04, top+dy)
					case 2: // BL
						left = math.Min(right-0.04, left+dx)
						bottom = math.Max(top+0.04, bottom+dy)
					case 3: // BR
						right = math.Max(left+0.04, right+dx)
						bottom = math.Max(top+0.04, bottom+dy)
					case 4: // Left
						left = math.Min(right-0.04, left+dx)
					case 5: // Right
						right = math.Max(left+0.04, right+dx)
					case 6: // Top
						top = math.Min(bottom-0.04, top+dy)
					case 7: // Bottom
						bottom = math.Max(top+0.04, bottom+dy)
					}
					nx := math.Max(-1.5, math.Min(1.5, (left+right)*0.5))
					ny := math.Max(-1.5, math.Min(1.5, (top+bottom)*0.5))
					nw := math.Max(0.02, math.Min(2.0, (right-left)*0.5))
					nh := math.Max(0.02, math.Min(2.0, (bottom-top)*0.5))
					for mi := range cl.Masks {
						mk := &cl.Masks[mi]
						if mk.ID == drag.maskID {
							writeClipParamLocked(mk.Param("pos_x"), lf, nx)
							writeClipParamLocked(mk.Param("pos_y"), lf, ny)
							writeClipParamLocked(mk.Param("width"), lf, nw)
							writeClipParamLocked(mk.Param("height"), lf, nh)
							gizmoInfoSig.Set(fmt.Sprintf("Mask Size  %.2f × %.2f", nw, nh))
							break
						}
					}
				}
				st.Project.Unlock()
				st.MarkInteractiveDirty()

			case ui.PointerRelease, ui.PointerCancel:
				if drag.mode != gizmoNone {
					drag.mode = gizmoNone
					gizmoInfoSig.Set("")
					st.EndInteractiveDrag()
				}
			}
		})

		viewport.Draw(func(p *ui.Painter, r ui.Rect) {
			drag.lastRect = r
			dst := computePreviewDstRect(st, r)

			// Resolve target bitmap: active comp OR secondary comp OR footage media asset!
			bmp := st.previewBitmap
			tgt := ""
			if targetSig != nil {
				tgt = targetSig.Peek()
			}
			if strings.HasPrefix(tgt, "media:") {
				aid := strings.TrimPrefix(tgt, "media:")
				st.Project.RLock()
				asset := st.Project.MediaByID(aid)
				st.Project.RUnlock()
				if asset != nil && len(asset.Pixels) >= asset.Width*asset.Height*4 && asset.Width > 0 && asset.Height > 0 {
					if altRGBA == nil || altRGBA.Bounds().Dx() != asset.Width || altRGBA.Bounds().Dy() != asset.Height {
						altRGBA = image.NewRGBA(image.Rect(0, 0, asset.Width, asset.Height))
						altBitmap = ui.NewBitmap(altRGBA)
					}
					copy(altRGBA.Pix, asset.Pixels[:asset.Width*asset.Height*4])
					altBitmap.Update(altRGBA)
					bmp = altBitmap
				}
			} else if strings.HasPrefix(tgt, "comp:") {
				cid := strings.TrimPrefix(tgt, "comp:")
				if cid != "" && cid != st.ActiveCompSig.Peek() {
					st.Project.RLock()
					sub := st.Project.CompByID(cid)
					st.Project.RUnlock()
					if sub != nil {
						pw, ph := st.proxyDims(st.ProxyScaleSig.Peek())
						fb, _ := st.Evaluator.RenderCompFrame(st.Project, sub, st.FrameSig.Peek(), pw, ph)
						if altRGBA == nil || altRGBA.Bounds().Dx() != pw || altRGBA.Bounds().Dy() != ph {
							altRGBA = image.NewRGBA(image.Rect(0, 0, pw, ph))
							altBitmap = ui.NewBitmap(altRGBA)
						}
						copy(altRGBA.Pix, fb.Pixels[:pw*ph*4])
						st.Evaluator.Pool.Release(fb)
						altBitmap.Update(altRGBA)
						bmp = altBitmap
					}
				}
			}

			if bmp != nil {
				p.Image(bmp, dst, 0)
			}

			// Always render clean selection outline + Anchor Point + optional 2.5D/3D RGB Orbital Gizmo
			// and interactive golden Mask outlines when viewing the active composition!
			if tgt == "" || tgt == "comp:"+st.ActiveCompSig.Peek() {
				selID := st.SelectedClipSig.Peek()
				selMaskID := st.SelectedMaskID.Peek()
				frame := st.FrameSig.Peek()
				st.Project.RLock()
				sel := st.Project.ClipByID(selID)
				if sel != nil && sel.ContainsFrame(frame) {
					if isManipulableClip(st.Project, sel) {
						cx, cy, ax, ay, hw, hh, rotDeg := clipScreenBox(st.Project, sel, frame, dst)
						tlX, tlY := rotatedPt(cx, cy, -hw, -hh, rotDeg)
						trX, trY := rotatedPt(cx, cy, hw, -hh, rotDeg)
						brX, brY := rotatedPt(cx, cy, hw, hh, rotDeg)
						blX, blY := rotatedPt(cx, cy, -hw, hh, rotDeg)

						boxAlpha := float32(0.90)
						if selMaskID != "" {
							boxAlpha = 0.35
						}
						var boxPath ui.Path
						boxPath.MoveTo(tlX, tlY)
						boxPath.LineTo(trX, trY)
						boxPath.LineTo(brX, brY)
						boxPath.LineTo(blX, blY)
						boxPath.Close()
						p.StrokePath(&boxPath, 1.3, theme.ColorAccent.Alpha(boxAlpha))

						// Rotation lollipop handle (rotates with layer!)
						topMidX, topMidY := rotatedPt(cx, cy, 0, -hh, rotDeg)
						rotHX, rotHY := rotatedPt(cx, cy, 0, -hh-18, rotDeg)
						var stem ui.Path
						stem.MoveTo(topMidX, topMidY)
						stem.LineTo(rotHX, rotHY)
						p.StrokePath(&stem, 1.3, theme.ColorAccent.Alpha(boxAlpha))
						rotH := ui.Rect{X: rotHX - 4.5, Y: rotHY - 4.5, W: 9, H: 9}
						p.Fill(rotH, theme.ColorAccent.Alpha(boxAlpha), theme.RadiusPill)

						// 4 Corner scale handles
						for _, cn := range [4][2]float32{{tlX, tlY}, {trX, trY}, {blX, blY}, {brX, brY}} {
							hr := ui.Rect{X: cn[0] - 4, Y: cn[1] - 4, W: 8, H: 8}
							p.Fill(hr, theme.ColorTextPrimary.Alpha(boxAlpha), 1)
							p.Border(hr, theme.ColorAccent.Alpha(boxAlpha), 1.2, 1)
						}

						// Anchor Point Target Crosshair (always visible on selected layer!)
						p.Border(ui.Rect{X: ax - 6, Y: ay - 6, W: 12, H: 12}, theme.ColorAccent.Alpha(boxAlpha), 1.2, theme.RadiusPill)
						p.Line(ax-9, ay, ax+9, ay, 1.2, theme.ColorAccent.Alpha(boxAlpha))
						p.Line(ax, ay-9, ax, ay+9, 1.2, theme.ColorAccent.Alpha(boxAlpha))

						// 2.5D / 3D RGB Orbital Gizmo (when layer Is3D == true)
						if sel.Is3D {
							draw3DOrbitalGizmo(p, ax, ay, 30)
						}

						// Draw Pen Path vertices if this is a Pen Path clip
						if len(sel.PathPoints) > 0 {
							minD := min(dst.W, dst.H)
							for _, pt := range sel.PathPoints {
								vx := dst.X + dst.W*0.5 + float32(pt[0])*minD
								vy := dst.Y + dst.H*0.5 + float32(pt[1])*minD
								p.Fill(ui.Rect{X: vx - 3.5, Y: vy - 3.5, W: 7, H: 7}, theme.ColorSocketRGBA, 1)
							}
						}
					}

					// Draw interactive golden Mask outlines & handles on the selected layer!
					if len(sel.Masks) > 0 {
						lf := frame - sel.StartFrame
						for mi := range sel.Masks {
							mk := &sel.Masks[mi]
							if mk.Mode == engine.MaskNone {
								continue
							}
							isSelMask := mk.ID == selMaskID
							maskCol := theme.ColorAccent.Alpha(0.58)
							strokeW := float32(1.4)
							hHalf := float32(3.5)
							if isSelMask {
								maskCol = theme.ColorAccent
								strokeW = 2.2
								hHalf = 4.5
							}

							mx := dst.X + dst.W*0.5 + float32(engine.EvalParam(mk.Param("pos_x"), lf))*dst.W*0.5
							my := dst.Y + dst.H*0.5 + float32(engine.EvalParam(mk.Param("pos_y"), lf))*dst.H*0.5
							mw := max(4, float32(engine.EvalParam(mk.Param("width"), lf))*dst.W*0.5)
							mh := max(4, float32(engine.EvalParam(mk.Param("height"), lf))*dst.H*0.5)

							drawMaskHandle := func(hx, hy float32) {
								hr := ui.Rect{X: hx - hHalf, Y: hy - hHalf, W: hHalf * 2, H: hHalf * 2}
								if isSelMask {
									p.Fill(hr, s.RGB(255, 255, 255), 1.5)
									p.Border(hr, maskCol, 1.6, 1.5)
								} else {
									p.Fill(hr, maskCol, 1)
								}
							}

							switch mk.Shape {
							case "ellipse":
								var ep ui.Path
								const segs = 36
								for si := 0; si <= segs; si++ {
									a := float64(si) * 2.0 * math.Pi / segs
									px := mx + mw*float32(math.Cos(a))
									py := my + mh*float32(math.Sin(a))
									if si == 0 {
										ep.MoveTo(px, py)
									} else {
										ep.LineTo(px, py)
									}
								}
								p.StrokePath(&ep, strokeW, maskCol)
								if isSelMask {
									// Subtle bounding box + 8 resize handles for selected ellipse mask!
									p.Border(ui.Rect{X: mx - mw, Y: my - mh, W: mw * 2, H: mh * 2}, maskCol.Alpha(0.35), 1.0, 0)
									for _, hp := range [8][2]float32{
										{mx - mw, my - mh}, {mx + mw, my - mh}, {mx - mw, my + mh}, {mx + mw, my + mh},
										{mx - mw, my}, {mx + mw, my}, {mx, my - mh}, {mx, my + mh},
									} {
										drawMaskHandle(hp[0], hp[1])
									}
								}
							case "path":
								if len(mk.Points) >= 2 {
									minD := min(dst.W, dst.H)
									var pp ui.Path
									for pi, pt := range mk.Points {
										vx := mx + float32(pt[0])*minD
										vy := my + float32(pt[1])*minD
										if pi == 0 {
											pp.MoveTo(vx, vy)
										} else {
											pp.LineTo(vx, vy)
										}
									}
									pp.Close()
									p.StrokePath(&pp, strokeW, maskCol)
									for _, pt := range mk.Points {
										vx := mx + float32(pt[0])*minD
										vy := my + float32(pt[1])*minD
										drawMaskHandle(vx, vy)
									}
								}
							default: // "rect"
								mr := ui.Rect{X: mx - mw, Y: my - mh, W: mw * 2, H: mh * 2}
								p.Border(mr, maskCol, strokeW, 0)
								for _, mc := range [4][2]float32{{mr.X, mr.Y}, {mr.X + mr.W, mr.Y}, {mr.X, mr.Y + mr.H}, {mr.X + mr.W, mr.Y + mr.H}} {
									drawMaskHandle(mc[0], mc[1])
								}
								if isSelMask {
									for _, mc := range [4][2]float32{{mx - mw, my}, {mx + mw, my}, {mx, my - mh}, {mx, my + mh}} {
										drawMaskHandle(mc[0], mc[1])
									}
								}
							}
							if isSelMask {
								p.Line(mx-5, my, mx+5, my, 1.2, maskCol)
								p.Line(mx, my-5, mx, my+5, 1.2, maskCol)
							}
						}
					}
				}
				st.Project.RUnlock()
			}
		})

		ui.Effect(func() {
			_ = st.FrameSig.Get()
			_ = st.ParamRevSig.Get()
			_ = st.PreviewRevSig.Get()
			_ = st.GraphRevSig.Get()
			_ = st.EffectsRevSig.Get()
			_ = st.SelectedClipSig.Get()
			_ = st.SelectedMaskID.Get()
			_ = st.PreviewZoomSig.Get()
			_ = st.PreviewPanXSig.Get()
			_ = st.PreviewPanYSig.Get()
			_ = st.ProxyScaleSig.Get()
			_ = st.ActiveCompSig.Get()
			if targetSig != nil {
				_ = targetSig.Get()
			}
			viewport.Repaint()
		})

		// Live Gizmo Transform Readout Chip while actively dragging
		ui.Dynamic(func() {
			info := gizmoInfoSig.Get()
			if info == "" {
				return
			}
			ui.Box().Style(
				s.Position(s.Absolute), s.Top(10), s.Left(10),
				s.Padding(3, 8), s.Background(s.RGBA(18, 20, 24, 0.90)),
				s.BorderWidth(1), s.BorderColor(theme.ColorAccent.Alpha(0.6)),
				s.Radius(theme.RadiusXS),
			).Children(func() {
				ui.Text(info).Style(theme.StyleMonoTabular, s.FontSize(theme.TextXS), s.TextColor(theme.ColorAccent))
			})
		})

		// Live-Mode-Only Frame Budget HUD (4.2ms / 16.6ms + BPM + Tap Tempo); completely hidden in Studio mode.
		renderLiveBudgetHUD(st)

		// Inline Text Editor Bar (appears when double-clicking a Text Layer directly on Preview!)
		ui.Show(inlineEditSig, func() {
			ui.Row().Style(
				s.Position(s.Absolute), s.Bottom(12), s.Left(20), s.Right(20), s.Height(34),
				s.PaddingX(theme.Space2), s.Background(s.RGBA(24, 26, 30, 0.96)),
				s.BorderWidth(1), s.BorderColor(theme.ColorAccent), s.Radius(theme.RadiusSM),
				s.Align(s.Center), s.Gap(theme.Space2),
			).Children(func() {
				ui.Text("Edit Text:").Style(s.FontSize(theme.TextXS), s.TextColor(theme.ColorAccent), s.NoWrap(true))
				ti := ui.TextInput(inlineTextSig)
				ti.Style(
					s.Grow(1), s.Height(24), s.PaddingX(theme.Space2),
					s.Background(theme.ColorControl), s.Radius(theme.RadiusXS),
					s.Font(theme.FontSans), s.FontSize(theme.TextSM), s.TextColor(theme.ColorTextPrimary),
				)
				ti.AutoFocus()
				ti.OnChange(func() {
					cid := st.SelectedClipSig.Peek()
					val := inlineTextSig.Peek()
					st.Project.Lock()
					if cl := st.Project.ClipByID(cid); cl != nil && cl.Kind == engine.ClipKindText {
						if cl.Text == nil {
							cl.Text = engine.DefaultTextProps(val)
						}
						cl.Text.Content = val
						cl.TextContent = val
					}
					st.Project.Unlock()
					st.MarkDirty()
				})
				ti.OnSubmit(func() { inlineEditSig.Set(false) })
				components.FluentCommandButton(nil, "Done", components.ButtonAccent, func() { inlineEditSig.Set(false) })
			})
		}, nil)
	})
}

// draw3DOrbitalGizmo paints the crisp RGB 3-axis 2.5D/3D orbital rotation rings centered on the anchor point.
func draw3DOrbitalGizmo(p *ui.Painter, cx, cy, rad float32) {
	drawEllipse := func(rx, ry, tiltDeg float32, col s.Color) {
		var path ui.Path
		tilt := float64(tiltDeg) * math.Pi / 180.0
		ct, st := math.Cos(tilt), math.Sin(tilt)
		const steps = 32
		for i := 0; i <= steps; i++ {
			a := float64(i) * 2.0 * math.Pi / steps
			lx := float64(rx) * math.Cos(a)
			ly := float64(ry) * math.Sin(a)
			px := cx + float32(lx*ct-ly*st)
			py := cy + float32(lx*st+ly*ct)
			if i == 0 {
				path.MoveTo(px, py)
			} else {
				path.LineTo(px, py)
			}
		}
		p.StrokePath(&path, 1.8, col)
	}
	// Red X-axis pitch ring, Green Y-axis yaw ring, Blue Z-axis roll ring
	drawEllipse(rad, rad*0.42, -22, s.RGB(239, 68, 68))
	drawEllipse(rad*0.42, rad, 18, s.RGB(34, 197, 94))
	drawEllipse(rad*0.85, rad*0.85, 0, s.RGB(59, 130, 246))
}

// renderPreviewWindow builds the primary docked-chrome Preview window (NO hover floaters, NO duplicate Play/Pause!).
func renderPreviewWindow(st *StudioState, win func() *mygo.Window) {
	renderPreviewWindowFor(st, win, WinPreview, st.TPeek("win.preview"), st.Preview1TargetSig, st.PreviewTopSig, func() {
		st.Manager.SetVisible(WinPreview, false)
	})
}

// renderDynamicPreviewWindow builds an unlimited independent secondary Preview window spawned on demand.
func renderDynamicPreviewWindow(st *StudioState, title string, targetSig *ui.Signal[string], topSig *ui.Signal[bool], win func() *mygo.Window, onClose func()) {
	renderPreviewWindowFor(st, win, WinPreview, title, targetSig, topSig, onClose)
}

func renderPreviewWindowFor(st *StudioState, win func() *mygo.Window, winID WindowID, title string, targetSig *ui.Signal[string], topSig *ui.Signal[bool], onClose func()) {
	bindAEPRShortcuts(st, winID)
	vibrant := theme.ApplyFluentBackdrop()

	zoomBtn := func(label string, val float64) {
		ui.ButtonBase().Style(
			s.Height(22), s.PaddingX(6), s.Radius(theme.RadiusXS),
			s.Background(func() s.Color {
				if st.PreviewZoomSig.Get() == val {
					return theme.ColorControlHover
				}
				return s.Transparent
			}),
			s.Align(s.Center), s.Cursor(s.CursorPointer), s.Hover(s.Background(theme.ColorSubtleHover)),
		).OnClick(func() {
			st.PreviewZoomSig.Set(val)
			if val == 0 {
				st.PreviewPanXSig.Set(0)
				st.PreviewPanYSig.Set(0)
			}
		}).Children(func() {
			ui.Text(label).Style(theme.StyleMonoTabular, s.FontSize(theme.TextXS), s.TextColor(func() s.Color {
				if st.PreviewZoomSig.Get() == val {
					return theme.ColorAccent
				}
				return theme.ColorTextSecondary
			}))
		})
	}

	proxyBtn := func(label string, scale engine.ProxyScale) {
		ui.ButtonBase().Style(
			s.Height(22), s.PaddingX(6), s.Radius(theme.RadiusXS),
			s.Background(func() s.Color {
				if st.ProxyScaleSig.Get() == scale {
					return theme.ColorControlHover
				}
				return s.Transparent
			}),
			s.Align(s.Center), s.Cursor(s.CursorPointer), s.Hover(s.Background(theme.ColorSubtleHover)),
		).OnClick(func() { st.SetProxyScale(scale) }).Children(func() {
			ui.Text(label).Style(theme.StyleMonoTabular, s.FontSize(theme.TextXS), s.TextColor(func() s.Color {
				if st.ProxyScaleSig.Get() == scale {
					return theme.ColorAccent
				}
				return theme.ColorTextSecondary
			}))
		})
	}

	ui.Column().Style(theme.StyleWindowContainer(vibrant)).Children(func() {
		// 1. Solid Docked Native WinUI 3 Title Bar
		components.FluentWindowTitleBar(
			win, theme.IconMonitor, title,
			func() string {
				return fmt.Sprintf("· %.1f fps · %dx%d", st.FPSSig.Get(), st.Project.Width, st.Project.Height)
			},
			false, topSig,
			func() { st.TogglePaletteFor(winID) },
			onClose,
		)

		ui.Divider()

		// 2. Clean Full-Bleed Live GPU Canvas
		ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.Background(theme.ColorCanvasDeep), s.Overflow(s.Clip)).Children(func() {
			renderPreviewViewportFor(st, targetSig)
		})

		ui.Divider()

		// 3. Solid Docked Native Bottom Status & Target Selector Bar (with unlimited "+ View" spawn!)
		ui.Row().Style(
			s.Width(s.Fill),
			s.Height(30),
			s.PaddingX(theme.Space2+2),
			s.Background(s.Transparent),
			s.Align(s.Center),
			s.Justify(s.SpaceBetween),
			s.Gap(theme.Space2),
			s.Overflow(s.Clip),
		).Children(func() {
			// Left: Target Comp / Footage Picker + "+ View" + Timecode readout
			ui.Row().Style(s.Align(s.Center), s.Gap(theme.Space1+2)).Children(func() {
				ui.ButtonBase().Style(
					s.Height(22), s.PaddingX(theme.Space2), s.Radius(theme.RadiusXS),
					s.Background(theme.ColorControl), s.BorderWidth(theme.BorderHairline),
					s.BorderColor(theme.ColorBorder), s.Align(s.Center), s.Gap(4),
					s.Cursor(s.CursorPointer), s.Hover(s.Background(theme.ColorControlHover)),
				).PopoverMenuButton(func(m *ui.Menu) {
					m.Item("Active Composition").OnClick(func() { targetSig.Set("") })
					st.Project.RLock()
					comps := append([]*engine.Scene(nil), st.Project.Comps...)
					media := append([]*engine.MediaAsset(nil), st.Project.Media...)
					st.Project.RUnlock()
					if len(comps) > 0 {
						m.Separator()
						for _, cp := range comps {
							c := cp
							m.Item("Comp: " + c.Name).OnClick(func() { targetSig.Set("comp:" + c.ID) })
						}
					}
					if len(media) > 0 {
						m.Separator()
						for _, a := range media {
							ma := a
							m.Item("Footage: " + ma.Name).OnClick(func() { targetSig.Set("media:" + ma.ID) })
						}
					}
					m.Separator()
					m.Item("New Preview Window").OnClick(func() {
						if st.Manager != nil {
							st.Manager.OpenNewPreviewWindow(targetSig.Peek())
						}
					})
				}).Children(func() {
					ui.Text(func() string {
						_ = st.MediaRevSig.Get()
						_ = st.ActiveCompSig.Get()
						tgt := targetSig.Get()
						if tgt == "" {
							return "Active Comp"
						}
						if strings.HasPrefix(tgt, "comp:") {
							id := strings.TrimPrefix(tgt, "comp:")
							st.Project.RLock()
							c := st.Project.CompByID(id)
							st.Project.RUnlock()
							if c != nil {
								return "Comp: " + c.Name
							}
						}
						if strings.HasPrefix(tgt, "media:") {
							id := strings.TrimPrefix(tgt, "media:")
							st.Project.RLock()
							a := st.Project.MediaByID(id)
							st.Project.RUnlock()
							if a != nil {
								return "Media: " + a.Name
							}
						}
						return "Active Comp"
					}).Style(s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextPrimary), s.NoWrap(true))
					ui.Icon(theme.IconChevronDown).Style(s.Size(10, 10), s.TextColor(theme.ColorTextMuted))
				})

				components.FluentIconButton(theme.IconPlus, "Open another Preview window", nil, func() {
					if st.Manager != nil {
						st.Manager.OpenNewPreviewWindow(targetSig.Peek())
					}
				})

				ui.Text(func() string {
					return fmt.Sprintf("%s · %04d", FormatTimecode(st.FrameSig.Get(), st.Project.FPS), st.FrameSig.Get())
				}).Style(theme.StyleMonoTabular, s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextMuted), s.NoWrap(true))
			})

			// Right: Live RAM indicator + Free RAM button + Proxy Resolution + Viewport Zoom
			ui.Row().Style(s.Align(s.Center), s.Gap(2)).Children(func() {
				ui.ButtonBase().Style(
					s.Height(22), s.PaddingX(6), s.Radius(theme.RadiusXS),
					s.Background(theme.ColorControl), s.BorderWidth(theme.BorderHairline),
					s.BorderColor(theme.ColorBorder), s.Align(s.Center), s.Gap(4),
					s.Cursor(s.CursorPointer), s.Hover(s.Background(theme.ColorControlHover)),
				).Tooltip("Free RAM Preview & decoded video caches now").OnClick(func() {
					st.PurgeRAMCache()
				}).Children(func() {
					ui.Text(func() string {
						_ = st.CacheRevSig.Get()
						return fmt.Sprintf("RAM %dM · Free", st.RAMUsageMBSig.Get())
					}).Style(theme.StyleMonoTabular, s.FontSize(10), s.TextColor(theme.ColorTextSecondary), s.NoWrap(true))
				})
				ui.Box().Style(s.Width(1), s.Height(14), s.Background(theme.ColorBorder), s.MarginX(4))
				proxyBtn("1:1", engine.ProxyFull)
				proxyBtn("1/2", engine.ProxyHalf)
				proxyBtn("1/4", engine.ProxyQuarter)
				ui.Box().Style(s.Width(1), s.Height(14), s.Background(theme.ColorBorder), s.MarginX(4))
				zoomBtn("Fit", 0)
				zoomBtn("50%", 0.5)
				zoomBtn("100%", 1.0)
			})
		})

		components.CommandPaletteOverlay(
			func() bool { return st.PaletteWinSig.Get() == winID },
			st.ClosePalette,
			st.PaletteQuerySig,
			func() string { return st.T("pal.placeholder") },
			func() string { return st.T("pal.empty") },
			st.BuildCommands,
		)
	})
}
