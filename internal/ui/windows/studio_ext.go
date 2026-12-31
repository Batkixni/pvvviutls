package windows

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"

	"avvvi/internal/engine"
	"avvvi/internal/ipc"
	"avvvi/internal/plugins"
)

// WorkspaceLayoutPreset defines a user-customizable Single-Window docked layout preset.
type WorkspaceLayoutPreset struct {
	Name        string  `json:"name"`
	LeftPanel   string  `json:"left_panel"`   // "project" | "effects" | "flux" | "none"
	CenterMode  string  `json:"center_mode"`  // "split" | "preview" | "patch"
	RightPanel  string  `json:"right_panel"`  // "inspector" | "character" | "flux" | "preview_ctrl" | "effects"
	LeftWidth   float32 `json:"left_width"`   // px (180..460)
	RightWidth  float32 `json:"right_width"`  // px (240..480)
	BottomH     float32 `json:"bottom_h"`     // px (180..520)
	SplitRatio  float32 `json:"split_ratio"`  // 0.25..0.75
}

// DefaultWorkspacePresets returns the built-in Single-Window layout presets.
func DefaultWorkspacePresets() []WorkspaceLayoutPreset {
	return []WorkspaceLayoutPreset{
		{Name: "Standard", LeftPanel: "project", CenterMode: "split", RightPanel: "inspector", LeftWidth: 240, RightWidth: 320, BottomH: 290, SplitRatio: 0.48},
		{Name: "Motion & Curves", LeftPanel: "project", CenterMode: "preview", RightPanel: "flux", LeftWidth: 230, RightWidth: 310, BottomH: 300, SplitRatio: 0.50},
		{Name: "Node Compositing", LeftPanel: "effects", CenterMode: "split", RightPanel: "inspector", LeftWidth: 240, RightWidth: 310, BottomH: 250, SplitRatio: 0.42},
		{Name: "Typography", LeftPanel: "project", CenterMode: "preview", RightPanel: "character", LeftWidth: 220, RightWidth: 300, BottomH: 280, SplitRatio: 0.50},
		{Name: "Minimal", LeftPanel: "none", CenterMode: "preview", RightPanel: "inspector", LeftWidth: 220, RightWidth: 300, BottomH: 260, SplitRatio: 0.50},
	}
}

func workspacePresetsPath() string {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		cfgDir = "."
	}
	return filepath.Join(cfgDir, "pvvviutls", "workspace_presets.json")
}

// LoadWorkspacePresets loads saved presets merged with built-in defaults.
func (s *StudioState) LoadWorkspacePresets() {
	s.LayoutPresets = DefaultWorkspacePresets()
	raw, err := os.ReadFile(workspacePresetsPath())
	if err != nil {
		return
	}
	var saved []WorkspaceLayoutPreset
	if json.Unmarshal(raw, &saved) == nil && len(saved) > 0 {
		seen := map[string]int{}
		for i, p := range s.LayoutPresets {
			seen[p.Name] = i
		}
		for _, p := range saved {
			if idx, ok := seen[p.Name]; ok {
				s.LayoutPresets[idx] = p
			} else {
				s.LayoutPresets = append(s.LayoutPresets, p)
			}
		}
	}
}

// SaveCurrentWorkspacePreset saves the active Single-Window layout under name and persists to disk.
func (s *StudioState) SaveCurrentWorkspacePreset(name string) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "Custom"
	}
	cur := s.ActiveLayoutSig.Peek()
	cur.Name = name
	updated := false
	for i := range s.LayoutPresets {
		if s.LayoutPresets[i].Name == name {
			s.LayoutPresets[i] = cur
			updated = true
			break
		}
	}
	if !updated {
		s.LayoutPresets = append(s.LayoutPresets, cur)
	}
	s.ActiveLayoutSig.Set(cur)
	_ = os.MkdirAll(filepath.Dir(workspacePresetsPath()), 0o755)
	if raw, err := json.MarshalIndent(s.LayoutPresets, "", "  "); err == nil {
		_ = os.WriteFile(workspacePresetsPath(), raw, 0o644)
	}
	s.LayoutRevSig.Update(func(v int) int { return v + 1 })
	s.StatusSig.Set("Saved workspace preset: " + name)
}

// ApplyWorkspacePreset applies a named Single-Window layout preset immediately.
func (s *StudioState) ApplyWorkspacePreset(name string) bool {
	for _, p := range s.LayoutPresets {
		if p.Name == name {
			s.ActiveLayoutSig.Set(p)
			s.DockedStageTabSig.Set(p.CenterMode)
			s.LayoutRevSig.Update(func(v int) int { return v + 1 })
			s.StatusSig.Set("Workspace preset: " + name)
			return true
		}
	}
	return false
}

// ScanGlobalOFXAsync invokes ofx-helper.exe `scan` in the background (hidden console!)
// to auto-discover ALL system-wide installed OpenFX plugins (C:\Program Files\Common Files\OFX\Plugins).
func (s *StudioState) ScanGlobalOFXAsync() {
	go func() {
		w := ipc.NewFXWorker("ofx-global-scanner", ipc.HelperOFX, "")
		if err := w.Start(context.Background()); err != nil {
			return
		}
		defer w.Close()
		effects, err := w.Scan()
		if err != nil || len(effects) == 0 {
			return
		}
		var discovered []plugins.Extension
		for _, ef := range effects {
			cat := ef.Category
			if cat == "" {
				cat = "OpenFX"
			}
			discovered = append(discovered, plugins.Extension{
				ID:          "ofx:" + ef.ID,
				Name:        ef.Name,
				Kind:        plugins.ExtOFX,
				Category:    cat,
				Path:        ef.Path,
				Description: ef.ID, // store effect ID cleanly for multi-effect OFX bundles!
			})
		}
		apply := func() {
			for _, ef := range effects {
				if ef.ID != "" {
					s.ofxManifestCache[ef.ID] = ef
				}
			}
			s.ofxEffects = discovered
			prev := len(s.Plugins.Items)
			s.mergeDiscoveredPluginsLocked()
			added := len(s.Plugins.Items) - prev
			if added > 0 {
				s.PluginRevSig.Update(func(v int) int { return v + 1 })
				s.StatusSig.Set(fmt.Sprintf("Discovered %d system OpenFX plugins", added))
			}
		}
		if s.Manager != nil {
			s.Manager.RunOnMainAsync(apply)
		} else {
			apply()
		}
	}()
}

// ScanEffectCraftAsync invokes ec-helper.exe `scan` in the background (hidden console + Job Object)
// to auto-discover all bundled pure-Rust CC effects without inflating the Go binary.
func (s *StudioState) ScanEffectCraftAsync() {
	go func() {
		w := ipc.NewFXWorker("ec-catalog-scanner", ipc.HelperEC, "")
		if err := w.Start(context.Background()); err != nil {
			return
		}
		defer w.Close()
		st, _, _ := w.State()
		if st != ipc.StateRunning {
			return
		}
		effects, err := w.Scan()
		if err != nil || len(effects) == 0 {
			return
		}
		var discovered []plugins.Extension
		for _, ef := range effects {
			cat := strings.TrimSpace(ef.Category)
			if cat == "" {
				cat = "CC · Effects"
			} else {
				cat = "CC · " + cat
			}
			discovered = append(discovered, plugins.Extension{
				ID:          "ec:" + ef.ID,
				Name:        ef.Name,
				Kind:        plugins.ExtEC,
				Category:    cat,
				Path:        "ec:" + ef.ID,
				Description: ef.ID,
			})
		}
		apply := func() {
			for _, ef := range effects {
				if ef.ID != "" {
					s.ofxManifestCache[ef.ID] = ef
				}
			}
			s.ecEffects = discovered
			prev := len(s.Plugins.Items)
			s.mergeDiscoveredPluginsLocked()
			added := len(s.Plugins.Items) - prev
			if added > 0 {
				s.PluginRevSig.Update(func(v int) int { return v + 1 })
				s.StatusSig.Set(fmt.Sprintf("Loaded %d CC effects", added))
			}
		}
		if s.Manager != nil {
			s.Manager.RunOnMainAsync(apply)
		} else {
			apply()
		}
	}()
}

// CreateComp creates a new composition in the Project panel and optionally switches Timeline to it.
func (s *StudioState) CreateComp(name, folderID string, w, h int, fps float64, dur int, switchTo bool) string {
	s.PushUndo()
	s.nextID++
	cid := fmt.Sprintf("comp-%d", s.nextID)
	if strings.TrimSpace(name) == "" {
		name = fmt.Sprintf("Comp %d", len(s.Project.Comps)+1)
	}
	s.Project.Lock()
	s.Project.CreateComp(cid, name, folderID, w, h, fps, dur)
	if switchTo {
		s.Project.SetActiveComp(cid)
	}
	s.Project.Unlock()

	if switchTo {
		s.ActiveCompSig.Set(cid)
		s.WorkStartSig.Set(0)
		s.WorkEndSig.Set(s.Project.DurationFrames)
		s.SelectedClipSig.Set("")
		s.SelectedClips = map[string]bool{}
		s.ExpandedLayers = map[int]bool{}
		s.Cache.Invalidate()
	}
	s.MediaRevSig.Update(func(v int) int { return v + 1 })
	s.ExpandedRevSig.Update(func(v int) int { return v + 1 })
	s.GraphRevSig.Update(func(v int) int { return v + 1 })
	s.StatusSig.Set("Created composition: " + name)
	s.MarkDirty()
	return cid
}

// SelectComp switches the active Timeline & Node Editor to another Composition in the Project.
func (s *StudioState) SelectComp(compID string) bool {
	s.Project.Lock()
	ok := s.Project.SetActiveComp(compID)
	var firstClip string
	if ok && len(s.Project.Scene.Clips) > 0 {
		firstClip = s.Project.Scene.Clips[0].ID
	}
	compName := ""
	if ok && s.Project.Scene != nil {
		compName = s.Project.Scene.Name
	}
	s.Project.Unlock()
	if !ok {
		return false
	}
	s.ActiveCompSig.Set(compID)
	s.WorkStartSig.Set(0)
	s.WorkEndSig.Set(s.Project.DurationFrames)
	s.SelectedClipSig.Set(firstClip)
	s.SelectedClips = map[string]bool{}
	if firstClip != "" {
		s.SelectedClips[firstClip] = true
	}
	s.ExpandedLayers = map[int]bool{}
	s.Cache.Invalidate()
	s.ExpandedRevSig.Update(func(v int) int { return v + 1 })
	s.GraphRevSig.Update(func(v int) int { return v + 1 })
	s.MediaRevSig.Update(func(v int) int { return v + 1 })
	s.StatusSig.Set("Active composition: " + compName)
	s.MarkDirty()
	return true
}

// CreateProjectFolder creates a folder inside the Project panel to organize comps & footage.
func (s *StudioState) CreateProjectFolder(name string) string {
	s.nextID++
	fid := fmt.Sprintf("folder-%d", s.nextID)
	if strings.TrimSpace(name) == "" {
		name = fmt.Sprintf("Folder %d", len(s.Project.Folders)+1)
	}
	s.Project.Lock()
	s.Project.Folders = append(s.Project.Folders, engine.ProjectFolder{
		ID:       fid,
		Name:     name,
		Expanded: true,
	})
	s.Project.Unlock()
	s.MediaRevSig.Update(func(v int) int { return v + 1 })
	s.StatusSig.Set("Created folder: " + name)
	return fid
}

// MoveMediaToFolder assigns a media asset to a Project folder (or "" for root).
func (s *StudioState) MoveMediaToFolder(assetID, folderID string) {
	s.Project.Lock()
	if a := s.Project.MediaByID(assetID); a != nil {
		a.FolderID = folderID
	}
	s.Project.Unlock()
	s.MediaRevSig.Update(func(v int) int { return v + 1 })
}

// AddCompToTimeline drops an existing Composition into the active Timeline as a nested Pre-Comp layer!
func (s *StudioState) AddCompToTimeline(compID string) (string, string) {
	s.Project.RLock()
	if s.Project.Scene != nil && s.Project.Scene.ID == compID {
		s.Project.RUnlock()
		s.StatusSig.Set("Cannot nest active composition inside itself")
		return "", ""
	}
	sub := s.Project.CompByID(compID)
	if sub == nil {
		s.Project.RUnlock()
		return "", ""
	}
	name := sub.Name
	dur := sub.DurationFrames
	if dur <= 0 {
		dur = s.Project.DurationFrames
	}
	s.Project.RUnlock()

	s.PushUndo()
	cid, nid := s.AddQuickNode(name, engine.NodeMediaInput, engine.ClipKindComp, "")
	s.Project.Lock()
	if cl := s.Project.ClipByID(cid); cl != nil {
		cl.CompID = compID
		cl.Duration = dur
		cl.Blend = engine.BlendNormal
		if sc := cl.Param("scale"); sc != nil {
			sc.Value = 1.0
			sc.Default = 1.0
		}
		if op := cl.Param("opacity"); op != nil {
			op.Value = 1.0
			op.Default = 1.0
		}
	}
	s.Project.Unlock()
	s.StatusSig.Set("Nested comp: " + name)
	s.MarkDirty()
	return cid, nid
}

// PreComposeSelected bundles all currently selected Timeline clips into a new Pre-Comp
// and replaces them on the active Timeline with a single nested ClipKindComp layer!
func (s *StudioState) PreComposeSelected(name string) (string, error) {
	selected := map[string]bool{}
	for cid := range s.SelectedClips {
		selected[cid] = true
	}
	if cur := s.SelectedClipSig.Peek(); cur != "" {
		selected[cur] = true
	}
	if len(selected) == 0 {
		return "", fmt.Errorf("select one or more layers to pre-compose")
	}

	s.PushUndo()
	s.nextID++
	compID := fmt.Sprintf("precomp-%d", s.nextID)
	if strings.TrimSpace(name) == "" {
		name = fmt.Sprintf("Pre-comp %d", len(s.Project.Comps)+1)
	}

	s.Project.Lock()
	s.Project.EnsureComps()
	curScene := s.Project.Scene
	sub := s.Project.CreateComp(compID, name, "", s.Project.Width, s.Project.Height, s.Project.FPS, s.Project.DurationFrames)

	var movedClips []*engine.Clip
	var keptClips []*engine.Clip
	minStart := s.Project.DurationFrames
	maxEnd := 0
	for _, cl := range curScene.Clips {
		if selected[cl.ID] {
			movedClips = append(movedClips, cl)
			if cl.StartFrame < minStart {
				minStart = cl.StartFrame
			}
			if cl.EndFrame() > maxEnd {
				maxEnd = cl.EndFrame()
			}
		} else {
			keptClips = append(keptClips, cl)
		}
	}
	if len(movedClips) == 0 {
		s.Project.Unlock()
		return "", fmt.Errorf("no matching clips found")
	}
	if minStart < 0 {
		minStart = 0
	}
	dur := max(30, maxEnd-minStart)

	// Populate sub-comp layers & clips
	for i, mc := range movedClips {
		sub.Layers = append(sub.Layers, engine.Layer{
			ID:    fmt.Sprintf("%s-l%d", compID, i),
			Name:  mc.Name,
			Index: i,
		})
		mc.LayerIndex = i
		mc.StartFrame = max(0, mc.StartFrame-minStart)
		sub.Clips = append(sub.Clips, mc)
	}

	// Replace selected clips on active comp with a single nested Pre-Comp clip!
	s.nextID++
	newClipID := fmt.Sprintf("clip-%d", s.nextID)
	newNodeID := fmt.Sprintf("node-%d", s.nextID)
	layerIdx := len(curScene.Layers)
	curScene.Layers = append(curScene.Layers, engine.Layer{
		ID:    fmt.Sprintf("layer-%d", layerIdx),
		Name:  name,
		Index: layerIdx,
	})
	preClip := &engine.Clip{
		ID:         newClipID,
		Name:       name,
		Kind:       engine.ClipKindComp,
		CompID:     compID,
		LayerIndex: layerIdx,
		StartFrame: minStart,
		Duration:   dur,
		Blend:      engine.BlendNormal,
		NodeID:     newNodeID,
		Enabled:    true,
		Params: []engine.ParamSpec{
			{Key: "pos_x", Label: "Position X", Value: 0, Default: 0, Min: -1, Max: 1, Step: 0.01},
			{Key: "pos_y", Label: "Position Y", Value: 0, Default: 0, Min: -1, Max: 1, Step: 0.01},
			{Key: "scale", Label: "Scale", Unit: "×", Value: 1, Default: 1, Min: 0.1, Max: 4, Step: 0.02},
			{Key: "rotation", Label: "Rotation", Unit: "°", Value: 0, Default: 0, Min: -360, Max: 360, Step: 1},
			{Key: "opacity", Label: "Opacity", Value: 1, Default: 1, Min: 0, Max: 1, Step: 0.01},
		},
	}
	curScene.Clips = append(keptClips, preClip)
	if curScene.Graph != nil {
		curScene.Graph.Nodes = append(curScene.Graph.Nodes, &engine.Node{
			ID: newNodeID, Title: name, Kind: engine.NodeMediaInput, X: 220, Y: 180, Width: 152, ClipID: newClipID, WorkerStatus: engine.WorkerHealthy,
			Inputs:  []engine.NodePort{{ID: "scale", Name: "Scale", Type: "float"}},
			Outputs: []engine.NodePort{{ID: "out", Name: "Image", Type: "rgba"}},
		})
		_ = curScene.Graph.AddEdge(engine.Edge{
			ID: fmt.Sprintf("edge-%d", s.nextID), FromNodeID: newNodeID, FromPortID: "out", ToNodeID: "node-blend", ToPortID: "a",
		})
	}
	s.Project.Unlock()

	s.SelectClip(newClipID)
	s.MediaRevSig.Update(func(v int) int { return v + 1 })
	s.ExpandedRevSig.Update(func(v int) int { return v + 1 })
	s.GraphRevSig.Update(func(v int) int { return v + 1 })
	s.StatusSig.Set(fmt.Sprintf("Pre-composed %d layer(s) into '%s'", len(movedClips), name))
	s.MarkDirty()
	return compID, nil
}

// CollectFilesDialog prompts for a destination folder and packages the entire project + footage + plugins.
func (s *StudioState) CollectFilesDialog() {
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Title:       "Collect Project Files (choose package folder name)",
			DefaultPath: "PVVVIUTLS_Package",
		})
		if err == nil && path != "" && s.Manager != nil {
			s.Manager.RunOnMain(func() {
				_, _ = s.CollectFilesTo(path)
			})
		}
	}()
}

// CollectFilesTo packages the project, media footage, and plugins into a portable folder.
func (s *StudioState) CollectFilesTo(destDir string) (engine.CollectReport, error) {
	rep, err := engine.CollectProjectFiles(destDir, s.Project)
	if err != nil {
		s.StatusSig.Set("Collect Files failed: " + err.Error())
		return rep, err
	}
	s.StatusSig.Set(fmt.Sprintf("Collected project → %s (%d footage, %d plugins)", filepath.Base(destDir), rep.MediaCopied, rep.PluginsCopied))
	return rep, nil
}

// SetStackTopFirst switches Timeline compositing order (true=Top layer on top, false=Bottom layer on top).
func (s *StudioState) SetStackTopFirst(topFirst bool) {
	s.Project.Lock()
	s.Project.StackTopFirst = topFirst
	s.Project.Unlock()
	s.StackTopFirstSig.Set(topFirst)
	if topFirst {
		s.StatusSig.Set("Layer order: Top layer renders on top")
	} else {
		s.StatusSig.Set("Layer order: Bottom layer renders on top")
	}
	s.MarkDirty()
}

// SetCameraOptics configures master Motion Blur, Shutter Angle, Shutter Samples, and Slow-Shutter FPS.
func (s *StudioState) SetCameraOptics(motionBlur bool, shutterAngle float64, samples int, slowFPS float64) {
	if shutterAngle < 0 {
		shutterAngle = 0
	}
	if shutterAngle > 360 {
		shutterAngle = 360
	}
	if samples < 2 {
		samples = 2
	}
	if samples > 6 {
		samples = 6
	}
	if slowFPS < 0 {
		slowFPS = 0
	}
	s.Project.Lock()
	s.Project.MotionBlurEnabled = motionBlur
	s.Project.ShutterAngle = shutterAngle
	s.Project.ShutterSamples = samples
	s.Project.SlowShutterFPS = slowFPS
	s.Project.Unlock()
	s.MotionBlurSig.Set(motionBlur)
	s.MarkDirty()
}

// ToggleClip3D toggles independent 2.5D/3D spatial mode on a clip and ensures Z/RotX/RotY/RotZ params exist.
func (s *StudioState) ToggleClip3D(clipID string) {
	s.PushUndo()
	s.Project.Lock()
	if cl := s.Project.ClipByID(clipID); cl != nil {
		cl.Is3D = !cl.Is3D
		if cl.Is3D {
			cl.EnsureParam("pos_z", "Position Z", "", 0, 0, -2, 2, 0.02)
			cl.EnsureParam("rot_x", "Rotation X", "°", 0, 0, -360, 360, 1)
			cl.EnsureParam("rot_y", "Rotation Y", "°", 0, 0, -360, 360, 1)
			cl.EnsureParam("rotation", "Rotation", "°", 0, 0, -3600, 3600, 1)
			s.ExpandedLayers[cl.LayerIndex] = true
		}
	}
	s.Project.Unlock()
	s.ExpandedRevSig.Update(func(v int) int { return v + 1 })
	s.EffectsRevSig.Update(func(v int) int { return v + 1 })
	s.MarkDirty()
}

// ToggleClipMotionBlur toggles per-layer motion blur.
func (s *StudioState) ToggleClipMotionBlur(clipID string) {
	s.Project.Lock()
	if cl := s.Project.ClipByID(clipID); cl != nil {
		cl.MotionBlur = !cl.MotionBlur
	}
	s.Project.Unlock()
	s.MarkDirty()
}

// SetParamExpression attaches or clears an AE-compatible expression on a Clip or Node parameter.
func (s *StudioState) SetParamExpression(clipID, nodeID, paramKey, expr string) error {
	s.Project.Lock()
	defer func() {
		s.Project.Unlock()
		s.MarkDirty()
	}()
	var p *engine.ParamSpec
	if nodeID != "" && s.Project.Scene != nil && s.Project.Scene.Graph != nil {
		if nd := s.Project.Scene.Graph.NodeByID(nodeID); nd != nil {
			p = nd.Param(paramKey)
		}
	} else if cl := s.Project.ClipByID(clipID); cl != nil {
		p = cl.Param(paramKey)
	}
	if p == nil {
		return fmt.Errorf("param not found: %s", paramKey)
	}
	p.Expression = strings.TrimSpace(expr)
	return nil
}

// --- Flux Panel Actions: Anchor Grid, Align, Curve Preset, Nudge ---

// SnapSelectedAnchor sets the 3×3 normalized Anchor Point (-0.5..+0.5) on the selected clip(s).
func (s *StudioState) SnapSelectedAnchor(ax, ay float64) {
	s.PushUndo()
	s.Project.Lock()
	targets := s.selectedClipIDsLocked()
	for _, cid := range targets {
		if cl := s.Project.ClipByID(cid); cl != nil {
			cl.AnchorX = ax
			cl.AnchorY = ay
			if p := cl.Param("anchor_x"); p != nil {
				p.Value = ax
			}
			if p := cl.Param("anchor_y"); p != nil {
				p.Value = ay
			}
		}
	}
	s.Project.Unlock()
	s.StatusSig.Set(fmt.Sprintf("Anchor snapped (%.1f, %.1f)", ax, ay))
	s.MarkDirty()
}

// AlignSelectedLayers aligns selected layer(s) to composition edges or center.
func (s *StudioState) AlignSelectedLayers(mode string) {
	s.PushUndo()
	s.Project.Lock()
	targets := s.selectedClipIDsLocked()
	f := s.FrameSig.Peek()
	for _, cid := range targets {
		cl := s.Project.ClipByID(cid)
		if cl == nil {
			continue
		}
		lf := max(0, f-cl.StartFrame)
		px := cl.EnsureParam("pos_x", "Position X", "", 0, 0, -1, 1, 0.01)
		py := cl.EnsureParam("pos_y", "Position Y", "", 0, 0, -1, 1, 0.01)
		switch mode {
		case "left":
			writeClipParamLocked(px, lf, -0.65)
		case "center_h":
			writeClipParamLocked(px, lf, 0)
		case "right":
			writeClipParamLocked(px, lf, 0.65)
		case "top":
			writeClipParamLocked(py, lf, -0.65)
		case "center_v":
			writeClipParamLocked(py, lf, 0)
		case "bottom":
			writeClipParamLocked(py, lf, 0.65)
		case "center":
			writeClipParamLocked(px, lf, 0)
			writeClipParamLocked(py, lf, 0)
		}
	}
	s.Project.Unlock()
	s.StatusSig.Set("Aligned: " + mode)
	s.MarkDirty()
}

// ApplyFluxBezier applies a custom cubic-bezier (x1,y1,x2,y2) to all selected keyframes (or active curve param).
func (s *StudioState) ApplyFluxBezier(x1, y1, x2, y2 float64) int {
	s.PushUndo()
	b := engine.CubicBezier{
		X1: math.Max(0.01, math.Min(0.99, x1)),
		Y1: math.Max(-0.6, math.Min(1.6, y1)),
		X2: math.Max(0.01, math.Min(0.99, x2)),
		Y2: math.Max(-0.6, math.Min(1.6, y2)),
	}
	count := 0
	s.Project.Lock()
	if len(s.SelectedKFs) > 0 {
		for ref := range s.SelectedKFs {
			var p *engine.ParamSpec
			if ref.NodeID != "" && s.Project.Scene.Graph != nil {
				if nd := s.Project.Scene.Graph.NodeByID(ref.NodeID); nd != nil {
					p = nd.Param(ref.ParamKey)
				}
			} else if cl := s.Project.ClipByID(ref.ClipID); cl != nil {
				p = cl.Param(ref.ParamKey)
			}
			if p != nil && ref.Index >= 0 && ref.Index < len(p.Keyframes) {
				p.Keyframes[ref.Index].Easing = engine.EasingBezier
				p.Keyframes[ref.Index].Bezier = b
				count++
			}
		}
	} else if cl := s.Project.ClipByID(s.SelectedClipSig.Peek()); cl != nil {
		p := cl.Param(s.CurveParamKeySig.Peek())
		if p == nil {
			for i := range cl.Params {
				if len(cl.Params[i].Keyframes) > 0 {
					p = &cl.Params[i]
					break
				}
			}
		}
		if p != nil {
			for i := range p.Keyframes {
				p.Keyframes[i].Easing = engine.EasingBezier
				p.Keyframes[i].Bezier = b
				count++
			}
		}
	}
	s.Project.Unlock()
	s.FluxBezierSig.Set(b)
	s.StatusSig.Set(fmt.Sprintf("Applied curve (%.2f, %.2f, %.2f, %.2f) to %d keyframe(s)", b.X1, b.Y1, b.X2, b.Y2, count))
	s.MarkDirty()
	return count
}

// NudgeSelectedClips shifts selected clips or keyframes by deltaFrames.
func (s *StudioState) NudgeSelectedClips(deltaFrames int) {
	if deltaFrames == 0 {
		return
	}
	s.PushUndo()
	s.Project.Lock()
	for _, cid := range s.selectedClipIDsLocked() {
		if cl := s.Project.ClipByID(cid); cl != nil {
			cl.StartFrame = max(0, cl.StartFrame+deltaFrames)
		}
	}
	s.Project.Unlock()
	s.StatusSig.Set(fmt.Sprintf("Nudged %+df", deltaFrames))
	s.MarkDirty()
}

func (s *StudioState) selectedClipIDsLocked() []string {
	seen := map[string]bool{}
	var out []string
	for cid := range s.SelectedClips {
		if cid != "" && !seen[cid] {
			seen[cid] = true
			out = append(out, cid)
		}
	}
	if cur := s.SelectedClipSig.Peek(); cur != "" && !seen[cur] {
		out = append(out, cur)
	}
	return out
}

// CreateFastShape spawns a shape/tool preset directly from the Fast Shape + Pen toolbar!
func (s *StudioState) CreateFastShape(shapeKind string) (string, string) {
	switch shapeKind {
	case "text":
		return s.CreateLayerPreset("text")
	case "solid":
		return s.CreateLayerPreset("solid")
	case "null":
		return s.CreateLayerPreset("group")
	case "adjustment":
		return s.CreateLayerPreset("adjustment")
	case "camera":
		return s.CreateLayerPreset("camera")
	case "pen":
		s.ToolModeSig.Set("pen")
		cid, nid := s.CreateLayerPreset("shape")
		s.Project.Lock()
		if cl := s.Project.ClipByID(cid); cl != nil {
			cl.Name = "Pen Path"
			cl.PathPoints = [][2]float64{{-0.28, 0.14}, {-0.08, -0.22}, {0.14, 0.12}, {0.30, -0.14}}
			if cl.LayerIndex >= 0 && cl.LayerIndex < len(s.Project.Scene.Layers) {
				s.Project.Scene.Layers[cl.LayerIndex].Name = "Pen Path"
			}
		}
		s.Project.Unlock()
		s.StatusSig.Set("Pen Tool active (click Preview to add points)")
		s.MarkDirty()
		return cid, nid
	default: // "ring", "rect", "star", "polygon"
		cid, nid := s.CreateLayerPreset("shape")
		s.Project.Lock()
		if cl := s.Project.ClipByID(cid); cl != nil {
			if cl.Shape == nil {
				cl.Shape = engine.DefaultShapeProps(shapeKind)
			} else {
				cl.Shape.Kind = shapeKind
			}
			cl.Name = strings.Title(shapeKind) + " Shape"
			if cl.LayerIndex >= 0 && cl.LayerIndex < len(s.Project.Scene.Layers) {
				s.Project.Scene.Layers[cl.LayerIndex].Name = cl.Name
			}
		}
		s.Project.Unlock()
		s.MarkDirty()
		return cid, nid
	}
}
