package windows

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"avvvi/internal/engine"
	"avvvi/internal/graph"
	"avvvi/internal/param"
	"avvvi/internal/ui/components"
	"avvvi/internal/ui/theme"
)

const (
	liveNodeCardW   float32 = 186
	liveNodeHeaderH float32 = 26
	liveNodePortRow float32 = 23
)

func liveNodeCardHeight(nd *graph.Node) float32 {
	ports := max(len(nd.Inputs), len(nd.Outputs))
	if ports < 1 {
		ports = 1
	}
	extra := float32(28)
	if nd.Kind == graph.KindCompTOP {
		extra = 48
	}
	return liveNodeHeaderH + float32(ports)*liveNodePortRow + extra
}

// liveInputSocketPos returns the socket center in canvas-local coordinates (before pan & canvas rect origin).
func liveInputSocketPos(nd *graph.Node, idx int) (float32, float32) {
	return float32(nd.X), float32(nd.Y) + liveNodeHeaderH + 14 + float32(idx)*liveNodePortRow
}

// liveOutputSocketPos returns the socket center in canvas-local coordinates (before pan & canvas rect origin).
func liveOutputSocketPos(nd *graph.Node, idx int) (float32, float32) {
	return float32(nd.X) + liveNodeCardW, float32(nd.Y) + liveNodeHeaderH + 14 + float32(idx)*liveNodePortRow
}

// Unified palette: Image uses ColorAccent (#60CDFF), Signal uses ColorSocketFloat (cool silver).
func livePortColor(fam graph.PortFamily) s.Color {
	if fam == graph.FamilyCHOP {
		return theme.ColorSocketFloat
	}
	return theme.ColorAccent
}

func liveNodeDisplayKind(kind graph.NodeKind) string {
	switch kind {
	case graph.KindCompTOP:
		return "Comp"
	case graph.KindCompositeTOP:
		return "Composite"
	case graph.KindTransformTOP:
		return "Transform"
	case graph.KindFeedbackTOP:
		return "Feedback"
	case graph.KindWarpTOP:
		return "Projection Warp"
	case graph.KindSpoutOutTOP:
		return "Spout Output"
	case graph.KindSpoutInTOP:
		return "Spout Input"
	case graph.KindShaderTOP:
		return "HLSL / ISF Shader"
	case graph.KindOutTOP:
		return "Output"
	case graph.KindLFOCHOP:
		return "LFO Signal"
	case graph.KindAudioFFTCHOP:
		return "Audio Spectrum"
	case graph.KindDataCHOP:
		return "Data Feed"
	case graph.KindOSCMIDICHOP:
		return "OSC / MIDI"
	case graph.KindRigNode:
		return "Rig"
	default:
		return string(kind)
	}
}

func liveNodeBadge(kind graph.NodeKind) (string, s.Color) {
	switch kind {
	case graph.KindCompTOP:
		return "COMP", theme.ColorAccent
	case graph.KindShaderTOP:
		return "SHD", theme.ColorAccent
	case graph.KindSpoutOutTOP, graph.KindSpoutInTOP:
		return "IO", theme.ColorAccent
	case graph.KindFeedbackTOP, graph.KindWarpTOP, graph.KindCompositeTOP, graph.KindTransformTOP, graph.KindOutTOP:
		return "IMG", theme.ColorAccent
	case graph.KindRigNode:
		return "RIG", theme.ColorSocketVector
	default:
		return "SIG", theme.ColorSocketFloat
	}
}

type liveWireDrag struct {
	active     bool
	fromNodeID string
	fromPortID string
	fromFamily graph.PortFamily
	startX     float32 // canvas-local X
	startY     float32 // canvas-local Y
	curX       float32 // canvas-local X
	curY       float32 // canvas-local Y
}

// renderLiveTOPCHOPCanvas renders the unified Live Graph canvas:
// pull any Comp in as a Comp node (multiple independent instances), see dynamic Image Input pins
// spawned by Expose to Live, wire Image->Image / Signal->Signal Bezier curves into Composite / Transform / Output,
// and click any node to edit its per-instance Overrides live in Inspector!
func renderLiveTOPCHOPCanvas(st *StudioState) {
	st.initLiveGraph()
	panX := ui.NewSignal(float32(0))
	panY := ui.NewSignal(float32(0))
	wireRev := ui.NewSignal(0)
	nodePosRev := ui.NewSignal(0)

	var wire liveWireDrag
	var panning bool
	var panStartX, panStartY, origPanX, origPanY float32

	addCompMenu := func(m *ui.Menu) {
		st.Project.RLock()
		comps := append([]*engine.Scene(nil), st.Project.Comps...)
		st.Project.RUnlock()
		for _, cp := range comps {
			c := cp
			label := c.Name
			if len(c.ExposedParams) > 0 {
				label = fmt.Sprintf("%s  [%d exposed]", c.Name, len(c.ExposedParams))
			}
			m.Item(label).OnClick(func() {
				nd, err := st.AddLiveBridgeNode(graph.KindCompTOP, c.Name, c.ID)
				if err == nil && nd != nil {
					st.SelectLiveNode(nd.ID)
					st.RenderLiveGraphNow()
				}
			})
		}
	}

	addOpMenu := func(m *ui.Menu) {
		m.Submenu("Comp (from Project)", addCompMenu)
		m.Separator()
		m.Item("Composite").OnClick(func() {
			if nd, err := st.AddLiveBridgeNode(graph.KindCompositeTOP, "Composite", ""); err == nil {
				st.SelectLiveNode(nd.ID)
			}
		})
		m.Item("Transform").OnClick(func() {
			if nd, err := st.AddLiveBridgeNode(graph.KindTransformTOP, "Transform", ""); err == nil {
				st.SelectLiveNode(nd.ID)
			}
		})
		m.Item("Feedback").OnClick(func() {
			if nd, err := st.AddLiveBridgeNode(graph.KindFeedbackTOP, "Feedback", ""); err == nil {
				st.SelectLiveNode(nd.ID)
			}
		})
		m.Item("Projection Warp").OnClick(func() {
			if nd, err := st.AddLiveBridgeNode(graph.KindWarpTOP, "Projection Warp", ""); err == nil {
				st.SelectLiveNode(nd.ID)
			}
		})
		m.Submenu("Shader (HLSL / ISF)", func(sm *ui.Menu) {
			shaders := ListBundledShaders()
			for _, sp := range shaders {
				p := sp
				label := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
				sm.Item(label).OnClick(func() {
					if nd, err := st.AddLiveBridgeNode(graph.KindShaderTOP, label, p); err == nil {
						st.SelectLiveNode(nd.ID)
						st.RenderLiveGraphNow()
					}
				})
			}
			if len(shaders) > 0 {
				sm.Separator()
			}
			sm.Item("Custom Shader File...").OnClick(func() {
				if nd, err := st.AddLiveBridgeNode(graph.KindShaderTOP, "Custom Shader", ""); err == nil {
					st.SelectLiveNode(nd.ID)
				}
			})
		})
		m.Separator()
		m.Item("Spout Output").OnClick(func() {
			if nd, err := st.AddLiveBridgeNode(graph.KindSpoutOutTOP, "Spout Output", "PVVVIUTLS_Out"); err == nil {
				st.SelectLiveNode(nd.ID)
			}
		})
		m.Item("Spout Input").OnClick(func() {
			if nd, err := st.AddLiveBridgeNode(graph.KindSpoutInTOP, "Spout Input", "PVVVIUTLS_Out"); err == nil {
				st.SelectLiveNode(nd.ID)
			}
		})
		m.Item("Master Output").OnClick(func() {
			if nd, err := st.AddLiveBridgeNode(graph.KindOutTOP, "Master Out", ""); err == nil {
				st.SelectLiveNode(nd.ID)
			}
		})
		m.Separator()
		m.Item("LFO Signal").OnClick(func() {
			if nd, err := st.AddLiveBridgeNode(graph.KindLFOCHOP, "PulseLFO", ""); err == nil {
				st.SelectLiveNode(nd.ID)
			}
		})
		m.Item("Audio Spectrum").OnClick(func() {
			if nd, err := st.AddLiveBridgeNode(graph.KindAudioFFTCHOP, "AudioFFT", ""); err == nil {
				st.SelectLiveNode(nd.ID)
			}
		})
		m.Item("Data Feed").OnClick(func() {
			if nd, err := st.AddLiveBridgeNode(graph.KindDataCHOP, "DataFeed", ""); err == nil {
				st.SelectLiveNode(nd.ID)
			}
		})
		m.Item("OSC / MIDI").OnClick(func() {
			if nd, err := st.AddLiveBridgeNode(graph.KindOSCMIDICHOP, "Controller", ""); err == nil {
				st.SelectLiveNode(nd.ID)
			}
		})
	}

	ui.Column().Style(theme.StyleFill, s.Grow(1), s.Overflow(s.Clip)).Children(func() {
		// Top Operator Bar (unified Accent color, intuitive names)
		ui.Row().Style(
			s.Width(s.Fill),
			s.Height(36),
			s.PaddingX(theme.Space2+2),
			s.Background(s.Transparent),
			s.Align(s.Center),
			s.Justify(s.SpaceBetween),
			s.Gap(theme.Space1),
		).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(theme.Space1), s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
				// Primary "+ Comp" dropdown — pull any Comp directly onto the Live Graph canvas!
				ui.ButtonBase().Style(
					s.Height(theme.ControlHeight),
					s.PaddingX(theme.Space2+2),
					s.Background(theme.ColorAccent),
					s.Radius(theme.RadiusXS),
					s.Align(s.Center),
					s.Gap(4),
					s.Cursor(s.CursorPointer),
					s.Hover(s.Background(theme.ColorAccentHover)),
				).PopoverMenuButton(addCompMenu).Children(func() {
					ui.Icon(theme.IconPlus).Style(s.Size(12, 12), s.TextColor(theme.ColorTextOnAccent))
					ui.Text("Comp").Style(s.FontSize(theme.TextXS), s.FontWeight(theme.WeightBold), s.TextColor(theme.ColorTextOnAccent), s.NoWrap(true))
				})

				// "+ Node" menu
				ui.ButtonBase().Style(
					s.Height(theme.ControlHeight),
					s.PaddingX(theme.Space2),
					s.Background(theme.ColorControl),
					s.BorderWidth(theme.BorderHairline),
					s.BorderColor(theme.ColorBorder),
					s.Radius(theme.RadiusXS),
					s.Align(s.Center),
					s.Gap(4),
					s.Cursor(s.CursorPointer),
					s.Hover(s.Background(theme.ColorControlHover)),
				).PopoverMenuButton(addOpMenu).Children(func() {
					ui.Icon(theme.IconPlus).Style(s.Size(11, 11), s.TextColor(theme.ColorAccent))
					ui.Text("Node").Style(s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextPrimary), s.NoWrap(true))
				})

				components.FluentCommandButton(nil, "Composite", components.ButtonSubtle, func() {
					if nd, err := st.AddLiveBridgeNode(graph.KindCompositeTOP, "Composite", ""); err == nil {
						st.SelectLiveNode(nd.ID)
					}
				})
				components.FluentCommandButton(nil, "Transform", components.ButtonSubtle, func() {
					if nd, err := st.AddLiveBridgeNode(graph.KindTransformTOP, "Transform", ""); err == nil {
						st.SelectLiveNode(nd.ID)
					}
				})
				components.FluentCommandButton(nil, "Feedback", components.ButtonSubtle, func() {
					if nd, err := st.AddLiveBridgeNode(graph.KindFeedbackTOP, "Feedback", ""); err == nil {
						st.SelectLiveNode(nd.ID)
					}
				})
				components.FluentCommandButton(nil, "Warp", components.ButtonSubtle, func() {
					if nd, err := st.AddLiveBridgeNode(graph.KindWarpTOP, "Projection Warp", ""); err == nil {
						st.SelectLiveNode(nd.ID)
					}
				})
				components.FluentCommandButton(nil, "LFO", components.ButtonSubtle, func() {
					if nd, err := st.AddLiveBridgeNode(graph.KindLFOCHOP, "PulseLFO", ""); err == nil {
						st.SelectLiveNode(nd.ID)
					}
				})
				components.FluentCommandButton(nil, "Sync Inputs", components.ButtonSubtle, func() {
					st.SyncAllCompTOPs()
					st.RenderLiveGraphNow()
				})
			})

			ui.Row().Style(s.Align(s.Center), s.Gap(theme.Space2), s.Shrink(0)).Children(func() {
				socketLegend(theme.ColorAccent, "Image")
				socketLegend(theme.ColorSocketFloat, "Signal")
				components.FluentCommandButton(nil, "Reset View", components.ButtonSubtle, func() {
					panX.Set(0)
					panY.Set(0)
				})
			})
		})

		ui.Divider()

		// Interactive Pannable Live Graph Canvas
		canvas := ui.Box().Style(
			s.Width(s.Fill),
			s.Grow(1),
			s.Background(theme.ColorPanelElevated),
			s.Overflow(s.Clip),
		).PopoverMenu(addOpMenu)

		canvas.OnScroll(func(ev ui.ScrollEvent) bool {
			panX.Update(func(v float32) float32 { return v - ev.DX*0.75 })
			panY.Update(func(v float32) float32 { return v - ev.DY*0.75 })
			return true
		})

		canvas.OnPointer(func(ev ui.PointerEvent) {
			ox := panX.Peek()
			oy := panY.Peek()
			g := st.LiveGraph
			if g == nil {
				return
			}

			switch ev.Kind {
			case ui.PointerPress:
				// 1. Check output socket hit (generous 14px radius) to start Bezier wire drag
				if ev.Button == 0 {
					for _, nd := range g.Nodes {
						for pi, outP := range nd.Outputs {
							sx, sy := liveOutputSocketPos(nd, pi)
							sx += ox
							sy += oy
							if math.Hypot(float64(ev.X-sx), float64(ev.Y-sy)) <= 14 {
								wire = liveWireDrag{
									active:     true,
									fromNodeID: nd.ID,
									fromPortID: outP.ID,
									fromFamily: outP.Family,
									startX:     sx,
									startY:     sy,
									curX:       ev.X,
									curY:       ev.Y,
								}
								wireRev.Update(func(v int) int { return v + 1 })
								return
							}
						}
					}
				}
				// 2. Right-click or Alt-click on an input socket disconnects its wire
				if ev.Button == 1 || (ev.Button == 0 && ev.Mods&ui.Alt != 0) {
					for _, nd := range g.Nodes {
						for pi, inP := range nd.Inputs {
							sx, sy := liveInputSocketPos(nd, pi)
							sx += ox
							sy += oy
							if math.Hypot(float64(ev.X-sx), float64(ev.Y-sy)) <= 14 {
								for _, e := range g.UpstreamEdges(nd.ID) {
									if e.ToPortID == inP.ID {
										g.Disconnect(e.ID)
									}
								}
								st.GraphRevSig.Update(func(v int) int { return v + 1 })
								st.RenderLiveGraphNow()
								return
							}
						}
					}
				}
				// 3. Clicking inside any node card selects it; empty canvas drag pans
				if ev.Button == 0 {
					for i := len(g.Nodes) - 1; i >= 0; i-- {
						nd := g.Nodes[i]
						nx := float32(nd.X) + ox
						ny := float32(nd.Y) + oy
						nh := liveNodeCardHeight(nd)
						if ev.X >= nx && ev.X <= nx+liveNodeCardW && ev.Y >= ny && ev.Y <= ny+nh {
							st.SelectLiveNode(nd.ID)
							return
						}
					}
				}
				if ev.Button == 2 || ev.Button == 0 {
					panning = true
					panStartX, panStartY = ev.X, ev.Y
					origPanX, origPanY = ox, oy
				}
			case ui.PointerMove:
				if wire.active {
					wire.curX, wire.curY = ev.X, ev.Y
					wireRev.Update(func(v int) int { return v + 1 })
				} else if panning {
					panX.Set(origPanX + (ev.X - panStartX))
					panY.Set(origPanY + (ev.Y - panStartY))
				}
			case ui.PointerRelease:
				if wire.active {
					var dropNode, dropPort string
					for _, nd := range g.Nodes {
						for pi, inP := range nd.Inputs {
							sx, sy := liveInputSocketPos(nd, pi)
							sx += ox
							sy += oy
							if math.Hypot(float64(ev.X-sx), float64(ev.Y-sy)) <= 18 {
								dropNode = nd.ID
								dropPort = inP.ID
								break
							}
						}
						if dropNode != "" {
							break
						}
					}
					if dropNode != "" {
						err := g.Connect(graph.Edge{
							FromNodeID: wire.fromNodeID,
							FromPortID: wire.fromPortID,
							ToNodeID:   dropNode,
							ToPortID:   dropPort,
						})
						if err != nil {
							st.StatusSig.Set("Cannot connect: " + err.Error())
						} else {
							st.StatusSig.Set(fmt.Sprintf("Connected %s -> %s", wire.fromNodeID, dropNode))
							st.GraphRevSig.Update(func(v int) int { return v + 1 })
							st.RenderLiveGraphNow()
						}
					}
					wire = liveWireDrag{}
					wireRev.Update(func(v int) int { return v + 1 })
				}
				panning = false
			case ui.PointerCancel:
				wire = liveWireDrag{}
				panning = false
				wireRev.Update(func(v int) int { return v + 1 })
			}
		})

		// Dot-grid + Exact Window-Aligned Bezier Wires (using r.X + ox, r.Y + oy!)
		drawLiveWire := func(p *ui.Painter, x0, y0, x1, y1 float32, col s.Color) {
			dx := float32(math.Max(36, math.Abs(float64(x1-x0))*0.45))
			var path ui.Path
			path.MoveTo(x0, y0)
			path.CubeTo(x0+dx, y0, x1-dx, y1, x1, y1)
			p.StrokePath(&path, 2.2, col)
		}
		canvas.Draw(func(p *ui.Painter, r ui.Rect) {
			ox := panX.Peek()
			oy := panY.Peek()
			step := float32(24)
			startX := float32(math.Mod(float64(ox), float64(step)))
			startY := float32(math.Mod(float64(oy), float64(step)))
			if startX < 0 {
				startX += step
			}
			if startY < 0 {
				startY += step
			}
			for y := r.Y + startY; y < r.Y+r.H; y += step {
				for x := r.X + startX; x < r.X+r.W; x += step {
					p.Fill(ui.Rect{X: x, Y: y, W: 1.5, H: 1.5}, theme.ColorGridDot, theme.RadiusPill)
				}
			}

			g := st.LiveGraph
			if g == nil {
				return
			}
			selID := st.SelectedLiveNodeSig.Peek()
			for _, e := range g.Edges {
				from := g.NodeByID(e.FromNodeID)
				to := g.NodeByID(e.ToNodeID)
				if from == nil || to == nil {
					continue
				}
				fromIdx := 0
				fam := graph.FamilyTOP
				for i, op := range from.Outputs {
					if op.ID == e.FromPortID {
						fromIdx = i
						fam = op.Family
						break
					}
				}
				toIdx := 0
				for i, ip := range to.Inputs {
					if ip.ID == e.ToPortID {
						toIdx = i
						break
					}
				}
				fx, fy := liveOutputSocketPos(from, fromIdx)
				tx, ty := liveInputSocketPos(to, toIdx)
				x0, y0 := r.X+ox+fx, r.Y+oy+fy
				x1, y1 := r.X+ox+tx, r.Y+oy+ty
				col := livePortColor(fam).Alpha(0.75)
				if from.ID == selID || to.ID == selID {
					col = livePortColor(fam)
				}
				drawLiveWire(p, x0, y0, x1, y1, col)
			}

			if wire.active {
				drawLiveWire(p, r.X+wire.startX, r.Y+wire.startY, r.X+wire.curX, r.Y+wire.curY, livePortColor(wire.fromFamily))
			}
		})

		// Draw crisp socket dots ON TOP of node card borders at exact (r.X + ox + sx, r.Y + oy + sy)!
		canvas.DrawOver(func(p *ui.Painter, r ui.Rect) {
			g := st.LiveGraph
			if g == nil {
				return
			}
			ox := panX.Peek()
			oy := panY.Peek()
			for _, nd := range g.Nodes {
				for pi, inP := range nd.Inputs {
					sx, sy := liveInputSocketPos(nd, pi)
					cx, cy := r.X+ox+sx, r.Y+oy+sy
					p.Fill(ui.Rect{X: cx - 5.5, Y: cy - 5.5, W: 11, H: 11}, theme.ColorCanvasDeep, 5.5)
					p.Fill(ui.Rect{X: cx - 4, Y: cy - 4, W: 8, H: 8}, livePortColor(inP.Family), 4)
				}
				for pi, outP := range nd.Outputs {
					sx, sy := liveOutputSocketPos(nd, pi)
					cx, cy := r.X+ox+sx, r.Y+oy+sy
					p.Fill(ui.Rect{X: cx - 5.5, Y: cy - 5.5, W: 11, H: 11}, theme.ColorCanvasDeep, 5.5)
					p.Fill(ui.Rect{X: cx - 4, Y: cy - 4, W: 8, H: 8}, livePortColor(outP.Family), 4)
				}
			}
		})

		ui.Effect(func() {
			_ = st.GraphRevSig.Get()
			_ = st.EffectsRevSig.Get()
			_ = st.SelectedLiveNodeSig.Get()
			_ = panX.Get()
			_ = panY.Get()
			_ = wireRev.Get()
			_ = nodePosRev.Get()
			canvas.Repaint()
		})

		canvas.Children(func() {
			// Interactive Live Node Cards (do NOT read panX/panY/SelectedLiveNodeSig here so
			// dragging or clicking a node NEVER tears down its DOM mid-drag!)
			ui.Dynamic(func() {
				_ = st.GraphRevSig.Get()
				_ = st.EffectsRevSig.Get()
				_ = st.MediaRevSig.Get()
				_ = st.ParamRevSig.Get()
				if st.LiveGraph == nil {
					return
				}
				for _, nd := range st.LiveGraph.Nodes {
					node := nd
					renderLiveNodeCard(st, node, panX, panY, nodePosRev, canvas.Repaint)
				}
			})
		})
	})
}

func renderLiveNodeCard(st *StudioState, nd *graph.Node, panX, panY *ui.Signal[float32], posRev *ui.Signal[int], repaintCanvas func()) {
	cardH := liveNodeCardHeight(nd)
	isSig := nd.Kind == graph.KindLFOCHOP || nd.Kind == graph.KindAudioFFTCHOP || nd.Kind == graph.KindDataCHOP || nd.Kind == graph.KindOSCMIDICHOP
	famLabel, accent := liveNodeBadge(nd.Kind)

	var dragging bool
	var pressX, pressY float32
	var origX, origY float64

	card := ui.Box().Style(
		s.Position(s.Absolute),
		s.Left(func() float32 {
			_ = posRev.Get()
			return float32(nd.X) + panX.Get()
		}),
		s.Top(func() float32 {
			_ = posRev.Get()
			return float32(nd.Y) + panY.Get()
		}),
		s.Width(liveNodeCardW),
		s.Height(cardH),
		s.Background(theme.ColorNodeCardSurface),
		s.BorderWidth(func() float32 {
			if st.SelectedLiveNodeSig.Get() == nd.ID {
				return 1.5
			}
			return 1
		}),
		s.BorderColor(func() s.Color {
			if nd.LastError != "" || nd.OverBudget {
				return theme.ColorDanger
			}
			if st.SelectedLiveNodeSig.Get() == nd.ID {
				return theme.ColorAccent
			}
			return theme.ColorBorder
		}),
		s.Radius(theme.RadiusSM),
		s.Overflow(s.Clip),
	).PopoverMenu(func(m *ui.Menu) {
		if nd.Kind == graph.KindCompTOP {
			m.Item("Clone Instance").OnClick(func() {
				if cloned, err := st.AddLiveBridgeNode(graph.KindCompTOP, nd.Name+" #2", nd.CompID); err == nil {
					cloned.X = nd.X + 24
					cloned.Y = nd.Y + 130
					st.SelectLiveNode(cloned.ID)
					st.GraphRevSig.Update(func(v int) int { return v + 1 })
				}
			})
			m.Item("Open Comp in Timeline").OnClick(func() {
				if nd.CompID != "" {
					st.SelectComp(nd.CompID)
				}
			})
			m.Separator()
		}
		if nd.Kind != graph.KindOutTOP {
			m.Item("Delete Node").OnClick(func() {
				st.LiveGraph.RemoveNode(nd.ID)
				if st.SelectedLiveNodeSig.Peek() == nd.ID {
					st.SelectedLiveNodeSig.Set("")
				}
				st.GraphRevSig.Update(func(v int) int { return v + 1 })
				st.RenderLiveGraphNow()
			})
		}
	})

	card.Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			// Draggable Node Header
			hdr := ui.Row().Style(
				s.Width(s.Fill),
				s.Height(liveNodeHeaderH),
				s.PaddingX(theme.Space2),
				s.Background(accent.Alpha(0.14)),
				s.BorderWidth(0, 0, theme.BorderHairline, 0),
				s.BorderColor(theme.ColorBorder),
				s.Align(s.Center),
				s.Justify(s.SpaceBetween),
				s.Gap(4),
				s.Cursor(s.CursorMove),
			)
			hdr.OnPointer(func(ev ui.PointerEvent) {
				switch ev.Kind {
				case ui.PointerPress:
					if ev.Button == 0 {
						st.SelectLiveNode(nd.ID)
						dragging = true
						pressX, pressY = ev.Window.X, ev.Window.Y
						origX, origY = nd.X, nd.Y
					}
				case ui.PointerMove:
					if dragging {
						nd.X = origX + float64(ev.Window.X-pressX)
						nd.Y = origY + float64(ev.Window.Y-pressY)
						posRev.Update(func(v int) int { return v + 1 })
						if repaintCanvas != nil {
							repaintCanvas()
						}
					}
				case ui.PointerRelease, ui.PointerCancel:
					if dragging {
						dragging = false
						st.GraphRevSig.Update(func(v int) int { return v + 1 })
					}
				}
			})
			hdr.Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(5), s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
					ui.Box().Style(s.Padding(1, 4), s.Background(accent.Alpha(0.24)), s.Radius(3)).Children(func() {
						ui.Text(famLabel).Style(theme.StyleMonoTabular, s.FontSize(9), s.FontWeight(theme.WeightBold), s.TextColor(accent), s.NoWrap(true))
					})
					ui.Text(nd.Name).Style(s.FontSize(theme.TextXS), s.FontWeight(theme.WeightSemi), s.TextColor(theme.ColorTextPrimary), s.NoWrap(true))
				})
				msCol := theme.ColorTextMuted
				if nd.OverBudget {
					msCol = theme.ColorDanger
				}
				ui.Text(fmt.Sprintf("%.1fms", nd.LastEvalMS)).Style(theme.StyleMonoTabular, s.FontSize(9.5), s.TextColor(msCol), s.NoWrap(true))
			})

			// Body: Inputs on left, Outputs on right (no body OnPointer so canvas handles socket drags cleanly!)
			body := ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Padding(4, 12), s.Gap(3))
			body.Children(func() {
				rows := max(len(nd.Inputs), len(nd.Outputs))
				if rows < 1 {
					rows = 1
				}
				for i := 0; i < rows; i++ {
					ui.Row().Style(s.Width(s.Fill), s.Height(20), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
						if i < len(nd.Inputs) {
							lbl := nd.Inputs[i].Name
							if nd.Inputs[i].Dynamic {
								lbl = "IN · " + lbl
							}
							ui.Text(lbl).Style(s.FontSize(10), s.TextColor(theme.ColorTextSecondary), s.NoWrap(true))
						} else {
							ui.Box()
						}
						if i < len(nd.Outputs) {
							ui.Text(nd.Outputs[i].Name).Style(s.FontSize(10), s.TextColor(theme.ColorTextMuted), s.NoWrap(true))
						}
					})
				}

				if nd.Kind == graph.KindCompTOP {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.PaddingTop(2)).Children(func() {
						ui.Text(fmt.Sprintf("%d exposed · %d ovr", len(nd.Schema.Params), len(nd.Overrides))).Style(
							theme.StyleMonoTabular, s.FontSize(9.5), s.TextColor(theme.ColorAccent), s.NoWrap(true),
						)
						ui.ButtonBase().Style(
							s.Height(18), s.PaddingX(5), s.Radius(3),
							s.Background(theme.ColorControl), s.Cursor(s.CursorPointer),
							s.Hover(s.Background(theme.ColorControlHover)),
						).Tooltip("Create another independent instance of this Comp").OnClick(func() {
							if cloned, err := st.AddLiveBridgeNode(graph.KindCompTOP, nd.Name+" #2", nd.CompID); err == nil {
								cloned.X = nd.X + 20
								cloned.Y = nd.Y + 130
								st.SelectLiveNode(cloned.ID)
								st.GraphRevSig.Update(func(v int) int { return v + 1 })
							}
						}).Children(func() {
							ui.Text("+ Inst").Style(s.FontSize(9.5), s.TextColor(theme.ColorTextPrimary), s.NoWrap(true))
						})
					})
				} else if isSig {
					if res, ok := st.LiveGraph.CachedResult(nd.ID); ok && len(res.CHOP.Channels) > 0 {
						var parts []string
						for k, v := range res.CHOP.Channels {
							parts = append(parts, fmt.Sprintf("%s=%.2f", k, v))
							if len(parts) >= 2 {
								break
							}
						}
						ui.Text(strings.Join(parts, "  ")).Style(theme.StyleMonoTabular, s.FontSize(9.5), s.TextColor(theme.ColorAccent), s.NoWrap(true))
					} else {
						ui.Text("chop(\""+nd.Name+"\", \"out\")").Style(theme.StyleMonoTabular, s.FontSize(9.5), s.TextColor(theme.ColorTextMuted), s.NoWrap(true))
					}
				}
			})
		})
	})
}

// renderLiveNodeInspector renders the Live Graph Node Parameter & CompInstance Override
// inspector when any node is selected in Live Graph!
func renderLiveNodeInspector(st *StudioState, nd *graph.Node) {
	if nd == nil {
		return
	}
	ui.Column().Style(
		s.Width(s.Fill),
		s.Padding(theme.Space3),
		s.Gap(theme.Space2+2),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
				ui.Text(liveNodeDisplayKind(nd.Kind)).Style(theme.StyleMonoTabular, s.FontSize(10), s.FontWeight(theme.WeightBold), s.TextColor(theme.ColorAccent))
				ui.Text(nd.Name).Style(s.FontSize(theme.TextSubtitle), s.FontWeight(theme.WeightSemi), s.TextColor(theme.ColorTextPrimary), s.NoWrap(true))
			})
			components.FluentCommandButton(nil, "Back to Layer", components.ButtonSubtle, func() {
				st.SelectedLiveNodeSig.Set("")
			})
		})

		ui.Divider()

		if nd.LastError != "" {
			ui.Box().Style(
				s.Width(s.Fill), s.Padding(6, 8), s.Radius(theme.RadiusXS),
				s.Background(theme.ColorDanger.Alpha(0.16)),
				s.BorderWidth(theme.BorderHairline), s.BorderColor(theme.ColorDanger),
			).Children(func() {
				ui.Text("Node Error: "+nd.LastError).Style(theme.StyleMonoTabular, s.FontSize(10), s.TextColor(theme.ColorDanger))
			})
		}

		if nd.Kind == graph.KindCompTOP {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Text("Source Comp: "+nd.CompID).Style(theme.StyleMonoTabular, s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextMuted))
				components.FluentCommandButton(nil, "Edit Comp", components.ButtonNeutral, func() {
					if nd.CompID != "" {
						st.SelectComp(nd.CompID)
						st.SelectedLiveNodeSig.Set("")
					}
				})
			})

			ui.Text("Instance Overrides").Style(s.FontSize(theme.TextSM), s.FontWeight(theme.WeightSemi), s.TextColor(theme.ColorAccent))

			if len(nd.Schema.Params) == 0 {
				ui.Text("No parameters exposed on this Comp yet. Select any layer in Studio Inspector and click Expose to Live.").Style(
					s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextMuted),
				)
			} else {
				for _, desc := range nd.Schema.Params {
					d := desc
					renderUnifiedParamEditor(st, nd, d, true)
				}
				components.FluentCommandButton(nil, "Reset Instance Overrides", components.ButtonSubtle, func() {
					nd.Overrides = make(map[string]param.Value)
					st.LiveGraph.MarkDirty(nd.ID)
					st.GraphRevSig.Update(func(v int) int { return v + 1 })
					st.RenderLiveGraphNow()
				})
			}
		} else {
			ui.Text("Node Parameters").Style(s.FontSize(theme.TextSM), s.FontWeight(theme.WeightSemi), s.TextColor(theme.ColorAccent))
			if len(nd.Schema.Params) == 0 {
				ui.Text("Connect an Image output dot into this node's input dot.").Style(s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextMuted))
			}
			for _, desc := range nd.Schema.Params {
				d := desc
				renderUnifiedParamEditor(st, nd, d, false)
			}
		}
	})
}

func renderUnifiedParamEditor(st *StudioState, nd *graph.Node, d param.Descriptor, isOverride bool) {
	readVal := func() param.Value {
		if isOverride {
			if v, ok := nd.Overrides[d.ID]; ok {
				return v
			}
		} else {
			if v, ok := nd.Params[d.ID]; ok {
				return v
			}
		}
		return d.Default
	}
	writeVal := func(v param.Value) {
		if isOverride {
			_ = st.LiveGraph.SetOverride(nd.ID, d.ID, v)
		} else {
			_ = st.LiveGraph.SetParam(nd.ID, d.ID, v)
		}
		st.GraphRevSig.Update(func(x int) int { return x + 1 })
		st.RenderLiveGraphNow()
	}

	switch d.Kind {
	case param.KindString:
		sig := ui.NewSignal(readVal().AsString())
		ui.Column().Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
			ui.Text(d.Name).Style(s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextSecondary))
			ti := ui.TextInput(sig)
			ti.Style(
				s.Width(s.Fill), s.Height(26), s.PaddingX(theme.Space2),
				s.Background(theme.ColorControl), s.BorderWidth(theme.BorderHairline),
				s.BorderColor(theme.ColorBorder), s.Radius(theme.RadiusXS),
				s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextPrimary),
			)
			ti.OnChange(func() {
				writeVal(param.StringValue(sig.Peek()))
			})
		})

	case param.KindColor:
		components.FluentColorPicker(d.Name,
			func() (float64, float64, float64) {
				c := readVal().Color
				return c.R, c.G, c.B
			},
			func(r, g, b float64) {
				writeVal(param.ColorValue(r, g, b, 1.0))
			},
			st.GraphRevSig,
		)

	case param.KindMedia:
		wiredFrom := "Not connected"
		for _, e := range st.LiveGraph.UpstreamEdges(nd.ID) {
			if e.ToPortID == d.ID {
				wiredFrom = "From " + e.FromNodeID
				break
			}
		}
		ui.Row().Style(
			s.Width(s.Fill), s.Padding(6, 8), s.Radius(theme.RadiusXS),
			s.Background(theme.ColorPanelElevated), s.BorderWidth(theme.BorderHairline),
			s.BorderColor(theme.ColorAccent.Alpha(0.5)), s.Align(s.Center), s.Justify(s.SpaceBetween),
		).Children(func() {
			ui.Text("Image Input: "+d.Name).Style(s.FontSize(theme.TextXS), s.FontWeight(theme.WeightSemi), s.TextColor(theme.ColorAccent))
			ui.Text(wiredFrom).Style(theme.StyleMonoTabular, s.FontSize(10), s.TextColor(theme.ColorTextMuted))
		})

	case param.KindSelect:
		if len(d.Options) > 0 {
			cur := readVal().String
			if cur == "" {
				cur = d.Options[0]
			}
			selSig := ui.NewSignal(cur)
			first := true
			ui.Watch(selSig.Get, func(val, prev string) {
				if first {
					first = false
					return
				}
				if val != prev {
					writeVal(param.SelectValue(val, 0))
				}
			})
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Text(d.Name).Style(s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextSecondary))
				ui.Select(selSig, d.Options).Label(d.Name).Style(s.Width(130))
			})
		}

	case param.KindBool:
		bSig := ui.NewSignal(readVal().Bool)
		first := true
		ui.Watch(bSig.Get, func(val, prev bool) {
			if first {
				first = false
				return
			}
			if val != prev {
				writeVal(param.BoolValue(val))
			}
		})
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Text(d.Name).Style(s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextSecondary))
			ui.Switch(bSig, "").Label(d.Name)
		})

	case param.KindTrigger:
		components.FluentCommandButton(nil, "Trigger · "+d.Name, components.ButtonAccent, func() {
			cur := readVal().Trigger
			writeVal(param.TriggerValue(cur + 1))
		})

	default: // float / int
		minV, maxV := -2.0, 2.0
		if d.Min != nil {
			minV = *d.Min
		}
		if d.Max != nil {
			maxV = *d.Max
		}
		step := d.Step
		if step <= 0 {
			if d.Kind == param.KindInt {
				step = 1
			} else {
				step = 0.02
			}
		}
		components.ScrubbableInput(components.ScrubbableProps{
			Label:   d.Name,
			Unit:    d.Unit,
			Default: d.Default.AsFloat(),
			Min:     minV,
			Max:     maxV,
			Step:    step,
			Read: func() float64 {
				_ = st.GraphRevSig.Get()
				return readVal().AsFloat()
			},
			OnChange: func(v float64) {
				if d.Kind == param.KindInt {
					writeVal(param.IntValue(int64(math.Round(v))))
				} else {
					writeVal(param.FloatValue(v))
				}
			},
		})
	}
}
