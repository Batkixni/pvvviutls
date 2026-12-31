package main

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	lua "github.com/yuin/gopher-lua"

	"avvvi/internal/ipc"
	"avvvi/internal/script"
)

type request struct {
	Op       string         `json:"op"`
	Path     string         `json:"path,omitempty"`
	ID       string         `json:"id,omitempty"`
	Instance uint64         `json:"instance,omitempty"`
	Width    int            `json:"width,omitempty"`
	Height   int            `json:"height,omitempty"`
	Time     float64        `json:"time,omitempty"`
	FPS      float64        `json:"fps,omitempty"`
	Params   []ipc.ParamSet `json:"params,omitempty"`
	Pixels   string         `json:"pixels,omitempty"`
	Source   string         `json:"source,omitempty"`
}

type response struct {
	OK       bool                 `json:"ok"`
	Protocol int                  `json:"protocol,omitempty"`
	Name     string               `json:"name,omitempty"`
	Error    string               `json:"error,omitempty"`
	Width    int                  `json:"width,omitempty"`
	Height   int                  `json:"height,omitempty"`
	Pixels   string               `json:"pixels,omitempty"`
	Effects  []ipc.EffectManifest `json:"effects,omitempty"`
}

type luaRuntime struct {
	scripts map[string]string // path -> lua source
	caches  map[string][]byte // obj.copybuffer("cache:...", "obj")
}

func main() {
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 256*1024), 96*1024*1024)
	enc := json.NewEncoder(os.Stdout)

	rt := &luaRuntime{
		scripts: make(map[string]string),
		caches:  make(map[string][]byte),
	}

	for scanner.Scan() {
		var req request
		if err := json.Unmarshal(scanner.Bytes(), &req); err != nil {
			_ = enc.Encode(response{OK: false, Error: "bad json: " + err.Error()})
			continue
		}
		switch req.Op {
		case "ping":
			_ = enc.Encode(response{OK: true, Protocol: ipc.ProtocolVersion, Name: "lua-helper"})
		case "quit":
			_ = enc.Encode(response{OK: true})
			return
		case "load":
			src := req.Source
			if src == "" && req.Path != "" {
				raw, err := os.ReadFile(req.Path)
				if err != nil {
					_ = enc.Encode(response{OK: false, Error: err.Error()})
					continue
				}
				src = string(raw)
			}
			key := req.Path
			if key == "" {
				key = "inline"
			}
			rt.scripts[key] = src
			meta := script.ParseAviUtlScript(filepath.Base(key), src)
			pdescs := make([]ipc.ParamDescriptor, 0, len(meta.Params))
			for i, p := range meta.Params {
				pt := p.PluginType
				if pt == "" {
					pt = "slider"
				}
				pdescs = append(pdescs, ipc.ParamDescriptor{
					ID:      p.Key,
					Index:   i + 1,
					Name:    p.Label,
					Type:    pt,
					Default: p.Default,
					Min:     p.Min,
					Max:     p.Max,
				})
			}
			_ = enc.Encode(response{
				OK: true,
				Effects: []ipc.EffectManifest{{
					ID:       key,
					Name:     strings.TrimSuffix(filepath.Base(key), filepath.Ext(key)),
					Category: "AviUtl Script",
					Path:     key,
					Params:   pdescs,
				}},
			})
		case "render":
			outPx, err := rt.render(&req)
			if err != nil {
				_ = enc.Encode(response{OK: false, Error: err.Error()})
				continue
			}
			_ = enc.Encode(response{
				OK:     true,
				Width:  req.Width,
				Height: req.Height,
				Pixels: base64.StdEncoding.EncodeToString(outPx),
			})
		default:
			_ = enc.Encode(response{OK: false, Error: "unsupported op: " + req.Op})
		}
	}
}

func (rt *luaRuntime) render(req *request) ([]byte, error) {
	if req.Width <= 0 || req.Height <= 0 {
		return nil, fmt.Errorf("invalid dimensions %dx%d", req.Width, req.Height)
	}
	srcCode := req.Source
	if srcCode == "" {
		srcCode = rt.scripts[req.Path]
	}
	if srcCode == "" && req.Path != "" {
		if raw, err := os.ReadFile(req.Path); err == nil {
			srcCode = string(raw)
			rt.scripts[req.Path] = srcCode
		}
	}
	inPx, err := base64.StdEncoding.DecodeString(req.Pixels)
	if err != nil {
		return nil, fmt.Errorf("decode pixels: %w", err)
	}
	w, h := req.Width, req.Height
	need := w * h * 4
	if len(inPx) != need {
		return nil, fmt.Errorf("pixel length mismatch: got %d want %d", len(inPx), need)
	}

	objBuf := make([]byte, need)
	copy(objBuf, inPx)
	tmpBuf := make([]byte, need)
	outBuf := make([]byte, need)
	drewExplicit := false

	fps := req.FPS
	if fps <= 0 {
		fps = 60
	}
	frame := int(math.Round(req.Time * fps))

	L := lua.NewState(lua.Options{SkipOpenLibs: false})
	defer L.Close()

	obj := L.NewTable()
	setNum := func(k string, v float64) { obj.RawSetString(k, lua.LNumber(v)) }
	setNum("x", 0)
	setNum("y", 0)
	setNum("z", 0)
	setNum("ox", 0)
	setNum("oy", 0)
	setNum("oz", 0)
	setNum("zoom", 1.0)
	setNum("alpha", 1.0)
	setNum("aspect", 0.0)
	setNum("rx", 0)
	setNum("ry", 0)
	setNum("rz", 0)
	setNum("cx", 0)
	setNum("cy", 0)
	setNum("cz", 0)
	setNum("time", req.Time)
	setNum("totaltime", 5.0)
	setNum("frame", float64(frame))
	setNum("totalframe", 300)
	setNum("framerate", fps)
	setNum("index", 0)
	setNum("num", 1)
	setNum("w", float64(w))
	setNum("h", float64(h))
	setNum("screen_w", float64(w))
	setNum("screen_h", float64(h))
	setNum("layer", 1)

	// Bind track0..track7 and check0..check3 from request params
	for i := 0; i < 8; i++ {
		val := 0.0
		if i < len(req.Params) {
			val = req.Params[i].Value
		}
		setNum(fmt.Sprintf("track%d", i), val)
		if i < 4 {
			obj.RawSetString(fmt.Sprintf("check%d", i), lua.LBool(val >= 0.5))
		}
	}

	// obj.getvalue(id)
	obj.RawSetString("getvalue", L.NewFunction(func(L *lua.LState) int {
		k := L.CheckString(1)
		v := obj.RawGetString(k)
		if v == lua.LNil {
			L.Push(lua.LNumber(0))
		} else {
			L.Push(v)
		}
		return 1
	}))

	// obj.rand(st, ed, seed, frame)
	obj.RawSetString("rand", L.NewFunction(func(L *lua.LState) int {
		lo := L.OptNumber(1, 0)
		hi := L.OptNumber(2, 100)
		seed := int64(L.OptNumber(3, 1))
		fr := int64(L.OptNumber(4, lua.LNumber(frame)))
		hval := math.Sin(float64(seed)*12.9898+float64(fr)*78.233) * 43758.5453
		frac := hval - math.Floor(hval)
		L.Push(lua.LNumber(float64(lo) + frac*(float64(hi)-float64(lo))))
		return 1
	}))

	// obj.getpixel(x, y) -> color(0xRRGGBB), alpha(0..1)
	obj.RawSetString("getpixel", L.NewFunction(func(L *lua.LState) int {
		x := clampI(int(L.CheckNumber(1)), 0, w-1)
		y := clampI(int(L.CheckNumber(2)), 0, h-1)
		i := (y*w + x) * 4
		col := (int(objBuf[i]) << 16) | (int(objBuf[i+1]) << 8) | int(objBuf[i+2])
		a := float64(objBuf[i+3]) / 255.0
		L.Push(lua.LNumber(col))
		L.Push(lua.LNumber(a))
		return 2
	}))

	// obj.putpixel(x, y, col, alpha)
	obj.RawSetString("putpixel", L.NewFunction(func(L *lua.LState) int {
		x := int(L.CheckNumber(1))
		y := int(L.CheckNumber(2))
		if x < 0 || x >= w || y < 0 || y >= h {
			return 0
		}
		col := int(L.CheckNumber(3))
		a := float64(L.OptNumber(4, 1.0))
		i := (y*w + x) * 4
		objBuf[i] = byte((col >> 16) & 0xFF)
		objBuf[i+1] = byte((col >> 8) & 0xFF)
		objBuf[i+2] = byte(col & 0xFF)
		objBuf[i+3] = clampB(a * 255.0)
		return 0
	}))

	// obj.getpixeldata() -> table, w, h
	obj.RawSetString("getpixeldata", L.NewFunction(func(L *lua.LState) int {
		L.Push(lua.LString("obj"))
		L.Push(lua.LNumber(w))
		L.Push(lua.LNumber(h))
		return 3
	}))
	obj.RawSetString("putpixeldata", L.NewFunction(func(L *lua.LState) int { return 0 }))

	// obj.copybuffer(dst, src)
	obj.RawSetString("copybuffer", L.NewFunction(func(L *lua.LState) int {
		dstName := L.CheckString(1)
		srcName := L.CheckString(2)
		var srcSlice []byte
		switch srcName {
		case "obj":
			srcSlice = objBuf
		case "tmp":
			srcSlice = tmpBuf
		default:
			if strings.HasPrefix(srcName, "cache:") {
				srcSlice = rt.caches[srcName]
			}
		}
		if len(srcSlice) != need {
			L.Push(lua.LBool(false))
			return 1
		}
		switch dstName {
		case "obj":
			copy(objBuf, srcSlice)
		case "tmp":
			copy(tmpBuf, srcSlice)
		default:
			if strings.HasPrefix(dstName, "cache:") {
				cp := make([]byte, need)
				copy(cp, srcSlice)
				rt.caches[dstName] = cp
			}
		}
		L.Push(lua.LBool(true))
		return 1
	}))

	// obj.effect(name, key1, val1, ...)
	obj.RawSetString("effect", L.NewFunction(func(L *lua.LState) int {
		if L.GetTop() == 0 {
			return 0
		}
		name := strings.ToLower(L.CheckString(1))
		kv := map[string]float64{}
		for i := 2; i+1 <= L.GetTop(); i += 2 {
			k := strings.ToLower(L.CheckString(i))
			if v, ok := L.Get(i + 1).(lua.LNumber); ok {
				kv[k] = float64(v)
			}
		}
		applyAviUtlEffect(objBuf, w, h, name, kv)
		return 0
	}))

	// obj.draw([ox, oy, oz, zoom, alpha, rx, ry, rz])
	obj.RawSetString("draw", L.NewFunction(func(L *lua.LState) int {
		ox := float64(L.OptNumber(1, 0)) + getNum(obj, "ox") + getNum(obj, "x")
		oy := float64(L.OptNumber(2, 0)) + getNum(obj, "oy") + getNum(obj, "y")
		zoom := float64(L.OptNumber(4, 1.0)) * getNum(obj, "zoom")
		alpha := float64(L.OptNumber(5, 1.0)) * getNum(obj, "alpha")
		rz := float64(L.OptNumber(8, 0)) + getNum(obj, "rz")
		blitTransformed(outBuf, objBuf, w, h, ox, oy, zoom, alpha, rz)
		drewExplicit = true
		return 0
	}))

	L.SetGlobal("obj", obj)

	if err := L.DoString(srcCode); err != nil {
		return nil, fmt.Errorf("lua exec: %w", err)
	}

	if !drewExplicit {
		ox := getNum(obj, "ox") + getNum(obj, "x")
		oy := getNum(obj, "oy") + getNum(obj, "y")
		zoom := getNum(obj, "zoom")
		alpha := getNum(obj, "alpha")
		rz := getNum(obj, "rz")
		blitTransformed(outBuf, objBuf, w, h, ox, oy, zoom, alpha, rz)
	}
	return outBuf, nil
}

func getNum(t *lua.LTable, k string) float64 {
	if v, ok := t.RawGetString(k).(lua.LNumber); ok {
		return float64(v)
	}
	return 0
}

func applyAviUtlEffect(px []byte, w, h int, name string, kv map[string]float64) {
	switch {
	case strings.Contains(name, "反転") || strings.Contains(name, "invert"):
		for i := 0; i < len(px); i += 4 {
			if px[i+3] > 0 {
				px[i] = 255 - px[i]
				px[i+1] = 255 - px[i+1]
				px[i+2] = 255 - px[i+2]
			}
		}
	case strings.Contains(name, "ぼかし") || strings.Contains(name, "blur"):
		rad := int(math.Round(kv["範囲"] + kv["radius"]))
		if rad <= 0 {
			rad = 4
		}
		if rad > 16 {
			rad = 16
		}
		tmp := make([]byte, len(px))
		copy(tmp, px)
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				var sr, sg, sb, sa, cnt int
				for dx := -rad; dx <= rad; dx++ {
					sx := clampI(x+dx, 0, w-1)
					idx := (y*w + sx) * 4
					sr += int(tmp[idx])
					sg += int(tmp[idx+1])
					sb += int(tmp[idx+2])
					sa += int(tmp[idx+3])
					cnt++
				}
				di := (y*w + x) * 4
				px[di] = byte(sr / cnt)
				px[di+1] = byte(sg / cnt)
				px[di+2] = byte(sb / cnt)
				px[di+3] = byte(sa / cnt)
			}
		}
	case strings.Contains(name, "モザイク") || strings.Contains(name, "mosaic"):
		sz := int(math.Round(kv["サイズ"] + kv["size"]))
		if sz < 2 {
			sz = 6
		}
		for y := 0; y < h; y++ {
			sy := (y / sz) * sz
			for x := 0; x < w; x++ {
				sx := (x / sz) * sz
				si := (sy*w + sx) * 4
				di := (y*w + x) * 4
				copy(px[di:di+4], px[si:si+4])
			}
		}
	case strings.Contains(name, "色調補正") || strings.Contains(name, "color"):
		bright := kv["明るさ"]
		if bright == 0 {
			bright = 100
		}
		gain := bright / 100.0
		for i := 0; i < len(px); i += 4 {
			px[i] = clampB(float64(px[i]) * gain)
			px[i+1] = clampB(float64(px[i+1]) * gain)
			px[i+2] = clampB(float64(px[i+2]) * gain)
		}
	}
}

func blitTransformed(dst, src []byte, w, h int, ox, oy, zoom, alpha, rzDeg float64) {
	if alpha <= 0 || zoom <= 0.01 {
		return
	}
	if alpha > 1 {
		alpha = 1
	}
	rad := -rzDeg * math.Pi / 180.0
	c, s := math.Cos(rad), math.Sin(rad)
	invZ := 1.0 / zoom
	cx, cy := float64(w)*0.5, float64(h)*0.5
	for y := 0; y < h; y++ {
		dy := (float64(y) - cy - oy) * invZ
		for x := 0; x < w; x++ {
			dx := (float64(x) - cx - ox) * invZ
			sx := int(math.Round(dx*c - dy*s + cx))
			sy := int(math.Round(dx*s + dy*c + cy))
			if sx < 0 || sx >= w || sy < 0 || sy >= h {
				continue
			}
			si := (sy*w + sx) * 4
			sa := (float64(src[si+3]) / 255.0) * alpha
			if sa <= 0 {
				continue
			}
			di := (y*w + x) * 4
			da := float64(dst[di+3]) / 255.0
			inv := 1.0 - sa
			dst[di] = clampB(float64(src[si])*sa + float64(dst[di])*inv)
			dst[di+1] = clampB(float64(src[si+1])*sa + float64(dst[di+1])*inv)
			dst[di+2] = clampB(float64(src[si+2])*sa + float64(dst[di+2])*inv)
			dst[di+3] = clampB((sa + da*inv) * 255.0)
		}
	}
}

func clampI(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clampB(v float64) byte {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return byte(v + 0.5)
}
