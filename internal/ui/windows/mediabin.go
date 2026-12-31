package windows

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"avvvi/internal/engine"
	"avvvi/internal/graph"
	"avvvi/internal/ui/components"
	"avvvi/internal/ui/theme"
)

// renderMediaBinWindow renders the AE-style Project panel (Compositions, Folders, Footage & Collect Files).
func renderMediaBinWindow(st *StudioState, win func() *mygo.Window) {
	bindAEPRShortcuts(st, WinMediaBin)
	vibrant := theme.ApplyFluentBackdrop()

	ui.Column().Style(theme.StyleWindowContainer(vibrant)).Children(func() {
		components.FluentWindowTitleBar(
			win, theme.IconFolder, "Project",
			func() string {
				_ = st.MediaRevSig.Get()
				st.Project.RLock()
				nc := len(st.Project.Comps)
				nm := len(st.Project.Media)
				st.Project.RUnlock()
				return fmt.Sprintf("— %d comp · %d media", nc, nm)
			},
			false,
			st.MediaTopSig,
			func() { st.TogglePaletteFor(WinMediaBin) },
			func() { st.Manager.SetVisible(WinMediaBin, false) },
		)

		ui.Divider()
		renderMediaBinBody(st)

		components.CommandPaletteOverlay(
			func() bool { return st.PaletteWinSig.Get() == WinMediaBin },
			st.ClosePalette,
			st.PaletteQuerySig,
			func() string { return st.T("pal.placeholder") },
			func() string { return st.T("pal.empty") },
			st.BuildCommands,
		)
	})
}

// renderMediaBinBody renders the AE-style Project bin (Compositions, Folders, Footage, Collect Files).
func renderMediaBinBody(st *StudioState) {
	querySig := ui.NewSignal("")

	ui.Column().Style(theme.StyleFill, s.Grow(1), s.Overflow(s.Clip)).Children(func() {
		// Top Action Bar: + Comp | + Folder | + Import | Collect
		ui.Row().Style(
			s.Width(s.Fill),
			s.Height(36),
			s.PaddingX(theme.Space2+2),
			s.Align(s.Center),
			s.Justify(s.SpaceBetween),
			s.Gap(theme.Space1),
			s.Overflow(s.Clip),
		).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(theme.Space1)).Children(func() {
				components.FluentCommandButton(theme.IconPlus, "Comp", components.ButtonAccent, func() {
					st.OpenCompSettingsDialog("", true)
				})
				components.FluentIconButton(theme.IconFolder, "New Folder", nil, func() {
					st.CreateProjectFolder("")
				})
				components.FluentCommandButton(nil, "Import", components.ButtonNeutral, func() {
					st.ImportMediaDialog(false)
				})
			})
			components.FluentCommandButton(nil, "Collect", components.ButtonSubtle, st.CollectFilesDialog)
		})

		// Search Box
		ui.Row().Style(s.Width(s.Fill), s.Padding(0, theme.Space2+2, theme.Space2, theme.Space2+2)).Children(func() {
			ui.Row().Style(
				s.Width(s.Fill), s.Height(24), s.PaddingX(theme.Space2),
				s.Background(theme.ColorControl), s.BorderWidth(theme.BorderHairline),
				s.BorderColor(theme.ColorBorder), s.Radius(theme.RadiusXS),
				s.Align(s.Center), s.Gap(theme.Space1),
			).Children(func() {
				ui.Icon(theme.IconSearch).Style(s.Size(11, 11), s.TextColor(theme.ColorTextMuted))
				ti := ui.TextInput(querySig)
				ti.Placeholder("Search project...")
				ti.Style(
					s.Grow(1), s.Font(theme.FontSans), s.FontSize(theme.TextXS),
					s.TextColor(theme.ColorTextPrimary), s.Background(s.Transparent),
					s.BorderWidth(0), s.Padding(0),
				)
			})
		})

		ui.Divider()

		// Project Tree: Folders -> Compositions -> Footage
		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
			ui.Dynamic(func() {
				_ = st.MediaRevSig.Get()
				activeComp := st.ActiveCompSig.Get()
				q := querySig.Get()

				st.Project.RLock()
				comps := append([]*engine.Scene(nil), st.Project.Comps...)
				folders := append([]engine.ProjectFolder(nil), st.Project.Folders...)
				assets := append([]*engine.MediaAsset(nil), st.Project.Media...)
				st.Project.RUnlock()

				ui.Column().Style(s.Width(s.Fill), s.Padding(theme.Space1+2, theme.Space2), s.Gap(2)).Children(func() {
					// 1. Folders
					for fi := range folders {
						f := folders[fi]
						folderIdx := fi
						ui.ButtonBase().Style(
							s.Width(s.Fill), s.Height(26), s.PaddingX(theme.Space1+2),
							s.Radius(theme.RadiusXS), s.Align(s.Center), s.Justify(s.SpaceBetween),
							s.Cursor(s.CursorPointer), s.Hover(s.Background(theme.ColorSubtleHover)),
						).OnClick(func() {
							st.Project.Lock()
							if folderIdx < len(st.Project.Folders) {
								st.Project.Folders[folderIdx].Expanded = !st.Project.Folders[folderIdx].Expanded
							}
							st.Project.Unlock()
							st.MediaRevSig.Update(func(v int) int { return v + 1 })
						}).Children(func() {
							ui.Row().Style(s.Align(s.Center), s.Gap(theme.Space1)).Children(func() {
								ic := theme.IconChevronRight
								if f.Expanded {
									ic = theme.IconChevronDown
								}
								ui.Icon(ic).Style(s.Size(10, 10), s.TextColor(theme.ColorTextMuted))
								ui.Icon(theme.IconFolder).Style(s.Size(12, 12), s.TextColor(theme.ColorSocketRGBA))
								ui.Text(f.Name).Style(s.FontSize(theme.TextXS), s.FontWeight(theme.WeightMedium), s.TextColor(theme.ColorTextPrimary))
							})
						})

						if f.Expanded {
							for _, a := range assets {
								if a.FolderID == f.ID && (q == "" || components.FuzzyMatch(a.Name, q)) {
									renderProjectAssetRow(st, a, folders, true)
								}
							}
						}
					}

					// 2. Compositions Section
					ui.Text("COMPOSITIONS").Style(
						theme.StyleMonoTabular, s.FontSize(9.5), s.FontWeight(theme.WeightSemi),
						s.TextColor(theme.ColorTextMuted), s.Padding(theme.Space1, theme.Space1+2, 2, theme.Space1+2),
					)
					for _, cp := range comps {
						c := cp
						if q != "" && !components.FuzzyMatch(c.Name, q) {
							continue
						}
						isAct := c.ID == activeComp
						ui.Row().Style(
							s.Width(s.Fill), s.Height(30), s.PaddingX(theme.Space2),
							s.Radius(theme.RadiusXS), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(theme.Space1),
							s.Background(func() s.Color {
								if isAct {
									return theme.ColorAccentMuted
								}
								return s.Transparent
							}),
							s.Hover(s.Background(theme.ColorSubtleHover)),
						).PopoverMenu(func(m *ui.Menu) {
							m.Item("Open in Timeline").OnClick(func() { st.SelectComp(c.ID) })
							m.Item("Add to Live Graph").OnClick(func() {
								if nd, err := st.AddLiveBridgeNode(graph.KindCompTOP, c.Name, c.ID); err == nil {
									st.SelectLiveNode(nd.ID)
									if st.Manager != nil {
										st.Manager.SetVisible(WinPatch, true)
									}
									st.RenderLiveGraphNow()
								}
							})
							m.Item("Composition Settings").OnClick(func() { st.OpenCompSettingsDialog(c.ID, false) })
							m.Item("Open in New Preview").OnClick(func() {
								if st.Manager != nil {
									st.Manager.OpenNewPreviewWindow("comp:" + c.ID)
								}
							})
							if !isAct {
								m.Separator()
								m.Item("Nest in Active Comp").OnClick(func() { st.AddCompToTimeline(c.ID) })
							}
						}).Children(func() {
							ui.ButtonBase().Style(
								s.Grow(1), s.MinWidth(0), s.Height(26), s.Align(s.Center), s.Justify(s.Start), s.Gap(theme.Space1+2), s.Cursor(s.CursorPointer),
							).Tooltip("Click to open composition in Timeline").OnClick(func() {
								st.SelectComp(c.ID)
							}).Children(func() {
								ui.Icon(theme.IconTimeline).Style(s.Size(12, 12), s.TextColor(func() s.Color {
									if isAct {
										return theme.ColorAccent
									}
									return theme.ColorTextSecondary
								}))
								ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
									ui.Text(c.Name).Style(s.FontSize(theme.TextXS), s.FontWeight(theme.WeightMedium), s.TextColor(theme.ColorTextPrimary), s.NoWrap(true))
									ui.Text(fmt.Sprintf("%dx%d · %.0ffps · %df", c.Width, c.Height, c.FPS, c.DurationFrames)).Style(
										theme.StyleMonoTabular, s.FontSize(9.5), s.TextColor(theme.ColorTextMuted), s.NoWrap(true),
									)
								})
							})
							ui.Row().Style(s.Align(s.Center), s.Gap(2), s.Shrink(0)).Children(func() {
								components.FluentCommandButton(nil, "+ Graph", components.ButtonSubtle, func() {
									if nd, err := st.AddLiveBridgeNode(graph.KindCompTOP, c.Name, c.ID); err == nil {
										st.SelectLiveNode(nd.ID)
										if st.Manager != nil {
											st.Manager.SetVisible(WinPatch, true)
										}
										st.RenderLiveGraphNow()
									}
								})
								if !isAct {
									components.FluentCommandButton(nil, "+ Nest", components.ButtonSubtle, func() {
										st.AddCompToTimeline(c.ID)
									})
								}
							})
						})
					}

					// 3. Root Footage Assets
					ui.Text("FOOTAGE").Style(
						theme.StyleMonoTabular, s.FontSize(9.5), s.FontWeight(theme.WeightSemi),
						s.TextColor(theme.ColorTextMuted), s.Padding(theme.Space2, theme.Space1+2, 2, theme.Space1+2),
					)
					rootCount := 0
					for _, a := range assets {
						if a.FolderID != "" {
							continue
						}
						if q != "" && !components.FuzzyMatch(a.Name, q) {
							continue
						}
						rootCount++
						renderProjectAssetRow(st, a, folders, false)
					}
					if rootCount == 0 && len(assets) == 0 {
						ui.Text("Drop or Import PNG, JPG, MP4, WAV").Style(
							s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextMuted), s.Padding(theme.Space2),
						)
					}
				})
			})
		})

		ui.Divider()

		// Bottom Quick-Action Strip: Pre-Comp + New Layer
		ui.Row().Style(
			s.Width(s.Fill),
			s.Height(30),
			s.PaddingX(theme.Space2),
			s.Align(s.Center),
			s.Justify(s.SpaceBetween),
		).Children(func() {
			components.FluentCommandButton(nil, "Pre-compose", components.ButtonSubtle, func() {
				_, _ = st.PreComposeSelected("")
			})
			components.FluentCommandButton(nil, "New Project...", components.ButtonSubtle, func() {
				st.Manager.SetVisible(WinWelcome, true)
			})
		})
	})
}

func renderProjectAssetRow(st *StudioState, asset *engine.MediaAsset, folders []engine.ProjectFolder, indented bool) {
	meta := strings.ToUpper(string(asset.Kind))
	if asset.Width > 0 && asset.Height > 0 {
		meta = fmt.Sprintf("%s · %dx%d", meta, asset.Width, asset.Height)
	}
	padL := theme.Space2
	if indented {
		padL = 22
	}
	ui.Row().Style(
		s.Width(s.Fill),
		s.Height(30),
		s.Padding(0, theme.Space2, 0, padL),
		s.Radius(theme.RadiusXS),
		s.Align(s.Center),
		s.Justify(s.SpaceBetween),
		s.Gap(theme.Space1),
		s.Hover(s.Background(theme.ColorSubtleHover)),
	).PopoverMenu(func(m *ui.Menu) {
		m.Item("Add to Timeline").OnClick(func() { st.AddMediaAssetToTimeline(asset.ID) })
		m.Item("Open in New Preview").OnClick(func() {
			if st.Manager != nil {
				st.Manager.OpenNewPreviewWindow("media:" + asset.ID)
			}
		})
		if len(folders) > 0 {
			m.Separator()
			m.Submenu("Move to Folder", func(m *ui.Menu) {
				m.Item("Root").OnClick(func() { st.MoveMediaToFolder(asset.ID, "") })
				for _, fl := range folders {
					fid := fl.ID
					m.Item(fl.Name).OnClick(func() { st.MoveMediaToFolder(asset.ID, fid) })
				}
			})
		}
	}).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Text(asset.Name).Style(s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextPrimary), s.NoWrap(true))
			ui.Text(meta).Style(theme.StyleMonoTabular, s.FontSize(9.5), s.TextColor(theme.ColorTextMuted), s.NoWrap(true))
		})
		components.FluentCommandButton(nil, "+", components.ButtonSubtle, func() {
			st.AddMediaAssetToTimeline(asset.ID)
		})
	})
}
