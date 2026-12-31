package script

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"avvvi/internal/engine"
	"avvvi/internal/ipc"
)

func TestFiveAviUtlLuaScriptsViaLuaHelperWorker(t *testing.T) {
	luaBin := ipc.ResolveHelperBinary(ipc.HelperLua)
	if luaBin == "" {
		luaBin = filepath.Join("..", "..", "bin", "lua-helper.exe")
	}
	if _, err := os.Stat(luaBin); err != nil {
		t.Skipf("lua-helper.exe not built yet at %s", luaBin)
	}

	scripts := []struct {
		name string
		code string
	}{
		{
			name: "beat_zoom_pump.anm2",
			code: "--track0:Amount,0,200,50\n--track1:BPM,60,240,120\nlocal s = math.sin(obj.time * 6.28)\nobj.zoom = 1.0 + (obj.track0 / 200.0) * math.abs(s)\n",
		},
		{
			name: "mad_camera_shake.anm2",
			code: "--track0:ShakeX,0,40,12\n--track1:ShakeY,0,40,8\nobj.ox = obj.rand(-obj.track0, obj.track0, 1, obj.frame)\nobj.oy = obj.rand(-obj.track1, obj.track1, 2, obj.frame)\n",
		},
		{
			name: "jp_invert_blur.anm2",
			code: "--track0:Blur,0,16,4\n--check0:Invert,1\nif obj.check0 then obj.effect(\"反転\") end\nobj.effect(\"ぼかし\", \"範囲\", obj.track0)\n",
		},
		{
			name: "copybuffer_echo.anm2",
			code: "--track0:Shift,0,20,6\nobj.copybuffer(\"cache:prev\", \"obj\")\nobj.draw(0, 0, 0, 1, 1)\nobj.copybuffer(\"obj\", \"cache:prev\")\nobj.draw(obj.track0, 0, 0, 1, 0.5)\n",
		},
		{
			name: "pixel_rgb_shift.lua",
			code: "--track0:Offset,1,10,3\n--color:Tint,0x60CDFF\nlocal c, a = obj.getpixel(16, 16)\nobj.putpixel(20, 16, 0x60CDFF, 1.0)\n",
		},
	}

	dir := t.TempDir()
	w := ipc.NewFXWorker("lua-test", ipc.HelperLua, luaBin)
	defer w.Close()
	if err := w.Start(context.Background()); err != nil {
		t.Fatalf("lua-helper Start failed: %v", err)
	}

	const width, height = 32, 32
	src := make([]byte, width*height*4)
	for y := 8; y < 24; y++ {
		for x := 8; x < 24; x++ {
			i := (y*width + x) * 4
			src[i], src[i+1], src[i+2], src[i+3] = 220, 100, 80, 255
		}
	}
	dst := make([]byte, len(src))

	for _, sc := range scripts {
		p := filepath.Join(dir, sc.name)
		_ = os.WriteFile(p, []byte(sc.code), 0o644)
		meta := ParseAviUtlScript(sc.name, sc.code)
		if len(meta.Params) == 0 {
			t.Fatalf("%s: expected parsed header params", sc.name)
		}
		manifests, err := w.Load(p)
		if err != nil || len(manifests) == 0 {
			t.Fatalf("%s: lua-helper Load failed: %v", sc.name, err)
		}
		var pset []ipc.ParamSet
		for i, pm := range meta.Params {
			pset = append(pset, ipc.ParamSet{ID: pm.Key, Index: i + 1, Value: pm.Default})
		}
		w.PluginPath = p
		if err := w.RenderFrame(width, height, 0.25, 60.0, pset, src, dst); err != nil {
			t.Fatalf("%s: lua-helper RenderFrame failed: %v", sc.name, err)
		}
		if bytes.Equal(src, dst) {
			t.Fatalf("%s: expected Lua script to transform pixels", sc.name)
		}
	}
}

func TestAviUtlClipMidpointsMultiSegmentEasing(t *testing.T) {
	cl := &engine.Clip{
		ID: "c1", Name: "Midpoint Clip", Kind: engine.ClipKindShape,
		StartFrame: 0, Duration: 120, Enabled: true,
		Params: []engine.ParamSpec{
			{Key: "pos_x", Label: "Position X", Value: 0, Default: 0, Min: -1, Max: 1},
		},
	}
	if !cl.AddMidpoint(40) || !cl.AddMidpoint(80) {
		t.Fatalf("expected AddMidpoint(40) and AddMidpoint(80) to succeed")
	}
	if len(cl.Midpoints) != 2 || cl.Midpoints[0] != 40 || cl.Midpoints[1] != 80 {
		t.Fatalf("unexpected Midpoints: %v", cl.Midpoints)
	}
	// Duplicate midpoint must be ignored cleanly
	if cl.AddMidpoint(40) {
		t.Fatalf("expected duplicate midpoint to return false")
	}
	pos := cl.Param("pos_x")
	if len(pos.Keyframes) != 4 {
		t.Fatalf("expected 4 segment keyframes (0, 40, 80, 119), got %d", len(pos.Keyframes))
	}
}
