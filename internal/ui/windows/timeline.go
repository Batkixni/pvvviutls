package windows

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"sync"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"avvvi/internal/assets"
	"avvvi/internal/engine"
	"avvvi/internal/ui/components"
	"avvvi/internal/ui/theme"
)

const (
	aePanelWidth  float32 = 368
	aeLayerRowH   float32 = 30
	aePropRowH    float32 = 24
	aeRulerTotalH float32 = 30
)

type aeRowEntry struct {
	isProp      bool
	layerIdx    int
	clip        *engine.Clip
	node        *engine.Node // Non-nil for pure Patch Operator Node rows
	param       *engine.ParamSpec
	effectID    string
	maskID      string
	labelPrefix string
	y           float32
	h           float32
}

type timelineDragMode uint8

const (
	tlDragNone timelineDragMode = iota
	tlDragScrub
	tlDragClipMove
	tlDragClipTrimL
	tlDragClipTrimR
	tlDragKeyframes
	tlDragMarquee
	tlDragWorkStart
	tlDragWorkEnd
	tlDragPan
)

var tlInteraction struct {
	mode             timelineDragMode
	clipID           string
	startX           float32
	startY           float32
	curX             float32
	curY             float32
	moved            bool
	origStart        int
	origDur          int
	origPanX         float32
	clipOrigStarts   map[string]int
	rippleDownstream map[string]int
	kfOrigFrames     map[KeyframeRef]int
}

var tlHover struct {
	clipID string
	edge   int // -1 = left trim edge, +1 = right trim edge, 2 = clip body, 0 = none
}

type curveDragKind uint8

const (
	curveDragNone curveDragKind = iota
	curveDragKey
	curveDragOutHandle
	curveDragInHandle
)

var curveDrag struct {
	kind     curveDragKind
	kfIdx    int
	selected int
}

var layerDrag struct {
	active    bool
	fromIdx   int
	targetIdx int
	startY    float32
	moved     bool
}

// buildAERows flattens filtered layers + twirled-open AE property sub-rows so both
// the left AE layer table and right AE timeline canvas share exact pixel Y coordinates.
func buildAERows(st *StudioState) []aeRowEntry {
	st.Project.RLock()
	defer st.Project.RUnlock()

	query := st.TimelineFilterSig.Peek()
	mode := st.TimelineFilterModeSig.Peek()

	rows := make([]aeRowEntry, 0, len(st.Project.Scene.Layers)*3)
	y := float32(0)
	for i := range st.Project.Scene.Layers {
		if !layerMatchesFilterLocked(st.Project, i, query, mode) {
			continue
		}
		var primaryClip *engine.Clip
		for _, cl := range st.Project.Scene.Clips {
			if cl.LayerIndex == i {
				primaryClip = cl
				if cl.ID == st.SelectedClipSig.Peek() {
					break
				}
			}
		}
		rows = append(rows, aeRowEntry{
			isProp:   false,
			layerIdx: i,
			clip:     primaryClip,
			y:        y,
			h:        aeLayerRowH,
		})
		y += aeLayerRowH

		if st.ExpandedLayers[i] && primaryClip != nil {
			// Emit core Transform + 3D spatial properties in clean order at the top of the layer.
			// When 3D is OFF, hide pos_z / rot_x / rot_y from Timeline; when 3D is ON, show them right beside Position & Rotation!
			orderedIdx := make([]int, 0, len(primaryClip.Params))
			emitted := make([]bool, len(primaryClip.Params))
			emitKey := func(k string) {
				for pi := range primaryClip.Params {
					if !emitted[pi] && primaryClip.Params[pi].Key == k {
						orderedIdx = append(orderedIdx, pi)
						emitted[pi] = true
						return
					}
				}
			}
			if primaryClip.Is3D {
				for _, k := range []string{"volume", "pos_x", "pos_y", "pos_z", "scale", "rot_x", "rot_y", "rotation", "opacity"} {
					emitKey(k)
				}
			} else {
				for _, k := range []string{"volume", "pos_x", "pos_y", "scale", "rotation", "opacity"} {
					emitKey(k)
				}
			}
			for pi := range primaryClip.Params {
				if emitted[pi] {
					continue
				}
				k := primaryClip.Params[pi].Key
				if !primaryClip.Is3D && (k == "pos_z" || k == "rot_x" || k == "rot_y") {
					continue
				}
				orderedIdx = append(orderedIdx, pi)
			}
			for _, pi := range orderedIdx {
				rows = append(rows, aeRowEntry{
					isProp:   true,
					layerIdx: i,
					clip:     primaryClip,
					param:    &primaryClip.Params[pi],
					y:        y,
					h:        aePropRowH,
				})
				y += aePropRowH
			}
			// Stacked Layer Effects parameters appear directly in Timeline too!
			for ei := range primaryClip.Effects {
				ef := &primaryClip.Effects[ei]
				for pi := range ef.Params {
					if ef.Params[pi].PluginType == "button" || ef.Params[pi].PluginAex == "button" {
						continue
					}
					rows = append(rows, aeRowEntry{
						isProp:      true,
						layerIdx:    i,
						clip:        primaryClip,
						param:       &ef.Params[pi],
						effectID:    ef.ID,
						labelPrefix: ef.Name + " · ",
						y:           y,
						h:           aePropRowH,
					})
					y += aePropRowH
				}
			}
			// Stacked Layer Mask parameters appear directly in Timeline too!
			for mi := range primaryClip.Masks {
				mk := &primaryClip.Masks[mi]
				for pi := range mk.Params {
					rows = append(rows, aeRowEntry{
						isProp:      true,
						layerIdx:    i,
						clip:        primaryClip,
						param:       &mk.Params[pi],
						maskID:      mk.ID,
						labelPrefix: mk.Name + " · ",
						y:           y,
						h:           aePropRowH,
					})
					y += aePropRowH
				}
			}
		}
	}

	// Also include pure Patch Operator Nodes (LFO, BeatClock, VectorRepeat, Kaleidoscope, Blur, Glow, ColorGrade...)
	// right at the bottom of the Timeline so EVERY Node parameter can be keyframed & curve-edited on Timeline!
	if st.Project.Scene.Graph != nil {
		for ni, nd := range st.Project.Scene.Graph.Nodes {
			if nd.ClipID != "" || len(nd.Params) == 0 {
				continue
			}
			if query != "" && !components.FuzzyMatch(nd.Title+" "+string(nd.Kind), query) {
				continue
			}
			if mode == "animated" {
				anyKF := false
				for _, p := range nd.Params {
					if len(p.Keyframes) > 0 {
						anyKF = true
						break
					}
				}
				if !anyKF {
					continue
				}
			}
			nodeRowKey := -(ni + 1)
			rows = append(rows, aeRowEntry{
				isProp:   false,
				layerIdx: nodeRowKey,
				node:     nd,
				y:        y,
				h:        aeLayerRowH,
			})
			y += aeLayerRowH
			if st.ExpandedLayers[nodeRowKey] {
				for pi := range nd.Params {
					rows = append(rows, aeRowEntry{
						isProp:   true,
						layerIdx: nodeRowKey,
						node:     nd,
						param:    &nd.Params[pi],
						y:        y,
						h:        aePropRowH,
					})
					y += aePropRowH
				}
			}
		}
	}
	return rows
}

func aeLabelColor(layerIdx int) s.Color {
	if len(theme.AELabelColors) == 0 {
		return theme.ColorAccent
	}
	return theme.AELabelColors[layerIdx%len(theme.AELabelColors)]
}

// renderTimelineWindow builds the AviUtl Central Control Window + After Effects Timeline
// featuring inline parameter scrubbing, interactive Bezier Curve/Graph Editor, and Filter/Batch edit.
func renderTimelineWindow(st *StudioState, win func() *mygo.Window) {
	bindAEPRShortcuts(st, WinTimeline)

	vibrant := theme.ApplyFluentBackdrop()

	ui.Column().Style(theme.StyleWindowContainer(vibrant)).Children(func() {
		// 1. AviUtl Central Control Title Bar (AVVVI | File Edit Window Plugins Settings)
		renderCentralControlBar(st, win)

		// 2. Clean AE Transport + Curves Toggle + Filter/Batch Bar
		renderAETransportBar(st)
		renderTimelineFilterBatchBar(st)

		// Inline Export Progress / Error InfoBar
		ui.Dynamic(func() {
			_ = st.ExportRevSig.Get()
			exp := st.Exporter.Progress()
			if !exp.Running && exp.Error == "" && !exp.Done {
				return
			}
			renderExportStrip(exp.FramesDone, exp.TotalFrames, exp.OutputPath, exp.Error, exp.Done, exp.Running, exp.Elapsed.Seconds())
		})

		ui.Divider()

		// 3. Main Split: Left Layer/Property Table (fixed width, clipped, synced vertical scroll) + Right Timeline/Curves + Bottom Navigator
		// Right-click anywhere on the Timeline opens the quick New Layer menu (Text / Adjustment / Solid / Shape / Media)!
		ui.Row().Style(
			s.Width(s.Fill),
			s.Grow(1),
			s.Background(theme.ColorPanelElevated),
			s.Overflow(s.Clip),
		).PopoverMenu(buildCreateLayerMenu(st)).Children(func() {
			renderAELayerTable(st)
			ui.Column().Style(
				s.Grow(1),
				s.MinWidth(0),
				s.Height(s.Fill),
				s.Overflow(s.Clip),
			).Children(func() {
				ui.Show(st.CurveModeSig,
					func() { renderAECurveEditor(st) },
					func() { renderAETimelineCanvas(st) },
				)
				renderAETimeNavigatorBar(st)
			})
		})

		ui.Divider()

		// Minimal Status Footer
		ui.Row().Style(
			s.Width(s.Fill),
			s.Height(24),
			s.PaddingX(theme.Space3),
			s.Background(s.Transparent),
			s.Align(s.Center),
			s.Justify(s.SpaceBetween),
		).Children(func() {
			ui.Text(st.StatusSig).Style(
				s.Font(theme.FontSans),
				s.FontSize(theme.TextXS),
				s.TextColor(theme.ColorTextMuted),
				s.NoWrap(true),
			)
			ui.Text(func() string { return st.T("tl.hint") }).Style(
				s.Font(theme.FontSans),
				s.FontSize(theme.TextXS),
				s.TextColor(theme.ColorTextMuted),
				s.NoWrap(true),
			)
		})

		components.CommandPaletteOverlay(
			func() bool { return st.PaletteWinSig.Get() == WinTimeline },
			st.ClosePalette,
			st.PaletteQuerySig,
			func() string { return st.T("pal.placeholder") },
			func() string { return st.T("pal.empty") },
			st.BuildCommands,
		)
		components.CommandPaletteOverlay(
			func() bool { return st.QuickAddWinSig.Get() == WinTimeline },
			st.CloseQuickAdd,
			st.QuickAddQuerySig,
			func() string { return st.T("tl.quick_add_ph") },
			func() string { return st.T("tl.quick_add_none") },
			st.BuildQuickAddCommands,
		)
	})
}

// buildCreateLayerMenu builds the Timeline right-click context menu for instant layer creation & Pre-Compose.
func buildCreateLayerMenu(st *StudioState) func(m *ui.Menu) {
	return func(m *ui.Menu) {
		m.Item("Ripple Cut Left (In → Playhead)").Shortcut(0, ui.KeyQ).OnClick(st.RippleCutLeftAtPlayhead)
		m.Item("Ripple Cut Right (Playhead → Out)").Shortcut(0, ui.KeyW).OnClick(st.RippleCutRightAtPlayhead)
		m.Item("Ripple Delete Selected").Shortcut(ui.Shift, ui.KeyDelete).OnClick(st.RippleDeleteSelected)
		m.Separator()
		m.Item("Pre-compose Selected...").Shortcut(ui.Cmd|ui.Shift, ui.KeyC).OnClick(func() { _, _ = st.PreComposeSelected("") })
		m.Separator()
		m.Item(st.TPeek("add.text")).OnClick(func() { st.CreateLayerPreset("text") })
		m.Item(st.TPeek("add.adjustment")).OnClick(func() { st.CreateLayerPreset("adjustment") })
		m.Item(st.TPeek("add.solid")).OnClick(func() { st.CreateLayerPreset("solid") })
		m.Item(st.TPeek("add.shape")).OnClick(func() { st.CreateLayerPreset("shape") })
		m.Separator()
		m.Item(st.TPeek("add.camera")).OnClick(func() { st.CreateLayerPreset("camera") })
		m.Item(st.TPeek("add.group")).OnClick(func() { st.CreateLayerPreset("group") })
		m.Item(st.TPeek("add.filter")).OnClick(func() { st.CreateLayerPreset("filter") })
		m.Separator()
		m.Item(st.TPeek("add.import_media")).OnClick(func() { st.ImportMediaDialog(true) })
		m.Item(st.TPeek("menu.win_mediabin")).OnClick(func() { st.Manager.SetVisible(WinMediaBin, true) })
		m.Separator()
		m.Submenu(st.TPeek("menu.plugin"), func(m *ui.Menu) {
			if len(st.Plugins.Items) > 0 {
				for _, ext := range st.Plugins.Items {
					e := ext
					m.Item(fmt.Sprintf("%s  (%s)", e.Name, e.Category)).OnClick(func() { st.ApplyExtension(e) })
				}
				m.Separator()
			}
			m.Item(st.TPeek("add.script")).OnClick(func() { st.CreateLayerPreset("script") })
			m.Item(st.TPeek("add.aex")).OnClick(func() { st.CreateLayerPreset("plugin_aex") })
			m.Item(st.TPeek("add.ofx")).OnClick(func() { st.CreateLayerPreset("plugin_ofx") })
			m.Item(st.TPeek("add.auf2")).OnClick(func() { st.CreateLayerPreset("plugin_auf2") })
		})
	}
}

var (
	appLogoOnce sync.Once
	appLogoSrc  ui.ImageSource
)

func getAppLogo() ui.ImageSource {
	appLogoOnce.Do(func() {
		if src, err := ui.DecodeImage(assets.AppIconPNG); err == nil {
			appLogoSrc = src
		}
	})
	return appLogoSrc
}

func renderCentralControlBar(st *StudioState, win func() *mygo.Window) {
	bar := ui.Current().TitleBar()

	menuItemBtn := func(labelKey string, build func(m *ui.Menu)) {
		ui.ButtonBase().Style(
			s.Height(26),
			s.PaddingX(theme.Space2),
			s.Background(s.Transparent),
			s.Radius(theme.RadiusXS),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Cursor(s.CursorPointer),
			s.Hover(s.Background(theme.ColorSubtleHover)),
		).PopoverMenuButton(build).Children(func() {
			ui.Text(func() string { return st.T(labelKey) }).Style(
				s.Font(theme.FontSans),
				s.FontSize(theme.TextSM),
				s.TextColor(theme.ColorTextSecondary),
				s.NoWrap(true),
			)
		})
	}

	ui.Row().Style(s.Dynamic(func() s.Attr {
		b := bar.Get()
		h := theme.HeaderHeight
		if b.Height > h {
			h = b.Height
		}
		return s.Of(
			s.Width(s.Fill),
			s.Height(h),
			s.Background(s.Transparent),
			s.Padding(0, b.Right+theme.Space2, 0, b.Left+theme.Space3),
			s.Align(s.Center),
			s.Justify(s.SpaceBetween),
			s.Gap(theme.Space2),
			s.Overflow(s.Clip),
		)
	})).DragWindow().Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(theme.Space1), s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(theme.Space2), s.PaddingRight(theme.Space2)).Children(func() {
				if logo := getAppLogo(); logo != nil {
					ui.Image(func() ui.ImageSource { return logo }).Style(s.Size(18, 18))
				} else {
					ui.Icon(theme.IconTimeline).Style(s.Size(14, 14), s.TextColor(theme.ColorAccent))
				}
				ui.Text(func() string {
					if st.UnsavedSig.Get() {
						return "PVVVIUTLS •"
					}
					return "PVVVIUTLS"
				}).Style(
					s.Font(theme.FontSans),
					s.FontSize(theme.TextSM),
					s.FontWeight(theme.WeightBold),
					s.TextColor(theme.ColorTextPrimary),
					s.NoWrap(true),
				)
			})

			menuItemBtn("menu.file", func(m *ui.Menu) {
				m.Item("Start Screen").OnClick(func() { st.Manager.SetVisible(WinWelcome, true) })
				m.Item("New Composition").OnClick(func() { st.OpenCompSettingsDialog("", true) })
				m.Item("Composition Settings").OnClick(func() { st.OpenCompSettingsDialog(st.ActiveCompSig.Peek(), false) })
				m.Separator()
				m.Item(st.TPeek("menu.open")).Shortcut(ui.Cmd, ui.KeyO).OnClick(st.OpenProjectDialog)
				m.Item(st.TPeek("menu.save")).Shortcut(ui.Cmd, ui.KeyS).OnClick(st.SaveProject)
				m.Item(st.TPeek("menu.save_as")).Shortcut(ui.Cmd|ui.Shift, ui.KeyS).OnClick(st.SaveProjectAsDialog)
				m.Item("Collect Project Files").OnClick(st.CollectFilesDialog)
				m.Separator()
				m.Item(st.TPeek("menu.import_media")).OnClick(func() { st.ImportMediaDialog(false) })
				m.Item(st.TPeek("menu.import_aep")).OnClick(func() {
					go func() {
						paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
							Title:   "Import Project",
							Filters: []mygo.FileFilter{{Name: "Project Files", Extensions: []string{"aep", "aepx"}}},
						})
						if err == nil && len(paths) > 0 {
							st.Manager.RunOnMain(func() { _, _ = st.ImportAEPFile(paths[0]) })
						}
					}()
				})
				m.Item(st.TPeek("menu.import_exo")).OnClick(func() {
					go func() {
						paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
							Title:   "Import Object",
							Filters: []mygo.FileFilter{{Name: "Object Files", Extensions: []string{"exo", "object"}}},
						})
						if err == nil && len(paths) > 0 {
							st.Manager.RunOnMain(func() { _, _ = st.ImportEXOFile(paths[0]) })
						}
					}()
				})
				m.Item(st.TPeek("add.script")).OnClick(func() {
					go func() {
						paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
							Title:   "Load Script",
							Filters: []mygo.FileFilter{{Name: "Script", Extensions: []string{"anm2", "anm", "obj2", "lua"}}},
						})
						if err == nil && len(paths) > 0 {
							if raw, rerr := os.ReadFile(paths[0]); rerr == nil {
								st.Manager.RunOnMain(func() { st.LoadLuaScript(filepath.Base(paths[0]), string(raw)) })
							}
						}
					}()
				})
				m.Separator()
				m.Item("Export & Render Queue").Shortcut(ui.Cmd, ui.KeyM).OnClick(func() { st.Manager.SetVisible(WinExport, true) })
				m.Item(st.TPeek("menu.render_png")).OnClick(func() { _ = st.RenderFrameToPNG(st.FrameSig.Peek(), "pvvviutls_frame.png") })
				m.Separator()
				m.Item(st.TPeek("menu.quit")).OnClick(func() { st.Manager.Shutdown() })
			})

			menuItemBtn("menu.edit", func(m *ui.Menu) {
				m.Item(st.TPeek("menu.undo")).Shortcut(ui.Cmd, ui.KeyZ).OnClick(st.Undo)
				m.Item(st.TPeek("menu.redo")).Shortcut(ui.Cmd|ui.Shift, ui.KeyZ).OnClick(st.Redo)
				m.Separator()
				m.Item("Copy").Shortcut(ui.Cmd, ui.KeyC).OnClick(st.CopySelected)
				m.Item("Paste").Shortcut(ui.Cmd, ui.KeyV).OnClick(st.PasteClipboard)
				m.Item(st.TPeek("menu.duplicate")).Shortcut(ui.Cmd, ui.KeyD).OnClick(st.DuplicateSelectedClip)
				m.Item("Cut at Playhead").Shortcut(0, ui.KeyC).OnClick(st.SplitClipAtPlayhead)
				m.Item("Ripple Cut Left").Shortcut(0, ui.KeyQ).OnClick(st.RippleCutLeftAtPlayhead)
				m.Item("Ripple Cut Right").Shortcut(0, ui.KeyW).OnClick(st.RippleCutRightAtPlayhead)
				m.Item("Ripple Delete").Shortcut(ui.Shift, ui.KeyDelete).OnClick(st.RippleDeleteSelected)
				m.Item("Magnetic Snap").Shortcut(ui.Alt, ui.KeyS).Checked(st.TimelineSnapSig.Peek()).OnClick(func() {
					st.TimelineSnapSig.Set(!st.TimelineSnapSig.Peek())
				})
				m.Item("Pre-compose Selected").Shortcut(ui.Cmd|ui.Shift, ui.KeyC).OnClick(func() { _, _ = st.PreComposeSelected("") })
				m.Separator()
				m.Item(st.TPeek("menu.quick_add")).Shortcut(ui.Cmd, ui.KeyA).OnClick(func() { st.ToggleQuickAddFor(WinTimeline) })
				m.Item("Trim In to Playhead").OnClick(st.TrimClipInToPlayhead)
				m.Item("Trim Out to Playhead").OnClick(st.TrimClipOutToPlayhead)
				m.Item("Easy Ease Selected Keyframes").Shortcut(0, ui.KeyF9).OnClick(st.EasyEaseSelectedKeyframes)
				m.Item("Delete Selected").OnClick(st.DeleteSelectedKeyframesOrClip)
				m.Separator()
				m.Item(st.TPeek("menu.cmd_palette")).Shortcut(ui.Cmd, ui.KeyK).OnClick(func() { st.TogglePaletteFor(WinTimeline) })
				m.Item(st.TPeek("menu.play_pause")).OnClick(st.TogglePlay)
				m.Separator()
				m.Item(st.TPeek("add.text")).OnClick(func() { st.CreateLayerPreset("text") })
				m.Item(st.TPeek("add.adjustment")).OnClick(func() { st.CreateLayerPreset("adjustment") })
				m.Item(st.TPeek("add.solid")).OnClick(func() { st.CreateLayerPreset("solid") })
				m.Item(st.TPeek("add.shape")).OnClick(func() { st.CreateLayerPreset("shape") })
				m.Item(st.TPeek("add.group")).OnClick(func() { st.CreateLayerPreset("group") })
				m.Item(st.TPeek("add.camera")).OnClick(func() { st.CreateLayerPreset("camera") })
				m.Item(st.TPeek("add.filter")).OnClick(func() { st.CreateLayerPreset("filter") })
			})

			menuItemBtn("menu.window", func(m *ui.Menu) {
				m.Item(st.TPeek("menu.ws_multi")).Checked(st.WorkspaceModeSig.Peek() != "docked").OnClick(func() {
					st.Manager.SetWorkspaceMode("multi")
				})
				m.Item(st.TPeek("menu.ws_docked")).Checked(st.WorkspaceModeSig.Peek() == "docked").OnClick(func() {
					st.Manager.SetWorkspaceMode("docked")
				})
				m.Separator()
				m.Submenu("New Window", func(sm *ui.Menu) {
					sm.Item("New Preview Window").OnClick(func() { st.Manager.OpenNewPreviewWindow("") })
					sm.Item("New Notes Window").OnClick(func() { st.Manager.OpenNewNotesWindow("") })
				})
				m.Separator()
				m.Item(st.TPeek("menu.win_preview")).Checked(st.PreviewVisSig.Peek()).OnClick(func() { st.Manager.ToggleWindow(WinPreview) })
				m.Item("Project").Checked(st.MediaVisSig.Peek()).OnClick(func() { st.Manager.ToggleWindow(WinMediaBin) })
				m.Item("Effects").Checked(st.EffectsVisSig.Peek()).OnClick(func() { st.Manager.ToggleWindow(WinEffects) })
				m.Item("Curves & Align").Checked(st.FluxVisSig.Peek()).OnClick(func() { st.Manager.ToggleWindow(WinFlux) })
				m.Item("Typography").Checked(st.CharacterVisSig.Peek()).OnClick(func() { st.Manager.ToggleWindow(WinCharacter) })
				m.Item("Playback").Checked(st.PreviewCtrlVisSig.Peek()).OnClick(func() { st.Manager.ToggleWindow(WinPreviewCtrl) })
				m.Item(st.TPeek("menu.win_patch")).Checked(st.PatchVisSig.Peek()).OnClick(func() { st.Manager.ToggleWindow(WinPatch) })
				m.Item(st.TPeek("menu.win_ins")).Checked(st.InspectorVisSig.Peek()).OnClick(func() { st.Manager.ToggleWindow(WinInspector) })
				m.Separator()
				m.Item("Export & Render Queue").OnClick(func() { st.Manager.SetVisible(WinExport, true) })
				m.Item("Start Screen").OnClick(func() { st.Manager.SetVisible(WinWelcome, true) })
				m.Item(st.TPeek("menu.win_set")).Shortcut(ui.Cmd, ui.KeyComma).OnClick(func() { st.Manager.SetVisible(WinSettings, true) })
			})

			menuItemBtn("menu.plugin", func(m *ui.Menu) {
				m.Item(st.TPeek("menu.rescan_plugins")).OnClick(func() { st.RescanPlugins() })
				if len(st.Plugins.Items) > 0 {
					m.Separator()
					for _, ext := range st.Plugins.Items {
						e := ext
						m.Item(e.Name).OnClick(func() {
							st.ApplyExtension(e)
						})
					}
				}
				m.Separator()
				m.Item(st.TPeek("menu.add_aexlo")).OnClick(func() { st.CreateLayerPreset("plugin_aex") })
				m.Item(st.TPeek("menu.add_ofx")).OnClick(func() { st.CreateLayerPreset("plugin_ofx") })
				m.Item(st.TPeek("add.auf2")).OnClick(func() { st.CreateLayerPreset("plugin_auf2") })
				m.Separator()
				m.Item(st.TPeek("menu.purge_ram")).OnClick(st.PurgeRAMCache)
				m.Item(st.TPeek("menu.reload_all")).OnClick(func() { st.ReloadPluginWorker("node-aexlo") })
				m.Item(st.TPeek("menu.sim_crash")).OnClick(func() { st.SimulatePluginCrash("node-aexlo") })
			})

			ui.ButtonBase().Style(
				s.Height(26),
				s.PaddingX(theme.Space2),
				s.Background(s.Transparent),
				s.Radius(theme.RadiusXS),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Cursor(s.CursorPointer),
				s.Hover(s.Background(theme.ColorSubtleHover)),
			).OnClick(func() {
				st.Manager.SetVisible(WinSettings, true)
			}).Children(func() {
				ui.Text(func() string { return st.T("menu.settings") }).Style(
					s.Font(theme.FontSans),
					s.FontSize(theme.TextSM),
					s.TextColor(theme.ColorTextSecondary),
					s.NoWrap(true),
				)
			})
		})

		ui.Row().Style(s.Align(s.Center), s.Gap(theme.Space05), s.Shrink(0)).Children(func() {
			components.FluentIconButton(theme.IconSearch, "Command Palette · Ctrl+K", nil, func() {
				st.TogglePaletteFor(WinTimeline)
			})
			components.FluentIconButton(theme.IconSettings, "Settings · Ctrl+,", st.SettingsVisSig.Get, func() {
				st.Manager.ToggleWindow(WinSettings)
			})
			components.FluentIconButton(theme.IconPin, "Keep on top", st.TimelineTopSig.Get, func() {
				next := !st.TimelineTopSig.Peek()
				st.TimelineTopSig.Set(next)
				if w := win(); w != nil {
					w.SetAlwaysOnTop(next)
				}
			})
		})
	})
}

func renderAETransportBar(st *StudioState) {
	ui.Row().Style(
		s.Width(s.Fill),
		s.Height(34),
		s.PaddingX(theme.Space3),
		s.Background(s.Transparent),
		s.Align(s.Center),
		s.Justify(s.SpaceBetween),
		s.Gap(theme.Space2),
	).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(theme.Space2)).Children(func() {
			ui.Text(func() string {
				return FormatTimecode(st.FrameSig.Get(), st.Project.FPS)
			}).Style(
				theme.StyleMonoTabular,
				s.FontSize(theme.TextMD),
				s.FontWeight(theme.WeightSemi),
				s.TextColor(theme.ColorAccent),
				s.NoWrap(true),
			)

			ui.Text(func() string {
				return fmt.Sprintf("F %04d / %04d", st.FrameSig.Get(), st.Project.DurationFrames)
			}).Style(
				theme.StyleMonoTabular,
				s.FontSize(theme.TextXS),
				s.TextColor(theme.ColorTextMuted),
				s.NoWrap(true),
			)

			ui.Box().Style(s.Width(1), s.Height(16), s.Background(theme.ColorBorder))

			components.FluentIconButton(func() *ui.SVG {
				if st.PlayingSig.Get() {
					return theme.IconPause
				}
				return theme.IconPlay
			}, "Play / Pause · Space", st.PlayingSig.Get, st.TogglePlay)

			components.FluentIconButton(theme.IconStepBack, "Previous frame", nil, func() { st.StepFrame(-1) })
			components.FluentIconButton(theme.IconStepForward, "Next frame", nil, func() { st.StepFrame(1) })

			components.FluentIconButton(func() *ui.SVG {
				if st.AudioMutedSig.Get() {
					return theme.IconVolumeMute
				}
				return theme.IconVolumeOn
			}, "Mute / Unmute Master Audio", func() bool { return !st.AudioMutedSig.Get() }, st.ToggleAudioMute)

			ui.Box().Style(s.Width(1), s.Height(16), s.Background(theme.ColorBorder))

			// Proxy Quality Cycle Button (Full 1:1 -> Half 1/2 -> Quarter 1/4) + Live RAM Cache Counter!
			components.FluentCommandButton(nil, func() string {
				return "Proxy " + st.ProxyScaleSig.Get().Label()
			}, components.ButtonSubtle, func() {
				switch st.ProxyScaleSig.Peek() {
				case engine.ProxyFull:
					st.SetProxyScale(engine.ProxyHalf)
				case engine.ProxyHalf:
					st.SetProxyScale(engine.ProxyQuarter)
				default:
					st.SetProxyScale(engine.ProxyFull)
				}
			})

			ui.Text(func() string {
				_ = st.CacheRevSig.Get()
				n, usedMB, _ := st.Cache.Stats()
				if usedMB >= 1024 {
					return fmt.Sprintf("RAM %df · %.2fGB", n, usedMB/1024.0)
				}
				return fmt.Sprintf("RAM %df · %.0fMB", n, usedMB)
			}).Style(
				theme.StyleMonoTabular,
				s.FontSize(theme.TextXS),
				s.TextColor(s.Hex("#34D399")),
				s.NoWrap(true),
			)
		})

		ui.Row().Style(s.Align(s.Center), s.Gap(theme.Space1)).Children(func() {
			// Magnetic Snap Toggle (Alt+S · Hold Alt while dragging to bypass)
			ui.ButtonBase().Style(
				s.Height(theme.ControlHeight),
				s.PaddingX(theme.Space2),
				s.Background(func() s.Color {
					if st.TimelineSnapSig.Get() {
						return theme.ColorAccentMuted
					}
					return theme.ColorSubtleRest
				}),
				s.BorderWidth(theme.BorderHairline),
				s.BorderColor(func() s.Color {
					if st.TimelineSnapSig.Get() {
						return theme.ColorAccent.Alpha(0.65)
					}
					return s.Transparent
				}),
				s.Radius(theme.RadiusXS),
				s.Align(s.Center),
				s.Gap(4),
				s.Cursor(s.CursorPointer),
				s.Hover(s.Background(theme.ColorControlHover)),
			).Tooltip("Magnetic Snap (Auto-Align to Playhead & Clip Edges · Alt+S · Hold Alt to bypass)").OnClick(func() {
				next := !st.TimelineSnapSig.Peek()
				st.TimelineSnapSig.Set(next)
				if next {
					st.StatusSig.Set("Magnetic Snap: ON")
				} else {
					st.StatusSig.Set("Magnetic Snap: OFF")
				}
			}).Children(func() {
				ui.Text("Snap").Style(
					s.Font(theme.FontSans),
					s.FontSize(theme.TextXS),
					s.FontWeight(theme.WeightMedium),
					s.TextColor(func() s.Color {
						if st.TimelineSnapSig.Get() {
							return theme.ColorAccent
						}
						return theme.ColorTextMuted
					}),
					s.NoWrap(true),
				)
			})

			// Ripple Edit Mode Toggle + Quick Q/W Ripple Cut buttons
			ui.ButtonBase().Style(
				s.Height(theme.ControlHeight),
				s.PaddingX(theme.Space2),
				s.Background(func() s.Color {
					if st.TimelineRippleSig.Get() {
						return theme.ColorAccentMuted
					}
					return theme.ColorSubtleRest
				}),
				s.BorderWidth(theme.BorderHairline),
				s.BorderColor(func() s.Color {
					if st.TimelineRippleSig.Get() {
						return theme.ColorAccent.Alpha(0.65)
					}
					return s.Transparent
				}),
				s.Radius(theme.RadiusXS),
				s.Align(s.Center),
				s.Gap(4),
				s.Cursor(s.CursorPointer),
				s.Hover(s.Background(theme.ColorControlHover)),
			).Tooltip("Ripple Edit Mode · Trimming clip edges shifts downstream clips automatically").OnClick(func() {
				next := !st.TimelineRippleSig.Peek()
				st.TimelineRippleSig.Set(next)
				if next {
					st.StatusSig.Set("Ripple Edit Mode: ON")
				} else {
					st.StatusSig.Set("Ripple Edit Mode: OFF")
				}
			}).Children(func() {
				ui.Text("Ripple").Style(
					s.Font(theme.FontSans),
					s.FontSize(theme.TextXS),
					s.FontWeight(theme.WeightMedium),
					s.TextColor(func() s.Color {
						if st.TimelineRippleSig.Get() {
							return theme.ColorAccent
						}
						return theme.ColorTextMuted
					}),
					s.NoWrap(true),
				)
			})

			components.FluentCommandButton(nil, "Q", components.ButtonSubtle, st.RippleCutLeftAtPlayhead)
			components.FluentCommandButton(nil, "W", components.ButtonSubtle, st.RippleCutRightAtPlayhead)

			ui.Box().Style(s.Width(1), s.Height(16), s.Background(theme.ColorBorder), s.MarginX(theme.Space05))

			// After Effects Graph / Curve Editor Toggle right in the Timeline!
			ui.ButtonBase().Style(
				s.Height(theme.ControlHeight),
				s.PaddingX(theme.Space2+2),
				s.Background(func() s.Color {
					if st.CurveModeSig.Get() {
						return theme.ColorAccentMuted
					}
					return theme.ColorSubtleRest
				}),
				s.Radius(theme.RadiusXS),
				s.Align(s.Center),
				s.Gap(theme.Space1+2),
				s.Cursor(s.CursorPointer),
				s.Hover(s.Background(theme.ColorControlHover)),
			).Tooltip("Toggle Graph / Bezier Curve Editor").OnClick(func() {
				st.CurveModeSig.Update(func(v bool) bool { return !v })
			}).Children(func() {
				ui.Icon(theme.IconSparkle).Style(s.Size(13, 13), s.TextColor(func() s.Color {
					if st.CurveModeSig.Get() {
						return theme.ColorAccent
					}
					return theme.ColorTextSecondary
				}))
				ui.Text(func() string { return st.T("tl.curves") }).Style(
					s.Font(theme.FontSans),
					s.FontSize(theme.TextXS),
					s.FontWeight(theme.WeightMedium),
					s.TextColor(func() s.Color {
						if st.CurveModeSig.Get() {
							return theme.ColorAccent
						}
						return theme.ColorTextSecondary
					}),
					s.NoWrap(true),
				)
			})

			ui.Box().Style(s.Width(1), s.Height(16), s.Background(theme.ColorBorder), s.MarginX(theme.Space05))

			components.FluentIconButton(theme.IconMonitor, st.TPeek("win.preview"), st.PreviewVisSig.Get, func() { st.Manager.ToggleWindow(WinPreview) })
			components.FluentIconButton(theme.IconFolder, "Project", st.MediaVisSig.Get, func() { st.Manager.ToggleWindow(WinMediaBin) })
			components.FluentIconButton(theme.IconSparkle, "Effects", st.EffectsVisSig.Get, func() { st.Manager.ToggleWindow(WinEffects) })
			components.FluentIconButton(theme.IconText, "Typography", st.CharacterVisSig.Get, func() { st.Manager.ToggleWindow(WinCharacter) })
			components.FluentIconButton(theme.IconNodes, st.TPeek("win.patch"), st.PatchVisSig.Get, func() { st.Manager.ToggleWindow(WinPatch) })
			components.FluentIconButton(theme.IconSliders, st.TPeek("win.inspector"), st.InspectorVisSig.Get, func() { st.Manager.ToggleWindow(WinInspector) })

			ui.Box().Style(s.Width(1), s.Height(16), s.Background(theme.ColorBorder), s.MarginX(theme.Space05))

			components.FluentIconButton(theme.IconZoomOut, "Zoom out", nil, func() {
				st.TimelineZoomSig.Update(func(v float32) float32 { return clampF32(v*0.8, 0.8, 18.0) })
			})
			components.FluentIconButton(theme.IconZoomIn, "Zoom in", nil, func() {
				st.TimelineZoomSig.Update(func(v float32) float32 { return clampF32(v*1.25, 0.8, 18.0) })
			})

			ui.Box().Style(s.Width(theme.Space1))

			ui.Dynamic(func() {
				_ = st.ExportRevSig.Get()
				if st.Exporter.Progress().Running {
					components.FluentCommandButton(theme.IconClose, func() string { return st.T("tl.cancel") }, components.ButtonDanger, func() { st.Exporter.Cancel() })
				} else {
					components.FluentCommandButton(theme.IconExport, func() string { return st.T("tl.export") }, components.ButtonAccent, func() { st.Manager.SetVisible(WinExport, true) })
				}
			})
		})
	})
}

// renderTimelineFilterBatchBar provides instant Layer Search/Filter + Multi-layer Batch Modification!
func renderTimelineFilterBatchBar(st *StudioState) {
	filterBtn := func(label, mode string) {
		ui.ButtonBase().Style(
			s.Height(22),
			s.PaddingX(theme.Space2),
			s.Radius(theme.RadiusXS),
			s.Background(func() s.Color {
				if st.TimelineFilterModeSig.Get() == mode {
					return theme.ColorControlHover
				}
				return s.Transparent
			}),
			s.Align(s.Center),
			s.Cursor(s.CursorPointer),
			s.Hover(s.Background(theme.ColorSubtleHover)),
		).OnClick(func() {
			st.TimelineFilterModeSig.Set(mode)
			st.ExpandedRevSig.Update(func(v int) int { return v + 1 })
		}).Children(func() {
			ui.Text(label).Style(
				s.Font(theme.FontSans),
				s.FontSize(theme.TextXS),
				s.TextColor(func() s.Color {
					if st.TimelineFilterModeSig.Get() == mode {
						return theme.ColorAccent
					}
					return theme.ColorTextMuted
				}),
				s.NoWrap(true),
			)
		})
	}

	batchBtn := func(label string, fn func()) {
		ui.ButtonBase().Style(
			s.Height(22),
			s.PaddingX(theme.Space2),
			s.Radius(theme.RadiusXS),
			s.Background(s.Transparent),
			s.Align(s.Center),
			s.Cursor(s.CursorPointer),
			s.Hover(s.Background(theme.ColorControlHover)),
		).OnClick(fn).Children(func() {
			ui.Text(label).Style(
				theme.StyleMonoTabular,
				s.FontSize(10.5),
				s.TextColor(theme.ColorTextSecondary),
				s.NoWrap(true),
			)
		})
	}

	ui.Row().Style(
		s.Width(s.Fill),
		s.Height(30),
		s.PaddingX(theme.Space3),
		s.Background(s.Transparent),
		s.Align(s.Center),
		s.Justify(s.SpaceBetween),
		s.Gap(theme.Space2),
	).Children(func() {
		// Left: Live Filter Input + Category Filter Toggles
		ui.Row().Style(s.Align(s.Center), s.Gap(theme.Space2)).Children(func() {
			ui.Row().Style(
				s.Width(176),
				s.Height(24),
				s.PaddingX(theme.Space2),
				s.Background(theme.ColorControl),
				s.BorderWidth(theme.BorderHairline),
				s.BorderColor(theme.ColorBorder),
				s.Radius(theme.RadiusXS),
				s.Align(s.Center),
				s.Gap(theme.Space1),
			).Children(func() {
				ui.Icon(theme.IconSearch).Style(s.Size(11, 11), s.TextColor(theme.ColorTextMuted))
				ti := ui.TextInput(st.TimelineFilterSig)
				ti.Placeholder(st.TPeek("tl.filter_hint"))
				ti.Style(
					s.Grow(1),
					s.Font(theme.FontSans),
					s.FontSize(theme.TextXS),
					s.TextColor(theme.ColorTextPrimary),
					s.Background(s.Transparent),
					s.BorderWidth(0),
					s.Padding(0),
				)
				ti.OnChange(func() {
					st.ExpandedRevSig.Update(func(v int) int { return v + 1 })
				})
			})

			filterBtn(st.TPeek("tl.filter_all"), "all")
			filterBtn(st.TPeek("tl.filter_anim"), "animated")
			filterBtn(st.TPeek("tl.filter_fx"), "fx")

			ui.Box().Style(s.Width(1), s.Height(14), s.Background(theme.ColorBorder), s.MarginX(2))
			renderFastShapeToolStrip(st)
		})

		// Right: Batch Modify ALL Filtered Layers Simultaneously!
		ui.Row().Style(s.Align(s.Center), s.Gap(theme.Space05)).Children(func() {
			ui.Text(func() string { return st.T("tl.batch") }).Style(s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextMuted), s.PaddingRight(theme.Space1))
			batchBtn("Op -10%", func() { st.BatchModifyFiltered("opacity_delta", -0.10, "") })
			batchBtn("Op +10%", func() { st.BatchModifyFiltered("opacity_delta", 0.10, "") })
			batchBtn("Scale +10%", func() { st.BatchModifyFiltered("scale_delta", 0.10, "") })
			batchBtn(st.TPeek("tl.batch_shift"), func() { st.BatchModifyFiltered("shift_frames", 10, "") })
			batchBtn(st.TPeek("tl.batch_mute"), func() { st.BatchModifyFiltered("mute", 0, "") })
		})
	})
}

func renderExportStrip(done, total int, outPath, errMsg string, finished, running bool, elapsedSec float64) {
	bg := theme.ColorPanel
	msg := fmt.Sprintf("FFmpeg · %d / %d → %s", done, total, outPath)
	msgCol := theme.ColorTextPrimary
	icon := theme.IconExport
	iconCol := theme.ColorAccent

	if errMsg != "" {
		bg = theme.ColorDangerMuted
		msg = fmt.Sprintf("Export failed: %s", errMsg)
		msgCol = theme.ColorDanger
		icon = theme.IconWarning
		iconCol = theme.ColorDanger
	} else if finished && !running {
		msg = fmt.Sprintf("Export complete: %s (%d frames · %.2fs)", outPath, total, elapsedSec)
		iconCol = theme.ColorHealthyLED
	}

	pct := float32(0)
	if total > 0 {
		pct = clampF32(float32(done)/float32(total), 0, 1)
	}

	ui.Row().Style(
		s.Width(s.Fill),
		s.Height(28),
		s.PaddingX(theme.Space3),
		s.Background(bg),
		s.Align(s.Center),
		s.Justify(s.SpaceBetween),
		s.Gap(theme.Space3),
	).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(theme.Space2)).Children(func() {
			ui.Icon(icon).Style(s.Size(13, 13), s.TextColor(iconCol))
			ui.Text(msg).Style(
				s.Font(theme.FontSans),
				s.FontFeatures(theme.FontFeatureTabular),
				s.FontSize(theme.TextXS),
				s.TextColor(msgCol),
				s.NoWrap(true),
			)
		})
		if running {
			bar := ui.Box().Style(
				s.Width(160),
				s.Height(3),
				s.Background(theme.ColorControl),
				s.Radius(theme.RadiusPill),
				s.Overflow(s.Clip),
			)
			bar.Draw(func(p *ui.Painter, r ui.Rect) {
				p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W * pct, H: r.H}, theme.ColorAccent, theme.RadiusPill)
			})
		}
	})
}

func maxTimelineScrollY(st *StudioState, viewH float32) float32 {
	rows := buildAERows(st)
	totalH := float32(0)
	for _, r := range rows {
		totalH += r.h
	}
	avail := viewH - aeRulerTotalH
	if avail < 60 {
		avail = 60
	}
	if totalH <= avail {
		return 0
	}
	return totalH - avail + 24
}

func renderAELayerTable(st *StudioState) {
	col := ui.Column().Style(
		s.Width(aePanelWidth),
		s.Shrink(0),
		s.Height(s.Fill),
		s.Background(s.Transparent),
		s.BorderWidth(0, theme.BorderHairline, 0, 0),
		s.BorderColor(theme.ColorBorder),
		s.Overflow(s.Clip),
	)
	col.OnScroll(func(ev ui.ScrollEvent) bool {
		if ev.DY != 0 {
			maxY := maxTimelineScrollY(st, 220)
			st.TimelineScrollYSig.Update(func(v float32) float32 { return clampF32(v+ev.DY*0.65, 0, maxY) })
			return true
		}
		return false
	})

	col.Children(func() {
		ui.Row().Style(
			s.Width(s.Fill),
			s.Height(aeRulerTotalH),
			s.Shrink(0),
			s.PaddingX(theme.Space2),
			s.BorderWidth(0, 0, theme.BorderHairline, 0),
			s.BorderColor(theme.ColorBorderSubtle),
			s.Align(s.Center),
			s.Justify(s.SpaceBetween),
		).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(theme.Space2)).Children(func() {
				ui.Icon(theme.IconEye).Style(s.Size(12, 12), s.TextColor(theme.ColorTextMuted))
				ui.Icon(theme.IconSolo).Style(s.Size(12, 12), s.TextColor(theme.ColorTextMuted))
				ui.Icon(theme.IconLock).Style(s.Size(12, 12), s.TextColor(theme.ColorTextMuted))
				ui.Text("#").Style(theme.StyleMonoTabular, s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextMuted), s.Width(14))
				ui.Text(func() string { return st.T("tl.layer_name") }).Style(
					s.Font(theme.FontSans),
					s.FontSize(theme.TextXS),
					s.FontWeight(theme.WeightSemi),
					s.TextColor(theme.ColorTextMuted),
				)
			})
			ui.Text(func() string { return st.T("tl.mode") }).Style(
				s.Font(theme.FontSans),
				s.FontSize(theme.TextXS),
				s.FontWeight(theme.WeightSemi),
				s.TextColor(theme.ColorTextMuted),
				s.PaddingRight(theme.Space2),
			)
		})

		// Clipped body synced 1:1 with TimelineScrollYSig (zero overlap & exact horizontal row alignment!)
		ui.Box().Style(
			s.Width(s.Fill),
			s.Grow(1),
			s.Overflow(s.Clip),
		).Children(func() {
			ui.Column().Style(
				s.MarginTop(func() float32 { return -st.TimelineScrollYSig.Get() }),
				s.Width(s.Fill),
			).Children(func() {
				ui.Dynamic(func() {
					_ = st.ExpandedRevSig.Get()
					_ = st.GraphRevSig.Get()
					_ = st.TimelineFilterSig.Get()
					_ = st.TimelineFilterModeSig.Get()
					rows := buildAERows(st)

					ui.Column().Style(s.Width(s.Fill)).Children(func() {
						for _, row := range rows {
							r := row
							if r.node != nil {
								if !r.isProp {
									renderNodeTimelineRow(st, r)
								} else {
									renderNodePropertyRow(st, r)
								}
							} else if !r.isProp {
								renderAELayerRow(st, r)
							} else {
								renderAEPropertyRow(st, r)
							}
						}
					})
				})
			})
		})

		// Bottom spacer matching the AE Time Navigator Bar height on the right
		ui.Row().Style(
			s.Width(s.Fill),
			s.Height(20),
			s.Shrink(0),
			s.PaddingX(theme.Space2),
			s.BorderWidth(theme.BorderHairline, 0, 0, 0),
			s.BorderColor(theme.ColorBorderSubtle),
			s.Align(s.Center),
			s.Justify(s.SpaceBetween),
		).Children(func() {
			ui.Text(func() string { return st.T("tl.navigator") }).Style(
				s.Font(theme.FontSans),
				s.FontSize(10),
				s.TextColor(theme.ColorTextMuted),
				s.NoWrap(true),
			)
			ui.Text(func() string {
				return fmt.Sprintf("%.0f%%", st.TimelineZoomSig.Get()*50)
			}).Style(
				theme.StyleMonoTabular,
				s.FontSize(10),
				s.TextColor(theme.ColorTextMuted),
				s.NoWrap(true),
			)
		})
	})
}

func renderAELayerRow(st *StudioState, row aeRowEntry) {
	layerIdx := row.layerIdx
	st.Project.RLock()
	layer := st.Project.Scene.Layers[layerIdx]
	st.Project.RUnlock()

	labelCol := aeLabelColor(layerIdx)
	isSelected := func() bool {
		if row.clip != nil && st.SelectedClipSig.Get() == row.clip.ID {
			return true
		}
		return st.SelectedLayerSig.Get() == layerIdx
	}

	ui.Column().Style(s.Width(s.Fill), s.Height(aeLayerRowH)).Children(func() {
		// Top cyan insertion line when dragging a layer upward to this slot
		ui.Box().Style(
			s.Width(s.Fill),
			s.Height(2),
			s.Background(func() s.Color {
				_ = st.SelectionRevSig.Get()
				if layerDrag.active && layerDrag.moved && layerDrag.targetIdx == layerIdx && layerDrag.targetIdx < layerDrag.fromIdx {
					return theme.ColorAccent
				}
				return s.Transparent
			}),
		)

		rowBox := ui.Row().Style(
			s.Width(s.Fill),
			s.Grow(1),
			s.PaddingX(theme.Space1+2),
			s.Background(func() s.Color {
				_ = st.SelectionRevSig.Get()
				if row.clip != nil && st.FXDragSig.Get().Active && st.FXDragHoverClipID.Get() == row.clip.ID {
					return theme.ColorAccentMuted
				}
				if layerDrag.active && layerDrag.moved && layerDrag.fromIdx == layerIdx {
					return theme.ColorAccentMuted
				}
				if isSelected() {
					return theme.ColorSubtleHover
				}
				return s.Transparent
			}),
			s.BorderWidth(0, 0, theme.BorderHairline, 0),
			s.BorderColor(func() s.Color {
				_ = st.SelectionRevSig.Get()
				if row.clip != nil && st.FXDragSig.Get().Active && st.FXDragHoverClipID.Get() == row.clip.ID {
					return theme.ColorAccent
				}
				if layerDrag.active && layerDrag.moved && layerDrag.targetIdx == layerIdx && layerDrag.targetIdx > layerDrag.fromIdx {
					return theme.ColorAccent
				}
				return theme.ColorBorderSubtle
			}),
			s.Align(s.Center),
			s.Justify(s.SpaceBetween),
			s.Gap(theme.Space1),
		)
		rowBox.PopoverMenu(func(m *ui.Menu) {
			if row.clip != nil {
				cid := row.clip.ID
				m.Item("Duplicate Layer").OnClick(func() { st.SelectClip(cid); st.DuplicateSelectedClip() })
				m.Item("Pre-compose").OnClick(func() { st.SelectClip(cid); _, _ = st.PreComposeSelected("") })
				m.Separator()
			}
			if layerIdx > 0 {
				m.Item("Move Layer Up").OnClick(func() { st.MoveLayer(layerIdx, layerIdx-1) })
			}
			m.Item("Move Layer Down").OnClick(func() { st.MoveLayer(layerIdx, layerIdx+1) })
			m.Separator()
			m.Item("Delete Layer").OnClick(func() { st.DeleteLayer(layerIdx) })
		})
		rowBox.OnPointer(func(ev ui.PointerEvent) {
			if row.clip != nil && st.FXDragSig.Peek().Active && (ev.Kind == ui.PointerRelease || ev.Kind == ui.PointerPress) {
				st.ApplyFXDragToClip(row.clip.ID)
			}
		})
		rowBox.Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(theme.Space05), s.Grow(1), s.MinWidth(0)).Children(func() {
			smallToggle := func(ic any, tip string, act func() bool, fn func()) {
				b := ui.ButtonBase().Style(
					s.Size(20, 20),
					s.Radius(theme.RadiusXS),
					s.Align(s.Center),
					s.Justify(s.Center),
					s.Cursor(s.CursorPointer),
					s.Hover(s.Background(theme.ColorSubtleHover)),
				).Tooltip(tip).OnClick(fn)
				b.Children(func() {
					col := func() s.Color {
						if act() {
							return theme.ColorAccent
						}
						return theme.ColorTextMuted
					}
					switch v := ic.(type) {
					case *ui.SVG:
						ui.Icon(v).Style(s.Size(12, 12), s.TextColor(col))
					case func() *ui.SVG:
						ui.Icon(v).Style(s.Size(12, 12), s.TextColor(col))
					}
				})
			}

			smallToggle(func() *ui.SVG {
				_ = st.ParamRevSig.Get()
				st.Project.RLock()
				m := st.Project.Scene.Layers[layerIdx].Muted
				st.Project.RUnlock()
				if m {
					return theme.IconEyeOff
				}
				return theme.IconEye
			}, "Visibility", func() bool {
				_ = st.ParamRevSig.Get()
				st.Project.RLock()
				m := st.Project.Scene.Layers[layerIdx].Muted
				st.Project.RUnlock()
				return !m
			}, func() {
				st.Project.Lock()
				st.Project.Scene.Layers[layerIdx].Muted = !st.Project.Scene.Layers[layerIdx].Muted
				st.Project.Unlock()
				st.MarkDirty()
			})

			smallToggle(theme.IconSolo, "Solo", func() bool {
				_ = st.ParamRevSig.Get()
				st.Project.RLock()
				v := st.Project.Scene.Layers[layerIdx].Solo
				st.Project.RUnlock()
				return v
			}, func() {
				st.Project.Lock()
				st.Project.Scene.Layers[layerIdx].Solo = !st.Project.Scene.Layers[layerIdx].Solo
				st.Project.Unlock()
				st.MarkDirty()
			})

			smallToggle(func() *ui.SVG {
				_ = st.ParamRevSig.Get()
				st.Project.RLock()
				lk := st.Project.Scene.Layers[layerIdx].Locked
				st.Project.RUnlock()
				if lk {
					return theme.IconLock
				}
				return theme.IconUnlock
			}, "Lock layer", func() bool {
				_ = st.ParamRevSig.Get()
				st.Project.RLock()
				lk := st.Project.Scene.Layers[layerIdx].Locked
				st.Project.RUnlock()
				return lk
			}, func() {
				st.Project.Lock()
				st.Project.Scene.Layers[layerIdx].Locked = !st.Project.Scene.Layers[layerIdx].Locked
				st.Project.Unlock()
				st.MarkDirty()
			})

			ui.Text(fmt.Sprintf("%d", layerIdx+1)).Style(
				theme.StyleMonoTabular,
				s.Width(14),
				s.FontSize(theme.TextXS),
				s.TextColor(theme.ColorTextMuted),
				s.TextAlign(s.Center),
			)

			ui.Box().Style(s.Size(9, 9), s.Background(labelCol), s.Radius(2))

			ui.ButtonBase().Style(
				s.Size(18, 18),
				s.Radius(theme.RadiusXS),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Cursor(s.CursorPointer),
				s.Hover(s.Background(theme.ColorSubtleHover)),
			).OnClick(func() {
				st.ToggleLayerExpanded(layerIdx)
			}).Children(func() {
				ui.Icon(func() *ui.SVG {
					_ = st.ExpandedRevSig.Get()
					if st.ExpandedLayers[layerIdx] {
						return theme.IconChevronDown
					}
					return theme.IconChevronRight
				}).Style(s.Size(11, 11), s.TextColor(theme.ColorTextSecondary))
			})

			nameDrag := ui.Row().Style(
				s.Grow(1),
				s.MinWidth(0),
				s.Height(24),
				s.PaddingLeft(2),
				s.Align(s.Center),
				s.Justify(s.Start),
				s.Cursor(s.CursorGrab),
			).Tooltip("Click to select · Drag vertically to reorder layer")
			nameDrag.OnPointer(func(ev ui.PointerEvent) {
				switch ev.Kind {
				case ui.PointerPress:
					if ev.Button != 0 {
						return
					}
					st.SelectedLayerSig.Set(layerIdx)
					if row.clip != nil {
						st.SelectClip(row.clip.ID)
					} else {
						st.SelectedClipSig.Set("")
						st.SelectedClips = map[string]bool{}
					}
					layerDrag.active = true
					layerDrag.fromIdx = layerIdx
					layerDrag.targetIdx = layerIdx
					layerDrag.startY = ev.Window.Y
					layerDrag.moved = false
				case ui.PointerMove:
					if !layerDrag.active || layerDrag.fromIdx != layerIdx {
						return
					}
					dy := ev.Window.Y - layerDrag.startY
					if !layerDrag.moved && math.Abs(float64(dy)) > 5 {
						layerDrag.moved = true
					}
					if layerDrag.moved {
						st.Project.RLock()
						maxIdx := len(st.Project.Scene.Layers) - 1
						st.Project.RUnlock()
						target := layerDrag.fromIdx + int(math.Round(float64(dy)/float64(aeLayerRowH)))
						if target < 0 {
							target = 0
						}
						if target > maxIdx {
							target = maxIdx
						}
						if target != layerDrag.targetIdx {
							layerDrag.targetIdx = target
							st.SelectionRevSig.Update(func(v int) int { return v + 1 })
						}
					}
				case ui.PointerRelease, ui.PointerCancel:
					if layerDrag.active && layerDrag.fromIdx == layerIdx {
						from, to, moved := layerDrag.fromIdx, layerDrag.targetIdx, layerDrag.moved
						layerDrag.active = false
						layerDrag.moved = false
						if moved && to != from {
							st.MoveLayer(from, to)
						} else {
							st.SelectionRevSig.Update(func(v int) int { return v + 1 })
						}
					}
				}
			})
			nameDrag.Children(func() {
				ui.Text(layer.Name).Style(
					s.Font(theme.FontSans),
					s.FontSize(theme.TextSM),
					s.FontWeight(func() s.Weight {
						if isSelected() {
							return theme.WeightSemi
						}
						return theme.WeightRegular
					}),
					s.TextColor(theme.ColorTextPrimary),
					s.NoWrap(true),
				)
			})
		})

		if row.clip != nil {
			cl := row.clip
			ui.Row().Style(s.Align(s.Center), s.Gap(2)).Children(func() {
				// Per-layer independent 3D toggle cube (2.5D/3D spatial mode!)
				ui.ButtonBase().Style(
					s.Size(20, 20), s.Radius(theme.RadiusXS), s.Align(s.Center), s.Justify(s.Center),
					s.Cursor(s.CursorPointer), s.Hover(s.Background(theme.ColorSubtleHover)),
				).Tooltip("Toggle 3D Layer").OnClick(func() { st.ToggleClip3D(cl.ID) }).Children(func() {
					ui.Icon(theme.IconCube3D).Style(s.Size(11, 11), s.TextColor(func() s.Color {
						_ = st.ParamRevSig.Get()
						if cl.Is3D {
							return theme.ColorAccent
						}
						return theme.ColorTextMuted
					}))
				})

				ui.ButtonBase().Style(
					s.Width(52),
					s.Height(20),
					s.PaddingX(theme.Space1),
					s.Radius(theme.RadiusXS),
					s.Align(s.Center),
					s.Justify(s.End),
					s.Cursor(s.CursorPointer),
					s.Hover(s.Background(theme.ColorSubtleHover)),
				).Tooltip("Cycle Blend Mode").OnClick(func() {
					modes := []engine.BlendMode{engine.BlendNormal, engine.BlendAdd, engine.BlendScreen, engine.BlendMultiply}
					next := engine.BlendNormal
					for i, m := range modes {
						if m == cl.Blend {
							next = modes[(i+1)%len(modes)]
							break
						}
					}
					st.Project.Lock()
					cl.Blend = next
					st.Project.Unlock()
					st.MarkDirty()
				}).Children(func() {
					ui.Text(func() string {
						_ = st.ParamRevSig.Get()
						return blendLabel(cl.Blend)
					}).Style(
						s.Font(theme.FontSans),
						s.FontSize(theme.TextXS),
						s.TextColor(theme.ColorTextSecondary),
						s.NoWrap(true),
					)
				})
			})
		}
		})
	})
}

// renderAEPropertyRow renders an indented After Effects property sub-row with:
// - Stopwatch keyframe toggle
// - Click property label to focus it in the Curve Editor
// - DIRECT INLINE SCRUBBABLE VALUE (Drag / Shift+Drag fine / Alt+Click reset) right inside Timeline!
func renderAEPropertyRow(st *StudioState, row aeRowEntry) {
	cl := row.clip
	p := row.param
	if cl == nil || p == nil {
		return
	}

	var dragging bool
	var startX float32
	var origVal float64
	dragActiveSig := ui.NewSignal(false)
	dragValSig := ui.NewSignal(0.0)

	curveKey := p.Key
	if row.effectID != "" {
		curveKey = row.effectID + ":" + p.Key
	} else if row.maskID != "" {
		curveKey = row.maskID + ":" + p.Key
	}
	isCurveTarget := func() bool {
		return st.SelectedClipSig.Get() == cl.ID && st.CurveParamKeySig.Get() == curveKey
	}

	ui.Row().Style(
		s.Width(s.Fill),
		s.Height(aePropRowH),
		s.Padding(0, theme.Space2, 0, 74),
		s.Background(func() s.Color {
			if isCurveTarget() && st.CurveModeSig.Get() {
				return theme.ColorAccentMuted
			}
			return s.RGBA(0, 0, 0, 0.14)
		}),
		s.BorderWidth(0, 0, theme.BorderHairline, 0),
		s.BorderColor(theme.ColorBorderSubtle),
		s.Align(s.Center),
		s.Justify(s.SpaceBetween),
		s.Gap(theme.Space2),
	).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(theme.Space1+2), s.Grow(1), s.MinWidth(0)).Children(func() {
			// Stopwatch keyframe toggle (works for Transform, Stacked Effects & Stacked Masks!)
			ui.ButtonBase().Style(
				s.Size(18, 18),
				s.Radius(theme.RadiusXS),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Cursor(s.CursorPointer),
				s.Hover(s.Background(theme.ColorSubtleHover)),
			).Tooltip(st.TPeek("tl.kf_toggle")).OnClick(func() {
				switch {
				case row.effectID != "":
					st.ToggleClipEffectParamKeyframe(cl.ID, row.effectID, p.Key)
				case row.maskID != "":
					st.ToggleClipMaskParamKeyframe(cl.ID, row.maskID, p.Key)
				default:
					st.ToggleKeyframe(cl.ID, p.Key, st.FrameSig.Peek())
				}
			}).Children(func() {
				ui.Icon(theme.IconStopwatch).Style(
					s.Size(12, 12),
					s.TextColor(func() s.Color {
						_ = st.ParamRevSig.Get()
						if len(p.Keyframes) > 0 {
							return theme.ColorAccent
						}
						return theme.ColorTextMuted
					}),
				)
			})

			// Click property name to select it for the Curve Editor!
			ui.ButtonBase().Style(
				s.Grow(1),
				s.MinWidth(0),
				s.Height(20),
				s.Align(s.Center),
				s.Justify(s.Start),
				s.Cursor(s.CursorPointer),
			).OnClick(func() {
				st.SelectClip(cl.ID)
				st.CurveParamKeySig.Set(curveKey)
				if row.maskID != "" {
					st.SelectedMaskID.Set(row.maskID)
				}
			}).Children(func() {
				dispLabel := row.labelPrefix + p.Label
				is3DParam := row.effectID == "" && row.maskID == "" && cl.Is3D && (p.Key == "pos_z" || p.Key == "rot_x" || p.Key == "rot_y" || p.Key == "rotation")
				if row.effectID == "" && row.maskID == "" && cl.Is3D && p.Key == "rotation" {
					dispLabel = "Rotation Z"
				}
				ui.Text(dispLabel).Style(
					s.Font(theme.FontSans),
					s.FontSize(theme.TextXS),
					s.TextColor(func() s.Color {
						if row.effectID != "" {
							return theme.ColorAccent
						}
						if row.maskID != "" {
							return theme.ColorSocketRGBA
						}
						if is3DParam {
							return s.Hex("#38BDF8")
						}
						return theme.ColorTextSecondary
					}),
					s.NoWrap(true),
				)
			})
		})

		// DIRECT INLINE SCRUBBABLE VALUE right inside Timeline!
		scrub := ui.Box().Style(
			s.Width(68),
			s.Height(20),
			s.PaddingX(theme.Space1+2),
			s.Radius(theme.RadiusXS),
			s.Align(s.Center),
			s.Justify(s.End),
			s.Cursor(s.CursorResizeEW),
			s.Hover(s.Background(theme.ColorControlHover)),
		).Tooltip("Drag inline to adjust · Shift fine · Alt+Click reset")

		scrub.OnPointer(func(ev ui.PointerEvent) {
			step := p.Step
			if step <= 0 {
				step = 0.01
			}
			switch ev.Kind {
			case ui.PointerPress:
				if ev.Button != 0 {
					return
				}
				st.SelectClip(cl.ID)
				st.CurveParamKeySig.Set(p.Key)
				if ev.Mods&ui.Alt != 0 {
					setClipParamAtPlayhead(st, cl, p, p.Default)
					return
				}
				st.BeginInteractiveDrag()
				dragging = true
				startX = ev.Window.X
				origVal = engine.EvalParam(p, st.FrameSig.Peek()-cl.StartFrame)
				dragValSig.Set(origVal)
				dragActiveSig.Set(true)
			case ui.PointerMove:
				if !dragging {
					return
				}
				scale := step * 0.5
				if ev.Mods&ui.Shift != 0 {
					scale = step * 0.05
				}
				next := origVal + float64(ev.Window.X-startX)*scale
				if p.Max > p.Min {
					if next < p.Min {
						next = p.Min
					} else if next > p.Max {
						next = p.Max
					}
				}
				if step >= 1 {
					next = math.Round(next/step) * step
				}
				dragValSig.Set(next)
				st.Project.Lock()
				writeClipParamLocked(p, max(0, st.FrameSig.Peek()-cl.StartFrame), next)
				st.Project.Unlock()
				st.MarkInteractiveDirty()
			case ui.PointerRelease, ui.PointerCancel:
				if dragging {
					dragging = false
					dragActiveSig.Set(false)
					st.EndInteractiveDrag()
				}
			}
		})

		scrub.Children(func() {
			ui.Text(func() string {
				var v float64
				if dragActiveSig.Get() {
					v = dragValSig.Get()
				} else {
					f := st.FrameSig.Get()
					_ = st.ParamRevSig.Get()
					v = engine.EvalParam(p, f-cl.StartFrame)
				}
				if p.Step >= 1 {
					return fmt.Sprintf("%.0f%s", v, p.Unit)
				}
				return fmt.Sprintf("%.2f%s", v, p.Unit)
			}).Style(
				theme.StyleMonoTabular,
				s.FontSize(theme.TextXS),
				s.TextColor(func() s.Color {
					if dragActiveSig.Get() {
						return theme.ColorAccent
					}
					_ = st.ParamRevSig.Get()
					if len(p.Keyframes) > 0 {
						return theme.ColorAccent
					}
					return theme.ColorTextPrimary
				}),
				s.NoWrap(true),
			)
		})
	})
}

// writeClipParamLocked updates p.Value and inserts/updates a keyframe at localFrame if animated (caller holds Project.Lock).
func writeClipParamLocked(p *engine.ParamSpec, localFrame int, nextVal float64) {
	if p == nil {
		return
	}
	if localFrame < 0 {
		localFrame = 0
	}
	p.Value = nextVal
	if len(p.Keyframes) > 0 {
		updated := false
		for ki := range p.Keyframes {
			if p.Keyframes[ki].Frame == localFrame {
				p.Keyframes[ki].Value = nextVal
				updated = true
				break
			}
		}
		if !updated {
			p.Keyframes = append(p.Keyframes, engine.Keyframe{
				Frame:  localFrame,
				Value:  nextVal,
				Easing: engine.EasingEaseInOut,
			})
			sort.Slice(p.Keyframes, func(i, j int) bool { return p.Keyframes[i].Frame < p.Keyframes[j].Frame })
		}
	}
}

func setClipParamAtPlayhead(st *StudioState, cl *engine.Clip, p *engine.ParamSpec, nextVal float64) {
	st.Project.Lock()
	writeClipParamLocked(p, max(0, st.FrameSig.Peek()-cl.StartFrame), nextVal)
	st.Project.Unlock()
	st.MarkDirty()
}

// renderNodeTimelineRow renders a pure Patch Operator Node row in Timeline so Node parameters
// can be twirled open, keyframed, and curve-edited right alongside Layers!
func renderNodeTimelineRow(st *StudioState, row aeRowEntry) {
	nd := row.node
	if nd == nil {
		return
	}
	isSelected := func() bool { return st.InspectNodeOnlySig.Get() == nd.ID }

	ui.Row().Style(
		s.Width(s.Fill),
		s.Height(aeLayerRowH),
		s.PaddingX(theme.Space2),
		s.Background(func() s.Color {
			if isSelected() {
				return theme.ColorSubtleHover
			}
			return s.RGBA(40, 90, 107, 0.14)
		}),
		s.BorderWidth(0, 0, theme.BorderHairline, 0),
		s.BorderColor(theme.ColorBorderSubtle),
		s.Align(s.Center),
		s.Justify(s.SpaceBetween),
		s.Gap(theme.Space1),
	).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(theme.Space1), s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Icon(theme.IconNodes).Style(s.Size(12, 12), s.TextColor(theme.ColorSocketVector))
			ui.ButtonBase().Style(
				s.Size(18, 18), s.Radius(theme.RadiusXS), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
				s.Hover(s.Background(theme.ColorSubtleHover)),
			).OnClick(func() {
				st.ToggleLayerExpanded(row.layerIdx)
			}).Children(func() {
				ui.Icon(func() *ui.SVG {
					_ = st.ExpandedRevSig.Get()
					if st.ExpandedLayers[row.layerIdx] {
						return theme.IconChevronDown
					}
					return theme.IconChevronRight
				}).Style(s.Size(11, 11), s.TextColor(theme.ColorTextSecondary))
			})
			ui.ButtonBase().Style(
				s.Grow(1), s.MinWidth(0), s.Height(24), s.Align(s.Center), s.Justify(s.Start), s.Cursor(s.CursorPointer),
			).OnClick(func() {
				st.SelectNode(nd.ID)
			}).Children(func() {
				ui.Text(nd.Title).Style(s.Font(theme.FontSans), s.FontSize(theme.TextSM), s.TextColor(theme.ColorTextPrimary), s.NoWrap(true))
			})
		})
		ui.Text("NODE").Style(theme.StyleMonoTabular, s.FontSize(10), s.TextColor(theme.ColorSocketVector))
	})
}

func renderNodePropertyRow(st *StudioState, row aeRowEntry) {
	nd := row.node
	p := row.param
	if nd == nil || p == nil {
		return
	}
	var dragging bool
	var startX float32
	var origVal float64
	dragActiveSig := ui.NewSignal(false)
	dragValSig := ui.NewSignal(0.0)

	ui.Row().Style(
		s.Width(s.Fill),
		s.Height(aePropRowH),
		s.Padding(0, theme.Space2, 0, 56),
		s.Background(s.RGBA(0, 0, 0, 0.14)),
		s.BorderWidth(0, 0, theme.BorderHairline, 0),
		s.BorderColor(theme.ColorBorderSubtle),
		s.Align(s.Center),
		s.Justify(s.SpaceBetween),
		s.Gap(theme.Space2),
	).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(theme.Space1+2), s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.ButtonBase().Style(
				s.Size(18, 18), s.Radius(theme.RadiusXS), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
				s.Hover(s.Background(theme.ColorSubtleHover)),
			).Tooltip("Toggle Keyframe").OnClick(func() {
				st.ToggleNodeKeyframe(nd.ID, p.Key, st.FrameSig.Peek())
			}).Children(func() {
				ui.Icon(theme.IconStopwatch).Style(
					s.Size(12, 12),
					s.TextColor(func() s.Color {
						_ = st.ParamRevSig.Get()
						if len(p.Keyframes) > 0 {
							return theme.ColorAccent
						}
						return theme.ColorTextMuted
					}),
				)
			})
			ui.ButtonBase().Style(
				s.Grow(1), s.MinWidth(0), s.Height(20), s.Align(s.Center), s.Justify(s.Start), s.Cursor(s.CursorPointer),
			).OnClick(func() {
				st.SelectNode(nd.ID)
				st.CurveParamKeySig.Set(p.Key)
			}).Children(func() {
				ui.Text(p.Label).Style(s.Font(theme.FontSans), s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextSecondary), s.NoWrap(true))
			})
		})

		scrub := ui.Box().Style(
			s.Width(68), s.Height(20), s.PaddingX(theme.Space1+2), s.Radius(theme.RadiusXS),
			s.Align(s.Center), s.Justify(s.End), s.Cursor(s.CursorResizeEW), s.Hover(s.Background(theme.ColorControlHover)),
		)
		scrub.OnPointer(func(ev ui.PointerEvent) {
			step := p.Step
			if step <= 0 {
				step = 0.01
			}
			switch ev.Kind {
			case ui.PointerPress:
				if ev.Button != 0 {
					return
				}
				st.SelectNode(nd.ID)
				st.CurveParamKeySig.Set(p.Key)
				st.BeginInteractiveDrag()
				dragging = true
				startX = ev.Window.X
				origVal = engine.EvalParam(p, st.FrameSig.Peek())
				dragValSig.Set(origVal)
				dragActiveSig.Set(true)
			case ui.PointerMove:
				if !dragging {
					return
				}
				scale := step * 0.5
				if ev.Mods&ui.Shift != 0 {
					scale = step * 0.05
				}
				next := origVal + float64(ev.Window.X-startX)*scale
				if p.Max > p.Min {
					next = math.Max(p.Min, math.Min(p.Max, next))
				}
				if step >= 1 {
					next = math.Round(next/step) * step
				}
				dragValSig.Set(next)
				st.SetNodeParamAtFrame(p, next, true)
			case ui.PointerRelease, ui.PointerCancel:
				if dragging {
					dragging = false
					dragActiveSig.Set(false)
					st.EndInteractiveDrag()
				}
			}
		})
		scrub.Children(func() {
			ui.Text(func() string {
				var v float64
				if dragActiveSig.Get() {
					v = dragValSig.Get()
				} else {
					f := st.FrameSig.Get()
					_ = st.ParamRevSig.Get()
					v = engine.EvalParam(p, f)
				}
				if p.Step >= 1 {
					return fmt.Sprintf("%.0f%s", v, p.Unit)
				}
				return fmt.Sprintf("%.2f%s", v, p.Unit)
			}).Style(
				theme.StyleMonoTabular, s.FontSize(theme.TextXS),
				s.TextColor(func() s.Color {
					if dragActiveSig.Get() {
						return theme.ColorAccent
					}
					_ = st.ParamRevSig.Get()
					if len(p.Keyframes) > 0 {
						return theme.ColorAccent
					}
					return theme.ColorTextPrimary
				}),
				s.NoWrap(true),
			)
		})
	})
}

func activeCurveClipAndParam(st *StudioState) (*engine.Clip, *engine.ParamSpec) {
	st.Project.RLock()
	defer st.Project.RUnlock()
	// Support Curve Editor for pure Patch Operator Nodes too!
	if nid := st.InspectNodeOnlySig.Peek(); nid != "" && st.Project.Scene != nil && st.Project.Scene.Graph != nil {
		if nd := st.Project.Scene.Graph.NodeByID(nid); nd != nil && len(nd.Params) > 0 {
			p := nd.Param(st.CurveParamKeySig.Peek())
			if p == nil {
				p = &nd.Params[0]
			}
			// Synthetic clip wrapper at StartFrame 0 so Curve Editor plots Node keyframes cleanly!
			return &engine.Clip{ID: nd.ID, Name: nd.Title, StartFrame: 0, Duration: st.Project.DurationFrames}, p
		}
	}
	cl := st.Project.ClipByID(st.SelectedClipSig.Peek())
	if cl == nil && len(st.Project.Scene.Clips) > 0 {
		cl = st.Project.Scene.Clips[0]
	}
	if cl == nil {
		return nil, nil
	}
	p := cl.Param(st.CurveParamKeySig.Peek())
	if p == nil && len(cl.Params) > 0 {
		p = &cl.Params[0]
	}
	return cl, p
}

func applyCurveEasing(st *StudioState, ease engine.EasingType) {
	cl, p := activeCurveClipAndParam(st)
	if cl == nil || p == nil || len(p.Keyframes) == 0 {
		return
	}
	idx := curveDrag.selected
	if idx < 0 || idx >= len(p.Keyframes) {
		idx = 0
	}
	st.Project.Lock()
	p.Keyframes[idx].Easing = ease
	if ease == engine.EasingEaseInOut {
		p.Keyframes[idx].Bezier = engine.CubicBezier{X1: 0.42, Y1: 0, X2: 0.58, Y2: 1}
	} else if ease == engine.EasingEaseIn {
		p.Keyframes[idx].Bezier = engine.CubicBezier{X1: 0.42, Y1: 0, X2: 1, Y2: 1}
	} else if ease == engine.EasingEaseOut {
		p.Keyframes[idx].Bezier = engine.CubicBezier{X1: 0, Y1: 0, X2: 0.58, Y2: 1}
	}
	st.Project.Unlock()
	st.StatusSig.Set("Curve easing set to " + string(ease))
	st.MarkDirty()
}

// renderAECurveEditor renders a live interactive After Effects Value & Cubic Bezier Curve Editor
// directly inside the Timeline! Drag keyframes in time/value, drag Bezier tangent handles, or click F9 Easy Ease.
func renderAECurveEditor(st *StudioState) {
	ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Overflow(s.Clip)).Children(func() {
		// Curve Editor Easing Preset Header
		ui.Row().Style(
			s.Width(s.Fill),
			s.Height(aeRulerTotalH),
			s.PaddingX(theme.Space3),
			s.BorderWidth(0, 0, theme.BorderHairline, 0),
			s.BorderColor(theme.ColorBorderSubtle),
			s.Align(s.Center),
			s.Justify(s.SpaceBetween),
		).Children(func() {
			ui.Text(func() string {
				_ = st.SelectedClipSig.Get()
				_ = st.CurveParamKeySig.Get()
				cl, p := activeCurveClipAndParam(st)
				if cl == nil || p == nil {
					return "Graph Editor"
				}
				return fmt.Sprintf("%s · %s → %s", st.T("tl.curve_editor"), cl.Name, p.Label)
			}).Style(
				s.Font(theme.FontSans),
				s.FontSize(theme.TextXS),
				s.FontWeight(theme.WeightSemi),
				s.TextColor(theme.ColorAccent),
			)

			ui.Row().Style(s.Align(s.Center), s.Gap(theme.Space1)).Children(func() {
				easeBtn := func(lbl string, e engine.EasingType) {
					components.FluentCommandButton(nil, lbl, components.ButtonSubtle, func() {
						applyCurveEasing(st, e)
					})
				}
				easeBtn("Linear", engine.EasingLinear)
				easeBtn("Ease In", engine.EasingEaseIn)
				easeBtn("Ease Out", engine.EasingEaseOut)
				easeBtn("Easy Ease (F9)", engine.EasingEaseInOut)
				easeBtn("Hold", engine.EasingHold)
			})
		})

		// Interactive Curve Canvas
		graph := ui.Box().Style(theme.StyleFill, s.Grow(1), s.Overflow(s.Clip))

		var lastRect ui.Rect
		valRange := func(p *engine.ParamSpec) (float64, float64) {
			lo, hi := p.Min, p.Max
			if hi <= lo {
				lo, hi = -1, 1
			}
			for _, kf := range p.Keyframes {
				if kf.Value < lo {
					lo = kf.Value
				}
				if kf.Value > hi {
					hi = kf.Value
				}
			}
			pad := (hi - lo) * 0.12
			return lo - pad, hi + pad
		}

		frameToX := func(frame int, r ui.Rect) float32 {
			return r.X + float32(frame)*st.TimelineZoomSig.Peek() - st.TimelinePanSig.Peek()
		}
		xToFrame := func(localX float32) int {
			zoom := st.TimelineZoomSig.Peek()
			if zoom <= 0 {
				zoom = 1
			}
			return max(0, int(math.Round(float64((localX+st.TimelinePanSig.Peek())/zoom))))
		}
		valToY := func(val, lo, hi float64, r ui.Rect) float32 {
			t := (val - lo) / (hi - lo)
			return r.Y + r.H - 18 - float32(t)*(r.H-36)
		}
		yToVal := func(localY float32, lo, hi float64, r ui.Rect) float64 {
			t := float64((r.H - 18 - localY) / max(1, r.H-36))
			return lo + t*(hi-lo)
		}

		graph.OnPointer(func(ev ui.PointerEvent) {
			cl, p := activeCurveClipAndParam(st)
			if cl == nil || p == nil {
				return
			}
			r := ui.Rect{X: 0, Y: 0, W: lastRect.W, H: lastRect.H}
			if r.W <= 0 {
				r.W, r.H = 600, 200
			}
			lo, hi := valRange(p)

			switch ev.Kind {
			case ui.PointerPress:
				if ev.Button != 0 {
					return
				}
				// Hit-test Bezier handles first, then keyframe nodes.
				st.Project.RLock()
				for i := 0; i < len(p.Keyframes)-1; i++ {
					k0, k1 := p.Keyframes[i], p.Keyframes[i+1]
					x0 := frameToX(cl.StartFrame+k0.Frame, r)
					y0 := valToY(k0.Value, lo, hi, r)
					x1 := frameToX(cl.StartFrame+k1.Frame, r)
					y1 := valToY(k1.Value, lo, hi, r)
					b := effectiveBezier(k0)
					hx1 := x0 + float32(b.X1)*(x1-x0)
					hy1 := y0 + float32(b.Y1)*(y1-y0)
					hx2 := x0 + float32(b.X2)*(x1-x0)
					hy2 := y0 + float32(b.Y2)*(y1-y0)
					if math.Hypot(float64(ev.X-hx1), float64(ev.Y-hy1)) <= 9 {
						curveDrag = curveDragState(curveDragOutHandle, i)
						st.Project.RUnlock()
						return
					}
					if math.Hypot(float64(ev.X-hx2), float64(ev.Y-hy2)) <= 9 {
						curveDrag = curveDragState(curveDragInHandle, i)
						st.Project.RUnlock()
						return
					}
				}
				for i, kf := range p.Keyframes {
					kx := frameToX(cl.StartFrame+kf.Frame, r)
					ky := valToY(kf.Value, lo, hi, r)
					if math.Hypot(float64(ev.X-kx), float64(ev.Y-ky)) <= 10 {
						curveDrag = curveDragState(curveDragKey, i)
						st.Project.RUnlock()
						return
					}
				}
				st.Project.RUnlock()

				// Double-click empty curve area adds a new keyframe right there!
				if ev.Clicks >= 2 {
					gf := xToFrame(ev.X)
					nv := yToVal(ev.Y, lo, hi, r)
					_ = st.SetKeyframe(cl.ID, p.Key, max(0, gf-cl.StartFrame), nv, engine.EasingEaseInOut)
					return
				}
				st.PlayingSig.Set(false)
				st.SeekFrame(xToFrame(ev.X))

			case ui.PointerMove:
				if curveDrag.kind == curveDragNone {
					return
				}
				st.Project.Lock()
				if curveDrag.kfIdx >= 0 && curveDrag.kfIdx < len(p.Keyframes) {
					switch curveDrag.kind {
					case curveDragKey:
						lf := max(0, xToFrame(ev.X)-cl.StartFrame)
						nv := yToVal(ev.Y, lo, hi, r)
						if p.Max > p.Min {
							nv = math.Max(p.Min, math.Min(p.Max, nv))
						}
						p.Keyframes[curveDrag.kfIdx].Frame = lf
						p.Keyframes[curveDrag.kfIdx].Value = nv
					case curveDragOutHandle, curveDragInHandle:
						if curveDrag.kfIdx+1 < len(p.Keyframes) {
							k0, k1 := &p.Keyframes[curveDrag.kfIdx], p.Keyframes[curveDrag.kfIdx+1]
							x0 := frameToX(cl.StartFrame+k0.Frame, r)
							y0 := valToY(k0.Value, lo, hi, r)
							x1 := frameToX(cl.StartFrame+k1.Frame, r)
							y1 := valToY(k1.Value, lo, hi, r)
							if k0.Easing != engine.EasingBezier {
								k0.Bezier = effectiveBezier(*k0)
								k0.Easing = engine.EasingBezier
							}
							dx := float64(x1 - x0)
							dy := float64(y1 - y0)
							if math.Abs(dx) > 4 {
								nx := math.Max(0.02, math.Min(0.98, float64(ev.X-x0)/dx))
								ny := 0.5
								if math.Abs(dy) > 2 {
									ny = math.Max(-0.5, math.Min(1.5, float64(ev.Y-y0)/dy))
								}
								if curveDrag.kind == curveDragOutHandle {
									k0.Bezier.X1, k0.Bezier.Y1 = nx, ny
								} else {
									k0.Bezier.X2, k0.Bezier.Y2 = nx, ny
								}
							}
						}
					}
				}
				st.Project.Unlock()
				st.MarkDirty()

			case ui.PointerRelease, ui.PointerCancel:
				curveDrag.kind = curveDragNone
			}
		})

		axisStyle := s.Of(theme.StyleMonoTabular, s.FontSize(10))

		graph.Draw(func(p *ui.Painter, r ui.Rect) {
			lastRect = r
			cl, prm := activeCurveClipAndParam(st)
			if cl == nil || prm == nil {
				return
			}
			lo, hi := valRange(prm)

			// Horizontal value gridlines
			for step := 0; step <= 4; step++ {
				frac := float64(step) / 4.0
				v := lo + (hi-lo)*frac
				y := valToY(v, lo, hi, r)
				p.Line(r.X, y, r.X+r.W, y, 1, theme.ColorBorderSubtle)
				lbl := p.ShapeText(fmt.Sprintf("%.2f", v), axisStyle, 52)
				p.Text(lbl, r.X+6, y-12, theme.ColorTextMuted)
			}

			// Plot evaluated curve continuously at 2px resolution!
			st.Project.RLock()
			var curvePath ui.Path
			started := false
			for sx := float32(0); sx <= r.W; sx += 2 {
				gf := xToFrame(sx)
				v := engine.EvalParam(prm, gf-cl.StartFrame)
				py := valToY(v, lo, hi, r)
				if !started {
					curvePath.MoveTo(r.X+sx, py)
					started = true
				} else {
					curvePath.LineTo(r.X+sx, py)
				}
			}
			p.StrokePath(&curvePath, 2.0, theme.ColorAccent)

			// Draw Bezier tangent levers & draggable keyframe points
			for i := 0; i < len(prm.Keyframes)-1; i++ {
				k0, k1 := prm.Keyframes[i], prm.Keyframes[i+1]
				if k0.Easing == engine.EasingHold {
					continue
				}
				x0 := frameToX(cl.StartFrame+k0.Frame, r)
				y0 := valToY(k0.Value, lo, hi, r)
				x1 := frameToX(cl.StartFrame+k1.Frame, r)
				y1 := valToY(k1.Value, lo, hi, r)
				b := effectiveBezier(k0)
				hx1 := x0 + float32(b.X1)*(x1-x0)
				hy1 := y0 + float32(b.Y1)*(y1-y0)
				hx2 := x0 + float32(b.X2)*(x1-x0)
				hy2 := y0 + float32(b.Y2)*(y1-y0)

				handleCol := theme.ColorSocketRGBA
				// NOTE: MyGo Painter.Line only paints horizontal/vertical lines, so use StrokePath for true diagonal tangent levers!
				var t1, t2 ui.Path
				t1.MoveTo(x0, y0)
				t1.LineTo(hx1, hy1)
				p.StrokePath(&t1, 1.5, handleCol.Alpha(0.85))
				t2.MoveTo(x1, y1)
				t2.LineTo(hx2, hy2)
				p.StrokePath(&t2, 1.5, handleCol.Alpha(0.85))

				h1Rect := ui.Rect{X: hx1 - 4.5, Y: hy1 - 4.5, W: 9, H: 9}
				h2Rect := ui.Rect{X: hx2 - 4.5, Y: hy2 - 4.5, W: 9, H: 9}
				p.Fill(h1Rect, handleCol, theme.RadiusPill)
				p.Border(h1Rect, s.RGBA(20, 20, 22, 0.85), 1, theme.RadiusPill)
				p.Fill(h2Rect, handleCol, theme.RadiusPill)
				p.Border(h2Rect, s.RGBA(20, 20, 22, 0.85), 1, theme.RadiusPill)
			}

			for i, kf := range prm.Keyframes {
				kx := frameToX(cl.StartFrame+kf.Frame, r)
				ky := valToY(kf.Value, lo, hi, r)
				col := theme.ColorTextPrimary
				if i == curveDrag.selected {
					col = theme.ColorAccent
				}
				var kd ui.Path
				kd.MoveTo(kx, ky-6)
				kd.LineTo(kx+6, ky)
				kd.LineTo(kx, ky+6)
				kd.LineTo(kx-6, ky)
				kd.Close()
				p.FillPath(&kd, col)
			}
			st.Project.RUnlock()

			// Current playhead vertical line
			px := frameToX(st.FrameSig.Peek(), r)
			if px >= r.X && px <= r.X+r.W {
				p.Line(px, r.Y, px, r.Y+r.H, theme.PlayheadWidth, theme.ColorAccent)
			}
		})

		ui.Effect(func() {
			_ = st.FrameSig.Get()
			_ = st.SelectedClipSig.Get()
			_ = st.CurveParamKeySig.Get()
			_ = st.TimelineZoomSig.Get()
			_ = st.TimelinePanSig.Get()
			_ = st.ParamRevSig.Get()
			graph.Repaint()
		})
	})
}

func curveDragState(k curveDragKind, idx int) struct {
	kind     curveDragKind
	kfIdx    int
	selected int
} {
	return struct {
		kind     curveDragKind
		kfIdx    int
		selected int
	}{kind: k, kfIdx: idx, selected: idx}
}

func effectiveBezier(kf engine.Keyframe) engine.CubicBezier {
	switch kf.Easing {
	case engine.EasingBezier:
		return kf.Bezier
	case engine.EasingEaseIn:
		return engine.CubicBezier{X1: 0.42, Y1: 0, X2: 1, Y2: 1}
	case engine.EasingEaseOut:
		return engine.CubicBezier{X1: 0, Y1: 0, X2: 0.58, Y2: 1}
	case engine.EasingEaseInOut:
		return engine.CubicBezier{X1: 0.42, Y1: 0, X2: 0.58, Y2: 1}
	default:
		return engine.CubicBezier{X1: 0.33, Y1: 0.33, X2: 0.67, Y2: 0.67}
	}
}

func renderAETimelineCanvas(st *StudioState) {
	cursorSig := ui.NewSignal(s.CursorDefault)
	canvas := ui.Box().Style(
		s.Width(s.Fill),
		s.Grow(1),
		s.MinWidth(0),
		s.Background(s.Transparent),
		s.Overflow(s.Clip),
		s.Cursor(cursorSig),
	)
	var lastCanvasH float32 = 260

	frameToX := func(frame int, originX float32) float32 {
		return originX + float32(frame)*st.TimelineZoomSig.Peek() - st.TimelinePanSig.Peek()
	}
	xToFrame := func(localX float32) int {
		zoom := st.TimelineZoomSig.Peek()
		if zoom <= 0 {
			zoom = 1
		}
		f := int(math.Round(float64((localX + st.TimelinePanSig.Peek()) / zoom)))
		if f < 0 {
			f = 0
		}
		if st.Project.DurationFrames > 0 && f >= st.Project.DurationFrames {
			f = st.Project.DurationFrames - 1
		}
		return f
	}

	canvas.OnScroll(func(ev ui.ScrollEvent) bool {
		if ev.Mods&ui.Ctrl != 0 || ev.Mods&ui.Cmd != 0 {
			factor := clampF32(1.0-ev.DY*0.004, 0.7, 1.4)
			st.TimelineZoomSig.Update(func(v float32) float32 { return clampF32(v*factor, 0.5, 18.0) })
			return true
		}
		if ev.Mods&ui.Shift != 0 || (ev.DX != 0 && math.Abs(float64(ev.DX)) >= math.Abs(float64(ev.DY))) {
			delta := ev.DX
			if delta == 0 {
				delta = ev.DY
			}
			maxPan := max(float32(0), float32(st.Project.DurationFrames)*st.TimelineZoomSig.Peek()-st.TimelineViewWSig.Peek()*0.5)
			st.TimelinePanSig.Update(func(v float32) float32 { return clampF32(v+delta*0.75, 0, maxPan) })
			return true
		}
		if ev.DY != 0 {
			maxY := maxTimelineScrollY(st, lastCanvasH)
			st.TimelineScrollYSig.Update(func(v float32) float32 { return clampF32(v+ev.DY*0.65, 0, maxY) })
			return true
		}
		return false
	})

	canvas.OnHover(func(hovered bool) {
		if !hovered && tlInteraction.mode == tlDragNone {
			cursorSig.Set(s.CursorDefault)
			if tlHover.clipID != "" || tlHover.edge != 0 {
				tlHover.clipID = ""
				tlHover.edge = 0
				canvas.Repaint()
			}
		}
	})

	canvas.OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button == 1 || ev.Button == 2 {
				tlInteraction.mode = tlDragPan
				tlInteraction.startX = ev.X
				tlInteraction.origPanX = st.TimelinePanSig.Peek()
				return
			}
			if ev.Button != 0 {
				return
			}

			if ev.Y <= aeRulerTotalH {
				wsX := frameToX(st.WorkStartSig.Peek(), 0)
				weX := frameToX(st.WorkEndSig.Peek(), 0)
				if ev.Y >= aeRulerTotalH-10 {
					if math.Abs(float64(ev.X-wsX)) <= 7 {
						tlInteraction.mode = tlDragWorkStart
						return
					}
					if math.Abs(float64(ev.X-weX)) <= 7 {
						tlInteraction.mode = tlDragWorkEnd
						return
					}
				}
				tlInteraction.mode = tlDragScrub
				st.PlayingSig.Set(false)
				st.SeekFrame(xToFrame(ev.X))
				return
			}

			rows := buildAERows(st)
			relY := ev.Y - aeRulerTotalH + st.TimelineScrollYSig.Peek()
			clickFrame := xToFrame(ev.X)
			shift := ev.Mods&ui.Shift != 0

			for _, row := range rows {
				if relY < row.y || relY > row.y+row.h {
					continue
				}
				if row.isProp && row.node != nil && row.param != nil {
					for ki, kf := range row.param.Keyframes {
						kx := frameToX(kf.Frame, 0)
						if math.Abs(float64(ev.X-kx)) <= 9 {
							ref := KeyframeRef{NodeID: row.node.ID, ParamKey: row.param.Key, Index: ki}
							st.SelectNode(row.node.ID)
							st.CurveParamKeySig.Set(row.param.Key)
							if shift {
								if st.SelectedKFs[ref] {
									delete(st.SelectedKFs, ref)
								} else {
									st.SelectedKFs[ref] = true
								}
							} else if !st.SelectedKFs[ref] {
								st.SelectedKFs = map[KeyframeRef]bool{ref: true}
							}
							st.SelectionRevSig.Update(func(v int) int { return v + 1 })

							st.PushUndo()
							tlInteraction.mode = tlDragKeyframes
							tlInteraction.startX = ev.X
							tlInteraction.moved = false
							tlInteraction.kfOrigFrames = make(map[KeyframeRef]int, len(st.SelectedKFs))
							st.Project.RLock()
							for sel := range st.SelectedKFs {
								if sel.NodeID != "" && st.Project.Scene.Graph != nil {
									if snd := st.Project.Scene.Graph.NodeByID(sel.NodeID); snd != nil {
										if sp := snd.Param(sel.ParamKey); sp != nil && sel.Index >= 0 && sel.Index < len(sp.Keyframes) {
											tlInteraction.kfOrigFrames[sel] = sp.Keyframes[sel.Index].Frame
										}
									}
								} else if scl := st.Project.ClipByID(sel.ClipID); scl != nil {
									if sp := scl.Param(sel.ParamKey); sp != nil && sel.Index >= 0 && sel.Index < len(sp.Keyframes) {
										tlInteraction.kfOrigFrames[sel] = sp.Keyframes[sel.Index].Frame
									}
								}
							}
							st.Project.RUnlock()
							return
						}
					}
					break
				}
				if row.node != nil {
					st.SelectNode(row.node.ID)
					return
				}

				if row.isProp && row.clip != nil && row.param != nil {
					for ki, kf := range row.param.Keyframes {
						kfFrame := row.clip.StartFrame + kf.Frame
						kx := frameToX(kfFrame, 0)
						if math.Abs(float64(ev.X-kx)) <= 9 {
							ref := KeyframeRef{ClipID: row.clip.ID, ParamKey: row.param.Key, Index: ki}
							st.SelectClip(row.clip.ID)
							st.CurveParamKeySig.Set(row.param.Key)
							if shift {
								if st.SelectedKFs[ref] {
									delete(st.SelectedKFs, ref)
								} else {
									st.SelectedKFs[ref] = true
								}
							} else if !st.SelectedKFs[ref] {
								st.SelectedKFs = map[KeyframeRef]bool{ref: true}
							}
							st.SelectionRevSig.Update(func(v int) int { return v + 1 })

							// Begin dragging ALL selected keyframes together!
							st.PushUndo()
							tlInteraction.mode = tlDragKeyframes
							tlInteraction.startX = ev.X
							tlInteraction.moved = false
							tlInteraction.kfOrigFrames = make(map[KeyframeRef]int, len(st.SelectedKFs))
							st.Project.RLock()
							for sel := range st.SelectedKFs {
								if sel.NodeID != "" && st.Project.Scene.Graph != nil {
									if snd := st.Project.Scene.Graph.NodeByID(sel.NodeID); snd != nil {
										if sp := snd.Param(sel.ParamKey); sp != nil && sel.Index >= 0 && sel.Index < len(sp.Keyframes) {
											tlInteraction.kfOrigFrames[sel] = sp.Keyframes[sel.Index].Frame
										}
									}
								} else if scl := st.Project.ClipByID(sel.ClipID); scl != nil {
									if sp := scl.Param(sel.ParamKey); sp != nil && sel.Index >= 0 && sel.Index < len(sp.Keyframes) {
										tlInteraction.kfOrigFrames[sel] = sp.Keyframes[sel.Index].Frame
									}
								}
							}
							st.Project.RUnlock()
							return
						}
					}
					break
				}

				// Pixel-space hit test for clips (generous edge grab zone for trimming duration!)
				st.Project.RLock()
				locked := st.Project.Scene.Layers[row.layerIdx].Locked
				var hit *engine.Clip
				for _, cl := range st.Project.Scene.Clips {
					if cl.LayerIndex != row.layerIdx {
						continue
					}
					lx := frameToX(cl.StartFrame, 0)
					rx := frameToX(cl.EndFrame(), 0)
					if ev.X >= lx-8 && ev.X <= rx+8 {
						hit = cl
						break
					}
				}
				st.Project.RUnlock()

				if hit != nil && !locked {
					// PR Razor tool splits right where clicked!
					if st.ToolModeSig.Peek() == "razor" {
						st.SelectClip(hit.ID)
						st.SeekFrame(clickFrame)
						st.SplitClipAtPlayhead()
						return
					}

					leftEdge := frameToX(hit.StartFrame, 0)
					rightEdge := frameToX(hit.EndFrame(), 0)
					cw := rightEdge - leftEdge
					trimZone := clampF32(cw*0.28, 6, 14)

					if shift {
						if st.SelectedClips[hit.ID] {
							delete(st.SelectedClips, hit.ID)
						} else {
							st.SelectedClips[hit.ID] = true
						}
						st.SelectedClipSig.Set(hit.ID)
						st.SelectionRevSig.Update(func(v int) int { return v + 1 })
					} else if !st.SelectedClips[hit.ID] {
						st.SelectClip(hit.ID)
					} else {
						st.SelectedClipSig.Set(hit.ID)
					}

					st.PushUndo()
					tlInteraction.clipID = hit.ID
					tlInteraction.startX = ev.X
					tlInteraction.origStart = hit.StartFrame
					tlInteraction.origDur = hit.Duration
					tlInteraction.moved = false

					if ev.X <= leftEdge+trimZone && ev.X >= leftEdge-8 {
						tlInteraction.mode = tlDragClipTrimL
						cursorSig.Set(s.CursorResizeEW)
						tlInteraction.rippleDownstream = make(map[string]int)
						st.Project.RLock()
						for _, other := range st.Project.Scene.Clips {
							if other.ID != hit.ID && other.LayerIndex == hit.LayerIndex && other.StartFrame >= hit.EndFrame() {
								tlInteraction.rippleDownstream[other.ID] = other.StartFrame
							}
						}
						st.Project.RUnlock()
					} else if ev.X >= rightEdge-trimZone && ev.X <= rightEdge+8 {
						tlInteraction.mode = tlDragClipTrimR
						cursorSig.Set(s.CursorResizeEW)
						tlInteraction.rippleDownstream = make(map[string]int)
						st.Project.RLock()
						for _, other := range st.Project.Scene.Clips {
							if other.ID != hit.ID && other.LayerIndex == hit.LayerIndex && other.StartFrame >= hit.EndFrame() {
								tlInteraction.rippleDownstream[other.ID] = other.StartFrame
							}
						}
						st.Project.RUnlock()
					} else {
						tlInteraction.mode = tlDragClipMove
						cursorSig.Set(s.CursorGrabbing)
						tlInteraction.clipOrigStarts = make(map[string]int, len(st.SelectedClips)+1)
						st.Project.RLock()
						for cid := range st.SelectedClips {
							if scl := st.Project.ClipByID(cid); scl != nil {
								tlInteraction.clipOrigStarts[cid] = scl.StartFrame
							}
						}
						tlInteraction.clipOrigStarts[hit.ID] = hit.StartFrame
						st.Project.RUnlock()
					}
					return
				}
			}

			// Left-drag on empty canvas area -> Marquee Box Multi-Select (keyframes & clips)!
			if !shift {
				st.SelectedKFs = map[KeyframeRef]bool{}
				st.SelectionRevSig.Update(func(v int) int { return v + 1 })
			}
			tlInteraction.mode = tlDragMarquee
			tlInteraction.startX = ev.X
			tlInteraction.startY = ev.Y
			tlInteraction.curX = ev.X
			tlInteraction.curY = ev.Y
			tlInteraction.moved = false

		case ui.PointerMove:
			zoom := st.TimelineZoomSig.Peek()
			if zoom <= 0 {
				zoom = 1
			}
			// Dynamic hover cursor: show horizontal resize arrow (<->) near clip Start/End edges & work-area handles!
			if tlInteraction.mode == tlDragNone {
				nextCursor := s.CursorDefault
				nextHoverID := ""
				nextHoverEdge := 0

				if ev.Y <= aeRulerTotalH {
					wsX := frameToX(st.WorkStartSig.Peek(), 0)
					weX := frameToX(st.WorkEndSig.Peek(), 0)
					if ev.Y >= aeRulerTotalH-10 && (math.Abs(float64(ev.X-wsX)) <= 7 || math.Abs(float64(ev.X-weX)) <= 7) {
						nextCursor = s.CursorResizeEW
					}
				} else {
					rows := buildAERows(st)
					relY := ev.Y - aeRulerTotalH + st.TimelineScrollYSig.Peek()
					st.Project.RLock()
					for _, row := range rows {
						if row.isProp || row.node != nil || relY < row.y || relY > row.y+row.h {
							continue
						}
						if row.layerIdx < 0 || row.layerIdx >= len(st.Project.Scene.Layers) || st.Project.Scene.Layers[row.layerIdx].Locked {
							break
						}
						for _, cl := range st.Project.Scene.Clips {
							if cl.LayerIndex != row.layerIdx {
								continue
							}
							lx := frameToX(cl.StartFrame, 0)
							rx := frameToX(cl.EndFrame(), 0)
							if ev.X < lx-8 || ev.X > rx+8 {
								continue
							}
							cw := rx - lx
							trimZone := clampF32(cw*0.28, 6, 14)
							nextHoverID = cl.ID
							if st.ToolModeSig.Peek() == "razor" {
								nextCursor = s.CursorCrosshair
								nextHoverEdge = 2
							} else if ev.X <= lx+trimZone && ev.X >= lx-8 {
								nextCursor = s.CursorResizeEW
								nextHoverEdge = -1
							} else if ev.X >= rx-trimZone && ev.X <= rx+8 {
								nextCursor = s.CursorResizeEW
								nextHoverEdge = 1
							} else {
								nextCursor = s.CursorGrab
								nextHoverEdge = 2
							}
							break
						}
						break
					}
					st.Project.RUnlock()
				}
				if cursorSig.Peek() != nextCursor {
					cursorSig.Set(nextCursor)
				}
				if tlHover.clipID != nextHoverID || tlHover.edge != nextHoverEdge {
					tlHover.clipID = nextHoverID
					tlHover.edge = nextHoverEdge
					canvas.Repaint()
				}
				return
			}
			switch tlInteraction.mode {
			case tlDragScrub:
				st.SeekFrame(xToFrame(ev.X))
			case tlDragWorkStart:
				f := xToFrame(ev.X)
				if f < st.WorkEndSig.Peek()-10 {
					st.WorkStartSig.Set(f)
				}
			case tlDragWorkEnd:
				f := xToFrame(ev.X)
				if f > st.WorkStartSig.Peek()+10 {
					st.WorkEndSig.Set(f)
				}
			case tlDragPan:
				dx := ev.X - tlInteraction.startX
				maxPan := float32(st.Project.DurationFrames) * zoom
				st.TimelinePanSig.Set(clampF32(tlInteraction.origPanX-dx, 0, maxPan))
			case tlDragKeyframes:
				df := int(math.Round(float64((ev.X - tlInteraction.startX) / zoom)))
				if df != 0 {
					tlInteraction.moved = true
				}
				st.Project.Lock()
				for ref, origF := range tlInteraction.kfOrigFrames {
					if ref.NodeID != "" && st.Project.Scene.Graph != nil {
						nd := st.Project.Scene.Graph.NodeByID(ref.NodeID)
						if nd == nil {
							continue
						}
						prm := nd.Param(ref.ParamKey)
						if prm == nil || ref.Index < 0 || ref.Index >= len(prm.Keyframes) {
							continue
						}
						nf := max(0, origF+df)
						if ev.Mods&ui.Alt == 0 && math.Abs(float64(ev.X-tlInteraction.startX)) > 3 {
							if absInt(nf-st.FrameSig.Peek()) <= 3 {
								nf = max(0, st.FrameSig.Peek())
							}
						}
						prm.Keyframes[ref.Index].Frame = nf
						continue
					}
					cl := st.Project.ClipByID(ref.ClipID)
					if cl == nil {
						continue
					}
					prm := cl.Param(ref.ParamKey)
					if prm == nil || ref.Index < 0 || ref.Index >= len(prm.Keyframes) {
						continue
					}
					nf := max(0, origF+df)
					if ev.Mods&ui.Alt == 0 && math.Abs(float64(ev.X-tlInteraction.startX)) > 3 {
						if absInt(cl.StartFrame+nf-st.FrameSig.Peek()) <= 3 {
							nf = max(0, st.FrameSig.Peek()-cl.StartFrame)
						}
					}
					prm.Keyframes[ref.Index].Frame = nf
				}
				st.Project.Unlock()
				tlInteraction.curX = ev.X
				tlInteraction.curY = ev.Y
				st.MarkInteractiveDirty()
			case tlDragMarquee:
				tlInteraction.curX = ev.X
				tlInteraction.curY = ev.Y
				if math.Hypot(float64(ev.X-tlInteraction.startX), float64(ev.Y-tlInteraction.startY)) > 4 {
					tlInteraction.moved = true
					x0 := min(tlInteraction.startX, tlInteraction.curX)
					x1 := max(tlInteraction.startX, tlInteraction.curX)
					y0 := min(tlInteraction.startY, tlInteraction.curY)
					y1 := max(tlInteraction.startY, tlInteraction.curY)

					rows := buildAERows(st)
					scrollY := st.TimelineScrollYSig.Peek()
					newKFs := map[KeyframeRef]bool{}
					newClips := map[string]bool{}
					st.Project.RLock()
					for _, row := range rows {
						ry0 := aeRulerTotalH + row.y - scrollY
						ry1 := ry0 + row.h
						if ry1 < y0 || ry0 > y1 {
							continue
						}
						if row.isProp && row.node != nil && row.param != nil {
							cy := (ry0 + ry1) * 0.5
							if cy >= y0-6 && cy <= y1+6 {
								for ki, kf := range row.param.Keyframes {
									kx := frameToX(kf.Frame, 0)
									if kx >= x0-5 && kx <= x1+5 {
										newKFs[KeyframeRef{NodeID: row.node.ID, ParamKey: row.param.Key, Index: ki}] = true
									}
								}
							}
							continue
						}
						if row.node != nil {
							continue
						}

						if row.isProp && row.clip != nil && row.param != nil {
							cy := (ry0 + ry1) * 0.5
							if cy >= y0-6 && cy <= y1+6 {
								for ki, kf := range row.param.Keyframes {
									kx := frameToX(row.clip.StartFrame+kf.Frame, 0)
									if kx >= x0-5 && kx <= x1+5 {
										newKFs[KeyframeRef{ClipID: row.clip.ID, ParamKey: row.param.Key, Index: ki}] = true
									}
								}
							}
						} else {
							for _, cl := range st.Project.Scene.Clips {
								if cl.LayerIndex != row.layerIdx {
									continue
								}
								lx := frameToX(cl.StartFrame, 0)
								rx := frameToX(cl.EndFrame(), 0)
								if rx >= x0 && lx <= x1 {
									newClips[cl.ID] = true
								}
							}
						}
					}
					st.Project.RUnlock()
					st.SelectedKFs = newKFs
					if len(newClips) > 0 {
						st.SelectedClips = newClips
						for cid := range newClips {
							st.SelectedClipSig.Set(cid)
							break
						}
					}
					st.SelectionRevSig.Update(func(v int) int { return v + 1 })
				}
			case tlDragClipMove:
				df := int(math.Round(float64((ev.X - tlInteraction.startX) / zoom)))
				if df != 0 {
					tlInteraction.moved = true
				}
				snapDF := df
				guideFrame := -1
				if ev.Mods&ui.Alt == 0 && st.TimelineSnapSig.Peek() {
					desiredStart := max(0, tlInteraction.origStart+df)
					exclude := make(map[string]bool, len(tlInteraction.clipOrigStarts))
					for cid := range tlInteraction.clipOrigStarts {
						exclude[cid] = true
					}
					if snappedStart, gf, ok := st.SnapClipMove(desiredStart, tlInteraction.origDur, zoom, exclude); ok {
						snapDF = snappedStart - tlInteraction.origStart
						guideFrame = gf
					}
				}
				if st.TimelineSnapGuideSig.Peek() != guideFrame {
					st.TimelineSnapGuideSig.Set(guideFrame)
				}
				st.Project.Lock()
				for cid, origS := range tlInteraction.clipOrigStarts {
					if cl := st.Project.ClipByID(cid); cl != nil {
						cl.StartFrame = max(0, origS+snapDF)
					}
				}
				st.Project.Unlock()
				tlInteraction.curX = ev.X
				tlInteraction.curY = ev.Y
				st.MarkInteractiveDirty()
			case tlDragClipTrimL:
				df := int(math.Round(float64((ev.X - tlInteraction.startX) / zoom)))
				if df != 0 {
					tlInteraction.moved = true
				}
				newStart := tlInteraction.origStart + df
				guideFrame := -1
				if ev.Mods&ui.Alt == 0 && st.TimelineSnapSig.Peek() {
					if snapped, ok := st.SnapFrameCandidate(newStart, zoom, map[string]bool{tlInteraction.clipID: true}); ok {
						newStart = snapped
						guideFrame = snapped
					}
				}
				if st.TimelineSnapGuideSig.Peek() != guideFrame {
					st.TimelineSnapGuideSig.Set(guideFrame)
				}
				origEnd := tlInteraction.origStart + tlInteraction.origDur
				if newStart < 0 {
					newStart = 0
				}
				newDur := origEnd - newStart
				if newDur >= 4 {
					st.Project.Lock()
					if cl := st.Project.ClipByID(tlInteraction.clipID); cl != nil {
						if st.TimelineRippleSig.Peek() {
							// Ripple Left Trim: keep StartFrame anchored at origStart, change Duration,
							// and ripple all downstream clips on the same layer!
							cl.StartFrame = tlInteraction.origStart
							cl.Duration = newDur
							deltaDur := newDur - tlInteraction.origDur
							for did, origS := range tlInteraction.rippleDownstream {
								if other := st.Project.ClipByID(did); other != nil {
									other.StartFrame = max(0, origS+deltaDur)
								}
							}
						} else {
							cl.StartFrame = newStart
							cl.Duration = newDur
						}
					}
					st.Project.Unlock()
					tlInteraction.curX = ev.X
					tlInteraction.curY = ev.Y
					if st.TimelineRippleSig.Peek() {
						st.StatusSig.Set(fmt.Sprintf("Ripple Trim In: %d frames", newDur))
					} else {
						st.StatusSig.Set(fmt.Sprintf("Trimmed In: %d (%d frames)", newStart, newDur))
					}
					st.MarkInteractiveDirty()
				}
			case tlDragClipTrimR:
				df := int(math.Round(float64((ev.X - tlInteraction.startX) / zoom)))
				if df != 0 {
					tlInteraction.moved = true
				}
				desiredEnd := tlInteraction.origStart + tlInteraction.origDur + df
				guideFrame := -1
				if ev.Mods&ui.Alt == 0 && st.TimelineSnapSig.Peek() {
					if snapped, ok := st.SnapFrameCandidate(desiredEnd, zoom, map[string]bool{tlInteraction.clipID: true}); ok {
						desiredEnd = snapped
						guideFrame = snapped
					}
				}
				if st.TimelineSnapGuideSig.Peek() != guideFrame {
					st.TimelineSnapGuideSig.Set(guideFrame)
				}
				newDur := desiredEnd - tlInteraction.origStart
				if newDur >= 4 {
					deltaDur := newDur - tlInteraction.origDur
					st.Project.Lock()
					if cl := st.Project.ClipByID(tlInteraction.clipID); cl != nil {
						cl.Duration = newDur
						if st.TimelineRippleSig.Peek() {
							for did, origS := range tlInteraction.rippleDownstream {
								if other := st.Project.ClipByID(did); other != nil {
									other.StartFrame = max(0, origS+deltaDur)
								}
							}
						}
					}
					st.Project.Unlock()
					tlInteraction.curX = ev.X
					tlInteraction.curY = ev.Y
					if st.TimelineRippleSig.Peek() {
						st.StatusSig.Set(fmt.Sprintf("Ripple Duration: %d frames (%+d)", newDur, deltaDur))
					} else {
						st.StatusSig.Set(fmt.Sprintf("Duration: %d frames", newDur))
					}
					st.MarkInteractiveDirty()
				}
			}

		case ui.PointerRelease, ui.PointerCancel:
			if tlInteraction.mode == tlDragMarquee && !tlInteraction.moved {
				// Simple click on empty track seeks playhead
				st.PlayingSig.Set(false)
				st.SeekFrame(xToFrame(ev.X))
			}
			if tlInteraction.mode == tlDragKeyframes && tlInteraction.moved {
				// Re-sort any moved keyframe slices cleanly & remap selection
				st.Project.Lock()
				for ref := range tlInteraction.kfOrigFrames {
					if ref.NodeID != "" && st.Project.Scene.Graph != nil {
						if nd := st.Project.Scene.Graph.NodeByID(ref.NodeID); nd != nil {
							if prm := nd.Param(ref.ParamKey); prm != nil {
								sort.Slice(prm.Keyframes, func(i, j int) bool { return prm.Keyframes[i].Frame < prm.Keyframes[j].Frame })
							}
						}
						continue
					}
					if cl := st.Project.ClipByID(ref.ClipID); cl != nil {
						if prm := cl.Param(ref.ParamKey); prm != nil {
							sort.Slice(prm.Keyframes, func(i, j int) bool { return prm.Keyframes[i].Frame < prm.Keyframes[j].Frame })
						}
					}
				}
				st.Project.Unlock()
				st.SelectedKFs = map[KeyframeRef]bool{}
				st.StatusSig.Set("Moved keyframes")
				st.MarkDirty()
			}
			if tlInteraction.mode == tlDragClipMove || tlInteraction.mode == tlDragClipTrimL || tlInteraction.mode == tlDragClipTrimR {
				st.MarkDirty()
			}
			tlInteraction.mode = tlDragNone
			tlInteraction.rippleDownstream = nil
			st.TimelineSnapGuideSig.Set(-1)
			cursorSig.Set(s.CursorDefault)
			st.SelectionRevSig.Update(func(v int) int { return v + 1 })
		}
	})

	rulerTextStyle := s.Of(theme.StyleMonoTabular, s.FontSize(10))
	clipTextStyle := s.Of(s.Font(theme.FontSans), s.FontSize(theme.TextXS), s.FontWeight(theme.WeightMedium))

	canvas.Draw(func(p *ui.Painter, r ui.Rect) {
		lastCanvasH = r.H
		if r.W > 20 && math.Abs(float64(st.TimelineViewWSig.Peek()-r.W)) > 1 {
			st.TimelineViewWSig.Set(r.W)
		}
		zoom := st.TimelineZoomSig.Peek()
		scrollY := st.TimelineScrollYSig.Peek()
		curFrame := st.FrameSig.Peek()
		selectedID := st.SelectedClipSig.Peek()
		ws := st.WorkStartSig.Peek()
		we := st.WorkEndSig.Peek()

		p.Line(r.X, r.Y+aeRulerTotalH, r.X+r.W, r.Y+aeRulerTotalH, theme.BorderHairline, theme.ColorBorderSubtle)

		minorStep := 5
		majorStep := 30
		if zoom < 1.6 {
			minorStep = 10
			majorStep = 60
		} else if zoom > 8 {
			minorStep = 1
			majorStep = 10
		}

		maxFrame := st.Project.DurationFrames + 60
		for f := 0; f <= maxFrame; f += minorStep {
			x := frameToX(f, r.X)
			if x < r.X-40 || x > r.X+r.W+40 {
				continue
			}
			if f%majorStep == 0 {
				p.Line(x, r.Y+12, x, r.Y+aeRulerTotalH-6, 1, theme.ColorRulerTickMajor)
				p.Line(x, r.Y+aeRulerTotalH, x, r.Y+r.H, 1, theme.ColorBorderSubtle)
				tl := p.ShapeText(fmt.Sprintf("%03d", f), rulerTextStyle, 40)
				p.Text(tl, x+4, r.Y+3, theme.ColorTextMuted)
			} else {
				p.Line(x, r.Y+17, x, r.Y+aeRulerTotalH-6, 1, theme.ColorRulerTickMinor)
			}
		}

		wsX := frameToX(ws, r.X)
		weX := frameToX(we, r.X)
		if weX > wsX {
			p.Fill(ui.Rect{X: wsX, Y: r.Y + aeRulerTotalH - 6, W: weX - wsX, H: 5}, s.RGBA(96, 205, 255, 0.28), 2)
			p.Fill(ui.Rect{X: wsX, Y: r.Y + aeRulerTotalH - 8, W: 5, H: 8}, theme.ColorAccent, 1)
			p.Fill(ui.Rect{X: weX - 5, Y: r.Y + aeRulerTotalH - 8, W: 5, H: 8}, theme.ColorAccent, 1)
		}

		// After Effects-style Green RAM Preview Cache Bar right under the ruler!
		if st.Cache != nil {
			cached := st.Cache.CachedFramesSnapshot(st.ProxyScaleSig.Peek())
			if len(cached) > 0 {
				greenBar := s.Hex("#34D399")
				barY := r.Y + aeRulerTotalH - 2.5
				runStart := -1
				for f := 0; f <= st.Project.DurationFrames; f++ {
					if cached[f] {
						if runStart < 0 {
							runStart = f
						}
					} else if runStart >= 0 {
						bx0 := frameToX(runStart, r.X)
						bx1 := frameToX(f, r.X)
						if bx1 > r.X && bx0 < r.X+r.W {
							p.Fill(ui.Rect{X: bx0, Y: barY, W: max(2, bx1-bx0), H: 2.5}, greenBar, 0)
						}
						runStart = -1
					}
				}
				if runStart >= 0 {
					bx0 := frameToX(runStart, r.X)
					bx1 := frameToX(st.Project.DurationFrames, r.X)
					if bx1 > r.X && bx0 < r.X+r.W {
						p.Fill(ui.Rect{X: bx0, Y: barY, W: max(2, bx1-bx0), H: 2.5}, greenBar, 0)
					}
				}
			}
		}

		// Clip all track rows, clips, keyframes & marquee strictly inside the area below the ruler!
		trackClipRect := ui.Rect{X: r.X, Y: r.Y + aeRulerTotalH, W: r.W, H: max(0, r.H-aeRulerTotalH)}
		p.Clip(trackClipRect, 0, func() {
			rows := buildAERows(st)
			st.Project.RLock()
			for _, row := range rows {
				rowY := r.Y + aeRulerTotalH + row.y - scrollY
				if rowY+row.h <= r.Y+aeRulerTotalH || rowY >= r.Y+r.H {
					continue
				}
				if row.isProp {
					p.Fill(ui.Rect{X: r.X, Y: rowY, W: r.W, H: row.h}, s.RGBA(0, 0, 0, 0.14), 0)
				}
				p.Line(r.X, rowY+row.h, r.X+r.W, rowY+row.h, theme.BorderHairline, theme.ColorBorderSubtle)

				if row.isProp && row.node != nil && row.param != nil {
					cy := rowY + row.h*0.5
					for ki, kf := range row.param.Keyframes {
						kx := frameToX(kf.Frame, r.X)
						if kx < r.X-8 || kx > r.X+r.W+8 {
							continue
						}
						ref := KeyframeRef{NodeID: row.node.ID, ParamKey: row.param.Key, Index: ki}
						isSelKF := st.SelectedKFs[ref]
						rad := float32(4.5)
						kfCol := theme.ColorSocketVector
						if isSelKF {
							rad = 5.5
							kfCol = theme.ColorSocketRGBA
						}
						var d ui.Path
						d.MoveTo(kx, cy-rad)
						d.LineTo(kx+rad, cy)
						d.LineTo(kx, cy+rad)
						d.LineTo(kx-rad, cy)
						d.Close()
						p.FillPath(&d, kfCol)
						if isSelKF {
							p.StrokePath(&d, 1.2, theme.ColorTextPrimary)
						}
					}
					continue
				}
				if row.node != nil {
					// Draw full-comp operator bar for pure Patch Node row
					cx := frameToX(0, r.X)
					cw := float32(st.Project.DurationFrames) * zoom
					barR := ui.Rect{X: cx, Y: rowY + 6, W: cw, H: row.h - 12}
					p.Fill(barR, theme.ColorSocketVector.Alpha(0.18), theme.RadiusXS)
					p.Border(barR, theme.ColorSocketVector.Alpha(0.45), theme.BorderHairline, theme.RadiusXS)
					if cw > 44 {
						tl := p.ShapeText(row.node.Title, clipTextStyle, cw-14)
						p.Text(tl, cx+7, rowY+6, theme.ColorTextSecondary)
					}
					continue
				}

				if row.isProp && row.clip != nil && row.param != nil {
					cy := rowY + row.h*0.5
					for ki, kf := range row.param.Keyframes {
						kx := frameToX(row.clip.StartFrame+kf.Frame, r.X)
						if kx < r.X-8 || kx > r.X+r.W+8 {
							continue
						}
						ref := KeyframeRef{ClipID: row.clip.ID, ParamKey: row.param.Key, Index: ki}
						isSelKF := st.SelectedKFs[ref]
						rad := float32(4.5)
						kfCol := theme.ColorAccent
						if isSelKF {
							rad = 5.5
							kfCol = theme.ColorSocketRGBA
						}
						var d ui.Path
						d.MoveTo(kx, cy-rad)
						d.LineTo(kx+rad, cy)
						d.LineTo(kx, cy+rad)
						d.LineTo(kx-rad, cy)
						d.Close()
						p.FillPath(&d, kfCol)
						if isSelKF {
							p.StrokePath(&d, 1.2, theme.ColorTextPrimary)
						}
					}
					continue
				}

				lblCol := aeLabelColor(row.layerIdx)
				for _, cl := range st.Project.Scene.Clips {
					if cl.LayerIndex != row.layerIdx {
						continue
					}
					cx := frameToX(cl.StartFrame, r.X)
					cw := float32(cl.Duration) * zoom
					if cx+cw < r.X || cx > r.X+r.W {
						continue
					}
					cy := rowY + 4
					ch := row.h - 8

					isSelClip := cl.ID == selectedID || st.SelectedClips[cl.ID]
					fill := lblCol.Alpha(0.32)
					border := lblCol.Alpha(0.55)
					if isSelClip {
						fill = lblCol.Alpha(0.52)
						border = theme.ColorAccent
					}
					if !cl.Enabled {
						fill = s.RGBA(255, 255, 255, 0.04)
						border = theme.ColorBorder
					}

					rect := ui.Rect{X: cx, Y: cy, W: cw, H: ch}
					p.Fill(rect, fill, theme.RadiusXS)
					p.Border(rect, border, theme.BorderHairline, theme.RadiusXS)

					// Draw live audio waveform bars inside Audio & Video clips!
					if cl.Kind == engine.ClipKindMedia && cl.AssetID != "" && cw >= 16 {
						if asset := st.Project.MediaByID(cl.AssetID); asset != nil && (asset.Kind == engine.MediaAudio || asset.Kind == engine.MediaVideo) {
							if tr := engine.PeekAudioTrack(asset.Path); tr != nil && len(tr.Peaks) > 0 {
								fps := st.Project.FPS
								if fps <= 0 {
									fps = 60
								}
								waveCol := s.RGBA(52, 211, 153, 0.55)
								if asset.Kind == engine.MediaVideo {
									waveCol = s.RGBA(96, 205, 255, 0.36)
								}
								barStep := float32(3)
								xStart := max(cx+4, r.X)
								xEnd := min(cx+cw-4, r.X+r.W)
								baseY := cy + ch - 2
								maxH := max(4, ch-12)
								for wx := xStart; wx < xEnd; wx += barStep {
									relFrame := float64(wx-cx) / float64(max(0.01, zoom))
									sec := relFrame / fps
									bin := int(sec * float64(engine.AudioPeaksPerSec))
									if bin < 0 || bin >= len(tr.Peaks) {
										continue
									}
									bh := max(1.5, tr.Peaks[bin]*maxH)
									p.Fill(ui.Rect{X: wx, Y: baseY - bh, W: 2, H: bh}, waveCol, 0.5)
								}
							}
						}
					}

					// Visible trim edge grips (bright cyan #60CDFF highlight when hovered or actively trimming!)
					hoverL := (tlHover.clipID == cl.ID && tlHover.edge == -1) || (tlInteraction.mode == tlDragClipTrimL && tlInteraction.clipID == cl.ID)
					hoverR := (tlHover.clipID == cl.ID && tlHover.edge == 1) || (tlInteraction.mode == tlDragClipTrimR && tlInteraction.clipID == cl.ID)
					if cw >= 10 {
						leftCol := s.RGBA(255, 255, 255, 0.28)
						rightCol := s.RGBA(255, 255, 255, 0.28)
						if isSelClip {
							leftCol = theme.ColorAccent.Alpha(0.75)
							rightCol = theme.ColorAccent.Alpha(0.75)
						}
						if hoverL {
							p.Fill(ui.Rect{X: cx, Y: cy, W: 5, H: ch}, theme.ColorAccent.Alpha(0.28), 1)
							p.Fill(ui.Rect{X: cx, Y: cy + 2, W: 3, H: ch - 4}, theme.ColorAccent, 1)
						} else if cw >= 18 {
							p.Fill(ui.Rect{X: cx + 2, Y: cy + 5, W: 2, H: ch - 10}, leftCol, 1)
						}
						if hoverR {
							p.Fill(ui.Rect{X: cx + cw - 5, Y: cy, W: 5, H: ch}, theme.ColorAccent.Alpha(0.28), 1)
							p.Fill(ui.Rect{X: cx + cw - 3, Y: cy + 2, W: 3, H: ch - 4}, theme.ColorAccent, 1)
						} else if cw >= 18 {
							p.Fill(ui.Rect{X: cx + cw - 4, Y: cy + 5, W: 2, H: ch - 10}, rightCol, 1)
						}
					}

					// Midpoints vertical dividers inside the clip
					for _, mp := range cl.Midpoints {
						mx := frameToX(cl.StartFrame+mp, r.X)
						if mx > cx+4 && mx < cx+cw-4 {
							p.Line(mx, cy+2, mx, cy+ch-2, 1.5, theme.ColorTextPrimary.Alpha(0.7))
						}
					}

					if cw > 44 {
						tl := p.ShapeText(cl.Name, clipTextStyle, cw-18)
						p.Text(tl, cx+9, cy+4, theme.ColorTextPrimary)
					}
				}
			}
			st.Project.RUnlock()

			// Marquee box selection overlay (left-click drag multi-select)
			if tlInteraction.mode == tlDragMarquee && tlInteraction.moved {
				mx0 := r.X + min(tlInteraction.startX, tlInteraction.curX)
				my0 := r.Y + min(tlInteraction.startY, tlInteraction.curY)
				mw := float32(math.Abs(float64(tlInteraction.curX - tlInteraction.startX)))
				mh := float32(math.Abs(float64(tlInteraction.curY - tlInteraction.startY)))
				mRect := ui.Rect{X: mx0, Y: my0, W: mw, H: mh}
				p.Fill(mRect, s.RGBA(96, 205, 255, 0.16), 2)
				p.Border(mRect, theme.ColorAccent, 1, 2)
			}

			// Live tactile floating Drag HUD pill while moving clips, trimming duration, or sliding keyframes!
			if (tlInteraction.mode == tlDragClipMove || tlInteraction.mode == tlDragClipTrimL || tlInteraction.mode == tlDragClipTrimR || tlInteraction.mode == tlDragKeyframes) && tlInteraction.moved {
				df := int(math.Round(float64((tlInteraction.curX - tlInteraction.startX) / max(0.1, zoom))))
				hudTxt := fmt.Sprintf("%+df", df)
				switch tlInteraction.mode {
				case tlDragClipMove:
					hudTxt = fmt.Sprintf("Move %+df", df)
				case tlDragClipTrimL:
					hudTxt = fmt.Sprintf("In %+df", df)
				case tlDragClipTrimR:
					hudTxt = fmt.Sprintf("Dur %df", max(4, tlInteraction.origDur+df))
				case tlDragKeyframes:
					hudTxt = fmt.Sprintf("KF %+df", df)
				}
				hx := clampF32(r.X+tlInteraction.curX+10, r.X+8, r.X+r.W-92)
				hy := clampF32(r.Y+tlInteraction.curY-26, r.Y+aeRulerTotalH+4, r.Y+r.H-28)
				hudR := ui.Rect{X: hx, Y: hy, W: 78, H: 20}
				p.Fill(hudR, s.RGBA(18, 22, 28, 0.94), 4)
				p.Border(hudR, theme.ColorAccent, 1.2, 4)
				tl := p.ShapeText(hudTxt, rulerTextStyle, 72)
				p.Text(tl, hx+6, hy+4, theme.ColorAccent)
			}
		})

		// Active Magnetic Snap vertical guide line (#60CDFF cyan across full Timeline height)
		if snapF := st.TimelineSnapGuideSig.Peek(); snapF >= 0 {
			sx := frameToX(snapF, r.X)
			if sx >= r.X && sx <= r.X+r.W {
				p.Line(sx, r.Y+aeRulerTotalH, sx, r.Y+r.H, 1.5, theme.ColorAccent)
				var mag ui.Path
				mag.MoveTo(sx, r.Y+aeRulerTotalH-5)
				mag.LineTo(sx+4, r.Y+aeRulerTotalH)
				mag.LineTo(sx, r.Y+aeRulerTotalH+5)
				mag.LineTo(sx-4, r.Y+aeRulerTotalH)
				mag.Close()
				p.FillPath(&mag, theme.ColorAccent)
			}
		}

		px := frameToX(curFrame, r.X)
		if px >= r.X && px <= r.X+r.W {
			var head ui.Path
			head.MoveTo(px-5, r.Y+2)
			head.LineTo(px+5, r.Y+2)
			head.LineTo(px+5, r.Y+8)
			head.LineTo(px, r.Y+13)
			head.LineTo(px-5, r.Y+8)
			head.Close()
			p.FillPath(&head, theme.ColorAccent)
			p.Line(px, r.Y+13, px, r.Y+r.H, theme.PlayheadWidth, theme.ColorAccent)
		}
	})

	ui.Effect(func() {
		_ = st.FrameSig.Get()
		_ = st.SelectedClipSig.Get()
		_ = st.SelectionRevSig.Get()
		_ = st.TimelineZoomSig.Get()
		_ = st.TimelinePanSig.Get()
		_ = st.TimelineScrollYSig.Get()
		_ = st.TimelineFilterSig.Get()
		_ = st.TimelineFilterModeSig.Get()
		_ = st.TimelineSnapSig.Get()
		_ = st.TimelineRippleSig.Get()
		_ = st.TimelineSnapGuideSig.Get()
		_ = st.WorkStartSig.Get()
		_ = st.WorkEndSig.Get()
		_ = st.CacheRevSig.Get()
		_ = st.ProxyScaleSig.Get()
		_ = st.ExpandedRevSig.Get()
		_ = st.ParamRevSig.Get()
		_ = st.PreviewRevSig.Get()
		_ = st.GraphRevSig.Get()
		canvas.Repaint()
	})
}

// renderAETimeNavigatorBar renders an After Effects-style bottom horizontal Time Navigator & Zoom Scrollbar:
// - Drag the middle thumb to pan the visible frame range smoothly
// - Drag the left/right circular handles to zoom & pan the visible range simultaneously
// - Click anywhere on the track to jump the visible range directly there
func renderAETimeNavigatorBar(st *StudioState) {
	nav := ui.Box().Style(
		s.Width(s.Fill),
		s.Height(20),
		s.Shrink(0),
		s.Background(theme.ColorPanel),
		s.BorderWidth(theme.BorderHairline, 0, 0, 0),
		s.BorderColor(theme.ColorBorderSubtle),
		s.Cursor(s.CursorPointer),
	)

	type navDragMode uint8
	const (
		navNone navDragMode = iota
		navMove
		navResizeL
		navResizeR
	)
	var drag struct {
		mode       navDragMode
		startX     float32
		origStartF float32
		origEndF   float32
		lastW      float32
	}

	totalFrames := func() float32 {
		d := float32(st.Project.DurationFrames)
		if d < 60 {
			d = 300
		}
		return d
	}

	visibleRange := func() (float32, float32) {
		tot := totalFrames()
		zoom := st.TimelineZoomSig.Peek()
		if zoom <= 0.1 {
			zoom = 1
		}
		viewW := st.TimelineViewWSig.Peek()
		if viewW < 100 {
			viewW = 600
		}
		startF := st.TimelinePanSig.Peek() / zoom
		spanF := viewW / zoom
		if startF < 0 {
			startF = 0
		}
		if spanF > tot {
			spanF = tot
			startF = 0
		}
		endF := startF + spanF
		if endF > tot {
			endF = tot
			startF = max(0, tot-spanF)
		}
		return startF, endF
	}

	applyVisibleRange := func(startF, endF float32) {
		tot := totalFrames()
		minSpan := float32(20)
		if endF-startF < minSpan {
			endF = startF + minSpan
		}
		if startF < 0 {
			endF -= startF
			startF = 0
		}
		if endF > tot {
			startF = max(0, startF-(endF-tot))
			endF = tot
		}
		span := max(minSpan, endF-startF)
		viewW := st.TimelineViewWSig.Peek()
		if viewW < 100 {
			viewW = 600
		}
		newZoom := clampF32(viewW/span, 0.5, 18.0)
		st.TimelineZoomSig.Set(newZoom)
		st.TimelinePanSig.Set(max(0, startF*newZoom))
	}

	nav.OnPointer(func(ev ui.PointerEvent) {
		w := drag.lastW
		if w <= 20 {
			w = st.TimelineViewWSig.Peek()
		}
		if w <= 20 {
			w = 600
		}
		pad := float32(8)
		trackW := max(20, w-pad*2)
		tot := totalFrames()
		sF, eF := visibleRange()
		tx0 := pad + (sF/tot)*trackW
		tx1 := pad + (eF/tot)*trackW

		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button != 0 {
				return
			}
			drag.startX = ev.X
			drag.origStartF = sF
			drag.origEndF = eF
			if math.Abs(float64(ev.X-tx0)) <= 9 {
				drag.mode = navResizeL
			} else if math.Abs(float64(ev.X-tx1)) <= 9 {
				drag.mode = navResizeR
			} else if ev.X >= tx0 && ev.X <= tx1 {
				drag.mode = navMove
			} else {
				// Click outside thumb: jump viewport centered on click!
				clickF := clampF32(((ev.X-pad)/trackW)*tot, 0, tot)
				span := eF - sF
				applyVisibleRange(clickF-span*0.5, clickF+span*0.5)
				sF2, eF2 := visibleRange()
				drag.origStartF = sF2
				drag.origEndF = eF2
				drag.mode = navMove
			}
		case ui.PointerMove:
			if drag.mode == navNone {
				return
			}
			df := ((ev.X - drag.startX) / trackW) * tot
			switch drag.mode {
			case navMove:
				span := drag.origEndF - drag.origStartF
				ns := clampF32(drag.origStartF+df, 0, max(0, tot-span))
				applyVisibleRange(ns, ns+span)
			case navResizeL:
				ns := clampF32(drag.origStartF+df, 0, drag.origEndF-20)
				applyVisibleRange(ns, drag.origEndF)
			case navResizeR:
				ne := clampF32(drag.origEndF+df, drag.origStartF+20, tot)
				applyVisibleRange(drag.origStartF, ne)
			}
		case ui.PointerRelease, ui.PointerCancel:
			drag.mode = navNone
		}
	})

	nav.Draw(func(p *ui.Painter, r ui.Rect) {
		drag.lastW = r.W
		pad := float32(8)
		trackW := max(20, r.W-pad*2)
		tot := totalFrames()

		// Full timeline track rail
		rail := ui.Rect{X: r.X + pad, Y: r.Y + 6, W: trackW, H: 8}
		p.Fill(rail, s.RGBA(255, 255, 255, 0.06), theme.RadiusPill)

		// Work Area subtle tint on rail
		wsX := r.X + pad + (float32(st.WorkStartSig.Peek())/tot)*trackW
		weX := r.X + pad + (float32(st.WorkEndSig.Peek())/tot)*trackW
		if weX > wsX {
			p.Fill(ui.Rect{X: wsX, Y: r.Y + 8, W: weX - wsX, H: 4}, s.RGBA(96, 205, 255, 0.22), 2)
		}

		// Draggable visible-range thumb bar + AE zoom handle caps
		sF, eF := visibleRange()
		tx0 := r.X + pad + (sF/tot)*trackW
		tx1 := r.X + pad + (eF/tot)*trackW
		tw := max(18, tx1-tx0)
		thumb := ui.Rect{X: tx0, Y: r.Y + 4, W: tw, H: 12}
		p.Fill(thumb, s.RGBA(255, 255, 255, 0.16), theme.RadiusPill)
		p.Border(thumb, theme.ColorBorderStrong, 1, theme.RadiusPill)

		// Left & Right circular AE zoom handles
		p.Fill(ui.Rect{X: tx0 - 4, Y: r.Y + 6, W: 8, H: 8}, theme.ColorAccent, theme.RadiusPill)
		p.Fill(ui.Rect{X: tx0 + tw - 4, Y: r.Y + 6, W: 8, H: 8}, theme.ColorAccent, theme.RadiusPill)

		// Playhead micro-indicator inside navigator
		px := r.X + pad + (float32(st.FrameSig.Peek())/tot)*trackW
		p.Line(px, r.Y+2, px, r.Y+r.H-2, 1.5, theme.ColorAccent)
	})

	ui.Effect(func() {
		_ = st.FrameSig.Get()
		_ = st.TimelineZoomSig.Get()
		_ = st.TimelinePanSig.Get()
		_ = st.TimelineViewWSig.Get()
		_ = st.WorkStartSig.Get()
		_ = st.WorkEndSig.Get()
		nav.Repaint()
	})
}

func clampF32(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
