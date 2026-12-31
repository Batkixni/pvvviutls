package importer

import (
	"bytes"
	"encoding/binary"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"avvvi/internal/engine"
)

// writeTestPSD synthesizes a genuine Photoshop 8BPS binary PSD file with 2 layers:
// Layer 0: "Character Base" (Normal, opacity 255, lyid=101, rect 16..112)
// Layer 1: "Multiply Shadow" (Multiply "mul ", opacity 180, Clipping=1, lyid=102, rect 32..96)
func writeTestPSD(t *testing.T, path string, baseCol, shadowCol color.RGBA) {
	t.Helper()

	type spec struct {
		name     string
		lyid     uint32
		top, lft int32
		bot, rgt int32
		blend    string
		opacity  byte
		clipping byte
		col      color.RGBA
	}
	layers := []spec{
		{name: "Character Base", lyid: 101, top: 16, lft: 16, bot: 112, rgt: 112, blend: "norm", opacity: 255, clipping: 0, col: baseCol},
		{name: "Multiply Shadow", lyid: 102, top: 32, lft: 32, bot: 96, rgt: 96, blend: "mul ", opacity: 180, clipping: 1, col: shadowCol},
	}

	var layerInfo bytes.Buffer
	_ = binary.Write(&layerInfo, binary.BigEndian, int16(len(layers)))

	// Layer records
	var chanDataAll bytes.Buffer
	for _, ly := range layers {
		w := int(ly.rgt - ly.lft)
		h := int(ly.bot - ly.top)
		chanBytes := uint32(2 + w*h) // 2 bytes compression (0=raw) + pixel bytes

		_ = binary.Write(&layerInfo, binary.BigEndian, ly.top)
		_ = binary.Write(&layerInfo, binary.BigEndian, ly.lft)
		_ = binary.Write(&layerInfo, binary.BigEndian, ly.bot)
		_ = binary.Write(&layerInfo, binary.BigEndian, ly.rgt)
		_ = binary.Write(&layerInfo, binary.BigEndian, uint16(4)) // A, R, G, B
		for _, chID := range []int16{-1, 0, 1, 2} {
			_ = binary.Write(&layerInfo, binary.BigEndian, chID)
			_ = binary.Write(&layerInfo, binary.BigEndian, chanBytes)
		}
		layerInfo.WriteString("8BIM")
		layerInfo.WriteString(ly.blend)
		layerInfo.WriteByte(ly.opacity)
		layerInfo.WriteByte(ly.clipping)
		layerInfo.WriteByte(0) // flags (visible)
		layerInfo.WriteByte(0) // filler

		var extra bytes.Buffer
		_ = binary.Write(&extra, binary.BigEndian, uint32(0)) // layer mask length
		_ = binary.Write(&extra, binary.BigEndian, uint32(0)) // blending ranges length
		// Pascal string padded to multiple of 4 bytes
		nameLen := len(ly.name)
		extra.WriteByte(byte(nameLen))
		extra.WriteString(ly.name)
		for (1+nameLen)%4 != 0 {
			extra.WriteByte(0)
			nameLen++
		}
		// Additional Layer Info: 'lyid' (persistent Layer ID)
		extra.WriteString("8BIM")
		extra.WriteString("lyid")
		_ = binary.Write(&extra, binary.BigEndian, uint32(4))
		_ = binary.Write(&extra, binary.BigEndian, ly.lyid)

		_ = binary.Write(&layerInfo, binary.BigEndian, uint32(extra.Len()))
		layerInfo.Write(extra.Bytes())

		// Channel pixel data (A, R, G, B), raw compression = 0
		vals := []byte{ly.col.A, ly.col.R, ly.col.G, ly.col.B}
		for _, v := range vals {
			_ = binary.Write(&chanDataAll, binary.BigEndian, uint16(0))
			chanDataAll.Write(bytes.Repeat([]byte{v}, w*h))
		}
	}
	layerInfo.Write(chanDataAll.Bytes())
	if layerInfo.Len()%2 != 0 {
		layerInfo.WriteByte(0)
	}

	var layerMaskSec bytes.Buffer
	_ = binary.Write(&layerMaskSec, binary.BigEndian, uint32(layerInfo.Len()))
	layerMaskSec.Write(layerInfo.Bytes())
	_ = binary.Write(&layerMaskSec, binary.BigEndian, uint32(0)) // global layer mask info

	var out bytes.Buffer
	// 1. File Header (26 bytes)
	out.WriteString("8BPS")
	_ = binary.Write(&out, binary.BigEndian, uint16(1))   // version 1 (PSD)
	out.Write(make([]byte, 6))                             // reserved
	_ = binary.Write(&out, binary.BigEndian, uint16(4))   // channels
	_ = binary.Write(&out, binary.BigEndian, uint32(128)) // height
	_ = binary.Write(&out, binary.BigEndian, uint32(128)) // width
	_ = binary.Write(&out, binary.BigEndian, uint16(8))   // depth
	_ = binary.Write(&out, binary.BigEndian, uint16(3))   // RGB color mode
	// 2. Color Mode Data (empty)
	_ = binary.Write(&out, binary.BigEndian, uint32(0))
	// 3. Image Resources (empty)
	_ = binary.Write(&out, binary.BigEndian, uint32(0))
	// 4. Layer and Mask Info
	_ = binary.Write(&out, binary.BigEndian, uint32(layerMaskSec.Len()))
	out.Write(layerMaskSec.Bytes())
	// 5. Merged Image Data (raw zeros, skipped on decode)
	_ = binary.Write(&out, binary.BigEndian, uint16(0))
	out.Write(make([]byte, 4*128*128))

	if err := os.WriteFile(path, out.Bytes(), 0o644); err != nil {
		t.Fatalf("write test psd: %v", err)
	}
}

func TestPSDImportClippingMaskAndHotReloadPreservesKeyframes(t *testing.T) {
	dir := t.TempDir()
	psdPath := filepath.Join(dir, "character.psd")
	writeTestPSD(t, psdPath, color.RGBA{R: 220, G: 40, B: 60, A: 255}, color.RGBA{R: 40, G: 40, B: 90, A: 255})

	proj := engine.NewEmptyProject("PSD Test", "Main", 128, 128, 60, 120, true)
	sum, err := ImportPSDIntoProject(proj, psdPath, PSDImportOptions{FolderMode: PSDFolderExpand})
	if err != nil {
		t.Fatalf("ImportPSDIntoProject failed: %v", err)
	}
	if sum.LayersCreated != 2 || sum.AssetsCreated != 2 {
		t.Fatalf("unexpected PSD summary: %+v", sum)
	}

	baseClip := proj.Scene.Clips[0]
	shadowClip := proj.Scene.Clips[1]
	if shadowClip.Blend != engine.BlendMultiply {
		t.Fatalf("expected Multiply blend mode on shadow clip, got %s", shadowClip.Blend)
	}
	if shadowClip.TrackMatteClipID != baseClip.ID {
		t.Fatalf("expected Clipping Mask TrackMatteClipID=%s, got %q", baseClip.ID, shadowClip.TrackMatteClipID)
	}

	// Attach animation keyframes to baseClip BEFORE external PSD modification!
	posX := baseClip.Param("pos_x")
	posX.Keyframes = []engine.Keyframe{
		{Frame: 0, Value: -0.4, Easing: engine.EasingEaseOut},
		{Frame: 60, Value: 0.4, Easing: engine.EasingLinear},
	}

	// Externally overwrite the .psd with a brand-new GREEN base color!
	writeTestPSD(t, psdPath, color.RGBA{R: 20, G: 230, B: 90, A: 255}, color.RGBA{R: 40, G: 40, B: 90, A: 255})

	reloaded, err := ReloadPSDInPlace(proj, psdPath)
	if err != nil {
		t.Fatalf("ReloadPSDInPlace failed: %v", err)
	}
	if reloaded != 2 {
		t.Fatalf("expected 2 PSD layer textures hot-reloaded, got %d", reloaded)
	}

	// Verify base pixel updated to GREEN while ALL Keyframes remained untouched!
	baseAsset := proj.MediaByID(baseClip.AssetID)
	if baseAsset == nil || baseAsset.Pixels[1] < 200 || baseAsset.Pixels[0] > 40 {
		t.Fatalf("expected hot-reloaded green pixel, got %v", baseAsset.Pixels[:4])
	}
	if len(baseClip.Param("pos_x").Keyframes) != 2 || baseClip.Param("pos_x").Keyframes[1].Value != 0.4 {
		t.Fatalf("hot-reload corrupted keyframes: %+v", baseClip.Param("pos_x").Keyframes)
	}
}

func TestSVGPathImportToNativeVectorClip(t *testing.T) {
	dir := t.TempDir()
	svgPath := filepath.Join(dir, "badge.svg")
	svgData := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 200 200">
  <path id="star_curve" d="M 100 10 C 140 10 190 60 190 100 L 100 190 Q 10 140 10 100 Z" fill="#60CDFF" stroke="#FFFFFF"/>
  <rect x="20" y="20" width="60" height="40" fill="none" stroke="#FF00AA"/>
</svg>`
	_ = os.WriteFile(svgPath, []byte(svgData), 0o644)

	proj := engine.NewEmptyProject("SVG Test", "Main", 640, 360, 60, 120, true)
	n, err := ImportSVGIntoProject(proj, svgPath)
	if err != nil {
		t.Fatalf("ImportSVGIntoProject failed: %v", err)
	}
	if n != 2 || len(proj.Scene.Clips) != 2 {
		t.Fatalf("expected 2 SVG vector clips, got n=%d clips=%d", n, len(proj.Scene.Clips))
	}
	if len(proj.Scene.Clips[0].PathPoints) < 12 {
		t.Fatalf("expected subdivided Bezier PathPoints, got %d", len(proj.Scene.Clips[0].PathPoints))
	}
}
