package windows

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"avvvi/internal/engine"
	"avvvi/internal/ipc"
	"avvvi/internal/plugins"
)

// RecentProjectEntry records a recently opened or saved .pvv project for the Opening Panel.
type RecentProjectEntry struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	UpdatedAt string `json:"updated_at"`
}

// FXDragPayload carries an effect being dragged from the Effects panel onto a Timeline layer or Inspector.
type FXDragPayload struct {
	Active         bool
	Kind           string // built-in kind ("blur", "glow", ...) or "plugin"
	Name           string
	PluginPath     string
	PluginEffectID string
	PluginHelper   string
}

func recentProjectsPath() string {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		cfgDir = "."
	}
	return filepath.Join(cfgDir, "pvvviutls", "recent_projects.json")
}

// LoadRecentProjects reads the persisted recent .pvv project list from disk.
func LoadRecentProjects() []RecentProjectEntry {
	raw, err := os.ReadFile(recentProjectsPath())
	if err != nil {
		return nil
	}
	var list []RecentProjectEntry
	if json.Unmarshal(raw, &list) != nil {
		return nil
	}
	out := make([]RecentProjectEntry, 0, len(list))
	for _, it := range list {
		if it.Path != "" {
			if _, err := os.Stat(it.Path); err == nil {
				out = append(out, it)
			}
		}
	}
	return out
}

// RecordRecentProject prepends path to the persisted recent project list (max 12 entries).
func (s *StudioState) RecordRecentProject(path string) {
	path = strings.TrimSpace(path)
	if path == "" {
		return
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	list := LoadRecentProjects()
	entry := RecentProjectEntry{
		Name:      strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)),
		Path:      path,
		UpdatedAt: time.Now().Format("2006-01-02 15:04"),
	}
	next := []RecentProjectEntry{entry}
	for _, it := range list {
		if !strings.EqualFold(it.Path, path) && len(next) < 12 {
			next = append(next, it)
		}
	}
	_ = os.MkdirAll(filepath.Dir(recentProjectsPath()), 0o755)
	if raw, err := json.MarshalIndent(next, "", "  "); err == nil {
		_ = os.WriteFile(recentProjectsPath(), raw, 0o644)
	}
	s.RecentProjects = next
	if s.RecentRevSig != nil {
		s.RecentRevSig.Update(func(v int) int { return v + 1 })
	}
}

// CreateNewProject replaces the active document with a fresh empty Project & Composition.
func (s *StudioState) CreateNewProject(projName, compName string, w, h int, fps float64, dur int, stackTop bool) {
	if w < 160 {
		w = 1920
	}
	if h < 90 {
		h = 1080
	}
	w -= w % 2
	h -= h % 2
	if fps <= 0 {
		fps = 60
	}
	if dur < 30 {
		dur = 300
	}
	proj := engine.NewEmptyProject(projName, compName, w, h, fps, dur, stackTop)
	s.Project = proj
	s.ProjectPathSig.Set("")
	s.UnsavedSig.Set(false)
	s.undoStack = nil
	s.redoStack = nil
	s.ActiveCompSig.Set(proj.ActiveCompID)
	s.StackTopFirstSig.Set(stackTop)
	s.MotionBlurSig.Set(false)
	s.PlayingSig.Set(false)
	s.SyncAudioPlayback()
	s.FrameSig.Set(0)
	s.FPSSig.Set(fps)
	s.WorkStartSig.Set(0)
	s.WorkEndSig.Set(dur)
	s.SelectedClipSig.Set("")
	if s.SelectedMaskID != nil {
		s.SelectedMaskID.Set("")
	}
	s.SelectedNodeSig.Set("")
	s.InspectNodeOnlySig.Set("")
	s.SelectedClips = map[string]bool{}
	s.SelectedKFs = map[KeyframeRef]bool{}
	s.ExpandedLayers = map[int]bool{}
	s.PinnedClipIDs = nil

	if w >= 1280 {
		s.ProxyScaleSig.Set(engine.ProxyHalf)
	} else {
		s.ProxyScaleSig.Set(engine.ProxyFull)
	}
	s.previewRGBA = image.NewRGBA(image.Rect(0, 0, w, h))
	s.previewBitmap = ui.NewBitmap(s.previewRGBA)
	s.Cache.Invalidate()
	engine.ClearVideoCache()
	engine.ClearAudioCache()
	s.resetLiveGraphForProject()

	s.MediaRevSig.Update(func(v int) int { return v + 1 })
	s.ExpandedRevSig.Update(func(v int) int { return v + 1 })
	s.GraphRevSig.Update(func(v int) int { return v + 1 })
	s.SelectionRevSig.Update(func(v int) int { return v + 1 })
	s.StatusSig.Set(fmt.Sprintf("New project: %s  %dx%d  %.0ffps", compName, w, h, fps))
	s.RenderPreviewFrame()
	s.PreviewRevSig.Update(func(v int) int { return v + 1 })
	s.ParamRevSig.Update(func(v int) int { return v + 1 })
}

// OpenCompSettingsDialog opens the per-composition settings window either to create a new Comp
// (when createNew == true) or edit an existing Comp's settings (when compID != "").
func (s *StudioState) OpenCompSettingsDialog(compID string, createNew bool) {
	s.CompDialogCreateSig.Set(createNew)
	s.CompDialogTargetSig.Set(compID)
	s.CompDialogRevSig.Update(func(v int) int { return v + 1 })
	if s.Manager != nil {
		s.Manager.SetVisible(WinCompSettings, true)
	}
}

// UpdateCompSettings updates an individual Composition's Name, Resolution, FPS, Duration, and Optics.
func (s *StudioState) UpdateCompSettings(compID, name string, w, h int, fps float64, dur int, motionBlur bool, shutterAngle, slowFPS float64) bool {
	if w < 160 {
		w = 160
	}
	if h < 90 {
		h = 90
	}
	w -= w % 2
	h -= h % 2
	if fps < 1 {
		fps = 60
	}
	if dur < 30 {
		dur = 30
	}
	if shutterAngle < 0 {
		shutterAngle = 0
	}
	if shutterAngle > 360 {
		shutterAngle = 360
	}
	if slowFPS < 0 {
		slowFPS = 0
	}

	s.PushUndo()
	s.Project.Lock()
	sc := s.Project.CompByID(compID)
	if sc == nil {
		s.Project.Unlock()
		return false
	}
	if strings.TrimSpace(name) != "" {
		sc.Name = strings.TrimSpace(name)
	}
	sc.Width = w
	sc.Height = h
	sc.FPS = fps
	sc.DurationFrames = dur
	sc.MotionBlurEnabled = motionBlur
	sc.ShutterAngle = shutterAngle
	sc.SlowShutterFPS = slowFPS

	isActive := s.Project.Scene != nil && s.Project.Scene.ID == sc.ID
	if isActive {
		s.Project.Width = w
		s.Project.Height = h
		s.Project.FPS = fps
		s.Project.DurationFrames = dur
		s.Project.MotionBlurEnabled = motionBlur
		s.Project.ShutterAngle = shutterAngle
		s.Project.SlowShutterFPS = slowFPS
	}
	s.Project.Unlock()

	if isActive {
		s.MotionBlurSig.Set(motionBlur)
		s.WorkEndSig.Set(dur)
		if w >= 1280 && s.ProxyScaleSig.Peek() == engine.ProxyFull {
			s.ProxyScaleSig.Set(engine.ProxyHalf)
		}
	}
	s.MediaRevSig.Update(func(v int) int { return v + 1 })
	s.StatusSig.Set(fmt.Sprintf("Updated composition %s  %dx%d  %.0ffps", sc.Name, w, h, fps))
	s.MarkDirty()
	return true
}

// HandleDroppedFiles processes OS Explorer drag-and-drop files onto any PVVVIUTLS window!
func (s *StudioState) HandleDroppedFiles(paths []string, addToTimeline bool) int {
	imported := 0
	for _, p := range paths {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		ext := strings.ToLower(filepath.Ext(p))
		lowerPath := strings.ToLower(p)
		switch {
		case isWebSourceDropPath(p):
			if _, err := s.ImportWebSource(p); err == nil {
				imported++
			}
		case ext == ".pvv" || ext == ".avvvi":
			if err := s.OpenProjectFile(p); err == nil {
				if s.Manager != nil {
					s.Manager.EnterEditor()
				}
				imported++
			}
		case ext == ".aex" || ext == ".plugin" || ext == ".ofx" || strings.HasSuffix(lowerPath, ".ofx.bundle"):
			cid := s.resolveEffectTargetClip("")
			if cid != "" {
				if err := s.AddPluginEffectToClip(cid, p, ""); err == nil {
					imported++
				}
			} else {
				helper := ipc.DetectHelperKind("", p)
				newCID, _ := s.AddQuickNode(filepath.Base(p), engine.NodePluginWorker, engine.ClipKindPlugin, helper)
				if err := s.LoadPluginIntoClip(newCID, p, ""); err == nil {
					imported++
				}
			}
		case ext == ".psd" || ext == ".psb":
			if _, err := s.ImportPSDFile(p, "expand"); err == nil {
				imported++
			}
		case ext == ".svg":
			if _, err := s.ImportSVGFile(p); err == nil {
				imported++
			}
		case ext == ".pvv-rig":
			if _, err := s.ImportRigFile(p); err == nil {
				imported++
			}
		case ext == ".anm2" || ext == ".lua":
			if raw, err := os.ReadFile(p); err == nil {
				s.LoadLuaScript(filepath.Base(p), string(raw))
				imported++
			}
		case ext == ".mp4" || ext == ".mov" || ext == ".mkv" || ext == ".webm" || ext == ".avi" ||
			ext == ".png" || ext == ".jpg" || ext == ".jpeg" || ext == ".wav" || ext == ".mp3" || ext == ".flac" || ext == ".ogg" || ext == ".m4a" || ext == ".aac":
			if n := s.ImportMediaFiles([]string{p}, addToTimeline); n > 0 {
				imported += n
			}
		}
	}
	if imported > 0 {
		s.StatusSig.Set(fmt.Sprintf("Imported %d dropped file", imported))
	}
	return imported
}

// --- Stackable Layer Effects (Built-in FX + .aex / .ofx Plugins) ---

// BeginFXDrag starts an internal drag operation from the Effects panel.
func (s *StudioState) BeginFXDrag(payload FXDragPayload) {
	payload.Active = true
	s.FXDragSig.Set(payload)
}

// resolveEffectTargetClip returns clipID, falling back to SelectedClipSig or the first visual clip in the comp.
func (s *StudioState) resolveEffectTargetClip(clipID string) string {
	if clipID != "" {
		return clipID
	}
	if sel := s.SelectedClipSig.Peek(); sel != "" {
		return sel
	}
	s.Project.RLock()
	defer s.Project.RUnlock()
	if s.Project.Scene != nil {
		for _, cl := range s.Project.Scene.Clips {
			if cl != nil && cl.Kind != engine.ClipKindCamera && cl.Kind != engine.ClipKindGroup {
				return cl.ID
			}
		}
	}
	return ""
}

// CancelFXDrag clears any active internal effect drag and hover highlights.
func (s *StudioState) CancelFXDrag() {
	if s.FXDragSig.Peek().Active {
		s.FXDragSig.Set(FXDragPayload{})
	}
	if s.FXDragHoverClipID.Peek() != "" {
		s.FXDragHoverClipID.Set("")
	}
	if s.FXDragHoverWin.Peek() != "" {
		s.FXDragHoverWin.Set("")
	}
}

// ApplyFXDragToClip drops the currently dragged effect onto targetClipID and clears drag state.
func (s *StudioState) ApplyFXDragToClip(targetClipID string) bool {
	p := s.FXDragSig.Peek()
	s.CancelFXDrag()
	if !p.Active {
		return false
	}
	targetClipID = s.resolveEffectTargetClip(targetClipID)
	if targetClipID == "" {
		return false
	}
	if p.Kind == "plugin" {
		return s.AddPluginEffectToClip(targetClipID, p.PluginPath, p.PluginEffectID) == nil
	}
	return s.AddBuiltinEffectToClip(targetClipID, p.Kind, p.Name) != ""
}

// AddBuiltinEffectToClip stacks a built-in effect onto clipID (visible in BOTH Inspector & Timeline!).
func (s *StudioState) AddBuiltinEffectToClip(clipID, kind, name string) string {
	clipID = s.resolveEffectTargetClip(clipID)
	if clipID == "" {
		s.StatusSig.Set("Add a layer first to apply effect")
		return ""
	}
	s.PushUndo()
	s.nextID++
	efID := fmt.Sprintf("fx-%d", s.nextID)
	ef := engine.DefaultClipEffect(efID, kind, name)

	s.Project.Lock()
	cl := s.Project.ClipByID(clipID)
	if cl == nil {
		s.Project.Unlock()
		return ""
	}
	cl.Effects = append(cl.Effects, ef)
	s.ExpandedLayers[cl.LayerIndex] = true
	layerName := cl.Name
	s.Project.Unlock()

	s.SelectClip(clipID)
	s.ExpandedRevSig.Update(func(v int) int { return v + 1 })
	s.EffectsRevSig.Update(func(v int) int { return v + 1 })
	s.StatusSig.Set(fmt.Sprintf("Added %s to %s", ef.Name, layerName))
	s.MarkDirty()
	return efID
}

// AddPluginEffectToClip loads a real .aex / .ofx / .ofx.bundle plugin via fx-helpers
// and stacks it directly onto ANY layer (including video, image, text, shape, solid, or pre-comp!).
func (s *StudioState) AddPluginEffectToClip(clipID, pluginPath, effectID string) error {
	clipID = s.resolveEffectTargetClip(clipID)
	if clipID == "" {
		s.StatusSig.Set("Add a layer first to apply plugin")
		return fmt.Errorf("select a layer first")
	}
	kind := ipc.DetectHelperKind("", pluginPath)
	if kind != ipc.HelperEC {
		absPath, err := filepath.Abs(pluginPath)
		if err == nil {
			pluginPath = filepath.Clean(absPath)
		} else {
			pluginPath = filepath.Clean(pluginPath)
		}
	}

	s.nextID++
	efID := fmt.Sprintf("fx-%d", s.nextID)
	workerKey := clipID + ":" + efID

	var chosen ipc.EffectManifest
	haveCached := false
	if effectID != "" {
		if m, ok := s.ofxManifestCache[effectID]; ok {
			chosen = m
			haveCached = true
		}
	}

	if !haveCached {
		w := s.Supervisor.EnsurePluginWorker(context.Background(), workerKey, kind, pluginPath, effectID)
		manifests, lerr := w.Load(pluginPath)
		if lerr != nil {
			s.StatusSig.Set("Plugin load failed: " + lerr.Error())
			return lerr
		}
		if len(manifests) == 0 {
			err := fmt.Errorf("no effects found in %s", filepath.Base(pluginPath))
			s.StatusSig.Set(err.Error())
			return err
		}
		chosen = manifests[0]
		if effectID != "" {
			for _, m := range manifests {
				if m.ID == effectID {
					chosen = m
					break
				}
			}
		}
	}

	params := buildPluginParamSpecs(chosen.Params)
	effName := strings.TrimSpace(chosen.Name)
	if effName == "" {
		effName = strings.TrimSuffix(filepath.Base(pluginPath), filepath.Ext(pluginPath))
	}

	s.PushUndo()
	s.Project.Lock()
	cl := s.Project.ClipByID(clipID)
	if cl == nil {
		s.Project.Unlock()
		return fmt.Errorf("clip not found: %s", clipID)
	}
	cl.Effects = append(cl.Effects, engine.ClipEffect{
		ID:              efID,
		Name:            effName,
		Kind:            "plugin",
		Enabled:         true,
		PluginPath:      pluginPath,
		PluginEffectID:  chosen.ID,
		PluginHelper:    string(kind),
		PluginHasDialog: chosen.HasDialog,
		Params:          params,
	})
	s.ExpandedLayers[cl.LayerIndex] = true
	layerName := cl.Name
	s.Project.Unlock()

	s.SelectClip(clipID)
	s.ExpandedRevSig.Update(func(v int) int { return v + 1 })
	s.EffectsRevSig.Update(func(v int) int { return v + 1 })
	s.StatusSig.Set(fmt.Sprintf("Applied %s to %s", effName, layerName))

	// If we used the cached OFX manifest, warm up & load the out-of-process worker cleanly
	// in the background so the UI responds instantly and Preview re-renders once ready!
	if haveCached {
		go func() {
			w := s.Supervisor.EnsurePluginWorker(context.Background(), workerKey, kind, pluginPath, chosen.ID)
			if w != nil {
				_, _ = w.Load(pluginPath)
			}
			if s.Manager != nil {
				s.Manager.RunOnMainAsync(func() {
					s.MarkDirty()
				})
			}
		}()
		s.ParamRevSig.Update(func(v int) int { return v + 1 })
		return nil
	}

	s.MarkDirty()
	return nil
}

func buildPluginParamSpecs(descs []ipc.ParamDescriptor) []engine.ParamSpec {
	out := make([]engine.ParamSpec, 0, len(descs))
	for i, d := range descs {
		key := fmt.Sprintf("fx_%d", d.Index)
		if d.ID != "" {
			key = "fx_" + d.ID
		} else if d.Index == 0 {
			key = fmt.Sprintf("fx_p%d", i)
		}
		def := d.DefaultFloat()
		minV, maxV := d.Min, d.Max
		step := 0.05
		unit := ""
		switch {
		case d.Type == "angle" || d.Aex == "angle":
			if maxV <= minV {
				minV, maxV = -720, 720
			}
			step = 1.0
			unit = "°"
		case d.Type == "checkbox" || d.Aex == "checkbox":
			minV, maxV, step = 0, 1, 1
		case d.Type == "popup" || d.Aex == "popup":
			minV = 0
			maxV = float64(max(0, len(d.Options)-1))
			step = 1
		case d.Integer || d.Aex == "int":
			if maxV <= minV {
				maxV = minV + 100
			}
			step = 1
		default:
			if maxV <= minV {
				minV, maxV = 0, 100
			}
			span := maxV - minV
			if span <= 2.0 {
				step = 0.01
			} else if span <= 20.0 {
				step = 0.1
			} else if span <= 200.0 {
				step = 0.5
			} else {
				step = math.Round(span / 200.0)
				if step < 1 {
					step = 1
				}
			}
		}
		out = append(out, engine.ParamSpec{
			Key:           key,
			Label:         d.Name,
			Unit:          unit,
			Value:         def,
			Default:       def,
			Min:           minV,
			Max:           maxV,
			Step:          step,
			PluginGroup:   d.Group,
			PluginType:    d.Type,
			PluginAex:     d.Aex,
			PluginIndex:   d.Index,
			PluginParamID: d.ID,
			Options:       append([]string(nil), d.Options...),
		})
	}
	return out
}

// RemoveClipEffect deletes a stacked effect from clipID by index.
func (s *StudioState) RemoveClipEffect(clipID string, effectIdx int) {
	s.PushUndo()
	s.Project.Lock()
	if cl := s.Project.ClipByID(clipID); cl != nil && effectIdx >= 0 && effectIdx < len(cl.Effects) {
		cl.Effects = append(cl.Effects[:effectIdx], cl.Effects[effectIdx+1:]...)
	}
	s.Project.Unlock()
	s.ExpandedRevSig.Update(func(v int) int { return v + 1 })
	s.EffectsRevSig.Update(func(v int) int { return v + 1 })
	s.MarkDirty()
}

// MoveClipEffect reorders a stacked effect up or down inside clipID.Effects.
func (s *StudioState) MoveClipEffect(clipID string, effectIdx, delta int) {
	s.PushUndo()
	s.Project.Lock()
	if cl := s.Project.ClipByID(clipID); cl != nil {
		dst := effectIdx + delta
		if effectIdx >= 0 && effectIdx < len(cl.Effects) && dst >= 0 && dst < len(cl.Effects) {
			cl.Effects[effectIdx], cl.Effects[dst] = cl.Effects[dst], cl.Effects[effectIdx]
		}
	}
	s.Project.Unlock()
	s.ExpandedRevSig.Update(func(v int) int { return v + 1 })
	s.EffectsRevSig.Update(func(v int) int { return v + 1 })
	s.MarkDirty()
}

// SetClipEffectParam updates a stacked effect parameter (auto-keyframing if animated).
func (s *StudioState) SetClipEffectParam(clipID, effectID, paramKey string, nextVal float64, interactive bool) {
	f := s.FrameSig.Peek()
	s.Project.Lock()
	if cl := s.Project.ClipByID(clipID); cl != nil {
		lf := max(0, f-cl.StartFrame)
		for ei := range cl.Effects {
			if cl.Effects[ei].ID == effectID {
				if p := cl.Effects[ei].Param(paramKey); p != nil {
					writeClipParamLocked(p, lf, nextVal)
				}
				break
			}
		}
	}
	s.Project.Unlock()
	if interactive {
		s.MarkInteractiveDirty()
	} else {
		s.MarkDirty()
	}
}

// ToggleClipEffectParamKeyframe toggles a keyframe on a stacked effect parameter at the current playhead.
func (s *StudioState) ToggleClipEffectParamKeyframe(clipID, effectID, paramKey string) {
	f := s.FrameSig.Peek()
	s.PushUndo()
	s.Project.Lock()
	if cl := s.Project.ClipByID(clipID); cl != nil {
		lf := max(0, f-cl.StartFrame)
		for ei := range cl.Effects {
			if cl.Effects[ei].ID == effectID {
				if p := cl.Effects[ei].Param(paramKey); p != nil {
					toggleParamKeyframeLocked(p, lf)
				}
				break
			}
		}
	}
	s.Project.Unlock()
	s.ExpandedRevSig.Update(func(v int) int { return v + 1 })
	s.MarkDirty()
}

// SetClipEffectParamExpression sets or clears an expression on a stacked effect parameter.
func (s *StudioState) SetClipEffectParamExpression(clipID, effectID, paramKey, expr string) {
	s.Project.Lock()
	if cl := s.Project.ClipByID(clipID); cl != nil {
		for ei := range cl.Effects {
			if cl.Effects[ei].ID == effectID {
				if p := cl.Effects[ei].Param(paramKey); p != nil {
					p.Expression = strings.TrimSpace(expr)
				}
				break
			}
		}
	}
	s.Project.Unlock()
	s.MarkDirty()
}

// OpenClipEffectDialog opens the native Options dialog for a stacked plugin effect.
func (s *StudioState) OpenClipEffectDialog(clipID, effectID string) {
	workerKey := clipID + ":" + effectID
	if w := s.Supervisor.Worker(workerKey); w != nil {
		go func() {
			err := w.Dialog()
			if s.Manager != nil {
				s.Manager.RunOnMain(func() {
					if err != nil {
						s.StatusSig.Set("Plugin dialog: " + err.Error())
					} else {
						s.StatusSig.Set("Plugin options updated")
						s.MarkDirty()
					}
				})
			}
		}()
	}
}

// --- Stackable Layer Masks ---

// AddMaskToClip adds a new Rectangle, Ellipse, or Path mask to clipID.
func (s *StudioState) AddMaskToClip(clipID, shape string) string {
	if clipID == "" {
		clipID = s.SelectedClipSig.Peek()
	}
	if clipID == "" {
		return ""
	}
	s.PushUndo()
	s.nextID++
	mid := fmt.Sprintf("mask-%d", s.nextID)

	s.Project.Lock()
	cl := s.Project.ClipByID(clipID)
	if cl == nil {
		s.Project.Unlock()
		return ""
	}
	name := fmt.Sprintf("Mask %d", len(cl.Masks)+1)
	m := engine.DefaultLayerMask(mid, name, shape)
	if shape == "path" {
		m.Points = [][2]float64{{-0.28, -0.22}, {0.28, -0.22}, {0.22, 0.24}, {-0.22, 0.24}}
	}
	cl.Masks = append(cl.Masks, m)
	s.ExpandedLayers[cl.LayerIndex] = true
	s.Project.Unlock()

	if s.SelectedMaskID != nil {
		s.SelectedMaskID.Set(mid)
	}
	s.ExpandedRevSig.Update(func(v int) int { return v + 1 })
	s.EffectsRevSig.Update(func(v int) int { return v + 1 })
	s.StatusSig.Set("Added " + name)
	s.MarkDirty()
	return mid
}

// RemoveClipMask deletes a mask from clipID by index.
func (s *StudioState) RemoveClipMask(clipID string, maskIdx int) {
	s.PushUndo()
	var removedID string
	s.Project.Lock()
	if cl := s.Project.ClipByID(clipID); cl != nil && maskIdx >= 0 && maskIdx < len(cl.Masks) {
		removedID = cl.Masks[maskIdx].ID
		cl.Masks = append(cl.Masks[:maskIdx], cl.Masks[maskIdx+1:]...)
	}
	s.Project.Unlock()
	if removedID != "" && s.SelectedMaskID != nil && s.SelectedMaskID.Peek() == removedID {
		s.SelectedMaskID.Set("")
	}
	s.ExpandedRevSig.Update(func(v int) int { return v + 1 })
	s.EffectsRevSig.Update(func(v int) int { return v + 1 })
	s.MarkDirty()
}

// SetClipMaskParam updates a mask parameter (auto-keyframing if animated).
func (s *StudioState) SetClipMaskParam(clipID, maskID, paramKey string, nextVal float64, interactive bool) {
	f := s.FrameSig.Peek()
	s.Project.Lock()
	if cl := s.Project.ClipByID(clipID); cl != nil {
		lf := max(0, f-cl.StartFrame)
		for mi := range cl.Masks {
			if cl.Masks[mi].ID == maskID {
				if p := cl.Masks[mi].Param(paramKey); p != nil {
					writeClipParamLocked(p, lf, nextVal)
				}
				break
			}
		}
	}
	s.Project.Unlock()
	if interactive {
		s.MarkInteractiveDirty()
	} else {
		s.MarkDirty()
	}
}

// ToggleClipMaskParamKeyframe toggles a keyframe on a mask parameter at the playhead.
func (s *StudioState) ToggleClipMaskParamKeyframe(clipID, maskID, paramKey string) {
	f := s.FrameSig.Peek()
	s.PushUndo()
	s.Project.Lock()
	if cl := s.Project.ClipByID(clipID); cl != nil {
		lf := max(0, f-cl.StartFrame)
		for mi := range cl.Masks {
			if cl.Masks[mi].ID == maskID {
				if p := cl.Masks[mi].Param(paramKey); p != nil {
					toggleParamKeyframeLocked(p, lf)
				}
				break
			}
		}
	}
	s.Project.Unlock()
	s.ExpandedRevSig.Update(func(v int) int { return v + 1 })
	s.MarkDirty()
}

// SetClipMaskParamExpression sets or clears an expression on a mask parameter.
func (s *StudioState) SetClipMaskParamExpression(clipID, maskID, paramKey, expr string) {
	s.Project.Lock()
	if cl := s.Project.ClipByID(clipID); cl != nil {
		for mi := range cl.Masks {
			if cl.Masks[mi].ID == maskID {
				if p := cl.Masks[mi].Param(paramKey); p != nil {
					p.Expression = strings.TrimSpace(expr)
				}
				break
			}
		}
	}
	s.Project.Unlock()
	s.MarkDirty()
}

func toggleParamKeyframeLocked(p *engine.ParamSpec, localFrame int) {
	if p == nil {
		return
	}
	for i, kf := range p.Keyframes {
		if kf.Frame == localFrame {
			p.Keyframes = append(p.Keyframes[:i], p.Keyframes[i+1:]...)
			return
		}
	}
	val := engine.EvalParam(p, localFrame)
	p.Keyframes = append(p.Keyframes, engine.Keyframe{
		Frame:  localFrame,
		Value:  val,
		Easing: engine.EasingEaseInOut,
	})
	sort.Slice(p.Keyframes, func(i, j int) bool { return p.Keyframes[i].Frame < p.Keyframes[j].Frame })
}

// ApplyExtensionSmart stacks an .aex/.ofx plugin directly onto the selected (or first visual) layer,
// or creates a new plugin layer only if the composition has zero visual layers.
func (s *StudioState) ApplyExtensionSmart(ext plugins.Extension) {
	switch ext.Kind {
	case plugins.ExtScript:
		if raw, err := os.ReadFile(ext.Path); err == nil {
			s.LoadLuaScript(filepath.Base(ext.Path), string(raw))
		}
	case plugins.ExtAEX:
		if cid := s.resolveEffectTargetClip(""); cid != "" {
			_ = s.AddPluginEffectToClip(cid, ext.Path, "")
		} else {
			cid, _ := s.AddQuickNode(ext.Name, engine.NodePluginWorker, engine.ClipKindPlugin, ipc.HelperAEX)
			_ = s.LoadPluginIntoClip(cid, ext.Path, "")
		}
	case plugins.ExtOFX:
		if cid := s.resolveEffectTargetClip(""); cid != "" {
			_ = s.AddPluginEffectToClip(cid, ext.Path, ext.Description)
		} else {
			cid, _ := s.AddQuickNode(ext.Name, engine.NodePluginWorker, engine.ClipKindPlugin, ipc.HelperOFX)
			_ = s.LoadPluginIntoClip(cid, ext.Path, ext.Description)
		}
	case plugins.ExtEC:
		if cid := s.resolveEffectTargetClip(""); cid != "" {
			_ = s.AddPluginEffectToClip(cid, ext.Path, ext.Description)
		} else {
			cid, _ := s.AddQuickNode(ext.Name, engine.NodePluginWorker, engine.ClipKindPlugin, ipc.HelperEC)
			_ = s.LoadPluginIntoClip(cid, ext.Path, ext.Description)
		}
	case plugins.ExtAUF2:
		s.AddQuickNode(ext.Name+".auf2", engine.NodePluginWorker, engine.ClipKindPlugin, ipc.HelperAviUtl2)
	default:
		s.AddQuickNode(ext.Name, engine.NodeBasicShader, engine.ClipKindShader, "")
	}
}
