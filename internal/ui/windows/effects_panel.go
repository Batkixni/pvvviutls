package windows

import (
	"fmt"
	"sort"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"avvvi/internal/engine"
	"avvvi/internal/plugins"
	"avvvi/internal/ui/components"
	"avvvi/internal/ui/theme"
)

// renderEffectsWindow renders the dedicated Effects panel (auto-populated with
// local plugins/, scripts/, stackable layer effects, AND globally installed OpenFX plugins!).
func renderEffectsWindow(st *StudioState, win func() *mygo.Window) {
	bindAEPRShortcuts(st, WinEffects)
	vibrant := theme.ApplyFluentBackdrop()

	ui.Column().Style(theme.StyleWindowContainer(vibrant)).Children(func() {
		components.FluentWindowTitleBar(
			win, theme.IconSparkle, "Effects",
			func() string {
				_ = st.PluginRevSig.Get()
				return fmt.Sprintf("— %d", len(st.Plugins.Items))
			},
			false, st.EffectsTopSig,
			func() { st.TogglePaletteFor(WinEffects) },
			func() { st.Manager.SetVisible(WinEffects, false) },
		)
		ui.Divider()
		renderEffectsBody(st)
	})
}

type fxCatalogEntry struct {
	Category string
	Name     string
	Badge    string
	Drag     FXDragPayload
	Apply    func()
}

// renderEffectsBody renders the searchable categorized Effects tree (supports click-to-stack AND drag-to-layer!).
func renderEffectsBody(st *StudioState) {
	querySig := ui.NewSignal("")
	expandedCats := map[string]bool{
		"Layer Effects":         true,
		"CC · Blur & Sharpen":   true,
		"CC · Color Correction": true,
		"CC · Distort":          true,
		"CC · Stylize":          true,
		"AEX Plugins":           true,
		"OpenFX":                true,
	}
	if len(st.ecEffects) == 0 {
		st.ScanEffectCraftAsync()
	}
	catRev := ui.NewSignal(0)

	ui.Column().Style(theme.StyleFill, s.Grow(1), s.Overflow(s.Clip)).Children(func() {
		// Search Bar + Rescan Global OFX/Plugins Button
		ui.Row().Style(
			s.Width(s.Fill),
			s.Height(36),
			s.PaddingX(theme.Space2+2),
			s.Align(s.Center),
			s.Gap(theme.Space1+2),
		).Children(func() {
			ui.Row().Style(
				s.Grow(1), s.Height(25), s.PaddingX(theme.Space2),
				s.Background(theme.ColorControl), s.BorderWidth(theme.BorderHairline),
				s.BorderColor(theme.ColorBorder), s.Radius(theme.RadiusXS),
				s.Align(s.Center), s.Gap(theme.Space1),
			).Children(func() {
				ui.Icon(theme.IconSearch).Style(s.Size(11, 11), s.TextColor(theme.ColorTextMuted))
				ti := ui.TextInput(querySig)
				ti.Placeholder("Search effects...")
				ti.Style(
					s.Grow(1), s.Font(theme.FontSans), s.FontSize(theme.TextXS),
					s.TextColor(theme.ColorTextPrimary), s.Background(s.Transparent),
					s.BorderWidth(0), s.Padding(0),
				)
			})
			components.FluentIconButton(theme.IconRefresh, "Rescan local, system, and CC effects", nil, func() {
				st.RescanPlugins()
				st.ScanGlobalOFXAsync()
				st.ScanEffectCraftAsync()
			})
		})

		ui.Divider()

		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
			ui.Dynamic(func() {
				q := querySig.Get()
				_ = st.PluginRevSig.Get()
				_ = catRev.Get()

				var all []fxCatalogEntry

				// 1. Discovered local .aex/.ofx/.anm2 + System Global OpenFX plugins (stackable onto any layer!)
				for _, ext := range st.Plugins.Items {
					e := ext
					cat := cleanCategoryName(e.Category)
					if cat == "" {
						cat = "Plugins"
					}
					badge := string(e.Kind)
					helper := "aex-helper"
					switch e.Kind {
					case plugins.ExtOFX:
						helper = "ofx-helper"
					case plugins.ExtEC:
						helper = "ec-helper"
					}
					all = append(all, fxCatalogEntry{
						Category: cat,
						Name:     e.Name,
						Badge:    badge,
						Drag: FXDragPayload{
							Kind:           "plugin",
							Name:           e.Name,
							PluginPath:     e.Path,
							PluginEffectID: e.Description,
							PluginHelper:   helper,
						},
						Apply: func() { st.ApplyExtensionSmart(e) },
					})
				}

				// 2. Stackable Built-in Layer Effects (stack directly onto Clip.Effects!)
				builtInFX := []struct {
					kind string
					name string
				}{
					{"blur", "Gaussian Blur"},
					{"glow", "Bloom Glow"},
					{"color_grade", "Color Grade"},
					{"mirror", "Kaleidoscope"},
					{"displace", "Wave Displace"},
					{"pixelate", "Pixelate"},
					{"chromatic", "Chromatic Aberration"},
				}
				for _, bf := range builtInFX {
					k, n := bf.kind, bf.name
					all = append(all, fxCatalogEntry{
						Category: "Layer Effects",
						Name:     n,
						Badge:    "fx",
						Drag: FXDragPayload{
							Kind: k,
							Name: n,
						},
						Apply: func() { st.AddBuiltinEffectToClip(st.SelectedClipSig.Peek(), k, n) },
					})
				}

				// 3. Node Graph Operators (Vector Modifiers & Signal Generators)
				nodeOps := []fxCatalogEntry{
					{"Vector Modifiers", "Vector Repeat", "vec", FXDragPayload{}, func() { st.AddOperatorNode(engine.NodeVectorRepeat) }},
					{"Vector Modifiers", "Vector Transform", "vec", FXDragPayload{}, func() { st.AddOperatorNode(engine.NodeVectorTransform) }},
					{"Signal Generators", "LFO Oscillator", "sig", FXDragPayload{}, func() { st.AddSignalOperator(engine.NodeLFO) }},
					{"Signal Generators", "Beat Clock", "sig", FXDragPayload{}, func() { st.AddSignalOperator(engine.NodeBeatClock) }},
					{"Signal Generators", "Noise 1D", "sig", FXDragPayload{}, func() { st.AddSignalOperator(engine.NodeNoise1D) }},
					{"Signal Generators", "Range Map", "sig", FXDragPayload{}, func() { st.AddOperatorNode(engine.NodeRangeMap) }},
				}
				all = append(all, nodeOps...)

				groups := map[string][]fxCatalogEntry{}
				var catNames []string
				for _, item := range all {
					if q != "" && !components.FuzzyMatch(item.Name+" "+item.Category+" "+item.Badge, q) {
						continue
					}
					if _, ok := groups[item.Category]; !ok {
						catNames = append(catNames, item.Category)
					}
					groups[item.Category] = append(groups[item.Category], item)
				}
				sort.Strings(catNames)

				ui.Column().Style(s.Width(s.Fill), s.Padding(theme.Space1, theme.Space2), s.Gap(2)).Children(func() {
					if len(catNames) == 0 {
						ui.Text("No matching effects").Style(s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextMuted), s.Padding(theme.Space3))
						return
					}
					for _, cat := range catNames {
						cName := cat
						items := groups[cName]
						isOpen := q != "" || expandedCats[cName]

						ui.ButtonBase().Style(
							s.Width(s.Fill), s.Height(24), s.PaddingX(theme.Space1+2),
							s.Radius(theme.RadiusXS), s.Align(s.Center), s.Justify(s.SpaceBetween),
							s.Cursor(s.CursorPointer), s.Hover(s.Background(theme.ColorSubtleHover)),
						).OnClick(func() {
							expandedCats[cName] = !expandedCats[cName]
							catRev.Update(func(v int) int { return v + 1 })
						}).Children(func() {
							ui.Row().Style(s.Align(s.Center), s.Gap(theme.Space1), s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
								ic := theme.IconChevronRight
								if isOpen {
									ic = theme.IconChevronDown
								}
								ui.Icon(ic).Style(s.Size(10, 10), s.TextColor(theme.ColorTextMuted))
								ui.Text(cName).Style(s.FontSize(theme.TextXS), s.FontWeight(theme.WeightSemi), s.TextColor(theme.ColorTextPrimary), s.NoWrap(true))
							})
							ui.Text(fmt.Sprintf("%d", len(items))).Style(theme.StyleMonoTabular, s.FontSize(10), s.TextColor(theme.ColorTextMuted))
						})

						if isOpen {
							for _, it := range items {
								entry := it
								row := ui.Row().Style(
									s.Width(s.Fill), s.Height(24), s.Padding(0, theme.Space2, 0, 20),
									s.Radius(theme.RadiusXS), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(theme.Space1),
									s.Cursor(s.CursorPointer), s.Hover(s.Background(theme.ColorControlHover)),
								)
								if entry.Drag.Kind != "" {
									var pressX, pressY float32
									var draggingFX bool
									row.OnPointer(func(ev ui.PointerEvent) {
										switch ev.Kind {
										case ui.PointerPress:
											if ev.Button == 0 {
												pressX, pressY = ev.Window.X, ev.Window.Y
												draggingFX = false
											}
										case ui.PointerMove:
											dx := ev.Window.X - pressX
											dy := ev.Window.Y - pressY
											if dx < 0 {
												dx = -dx
											}
											if dy < 0 {
												dy = -dy
											}
											if !draggingFX && (dx > 5 || dy > 5) {
												draggingFX = true
												st.BeginFXDrag(entry.Drag)
											}
											if draggingFX && st.Manager != nil {
												wID, cID := st.Manager.HitTestFXDropTarget()
												if st.FXDragHoverWin.Peek() != wID {
													st.FXDragHoverWin.Set(wID)
												}
												if st.FXDragHoverClipID.Peek() != cID {
													st.FXDragHoverClipID.Set(cID)
												}
											}
										case ui.PointerRelease:
											if draggingFX {
												draggingFX = false
												if st.Manager != nil {
													wID, cID := st.Manager.HitTestFXDropTarget()
													if wID != "" && cID != "" {
														st.ApplyFXDragToClip(cID)
														return
													}
												}
												st.CancelFXDrag()
												return
											}
											if ev.Button == 0 {
												entry.Apply()
											}
										case ui.PointerCancel:
											if draggingFX {
												draggingFX = false
												st.CancelFXDrag()
											}
										}
									})
								} else {
									row.OnPointer(func(ev ui.PointerEvent) {
										if ev.Kind == ui.PointerRelease && ev.Button == 0 {
											entry.Apply()
										}
									})
								}
								row.Children(func() {
									ui.Text(entry.Name).Style(s.Grow(1), s.MinWidth(0), s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextSecondary), s.NoWrap(true))
									ui.Text(entry.Badge).Style(theme.StyleMonoTabular, s.FontSize(9.5), s.TextColor(theme.ColorAccent), s.NoWrap(true))
								})
							}
						}
					}
				})
			})
		})
	})
}

func cleanCategoryName(cat string) string {
	cat = strings.TrimSpace(cat)
	switch cat {
	case "Plugin (.aex)":
		return "AEX Plugins"
	case "Plugin (.ofx)":
		return "OpenFX"
	case "Plugin (.auf2)":
		return "AUF2 Plugins"
	case "Script (.anm2)":
		return "Scripts"
	}
	cat = strings.ReplaceAll(cat, "(", "")
	cat = strings.ReplaceAll(cat, ")", "")
	return strings.TrimSpace(cat)
}
