package windows

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"avvvi/internal/engine"
	"avvvi/internal/ui/components"
	"avvvi/internal/ui/theme"
)

// renderFontPickerWithPreview renders a native font selector button that opens a searchable
// popup panel listing ALL installed system fonts with live font-family preview rendering!
func renderFontPickerWithPreview(st *StudioState, fontSig *ui.Signal[string]) {
	openSig := ui.NewSignal(false)
	querySig := ui.NewSignal("")

	ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Overflow(s.Clip), s.Gap(theme.Space1)).Children(func() {
		ui.Row().Style(
			s.Width(s.Fill), s.MinWidth(0), s.Height(28), s.Overflow(s.Clip),
			s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(theme.Space2),
		).Children(func() {
			ui.Text(st.TPeek("ins.font")).Style(
				s.FontSize(theme.TextSM), s.TextColor(theme.ColorTextSecondary),
				s.Shrink(0), s.NoWrap(true),
			)

			ui.ButtonBase().Style(
				s.Grow(1), s.MinWidth(0), s.Height(26), s.PaddingX(theme.Space2),
				s.Overflow(s.Clip),
				s.Background(theme.ColorControl), s.BorderWidth(theme.BorderHairline),
				s.BorderColor(func() s.Color {
					if openSig.Get() {
						return theme.ColorAccent
					}
					return theme.ColorBorder
				}),
				s.Radius(theme.RadiusXS), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(4),
				s.Cursor(s.CursorPointer), s.Hover(s.Background(theme.ColorControlHover)),
			).OnClick(func() {
				openSig.Update(func(v bool) bool { return !v })
			}).Children(func() {
				ui.Box().Style(s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip), s.Align(s.Start), s.Justify(s.Center)).Children(func() {
					ui.Text(func() string {
						v := fontSig.Get()
						if v == "" {
							return "Select Font"
						}
						return v
					}).Style(
						s.Font(func() string { return fontSig.Get() }),
						s.FontSize(theme.TextSM),
						s.TextColor(theme.ColorTextPrimary),
						s.NoWrap(true),
					)
				})
				ui.Icon(func() *ui.SVG {
					if openSig.Get() {
						return theme.IconChevronDown
					}
					return theme.IconChevronRight
				}).Style(s.Size(10, 10), s.Shrink(0), s.TextColor(theme.ColorTextMuted))
			})
		})

		// Live Font Preview Pop-up Panel (strictly clipped to panel width so ultra-wide fonts never overflow!)
		ui.Show(openSig, func() {
			ui.Column().Style(
				s.Width(s.Fill), s.MinWidth(0), s.Overflow(s.Clip),
				s.Background(theme.ColorPanelElevated),
				s.BorderWidth(theme.BorderHairline),
				s.BorderColor(theme.ColorAccent.Alpha(0.55)),
				s.Radius(theme.RadiusSM),
				s.Padding(theme.Space1+2),
				s.Gap(theme.Space1+2),
			).Children(func() {
				// Search Filter
				ui.Row().Style(
					s.Width(s.Fill), s.MinWidth(0), s.Height(24), s.PaddingX(theme.Space2),
					s.Overflow(s.Clip),
					s.Background(theme.ColorControl), s.BorderWidth(theme.BorderHairline),
					s.BorderColor(theme.ColorBorder), s.Radius(theme.RadiusXS),
					s.Align(s.Center), s.Gap(theme.Space1),
				).Children(func() {
					ui.Icon(theme.IconSearch).Style(s.Size(11, 11), s.Shrink(0), s.TextColor(theme.ColorTextMuted))
					ti := ui.TextInput(querySig)
					ti.Placeholder("Search system fonts...")
					ti.Style(
						s.Grow(1), s.MinWidth(0), s.Font(theme.FontSans), s.FontSize(theme.TextXS),
						s.TextColor(theme.ColorTextPrimary), s.Background(s.Transparent),
						s.BorderWidth(0), s.Padding(0),
					)
				})

				// Vertically-Scrollable Clipped Live Preview Font List
				ui.ScrollView().Style(
					s.Width(s.Fill), s.MinWidth(0), s.Height(210),
					s.Overflow(s.Scroll),
				).Children(func() {
					ui.Dynamic(func() {
						q := strings.TrimSpace(querySig.Get())
						cur := fontSig.Get()
						all := engine.ListSystemFonts()

						var matched []engine.SystemFontEntry
						for _, f := range all {
							if q == "" || components.FuzzyMatch(f.Family, q) {
								matched = append(matched, f)
							}
						}
						truncated := false
						if q == "" && len(matched) > 120 {
							matched = matched[:120]
							truncated = true
						}

						ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Overflow(s.Clip), s.Gap(2)).Children(func() {
							if len(matched) == 0 {
								ui.Text("No matching fonts").Style(s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextMuted), s.Padding(theme.Space2))
								return
							}
							for _, item := range matched {
								fam := item.Family
								isCur := strings.EqualFold(fam, cur)
								ui.ButtonBase().Style(
									s.Width(s.Fill), s.MinWidth(0), s.Overflow(s.Clip),
									s.Padding(4, theme.Space2),
									s.Radius(theme.RadiusXS),
									s.Background(func() s.Color {
										if isCur {
											return theme.ColorAccentMuted
										}
										return s.Transparent
									}),
									s.Hover(s.Background(theme.ColorControlHover)),
									s.Cursor(s.CursorPointer),
									s.Align(s.Start),
								).OnClick(func() {
									fontSig.Set(fam)
									openSig.Set(false)
								}).Children(func() {
									ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Overflow(s.Clip), s.Gap(1)).Children(func() {
										ui.Box().Style(s.Width(s.Fill), s.MinWidth(0), s.Overflow(s.Clip), s.Align(s.Start)).Children(func() {
											ui.Text(fam).Style(
												s.Font(theme.FontSans), s.FontSize(9.5),
												s.TextColor(func() s.Color {
													if isCur {
														return theme.ColorAccent
													}
													return theme.ColorTextMuted
												}),
												s.NoWrap(true),
											)
										})
										ui.Box().Style(
											s.Width(s.Fill), s.MinWidth(0), s.Height(20),
											s.Overflow(s.Clip), s.Align(s.Start), s.Justify(s.Center),
										).Children(func() {
											ui.Text("AaBbCc 永あ 123").Style(
												s.Font(fam), s.FontSize(13),
												s.TextColor(theme.ColorTextPrimary),
												s.NoWrap(true),
											)
										})
									})
								})
							}
							if truncated {
								ui.Box().Style(s.Width(s.Fill), s.MinWidth(0), s.Overflow(s.Clip), s.Padding(theme.Space1, theme.Space2)).Children(func() {
									ui.Text(fmt.Sprintf("120 / %d fonts · type to search", len(all))).Style(
										s.FontSize(10), s.TextColor(theme.ColorTextMuted), s.NoWrap(true),
									)
								})
							}
						})
					})
				})
			})
		}, nil)
	})
}

// ensureProjectNote returns the initial content for noteID, creating a new ProjectNote if absent.
func (s *StudioState) ensureProjectNote(noteID, title string) string {
	s.Project.Lock()
	defer s.Project.Unlock()
	for i := range s.Project.Notes {
		if s.Project.Notes[i].ID == noteID {
			return s.Project.Notes[i].Content
		}
	}
	s.Project.Notes = append(s.Project.Notes, engine.ProjectNote{
		ID:      noteID,
		Title:   title,
		Content: "",
	})
	return ""
}

// updateProjectNote saves edited note text into the active project and schedules auto-save.
func (s *StudioState) updateProjectNote(noteID, content string) {
	s.Project.Lock()
	found := false
	for i := range s.Project.Notes {
		if s.Project.Notes[i].ID == noteID {
			s.Project.Notes[i].Content = content
			found = true
			break
		}
	}
	if !found {
		s.Project.Notes = append(s.Project.Notes, engine.ProjectNote{
			ID:      noteID,
			Title:   "Notes",
			Content: content,
		})
	}
	s.Project.Unlock()
	s.UnsavedSig.Set(true)
	s.ScheduleAutoSave()
}

// renderNotesWindow renders a clean, minimal multi-instance Notes panel supporting Enter newlines!
func renderNotesWindow(st *StudioState, noteID, title string, topSig *ui.Signal[bool], win func() *mygo.Window, onClose func()) {
	vibrant := theme.ApplyFluentBackdrop()
	textSig := ui.NewSignal(st.ensureProjectNote(noteID, title))

	ui.Column().Style(theme.StyleWindowContainer(vibrant)).Children(func() {
		components.FluentWindowTitleBar(
			win, theme.IconText, title,
			func() string { return "" },
			false, topSig, nil, onClose,
		)
		ui.Divider()

		// Minimal Notes Canvas: full-bleed multi-line TextArea supporting Enter for newlines
		ta := ui.TextArea(textSig)
		ta.Placeholder("Write notes here... Press Enter for a new line")
		ta.Style(
			s.Width(s.Fill),
			s.Grow(1),
			s.Padding(theme.Space3),
			s.Background(s.Transparent),
			s.BorderWidth(0),
			s.Font(theme.FontSans),
			s.FontSize(theme.TextSM),
			s.TextColor(theme.ColorTextPrimary),
		)
		ta.OnChange(func() {
			st.updateProjectNote(noteID, textSig.Peek())
		})

		ui.Divider()

		// Minimal Footer: spawn unlimited additional Notes windows
		ui.Row().Style(
			s.Width(s.Fill), s.Height(28), s.PaddingX(theme.Space2+2),
			s.Align(s.Center), s.Justify(s.SpaceBetween),
		).Children(func() {
			ui.Text(func() string {
				n := len([]rune(textSig.Get()))
				return fmt.Sprintf("%d chars", n)
			}).Style(theme.StyleMonoTabular, s.FontSize(10), s.TextColor(theme.ColorTextMuted))

			components.FluentCommandButton(theme.IconPlus, "New Note", components.ButtonSubtle, func() {
				if st.Manager != nil {
					st.Manager.OpenNewNotesWindow("")
				}
			})
		})
	})
}
