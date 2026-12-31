package windows

import (
	"context"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"avvvi/internal/audio"
	"avvvi/internal/engine"
	"avvvi/internal/export"
	"avvvi/internal/graph"
	"avvvi/internal/i18n"
	"avvvi/internal/importer"
	"avvvi/internal/ipc"
	"avvvi/internal/live"
	"avvvi/internal/param"
	"avvvi/internal/plugins"
	"avvvi/internal/script"
	"avvvi/internal/ui/components"
	"avvvi/internal/websource"
)

// KeyframeRef uniquely identifies a keyframe in a clip or patch node parameter for selection/dragging.
type KeyframeRef struct {
	ClipID   string
	NodeID   string
	ParamKey string
	Index    int
}

// StudioState holds all shared reactive Signals synchronized across all independent
// windows (Preview, Timeline, Patch, Inspector, Settings) and the local CLI/MCP server.
type StudioState struct {
	Project    *engine.Project
	Evaluator  *engine.Evaluator
	Cache      *engine.FrameCache
	Audio      *audio.Player
	Supervisor *ipc.Supervisor
	Exporter   *export.Pipeline
	Plugins    *plugins.Registry
	Manager    *WindowManager

	// Audio Controls
	AudioMutedSig   *ui.Signal[bool]
	AudioVolumeSig  *ui.Signal[float64]
	audioWasPlaying bool

	// Workspace & Performance Signals
	WorkspaceModeSig  *ui.Signal[string]            // "multi" (default) | "docked" (single-window)
	DockedStageTabSig *ui.Signal[string]            // "split" | "preview" | "patch"
	ActiveLayoutSig   *ui.Signal[WorkspaceLayoutPreset]
	LayoutPresets     []WorkspaceLayoutPreset
	LayoutRevSig      *ui.Signal[int]
	ActiveCompSig     *ui.Signal[string]            // Active Composition ID
	StackTopFirstSig  *ui.Signal[bool]              // false=Bottom-on-top, true=Top-on-top
	MotionBlurSig     *ui.Signal[bool]              // Master comp motion blur switch
	FluxBezierSig     *ui.Signal[engine.CubicBezier]
	FluxCopiedBezier  engine.CubicBezier
	PreviewRangeSig   *ui.Signal[string]            // "work_area" | "entire_comp"
	PreviewSkipSig    *ui.Signal[int]               // 0, 1, 2, 4 frame skip
	PreviewCacheFirst *ui.Signal[bool]              // Cache Before Playback
	Preview2TargetSig *ui.Signal[string]            // Target CompID or AssetID for secondary Preview window
	Preview1TargetSig *ui.Signal[string]            // "" = active comp, or comp:<id> / media:<id>
	ShowWelcomeSig    *ui.Signal[bool]
	ProxyScaleSig     *ui.Signal[engine.ProxyScale] // Full (1), Half (2), Quarter (4)
	RAMCacheMB        int
	CacheRevSig       *ui.Signal[int]
	PluginRevSig      *ui.Signal[int]
	MediaRevSig       *ui.Signal[int]
	bgStopCh              chan struct{}
	bgStarted             atomic.Bool
	renderReqFrame        atomic.Int64 // coalesced latest-frame async request (-1 = none)
	renderPending         atomic.Bool
	interactiveDragging   atomic.Bool
	lastInteractiveRender time.Time
	PreviewRevSig         *ui.Signal[int] // Fast preview-only repaint signal during 60Hz interactive drag!

	// Project persistence, Continuous Auto-Save, Clipboard & Undo/Redo
	ProjectPathSig  *ui.Signal[string]
	UnsavedSig      *ui.Signal[bool]
	autoSaveMu      sync.Mutex
	autoSaveTimer   *time.Timer
	autoSavePending bool
	undoStack       [][]byte
	redoStack       [][]byte
	copiedClips     []*engine.Clip
	copiedKFs       []copiedKeyframeItem

	// Fine-grained Reactive Signals
	PlayingSig      *ui.Signal[bool]
	PlaybackRateSig *ui.Signal[float64] // 1.0 normal, -1/-2 reverse (J), +2 forward (L)
	FrameSig        *ui.Signal[int]
	FPSSig          *ui.Signal[float64]
	SelectedClipSig     *ui.Signal[string]
	SelectedMaskID      *ui.Signal[string]
	SelectedLayerSig    *ui.Signal[int]
	SelectedNodeSig     *ui.Signal[string]
	InspectNodeOnlySig  *ui.Signal[string] // When non-empty, Inspector inspects this pure Patch Operator Node!
	SelectedClips       map[string]bool
	SelectedKFs     map[KeyframeRef]bool
	SelectionRevSig *ui.Signal[int]
	ToolModeSig     *ui.Signal[string] // "select" (V) | "razor" (C)
	PinnedRevSig    *ui.Signal[int]
	GraphRevSig     *ui.Signal[int]
	EffectsRevSig   *ui.Signal[int]
	ParamRevSig     *ui.Signal[int]
	ExportRevSig    *ui.Signal[int]
	StatusSig       *ui.Signal[string]

	// Multi-language & Appearance Settings Signals
	LangSig      *ui.Signal[i18n.Lang]
	DarkThemeSig *ui.Signal[bool]
	BackdropSig  *ui.Signal[mygo.Vibrancy]

	// Per-window Command Palette & Quick-Add Layer Palette (Ctrl+K / Ctrl+A)
	PaletteWinSig    *ui.Signal[WindowID]
	PaletteQuerySig  *ui.Signal[string]
	QuickAddWinSig   *ui.Signal[WindowID]
	QuickAddQuerySig *ui.Signal[string]

	// Dual-Mode Workspace (Studio Pull vs Live 60Hz Push) & Master Clock + Unified Live Graph
	WorkspaceProfileSig *ui.Signal[string] // "studio" | "live"
	MasterClock         *engine.MasterClock
	LiveTicker          *engine.LiveTicker
	LiveBuffer          *engine.DoubleBufferFrame
	LiveClockSnapSig    *ui.Signal[engine.ClockSnapshot]
	LiveGraph           *graph.DAG
	LiveRuntime         *graph.Runtime
	LiveBus             *graph.LiveChannelBus
	SelectedLiveNodeSig *ui.Signal[string]
	LivePatchTabSig     *ui.Signal[string] // "live" | "legacy"
	RAMUsageMBSig       *ui.Signal[int]
	CueMachine           *live.CueMachine
	OBSClient            *live.OBSClient
	WarpSlices           []live.WarpSlice
	WarpSelectedSliceSig *ui.Signal[string]
	WarpRevSig           *ui.Signal[int]
	WarpGridSig          *ui.Signal[bool]
	WarpTestPatternSig   *ui.Signal[bool]
	WarpBypassSig        *ui.Signal[bool]
	WarpBlackoutSig      *ui.Signal[bool]
	WarpEditOnOutSig     *ui.Signal[bool]
	ProjMapVisSig        *ui.Signal[bool]
	ProjMapTopSig        *ui.Signal[bool]
	ProjOutputRevSig     *ui.Signal[int]
	projectionRGBA       *image.RGBA
	projectionBitmap     *ui.Bitmap
	projWarpSrc          engine.FrameBuffer
	projWarpDst          engine.FrameBuffer
	psdWatcher           *importer.PSDWatcher
	webMu               sync.Mutex
	webWorkers          map[string]*websource.WebWorker
	ecEffects           []plugins.Extension
	ofxEffects          []plugins.Extension

	// Window visibility & Always-on-Top Signals
	PreviewZoomSig  *ui.Signal[float64]
	PreviewPanXSig  *ui.Signal[float32]
	PreviewPanYSig  *ui.Signal[float32]
	PreviewTopSig   *ui.Signal[bool]
	TimelineTopSig  *ui.Signal[bool]
	PatchTopSig     *ui.Signal[bool]
	InspectorTopSig *ui.Signal[bool]
	MediaTopSig     *ui.Signal[bool]
	SettingsTopSig  *ui.Signal[bool]
	PreviewVisSig   *ui.Signal[bool]
	PatchVisSig     *ui.Signal[bool]
	InspectorVisSig *ui.Signal[bool]
	MediaVisSig       *ui.Signal[bool]
	SettingsVisSig    *ui.Signal[bool]
	EffectsVisSig     *ui.Signal[bool]
	FluxVisSig        *ui.Signal[bool]
	CharacterVisSig   *ui.Signal[bool]
	PreviewCtrlVisSig *ui.Signal[bool]
	Preview2VisSig    *ui.Signal[bool]
	ExportVisSig      *ui.Signal[bool]
	WelcomeVisSig     *ui.Signal[bool]
	CompSettingsVisSig *ui.Signal[bool]
	CompDialogCreateSig *ui.Signal[bool]
	CompDialogTargetSig *ui.Signal[string]
	CompDialogRevSig    *ui.Signal[int]
	RecentProjects      []RecentProjectEntry
	RecentRevSig        *ui.Signal[int]
	FXDragSig           *ui.Signal[FXDragPayload]
	FXDragHoverClipID   *ui.Signal[string]
	FXDragHoverWin      *ui.Signal[WindowID]
	ofxManifestCache    map[string]ipc.EffectManifest
	EffectsTopSig       *ui.Signal[bool]
	FluxTopSig        *ui.Signal[bool]
	CharacterTopSig   *ui.Signal[bool]
	PreviewCtrlTopSig *ui.Signal[bool]
	Preview2TopSig    *ui.Signal[bool]
	ExportTopSig      *ui.Signal[bool]

	// After Effects Timeline Signals (Zoom, Pan, Work Area, Twirled Layers, Filter, Curve Editor)
	TimelineZoomSig       *ui.Signal[float32]
	TimelinePanSig        *ui.Signal[float32]
	TimelineScrollYSig    *ui.Signal[float32]
	TimelineViewWSig      *ui.Signal[float32]
	TimelineFilterSig     *ui.Signal[string] // Live search query filtering layers
	TimelineFilterModeSig *ui.Signal[string] // "all", "animated", "fx"
	TimelineSnapSig       *ui.Signal[bool]   // Magnetic Snap (auto-align to playhead & clip edges)
	TimelineRippleSig     *ui.Signal[bool]   // Ripple Edit mode (trimming shifts downstream clips)
	TimelineSnapGuideSig  *ui.Signal[int]    // Active snapped frame (-1 = none) for vertical magnet guide line
	CurveModeSig          *ui.Signal[bool]   // Toggle AE Graph/Curve Editor directly in Timeline!
	CurveParamKeySig      *ui.Signal[string] // Active property key plotted in Curve Editor (e.g. "scale", "pos_x")
	WorkStartSig          *ui.Signal[int]
	WorkEndSig            *ui.Signal[int]
	ExpandedLayers        map[int]bool
	ExpandedRevSig        *ui.Signal[int]

	// Inspector foldouts
	SecParamsOpenSig *ui.Signal[bool]
	SecWorkerOpenSig *ui.Signal[bool]

	// Multi-object Pinned Clip IDs for Inspector side-by-side comparison
	PinnedClipIDs []string

	// Local CLI / MCP Control Server address
	ControlAddr string

	// Playback pacing state (main thread)
	lastTick    time.Time
	frameAccum  float64
	fpsSamples  int
	fpsWindowAt time.Time

	// Shared Preview RGBA backing buffer (reused every frame: zero per-frame alloc)
	previewRGBA   *image.RGBA
	previewBitmap *ui.Bitmap
	evalState     engine.SceneState

	nextID int
}

// NewStudioState creates the initialized studio state with the demo project (used by tests & tools).
func NewStudioState() *StudioState {
	return newStudioStateFromProject(engine.NewDemoProject(), true)
}

// NewStudioStateEmpty creates a clean studio state with an empty project (used on desktop app launch
// so the user starts cleanly at the Opening Panel with zero pre-populated demo clips!).
func NewStudioStateEmpty() *StudioState {
	return newStudioStateFromProject(engine.NewEmptyProject("Untitled Project", "Main Comp", 1920, 1080, 60, 300, true), false)
}

func newStudioStateFromProject(proj *engine.Project, autoPlay bool) *StudioState {
	eval := engine.NewEvaluator()
	cache := engine.NewFrameCache(512) // Bounded 512 MB sliding-window RAM Preview Cache (prevents runaway RAM)
	sup := ipc.NewSupervisor()
	reg := plugins.NewRegistry()

	if autoPlay {
		sup.Register(context.Background(), "node-aexlo", ipc.HelperAEX)
	}

	selClip := ""
	selNode := ""
	selClips := map[string]bool{}
	expLayers := map[int]bool{}
	if proj.Scene != nil && len(proj.Scene.Clips) > 1 {
		selClip = proj.Scene.Clips[1].ID
		selNode = proj.Scene.Clips[1].NodeID
		selClips[selClip] = true
		expLayers[1] = true
	}

	rgba := image.NewRGBA(image.Rect(0, 0, proj.Width, proj.Height))
	s := &StudioState{
		Project:               proj,
		Evaluator:             eval,
		Cache:                 cache,
		Supervisor:            sup,
		Exporter:              export.NewPipeline(),
		Plugins:               reg,
		AudioMutedSig:         ui.NewSignal(false),
		AudioVolumeSig:        ui.NewSignal(1.0),
		WorkspaceModeSig:      ui.NewSignal("multi"),
		DockedStageTabSig:     ui.NewSignal("split"),
		ActiveLayoutSig:       ui.NewSignal(DefaultWorkspacePresets()[0]),
		LayoutRevSig:          ui.NewSignal(0),
		ActiveCompSig:         ui.NewSignal("comp-main"),
		StackTopFirstSig:      ui.NewSignal(proj.StackTopFirst),
		MotionBlurSig:         ui.NewSignal(proj.MotionBlurEnabled),
		FluxBezierSig:         ui.NewSignal(engine.CubicBezier{X1: 0.42, Y1: 0.0, X2: 0.58, Y2: 1.0}),
		FluxCopiedBezier:      engine.CubicBezier{X1: 0.42, Y1: 0.0, X2: 0.58, Y2: 1.0},
		PreviewRangeSig:       ui.NewSignal("work_area"),
		PreviewSkipSig:        ui.NewSignal(0),
		PreviewCacheFirst:     ui.NewSignal(false),
		Preview1TargetSig:     ui.NewSignal(""),
		Preview2TargetSig:     ui.NewSignal(""),
		ShowWelcomeSig:        ui.NewSignal(!autoPlay),
		ProxyScaleSig:         ui.NewSignal(engine.ProxyFull),
		RAMCacheMB:            512, // 512 MB bounded sliding cache by default
		RAMUsageMBSig:         ui.NewSignal(0),
		SelectedLiveNodeSig:   ui.NewSignal(""),
		LivePatchTabSig:       ui.NewSignal("live"),
		CacheRevSig:           ui.NewSignal(0),
		PluginRevSig:          ui.NewSignal(0),
		MediaRevSig:           ui.NewSignal(0),
		PreviewRevSig:         ui.NewSignal(0),
		bgStopCh:              make(chan struct{}),
		ProjectPathSig:        ui.NewSignal(""),
		UnsavedSig:            ui.NewSignal(false),
		PlayingSig:            ui.NewSignal(autoPlay),
		PlaybackRateSig:       ui.NewSignal(1.0),
		FrameSig:              ui.NewSignal(0),
		FPSSig:                ui.NewSignal(proj.FPS),
		SelectedClipSig:       ui.NewSignal(selClip),
		SelectedMaskID:        ui.NewSignal(""),
		SelectedLayerSig:      ui.NewSignal(-1),
		SelectedNodeSig:       ui.NewSignal(selNode),
		InspectNodeOnlySig:    ui.NewSignal(""),
		SelectedClips:         selClips,
		SelectedKFs:           map[KeyframeRef]bool{},
		SelectionRevSig:       ui.NewSignal(0),
		ToolModeSig:           ui.NewSignal("select"),
		PinnedRevSig:          ui.NewSignal(0),
		GraphRevSig:           ui.NewSignal(0),
		EffectsRevSig:         ui.NewSignal(0),
		ParamRevSig:           ui.NewSignal(0),
		ExportRevSig:          ui.NewSignal(0),
		StatusSig:             ui.NewSignal("PVVVIUTLS ready · RPC 127.0.0.1:47821"),
		LangSig:               ui.NewSignal(i18n.LangEn),
		DarkThemeSig:          ui.NewSignal(true),
		BackdropSig:           ui.NewSignal(mygo.VibrancyMica),
		PaletteWinSig:         ui.NewSignal(WindowID("")),
		PaletteQuerySig:       ui.NewSignal(""),
		QuickAddWinSig:        ui.NewSignal(WindowID("")),
		QuickAddQuerySig:      ui.NewSignal(""),
		PreviewZoomSig:        ui.NewSignal(0.0),
		PreviewPanXSig:        ui.NewSignal(float32(0)),
		PreviewPanYSig:        ui.NewSignal(float32(0)),
		PreviewTopSig:         ui.NewSignal(false),
		TimelineTopSig:        ui.NewSignal(false),
		PatchTopSig:           ui.NewSignal(false),
		InspectorTopSig:       ui.NewSignal(false),
		MediaTopSig:           ui.NewSignal(false),
		SettingsTopSig:        ui.NewSignal(false),
		PreviewVisSig:         ui.NewSignal(true),
		PatchVisSig:           ui.NewSignal(true),
		InspectorVisSig:       ui.NewSignal(true),
		MediaVisSig:           ui.NewSignal(true),
		SettingsVisSig:        ui.NewSignal(false),
		EffectsVisSig:         ui.NewSignal(true),
		FluxVisSig:            ui.NewSignal(false),
		CharacterVisSig:       ui.NewSignal(false),
		PreviewCtrlVisSig:     ui.NewSignal(false),
		Preview2VisSig:        ui.NewSignal(false),
		ExportVisSig:          ui.NewSignal(false),
		WelcomeVisSig:         ui.NewSignal(!autoPlay),
		CompSettingsVisSig:    ui.NewSignal(false),
		CompDialogCreateSig:   ui.NewSignal(false),
		CompDialogTargetSig:   ui.NewSignal(""),
		CompDialogRevSig:      ui.NewSignal(0),
		RecentProjects:        LoadRecentProjects(),
		RecentRevSig:          ui.NewSignal(0),
		FXDragSig:             ui.NewSignal(FXDragPayload{}),
		FXDragHoverClipID:     ui.NewSignal(""),
		FXDragHoverWin:        ui.NewSignal(WindowID("")),
		ofxManifestCache:      make(map[string]ipc.EffectManifest),
		EffectsTopSig:         ui.NewSignal(false),
		FluxTopSig:            ui.NewSignal(false),
		CharacterTopSig:       ui.NewSignal(false),
		PreviewCtrlTopSig:     ui.NewSignal(false),
		Preview2TopSig:        ui.NewSignal(false),
		ExportTopSig:          ui.NewSignal(false),
		TimelineZoomSig:       ui.NewSignal(float32(2.0)),
		TimelinePanSig:        ui.NewSignal(float32(0)),
		TimelineScrollYSig:    ui.NewSignal(float32(0)),
		TimelineViewWSig:      ui.NewSignal(float32(640)),
		TimelineFilterSig:     ui.NewSignal(""),
		TimelineFilterModeSig: ui.NewSignal("all"),
		TimelineSnapSig:       ui.NewSignal(true),
		TimelineRippleSig:     ui.NewSignal(false),
		TimelineSnapGuideSig:  ui.NewSignal(-1),
		CurveModeSig:          ui.NewSignal(false),
		CurveParamKeySig:      ui.NewSignal("scale"),
		WorkStartSig:          ui.NewSignal(0),
		WorkEndSig:            ui.NewSignal(proj.DurationFrames),
		ExpandedLayers:        expLayers,
		ExpandedRevSig:        ui.NewSignal(0),
		SecParamsOpenSig:      ui.NewSignal(true),
		SecWorkerOpenSig:      ui.NewSignal(true),
		PinnedClipIDs:         []string{},
		ControlAddr:           "127.0.0.1:47821",
		lastTick:              time.Now(),
		fpsWindowAt:           time.Now(),
		previewRGBA:           rgba,
		previewBitmap:         ui.NewBitmap(rgba),
		nextID:                100,
	}
	// Wire real out-of-process fx-helpers (aex-helper / ofx-helper) execution into Evaluator!
	eval.RenderPlugin = func(nodeID, helper, pluginPath, effectID string, width, height int, timeSec, fps float64, params []engine.EvaluatedPluginParam, src, dst []byte) error {
		kind := ipc.DetectHelperKind(helper, pluginPath)
		w := sup.EnsurePluginWorker(context.Background(), nodeID, kind, pluginPath, effectID)
		if w == nil {
			return fmt.Errorf("plugin worker unavailable")
		}
		pset := make([]ipc.ParamSet, 0, len(params))
		for _, ep := range params {
			pset = append(pset, ipc.ParamSet{
				ID:    ep.ID,
				Index: ep.Index,
				Aex:   ep.Aex,
				Value: ep.Value,
			})
		}
		return w.RenderFrame(width, height, timeSec, fps, pset, src, dst)
	}
	eval.RenderWebSource = func(clipID, manifestPath string, width, height, frame int, timeSec float64, params map[string]param.Value, dst []byte) error {
		w, err := s.ensureWebWorker(clipID, manifestPath)
		if err != nil {
			return err
		}
		return w.RenderFrame(width, height, frame, timeSec, params, dst)
	}

	proj.EnsureComps()
	s.Audio = audio.NewPlayer(engine.AudioSampleRate, func(startSample int64, numFrames int, out []int16, masterGain float64) (bool, float32, float32) {
		return engine.MixAudioWindow(s.Project, startSample, numFrames, out, masterGain, false)
	})
	s.LoadWorkspacePresets()
	s.ActiveCompSig.Set(proj.ActiveCompID)
	s.renderReqFrame.Store(-1)
	s.initLiveGraph()
	s.initLiveRuntime()
	s.initProjectionMapping()
	s.RenderPreviewFrame()
	s.ScanGlobalOFXAsync()
	s.ScanEffectCraftAsync()
	return s
}

// StartBackgroundCacher launches the low-priority AE-style RAM Preview pre-renderer
// and coalesced async frame renderer so the UI thread NEVER stalls on pixel synthesis.
func (s *StudioState) StartBackgroundCacher() {
	if !s.bgStarted.CompareAndSwap(false, true) {
		return
	}
	// Dedicated on-demand async frame worker (coalesces rapid scrubbing to latest frame only).
	go func() {
		ticker := time.NewTicker(4 * time.Millisecond)
		defer ticker.Stop()
		var localState engine.SceneState
		for {
			select {
			case <-s.bgStopCh:
				return
			case <-ticker.C:
				req := int(s.renderReqFrame.Swap(-1))
				if req < 0 {
					continue
				}
				proxy := s.ProxyScaleSig.Peek()
				gen := s.Cache.Generation()
				if !s.Cache.Has(req, proxy, gen) {
					pw, ph := s.proxyDims(proxy)
					localState = s.Evaluator.Evaluate(s.Project, req, &localState)
					fb := s.Evaluator.Pool.Acquire(pw, ph)
					s.Evaluator.RenderInto(&localState, fb)
					s.Cache.Put(req, proxy, gen, pw, ph, fb.Pixels)
					s.Evaluator.Pool.Release(fb)
				}
				if s.Manager != nil && s.renderPending.CompareAndSwap(false, true) {
					s.Manager.RunOnMainAsync(func() {
						defer s.renderPending.Store(false)
						s.presentCachedFrame(s.FrameSig.Peek())
						s.CacheRevSig.Update(func(v int) int { return v + 1 })
					})
				}
			}
		}
	}()

	// Background RAM Preview sliding-window pre-cacher:
	// Only caches a compact lookahead window (+48 frames ahead of playhead) and automatically
	// trims distant frames so RAM never balloons across long timelines!
	go func() {
		ticker := time.NewTicker(20 * time.Millisecond)
		ramTicker := time.NewTicker(1 * time.Second)
		defer ticker.Stop()
		defer ramTicker.Stop()
		var bgState engine.SceneState
		cachedSinceNotify := 0
		for {
			select {
			case <-s.bgStopCh:
				return
			case <-ramTicker.C:
				s.refreshRAMUsage()
			case <-ticker.C:
				// Yield while user is actively dragging a gizmo/slider or an on-demand render is waiting.
				if s.interactiveDragging.Load() || s.renderReqFrame.Load() >= 0 {
					continue
				}
				// Only pre-cache actively when playing, or keep a modest ±24 frame local cushion when paused.
				ws := s.WorkStartSig.Peek()
				we := s.WorkEndSig.Peek()
				if we <= ws {
					ws = 0
					we = s.Project.DurationFrames
				}
				if we <= ws {
					continue
				}
				proxy := s.ProxyScaleSig.Peek()
				gen := s.Cache.Generation()
				curPlay := s.FrameSig.Peek()

				// Trim frames farther than 75 frames from playhead automatically to keep RAM lean!
				if evicted := s.Cache.TrimWindow(curPlay, 75, proxy); evicted > 0 {
					cachedSinceNotify += evicted
				}

				lookahead := 24
				if s.PlayingSig.Peek() {
					lookahead = 48
				}
				span := we - ws
				if lookahead > span {
					lookahead = span
				}

				target := -1
				for off := 0; off < lookahead; off++ {
					cand := curPlay + off
					if cand >= we {
						cand = ws + (cand - we)
					}
					if cand < ws || cand >= we {
						continue
					}
					if !s.Cache.Has(cand, proxy, gen) {
						target = cand
						break
					}
				}
				if target < 0 {
					continue
				}

				pw, ph := s.proxyDims(proxy)
				bgState = s.Evaluator.Evaluate(s.Project, target, &bgState)
				fb := s.Evaluator.Pool.Acquire(pw, ph)
				s.Evaluator.RenderInto(&bgState, fb)
				s.Cache.Put(target, proxy, gen, pw, ph, fb.Pixels)
				s.Evaluator.Pool.Release(fb)
				cachedSinceNotify++

				if cachedSinceNotify >= 6 && s.Manager != nil {
					cachedSinceNotify = 0
					s.Manager.RunOnMainAsync(func() {
						s.CacheRevSig.Update(func(v int) int { return v + 1 })
					})
				}
			}
		}
	}()
}

// StopBackgroundCacher stops background RAM caching cleanly on app exit.
func (s *StudioState) StopBackgroundCacher() {
	if s.bgStarted.CompareAndSwap(true, false) {
		close(s.bgStopCh)
	}
}

// proxyDims computes the even-aligned preview buffer dimensions for proxy scale.
func (s *StudioState) proxyDims(proxy engine.ProxyScale) (int, int) {
	div := int(proxy)
	if div < 1 {
		div = 1
	}
	w := s.Project.Width / div
	h := s.Project.Height / div
	if w < 160 {
		w = 160
	}
	if h < 90 {
		h = 90
	}
	w -= w % 2
	h -= h % 2
	return w, h
}

// SetProxyScale switches preview proxy resolution (Full / Half / Quarter) live.
func (s *StudioState) SetProxyScale(p engine.ProxyScale) {
	s.ProxyScaleSig.Set(p)
	s.StatusSig.Set("Proxy: " + p.Label())
	s.RenderPreviewFrame()
	s.CacheRevSig.Update(func(v int) int { return v + 1 })
}

// PurgeRAMCache clears all cached preview frames and triggers fresh caching.
func (s *StudioState) refreshRAMUsage() int {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	mb := int(ms.HeapInuse / (1024 * 1024))
	if s.RAMUsageMBSig != nil && s.RAMUsageMBSig.Peek() != mb {
		if s.Manager != nil {
			s.Manager.RunOnMainAsync(func() {
				s.RAMUsageMBSig.Set(mb)
			})
		} else {
			s.RAMUsageMBSig.Set(mb)
		}
	}
	return mb
}

// PurgeRAMCache releases RAM Preview Cache, decoded Video Frame Cache, and pooled buffers,
// and returns reclaimed memory immediately back to Windows via debug.FreeOSMemory().
func (s *StudioState) PurgeRAMCache() {
	var before runtime.MemStats
	runtime.ReadMemStats(&before)

	s.Cache.Invalidate()
	engine.ClearVideoCache()
	if s.Evaluator != nil && s.Evaluator.Pool != nil {
		s.Evaluator.Pool.Reset()
	}
	runtime.GC()
	debug.FreeOSMemory()

	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	nowMB := int(after.HeapInuse / (1024 * 1024))
	freedMB := 0
	if before.HeapInuse > after.HeapInuse {
		freedMB = int((before.HeapInuse - after.HeapInuse) / (1024 * 1024))
	}
	if s.RAMUsageMBSig != nil {
		s.RAMUsageMBSig.Set(nowMB)
	}
	s.CacheRevSig.Update(func(v int) int { return v + 1 })
	s.StatusSig.Set(fmt.Sprintf("Freed %d MB RAM (current %d MB)", freedMB, nowMB))
	s.RenderPreviewFrame()
}

// RescanPlugins refreshes plugins/ and scripts/ folders live while preserving
// discovered EffectCraft CC effects and system OpenFX plugins.
func (s *StudioState) RescanPlugins() int {
	s.Plugins.Scan()
	s.mergeDiscoveredPluginsLocked()
	s.PluginRevSig.Update(func(v int) int { return v + 1 })
	s.StatusSig.Set(fmt.Sprintf("Scanned extensions: %d found", len(s.Plugins.Items)))
	return len(s.Plugins.Items)
}

func (s *StudioState) mergeDiscoveredPluginsLocked() {
	seen := make(map[string]bool, len(s.Plugins.Items)+len(s.ecEffects)+len(s.ofxEffects))
	for _, it := range s.Plugins.Items {
		seen[it.ID] = true
	}
	for _, it := range s.ofxEffects {
		if !seen[it.ID] {
			s.Plugins.Items = append(s.Plugins.Items, it)
			seen[it.ID] = true
		}
	}
	for _, it := range s.ecEffects {
		if !seen[it.ID] {
			s.Plugins.Items = append(s.Plugins.Items, it)
			seen[it.ID] = true
		}
	}
}

// ApplyExtension stacks a discovered plugin onto the selected layer (or spawns a layer if none selected).
func (s *StudioState) ApplyExtension(ext plugins.Extension) {
	s.ApplyExtensionSmart(ext)
}

// LoadPluginIntoClip loads a real .aex / .ofx plugin through fx-helpers, discovers ALL of its
// parameters, and populates full keyframeable ParamSpecs on the clip so every parameter can be
// edited, animated, and curve-edited in Inspector, Timeline, and Patch!
func (s *StudioState) LoadPluginIntoClip(clipID, pluginPath, effectID string) error {
	if clipID == "" || pluginPath == "" {
		return fmt.Errorf("missing clipID or plugin path")
	}
	kind := ipc.DetectHelperKind("", pluginPath)
	absPath, err := filepath.Abs(pluginPath)
	if err == nil {
		pluginPath = filepath.Clean(absPath)
	} else {
		pluginPath = filepath.Clean(pluginPath)
	}

	s.Project.RLock()
	cl := s.Project.ClipByID(clipID)
	var nodeID string
	if cl != nil {
		nodeID = cl.NodeID
	}
	s.Project.RUnlock()
	if cl == nil {
		return fmt.Errorf("clip not found: %s", clipID)
	}
	if nodeID == "" {
		nodeID = "worker-" + clipID
	}

	w := s.Supervisor.EnsurePluginWorker(context.Background(), nodeID, kind, pluginPath, effectID)
	manifests, err := w.Load(pluginPath)
	if err != nil {
		s.StatusSig.Set("Plugin load failed: " + err.Error())
		s.Project.Lock()
		if n := s.Project.Scene.Graph.NodeByID(nodeID); n != nil {
			n.WorkerStatus = engine.WorkerCrashed
			n.WorkerError = err.Error()
		}
		s.Project.Unlock()
		s.GraphRevSig.Update(func(v int) int { return v + 1 })
		return err
	}
	if len(manifests) == 0 {
		err = fmt.Errorf("no effects found in %s", filepath.Base(pluginPath))
		s.StatusSig.Set(err.Error())
		return err
	}

	chosen := manifests[0]
	if effectID != "" {
		for _, m := range manifests {
			if m.ID == effectID {
				chosen = m
				break
			}
		}
	}

	// Build keyframeable ParamSpecs from EVERY discovered plugin parameter!
	newParams := make([]engine.ParamSpec, 0, len(chosen.Params)+1)
	newParams = append(newParams, engine.ParamSpec{
		Key:     "opacity",
		Label:   "Mix",
		Unit:    "",
		Value:   1.0,
		Default: 1.0,
		Min:     0.0,
		Max:     1.0,
		Step:    0.01,
	})
	for i, d := range chosen.Params {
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
		newParams = append(newParams, engine.ParamSpec{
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

	s.PushUndo()
	s.Project.Lock()
	if cl := s.Project.ClipByID(clipID); cl != nil {
		cl.Name = chosen.Name
		cl.Kind = engine.ClipKindPlugin
		cl.Blend = engine.BlendNormal
		cl.PluginPath = pluginPath
		cl.PluginEffectID = chosen.ID
		cl.PluginHelper = string(kind)
		cl.PluginHasDialog = chosen.HasDialog
		cl.Params = newParams
		if cl.LayerIndex >= 0 && cl.LayerIndex < len(s.Project.Scene.Layers) {
			s.Project.Scene.Layers[cl.LayerIndex].Name = chosen.Name
		}
		if s.Project.Scene.Graph != nil {
			if n := s.Project.Scene.Graph.NodeByID(cl.NodeID); n != nil {
				n.Title = chosen.Name
				n.PluginBinary = string(kind)
				n.WorkerStatus = engine.WorkerHealthy
				n.WorkerError = ""
				n.Params = newParams
			}
		}
		// Automatically expand the plugin layer in Timeline so all keyframeable parameters are immediately accessible!
		s.ExpandedLayers[cl.LayerIndex] = true
	}
	s.Project.Unlock()

	s.StatusSig.Set(fmt.Sprintf("Loaded %s (%d parameters via %s)", chosen.Name, len(chosen.Params), kind))
	s.ExpandedRevSig.Update(func(v int) int { return v + 1 })
	s.GraphRevSig.Update(func(v int) int { return v + 1 })
	s.MarkDirty()
	return nil
}

// BrowsePluginForClip opens a native Windows file picker for .aex / .ofx plugins and loads it into clipID.
func (s *StudioState) BrowsePluginForClip(clipID string) {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Title: "Load Effect Plugin (.aex / .ofx)",
			Filters: []mygo.FileFilter{
				{Name: "Effect Plugins (*.aex, *.ofx)", Extensions: []string{"aex", "ofx", "plugin"}},
			},
		})
		if err == nil && len(paths) > 0 && s.Manager != nil {
			s.Manager.RunOnMain(func() {
				_ = s.LoadPluginIntoClip(clipID, paths[0], "")
			})
		}
	}()
}

// TriggerPluginButton invokes a real .aex button parameter through aex-helper.
func (s *StudioState) TriggerPluginButton(clipID string, paramIndex int) {
	s.Project.RLock()
	cl := s.Project.ClipByID(clipID)
	var nodeID string
	if cl != nil {
		nodeID = cl.NodeID
	}
	s.Project.RUnlock()
	if w := s.Supervisor.Worker(nodeID); w != nil {
		if err := w.Button(paramIndex); err != nil {
			s.StatusSig.Set("Plugin button error: " + err.Error())
		} else {
			s.StatusSig.Set(fmt.Sprintf("Triggered plugin button #%d", paramIndex))
			s.MarkDirty()
		}
	}
}

// OpenPluginDialog opens the native Options/License dialog of an .aex plugin via aex-helper.
func (s *StudioState) OpenPluginDialog(clipID string) {
	s.Project.RLock()
	cl := s.Project.ClipByID(clipID)
	var nodeID string
	if cl != nil {
		nodeID = cl.NodeID
	}
	s.Project.RUnlock()
	if w := s.Supervisor.Worker(nodeID); w != nil {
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

// MoveLayer reorders a Timeline layer from fromIdx to toIdx, remapping all Clip.LayerIndex
// and ExpandedLayers entries atomically so Preview compositing order updates immediately!
func (s *StudioState) MoveLayer(fromIdx, toIdx int) {
	s.Project.RLock()
	n := len(s.Project.Scene.Layers)
	s.Project.RUnlock()
	if fromIdx < 0 || fromIdx >= n || toIdx < 0 || toIdx >= n || fromIdx == toIdx {
		return
	}

	s.PushUndo()
	s.Project.Lock()
	layers := s.Project.Scene.Layers
	moved := layers[fromIdx]
	if fromIdx < toIdx {
		copy(layers[fromIdx:toIdx], layers[fromIdx+1:toIdx+1])
	} else {
		copy(layers[toIdx+1:fromIdx+1], layers[toIdx:fromIdx])
	}
	layers[toIdx] = moved
	for i := range layers {
		layers[i].Index = i
	}

	remap := func(old int) int {
		if old == fromIdx {
			return toIdx
		}
		if fromIdx < toIdx && old > fromIdx && old <= toIdx {
			return old - 1
		}
		if fromIdx > toIdx && old >= toIdx && old < fromIdx {
			return old + 1
		}
		return old
	}

	for _, cl := range s.Project.Scene.Clips {
		cl.LayerIndex = remap(cl.LayerIndex)
	}
	newExp := make(map[int]bool, len(s.ExpandedLayers))
	for k, v := range s.ExpandedLayers {
		if k >= 0 {
			newExp[remap(k)] = v
		} else {
			newExp[k] = v
		}
	}
	s.ExpandedLayers = newExp
	s.Project.Unlock()

	s.StatusSig.Set(fmt.Sprintf("Moved layer '%s' to #%d", moved.Name, toIdx+1))
	s.ExpandedRevSig.Update(func(v int) int { return v + 1 })
	s.GraphRevSig.Update(func(v int) int { return v + 1 })
	s.MarkDirty()
}

// JumpKeyframe jumps the playhead to the previous (next=false) or next (next=true) keyframe of a Clip or Node param.
func (s *StudioState) JumpKeyframe(clipID, nodeID, paramKey string, next bool) {
	cur := s.FrameSig.Peek()
	var target = -1

	s.Project.RLock()
	var prm *engine.ParamSpec
	offset := 0
	if nodeID != "" && s.Project.Scene != nil && s.Project.Scene.Graph != nil {
		if nd := s.Project.Scene.Graph.NodeByID(nodeID); nd != nil {
			prm = nd.Param(paramKey)
		}
	} else if cl := s.Project.ClipByID(clipID); cl != nil {
		prm = cl.Param(paramKey)
		offset = cl.StartFrame
	}
	if prm != nil && len(prm.Keyframes) > 0 {
		if next {
			for _, kf := range prm.Keyframes {
				gf := offset + kf.Frame
				if gf > cur {
					target = gf
					break
				}
			}
		} else {
			for i := len(prm.Keyframes) - 1; i >= 0; i-- {
				gf := offset + prm.Keyframes[i].Frame
				if gf < cur {
					target = gf
					break
				}
			}
		}
	}
	s.Project.RUnlock()

	if target >= 0 {
		s.PlayingSig.Set(false)
		s.SeekFrame(target)
	}
}

// ResetClipTransform resets Position, Scale, Rotation, and Opacity of clipID to clean defaults.
func (s *StudioState) ResetClipTransform(clipID string) {
	s.PushUndo()
	s.Project.Lock()
	if cl := s.Project.ClipByID(clipID); cl != nil {
		lf := max(0, s.FrameSig.Peek()-cl.StartFrame)
		for _, k := range []string{"pos_x", "pos_y", "pos_z", "scale", "rotation", "opacity"} {
			if p := cl.Param(k); p != nil {
				writeClipParamLocked(p, lf, p.Default)
			}
		}
	}
	s.Project.Unlock()
	s.StatusSig.Set("Transform reset to default")
	s.MarkDirty()
}

// T returns the localized string for key using the reactive LangSig.
func (s *StudioState) T(key string) string {
	return i18n.T(s.LangSig.Get(), key)
}

// TPeek returns the localized string without subscribing to LangSig.
func (s *StudioState) TPeek(key string) string {
	return i18n.T(s.LangSig.Peek(), key)
}

// SetLang updates the active UI language across all windows reactively.
func (s *StudioState) SetLang(lang i18n.Lang) {
	s.LangSig.Set(lang)
	s.StatusSig.Set("Language: " + string(lang))
}

// SetDarkTheme switches between Dark and Light mode safely (guarded when running headless/tests).
func (s *StudioState) SetDarkTheme(dark bool) {
	s.DarkThemeSig.Set(dark)
	if mygo.App.IsReady() {
		if dark {
			mygo.Theme.SetSource(mygo.ThemeDark)
		} else {
			mygo.Theme.SetSource(mygo.ThemeLight)
		}
	}
}

// SetBackdrop switches the live Windows 11 DWM backdrop material across studio windows.
func (s *StudioState) SetBackdrop(v mygo.Vibrancy) {
	s.BackdropSig.Set(v)
	if s.Manager != nil {
		s.Manager.ApplyBackdrop(v)
	}
	name := "Mica"
	switch v {
	case mygo.VibrancyTabbed:
		name = "Mica Alt"
	case mygo.VibrancyAcrylic:
		name = "Acrylic"
	case mygo.VibrancyNone:
		name = "Solid"
	}
	s.StatusSig.Set("Backdrop: " + name)
}

// SetComposition updates project resolution, FPS, and duration safely.
func (s *StudioState) SetComposition(w, h int, fps float64, duration int) {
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
	if duration < 30 {
		duration = 30
	}
	s.Project.Lock()
	s.Project.Width = w
	s.Project.Height = h
	s.Project.FPS = fps
	s.Project.DurationFrames = duration
	s.Project.Unlock()

	if s.previewRGBA.Bounds().Dx() != w || s.previewRGBA.Bounds().Dy() != h {
		s.previewRGBA = image.NewRGBA(image.Rect(0, 0, w, h))
		s.previewBitmap = ui.NewBitmap(s.previewRGBA)
	}
	// Auto-select Half proxy for 720p/1080p compositions for silky 60fps preview!
	if w >= 1280 && s.ProxyScaleSig.Peek() == engine.ProxyFull {
		s.ProxyScaleSig.Set(engine.ProxyHalf)
	}
	s.Cache.Invalidate()
	s.WorkEndSig.Set(duration)
	s.MarkDirty()
}

// presentCachedFrame copies a RAM-cached frame into previewBitmap in <0.1ms (UI thread).
func (s *StudioState) presentCachedFrame(frame int) bool {
	proxy := s.ProxyScaleSig.Peek()
	gen := s.Cache.Generation()
	cw, ch, px, ok := s.Cache.Get(frame, proxy, gen)
	if !ok {
		return false
	}
	if s.previewRGBA.Bounds().Dx() != cw || s.previewRGBA.Bounds().Dy() != ch {
		s.previewRGBA = image.NewRGBA(image.Rect(0, 0, cw, ch))
		s.previewBitmap = ui.NewBitmap(s.previewRGBA)
	}
	copy(s.previewRGBA.Pix, px)
	s.previewBitmap.Update(s.previewRGBA)
	s.RefreshProjectionOutput()
	return true
}

// RenderPreviewFrame displays the current frame from RAM Cache if available (0.05ms!),
// otherwise renders at Proxy resolution (off-thread during playback to prevent ANY UI lag!).
func (s *StudioState) RenderPreviewFrame() {
	frame := s.FrameSig.Peek()
	if s.presentCachedFrame(frame) {
		return
	}
	// During active playback with background worker running, never block the main UI thread!
	if s.PlayingSig.Peek() && s.bgStarted.Load() {
		s.renderReqFrame.Store(int64(frame))
		return
	}

	// Interactive scrub / paused / headless: render immediately at Proxy resolution and cache it!
	proxy := s.ProxyScaleSig.Peek()
	gen := s.Cache.Generation()
	pw, ph := s.proxyDims(proxy)
	s.evalState = s.Evaluator.Evaluate(s.Project, frame, &s.evalState)
	if s.previewRGBA.Bounds().Dx() != pw || s.previewRGBA.Bounds().Dy() != ph {
		s.previewRGBA = image.NewRGBA(image.Rect(0, 0, pw, ph))
		s.previewBitmap = ui.NewBitmap(s.previewRGBA)
	}
	fb := &engine.FrameBuffer{
		Width:  pw,
		Height: ph,
		Pixels: s.previewRGBA.Pix,
	}
	s.Evaluator.RenderInto(&s.evalState, fb)
	s.Cache.Put(frame, proxy, gen, pw, ph, fb.Pixels)
	s.previewBitmap.Update(s.previewRGBA)
	s.RefreshProjectionOutput()
}

// RenderFrameToPNG deterministically renders any frame to a PNG file (for File menu, CLI, and MCP!).
func (s *StudioState) RenderFrameToPNG(frame int, outPath string) error {
	fb, _ := s.Evaluator.RenderFrame(s.Project, frame, s.Project.Width, s.Project.Height)
	defer s.Evaluator.Pool.Release(fb)

	img := &image.RGBA{
		Pix:    fb.Pixels,
		Stride: fb.Width * 4,
		Rect:   image.Rect(0, 0, fb.Width, fb.Height),
	}
	f, err := os.Create(outPath)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		return err
	}
	s.StatusSig.Set(fmt.Sprintf("Saved frame %d → %s", frame, outPath))
	return nil
}

// BeginInteractiveDrag enters ultra-fast 60Hz draft preview mode (no RAM cache thrashing,
// no full multi-window layout spam while dragging a gizmo or scrubber!).
func (s *StudioState) BeginInteractiveDrag() {
	if s.interactiveDragging.CompareAndSwap(false, true) {
		s.PushUndo()
		s.PlayingSig.Set(false)
		s.SyncAudioPlayback()
	}
}

// MarkInteractiveDirty coalesces rapid 1000Hz mouse moves to 60Hz (~16ms) and renders
// ONLY the Preview viewport at fast interactive draft resolution (<1.8ms per frame!).
func (s *StudioState) MarkInteractiveDirty() {
	now := time.Now()
	if now.Sub(s.lastInteractiveRender) < 15*time.Millisecond {
		// Still repaint gizmo overlay smoothly without re-rasterizing pixels every 1ms!
		s.PreviewRevSig.Update(func(v int) int { return v + 1 })
		return
	}
	s.lastInteractiveRender = now
	s.RenderInteractiveDraftFrame()
	s.PreviewRevSig.Update(func(v int) int { return v + 1 })
}

// EndInteractiveDrag exits draft mode and performs a single clean full-resolution commit.
func (s *StudioState) EndInteractiveDrag() {
	if s.interactiveDragging.CompareAndSwap(true, false) {
		s.MarkDirty()
		s.PreviewRevSig.Update(func(v int) int { return v + 1 })
	}
}

// RenderInteractiveDraftFrame renders the current frame at fast draft dimensions (<= 320x180)
// directly into previewBitmap without touching or invalidating the RAM Preview Cache.
func (s *StudioState) RenderInteractiveDraftFrame() {
	frame := s.FrameSig.Peek()
	pw, ph := s.Project.Width, s.Project.Height
	for pw > 360 {
		pw /= 2
		ph /= 2
	}
	if pw < 160 {
		pw = 160
	}
	if ph < 90 {
		ph = 90
	}
	pw -= pw % 2
	ph -= ph % 2

	s.evalState = s.Evaluator.Evaluate(s.Project, frame, &s.evalState)
	if s.previewRGBA.Bounds().Dx() != pw || s.previewRGBA.Bounds().Dy() != ph {
		s.previewRGBA = image.NewRGBA(image.Rect(0, 0, pw, ph))
		s.previewBitmap = ui.NewBitmap(s.previewRGBA)
	}
	fb := &engine.FrameBuffer{
		Width:  pw,
		Height: ph,
		Pixels: s.previewRGBA.Pix,
	}
	s.Evaluator.RenderInto(&s.evalState, fb)
	s.previewBitmap.Update(s.previewRGBA)
	s.RefreshProjectionOutput()
}

// ToggleNodeKeyframe adds or removes a keyframe on ANY Patch Operator Node parameter!
func (s *StudioState) ToggleNodeKeyframe(nodeID, paramKey string, globalFrame int) {
	s.PushUndo()
	s.Project.Lock()
	if s.Project.Scene != nil && s.Project.Scene.Graph != nil {
		if nd := s.Project.Scene.Graph.NodeByID(nodeID); nd != nil {
			if p := nd.Param(paramKey); p != nil {
				found := -1
				for i, kf := range p.Keyframes {
					if kf.Frame == globalFrame {
						found = i
						break
					}
				}
				if found >= 0 {
					p.Keyframes = append(p.Keyframes[:found], p.Keyframes[found+1:]...)
				} else {
					val := engine.EvalParam(p, globalFrame)
					p.Keyframes = append(p.Keyframes, engine.Keyframe{
						Frame:  globalFrame,
						Value:  val,
						Easing: engine.EasingEaseInOut,
					})
					sort.Slice(p.Keyframes, func(i, j int) bool { return p.Keyframes[i].Frame < p.Keyframes[j].Frame })
				}
			}
		}
	}
	s.Project.Unlock()
	s.ExpandedRevSig.Update(func(v int) int { return v + 1 })
	s.MarkDirty()
}

// SetNodeParamAtFrame updates a Patch Node parameter (auto-updating/inserting keyframe if animated).
func (s *StudioState) SetNodeParamAtFrame(p *engine.ParamSpec, nextVal float64, interactive bool) {
	if p == nil {
		return
	}
	f := s.FrameSig.Peek()
	s.Project.Lock()
	p.Value = nextVal
	if len(p.Keyframes) > 0 {
		updated := false
		for ki := range p.Keyframes {
			if p.Keyframes[ki].Frame == f {
				p.Keyframes[ki].Value = nextVal
				updated = true
				break
			}
		}
		if !updated {
			p.Keyframes = append(p.Keyframes, engine.Keyframe{
				Frame:  f,
				Value:  nextVal,
				Easing: engine.EasingEaseInOut,
			})
			sort.Slice(p.Keyframes, func(i, j int) bool { return p.Keyframes[i].Frame < p.Keyframes[j].Frame })
		}
	}
	s.Project.Unlock()
	if interactive {
		s.MarkInteractiveDirty()
	} else {
		s.MarkDirty()
	}
}

// ScheduleAutoSave queues a debounced 350ms atomic save once the project has a saved .pvv path.
func (s *StudioState) ScheduleAutoSave() {
	path := s.ProjectPathSig.Peek()
	if path == "" || s.interactiveDragging.Load() {
		return
	}
	s.autoSaveMu.Lock()
	s.autoSavePending = true
	if s.autoSaveTimer != nil {
		s.autoSaveTimer.Reset(350 * time.Millisecond)
	} else {
		s.autoSaveTimer = time.AfterFunc(350*time.Millisecond, func() {
			s.FlushAutoSave()
		})
	}
	s.autoSaveMu.Unlock()
}

// FlushAutoSave executes any pending auto-save atomically right away (also called on app exit).
func (s *StudioState) FlushAutoSave() {
	s.autoSaveMu.Lock()
	pending := s.autoSavePending
	s.autoSavePending = false
	if s.autoSaveTimer != nil {
		s.autoSaveTimer.Stop()
		s.autoSaveTimer = nil
	}
	s.autoSaveMu.Unlock()

	if !pending {
		return
	}
	path := s.ProjectPathSig.Peek()
	if path == "" {
		return
	}
	if err := engine.SaveProjectFile(path, s.Project); err == nil {
		markClean := func() {
			s.UnsavedSig.Set(false)
		}
		if s.Manager != nil {
			s.Manager.RunOnMainAsync(markClean)
		} else {
			markClean()
		}
	}
}

// MarkDirty invalidates the RAM preview cache, updates the active frame, schedules continuous auto-save, and notifies UI.
func (s *StudioState) MarkDirty() {
	s.UnsavedSig.Set(true)
	if s.Cache != nil {
		s.Cache.Invalidate()
	}
	s.RenderPreviewFrame()
	s.PreviewRevSig.Update(func(v int) int { return v + 1 })
	s.ParamRevSig.Update(func(v int) int { return v + 1 })
	s.CacheRevSig.Update(func(v int) int { return v + 1 })
	s.ScheduleAutoSave()
}

// SyncAudioPlayback starts or stops the native Windows audio output stream to match PlayingSig.
func (s *StudioState) SyncAudioPlayback() {
	if s.Audio == nil {
		return
	}
	playing := s.PlayingSig.Peek()
	rate := s.PlaybackRateSig.Peek()
	if playing && rate > 0 {
		s.audioWasPlaying = true
		s.Audio.Start(s.FrameSig.Peek(), s.WorkStartSig.Peek(), s.WorkEndSig.Peek(), s.Project.FPS)
	} else {
		s.audioWasPlaying = false
		s.Audio.Stop()
	}
}

// ToggleAudioMute mutes or unmutes studio master audio output.
func (s *StudioState) ToggleAudioMute() {
	next := !s.AudioMutedSig.Peek()
	s.AudioMutedSig.Set(next)
	if s.Audio != nil {
		s.Audio.SetMuted(next)
	}
	if next {
		s.StatusSig.Set("Audio muted")
	} else {
		s.StatusSig.Set("Audio unmuted")
	}
}

// SetMasterVolume sets studio master audio playback gain (0.0 .. 1.5).
func (s *StudioState) SetMasterVolume(v float64) {
	if v < 0 {
		v = 0
	}
	if v > 1.5 {
		v = 1.5
	}
	s.AudioVolumeSig.Set(v)
	if s.Audio != nil {
		s.Audio.SetMasterVolume(v)
	}
}

// SeekFrame moves the playhead deterministically to frame.
func (s *StudioState) SeekFrame(frame int) {
	if s.Project.DurationFrames > 0 {
		if frame < 0 {
			frame = 0
		}
		if frame >= s.Project.DurationFrames {
			frame = s.Project.DurationFrames - 1
		}
	}
	s.FrameSig.Set(frame)
	if s.Audio != nil && s.PlayingSig.Peek() && s.PlaybackRateSig.Peek() > 0 {
		s.Audio.Seek(frame, s.WorkStartSig.Peek(), s.WorkEndSig.Peek(), s.Project.FPS)
	}
	s.RenderPreviewFrame()
}

// StepFrame advances or rewinds by delta frames and pauses playback.
func (s *StudioState) StepFrame(delta int) {
	s.PlayingSig.Set(false)
	s.SyncAudioPlayback()
	next := s.FrameSig.Peek() + delta
	if s.Project.DurationFrames > 0 {
		next = (next%s.Project.DurationFrames + s.Project.DurationFrames) % s.Project.DurationFrames
	}
	s.SeekFrame(next)
}

// TogglePlay toggles live 60fps playback (with synchronized real-time Windows audio!).
func (s *StudioState) TogglePlay() {
	s.PlaybackRateSig.Set(1.0)
	next := !s.PlayingSig.Peek()
	s.PlayingSig.Set(next)
	s.lastTick = time.Now()
	s.frameAccum = 0
	s.SyncAudioPlayback()
	// Automatic post-playback RAM release: trim stale frames & return unused heap to OS!
	if !next {
		curF := s.FrameSig.Peek()
		proxy := s.ProxyScaleSig.Peek()
		go func() {
			s.Cache.TrimWindow(curF, 16, proxy)
			engine.TrimVideoCache(64)
			runtime.GC()
			debug.FreeOSMemory()
			s.refreshRAMUsage()
			if s.Manager != nil {
				s.Manager.RunOnMainAsync(func() {
					s.CacheRevSig.Update(func(v int) int { return v + 1 })
				})
			}
		}()
	}
}

// SelectClip selects a clip and synchronizes its linked DAG node.
func (s *StudioState) SelectClip(clipID string) {
	prevClip := s.SelectedClipSig.Peek()
	s.InspectNodeOnlySig.Set("")
	if s.SelectedLiveNodeSig != nil {
		s.SelectedLiveNodeSig.Set("")
	}
	s.SelectedClipSig.Set(clipID)
	if clipID != prevClip && s.SelectedMaskID != nil {
		s.SelectedMaskID.Set("")
	}
	s.SelectedClips = map[string]bool{}
	if clipID != "" {
		s.SelectedClips[clipID] = true
	}
	s.SelectionRevSig.Update(func(v int) int { return v + 1 })
	s.Project.RLock()
	c := s.Project.ClipByID(clipID)
	var nid string
	if c != nil {
		nid = c.NodeID
	}
	s.Project.RUnlock()
	if nid != "" {
		s.SelectedNodeSig.Set(nid)
	}
}

// SelectNode selects a DAG node; if it has a linked clip, syncs it, otherwise opens pure Node Inspector!
func (s *StudioState) SelectNode(nodeID string) {
	s.SelectedNodeSig.Set(nodeID)
	s.Project.RLock()
	var cid string
	if s.Project.Scene != nil && s.Project.Scene.Graph != nil {
		if n := s.Project.Scene.Graph.NodeByID(nodeID); n != nil {
			cid = n.ClipID
		}
	}
	s.Project.RUnlock()
	if cid != "" {
		s.InspectNodeOnlySig.Set("")
		s.SelectedClipSig.Set(cid)
	} else {
		s.InspectNodeOnlySig.Set(nodeID)
	}
}

// ToggleLayerExpanded twirls open or collapses a layer's AE parameter sub-rows in Timeline.
func (s *StudioState) ToggleLayerExpanded(layerIdx int) {
	s.ExpandedLayers[layerIdx] = !s.ExpandedLayers[layerIdx]
	s.ExpandedRevSig.Update(func(v int) int { return v + 1 })
}

// ToggleKeyframe adds a keyframe at frame (or removes it if one already exists at frame).
func (s *StudioState) ToggleKeyframe(clipID, paramKey string, globalFrame int) {
	s.Project.Lock()
	defer func() {
		s.Project.Unlock()
		s.MarkDirty()
	}()
	cl := s.Project.ClipByID(clipID)
	if cl == nil {
		return
	}
	p := cl.Param(paramKey)
	if p == nil {
		return
	}
	local := globalFrame - cl.StartFrame
	if local < 0 {
		local = 0
	}
	for i, kf := range p.Keyframes {
		if kf.Frame == local {
			p.Keyframes = append(p.Keyframes[:i], p.Keyframes[i+1:]...)
			return
		}
	}
	val := engine.EvalParam(p, local)
	p.Keyframes = append(p.Keyframes, engine.Keyframe{
		Frame:  local,
		Value:  val,
		Easing: engine.EasingEaseInOut,
	})
	sort.Slice(p.Keyframes, func(i, j int) bool { return p.Keyframes[i].Frame < p.Keyframes[j].Frame })
}

// SetKeyframe inserts or updates a keyframe at localFrame on clipID (or nodeID) / paramKey.
func (s *StudioState) SetKeyframe(clipOrNodeID, paramKey string, localFrame int, value float64, easing engine.EasingType) error {
	s.Project.Lock()
	defer func() {
		s.Project.Unlock()
		s.MarkDirty()
	}()
	var p *engine.ParamSpec
	if cl := s.Project.ClipByID(clipOrNodeID); cl != nil {
		p = cl.Param(paramKey)
	} else if s.Project.Scene != nil && s.Project.Scene.Graph != nil {
		if nd := s.Project.Scene.Graph.NodeByID(clipOrNodeID); nd != nil {
			p = nd.Param(paramKey)
		}
	} else {
		return fmt.Errorf("clip or node not found: %s", clipOrNodeID)
	}
	if p == nil {
		return fmt.Errorf("param not found: %s.%s", clipOrNodeID, paramKey)
	}
	if easing == "" {
		easing = engine.EasingEaseInOut
	}
	for i := range p.Keyframes {
		if p.Keyframes[i].Frame == localFrame {
			p.Keyframes[i].Value = value
			p.Keyframes[i].Easing = easing
			return nil
		}
	}
	p.Keyframes = append(p.Keyframes, engine.Keyframe{
		Frame:  localFrame,
		Value:  value,
		Easing: easing,
	})
	sort.Slice(p.Keyframes, func(i, j int) bool { return p.Keyframes[i].Frame < p.Keyframes[j].Frame })
	return nil
}

// ConnectNodes wires an output socket to an input socket in the Patch DAG with cycle validation.
func (s *StudioState) ConnectNodes(fromNodeID, fromPortID, toNodeID, toPortID string) error {
	s.nextID++
	edge := engine.Edge{
		ID:         fmt.Sprintf("edge-%d", s.nextID),
		FromNodeID: fromNodeID,
		FromPortID: fromPortID,
		ToNodeID:   toNodeID,
		ToPortID:   toPortID,
	}
	s.Project.Lock()
	// Avoid exact duplicate edges.
	for _, e := range s.Project.Scene.Graph.Edges {
		if e.FromNodeID == fromNodeID && e.ToNodeID == toNodeID && e.ToPortID == toPortID {
			s.Project.Unlock()
			return nil
		}
	}
	err := s.Project.Scene.Graph.AddEdge(edge)
	s.Project.Unlock()
	if err != nil {
		s.StatusSig.Set("Link rejected: " + err.Error())
		return err
	}
	s.StatusSig.Set(fmt.Sprintf("Linked %s → %s", fromNodeID, toNodeID))
	s.GraphRevSig.Update(func(v int) int { return v + 1 })
	s.MarkDirty()
	return nil
}

// DisconnectNodeInput removes incoming edges targeting nodeID/portID (or all if portID == "").
func (s *StudioState) DisconnectNodeInput(nodeID, portID string) int {
	removed := 0
	s.Project.Lock()
	g := s.Project.Scene.Graph
	kept := g.Edges[:0]
	for _, e := range g.Edges {
		if e.ToNodeID == nodeID && (portID == "" || e.ToPortID == portID) {
			removed++
			continue
		}
		kept = append(kept, e)
	}
	g.Edges = kept
	s.Project.Unlock()
	if removed > 0 {
		s.StatusSig.Set(fmt.Sprintf("Unlinked %d wire(s) from %s", removed, nodeID))
		s.GraphRevSig.Update(func(v int) int { return v + 1 })
		s.MarkDirty()
	}
	return removed
}

// IsPinned reports whether clipID is pinned in the Inspector.
func (s *StudioState) IsPinned(clipID string) bool {
	for _, id := range s.PinnedClipIDs {
		if id == clipID {
			return true
		}
	}
	return false
}

// TogglePinClip pins or unpins a clip for side-by-side Inspector comparison.
func (s *StudioState) TogglePinClip(clipID string) {
	if clipID == "" {
		return
	}
	for i, id := range s.PinnedClipIDs {
		if id == clipID {
			s.PinnedClipIDs = append(s.PinnedClipIDs[:i], s.PinnedClipIDs[i+1:]...)
			s.PinnedRevSig.Update(func(v int) int { return v + 1 })
			return
		}
	}
	if len(s.PinnedClipIDs) >= 3 {
		s.PinnedClipIDs = s.PinnedClipIDs[1:]
	}
	s.PinnedClipIDs = append(s.PinnedClipIDs, clipID)
	s.PinnedRevSig.Update(func(v int) int { return v + 1 })
}

// TogglePaletteFor toggles the Command Palette ONLY in the specified window.
func (s *StudioState) TogglePaletteFor(winID WindowID) {
	s.CloseQuickAdd()
	if s.PaletteWinSig.Peek() == winID {
		s.PaletteWinSig.Set("")
		s.PaletteQuerySig.Set("")
		return
	}
	s.PaletteQuerySig.Set("")
	s.PaletteWinSig.Set(winID)
}

// ClosePalette closes any open Command Palette.
func (s *StudioState) ClosePalette() {
	s.PaletteWinSig.Set("")
	s.PaletteQuerySig.Set("")
}

// ToggleQuickAddFor toggles the Ctrl+A Quick-Create Layer menu in the active window.
func (s *StudioState) ToggleQuickAddFor(winID WindowID) {
	s.ClosePalette()
	if s.QuickAddWinSig.Peek() == winID {
		s.QuickAddWinSig.Set("")
		s.QuickAddQuerySig.Set("")
		return
	}
	s.QuickAddQuerySig.Set("")
	s.QuickAddWinSig.Set(winID)
}

// CloseQuickAdd closes any open Quick-Create Layer menu.
func (s *StudioState) CloseQuickAdd() {
	s.QuickAddWinSig.Set("")
	s.QuickAddQuerySig.Set("")
}

// SimulatePluginCrash marks a plugin node's out-of-process worker as crashed (zero modal dialog).
func (s *StudioState) SimulatePluginCrash(nodeID string) {
	if w := s.Supervisor.Worker(nodeID); w != nil {
		w.SimulateCrash("ACCESS_VIOLATION in native plugin — worker isolated from host")
	}
	s.Project.Lock()
	if n := s.Project.Scene.Graph.NodeByID(nodeID); n != nil {
		n.WorkerStatus = engine.WorkerCrashed
		n.WorkerError = "Worker exited (0xC0000005) — isolated"
	}
	s.Project.Unlock()
	s.StatusSig.Set(fmt.Sprintf("Isolated fault on %s — click Reload Worker", nodeID))
	s.GraphRevSig.Update(func(v int) int { return v + 1 })
	s.MarkDirty()
}

// ReloadPluginWorker cleanly respawns a crashed fx-helpers worker process.
func (s *StudioState) ReloadPluginWorker(nodeID string) {
	w := s.Supervisor.Worker(nodeID)
	if w == nil {
		w = s.Supervisor.Register(context.Background(), nodeID, ipc.HelperAEX)
	} else {
		_ = w.Reload(context.Background())
	}
	s.Project.Lock()
	if n := s.Project.Scene.Graph.NodeByID(nodeID); n != nil {
		n.WorkerStatus = engine.WorkerHealthy
		n.WorkerError = ""
	}
	s.Project.Unlock()
	st, _, restarts := w.State()
	s.StatusSig.Set(fmt.Sprintf("Worker %s %s (restarts: %d)", nodeID, st, restarts))
	s.GraphRevSig.Update(func(v int) int { return v + 1 })
	s.MarkDirty()
}

// AddQuickNode adds a new node + paired timeline clip (and layer if needed). Returns (clipID, nodeID).
func (s *StudioState) AddQuickNode(title string, nodeKind engine.NodeKind, clipKind engine.ClipKind, helper ipc.HelperKind) (string, string) {
	s.nextID++
	cid := fmt.Sprintf("clip-%d", s.nextID)
	nid := fmt.Sprintf("node-%d", s.nextID)

	s.Project.Lock()
	layerIdx := len(s.Project.Scene.Layers)
	s.Project.Scene.Layers = append(s.Project.Scene.Layers, engine.Layer{
		ID:    fmt.Sprintf("layer-%d", layerIdx),
		Name:  title,
		Index: layerIdx,
	})

	clip := &engine.Clip{
		ID:         cid,
		Name:       title,
		Kind:       clipKind,
		LayerIndex: layerIdx,
		StartFrame: s.FrameSig.Peek(),
		Duration:   120,
		Blend:      engine.BlendAdd,
		ColorR:     0.38, ColorG: 0.80, ColorB: 1.0,
		NodeID:  nid,
		Enabled: true,
		Params: []engine.ParamSpec{
			{Key: "pos_x", Label: "Position X", Unit: "", Value: 0, Default: 0, Min: -1, Max: 1, Step: 0.01},
			{Key: "pos_y", Label: "Position Y", Unit: "", Value: 0, Default: 0, Min: -1, Max: 1, Step: 0.01},
			{Key: "scale", Label: "Scale", Unit: "×", Value: 0.85, Default: 0.85, Min: 0.1, Max: 3, Step: 0.02},
			{Key: "rotation", Label: "Rotation", Unit: "°", Value: 0, Default: 0, Min: -360, Max: 360, Step: 1},
			{Key: "opacity", Label: "Opacity", Unit: "", Value: 0.85, Default: 0.85, Min: 0, Max: 1, Step: 0.01},
			{Key: "param_a", Label: "Amount", Unit: "", Value: 0.35, Default: 0.35, Min: 0, Max: 1, Step: 0.02},
			{Key: "param_b", Label: "Mode", Unit: "", Value: 2, Default: 2, Min: 0, Max: 2, Step: 1},
		},
	}

	inPorts := []engine.NodePort{{ID: "in", Name: "Image", Type: "rgba"}}
	outPorts := []engine.NodePort{{ID: "out", Name: "Image", Type: "rgba"}}
	targetBlendPort := "a"

	switch nodeKind {
	case engine.NodeShapeGen, engine.NodeTextLayer:
		// Vector geometry layers output resolution-independent Vector paths (not baked pixels!)
		inPorts = []engine.NodePort{
			{ID: "scale", Name: "Scale", Type: "float"},
			{ID: "rotation", Name: "Angle", Type: "float"},
		}
		outPorts = []engine.NodePort{{ID: "out", Name: "Vector", Type: "vector"}}
		targetBlendPort = "vec"
	case engine.NodeCamera25D:
		inPorts = []engine.NodePort{{ID: "pos_x", Name: "Pan", Type: "float"}}
		outPorts = []engine.NodePort{{ID: "out", Name: "Camera", Type: "camera"}}
	case engine.NodeGroupControl:
		inPorts = []engine.NodePort{{ID: "scale", Name: "Scale", Type: "float"}}
		outPorts = []engine.NodePort{{ID: "out", Name: "Transform", Type: "transform"}}
	case engine.NodeSolidColor, engine.NodeMediaInput:
		inPorts = []engine.NodePort{{ID: "scale", Name: "Scale", Type: "float"}}
		outPorts = []engine.NodePort{{ID: "out", Name: "Image", Type: "rgba"}}
	}

	node := &engine.Node{
		ID:           nid,
		Title:        title,
		Kind:         nodeKind,
		X:            220 + float64((s.nextID%3)*48),
		Y:            220 + float64((s.nextID%2)*44),
		Width:        152,
		ClipID:       cid,
		PluginBinary: string(helper),
		WorkerStatus: engine.WorkerHealthy,
		Inputs:       inPorts,
		Outputs:      outPorts,
	}

	s.Project.Scene.Clips = append(s.Project.Scene.Clips, clip)
	s.Project.Scene.Graph.Nodes = append(s.Project.Scene.Graph.Nodes, node)
	_ = s.Project.Scene.Graph.AddEdge(engine.Edge{
		ID:         fmt.Sprintf("edge-%d", s.nextID),
		FromNodeID: nid,
		FromPortID: "out",
		ToNodeID:   "node-blend",
		ToPortID:   targetBlendPort,
	})
	s.Project.Unlock()

	if helper != "" {
		s.Supervisor.Register(context.Background(), nid, helper)
	}

	s.SelectedClipSig.Set(cid)
	s.SelectedNodeSig.Set(nid)
	s.StatusSig.Set("Added " + title)
	s.GraphRevSig.Update(func(v int) int { return v + 1 })
	s.MarkDirty()
	return cid, nid
}

// AddOperatorNode spawns ANY live signal, vector-modifier, or image post-FX operator node
// in the Patch DAG and auto-wires it cleanly so effects show up IMMEDIATELY in Preview!
func (s *StudioState) AddOperatorNode(kind engine.NodeKind) string {
	s.PushUndo()
	s.nextID++
	nid := fmt.Sprintf("op-%d", s.nextID)
	var nd *engine.Node

	switch kind {
	case engine.NodeRangeMap:
		nd = &engine.Node{
			ID: nid, Title: "Range Map", Kind: kind,
			X: 160, Y: float64(48 + (s.nextID%4)*60), Width: 152, WorkerStatus: engine.WorkerHealthy,
			Inputs:  []engine.NodePort{{ID: "in", Name: "In", Type: "float"}},
			Outputs: []engine.NodePort{{ID: "out", Name: "Out", Type: "float"}},
			Params: []engine.ParamSpec{
				{Key: "in_min", Label: "In Min", Value: -1, Default: -1, Min: -10, Max: 10, Step: 0.05},
				{Key: "in_max", Label: "In Max", Value: 1, Default: 1, Min: -10, Max: 10, Step: 0.05},
				{Key: "out_min", Label: "Out Min", Value: 0.5, Default: 0.5, Min: -10, Max: 10, Step: 0.05},
				{Key: "out_max", Label: "Out Max", Value: 1.5, Default: 1.5, Min: -10, Max: 10, Step: 0.05},
			},
		}
	case engine.NodeConstant:
		nd = &engine.Node{
			ID: nid, Title: "Constant Value", Kind: kind,
			X: 28, Y: float64(48 + (s.nextID%4)*60), Width: 144, WorkerStatus: engine.WorkerHealthy,
			Outputs: []engine.NodePort{{ID: "out", Name: "Value", Type: "float"}},
			Params:  []engine.ParamSpec{{Key: "value", Label: "Value", Value: 0.5, Default: 0.5, Min: -10, Max: 10, Step: 0.02}},
		}
	case engine.NodeSmooth:
		nd = &engine.Node{
			ID: nid, Title: "Smooth Damper", Kind: kind,
			X: 160, Y: float64(48 + (s.nextID%4)*60), Width: 148, WorkerStatus: engine.WorkerHealthy,
			Inputs:  []engine.NodePort{{ID: "in", Name: "In", Type: "float"}},
			Outputs: []engine.NodePort{{ID: "out", Name: "Smooth", Type: "float"}},
			Params:  []engine.ParamSpec{{Key: "smooth", Label: "Damping", Value: 0.20, Default: 0.20, Min: 0.02, Max: 1.0, Step: 0.02}},
		}
	case engine.NodeVectorRepeat:
		nd = &engine.Node{
			ID: nid, Title: "Vector Repeat", Kind: kind,
			X: 332, Y: 48, Width: 152, WorkerStatus: engine.WorkerHealthy,
			Inputs: []engine.NodePort{
				{ID: "in", Name: "Vector", Type: "vector"},
				{ID: "radius", Name: "Radius", Type: "float"},
				{ID: "angle", Name: "Angle", Type: "float"},
			},
			Outputs: []engine.NodePort{{ID: "out", Name: "Vector", Type: "vector"}},
			Params: []engine.ParamSpec{
				{Key: "count", Label: "Count", Value: 6, Default: 6, Min: 2, Max: 16, Step: 1},
				{Key: "radius", Label: "Radius", Value: 0.26, Default: 0.26, Min: 0, Max: 1.0, Step: 0.02},
				{Key: "angle", Label: "Angle°", Value: 60, Default: 60, Min: -180, Max: 180, Step: 2},
				{Key: "decay", Label: "Decay", Value: 0.90, Default: 0.90, Min: 0.4, Max: 1.0, Step: 0.02},
			},
		}
	case engine.NodeVectorTransform:
		nd = &engine.Node{
			ID: nid, Title: "Vector Transform", Kind: kind,
			X: 332, Y: 160, Width: 152, WorkerStatus: engine.WorkerHealthy,
			Inputs: []engine.NodePort{
				{ID: "in", Name: "Vector", Type: "vector"},
				{ID: "rotation", Name: "Rot", Type: "float"},
			},
			Outputs: []engine.NodePort{{ID: "out", Name: "Vector", Type: "vector"}},
			Params: []engine.ParamSpec{
				{Key: "pos_x", Label: "Offset X", Value: 0, Default: 0, Min: -1, Max: 1, Step: 0.02},
				{Key: "pos_y", Label: "Offset Y", Value: 0, Default: 0, Min: -1, Max: 1, Step: 0.02},
				{Key: "scale", Label: "Scale", Value: 1.0, Default: 1.0, Min: 0.1, Max: 3.0, Step: 0.02},
				{Key: "rotation", Label: "Rot°", Value: 15, Default: 0, Min: -360, Max: 360, Step: 2},
			},
		}
	case engine.NodeColorGrade:
		nd = &engine.Node{
			ID: nid, Title: "Color Grade", Kind: kind,
			X: 610, Y: 220, Width: 152, WorkerStatus: engine.WorkerHealthy,
			Inputs: []engine.NodePort{
				{ID: "in", Name: "Image", Type: "rgba"},
				{ID: "exposure", Name: "Exp", Type: "float"},
			},
			Outputs: []engine.NodePort{{ID: "out", Name: "Image", Type: "rgba"}},
			Params: []engine.ParamSpec{
				{Key: "exposure", Label: "Exposure", Value: 1.15, Default: 1.0, Min: 0.2, Max: 3.0, Step: 0.02},
				{Key: "contrast", Label: "Contrast", Value: 1.18, Default: 1.0, Min: 0.2, Max: 3.0, Step: 0.02},
				{Key: "saturation", Label: "Sat", Value: 1.25, Default: 1.0, Min: 0.0, Max: 3.0, Step: 0.02},
			},
		}
	case engine.NodeBlur:
		nd = &engine.Node{
			ID: nid, Title: "Gaussian Blur", Kind: kind,
			X: 610, Y: 220, Width: 148, WorkerStatus: engine.WorkerHealthy,
			Inputs: []engine.NodePort{
				{ID: "in", Name: "Image", Type: "rgba"},
				{ID: "radius", Name: "Radius", Type: "float"},
			},
			Outputs: []engine.NodePort{{ID: "out", Name: "Image", Type: "rgba"}},
			Params: []engine.ParamSpec{
				{Key: "radius", Label: "Radius", Unit: "px", Value: 4, Default: 4, Min: 0, Max: 18, Step: 0.5},
				{Key: "mix", Label: "Mix", Value: 1.0, Default: 1.0, Min: 0, Max: 1, Step: 0.02},
			},
		}
	case engine.NodeGlow:
		nd = &engine.Node{
			ID: nid, Title: "Bloom Glow", Kind: kind,
			X: 610, Y: 220, Width: 148, WorkerStatus: engine.WorkerHealthy,
			Inputs: []engine.NodePort{
				{ID: "in", Name: "Image", Type: "rgba"},
				{ID: "intensity", Name: "Gain", Type: "float"},
			},
			Outputs: []engine.NodePort{{ID: "out", Name: "Image", Type: "rgba"}},
			Params: []engine.ParamSpec{
				{Key: "threshold", Label: "Thresh", Value: 0.42, Default: 0.42, Min: 0.05, Max: 0.95, Step: 0.02},
				{Key: "intensity", Label: "Intensity", Value: 0.95, Default: 0.95, Min: 0, Max: 3.0, Step: 0.05},
				{Key: "radius", Label: "Radius", Unit: "px", Value: 6, Default: 6, Min: 2, Max: 12, Step: 1},
			},
		}
	case engine.NodeMirror:
		nd = &engine.Node{
			ID: nid, Title: "Kaleidoscope", Kind: kind,
			X: 610, Y: 220, Width: 148, WorkerStatus: engine.WorkerHealthy,
			Inputs: []engine.NodePort{
				{ID: "in", Name: "Image", Type: "rgba"},
				{ID: "angle", Name: "Angle", Type: "float"},
			},
			Outputs: []engine.NodePort{{ID: "out", Name: "Image", Type: "rgba"}},
			Params: []engine.ParamSpec{
				{Key: "segments", Label: "Segments", Value: 6, Default: 6, Min: 2, Max: 16, Step: 1},
				{Key: "angle", Label: "Angle°", Value: 0, Default: 0, Min: -180, Max: 180, Step: 2},
			},
		}
	case engine.NodeDisplace:
		nd = &engine.Node{
			ID: nid, Title: "Wave Displace", Kind: kind,
			X: 610, Y: 220, Width: 148, WorkerStatus: engine.WorkerHealthy,
			Inputs: []engine.NodePort{
				{ID: "in", Name: "Image", Type: "rgba"},
				{ID: "amp", Name: "Amp", Type: "float"},
			},
			Outputs: []engine.NodePort{{ID: "out", Name: "Image", Type: "rgba"}},
			Params: []engine.ParamSpec{
				{Key: "amp", Label: "Amp", Unit: "px", Value: 12, Default: 12, Min: 0, Max: 60, Step: 1},
				{Key: "freq", Label: "Freq", Value: 0.05, Default: 0.05, Min: 0.01, Max: 0.3, Step: 0.005},
				{Key: "speed", Label: "Speed", Value: 4.0, Default: 4.0, Min: 0, Max: 15, Step: 0.2},
			},
		}
	case engine.NodePixelate:
		nd = &engine.Node{
			ID: nid, Title: "Pixelate Mosaic", Kind: kind,
			X: 610, Y: 220, Width: 148, WorkerStatus: engine.WorkerHealthy,
			Inputs:  []engine.NodePort{{ID: "in", Name: "Image", Type: "rgba"}},
			Outputs: []engine.NodePort{{ID: "out", Name: "Image", Type: "rgba"}},
			Params: []engine.ParamSpec{
				{Key: "block", Label: "Block", Unit: "px", Value: 8, Default: 8, Min: 2, Max: 48, Step: 1},
				{Key: "mix", Label: "Mix", Value: 1.0, Default: 1.0, Min: 0, Max: 1, Step: 0.02},
			},
		}
	default:
		return s.AddSignalOperator(kind)
	}

	s.Project.Lock()
	g := s.Project.Scene.Graph
	g.Nodes = append(g.Nodes, nd)

	// Auto-splice Image Post-FX nodes right before Composite Out so they take effect immediately!
	if nd.IsImageFXOperator() {
		var prevFrom, prevPort string
		for i := range g.Edges {
			if g.Edges[i].ToNodeID == "node-out" {
				prevFrom = g.Edges[i].FromNodeID
				prevPort = g.Edges[i].FromPortID
				g.Edges[i].FromNodeID = nid
				g.Edges[i].FromPortID = "out"
				break
			}
		}
		if prevFrom != "" {
			s.nextID++
			_ = g.AddEdge(engine.Edge{
				ID:         fmt.Sprintf("edge-%d", s.nextID),
				FromNodeID: prevFrom, FromPortID: prevPort,
				ToNodeID: nid, ToPortID: "in",
			})
		}
	} else if nd.IsVectorModifier() {
		// Auto-splice Vector Modifiers downstream of the currently selected Vector node (or Orbital Ring)!
		srcID := s.SelectedNodeSig.Peek()
		srcNd := g.NodeByID(srcID)
		if srcNd == nil || (srcNd.Kind != engine.NodeShapeGen && srcNd.Kind != engine.NodeTextLayer) {
			srcID = "node-ring"
		}
		for i := range g.Edges {
			if g.Edges[i].FromNodeID == srcID && g.Edges[i].ToNodeID == "node-blend" {
				g.Edges[i].FromNodeID = nid
				break
			}
		}
		s.nextID++
		_ = g.AddEdge(engine.Edge{
			ID:         fmt.Sprintf("edge-%d", s.nextID),
			FromNodeID: srcID, FromPortID: "out",
			ToNodeID: nid, ToPortID: "in",
		})
	}
	s.Project.Unlock()

	s.SelectNode(nid)
	s.StatusSig.Set("Added operator: " + nd.Title)
	s.GraphRevSig.Update(func(v int) int { return v + 1 })
	s.MarkDirty()
	return nid
}

// AddSignalOperator spawns a real-time signal generator node (LFO, BeatClock, Noise1D, MathOp).
func (s *StudioState) AddSignalOperator(kind engine.NodeKind) string {
	s.nextID++
	nid := fmt.Sprintf("sig-%d", s.nextID)
	var nd *engine.Node

	switch kind {
	case engine.NodeBeatClock:
		nd = &engine.Node{
			ID: nid, Title: "Beat Clock", Kind: engine.NodeBeatClock,
			X: 28, Y: float64(40 + (s.nextID%4)*70), Width: 148, WorkerStatus: engine.WorkerHealthy,
			Outputs: []engine.NodePort{{ID: "out", Name: "Pulse", Type: "float"}},
			Params:  []engine.ParamSpec{{Key: "bpm", Label: "BPM", Value: 128, Default: 128, Min: 40, Max: 240, Step: 1}},
		}
	case engine.NodeNoise1D:
		nd = &engine.Node{
			ID: nid, Title: "Noise 1D", Kind: engine.NodeNoise1D,
			X: 28, Y: float64(40 + (s.nextID%4)*70), Width: 148, WorkerStatus: engine.WorkerHealthy,
			Outputs: []engine.NodePort{{ID: "out", Name: "Value", Type: "float"}},
			Params: []engine.ParamSpec{
				{Key: "speed", Label: "Speed", Value: 1.5, Default: 1.5, Min: 0.1, Max: 10, Step: 0.1},
				{Key: "amp", Label: "Amp", Value: 0.35, Default: 0.35, Min: 0, Max: 2, Step: 0.02},
			},
		}
	case engine.NodeMathOp:
		nd = &engine.Node{
			ID: nid, Title: "Math Op", Kind: engine.NodeMathOp,
			X: 196, Y: float64(40 + (s.nextID%4)*70), Width: 148, WorkerStatus: engine.WorkerHealthy,
			Inputs: []engine.NodePort{
				{ID: "a", Name: "A", Type: "float"},
				{ID: "b", Name: "B", Type: "float"},
			},
			Outputs: []engine.NodePort{{ID: "out", Name: "Out", Type: "float"}},
			Params: []engine.ParamSpec{
				{Key: "scale", Label: "Scale", Value: 1.0, Default: 1.0, Min: -5, Max: 5, Step: 0.05},
				{Key: "bias", Label: "Bias", Value: 0.0, Default: 0.0, Min: -2, Max: 2, Step: 0.05},
				{Key: "mode", Label: "Op", Value: 0, Default: 0, Min: 0, Max: 2, Step: 1},
			},
		}
	default:
		nd = &engine.Node{
			ID: nid, Title: "LFO Oscillator", Kind: engine.NodeLFO,
			X: 28, Y: float64(40 + (s.nextID%4)*70), Width: 148, WorkerStatus: engine.WorkerHealthy,
			Outputs: []engine.NodePort{{ID: "out", Name: "Value", Type: "float"}},
			Params: []engine.ParamSpec{
				{Key: "freq", Label: "Freq", Unit: "Hz", Value: 1.0, Default: 1.0, Min: 0.05, Max: 10, Step: 0.05},
				{Key: "amp", Label: "Amp", Value: 0.25, Default: 0.25, Min: 0, Max: 2, Step: 0.02},
				{Key: "offset", Label: "Offset", Value: 0, Default: 0, Min: -1, Max: 1, Step: 0.02},
				{Key: "wave", Label: "Wave", Value: 0, Default: 0, Min: 0, Max: 3, Step: 1},
			},
		}
	}

	s.Project.Lock()
	s.Project.Scene.Graph.Nodes = append(s.Project.Scene.Graph.Nodes, nd)
	s.Project.Unlock()
	s.SelectedNodeSig.Set(nid)
	s.StatusSig.Set("Added signal operator: " + nd.Title)
	s.GraphRevSig.Update(func(v int) int { return v + 1 })
	s.MarkDirty()
	return nid
}

// ToggleNodeBypass mutes or unmutes any operator in the Patch DAG.
func (s *StudioState) ToggleNodeBypass(nodeID string) {
	s.Project.Lock()
	if nd := s.Project.Scene.Graph.NodeByID(nodeID); nd != nil {
		nd.Bypassed = !nd.Bypassed
	}
	s.Project.Unlock()
	s.GraphRevSig.Update(func(v int) int { return v + 1 })
	s.MarkDirty()
}

// DeleteNode removes a non-master node and its incident edges from the Patch DAG.
func (s *StudioState) DeleteNode(nodeID string) {
	if nodeID == "" || nodeID == "node-out" || nodeID == "node-blend" {
		return
	}
	s.Project.Lock()
	g := s.Project.Scene.Graph
	keptNodes := g.Nodes[:0]
	for _, nd := range g.Nodes {
		if nd.ID != nodeID {
			keptNodes = append(keptNodes, nd)
		}
	}
	g.Nodes = keptNodes
	keptEdges := g.Edges[:0]
	for _, e := range g.Edges {
		if e.FromNodeID != nodeID && e.ToNodeID != nodeID {
			keptEdges = append(keptEdges, e)
		}
	}
	g.Edges = keptEdges
	s.Project.Unlock()
	s.StatusSig.Set("Deleted node " + nodeID)
	s.GraphRevSig.Update(func(v int) int { return v + 1 })
	s.MarkDirty()
}

// LoadProject replaces the active project (used by .aep / .aepx / .exo importers).
func (s *StudioState) LoadProject(proj *engine.Project) {
	if proj == nil {
		return
	}
	s.Project = proj
	s.resetLiveGraphForProject()
	s.WorkStartSig.Set(0)
	s.WorkEndSig.Set(proj.DurationFrames)
	s.ExpandedLayers = map[int]bool{}
	if len(proj.Scene.Clips) > 0 {
		s.SelectedClipSig.Set(proj.Scene.Clips[0].ID)
		s.SelectedNodeSig.Set(proj.Scene.Clips[0].NodeID)
	}
	s.FrameSig.Set(0)
	s.ExpandedRevSig.Update(func(v int) int { return v + 1 })
	s.GraphRevSig.Update(func(v int) int { return v + 1 })
	s.MarkDirty()
}

// ImportAEPFile imports an After Effects .aep / .aepx project into the live studio.
func (s *StudioState) ImportAEPFile(path string) (*importer.AEPImportReport, error) {
	proj, rep, err := importer.ImportAEP(path)
	if err != nil {
		s.StatusSig.Set("AEP import error: " + err.Error())
		return nil, err
	}
	s.LoadProject(proj)
	s.StatusSig.Set(fmt.Sprintf("Imported AEP: %s (%d layers, %dx%d)", rep.CompName, rep.LayerCount, rep.Width, rep.Height))
	return rep, nil
}

// ImportEXOFile imports an AviUtl .exo / .object file into the live studio.
func (s *StudioState) ImportEXOFile(path string) (*importer.EXOImportReport, error) {
	proj, rep, err := importer.ImportEXO(path)
	if err != nil {
		s.StatusSig.Set("EXO import error: " + err.Error())
		return nil, err
	}
	s.LoadProject(proj)
	s.StatusSig.Set(fmt.Sprintf("Imported EXO: %d objects, %d midpoints", rep.ObjectCount, rep.Midpoints))
	return rep, nil
}

// LoadLuaScript parses an AviUtl/AviUtl2 .anm2 script and spawns a live Clip + Node with auto-generated params.
func (s *StudioState) LoadLuaScript(name, source string) (string, string) {
	meta := script.ParseAviUtlScript(name, source)
	cid, nid := s.AddQuickNode(meta.Name, engine.NodeLuaScript, engine.ClipKindScript, "")
	s.Project.Lock()
	if cl := s.Project.ClipByID(cid); cl != nil {
		cl.ScriptCode = meta.Source
		if len(meta.Params) > 0 {
			cl.Params = append(cl.Params, meta.Params...)
		}
	}
	s.Project.Unlock()
	s.StatusSig.Set(fmt.Sprintf("Loaded script %s (%d auto-params)", meta.Name, len(meta.Params)))
	s.MarkDirty()
	return cid, nid
}

// BatchModifyFiltered applies a batch parameter delta or blend/mute action to every layer matching the current Timeline filter!
func (s *StudioState) BatchModifyFiltered(action string, delta float64, blend engine.BlendMode) int {
	query := s.TimelineFilterSig.Peek()
	mode := s.TimelineFilterModeSig.Peek()
	count := 0

	s.Project.Lock()
	for i := range s.Project.Scene.Layers {
		l := &s.Project.Scene.Layers[i]
		if !layerMatchesFilterLocked(s.Project, i, query, mode) {
			continue
		}
		if action == "mute" {
			l.Muted = !l.Muted
			count++
			continue
		}
		for _, cl := range s.Project.Scene.Clips {
			if cl.LayerIndex != i {
				continue
			}
			switch action {
			case "opacity_delta":
				if p := cl.Param("opacity"); p != nil {
					p.Value = math.Max(0, math.Min(1, p.Value+delta))
				}
			case "scale_delta":
				if p := cl.Param("scale"); p != nil {
					p.Value = math.Max(0.1, math.Min(4, p.Value+delta))
				}
			case "shift_frames":
				cl.StartFrame = max(0, cl.StartFrame+int(delta))
			case "blend":
				cl.Blend = blend
			}
			count++
		}
	}
	s.Project.Unlock()
	s.StatusSig.Set(fmt.Sprintf("Batch %s applied to %d item(s)", action, count))
	s.MarkDirty()
	return count
}

func layerMatchesFilterLocked(proj *engine.Project, layerIdx int, query, mode string) bool {
	if layerIdx < 0 || layerIdx >= len(proj.Scene.Layers) {
		return false
	}
	l := proj.Scene.Layers[layerIdx]
	if query != "" {
		matched := components.FuzzyMatch(l.Name, query)
		if !matched {
			for _, cl := range proj.Scene.Clips {
				if cl.LayerIndex == layerIdx && components.FuzzyMatch(cl.Name+" "+string(cl.Kind), query) {
					matched = true
					break
				}
			}
		}
		if !matched {
			return false
		}
	}
	switch mode {
	case "animated":
		for _, cl := range proj.Scene.Clips {
			if cl.LayerIndex == layerIdx {
				for _, p := range cl.Params {
					if len(p.Keyframes) > 0 {
						return true
					}
				}
			}
		}
		return false
	case "fx":
		for _, cl := range proj.Scene.Clips {
			if cl.LayerIndex == layerIdx && (cl.Kind == engine.ClipKindShader || cl.Kind == engine.ClipKindFilter || cl.Kind == engine.ClipKindPlugin || cl.Kind == engine.ClipKindScript) {
				return true
			}
		}
		return false
	}
	return true
}

// StartExport launches a deterministic FFmpeg MP4 export of the work area.
func (s *StudioState) StartExport(outPath string) error {
	if outPath == "" {
		outPath = "avvvi_export.mp4"
	}
	err := s.Exporter.Start(s.Project, s.Evaluator, export.Options{
		OutputPath: outPath,
		Width:      s.Project.Width,
		Height:     s.Project.Height,
		FPS:        s.Project.FPS,
		StartFrame: s.WorkStartSig.Peek(),
		EndFrame:   s.WorkEndSig.Peek(),
		ChannelCap: 4,
	}, func(p export.Progress) {
		if s.Manager != nil {
			s.Manager.RunOnMain(func() {
				s.ExportRevSig.Update(func(v int) int { return v + 1 })
			})
		}
	})
	if err != nil {
		s.StatusSig.Set("Export error: " + err.Error())
		return err
	}
	s.StatusSig.Set("Exporting → " + outPath)
	s.ExportRevSig.Update(func(v int) int { return v + 1 })
	return nil
}

// BuildCommands returns all actions indexed by the Cmd/Ctrl+K Command Palette.
func (s *StudioState) BuildCommands() []components.CommandItem {
	items := []components.CommandItem{
		{ID: "add-text", Category: s.TPeek("cat.layer"), Title: s.TPeek("add.text"), Hint: "Ctrl+A", Run: func() { s.CreateLayerPreset("text") }},
		{ID: "add-adjustment", Category: s.TPeek("cat.layer"), Title: s.TPeek("add.adjustment"), Hint: "Ctrl+A", Run: func() { s.CreateLayerPreset("adjustment") }},
		{ID: "add-solid", Category: s.TPeek("cat.layer"), Title: s.TPeek("add.solid"), Hint: "Ctrl+A", Run: func() { s.CreateLayerPreset("solid") }},
		{ID: "add-shape", Category: s.TPeek("cat.layer"), Title: s.TPeek("menu.add_shape"), Hint: "Shape", Run: func() { s.CreateLayerPreset("shape") }},
		{ID: "import-media", Category: s.TPeek("cat.media"), Title: s.TPeek("add.import_media"), Hint: "PNG/JPG", Run: func() { s.ImportMediaDialog(true) }},
		{ID: "add-shader", Category: s.TPeek("cat.fx"), Title: s.TPeek("menu.add_shader"), Hint: "Shader", Run: func() { s.AddQuickNode("Chromatic Shader", engine.NodeBasicShader, engine.ClipKindShader, "") }},
		{ID: "add-aexlo", Category: s.TPeek("cat.plugin"), Title: s.TPeek("menu.add_aexlo"), Hint: ".aex", Run: func() { s.CreateLayerPreset("plugin_aex") }},
		{ID: "add-ofx", Category: s.TPeek("cat.plugin"), Title: s.TPeek("menu.add_ofx"), Hint: ".ofx", Run: func() { s.CreateLayerPreset("plugin_ofx") }},
		{ID: "open-settings", Category: s.TPeek("menu.settings"), Title: s.TPeek("menu.win_set"), Hint: "Theme / Lang", Run: func() {
			if s.Manager != nil {
				s.Manager.SetVisible(WinSettings, true)
			}
		}},
		{ID: "export-mp4", Category: s.TPeek("tl.export"), Title: s.TPeek("menu.export_mp4"), Hint: "FFmpeg", Run: func() { _ = s.StartExport("avvvi_export.mp4") }},
		{ID: "render-png", Category: s.TPeek("tl.export"), Title: s.TPeek("menu.render_png"), Hint: "PNG", Run: func() { _ = s.RenderFrameToPNG(s.FrameSig.Peek(), "avvvi_frame.png") }},
		{ID: "crash-test", Category: "Worker", Title: s.TPeek("menu.sim_crash"), Hint: "Isolation", Run: func() { s.SimulatePluginCrash("node-aexlo") }},
		{ID: "reload-aexlo", Category: "Worker", Title: s.TPeek("menu.reload_all"), Hint: "Respawn", Run: func() { s.ReloadPluginWorker("node-aexlo") }},
		{ID: "toggle-play", Category: "Transport", Title: s.TPeek("menu.play_pause"), Hint: "Space", Run: s.TogglePlay},
	}
	for _, ext := range s.Plugins.Items {
		e := ext
		items = append(items, components.CommandItem{
			ID:       "cmd-ext-" + e.ID,
			Category: e.Category,
			Title:    e.Name,
			Hint:     string(e.Kind),
			Run:      func() { s.ApplyExtension(e) },
		})
	}
	return items
}

// AdvancePlayback updates FrameSig within the Work Area while Playing and keeps real-time audio locked in sync.
func (s *StudioState) AdvancePlayback(now time.Time) bool {
	if !s.PlayingSig.Peek() {
		if s.audioWasPlaying {
			s.audioWasPlaying = false
			if s.Audio != nil {
				s.Audio.Stop()
			}
		}
		s.lastTick = now
		return false
	}
	if !s.audioWasPlaying && s.PlaybackRateSig.Peek() > 0 {
		s.SyncAudioPlayback()
	}
	dt := now.Sub(s.lastTick).Seconds()
	s.lastTick = now
	if dt < 0 || dt > 0.25 {
		dt = 1.0 / 60.0
	}

	fps := s.Project.FPS
	if fps <= 0 {
		fps = 60
	}
	rate := s.PlaybackRateSig.Peek()
	if rate == 0 {
		return false
	}
	s.frameAccum += dt * fps * rate
	var steps int
	if s.frameAccum >= 1 {
		steps = int(math.Floor(s.frameAccum))
	} else if s.frameAccum <= -1 {
		steps = int(math.Ceil(s.frameAccum))
	}
	if steps == 0 {
		return false
	}
	s.frameAccum -= float64(steps)

	ws := s.WorkStartSig.Peek()
	we := s.WorkEndSig.Peek()
	if we <= ws {
		ws = 0
		we = s.Project.DurationFrames
	}
	if we <= 0 {
		we = 300
	}
	span := we - ws
	cur := s.FrameSig.Peek() + steps
	wrapped := false
	if cur < ws || cur >= we {
		cur = ws + (((cur - ws) % span) + span) % span
		wrapped = true
	}
	s.FrameSig.Set(cur)
	if wrapped && s.Audio != nil && rate > 0 {
		s.Audio.Seek(cur, ws, we, fps)
	}
	s.RenderPreviewFrame()

	s.fpsSamples++
	if el := now.Sub(s.fpsWindowAt).Seconds(); el >= 0.5 {
		s.FPSSig.Set(float64(s.fpsSamples) / el)
		s.fpsSamples = 0
		s.fpsWindowAt = now
	}
	return true
}

// FormatTimecode formats a frame index into HH:MM:SS:FF (After Effects style).
func FormatTimecode(frame int, fps float64) string {
	if fps <= 0 {
		fps = 60
	}
	fInt := int(math.Round(fps))
	if fInt <= 0 {
		fInt = 60
	}
	if frame < 0 {
		frame = 0
	}
	ff := frame % fInt
	totalSec := frame / fInt
	ss := totalSec % 60
	mm := (totalSec / 60) % 60
	hh := totalSec / 3600
	return fmt.Sprintf("%02d:%02d:%02d:%02d", hh, mm, ss, ff)
}
