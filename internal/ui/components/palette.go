package components

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"avvvi/internal/ui/theme"
)

// CommandItem defines an action searchable in the global Ctrl/Cmd+K Command Palette.
type CommandItem struct {
	ID       string
	Category string
	Title    string
	Hint     string
	Run      func()
}

// FuzzyMatch returns true if every character of needle appears in order inside haystack (case-insensitive).
func FuzzyMatch(haystack, needle string) bool {
	needle = strings.ToLower(strings.TrimSpace(needle))
	if needle == "" {
		return true
	}
	hay := strings.ToLower(haystack)
	ni := 0
	for hi := 0; hi < len(hay) && ni < len(needle); hi++ {
		if hay[hi] == needle[ni] {
			ni++
		}
	}
	return ni == len(needle)
}

// CommandPaletteOverlay renders the floating command palette ONLY in the single window
// whose open condition is true (preventing multi-window simultaneous popups) and clamps
// its width cleanly to fit narrow windows.
func CommandPaletteOverlay(open func() bool, closeFn func(), query *ui.Signal[string], placeholder func() string, emptyLabel func() string, itemsFn func() []CommandItem) {
	ui.Show(open, func() {
		ui.Shortcut(0, ui.KeyEscape, func() {
			closeFn()
			query.Set("")
		})

		scrim := ui.Box().Style(
			s.Position(s.Absolute),
			s.Top(0), s.Left(0), s.Right(0), s.Bottom(0),
			s.Background(s.RGBA(0, 0, 0, 0.36)),
			s.Align(s.Center),
			s.Padding(theme.Space6, theme.Space3, theme.Space3, theme.Space3),
			s.ZIndex(200),
		)
		scrim.OnClick(func() {
			closeFn()
			query.Set("")
		})

		scrim.Children(func() {
			panel := ui.Column().Style(
				s.Width(s.Percent(96)),
				s.MaxWidth(theme.CommandPaletteW),
				s.MaxHeight(theme.CommandPaletteMaxH),
				s.Background(theme.ColorDialogSurface),
				s.BorderWidth(theme.BorderHairline),
				s.BorderColor(theme.ColorBorderStrong),
				s.Radius(theme.RadiusMD),
				s.Shadow(theme.StylePaletteShadow),
				s.Overflow(s.Clip),
			)
			panel.OnClick(func() {})

			panel.Children(func() {
				// Search input header
				ui.Row().Style(
					s.Width(s.Fill),
					s.Height(42),
					s.PaddingX(theme.Space3),
					s.BorderWidth(0, 0, theme.BorderHairline, 0),
					s.BorderColor(theme.ColorBorder),
					s.Align(s.Center),
					s.Gap(theme.Space2),
				).Children(func() {
					ui.Icon(theme.IconSearch).Style(s.Size(14, 14), s.TextColor(theme.ColorTextMuted))

					inp := ui.TextInput(query)
					inp.Placeholder(placeholder)
					inp.Style(
						s.Grow(1),
						s.Font(theme.FontSans),
						s.FontSize(theme.TextBase),
						s.TextColor(theme.ColorTextPrimary),
						s.Background(s.Transparent),
					)
					inp.AutoFocus()
					inp.OnSubmit(func() {
						q := query.Peek()
						for _, it := range itemsFn() {
							if FuzzyMatch(it.Category+" "+it.Title+" "+it.Hint, q) {
								closeFn()
								query.Set("")
								if it.Run != nil {
									it.Run()
								}
								return
							}
						}
					})
				})

				// Clean flat list results
				ui.ScrollView().Style(
					s.Width(s.Fill),
					s.MaxHeight(theme.CommandPaletteMaxH-42),
					s.Padding(theme.Space1),
				).Children(func() {
					ui.Dynamic(func() {
						q := query.Get()
						all := itemsFn()
						filtered := make([]CommandItem, 0, len(all))
						for _, it := range all {
							if FuzzyMatch(it.Category+" "+it.Title+" "+it.Hint, q) {
								filtered = append(filtered, it)
							}
						}
						ui.Column().Style(s.Width(s.Fill), s.Gap(theme.Space05)).Children(func() {
							if len(filtered) == 0 {
								ui.Box().Style(
									s.Width(s.Fill),
									s.Padding(theme.Space4),
									s.Align(s.Center),
									s.Justify(s.Center),
								).Children(func() {
									ui.Text(emptyLabel).Style(
										s.FontSize(theme.TextSM),
										s.TextColor(theme.ColorTextMuted),
									)
								})
								return
							}
							for i, it := range filtered {
								item := it
								bg := s.Transparent
								if i == 0 {
									bg = theme.ColorControlHover
								}
								ui.ButtonBase().Style(
									s.Width(s.Fill),
									s.Height(32),
									s.PaddingX(theme.Space3),
									s.Radius(theme.RadiusXS),
									s.Background(bg),
									s.Align(s.Center),
									s.Justify(s.SpaceBetween),
									s.Cursor(s.CursorPointer),
									s.Hover(s.Background(theme.ColorControlHover)),
								).OnClick(func() {
									closeFn()
									query.Set("")
									if item.Run != nil {
										item.Run()
									}
								}).Children(func() {
									ui.Text(item.Title).Style(
										s.FontSize(theme.TextSM),
										s.TextColor(theme.ColorTextPrimary),
										s.NoWrap(true),
									)
									ui.Text(item.Category).Style(
										s.FontSize(theme.TextXS),
										s.TextColor(theme.ColorTextMuted),
										s.NoWrap(true),
									)
								})
							}
						})
					})
				})
			})
		})
	})
}
