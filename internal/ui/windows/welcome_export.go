package windows

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"avvvi/internal/engine"
	"avvvi/internal/export"
	"avvvi/internal/ui/components"
	"avvvi/internal/ui/theme"
)

// renderWelcomeWindow builds the dedicated Opening Panel shown exclusively on app launch:
// New Project, Open Project, and Recent Projects (no pre-loaded demo project!).
func renderWelcomeWindow(st *StudioState, win func() *mygo.Window) {
	vibrant := theme.ApplyFluentBackdrop()

	projNameSig := ui.NewSignal("Untitled Project")
	compNameSig := ui.NewSignal("Main Comp")
	presetSig := ui.NewSignal("1920x1080 Full HD")
	wSig := ui.NewSignal(float64(1920))
	hSig := ui.NewSignal(float64(1080))
	fpsSig := ui.NewSignal("60")
	durHourSig := ui.NewSignal(float64(0))
	durMinSig := ui.NewSignal(float64(0))
	durSecSig := ui.NewSignal(float64(10))
	stackSig := ui.NewSignal("Top Layer on Top")

	ui.Watch(presetSig.Get, func(lbl, prev string) {
		if prev == "" || lbl == prev {
			return
		}
		applyResPreset(lbl, wSig, hSig)
	})

	ui.Column().Style(theme.StyleWindowContainer(vibrant)).Children(func() {
		components.FluentWindowTitleBar(
			win, theme.IconTimeline, "PVVVIUTLS",
			func() string { return "— Start" },
			false, nil, nil,
			func() {
				if st.Manager != nil {
					if st.Manager.editorEntered {
						st.Manager.SetVisible(WinWelcome, false)
					} else {
						st.Manager.Shutdown()
					}
				}
			},
		)
		ui.Divider()

		ui.ScrollView().Style(theme.StyleFill, s.Grow(1)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(theme.Space4, theme.Space6), s.Gap(theme.Space4)).Children(func() {
				// Hero Banner + Open Project Button
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(theme.Space3)).Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(theme.Space3)).Children(func() {
						if logo := getAppLogo(); logo != nil {
							ui.Image(func() ui.ImageSource { return logo }).Style(s.Size(42, 42))
						}
						ui.Column().Style(s.Gap(2)).Children(func() {
							ui.Text("PVVVIUTLS Studio").Style(s.FontSize(18), s.FontWeight(theme.WeightBold), s.TextColor(theme.ColorTextPrimary))
							ui.Text("Motion Graphics · Compositor · Operator Graph").Style(s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextMuted))
						})
					})
					components.FluentCommandButton(theme.IconFolder, "Open Project", components.ButtonNeutral, func() {
						go func() {
							paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
								Title: "Open PVVVIUTLS Project",
								Filters: []mygo.FileFilter{
									{Name: "PVVVIUTLS Project", Extensions: []string{"pvv", "avvvi"}},
								},
							})
							if err == nil && len(paths) > 0 && st.Manager != nil {
								st.Manager.RunOnMain(func() {
									if st.OpenProjectFile(paths[0]) == nil {
										st.Manager.EnterEditor()
									}
								})
							}
						}()
					})
				})

				ui.Divider()

				// Recent Projects List
				ui.Column().Style(s.Width(s.Fill), s.Gap(theme.Space1+2)).Children(func() {
					inspectorSectionTitle("Recent Projects")
					ui.Dynamic(func() {
						_ = st.RecentRevSig.Get()
						recents := st.RecentProjects
						if len(recents) == 0 {
							ui.Text("No recent projects yet. Create a new project below or drop a .pvv file here.").Style(
								s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextMuted), s.PaddingY(theme.Space1),
							)
							return
						}
						ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
							maxShow := min(5, len(recents))
							for i := 0; i < maxShow; i++ {
								rec := recents[i]
								ui.ButtonBase().Style(
									s.Width(s.Fill), s.Height(34), s.PaddingX(theme.Space2+2),
									s.Background(theme.ColorControl), s.BorderWidth(theme.BorderHairline),
									s.BorderColor(theme.ColorBorderSubtle), s.Radius(theme.RadiusXS),
									s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(theme.Space2),
									s.Cursor(s.CursorPointer), s.Hover(s.Background(theme.ColorControlHover)),
								).OnClick(func() {
									if st.OpenProjectFile(rec.Path) == nil && st.Manager != nil {
										st.Manager.EnterEditor()
									}
								}).Children(func() {
									ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
										ui.Text(rec.Name).Style(s.FontSize(theme.TextXS), s.FontWeight(theme.WeightMedium), s.TextColor(theme.ColorTextPrimary), s.NoWrap(true))
										ui.Text(rec.Path).Style(theme.StyleMonoTabular, s.FontSize(9.5), s.TextColor(theme.ColorTextMuted), s.NoWrap(true))
									})
									ui.Text(rec.UpdatedAt).Style(theme.StyleMonoTabular, s.FontSize(9.5), s.TextColor(theme.ColorTextMuted), s.NoWrap(true))
								})
							}
						})
					})
				})

				ui.Divider()

				// New Project & Main Composition Setup
				ui.Column().Style(s.Width(s.Fill), s.Gap(theme.Space2)).Children(func() {
					inspectorSectionTitle("New Project")

					formTextRow("Project Name", projNameSig, 220)
					formTextRow("Main Composition", compNameSig, 220)

					ui.Row().Style(s.Width(s.Fill), s.Height(28), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
						ui.Text("Preset").Style(s.FontSize(theme.TextSM), s.TextColor(theme.ColorTextSecondary))
						ui.Select(presetSig, resPresetLabels()).Label("Preset").Style(s.Width(220))
					})

					components.ScrubbableInput(components.ScrubbableProps{
						Label: "Width", Unit: "px", Default: 1920, Min: 160, Max: 7680, Step: 2,
						Read: func() float64 { return wSig.Get() }, OnChange: func(v float64) { wSig.Set(v) },
					})
					components.ScrubbableInput(components.ScrubbableProps{
						Label: "Height", Unit: "px", Default: 1080, Min: 90, Max: 4320, Step: 2,
						Read: func() float64 { return hSig.Get() }, OnChange: func(v float64) { hSig.Set(v) },
					})
					ui.Row().Style(s.Width(s.Fill), s.Height(28), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
						ui.Text("Frame Rate").Style(s.FontSize(theme.TextSM), s.TextColor(theme.ColorTextSecondary))
						ui.Select(fpsSig, []string{"24", "30", "60", "120"}).Label("FPS").Style(s.Width(134))
					})
					renderDurationHMSRow(durHourSig, durMinSig, durSecSig)
					ui.Row().Style(s.Width(s.Fill), s.Height(28), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
						ui.Text("Layer Stacking Order").Style(s.FontSize(theme.TextSM), s.TextColor(theme.ColorTextSecondary))
						ui.Select(stackSig, []string{"Top Layer on Top", "Bottom Layer on Top"}).Label("Stack").Style(s.Width(186))
					})
				})
			})
		})

		ui.Divider()

		// Fixed Action Footer so "Create New Project" is ALWAYS visible without scrolling
		ui.Row().Style(s.Width(s.Fill), s.Padding(theme.Space3, theme.Space6), s.Align(s.Center), s.Justify(s.End), s.Gap(theme.Space2)).Children(func() {
			components.FluentCommandButton(theme.IconPlus, "Create New Project", components.ButtonAccent, func() {
				fps := parseFPSChoice(fpsSig.Peek())
				durFrames := durationHMSToFrames(durHourSig.Peek(), durMinSig.Peek(), durSecSig.Peek(), fps)
				st.CreateNewProject(
					projNameSig.Peek(),
					compNameSig.Peek(),
					int(wSig.Peek()),
					int(hSig.Peek()),
					fps,
					durFrames,
					stackSig.Peek() == "Top Layer on Top",
				)
				if st.Manager != nil {
					st.Manager.EnterEditor()
				}
			})
		})
	})
}

// renderCompSettingsWindow builds the per-composition dialog used for BOTH
// creating a new Composition (+ Comp) AND editing an existing Comp via right-click in Project!
func renderCompSettingsWindow(st *StudioState, win func() *mygo.Window) {
	ui.Shortcut(0, ui.KeyEscape, func() { st.Manager.SetVisible(WinCompSettings, false) })
	vibrant := theme.ApplyFluentBackdrop()

	ui.Column().Style(theme.StyleWindowContainer(vibrant)).Children(func() {
		components.FluentWindowTitleBar(
			win, theme.IconTimeline, "Composition Settings",
			func() string {
				if st.CompDialogCreateSig.Get() {
					return "— New Composition"
				}
				return "— Edit Composition"
			},
			false, nil, nil,
			func() { st.Manager.SetVisible(WinCompSettings, false) },
		)
		ui.Divider()

		ui.ScrollView().Style(theme.StyleFill, s.Grow(1)).Children(func() {
			ui.Dynamic(func() {
				_ = st.CompDialogRevSig.Get()
				createNew := st.CompDialogCreateSig.Get()
				targetID := st.CompDialogTargetSig.Get()

				initName := fmt.Sprintf("Comp %d", len(st.Project.Comps)+1)
				initW, initH := st.Project.Width, st.Project.Height
				if initW <= 0 {
					initW, initH = 1920, 1080
				}
				initFPS := st.Project.FPS
				if initFPS <= 0 {
					initFPS = 60
				}
				initDur := st.Project.DurationFrames
				if initDur <= 0 {
					initDur = 300
				}
				initMB := false
				initShutter := 180.0
				initSlow := 0.0

				if !createNew && targetID != "" {
					st.Project.RLock()
					if sc := st.Project.CompByID(targetID); sc != nil {
						initName = sc.Name
						if sc.Width > 0 && sc.Height > 0 {
							initW, initH = sc.Width, sc.Height
						}
						if sc.FPS > 0 {
							initFPS = sc.FPS
						}
						if sc.DurationFrames > 0 {
							initDur = sc.DurationFrames
						}
						initMB = sc.MotionBlurEnabled
						if sc.ShutterAngle > 0 {
							initShutter = sc.ShutterAngle
						}
						initSlow = sc.SlowShutterFPS
					}
					st.Project.RUnlock()
				}

				nameSig := ui.NewSignal(initName)
				presetSig := ui.NewSignal(presetLabelForDims(initW, initH))
				wSig := ui.NewSignal(float64(initW))
				hSig := ui.NewSignal(float64(initH))
				fpsSig := ui.NewSignal(fmt.Sprintf("%.0f", initFPS))
				initTotalSec := int(float64(initDur)/initFPS + 0.5)
				if initTotalSec < 1 {
					initTotalSec = 10
				}
				durHourSig := ui.NewSignal(float64(initTotalSec / 3600))
				durMinSig := ui.NewSignal(float64((initTotalSec % 3600) / 60))
				durSecSig := ui.NewSignal(float64(initTotalSec % 60))
				mbSig := ui.NewSignal(initMB)
				shutterSig := ui.NewSignal(initShutter)
				slowInit := "Off"
				if initSlow > 0 {
					slowInit = fmt.Sprintf("%.0f fps", initSlow)
				}
				slowSig := ui.NewSignal(slowInit)

				ui.Watch(presetSig.Get, func(lbl, prev string) {
					if prev == "" || lbl == prev {
						return
					}
					applyResPreset(lbl, wSig, hSig)
				})

				ui.Column().Style(s.Width(s.Fill), s.Padding(theme.Space4, theme.Space6), s.Gap(theme.Space2+2)).Children(func() {
					inspectorSectionTitle("Geometry & Timing")
					formTextRow("Composition Name", nameSig, 210)
					ui.Row().Style(s.Width(s.Fill), s.Height(28), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
						ui.Text("Preset").Style(s.FontSize(theme.TextSM), s.TextColor(theme.ColorTextSecondary))
						ui.Select(presetSig, resPresetLabels()).Label("Preset").Style(s.Width(210))
					})
					components.ScrubbableInput(components.ScrubbableProps{
						Label: "Width", Unit: "px", Default: float64(initW), Min: 160, Max: 7680, Step: 2,
						Read: func() float64 { return wSig.Get() }, OnChange: func(v float64) { wSig.Set(v) },
					})
					components.ScrubbableInput(components.ScrubbableProps{
						Label: "Height", Unit: "px", Default: float64(initH), Min: 90, Max: 4320, Step: 2,
						Read: func() float64 { return hSig.Get() }, OnChange: func(v float64) { hSig.Set(v) },
					})
					ui.Row().Style(s.Width(s.Fill), s.Height(28), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
						ui.Text("Frame Rate").Style(s.FontSize(theme.TextSM), s.TextColor(theme.ColorTextSecondary))
						ui.Select(fpsSig, []string{"24", "30", "60", "120"}).Label("FPS").Style(s.Width(134))
					})
					renderDurationHMSRow(durHourSig, durMinSig, durSecSig)

					ui.Divider()
					inspectorSectionTitle("Shutter & Motion Blur")
					ui.Row().Style(s.Width(s.Fill), s.Height(28), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
						ui.Text("Motion Blur").Style(s.FontSize(theme.TextSM), s.TextColor(theme.ColorTextSecondary))
						ui.Switch(mbSig, "").Label("Motion Blur")
					})
					components.ScrubbableInput(components.ScrubbableProps{
						Label: "Shutter Angle", Unit: "°", Default: initShutter, Min: 0, Max: 360, Step: 5,
						Read: func() float64 { return shutterSig.Get() }, OnChange: func(v float64) { shutterSig.Set(v) },
					})
					ui.Row().Style(s.Width(s.Fill), s.Height(28), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
						ui.Text("Slow Shutter").Style(s.FontSize(theme.TextSM), s.TextColor(theme.ColorTextSecondary))
						ui.Select(slowSig, []string{"Off", "24 fps", "15 fps", "12 fps", "8 fps"}).Label("Slow Shutter").Style(s.Width(150))
					})

					ui.Divider()
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.End), s.Gap(theme.Space2), s.PaddingTop(theme.Space1)).Children(func() {
						components.FluentCommandButton(nil, "Cancel", components.ButtonSubtle, func() {
							st.Manager.SetVisible(WinCompSettings, false)
						})
						btnLabel := "Apply Settings"
						if createNew {
							btnLabel = "Create Composition"
						}
						components.FluentCommandButton(nil, btnLabel, components.ButtonAccent, func() {
							fps := parseFPSChoice(fpsSig.Peek())
							durFrames := durationHMSToFrames(durHourSig.Peek(), durMinSig.Peek(), durSecSig.Peek(), fps)
							sf := parseSlowShutterChoice(slowSig.Peek())
							if createNew {
								cid := st.CreateComp(nameSig.Peek(), "", int(wSig.Peek()), int(hSig.Peek()), fps, durFrames, true)
								st.UpdateCompSettings(cid, nameSig.Peek(), int(wSig.Peek()), int(hSig.Peek()), fps, durFrames, mbSig.Peek(), shutterSig.Peek(), sf)
							} else {
								st.UpdateCompSettings(targetID, nameSig.Peek(), int(wSig.Peek()), int(hSig.Peek()), fps, durFrames, mbSig.Peek(), shutterSig.Peek(), sf)
							}
							st.Manager.SetVisible(WinCompSettings, false)
						})
					})
				})
			})
		})
	})
}

func renderDurationHMSRow(hourSig, minSig, secSig *ui.Signal[float64]) {
	hmsBox := func(sig *ui.Signal[float64], unit string, maxV int) {
		var dragging bool
		var startX float32
		var origV float64
		editing := ui.NewSignal(false)
		buf := ui.NewSignal("")

		ui.Show(editing,
			func() {
				ti := ui.TextInput(buf)
				ti.Style(
					s.Width(66), s.Height(25), s.PaddingX(6),
					s.Background(theme.ColorInputActive), s.BorderWidth(1), s.BorderColor(theme.ColorAccent),
					s.Radius(theme.RadiusXS), theme.StyleMonoTabular, s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextPrimary),
				)
				ti.AutoFocus()
				ti.OnSubmit(func() {
					if v, err := components.EvalMathExpression(buf.Peek()); err == nil {
						if v < 0 {
							v = 0
						}
						if v > float64(maxV) {
							v = float64(maxV)
						}
						sig.Set(float64(int(v + 0.5)))
					}
					editing.Set(false)
				})
				ti.OnKey(func(ev ui.KeyEvent) bool {
					if ev.Key == ui.KeyEscape {
						editing.Set(false)
						return true
					}
					return false
				})
			},
			func() {
				box := ui.Row().Style(
					s.Width(66), s.Height(25), s.PaddingX(8),
					s.Background(theme.ColorControl), s.BorderWidth(theme.BorderHairline),
					s.BorderColor(theme.ColorBorder), s.Radius(theme.RadiusXS),
					s.Align(s.Center), s.Justify(s.End), s.Cursor(s.CursorResizeEW),
					s.Hover(s.Background(theme.ColorControlHover), s.BorderColor(theme.ColorBorderStrong)),
				).Tooltip("Drag or double-click to edit")
				box.OnPointer(func(ev ui.PointerEvent) {
					switch ev.Kind {
					case ui.PointerPress:
						if ev.Button != 0 {
							return
						}
						if ev.Clicks >= 2 {
							buf.Set(fmt.Sprintf("%d", int(sig.Peek())))
							editing.Set(true)
							return
						}
						dragging = true
						startX = ev.Window.X
						origV = sig.Peek()
					case ui.PointerMove:
						if !dragging {
							return
						}
						next := origV + float64(ev.Window.X-startX)*0.25
						if next < 0 {
							next = 0
						}
						if next > float64(maxV) {
							next = float64(maxV)
						}
						sig.Set(float64(int(next + 0.5)))
					case ui.PointerRelease, ui.PointerCancel:
						dragging = false
					}
				})
				box.Children(func() {
					ui.Text(func() string {
						return fmt.Sprintf("%d %s", int(sig.Get()), unit)
					}).Style(theme.StyleMonoTabular, s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextPrimary), s.NoWrap(true))
				})
			},
		)
	}

	ui.Row().Style(s.Width(s.Fill), s.Height(28), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(theme.Space2)).Children(func() {
		ui.Text("Duration").Style(s.FontSize(theme.TextSM), s.TextColor(theme.ColorTextSecondary))
		ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
			hmsBox(hourSig, "h", 23)
			hmsBox(minSig, "m", 59)
			hmsBox(secSig, "s", 59)
		})
	})
}

func durationHMSToFrames(hours, mins, secs, fps float64) int {
	if fps <= 0 {
		fps = 60
	}
	totalSec := int(hours)*3600 + int(mins)*60 + int(secs)
	if totalSec < 1 {
		totalSec = 1
	}
	return int(float64(totalSec)*fps + 0.5)
}

func formTextRow(label string, sig *ui.Signal[string], w float32) {
	ui.Row().Style(s.Width(s.Fill), s.Height(28), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
		ui.Text(label).Style(s.FontSize(theme.TextSM), s.TextColor(theme.ColorTextSecondary))
		ti := ui.TextInput(sig)
		ti.Style(
			s.Width(w), s.Height(26), s.PaddingX(theme.Space2),
			s.Background(theme.ColorControl), s.BorderWidth(theme.BorderHairline),
			s.BorderColor(theme.ColorBorder), s.Radius(theme.RadiusXS),
			s.FontSize(theme.TextSM), s.TextColor(theme.ColorTextPrimary),
		)
	})
}

func resPresetLabels() []string {
	return []string{
		"1920x1080 Full HD",
		"1280x720 HD",
		"3840x2160 4K UHD",
		"1080x1920 Vertical 9:16",
		"1080x1080 Square",
		"640x360 Draft",
	}
}

func presetLabelForDims(w, h int) string {
	switch {
	case w == 3840 && h == 2160:
		return "3840x2160 4K UHD"
	case w == 1280 && h == 720:
		return "1280x720 HD"
	case w == 1080 && h == 1920:
		return "1080x1920 Vertical 9:16"
	case w == 1080 && h == 1080:
		return "1080x1080 Square"
	case w == 640 && h == 360:
		return "640x360 Draft"
	default:
		return "1920x1080 Full HD"
	}
}

func applyResPreset(lbl string, wSig, hSig *ui.Signal[float64]) {
	switch lbl {
	case "3840x2160 4K UHD":
		wSig.Set(3840)
		hSig.Set(2160)
	case "1280x720 HD":
		wSig.Set(1280)
		hSig.Set(720)
	case "1080x1920 Vertical 9:16":
		wSig.Set(1080)
		hSig.Set(1920)
	case "1080x1080 Square":
		wSig.Set(1080)
		hSig.Set(1080)
	case "640x360 Draft":
		wSig.Set(640)
		hSig.Set(360)
	default:
		wSig.Set(1920)
		hSig.Set(1080)
	}
}

func parseFPSChoice(s string) float64 {
	switch s {
	case "24":
		return 24
	case "30":
		return 30
	case "120":
		return 120
	default:
		return 60
	}
}

func parseSlowShutterChoice(s string) float64 {
	switch s {
	case "24 fps":
		return 24
	case "15 fps":
		return 15
	case "12 fps":
		return 12
	case "8 fps":
		return 8
	default:
		return 0
	}
}

// renderExportWindow builds the dedicated Export / Render Queue configuration window.
func renderExportWindow(st *StudioState, win func() *mygo.Window) {
	ui.Shortcut(0, ui.KeyEscape, func() { st.Manager.SetVisible(WinExport, false) })
	vibrant := theme.ApplyFluentBackdrop()

	outPathSig := ui.NewSignal("pvvviutls_export.mp4")
	codecSig := ui.NewSignal("MP4 H.264")
	resSig := ui.NewSignal("Comp Size")
	rangeSig := ui.NewSignal("Work Area")
	crfSig := ui.NewSignal(float64(18))
	bitrateSig := ui.NewSignal(float64(0))
	mbSig := ui.NewSignal(st.MotionBlurSig.Peek())

	ui.Watch(codecSig.Get, func(lbl, prev string) {
		if prev == "" || lbl == prev {
			return
		}
		base := strings.TrimSuffix(outPathSig.Peek(), filepath.Ext(outPathSig.Peek()))
		switch lbl {
		case "WebM VP9 Alpha":
			outPathSig.Set(base + ".webm")
		case "MOV ProRes 4444":
			outPathSig.Set(base + ".mov")
		case "Animated GIF":
			outPathSig.Set(base + ".gif")
		case "PNG Sequence":
			outPathSig.Set(base + "_%04d.png")
		default:
			outPathSig.Set(base + ".mp4")
		}
	})

	ui.Column().Style(theme.StyleWindowContainer(vibrant)).Children(func() {
		components.FluentWindowTitleBar(
			win, theme.IconExport, "Export",
			func() string { return "— Render Queue" },
			false, st.ExportTopSig, nil,
			func() { st.Manager.SetVisible(WinExport, false) },
		)
		ui.Divider()

		ui.ScrollView().Style(theme.StyleFill, s.Grow(1)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(theme.Space4, theme.Space6), s.Gap(theme.Space3)).Children(func() {
				inspectorSectionTitle("Output Settings")

				// Output path + Browse button
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(theme.Space2)).Children(func() {
					ti := ui.TextInput(outPathSig)
					ti.Style(
						s.Grow(1), s.Height(28), s.PaddingX(theme.Space2),
						s.Background(theme.ColorControl), s.BorderWidth(theme.BorderHairline),
						s.BorderColor(theme.ColorBorder), s.Radius(theme.RadiusXS),
						theme.StyleMonoTabular, s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextPrimary),
					)
					components.FluentCommandButton(nil, "Browse...", components.ButtonNeutral, func() {
						go func() {
							p, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
								Title:       "Export Output File",
								DefaultPath: outPathSig.Peek(),
							})
							if err == nil && p != "" && st.Manager != nil {
								st.Manager.RunOnMain(func() { outPathSig.Set(p) })
							}
						}()
					})
				})

				ui.Row().Style(s.Width(s.Fill), s.Height(28), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
					ui.Text("Format & Codec").Style(s.FontSize(theme.TextSM), s.TextColor(theme.ColorTextSecondary))
					ui.Select(codecSig, []string{"MP4 H.264 GPU", "MP4 H.264", "WebM VP9 Alpha", "MOV ProRes 4444", "Animated GIF", "PNG Sequence"}).
						Label("Codec").Style(s.Width(190))
				})

				ui.Row().Style(s.Width(s.Fill), s.Height(28), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
					ui.Text("Resolution").Style(s.FontSize(theme.TextSM), s.TextColor(theme.ColorTextSecondary))
					ui.Select(resSig, []string{"Comp Size", "Half", "1920x1080", "1280x720"}).
						Label("Resolution").Style(s.Width(190))
				})

				ui.Row().Style(s.Width(s.Fill), s.Height(28), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
					ui.Text("Render Range").Style(s.FontSize(theme.TextSM), s.TextColor(theme.ColorTextSecondary))
					ui.Select(rangeSig, []string{"Work Area", "Entire Composition"}).
						Label("Range").Style(s.Width(190))
				})

				components.ScrubbableInput(components.ScrubbableProps{
					Label: "CRF Quality", Default: 18, Min: 8, Max: 34, Step: 1,
					Read: func() float64 { return crfSig.Get() }, OnChange: func(v float64) { crfSig.Set(v) },
				})
				components.ScrubbableInput(components.ScrubbableProps{
					Label: "Target Bitrate", Unit: "kbps", Default: 0, Min: 0, Max: 80000, Step: 500,
					Read: func() float64 { return bitrateSig.Get() }, OnChange: func(v float64) { bitrateSig.Set(v) },
				})

				ui.Row().Style(s.Width(s.Fill), s.Height(28), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
					ui.Text("Enable Motion Blur for Render").Style(s.FontSize(theme.TextSM), s.TextColor(theme.ColorTextSecondary))
					ui.Switch(mbSig, "").Label("Motion Blur")
				})

				ui.Divider()

				// Live Export Progress Panel
				ui.Dynamic(func() {
					_ = st.ExportRevSig.Get()
					prog := st.Exporter.Progress()
					if prog.Running || prog.Done || prog.Error != "" {
						renderExportStrip(prog.FramesDone, prog.TotalFrames, prog.OutputPath, prog.Error, prog.Done, prog.Running, prog.Elapsed.Seconds())
					} else {
						ui.Text(fmt.Sprintf("Ready · %dx%d @ %.0f fps · %d frames",
							st.Project.Width, st.Project.Height, st.Project.FPS, st.WorkEndSig.Get()-st.WorkStartSig.Get())).Style(
							theme.StyleMonoTabular, s.FontSize(theme.TextXS), s.TextColor(theme.ColorTextMuted),
						)
					}
				})

				// Action Footer
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.PaddingTop(theme.Space2)).Children(func() {
					components.FluentCommandButton(nil, "Export Frame PNG", components.ButtonNeutral, func() {
						_ = st.RenderFrameToPNG(st.FrameSig.Peek(), "pvvviutls_frame.png")
					})

					ui.Dynamic(func() {
						_ = st.ExportRevSig.Get()
						if st.Exporter.Progress().Running {
							components.FluentCommandButton(theme.IconClose, "Cancel Render", components.ButtonDanger, func() {
								st.Exporter.Cancel()
							})
						} else {
							components.FluentCommandButton(theme.IconExport, "Start Export", components.ButtonAccent, func() {
								w, h := st.Project.Width, st.Project.Height
								switch resSig.Peek() {
								case "Half":
									w, h = w/2, h/2
								case "1920x1080":
									w, h = 1920, 1080
								case "1280x720":
									w, h = 1280, 720
								}
								codec := "h264"
								switch codecSig.Peek() {
								case "MP4 H.264 GPU":
									codec = "h264_hw"
								case "WebM VP9 Alpha":
									codec = "vp9"
								case "MOV ProRes 4444":
									codec = "prores"
								case "Animated GIF":
									codec = "gif"
								case "PNG Sequence":
									codec = "png_seq"
								}
								sf, ef := st.WorkStartSig.Peek(), st.WorkEndSig.Peek()
								if rangeSig.Peek() == "Entire Composition" {
									sf, ef = 0, st.Project.DurationFrames
								}
								prevMB := st.Project.MotionBlurEnabled
								if mbSig.Peek() != prevMB {
									st.SetCameraOptics(mbSig.Peek(), st.Project.ShutterAngle, st.Project.ShutterSamples, st.Project.SlowShutterFPS)
								}
								_ = st.StartExportWithOptions(export.Options{
									OutputPath:  outPathSig.Peek(),
									Codec:       codec,
									Width:       w,
									Height:      h,
									FPS:         st.Project.FPS,
									StartFrame:  sf,
									EndFrame:    ef,
									CRF:         int(crfSig.Peek()),
									BitrateKbps: int(bitrateSig.Peek()),
									MotionBlur:  mbSig.Peek(),
									ChannelCap:  4,
								})
							})
						}
					})
				})
			})
		})
	})
}

// StartExportWithOptions launches an export job using full Export Window options.
func (s *StudioState) StartExportWithOptions(opts export.Options) error {
	err := s.Exporter.Start(s.Project, s.Evaluator, opts, func(p export.Progress) {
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
	s.StatusSig.Set("Exporting → " + opts.OutputPath)
	s.ExportRevSig.Update(func(v int) int { return v + 1 })
	return nil
}

var _ = engine.ProxyFull
