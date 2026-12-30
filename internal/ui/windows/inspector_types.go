package windows

import (
	"fmt"
	"math"
	"path/filepath"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"avvvi/internal/engine"
	"avvvi/internal/plugins"
	"avvvi/internal/script"
	"avvvi/internal/ui/components"
	"avvvi/internal/ui/theme"
)

// keyframeableClipScrub creates a ScrubbableInput backed by a keyframeable Clip ParamSpec
// with Stopwatch toggle, ‹ › keyframe navigation, and smooth 60Hz interactive scrubbing.
func keyframeableClipScrub(st *StudioState, clip *engine.Clip, key, label, unit string, initVal, def, minV, maxV, step float64, syncField func(float64)) {
	st.Project.Lock()
	prm := clip.EnsureParam(key, label, unit, initVal, def, minV, maxV, step)
	st.Project.Unlock()

	components.ScrubbableInput(components.ScrubbableProps{
		Label:   label,
		Unit:    unit,
		Default: def,
		Min:     minV,
		Max:     maxV,
		Step:    step,
		IsKeyed: func() bool {
			_ = st.ParamRevSig.Get()
			return len(prm.Keyframes) > 0
		},
		OnToggleKey: func() {
			st.ToggleKeyframe(clip.ID, key, st.FrameSig.Peek())
			st.CurveParamKeySig.Set(key)
		},
		OnPrevKey: func() { st.JumpKeyframe(clip.ID, "", key, false) },
		OnNextKey: func() { st.JumpKeyframe(clip.ID, "", key, true) },
		Expr: func() string {
			_ = st.ParamRevSig.Get()
			return prm.Expression
		},
		OnSetExpr: func(expr string) {
			_ = st.SetParamExpression(clip.ID, "", key, expr)
		},
		Read: func() float64 {
			f := st.FrameSig.Get()
			_ = st.ParamRevSig.Get()
			return engine.EvalParam(prm, f-clip.StartFrame)
		},
		OnDragStart: st.BeginInteractiveDrag,
		OnChange: func(v float64) {
			st.Project.Lock()
			writeClipParamLocked(prm, max(0, st.FrameSig.Peek()-clip.StartFrame), v)
			if syncField != nil {
				syncField(v)
			}
			st.Project.Unlock()
			if st.interactiveDragging.Load() {
				st.MarkInteractiveDirty()
			} else {
				st.MarkDirty()
			}
		},
		OnDragEnd: st.EndInteractiveDrag,
	})
}

func renderColorPicker(st *StudioState, label string, getRGB func() (float64, float64, float64), setRGB func(r, g, b float64)) {
	components.FluentColorPicker(label, getRGB, setRGB, st.ParamRevSig)
}

func renderKeyframeableMainColor(st *StudioState, clip *engine.Clip, label string) {
	components.FluentColorPickerKeyable(label,
		func() (float64, float64, float64) {
			lf := st.FrameSig.Peek() - clip.StartFrame
			r, g, b := clip.ColorR, clip.ColorG, clip.ColorB
			if p := clip.Param("color_r"); p != nil {
				r = engine.EvalParam(p, lf)
			}
			if p := clip.Param("color_g"); p != nil {
				g = engine.EvalParam(p, lf)
			}
			if p := clip.Param("color_b"); p != nil {
				b = engine.EvalParam(p, lf)
			}
			return r, g, b
		},
		func(r, g, b float64) {
			st.Project.Lock()
			clip.ColorR, clip.ColorG, clip.ColorB = r, g, b
			lf := max(0, st.FrameSig.Peek()-clip.StartFrame)
			if pr := clip.Param("color_r"); pr != nil {
				writeClipParamLocked(pr, lf, r)
			}
			if pg := clip.Param("color_g"); pg != nil {
				writeClipParamLocked(pg, lf, g)
			}
			if pb := clip.Param("color_b"); pb != nil {
				writeClipParamLocked(pb, lf, b)
			}
			st.Project.Unlock()
			st.MarkDirty()
		},
		st.ParamRevSig,
		func() bool {
			_ = st.ParamRevSig.Get()
			if pr := clip.Param("color_r"); pr != nil && len(pr.Keyframes) > 0 {
				return true
			}
			return false
		},
		func() {
			st.Project.Lock()
			clip.EnsureParam("color_r", "Color R", "", clip.ColorR, clip.ColorR, 0, 1, 0.01)
			clip.EnsureParam("color_g", "Color G", "", clip.ColorG, clip.ColorG, 0, 1, 0.01)
			clip.EnsureParam("color_b", "Color B", "", clip.ColorB, clip.ColorB, 0, 1, 0.01)
			st.Project.Unlock()
			f := st.FrameSig.Peek()
			st.ToggleKeyframe(clip.ID, "color_r", f)
			st.ToggleKeyframe(clip.ID, "color_g", f)
			st.ToggleKeyframe(clip.ID, "color_b", f)
		},
	)
}

func inspectorSectionTitle(title string) {
	ui.Text(title).Style(
		s.Font(theme.FontSans),
		s.FontSize(theme.TextSM),
		s.FontWeight(theme.WeightSemi),
		s.TextColor(theme.ColorAccent),
	)
}

func inspectorSubGroupTitle(title string) {
	ui.Row().Style(s.Width(s.Fill), s.PaddingTop(theme.Space1), s.Align(s.Center), s.Gap(theme.Space2)).Children(func() {
		ui.Text(title).Style(
			s.Font(theme.FontSans),
			s.FontSize(10.5),
			s.FontWeight(theme.WeightSemi),
			s.TextColor(theme.ColorTextMuted),
			s.NoWrap(true),
		)
		ui.Box().Style(s.Grow(1), s.Height(1), s.Background(theme.ColorBorderSubtle))
	})
}

func inspectorSelectRow(label string, sig *ui.Signal[string], opts []string) {
	ui.Row().Style(
		s.Width(s.Fill),
		s.Height(28),
		s.Align(s.Center),
		s.Justify(s.SpaceBetween),
		s.Gap(theme.Space2),
	).Children(func() {
		ui.Text(label).Style(s.FontSize(theme.TextSM), s.TextColor(theme.ColorTextSecondary), s.NoWrap(true))
		ui.Select(sig, opts).Label(label).Style(s.Width(134))
	})
}

// renderTypeSpecificInspector renders dedicated controls tailored to each ClipKind.
func renderTypeSpecificInspector(st *StudioState, clip *engine.Clip) {
	switch clip.Kind {
	case engine.ClipKindPlugin:
		renderPluginInspectorSection(st, clip)
	case engine.ClipKindText:
		renderTextInspectorSection(st, clip)
	case engine.ClipKindShape:
		renderShapeInspectorSection(st, clip)
	case engine.ClipKindSolid:
		renderSolidInspectorSection(st, clip)
	case engine.ClipKindMedia:
		renderMediaInspectorSection(st, clip)
	case engine.ClipKindFilter:
		renderFilterInspectorSection(st, clip)
	case engine.ClipKindGroup:
		renderGroupInspectorSection(st, clip)
	case engine.ClipKindCamera:
		renderCameraInspectorSection(st, clip)
	case engine.ClipKindScript:
		renderScriptInspectorSection(st, clip)
	}
}

func renderCameraInspectorSection(st *StudioState, clip *engine.Clip) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(theme.Space1+2)).Children(func() {
		inspectorSectionTitle("Camera Optics & Shutter")
		keyframeableClipScrub(st, clip, "focus_dist", "Focus Distance", "", 0.0, 0.0, -2.0, 2.0, 0.02, nil)
		keyframeableClipScrub(st, clip, "aperture", "Aperture", "f/", 0.5, 0.5, 0.0, 2.0, 0.02, nil)
		keyframeableClipScrub(st, clip, "shutter_angle", "Shutter Angle", "°", 180, 180, 0, 360, 5, nil)
		keyframeableClipScrub(st, clip, "slow_shutter", "Slow Shutter", "fps", 0, 0, 0, 60, 1, nil)
	})
}

// renderPluginInspectorSection builds the full native fx-helpers Plugin Host UI:
// - Plugin selector dropdown (every .aex / .ofx discovered in plugins/) + Browse + Options Dialog + Reload
// - Live worker status indicator
// - ALL real discovered plugin parameters grouped by category (slider, angle, popup, checkbox, button)
//   with 1-click Stopwatch keyframing & ‹ › keyframe navigation on EVERY parameter!
func renderPluginInspectorSection(st *StudioState, clip *engine.Clip) {
	// Collect discovered .aex / .ofx plugins for the quick picker dropdown
	var available []plugins.Extension
	optNames := []string{}
	currentName := ""
	for _, ext := range st.Plugins.Items {
		if ext.Kind == plugins.ExtAEX || ext.Kind == plugins.ExtOFX {
			available = append(available, ext)
			optNames = append(optNames, ext.Name)
			if filepath.ToSlash(ext.Path) == filepath.ToSlash(clip.PluginPath) {
				currentName = ext.Name
			}
		}
	}
	if currentName == "" && clip.PluginPath != "" {
		currentName = filepath.Base(clip.PluginPath)
		optNames = append([]string{currentName}, optNames...)
	}
	if currentName == "" && len(optNames) > 0 {
		optNames = append([]string{"Select plugin..."}, optNames...)
		currentName = "Select plugin..."
	}

	ui.Column().Style(s.Width(s.Fill), s.Gap(theme.Space2)).Children(func() {
		// Plugin Host Header Row
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			inspectorSectionTitle(st.TPeek("ins.plugin"))
			ui.Row().Style(s.Align(s.Center), s.Gap(theme.Space1)).Children(func() {
				if clip.PluginHasDialog {
					components.FluentCommandButton(nil, func() string { return st.T("ins.plugin_opts") }, components.ButtonSubtle, func() {
						st.OpenPluginDialog(clip.ID)
					})
				}
				components.FluentCommandButton(nil, func() string { return st.T("ins.plugin_load") }, components.ButtonNeutral, func() {
					st.BrowsePluginForClip(clip.ID)
				})
			})
		})

		// Installed Plugin Picker Dropdown (1-click switch to AEPixelSorter2.aex or any discovered plugin!)
		if len(optNames) > 0 {
			pickSig := ui.NewSignal(currentName)
			ui.Watch(pickSig.Get, func(sel, prev string) {
				if prev == "" || sel == prev || sel == "Select plugin..." {
					return
				}
				for _, ext := range available {
					if ext.Name == sel {
						_ = st.LoadPluginIntoClip(clip.ID, ext.Path, "")
						return
					}
				}
			})
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(theme.Space2)).Children(func() {
				ui.Text(func() string { return st.T("ins.plugin_file") }).Style(s.FontSize(theme.TextSM), s.TextColor(theme.ColorTextSecondary), s.NoWrap(true))
				ui.Select(pickSig, optNames).Label("Plugin").Style(s.Width(172))
			})
		}

		if clip.PluginPath == "" {
			ui.Text(func() string { return st.T("ins.plugin_none") }).Style(
				s.FontSize(theme.TextXS),
				s.TextColor(theme.ColorTextMuted),
			)
		}

		// Render Wet/Dry Mix (opacity) first if present
		if mixP := clip.Param("opacity"); mixP != nil {
			renderClipParamScrub(st, clip, mixP)
		}

		// Render ALL real discovered plugin parameters grouped cleanly by manifest Group!
		lastGroup := "__init__"
		for i := range clip.Params {
			prm := &clip.Params[i]
			if prm.Key == "opacity" {
				continue
			}
			if prm.IsPluginParam() && prm.PluginGroup != "" && prm.PluginGroup != lastGroup {
				lastGroup = prm.PluginGroup
				inspectorSubGroupTitle(prm.PluginGroup)
			}
			renderPluginParamRow(st, clip, prm)
		}

		ui.Divider()
		renderPluginWorkerFooter(st, clip)
	})
}

// renderPluginParamRow renders a native WinUI 3 control tailored to the plugin parameter type
// (button, checkbox, popup, angle, int, float slider) — ALL non-button params support keyframes!
func renderPluginParamRow(st *StudioState, clip *engine.Clip, prm *engine.ParamSpec) {
	pType := prm.PluginType
	if pType == "" {
		pType = prm.PluginAex
	}

	switch pType {
	case "button":
		ui.Row().Style(s.Width(s.Fill), s.Height(28), s.Align(s.Center), s.Justify(s.End)).Children(func() {
			components.FluentCommandButton(nil, prm.Label, components.ButtonNeutral, func() {
				st.TriggerPluginButton(clip.ID, prm.PluginIndex)
			})
		})

	case "checkbox":
		curOn := engine.EvalParam(prm, st.FrameSig.Peek()-clip.StartFrame) >= 0.5
		swSig := ui.NewSignal(curOn)
		swFirst := true
		ui.Watch(swSig.Get, func(on, prev bool) {
			if swFirst {
				swFirst = false
				return
			}
			if on == prev {
				return
			}
			v := 0.0
			if on {
				v = 1.0
			}
			st.Project.Lock()
			writeClipParamLocked(prm, max(0, st.FrameSig.Peek()-clip.StartFrame), v)
			st.Project.Unlock()
			st.MarkDirty()
		})

		ui.Row().Style(s.Width(s.Fill), s.Height(28), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(theme.Space2)).Children(func() {
			renderParamKeyLabel(st, clip, prm)
			ui.Switch(swSig, "").Label(prm.Label)
		})

	case "popup":
		opts := prm.Options
		if len(opts) == 0 {
			renderClipParamScrub(st, clip, prm)
			return
		}
		curIdx := int(math.Round(engine.EvalParam(prm, st.FrameSig.Peek()-clip.StartFrame)))
		if curIdx < 0 || curIdx >= len(opts) {
			curIdx = 0
		}
		popSig := ui.NewSignal(opts[curIdx])
		ui.Watch(popSig.Get, func(lbl, prev string) {
			if prev == "" || lbl == prev {
				return
			}
			for oi, o := range opts {
				if o == lbl {
					st.Project.Lock()
					writeClipParamLocked(prm, max(0, st.FrameSig.Peek()-clip.StartFrame), float64(oi))
					st.Project.Unlock()
					st.MarkDirty()
					return
				}
			}
		})

		ui.Row().Style(s.Width(s.Fill), s.Height(28), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(theme.Space2)).Children(func() {
			renderParamKeyLabel(st, clip, prm)
			ui.Select(popSig, opts).Label(prm.Label).Style(s.Width(134))
		})

	default: // slider / angle / float / int
		renderClipParamScrub(st, clip, prm)
	}
}

// renderParamKeyLabel renders [Stopwatch] [Label] for keyframeable checkbox/popup plugin rows.
func renderParamKeyLabel(st *StudioState, clip *engine.Clip, prm *engine.ParamSpec) {
	ui.Row().Style(s.Align(s.Center), s.Gap(theme.Space1), s.Grow(1), s.MinWidth(0)).Children(func() {
		ui.ButtonBase().Style(
			s.Size(18, 18),
			s.Radius(theme.RadiusXS),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Cursor(s.CursorPointer),
			s.Hover(s.Background(theme.ColorSubtleHover)),
		).Tooltip("Toggle Keyframe").OnClick(func() {
			st.ToggleKeyframe(clip.ID, prm.Key, st.FrameSig.Peek())
			st.CurveParamKeySig.Set(prm.Key)
		}).Children(func() {
			ui.Icon(theme.IconStopwatch).Style(
				s.Size(12, 12),
				s.TextColor(func() s.Color {
					_ = st.ParamRevSig.Get()
					if len(prm.Keyframes) > 0 {
						return theme.ColorAccent
					}
					return theme.ColorTextMuted
				}),
			)
		})
		ui.Text(prm.Label).Style(
			s.Font(theme.FontSans),
			s.FontSize(theme.TextSM),
			s.TextColor(func() s.Color {
				_ = st.ParamRevSig.Get()
				if len(prm.Keyframes) > 0 {
					return theme.ColorTextPrimary
				}
				return theme.ColorTextSecondary
			}),
			s.NoWrap(true),
		)
	})
}

func renderTextInspectorSection(st *StudioState, clip *engine.Clip) {
	st.Project.Lock()
	if clip.Text == nil {
		txt := clip.TextContent
		if txt == "" {
			txt = clip.Name
		}
		clip.Text = engine.DefaultTextProps(txt)
	}
	tp := clip.Text
	st.Project.Unlock()

	contentSig := ui.NewSignal(tp.Content)
	fontSig := ui.NewSignal(tp.FontFamily)
	alignSig := ui.NewSignal(tp.Align)

	ui.Watch(fontSig.Get, func(v, prev string) {
		if prev == "" || v == prev {
			return
		}
		st.Project.Lock()
		tp.FontFamily = v
		st.Project.Unlock()
		st.MarkDirty()
	})
	ui.Watch(alignSig.Get, func(v, prev string) {
		if prev == "" || v == prev {
			return
		}
		st.Project.Lock()
		tp.Align = v
		st.Project.Unlock()
		st.MarkDirty()
	})

	ui.Column().Style(s.Width(s.Fill), s.Gap(theme.Space1+2)).Children(func() {
		inspectorSectionTitle(st.TPeek("ins.typography"))

		ti := ui.TextInput(contentSig)
		ti.Placeholder(st.TPeek("ins.text_ph"))
		ti.Style(
			s.Width(s.Fill),
			s.Height(28),
			s.PaddingX(theme.Space2),
			s.Background(theme.ColorControl),
			s.BorderWidth(theme.BorderHairline),
			s.BorderColor(theme.ColorBorderStrong),
			s.Radius(theme.RadiusXS),
			s.Font(theme.FontSans),
			s.FontSize(theme.TextSM),
			s.TextColor(theme.ColorTextPrimary),
		)
		ti.OnChange(func() {
			val := contentSig.Peek()
			st.Project.Lock()
			tp.Content = val
			clip.TextContent = val
			st.Project.Unlock()
			st.MarkDirty()
		})

		inspectorSelectRow(st.TPeek("ins.font"), fontSig, engine.AvailableFontFamilies)

		ui.Row().Style(s.Width(s.Fill), s.Height(28), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Text(st.TPeek("ins.align")).Style(s.FontSize(theme.TextSM), s.TextColor(theme.ColorTextSecondary))
			ui.Row().Style(s.Gap(theme.Space1)).Children(func() {
				opts := []struct{ lbl, val string }{
					{st.TPeek("ins.align_left"), "left"},
					{st.TPeek("ins.align_center"), "center"},
					{st.TPeek("ins.align_right"), "right"},
				}
				for _, opt := range opts {
					o := opt
					ui.ButtonBase().Style(
						s.Width(42), s.Height(22), s.Radius(theme.RadiusXS),
						s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
						s.Background(func() s.Color {
							if alignSig.Get() == o.val {
								return theme.ColorAccentMuted
							}
							return theme.ColorControl
						}),
					).OnClick(func() { alignSig.Set(o.val) }).Children(func() {
						ui.Text(o.lbl).Style(s.FontSize(theme.TextXS), s.TextColor(func() s.Color {
							if alignSig.Get() == o.val {
								return theme.ColorAccent
							}
							return theme.ColorTextPrimary
						}))
					})
				}
			})
		})

		renderKeyframeableMainColor(st, clip, st.TPeek("ins.fill_color"))
		renderColorPicker(st, st.TPeek("ins.stroke_color"),
			func() (float64, float64, float64) { return tp.StrokeR, tp.StrokeG, tp.StrokeB },
			func(r, g, b float64) {
				st.Project.Lock()
				tp.StrokeR, tp.StrokeG, tp.StrokeB = r, g, b
				st.Project.Unlock()
				st.MarkDirty()
			})

		keyframeableClipScrub(st, clip, "font_size", "Font Size", "px", tp.FontSize, 52, 8, 240, 1, func(v float64) { tp.FontSize = v })
		keyframeableClipScrub(st, clip, "tracking", "Tracking", "px", tp.Tracking, 2, -20, 60, 0.5, func(v float64) { tp.Tracking = v })
		keyframeableClipScrub(st, clip, "line_height", "Line Height", "×", tp.LineHeight, 1.25, 0.7, 3.0, 0.05, func(v float64) { tp.LineHeight = v })
		keyframeableClipScrub(st, clip, "stroke_width", "Stroke Width", "px", tp.StrokeWidth, 2, 0, 14, 0.5, func(v float64) { tp.StrokeWidth = v })
		keyframeableClipScrub(st, clip, "reveal", "Typewriter", "%", tp.Reveal*100, 100, 0, 100, 1, func(v float64) { tp.Reveal = v / 100.0 })
		keyframeableClipScrub(st, clip, "wave_amp", "Wave", "px", tp.WaveAmp, 0, 0, 40, 0.5, func(v float64) { tp.WaveAmp = v })
	})
}

func shapeKindLabel(k string) string {
	switch k {
	case "rect":
		return "Rounded Rect"
	case "polygon":
		return "Polygon"
	case "star":
		return "Star"
	case "crosshair":
		return "Crosshair"
	default:
		return "Ring / Circle"
	}
}

func shapeKindFromLabel(lbl string) string {
	switch lbl {
	case "Rounded Rect":
		return "rect"
	case "Polygon":
		return "polygon"
	case "Star":
		return "star"
	case "Crosshair":
		return "crosshair"
	default:
		return "ring"
	}
}

func renderShapeInspectorSection(st *StudioState, clip *engine.Clip) {
	st.Project.Lock()
	if clip.Shape == nil {
		clip.Shape = engine.DefaultShapeProps("ring")
	}
	sp := clip.Shape
	st.Project.Unlock()

	kindSig := ui.NewSignal(shapeKindLabel(sp.Kind))
	fillSig := ui.NewSignal(sp.FillEnabled)
	strokeSig := ui.NewSignal(sp.StrokeEnabled)

	ui.Watch(kindSig.Get, func(lbl, prev string) {
		if prev == "" || lbl == prev {
			return
		}
		st.Project.Lock()
		sp.Kind = shapeKindFromLabel(lbl)
		st.Project.Unlock()
		st.MarkDirty()
	})
	fillFirst := true
	ui.Watch(fillSig.Get, func(on, prev bool) {
		if fillFirst {
			fillFirst = false
			return
		}
		if on == prev {
			return
		}
		st.Project.Lock()
		sp.FillEnabled = on
		st.Project.Unlock()
		st.MarkDirty()
	})
	strokeFirst := true
	ui.Watch(strokeSig.Get, func(on, prev bool) {
		if strokeFirst {
			strokeFirst = false
			return
		}
		if on == prev {
			return
		}
		st.Project.Lock()
		sp.StrokeEnabled = on
		st.Project.Unlock()
		st.MarkDirty()
	})

	ui.Column().Style(s.Width(s.Fill), s.Gap(theme.Space1+2)).Children(func() {
		inspectorSectionTitle(st.TPeek("ins.vector_shape"))

		inspectorSelectRow(st.TPeek("ins.geometry"), kindSig, []string{"Ring / Circle", "Rounded Rect", "Polygon", "Star", "Crosshair"})

		ui.Row().Style(s.Width(s.Fill), s.Height(26), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Text(st.TPeek("ins.fill")).Style(s.FontSize(theme.TextSM), s.TextColor(theme.ColorTextSecondary))
			ui.Switch(fillSig, "").Label("Fill")
		})
		renderKeyframeableMainColor(st, clip, st.TPeek("ins.fill_color"))

		ui.Row().Style(s.Width(s.Fill), s.Height(26), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Text(st.TPeek("ins.stroke")).Style(s.FontSize(theme.TextSM), s.TextColor(theme.ColorTextSecondary))
			ui.Switch(strokeSig, "").Label("Stroke")
		})
		renderColorPicker(st, st.TPeek("ins.stroke_color"),
			func() (float64, float64, float64) { return sp.StrokeR, sp.StrokeG, sp.StrokeB },
			func(r, g, b float64) {
				st.Project.Lock()
				sp.StrokeR, sp.StrokeG, sp.StrokeB = r, g, b
				st.Project.Unlock()
				st.MarkDirty()
			})

		keyframeableClipScrub(st, clip, "stroke_width", "Stroke Width", "px", sp.StrokeWidth, 6, 1, 48, 0.5, func(v float64) { sp.StrokeWidth = v })
		keyframeableClipScrub(st, clip, "corner_radius", "Corner Radius", "", sp.CornerRadius, 0.15, 0, 1, 0.02, func(v float64) { sp.CornerRadius = v })
		keyframeableClipScrub(st, clip, "points", "Points", "", float64(sp.Points), 5, 3, 16, 1, func(v float64) { sp.Points = max(3, int(v+0.5)) })
		keyframeableClipScrub(st, clip, "inner_ratio", "Inner Ratio", "", sp.InnerRatio, 0.45, 0.15, 0.95, 0.02, func(v float64) { sp.InnerRatio = v })

		inspectorSubGroupTitle(st.TPeek("ins.trim_paths"))
		keyframeableClipScrub(st, clip, "trim_start", "Start", "%", sp.TrimStart, 0, 0, 100, 1, func(v float64) { sp.TrimStart = v })
		keyframeableClipScrub(st, clip, "trim_end", "End", "%", sp.TrimEnd, 100, 0, 100, 1, func(v float64) { sp.TrimEnd = v })
		keyframeableClipScrub(st, clip, "trim_offset", "Offset", "°", sp.TrimOffset, 0, -360, 360, 2, func(v float64) { sp.TrimOffset = v })
	})
}

func renderSolidInspectorSection(st *StudioState, clip *engine.Clip) {
	modeLabel := func(m string) string {
		switch m {
		case "solid":
			return "Flat"
		case "linear":
			return "Linear"
		default:
			return "Radial"
		}
	}
	modeFromLabel := func(l string) string {
		switch l {
		case "Flat":
			return "solid"
		case "Linear":
			return "linear"
		default:
			return "radial"
		}
	}
	gradSig := ui.NewSignal(modeLabel(clip.GradientMode))
	ui.Watch(gradSig.Get, func(lbl, prev string) {
		if prev == "" || lbl == prev {
			return
		}
		st.Project.Lock()
		clip.GradientMode = modeFromLabel(lbl)
		st.Project.Unlock()
		st.MarkDirty()
	})

	ui.Column().Style(s.Width(s.Fill), s.Gap(theme.Space1+2)).Children(func() {
		inspectorSectionTitle(st.TPeek("ins.solid"))
		inspectorSelectRow(st.TPeek("ins.gradient"), gradSig, []string{"Flat", "Radial", "Linear"})
		renderKeyframeableMainColor(st, clip, st.TPeek("ins.fill_color"))
	})
}

func renderMediaInspectorSection(st *StudioState, clip *engine.Clip) {
	fitSig := ui.NewSignal(func() string {
		switch clip.MediaFit {
		case "cover":
			return "Cover"
		case "original":
			return "Original"
		default:
			return "Contain"
		}
	}())
	ui.Watch(fitSig.Get, func(lbl, prev string) {
		if prev == "" || lbl == prev {
			return
		}
		st.Project.Lock()
		switch lbl {
		case "Cover":
			clip.MediaFit = "cover"
		case "Original":
			clip.MediaFit = "original"
		default:
			clip.MediaFit = "contain"
		}
		st.Project.Unlock()
		st.MarkDirty()
	})

	ui.Column().Style(s.Width(s.Fill), s.Gap(theme.Space1+2)).Children(func() {
		inspectorSectionTitle(st.TPeek("ins.media_fit"))
		if clip.AssetID != "" {
			st.Project.RLock()
			asset := st.Project.MediaByID(clip.AssetID)
			st.Project.RUnlock()
			if asset != nil {
				ui.Text(fmt.Sprintf("%s · %d×%d", asset.Name, asset.Width, asset.Height)).Style(
					theme.StyleMonoTabular, s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextMuted), s.NoWrap(true),
				)
			}
		}
		inspectorSelectRow(st.TPeek("ins.fit_mode"), fitSig, []string{"Contain", "Cover", "Original"})
	})
}

func renderFilterInspectorSection(st *StudioState, clip *engine.Clip) {
	filterNames := []string{"Chromatic Aberration", "Raster Wave", "Radial Zoom", "Edge Blur", "Vignette"}
	curIdx := 0
	if p := clip.Param("param_b"); p != nil {
		curIdx = int(p.Value + 0.5)
	}
	if curIdx < 0 || curIdx >= len(filterNames) {
		curIdx = 0
	}
	fSig := ui.NewSignal(filterNames[curIdx])
	ui.Watch(fSig.Get, func(lbl, prev string) {
		if prev == "" || lbl == prev {
			return
		}
		for i, n := range filterNames {
			if n == lbl {
				st.Project.Lock()
				if p := clip.Param("param_b"); p != nil {
					p.Value = float64(i)
				}
				st.Project.Unlock()
				st.MarkDirty()
				return
			}
		}
	})
	ui.Column().Style(s.Width(s.Fill), s.Gap(theme.Space1+2)).Children(func() {
		inspectorSectionTitle(st.TPeek("ins.filter"))
		inspectorSelectRow(st.TPeek("ins.filter_type"), fSig, filterNames)
	})
}

func renderGroupInspectorSection(st *StudioState, clip *engine.Clip) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(theme.Space1+2)).Children(func() {
		inspectorSectionTitle(st.TPeek("ins.group_ctrl"))
		components.ScrubbableInput(components.ScrubbableProps{
			Label: st.TPeek("ins.target_range"), Default: 0, Min: 0, Max: 32, Step: 1,
			Read: func() float64 {
				_ = st.ParamRevSig.Get()
				return float64(clip.TargetRange)
			},
			OnChange: func(v float64) {
				st.Project.Lock()
				clip.TargetRange = max(0, int(v+0.5))
				st.Project.Unlock()
				st.MarkDirty()
			},
		})
	})
}

func renderScriptInspectorSection(st *StudioState, clip *engine.Clip) {
	codeSig := ui.NewSignal(clip.ScriptCode)
	ui.Column().Style(s.Width(s.Fill), s.Gap(theme.Space1+2)).Children(func() {
		inspectorSectionTitle(st.TPeek("ins.script"))
		ti := ui.TextInput(codeSig)
		ti.Placeholder("obj.ox = math.sin(obj.time * 2) * 0.25")
		ti.Style(
			s.Width(s.Fill),
			s.Height(58),
			s.Padding(theme.Space2),
			s.Background(theme.ColorControl),
			s.BorderWidth(theme.BorderHairline),
			s.BorderColor(theme.ColorBorderStrong),
			s.Radius(theme.RadiusXS),
			theme.StyleMonoTabular,
			s.FontSize(theme.TextXS),
			s.TextColor(theme.ColorTextPrimary),
		)
		ti.OnChange(func() {
			src := codeSig.Peek()
			meta := script.ParseAviUtlScript(clip.Name, src)
			st.Project.Lock()
			clip.ScriptCode = src
			if len(meta.Params) > 0 {
				for _, mp := range meta.Params {
					if clip.Param(mp.Key) == nil {
						clip.Params = append(clip.Params, mp)
					}
				}
			}
			st.Project.Unlock()
			st.MarkDirty()
		})
	})
}

// renderNodeOnlyInspector renders a pro Inspector for pure Patch Operator Nodes
// (LFO, BeatClock, Noise1D, MathOp, RangeMap, Smooth, Constant, VectorRepeat, VectorTransform,
// ColorGrade, Blur, Glow, Kaleidoscope, Displace, Pixelate).
func renderNodeOnlyInspector(st *StudioState, nd *engine.Node) {
	activeSig := ui.NewSignal(!nd.Bypassed)
	activeFirst := true
	ui.Watch(activeSig.Get, func(on, prev bool) {
		if activeFirst {
			activeFirst = false
			return
		}
		if on == prev {
			return
		}
		st.Project.Lock()
		nd.Bypassed = !on
		st.Project.Unlock()
		st.GraphRevSig.Update(func(v int) int { return v + 1 })
		st.MarkDirty()
	})

	ui.Column().Style(
		s.Width(s.Fill),
		s.Padding(theme.Space3, theme.Space3+2),
		s.Gap(theme.Space2+2),
	).Children(func() {
		// Node Header
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(theme.Space2)).Children(func() {
			ui.Column().Style(s.Gap(3), s.Grow(1), s.MinWidth(0)).Children(func() {
				ui.Box().Style(
					s.Padding(1, 5),
					s.Background(theme.ColorSocketVector.Alpha(0.18)),
					s.Radius(3),
				).Children(func() {
					ui.Text("OPERATOR · " + string(nd.Kind)).Style(
						theme.StyleMonoTabular,
						s.FontSize(9.5),
						s.FontWeight(theme.WeightSemi),
						s.TextColor(theme.ColorSocketVector),
						s.NoWrap(true),
					)
				})
				ui.Text(nd.Title).Style(
					s.FontSize(theme.TextSubtitle),
					s.FontWeight(theme.WeightSemi),
					s.TextColor(theme.ColorTextPrimary),
					s.NoWrap(true),
				)
			})
			ui.Switch(activeSig, "").Label("Active")
		})

		// Live Signal Readout for Signal Operators
		if nd.IsSignalOperator() {
			ui.Row().Style(
				s.Width(s.Fill),
				s.Height(28),
				s.PaddingX(theme.Space2+2),
				s.Background(theme.ColorPanelElevated),
				s.Radius(theme.RadiusXS),
				s.Align(s.Center),
				s.Justify(s.SpaceBetween),
			).Children(func() {
				ui.Text(func() string { return st.T("ins.node_signal") }).Style(s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextSecondary))
				ui.Text(func() string {
					_ = st.FrameSig.Get()
					_ = st.ParamRevSig.Get()
					return fmt.Sprintf("%+.3f", nd.LiveValue)
				}).Style(theme.StyleMonoTabular, s.FontSize(theme.TextSM), s.FontWeight(theme.WeightSemi), s.TextColor(theme.ColorAccent))
			})
		}

		// Dedicated Waveform selector for LFO
		if nd.Kind == engine.NodeLFO {
			waves := []string{"Sine", "Triangle", "Sawtooth", "Square"}
			curW := 0
			if wp := nd.Param("wave"); wp != nil {
				curW = int(wp.Value + 0.5)
			}
			if curW < 0 || curW >= len(waves) {
				curW = 0
			}
			wSig := ui.NewSignal(waves[curW])
			ui.Watch(wSig.Get, func(lbl, prev string) {
				if prev == "" || lbl == prev {
					return
				}
				for i, w := range waves {
					if w == lbl {
						st.Project.Lock()
						if wp := nd.Param("wave"); wp != nil {
							wp.Value = float64(i)
						}
						st.Project.Unlock()
						st.MarkDirty()
						return
					}
				}
			})
			inspectorSelectRow(st.TPeek("ins.node_wave"), wSig, waves)
		}

		// Dedicated Operation selector for Math Op
		if nd.Kind == engine.NodeMathOp {
			ops := []string{"Add (A + B)", "Multiply (A × B)", "Difference (A − B)"}
			curM := 0
			if mp := nd.Param("mode"); mp != nil {
				curM = int(mp.Value + 0.5)
			}
			if curM < 0 || curM >= len(ops) {
				curM = 0
			}
			mSig := ui.NewSignal(ops[curM])
			ui.Watch(mSig.Get, func(lbl, prev string) {
				if prev == "" || lbl == prev {
					return
				}
				for i, o := range ops {
					if o == lbl {
						st.Project.Lock()
						if mp := nd.Param("mode"); mp != nil {
							mp.Value = float64(i)
						}
						st.Project.Unlock()
						st.MarkDirty()
						return
					}
				}
			})
			inspectorSelectRow(st.TPeek("ins.node_op"), mSig, ops)
		}

		ui.Divider()

		inspectorSectionTitle(st.TPeek("ins.node_params"))
		ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
			for i := range nd.Params {
				p := &nd.Params[i]
				if (nd.Kind == engine.NodeLFO && p.Key == "wave") || (nd.Kind == engine.NodeMathOp && p.Key == "mode") {
					continue
				}
				prm := p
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
						st.ToggleNodeKeyframe(nd.ID, prm.Key, st.FrameSig.Peek())
						st.CurveParamKeySig.Set(prm.Key)
					},
					OnPrevKey: func() { st.JumpKeyframe("", nd.ID, prm.Key, false) },
					OnNextKey: func() { st.JumpKeyframe("", nd.ID, prm.Key, true) },
					Expr: func() string {
						_ = st.ParamRevSig.Get()
						return prm.Expression
					},
					OnSetExpr: func(expr string) {
						_ = st.SetParamExpression("", nd.ID, prm.Key, expr)
					},
					Read: func() float64 {
						f := st.FrameSig.Get()
						_ = st.ParamRevSig.Get()
						return engine.EvalParam(prm, f)
					},
					OnDragStart: st.BeginInteractiveDrag,
					OnChange: func(nextVal float64) {
						st.SetNodeParamAtFrame(prm, nextVal, st.interactiveDragging.Load())
					},
					OnDragEnd: st.EndInteractiveDrag,
				})
			}
		})

		ui.Divider()

		ui.Row().Style(s.Width(s.Fill), s.Gap(theme.Space2)).Children(func() {
			components.FluentCommandButton(nil, func() string { return st.T("patch.bypass") }, components.ButtonNeutral, func() {
				st.ToggleNodeBypass(nd.ID)
			})
			components.FluentCommandButton(nil, func() string { return st.T("ins.node_delete") }, components.ButtonSubtle, func() {
				st.InspectNodeOnlySig.Set("")
				st.DeleteNode(nd.ID)
			})
		})
	})
}
