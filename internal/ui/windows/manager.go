package windows

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"avvvi/internal/assets"
	"avvvi/internal/live"
	"avvvi/internal/ui/theme"
)

// WindowID identifies each independent studio window.
type WindowID string

const (
	WinPreview      WindowID = "preview"
	WinPreview2     WindowID = "preview2"
	WinTimeline     WindowID = "timeline"
	WinPatch        WindowID = "patch"
	WinInspector    WindowID = "inspector"
	WinMediaBin     WindowID = "mediabin"
	WinEffects      WindowID = "effects"
	WinFlux         WindowID = "flux"
	WinCharacter    WindowID = "character"
	WinPreviewCtrl  WindowID = "preview_ctrl"
	WinExport       WindowID = "export"
	WinWelcome      WindowID = "welcome"
	WinCompSettings WindowID = "comp_settings"
	WinSettings     WindowID = "settings"
	WinDocked        WindowID = "docked"
	WinModeBar       WindowID = "mode_bar"
	WinProjectionMap WindowID = "projection_map"
)

// SavedWindowRect persists bounds, visibility, and AlwaysOnTop across restarts.
type SavedWindowRect struct {
	X           int  `json:"x"`
	Y           int  `json:"y"`
	Width       int  `json:"width"`
	Height      int  `json:"height"`
	Visible     bool `json:"visible"`
	AlwaysOnTop bool `json:"always_on_top"`
}

// LayoutSnapshot stores the geometry, workspace mode, dual-mode profile, and visibility of all studio windows.
type LayoutSnapshot struct {
	WorkspaceMode    string                       `json:"workspace_mode,omitempty"`
	WorkspaceProfile string                       `json:"workspace_profile,omitempty"`
	Windows          map[WindowID]SavedWindowRect `json:"windows"`
	StudioWindows    map[WindowID]SavedWindowRect `json:"studio_windows,omitempty"`
	LiveWindows      map[WindowID]SavedWindowRect `json:"live_windows,omitempty"`
}

// WindowManager coordinates creation, layout persistence, visibility toggling,
// unlimited dynamic Preview windows, OS file drag-and-drop, and main-thread dispatch.
type WindowManager struct {
	mu             sync.RWMutex
	state          *StudioState
	wins           map[WindowID]*mygo.Window
	visible        map[WindowID]bool
	extraPreviews  map[WindowID]*mygo.Window
	nextPreviewIdx int
	extraNotes     map[WindowID]*mygo.Window
	nextNotesIdx   int
	projectionWin  *mygo.Window
	editorEntered  bool
	layoutPath     string
	saved          LayoutSnapshot
	stopCh         chan struct{}
	quitting       bool
	tickBusy       atomic.Bool
}

// NewWindowManager creates the multi-window orchestrator and loads any saved layout.
func NewWindowManager(state *StudioState) *WindowManager {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		cfgDir = "."
	}
	layoutPath := filepath.Join(cfgDir, "pvvviutls", "window_layout_v3.json")

	wm := &WindowManager{
		state:          state,
		wins:           make(map[WindowID]*mygo.Window, 16),
		visible:        make(map[WindowID]bool, 16),
		extraPreviews:  make(map[WindowID]*mygo.Window),
		nextPreviewIdx: 2,
		extraNotes:     make(map[WindowID]*mygo.Window),
		nextNotesIdx:   1,
		layoutPath:     layoutPath,
		saved:          defaultLayout(),
		stopCh:         make(chan struct{}),
	}
	wm.loadLayout()
	state.Manager = wm
	return wm
}

func defaultLayout() LayoutSnapshot {
	base := map[WindowID]SavedWindowRect{
		WinPreview:      {X: 36, Y: 32, Width: 640, Height: 410, Visible: true, AlwaysOnTop: false},
		WinPreview2:     {X: 690, Y: 40, Width: 520, Height: 340, Visible: false, AlwaysOnTop: false},
		WinPatch:        {X: 692, Y: 32, Width: 820, Height: 410, Visible: false, AlwaysOnTop: false},
		WinTimeline:     {X: 36, Y: 454, Width: 1040, Height: 400, Visible: true, AlwaysOnTop: false},
		WinInspector:    {X: 1092, Y: 454, Width: 376, Height: 472, Visible: true, AlwaysOnTop: false},
		WinMediaBin:     {X: 36, Y: 40, Width: 320, Height: 440, Visible: true, AlwaysOnTop: false},
		WinEffects:      {X: 1470, Y: 32, Width: 300, Height: 460, Visible: true, AlwaysOnTop: false},
		WinFlux:         {X: 1092, Y: 32, Width: 310, Height: 430, Visible: false, AlwaysOnTop: false},
		WinCharacter:    {X: 1092, Y: 60, Width: 310, Height: 460, Visible: false, AlwaysOnTop: false},
		WinPreviewCtrl:  {X: 700, Y: 454, Width: 300, Height: 380, Visible: false, AlwaysOnTop: false},
		WinExport:       {X: 460, Y: 140, Width: 540, Height: 540, Visible: false, AlwaysOnTop: false},
		WinWelcome:      {X: 380, Y: 80, Width: 620, Height: 640, Visible: true, AlwaysOnTop: false},
		WinCompSettings: {X: 480, Y: 160, Width: 480, Height: 500, Visible: false, AlwaysOnTop: false},
		WinSettings:     {X: 460, Y: 160, Width: 560, Height: 560, Visible: false, AlwaysOnTop: false},
		WinDocked:        {X: 60, Y: 40, Width: 1380, Height: 840, Visible: false, AlwaysOnTop: false},
		WinModeBar:       {X: 460, Y: 8, Width: 680, Height: 44, Visible: true, AlwaysOnTop: true},
		WinProjectionMap: {X: 160, Y: 72, Width: 1120, Height: 680, Visible: false, AlwaysOnTop: false},
	}
	live := map[WindowID]SavedWindowRect{
		WinModeBar:   {X: 520, Y: 8, Width: 560, Height: 44, Visible: true, AlwaysOnTop: true},
		WinPreview:   {X: 36, Y: 62, Width: 680, Height: 440, Visible: true, AlwaysOnTop: false},
		WinPatch:     {X: 730, Y: 62, Width: 820, Height: 540, Visible: true, AlwaysOnTop: false},
		WinInspector: {X: 36, Y: 516, Width: 420, Height: 400, Visible: true, AlwaysOnTop: false},
		WinTimeline:  {X: 472, Y: 616, Width: 1078, Height: 300, Visible: false, AlwaysOnTop: false},
		WinMediaBin:  {X: 36, Y: 516, Width: 320, Height: 400, Visible: false, AlwaysOnTop: false},
		WinEffects:   {X: 1470, Y: 62, Width: 300, Height: 460, Visible: false, AlwaysOnTop: false},
	}
	studio := make(map[WindowID]SavedWindowRect, len(base))
	for k, v := range base {
		studio[k] = v
	}
	return LayoutSnapshot{
		WorkspaceProfile: ProfileStudio,
		Windows:          base,
		StudioWindows:    studio,
		LiveWindows:      live,
	}
}

// SaveProfileSnapshot snapshots the current window bounds & visibility under profile ("studio"|"live").
func (wm *WindowManager) SaveProfileSnapshot(profile string) {
	wm.mu.Lock()
	defer wm.mu.Unlock()
	if wm.saved.StudioWindows == nil {
		wm.saved.StudioWindows = make(map[WindowID]SavedWindowRect, 16)
	}
	if wm.saved.LiveWindows == nil {
		wm.saved.LiveWindows = make(map[WindowID]SavedWindowRect, 16)
	}
	target := wm.saved.StudioWindows
	if profile == ProfileLive {
		target = wm.saved.LiveWindows
	}
	for id, prev := range wm.saved.Windows {
		rec := prev
		rec.Visible = wm.visible[id]
		if w := wm.wins[id]; w != nil && !w.IsDestroyed() {
			b := w.Bounds()
			if b.Width >= 240 && b.Height >= 180 {
				rec.X = b.X
				rec.Y = b.Y
				rec.Width = b.Width
				rec.Height = b.Height
			}
			rec.AlwaysOnTop = w.IsAlwaysOnTop()
		}
		target[id] = rec
	}
}

// ApplyProfileSnapshot restores independent window bounds & visibility for profile ("studio"|"live")
// without destroying or resetting any underlying project assets.
func (wm *WindowManager) ApplyProfileSnapshot(profile string) {
	if wm.state.WorkspaceModeSig.Peek() == "docked" {
		return
	}
	wm.mu.RLock()
	var src map[WindowID]SavedWindowRect
	if profile == ProfileLive {
		src = wm.saved.LiveWindows
	} else {
		src = wm.saved.StudioWindows
	}
	snapshot := make(map[WindowID]SavedWindowRect, len(src))
	for k, v := range src {
		snapshot[k] = v
	}
	wm.mu.RUnlock()

	managed := []WindowID{WinPreview, WinPatch, WinTimeline, WinInspector, WinMediaBin, WinEffects, WinFlux, WinCharacter}
	for _, id := range managed {
		rec, ok := snapshot[id]
		if !ok {
			continue
		}
		if w := wm.Window(id); w != nil && !w.IsDestroyed() && rec.Width >= 240 && rec.Height >= 180 {
			w.SetPosition(rec.X, rec.Y)
			w.SetSize(rec.Width, rec.Height)
		}
		vis := rec.Visible
		// Studio mode MUST ALWAYS keep Timeline visible (never accidentally hide Timeline!).
		if profile == ProfileStudio && id == WinTimeline {
			vis = true
		}
		wm.SetVisible(id, vis)
	}
	wm.SetVisible(WinModeBar, true)
}

func (wm *WindowManager) loadLayout() {
	data, err := os.ReadFile(wm.layoutPath)
	if err != nil {
		return
	}
	var snap LayoutSnapshot
	if err := json.Unmarshal(data, &snap); err == nil && len(snap.Windows) > 0 {
		if snap.WorkspaceMode == "docked" || snap.WorkspaceMode == "multi" {
			wm.saved.WorkspaceMode = snap.WorkspaceMode
		} else if d, ok := snap.Windows[WinDocked]; ok && d.Visible {
			wm.saved.WorkspaceMode = "docked"
		}
		if snap.WorkspaceProfile == ProfileLive || snap.WorkspaceProfile == ProfileStudio {
			wm.saved.WorkspaceProfile = snap.WorkspaceProfile
		}
		for k, v := range snap.Windows {
			if v.Width >= 240 && v.Height >= 180 {
				wm.saved.Windows[k] = v
			}
		}
		for k, v := range snap.StudioWindows {
			if v.Width >= 240 && v.Height >= 180 {
				wm.saved.StudioWindows[k] = v
			}
		}
		for k, v := range snap.LiveWindows {
			if v.Width >= 240 && v.Height >= 180 {
				wm.saved.LiveWindows[k] = v
			}
		}
	}
}

// SaveLayout writes all window bounds, workspace mode, dual-mode profiles, and visibility flags to disk.
func (wm *WindowManager) SaveLayout() {
	if wm.state != nil && wm.state.WorkspaceProfileSig != nil {
		wm.SaveProfileSnapshot(wm.state.WorkspaceProfileSig.Peek())
	}
	wm.mu.RLock()
	if !wm.editorEntered {
		wm.mu.RUnlock()
		return
	}
	snap := LayoutSnapshot{
		WorkspaceMode:    wm.state.WorkspaceModeSig.Peek(),
		WorkspaceProfile: wm.state.WorkspaceProfileSig.Peek(),
		Windows:          make(map[WindowID]SavedWindowRect, 16),
		StudioWindows:    make(map[WindowID]SavedWindowRect, len(wm.saved.StudioWindows)),
		LiveWindows:      make(map[WindowID]SavedWindowRect, len(wm.saved.LiveWindows)),
	}
	for k, v := range wm.saved.StudioWindows {
		snap.StudioWindows[k] = v
	}
	for k, v := range wm.saved.LiveWindows {
		snap.LiveWindows[k] = v
	}
	for id, prev := range wm.saved.Windows {
		rec := prev
		rec.Visible = wm.visible[id]
		if w := wm.wins[id]; w != nil && !w.IsDestroyed() {
			b := w.Bounds()
			if b.Width >= 240 && b.Height >= 180 {
				rec.X = b.X
				rec.Y = b.Y
				rec.Width = b.Width
				rec.Height = b.Height
			}
			rec.AlwaysOnTop = w.IsAlwaysOnTop()
		}
		snap.Windows[id] = rec
	}
	wm.mu.RUnlock()

	_ = os.MkdirAll(filepath.Dir(wm.layoutPath), 0o755)
	if raw, err := json.MarshalIndent(snap, "", "  "); err == nil {
		_ = os.WriteFile(wm.layoutPath, raw, 0o644)
	}
}

func bindAdaptiveTheme(st *StudioState) {
	darkTheme := theme.BuildMyGoTheme()
	lightTheme := theme.BuildMyGoLightTheme()
	c := ui.Current()
	ui.Effect(func() {
		if st.DarkThemeSig.Get() {
			c.SetTheme(darkTheme)
		} else {
			c.SetTheme(lightTheme)
		}
	})
}

// OpenAll creates all native GPU windows. On startup, ONLY the Opening Panel (WinWelcome)
// is displayed; editor windows appear ONLY after creating or opening a project via EnterEditor()!
func (wm *WindowManager) OpenAll() {
	dockedMode := wm.saved.WorkspaceMode == "docked" || wm.saved.Windows[WinDocked].Visible
	if dockedMode {
		wm.state.WorkspaceModeSig.Set("docked")
	} else {
		wm.state.WorkspaceModeSig.Set("multi")
	}

	wm.state.PreviewTopSig.Set(wm.saved.Windows[WinPreview].AlwaysOnTop)
	wm.state.TimelineTopSig.Set(wm.saved.Windows[WinTimeline].AlwaysOnTop)
	wm.state.PatchTopSig.Set(wm.saved.Windows[WinPatch].AlwaysOnTop)
	wm.state.InspectorTopSig.Set(wm.saved.Windows[WinInspector].AlwaysOnTop)
	wm.state.SettingsTopSig.Set(wm.saved.Windows[WinSettings].AlwaysOnTop)

	showOnlyWelcome := wm.state.ShowWelcomeSig.Peek()
	wm.editorEntered = !showOnlyWelcome

	wm.createWindow(WinPreview, "PVVVIUTLS — Preview", 320, 220, true, func() {
		bindAdaptiveTheme(wm.state)
		renderPreviewWindow(wm.state, func() *mygo.Window { return wm.Window(WinPreview) })
	})
	wm.createWindow(WinPatch, "PVVVIUTLS — Node Editor", 420, 260, true, func() {
		bindAdaptiveTheme(wm.state)
		renderPatchWindow(wm.state, func() *mygo.Window { return wm.Window(WinPatch) })
	})
	wm.createWindow(WinInspector, "PVVVIUTLS — Inspector", 300, 260, true, func() {
		bindAdaptiveTheme(wm.state)
		renderInspectorWindow(wm.state, func() *mygo.Window { return wm.Window(WinInspector) })
	})
	wm.createWindow(WinMediaBin, "PVVVIUTLS — Project", 280, 280, true, func() {
		bindAdaptiveTheme(wm.state)
		renderMediaBinWindow(wm.state, func() *mygo.Window { return wm.Window(WinMediaBin) })
	})
	wm.createWindow(WinEffects, "PVVVIUTLS — Effects", 260, 280, true, func() {
		bindAdaptiveTheme(wm.state)
		renderEffectsWindow(wm.state, func() *mygo.Window { return wm.Window(WinEffects) })
	})
	wm.createWindow(WinFlux, "PVVVIUTLS — Curves & Align", 280, 360, true, func() {
		bindAdaptiveTheme(wm.state)
		renderFluxWindow(wm.state, func() *mygo.Window { return wm.Window(WinFlux) })
	})
	wm.createWindow(WinCharacter, "PVVVIUTLS — Typography", 280, 320, true, func() {
		bindAdaptiveTheme(wm.state)
		renderCharacterWindow(wm.state, func() *mygo.Window { return wm.Window(WinCharacter) })
	})
	wm.createWindow(WinPreviewCtrl, "PVVVIUTLS — Playback", 260, 300, true, func() {
		bindAdaptiveTheme(wm.state)
		renderPreviewCtrlWindow(wm.state, func() *mygo.Window { return wm.Window(WinPreviewCtrl) })
	})
	wm.createWindow(WinExport, "PVVVIUTLS — Export", 460, 420, true, func() {
		bindAdaptiveTheme(wm.state)
		renderExportWindow(wm.state, func() *mygo.Window { return wm.Window(WinExport) })
	})
	wm.createWindow(WinCompSettings, "PVVVIUTLS — Composition Settings", 440, 420, true, func() {
		bindAdaptiveTheme(wm.state)
		renderCompSettingsWindow(wm.state, func() *mygo.Window { return wm.Window(WinCompSettings) })
	})
	wm.createWindow(WinSettings, "PVVVIUTLS — Settings", 460, 420, true, func() {
		bindAdaptiveTheme(wm.state)
		renderSettingsWindow(wm.state, func() *mygo.Window { return wm.Window(WinSettings) })
	})
	wm.createWindow(WinDocked, "PVVVIUTLS — Workspace", 960, 620, true, func() {
		bindAdaptiveTheme(wm.state)
		renderDockedWindow(wm.state, func() *mygo.Window { return wm.Window(WinDocked) })
	})
	wm.createWindow(WinTimeline, "PVVVIUTLS — Timeline", 640, 260, true, func() {
		bindAdaptiveTheme(wm.state)
		renderTimelineWindow(wm.state, func() *mygo.Window { return wm.Window(WinTimeline) })
	})
	wm.createWindow(WinModeBar, "PVVVIUTLS — Mode", 420, 42, true, func() {
		bindAdaptiveTheme(wm.state)
		renderModeBarWindow(wm.state, func() *mygo.Window { return wm.Window(WinModeBar) })
	})
	wm.createWindow(WinProjectionMap, "PVVVIUTLS — Projection Mapping", 820, 520, true, func() {
		bindAdaptiveTheme(wm.state)
		renderProjectionMappingWindow(wm.state, func() *mygo.Window { return wm.Window(WinProjectionMap) })
	})
	wm.createWindow(WinWelcome, "PVVVIUTLS — Start", 520, 480, !showOnlyWelcome, func() {
		bindAdaptiveTheme(wm.state)
		renderWelcomeWindow(wm.state, func() *mygo.Window { return wm.Window(WinWelcome) })
	})

	if !showOnlyWelcome {
		wm.EnterEditor()
	} else {
		wm.SetVisible(WinWelcome, true)
	}

	go wm.runClockLoop()
}

// EnterEditor transitions cleanly from the Opening Panel into the full studio workspace.
func (wm *WindowManager) EnterEditor() {
	wm.mu.Lock()
	wm.editorEntered = true
	wm.mu.Unlock()

	wm.state.ShowWelcomeSig.Set(false)
	wm.SetVisible(WinWelcome, false)

	if wm.state.WorkspaceModeSig.Peek() == "docked" {
		wm.SetVisible(WinDocked, true)
	} else {
		wm.SetVisible(WinModeBar, true)
		wm.SetVisible(WinTimeline, true)
		showOrDefault := func(id WindowID, fallback bool) {
			if rec, ok := wm.saved.Windows[id]; ok {
				wm.SetVisible(id, rec.Visible)
			} else {
				wm.SetVisible(id, fallback)
			}
		}
		showOrDefault(WinPreview, true)
		showOrDefault(WinPatch, false)
		showOrDefault(WinInspector, true)
		showOrDefault(WinMediaBin, true)
		showOrDefault(WinEffects, true)
		if !wm.IsVisible(WinPreview) && !wm.IsVisible(WinPatch) && !wm.IsVisible(WinInspector) {
			wm.SetVisible(WinPreview, true)
			wm.SetVisible(WinInspector, true)
		}
	}
	wm.state.StartBackgroundCacher()
	if len(wm.state.ecEffects) == 0 {
		wm.state.ScanEffectCraftAsync()
	}
}

// OpenNewPreviewWindow spawns a brand-new independent Preview window (unlimited count!).
// Each Preview window has its own Comp/Footage source selector, Zoom, Pin, and FileDrop handler.
func (wm *WindowManager) OpenNewPreviewWindow(initialTarget string) WindowID {
	wm.mu.Lock()
	idx := wm.nextPreviewIdx
	wm.nextPreviewIdx++
	id := WindowID(fmt.Sprintf("preview-%d", idx))
	wm.mu.Unlock()

	title := fmt.Sprintf("PVVVIUTLS — Preview %d", idx)
	label := fmt.Sprintf("Preview %d", idx)
	targetSig := ui.NewSignal(initialTarget)
	topSig := ui.NewSignal(false)

	offset := ((idx - 2) % 6) * 34
	pos := mygo.Point{X: 120 + offset, Y: 72 + offset}

	var wRef *mygo.Window
	opts := mygo.WindowOptions{
		Title:           title,
		Width:           560,
		Height:          370,
		Position:        &pos,
		MinWidth:        320,
		MinHeight:       220,
		BackgroundColor: "#141416",
		Hidden:          false,
		TitleBarStyle:   mygo.TitleBarHidden,
		TitleBarHeight:  int(theme.HeaderHeight),
		Vibrancy:        mygo.VibrancyNone,
		Content: ui.View(func() {
			bindAdaptiveTheme(wm.state)
			renderDynamicPreviewWindow(wm.state, label, targetSig, topSig, func() *mygo.Window { return wRef }, func() {
				if wRef != nil && !wRef.IsDestroyed() {
					wRef.Close()
				}
			})
		}),
	}

	w := mygo.NewWindow(opts)
	wRef = w
	_ = w.SetIcon(assets.AppIconPNG)
	w.OnFileDrop(func(e *mygo.FileDropEvent) {
		if e != nil && len(e.Paths) > 0 {
			wm.state.HandleDroppedFiles(e.Paths, true)
		}
	})
	w.OnClose(func(e *mygo.CloseEvent) {
		wm.mu.Lock()
		delete(wm.extraPreviews, id)
		wm.mu.Unlock()
	})

	wm.mu.Lock()
	wm.extraPreviews[id] = w
	wm.mu.Unlock()

	wm.state.StatusSig.Set("Opened " + label)
	return id
}

// ExtraPreviewCount reports how many dynamic secondary Preview windows are currently open.
func (wm *WindowManager) ExtraPreviewCount() int {
	wm.mu.RLock()
	defer wm.mu.RUnlock()
	return len(wm.extraPreviews)
}

// OpenNewNotesWindow spawns an unlimited independent multi-line Notes window persisted in the project!
func (wm *WindowManager) OpenNewNotesWindow(noteID string) WindowID {
	wm.mu.Lock()
	idx := wm.nextNotesIdx
	wm.nextNotesIdx++
	id := WindowID(fmt.Sprintf("notes-%d", idx))
	wm.mu.Unlock()

	if noteID == "" {
		noteID = fmt.Sprintf("note-%d", idx)
	}
	title := fmt.Sprintf("PVVVIUTLS — Notes %d", idx)
	label := fmt.Sprintf("Notes %d", idx)
	topSig := ui.NewSignal(false)

	offset := ((idx - 1) % 6) * 32
	pos := mygo.Point{X: 180 + offset, Y: 110 + offset}

	var wRef *mygo.Window
	opts := mygo.WindowOptions{
		Title:           title,
		Width:           340,
		Height:          380,
		Position:        &pos,
		MinWidth:        240,
		MinHeight:       200,
		BackgroundColor: "#202020",
		Hidden:          false,
		TitleBarStyle:   mygo.TitleBarHidden,
		TitleBarHeight:  int(theme.HeaderHeight),
		Vibrancy:        wm.state.BackdropSig.Peek(),
		Content: ui.View(func() {
			bindAdaptiveTheme(wm.state)
			renderNotesWindow(wm.state, noteID, label, topSig, func() *mygo.Window { return wRef }, func() {
				if wRef != nil && !wRef.IsDestroyed() {
					wRef.Close()
				}
			})
		}),
	}

	w := mygo.NewWindow(opts)
	wRef = w
	_ = w.SetIcon(assets.AppIconPNG)
	w.OnClose(func(e *mygo.CloseEvent) {
		wm.mu.Lock()
		delete(wm.extraNotes, id)
		wm.mu.Unlock()
	})

	wm.mu.Lock()
	wm.extraNotes[id] = w
	wm.mu.Unlock()

	wm.state.StatusSig.Set("Opened " + label)
	return id
}

// HitTestFXDropTarget finds the front-most visible studio window & exact Timeline layer clip
// directly beneath the OS mouse cursor during an effect drag-and-drop operation.
func (wm *WindowManager) HitTestFXDropTarget() (WindowID, string) {
	if wm == nil {
		return "", ""
	}
	wm.mu.RLock()
	candidates := make(map[WindowID]*mygo.Window, 6+len(wm.extraPreviews))
	for _, id := range []WindowID{WinTimeline, WinInspector, WinPreview, WinDocked} {
		if wm.visible[id] {
			if w := wm.wins[id]; w != nil && !w.IsDestroyed() {
				candidates[id] = w
			}
		}
	}
	for id, w := range wm.extraPreviews {
		if w != nil && !w.IsDestroyed() {
			candidates[id] = w
		}
	}
	wm.mu.RUnlock()

	winID, dipX, dipY, dipW, dipH, ok := hitTestWindowUnderCursor(candidates)
	if !ok {
		return "", ""
	}

	resolveTimelineRow := func(relY float32) string {
		if relY < 0 {
			return wm.state.resolveEffectTargetClip("")
		}
		rows := buildAERows(wm.state)
		for _, r := range rows {
			if relY >= r.y && relY < r.y+r.h && r.clip != nil {
				return r.clip.ID
			}
		}
		return wm.state.resolveEffectTargetClip("")
	}

	switch winID {
	case WinTimeline:
		// Header (36) + Transport (34) + FilterBar (30) + Ruler (30) = 130 DIPs
		topOffset := theme.HeaderHeight + 34 + 30 + aeRulerTotalH
		relY := dipY - topOffset + wm.state.TimelineScrollYSig.Peek()
		return WinTimeline, resolveTimelineRow(relY)
	case WinInspector:
		return WinInspector, wm.state.resolveEffectTargetClip("")
	case WinDocked:
		lay := wm.state.ActiveLayoutSig.Peek()
		timelineTop := dipH - lay.BottomH - 24
		if dipY >= timelineTop {
			relY := (dipY - timelineTop) - (34 + 30 + aeRulerTotalH) + wm.state.TimelineScrollYSig.Peek()
			return WinTimeline, resolveTimelineRow(relY)
		}
		if dipX >= dipW-lay.RightWidth {
			return WinInspector, wm.state.resolveEffectTargetClip("")
		}
		if dipX >= lay.LeftWidth {
			return WinPreview, wm.state.resolveEffectTargetClip("")
		}
		return "", ""
	default:
		// Primary Preview or any dynamic Preview window
		return winID, wm.state.resolveEffectTargetClip("")
	}
}

// SetWorkspaceMode switches live between "multi" (default independent windows)
// and "docked" (unified single-window workspace) without losing state.
func (wm *WindowManager) SetWorkspaceMode(mode string) {
	if mode != "docked" {
		mode = "multi"
	}
	wm.state.WorkspaceModeSig.Set(mode)
	if !wm.editorEntered {
		return
	}
	if mode == "docked" {
		wm.SetVisible(WinPreview, false)
		wm.SetVisible(WinPatch, false)
		wm.SetVisible(WinInspector, false)
		wm.SetVisible(WinMediaBin, false)
		wm.SetVisible(WinEffects, false)
		wm.SetVisible(WinFlux, false)
		wm.SetVisible(WinCharacter, false)
		wm.SetVisible(WinPreviewCtrl, false)
		wm.SetVisible(WinTimeline, false)
		wm.SetVisible(WinDocked, true)
		wm.state.StatusSig.Set("Switched to Single Window workspace")
	} else {
		wm.SetVisible(WinDocked, false)
		wm.SetVisible(WinPreview, true)
		wm.SetVisible(WinPatch, true)
		wm.SetVisible(WinInspector, true)
		wm.SetVisible(WinMediaBin, true)
		wm.SetVisible(WinEffects, true)
		wm.SetVisible(WinTimeline, true)
		wm.state.StatusSig.Set("Switched to Multi-Window workspace")
	}
}

func (wm *WindowManager) createWindow(id WindowID, title string, minW, minH int, hidden bool, view func()) {
	rec, hasRec := wm.saved.Windows[id]
	if !hasRec {
		rec = defaultLayout().Windows[id]
	}
	if rec.Width < minW {
		rec.Width = minW
	}
	if rec.Height < minH {
		rec.Height = minH
	}
	pos := mygo.Point{X: rec.X, Y: rec.Y}

	opts := mygo.WindowOptions{
		Title:           title,
		Width:           rec.Width,
		Height:          rec.Height,
		Position:        &pos,
		MinWidth:        minW,
		MinHeight:       minH,
		AlwaysOnTop:     rec.AlwaysOnTop,
		BackgroundColor: "#202020",
		StateKey:        "avvvi-v4-" + string(id),
		Hidden:          hidden,
		Content:         ui.View(view),
		TitleBarStyle:   mygo.TitleBarHidden,
		TitleBarHeight:  int(theme.HeaderHeight),
		Vibrancy:        wm.state.BackdropSig.Peek(),
	}

	w := mygo.NewWindow(opts)
	_ = w.SetIcon(assets.AppIconPNG)
	wm.mu.Lock()
	wm.wins[id] = w
	wm.visible[id] = !hidden
	wm.mu.Unlock()

	// Wire native Windows Explorer drag-and-drop onto EVERY studio window!
	addToTimeline := id != WinMediaBin
	w.OnFileDrop(func(e *mygo.FileDropEvent) {
		if e != nil && len(e.Paths) > 0 {
			wm.state.HandleDroppedFiles(e.Paths, addToTimeline)
		}
	})

	w.OnClose(func(e *mygo.CloseEvent) {
		wm.SaveLayout()
		if id == WinWelcome && !wm.editorEntered {
			wm.Shutdown()
			return
		}
		if id == WinTimeline || id == WinDocked {
			wm.Shutdown()
			return
		}
		if !wm.isQuitting() {
			e.PreventDefault()
			wm.SetVisible(id, false)
		}
	})
}

func (wm *WindowManager) isQuitting() bool {
	wm.mu.RLock()
	defer wm.mu.RUnlock()
	return wm.quitting
}

// Window returns the *mygo.Window for id.
func (wm *WindowManager) Window(id WindowID) *mygo.Window {
	wm.mu.RLock()
	defer wm.mu.RUnlock()
	if w, ok := wm.wins[id]; ok {
		return w
	}
	return wm.extraPreviews[id]
}

// IsVisible returns whether the specified independent window is currently shown.
func (wm *WindowManager) IsVisible(id WindowID) bool {
	wm.mu.RLock()
	defer wm.mu.RUnlock()
	return wm.visible[id]
}

// SetVisible shows or hides an independent window and updates its reactive visibility Signal.
func (wm *WindowManager) SetVisible(id WindowID, show bool) {
	wm.mu.Lock()
	wm.visible[id] = show
	w := wm.wins[id]
	wm.mu.Unlock()

	switch id {
	case WinPreview:
		wm.state.PreviewVisSig.Set(show)
	case WinPatch:
		wm.state.PatchVisSig.Set(show)
	case WinInspector:
		wm.state.InspectorVisSig.Set(show)
	case WinMediaBin:
		wm.state.MediaVisSig.Set(show)
	case WinEffects:
		wm.state.EffectsVisSig.Set(show)
	case WinFlux:
		wm.state.FluxVisSig.Set(show)
	case WinCharacter:
		wm.state.CharacterVisSig.Set(show)
	case WinPreviewCtrl:
		wm.state.PreviewCtrlVisSig.Set(show)
	case WinExport:
		wm.state.ExportVisSig.Set(show)
	case WinWelcome:
		wm.state.WelcomeVisSig.Set(show)
	case WinCompSettings:
		wm.state.CompSettingsVisSig.Set(show)
	case WinSettings:
		wm.state.SettingsVisSig.Set(show)
	case WinProjectionMap:
		if wm.state.ProjMapVisSig != nil {
			wm.state.ProjMapVisSig.Set(show)
		}
		if show {
			wm.state.ForceRefreshProjectionOutput()
		}
	}

	if w != nil && !w.IsDestroyed() {
		if show {
			w.Show()
			w.Focus()
		} else {
			w.Hide()
		}
	}
}

// ToggleWindow toggles visibility of a secondary independent window.
func (wm *WindowManager) ToggleWindow(id WindowID) {
	wm.SetVisible(id, !wm.IsVisible(id))
}

// ApplyBackdrop updates Windows 11 DWM vibrancy material on all Mica-enabled studio windows.
func (wm *WindowManager) ApplyBackdrop(v mygo.Vibrancy) {
	wm.mu.RLock()
	targets := []*mygo.Window{
		wm.wins[WinTimeline], wm.wins[WinPatch], wm.wins[WinInspector],
		wm.wins[WinMediaBin], wm.wins[WinEffects], wm.wins[WinFlux],
		wm.wins[WinCharacter], wm.wins[WinPreviewCtrl], wm.wins[WinWelcome],
		wm.wins[WinCompSettings], wm.wins[WinExport], wm.wins[WinSettings], wm.wins[WinDocked],
		wm.wins[WinModeBar], wm.wins[WinProjectionMap],
	}
	wm.mu.RUnlock()
	for _, w := range targets {
		if w != nil && !w.IsDestroyed() {
			w.SetVibrancy(v)
		}
	}
}

func (wm *WindowManager) primaryWindow() *mygo.Window {
	if !wm.editorEntered {
		if w := wm.Window(WinWelcome); w != nil && !w.IsDestroyed() {
			return w
		}
	}
	if wm.state.WorkspaceModeSig.Peek() == "docked" {
		if w := wm.Window(WinDocked); w != nil && !w.IsDestroyed() {
			return w
		}
	}
	if w := wm.Window(WinTimeline); w != nil && !w.IsDestroyed() {
		return w
	}
	return wm.Window(WinDocked)
}

// RunOnMain safely executes fn synchronously on MyGo's main UI thread.
func (wm *WindowManager) RunOnMain(fn func()) {
	primary := wm.primaryWindow()
	if primary != nil && !primary.IsDestroyed() {
		done := make(chan struct{})
		primary.Update(func() {
			fn()
			close(done)
		})
		<-done
		return
	}
	fn()
}

// RunOnMainAsync schedules fn on the UI thread without blocking the calling background worker.
func (wm *WindowManager) RunOnMainAsync(fn func()) {
	primary := wm.primaryWindow()
	if primary != nil && !primary.IsDestroyed() {
		primary.Update(fn)
	}
}

func (wm *WindowManager) runClockLoop() {
	ticker := time.NewTicker(16 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-wm.stopCh:
			return
		case now := <-ticker.C:
			primary := wm.primaryWindow()
			if primary == nil || primary.IsDestroyed() {
				continue
			}
			if !wm.tickBusy.CompareAndSwap(false, true) {
				continue
			}
			primary.Update(func() {
				defer wm.tickBusy.Store(false)
				wm.state.AdvancePlayback(now)
			})
		}
	}
}

// IsProjectionOpen reports whether the borderless fullscreen projection output window is active.
func (wm *WindowManager) IsProjectionOpen() bool {
	wm.mu.RLock()
	pw := wm.projectionWin
	wm.mu.RUnlock()
	return pw != nil && !pw.IsDestroyed()
}

// CloseProjectionWindow closes any active fullscreen projection output window.
func (wm *WindowManager) CloseProjectionWindow() {
	wm.mu.Lock()
	pw := wm.projectionWin
	wm.projectionWin = nil
	wm.mu.Unlock()
	if pw != nil && !pw.IsDestroyed() {
		pw.Close()
	}
}

// OpenProjectionWindow opens a borderless fullscreen projection output window locked to the
// chosen physical display monitor (Phase 5.5, Per-Monitor DPI Aware, with live mapped slices & direct corner-pin!).
func (wm *WindowManager) OpenProjectionWindow(monitorIdx int) error {
	monitors := live.EnumDisplayMonitors()
	var mon live.DisplayMonitor
	if len(monitors) == 0 {
		mon = live.DisplayMonitor{Index: 0, X: 0, Y: 0, Width: 1920, Height: 1080, Primary: true}
	} else {
		if monitorIdx < 0 || monitorIdx >= len(monitors) {
			monitorIdx = 0
		}
		mon = monitors[monitorIdx]
	}

	wm.CloseProjectionWindow()

	st := wm.state
	var projWin *mygo.Window
	view := func() {
		renderFullscreenProjectionView(st, func() {
			wm.CloseProjectionWindow()
		})
	}

	projWin = mygo.NewWindow(mygo.WindowOptions{
		Title:           fmt.Sprintf("PVVVIUTLS Projection — Display %d", mon.Index+1),
		X:               mon.X,
		Y:               mon.Y,
		Width:           mon.Width,
		Height:          mon.Height,
		AlwaysOnTop:     true,
		BackgroundColor: "#000000",
		TitleBarStyle:   mygo.TitleBarHidden,
		TitleBarHeight:  0,
		Content:         ui.View(view),
	})
	_ = projWin.SetIcon(assets.AppIconPNG)
	projWin.OnClose(func(*mygo.CloseEvent) {
		wm.mu.Lock()
		if wm.projectionWin == projWin {
			wm.projectionWin = nil
		}
		wm.mu.Unlock()
	})
	projWin.Show()
	projWin.Focus()

	wm.mu.Lock()
	wm.projectionWin = projWin
	wm.mu.Unlock()
	st.ForceRefreshProjectionOutput()
	st.StatusSig.Set(fmt.Sprintf("Projection Output → Display %d (%dx%d · G=Grid · E=Handles · Esc=Close)", mon.Index+1, mon.Width, mon.Height))
	return nil
}

// Shutdown persists layout, stops background caching & playback, closes workers, and quits the app.
func (wm *WindowManager) Shutdown() {
	wm.mu.Lock()
	if wm.quitting {
		wm.mu.Unlock()
		return
	}
	wm.quitting = true
	close(wm.stopCh)
	extras := make([]*mygo.Window, 0, len(wm.extraPreviews)+len(wm.extraNotes)+1)
	for _, w := range wm.extraPreviews {
		extras = append(extras, w)
	}
	for _, w := range wm.extraNotes {
		extras = append(extras, w)
	}
	if wm.projectionWin != nil {
		extras = append(extras, wm.projectionWin)
		wm.projectionWin = nil
	}
	wm.mu.Unlock()

	for _, w := range extras {
		if w != nil && !w.IsDestroyed() {
			w.Close()
		}
	}

	if wm.state.LiveTicker != nil {
		wm.state.LiveTicker.Stop()
	}
	if wm.state.LiveRuntime != nil {
		wm.state.LiveRuntime.Close()
	}
	if wm.state.LiveBus != nil {
		wm.state.LiveBus.Close()
	}
	if wm.state.OBSClient != nil {
		wm.state.OBSClient.Close()
	}
	if wm.state.psdWatcher != nil {
		wm.state.psdWatcher.Stop()
	}
	wm.state.ShutdownWebWorkers()
	wm.state.FlushAutoSave()
	if wm.state.Audio != nil {
		wm.state.Audio.Close()
	}
	wm.state.StopBackgroundCacher()
	wm.SaveLayout()
	wm.state.Exporter.Cancel()
	wm.state.Supervisor.ShutdownAll()
	mygo.App.Quit()
}
