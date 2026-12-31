package script

import (
	"bufio"
	"fmt"
	"strconv"
	"strings"

	"avvvi/internal/engine"
)

// ScriptMeta holds metadata & auto-generated Inspector parameters extracted from
// AviUtl / AviUtl2 Lua scripts (.anm / .anm2 / .obj2 / .cam2 / .scn2 / .tra2).
type ScriptMeta struct {
	Name   string
	Params []engine.ParamSpec
	Source string
}

// ParseAviUtlScript parses AviUtl / AviUtl2 script header directives:
//   --track0:Label,min,max,default[,step]
//   --track@var:Label,min,max,default[,step]   (AviUtl2 syntax!)
//   --check0:Label,default
//   --color:0xRRGGBB
// and automatically produces typed engine.ParamSpec controls for Inspector & Timeline!
func ParseAviUtlScript(name, source string) ScriptMeta {
	meta := ScriptMeta{
		Name:   name,
		Source: source,
	}
	trackIdx := 0
	sc := bufio.NewScanner(strings.NewReader(source))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "--") {
			continue
		}
		body := strings.TrimPrefix(line, "--")
		colon := strings.IndexByte(body, ':')
		if colon <= 0 {
			continue
		}
		directive := strings.ToLower(strings.TrimSpace(body[:colon]))
		spec := strings.TrimSpace(body[colon+1:])

		switch {
		case strings.HasPrefix(directive, "track"):
			parts := strings.Split(spec, ",")
			if len(parts) < 4 {
				continue
			}
			label := strings.TrimSpace(parts[0])
			minV, _ := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
			maxV, _ := strconv.ParseFloat(strings.TrimSpace(parts[2]), 64)
			defV, _ := strconv.ParseFloat(strings.TrimSpace(parts[3]), 64)
			stepV := 0.01
			if len(parts) >= 5 {
				if sv, err := strconv.ParseFloat(strings.TrimSpace(parts[4]), 64); err == nil && sv > 0 {
					stepV = sv
				}
			}
			key := fmt.Sprintf("param_%c", 'a'+trackIdx)
			if trackIdx >= 3 {
				key = fmt.Sprintf("track_%d", trackIdx)
			}
			meta.Params = append(meta.Params, engine.ParamSpec{
				Key: key, Label: label, Value: defV, Default: defV, Min: minV, Max: maxV, Step: stepV,
			})
			trackIdx++

		case strings.HasPrefix(directive, "check"):
			parts := strings.Split(spec, ",")
			if len(parts) < 2 {
				continue
			}
			label := strings.TrimSpace(parts[0])
			defV, _ := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
			meta.Params = append(meta.Params, engine.ParamSpec{
				Key: fmt.Sprintf("check_%d", len(meta.Params)), Label: label,
				Value: defV, Default: defV, Min: 0, Max: 1, Step: 1, PluginType: "checkbox",
			})

		case strings.HasPrefix(directive, "color"):
			hexStr := strings.TrimSpace(spec)
			label := "Color"
			if comma := strings.IndexByte(spec, ','); comma > 0 {
				label = strings.TrimSpace(spec[:comma])
				hexStr = strings.TrimSpace(spec[comma+1:])
			}
			hexStr = strings.TrimPrefix(strings.TrimPrefix(strings.ToLower(hexStr), "0x"), "#")
			rgb, _ := strconv.ParseUint(hexStr, 16, 32)
			meta.Params = append(meta.Params, engine.ParamSpec{
				Key: fmt.Sprintf("color_%d", len(meta.Params)), Label: label,
				Value: float64(rgb), Default: float64(rgb), Min: 0, Max: 0xFFFFFF, Step: 1, PluginType: "color",
			})
		}
	}
	return meta
}
