package components

import (
	"fmt"
	"math"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"avvvi/internal/ui/theme"
)

// ScrubbableProps configures a compact WinUI 3 NumberBox parameter row with keyframe & expression controls.
type ScrubbableProps struct {
	Label       string
	Unit        string
	Default     float64
	Min         float64
	Max         float64
	Step        float64
	Keyed       bool
	IsKeyed     func() bool
	OnToggleKey func()
	OnPrevKey   func()
	OnNextKey   func()
	Expr        func() string
	OnSetExpr   func(string)
	Read        func() float64
	OnChange    func(float64)
	OnDragStart func()
	OnDragEnd   func()
}

// ScrubbableInput renders a tactile, live-updating WinUI 3 property row:
// [Stopwatch] [fx] Label  |  [‹ › when keyed] [Live 120Hz Scrubbable NumberBox w/ animated range bar]
// Optional expandable AE Expression editor bar directly underneath when expression mode is active!
func ScrubbableInput(props ScrubbableProps) {
	step := props.Step
	if step <= 0 {
		step = 0.01
	}
	decimals := 2
	if step >= 1 {
		decimals = 0
	} else if step >= 0.1 {
		decimals = 1
	}

	dragging := ui.NewSignal(false)
	dragVal := ui.NewSignal(0.0) // Local 120Hz live readout signal so number + fill bar NEVER freeze during drag!
	editing := ui.NewSignal(false)
	editBuf := ui.NewSignal("")
	initExpr := ""
	if props.Expr != nil {
		initExpr = props.Expr()
	}
	exprOpen := ui.NewSignal(initExpr != "")
	exprBuf := ui.NewSignal(initExpr)

	var dragStartX float32
	var dragOriginV float64

	keyedNow := func() bool {
		if props.IsKeyed != nil {
			return props.IsKeyed()
		}
		return props.Keyed
	}
	hasExpr := func() bool {
		if props.Expr != nil {
			return props.Expr() != ""
		}
		return false
	}
	liveVal := func() float64 {
		if dragging.Get() {
			return dragVal.Get()
		}
		return props.Read()
	}

	ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
		ui.Row().Style(
			s.Width(s.Fill),
			s.Height(28),
			s.Align(s.Center),
			s.Justify(s.SpaceBetween),
			s.Gap(theme.Space2),
		).Children(func() {
			// Left: Keyframe Stopwatch + Optional Expression `fx` toggle + Property Label
			ui.Row().Style(s.Align(s.Center), s.Gap(3), s.Grow(1), s.MinWidth(0)).Children(func() {
				if props.OnToggleKey != nil {
					ui.ButtonBase().Style(
						s.Size(18, 18),
						s.Radius(theme.RadiusXS),
						s.Align(s.Center),
						s.Justify(s.Center),
						s.Cursor(s.CursorPointer),
						s.Hover(s.Background(theme.ColorSubtleHover)),
					).Tooltip("Click: Toggle Keyframe · Alt+Click: Expression").OnPointer(func(ev ui.PointerEvent) {
						if ev.Kind == ui.PointerPress && ev.Button == 0 {
							if ev.Mods&ui.Alt != 0 && props.OnSetExpr != nil {
								exprOpen.Update(func(v bool) bool { return !v })
								return
							}
							props.OnToggleKey()
						}
					}).Children(func() {
						ui.Icon(theme.IconStopwatch).Style(
							s.Size(12, 12),
							s.TextColor(func() s.Color {
								if hasExpr() {
									return theme.ColorDanger
								}
								if keyedNow() {
									return theme.ColorAccent
								}
								return theme.ColorTextMuted
							}),
						)
					})
				}

				if props.OnSetExpr != nil {
					ui.ButtonBase().Style(
						s.Width(16),
						s.Height(16),
						s.Radius(3),
						s.Align(s.Center),
						s.Justify(s.Center),
						s.Cursor(s.CursorPointer),
						s.Background(func() s.Color {
							if hasExpr() {
								return theme.ColorDanger.Alpha(0.18)
							}
							return s.Transparent
						}),
						s.Hover(s.Background(theme.ColorSubtleHover)),
					).Tooltip("Expression").OnClick(func() {
						if props.Expr != nil {
							exprBuf.Set(props.Expr())
						}
						exprOpen.Update(func(v bool) bool { return !v })
					}).Children(func() {
						ui.Text("fx").Style(
							theme.StyleMonoTabular,
							s.FontSize(9),
							s.TextColor(func() s.Color {
								if hasExpr() {
									return theme.ColorDanger
								}
								return theme.ColorTextMuted
							}),
						)
					})
				}

				ui.Text(props.Label).Style(
					s.Font(theme.FontSans),
					s.FontSize(theme.TextSM),
					s.TextColor(func() s.Color {
						if dragging.Get() {
							return theme.ColorAccent
						}
						if keyedNow() || hasExpr() {
							return theme.ColorTextPrimary
						}
						return theme.ColorTextSecondary
					}),
					s.NoWrap(true),
				)
			})

			// Right: Optional ‹ › Keyframe Jump Arrows + Tactile Live WinUI 3 NumberBox (108px)
			ui.Row().Style(s.Align(s.Center), s.Gap(2)).Children(func() {
				if props.OnPrevKey != nil && props.OnNextKey != nil {
					ui.Dynamic(func() {
						if !keyedNow() {
							return
						}
						navBtn := func(sym, tip string, fn func()) {
							ui.ButtonBase().Style(
								s.Size(16, 22),
								s.Radius(theme.RadiusXS),
								s.Align(s.Center),
								s.Justify(s.Center),
								s.Cursor(s.CursorPointer),
								s.Hover(s.Background(theme.ColorSubtleHover)),
							).Tooltip(tip).OnClick(fn).Children(func() {
								ui.Text(sym).Style(s.FontSize(11), s.TextColor(theme.ColorTextMuted))
							})
						}
						navBtn("‹", "Previous Keyframe", props.OnPrevKey)
						navBtn("›", "Next Keyframe", props.OnNextKey)
					})
				}

				ui.Show(editing,
					func() {
						ui.Row().Style(
							s.Width(108),
							s.Height(25),
							s.Background(theme.ColorInputActive),
							s.BorderWidth(1, 1, 2, 1),
							s.BorderColor(theme.ColorAccent),
							s.Radius(theme.RadiusXS),
							s.PaddingX(theme.Space2),
							s.Align(s.Center),
						).Children(func() {
							ti := ui.TextInput(editBuf)
							ti.Style(
								s.Width(s.Fill),
								theme.StyleMonoTabular,
								s.FontSize(theme.TextXS),
								s.TextColor(theme.ColorTextPrimary),
								s.Background(s.Transparent),
							)
							ti.AutoFocus()
							ti.OnSubmit(func() {
								if parsed, err := EvalMathExpression(editBuf.Peek()); err == nil {
									clamped := clampFloat(parsed, props.Min, props.Max)
									if props.OnChange != nil {
										props.OnChange(clamped)
									}
								}
								editing.Set(false)
							})
							ti.OnKey(func(ev ui.KeyEvent) bool {
								if ev.Key == ui.KeyEscape {
									editing.Set(false)
									return true
								}
								return false
							})
						})
					},
					func() {
						box := ui.Box().Style(
							s.Width(108),
							s.Height(25),
							s.Background(func() s.Color {
								if dragging.Get() {
									return theme.ColorInputActive
								}
								return theme.ColorControl
							}),
							s.BorderWidth(theme.BorderHairline),
							s.BorderColor(func() s.Color {
								if dragging.Get() {
									return theme.ColorAccent
								}
								if hasExpr() {
									return theme.ColorDanger.Alpha(0.55)
								}
								if keyedNow() {
									return theme.ColorAccent.Alpha(0.45)
								}
								return theme.ColorBorder
							}),
							s.Radius(theme.RadiusXS),
							s.Cursor(s.CursorResizeEW),
							s.Overflow(s.Clip),
							s.Hover(
								s.Background(theme.ColorControlHover),
								s.BorderColor(theme.ColorBorderStrong),
							),
						).Tooltip("Drag to scrub · Shift fine · Double-click type value · Alt+Click reset")

						// Live 120Hz animated range fill bar + crisp thumb edge + WinUI 3 bottom hairline!
						box.Draw(func(p *ui.Painter, r ui.Rect) {
							curV := props.Read()
							if dragging.Peek() {
								curV = dragVal.Peek()
							}
							if props.Max > props.Min {
								frac := float32((curV - props.Min) / (props.Max - props.Min))
								if frac < 0 {
									frac = 0
								}
								if frac > 1 {
									frac = 1
								}
								if frac > 0.005 {
									fillCol := theme.ColorAccent.Alpha(0.13)
									if dragging.Peek() {
										fillCol = theme.ColorAccent.Alpha(0.28)
									}
									fw := r.W * frac
									p.Fill(ui.Rect{X: r.X, Y: r.Y, W: fw, H: r.H}, fillCol, 0)
									if dragging.Peek() && fw > 2 {
										p.Fill(ui.Rect{X: r.X + fw - 2, Y: r.Y, W: 2, H: r.H}, theme.ColorAccent, 0)
									}
								}
							}
							if dragging.Peek() {
								p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 2, W: r.W, H: 2}, theme.ColorAccent, 0)
							} else {
								p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 1, W: r.W, H: 1}, theme.ColorInputBottom.Alpha(0.35), 0)
							}
						})

						ui.Effect(func() {
							_ = dragging.Get()
							_ = liveVal()
							box.Repaint()
						})

						box.OnPointer(func(ev ui.PointerEvent) {
							switch ev.Kind {
							case ui.PointerPress:
								if ev.Button != 0 {
									return
								}
								if ev.Mods&ui.Alt != 0 {
									dragging.Set(false)
									if props.OnChange != nil {
										props.OnChange(clampFloat(props.Default, props.Min, props.Max))
									}
									return
								}
								if ev.Clicks >= 2 {
									dragging.Set(false)
									editBuf.Set(formatFloat(props.Read(), decimals))
									editing.Set(true)
									return
								}
								dragStartX = ev.Window.X
								dragOriginV = props.Read()
								dragVal.Set(dragOriginV)
								dragging.Set(true)
								if props.OnDragStart != nil {
									props.OnDragStart()
								}

							case ui.PointerMove:
								if !dragging.Peek() {
									return
								}
								dx := float64(ev.Window.X - dragStartX)
								scale := step * 0.5
								if ev.Mods&ui.Shift != 0 {
									scale = step * 0.05
								}
								next := clampFloat(dragOriginV+dx*scale, props.Min, props.Max)
								if step >= 1 {
									next = math.Round(next/step) * step
								}
								dragVal.Set(next)
								if props.OnChange != nil {
									props.OnChange(next)
								}

							case ui.PointerRelease, ui.PointerCancel:
								if dragging.Peek() {
									dragging.Set(false)
									if props.OnDragEnd != nil {
										props.OnDragEnd()
									}
								}
							}
						})

						box.Children(func() {
							ui.Row().Style(
								theme.StyleFill,
								s.PaddingX(theme.Space2),
								s.Align(s.Center),
								s.Justify(s.End),
							).Children(func() {
								ui.Text(func() string {
									txt := formatFloat(liveVal(), decimals)
									if props.Unit != "" {
										return txt + " " + props.Unit
									}
									return txt
								}).Style(
									theme.StyleMonoTabular,
									s.FontSize(theme.TextXS),
									s.TextColor(func() s.Color {
										if hasExpr() {
											return theme.ColorDanger
										}
										if dragging.Get() || keyedNow() {
											return theme.ColorAccent
										}
										return theme.ColorTextPrimary
									}),
									s.NoWrap(true),
								)
							})
						})
					},
				)
			})
		})

		// Collapsible inline Expression input bar
		if props.OnSetExpr != nil {
			ui.Show(exprOpen, func() {
				ui.Row().Style(
					s.Width(s.Fill),
					s.Height(24),
					s.Padding(0, 2, 0, 20),
					s.Gap(theme.Space1),
					s.Align(s.Center),
				).Children(func() {
					ui.Text("=").Style(theme.StyleMonoTabular, s.FontSize(11), s.TextColor(theme.ColorDanger))
					ti := ui.TextInput(exprBuf)
					ti.Placeholder("Expression script...")
					ti.Style(
						s.Grow(1),
						s.Height(22),
						s.PaddingX(theme.Space1+2),
						s.Background(theme.ColorInputActive),
						s.BorderWidth(theme.BorderHairline),
						s.BorderColor(theme.ColorDanger.Alpha(0.55)),
						s.Radius(theme.RadiusXS),
						theme.StyleMonoTabular,
						s.FontSize(10.5),
						s.TextColor(theme.ColorTextPrimary),
					)
					ti.OnSubmit(func() {
						props.OnSetExpr(exprBuf.Peek())
					})
					ti.OnChange(func() {
						props.OnSetExpr(exprBuf.Peek())
					})
					ui.ButtonBase().Style(
						s.Size(18, 18), s.Radius(3), s.Align(s.Center), s.Justify(s.Center),
						s.Cursor(s.CursorPointer), s.Hover(s.Background(theme.ColorSubtleHover)),
					).Tooltip("Clear Expression").OnClick(func() {
						exprBuf.Set("")
						props.OnSetExpr("")
						exprOpen.Set(false)
					}).Children(func() {
						ui.Icon(theme.IconClose).Style(s.Size(10, 10), s.TextColor(theme.ColorTextMuted))
					})
				})
			}, nil)
		}
	})
}

// ButtonVariant selects WinUI 3 Fluent 2 button visual roles.
type ButtonVariant uint8

const (
	ButtonSubtle ButtonVariant = iota
	ButtonNeutral
	ButtonAccent
	ButtonDanger
)

// FluentCommandButton renders a WinUI 3 button (Subtle / Standard / Accent / Critical).
func FluentCommandButton(icon *ui.SVG, label any, variant ButtonVariant, onClick func()) ui.Element {
	bg := theme.ColorSubtleRest
	hoverBg := theme.ColorSubtleHover
	border := s.Transparent
	textCol := theme.ColorTextPrimary

	switch variant {
	case ButtonNeutral:
		bg = theme.ColorControl
		hoverBg = theme.ColorControlHover
		border = theme.ColorBorder
	case ButtonAccent:
		bg = theme.ColorAccent
		hoverBg = theme.ColorAccentHover
		border = s.Transparent
		textCol = theme.ColorTextOnAccent
	case ButtonDanger:
		bg = theme.ColorDangerMuted
		hoverBg = theme.ColorDangerSolid
		border = s.Transparent
		textCol = theme.ColorDanger
	}

	b := ui.ButtonBase().Style(
		s.Height(theme.ControlHeight),
		s.PaddingX(theme.Space2+2),
		s.Background(bg),
		s.BorderWidth(theme.BorderHairline),
		s.BorderColor(border),
		s.Radius(theme.RadiusXS),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Gap(theme.Space2-2),
		s.Cursor(s.CursorPointer),
		s.Hover(s.Background(hoverBg)),
		s.Pressed(s.Background(theme.ColorSubtlePressed)),
	)
	if onClick != nil {
		b.OnClick(onClick)
	}
	b.Children(func() {
		if icon != nil {
			ui.Icon(icon).Style(s.Size(14, 14), s.TextColor(textCol))
		}
		if label != nil {
			ts := s.Of(
				s.Font(theme.FontSans),
				s.FontFeatures(theme.FontFeatureTabular),
				s.FontSize(theme.TextSM),
				s.FontWeight(theme.WeightMedium),
				s.TextColor(textCol),
				s.NoWrap(true),
			)
			switch v := label.(type) {
			case string:
				if v != "" {
					ui.Text(v).Style(ts)
				}
			case func() string:
				ui.Text(v).Style(ts)
			}
		}
	})
	return b
}

// FluentIconButton renders a borderless WinUI 3 subtle icon button (28x28).
// Transparent at rest, soft hover fill, subtle active tint — zero box borders.
func FluentIconButton(icon any, tooltip string, active func() bool, onClick func()) ui.Element {
	isAct := func() bool {
		if active == nil {
			return false
		}
		return active()
	}

	b := ui.ButtonBase().Style(
		s.Size(theme.IconBtnSize, s.Px(theme.IconBtnSize)),
		s.Background(func() s.Color {
			if isAct() {
				return theme.ColorSubtleHover
			}
			return theme.ColorSubtleRest
		}),
		s.Radius(theme.RadiusXS),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Cursor(s.CursorPointer),
		s.Hover(s.Background(theme.ColorControlHover)),
		s.Pressed(s.Background(theme.ColorSubtlePressed)),
	)
	if tooltip != "" {
		b.Tooltip(tooltip)
	}
	if onClick != nil {
		b.OnClick(onClick)
	}
	b.Children(func() {
		colFn := func() s.Color {
			if isAct() {
				return theme.ColorAccent
			}
			return theme.ColorTextSecondary
		}
		switch ic := icon.(type) {
		case *ui.SVG:
			ui.Icon(ic).Style(s.Size(14, 14), s.TextColor(colFn))
		case func() *ui.SVG:
			ui.Icon(ic).Style(s.Size(14, 14), s.TextColor(colFn))
		}
	})
	return b
}

// CollapsibleSection renders a clean flat WinUI 3 section (no outer card box or nested borders).
func CollapsibleSection(title string, open *ui.Signal[bool], body func()) {
	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		ui.ButtonBase().Style(
			s.Width(s.Fill),
			s.Height(32),
			s.PaddingX(theme.Space1),
			s.Background(s.Transparent),
			s.Radius(theme.RadiusXS),
			s.Align(s.Center),
			s.Justify(s.SpaceBetween),
			s.Cursor(s.CursorPointer),
			s.Hover(s.Background(theme.ColorSubtleHover)),
		).OnClick(func() {
			open.Update(func(v bool) bool { return !v })
		}).Children(func() {
			ui.Text(title).Style(
				s.Font(theme.FontSans),
				s.FontSize(theme.TextBase),
				s.FontWeight(theme.WeightSemi),
				s.TextColor(theme.ColorTextPrimary),
				s.NoWrap(true),
			)
			ui.Icon(func() *ui.SVG {
				if open.Get() {
					return theme.IconChevronDown
				}
				return theme.IconChevronRight
			}).Style(s.Size(13, 13), s.TextColor(theme.ColorTextMuted))
		})

		ui.Show(open, func() {
			ui.Column().Style(
				s.Width(s.Fill),
				s.Padding(theme.Space1, theme.Space1, theme.Space2, theme.Space1),
				s.Gap(theme.Space1),
			).Children(body)
		})
	})
}

// FluentWindowTitleBar renders a flat native Windows 11 Title Bar directly over Mica,
// clearing room for Windows 11's native — □ × caption buttons via ui.Current().TitleBar().
func FluentWindowTitleBar(win func() *mygo.Window, icon *ui.SVG, title string, subtitle func() string, wideSearch bool, topSig *ui.Signal[bool], onTogglePalette func(), onClose func()) {
	bar := ui.Current().TitleBar()

	ui.Row().Style(s.Dynamic(func() s.Attr {
		b := bar.Get()
		h := theme.HeaderHeight
		if b.Height > h {
			h = b.Height
		}
		padLeft := b.Left + theme.Space3
		padRight := b.Right + theme.Space2
		if b.Right > 0 && b.Right < 138 {
			padRight = 142
		}
		return s.Of(
			s.Width(s.Fill),
			s.Height(h),
			s.Background(s.Transparent),
			s.Padding(0, padRight, 0, padLeft),
			s.Align(s.Center),
			s.Justify(s.SpaceBetween),
			s.Gap(theme.Space2),
			s.Overflow(s.Clip),
		)
	})).DragWindow().Children(func() {
		// Left: App/module icon + clean Win11 title (strictly clipped so it NEVER overflows into — □ ×!)
		ui.Row().Style(s.Align(s.Center), s.Gap(theme.Space2), s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
			if icon != nil {
				ui.Icon(icon).Style(s.Size(14, 14), s.Shrink(0), s.TextColor(theme.ColorTextSecondary))
			}
			ui.Text(title).Style(
				s.Font(theme.FontSans),
				s.FontSize(theme.TextSM),
				s.FontWeight(theme.WeightMedium),
				s.TextColor(theme.ColorTextPrimary),
				s.NoWrap(true),
				s.Shrink(0),
			)
			if subtitle != nil {
				ui.Text(subtitle).Style(
					s.Font(theme.FontSans),
					s.FontSize(theme.TextXS),
					s.TextColor(theme.ColorTextMuted),
					s.NoWrap(true),
					s.MinWidth(0),
				)
			}
		})

		// Right: subtle borderless Search & Pin icon buttons (Shrink(0) so always cleanly left of — □ ×)
		ui.Row().Style(s.Align(s.Center), s.Gap(theme.Space05), s.Shrink(0)).Children(func() {
			if onTogglePalette != nil {
				if wideSearch {
					FluentCommandButton(theme.IconSearch, "Search  Ctrl+K", ButtonSubtle, onTogglePalette)
				} else {
					FluentIconButton(theme.IconSearch, "Command Palette · Ctrl+K", nil, onTogglePalette)
				}
			}
			if topSig != nil {
				FluentIconButton(theme.IconPin, "Keep window on top", topSig.Get, func() {
					next := !topSig.Peek()
					topSig.Set(next)
					if win != nil {
						if w := win(); w != nil {
							w.SetAlwaysOnTop(next)
						}
					}
				})
			}
			if onClose != nil {
				ui.Show(func() bool { return bar.Get().Right == 0 && bar.Get().Left == 0 }, func() {
					FluentIconButton(theme.IconClose, "Hide window", nil, onClose)
				})
			}
		})
	})
}

func formatFloat(v float64, decimals int) string {
	switch decimals {
	case 0:
		return fmt.Sprintf("%.0f", v)
	case 1:
		return fmt.Sprintf("%.1f", v)
	default:
		return fmt.Sprintf("%.2f", v)
	}
}

func clampFloat(v, minV, maxV float64) float64 {
	if maxV > minV {
		if v < minV {
			return minV
		}
		if v > maxV {
			return maxV
		}
	}
	return v
}
