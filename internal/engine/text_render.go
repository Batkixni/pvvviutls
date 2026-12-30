package engine

import (
	"image"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

var (
	fontCacheMu sync.RWMutex
	fontCache   = map[string]*opentype.Font{}
)

// AvailableFontFamilies lists the built-in system TrueType fonts supported by the vector text engine.
var AvailableFontFamilies = []string{
	"微軟正黑體",
	"Segoe UI",
	"游ゴシック",
	"Consolas",
	"Arial",
	"Georgia",
}

func fontFileCandidates(family string) []string {
	winFonts := filepath.Join(os.Getenv("WINDIR"), "Fonts")
	if winFonts == "Fonts" {
		winFonts = `C:\Windows\Fonts`
	}
	j := func(name string) string { return filepath.Join(winFonts, name) }
	switch family {
	case "Segoe UI":
		return []string{j("segoeuib.ttf"), j("segoeui.ttf"), j("msjhbd.ttc"), j("arialbd.ttf")}
	case "游ゴシック":
		return []string{j("YuGothB.ttc"), j("YuGothM.ttc"), j("msjhbd.ttc"), j("segoeui.ttf")}
	case "Consolas":
		return []string{j("consolab.ttf"), j("consola.ttf"), j("msjhbd.ttc")}
	case "Arial":
		return []string{j("arialbd.ttf"), j("arial.ttf"), j("msjhbd.ttc")}
	case "Georgia":
		return []string{j("georgiab.ttf"), j("georgia.ttf"), j("msjhbd.ttc")}
	default: // 微軟正黑體 (full CJK + Latin + Kana)
		return []string{j("msjhbd.ttc"), j("msjh.ttc"), j("msyhbd.ttc"), j("segoeui.ttf"), j("arial.ttf")}
	}
}

func loadTrueTypeFont(family string) *opentype.Font {
	if family == "" {
		family = "微軟正黑體"
	}
	fontCacheMu.RLock()
	if f, ok := fontCache[family]; ok {
		fontCacheMu.RUnlock()
		return f
	}
	fontCacheMu.RUnlock()

	var parsed *opentype.Font
	candidates := fontFileCandidates(family)
	if sysPath := SystemFontPath(family); sysPath != "" {
		candidates = append([]string{sysPath}, candidates...)
	}
	for _, path := range candidates {
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		lower := strings.ToLower(path)
		if strings.HasSuffix(lower, ".ttc") {
			if col, err := opentype.ParseCollection(raw); err == nil && col.NumFonts() > 0 {
				var matched *opentype.Font
				for i := 0; i < col.NumFonts(); i++ {
					if f, err := col.Font(i); err == nil {
						if matched == nil {
							matched = f
						}
						var nbuf sfnt.Buffer
						if fam, nerr := f.Name(&nbuf, sfnt.NameIDFamily); nerr == nil && strings.EqualFold(strings.TrimSpace(fam), strings.TrimSpace(family)) {
							matched = f
							break
						}
					}
				}
				if matched != nil {
					parsed = matched
					break
				}
			}
		} else {
			if f, err := opentype.Parse(raw); err == nil {
				parsed = f
				break
			}
		}
	}

	fontCacheMu.Lock()
	fontCache[family] = parsed
	fontCacheMu.Unlock()
	return parsed
}

// parseInlineTextTags strips optional <#RRGGBB> / <sNN> tags while applying color/size overrides.
func parseInlineTextTags(raw string, baseR, baseG, baseB, baseSize float64) (string, float64, float64, float64, float64) {
	r, g, b, sz := baseR, baseG, baseB, baseSize
	var out strings.Builder
	for i := 0; i < len(raw); i++ {
		if raw[i] == '<' {
			end := strings.IndexByte(raw[i:], '>')
			if end > 1 {
				tag := raw[i+1 : i+end]
				if strings.HasPrefix(tag, "#") && len(tag) == 7 {
					if rgb, err := strconv.ParseUint(tag[1:], 16, 32); err == nil {
						r = float64((rgb>>16)&0xff) / 255.0
						g = float64((rgb>>8)&0xff) / 255.0
						b = float64(rgb&0xff) / 255.0
					}
					i += end
					continue
				}
				if strings.HasPrefix(tag, "s") {
					if v, err := strconv.ParseFloat(tag[1:], 64); err == nil && v >= 8 {
						sz = v
					}
					i += end
					continue
				}
			}
		}
		out.WriteByte(raw[i])
	}
	return out.String(), r, g, b, sz
}

// renderVectorTextLayer rasterizes real TrueType vector glyphs (supporting 繁體中文 / 日本語 / English)
// at the exact output resolution with Font Family, Size, Tracking, Line Height, Alignment,
// Outline Stroke, Typewriter Reveal, Per-Character Wave, Rotation, Scale, and BlendMode!
func renderVectorTextLayer(px []byte, w, h int, ec *EvaluatedClip, t float64) {
	tp := ec.Text
	if tp == nil {
		txt := ec.TextContent
		if txt == "" {
			txt = ec.Name
		}
		tp = DefaultTextProps(txt)
	}
	rawText := tp.Content
	if rawText == "" {
		rawText = ec.TextContent
	}
	if rawText == "" {
		return
	}

	cr, cg, cb := clamp01(ec.ColorR), clamp01(ec.ColorG), clamp01(ec.ColorB)
	baseSize := tp.FontSize
	if baseSize <= 6 {
		baseSize = 48
	}
	cleanStr, cr, cg, cb, baseSize := parseInlineTextTags(rawText, cr, cg, cb, baseSize)
	runesAll := []rune(cleanStr)
	if len(runesAll) == 0 {
		return
	}

	// Apply Typewriter Reveal (0..1)
	reveal := tp.Reveal
	if ec.ParamB > 0 && ec.ParamB < 1 {
		reveal = ec.ParamB
	}
	if reveal <= 0 {
		return
	}
	if reveal < 1.0 {
		keep := int(math.Ceil(float64(len(runesAll)) * clamp01(reveal)))
		if keep <= 0 {
			return
		}
		if keep < len(runesAll) {
			runesAll = runesAll[:keep]
		}
	}

	// Scale font proportionally to canvas height (reference height 360px) × layer Scale!
	resMul := float64(h) / 360.0
	fontPx := baseSize * math.Max(0.1, ec.Scale) * resMul
	if fontPx < 8 {
		fontPx = 8
	}
	if fontPx > 480 {
		fontPx = 480
	}

	otf := loadTrueTypeFont(tp.FontFamily)
	cjkFallback := loadTrueTypeFont("微軟正黑體")
	if otf == nil {
		otf = cjkFallback
	}
	if otf == nil {
		return
	}

	face, err := opentype.NewFace(otf, &opentype.FaceOptions{
		Size:    fontPx,
		DPI:     72,
		Hinting: font.HintingFull,
	})
	if err != nil {
		return
	}
	defer face.Close()

	var cjkFace font.Face
	if cjkFallback != nil && cjkFallback != otf {
		if cf, err := opentype.NewFace(cjkFallback, &opentype.FaceOptions{Size: fontPx, DPI: 72, Hinting: font.HintingFull}); err == nil {
			cjkFace = cf
			defer cjkFace.Close()
		}
	}

	pickFace := func(r rune) font.Face {
		if _, ok := face.GlyphAdvance(r); ok {
			return face
		}
		if cjkFace != nil {
			return cjkFace
		}
		return face
	}

	lines := strings.Split(string(runesAll), "\n")
	trackingPx := tp.Tracking * math.Max(0.1, ec.Scale) * resMul
	lineMul := tp.LineHeight
	if lineMul <= 0.5 {
		lineMul = 1.25
	}
	lineStep := fontPx * lineMul
	waveAmp := tp.WaveAmp * math.Max(0.1, ec.Scale) * resMul
	if waveAmp == 0 && ec.ParamA > 0.01 {
		waveAmp = ec.ParamA * 18.0 * resMul
	}
	strokePx := int(math.Round(tp.StrokeWidth * math.Max(0.1, ec.Scale) * resMul))
	if strokePx > 14 {
		strokePx = 14
	}

	// Measure all lines for exact bounding box
	lineWidths := make([]float64, len(lines))
	maxLineW := 0.0
	for li, line := range lines {
		lw := 0.0
		rs := []rune(line)
		for ci, r := range rs {
			f := pickFace(r)
			if adv, ok := f.GlyphAdvance(r); ok {
				lw += float64(adv) / 64.0
			} else {
				lw += fontPx * 0.5
			}
			if ci < len(rs)-1 {
				lw += trackingPx
			}
		}
		lineWidths[li] = lw
		if lw > maxLineW {
			maxLineW = lw
		}
	}

	pad := strokePx + int(math.Ceil(math.Abs(waveAmp))) + int(math.Ceil(fontPx*0.45)) + 8
	maskW := int(math.Ceil(maxLineW)) + pad*2
	maskH := int(math.Ceil(float64(len(lines))*lineStep)) + pad*2
	if maskW <= 0 || maskH <= 0 || maskW > 4096 || maskH > 4096 {
		return
	}

	alphaMask := image.NewAlpha(image.Rect(0, 0, maskW, maskH))
	metrics := face.Metrics()
	ascentPx := float64(metrics.Ascent) / 64.0

	globalIdx := 0
	for li, line := range lines {
		var startX float64
		switch tp.Align {
		case "left":
			startX = float64(pad)
		case "right":
			startX = float64(maskW-pad) - lineWidths[li]
		default: // center
			startX = (float64(maskW) - lineWidths[li]) * 0.5
		}
		baseY := float64(pad) + ascentPx + float64(li)*lineStep
		curX := startX
		for _, r := range []rune(line) {
			f := pickFace(r)
			dy := 0.0
			if waveAmp != 0 {
				dy = math.Sin(t*4.5+float64(globalIdx)*0.6) * waveAmp
			}
			d := font.Drawer{
				Dst:  alphaMask,
				Src:  image.Opaque,
				Face: f,
				Dot: fixed.Point26_6{
					X: fixed.Int26_6(curX * 64.0),
					Y: fixed.Int26_6((baseY + dy) * 64.0),
				},
			}
			d.DrawString(string(r))
			if adv, ok := f.GlyphAdvance(r); ok {
				curX += float64(adv)/64.0 + trackingPx
			} else {
				curX += fontPx*0.5 + trackingPx
			}
			globalIdx++
		}
	}

	// Optional crisp outline stroke via radial dilation mask
	var strokeMask []byte
	if strokePx > 0 {
		strokeMask = dilateAlphaMask(alphaMask.Pix, maskW, maskH, strokePx)
	}

	// Composite rasterized glyph mask onto frame with Position, Rotation, Opacity & BlendMode
	op := clamp01(ec.Opacity)
	cx := float64(w)*0.5 + ec.PosX*float64(w)*0.5
	cy := float64(h)*0.5 + ec.PosY*float64(h)*0.5
	rad := -ec.Rotation * math.Pi / 180.0
	cosA, sinA := math.Cos(rad), math.Sin(rad)
	halfMW := float64(maskW) * 0.5
	halfMH := float64(maskH) * 0.5

	// Compute tight rotated screen-space AABB
	boundR := math.Hypot(halfMW, halfMH) + 2
	x0 := maxInt(0, int(cx-boundR))
	x1 := minInt(w-1, int(cx+boundR))
	y0 := maxInt(0, int(cy-boundR))
	y1 := minInt(h-1, int(cy+boundR))
	sr, sg, sb := clamp01(tp.StrokeR), clamp01(tp.StrokeG), clamp01(tp.StrokeB)

	for y := y0; y <= y1; y++ {
		dy := float64(y) - cy
		rowOff := y * w * 4
		for x := x0; x <= x1; x++ {
			dx := float64(x) - cx
			ux := dx*cosA - dy*sinA + halfMW
			uy := dx*sinA + dy*cosA + halfMH
			ix, iy := int(ux), int(uy)
			if ix < 0 || ix >= maskW || iy < 0 || iy >= maskH {
				continue
			}
			idx := iy*maskW + ix
			fillA := float64(alphaMask.Pix[idx]) / 255.0
			if strokeMask != nil {
				stA := float64(strokeMask[idx]) / 255.0
				if stA > 0.01 && fillA < 0.99 {
					blendPixel(px, rowOff+x*4, sr, sg, sb, stA*op, ec.Blend)
				}
			}
			if fillA > 0.01 {
				blendPixel(px, rowOff+x*4, cr, cg, cb, fillA*op, ec.Blend)
			}
		}
	}
}

// dilateAlphaMask creates a smooth circular outline mask of radius r pixels.
func dilateAlphaMask(src []byte, w, h, r int) []byte {
	// Separable H + V max filter (fast O(w*h*r) instead of O(w*h*r^2)!)
	tmp := make([]byte, w*h)
	for y := 0; y < h; y++ {
		row := y * w
		for x := 0; x < w; x++ {
			var m byte
			x0 := maxInt(0, x-r)
			x1 := minInt(w-1, x+r)
			for xx := x0; xx <= x1; xx++ {
				if v := src[row+xx]; v > m {
					m = v
				}
			}
			tmp[row+x] = m
		}
	}
	dst := make([]byte, w*h)
	for y := 0; y < h; y++ {
		y0 := maxInt(0, y-r)
		y1 := minInt(h-1, y+r)
		row := y * w
		for x := 0; x < w; x++ {
			var m byte
			for yy := y0; yy <= y1; yy++ {
				if v := tmp[yy*w+x]; v > m {
					m = v
				}
			}
			dst[row+x] = m
		}
	}
	return dst
}
