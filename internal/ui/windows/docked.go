package windows

import (
	"fmt"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"avvvi/internal/engine"
	"avvvi/internal/ui/components"
	"avvvi/internal/ui/theme"
)

// renderFastShapeToolStrip renders the sleek compact Fast Shape + Pen toolbar (Image 5!).
func renderFastShapeToolStrip(st *StudioState) {
	toolBtn := func(ic *ui.SVG, textLbl, tip string, active func() bool, fn func()) {
		ui.ButtonBase().Style(
			s.Size(26, 24),
			s.Radius(theme.RadiusXS),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Cursor(s.CursorPointer),
			s.Background(func() s.Color {
				if active != nil && active() {
					return theme.ColorAccentMuted
				}
				return s.Transparent
			}),
			s.Hover(s.Background(theme.ColorControlHover)),
		).Tooltip(tip).OnClick(fn).Children(func() {
			col := func() s.Color {
				if active != nil && active() {
					return theme.ColorAccent
				}
				return theme.ColorTextPrimary
			}
			if ic != nil {
				ui.Icon(ic).Style(s.Size(13, 13), s.TextColor(col))
			} else {
				ui.Text(textLbl).Style(theme.StyleMonoTabular, s.FontSize(11), s.FontWeight(theme.WeightBold), s.TextColor(col))
			}
		})
	}

	ui.Row().Style(s.Align(s.Center), s.Gap(2)).Children(func() {
		toolBtn(theme.IconCircle, "", "Fast Circle / Ellipse Shape", nil, func() { st.CreateFastShape("ring") })
		toolBtn(theme.IconRect, "", "Fast Rectangle Shape", nil, func() { st.CreateFastShape("rect") })
		toolBtn(nil, "▦", "Fast Solid Layer", nil, func() { st.CreateFastShape("solid") })
		toolBtn(theme.IconText, "", "Fast Text Layer", nil, func() { st.CreateFastShape("text") })
		toolBtn(nil, "□", "Fast Null / Group Control", nil, func() { st.CreateFastShape("null") })
		toolBtn(nil, "Ⓒ", "Fast Adjustment Layer", nil, func() { st.CreateFastShape("adjustment") })
		toolBtn(theme.IconCamera, "", "Fast 2.5D / 3D Camera", nil, func() { st.CreateFastShape("camera") })
		toolBtn(theme.IconPen, "", "Pen Tool", func() bool { return st.ToolModeSig.Get() == "pen" }, func() { st.CreateFastShape("pen") })
	})
}

// renderDockedWindow builds the User-Customizable Single-Window Workspace with:
// - Draggable splitter dividers (Left Dock width, Right Dock width, Split Preview/Patch ratio, Timeline height)
// - Swappable panel dock slots (Project, Effects, Flux, Character, Preview Controls, Inspector, Preview, Patch)
// - Save / Load Layout Presets persisted to disk!
func renderDockedWindow(st *StudioState, win func() *mygo.Window) {
	bindAEPRShortcuts(st, WinDocked)
	vibrant := theme.ApplyFluentBackdrop()

	presetNameSig := ui.NewSignal("My Layout")
	saveOpenSig := ui.NewSignal(false)

	var dragSplit string // "left" | "right" | "bottom" | "center"
	var dragStartPos float32
	var dragOrigVal float32

	dockTab := func(label string, active func() bool, fn func()) {
		ui.ButtonBase().Style(
			s.Height(22), s.PaddingX(theme.Space2), s.Radius(theme.RadiusXS),
			s.Background(func() s.Color {
				if active() {
					return theme.ColorControlHover
				}
				return s.Transparent
			}),
			s.Align(s.Center), s.Cursor(s.CursorPointer), s.Hover(s.Background(theme.ColorSubtleHover)),
		).OnClick(fn).Children(func() {
			ui.Text(label).Style(
				s.Font(theme.FontSans), s.FontSize(theme.TextXS),
				s.TextColor(func() s.Color {
					if active() {
						return theme.ColorAccent
					}
					return theme.ColorTextMuted
				}),
				s.NoWrap(true),
			)
		})
	}

	vSplitter := func(which string) {
		sp := ui.Box().Style(
			s.Width(5), s.Height(s.Fill), s.Shrink(0),
			s.Background(theme.ColorBorderSubtle),
			s.Cursor(s.CursorResizeEW),
			s.Hover(s.Background(theme.ColorAccent.Alpha(0.55))),
		).Tooltip("Drag to resize panel")
		sp.OnPointer(func(ev ui.PointerEvent) {
			switch ev.Kind {
			case ui.PointerPress:
				if ev.Button != 0 {
					return
				}
				dragSplit = which
				dragStartPos = ev.Window.X
				lay := st.ActiveLayoutSig.Peek()
				switch which {
				case "left":
					dragOrigVal = lay.LeftWidth
				case "right":
					dragOrigVal = lay.RightWidth
				case "center":
					dragOrigVal = lay.SplitRatio
				}
			case ui.PointerMove:
				if dragSplit != which {
					return
				}
				dx := ev.Window.X - dragStartPos
				lay := st.ActiveLayoutSig.Peek()
				switch which {
				case "left":
					lay.LeftWidth = clampF32(dragOrigVal+dx, 170, 440)
				case "right":
					lay.RightWidth = clampF32(dragOrigVal-dx, 240, 480)
				case "center":
					lay.SplitRatio = clampF32(dragOrigVal+dx/800.0, 0.22, 0.78)
				}
				st.ActiveLayoutSig.Set(lay)
			case ui.PointerRelease, ui.PointerCancel:
				if dragSplit == which {
					dragSplit = ""
				}
			}
		})
	}

	hSplitter := func() {
		sp := ui.Box().Style(
			s.Width(s.Fill), s.Height(5), s.Shrink(0),
			s.Background(theme.ColorBorderSubtle),
			s.Cursor(s.CursorResizeNS),
			s.Hover(s.Background(theme.ColorAccent.Alpha(0.55))),
		).Tooltip("Drag to resize Timeline height")
		sp.OnPointer(func(ev ui.PointerEvent) {
			switch ev.Kind {
			case ui.PointerPress:
				if ev.Button != 0 {
					return
				}
				dragSplit = "bottom"
				dragStartPos = ev.Window.Y
				dragOrigVal = st.ActiveLayoutSig.Peek().BottomH
			case ui.PointerMove:
				if dragSplit != "bottom" {
					return
				}
				dy := ev.Window.Y - dragStartPos
				lay := st.ActiveLayoutSig.Peek()
				lay.BottomH = clampF32(dragOrigVal-dy, 170, 520)
				st.ActiveLayoutSig.Set(lay)
			case ui.PointerRelease, ui.PointerCancel:
				if dragSplit == "bottom" {
					dragSplit = ""
				}
			}
		})
	}

	ui.Column().Style(theme.StyleWindowContainer(vibrant)).Children(func() {
		// 1. Unified Central Control Menu Bar
		renderCentralControlBar(st, win)
		ui.Divider()

		// 2. Customizable Workspace Preset + Fast Shape/Pen Strip
		ui.Row().Style(
			s.Width(s.Fill), s.Height(32), s.PaddingX(theme.Space3),
			s.Background(s.Transparent), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(theme.Space2),
		).Children(func() {
			// Left: Fast Shape + Pen Tool Strip!
			ui.Row().Style(s.Align(s.Center), s.Gap(theme.Space2)).Children(func() {
				renderFastShapeToolStrip(st)
				ui.Box().Style(s.Width(1), s.Height(16), s.Background(theme.ColorBorder))
				dockTab("Split", func() bool { return st.ActiveLayoutSig.Get().CenterMode == "split" }, func() {
					l := st.ActiveLayoutSig.Peek()
					l.CenterMode = "split"
					st.ActiveLayoutSig.Set(l)
				})
				dockTab("Preview", func() bool { return st.ActiveLayoutSig.Get().CenterMode == "preview" }, func() {
					l := st.ActiveLayoutSig.Peek()
					l.CenterMode = "preview"
					st.ActiveLayoutSig.Set(l)
				})
				dockTab("Node Editor", func() bool { return st.ActiveLayoutSig.Get().CenterMode == "patch" }, func() {
					l := st.ActiveLayoutSig.Peek()
					l.CenterMode = "patch"
					st.ActiveLayoutSig.Set(l)
				})
			})

			// Right: Saved Layout Presets Picker + Save Preset + Multi-Window toggle
			ui.Row().Style(s.Align(s.Center), s.Gap(theme.Space1+2)).Children(func() {
				ui.ButtonBase().Style(
					s.Height(24), s.PaddingX(theme.Space2), s.Radius(theme.RadiusXS),
					s.Background(theme.ColorControl), s.BorderWidth(theme.BorderHairline),
					s.BorderColor(theme.ColorBorder), s.Align(s.Center), s.Gap(4),
					s.Cursor(s.CursorPointer), s.Hover(s.Background(theme.ColorControlHover)),
				).PopoverMenuButton(func(m *ui.Menu) {
					for _, pr := range st.LayoutPresets {
						pName := pr.Name
						m.Item(pName).Checked(st.ActiveLayoutSig.Peek().Name == pName).OnClick(func() {
							st.ApplyWorkspacePreset(pName)
						})
					}
					m.Separator()
					m.Item("Save Current Layout as Preset...").OnClick(func() { saveOpenSig.Set(true) })
				}).Children(func() {
					ui.Text(func() string {
						_ = st.LayoutRevSig.Get()
						return "Layout: " + st.ActiveLayoutSig.Get().Name
					}).Style(s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextPrimary), s.NoWrap(true))
					ui.Icon(theme.IconChevronDown).Style(s.Size(10, 10), s.TextColor(theme.ColorTextMuted))
				})

				ui.Show(saveOpenSig, func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(4)).Children(func() {
						ti := ui.TextInput(presetNameSig)
						ti.Style(
							s.Width(100), s.Height(24), s.PaddingX(6),
							s.Background(theme.ColorControl), s.BorderWidth(1), s.BorderColor(theme.ColorAccent),
							s.Radius(theme.RadiusXS), s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextPrimary),
						)
						ti.OnSubmit(func() {
							st.SaveCurrentWorkspacePreset(presetNameSig.Peek())
							saveOpenSig.Set(false)
						})
						components.FluentCommandButton(nil, "Save", components.ButtonAccent, func() {
							st.SaveCurrentWorkspacePreset(presetNameSig.Peek())
							saveOpenSig.Set(false)
						})
					})
				}, nil)

				components.FluentCommandButton(nil, func() string { return st.T("dock.multi_win") }, components.ButtonSubtle, func() {
					st.Manager.SetWorkspaceMode("multi")
				})
			})
		})

		ui.Divider()

		// 3. Upper Stage: [Left Custom Dock] | [Center Stage (Preview / Patch / Split)] | [Right Custom Dock]
		ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(180), s.Overflow(s.Clip)).Children(func() {
			// LEFT DOCK SLOT (collapsible & resizable via vSplitter!)
			ui.Dynamic(func() {
				lay := st.ActiveLayoutSig.Get()
				if lay.LeftPanel == "none" {
					return
				}
				ui.Row().Style(s.Height(s.Fill), s.Shrink(0)).Children(func() {
					ui.Column().Style(
						s.Width(func() float32 { return st.ActiveLayoutSig.Get().LeftWidth }),
						s.Height(s.Fill), s.Shrink(0), s.Overflow(s.Clip),
					).Children(func() {
						// Left Dock Slot Switcher Tabs
						ui.Row().Style(
							s.Width(s.Fill), s.Height(28), s.PaddingX(theme.Space1+2),
							s.Align(s.Center), s.Justify(s.SpaceBetween),
							s.BorderWidth(0, 0, theme.BorderHairline, 0), s.BorderColor(theme.ColorBorderSubtle),
						).Children(func() {
							ui.Row().Style(s.Gap(2)).Children(func() {
								dockTab("Project", func() bool { return st.ActiveLayoutSig.Get().LeftPanel == "project" }, func() {
									l := st.ActiveLayoutSig.Peek(); l.LeftPanel = "project"; st.ActiveLayoutSig.Set(l)
								})
								dockTab("Effects", func() bool { return st.ActiveLayoutSig.Get().LeftPanel == "effects" }, func() {
									l := st.ActiveLayoutSig.Peek(); l.LeftPanel = "effects"; st.ActiveLayoutSig.Set(l)
								})
								dockTab("Curves", func() bool { return st.ActiveLayoutSig.Get().LeftPanel == "flux" }, func() {
									l := st.ActiveLayoutSig.Peek(); l.LeftPanel = "flux"; st.ActiveLayoutSig.Set(l)
								})
							})
							components.FluentIconButton(theme.IconClose, "Hide Left Dock", nil, func() {
								l := st.ActiveLayoutSig.Peek(); l.LeftPanel = "none"; st.ActiveLayoutSig.Set(l)
							})
						})
						switch lay.LeftPanel {
						case "effects":
							renderEffectsBody(st)
						case "flux":
							renderFluxBody(st)
						default:
							renderMediaBinBody(st)
						}
					})
					vSplitter("left")
				})
			})

			// CENTER STAGE (Preview / Patch / Resizable Split)
			ui.Column().Style(s.Grow(1), s.Height(s.Fill), s.MinWidth(200), s.Overflow(s.Clip)).Children(func() {
				ui.Dynamic(func() {
					mode := st.ActiveLayoutSig.Get().CenterMode
					switch mode {
					case "preview":
						ui.Box().Style(theme.StyleFill, s.Grow(1), s.Background(theme.ColorCanvasDeep)).Children(func() {
							renderPreviewViewport(st)
						})
					case "patch":
						ui.Column().Style(theme.StyleFill, s.Grow(1)).Children(func() {
							renderPatchBody(st)
						})
					default: // Resizable Split (Preview | vSplitter | Patch)
						ui.Row().Style(theme.StyleFill, s.Grow(1)).Children(func() {
							ui.Box().Style(
								s.Width(func() s.Length { return s.Percent(st.ActiveLayoutSig.Get().SplitRatio * 100) }),
								s.Height(s.Fill), s.Background(theme.ColorCanvasDeep), s.Overflow(s.Clip),
							).Children(func() {
								renderPreviewViewport(st)
							})
							vSplitter("center")
							ui.Column().Style(s.Grow(1), s.Height(s.Fill), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
								renderPatchBody(st)
							})
						})
					}
				})
			})

			// RIGHT DOCK SLOT (resizable via vSplitter + swappable tabs!)
			vSplitter("right")
			ui.Column().Style(
				s.Width(func() float32 { return st.ActiveLayoutSig.Get().RightWidth }),
				s.Height(s.Fill), s.Shrink(0), s.Overflow(s.Clip),
			).Children(func() {
				ui.Row().Style(
					s.Width(s.Fill), s.Height(28), s.PaddingX(theme.Space1+2),
					s.Align(s.Center), s.Gap(2),
					s.BorderWidth(0, 0, theme.BorderHairline, 0), s.BorderColor(theme.ColorBorderSubtle),
				).Children(func() {
					dockTab("Inspect", func() bool { return st.ActiveLayoutSig.Get().RightPanel == "inspector" }, func() {
						l := st.ActiveLayoutSig.Peek(); l.RightPanel = "inspector"; st.ActiveLayoutSig.Set(l)
					})
					dockTab("Curves", func() bool { return st.ActiveLayoutSig.Get().RightPanel == "flux" }, func() {
						l := st.ActiveLayoutSig.Peek(); l.RightPanel = "flux"; st.ActiveLayoutSig.Set(l)
					})
					dockTab("Typography", func() bool { return st.ActiveLayoutSig.Get().RightPanel == "character" }, func() {
						l := st.ActiveLayoutSig.Peek(); l.RightPanel = "character"; st.ActiveLayoutSig.Set(l)
					})
					dockTab("Play", func() bool { return st.ActiveLayoutSig.Get().RightPanel == "preview_ctrl" }, func() {
						l := st.ActiveLayoutSig.Peek(); l.RightPanel = "preview_ctrl"; st.ActiveLayoutSig.Set(l)
					})
					dockTab("FX", func() bool { return st.ActiveLayoutSig.Get().RightPanel == "effects" }, func() {
						l := st.ActiveLayoutSig.Peek(); l.RightPanel = "effects"; st.ActiveLayoutSig.Set(l)
					})
				})

				ui.Dynamic(func() {
					switch st.ActiveLayoutSig.Get().RightPanel {
					case "flux":
						renderFluxBody(st)
					case "character":
						renderCharacterBody(st)
					case "preview_ctrl":
						renderPreviewCtrlBody(st)
					case "effects":
						renderEffectsBody(st)
					default:
						renderInspectorBody(st)
					}
				})
			})
		})

		// Draggable Horizontal Splitter between Stage and Timeline!
		hSplitter()

		// 4. Lower Resizable Timeline + Curve Editor
		ui.Column().Style(
			s.Width(s.Fill),
			s.Height(func() float32 { return st.ActiveLayoutSig.Get().BottomH }),
			s.Shrink(0),
			s.Overflow(s.Clip),
		).Children(func() {
			renderAETransportBar(st)
			renderTimelineFilterBatchBar(st)
			ui.Divider()
			ui.Row().Style(
				s.Width(s.Fill), s.Grow(1),
				s.Background(theme.ColorPanelElevated), s.Overflow(s.Clip),
			).PopoverMenu(buildCreateLayerMenu(st)).Children(func() {
				renderAELayerTable(st)
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Overflow(s.Clip)).Children(func() {
					ui.Show(st.CurveModeSig,
						func() { renderAECurveEditor(st) },
						func() { renderAETimelineCanvas(st) },
					)
					renderAETimeNavigatorBar(st)
				})
			})
		})

		ui.Divider()

		// Footer Status Bar
		ui.Row().Style(
			s.Width(s.Fill), s.Height(24), s.PaddingX(theme.Space3),
			s.Background(s.Transparent), s.Align(s.Center), s.Justify(s.SpaceBetween),
		).Children(func() {
			ui.Text(st.StatusSig).Style(s.Font(theme.FontSans), s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextMuted), s.NoWrap(true))
			ui.Text(func() string {
				return fmt.Sprintf("PVVVIUTLS · Proxy %s · %s", st.ProxyScaleSig.Get().Label(), st.T("dock.footer_hint"))
			}).Style(s.Font(theme.FontSans), s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextMuted), s.NoWrap(true))
		})

		components.CommandPaletteOverlay(
			func() bool { return st.PaletteWinSig.Get() == WinDocked },
			st.ClosePalette, st.PaletteQuerySig,
			func() string { return st.T("pal.placeholder") },
			func() string { return st.T("pal.empty") },
			st.BuildCommands,
		)
		components.CommandPaletteOverlay(
			func() bool { return st.QuickAddWinSig.Get() == WinDocked },
			st.CloseQuickAdd, st.QuickAddQuerySig,
			func() string { return st.T("tl.quick_add_ph") },
			func() string { return st.T("tl.quick_add_none") },
			st.BuildQuickAddCommands,
		)
	})
}

func proxyOptionLabel(p engine.ProxyScale) string {
	return p.Label()
}
