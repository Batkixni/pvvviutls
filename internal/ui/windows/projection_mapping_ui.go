package windows

import (
	"fmt"
	"math"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"avvvi/internal/live"
	"avvvi/internal/ui/components"
	"avvvi/internal/ui/theme"
)

// renderProjectionMappingWindow renders the dedicated Arena Advanced Output / TouchDesigner
// KantanMapper-style interactive Projection Mapping editor:
//   - Left: Multi-slice list + multi-projector quick templates (Single / Dual Edge-Blend / 2x2 Wall)
//   - Center: Live 120Hz interactive stage with Output Transform (4-corner Homography + perspective grid)
//     and Input Selection (visual source crop box), both updating the fullscreen projector in real time!
//   - Right: Exact numeric ScrubbableInputs for Corners, Source Crop, Flip/Opacity, and 4-Edge Gamma Blending.
func renderProjectionMappingWindow(st *StudioState, win func() *mygo.Window) {
	st.initProjectionMapping()
	vibrant := theme.ApplyFluentBackdrop()
	tabSig := ui.NewSignal("output") // "output" (Output Transform) | "input" (Input Selection)

	ui.Shortcut(0, ui.KeyEscape, func() {
		if st.Manager != nil {
			st.Manager.SetVisible(WinProjectionMap, false)
		}
	})

	ui.Column().Style(theme.StyleWindowContainer(vibrant)).Children(func() {
		components.FluentWindowTitleBar(
			win, theme.IconCube3D, "Projection Mapping",
			func() string {
				_ = st.WarpRevSig.Get()
				return fmt.Sprintf("— %d Slice(s) · Homography & Edge Blend", len(st.WarpSlices))
			},
			false, st.ProjMapTopSig, nil,
			func() {
				if st.Manager != nil {
					st.Manager.SetVisible(WinProjectionMap, false)
				}
			},
		)
		ui.Divider()

		// Top Mapping Action Bar
		ui.Row().Style(
			s.Width(s.Fill),
			s.Height(36),
			s.PaddingX(theme.Space3),
			s.Align(s.Center),
			s.Justify(s.SpaceBetween),
			s.Gap(theme.Space2),
			s.Overflow(s.Clip),
		).Children(func() {
			// Mode Tabs: Input Selection | Output Transform
			ui.Row().Style(s.Align(s.Center), s.Gap(theme.Space1)).Children(func() {
				tabBtn := func(id, label string) {
					ui.ButtonBase().Style(
						s.Height(24),
						s.PaddingX(theme.Space2+2),
						s.Radius(theme.RadiusXS),
						s.Background(func() s.Color {
							if tabSig.Get() == id {
								return theme.ColorAccent
							}
							return theme.ColorControl
						}),
						s.BorderWidth(theme.BorderHairline),
						s.BorderColor(func() s.Color {
							if tabSig.Get() == id {
								return theme.ColorAccent
							}
							return theme.ColorBorder
						}),
						s.Align(s.Center),
						s.Cursor(s.CursorPointer),
					).OnClick(func() {
						tabSig.Set(id)
						st.ForceRefreshProjectionOutput()
					}).Children(func() {
						ui.Text(label).Style(
							s.FontSize(theme.TextXS),
							s.FontWeight(theme.WeightSemi),
							s.TextColor(func() s.Color {
								if tabSig.Get() == id {
									return theme.ColorTextOnAccent
								}
								return theme.ColorTextSecondary
							}),
							s.NoWrap(true),
						)
					})
				}
				tabBtn("input", "Input Selection")
				tabBtn("output", "Output Transform")
			})

			// Live Stage Toggles & Display Output Launcher
			ui.Row().Style(s.Align(s.Center), s.Gap(theme.Space1+2), s.Shrink(0)).Children(func() {
				togglePill := func(label string, sig *ui.Signal[bool], danger bool) {
					ui.ButtonBase().Style(
						s.Height(24),
						s.PaddingX(theme.Space2),
						s.Radius(theme.RadiusXS),
						s.Background(func() s.Color {
							if sig.Get() {
								if danger {
									return theme.ColorDanger.Alpha(0.24)
								}
								return theme.ColorAccent.Alpha(0.22)
							}
							return theme.ColorControl
						}),
						s.BorderWidth(theme.BorderHairline),
						s.BorderColor(func() s.Color {
							if sig.Get() {
								if danger {
									return theme.ColorDanger
								}
								return theme.ColorAccent
							}
							return theme.ColorBorder
						}),
						s.Align(s.Center),
						s.Cursor(s.CursorPointer),
					).OnClick(func() {
						sig.Set(!sig.Peek())
						st.ForceRefreshProjectionOutput()
					}).Children(func() {
						ui.Text(label).Style(
							s.FontSize(theme.TextXS),
							s.TextColor(func() s.Color {
								if sig.Get() {
									if danger {
										return theme.ColorDanger
									}
									return theme.ColorAccent
								}
								return theme.ColorTextSecondary
							}),
							s.NoWrap(true),
						)
					})
				}

				togglePill("Grid", st.WarpGridSig, false)
				togglePill("Test Card", st.WarpTestPatternSig, false)
				togglePill("Edit on Screen", st.WarpEditOnOutSig, false)
				togglePill("Bypass", st.WarpBypassSig, false)
				togglePill("Blackout", st.WarpBlackoutSig, true)

				ui.ButtonBase().Style(
					s.Height(24),
					s.PaddingX(theme.Space2+2),
					s.Radius(theme.RadiusXS),
					s.Background(theme.ColorAccent),
					s.Align(s.Center),
					s.Cursor(s.CursorPointer),
					s.Hover(s.Background(theme.ColorAccentHover)),
				).PopoverMenuButton(func(m *ui.Menu) {
					populateProjectionMonitorMenu(st, m)
				}).Children(func() {
					ui.Text("Fullscreen Output").Style(
						s.FontSize(theme.TextXS),
						s.FontWeight(theme.WeightBold),
						s.TextColor(theme.ColorTextOnAccent),
						s.NoWrap(true),
					)
				})
			})
		})

		ui.Divider()

		// Main 3-Pane Mapping Workspace: Slices | Interactive Stage | Slice Inspector
		ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Overflow(s.Clip)).Children(func() {
			// LEFT: Slice Hierarchy & Multi-Projector Presets
			renderMappingSliceSidebar(st)

			ui.Box().Style(s.Width(1), s.Height(s.Fill), s.Background(theme.ColorBorder))

			// CENTER: Interactive Mapping Stage Canvas
			renderInteractiveMappingStage(st, tabSig)

			ui.Box().Style(s.Width(1), s.Height(s.Fill), s.Background(theme.ColorBorder))

			// RIGHT: Selected Slice Numeric Inspector
			renderMappingSliceInspector(st)
		})
	})
}

func populateProjectionMonitorMenu(st *StudioState, m *ui.Menu) {
	mons := live.EnumDisplayMonitors()
	if len(mons) == 0 {
		m.Item("Display 1 · Fullscreen").OnClick(func() {
			if st.Manager != nil {
				_ = st.Manager.OpenProjectionWindow(0)
			}
		})
	} else {
		for _, mon := range mons {
			idx := mon.Index
			tag := ""
			if mon.Primary {
				tag = " · Primary"
			}
			lbl := fmt.Sprintf("Display %d · %dx%d%s", idx+1, mon.Width, mon.Height, tag)
			m.Item(lbl).OnClick(func() {
				if st.Manager != nil {
					_ = st.Manager.OpenProjectionWindow(idx)
				}
			})
		}
	}
	m.Separator()
	m.Item("Close Fullscreen Output").OnClick(func() {
		if st.Manager != nil {
			st.Manager.CloseProjectionWindow()
		}
	})
}

func renderMappingSliceSidebar(st *StudioState) {
	ui.Column().Style(
		s.Width(196),
		s.Height(s.Fill),
		s.Padding(theme.Space2+2),
		s.Gap(theme.Space2),
		s.Shrink(0),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Text("Slices").Style(s.FontSize(theme.TextSM), s.FontWeight(theme.WeightSemi), s.TextColor(theme.ColorTextPrimary))
			ui.Row().Style(s.Gap(4)).Children(func() {
				components.FluentCommandButton(nil, "+ Slice", components.ButtonAccent, func() {
					st.AddWarpSlice()
				})
			})
		})

		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
			ui.Dynamic(func() {
				_ = st.WarpRevSig.Get()
				selID := st.WarpSelectedSliceSig.Get()
				ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					for i := range st.WarpSlices {
						sl := st.WarpSlices[i]
						id := sl.ID
						isSel := id == selID
						ui.Row().Style(
							s.Width(s.Fill),
							s.Height(30),
							s.PaddingX(theme.Space2),
							s.Radius(theme.RadiusXS),
							s.Background(func() s.Color {
								if isSel {
									return theme.ColorAccent.Alpha(0.18)
								}
								return theme.ColorControl
							}),
							s.BorderWidth(theme.BorderHairline),
							s.BorderColor(func() s.Color {
								if isSel {
									return theme.ColorAccent
								}
								return theme.ColorBorderSubtle
							}),
							s.Align(s.Center),
							s.Justify(s.SpaceBetween),
							s.Gap(4),
							s.Cursor(s.CursorPointer),
						).OnClick(func() {
							st.WarpSelectedSliceSig.Set(id)
							st.ForceRefreshProjectionOutput()
						}).Children(func() {
							fw := theme.WeightRegular
							if isSel {
								fw = theme.WeightSemi
							}
							tc := theme.ColorTextPrimary
							if !sl.Enabled {
								tc = theme.ColorTextMuted
							} else if isSel {
								tc = theme.ColorAccent
							}
							ui.Text(sl.Name).Style(
								s.FontSize(theme.TextXS),
								s.FontWeight(fw),
								s.TextColor(tc),
								s.NoWrap(true),
							)
							ui.ButtonBase().Style(
								s.Height(18), s.PaddingX(5), s.Radius(3),
								s.Background(theme.ColorPanelElevated),
								s.Cursor(s.CursorPointer),
							).OnClick(func() {
								if target := st.WarpSliceByID(id); target != nil {
									target.Enabled = !target.Enabled
									st.CommitWarpEdit()
								}
							}).Children(func() {
								lbl := "ON"
								col := theme.ColorAccent
								if !sl.Enabled {
									lbl = "OFF"
									col = theme.ColorTextMuted
								}
								ui.Text(lbl).Style(theme.StyleMonoTabular, s.FontSize(9), s.TextColor(col))
							})
						})
					}
				})
			})
		})

		// Slice Edit Actions
		ui.Row().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
			components.FluentCommandButton(nil, "Duplicate", components.ButtonNeutral, func() {
				st.DuplicateWarpSlice(st.WarpSelectedSliceSig.Peek())
			})
			components.FluentCommandButton(nil, "Delete", components.ButtonSubtle, func() {
				st.DeleteWarpSlice(st.WarpSelectedSliceSig.Peek())
			})
		})

		ui.Divider()

		// Quick Multi-Projector / Stage Layouts
		ui.Text("Stage Presets").Style(s.FontSize(theme.TextXS), s.FontWeight(theme.WeightSemi), s.TextColor(theme.ColorTextMuted))
		ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
			components.FluentCommandButton(nil, "Single Fullscreen", components.ButtonSubtle, func() {
				st.SetWarpSlices([]live.WarpSlice{live.DefaultWarpSlice("slice-1", "Main Wall")})
			})
			components.FluentCommandButton(nil, "Dual Soft-Edge Blend", components.ButtonSubtle, func() {
				left := live.DefaultWarpSlice("slice-l", "Left Projector")
				left.SrcRect = [4]float64{0, 0, 0.56, 1}
				left.DstCorners = [4][2]float64{{0, 0}, {0.54, 0}, {0.54, 1}, {0, 1}}
				left.BlendRight = 0.16
				right := live.DefaultWarpSlice("slice-r", "Right Projector")
				right.SrcRect = [4]float64{0.44, 0, 1, 1}
				right.DstCorners = [4][2]float64{{0.46, 0}, {1, 0}, {1, 1}, {0.46, 1}}
				right.BlendLeft = 0.16
				st.SetWarpSlices([]live.WarpSlice{left, right})
			})
			components.FluentCommandButton(nil, "2x2 Quad Wall", components.ButtonSubtle, func() {
				mk := func(id, name string, x0, y0, x1, y1 float64) live.WarpSlice {
					sl := live.DefaultWarpSlice(id, name)
					sl.SrcRect = [4]float64{x0, y0, x1, y1}
					sl.DstCorners = [4][2]float64{{x0, y0}, {x1, y0}, {x1, y1}, {x0, y1}}
					return sl
				}
				st.SetWarpSlices([]live.WarpSlice{
					mk("q-tl", "Wall TL", 0, 0, 0.5, 0.5),
					mk("q-tr", "Wall TR", 0.5, 0, 1, 0.5),
					mk("q-bl", "Wall BL", 0, 0.5, 0.5, 1),
					mk("q-br", "Wall BR", 0.5, 0.5, 1, 1),
				})
			})
		})
	})
}

// stageFitRect computes the centered aspect-matched stage rectangle inside container bounds (w, h)
// with generous bleed padding so corners can be dragged cleanly past [0..1] boundaries.
func stageFitRect(containerW, containerH float32, aspect float64, pad float32) (sx, sy, sw, sh float32) {
	availW := containerW - pad*2
	availH := containerH - pad*2
	if availW < 40 {
		availW = containerW
	}
	if availH < 40 {
		availH = containerH
	}
	if aspect <= 0.1 {
		aspect = 16.0 / 9.0
	}
	if float64(availW)/float64(availH) > aspect {
		sh = availH
		sw = float32(float64(sh) * aspect)
	} else {
		sw = availW
		sh = float32(float64(sw) / aspect)
	}
	sx = (containerW - sw) * 0.5
	sy = (containerH - sh) * 0.5
	return
}

func renderInteractiveMappingStage(st *StudioState, tabSig *ui.Signal[string]) {
	var stageW, stageH float32 = 640, 420
	dragRev := ui.NewSignal(0)

	const (
		dragNone = iota
		dragCorner
		dragWhole
		dragCropCorner
		dragCropWhole
	)
	dragMode := dragNone
	dragSliceID := ""
	dragIdx := -1
	var dragStartX, dragStartY float64
	var origCorners [4][2]float64
	var origRect [4]float64

	aspect := func() float64 {
		if st.Project != nil && st.Project.Width > 0 && st.Project.Height > 0 {
			return float64(st.Project.Width) / float64(st.Project.Height)
		}
		return 16.0 / 9.0
	}

	canvas := ui.Box().Style(
		s.Grow(1),
		s.Height(s.Fill),
		s.Background(theme.ColorCanvasDeep),
		s.Overflow(s.Clip),
	)

	canvas.OnPointer(func(ev ui.PointerEvent) {
		sx, sy, sw, sh := stageFitRect(stageW, stageH, aspect(), 36)
		if sw <= 1 || sh <= 1 {
			return
		}
		nx := float64(ev.X-sx) / float64(sw)
		ny := float64(ev.Y-sy) / float64(sh)
		mode := tabSig.Peek()

		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button != 0 {
				return
			}
			if mode == "input" {
				sl := st.SelectedWarpSlice()
				if sl == nil {
					return
				}
				u0, v0, u1, v1 := sl.SrcRect[0], sl.SrcRect[1], sl.SrcRect[2], sl.SrcRect[3]
				pts := [4][2]float64{{u0, v0}, {u1, v0}, {u1, v1}, {u0, v1}}
				for i, pt := range pts {
					px := sx + float32(pt[0])*sw
					py := sy + float32(pt[1])*sh
					if math.Hypot(float64(ev.X-px), float64(ev.Y-py)) <= 14 {
						dragMode = dragCropCorner
						dragSliceID = sl.ID
						dragIdx = i
						origRect = sl.SrcRect
						return
					}
				}
				if nx >= u0 && nx <= u1 && ny >= v0 && ny <= v1 {
					dragMode = dragCropWhole
					dragSliceID = sl.ID
					dragStartX, dragStartY = nx, ny
					origRect = sl.SrcRect
				}
				return
			}

			// Output Transform mode: first hit-test selected slice's 4 corners, then other slices' corners, then slice interiors!
			selID := st.WarpSelectedSliceSig.Peek()
			checkCorner := func(sl *live.WarpSlice) bool {
				if sl == nil || !sl.Enabled {
					return false
				}
				for i, c := range sl.DstCorners {
					px := sx + float32(c[0])*sw
					py := sy + float32(c[1])*sh
					if math.Hypot(float64(ev.X-px), float64(ev.Y-py)) <= 15 {
						st.WarpSelectedSliceSig.Set(sl.ID)
						dragMode = dragCorner
						dragSliceID = sl.ID
						dragIdx = i
						dragStartX, dragStartY = nx, ny
						origCorners = sl.DstCorners
						return true
					}
				}
				return false
			}
			if checkCorner(st.WarpSliceByID(selID)) {
				return
			}
			for i := len(st.WarpSlices) - 1; i >= 0; i-- {
				if checkCorner(&st.WarpSlices[i]) {
					return
				}
			}
			// Interior polygon hit-test -> drag entire slice!
			for i := len(st.WarpSlices) - 1; i >= 0; i-- {
				sl := &st.WarpSlices[i]
				if sl.Enabled && live.PointInQuad(nx, ny, sl.DstCorners) {
					st.WarpSelectedSliceSig.Set(sl.ID)
					dragMode = dragWhole
					dragSliceID = sl.ID
					dragStartX, dragStartY = nx, ny
					origCorners = sl.DstCorners
					st.ForceRefreshProjectionOutput()
					return
				}
			}

		case ui.PointerMove:
			if dragMode == dragNone {
				return
			}
			fine := 1.0
			if ev.Mods&ui.Shift != 0 {
				fine = 0.25
			}
			switch dragMode {
			case dragCorner:
				tx := origCorners[dragIdx][0] + (nx-dragStartX)*fine
				ty := origCorners[dragIdx][1] + (ny-dragStartY)*fine
				st.MoveWarpCorner(dragSliceID, dragIdx, tx, ty)
				dragRev.Update(func(v int) int { return v + 1 })
				canvas.Repaint()
			case dragWhole:
				dx := (nx - dragStartX) * fine
				dy := (ny - dragStartY) * fine
				st.TranslateWarpSlice(dragSliceID, origCorners, dx, dy)
				dragRev.Update(func(v int) int { return v + 1 })
				canvas.Repaint()
			case dragCropCorner:
				if sl := st.WarpSliceByID(dragSliceID); sl != nil {
					cx := math.Max(0, math.Min(1, nx))
					cy := math.Max(0, math.Min(1, ny))
					switch dragIdx {
					case 0:
						sl.SrcRect[0] = math.Min(cx, sl.SrcRect[2]-0.04)
						sl.SrcRect[1] = math.Min(cy, sl.SrcRect[3]-0.04)
					case 1:
						sl.SrcRect[2] = math.Max(cx, sl.SrcRect[0]+0.04)
						sl.SrcRect[1] = math.Min(cy, sl.SrcRect[3]-0.04)
					case 2:
						sl.SrcRect[2] = math.Max(cx, sl.SrcRect[0]+0.04)
						sl.SrcRect[3] = math.Max(cy, sl.SrcRect[1]+0.04)
					case 3:
						sl.SrcRect[0] = math.Min(cx, sl.SrcRect[2]-0.04)
						sl.SrcRect[3] = math.Max(cy, sl.SrcRect[1]+0.04)
					}
					st.ForceRefreshProjectionOutput()
					dragRev.Update(func(v int) int { return v + 1 })
					canvas.Repaint()
				}
			case dragCropWhole:
				if sl := st.WarpSliceByID(dragSliceID); sl != nil {
					rw := origRect[2] - origRect[0]
					rh := origRect[3] - origRect[1]
					nu0 := math.Max(0, math.Min(1-rw, origRect[0]+(nx-dragStartX)*fine))
					nv0 := math.Max(0, math.Min(1-rh, origRect[1]+(ny-dragStartY)*fine))
					sl.SrcRect = [4]float64{nu0, nv0, nu0 + rw, nv0 + rh}
					st.ForceRefreshProjectionOutput()
					dragRev.Update(func(v int) int { return v + 1 })
					canvas.Repaint()
				}
			}

		case ui.PointerRelease, ui.PointerCancel:
			if dragMode != dragNone {
				dragMode = dragNone
				st.CommitWarpEdit()
			}
		}
	})

	// Paint live warped preview + Arena/KantanMapper vector wireframe, perspective grid & handles!
	canvas.Draw(func(p *ui.Painter, r ui.Rect) {
		stageW, stageH = r.W, r.H
		sx, sy, sw, sh := stageFitRect(r.W, r.H, aspect(), 36)
		rx, ry := r.X+sx, r.Y+sy

		// Projector physical frame backdrop (#000000) + outer bezel hairline
		p.Fill(ui.Rect{X: rx, Y: ry, W: sw, H: sh}, s.Hex("#000000"), 2)
		strokeRectPath(p, ui.Rect{X: rx, Y: ry, W: sw, H: sh}, 1, theme.ColorBorder)

		mode := tabSig.Peek()
		var bmp *ui.Bitmap
		if mode == "input" {
			bmp = st.previewBitmap
		} else {
			bmp = st.projectionBitmap
		}
		if bmp != nil {
			p.Image(bmp, ui.Rect{X: rx, Y: ry, W: sw, H: sh}, ui.FillBox)
		}

		if mode == "input" {
			drawInputCropOverlay(p, st, rx, ry, sw, sh)
		} else {
			drawOutputWarpOverlay(p, st, rx, ry, sw, sh, true)
		}
	})

	ui.Effect(func() {
		_ = st.ProjOutputRevSig.Get()
		_ = st.PreviewRevSig.Get()
		_ = st.WarpRevSig.Get()
		_ = st.WarpSelectedSliceSig.Get()
		_ = tabSig.Get()
		_ = dragRev.Get()
		canvas.Repaint()
	})

	canvas.Children(func() {
		// Subtle bottom-left interaction hint
		ui.Box().Style(
			s.Position(s.Absolute),
			s.Left(12),
			s.Bottom(10),
			s.Padding(3, 8),
			s.Radius(theme.RadiusXS),
			s.Background(theme.ColorPanelElevated.Alpha(0.85)),
			s.BorderWidth(theme.BorderHairline),
			s.BorderColor(theme.ColorBorderSubtle),
		).Children(func() {
			ui.Text(func() string {
				if tabSig.Get() == "input" {
					return "Input Selection · Drag handles to crop source region · Hold Shift for fine adjust"
				}
				return "Output Transform · Drag 4 corners to corner-pin · Drag inside quad to move · Shift = fine"
			}).Style(s.FontSize(10), s.TextColor(theme.ColorTextMuted), s.NoWrap(true))
		})
	})
}

func strokeRectPath(p *ui.Painter, rect ui.Rect, width float32, col s.Color) {
	var path ui.Path
	path.MoveTo(rect.X, rect.Y)
	path.LineTo(rect.X+rect.W, rect.Y)
	path.LineTo(rect.X+rect.W, rect.Y+rect.H)
	path.LineTo(rect.X, rect.Y+rect.H)
	path.Close()
	p.StrokePath(&path, width, col)
}

func drawInputCropOverlay(p *ui.Painter, st *StudioState, rx, ry, sw, sh float32) {
	sl := st.SelectedWarpSlice()
	if sl == nil {
		return
	}
	u0, v0, u1, v1 := float32(sl.SrcRect[0]), float32(sl.SrcRect[1]), float32(sl.SrcRect[2]), float32(sl.SrcRect[3])
	x0, y0 := rx+u0*sw, ry+v0*sh
	w, h := (u1-u0)*sw, (v1-v0)*sh

	// Dimmed crop frame + crisp #60CDFF border + 4 draggable corner circles
	p.Fill(ui.Rect{X: x0, Y: y0, W: w, H: h}, theme.ColorAccent.Alpha(0.10), 0)
	strokeRectPath(p, ui.Rect{X: x0, Y: y0, W: w, H: h}, 2, theme.ColorAccent)

	corners := [4][2]float32{{x0, y0}, {x0 + w, y0}, {x0 + w, y0 + h}, {x0, y0 + h}}
	for _, c := range corners {
		p.Fill(ui.Rect{X: c[0] - 6, Y: c[1] - 6, W: 12, H: 12}, theme.ColorCanvasDeep, 6)
		p.Fill(ui.Rect{X: c[0] - 4.5, Y: c[1] - 4.5, W: 9, H: 9}, theme.ColorAccent, 4.5)
	}
}

// drawOutputWarpOverlay paints true perspective-warped 4x4 grid lines, edge-blend guides,
// outer slice outlines, and 4 draggable corner handles in unified #60CDFF accent color.
func drawOutputWarpOverlay(p *ui.Painter, st *StudioState, rx, ry, sw, sh float32, showInactive bool) {
	selID := st.WarpSelectedSliceSig.Peek()
	unitQuad := [4][2]float64{{0, 0}, {1, 0}, {1, 1}, {0, 1}}

	for i := range st.WarpSlices {
		sl := st.WarpSlices[i]
		if !sl.Enabled {
			continue
		}
		isSel := sl.ID == selID
		if !isSel && !showInactive {
			continue
		}

		H, err := live.SolveHomography(unitQuad, sl.DstCorners)
		lineCol := theme.ColorAccent.Alpha(0.35)
		gridCol := theme.ColorAccent.Alpha(0.18)
		strokeW := float32(1.2)
		if isSel {
			lineCol = theme.ColorAccent
			gridCol = theme.ColorAccent.Alpha(0.42)
			strokeW = 2.0
		}

		// Perspective internal 4x4 subdivision lines & edge-blend guides
		if err == nil {
			const divs = 4
			for d := 1; d < divs; d++ {
				t := float64(d) / float64(divs)
				// Vertical perspective line u=t, v=0..1
				ux0, uy0 := live.ApplyHomography(H, t, 0)
				ux1, uy1 := live.ApplyHomography(H, t, 1)
				var vp ui.Path
				vp.MoveTo(rx+float32(ux0)*sw, ry+float32(uy0)*sh)
				vp.LineTo(rx+float32(ux1)*sw, ry+float32(uy1)*sh)
				p.StrokePath(&vp, 1.0, gridCol)

				// Horizontal perspective line v=t, u=0..1
				vx0, vy0 := live.ApplyHomography(H, 0, t)
				vx1, vy1 := live.ApplyHomography(H, 1, t)
				var hp ui.Path
				hp.MoveTo(rx+float32(vx0)*sw, ry+float32(vy0)*sh)
				hp.LineTo(rx+float32(vx1)*sw, ry+float32(vy1)*sh)
				p.StrokePath(&hp, 1.0, gridCol)
			}

			// Edge-blending zone indicator lines (shown when blend > 0)
			if isSel {
				blendCol := s.RGBA(255, 255, 255, 0.55)
				drawGuide := func(u0, v0, u1, v1 float64) {
					ax, ay := live.ApplyHomography(H, u0, v0)
					bx, by := live.ApplyHomography(H, u1, v1)
					var gp ui.Path
					gp.MoveTo(rx+float32(ax)*sw, ry+float32(ay)*sh)
					gp.LineTo(rx+float32(bx)*sw, ry+float32(by)*sh)
					p.StrokePath(&gp, 1.2, blendCol)
				}
				if sl.BlendLeft > 0.005 {
					drawGuide(sl.BlendLeft, 0, sl.BlendLeft, 1)
				}
				if sl.BlendRight > 0.005 {
					drawGuide(1-sl.BlendRight, 0, 1-sl.BlendRight, 1)
				}
				if sl.BlendTop > 0.005 {
					drawGuide(0, sl.BlendTop, 1, sl.BlendTop)
				}
				if sl.BlendBot > 0.005 {
					drawGuide(0, 1-sl.BlendBot, 1, 1-sl.BlendBot)
				}
			}
		}

		// Outer quad perimeter
		var quad ui.Path
		for c := 0; c < 4; c++ {
			px := rx + float32(sl.DstCorners[c][0])*sw
			py := ry + float32(sl.DstCorners[c][1])*sh
			if c == 0 {
				quad.MoveTo(px, py)
			} else {
				quad.LineTo(px, py)
			}
		}
		quad.Close()
		p.StrokePath(&quad, strokeW, lineCol)

		// Draggable Corner Handles (larger crisp double-ring on active slice)
		rad := float32(4.5)
		if isSel {
			rad = 6.5
		}
		for c := 0; c < 4; c++ {
			px := rx + float32(sl.DstCorners[c][0])*sw
			py := ry + float32(sl.DstCorners[c][1])*sh
			p.Fill(ui.Rect{X: px - rad - 2, Y: py - rad - 2, W: (rad + 2) * 2, H: (rad + 2) * 2}, s.Hex("#09090B"), rad+2)
			p.Fill(ui.Rect{X: px - rad, Y: py - rad, W: rad * 2, H: rad * 2}, lineCol, rad)
			if isSel {
				p.Fill(ui.Rect{X: px - 2, Y: py - 2, W: 4, H: 4}, s.Hex("#09090B"), 2)
			}
		}
	}
}

func renderMappingSliceInspector(st *StudioState) {
	ui.ScrollView().Style(s.Width(264), s.Height(s.Fill), s.Shrink(0)).Children(func() {
		ui.Dynamic(func() {
			_ = st.WarpRevSig.Get()
			selID := st.WarpSelectedSliceSig.Get()
			sl := st.WarpSliceByID(selID)
			if sl == nil {
				sl = st.SelectedWarpSlice()
			}
			if sl == nil {
				return
			}
			id := sl.ID

			ui.Column().Style(s.Width(s.Fill), s.Padding(theme.Space3), s.Gap(theme.Space2+2)).Children(func() {
				// Slice Header & Name
				nameSig := ui.NewSignal(sl.Name)
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(6)).Children(func() {
					ti := ui.TextInput(nameSig)
					ti.Style(
						s.Grow(1), s.Height(26), s.PaddingX(theme.Space2),
						s.Background(theme.ColorControl), s.BorderWidth(theme.BorderHairline),
						s.BorderColor(theme.ColorBorder), s.Radius(theme.RadiusXS),
						s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextPrimary),
					)
					ti.OnChange(func() {
						if cur := st.WarpSliceByID(id); cur != nil {
							cur.Name = nameSig.Peek()
							st.CommitWarpEdit()
						}
					})
					components.FluentCommandButton(nil, "Reset", components.ButtonSubtle, func() {
						st.ResetWarpSliceCorners(id)
					})
				})

				// Flip & Opacity
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
					flipBtn := func(label string, active bool, onClick func()) {
						ui.ButtonBase().Style(
							s.Height(22), s.PaddingX(8), s.Radius(theme.RadiusXS),
							s.Background(func() s.Color {
								if active {
									return theme.ColorAccent.Alpha(0.22)
								}
								return theme.ColorControl
							}),
							s.BorderWidth(theme.BorderHairline),
							s.BorderColor(func() s.Color {
								if active {
									return theme.ColorAccent
								}
								return theme.ColorBorder
							}),
							s.Align(s.Center), s.Cursor(s.CursorPointer),
						).OnClick(onClick).Children(func() {
							ui.Text(label).Style(s.FontSize(10), s.TextColor(theme.ColorTextPrimary))
						})
					}
					flipBtn("Flip H", sl.FlipH, func() {
						if cur := st.WarpSliceByID(id); cur != nil {
							cur.FlipH = !cur.FlipH
							st.CommitWarpEdit()
						}
					})
					flipBtn("Flip V", sl.FlipV, func() {
						if cur := st.WarpSliceByID(id); cur != nil {
							cur.FlipV = !cur.FlipV
							st.CommitWarpEdit()
						}
					})
				})

				components.ScrubbableInput(components.ScrubbableProps{
					Label: "Opacity", Default: 1.0, Min: 0, Max: 1, Step: 0.02,
					Read: func() float64 {
						_ = st.WarpRevSig.Get()
						if cur := st.WarpSliceByID(id); cur != nil {
							if cur.Opacity <= 0 {
								return 1.0
							}
							return cur.Opacity
						}
						return 1.0
					},
					OnChange: func(v float64) {
						if cur := st.WarpSliceByID(id); cur != nil {
							cur.Opacity = v
							st.CommitWarpEdit()
						}
					},
				})

				ui.Divider()

				// 4-Point Perspective Homography Corners
				ui.Text("Output Corners").Style(s.FontSize(theme.TextXS), s.FontWeight(theme.WeightSemi), s.TextColor(theme.ColorAccent))
				cornerNames := [4]string{"Top-Left", "Top-Right", "Bottom-Right", "Bottom-Left"}
				cornerDefs := [4][2]float64{{0, 0}, {1, 0}, {1, 1}, {0, 1}}
				for ci := 0; ci < 4; ci++ {
					idx := ci
					components.ScrubbableInput(components.ScrubbableProps{
						Label: cornerNames[idx] + " X", Default: cornerDefs[idx][0], Min: -0.25, Max: 1.25, Step: 0.005,
						Read: func() float64 {
							_ = st.WarpRevSig.Get()
							if cur := st.WarpSliceByID(id); cur != nil {
								return cur.DstCorners[idx][0]
							}
							return cornerDefs[idx][0]
						},
						OnChange: func(v float64) {
							if cur := st.WarpSliceByID(id); cur != nil {
								cur.DstCorners[idx][0] = clampWarpCoord(v)
								st.CommitWarpEdit()
							}
						},
					})
					components.ScrubbableInput(components.ScrubbableProps{
						Label: cornerNames[idx] + " Y", Default: cornerDefs[idx][1], Min: -0.25, Max: 1.25, Step: 0.005,
						Read: func() float64 {
							_ = st.WarpRevSig.Get()
							if cur := st.WarpSliceByID(id); cur != nil {
								return cur.DstCorners[idx][1]
							}
							return cornerDefs[idx][1]
						},
						OnChange: func(v float64) {
							if cur := st.WarpSliceByID(id); cur != nil {
								cur.DstCorners[idx][1] = clampWarpCoord(v)
								st.CommitWarpEdit()
							}
						},
					})
				}

				ui.Divider()

				// Input Source Crop (Arena Input Selection)
				ui.Text("Input Source Crop").Style(s.FontSize(theme.TextXS), s.FontWeight(theme.WeightSemi), s.TextColor(theme.ColorAccent))
				ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(4)).Children(func() {
					for _, pr := range [][2]string{{"full", "Full"}, {"left", "Left"}, {"right", "Right"}, {"top", "Top"}, {"bottom", "Bot"}} {
						pKey, pLbl := pr[0], pr[1]
						components.FluentCommandButton(nil, pLbl, components.ButtonSubtle, func() {
							st.ApplyWarpCropPreset(id, pKey)
						})
					}
				})
				cropLabels := [4]string{"Crop Left", "Crop Top", "Crop Right", "Crop Bottom"}
				cropDefs := [4]float64{0, 0, 1, 1}
				for ri := 0; ri < 4; ri++ {
					idx := ri
					components.ScrubbableInput(components.ScrubbableProps{
						Label: cropLabels[idx], Default: cropDefs[idx], Min: 0, Max: 1, Step: 0.01,
						Read: func() float64 {
							_ = st.WarpRevSig.Get()
							if cur := st.WarpSliceByID(id); cur != nil {
								return cur.SrcRect[idx]
							}
							return cropDefs[idx]
						},
						OnChange: func(v float64) {
							if cur := st.WarpSliceByID(id); cur != nil {
								cur.SrcRect[idx] = math.Max(0, math.Min(1, v))
								st.CommitWarpEdit()
							}
						},
					})
				}

				ui.Divider()

				// Soft-Edge Blending (Multi-Projector Overlap)
				ui.Text("Edge Blending").Style(s.FontSize(theme.TextXS), s.FontWeight(theme.WeightSemi), s.TextColor(theme.ColorAccent))
				blendField := func(label string, get func(*live.WarpSlice) float64, set func(*live.WarpSlice, float64), def, minV, maxV, step float64) {
					components.ScrubbableInput(components.ScrubbableProps{
						Label: label, Default: def, Min: minV, Max: maxV, Step: step,
						Read: func() float64 {
							_ = st.WarpRevSig.Get()
							if cur := st.WarpSliceByID(id); cur != nil {
								return get(cur)
							}
							return def
						},
						OnChange: func(v float64) {
							if cur := st.WarpSliceByID(id); cur != nil {
								set(cur, v)
								st.CommitWarpEdit()
							}
						},
					})
				}
				blendField("Left Feather", func(w *live.WarpSlice) float64 { return w.BlendLeft }, func(w *live.WarpSlice, v float64) { w.BlendLeft = v }, 0, 0, 0.45, 0.01)
				blendField("Right Feather", func(w *live.WarpSlice) float64 { return w.BlendRight }, func(w *live.WarpSlice, v float64) { w.BlendRight = v }, 0, 0, 0.45, 0.01)
				blendField("Top Feather", func(w *live.WarpSlice) float64 { return w.BlendTop }, func(w *live.WarpSlice, v float64) { w.BlendTop = v }, 0, 0, 0.45, 0.01)
				blendField("Bottom Feather", func(w *live.WarpSlice) float64 { return w.BlendBot }, func(w *live.WarpSlice, v float64) { w.BlendBot = v }, 0, 0, 0.45, 0.01)
				blendField("Blend Gamma", func(w *live.WarpSlice) float64 {
					if w.BlendGamma <= 0 {
						return 2.2
					}
					return w.BlendGamma
				}, func(w *live.WarpSlice, v float64) { w.BlendGamma = v }, 2.2, 1.0, 3.5, 0.05)
			})
		})
	})
}

// renderFullscreenProjectionView renders the borderless fullscreen projector output window.
// When Edit on Screen is enabled, operators can directly drag the 4 corner-pin handles on the
// physical projector wall! Hotkeys: G=Grid, T=TestCard, E=EditHandles, B=Blackout, Esc=Close.
func renderFullscreenProjectionView(st *StudioState, onClose func()) {
	st.initProjectionMapping()
	st.ForceRefreshProjectionOutput()

	ui.Shortcut(0, ui.KeyEscape, onClose)
	ui.Shortcut(0, ui.KeyG, func() {
		st.WarpGridSig.Set(!st.WarpGridSig.Peek())
		st.ForceRefreshProjectionOutput()
	})
	ui.Shortcut(0, ui.KeyT, func() {
		st.WarpTestPatternSig.Set(!st.WarpTestPatternSig.Peek())
		st.ForceRefreshProjectionOutput()
	})
	ui.Shortcut(0, ui.KeyE, func() {
		st.WarpEditOnOutSig.Set(!st.WarpEditOnOutSig.Peek())
		st.ForceRefreshProjectionOutput()
	})
	ui.Shortcut(0, ui.KeyB, func() {
		st.WarpBlackoutSig.Set(!st.WarpBlackoutSig.Peek())
		st.ForceRefreshProjectionOutput()
	})

	var winW, winH float32 = 1920, 1080
	dragRev := ui.NewSignal(0)
	dragMode := 0 // 0=none, 1=corner, 2=whole
	dragSliceID := ""
	dragIdx := -1
	var startX, startY float64
	var origCorners [4][2]float64

	canvas := ui.Box().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Background(s.Hex("#000000")),
		s.Overflow(s.Clip),
	)

	canvas.OnPointer(func(ev ui.PointerEvent) {
		if !st.WarpEditOnOutSig.Peek() || winW <= 1 || winH <= 1 {
			return
		}
		nx := float64(ev.X) / float64(winW)
		ny := float64(ev.Y) / float64(winH)

		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button != 0 {
				return
			}
			for i := len(st.WarpSlices) - 1; i >= 0; i-- {
				sl := &st.WarpSlices[i]
				if !sl.Enabled {
					continue
				}
				for ci, c := range sl.DstCorners {
					px := float32(c[0]) * winW
					py := float32(c[1]) * winH
					if math.Hypot(float64(ev.X-px), float64(ev.Y-py)) <= 22 {
						st.WarpSelectedSliceSig.Set(sl.ID)
						dragMode = 1
						dragSliceID = sl.ID
						dragIdx = ci
						startX, startY = nx, ny
						origCorners = sl.DstCorners
						return
					}
				}
			}
			for i := len(st.WarpSlices) - 1; i >= 0; i-- {
				sl := &st.WarpSlices[i]
				if sl.Enabled && live.PointInQuad(nx, ny, sl.DstCorners) {
					st.WarpSelectedSliceSig.Set(sl.ID)
					dragMode = 2
					dragSliceID = sl.ID
					startX, startY = nx, ny
					origCorners = sl.DstCorners
					return
				}
			}
		case ui.PointerMove:
			if dragMode == 0 {
				return
			}
			fine := 1.0
			if ev.Mods&ui.Shift != 0 {
				fine = 0.25
			}
			if dragMode == 1 {
				st.MoveWarpCorner(dragSliceID, dragIdx, origCorners[dragIdx][0]+(nx-startX)*fine, origCorners[dragIdx][1]+(ny-startY)*fine)
			} else if dragMode == 2 {
				st.TranslateWarpSlice(dragSliceID, origCorners, (nx-startX)*fine, (ny-startY)*fine)
			}
			dragRev.Update(func(v int) int { return v + 1 })
			canvas.Repaint()
		case ui.PointerRelease, ui.PointerCancel:
			if dragMode != 0 {
				dragMode = 0
				st.CommitWarpEdit()
			}
		}
	})

	canvas.Draw(func(p *ui.Painter, r ui.Rect) {
		winW, winH = r.W, r.H
		p.Fill(r, s.Hex("#000000"), 0)
		if st.projectionBitmap != nil {
			p.Image(st.projectionBitmap, r, ui.FillBox)
		}
		if st.WarpEditOnOutSig.Peek() && !st.WarpBlackoutSig.Peek() && !st.WarpBypassSig.Peek() {
			drawOutputWarpOverlay(p, st, r.X, r.Y, r.W, r.H, true)
		}
	})

	ui.Effect(func() {
		_ = st.ProjOutputRevSig.Get()
		_ = st.WarpRevSig.Get()
		_ = st.WarpSelectedSliceSig.Get()
		_ = st.WarpEditOnOutSig.Get()
		_ = dragRev.Get()
		canvas.Repaint()
	})
}
