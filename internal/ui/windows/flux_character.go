package windows

import (
	"fmt"
	"math"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"avvvi/internal/engine"
	"avvvi/internal/ui/components"
	"avvvi/internal/ui/theme"
)

// --- 1. FLUX PANEL: Motion Curves + 3x3 Anchor Grid + Align & Nudge ---

func renderFluxWindow(st *StudioState, win func() *mygo.Window) {
	bindAEPRShortcuts(st, WinFlux)
	vibrant := theme.ApplyFluentBackdrop()

	ui.Column().Style(theme.StyleWindowContainer(vibrant)).Children(func() {
		components.FluentWindowTitleBar(
			win, theme.IconSparkle, "Curves & Align",
			func() string { return "" },
			false, st.FluxTopSig, nil,
			func() { st.Manager.SetVisible(WinFlux, false) },
		)
		ui.Divider()
		renderFluxBody(st)
	})
}

func renderFluxBody(st *StudioState) {
	nudgeSig := ui.NewSignal(10)
	dragHandle := 0 // 0=none, 1=out(X1,Y1), 2=in(X2,Y2)

	presets := []struct {
		name           string
		x1, y1, x2, y2 float64
	}{
		{"Ease Out", 0.16, 1.00, 0.30, 1.00},
		{"Ease In", 0.70, 0.00, 0.84, 0.00},
		{"Ease I/O", 0.42, 0.00, 0.58, 1.00},
		{"Snap", 0.85, 0.00, 0.15, 1.00},
		{"Overshoot", 0.34, 1.38, 0.64, 1.00},
		{"Linear", 0.33, 0.33, 0.67, 0.67},
	}

	ui.ScrollView().Style(theme.StyleFill, s.Grow(1)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(theme.Space3), s.Gap(theme.Space3)).Children(func() {
			// Top Row: Saved Curve Presets (Left) + 3x3 Anchor Point Quick-Snap Grid (Right)
			ui.Row().Style(s.Width(s.Fill), s.Gap(theme.Space2), s.Align(s.Stretch)).Children(func() {
				// Curve Preset Chips
				ui.Column().Style(
					s.Grow(1), s.Padding(theme.Space2),
					s.Background(theme.ColorPanelElevated), s.BorderWidth(theme.BorderHairline),
					s.BorderColor(theme.ColorBorder), s.Radius(theme.RadiusSM), s.Gap(theme.Space1),
				).Children(func() {
					ui.Text("Curve Presets").Style(s.FontSize(10), s.FontWeight(theme.WeightSemi), s.TextColor(theme.ColorTextMuted))
					for row := 0; row < 3; row++ {
						r := row
						ui.Row().Style(s.Width(s.Fill), s.Gap(theme.Space1)).Children(func() {
							for col := 0; col < 2; col++ {
								p := presets[r*2+col]
								ui.ButtonBase().Style(
									s.Grow(1), s.Height(22), s.Radius(theme.RadiusXS),
									s.Background(theme.ColorControl), s.Align(s.Center), s.Justify(s.Center),
									s.Cursor(s.CursorPointer), s.Hover(s.Background(theme.ColorControlHover)),
								).OnClick(func() {
									st.ApplyFluxBezier(p.x1, p.y1, p.x2, p.y2)
								}).Children(func() {
									ui.Text(p.name).Style(s.FontSize(10), s.TextColor(theme.ColorTextPrimary), s.NoWrap(true))
								})
							}
						})
					}
				})

				// 3x3 Anchor Point Snap Grid (exactly like Flux reference!)
				ui.Column().Style(
					s.Width(96), s.Shrink(0), s.Padding(theme.Space2),
					s.Background(theme.ColorPanelElevated), s.BorderWidth(theme.BorderHairline),
					s.BorderColor(theme.ColorBorder), s.Radius(theme.RadiusSM),
					s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(theme.Space1),
				).Children(func() {
					ui.Text("Anchor").Style(s.FontSize(10), s.FontWeight(theme.WeightSemi), s.TextColor(theme.ColorTextMuted))
					coords := []float64{-0.5, 0.0, 0.5}
					for _, ay := range coords {
						yVal := ay
						ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.PaddingX(4)).Children(func() {
							for _, ax := range coords {
								xVal := ax
								ui.ButtonBase().Style(
									s.Size(20, 20), s.Radius(theme.RadiusPill),
									s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
									s.Hover(s.Background(theme.ColorControlHover)),
								).Tooltip(fmt.Sprintf("Snap Anchor %.1f, %.1f", xVal, yVal)).OnClick(func() {
									st.SnapSelectedAnchor(xVal, yVal)
								}).Children(func() {
									ui.Box().Style(
										s.Size(7, 7), s.Radius(theme.RadiusPill),
										s.Background(func() s.Color {
											_ = st.ParamRevSig.Get()
											_ = st.SelectedClipSig.Get()
											st.Project.RLock()
											cl := st.Project.ClipByID(st.SelectedClipSig.Peek())
											match := cl != nil && math.Abs(cl.AnchorX-xVal) < 0.05 && math.Abs(cl.AnchorY-yVal) < 0.05
											st.Project.RUnlock()
											if match {
												return theme.ColorAccent
											}
											return theme.ColorTextMuted
										}),
									)
								})
							}
						})
					}
				})
			})

			// Curve Utility Bar: Apply | Curves View | Flip | Copy | Paste
			ui.Row().Style(s.Width(s.Fill), s.Gap(theme.Space1)).Children(func() {
				uBtn := func(lbl string, fn func()) {
					ui.ButtonBase().Style(
						s.Grow(1), s.Height(24), s.Radius(theme.RadiusXS),
						s.Background(theme.ColorControl), s.Align(s.Center), s.Justify(s.Center),
						s.Cursor(s.CursorPointer), s.Hover(s.Background(theme.ColorControlHover)),
					).OnClick(fn).Children(func() {
						ui.Text(lbl).Style(s.FontSize(10.5), s.TextColor(theme.ColorTextPrimary), s.NoWrap(true))
					})
				}
				uBtn("Apply", func() {
					b := st.FluxBezierSig.Peek()
					st.ApplyFluxBezier(b.X1, b.Y1, b.X2, b.Y2)
				})
				uBtn("Flip", func() {
					b := st.FluxBezierSig.Peek()
					st.ApplyFluxBezier(1-b.X2, 1-b.Y2, 1-b.X1, 1-b.Y1)
				})
				uBtn("Copy", func() {
					st.FluxCopiedBezier = st.FluxBezierSig.Peek()
					st.StatusSig.Set("Copied Bezier curve")
				})
				uBtn("Paste", func() {
					b := st.FluxCopiedBezier
					st.ApplyFluxBezier(b.X1, b.Y1, b.X2, b.Y2)
				})
			})

			// Interactive 4x4 Cubic Bezier Pad
			pad := ui.Box().Style(
				s.Width(s.Fill), s.Height(156),
				s.Background(theme.ColorPanelElevated),
				s.BorderWidth(theme.BorderHairline), s.BorderColor(theme.ColorBorder),
				s.Radius(theme.RadiusSM), s.Cursor(s.CursorPointer),
			)
			var lastPad ui.Rect
			toScreen := func(bx, by float64, r ui.Rect) (float32, float32) {
				m := float32(18)
				return r.X + m + float32(bx)*(r.W-2*m), r.Y + r.H - m - float32(by)*(r.H-2*m)
			}
			fromScreen := func(x, y float32, r ui.Rect) (float64, float64) {
				m := float32(18)
				bx := math.Max(0.02, math.Min(0.98, float64((x-m)/(r.W-2*m))))
				by := math.Max(-0.4, math.Min(1.4, float64((r.H-m-y)/(r.H-2*m))))
				return bx, by
			}

			pad.OnPointer(func(ev ui.PointerEvent) {
				r := ui.Rect{X: 0, Y: 0, W: lastPad.W, H: lastPad.H}
				if r.W <= 20 {
					r.W, r.H = 260, 156
				}
				b := st.FluxBezierSig.Peek()
				switch ev.Kind {
				case ui.PointerPress:
					if ev.Button != 0 {
						return
					}
					h1x, h1y := toScreen(b.X1, b.Y1, r)
					h2x, h2y := toScreen(b.X2, b.Y2, r)
					if math.Hypot(float64(ev.X-h1x), float64(ev.Y-h1y)) <= math.Hypot(float64(ev.X-h2x), float64(ev.Y-h2y)) {
						dragHandle = 1
					} else {
						dragHandle = 2
					}
				case ui.PointerMove:
					if dragHandle == 0 {
						return
					}
					nx, ny := fromScreen(ev.X, ev.Y, r)
					if dragHandle == 1 {
						b.X1, b.Y1 = nx, ny
					} else {
						b.X2, b.Y2 = nx, ny
					}
					st.FluxBezierSig.Set(b)
				case ui.PointerRelease, ui.PointerCancel:
					if dragHandle != 0 {
						dragHandle = 0
						st.ApplyFluxBezier(b.X1, b.Y1, b.X2, b.Y2)
					}
				}
			})

			pad.Draw(func(p *ui.Painter, r ui.Rect) {
				lastPad = r
				m := float32(18)
				gw := r.W - 2*m
				gh := r.H - 2*m
				// 4x4 Grid
				for i := 0; i <= 4; i++ {
					f := float32(i) / 4.0
					p.Line(r.X+m+gw*f, r.Y+m, r.X+m+gw*f, r.Y+r.H-m, 1, theme.ColorBorderSubtle)
					p.Line(r.X+m, r.Y+m+gh*f, r.X+r.W-m, r.Y+m+gh*f, 1, theme.ColorBorderSubtle)
				}
				b := st.FluxBezierSig.Peek()
				x0, y0 := toScreen(0, 0, r)
				x1, y1 := toScreen(1, 1, r)
				h1x, h1y := toScreen(b.X1, b.Y1, r)
				h2x, h2y := toScreen(b.X2, b.Y2, r)

				// Tangent levers
				var t1, t2 ui.Path
				t1.MoveTo(x0, y0)
				t1.LineTo(h1x, h1y)
				p.StrokePath(&t1, 1.5, theme.ColorAccent.Alpha(0.75))
				t2.MoveTo(x1, y1)
				t2.LineTo(h2x, h2y)
				p.StrokePath(&t2, 1.5, theme.ColorAccent.Alpha(0.75))

				// Smooth cubic bezier curve
				var curve ui.Path
				for step := 0; step <= 32; step++ {
					tt := float32(step) / 32.0
					cx, cy := evalCubic2D(x0, y0, h1x, h1y, h2x, h2y, x1, y1, tt)
					if step == 0 {
						curve.MoveTo(cx, cy)
					} else {
						curve.LineTo(cx, cy)
					}
				}
				p.StrokePath(&curve, 2.5, theme.ColorAccent)

				// Endpoints & Draggable Handles
				for _, pt := range [][2]float32{{x0, y0}, {x1, y1}} {
					p.Fill(ui.Rect{X: pt[0] - 4, Y: pt[1] - 4, W: 8, H: 8}, theme.ColorTextPrimary, theme.RadiusPill)
				}
				for _, pt := range [][2]float32{{h1x, h1y}, {h2x, h2y}} {
					hr := ui.Rect{X: pt[0] - 5, Y: pt[1] - 5, W: 10, H: 10}
					p.Fill(hr, theme.ColorAccent, theme.RadiusPill)
					p.Border(hr, s.RGB(18, 20, 24), 1.5, theme.RadiusPill)
				}
			})

			ui.Effect(func() {
				_ = st.FluxBezierSig.Get()
				pad.Repaint()
			})

			// Bottom Align Strip + Frame Nudge (< 10 >)
			ui.Column().Style(s.Width(s.Fill), s.Gap(theme.Space1+2)).Children(func() {
				ui.Text("Align & Nudge").Style(s.FontSize(10), s.FontWeight(theme.WeightSemi), s.TextColor(theme.ColorTextMuted))
				ui.Row().Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
					alignBtn := func(lbl, mode, tip string) {
						ui.ButtonBase().Style(
							s.Grow(1), s.Height(24), s.Radius(theme.RadiusXS),
							s.Background(theme.ColorControl), s.Align(s.Center), s.Justify(s.Center),
							s.Cursor(s.CursorPointer), s.Hover(s.Background(theme.ColorControlHover)),
						).Tooltip(tip).OnClick(func() { st.AlignSelectedLayers(mode) }).Children(func() {
							ui.Text(lbl).Style(theme.StyleMonoTabular, s.FontSize(10), s.TextColor(theme.ColorTextPrimary))
						})
					}
					alignBtn("⇤", "left", "Align Left")
					alignBtn("↔", "center_h", "Center Horizontally")
					alignBtn("⇥", "right", "Align Right")
					alignBtn("┼", "center", "Center in Comp")
					alignBtn("⤒", "top", "Align Top")
					alignBtn("↕", "center_v", "Center Vertically")
					alignBtn("⤓", "bottom", "Align Bottom")
				})

				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(theme.Space1)).Children(func() {
					ui.Text("Nudge Frames").Style(s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextMuted))
					ui.Row().Style(s.Align(s.Center), s.Gap(theme.Space1)).Children(func() {
						components.FluentCommandButton(nil, "‹", components.ButtonNeutral, func() { st.NudgeSelectedClips(-nudgeSig.Peek()) })
						ui.ButtonBase().Style(
							s.Width(38), s.Height(24), s.Radius(theme.RadiusXS),
							s.Background(theme.ColorControl), s.Align(s.Center), s.Justify(s.Center),
							s.Cursor(s.CursorPointer),
						).Tooltip("Click to cycle nudge step 1 / 5 / 10 / 30").OnClick(func() {
							switch nudgeSig.Peek() {
							case 1:
								nudgeSig.Set(5)
							case 5:
								nudgeSig.Set(10)
							case 10:
								nudgeSig.Set(30)
							default:
								nudgeSig.Set(1)
							}
						}).Children(func() {
							ui.Text(func() string { return fmt.Sprintf("%df", nudgeSig.Get()) }).Style(theme.StyleMonoTabular, s.FontSize(theme.TextXS), s.TextColor(theme.ColorAccent))
						})
						components.FluentCommandButton(nil, "›", components.ButtonNeutral, func() { st.NudgeSelectedClips(nudgeSig.Peek()) })
					})
				})
			})
		})
	})
}

// --- 2. CHARACTER PANEL (Dedicated Typography Panel) ---

func renderCharacterWindow(st *StudioState, win func() *mygo.Window) {
	bindAEPRShortcuts(st, WinCharacter)
	vibrant := theme.ApplyFluentBackdrop()

	ui.Column().Style(theme.StyleWindowContainer(vibrant)).Children(func() {
		components.FluentWindowTitleBar(
			win, theme.IconText, "Typography",
			func() string { return "" },
			false, st.CharacterTopSig, nil,
			func() { st.Manager.SetVisible(WinCharacter, false) },
		)
		ui.Divider()
		renderCharacterBody(st)
	})
}

func renderCharacterBody(st *StudioState) {
	ui.ScrollView().Style(theme.StyleFill, s.Grow(1), s.MinWidth(0), s.Overflow(s.Scroll)).Children(func() {
		ui.Dynamic(func() {
			cid := st.SelectedClipSig.Get()
			_ = st.GraphRevSig.Get()

			st.Project.RLock()
			cl := st.Project.ClipByID(cid)
			if cl == nil || cl.Kind != engine.ClipKindText {
				// Find first text clip if selected clip isn't text
				cl = nil
				for _, c := range st.Project.Scene.Clips {
					if c.Kind == engine.ClipKindText {
						cl = c
						break
					}
				}
			}
			st.Project.RUnlock()

			ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Overflow(s.Clip), s.Padding(theme.Space3), s.Gap(theme.Space2+2)).Children(func() {
				if cl == nil {
					ui.Text("No Text Layer in composition").Style(s.FontSize(theme.TextSM), s.TextColor(theme.ColorTextMuted))
					components.FluentCommandButton(theme.IconPlus, "Create Text Layer", components.ButtonAccent, func() {
						st.CreateLayerPreset("text")
					})
					return
				}
				renderTextInspectorSection(st, cl)
			})
		})
	})
}

// --- 3. PREVIEW CONTROLS PANEL (Transport + Playback / Cache / Shutter / Motion Blur) ---

func renderPreviewCtrlWindow(st *StudioState, win func() *mygo.Window) {
	bindAEPRShortcuts(st, WinPreviewCtrl)
	vibrant := theme.ApplyFluentBackdrop()

	ui.Column().Style(theme.StyleWindowContainer(vibrant)).Children(func() {
		components.FluentWindowTitleBar(
			win, theme.IconPlay, "Playback",
			func() string { return "" },
			false, st.PreviewCtrlTopSig, nil,
			func() { st.Manager.SetVisible(WinPreviewCtrl, false) },
		)
		ui.Divider()
		renderPreviewCtrlBody(st)
	})
}

func renderPreviewCtrlBody(st *StudioState) {
	rangeSig := ui.NewSignal("Work Area")
	ui.Watch(rangeSig.Get, func(lbl, prev string) {
		if prev == "" || lbl == prev {
			return
		}
		if lbl == "Entire Comp" {
			st.PreviewRangeSig.Set("entire_comp")
		} else {
			st.PreviewRangeSig.Set("work_area")
		}
	})

	skipSig := ui.NewSignal("0")
	ui.Watch(skipSig.Get, func(lbl, prev string) {
		if prev == "" || lbl == prev {
			return
		}
		switch lbl {
		case "1":
			st.PreviewSkipSig.Set(1)
		case "2":
			st.PreviewSkipSig.Set(2)
		case "4":
			st.PreviewSkipSig.Set(4)
		default:
			st.PreviewSkipSig.Set(0)
		}
	})

	resSig := ui.NewSignal(st.ProxyScaleSig.Peek().Label())
	ui.Watch(resSig.Get, func(lbl, prev string) {
		if prev == "" || lbl == prev {
			return
		}
		switch lbl {
		case "Half":
			st.SetProxyScale(engine.ProxyHalf)
		case "Quarter":
			st.SetProxyScale(engine.ProxyQuarter)
		default:
			st.SetProxyScale(engine.ProxyFull)
		}
	})

	mbSig := ui.NewSignal(st.MotionBlurSig.Peek())
	mbFirst := true
	ui.Watch(mbSig.Get, func(on, prev bool) {
		if mbFirst {
			mbFirst = false
			return
		}
		if on == prev {
			return
		}
		st.SetCameraOptics(on, st.Project.ShutterAngle, st.Project.ShutterSamples, st.Project.SlowShutterFPS)
	})

	ui.ScrollView().Style(theme.StyleFill, s.Grow(1)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(theme.Space3), s.Gap(theme.Space2+2)).Children(func() {
			// Transport Controls Row (|< <| Play/Pause |> >|)
			ui.Row().Style(
				s.Width(s.Fill), s.Height(34),
				s.Background(theme.ColorPanelElevated), s.Radius(theme.RadiusSM),
				s.Align(s.Center), s.Justify(s.SpaceEvenly),
			).Children(func() {
				components.FluentIconButton(theme.IconStepBack, "First Frame · Home", nil, func() { st.PlayingSig.Set(false); st.SeekFrame(st.WorkStartSig.Peek()) })
				components.FluentIconButton(theme.IconChevronLeft, "Previous Frame", nil, func() { st.StepFrame(-1) })
				components.FluentIconButton(func() *ui.SVG {
					if st.PlayingSig.Get() {
						return theme.IconPause
					}
					return theme.IconPlay
				}, "Play / Pause · Space", st.PlayingSig.Get, st.TogglePlay)
				components.FluentIconButton(theme.IconChevronRight, "Next Frame", nil, func() { st.StepFrame(1) })
				components.FluentIconButton(theme.IconStepForward, "Last Frame · End", nil, func() { st.PlayingSig.Set(false); st.SeekFrame(max(0, st.WorkEndSig.Peek()-1)) })
			})

			ui.Row().Style(s.Width(s.Fill), s.Height(26), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Text("Cache Before Playback").Style(s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextSecondary))
				ui.Switch(st.PreviewCacheFirst, "").Label("Cache")
			})

			inspectorSelectRow("Range", rangeSig, []string{"Work Area", "Entire Comp"})
			inspectorSelectRow("Skip Frames", skipSig, []string{"0", "1", "2", "4"})
			inspectorSelectRow("Resolution", resSig, []string{"Full", "Half", "Quarter"})

			ui.Divider()

			inspectorSectionTitle("Optics & Motion Blur")
			ui.Row().Style(s.Width(s.Fill), s.Height(26), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Text("Motion Blur").Style(s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextSecondary))
				ui.Switch(mbSig, "").Label("MB")
			})
			components.ScrubbableInput(components.ScrubbableProps{
				Label: "Shutter Angle", Unit: "°", Default: 180, Min: 0, Max: 360, Step: 5,
				Read: func() float64 { _ = st.ParamRevSig.Get(); return st.Project.ShutterAngle },
				OnChange: func(v float64) {
					st.SetCameraOptics(st.Project.MotionBlurEnabled, v, st.Project.ShutterSamples, st.Project.SlowShutterFPS)
				},
			})
			components.ScrubbableInput(components.ScrubbableProps{
				Label: "Slow Shutter", Unit: "fps", Default: 0, Min: 0, Max: 60, Step: 1,
				Read: func() float64 { _ = st.ParamRevSig.Get(); return st.Project.SlowShutterFPS },
				OnChange: func(v float64) {
					st.SetCameraOptics(st.Project.MotionBlurEnabled, st.Project.ShutterAngle, st.Project.ShutterSamples, v)
				},
			})

			ui.Divider()

			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Text(func() string {
					_ = st.CacheRevSig.Get()
					n, used, lim := st.Cache.Stats()
					if lim <= 0 {
						if used >= 1024 {
							return fmt.Sprintf("RAM %df · %.2fGB / ∞", n, used/1024.0)
						}
						return fmt.Sprintf("RAM %df · %.0fMB / ∞", n, used)
					}
					return fmt.Sprintf("RAM %df · %.0f / %.0fMB", n, used, lim)
				}).Style(theme.StyleMonoTabular, s.FontSize(theme.TextXS), s.TextColor(s.Hex("#34D399")))
				components.FluentCommandButton(nil, "Purge", components.ButtonSubtle, st.PurgeRAMCache)
			})
		})
	})
}
