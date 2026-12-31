package windows

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"avvvi/internal/engine"
	"avvvi/internal/param"
	"avvvi/internal/ui/components"
	"avvvi/internal/ui/theme"
)

// renderClipEffectsSection renders the stackable Effects panel inside Inspector for any layer:
// supports dropping dragged effects, adding multiple built-in & plugin effects, reordering, toggling,
// native Options dialogs, and keyframing + expressions on every effect parameter!
func renderClipEffectsSection(st *StudioState, clip *engine.Clip) {
	ui.Divider()

	ui.Column().Style(
		s.Width(s.Fill),
		s.Gap(theme.Space2),
		s.Radius(theme.RadiusSM),
		s.BorderWidth(func() float32 {
			if st.FXDragSig.Get().Active && st.FXDragHoverWin.Get() == WinInspector {
				return 1
			}
			return 0
		}),
		s.BorderColor(theme.ColorAccent),
	).Children(func() {
		// Section Header + Add Effect button
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Text(fmt.Sprintf("Effects · %d", len(clip.Effects))).Style(
				s.FontSize(theme.TextSM),
				s.FontWeight(theme.WeightSemi),
				s.TextColor(theme.ColorAccent),
			)

			ui.ButtonBase().Style(
				s.Height(24), s.PaddingX(theme.Space2),
				s.Background(theme.ColorControl), s.BorderWidth(theme.BorderHairline),
				s.BorderColor(theme.ColorBorder), s.Radius(theme.RadiusXS),
				s.Align(s.Center), s.Gap(theme.Space1),
				s.Cursor(s.CursorPointer), s.Hover(s.Background(theme.ColorControlHover)),
			).PopoverMenuButton(func(m *ui.Menu) {
				m.Item("Gaussian Blur").OnClick(func() { st.AddBuiltinEffectToClip(clip.ID, "blur", "Gaussian Blur") })
				m.Item("Bloom Glow").OnClick(func() { st.AddBuiltinEffectToClip(clip.ID, "glow", "Bloom Glow") })
				m.Item("Color Grade").OnClick(func() { st.AddBuiltinEffectToClip(clip.ID, "color_grade", "Color Grade") })
				m.Item("Kaleidoscope").OnClick(func() { st.AddBuiltinEffectToClip(clip.ID, "mirror", "Kaleidoscope") })
				m.Item("Wave Displace").OnClick(func() { st.AddBuiltinEffectToClip(clip.ID, "displace", "Wave Displace") })
				m.Item("Pixelate").OnClick(func() { st.AddBuiltinEffectToClip(clip.ID, "pixelate", "Pixelate") })
				m.Item("Chromatic Aberration").OnClick(func() { st.AddBuiltinEffectToClip(clip.ID, "chromatic", "Chromatic Aberration") })
				m.Separator()
				spLabel := "Attach Sub-Patch Effect"
				if clip.SubPatch != nil {
					spLabel = "Remove Sub-Patch Effect"
				}
				m.Item(spLabel).OnClick(func() { st.AddSubPatchToClip(clip.ID) })
				if len(st.Plugins.Items) > 0 {
					m.Separator()
					for _, ext := range st.Plugins.Items {
						e := ext
						m.Item(e.Name).OnClick(func() {
							_ = st.AddPluginEffectToClip(clip.ID, e.Path, e.Description)
						})
					}
				}
				m.Separator()
				m.Item("Load Plugin File...").OnClick(func() {
					go func() {
						paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
							Title: "Load Effect Plugin",
							Filters: []mygo.FileFilter{
								{Name: "Effect Plugins", Extensions: []string{"aex", "ofx", "plugin"}},
							},
						})
						if err == nil && len(paths) > 0 && st.Manager != nil {
							st.Manager.RunOnMain(func() {
								_ = st.AddPluginEffectToClip(clip.ID, paths[0], "")
							})
						}
					}()
				})
			}).Children(func() {
				ui.Icon(theme.IconPlus).Style(s.Size(11, 11), s.TextColor(theme.ColorAccent))
				ui.Text("Add Effect").Style(s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextPrimary), s.NoWrap(true))
			})
		})

		// Expose to Live quick-bind panel (Unified ParamSchema + Media TOP pin auto-generation)
		ui.Column().Style(
			s.Width(s.Fill), s.Padding(6, 8), s.Radius(theme.RadiusXS),
			s.Background(theme.ColorPanelElevated), s.BorderWidth(theme.BorderHairline),
			s.BorderColor(theme.ColorBorder), s.Gap(theme.Space1),
		).Children(func() {
			ui.Text("Expose to Live").Style(s.FontSize(10), s.FontWeight(theme.WeightSemi), s.TextColor(theme.ColorAccent), s.NoWrap(true))
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(theme.Space1), s.Wrap(true)).Children(func() {
				expBtn := func(label, propKey string, kind param.Kind) {
					exposed := st.IsClipPropExposed(clip.ID, propKey)
					ui.ButtonBase().Style(
						s.Height(20), s.PaddingX(6), s.Radius(theme.RadiusXS),
						s.Background(func() s.Color {
							if exposed {
								return theme.ColorAccentMuted
							}
							return theme.ColorControl
						}),
						s.BorderWidth(theme.BorderHairline),
						s.BorderColor(func() s.Color {
							if exposed {
								return theme.ColorAccent
							}
							return theme.ColorBorder
						}),
						s.Align(s.Center), s.Cursor(s.CursorPointer), s.Hover(s.Background(theme.ColorControlHover)),
					).OnClick(func() {
						st.ToggleExposeClipPropToLive(clip.ID, propKey, clip.Name+" "+label, kind)
					}).Children(func() {
						ui.Text(label).Style(s.FontSize(10), s.TextColor(func() s.Color {
							if exposed {
								return theme.ColorAccent
							}
							return theme.ColorTextSecondary
						}), s.NoWrap(true))
					})
				}
				if clip.Kind == engine.ClipKindText {
					expBtn("Text", "text", param.KindString)
				}
				expBtn("Color", "color", param.KindColor)
				expBtn("Image Input", "media", param.KindMedia)
				expBtn("Pos X", "pos_x", param.KindFloat)
				expBtn("Pos Y", "pos_y", param.KindFloat)
				expBtn("Scale", "scale", param.KindFloat)
				expBtn("Rotation", "rotation", param.KindFloat)
				expBtn("Opacity", "opacity", param.KindFloat)
				expBtn("Trigger", "trigger", param.KindTrigger)
			})
		})

		if clip.SubPatch != nil {
			ui.Row().Style(
				s.Width(s.Fill), s.Height(26), s.PaddingX(theme.Space2),
				s.Background(theme.ColorPanelElevated), s.BorderWidth(theme.BorderHairline),
				s.BorderColor(theme.ColorSocketVector.Alpha(0.5)), s.Radius(theme.RadiusXS),
				s.Align(s.Center), s.Justify(s.SpaceBetween),
			).Children(func() {
				ui.Text(fmt.Sprintf("Sub-Patch · %d nodes", len(clip.SubPatch.Nodes))).Style(
					s.FontSize(theme.TextXS), s.FontWeight(theme.WeightSemi), s.TextColor(theme.ColorSocketVector),
				)
				ui.ButtonBase().Style(s.Height(20), s.PaddingX(6), s.Radius(theme.RadiusXS), s.Cursor(s.CursorPointer), s.Hover(s.Background(theme.ColorControlHover))).OnClick(func() {
					st.AddSubPatchToClip(clip.ID)
				}).Children(func() {
					ui.Text("Remove").Style(s.FontSize(10), s.TextColor(theme.ColorDanger))
				})
			})
		}

		if len(clip.Effects) == 0 {
			ui.Text("No effects on this layer").Style(
				s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextMuted),
			)
			return
		}

		for ei := range clip.Effects {
			idx := ei
			ef := &clip.Effects[ei]
			openSig := ui.NewSignal(true)
			enSig := ui.NewSignal(ef.Enabled)
			enFirst := true
			ui.Watch(enSig.Get, func(on, prev bool) {
				if enFirst {
					enFirst = false
					return
				}
				if on == prev {
					return
				}
				st.Project.Lock()
				if idx < len(clip.Effects) {
					clip.Effects[idx].Enabled = on
				}
				st.Project.Unlock()
				st.MarkDirty()
			})

			ui.Column().Style(
				s.Width(s.Fill),
				s.Background(theme.ColorPanelElevated),
				s.BorderWidth(theme.BorderHairline),
				s.BorderColor(theme.ColorBorder),
				s.Radius(theme.RadiusSM),
				s.Padding(theme.Space2),
				s.Gap(theme.Space1),
			).Children(func() {
				// Effect Card Header: Foldout + Name + Enable + Up/Down/Delete
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(theme.Space1)).Children(func() {
					ui.ButtonBase().Style(
						s.Grow(1), s.MinWidth(0), s.Height(22), s.Align(s.Center), s.Justify(s.Start), s.Gap(4), s.Cursor(s.CursorPointer),
					).OnClick(func() { openSig.Update(func(v bool) bool { return !v }) }).Children(func() {
						ui.Icon(func() *ui.SVG {
							if openSig.Get() {
								return theme.IconChevronDown
							}
							return theme.IconChevronRight
						}).Style(s.Size(10, 10), s.TextColor(theme.ColorTextMuted))
						ui.Text(ef.Name).Style(s.FontSize(theme.TextXS), s.FontWeight(theme.WeightSemi), s.TextColor(theme.ColorTextPrimary), s.NoWrap(true))
					})

					ui.Row().Style(s.Align(s.Center), s.Gap(2), s.Shrink(0)).Children(func() {
						ui.Switch(enSig, "").Label("fx-en-" + ef.ID)
						if ef.PluginHasDialog {
							components.FluentCommandButton(nil, "Options", components.ButtonSubtle, func() {
								st.OpenClipEffectDialog(clip.ID, ef.ID)
							})
						}
						if idx > 0 {
							components.FluentCommandButton(nil, "↑", components.ButtonSubtle, func() {
								st.MoveClipEffect(clip.ID, idx, -1)
							})
						}
						if idx < len(clip.Effects)-1 {
							components.FluentCommandButton(nil, "↓", components.ButtonSubtle, func() {
								st.MoveClipEffect(clip.ID, idx, 1)
							})
						}
						components.FluentIconButton(theme.IconClose, "Remove effect", nil, func() {
							st.RemoveClipEffect(clip.ID, idx)
						})
					})
				})

				ui.Show(openSig, func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(2), s.PaddingTop(2)).Children(func() {
						for pi := range ef.Params {
							prm := &ef.Params[pi]
							pKey := prm.Key
							efID := ef.ID
							if prm.PluginType == "button" || prm.PluginAex == "button" {
								continue
							}
							if len(prm.Options) > 0 {
								renderStackedEffectPopup(st, clip, efID, prm)
								continue
							}
							components.ScrubbableInput(components.ScrubbableProps{
								Label:   prm.Label,
								Unit:    prm.Unit,
								Default: prm.Default,
								Min:     prm.Min,
								Max:     prm.Max,
								Step:    prm.Step,
								IsKeyed: func() bool {
									_ = st.ParamRevSig.Get()
									return len(prm.Keyframes) > 0
								},
								OnToggleKey: func() {
									st.ToggleClipEffectParamKeyframe(clip.ID, efID, pKey)
									st.CurveParamKeySig.Set(efID + ":" + pKey)
								},
								Expr: func() string {
									_ = st.ParamRevSig.Get()
									return prm.Expression
								},
								OnSetExpr: func(expr string) {
									st.SetClipEffectParamExpression(clip.ID, efID, pKey, expr)
								},
								Read: func() float64 {
									f := st.FrameSig.Get()
									_ = st.ParamRevSig.Get()
									return engine.EvalParam(prm, f-clip.StartFrame)
								},
								OnDragStart: st.BeginInteractiveDrag,
								OnChange: func(nextVal float64) {
									st.SetClipEffectParam(clip.ID, efID, pKey, nextVal, st.interactiveDragging.Load())
								},
								OnDragEnd: st.EndInteractiveDrag,
							})
						}
					})
				}, nil)
			})
		}
	})
}

func renderStackedEffectPopup(st *StudioState, clip *engine.Clip, efID string, prm *engine.ParamSpec) {
	idx := int(prm.Value)
	if idx < 0 || idx >= len(prm.Options) {
		idx = 0
	}
	selSig := ui.NewSignal(prm.Options[idx])
	first := true
	ui.Watch(selSig.Get, func(lbl, prev string) {
		if first {
			first = false
			return
		}
		if lbl == prev {
			return
		}
		for i, opt := range prm.Options {
			if opt == lbl {
				st.SetClipEffectParam(clip.ID, efID, prm.Key, float64(i), false)
				return
			}
		}
	})
	ui.Row().Style(s.Width(s.Fill), s.Height(26), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(theme.Space2)).Children(func() {
		ui.Text(prm.Label).Style(s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextSecondary), s.NoWrap(true))
		ui.Select(selSig, prm.Options).Label(prm.Label).Style(s.Width(138))
	})
}

// renderClipMasksSection renders the stackable Layer Masks editor inside Inspector:
// supports adding Rectangle, Ellipse, or Path masks, mode switching (Add / Subtract / Intersect / None),
// Invert toggle, and keyframeable + expression-enabled geometry & Feather/Opacity/Expansion!
func renderClipMasksSection(st *StudioState, clip *engine.Clip) {
	if clip.Kind == engine.ClipKindCamera || clip.Kind == engine.ClipKindGroup || clip.Kind == engine.ClipKindPlugin {
		return
	}
	ui.Divider()

	ui.Column().Style(s.Width(s.Fill), s.Gap(theme.Space2)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(theme.Space1)).Children(func() {
			ui.Text(fmt.Sprintf("Masks · %d", len(clip.Masks))).Style(
				s.FontSize(theme.TextSM),
				s.FontWeight(theme.WeightSemi),
				s.TextColor(theme.ColorSocketRGBA),
			)
			ui.Row().Style(s.Gap(3)).Children(func() {
				components.FluentCommandButton(nil, "+ Rect", components.ButtonSubtle, func() { st.AddMaskToClip(clip.ID, "rect") })
				components.FluentCommandButton(nil, "+ Ellipse", components.ButtonSubtle, func() { st.AddMaskToClip(clip.ID, "ellipse") })
				components.FluentCommandButton(nil, "+ Path", components.ButtonSubtle, func() { st.AddMaskToClip(clip.ID, "path") })
			})
		})

		if len(clip.Masks) == 0 {
			ui.Text("No masks on this layer. Add Rect, Ellipse, or Path.").Style(
				s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextMuted),
			)
			return
		}

		for mi := range clip.Masks {
			idx := mi
			mk := &clip.Masks[mi]
			openSig := ui.NewSignal(true)
			modeSig := ui.NewSignal(maskModeLabel(mk.Mode))
			modeFirst := true
			ui.Watch(modeSig.Get, func(lbl, prev string) {
				if modeFirst {
					modeFirst = false
					return
				}
				if lbl == prev {
					return
				}
				st.Project.Lock()
				if idx < len(clip.Masks) {
					clip.Masks[idx].Mode = maskModeFromLabel(lbl)
				}
				st.Project.Unlock()
				st.MarkDirty()
			})

			invSig := ui.NewSignal(mk.Inverted)
			invFirst := true
			ui.Watch(invSig.Get, func(on, prev bool) {
				if invFirst {
					invFirst = false
					return
				}
				if on == prev {
					return
				}
				st.Project.Lock()
				if idx < len(clip.Masks) {
					clip.Masks[idx].Inverted = on
				}
				st.Project.Unlock()
				st.MarkDirty()
			})

			mCardID := mk.ID
			ui.Column().Style(
				s.Width(s.Fill),
				s.Background(theme.ColorPanelElevated),
				s.BorderWidth(func() float32 {
					if st.SelectedMaskID.Get() == mCardID {
						return 1.5
					}
					return theme.BorderHairline
				}),
				s.BorderColor(func() s.Color {
					if st.SelectedMaskID.Get() == mCardID {
						return theme.ColorSocketRGBA
					}
					return theme.ColorBorder
				}),
				s.Radius(theme.RadiusSM),
				s.Padding(theme.Space2),
				s.Gap(theme.Space1),
			).Children(func() {
				// Mask Card Header: Foldout + Select for Preview + Name + Delete
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(4)).Children(func() {
					ui.ButtonBase().Style(
						s.Size(18, 22), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
					).OnClick(func() { openSig.Update(func(v bool) bool { return !v }) }).Children(func() {
						ui.Icon(func() *ui.SVG {
							if openSig.Get() {
								return theme.IconChevronDown
							}
							return theme.IconChevronRight
						}).Style(s.Size(10, 10), s.TextColor(theme.ColorTextMuted))
					})

					ui.ButtonBase().Style(
						s.Grow(1), s.MinWidth(0), s.Height(22), s.Align(s.Center), s.Justify(s.Start), s.Gap(6), s.Cursor(s.CursorPointer),
					).OnClick(func() {
						if st.SelectedMaskID.Peek() == mCardID {
							st.SelectedMaskID.Set("")
						} else {
							st.SelectedMaskID.Set(mCardID)
						}
					}).Children(func() {
						ui.Text(fmt.Sprintf("%s · %s", mk.Name, strings.Title(mk.Shape))).Style(
							s.FontSize(theme.TextXS), s.FontWeight(theme.WeightSemi),
							s.TextColor(func() s.Color {
								if st.SelectedMaskID.Get() == mCardID {
									return theme.ColorSocketRGBA
								}
								return theme.ColorTextPrimary
							}),
							s.NoWrap(true),
						)
						ui.Text(func() string {
							if st.SelectedMaskID.Get() == mCardID {
								return "Active"
							}
							return "Edit"
						}).Style(
							theme.StyleMonoTabular, s.FontSize(9.5),
							s.TextColor(func() s.Color {
								if st.SelectedMaskID.Get() == mCardID {
									return theme.ColorSocketRGBA
								}
								return theme.ColorTextMuted
							}),
							s.NoWrap(true),
						)
					})
					components.FluentIconButton(theme.IconClose, "Remove mask", nil, func() {
						st.RemoveClipMask(clip.ID, idx)
					})
				})

				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(theme.Space2)).Children(func() {
					ui.Select(modeSig, []string{"Add", "Subtract", "Intersect", "None"}).Label("Mask Mode").Style(s.Width(116))
					ui.Row().Style(s.Align(s.Center), s.Gap(4)).Children(func() {
						ui.Text("Invert").Style(s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextSecondary))
						ui.Switch(invSig, "").Label("mask-inv-" + mk.ID)
					})
				})

				ui.Show(openSig, func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(2), s.PaddingTop(2)).Children(func() {
						if mk.Shape == "path" {
							ui.Text("Drag points in Preview · Shift+Click adds point · Right-click deletes").Style(
								s.FontSize(9.5), s.TextColor(theme.ColorTextMuted),
							)
						}
						for pi := range mk.Params {
							prm := &mk.Params[pi]
							pKey := prm.Key
							mID := mk.ID
							components.ScrubbableInput(components.ScrubbableProps{
								Label:   prm.Label,
								Unit:    prm.Unit,
								Default: prm.Default,
								Min:     prm.Min,
								Max:     prm.Max,
								Step:    prm.Step,
								IsKeyed: func() bool {
									_ = st.ParamRevSig.Get()
									return len(prm.Keyframes) > 0
								},
								OnToggleKey: func() {
									st.ToggleClipMaskParamKeyframe(clip.ID, mID, pKey)
									st.CurveParamKeySig.Set(mID + ":" + pKey)
								},
								Expr: func() string {
									_ = st.ParamRevSig.Get()
									return prm.Expression
								},
								OnSetExpr: func(expr string) {
									st.SetClipMaskParamExpression(clip.ID, mID, pKey, expr)
								},
								Read: func() float64 {
									f := st.FrameSig.Get()
									_ = st.ParamRevSig.Get()
									return engine.EvalParam(prm, f-clip.StartFrame)
								},
								OnDragStart: st.BeginInteractiveDrag,
								OnChange: func(nextVal float64) {
									st.SetClipMaskParam(clip.ID, mID, pKey, nextVal, st.interactiveDragging.Load())
								},
								OnDragEnd: st.EndInteractiveDrag,
							})
						}
					})
				}, nil)
			})
		}
	})
}

func maskModeLabel(m engine.MaskMode) string {
	switch m {
	case engine.MaskSubtract:
		return "Subtract"
	case engine.MaskIntersect:
		return "Intersect"
	case engine.MaskNone:
		return "None"
	default:
		return "Add"
	}
}

func maskModeFromLabel(lbl string) engine.MaskMode {
	switch lbl {
	case "Subtract":
		return engine.MaskSubtract
	case "Intersect":
		return engine.MaskIntersect
	case "None":
		return engine.MaskNone
	default:
		return engine.MaskAdd
	}
}
