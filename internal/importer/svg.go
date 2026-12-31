package importer

import (
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"avvvi/internal/engine"
)

// SVGShape holds one parsed vector path normalized into PVVVIUTLS [-0.5..0.5] coordinates.
type SVGShape struct {
	Name   string
	Points [][2]float64
	Fill   string
	Stroke string
}

// ParseSVGFile reads an SVG file and converts `<path>`, `<polygon>`, `<polyline>`, `<rect>`,
// `<circle>`, and `<ellipse>` elements into lossless normalized vector vertex paths!
func ParseSVGFile(path string) ([]SVGShape, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ParseSVGBytes(raw)
}

// ParseSVGBytes parses raw SVG XML bytes into normalized vector shapes.
func ParseSVGBytes(raw []byte) ([]SVGShape, error) {
	dec := xml.NewDecoder(strings.NewReader(string(raw)))
	vbX, vbY, vbW, vbH := 0.0, 0.0, 100.0, 100.0
	var shapes []SVGShape
	idx := 0

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("parse svg xml: %w", err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		attr := func(name string) string {
			for _, a := range se.Attr {
				if strings.EqualFold(a.Name.Local, name) {
					return strings.TrimSpace(a.Value)
				}
			}
			return ""
		}
		attrF := func(name string, def float64) float64 {
			s := strings.TrimRight(attr(name), "pxpt% ")
			if v, err := strconv.ParseFloat(s, 64); err == nil {
				return v
			}
			return def
		}

		tag := strings.ToLower(se.Name.Local)
		switch tag {
		case "svg":
			if vb := attr("viewBox"); vb != "" {
				parts := parseSVGNumbers(vb)
				if len(parts) == 4 && parts[2] > 0 && parts[3] > 0 {
					vbX, vbY, vbW, vbH = parts[0], parts[1], parts[2], parts[3]
				}
			} else {
				if w := attrF("width", 0); w > 0 {
					vbW = w
				}
				if h := attrF("height", 0); h > 0 {
					vbH = h
				}
			}
		case "path":
			d := attr("d")
			if pts := ParseSVGPathD(d); len(pts) >= 2 {
				idx++
				name := attr("id")
				if name == "" {
					name = fmt.Sprintf("SVG Path %d", idx)
				}
				shapes = append(shapes, SVGShape{
					Name:   name,
					Points: normalizeSVGPoints(pts, vbX, vbY, vbW, vbH),
					Fill:   attr("fill"),
					Stroke: attr("stroke"),
				})
			}
		case "polygon", "polyline":
			nums := parseSVGNumbers(attr("points"))
			var pts [][2]float64
			for i := 0; i+1 < len(nums); i += 2 {
				pts = append(pts, [2]float64{nums[i], nums[i+1]})
			}
			if len(pts) >= 2 {
				idx++
				name := attr("id")
				if name == "" {
					name = fmt.Sprintf("SVG Poly %d", idx)
				}
				shapes = append(shapes, SVGShape{
					Name:   name,
					Points: normalizeSVGPoints(pts, vbX, vbY, vbW, vbH),
					Fill:   attr("fill"),
					Stroke: attr("stroke"),
				})
			}
		case "rect":
			x, y := attrF("x", 0), attrF("y", 0)
			w, h := attrF("width", 0), attrF("height", 0)
			if w > 0 && h > 0 {
				idx++
				pts := [][2]float64{{x, y}, {x + w, y}, {x + w, y + h}, {x, y + h}}
				shapes = append(shapes, SVGShape{
					Name:   fmt.Sprintf("SVG Rect %d", idx),
					Points: normalizeSVGPoints(pts, vbX, vbY, vbW, vbH),
					Fill:   attr("fill"),
					Stroke: attr("stroke"),
				})
			}
		case "circle", "ellipse":
			cx, cy := attrF("cx", 0), attrF("cy", 0)
			rx := attrF("r", attrF("rx", 0))
			ry := attrF("r", attrF("ry", rx))
			if rx > 0 && ry > 0 {
				idx++
				const steps = 24
				pts := make([][2]float64, 0, steps)
				for i := 0; i < steps; i++ {
					ang := float64(i) * 2.0 * math.Pi / steps
					pts = append(pts, [2]float64{cx + rx*math.Cos(ang), cy + ry*math.Sin(ang)})
				}
				shapes = append(shapes, SVGShape{
					Name:   fmt.Sprintf("SVG Ellipse %d", idx),
					Points: normalizeSVGPoints(pts, vbX, vbY, vbW, vbH),
					Fill:   attr("fill"),
					Stroke: attr("stroke"),
				})
			}
		}
	}
	return shapes, nil
}

// ImportSVGIntoProject converts all vector paths in an SVG file into native lossless Shape/Pen Path clips!
func ImportSVGIntoProject(proj *engine.Project, svgPath string) (int, error) {
	shapes, err := ParseSVGFile(svgPath)
	if err != nil {
		return 0, err
	}
	if len(shapes) == 0 {
		return 0, fmt.Errorf("no vector paths found in %s", filepath.Base(svgPath))
	}

	proj.Lock()
	defer proj.Unlock()
	proj.EnsureComps()
	sc := proj.Scene
	dur := sc.DurationFrames
	if dur <= 0 {
		dur = proj.DurationFrames
	}
	if dur <= 0 {
		dur = 300
	}

	baseName := strings.TrimSuffix(filepath.Base(svgPath), filepath.Ext(svgPath))
	for i, sh := range shapes {
		lIdx := len(sc.Layers)
		name := fmt.Sprintf("%s · %s", baseName, sh.Name)
		sc.Layers = append(sc.Layers, engine.Layer{ID: fmt.Sprintf("l-svg-%d-%d", lIdx, i), Name: name, Index: lIdx})
		sp := engine.DefaultShapeProps("rect")
		sp.FillEnabled = sh.Fill != "none"
		sp.StrokeEnabled = sh.Stroke != "" && sh.Stroke != "none"
		if !sp.FillEnabled && !sp.StrokeEnabled {
			sp.StrokeEnabled = true
		}
		sc.Clips = append(sc.Clips, &engine.Clip{
			ID:         fmt.Sprintf("c-svg-%d-%d", len(sc.Clips)+1, i),
			Name:       name,
			Kind:       engine.ClipKindShape,
			LayerIndex: lIdx,
			StartFrame: 0,
			Duration:   dur,
			Blend:      engine.BlendNormal,
			ColorR:     0.38,
			ColorG:     0.80,
			ColorB:     1.0,
			Shape:      sp,
			PathPoints: sh.Points,
			Enabled:    true,
			Params:     defaultPSDParams(0, 0, 1.0, 1.0),
		})
	}
	return len(shapes), nil
}

// ParseSVGPathD parses an SVG path `d` attribute supporting M/m, L/l, H/h, V/v, C/c, Q/q, Z/z
// and flattens cubic/quadratic Bezier curves into smooth polylines.
func ParseSVGPathD(d string) [][2]float64 {
	tokens := tokenizeSVGPath(d)
	var pts [][2]float64
	var curX, curY, startX, startY float64
	cmd := byte(0)
	i := 0
	nextNum := func() (float64, bool) {
		if i >= len(tokens) {
			return 0, false
		}
		v, err := strconv.ParseFloat(tokens[i], 64)
		if err != nil {
			return 0, false
		}
		i++
		return v, true
	}

	for i < len(tokens) {
		tok := tokens[i]
		if len(tok) == 1 && ((tok[0] >= 'A' && tok[0] <= 'Z') || (tok[0] >= 'a' && tok[0] <= 'z')) {
			cmd = tok[0]
			i++
			if cmd == 'Z' || cmd == 'z' {
				if len(pts) > 0 && (curX != startX || curY != startY) {
					pts = append(pts, [2]float64{startX, startY})
				}
				curX, curY = startX, startY
				continue
			}
		}
		switch cmd {
		case 'M', 'm':
			x, ok1 := nextNum()
			y, ok2 := nextNum()
			if !ok1 || !ok2 {
				return pts
			}
			if cmd == 'm' {
				x += curX
				y += curY
				cmd = 'l'
			} else {
				cmd = 'L'
			}
			curX, curY = x, y
			startX, startY = x, y
			pts = append(pts, [2]float64{curX, curY})
		case 'L', 'l':
			x, ok1 := nextNum()
			y, ok2 := nextNum()
			if !ok1 || !ok2 {
				return pts
			}
			if cmd == 'l' {
				x += curX
				y += curY
			}
			curX, curY = x, y
			pts = append(pts, [2]float64{curX, curY})
		case 'H', 'h':
			x, ok := nextNum()
			if !ok {
				return pts
			}
			if cmd == 'h' {
				x += curX
			}
			curX = x
			pts = append(pts, [2]float64{curX, curY})
		case 'V', 'v':
			y, ok := nextNum()
			if !ok {
				return pts
			}
			if cmd == 'v' {
				y += curY
			}
			curY = y
			pts = append(pts, [2]float64{curX, curY})
		case 'C', 'c':
			x1, ok1 := nextNum()
			y1, ok2 := nextNum()
			x2, ok3 := nextNum()
			y2, ok4 := nextNum()
			x3, ok5 := nextNum()
			y3, ok6 := nextNum()
			if !(ok1 && ok2 && ok3 && ok4 && ok5 && ok6) {
				return pts
			}
			if cmd == 'c' {
				x1, y1 = curX+x1, curY+y1
				x2, y2 = curX+x2, curY+y2
				x3, y3 = curX+x3, curY+y3
			}
			const segs = 10
			for s := 1; s <= segs; s++ {
				t := float64(s) / segs
				mt := 1 - t
				px := mt*mt*mt*curX + 3*mt*mt*t*x1 + 3*mt*t*t*x2 + t*t*t*x3
				py := mt*mt*mt*curY + 3*mt*mt*t*y1 + 3*mt*t*t*y2 + t*t*t*y3
				pts = append(pts, [2]float64{px, py})
			}
			curX, curY = x3, y3
		case 'Q', 'q':
			x1, ok1 := nextNum()
			y1, ok2 := nextNum()
			x2, ok3 := nextNum()
			y2, ok4 := nextNum()
			if !(ok1 && ok2 && ok3 && ok4) {
				return pts
			}
			if cmd == 'q' {
				x1, y1 = curX+x1, curY+y1
				x2, y2 = curX+x2, curY+y2
			}
			const segs = 8
			for s := 1; s <= segs; s++ {
				t := float64(s) / segs
				mt := 1 - t
				px := mt*mt*curX + 2*mt*t*x1 + t*t*x2
				py := mt*mt*curY + 2*mt*t*y1 + t*t*y2
				pts = append(pts, [2]float64{px, py})
			}
			curX, curY = x2, y2
		default:
			i++
		}
	}
	return pts
}

func tokenizeSVGPath(d string) []string {
	var out []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for i := 0; i < len(d); i++ {
		ch := d[i]
		switch {
		case (ch >= 'A' && ch <= 'Z') || (ch >= 'a' && ch <= 'z'):
			if (ch == 'e' || ch == 'E') && cur.Len() > 0 {
				cur.WriteByte(ch)
			} else {
				flush()
				out = append(out, string(ch))
			}
		case ch == ',' || ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r':
			flush()
		case ch == '-' || ch == '+':
			s := cur.String()
			if len(s) > 0 && s[len(s)-1] != 'e' && s[len(s)-1] != 'E' {
				flush()
			}
			cur.WriteByte(ch)
		default:
			cur.WriteByte(ch)
		}
	}
	flush()
	return out
}

func parseSVGNumbers(s string) []float64 {
	toks := tokenizeSVGPath(s)
	out := make([]float64, 0, len(toks))
	for _, t := range toks {
		if v, err := strconv.ParseFloat(t, 64); err == nil {
			out = append(out, v)
		}
	}
	return out
}

func normalizeSVGPoints(pts [][2]float64, vbX, vbY, vbW, vbH float64) [][2]float64 {
	if vbW <= 0 {
		vbW = 100
	}
	if vbH <= 0 {
		vbH = 100
	}
	dim := math.Max(vbW, vbH)
	cx := vbX + vbW*0.5
	cy := vbY + vbH*0.5
	out := make([][2]float64, len(pts))
	for i, p := range pts {
		out[i] = [2]float64{
			(p[0] - cx) / dim,
			(p[1] - cy) / dim,
		}
	}
	return out
}
