package windows

import (
	"fmt"
	"math"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"avvvi/internal/engine"
	"avvvi/internal/ipc"
	"avvvi/internal/ui/components"
	"avvvi/internal/ui/theme"
)

const (
	blenderHdrH       float32 = 24
	blenderSocketRowH float32 = 20
	blenderSocketR    float32 = 5
)

type wireDragState struct {
	active     bool
	fromNodeID string
	fromPortID string
	fromType   string
	startX     float32
	startY     float32
	curX       float32
	curY       float32
}

func blenderHeaderColor(kind engine.NodeKind, crashed bool, bypassed bool) s.Color {
	if crashed {
		return theme.ColorDangerSolid
	}
	if bypassed {
		return s.Hex("#3A3A3E")
	}
	switch kind {
	case engine.NodeLFO, engine.NodeBeatClock, engine.NodeNoise1D, engine.NodeMathOp, engine.NodeRangeMap, engine.NodeConstant, engine.NodeSmooth:
		return s.Hex("#285A6B") // Signal Operator (Cyan-Steel)
	case engine.NodeVectorRepeat, engine.NodeVectorTransform:
		return s.Hex("#4C3575") // Vector Geometry Modifier (Deep Violet)
	case engine.NodeColorGrade, engine.NodeBlur, engine.NodeGlow, engine.NodeMirror, engine.NodeDisplace, engine.NodePixelate:
		return s.Hex("#255C4E") // Image Post-FX Operator (Teal-Emerald)
	case engine.NodeSolidColor, engine.NodeShapeGen, engine.NodeMediaInput, engine.NodeTextLayer:
		return theme.ColorNodeHdrGenerator
	case engine.NodeTransform2D, engine.NodeGroupControl, engine.NodeCamera25D:
		return theme.ColorNodeHdrTransform
	case engine.NodeBlendMode:
		return theme.ColorNodeHdrComposite
	case engine.NodeBasicShader, engine.NodeAviUtlFilter, engine.NodeLuaScript:
		return theme.ColorNodeHdrShader
	case engine.NodePluginWorker:
		return theme.ColorNodeHdrPlugin
	case engine.NodeMasterOutput:
		return theme.ColorNodeHdrOutput
	default:
		return theme.ColorNodeHdrGenerator
	}
}

func blenderSocketColor(portType string) s.Color {
	switch portType {
	case "float":
		return theme.ColorSocketFloat
	case "vec2", "vector":
		return theme.ColorSocketVector // Violet for Vector Geometry (Shape / Text)
	case "camera":
		return s.Hex("#38BDF8") // Sky Cyan for 2.5D Camera
	case "transform":
		return s.Hex("#FB923C") // Warm Amber for Group Transform
	default:
		return theme.ColorSocketRGBA // Yellow for Raster Image (RGBA)
	}
}

func nodeInputSocketPos(nd *engine.Node, portIdx int) (float32, float32) {
	x := float32(nd.X)
	y := float32(nd.Y) + blenderHdrH + 13 + float32(portIdx)*blenderSocketRowH
	return x, y
}

func nodeOutputSocketPos(nd *engine.Node, portIdx int) (float32, float32) {
	x := float32(nd.X + nd.Width)
	y := float32(nd.Y) + blenderHdrH + 13 + float32(portIdx)*blenderSocketRowH
	return x, y
}

// renderPatchWindow implements a REAL live vvvv / TiXL / Blender hybrid Operator Node Editor:
// - Live evaluated signal generators (LFO, BeatClock, Noise1D, MathOp) with moving oscilloscope sparklines
// - Inline scrubbable parameters right inside operator nodes (Freq, Amp, BPM, Scale)
// - Categorized "+ Add Operator" menu (vvvv Signals, Visual Layers, AviUtl Control/Filters/Scripts, Plugins)
// - Interactive drag-to-connect Bezier noodles + right-click unlink + Bypass/Delete!
func renderPatchWindow(st *StudioState, win func() *mygo.Window) {
	bindAEPRShortcuts(st, WinPatch)
	ui.Shortcut(0, ui.KeyDelete, func() { st.DeleteNode(st.SelectedNodeSig.Peek()) })
	ui.Shortcut(0, ui.KeyD, func() { st.ToggleNodeBypass(st.SelectedNodeSig.Peek()) })

	vibrant := theme.ApplyFluentBackdrop()

	ui.Column().Style(theme.StyleWindowContainer(vibrant)).Children(func() {
		components.FluentWindowTitleBar(
			win, theme.IconNodes, st.TPeek("win.patch"),
			func() string { return "— " + st.T("patch.subtitle") },
			false,
			st.PatchTopSig,
			func() { st.TogglePaletteFor(WinPatch) },
			func() { st.Manager.SetVisible(WinPatch, false) },
		)

		renderPatchBody(st)

		components.CommandPaletteOverlay(
			func() bool { return st.PaletteWinSig.Get() == WinPatch },
			st.ClosePalette,
			st.PaletteQuerySig,
			func() string { return st.T("pal.placeholder") },
			func() string { return st.T("pal.empty") },
			st.BuildCommands,
		)
	})
}

// renderPatchBody renders the unified TouchDesigner-style TOP/CHOP Network (default)
// with a clean toggle to inspect legacy Scene FX nodes (shared by Multi-Window & Docked mode).
func renderPatchBody(st *StudioState) {
	ui.Column().Style(theme.StyleFill, s.Grow(1), s.Overflow(s.Clip)).Children(func() {
		// Compact Graph View Switcher: TOP / CHOP Network vs Legacy Scene FX
		ui.Row().Style(
			s.Width(s.Fill),
			s.Height(28),
			s.PaddingX(theme.Space2+2),
			s.Background(theme.ColorCanvas),
			s.BorderWidth(0, 0, theme.BorderHairline, 0),
			s.BorderColor(theme.ColorBorderSubtle),
			s.Align(s.Center),
			s.Justify(s.SpaceBetween),
		).Children(func() {
			tabBtn := func(key, label string) {
				ui.ButtonBase().Style(
					s.Height(20), s.PaddingX(theme.Space2), s.Radius(theme.RadiusXS),
					s.Background(func() s.Color {
						if st.LivePatchTabSig.Get() == key {
							return theme.ColorAccentMuted
						}
						return s.Transparent
					}),
					s.Align(s.Center), s.Cursor(s.CursorPointer), s.Hover(s.Background(theme.ColorSubtleHover)),
				).OnClick(func() {
					st.LivePatchTabSig.Set(key)
				}).Children(func() {
					ui.Text(label).Style(s.FontSize(10.5), s.FontWeight(theme.WeightSemi), s.TextColor(func() s.Color {
						if st.LivePatchTabSig.Get() == key {
							return theme.ColorAccent
						}
						return theme.ColorTextMuted
					}), s.NoWrap(true))
				})
			}
			ui.Row().Style(s.Align(s.Center), s.Gap(theme.Space1)).Children(func() {
				tabBtn("live", "Live Graph")
				tabBtn("legacy", "Layer FX")
			})
			ui.Text("Drag output dot to input dot · Right-click input dot to disconnect").Style(
				s.FontSize(10), s.TextColor(theme.ColorTextMuted), s.NoWrap(true),
			)
		})

		ui.Dynamic(func() {
			if st.LivePatchTabSig.Get() != "legacy" {
				renderLiveTOPCHOPCanvas(st)
				return
			}
			renderLegacyPatchBody(st)
		})
	})
}

func renderLegacyPatchBody(st *StudioState) {
	panX := ui.NewSignal(float32(0))
	panY := ui.NewSignal(float32(0))
	wireRev := ui.NewSignal(0)

	var wireDrag wireDragState
	var panning bool
	var panStartX, panStartY float32
	var origPanX, origPanY float32

	ui.Column().Style(theme.StyleFill, s.Grow(1), s.Overflow(s.Clip)).Children(func() {
		// Flat borderless CommandBar with Categorized Operator Creation Menu
		ui.Row().Style(
			s.Width(s.Fill),
			s.Height(36),
			s.PaddingX(theme.Space3),
			s.Background(s.Transparent),
			s.Align(s.Center),
			s.Justify(s.SpaceBetween),
		).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(theme.Space1)).Children(func() {
				// Categorized "+ Add Operator" dropdown (vvvv / TiXL / AviUtl / Plugins)
				ui.ButtonBase().Style(
					s.Height(theme.ControlHeight),
					s.PaddingX(theme.Space2+2),
					s.Background(theme.ColorAccent),
					s.Radius(theme.RadiusXS),
					s.Align(s.Center),
					s.Gap(theme.Space1+2),
					s.Cursor(s.CursorPointer),
					s.Hover(s.Background(theme.ColorAccentHover)),
				).PopoverMenuButton(buildAddNodeMenu(st)).Children(func() {
					ui.Icon(theme.IconPlus).Style(s.Size(14, 14), s.TextColor(theme.ColorTextOnAccent))
					ui.Text(func() string { return st.T("patch.add_node") }).Style(
						s.Font(theme.FontSans),
						s.FontSize(theme.TextSM),
						s.FontWeight(theme.WeightMedium),
						s.TextColor(theme.ColorTextOnAccent),
						s.NoWrap(true),
					)
				})

				ui.Box().Style(s.Width(1), s.Height(16), s.Background(theme.ColorBorder), s.MarginX(theme.Space1))

				components.FluentCommandButton(nil, func() string { return st.T("patch.bypass") }, components.ButtonSubtle, func() {
					st.ToggleNodeBypass(st.SelectedNodeSig.Peek())
				})
				components.FluentCommandButton(theme.IconWarning, func() string { return st.T("patch.test_crash") }, components.ButtonSubtle, func() {
					st.SimulatePluginCrash("node-aexlo")
				})
				components.FluentCommandButton(theme.IconRefresh, func() string { return st.T("patch.reload_worker") }, components.ButtonSubtle, func() {
					st.ReloadPluginWorker("node-aexlo")
				})
			})

			ui.Row().Style(s.Align(s.Center), s.Gap(theme.Space2)).Children(func() {
				socketLegend(theme.ColorSocketRGBA, "Image")
				socketLegend(theme.ColorSocketVector, "Vector")
				socketLegend(theme.ColorSocketFloat, "Signal")
				components.FluentCommandButton(nil, func() string { return st.T("patch.reset_view") }, components.ButtonSubtle, func() {
					panX.Set(0)
					panY.Set(0)
				})
			})
		})

		ui.Divider()

		// Full-bleed pannable Operator Canvas (right-click empty space opens Add Node menu!)
		canvas := ui.Box().Style(
			s.Width(s.Fill),
			s.Grow(1),
			s.Background(theme.ColorPanelElevated),
			s.Overflow(s.Clip),
		).PopoverMenu(buildAddNodeMenu(st))

		nodePosRev := ui.NewSignal(0)

		canvas.OnScroll(func(ev ui.ScrollEvent) bool {
			panX.Update(func(v float32) float32 { return v - ev.DX*0.75 })
			panY.Update(func(v float32) float32 { return v - ev.DY*0.75 })
			return true
		})

		canvas.OnPointer(func(ev ui.PointerEvent) {
			ox := panX.Peek()
			oy := panY.Peek()

			switch ev.Kind {
			case ui.PointerPress:
				st.Project.RLock()
				g := st.Project.Scene.Graph
				if g != nil {
					for _, nd := range g.Nodes {
						if ev.Button == 0 {
							for pi, outP := range nd.Outputs {
								sx, sy := nodeOutputSocketPos(nd, pi)
								sx += ox
								sy += oy
								if math.Hypot(float64(ev.X-sx), float64(ev.Y-sy)) <= 10 {
									wireDrag = wireDragState{
										active:     true,
										fromNodeID: nd.ID,
										fromPortID: outP.ID,
										fromType:   outP.Type,
										startX:     sx,
										startY:     sy,
										curX:       ev.X,
										curY:       ev.Y,
									}
									st.Project.RUnlock()
									wireRev.Update(func(v int) int { return v + 1 })
									return
								}
							}
						}
						if ev.Button == 1 || (ev.Button == 0 && ev.Mods&ui.Alt != 0) {
							for pi, inP := range nd.Inputs {
								sx, sy := nodeInputSocketPos(nd, pi)
								sx += ox
								sy += oy
								if math.Hypot(float64(ev.X-sx), float64(ev.Y-sy)) <= 10 {
									nid, pid := nd.ID, inP.ID
									st.Project.RUnlock()
									st.DisconnectNodeInput(nid, pid)
									return
								}
							}
						}
					}
				}
				st.Project.RUnlock()

				panning = true
				panStartX, panStartY = ev.Window.X, ev.Window.Y
				origPanX, origPanY = ox, oy

			case ui.PointerMove:
				if wireDrag.active {
					wireDrag.curX = ev.X
					wireDrag.curY = ev.Y
					wireRev.Update(func(v int) int { return v + 1 })
					return
				}
				if panning {
					panX.Set(origPanX + (ev.Window.X - panStartX))
					panY.Set(origPanY + (ev.Window.Y - panStartY))
				}

			case ui.PointerRelease, ui.PointerCancel:
				if wireDrag.active {
					var targetNode, targetPort string
					st.Project.RLock()
					if g := st.Project.Scene.Graph; g != nil {
						for _, nd := range g.Nodes {
							for pi, inP := range nd.Inputs {
								sx, sy := nodeInputSocketPos(nd, pi)
								sx += ox
								sy += oy
								if math.Hypot(float64(ev.X-sx), float64(ev.Y-sy)) <= 14 {
									targetNode = nd.ID
									targetPort = inP.ID
									break
								}
							}
						}
					}
					st.Project.RUnlock()

					fromN, fromP := wireDrag.fromNodeID, wireDrag.fromPortID
					wireDrag.active = false
					wireRev.Update(func(v int) int { return v + 1 })
					if targetNode != "" {
						_ = st.ConnectNodes(fromN, fromP, targetNode, targetPort)
					}
					return
				}
				panning = false
			}
		})

		// Dot-grid + Socket-colored Bezier Noodles + Live Drag Preview
		canvas.Draw(func(p *ui.Painter, r ui.Rect) {
			ox := panX.Peek()
			oy := panY.Peek()

			const grid = float32(20)
			startX := float32(math.Mod(float64(ox), float64(grid)))
			if startX < 0 {
				startX += grid
			}
			startY := float32(math.Mod(float64(oy), float64(grid)))
			if startY < 0 {
				startY += grid
			}
			for gx := r.X + startX; gx < r.X+r.W; gx += grid {
				for gy := r.Y + startY; gy < r.Y+r.H; gy += grid {
					p.Fill(ui.Rect{X: gx, Y: gy, W: 1.5, H: 1.5}, theme.ColorGridDot, theme.RadiusPill)
				}
			}

			selectedID := st.SelectedNodeSig.Peek()
			phase := math.Mod(float64(st.FrameSig.Peek())*0.025, 1.0)

			st.Project.RLock()
			g := st.Project.Scene.Graph
			if g != nil {
				for _, edge := range g.Edges {
					from := g.NodeByID(edge.FromNodeID)
					to := g.NodeByID(edge.ToNodeID)
					if from == nil || to == nil {
						continue
					}
					fromIdx := portIndex(from.Outputs, edge.FromPortID)
					toIdx := portIndex(to.Inputs, edge.ToPortID)
					fx, fy := nodeOutputSocketPos(from, fromIdx)
					tx, ty := nodeInputSocketPos(to, toIdx)
					x0, y0 := r.X+ox+fx, r.Y+oy+fy
					x1, y1 := r.X+ox+tx, r.Y+oy+ty

					dx := float32(math.Max(32, math.Abs(float64(x1-x0))*0.45))
					var path ui.Path
					path.MoveTo(x0, y0)
					path.CubeTo(x0+dx, y0, x1-dx, y1, x1, y1)

					portType := "rgba"
					if fromIdx < len(from.Outputs) {
						portType = from.Outputs[fromIdx].Type
					}
					wireCol := blenderSocketColor(portType).Alpha(0.72)
					wireW := float32(1.8)
					if from.ID == selectedID || to.ID == selectedID {
						wireCol = blenderSocketColor(portType)
						wireW = 2.4
					}
					if from.Bypassed || to.Bypassed {
						wireCol = theme.ColorWireIdle.Alpha(0.35)
					}
					if from.WorkerStatus == engine.WorkerCrashed || to.WorkerStatus == engine.WorkerCrashed {
						wireCol = theme.ColorDangerSolid
					}
					p.StrokePath(&path, wireW, wireCol)

					if !from.Bypassed && !to.Bypassed && from.WorkerStatus != engine.WorkerCrashed && to.WorkerStatus != engine.WorkerCrashed {
						px, py := evalCubic2D(x0, y0, x0+dx, y0, x1-dx, y1, x1, y1, float32(phase))
						p.Fill(ui.Rect{X: px - 2.5, Y: py - 2.5, W: 5, H: 5}, wireCol, theme.RadiusPill)
					}
				}
			}
			st.Project.RUnlock()

			if wireDrag.active {
				x0, y0 := r.X+wireDrag.startX, r.Y+wireDrag.startY
				x1, y1 := r.X+wireDrag.curX, r.Y+wireDrag.curY
				dx := float32(math.Max(32, math.Abs(float64(x1-x0))*0.45))
				var livePath ui.Path
				livePath.MoveTo(x0, y0)
				livePath.CubeTo(x0+dx, y0, x1-dx, y1, x1, y1)
				p.StrokePath(&livePath, 2.2, blenderSocketColor(wireDrag.fromType))
			}
		})

		// Typed Blender/TiXL circular sockets drawn ON TOP of node borders
		canvas.DrawOver(func(p *ui.Painter, r ui.Rect) {
			ox := panX.Peek()
			oy := panY.Peek()
			st.Project.RLock()
			g := st.Project.Scene.Graph
			if g != nil {
				for _, nd := range g.Nodes {
					for pi, inP := range nd.Inputs {
						sx, sy := nodeInputSocketPos(nd, pi)
						drawBlenderSocket(p, r.X+ox+sx, r.Y+oy+sy, blenderSocketColor(inP.Type))
					}
					for pi, outP := range nd.Outputs {
						sx, sy := nodeOutputSocketPos(nd, pi)
						drawBlenderSocket(p, r.X+ox+sx, r.Y+oy+sy, blenderSocketColor(outP.Type))
					}
				}
			}
			st.Project.RUnlock()
		})

		ui.Effect(func() {
			_ = st.FrameSig.Get()
			_ = st.SelectedNodeSig.Get()
			_ = st.GraphRevSig.Get()
			_ = nodePosRev.Get()
			_ = wireRev.Get()
			_ = panX.Get()
			_ = panY.Get()
			canvas.Repaint()
		})

		canvas.Children(func() {
			ui.Dynamic(func() {
				_ = st.GraphRevSig.Get()
				st.Project.RLock()
				nodes := append([]*engine.Node(nil), st.Project.Scene.Graph.Nodes...)
				st.Project.RUnlock()

				for _, nd := range nodes {
					renderLiveOperatorNode(st, nd, nodePosRev, panX, panY)
				}
			})
		})

		ui.Row().Style(
			s.Width(s.Fill),
			s.Height(22),
			s.PaddingX(theme.Space3),
			s.Background(s.Transparent),
			s.BorderWidth(theme.BorderHairline, 0, 0, 0),
			s.BorderColor(theme.ColorBorderSubtle),
			s.Align(s.Center),
		).Children(func() {
			ui.Text(func() string { return st.T("patch.hint") }).Style(
				s.Font(theme.FontSans),
				s.FontSize(theme.TextXS),
				s.TextColor(theme.ColorTextMuted),
				s.NoWrap(true),
			)
		})
	})
}

func drawBlenderSocket(p *ui.Painter, cx, cy float32, fill s.Color) {
	outer := ui.Rect{X: cx - blenderSocketR - 1, Y: cy - blenderSocketR - 1, W: (blenderSocketR + 1) * 2, H: (blenderSocketR + 1) * 2}
	inner := ui.Rect{X: cx - blenderSocketR, Y: cy - blenderSocketR, W: blenderSocketR * 2, H: blenderSocketR * 2}
	p.Fill(outer, s.Hex("#141416"), theme.RadiusPill)
	p.Fill(inner, fill, theme.RadiusPill)
}

func socketLegend(col s.Color, label string) {
	ui.Row().Style(s.Align(s.Center), s.Gap(theme.Space1)).Children(func() {
		ui.Box().Style(s.Size(8, 8), s.Background(col), s.Radius(theme.RadiusPill))
		ui.Text(label).Style(s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextMuted))
	})
}

func portIndex(ports []engine.NodePort, portID string) int {
	for i, p := range ports {
		if p.ID == portID {
			return i
		}
	}
	return 0
}

func nodeBodySummary(st *StudioState, nd *engine.Node) string {
	if nd.ClipID == "" {
		if nd.Kind == engine.NodeBlendMode {
			return "Mix · Over"
		}
		if nd.Kind == engine.NodeMasterOutput {
			return fmt.Sprintf("%d×%d · %.0f fps", st.Project.Width, st.Project.Height, st.Project.FPS)
		}
		return ""
	}
	st.Project.RLock()
	cl := st.Project.ClipByID(nd.ClipID)
	st.Project.RUnlock()
	if cl == nil {
		return ""
	}
	lf := st.FrameSig.Peek() - cl.StartFrame
	if sc := cl.Param("scale"); sc != nil {
		return fmt.Sprintf("%s · %.2f×", blendLabel(cl.Blend), engine.EvalParam(sc, lf))
	}
	if op := cl.Param("opacity"); op != nil {
		return fmt.Sprintf("%s · %.0f%%", blendLabel(cl.Blend), engine.EvalParam(op, lf)*100)
	}
	return blendLabel(cl.Blend)
}

// renderLiveOperatorNode renders a live vvvv/TiXL/Blender operator card with:
// - Category header + Bypass toggle
// - Typed socket labels
// - Live oscilloscope waveform sparkline & inline scrubbable parameters on Signal Operators!
func renderLiveOperatorNode(st *StudioState, nd *engine.Node, posRev *ui.Signal[int], panX, panY *ui.Signal[float32]) {
	crashed := nd.WorkerStatus == engine.WorkerCrashed
	hdrCol := blenderHeaderColor(nd.Kind, crashed, nd.Bypassed)

	nodeXSig := ui.NewSignal(float32(nd.X))
	nodeYSig := ui.NewSignal(float32(nd.Y))

	var dragging bool
	var startX, startY float32
	var origX, origY float64

	bg := theme.ColorNodeCardSurface
	shadow := theme.StyleCardShadow
	if crashed {
		bg = theme.ColorDangerMuted
		shadow = theme.StyleDangerGlow
	}

	card := ui.Column().Style(
		s.Position(s.Absolute),
		s.Left(func() s.Length { return s.Px(nodeXSig.Get() + panX.Get()) }),
		s.Top(func() s.Length { return s.Px(nodeYSig.Get() + panY.Get()) }),
		s.Width(float32(nd.Width)),
		s.Background(bg),
		s.BorderWidth(func() float32 {
			if crashed {
				return theme.BorderDanger
			}
			if st.SelectedNodeSig.Get() == nd.ID {
				return theme.BorderFocus
			}
			return theme.BorderHairline
		}),
		s.BorderColor(func() s.Color {
			if crashed {
				return theme.ColorDangerSolid
			}
			if st.SelectedNodeSig.Get() == nd.ID {
				return theme.ColorTextPrimary
			}
			return s.RGBA(255, 255, 255, 0.14)
		}),
		s.Radius(theme.RadiusSM),
		s.Shadow(shadow),
		s.Overflow(s.Clip),
		s.Cursor(s.CursorGrab),
	)

	card.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerPress && (ev.X < 8 || ev.X > float32(nd.Width)-8) {
			return
		}
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button != 0 {
				return
			}
			st.SelectNode(nd.ID)
			dragging = true
			startX = ev.Window.X
			startY = ev.Window.Y
			origX = nd.X
			origY = nd.Y
		case ui.PointerMove:
			if !dragging {
				return
			}
			nx := origX + float64(ev.Window.X-startX)
			ny := origY + float64(ev.Window.Y-startY)
			if ev.Mods&ui.Alt == 0 {
				nx = math.Round(nx/8.0) * 8.0
				ny = math.Round(ny/8.0) * 8.0
			}
			st.Project.Lock()
			nd.X = nx
			nd.Y = ny
			st.Project.Unlock()
			nodeXSig.Set(float32(nx))
			nodeYSig.Set(float32(ny))
			posRev.Update(func(v int) int { return v + 1 })
		case ui.PointerRelease, ui.PointerCancel:
			dragging = false
		}
	})

	card.Children(func() {
		// Category Header + Live Scalar Readout (vvvv/TiXL style!)
		ui.Row().Style(
			s.Width(s.Fill),
			s.Height(blenderHdrH),
			s.PaddingX(theme.Space2),
			s.Background(hdrCol),
			s.Align(s.Center),
			s.Justify(s.SpaceBetween),
		).Children(func() {
			ui.Text(nd.Title).Style(
				s.Font(theme.FontSans),
				s.FontSize(theme.TextXS),
				s.FontWeight(theme.WeightSemi),
				s.TextColor(theme.ColorTextPrimary),
				s.NoWrap(true),
			)
			if nd.IsSignalOperator() {
				ui.Text(func() string {
					_ = st.FrameSig.Get()
					return fmt.Sprintf("%+.2f", nd.LiveValue)
				}).Style(
					theme.StyleMonoTabular,
					s.FontSize(10),
					s.TextColor(theme.ColorTextPrimary),
				)
			}
		})

		ui.Column().Style(
			s.Width(s.Fill),
			s.Padding(theme.Space1, theme.Space2+2, theme.Space2, theme.Space2+2),
			s.Gap(theme.Space05),
		).Children(func() {
			rowCount := max(len(nd.Inputs), len(nd.Outputs))
			if rowCount == 0 {
				rowCount = 1
			}
			for i := 0; i < rowCount; i++ {
				inName, outName := "", ""
				if i < len(nd.Inputs) {
					inName = nd.Inputs[i].Name
				}
				if i < len(nd.Outputs) {
					outName = nd.Outputs[i].Name
				}
				ui.Row().Style(
					s.Width(s.Fill),
					s.Height(blenderSocketRowH),
					s.Align(s.Center),
					s.Justify(s.SpaceBetween),
				).Children(func() {
					ui.Text(inName).Style(s.Font(theme.FontSans), s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextSecondary))
					ui.Text(outName).Style(s.Font(theme.FontSans), s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextPrimary))
				})
			}

			// Live Oscilloscope Sparkline for Signal Operators
			if nd.IsSignalOperator() {
				scope := ui.Box().Style(
					s.Width(s.Fill),
					s.Height(24),
					s.Background(s.RGBA(0, 0, 0, 0.28)),
					s.Radius(theme.RadiusXS),
					s.Overflow(s.Clip),
				)
				scope.Draw(func(p *ui.Painter, r ui.Rect) {
					p.Line(r.X, r.Y+r.H*0.5, r.X+r.W, r.Y+r.H*0.5, 1, theme.ColorBorderSubtle)
					n := len(nd.History)
					pts := make([][2]float32, n)
					for i := 0; i < n; i++ {
						v := nd.History[(nd.HistCursor+i)%n]
						norm := (v + 1.0) * 0.5
						if norm < 0.05 {
							norm = 0.05
						} else if norm > 0.95 {
							norm = 0.95
						}
						pts[i] = [2]float32{
							r.X + float32(i)/float32(n-1)*r.W,
							r.Y + r.H - norm*r.H,
						}
					}
					p.StrokePolyline(pts, 1.5, theme.ColorAccent)
				})
				ui.Effect(func() {
					_ = st.FrameSig.Get()
					scope.Repaint()
				})
			}

			// Inline scrubbable controls + Stopwatch Keyframe Toggle directly inside EVERY operator node!
			if len(nd.Params) > 0 {
				for pi := range nd.Params {
					if pi >= 3 {
						break // all params also editable in full Inspector on click
					}
					prm := &nd.Params[pi]
					renderInlineNodeParam(st, nd, prm)
				}
			} else if nd.ClipID != "" {
				// Also show quick inline scrubbable Scale / Opacity right inside Clip-linked nodes!
				st.Project.RLock()
				cl := st.Project.ClipByID(nd.ClipID)
				st.Project.RUnlock()
				if cl != nil {
					if sc := cl.Param("scale"); sc != nil {
						renderInlineClipNodeParam(st, cl, sc)
					} else if op := cl.Param("opacity"); op != nil {
						renderInlineClipNodeParam(st, cl, op)
					}
				}
			} else {
				ui.Text(func() string {
					_ = st.FrameSig.Get()
					_ = st.ParamRevSig.Get()
					return nodeBodySummary(st, nd)
				}).Style(
					theme.StyleMonoTabular,
					s.FontSize(10),
					s.TextColor(theme.ColorTextMuted),
					s.NoWrap(true),
				)
			}

			if nd.PluginBinary != "" && !crashed {
				status := "Running"
				if w := st.Supervisor.Worker(nd.ID); w != nil {
					ws, _, _ := w.State()
					if ws == ipc.StateMockHealthy {
						status = "Simulated"
					}
				}
				ui.Text(fmt.Sprintf("%s · %s", nd.PluginBinary, status)).Style(
					s.Font(theme.FontSans),
					s.FontSize(10),
					s.TextColor(theme.ColorAccent),
					s.NoWrap(true),
				)
			}

			if crashed {
				ui.Row().Style(s.Align(s.Center), s.Gap(theme.Space1), s.PaddingTop(theme.Space1)).Children(func() {
					ui.Icon(theme.IconWarning).Style(s.Size(12, 12), s.TextColor(theme.ColorDanger))
					ui.Text(func() string { return st.T("patch.isolated") }).Style(
						s.Font(theme.FontSans),
						s.FontSize(10.5),
						s.FontWeight(theme.WeightSemi),
						s.TextColor(theme.ColorDanger),
					)
				})
				components.FluentCommandButton(theme.IconRefresh, func() string { return st.T("patch.reload_worker") }, components.ButtonDanger, func() {
					st.ReloadPluginWorker(nd.ID)
				})
			}
		})
	})
}

func renderInlineNodeParam(st *StudioState, nd *engine.Node, prm *engine.ParamSpec) {
	var dragging bool
	var startX float32
	var origV float64

	row := ui.Row().Style(
		s.Width(s.Fill),
		s.Height(20),
		s.PaddingX(theme.Space1),
		s.Background(s.RGBA(255, 255, 255, 0.04)),
		s.Radius(2),
		s.Align(s.Center),
		s.Justify(s.SpaceBetween),
		s.Gap(theme.Space1),
		s.Cursor(s.CursorResizeEW),
		s.Hover(s.Background(theme.ColorControlHover)),
	).Tooltip("Drag to scrub · Click stopwatch to keyframe · Shift fine")

	row.OnPointer(func(ev ui.PointerEvent) {
		step := prm.Step
		if step <= 0 {
			step = 0.02
		}
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button != 0 {
				return
			}
			st.BeginInteractiveDrag()
			dragging = true
			startX = ev.Window.X
			origV = engine.EvalParam(prm, st.FrameSig.Peek())
		case ui.PointerMove:
			if !dragging {
				return
			}
			scale := step * 0.5
			if ev.Mods&ui.Shift != 0 {
				scale = step * 0.05
			}
			next := origV + float64(ev.Window.X-startX)*scale
			if prm.Max > prm.Min {
				next = math.Max(prm.Min, math.Min(prm.Max, next))
			}
			if step >= 1 {
				next = math.Round(next/step) * step
			}
			st.SetNodeParamAtFrame(prm, next, true)
		case ui.PointerRelease, ui.PointerCancel:
			if dragging {
				dragging = false
				st.EndInteractiveDrag()
			}
		}
	})

	row.Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(3)).Children(func() {
			ui.ButtonBase().Style(
				s.Size(14, 14),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Cursor(s.CursorPointer),
			).Tooltip("Toggle Keyframe").OnClick(func() {
				st.ToggleNodeKeyframe(nd.ID, prm.Key, st.FrameSig.Peek())
			}).Children(func() {
				ui.Icon(theme.IconStopwatch).Style(
					s.Size(10, 10),
					s.TextColor(func() s.Color {
						_ = st.ParamRevSig.Get()
						if len(prm.Keyframes) > 0 {
							return theme.ColorAccent
						}
						return theme.ColorTextMuted
					}),
				)
			})
			ui.Text(prm.Label).Style(s.FontSize(10), s.TextColor(theme.ColorTextMuted), s.NoWrap(true))
		})
		ui.Text(func() string {
			f := st.FrameSig.Get()
			_ = st.ParamRevSig.Get()
			v := engine.EvalParam(prm, f)
			if prm.Step >= 1 {
				return fmt.Sprintf("%.0f%s", v, prm.Unit)
			}
			return fmt.Sprintf("%.2f%s", v, prm.Unit)
		}).Style(
			theme.StyleMonoTabular,
			s.FontSize(10),
			s.TextColor(func() s.Color {
				_ = st.ParamRevSig.Get()
				if len(prm.Keyframes) > 0 {
					return theme.ColorAccent
				}
				return theme.ColorTextPrimary
			}),
		)
	})
}

func renderInlineClipNodeParam(st *StudioState, cl *engine.Clip, prm *engine.ParamSpec) {
	var dragging bool
	var startX float32
	var origV float64

	row := ui.Row().Style(
		s.Width(s.Fill),
		s.Height(20),
		s.PaddingX(theme.Space1),
		s.Background(s.RGBA(255, 255, 255, 0.04)),
		s.Radius(2),
		s.Align(s.Center),
		s.Justify(s.SpaceBetween),
		s.Gap(theme.Space1),
		s.Cursor(s.CursorResizeEW),
		s.Hover(s.Background(theme.ColorControlHover)),
	).Tooltip("Drag to scrub · Click stopwatch to keyframe")

	row.OnPointer(func(ev ui.PointerEvent) {
		step := prm.Step
		if step <= 0 {
			step = 0.02
		}
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button != 0 {
				return
			}
			st.BeginInteractiveDrag()
			dragging = true
			startX = ev.Window.X
			origV = engine.EvalParam(prm, st.FrameSig.Peek()-cl.StartFrame)
		case ui.PointerMove:
			if !dragging {
				return
			}
			scale := step * 0.5
			if ev.Mods&ui.Shift != 0 {
				scale = step * 0.05
			}
			next := origV + float64(ev.Window.X-startX)*scale
			if prm.Max > prm.Min {
				next = math.Max(prm.Min, math.Min(prm.Max, next))
			}
			st.Project.Lock()
			writeClipParamLocked(prm, max(0, st.FrameSig.Peek()-cl.StartFrame), next)
			st.Project.Unlock()
			st.MarkInteractiveDirty()
		case ui.PointerRelease, ui.PointerCancel:
			if dragging {
				dragging = false
				st.EndInteractiveDrag()
			}
		}
	})

	row.Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(3)).Children(func() {
			ui.ButtonBase().Style(
				s.Size(14, 14),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Cursor(s.CursorPointer),
			).OnClick(func() {
				st.ToggleKeyframe(cl.ID, prm.Key, st.FrameSig.Peek())
			}).Children(func() {
				ui.Icon(theme.IconStopwatch).Style(
					s.Size(10, 10),
					s.TextColor(func() s.Color {
						_ = st.ParamRevSig.Get()
						if len(prm.Keyframes) > 0 {
							return theme.ColorAccent
						}
						return theme.ColorTextMuted
					}),
				)
			})
			ui.Text(prm.Label).Style(s.FontSize(10), s.TextColor(theme.ColorTextMuted), s.NoWrap(true))
		})
		ui.Text(func() string {
			f := st.FrameSig.Get()
			_ = st.ParamRevSig.Get()
			v := engine.EvalParam(prm, f-cl.StartFrame)
			if prm.Step >= 1 {
				return fmt.Sprintf("%.0f%s", v, prm.Unit)
			}
			return fmt.Sprintf("%.2f%s", v, prm.Unit)
		}).Style(
			theme.StyleMonoTabular,
			s.FontSize(10),
			s.TextColor(func() s.Color {
				_ = st.ParamRevSig.Get()
				if len(prm.Keyframes) > 0 {
					return theme.ColorAccent
				}
				return theme.ColorTextPrimary
			}),
		)
	})
}

func buildAddNodeMenu(st *StudioState) func(m *ui.Menu) {
	return func(m *ui.Menu) {
		m.Submenu("Signals", func(m *ui.Menu) {
			m.Item("LFO Oscillator").OnClick(func() { st.AddSignalOperator(engine.NodeLFO) })
			m.Item("Beat Clock").OnClick(func() { st.AddSignalOperator(engine.NodeBeatClock) })
			m.Item("Noise 1D").OnClick(func() { st.AddSignalOperator(engine.NodeNoise1D) })
			m.Item("Math Op").OnClick(func() { st.AddSignalOperator(engine.NodeMathOp) })
			m.Item("Range Map").OnClick(func() { st.AddOperatorNode(engine.NodeRangeMap) })
			m.Item("Smooth Damper").OnClick(func() { st.AddOperatorNode(engine.NodeSmooth) })
			m.Item("Constant Value").OnClick(func() { st.AddOperatorNode(engine.NodeConstant) })
		})
		m.Submenu("Vector Modifiers", func(m *ui.Menu) {
			m.Item("Vector Repeat").OnClick(func() { st.AddOperatorNode(engine.NodeVectorRepeat) })
			m.Item("Vector Transform").OnClick(func() { st.AddOperatorNode(engine.NodeVectorTransform) })
		})
		m.Submenu("Image Post-FX", func(m *ui.Menu) {
			m.Item("Color Grade").OnClick(func() { st.AddOperatorNode(engine.NodeColorGrade) })
			m.Item("Bloom Glow").OnClick(func() { st.AddOperatorNode(engine.NodeGlow) })
			m.Item("Gaussian Blur").OnClick(func() { st.AddOperatorNode(engine.NodeBlur) })
			m.Item("Kaleidoscope").OnClick(func() { st.AddOperatorNode(engine.NodeMirror) })
			m.Item("Wave Displace").OnClick(func() { st.AddOperatorNode(engine.NodeDisplace) })
			m.Item("Pixelate").OnClick(func() { st.AddOperatorNode(engine.NodePixelate) })
		})
		m.Submenu("Layers", func(m *ui.Menu) {
			m.Item("Text Layer").OnClick(func() { st.CreateLayerPreset("text") })
			m.Item("Shape Layer").OnClick(func() { st.CreateLayerPreset("shape") })
			m.Item("Adjustment Layer").OnClick(func() { st.CreateLayerPreset("adjustment") })
			m.Item("Solid Layer").OnClick(func() { st.CreateLayerPreset("solid") })
			m.Item("Audio Spectrum").OnClick(func() { st.AddQuickNode("Spectrum", engine.NodeMediaInput, engine.ClipKindMedia, "") })
		})
		m.Submenu("Spatial & Filters", func(m *ui.Menu) {
			m.Item("Group Control").OnClick(func() { st.CreateLayerPreset("group") })
			m.Item("2.5D Camera").OnClick(func() { st.CreateLayerPreset("camera") })
			m.Item("Filter Layer").OnClick(func() { st.CreateLayerPreset("filter") })
			m.Item("Script Layer (.anm2)").OnClick(func() { st.CreateLayerPreset("script") })
		})
		m.Submenu("Plugins", func(m *ui.Menu) {
			if len(st.Plugins.Items) > 0 {
				for _, ext := range st.Plugins.Items {
					e := ext
					m.Item(fmt.Sprintf("%s  (%s)", e.Name, e.Category)).OnClick(func() {
						st.ApplyExtension(e)
					})
				}
				m.Separator()
			}
			m.Item("Plugin Layer (.aex)").OnClick(func() { st.CreateLayerPreset("plugin_aex") })
			m.Item("Plugin Layer (.ofx)").OnClick(func() { st.CreateLayerPreset("plugin_ofx") })
			m.Item("Plugin Layer (.auf2)").OnClick(func() { st.CreateLayerPreset("plugin_auf2") })
		})
	}
}

func evalCubic2D(x0, y0, cx1, cy1, cx2, cy2, x1, y1, t float32) (float32, float32) {
	u := 1 - t
	tt := t * t
	uu := u * u
	uuu := uu * u
	ttt := tt * t
	x := uuu*x0 + 3*uu*t*cx1 + 3*u*tt*cx2 + ttt*x1
	y := uuu*y0 + 3*uu*t*cy1 + 3*u*tt*cy2 + ttt*y1
	return x, y
}
