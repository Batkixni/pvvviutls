package windows

import (
	"fmt"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"avvvi/internal/ui/theme"
)

// renderModeBarWindow renders the dedicated standalone compact Studio / Live mode switcher
// and quick workspace launcher panel (independent from Timeline so Timeline stays clean!).
func renderModeBarWindow(st *StudioState, win func() *mygo.Window) {
	bindAEPRShortcuts(st, WinModeBar)
	vibrant := theme.ApplyFluentBackdrop()

	winPill := func(label string, active func() bool, onClick func()) {
		ui.ButtonBase().Style(
			s.Height(22),
			s.PaddingX(theme.Space1+2),
			s.Radius(theme.RadiusXS),
			s.Background(func() s.Color {
				if active() {
					return theme.ColorControlHover
				}
				return s.Transparent
			}),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Cursor(s.CursorPointer),
			s.Hover(s.Background(theme.ColorSubtleHover)),
		).OnClick(onClick).Children(func() {
			ui.Text(label).Style(
				s.Font(theme.FontSans),
				s.FontSize(10.5),
				s.TextColor(func() s.Color {
					if active() {
						return theme.ColorAccent
					}
					return theme.ColorTextMuted
				}),
				s.NoWrap(true),
			)
		})
	}

	bar := ui.Current().TitleBar()
	ui.Row().Style(s.Dynamic(func() s.Attr {
		b := bar.Get()
		h := float32(42)
		if b.Height > h {
			h = b.Height
		}
		return s.Of(
			theme.StyleWindowContainer(vibrant),
			s.Width(s.Fill),
			s.Height(h),
			s.Padding(0, b.Right+theme.Space2, 0, b.Left+theme.Space2),
			s.Align(s.Center),
			s.Justify(s.SpaceBetween),
			s.Gap(theme.Space2),
			s.Overflow(s.Clip),
		)
	})).DragWindow().Children(func() {
		// Left: Dedicated Studio | Live Switcher + Quick Panel Toggles
		ui.Row().Style(s.Align(s.Center), s.Gap(theme.Space1+2), s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
			renderWorkspaceProfileSwitcher(st)

			ui.Box().Style(s.Width(1), s.Height(16), s.Background(theme.ColorBorder))

			winPill("Preview", st.PreviewVisSig.Get, func() { st.Manager.ToggleWindow(WinPreview) })
			winPill("Timeline", func() bool { return st.Manager != nil && st.Manager.IsVisible(WinTimeline) }, func() { st.Manager.ToggleWindow(WinTimeline) })
			winPill("Nodes", st.PatchVisSig.Get, func() { st.Manager.ToggleWindow(WinPatch) })
			winPill("Inspector", st.InspectorVisSig.Get, func() { st.Manager.ToggleWindow(WinInspector) })
			winPill("Effects", st.EffectsVisSig.Get, func() { st.Manager.ToggleWindow(WinEffects) })
			winPill("Project", st.MediaVisSig.Get, func() { st.Manager.ToggleWindow(WinMediaBin) })
			winPill("Mapping", st.ProjMapVisSig.Get, func() { st.Manager.ToggleWindow(WinProjectionMap) })
		})

		// Right: Fullscreen Projection Output + Live RAM indicator + One-Click Free RAM
		ui.Row().Style(s.Align(s.Center), s.Gap(theme.Space1), s.Shrink(0)).Children(func() {
			ui.ButtonBase().Style(
				s.Height(22),
				s.PaddingX(theme.Space2),
				s.Radius(theme.RadiusXS),
				s.Background(theme.ColorControl),
				s.BorderWidth(theme.BorderHairline),
				s.BorderColor(theme.ColorBorder),
				s.Align(s.Center),
				s.Gap(4),
				s.Cursor(s.CursorPointer),
				s.Hover(s.Background(theme.ColorControlHover)),
			).Tooltip("Open Projection Mapping editor or fullscreen projector output").PopoverMenuButton(func(m *ui.Menu) {
				m.Item("Projection Mapping Editor...").OnClick(func() {
					if st.Manager != nil {
						st.Manager.SetVisible(WinProjectionMap, true)
					}
				})
				m.Separator()
				populateProjectionMonitorMenu(st, m)
				m.Separator()
				m.Item("Toggle Calibration Grid").OnClick(func() {
					st.WarpGridSig.Set(!st.WarpGridSig.Peek())
					st.ForceRefreshProjectionOutput()
				})
				m.Item("Toggle Test Card").OnClick(func() {
					st.WarpTestPatternSig.Set(!st.WarpTestPatternSig.Peek())
					st.ForceRefreshProjectionOutput()
				})
				m.Item("Toggle Blackout").OnClick(func() {
					st.WarpBlackoutSig.Set(!st.WarpBlackoutSig.Peek())
					st.ForceRefreshProjectionOutput()
				})
			}).Children(func() {
				ui.Text("Output").Style(s.Font(theme.FontSans), s.FontSize(10.5), s.TextColor(theme.ColorAccent), s.NoWrap(true))
			})

			ui.ButtonBase().Style(
				s.Height(22),
				s.PaddingX(theme.Space2),
				s.Radius(theme.RadiusXS),
				s.Background(theme.ColorControl),
				s.BorderWidth(theme.BorderHairline),
				s.BorderColor(theme.ColorBorder),
				s.Align(s.Center),
				s.Gap(4),
				s.Cursor(s.CursorPointer),
				s.Hover(s.Background(theme.ColorControlHover)),
			).Tooltip("Release RAM preview & decoded video caches back to Windows").OnClick(func() {
				st.PurgeRAMCache()
			}).Children(func() {
				ui.Text(func() string {
					_ = st.CacheRevSig.Get()
					return fmt.Sprintf("RAM %d MB · Free", st.RAMUsageMBSig.Get())
				}).Style(
					theme.StyleMonoTabular,
					s.FontSize(10.5),
					s.TextColor(theme.ColorTextSecondary),
					s.NoWrap(true),
				)
			})
		})
	})
}
