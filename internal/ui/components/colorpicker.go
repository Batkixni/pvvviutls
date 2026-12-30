package components

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"avvvi/internal/ui/theme"
)

// RGBToHSV converts normalized RGB (0..1) to H (0..360), S (0..1), V (0..1).
func RGBToHSV(r, g, b float64) (float64, float64, float64) {
	maxC := math.Max(r, math.Max(g, b))
	minC := math.Min(r, math.Min(g, b))
	d := maxC - minC
	var h float64
	if d > 1e-6 {
		switch maxC {
		case r:
			h = 60 * math.Mod((g-b)/d, 6)
		case g:
			h = 60 * (((b - r) / d) + 2)
		default:
			h = 60 * (((r - g) / d) + 4)
		}
		if h < 0 {
			h += 360
		}
	}
	var sat float64
	if maxC > 1e-6 {
		sat = d / maxC
	}
	return h, sat, maxC
}

// HSVToRGB converts H (0..360), S (0..1), V (0..1) to normalized RGB (0..1).
func HSVToRGB(h, sat, val float64) (float64, float64, float64) {
	h = math.Mod(h, 360)
	if h < 0 {
		h += 360
	}
	c := val * sat
	x := c * (1 - math.Abs(math.Mod(h/60.0, 2)-1))
	m := val - c
	var r1, g1, b1 float64
	switch {
	case h < 60:
		r1, g1, b1 = c, x, 0
	case h < 120:
		r1, g1, b1 = x, c, 0
	case h < 180:
		r1, g1, b1 = 0, c, x
	case h < 240:
		r1, g1, b1 = 0, x, c
	case h < 300:
		r1, g1, b1 = x, 0, c
	default:
		r1, g1, b1 = c, 0, x
	}
	return clamp01(r1 + m), clamp01(g1 + m), clamp01(b1 + m)
}

func rgbToHex(r, g, b float64) string {
	return fmt.Sprintf("#%02X%02X%02X",
		uint8(math.Round(clamp01(r)*255)),
		uint8(math.Round(clamp01(g)*255)),
		uint8(math.Round(clamp01(b)*255)),
	)
}

func parseHexRGB(hex string) (float64, float64, float64, bool) {
	h := strings.TrimPrefix(strings.TrimSpace(hex), "#")
	if len(h) != 6 {
		return 0, 0, 0, false
	}
	v, err := strconv.ParseUint(h, 16, 32)
	if err != nil {
		return 0, 0, 0, false
	}
	return float64((v>>16)&0xff) / 255.0, float64((v>>8)&0xff) / 255.0, float64(v&0xff) / 255.0, true
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// FluentColorPicker renders a compact, interactive HSV Color Picker.
func FluentColorPicker(label string, getRGB func() (float64, float64, float64), setRGB func(r, g, b float64), revSig *ui.Signal[int]) {
	FluentColorPickerKeyable(label, getRGB, setRGB, revSig, nil, nil)
}

// FluentColorPickerKeyable renders a compact interactive HSV Color Picker with an inline Stopwatch button aligned on the left.
func FluentColorPickerKeyable(label string, getRGB func() (float64, float64, float64), setRGB func(r, g, b float64), revSig *ui.Signal[int], isKeyed func() bool, onToggleKey func()) {
	r0, g0, b0 := getRGB()
	h0, s0, v0 := RGBToHSV(r0, g0, b0)

	openSig := ui.NewSignal(false)
	hueSig := ui.NewSignal(h0)
	satSig := ui.NewSignal(s0)
	valSig := ui.NewSignal(v0)
	hexSig := ui.NewSignal(rgbToHex(r0, g0, b0))

	applyHSV := func(h, sat, val float64) {
		hueSig.Set(h)
		satSig.Set(sat)
		valSig.Set(val)
		nr, ng, nb := HSVToRGB(h, sat, val)
		hexSig.Set(rgbToHex(nr, ng, nb))
		setRGB(nr, ng, nb)
	}

	ui.Column().Style(s.Width(s.Fill), s.Gap(theme.Space1+2)).Children(func() {
		// Compact Header Row: [Stopwatch] Label | Live Color Swatch Button + Hex Input
		ui.Row().Style(
			s.Width(s.Fill),
			s.Height(28),
			s.Align(s.Center),
			s.Justify(s.SpaceBetween),
			s.Gap(theme.Space2),
		).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(theme.Space1), s.Grow(1), s.MinWidth(0)).Children(func() {
				if onToggleKey != nil {
					ui.ButtonBase().Style(
						s.Size(18, 18),
						s.Radius(theme.RadiusXS),
						s.Align(s.Center),
						s.Justify(s.Center),
						s.Cursor(s.CursorPointer),
						s.Hover(s.Background(theme.ColorSubtleHover)),
					).Tooltip("Toggle Color Keyframe").OnClick(onToggleKey).Children(func() {
						ui.Icon(theme.IconStopwatch).Style(
							s.Size(12, 12),
							s.TextColor(func() s.Color {
								if isKeyed != nil && isKeyed() {
									return theme.ColorAccent
								}
								return theme.ColorTextMuted
							}),
						)
					})
				}
				ui.Text(label).Style(s.FontSize(theme.TextSM), s.TextColor(theme.ColorTextSecondary), s.NoWrap(true))
			})

			ui.Row().Style(s.Align(s.Center), s.Gap(theme.Space1+2)).Children(func() {
				// Clickable color swatch preview that opens/closes the HSV palette
				ui.ButtonBase().Style(
					s.Width(42),
					s.Height(24),
					s.Radius(theme.RadiusXS),
					s.BorderWidth(1),
					s.BorderColor(theme.ColorBorderStrong),
					s.Cursor(s.CursorPointer),
					s.Background(func() s.Color {
						if revSig != nil {
							_ = revSig.Get()
						}
						_ = hueSig.Get()
						_ = satSig.Get()
						_ = valSig.Get()
						cr, cg, cb := getRGB()
						return s.RGB(uint8(clamp01(cr)*255), uint8(clamp01(cg)*255), uint8(clamp01(cb)*255))
					}),
				).Tooltip("Toggle HSV Color Picker").OnClick(func() {
					// Sync HSV from external RGB before opening
					cr, cg, cb := getRGB()
					ch, cs, cv := RGBToHSV(cr, cg, cb)
					hueSig.Set(ch)
					satSig.Set(cs)
					valSig.Set(cv)
					hexSig.Set(rgbToHex(cr, cg, cb))
					openSig.Update(func(v bool) bool { return !v })
				})

				ti := ui.TextInput(hexSig)
				ti.Style(
					s.Width(76),
					s.Height(24),
					s.PaddingX(theme.Space1+2),
					s.Background(theme.ColorControl),
					s.BorderWidth(theme.BorderHairline),
					s.BorderColor(theme.ColorBorder),
					s.Radius(theme.RadiusXS),
					theme.StyleMonoTabular,
					s.FontSize(theme.TextXS),
					s.TextColor(theme.ColorTextPrimary),
				)
				ti.OnChange(func() {
					if nr, ng, nb, ok := parseHexRGB(hexSig.Peek()); ok {
						ch, cs, cv := RGBToHSV(nr, ng, nb)
						hueSig.Set(ch)
						satSig.Set(cs)
						valSig.Set(cv)
						setRGB(nr, ng, nb)
					}
				})
			})
		})

		// Expandable Interactive HSV 2D Saturation/Value Picker + Rainbow Hue Slider!
		ui.Show(openSig, func() {
			ui.Column().Style(
				s.Width(s.Fill),
				s.Padding(theme.Space2),
				s.Background(s.RGBA(0, 0, 0, 0.22)),
				s.BorderWidth(theme.BorderHairline),
				s.BorderColor(theme.ColorBorder),
				s.Radius(theme.RadiusSM),
				s.Gap(theme.Space2),
			).Children(func() {
				// 2D Saturation (X) x Value (Y) Color Field
				svBox := ui.Box().Style(
					s.Width(s.Fill),
					s.Height(112),
					s.Radius(theme.RadiusXS),
					s.Cursor(s.CursorPointer),
					s.Overflow(s.Clip),
				)
				var svDrag bool
				var svW, svH float32 = 240, 112
				pickSV := func(lx, ly float32) {
					sat := clamp01(float64(lx / max(1, svW)))
					val := clamp01(1.0 - float64(ly/max(1, svH)))
					applyHSV(hueSig.Peek(), sat, val)
				}
				svBox.OnPointer(func(ev ui.PointerEvent) {
					switch ev.Kind {
					case ui.PointerPress:
						if ev.Button == 0 {
							svDrag = true
							pickSV(ev.X, ev.Y)
						}
					case ui.PointerMove:
						if svDrag {
							pickSV(ev.X, ev.Y)
						}
					case ui.PointerRelease, ui.PointerCancel:
						svDrag = false
					}
				})
				svBox.Draw(func(p *ui.Painter, r ui.Rect) {
					svW, svH = r.W, r.H
					hue := hueSig.Peek()
					cols, rows := 28, 18
					cw := r.W / float32(cols)
					ch := r.H / float32(rows)
					for gy := 0; gy < rows; gy++ {
						v := 1.0 - (float64(gy)+0.5)/float64(rows)
						for gx := 0; gx < cols; gx++ {
							sat := (float64(gx) + 0.5) / float64(cols)
							cr, cg, cb := HSVToRGB(hue, sat, v)
							p.Fill(ui.Rect{
								X: r.X + float32(gx)*cw,
								Y: r.Y + float32(gy)*ch,
								W: cw + 0.8,
								H: ch + 0.8,
							}, s.RGB(uint8(cr*255), uint8(cg*255), uint8(cb*255)), 0)
						}
					}
					// Crisp circular picker cursor
					cx := r.X + float32(satSig.Peek())*r.W
					cy := r.Y + float32(1.0-valSig.Peek())*r.H
					ring := ui.Rect{X: cx - 6, Y: cy - 6, W: 12, H: 12}
					p.Border(ring, s.Hex("#FFFFFF"), 2, theme.RadiusPill)
					p.Border(ui.Rect{X: cx - 7, Y: cy - 7, W: 14, H: 14}, s.RGBA(0, 0, 0, 0.7), 1, theme.RadiusPill)
				})
				ui.Effect(func() {
					_ = hueSig.Get()
					_ = satSig.Get()
					_ = valSig.Get()
					svBox.Repaint()
				})

				// Rainbow Hue Slider (0..360 deg)
				hueBar := ui.Box().Style(
					s.Width(s.Fill),
					s.Height(14),
					s.Radius(theme.RadiusPill),
					s.Cursor(s.CursorPointer),
					s.Overflow(s.Clip),
				)
				var hueDrag bool
				var hueW float32 = 240
				pickHue := func(lx float32) {
					h := clamp01(float64(lx/max(1, hueW))) * 359.9
					applyHSV(h, satSig.Peek(), valSig.Peek())
				}
				hueBar.OnPointer(func(ev ui.PointerEvent) {
					switch ev.Kind {
					case ui.PointerPress:
						if ev.Button == 0 {
							hueDrag = true
							pickHue(ev.X)
						}
					case ui.PointerMove:
						if hueDrag {
							pickHue(ev.X)
						}
					case ui.PointerRelease, ui.PointerCancel:
						hueDrag = false
					}
				})
				hueBar.Draw(func(p *ui.Painter, r ui.Rect) {
					hueW = r.W
					steps := 48
					sw := r.W / float32(steps)
					for i := 0; i < steps; i++ {
						h := (float64(i) / float64(steps)) * 360.0
						cr, cg, cb := HSVToRGB(h, 1.0, 1.0)
						p.Fill(ui.Rect{
							X: r.X + float32(i)*sw,
							Y: r.Y,
							W: sw + 0.8,
							H: r.H,
						}, s.RGB(uint8(cr*255), uint8(cg*255), uint8(cb*255)), 0)
					}
					hx := r.X + float32(hueSig.Peek()/360.0)*r.W
					knob := ui.Rect{X: hx - 5, Y: r.Y + 1, W: 10, H: r.H - 2}
					p.Fill(knob, s.Hex("#FFFFFF"), theme.RadiusPill)
					p.Border(knob, s.RGBA(0, 0, 0, 0.7), 1, theme.RadiusPill)
				})
				ui.Effect(func() {
					_ = hueSig.Get()
					hueBar.Repaint()
				})

				// Quick Palette Presets Row underneath
				quick := [][3]float64{
					{0.97, 0.98, 1.0}, {0.38, 0.80, 1.0}, {0.66, 0.55, 0.98}, {0.98, 0.44, 0.52},
					{0.98, 0.74, 0.24}, {0.22, 0.84, 0.60}, {0.16, 0.20, 0.28}, {0.04, 0.05, 0.07},
				}
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
					for _, q := range quick {
						c := q
						ui.ButtonBase().Style(
							s.Size(18, 18),
							s.Background(s.RGB(uint8(c[0]*255), uint8(c[1]*255), uint8(c[2]*255))),
							s.Radius(theme.RadiusPill),
							s.BorderWidth(1),
							s.BorderColor(theme.ColorBorderStrong),
							s.Cursor(s.CursorPointer),
						).OnClick(func() {
							ch, cs, cv := RGBToHSV(c[0], c[1], c[2])
							applyHSV(ch, cs, cv)
						})
					}
				})
			})
		})
	})
}
