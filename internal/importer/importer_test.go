package importer

import (
	"os"
	"path/filepath"
	"testing"

	"avvvi/internal/script"
)

func TestImportAEPXAndEXOAndANM2(t *testing.T) {
	// 1. Test .aepx (After Effects XML format) import
	aepxSample := `<?xml version="1.0" encoding="UTF-8"?>
<AfterEffectsProject>
  <Item>
    <string>Hero Comp</string>
    <Layr><string>Title Text</string></Layr>
    <Layr><string>Glow FX</string></Layr>
  </Item>
</AfterEffectsProject>`
	aepxPath := filepath.Join(t.TempDir(), "sample.aepx")
	_ = os.WriteFile(aepxPath, []byte(aepxSample), 0o644)

	proj, rep, err := ImportAEP(aepxPath)
	if err != nil {
		t.Fatalf("ImportAEP(.aepx) failed: %v", err)
	}
	if rep.LayerCount != 2 || len(proj.Scene.Clips) != 2 {
		t.Fatalf("expected 2 imported AEP layers, got %d", rep.LayerCount)
	}

	// 2. Test AviUtl .exo import with Midpoint (chain=1), Group Control, and Filter Object
	exoSample := `[exedit]
width=1280
height=720
rate=60
length=240
[0]
start=1
end=120
layer=1
[0.0]
_name=グループ制御
X=0.0,120.0,1
拡大率=100.0,150.0,2
[1]
start=1
end=60
layer=2
[1.0]
_name=図形
拡大率=80.0,120.0,2
[2]
start=61
end=180
layer=2
chain=1
[2.0]
_name=図形
拡大率=120.0,90.0,2
[3]
start=1
end=180
layer=3
[3.0]
_name=色ずれ
`
	exoProj, exoRep, err := ParseEXOBytes("test.exo", []byte(exoSample))
	if err != nil {
		t.Fatalf("ParseEXOBytes failed: %v", err)
	}
	if exoProj.Width != 1280 || exoProj.Height != 720 {
		t.Fatalf("unexpected exo dimensions: %dx%d", exoProj.Width, exoProj.Height)
	}
	if exoRep.Midpoints != 1 {
		t.Fatalf("expected 1 midpoint from chain=1, got %d", exoRep.Midpoints)
	}
	if exoRep.ObjectCount != 3 {
		t.Fatalf("expected 3 merged objects, got %d", exoRep.ObjectCount)
	}

	// 3. Test AviUtl2 .anm2 Lua script header parsing (--track / --check)
	anm2 := `
--track0:Amplitude,0,100,25,0.5
--track@speed:Speed,0.1,10,2.0,0.1
--check0:Loop,1
obj.ox = math.sin(obj.time * speed) * Amplitude
`
	meta := script.ParseAviUtlScript("Wave.anm2", anm2)
	if len(meta.Params) != 3 {
		t.Fatalf("expected 3 parsed script params, got %d", len(meta.Params))
	}
	if meta.Params[0].Label != "Amplitude" || meta.Params[0].Default != 25 {
		t.Fatalf("unexpected first track param: %+v", meta.Params[0])
	}
}
