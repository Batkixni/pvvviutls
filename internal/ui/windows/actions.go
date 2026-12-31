package windows

import (
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"avvvi/internal/engine"
	"avvvi/internal/ipc"
	"avvvi/internal/ui/components"
)

// PushUndo snapshots the current project JSON onto the Undo stack (max 40 snapshots).
func (s *StudioState) PushUndo() {
	raw, err := engine.MarshalProjectJSON(s.Project)
	if err != nil {
		return
	}
	s.undoStack = append(s.undoStack, raw)
	if len(s.undoStack) > 40 {
		s.undoStack = s.undoStack[len(s.undoStack)-40:]
	}
	s.redoStack = s.redoStack[:0]
}

// Undo restores the most recent project snapshot (Ctrl+Z).
func (s *StudioState) Undo() {
	if len(s.undoStack) == 0 {
		s.StatusSig.Set("Nothing to undo")
		return
	}
	cur, err := engine.MarshalProjectJSON(s.Project)
	if err == nil {
		s.redoStack = append(s.redoStack, cur)
	}
	prev := s.undoStack[len(s.undoStack)-1]
	s.undoStack = s.undoStack[:len(s.undoStack)-1]
	if proj, err := engine.UnmarshalProjectJSON(prev); err == nil {
		s.restoreProjectPreservingPlayhead(proj)
		s.StatusSig.Set("Undo")
	}
}

// Redo reapplies a previously undone project snapshot (Ctrl+Shift+Z / Ctrl+Y).
func (s *StudioState) Redo() {
	if len(s.redoStack) == 0 {
		s.StatusSig.Set("Nothing to redo")
		return
	}
	cur, err := engine.MarshalProjectJSON(s.Project)
	if err == nil {
		s.undoStack = append(s.undoStack, cur)
	}
	next := s.redoStack[len(s.redoStack)-1]
	s.redoStack = s.redoStack[:len(s.redoStack)-1]
	if proj, err := engine.UnmarshalProjectJSON(next); err == nil {
		s.restoreProjectPreservingPlayhead(proj)
		s.StatusSig.Set("Redo")
	}
}

func (s *StudioState) restoreProjectPreservingPlayhead(proj *engine.Project) {
	f := s.FrameSig.Peek()
	s.Project = proj
	s.SelectedKFs = map[KeyframeRef]bool{}
	s.SelectionRevSig.Update(func(v int) int { return v + 1 })
	s.GraphRevSig.Update(func(v int) int { return v + 1 })
	s.ExpandedRevSig.Update(func(v int) int { return v + 1 })
	s.SeekFrame(f)
	s.MarkDirty()
}

// SaveProjectTo writes the project to path (.pvv) and clears the unsaved indicator.
func (s *StudioState) SaveProjectTo(path string) error {
	if path == "" {
		return fmt.Errorf("empty save path")
	}
	lower := strings.ToLower(path)
	if !strings.HasSuffix(lower, ".pvv") && !strings.HasSuffix(lower, ".avvvi") {
		path += ".pvv"
	}
	if err := engine.SaveProjectFile(path, s.Project); err != nil {
		s.StatusSig.Set("Save failed: " + err.Error())
		return err
	}
	s.ProjectPathSig.Set(path)
	s.UnsavedSig.Set(false)
	s.RecordRecentProject(path)
	s.StatusSig.Set("Saved → " + filepath.Base(path))
	return nil
}

// SaveProject saves to the current file path or prompts with a native Save As dialog.
func (s *StudioState) SaveProject() {
	if p := s.ProjectPathSig.Peek(); p != "" {
		_ = s.SaveProjectTo(p)
		return
	}
	s.SaveProjectAsDialog()
}

// SaveProjectAsDialog opens a native Windows 11 Save File dialog for .pvv projects.
func (s *StudioState) SaveProjectAsDialog() {
	def := s.ProjectPathSig.Peek()
	if def == "" {
		def = "project.pvv"
	}
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Title:       "Save PVVVIUTLS Project",
			DefaultPath: def,
			Filters:     []mygo.FileFilter{{Name: "PVVVIUTLS Project", Extensions: []string{"pvv"}}},
		})
		if err == nil && path != "" && s.Manager != nil {
			s.Manager.RunOnMain(func() {
				_ = s.SaveProjectTo(path)
			})
		}
	}()
}

// OpenProjectFile loads a .pvv (or legacy .avvvi) project from disk.
func (s *StudioState) OpenProjectFile(path string) error {
	proj, err := engine.LoadProjectFile(path)
	if err != nil {
		s.StatusSig.Set("Open failed: " + err.Error())
		return err
	}
	s.PushUndo()
	s.LoadProject(proj)
	s.ProjectPathSig.Set(path)
	s.UnsavedSig.Set(false)
	s.RecordRecentProject(path)
	s.StatusSig.Set("Opened → " + filepath.Base(path))
	return nil
}

// OpenProjectDialog opens a native Windows 11 Open File dialog for .pvv projects.
func (s *StudioState) OpenProjectDialog() {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Title:   "Open PVVVIUTLS Project",
			Filters: []mygo.FileFilter{{Name: "PVVVIUTLS Project", Extensions: []string{"pvv", "avvvi"}}},
		})
		if err == nil && len(paths) > 0 && s.Manager != nil {
			s.Manager.RunOnMain(func() {
				_ = s.OpenProjectFile(paths[0])
			})
		}
	}()
}

// NewEmptyProject resets to a fresh demo composition and clears current save path.
func (s *StudioState) NewEmptyProject() {
	s.PushUndo()
	s.LoadProject(engine.NewDemoProject())
	s.ProjectPathSig.Set("")
	s.UnsavedSig.Set(false)
	s.StatusSig.Set("New project created")
}

// --- Editing Actions ---

// ShuttleReverse implements `J` key (reverse playback -1x -> -2x -> -4x).
func (s *StudioState) ShuttleReverse() {
	rate := s.PlaybackRateSig.Peek()
	if !s.PlayingSig.Peek() || rate >= 0 {
		s.PlaybackRateSig.Set(-1.0)
	} else if rate > -4.0 {
		s.PlaybackRateSig.Set(rate * 2.0)
	}
	s.PlayingSig.Set(true)
	s.StatusSig.Set(fmt.Sprintf("Shuttle %.0fx (J/K/L)", s.PlaybackRateSig.Peek()))
}

// ShuttleStop implements `K` key (pause shuttle).
func (s *StudioState) ShuttleStop() {
	s.PlayingSig.Set(false)
	s.PlaybackRateSig.Set(1.0)
	s.StatusSig.Set("Paused (K)")
}

// ShuttleForward implements `L` key (forward playback +1x -> +2x -> +4x).
func (s *StudioState) ShuttleForward() {
	rate := s.PlaybackRateSig.Peek()
	if !s.PlayingSig.Peek() || rate <= 0 {
		s.PlaybackRateSig.Set(1.0)
	} else if rate < 4.0 {
		s.PlaybackRateSig.Set(rate * 2.0)
	}
	s.PlayingSig.Set(true)
	s.StatusSig.Set(fmt.Sprintf("Shuttle %.0fx", s.PlaybackRateSig.Peek()))
}

type copiedKeyframeItem struct {
	ClipID   string
	NodeID   string
	ParamKey string
	RelFrame int
	KF       engine.Keyframe
}

func cloneClipDeep(orig *engine.Clip) *engine.Clip {
	if orig == nil {
		return nil
	}
	dup := *orig
	dup.Params = make([]engine.ParamSpec, len(orig.Params))
	for i, p := range orig.Params {
		pc := p
		if len(p.Keyframes) > 0 {
			pc.Keyframes = append([]engine.Keyframe(nil), p.Keyframes...)
		}
		if len(p.Options) > 0 {
			pc.Options = append([]string(nil), p.Options...)
		}
		dup.Params[i] = pc
	}
	if len(orig.Effects) > 0 {
		dup.Effects = make([]engine.ClipEffect, len(orig.Effects))
		for i, ef := range orig.Effects {
			ec := ef
			ec.Params = make([]engine.ParamSpec, len(ef.Params))
			for j, p := range ef.Params {
				pc := p
				if len(p.Keyframes) > 0 {
					pc.Keyframes = append([]engine.Keyframe(nil), p.Keyframes...)
				}
				if len(p.Options) > 0 {
					pc.Options = append([]string(nil), p.Options...)
				}
				ec.Params[j] = pc
			}
			dup.Effects[i] = ec
		}
	}
	if len(orig.Masks) > 0 {
		dup.Masks = make([]engine.LayerMask, len(orig.Masks))
		for i, mk := range orig.Masks {
			mc := mk
			if len(mk.Points) > 0 {
				mc.Points = append([][2]float64(nil), mk.Points...)
			}
			mc.Params = make([]engine.ParamSpec, len(mk.Params))
			for j, p := range mk.Params {
				pc := p
				if len(p.Keyframes) > 0 {
					pc.Keyframes = append([]engine.Keyframe(nil), p.Keyframes...)
				}
				mc.Params[j] = pc
			}
			dup.Masks[i] = mc
		}
	}
	if orig.Text != nil {
		tc := *orig.Text
		dup.Text = &tc
	}
	if orig.Shape != nil {
		sc := *orig.Shape
		dup.Shape = &sc
	}
	if len(orig.PathPoints) > 0 {
		dup.PathPoints = append([][2]float64(nil), orig.PathPoints...)
	}
	if len(orig.Midpoints) > 0 {
		dup.Midpoints = append([]int(nil), orig.Midpoints...)
	}
	return &dup
}

// CopySelected copies selected keyframes (if any) or selected layer(s) to the studio clipboard (Ctrl+C).
func (s *StudioState) CopySelected() {
	s.Project.RLock()
	defer s.Project.RUnlock()

	if len(s.SelectedKFs) > 0 {
		minF := 1 << 30
		var items []copiedKeyframeItem
		for ref := range s.SelectedKFs {
			var p *engine.ParamSpec
			if ref.NodeID != "" && s.Project.Scene != nil && s.Project.Scene.Graph != nil {
				if nd := s.Project.Scene.Graph.NodeByID(ref.NodeID); nd != nil {
					p = nd.Param(ref.ParamKey)
				}
			} else if cl := s.Project.ClipByID(ref.ClipID); cl != nil {
				p = cl.Param(ref.ParamKey)
			}
			if p != nil && ref.Index >= 0 && ref.Index < len(p.Keyframes) {
				kf := p.Keyframes[ref.Index]
				if kf.Frame < minF {
					minF = kf.Frame
				}
				items = append(items, copiedKeyframeItem{
					ClipID: ref.ClipID, NodeID: ref.NodeID, ParamKey: ref.ParamKey, KF: kf,
				})
			}
		}
		if len(items) > 0 {
			for i := range items {
				items[i].RelFrame = items[i].KF.Frame - minF
			}
			s.copiedKFs = items
			s.copiedClips = nil
			s.StatusSig.Set(fmt.Sprintf("Copied %d keyframes", len(items)))
			return
		}
	}

	ids := s.selectedClipIDsLocked()
	if len(ids) == 0 {
		return
	}
	var copied []*engine.Clip
	for _, cid := range ids {
		if cl := s.Project.ClipByID(cid); cl != nil {
			copied = append(copied, cloneClipDeep(cl))
		}
	}
	if len(copied) > 0 {
		s.copiedClips = copied
		s.copiedKFs = nil
		s.StatusSig.Set(fmt.Sprintf("Copied %d layer", len(copied)))
	}
}

// PasteClipboard pastes previously copied keyframes or layers at the playhead (Ctrl+V).
func (s *StudioState) PasteClipboard() {
	if len(s.copiedKFs) > 0 {
		s.PushUndo()
		f := s.FrameSig.Peek()
		pasted := 0
		s.Project.Lock()
		for _, item := range s.copiedKFs {
			var p *engine.ParamSpec
			targetF := f + item.RelFrame
			if item.NodeID != "" && s.Project.Scene != nil && s.Project.Scene.Graph != nil {
				if nd := s.Project.Scene.Graph.NodeByID(item.NodeID); nd != nil {
					p = nd.Param(item.ParamKey)
				}
			} else if cl := s.Project.ClipByID(item.ClipID); cl != nil {
				p = cl.Param(item.ParamKey)
				targetF = max(0, (f-cl.StartFrame)+item.RelFrame)
			}
			if p != nil {
				nkf := item.KF
				nkf.Frame = targetF
				replaced := false
				for i := range p.Keyframes {
					if p.Keyframes[i].Frame == targetF {
						p.Keyframes[i] = nkf
						replaced = true
						break
					}
				}
				if !replaced {
					p.Keyframes = append(p.Keyframes, nkf)
					sort.Slice(p.Keyframes, func(i, j int) bool { return p.Keyframes[i].Frame < p.Keyframes[j].Frame })
				}
				pasted++
			}
		}
		s.Project.Unlock()
		s.ExpandedRevSig.Update(func(v int) int { return v + 1 })
		s.StatusSig.Set(fmt.Sprintf("Pasted %d keyframes", pasted))
		s.MarkDirty()
		return
	}

	if len(s.copiedClips) == 0 {
		return
	}
	s.PushUndo()
	var lastCID string
	s.Project.Lock()
	for _, orig := range s.copiedClips {
		s.nextID++
		newCID := fmt.Sprintf("clip-%d", s.nextID)
		newNID := fmt.Sprintf("node-%d", s.nextID)
		layerIdx := len(s.Project.Scene.Layers)
		dup := cloneClipDeep(orig)
		dup.ID = newCID
		dup.Name = orig.Name + " Copy"
		dup.LayerIndex = layerIdx
		dup.NodeID = newNID
		for ei := range dup.Effects {
			s.nextID++
			dup.Effects[ei].ID = fmt.Sprintf("fx-%d", s.nextID)
		}
		for mi := range dup.Masks {
			s.nextID++
			dup.Masks[mi].ID = fmt.Sprintf("mask-%d", s.nextID)
		}
		s.Project.Scene.Layers = append(s.Project.Scene.Layers, engine.Layer{
			ID:    fmt.Sprintf("layer-%d", layerIdx),
			Name:  dup.Name,
			Index: layerIdx,
		})
		s.Project.Scene.Clips = append(s.Project.Scene.Clips, dup)
		if s.Project.Scene.Graph != nil {
			if origNd := s.Project.Scene.Graph.NodeByID(orig.NodeID); origNd != nil {
				nd := *origNd
				nd.ID = newNID
				nd.Title = dup.Name
				nd.ClipID = newCID
				nd.X += 24
				nd.Y += 28
				s.Project.Scene.Graph.Nodes = append(s.Project.Scene.Graph.Nodes, &nd)
				_ = s.Project.Scene.Graph.AddEdge(engine.Edge{
					ID: fmt.Sprintf("edge-%d", s.nextID), FromNodeID: newNID, FromPortID: "out", ToNodeID: "node-blend", ToPortID: "a",
				})
			}
		}
		lastCID = newCID
	}
	s.Project.Unlock()

	if lastCID != "" {
		s.SelectClip(lastCID)
	}
	s.GraphRevSig.Update(func(v int) int { return v + 1 })
	s.ExpandedRevSig.Update(func(v int) int { return v + 1 })
	s.EffectsRevSig.Update(func(v int) int { return v + 1 })
	s.StatusSig.Set(fmt.Sprintf("Pasted %d layer", len(s.copiedClips)))
	s.MarkDirty()
}

// DuplicateSelectedClip implements Ctrl+D (deep-cloning clip, keyframes, effects, and masks).
func (s *StudioState) DuplicateSelectedClip() {
	cid := s.SelectedClipSig.Peek()
	if cid == "" {
		return
	}
	s.PushUndo()
	s.nextID++
	newCID := fmt.Sprintf("clip-%d", s.nextID)
	newNID := fmt.Sprintf("node-%d", s.nextID)

	s.Project.Lock()
	orig := s.Project.ClipByID(cid)
	if orig == nil {
		s.Project.Unlock()
		return
	}
	layerIdx := len(s.Project.Scene.Layers)
	dup := cloneClipDeep(orig)
	dup.ID = newCID
	dup.Name = orig.Name + " Copy"
	dup.LayerIndex = layerIdx
	dup.NodeID = newNID
	for ei := range dup.Effects {
		s.nextID++
		dup.Effects[ei].ID = fmt.Sprintf("fx-%d", s.nextID)
	}
	for mi := range dup.Masks {
		s.nextID++
		dup.Masks[mi].ID = fmt.Sprintf("mask-%d", s.nextID)
	}
	s.Project.Scene.Layers = append(s.Project.Scene.Layers, engine.Layer{
		ID:    fmt.Sprintf("layer-%d", layerIdx),
		Name:  dup.Name,
		Index: layerIdx,
	})
	s.Project.Scene.Clips = append(s.Project.Scene.Clips, dup)

	if origNd := s.Project.Scene.Graph.NodeByID(orig.NodeID); origNd != nil {
		nd := *origNd
		nd.ID = newNID
		nd.Title = dup.Name
		nd.ClipID = newCID
		nd.X += 24
		nd.Y += 28
		s.Project.Scene.Graph.Nodes = append(s.Project.Scene.Graph.Nodes, &nd)
		_ = s.Project.Scene.Graph.AddEdge(engine.Edge{
			ID:         fmt.Sprintf("edge-%d", s.nextID),
			FromNodeID: newNID, FromPortID: "out",
			ToNodeID: "node-blend", ToPortID: "a",
		})
	}
	s.Project.Unlock()

	s.SelectClip(newCID)
	s.GraphRevSig.Update(func(v int) int { return v + 1 })
	s.ExpandedRevSig.Update(func(v int) int { return v + 1 })
	s.EffectsRevSig.Update(func(v int) int { return v + 1 })
	s.StatusSig.Set("Duplicated: " + dup.Name)
	s.MarkDirty()
}

// SplitClipAtPlayhead implements `C` (instant Cut at playhead without switching modes) and `Ctrl+Shift+D`.
func (s *StudioState) SplitClipAtPlayhead() {
	cid := s.SelectedClipSig.Peek()
	f := s.FrameSig.Peek()
	if cid == "" {
		return
	}
	s.Project.RLock()
	orig := s.Project.ClipByID(cid)
	if orig == nil || f <= orig.StartFrame+2 || f >= orig.EndFrame()-2 {
		s.Project.RUnlock()
		s.StatusSig.Set("Move playhead inside selected clip to cut")
		return
	}
	s.Project.RUnlock()

	s.PushUndo()
	s.nextID++
	rightID := fmt.Sprintf("clip-%d", s.nextID)

	s.Project.Lock()
	orig = s.Project.ClipByID(cid)
	leftDur := f - orig.StartFrame
	rightDur := orig.EndFrame() - f
	orig.Duration = leftDur

	right := cloneClipDeep(orig)
	right.ID = rightID
	right.Name = orig.Name + " 2"
	right.StartFrame = f
	right.Duration = rightDur
	for i := range right.Params {
		var kept []engine.Keyframe
		for _, kf := range right.Params[i].Keyframes {
			if kf.Frame >= leftDur {
				nkf := kf
				nkf.Frame -= leftDur
				kept = append(kept, nkf)
			}
		}
		right.Params[i].Keyframes = kept
	}
	s.Project.Scene.Clips = append(s.Project.Scene.Clips, right)
	s.Project.Unlock()

	s.SelectClip(rightID)
	s.GraphRevSig.Update(func(v int) int { return v + 1 })
	s.ExpandedRevSig.Update(func(v int) int { return v + 1 })
	s.StatusSig.Set(fmt.Sprintf("Cut clip at frame %d", f))
	s.MarkDirty()
}

// resolveRippleTargetLocked returns the selected clip if playhead is inside it,
// otherwise the topmost unlocked clip intersecting frame f.
func (s *StudioState) resolveRippleTargetLocked(f int) *engine.Clip {
	if s.Project == nil || s.Project.Scene == nil {
		return nil
	}
	if cid := s.SelectedClipSig.Peek(); cid != "" {
		if cl := s.Project.ClipByID(cid); cl != nil && f > cl.StartFrame+1 && f < cl.EndFrame()-1 {
			if cl.LayerIndex >= 0 && cl.LayerIndex < len(s.Project.Scene.Layers) && !s.Project.Scene.Layers[cl.LayerIndex].Locked {
				return cl
			}
		}
	}
	for _, cl := range s.Project.Scene.Clips {
		if f > cl.StartFrame+1 && f < cl.EndFrame()-1 {
			if cl.LayerIndex >= 0 && cl.LayerIndex < len(s.Project.Scene.Layers) && !s.Project.Scene.Layers[cl.LayerIndex].Locked {
				return cl
			}
		}
	}
	return nil
}

// RippleCutLeftAtPlayhead implements `Q` (Premiere/Resolve-style Ripple Trim Previous Edit to Playhead):
// trims from clip Start up to the playhead, removes the cut span, and pulls this clip + all subsequent
// clips on the same layer left to close the gap seamlessly.
func (s *StudioState) RippleCutLeftAtPlayhead() {
	f := s.FrameSig.Peek()
	s.Project.RLock()
	target := s.resolveRippleTargetLocked(f)
	if target == nil {
		s.Project.RUnlock()
		s.StatusSig.Set("Move playhead inside a clip to Ripple Cut Left (Q)")
		return
	}
	targetID := target.ID
	origStart := target.StartFrame
	s.Project.RUnlock()

	s.PushUndo()
	s.Project.Lock()
	cl := s.Project.ClipByID(targetID)
	if cl == nil || f <= cl.StartFrame+1 || f >= cl.EndFrame()-1 {
		s.Project.Unlock()
		return
	}
	cutFrames := f - cl.StartFrame
	layerIdx := cl.LayerIndex
	cl.Duration -= cutFrames
	// Shift clip keyframes left so animation stays locked to media content
	for i := range cl.Params {
		var kept []engine.Keyframe
		for _, kf := range cl.Params[i].Keyframes {
			if kf.Frame >= cutFrames {
				nkf := kf
				nkf.Frame -= cutFrames
				kept = append(kept, nkf)
			}
		}
		cl.Params[i].Keyframes = kept
	}
	// Pull all subsequent clips on the same layer left by cutFrames to close the gap!
	for _, other := range s.Project.Scene.Clips {
		if other.ID != cl.ID && other.LayerIndex == layerIdx && other.StartFrame >= origStart+cutFrames {
			other.StartFrame = max(0, other.StartFrame-cutFrames)
		}
	}
	s.Project.Unlock()

	s.SelectClip(targetID)
	s.SeekFrame(origStart)
	s.ExpandedRevSig.Update(func(v int) int { return v + 1 })
	s.StatusSig.Set(fmt.Sprintf("Ripple Cut Left: removed %d frames (Q)", cutFrames))
	s.MarkDirty()
}

// RippleCutRightAtPlayhead implements `W` (Premiere/Resolve-style Ripple Trim Next Edit to Playhead):
// trims from playhead to clip End, and pulls all subsequent clips on the same layer left to close the gap.
func (s *StudioState) RippleCutRightAtPlayhead() {
	f := s.FrameSig.Peek()
	s.Project.RLock()
	target := s.resolveRippleTargetLocked(f)
	if target == nil {
		s.Project.RUnlock()
		s.StatusSig.Set("Move playhead inside a clip to Ripple Cut Right (W)")
		return
	}
	targetID := target.ID
	s.Project.RUnlock()

	s.PushUndo()
	s.Project.Lock()
	cl := s.Project.ClipByID(targetID)
	if cl == nil || f <= cl.StartFrame+1 || f >= cl.EndFrame()-1 {
		s.Project.Unlock()
		return
	}
	oldEnd := cl.EndFrame()
	cutFrames := oldEnd - f
	layerIdx := cl.LayerIndex
	cl.Duration = f - cl.StartFrame
	for i := range cl.Params {
		var kept []engine.Keyframe
		for _, kf := range cl.Params[i].Keyframes {
			if kf.Frame <= cl.Duration {
				kept = append(kept, kf)
			}
		}
		cl.Params[i].Keyframes = kept
	}
	for _, other := range s.Project.Scene.Clips {
		if other.ID != cl.ID && other.LayerIndex == layerIdx && other.StartFrame >= oldEnd {
			other.StartFrame = max(0, other.StartFrame-cutFrames)
		}
	}
	s.Project.Unlock()

	s.SelectClip(targetID)
	s.ExpandedRevSig.Update(func(v int) int { return v + 1 })
	s.StatusSig.Set(fmt.Sprintf("Ripple Cut Right: removed %d frames (W)", cutFrames))
	s.MarkDirty()
}

// RippleDeleteSelected implements `Shift+Delete` / `Shift+Backspace`:
// deletes selected clip(s) and shifts all subsequent clips on the same layer(s) left to close every gap!
func (s *StudioState) RippleDeleteSelected() {
	toDelete := map[string]bool{}
	for cid := range s.SelectedClips {
		toDelete[cid] = true
	}
	if cur := s.SelectedClipSig.Peek(); cur != "" {
		toDelete[cur] = true
	}
	if len(toDelete) == 0 {
		return
	}

	s.PushUndo()
	s.Project.Lock()
	type delSpan struct {
		layer int
		end   int
		dur   int
	}
	var spans []delSpan
	kept := s.Project.Scene.Clips[:0]
	for _, cl := range s.Project.Scene.Clips {
		if toDelete[cl.ID] {
			spans = append(spans, delSpan{layer: cl.LayerIndex, end: cl.EndFrame(), dur: cl.Duration})
			continue
		}
		kept = append(kept, cl)
	}
	s.Project.Scene.Clips = kept

	// Close gaps on each affected layer (process descending by end frame so multiple spans compose cleanly).
	sort.Slice(spans, func(i, j int) bool { return spans[i].end > spans[j].end })
	totalClosed := 0
	for _, sp := range spans {
		totalClosed += sp.dur
		for _, cl := range s.Project.Scene.Clips {
			if cl.LayerIndex == sp.layer && cl.StartFrame >= sp.end {
				cl.StartFrame = max(0, cl.StartFrame-sp.dur)
			}
		}
	}
	s.Project.Unlock()

	s.SelectedClips = map[string]bool{}
	s.SelectedClipSig.Set("")
	s.SelectionRevSig.Update(func(v int) int { return v + 1 })
	s.ExpandedRevSig.Update(func(v int) int { return v + 1 })
	s.StatusSig.Set(fmt.Sprintf("Ripple Deleted %d clip(s) · closed %d frames", len(spans), totalClosed))
	s.MarkDirty()
}

// collectSnapTargetsLocked gathers magnetic snap frames: 0, playhead, work area, and every other clip's In/Out.
func (s *StudioState) collectSnapTargetsLocked(exclude map[string]bool) []int {
	targets := make([]int, 0, 16)
	targets = append(targets, 0, s.FrameSig.Peek(), s.WorkStartSig.Peek(), s.WorkEndSig.Peek())
	if s.Project != nil && s.Project.Scene != nil {
		for _, cl := range s.Project.Scene.Clips {
			if exclude != nil && exclude[cl.ID] {
				continue
			}
			targets = append(targets, cl.StartFrame, cl.EndFrame())
		}
	}
	return targets
}

// SnapFrameCandidate snaps a single frame (trim edge / keyframe) to the nearest magnetic target
// within ~9 pixels on screen when TimelineSnapSig is enabled.
func (s *StudioState) SnapFrameCandidate(frame int, zoom float32, exclude map[string]bool) (int, bool) {
	if s.TimelineSnapSig == nil || !s.TimelineSnapSig.Peek() {
		return frame, false
	}
	if zoom < 0.2 {
		zoom = 0.2
	}
	thresh := max(1, int(math.Round(9.0/float64(zoom))))

	s.Project.RLock()
	targets := s.collectSnapTargetsLocked(exclude)
	s.Project.RUnlock()

	bestDist := thresh + 1
	bestFrame := frame
	for _, t := range targets {
		d := absInt(frame - t)
		if d < bestDist {
			bestDist = d
			bestFrame = t
		}
	}
	if bestDist <= thresh {
		return bestFrame, true
	}
	return frame, false
}

// SnapClipMove snaps BOTH the leading edge (start) AND trailing edge (start+dur) of a moved clip
// against magnetic targets so clips snap flush end-to-start with zero gap!
// Returns (snappedStart, guideFrame, didSnap).
func (s *StudioState) SnapClipMove(desiredStart, dur int, zoom float32, exclude map[string]bool) (int, int, bool) {
	if s.TimelineSnapSig == nil || !s.TimelineSnapSig.Peek() {
		return desiredStart, -1, false
	}
	if zoom < 0.2 {
		zoom = 0.2
	}
	thresh := max(1, int(math.Round(9.0/float64(zoom))))

	s.Project.RLock()
	targets := s.collectSnapTargetsLocked(exclude)
	s.Project.RUnlock()

	desiredEnd := desiredStart + dur
	bestDist := thresh + 1
	snappedStart := desiredStart
	guideFrame := -1
	for _, t := range targets {
		if d := absInt(desiredStart - t); d < bestDist {
			bestDist = d
			snappedStart = t
			guideFrame = t
		}
		if d := absInt(desiredEnd - t); d < bestDist {
			bestDist = d
			snappedStart = max(0, t-dur)
			guideFrame = t
		}
	}
	if bestDist <= thresh {
		return snappedStart, guideFrame, true
	}
	return desiredStart, -1, false
}

// AlignClipInToPlayhead implements `[` key (move clip start to playhead).
func (s *StudioState) AlignClipInToPlayhead() {
	cid := s.SelectedClipSig.Peek()
	if cid == "" {
		return
	}
	s.PushUndo()
	f := s.FrameSig.Peek()
	s.Project.Lock()
	if cl := s.Project.ClipByID(cid); cl != nil {
		cl.StartFrame = f
	}
	s.Project.Unlock()
	s.StatusSig.Set(fmt.Sprintf("Aligned In to frame %d", f))
	s.MarkDirty()
}

// AlignClipOutToPlayhead implements `]` key (move clip end to playhead).
func (s *StudioState) AlignClipOutToPlayhead() {
	cid := s.SelectedClipSig.Peek()
	if cid == "" {
		return
	}
	s.PushUndo()
	f := s.FrameSig.Peek()
	s.Project.Lock()
	if cl := s.Project.ClipByID(cid); cl != nil {
		cl.StartFrame = max(0, f-cl.Duration)
	}
	s.Project.Unlock()
	s.StatusSig.Set(fmt.Sprintf("Aligned Out to frame %d", f))
	s.MarkDirty()
}

// TrimClipInToPlayhead implements `Alt+[` key (trim clip start to playhead).
func (s *StudioState) TrimClipInToPlayhead() {
	cid := s.SelectedClipSig.Peek()
	if cid == "" {
		return
	}
	s.PushUndo()
	f := s.FrameSig.Peek()
	s.Project.Lock()
	if cl := s.Project.ClipByID(cid); cl != nil {
		end := cl.EndFrame()
		if f < end-4 {
			cl.StartFrame = f
			cl.Duration = end - f
		}
	}
	s.Project.Unlock()
	s.StatusSig.Set(fmt.Sprintf("Trimmed In to frame %d", f))
	s.MarkDirty()
}

// TrimClipOutToPlayhead implements `Alt+]` key (trim clip end to playhead).
func (s *StudioState) TrimClipOutToPlayhead() {
	cid := s.SelectedClipSig.Peek()
	if cid == "" {
		return
	}
	s.PushUndo()
	f := s.FrameSig.Peek()
	s.Project.Lock()
	if cl := s.Project.ClipByID(cid); cl != nil {
		if f > cl.StartFrame+4 {
			cl.Duration = f - cl.StartFrame
		}
	}
	s.Project.Unlock()
	s.StatusSig.Set(fmt.Sprintf("Trimmed Out to frame %d", f))
	s.MarkDirty()
}

// JumpToClipInOut implements After Effects `I` / `O` keys (jump to selected clip In / Out point).
func (s *StudioState) JumpToClipInOut(out bool) {
	cid := s.SelectedClipSig.Peek()
	s.Project.RLock()
	cl := s.Project.ClipByID(cid)
	if cl == nil {
		s.Project.RUnlock()
		return
	}
	target := cl.StartFrame
	if out {
		target = max(0, cl.EndFrame()-1)
	}
	s.Project.RUnlock()
	s.PlayingSig.Set(false)
	s.SeekFrame(target)
}

// RevealProperty implements After Effects `P` / `S` / `R` / `T` / `U` keys!
func (s *StudioState) RevealProperty(paramKey string) {
	cid := s.SelectedClipSig.Peek()
	s.Project.RLock()
	cl := s.Project.ClipByID(cid)
	if cl == nil {
		s.Project.RUnlock()
		return
	}
	layerIdx := cl.LayerIndex
	s.Project.RUnlock()

	if paramKey == "u" {
		s.ToggleLayerExpanded(layerIdx)
		return
	}
	s.ExpandedLayers[layerIdx] = true
	s.ExpandedRevSig.Update(func(v int) int { return v + 1 })
	s.CurveParamKeySig.Set(paramKey)
	s.StatusSig.Set("Revealed property: " + paramKey)
}

// EasyEaseSelectedKeyframes implements `F9` on all selected keyframes (or active curve keyframe).
func (s *StudioState) EasyEaseSelectedKeyframes() {
	if len(s.SelectedKFs) == 0 {
		applyCurveEasing(s, engine.EasingEaseInOut)
		return
	}
	s.PushUndo()
	count := 0
	s.Project.Lock()
	for ref := range s.SelectedKFs {
		cl := s.Project.ClipByID(ref.ClipID)
		if cl == nil {
			continue
		}
		p := cl.Param(ref.ParamKey)
		if p == nil || ref.Index < 0 || ref.Index >= len(p.Keyframes) {
			continue
		}
		p.Keyframes[ref.Index].Easing = engine.EasingEaseInOut
		p.Keyframes[ref.Index].Bezier = engine.CubicBezier{X1: 0.42, Y1: 0, X2: 0.58, Y2: 1}
		count++
	}
	s.Project.Unlock()
	s.StatusSig.Set(fmt.Sprintf("Applied Easy Ease (F9) to %d keyframe(s)", count))
	s.MarkDirty()
}

// DeleteSelectedKeyframesOrClip deletes selected keyframes (priority) or selected clip(s) on Delete/Backspace.
func (s *StudioState) DeleteSelectedKeyframesOrClip() {
	if len(s.SelectedKFs) > 0 {
		s.PushUndo()
		// Group indices descending per (clipID, paramKey) so splice indices remain valid.
		type cpKey struct{ cid, pkey string }
		grouped := map[cpKey][]int{}
		for ref := range s.SelectedKFs {
			k := cpKey{ref.ClipID, ref.ParamKey}
			grouped[k] = append(grouped[k], ref.Index)
		}
		deleted := 0
		s.Project.Lock()
		for k, idxs := range grouped {
			cl := s.Project.ClipByID(k.cid)
			if cl == nil {
				continue
			}
			p := cl.Param(k.pkey)
			if p == nil {
				continue
			}
			sort.Sort(sort.Reverse(sort.IntSlice(idxs)))
			for _, idx := range idxs {
				if idx >= 0 && idx < len(p.Keyframes) {
					p.Keyframes = append(p.Keyframes[:idx], p.Keyframes[idx+1:]...)
					deleted++
				}
			}
		}
		s.Project.Unlock()
		s.SelectedKFs = map[KeyframeRef]bool{}
		s.SelectionRevSig.Update(func(v int) int { return v + 1 })
		s.StatusSig.Set(fmt.Sprintf("Deleted %d keyframe(s)", deleted))
		s.MarkDirty()
		return
	}

	// Otherwise delete selected clip(s), and automatically remove any layer that becomes empty!
	toDelete := map[string]bool{}
	for cid := range s.SelectedClips {
		toDelete[cid] = true
	}
	if cur := s.SelectedClipSig.Peek(); cur != "" {
		toDelete[cur] = true
	}
	if len(toDelete) == 0 {
		// If an empty layer row is selected, delete that layer!
		if selL := s.SelectedLayerSig.Peek(); selL >= 0 {
			s.DeleteLayer(selL)
		}
		return
	}
	s.PushUndo()
	s.Project.Lock()
	affectedLayers := map[int]bool{}
	kept := s.Project.Scene.Clips[:0]
	removed := 0
	for _, cl := range s.Project.Scene.Clips {
		if toDelete[cl.ID] {
			affectedLayers[cl.LayerIndex] = true
			removed++
			continue
		}
		kept = append(kept, cl)
	}
	s.Project.Scene.Clips = kept

	// Count remaining clips per layer and remove any affected layer that now has 0 clips!
	clipCount := map[int]int{}
	for _, cl := range s.Project.Scene.Clips {
		clipCount[cl.LayerIndex]++
	}
	var emptyLayers []int
	for li := range affectedLayers {
		if clipCount[li] == 0 {
			emptyLayers = append(emptyLayers, li)
		}
	}
	sort.Sort(sort.Reverse(sort.IntSlice(emptyLayers)))
	for _, li := range emptyLayers {
		s.deleteLayerLocked(li)
	}
	s.Project.Unlock()
	s.SelectedClips = map[string]bool{}
	s.SelectedClipSig.Set("")
	s.SelectedLayerSig.Set(-1)
	s.SelectionRevSig.Update(func(v int) int { return v + 1 })
	s.ExpandedRevSig.Update(func(v int) int { return v + 1 })
	s.GraphRevSig.Update(func(v int) int { return v + 1 })
	s.EffectsRevSig.Update(func(v int) int { return v + 1 })
	s.StatusSig.Set(fmt.Sprintf("Deleted %d item", removed))
	s.MarkDirty()
}

// DeleteLayer removes an entire Timeline layer row (empty or populated) and re-indexes remaining layers cleanly.
func (s *StudioState) DeleteLayer(layerIdx int) {
	s.Project.RLock()
	n := 0
	if s.Project.Scene != nil {
		n = len(s.Project.Scene.Layers)
	}
	s.Project.RUnlock()
	if layerIdx < 0 || layerIdx >= n {
		return
	}
	s.PushUndo()
	s.Project.Lock()
	layerName := s.Project.Scene.Layers[layerIdx].Name
	s.deleteLayerLocked(layerIdx)
	s.Project.Unlock()

	s.SelectedClips = map[string]bool{}
	s.SelectedClipSig.Set("")
	s.SelectedLayerSig.Set(-1)
	s.SelectionRevSig.Update(func(v int) int { return v + 1 })
	s.ExpandedRevSig.Update(func(v int) int { return v + 1 })
	s.GraphRevSig.Update(func(v int) int { return v + 1 })
	s.EffectsRevSig.Update(func(v int) int { return v + 1 })
	s.StatusSig.Set("Deleted layer: " + layerName)
	s.MarkDirty()
}

func (s *StudioState) deleteLayerLocked(layerIdx int) {
	sc := s.Project.Scene
	if sc == nil || layerIdx < 0 || layerIdx >= len(sc.Layers) {
		return
	}
	sc.Layers = append(sc.Layers[:layerIdx], sc.Layers[layerIdx+1:]...)
	for i := range sc.Layers {
		sc.Layers[i].Index = i
	}
	kept := sc.Clips[:0]
	for _, cl := range sc.Clips {
		if cl.LayerIndex == layerIdx {
			continue
		}
		if cl.LayerIndex > layerIdx {
			cl.LayerIndex--
		}
		kept = append(kept, cl)
	}
	sc.Clips = kept

	newExp := make(map[int]bool, len(s.ExpandedLayers))
	for k, v := range s.ExpandedLayers {
		if k == layerIdx {
			continue
		}
		if k > layerIdx {
			newExp[k-1] = v
		} else {
			newExp[k] = v
		}
	}
	s.ExpandedLayers = newExp
}

// ZoomTimelineToFit implements `\` key (fit full composition into viewport).
func (s *StudioState) ZoomTimelineToFit() {
	dur := float32(s.Project.DurationFrames)
	if dur <= 0 {
		dur = 300
	}
	z := clampF32(620.0/dur, 0.8, 12.0)
	s.TimelineZoomSig.Set(z)
	s.TimelinePanSig.Set(0)
	s.StatusSig.Set("Timeline fitted to view")
}

// CreateLayerPreset spawns a cleanly configured layer (text, adjustment, solid, shape, camera, group, filter, script, plugin).
func (s *StudioState) CreateLayerPreset(preset string) (string, string) {
	s.PushUndo()
	switch preset {
	case "text":
		cid, nid := s.AddQuickNode("Text Layer", engine.NodeTextLayer, engine.ClipKindText, "")
		s.Project.Lock()
		if cl := s.Project.ClipByID(cid); cl != nil {
			cl.Text = engine.DefaultTextProps("PVVVIUTLS")
			cl.TextContent = cl.Text.Content
			cl.ColorR, cl.ColorG, cl.ColorB = 0.96, 0.97, 1.0
			cl.Blend = engine.BlendNormal
			cl.Params = []engine.ParamSpec{
				{Key: "pos_x", Label: "Position X", Unit: "", Value: 0, Default: 0, Min: -1, Max: 1, Step: 0.01},
				{Key: "pos_y", Label: "Position Y", Unit: "", Value: 0, Default: 0, Min: -1, Max: 1, Step: 0.01},
				{Key: "scale", Label: "Scale", Unit: "×", Value: 1.0, Default: 1.0, Min: 0.1, Max: 4, Step: 0.02},
				{Key: "rotation", Label: "Rotation", Unit: "°", Value: 0, Default: 0, Min: -360, Max: 360, Step: 1},
				{Key: "opacity", Label: "Opacity", Unit: "", Value: 1.0, Default: 1.0, Min: 0, Max: 1, Step: 0.01},
			}
		}
		s.Project.Unlock()
		s.MarkDirty()
		return cid, nid
	case "adjustment":
		cid, nid := s.AddQuickNode("Adjustment Layer", engine.NodeBasicShader, engine.ClipKindAdjustment, "")
		s.Project.Lock()
		if cl := s.Project.ClipByID(cid); cl != nil {
			cl.Blend = engine.BlendNormal
			cl.Params = []engine.ParamSpec{
				{Key: "opacity", Label: "Opacity", Unit: "", Value: 1.0, Default: 1.0, Min: 0, Max: 1, Step: 0.01},
				{Key: "param_a", Label: "Exposure", Unit: "", Value: 0.35, Default: 0.35, Min: 0, Max: 1, Step: 0.02},
				{Key: "param_b", Label: "Chromatic Shift", Unit: "px", Value: 0, Default: 0, Min: 0, Max: 1, Step: 0.02},
				{Key: "param_c", Label: "Vignette", Unit: "", Value: 0, Default: 0, Min: 0, Max: 1, Step: 0.02},
			}
		}
		s.Project.Unlock()
		s.MarkDirty()
		return cid, nid
	case "solid":
		cid, nid := s.AddQuickNode("Solid Layer", engine.NodeSolidColor, engine.ClipKindSolid, "")
		s.Project.Lock()
		if cl := s.Project.ClipByID(cid); cl != nil {
			cl.Blend = engine.BlendNormal
			cl.GradientMode = "solid"
			cl.ColorR, cl.ColorG, cl.ColorB = 0.14, 0.20, 0.32
			cl.Params = []engine.ParamSpec{
				{Key: "opacity", Label: "Opacity", Unit: "", Value: 1.0, Default: 1.0, Min: 0, Max: 1, Step: 0.01},
				{Key: "param_a", Label: "Gradient", Unit: "", Value: 0.35, Default: 0.35, Min: 0, Max: 1, Step: 0.02},
			}
		}
		s.Project.Unlock()
		s.MarkDirty()
		return cid, nid
	case "shape":
		cid, nid := s.AddQuickNode("Shape Layer", engine.NodeShapeGen, engine.ClipKindShape, "")
		s.Project.Lock()
		if cl := s.Project.ClipByID(cid); cl != nil {
			cl.Shape = engine.DefaultShapeProps("rect")
			cl.Shape.FillEnabled = true
			cl.Shape.StrokeEnabled = true
			cl.ColorR, cl.ColorG, cl.ColorB = 0.24, 0.62, 0.92
			cl.Blend = engine.BlendNormal
			cl.Params = []engine.ParamSpec{
				{Key: "pos_x", Label: "Position X", Unit: "", Value: 0, Default: 0, Min: -1, Max: 1, Step: 0.01},
				{Key: "pos_y", Label: "Position Y", Unit: "", Value: 0, Default: 0, Min: -1, Max: 1, Step: 0.01},
				{Key: "scale", Label: "Scale", Unit: "×", Value: 0.90, Default: 0.90, Min: 0.1, Max: 4, Step: 0.02},
				{Key: "rotation", Label: "Rotation", Unit: "°", Value: 0, Default: 0, Min: -360, Max: 360, Step: 1},
				{Key: "opacity", Label: "Opacity", Unit: "", Value: 0.95, Default: 0.95, Min: 0, Max: 1, Step: 0.01},
			}
		}
		s.Project.Unlock()
		s.MarkDirty()
		return cid, nid
	case "camera":
		cid, nid := s.AddQuickNode("2.5D Camera", engine.NodeCamera25D, engine.ClipKindCamera, "")
		s.Project.Lock()
		if cl := s.Project.ClipByID(cid); cl != nil {
			cl.Params = []engine.ParamSpec{
				{Key: "pos_x", Label: "Camera X", Unit: "", Value: 0, Default: 0, Min: -2, Max: 2, Step: 0.02},
				{Key: "pos_y", Label: "Camera Y", Unit: "", Value: 0, Default: 0, Min: -2, Max: 2, Step: 0.02},
				{Key: "pos_z", Label: "Camera Z", Unit: "", Value: 0, Default: 0, Min: -2, Max: 2, Step: 0.02},
				{Key: "scale", Label: "Focal Length", Unit: "×", Value: 1.0, Default: 1.0, Min: 0.3, Max: 3, Step: 0.02},
				{Key: "param_a", Label: "Depth of Field", Unit: "", Value: 0.0, Default: 0.0, Min: 0, Max: 1, Step: 0.02},
			}
		}
		s.Project.Unlock()
		s.MarkDirty()
		return cid, nid
	case "group":
		cid, nid := s.AddQuickNode("Group Control", engine.NodeGroupControl, engine.ClipKindGroup, "")
		s.Project.Lock()
		if cl := s.Project.ClipByID(cid); cl != nil {
			cl.TargetRange = 0
			cl.Params = []engine.ParamSpec{
				{Key: "pos_x", Label: "Offset X", Unit: "", Value: 0, Default: 0, Min: -2, Max: 2, Step: 0.01},
				{Key: "pos_y", Label: "Offset Y", Unit: "", Value: 0, Default: 0, Min: -2, Max: 2, Step: 0.01},
				{Key: "scale", Label: "Scale", Unit: "×", Value: 1.0, Default: 1.0, Min: 0.1, Max: 4, Step: 0.02},
				{Key: "rotation", Label: "Rotation", Unit: "°", Value: 0, Default: 0, Min: -360, Max: 360, Step: 1},
				{Key: "opacity", Label: "Opacity", Unit: "", Value: 1.0, Default: 1.0, Min: 0, Max: 1, Step: 0.01},
			}
		}
		s.Project.Unlock()
		s.MarkDirty()
		return cid, nid
	case "filter":
		cid, nid := s.AddQuickNode("Filter Layer", engine.NodeAviUtlFilter, engine.ClipKindFilter, "")
		s.Project.Lock()
		if cl := s.Project.ClipByID(cid); cl != nil {
			cl.Params = []engine.ParamSpec{
				{Key: "opacity", Label: "Mix", Unit: "", Value: 0.85, Default: 0.85, Min: 0, Max: 1, Step: 0.01},
				{Key: "param_a", Label: "Amount", Unit: "", Value: 0.45, Default: 0.45, Min: 0, Max: 1, Step: 0.02},
				{Key: "param_b", Label: "Filter Type", Unit: "", Value: 0, Default: 0, Min: 0, Max: 4, Step: 1},
				{Key: "param_c", Label: "Detail", Unit: "", Value: 0.4, Default: 0.4, Min: 0, Max: 1, Step: 0.02},
			}
		}
		s.Project.Unlock()
		s.MarkDirty()
		return cid, nid
	case "script":
		return s.LoadLuaScript("Motion.anm2", "--track0:Amp,0,1,0.20,0.01\n--track1:Speed,0.1,8,2.0,0.1\nobj.ox = math.sin(obj.time * obj.track1) * obj.track0")
	case "plugin_aex":
		cid, nid := s.AddQuickNode("AEX Plugin", engine.NodePluginWorker, engine.ClipKindPlugin, ipc.HelperAEX)
		// Auto-load the first discovered .aex plugin if present in plugins/!
		for _, ext := range s.Plugins.Items {
			if ext.Kind == "aex" {
				_ = s.LoadPluginIntoClip(cid, ext.Path, "")
				break
			}
		}
		return cid, nid
	case "plugin_ofx":
		cid, nid := s.AddQuickNode("OFX Plugin", engine.NodePluginWorker, engine.ClipKindPlugin, ipc.HelperOFX)
		for _, ext := range s.Plugins.Items {
			if ext.Kind == "ofx" {
				_ = s.LoadPluginIntoClip(cid, ext.Path, "")
				break
			}
		}
		return cid, nid
	case "plugin_auf2":
		return s.AddQuickNode("AUF2 Plugin", engine.NodePluginWorker, engine.ClipKindPlugin, ipc.HelperAviUtl2)
	default:
		return s.AddQuickNode("Shape Layer", engine.NodeShapeGen, engine.ClipKindShape, "")
	}
}

// ImportMediaFiles loads one or more local media files into the Media Bin (and optionally adds them to Timeline).
func (s *StudioState) ImportMediaFiles(paths []string, addToTimeline bool) int {
	added := 0
	for _, p := range paths {
		s.nextID++
		aid := fmt.Sprintf("media-%d", s.nextID)
		asset, err := engine.LoadMediaAsset(aid, p)
		if err != nil {
			s.StatusSig.Set("Import failed: " + err.Error())
			continue
		}
		s.Project.Lock()
		s.Project.Media = append(s.Project.Media, asset)
		s.Project.Unlock()
		if asset.Kind == engine.MediaAudio || asset.Kind == engine.MediaVideo {
			engine.PreloadAudioAsync(asset.Path, func() {
				if s.Manager != nil {
					s.Manager.RunOnMainAsync(func() {
						s.CacheRevSig.Update(func(v int) int { return v + 1 })
					})
				}
			})
		}
		added++
		if addToTimeline {
			s.AddMediaAssetToTimeline(aid)
		}
	}
	if added > 0 {
		s.MediaRevSig.Update(func(v int) int { return v + 1 })
		s.UnsavedSig.Set(true)
		s.StatusSig.Set(fmt.Sprintf("Imported %d media file(s)", added))
	}
	return added
}

// ImportMediaDialog opens a native Windows multi-select dialog to import PNG/JPG/MP4/WAV into Media Bin.
func (s *StudioState) ImportMediaDialog(addToTimeline bool) {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Title:    "Import Media Files",
			Multiple: true,
			Filters: []mygo.FileFilter{
				{Name: "Media Files", Extensions: []string{"png", "jpg", "jpeg", "mp4", "mov", "mkv", "webm", "avi", "wav", "mp3", "flac", "ogg", "m4a", "aac"}},
			},
		})
		if err == nil && len(paths) > 0 && s.Manager != nil {
			s.Manager.RunOnMain(func() {
				s.ImportMediaFiles(paths, addToTimeline)
			})
		}
	}()
}

// AddMediaAssetToTimeline places an asset from the Media Bin onto a new Timeline layer at the playhead.
func (s *StudioState) AddMediaAssetToTimeline(assetID string) (string, string) {
	s.Project.RLock()
	asset := s.Project.MediaByID(assetID)
	s.Project.RUnlock()
	if asset == nil {
		return "", ""
	}
	s.PushUndo()
	cid, nid := s.AddQuickNode(asset.Name, engine.NodeMediaInput, engine.ClipKindMedia, "")
	s.Project.Lock()
	if cl := s.Project.ClipByID(cid); cl != nil {
		cl.AssetID = asset.ID
		cl.Blend = engine.BlendNormal
		if (asset.Kind == engine.MediaVideo || asset.Kind == engine.MediaAudio) && asset.DurationFrames > 0 {
			vfps := asset.FPS
			if vfps <= 0 {
				vfps = 60
				if asset.Kind == engine.MediaVideo {
					vfps = 30
				}
			}
			cfps := s.Project.FPS
			if cfps <= 0 {
				cfps = 60
			}
			mappedDur := int(float64(asset.DurationFrames) * (cfps / vfps))
			if mappedDur >= 15 {
				cl.Duration = mappedDur
				if cl.StartFrame+cl.Duration > s.Project.DurationFrames {
					s.Project.DurationFrames = cl.StartFrame + cl.Duration
					if s.Project.Scene != nil {
						s.Project.Scene.DurationFrames = s.Project.DurationFrames
					}
				}
			}
		}
		if asset.Kind == engine.MediaVideo || asset.Kind == engine.MediaAudio {
			cl.EnsureParam("volume", "Volume", "×", 1.0, 1.0, 0.0, 2.0, 0.02)
		}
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
	if s.Project.DurationFrames > s.WorkEndSig.Peek() {
		s.WorkEndSig.Set(s.Project.DurationFrames)
	}
	s.StatusSig.Set("Added to timeline: " + asset.Name)
	s.MarkDirty()
	return cid, nid
}

// BuildQuickAddCommands returns the items shown in the Ctrl+A Quick-Create Layer menu.
func (s *StudioState) BuildQuickAddCommands() []components.CommandItem {
	items := []components.CommandItem{
		{ID: "qa-text", Category: s.TPeek("cat.layer"), Title: s.TPeek("add.text"), Hint: "Text", Run: func() { s.CreateLayerPreset("text") }},
		{ID: "qa-adj", Category: s.TPeek("cat.layer"), Title: s.TPeek("add.adjustment"), Hint: "FX", Run: func() { s.CreateLayerPreset("adjustment") }},
		{ID: "qa-solid", Category: s.TPeek("cat.layer"), Title: s.TPeek("add.solid"), Hint: "Solid", Run: func() { s.CreateLayerPreset("solid") }},
		{ID: "qa-shape", Category: s.TPeek("cat.layer"), Title: s.TPeek("add.shape"), Hint: "Shape", Run: func() { s.CreateLayerPreset("shape") }},
		{ID: "qa-camera", Category: s.TPeek("cat.spatial"), Title: s.TPeek("add.camera"), Hint: "3D", Run: func() { s.CreateLayerPreset("camera") }},
		{ID: "qa-group", Category: s.TPeek("cat.control"), Title: s.TPeek("add.group"), Hint: "Group", Run: func() { s.CreateLayerPreset("group") }},
		{ID: "qa-filter", Category: s.TPeek("cat.fx"), Title: s.TPeek("add.filter"), Hint: "Filter", Run: func() { s.CreateLayerPreset("filter") }},
		{ID: "qa-media", Category: s.TPeek("cat.media"), Title: s.TPeek("add.import_media"), Hint: "PNG/JPG", Run: func() { s.ImportMediaDialog(true) }},
		{ID: "qa-lfo", Category: s.TPeek("cat.signal"), Title: s.TPeek("add.lfo"), Hint: "Signal", Run: func() { s.AddSignalOperator(engine.NodeLFO) }},
		{ID: "qa-beat", Category: s.TPeek("cat.signal"), Title: s.TPeek("add.beat"), Hint: "Signal", Run: func() { s.AddSignalOperator(engine.NodeBeatClock) }},
		{ID: "qa-script", Category: s.TPeek("cat.ext"), Title: s.TPeek("add.script"), Hint: "Script", Run: func() { s.CreateLayerPreset("script") }},
		{ID: "qa-aex", Category: s.TPeek("cat.plugin"), Title: s.TPeek("add.aex"), Hint: "Worker", Run: func() { s.CreateLayerPreset("plugin_aex") }},
		{ID: "qa-ofx", Category: s.TPeek("cat.plugin"), Title: s.TPeek("add.ofx"), Hint: "Worker", Run: func() { s.CreateLayerPreset("plugin_ofx") }},
		{ID: "qa-auf2", Category: s.TPeek("cat.plugin"), Title: s.TPeek("add.auf2"), Hint: "Worker", Run: func() { s.CreateLayerPreset("plugin_auf2") }},
	}
	for _, ext := range s.Plugins.Items {
		e := ext
		items = append(items, components.CommandItem{
			ID:       "qa-ext-" + e.ID,
			Category: e.Category,
			Title:    e.Name,
			Hint:     string(e.Kind),
			Run:      func() { s.ApplyExtension(e) },
		})
	}
	return items
}

// bindAEPRShortcuts registers unified studio keyboard shortcuts on a window.
func bindAEPRShortcuts(st *StudioState, winID WindowID) {
	// Global File / Command / Quick-Add / Undo-Redo
	ui.Shortcut(ui.Cmd, ui.KeyA, func() { st.ToggleQuickAddFor(winID) })
	ui.Shortcut(ui.Cmd, ui.KeyK, func() { st.TogglePaletteFor(winID) })
	ui.Shortcut(ui.Cmd, ui.KeyComma, func() { st.Manager.SetVisible(WinSettings, true) })
	ui.Shortcut(ui.Cmd, ui.KeyS, st.SaveProject)
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyS, st.SaveProjectAsDialog)
	ui.Shortcut(ui.Cmd, ui.KeyO, st.OpenProjectDialog)
	ui.Shortcut(ui.Cmd, ui.KeyN, st.NewEmptyProject)
	ui.Shortcut(ui.Cmd, ui.KeyZ, st.Undo)
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyZ, st.Redo)
	ui.Shortcut(ui.Cmd, ui.KeyY, st.Redo)
	ui.Shortcut(ui.Cmd, ui.KeyM, func() { _ = st.StartExport("avvvi_export.mp4") })

	// Transport (AE + PR)
	ui.Shortcut(0, ui.KeySpace, st.TogglePlay)
	ui.Shortcut(0, ui.KeyJ, st.ShuttleReverse)
	ui.Shortcut(0, ui.KeyK, st.ShuttleStop)
	ui.Shortcut(0, ui.KeyL, st.ShuttleForward)
	ui.Shortcut(0, ui.KeyLeft, func() { st.StepFrame(-1) })
	ui.Shortcut(0, ui.KeyRight, func() { st.StepFrame(1) })
	ui.Shortcut(ui.Shift, ui.KeyLeft, func() { st.StepFrame(-10) })
	ui.Shortcut(ui.Shift, ui.KeyRight, func() { st.StepFrame(10) })
	ui.Shortcut(0, ui.KeyPageUp, func() { st.StepFrame(-1) })
	ui.Shortcut(0, ui.KeyPageDown, func() { st.StepFrame(1) })
	ui.Shortcut(ui.Shift, ui.KeyPageUp, func() { st.StepFrame(-10) })
	ui.Shortcut(ui.Shift, ui.KeyPageDown, func() { st.StepFrame(10) })
	ui.Shortcut(0, ui.KeyHome, func() { st.PlayingSig.Set(false); st.SeekFrame(0) })
	ui.Shortcut(0, ui.KeyEnd, func() { st.PlayingSig.Set(false); st.SeekFrame(st.Project.DurationFrames - 1) })

	// Editing & Trimming
	ui.Shortcut(ui.Cmd, ui.KeyC, st.CopySelected)
	ui.Shortcut(ui.Cmd, ui.KeyV, st.PasteClipboard)
	ui.Shortcut(ui.Cmd, ui.KeyD, st.DuplicateSelectedClip)
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyD, st.SplitClipAtPlayhead)
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyC, func() { _, _ = st.PreComposeSelected("") })
	ui.Shortcut(0, ui.KeyV, func() { st.ToolModeSig.Set("select") })
	ui.Shortcut(0, ui.KeyC, st.SplitClipAtPlayhead)
	ui.Shortcut(0, ui.KeyQ, st.RippleCutLeftAtPlayhead)
	ui.Shortcut(0, ui.KeyW, st.RippleCutRightAtPlayhead)
	ui.Shortcut(ui.Alt, ui.KeyS, func() {
		next := !st.TimelineSnapSig.Peek()
		st.TimelineSnapSig.Set(next)
		if next {
			st.StatusSig.Set("Magnetic Snap: ON")
		} else {
			st.StatusSig.Set("Magnetic Snap: OFF")
		}
	})
	// Reorder selected layer up/down (Ctrl+[ / Ctrl+])
	ui.Shortcut(ui.Cmd, ui.KeyBracketLeft, func() {
		st.Project.RLock()
		cl := st.Project.ClipByID(st.SelectedClipSig.Peek())
		idx := -1
		if cl != nil {
			idx = cl.LayerIndex
		}
		st.Project.RUnlock()
		if idx > 0 {
			st.MoveLayer(idx, idx-1)
		}
	})
	ui.Shortcut(ui.Cmd, ui.KeyBracketRight, func() {
		st.Project.RLock()
		cl := st.Project.ClipByID(st.SelectedClipSig.Peek())
		idx := -1
		maxIdx := len(st.Project.Scene.Layers) - 1
		if cl != nil {
			idx = cl.LayerIndex
		}
		st.Project.RUnlock()
		if idx >= 0 && idx < maxIdx {
			st.MoveLayer(idx, idx+1)
		}
	})
	ui.Shortcut(0, ui.KeyBracketLeft, st.AlignClipInToPlayhead)
	ui.Shortcut(0, ui.KeyBracketRight, st.AlignClipOutToPlayhead)
	ui.Shortcut(ui.Alt, ui.KeyBracketLeft, st.TrimClipInToPlayhead)
	ui.Shortcut(ui.Alt, ui.KeyBracketRight, st.TrimClipOutToPlayhead)
	ui.Shortcut(0, ui.KeyB, func() {
		f := st.FrameSig.Peek()
		if f < st.WorkEndSig.Peek()-5 {
			st.WorkStartSig.Set(f)
			st.StatusSig.Set(fmt.Sprintf("Work area start = %d", f))
		}
	})
	ui.Shortcut(0, ui.KeyN, func() {
		f := st.FrameSig.Peek()
		if f > st.WorkStartSig.Peek()+5 {
			st.WorkEndSig.Set(f)
			st.StatusSig.Set(fmt.Sprintf("Work area end = %d", f))
		}
	})
	ui.Shortcut(0, ui.KeyI, func() { st.JumpToClipInOut(false) })
	ui.Shortcut(0, ui.KeyO, func() { st.JumpToClipInOut(true) })

	// AE Property Reveal + Curve Editor + Keyframe Easy Ease
	ui.Shortcut(0, ui.KeyP, func() { st.RevealProperty("pos_x") })
	ui.Shortcut(0, ui.KeyS, func() { st.RevealProperty("scale") })
	ui.Shortcut(0, ui.KeyR, func() { st.RevealProperty("rotation") })
	ui.Shortcut(0, ui.KeyT, func() { st.RevealProperty("opacity") })
	ui.Shortcut(0, ui.KeyU, func() { st.RevealProperty("u") })
	ui.Shortcut(0, ui.KeyF9, st.EasyEaseSelectedKeyframes)
	ui.Shortcut(ui.Shift, ui.KeyF3, func() { st.CurveModeSig.Update(func(v bool) bool { return !v }) })
	ui.Shortcut(0, ui.KeyG, func() { st.CurveModeSig.Update(func(v bool) bool { return !v }) })

	// Timeline Zoom (PR + AE)
	ui.Shortcut(0, ui.KeyEqual, func() {
		st.TimelineZoomSig.Update(func(v float32) float32 { return clampF32(v*1.25, 0.8, 18.0) })
	})
	ui.Shortcut(0, ui.KeyMinus, func() {
		st.TimelineZoomSig.Update(func(v float32) float32 { return clampF32(v*0.8, 0.8, 18.0) })
	})
	ui.Shortcut(0, ui.KeyBackslash, st.ZoomTimelineToFit)

	// Delete selected keyframes or clip (+ Shift+Delete / Shift+Backspace for Ripple Delete!)
	if winID != WinPatch {
		ui.Shortcut(0, ui.KeyDelete, st.DeleteSelectedKeyframesOrClip)
		ui.Shortcut(0, ui.KeyBackspace, st.DeleteSelectedKeyframesOrClip)
		ui.Shortcut(ui.Shift, ui.KeyDelete, st.RippleDeleteSelected)
		ui.Shortcut(ui.Shift, ui.KeyBackspace, st.RippleDeleteSelected)
	}
}
