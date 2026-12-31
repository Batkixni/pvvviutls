package importer

import (
	"encoding/binary"
	"fmt"
	"image"
	"image/draw"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/oov/psd"

	"avvvi/internal/engine"
)

// PSDFolderMode controls how PSD layer groups are imported.
type PSDFolderMode string

const (
	PSDFolderExpand  PSDFolderMode = "expand"  // Flatten groups as indented layers
	PSDFolderPreComp PSDFolderMode = "precomp" // Convert each group into a nested Pre-Comp
)

// PSDImportOptions configures Zero-CGO PSD/PSB import behavior.
type PSDImportOptions struct {
	FolderMode PSDFolderMode
}

// PSDImportSummary reports what was created when importing a PSD/PSB file.
type PSDImportSummary struct {
	Path          string
	DocWidth      int
	DocHeight     int
	LayersCreated int
	CompsCreated  int
	AssetsCreated int
}

// ImportPSDIntoProject parses a Photoshop .psd / .psb file in pure Go (Zero-CGO),
// extracts per-layer cropped Bounding Box textures (saving RAM), restores coordinates,
// opacity, blend modes (Multiply / Screen / Overlay / Add), Clipping Masks -> Alpha Track Matte,
// and optional Folder-to-PreComp conversion!
func ImportPSDIntoProject(proj *engine.Project, psdPath string, opts PSDImportOptions) (PSDImportSummary, error) {
	var sum PSDImportSummary
	if proj == nil {
		return sum, fmt.Errorf("nil project")
	}
	absPath, err := filepath.Abs(psdPath)
	if err == nil {
		psdPath = absPath
	}
	if opts.FolderMode == "" {
		opts.FolderMode = PSDFolderExpand
	}

	doc, err := decodePSDFile(psdPath)
	if err != nil {
		return sum, err
	}
	docW := doc.Config.Rect.Dx()
	docH := doc.Config.Rect.Dy()
	if docW <= 0 || docH <= 0 {
		return sum, fmt.Errorf("invalid PSD dimensions %dx%d", docW, docH)
	}

	sum.Path = psdPath
	sum.DocWidth = docW
	sum.DocHeight = docH

	proj.Lock()
	defer proj.Unlock()
	proj.EnsureComps()
	sc := proj.Scene
	if sc == nil {
		return sum, fmt.Errorf("project has no active scene")
	}
	dur := sc.DurationFrames
	if dur <= 0 {
		dur = proj.DurationFrames
	}
	if dur <= 0 {
		dur = 300
	}

	baseName := strings.TrimSuffix(filepath.Base(psdPath), filepath.Ext(psdPath))
	idSeq := len(proj.Media) + len(sc.Clips) + 1
	nextID := func(prefix string) string {
		idSeq++
		return fmt.Sprintf("%s-psd-%d", prefix, idSeq)
	}

	var importLayers func(target *engine.Scene, layers []psd.Layer, indent string)
	importLayers = func(target *engine.Scene, layers []psd.Layer, indent string) {
		var lastBaseClipID string
		for i := range layers {
			ly := &layers[i]
			name := strings.TrimSpace(ly.Name)
			if name == "" {
				name = fmt.Sprintf("Layer %d", ly.SeqID)
			}

			if ly.Folder() {
				if opts.FolderMode == PSDFolderPreComp {
					subID := nextID("comp")
					sub := proj.CreateComp(subID, baseName+" / "+name, "", docW, docH, proj.FPS, dur)
					sum.CompsCreated++
					importLayers(sub, ly.Layer, "")
					lIdx := len(target.Layers)
					target.Layers = append(target.Layers, engine.Layer{ID: nextID("l"), Name: indent + name, Index: lIdx})
					cID := nextID("c")
					target.Clips = append(target.Clips, &engine.Clip{
						ID:         cID,
						Name:       indent + name,
						Kind:       engine.ClipKindComp,
						CompID:     subID,
						LayerIndex: lIdx,
						StartFrame: 0,
						Duration:   dur,
						Blend:      mapPSDBlend(ly.BlendMode),
						Enabled:    ly.Visible(),
						Params:     defaultPSDParams(0, 0, 1.0, float64(ly.Opacity)/255.0),
					})
					lastBaseClipID = cID
					sum.LayersCreated++
				} else {
					importLayers(target, ly.Layer, indent+"  ")
				}
				continue
			}

			if !ly.HasImage() || ly.Picker == nil || ly.Rect.Empty() {
				continue
			}
			rgba := imageToRGBA(ly.Picker)
			bw := ly.Rect.Dx()
			bh := ly.Rect.Dy()
			if bw <= 0 || bh <= 0 || len(rgba.Pix) < bw*bh*4 {
				continue
			}
			layerID := extractPSDLayerID(ly)
			assetID := nextID("m")
			asset := &engine.MediaAsset{
				ID:            assetID,
				Name:          fmt.Sprintf("%s · %s", baseName, name),
				Kind:          engine.MediaImage,
				Path:          psdPath,
				Width:         bw,
				Height:        bh,
				PSDSourcePath: psdPath,
				PSDLayerID:    layerID,
				Pixels:        rgba.Pix,
			}
			proj.Media = append(proj.Media, asset)
			sum.AssetsCreated++

			// Convert PSD Bounding Box center into PVVVIUTLS normalized [-1..1] coordinates!
			cx := float64(ly.Rect.Min.X) + float64(bw)*0.5
			cy := float64(ly.Rect.Min.Y) + float64(bh)*0.5
			posX := (cx/float64(docW) - 0.5) * 2.0
			posY := (cy/float64(docH) - 0.5) * 2.0
			// Scale relative to full canvas height/width so MediaFit "contain" preserves exact pixel size.
			scale := float64(bw) / float64(docW)
			if sy := float64(bh) / float64(docH); sy > scale {
				scale = sy
			}
			if scale < 0.01 {
				scale = 0.01
			}
			opacity := float64(ly.Opacity) / 255.0

			lIdx := len(target.Layers)
			target.Layers = append(target.Layers, engine.Layer{ID: nextID("l"), Name: indent + name, Index: lIdx})
			cID := nextID("c")
			clip := &engine.Clip{
				ID:         cID,
				Name:       indent + name,
				Kind:       engine.ClipKindMedia,
				AssetID:    assetID,
				MediaFit:   "contain",
				LayerIndex: lIdx,
				StartFrame: 0,
				Duration:   dur,
				Blend:      mapPSDBlend(ly.BlendMode),
				Enabled:    ly.Visible(),
				Params:     defaultPSDParams(posX, posY, scale, opacity),
			}
			if ly.Clipping && lastBaseClipID != "" {
				clip.TrackMatteClipID = lastBaseClipID
			} else {
				lastBaseClipID = cID
			}
			target.Clips = append(target.Clips, clip)
			sum.LayersCreated++
		}
	}

	importLayers(sc, doc.Layer, "")
	return sum, nil
}

// ReloadPSDInPlace re-decodes a modified .psd/.psb file and hot-replaces ONLY the pixel buffers
// of matching Layer IDs inside Project.Media — preserving 100% of Timeline Keyframes, Masks,
// Effects, Expressions, and Sub-Patches!
func ReloadPSDInPlace(proj *engine.Project, psdPath string) (int, error) {
	if proj == nil {
		return 0, fmt.Errorf("nil project")
	}
	absPath, err := filepath.Abs(psdPath)
	if err == nil {
		psdPath = absPath
	}
	doc, err := decodePSDFile(psdPath)
	if err != nil {
		return 0, err
	}

	byLayerID := make(map[int]*image.RGBA)
	var collect func(layers []psd.Layer)
	collect = func(layers []psd.Layer) {
		for i := range layers {
			ly := &layers[i]
			if ly.Folder() {
				collect(ly.Layer)
				continue
			}
			if ly.HasImage() && ly.Picker != nil && !ly.Rect.Empty() {
				byLayerID[extractPSDLayerID(ly)] = imageToRGBA(ly.Picker)
			}
		}
	}
	collect(doc.Layer)

	updated := 0
	proj.Lock()
	for _, m := range proj.Media {
		if m == nil || m.PSDSourcePath == "" {
			continue
		}
		if !strings.EqualFold(filepath.Clean(m.PSDSourcePath), filepath.Clean(psdPath)) {
			continue
		}
		if rgba, ok := byLayerID[m.PSDLayerID]; ok && rgba != nil {
			m.Width = rgba.Bounds().Dx()
			m.Height = rgba.Bounds().Dy()
			m.Pixels = rgba.Pix
			updated++
		}
	}
	proj.Unlock()
	return updated, nil
}

// PSDWatcher monitors imported .psd/.psb files for external saves and triggers Layer ID hot-reload.
type PSDWatcher struct {
	mu       sync.Mutex
	files    map[string]time.Time
	onChange func(path string)
	stopCh   chan struct{}
	running  bool
}

// NewPSDWatcher creates a lightweight polling file watcher (Zero-CGO, safe against Photoshop atomic saves).
func NewPSDWatcher(onChange func(path string)) *PSDWatcher {
	return &PSDWatcher{
		files:    make(map[string]time.Time),
		onChange: onChange,
	}
}

// Watch adds a .psd/.psb file to the watch list and starts the background poller if needed.
func (w *PSDWatcher) Watch(path string) {
	abs, err := filepath.Abs(path)
	if err == nil {
		path = abs
	}
	var mod time.Time
	if fi, err := os.Stat(path); err == nil {
		mod = fi.ModTime()
	}
	w.mu.Lock()
	w.files[path] = mod
	if !w.running {
		w.running = true
		w.stopCh = make(chan struct{})
		go w.loop(w.stopCh)
	}
	w.mu.Unlock()
}

// Stop terminates the background PSD file watcher cleanly.
func (w *PSDWatcher) Stop() {
	w.mu.Lock()
	if w.running {
		w.running = false
		close(w.stopCh)
	}
	w.mu.Unlock()
}

func (w *PSDWatcher) loop(stopCh chan struct{}) {
	ticker := time.NewTicker(300 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-stopCh:
			return
		case <-ticker.C:
			w.mu.Lock()
			snapshot := make(map[string]time.Time, len(w.files))
			for k, v := range w.files {
				snapshot[k] = v
			}
			w.mu.Unlock()

			for p, prev := range snapshot {
				fi, err := os.Stat(p)
				if err != nil {
					continue
				}
				if fi.ModTime().After(prev) {
					w.mu.Lock()
					w.files[p] = fi.ModTime()
					cb := w.onChange
					w.mu.Unlock()
					if cb != nil {
						cb(p)
					}
				}
			}
		}
	}
}

func decodePSDFile(path string) (*psd.PSD, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	doc, _, err := psd.Decode(f, &psd.DecodeOptions{SkipMergedImage: true})
	if err != nil {
		return nil, fmt.Errorf("decode PSD %q: %w", filepath.Base(path), err)
	}
	return doc, nil
}

func extractPSDLayerID(ly *psd.Layer) int {
	if raw, ok := ly.AdditionalLayerInfo[psd.AdditionalInfoKey("lyid")]; ok && len(raw) >= 4 {
		return int(binary.BigEndian.Uint32(raw[:4]))
	}
	return ly.SeqID
}

func mapPSDBlend(bm psd.BlendMode) engine.BlendMode {
	switch strings.TrimSpace(strings.ToLower(string(bm))) {
	case "mul":
		return engine.BlendMultiply
	case "scrn":
		return engine.BlendScreen
	case "over":
		return engine.BlendOverlay
	case "lddg", "lbrn", "add":
		return engine.BlendAdd
	default:
		return engine.BlendNormal
	}
}

func imageToRGBA(src image.Image) *image.RGBA {
	if src == nil {
		return nil
	}
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
	return dst
}

func defaultPSDParams(posX, posY, scale, opacity float64) []engine.ParamSpec {
	return []engine.ParamSpec{
		{Key: "pos_x", Label: "Position X", Value: posX, Default: posX, Min: -2, Max: 2, Step: 0.01},
		{Key: "pos_y", Label: "Position Y", Value: posY, Default: posY, Min: -2, Max: 2, Step: 0.01},
		{Key: "scale", Label: "Scale", Value: scale, Default: scale, Min: 0.01, Max: 8, Step: 0.01},
		{Key: "rotation", Label: "Rotation", Unit: "°", Value: 0, Default: 0, Min: -360, Max: 360, Step: 1},
		{Key: "opacity", Label: "Opacity", Value: opacity, Default: opacity, Min: 0, Max: 1, Step: 0.01},
	}
}
