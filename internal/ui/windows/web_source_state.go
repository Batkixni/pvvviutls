package windows

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"avvvi/internal/engine"
	"avvvi/internal/importer"
	"avvvi/internal/ipc"
	"avvvi/internal/param"
	"avvvi/internal/websource"
)

// ImportWebSource loads a folder containing `pvv-web.json` (or a direct `pvv-web.json` file),
// creates a native transparent ClipKindWeb layer on the Timeline, and auto-generates Inspector
// controls (keyframeable + goja expression-ready) directly from the manifest's ParamSchema!
func (s *StudioState) ImportWebSource(dirOrManifestPath string) (string, error) {
	mf, _, err := websource.LoadManifest(dirOrManifestPath)
	if err != nil {
		return "", err
	}
	absPath, err := filepath.Abs(dirOrManifestPath)
	if err != nil {
		absPath = dirOrManifestPath
	}

	s.PushUndo()
	s.nextID++
	clipID := fmt.Sprintf("clip-web-%d", s.nextID)
	layerID := fmt.Sprintf("layer-web-%d", s.nextID)

	params := []engine.ParamSpec{
		{Key: "pos_x", Label: "Position X", Value: 0, Default: 0, Min: -1, Max: 1, Step: 0.01},
		{Key: "pos_y", Label: "Position Y", Value: 0, Default: 0, Min: -1, Max: 1, Step: 0.01},
		{Key: "scale", Label: "Scale", Value: 1, Default: 1, Min: 0.05, Max: 4, Step: 0.01},
		{Key: "rotation", Label: "Rotation", Unit: "°", Value: 0, Default: 0, Min: -360, Max: 360, Step: 1},
		{Key: "opacity", Label: "Opacity", Value: 1, Default: 1, Min: 0, Max: 1, Step: 0.01},
	}
	webStrings := make(map[string]string)

	for _, d := range mf.Params {
		switch d.Kind {
		case param.KindFloat, param.KindInt, param.KindBool, param.KindSelect, param.KindTrigger:
			minV, maxV := 0.0, 100.0
			if d.Min != nil {
				minV = *d.Min
			}
			if d.Max != nil {
				maxV = *d.Max
			}
			step := d.Step
			if step <= 0 {
				if d.Kind == param.KindInt || d.Kind == param.KindBool || d.Kind == param.KindSelect {
					step = 1
				} else {
					step = 0.05
				}
			}
			if d.Kind == param.KindBool {
				minV, maxV = 0, 1
			} else if d.Kind == param.KindSelect && len(d.Options) > 0 {
				minV, maxV = 0, float64(len(d.Options)-1)
			}
			params = append(params, engine.ParamSpec{
				Key:        "web_" + d.ID,
				Label:      d.Name,
				Unit:       d.Unit,
				Value:      d.Default.AsFloat(),
				Default:    d.Default.AsFloat(),
				Min:        minV,
				Max:        maxV,
				Step:       step,
				PluginType: string(d.Kind),
				Options:    d.Options,
			})
		default:
			webStrings[d.ID] = d.Default.AsString()
		}
	}

	s.Project.Lock()
	layerIdx := len(s.Project.Scene.Layers)
	s.Project.Scene.Layers = append(s.Project.Scene.Layers, engine.Layer{
		ID:    layerID,
		Name:  mf.Name,
		Index: layerIdx,
	})
	dur := s.Project.DurationFrames
	if dur <= 0 {
		dur = 300
	}
	s.Project.Scene.Clips = append(s.Project.Scene.Clips, &engine.Clip{
		ID:              clipID,
		Name:            mf.Name,
		Kind:            engine.ClipKindWeb,
		LayerIndex:      layerIdx,
		StartFrame:      0,
		Duration:        dur,
		Blend:           engine.BlendNormal,
		WebManifestPath: absPath,
		WebStrings:      webStrings,
		Params:          params,
		Enabled:         true,
	})
	s.Project.Unlock()

	s.SelectClip(clipID)
	s.ExpandedLayers[layerIdx] = true
	s.ExpandedRevSig.Update(func(v int) int { return v + 1 })
	s.StatusSig.Set("Loaded Web Source: " + mf.Name)
	s.MarkDirty()
	return clipID, nil
}

// ensureWebWorker returns a running out-of-process WebWorker for clipID + manifestPath.
func (s *StudioState) ensureWebWorker(clipID, manifestPath string) (*websource.WebWorker, error) {
	s.webMu.Lock()
	if s.webWorkers == nil {
		s.webWorkers = make(map[string]*websource.WebWorker)
	}
	if w, ok := s.webWorkers[clipID]; ok && w != nil {
		st, _, _ := w.State()
		if st == ipc.StateRunning {
			s.webMu.Unlock()
			return w, nil
		}
		w.Close()
		delete(s.webWorkers, clipID)
	}
	s.webMu.Unlock()

	mf, entry, err := websource.LoadManifest(manifestPath)
	if err != nil {
		return nil, err
	}
	w := websource.NewWebWorker(mf, entry)
	if err := w.Start(context.Background()); err != nil {
		return nil, err
	}
	s.webMu.Lock()
	s.webWorkers[clipID] = w
	s.webMu.Unlock()
	return w, nil
}

// TriggerWebSource fires `window.pvv.onTrigger(triggerID)` on an active Web Source clip.
func (s *StudioState) TriggerWebSource(clipID, triggerID string) ([]websource.EmittedEvent, error) {
	s.webMu.Lock()
	w := s.webWorkers[clipID]
	s.webMu.Unlock()
	if w == nil {
		return nil, fmt.Errorf("web worker not running for clip %q", clipID)
	}
	evs, err := w.Trigger(triggerID)
	if err == nil {
		s.MarkDirty()
	}
	return evs, err
}

// ShutdownWebWorkers terminates all out-of-process Web Source workers cleanly.
func (s *StudioState) ShutdownWebWorkers() {
	s.webMu.Lock()
	defer s.webMu.Unlock()
	for id, w := range s.webWorkers {
		if w != nil {
			w.Close()
		}
		delete(s.webWorkers, id)
	}
}

func isWebSourceDropPath(p string) bool {
	if strings.EqualFold(filepath.Base(p), "pvv-web.json") {
		return true
	}
	if fi, err := os.Stat(p); err == nil && fi.IsDir() {
		if _, err := os.Stat(filepath.Join(p, "pvv-web.json")); err == nil {
			return true
		}
	}
	return false
}

// ImportPSDFile imports a .psd / .psb file in pure Go and registers it with PSDWatcher
// for automatic Layer ID texture hot-reloading while preserving all keyframes and effects.
func (s *StudioState) ImportPSDFile(psdPath, folderMode string) (importer.PSDImportSummary, error) {
	s.PushUndo()
	mode := importer.PSDFolderExpand
	if folderMode == string(importer.PSDFolderPreComp) {
		mode = importer.PSDFolderPreComp
	}
	sum, err := importer.ImportPSDIntoProject(s.Project, psdPath, importer.PSDImportOptions{FolderMode: mode})
	if err != nil {
		return sum, err
	}
	if s.psdWatcher == nil {
		s.psdWatcher = importer.NewPSDWatcher(func(changedPath string) {
			n, rerr := importer.ReloadPSDInPlace(s.Project, changedPath)
			if rerr == nil && n > 0 {
				apply := func() {
					s.StatusSig.Set(fmt.Sprintf("Hot-reloaded %d PSD layers from %s", n, filepath.Base(changedPath)))
					s.MarkDirty()
				}
				if s.Manager != nil {
					s.Manager.RunOnMainAsync(apply)
				} else {
					apply()
				}
			}
		})
	}
	s.psdWatcher.Watch(sum.Path)
	s.MediaRevSig.Update(func(v int) int { return v + 1 })
	s.ExpandedRevSig.Update(func(v int) int { return v + 1 })
	s.StatusSig.Set(fmt.Sprintf("Imported PSD: %d layers (%dx%d)", sum.LayersCreated, sum.DocWidth, sum.DocHeight))
	s.MarkDirty()
	return sum, nil
}

// ImportSVGFile imports an SVG file as lossless native Pen Path vector layers.
func (s *StudioState) ImportSVGFile(svgPath string) (int, error) {
	s.PushUndo()
	n, err := importer.ImportSVGIntoProject(s.Project, svgPath)
	if err != nil {
		return 0, err
	}
	s.ExpandedRevSig.Update(func(v int) int { return v + 1 })
	s.StatusSig.Set(fmt.Sprintf("Imported %d SVG vector paths", n))
	s.MarkDirty()
	return n, nil
}
