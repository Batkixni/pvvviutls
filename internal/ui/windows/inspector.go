package windows

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"avvvi/internal/engine"
	"avvvi/internal/ipc"
	"avvvi/internal/ui/components"
	"avvvi/internal/ui/theme"
)

// renderInspectorWindow builds the Windows 11 Fluent Property Inspector.
func renderInspectorWindow(st *StudioState, win func() *mygo.Window) {
	bindAEPRShortcuts(st, WinInspector)

	vibrant := theme.ApplyFluentBackdrop()

	ui.Column().Style(theme.StyleWindowContainer(vibrant)).Children(func() {
		components.FluentWindowTitleBar(
			win, theme.IconSliders, st.TPeek("win.inspector"),
			func() string {
				_ = st.PinnedRevSig.Get()
				if n := len(st.PinnedClipIDs); n > 0 {
					return fmt.Sprintf("— %d %s", n, st.T("ins.pinned"))
				}
				return ""
			},
			false,
			st.InspectorTopSig,
			func() { st.TogglePaletteFor(WinInspector) },
			func() { st.Manager.SetVisible(WinInspector, false) },
		)

		ui.Divider()

		renderInspectorBody(st)

		components.CommandPaletteOverlay(
			func() bool { return st.PaletteWinSig.Get() == WinInspector },
			st.ClosePalette,
			st.PaletteQuerySig,
			func() string { return st.T("pal.placeholder") },
			func() string { return st.T("pal.empty") },
			st.BuildCommands,
		)
	})
}

// renderInspectorBody renders the scrollable property inspector columns (shared by Multi-Window & Docked mode).
func renderInspectorBody(st *StudioState) {
	ui.ScrollView().Style(
		theme.StyleFill,
		s.Grow(1),
		s.MinWidth(0),
		s.Overflow(s.Scroll),
	).Children(func() {
		ui.Dynamic(func() {
			liveNodeID := ""
			if st.SelectedLiveNodeSig != nil {
				liveNodeID = st.SelectedLiveNodeSig.Get()
			}
			nodeOnlyID := st.InspectNodeOnlySig.Get()
			activeID := st.SelectedClipSig.Get()
			_ = st.PinnedRevSig.Get()
			_ = st.GraphRevSig.Get()
			_ = st.EffectsRevSig.Get()
			_ = st.PluginRevSig.Get()
			_ = st.LangSig.Get()

			if liveNodeID != "" && st.LiveGraph != nil {
				if lnd := st.LiveGraph.NodeByID(liveNodeID); lnd != nil {
					renderLiveNodeInspector(st, lnd)
					return
				}
			}

			if nodeOnlyID != "" {
				st.Project.RLock()
				var nd *engine.Node
				if st.Project.Scene != nil && st.Project.Scene.Graph != nil {
					nd = st.Project.Scene.Graph.NodeByID(nodeOnlyID)
				}
				st.Project.RUnlock()
				if nd != nil {
					renderNodeOnlyInspector(st, nd)
					return
				}
			}

			clipIDs := make([]string, 0, 1+len(st.PinnedClipIDs))
			if activeID != "" {
				clipIDs = append(clipIDs, activeID)
			}
			for _, pid := range st.PinnedClipIDs {
				if pid != activeID {
					clipIDs = append(clipIDs, pid)
				}
			}

			if len(clipIDs) == 0 {
				ui.Box().Style(
					theme.StyleFill,
					s.Align(s.Center),
					s.Justify(s.Center),
					s.Padding(theme.Space6),
				).Children(func() {
					ui.Text(st.TPeek("ins.empty")).Style(
						s.FontSize(theme.TextSM),
						s.TextColor(theme.ColorTextMuted),
					)
				})
				return
			}

			multi := len(clipIDs) > 1
			rowStyle := []s.Attr{s.Width(s.Fill), s.MinWidth(0), s.Align(s.Start)}
			if !multi {
				rowStyle = append(rowStyle, s.Overflow(s.Clip))
			}
			ui.Row().Style(rowStyle...).Children(func() {
				for idx, cid := range clipIDs {
					st.Project.RLock()
					clip := st.Project.ClipByID(cid)
					st.Project.RUnlock()
					if clip == nil {
						continue
					}
					if idx > 0 {
						ui.Box().Style(s.Width(1), s.Height(s.Fill), s.Background(theme.ColorBorder))
					}
					renderInspectorColumn(st, clip, multi)
				}
			})
		})
	})
}

func blendLabel(m engine.BlendMode) string {
	switch m {
	case engine.BlendAdd:
		return "Add"
	case engine.BlendScreen:
		return "Screen"
	case engine.BlendMultiply:
		return "Multiply"
	default:
		return "Normal"
	}
}

func blendFromLabel(lbl string) engine.BlendMode {
	switch lbl {
	case "Add":
		return engine.BlendAdd
	case "Screen":
		return engine.BlendScreen
	case "Multiply":
		return engine.BlendMultiply
	default:
		return engine.BlendNormal
	}
}

func clipKindBadge(clip *engine.Clip) (string, s.Color) {
	switch clip.Kind {
	case engine.ClipKindText:
		return "VECTOR TEXT", theme.ColorSocketVector
	case engine.ClipKindShape:
		return "VECTOR SHAPE", theme.ColorSocketVector
	case engine.ClipKindPlugin:
		if strings.HasSuffix(strings.ToLower(clip.PluginPath), ".ofx") || clip.PluginHelper == string(ipc.HelperOFX) {
			return "OFX PLUGIN", theme.ColorAccent
		}
		return "AEX PLUGIN", theme.ColorAccent
	case engine.ClipKindSolid:
		return "SOLID", theme.ColorTextSecondary
	case engine.ClipKindMedia:
		return "MEDIA", theme.ColorHealthyLED
	case engine.ClipKindAdjustment:
		return "ADJUSTMENT", theme.ColorSocketRGBA
	case engine.ClipKindFilter:
		return "FILTER", theme.ColorSocketRGBA
	case engine.ClipKindCamera:
		return "2.5D CAMERA", s.Hex("#38BDF8")
	case engine.ClipKindGroup:
		return "GROUP", s.Hex("#FB923C")
	case engine.ClipKindScript:
		return "SCRIPT", theme.ColorSocketFloat
	default:
		return strings.ToUpper(string(clip.Kind)), theme.ColorTextSecondary
	}
}

func renderCompactIntChip(st *StudioState, label string, read func() int, onChange func(int), minV, maxV int) {
	var dragging bool
	var startX float32
	var origV int

	ui.Row().Style(
		s.Grow(1),
		s.Height(25),
		s.PaddingX(theme.Space2),
		s.Gap(theme.Space1),
		s.Background(theme.ColorControl),
		s.BorderWidth(theme.BorderHairline),
		s.BorderColor(theme.ColorBorder),
		s.Radius(theme.RadiusXS),
		s.Align(s.Center),
		s.Justify(s.SpaceBetween),
		s.Cursor(s.CursorResizeEW),
		s.Hover(s.Background(theme.ColorControlHover), s.BorderColor(theme.ColorBorderStrong)),
	).OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button != 0 {
				return
			}
			st.BeginInteractiveDrag()
			dragging = true
			startX = ev.Window.X
			origV = read()
		case ui.PointerMove:
			if !dragging {
				return
			}
			next := origV + int(float64(ev.Window.X-startX)*0.5)
			if next < minV {
				next = minV
			}
			if next > maxV {
				next = maxV
			}
			onChange(next)
		case ui.PointerRelease, ui.PointerCancel:
			if dragging {
				dragging = false
				st.EndInteractiveDrag()
			}
		}
	}).Children(func() {
		ui.Text(label).Style(s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextMuted), s.NoWrap(true))
		ui.Text(func() string {
			_ = st.ParamRevSig.Get()
			return fmt.Sprintf("%df", read())
		}).Style(theme.StyleMonoTabular, s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextPrimary), s.NoWrap(true))
	})
}

func renderInspectorColumn(st *StudioState, clip *engine.Clip, multi bool) {
	enabledSig := ui.NewSignal(clip.Enabled)
	enabledFirst := true
	ui.Watch(enabledSig.Get, func(on, prev bool) {
		if enabledFirst {
			enabledFirst = false
			return
		}
		if on == prev {
			return
		}
		st.Project.Lock()
		clip.Enabled = on
		st.Project.Unlock()
		st.MarkDirty()
	})

	blendSig := ui.NewSignal(blendLabel(clip.Blend))
	blendFirst := true
	ui.Watch(blendSig.Get, func(lbl, prev string) {
		if blendFirst {
			blendFirst = false
			return
		}
		if lbl == prev {
			return
		}
		setClipBlend(st, clip, blendFromLabel(lbl))
	})

	widthAttr := s.Width(s.Fill)
	if multi {
		widthAttr = s.Width(theme.InspectorColWidth)
	}

	badgeText, badgeCol := clipKindBadge(clip)

	ui.Column().Style(
		widthAttr,
		s.MinWidth(0),
		s.Overflow(s.Clip),
		s.Padding(theme.Space3, theme.Space3+2),
		s.Gap(theme.Space2+2),
	).Children(func() {
		// 1. Clean Layer Identity Header
		ui.Row().Style(
			s.Width(s.Fill),
			s.Align(s.Center),
			s.Justify(s.SpaceBetween),
			s.Gap(theme.Space2),
		).Children(func() {
			ui.Column().Style(s.Gap(3), s.Grow(1), s.MinWidth(0)).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(theme.Space1+2)).Children(func() {
					ui.Box().Style(
						s.Padding(1, 5),
						s.Background(badgeCol.Alpha(0.16)),
						s.Radius(3),
					).Children(func() {
						ui.Text(badgeText).Style(
							theme.StyleMonoTabular,
							s.FontSize(9.5),
							s.FontWeight(theme.WeightSemi),
							s.TextColor(badgeCol),
							s.NoWrap(true),
						)
					})
					ui.Text(func() string {
						_ = st.ParamRevSig.Get()
						return fmt.Sprintf("%d–%df", clip.StartFrame, clip.EndFrame())
					}).Style(
						theme.StyleMonoTabular,
						s.FontSize(10),
						s.TextColor(theme.ColorTextMuted),
						s.NoWrap(true),
					)
				})
				ui.Text(clip.Name).Style(
					s.FontSize(theme.TextSubtitle),
					s.FontWeight(theme.WeightSemi),
					s.TextColor(theme.ColorTextPrimary),
					s.NoWrap(true),
				)
			})

			ui.Row().Style(s.Align(s.Center), s.Gap(theme.Space1)).Children(func() {
				// Independent Per-Layer 3D Toggle (2.5D/3D spatial layout!)
				ui.ButtonBase().Style(
					s.Height(22), s.PaddingX(6), s.Radius(theme.RadiusXS),
					s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
					s.Background(func() s.Color {
						_ = st.ParamRevSig.Get()
						if clip.Is3D {
							return theme.ColorAccentMuted
						}
						return theme.ColorControl
					}),
					s.Hover(s.Background(theme.ColorControlHover)),
				).Tooltip("Toggle 3D Layer").OnClick(func() {
					st.ToggleClip3D(clip.ID)
				}).Children(func() {
					ui.Text("3D").Style(theme.StyleMonoTabular, s.FontSize(10), s.FontWeight(theme.WeightSemi), s.TextColor(func() s.Color {
						_ = st.ParamRevSig.Get()
						if clip.Is3D {
							return theme.ColorAccent
						}
						return theme.ColorTextMuted
					}))
				})

				// Independent Per-Layer Motion Blur Toggle
				ui.ButtonBase().Style(
					s.Height(22), s.PaddingX(6), s.Radius(theme.RadiusXS),
					s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
					s.Background(func() s.Color {
						_ = st.ParamRevSig.Get()
						if clip.MotionBlur {
							return theme.ColorAccentMuted
						}
						return theme.ColorControl
					}),
					s.Hover(s.Background(theme.ColorControlHover)),
				).Tooltip("Toggle Motion Blur for Layer").OnClick(func() {
					st.ToggleClipMotionBlur(clip.ID)
				}).Children(func() {
					ui.Text("MB").Style(theme.StyleMonoTabular, s.FontSize(10), s.FontWeight(theme.WeightSemi), s.TextColor(func() s.Color {
						_ = st.ParamRevSig.Get()
						if clip.MotionBlur {
							return theme.ColorAccent
						}
						return theme.ColorTextMuted
					}))
				})

				components.FluentIconButton(theme.IconPin, "Pin for side-by-side comparison", func() bool {
					_ = st.PinnedRevSig.Get()
					return st.IsPinned(clip.ID)
				}, func() {
					st.TogglePinClip(clip.ID)
				})
				ui.Switch(enabledSig, "").Label("Enable")
			})
		})

		// 2. Compact Timing & Blend Row (Blend dropdown + Start/Duration side-by-side chips)
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(theme.Space1+2)).Children(func() {
			ui.Text(func() string { return st.T("ins.blend_mode") }).Style(
				s.FontSize(theme.TextXS),
				s.TextColor(theme.ColorTextMuted),
				s.NoWrap(true),
			)
			ui.Select(blendSig, []string{"Normal", "Add", "Screen", "Multiply"}).
				Label("Blend").
				Style(s.Width(92))

			maxF := max(st.Project.DurationFrames*2, 1200)
			renderCompactIntChip(st, "In", func() int {
				st.Project.RLock()
				v := clip.StartFrame
				st.Project.RUnlock()
				return v
			}, func(v int) {
				st.Project.Lock()
				clip.StartFrame = max(0, v)
				st.Project.Unlock()
				st.MarkInteractiveDirty()
			}, 0, maxF)

			renderCompactIntChip(st, "Dur", func() int {
				st.Project.RLock()
				v := clip.Duration
				st.Project.RUnlock()
				return v
			}, func(v int) {
				st.Project.Lock()
				clip.Duration = max(4, v)
				st.Project.Unlock()
				st.MarkInteractiveDirty()
			}, 4, maxF)
		})

		ui.Divider()

		// 3. Dedicated Per-Type Content / Live Plugin Controls
		renderTypeSpecificInspector(st, clip)

		// 3.5 Dedicated 3D Spatial Transform Controls whenever 3D mode is enabled on this layer!
		if clip.Is3D {
			ui.Divider()
			ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
				ui.Text("3D Transform").Style(
					s.FontSize(theme.TextSM),
					s.FontWeight(theme.WeightSemi),
					s.TextColor(s.Hex("#38BDF8")),
				)
				st.Project.Lock()
				pz := clip.EnsureParam("pos_z", "Position Z", "", 0, 0, -2, 2, 0.02)
				rx := clip.EnsureParam("rot_x", "Rotation X", "°", 0, 0, -360, 360, 1)
				ry := clip.EnsureParam("rot_y", "Rotation Y", "°", 0, 0, -360, 360, 1)
				rz := clip.EnsureParam("rotation", "Rotation", "°", 0, 0, -3600, 3600, 1)
				st.Project.Unlock()

				renderClipParamScrub(st, clip, pz)
				renderClipParamScrub(st, clip, rx)
				renderClipParamScrub(st, clip, ry)
				renderClipParamScrubWithLabel(st, clip, rz, "Rotation Z")
			})
		}

		// 4. Transform & Remaining Keyframeable Parameters (skip for Plugin layers that render their own grouped params)
		if clip.Kind != engine.ClipKindPlugin {
			ui.Divider()

			ui.Column().Style(s.Width(s.Fill), s.Gap(theme.Space1)).Children(func() {
				// Section header with 1-click Reset button
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
					ui.ButtonBase().Style(
						s.Height(24),
						s.Align(s.Center),
						s.Gap(theme.Space1),
						s.Cursor(s.CursorPointer),
					).OnClick(func() {
						st.SecParamsOpenSig.Update(func(v bool) bool { return !v })
					}).Children(func() {
						ui.Icon(func() *ui.SVG {
							if st.SecParamsOpenSig.Get() {
								return theme.IconChevronDown
							}
							return theme.IconChevronRight
						}).Style(s.Size(11, 11), s.TextColor(theme.ColorTextMuted))
						ui.Text(func() string { return st.T("ins.transform") }).Style(
							s.FontSize(theme.TextSM),
							s.FontWeight(theme.WeightSemi),
							s.TextColor(theme.ColorAccent),
						)
					})

					components.FluentCommandButton(theme.IconRefresh, func() string { return st.T("ins.reset") }, components.ButtonSubtle, func() {
						st.ResetClipTransform(clip.ID)
					})
				})

				ui.Show(st.SecParamsOpenSig, func() {
					dedicatedKeys := map[string]bool{
						"font_size": true, "tracking": true, "line_height": true, "stroke_width": true,
						"reveal": true, "wave_amp": true, "corner_radius": true, "points": true,
						"inner_ratio": true, "trim_start": true, "trim_end": true, "trim_offset": true,
						"color_r": true, "color_g": true, "color_b": true,
					}
					if clip.Is3D {
						dedicatedKeys["pos_z"] = true
						dedicatedKeys["rot_x"] = true
						dedicatedKeys["rot_y"] = true
						dedicatedKeys["rotation"] = true
					}
					ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
						for i := range clip.Params {
							p := &clip.Params[i]
							if dedicatedKeys[p.Key] {
								continue
							}
							if (clip.Kind == engine.ClipKindShape || clip.Kind == engine.ClipKindText) && (p.Key == "param_a" || p.Key == "param_b") {
								continue
							}
							renderClipParamScrub(st, clip, p)
						}
					})
				}, nil)
			})
		}

		// 5. Stackable Layer Effects (built-in FX + .aex/.ofx plugins) & Stackable Layer Masks!
		renderClipEffectsSection(st, clip)
		renderClipMasksSection(st, clip)
	})
}

// renderClipParamScrub renders a standard Clip ParamSpec with Stopwatch, ‹ › keyframe navigation, and 60Hz interactive drag.
func renderClipParamScrub(st *StudioState, clip *engine.Clip, prm *engine.ParamSpec) {
	renderClipParamScrubWithLabel(st, clip, prm, prm.Label)
}

func renderClipParamScrubWithLabel(st *StudioState, clip *engine.Clip, prm *engine.ParamSpec, label string) {
	components.ScrubbableInput(components.ScrubbableProps{
		Label:   label,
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
			st.ToggleKeyframe(clip.ID, prm.Key, st.FrameSig.Peek())
			st.CurveParamKeySig.Set(prm.Key)
		},
		OnPrevKey: func() { st.JumpKeyframe(clip.ID, "", prm.Key, false) },
		OnNextKey: func() { st.JumpKeyframe(clip.ID, "", prm.Key, true) },
		Expr: func() string {
			_ = st.ParamRevSig.Get()
			return prm.Expression
		},
		OnSetExpr: func(expr string) {
			_ = st.SetParamExpression(clip.ID, "", prm.Key, expr)
		},
		Read: func() float64 {
			f := st.FrameSig.Get()
			_ = st.ParamRevSig.Get()
			return engine.EvalParam(prm, f-clip.StartFrame)
		},
		OnDragStart: st.BeginInteractiveDrag,
		OnChange: func(nextVal float64) {
			st.Project.Lock()
			writeClipParamLocked(prm, max(0, st.FrameSig.Peek()-clip.StartFrame), nextVal)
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

func renderPluginWorkerFooter(st *StudioState, clip *engine.Clip) {
	components.CollapsibleSection(st.TPeek("ins.worker"), st.SecWorkerOpenSig, func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Text(func() string { return st.T("ins.status") }).Style(
				s.FontSize(theme.TextXS),
				s.TextColor(theme.ColorTextMuted),
			)
			ui.Text(func() string {
				_ = st.GraphRevSig.Get()
				if w := st.Supervisor.Worker(clip.NodeID); w != nil {
					ws, _, rc := w.State()
					return fmt.Sprintf("%s (R:%d)", ws.String(), rc)
				}
				return "STOPPED"
			}).Style(
				theme.StyleMonoTabular,
				s.FontSize(theme.TextXS),
				s.FontWeight(theme.WeightSemi),
				s.TextColor(func() s.Color {
					_ = st.GraphRevSig.Get()
					if w := st.Supervisor.Worker(clip.NodeID); w != nil {
						ws, _, _ := w.State()
						switch ws {
						case ipc.StateCrashed:
							return theme.ColorDanger
						case ipc.StateMockHealthy:
							return theme.ColorWarnLED
						default:
							return theme.ColorHealthyLED
						}
					}
					return theme.ColorTextMuted
				}),
			)
		})

		ui.Text(func() string {
			_ = st.GraphRevSig.Get()
			if w := st.Supervisor.Worker(clip.NodeID); w != nil {
				_, errText, _ := w.State()
				if errText != "" {
					return errText
				}
				return fmt.Sprintf("%s · %s", w.Kind, filepath.Base(w.BinaryPath))
			}
			return "aex-helper / ofx-helper"
		}).Style(
			theme.StyleMonoTabular,
			s.FontSize(10),
			s.TextColor(theme.ColorTextMuted),
			s.NoWrap(true),
		)

		ui.Row().Style(s.Width(s.Fill), s.Gap(theme.Space2), s.PaddingTop(theme.Space1)).Children(func() {
			components.FluentCommandButton(theme.IconRefresh, func() string { return st.T("patch.reload_worker") }, components.ButtonNeutral, func() {
				st.ReloadPluginWorker(clip.NodeID)
				if clip.PluginPath != "" {
					_ = st.LoadPluginIntoClip(clip.ID, clip.PluginPath, clip.PluginEffectID)
				}
			})
			components.FluentCommandButton(theme.IconWarning, func() string { return st.T("patch.test_crash") }, components.ButtonSubtle, func() {
				st.SimulatePluginCrash(clip.NodeID)
			})
		})
	})
}

func setClipBlend(st *StudioState, clip *engine.Clip, mode engine.BlendMode) {
	st.Project.Lock()
	clip.Blend = mode
	st.Project.Unlock()
	st.MarkDirty()
}
