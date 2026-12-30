package windows

import (
	"fmt"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"avvvi/internal/engine"
	"avvvi/internal/i18n"
	"avvvi/internal/ipc"
	"avvvi/internal/ui/components"
	"avvvi/internal/ui/theme"
)

// renderSettingsWindow builds the dedicated Windows 11 Settings window opened from
// AviUtl's central control menu bar: Language (i18n), Theme (Dark/Light), Win11 Backdrop
// (Mica / Mica Alt / Acrylic / Solid), Composition settings, fx-helpers Workers, and CLI/MCP info.
func renderSettingsWindow(st *StudioState, win func() *mygo.Window) {
	ui.Shortcut(0, ui.KeyEscape, func() {
		st.Manager.SetVisible(WinSettings, false)
	})

	vibrant := theme.ApplyFluentBackdrop()

	// Reactive signals driving native WinUI 3 ComboBoxes
	langOpt := ui.NewSignal(i18n.LabelFor(st.LangSig.Peek()))
	ui.Watch(langOpt.Get, func(lbl, prev string) {
		if prev == "" || lbl == prev {
			return
		}
		for _, item := range i18n.AllLanguages {
			if item.Label == lbl {
				st.SetLang(item.Code)
				return
			}
		}
	})

	themeOpt := ui.NewSignal("Dark")
	ui.Watch(themeOpt.Get, func(lbl, prev string) {
		if prev == "" || lbl == prev {
			return
		}
		st.SetDarkTheme(lbl == "Dark")
	})

	backdropOpt := ui.NewSignal("Mica")
	ui.Watch(backdropOpt.Get, func(lbl, prev string) {
		if prev == "" || lbl == prev {
			return
		}
		switch lbl {
		case "Mica Alt":
			st.SetBackdrop(mygo.VibrancyTabbed)
		case "Acrylic":
			st.SetBackdrop(mygo.VibrancyAcrylic)
		case "Solid":
			st.SetBackdrop(mygo.VibrancyNone)
		default:
			st.SetBackdrop(mygo.VibrancyMica)
		}
	})

	wsInit := "Multi-Window"
	if st.WorkspaceModeSig.Peek() == "docked" {
		wsInit = "Single Window"
	}
	wsOpt := ui.NewSignal(wsInit)
	ui.Watch(wsOpt.Get, func(lbl, prev string) {
		if prev == "" || lbl == prev {
			return
		}
		if lbl == "Single Window" {
			st.Manager.SetWorkspaceMode("docked")
		} else {
			st.Manager.SetWorkspaceMode("multi")
		}
	})

	stackInit := "Bottom Layer on Top"
	if st.StackTopFirstSig.Peek() {
		stackInit = "Top Layer on Top"
	}
	stackOpt := ui.NewSignal(stackInit)
	ui.Watch(stackOpt.Get, func(lbl, prev string) {
		if prev == "" || lbl == prev {
			return
		}
		st.SetStackTopFirst(lbl == "Top Layer on Top")
	})

	proxyOpt := ui.NewSignal(st.ProxyScaleSig.Peek().Label())
	ui.Watch(proxyOpt.Get, func(lbl, prev string) {
		if prev == "" || lbl == prev {
			return
		}
		switch lbl {
		case "Half":
			st.SetProxyScale(engine.ProxyHalf)
		case "Quarter":
			st.SetProxyScale(engine.ProxyQuarter)
		default:
			st.SetProxyScale(engine.ProxyFull)
		}
	})

	ramLabel := func(mb int) string {
		switch mb {
		case 0:
			return "Unlimited"
		case 512:
			return "512 MB"
		case 1024:
			return "1 GB"
		case 2048:
			return "2 GB"
		case 4096:
			return "4 GB"
		case 8192:
			return "8 GB"
		case 16384:
			return "16 GB"
		case 32768:
			return "32 GB"
		default:
			return "Unlimited"
		}
	}
	ramOpt := ui.NewSignal(ramLabel(st.RAMCacheMB))
	ui.Watch(ramOpt.Get, func(lbl, prev string) {
		if prev == "" || lbl == prev {
			return
		}
		mb := 0
		switch lbl {
		case "512 MB":
			mb = 512
		case "1 GB":
			mb = 1024
		case "2 GB":
			mb = 2048
		case "4 GB":
			mb = 4096
		case "8 GB":
			mb = 8192
		case "16 GB":
			mb = 16384
		case "32 GB":
			mb = 32768
		default: // Unlimited
			mb = 0
		}
		st.RAMCacheMB = mb
		st.Cache.SetLimitMB(mb)
		engine.SetVideoCacheLimitMB(mb)
		st.CacheRevSig.Update(func(v int) int { return v + 1 })
		st.StatusSig.Set("RAM cache limit set to " + lbl)
	})

	ui.Column().Style(theme.StyleWindowContainer(vibrant)).Children(func() {
		components.FluentWindowTitleBar(
			win, theme.IconSettings, st.TPeek("win.settings"),
			func() string { return "— PVVVIUTLS" },
			false,
			st.SettingsTopSig,
			nil,
			func() { st.Manager.SetVisible(WinSettings, false) },
		)

		ui.Divider()

		ui.ScrollView().Style(theme.StyleFill, s.Grow(1)).Children(func() {
			ui.Column().Style(
				s.Width(s.Fill),
				s.Padding(theme.Space4, theme.Space6),
				s.Gap(theme.Space4),
			).Children(func() {
				// 1. General, Workspace & Language
				settingsSectionHeading(func() string { return st.T("set.general") })
				settingsRow(func() string { return st.T("set.language") }, func() {
					ui.Select(langOpt, []string{"English", "繁體中文", "日本語"}).
						Label("Language").
						Style(s.Width(176))
				})
				settingsRow(func() string { return st.T("set.workspace") }, func() {
					ui.Select(wsOpt, []string{"Multi-Window", "Single Window"}).
						Label("Workspace").
						Style(s.Width(176))
				})
				settingsRow(func() string { return "Layer Stacking Order" }, func() {
					ui.Select(stackOpt, []string{"Bottom Layer on Top", "Top Layer on Top"}).
						Label("Layer Order").
						Style(s.Width(176))
				})

				ui.Divider()

				// 2. Performance: Proxy & RAM Preview Cache
				settingsSectionHeading(func() string { return st.T("set.perf") })
				settingsRow(func() string { return st.T("set.proxy") }, func() {
					ui.Select(proxyOpt, []string{"Full", "Half", "Quarter"}).
						Label("Proxy").
						Style(s.Width(176))
				})
				settingsRow(func() string { return st.T("set.ram_limit") }, func() {
					ui.Row().Style(s.Gap(theme.Space2), s.Align(s.Center)).Children(func() {
						ui.Select(ramOpt, []string{"Unlimited", "512 MB", "1 GB", "2 GB", "4 GB", "8 GB", "16 GB", "32 GB"}).
							Label("RAM Limit").
							Style(s.Width(116))
						components.FluentCommandButton(nil, func() string { return st.T("menu.purge_ram") }, components.ButtonNeutral, st.PurgeRAMCache)
					})
				})

				ui.Divider()

				// 2. Appearance & Windows 11 Material
				settingsSectionHeading(func() string { return st.T("set.appearance") })
				settingsRow(func() string { return st.T("set.theme") }, func() {
					ui.Select(themeOpt, []string{"Dark", "Light"}).
						Label("Theme").
						Style(s.Width(160))
				})
				settingsRow(func() string { return st.T("set.backdrop") }, func() {
					ui.Select(backdropOpt, []string{"Mica", "Mica Alt", "Acrylic", "Solid"}).
						Label("Backdrop").
						Style(s.Width(160))
				})

				ui.Divider()

				// 3. Plugins & Scripts Extensibility
				settingsSectionHeading(func() string { return st.T("set.plugins") })
				settingsRow(func() string { return st.T("set.plugin_dirs") }, func() {
					ui.Row().Style(s.Gap(theme.Space2), s.Align(s.Center)).Children(func() {
						ui.Text(func() string {
							_ = st.PluginRevSig.Get()
							return fmt.Sprintf("%d found", len(st.Plugins.Items))
						}).Style(
							theme.StyleMonoTabular,
							s.FontSize(theme.TextXS),
							s.TextColor(theme.ColorTextMuted),
						)
						components.FluentCommandButton(theme.IconRefresh, func() string { return st.T("menu.rescan_plugins") }, components.ButtonNeutral, func() {
							st.RescanPlugins()
						})
					})
				})
				settingsRow(func() string { return st.T("set.worker_host") }, func() {
					ui.Row().Style(s.Gap(theme.Space2), s.Align(s.Center)).Children(func() {
						ui.Text(func() string {
							_ = st.GraphRevSig.Get()
							if w := st.Supervisor.Worker("node-aexlo"); w != nil {
								ws, _, rc := w.State()
								return fmt.Sprintf("%s (R:%d)", ws.String(), rc)
							}
							return ipc.StateStopped.String()
						}).Style(
							theme.StyleMonoTabular,
							s.FontSize(theme.TextXS),
							s.TextColor(theme.ColorTextMuted),
						)
						components.FluentCommandButton(theme.IconRefresh, func() string { return st.T("patch.reload_worker") }, components.ButtonNeutral, func() {
							st.ReloadPluginWorker("node-aexlo")
						})
					})
				})

				ui.Divider()

				// 5. Agent CLI & MCP Automation
				settingsSectionHeading(func() string { return st.T("set.automation") })
				settingsRow(func() string { return st.T("set.endpoint") }, func() {
					ui.Text("http://" + st.ControlAddr + "/rpc").Style(
						theme.StyleMonoTabular,
						s.FontSize(theme.TextSM),
						s.TextColor(theme.ColorAccent),
					).Selectable()
				})
				ui.Text("CLI:  pvvviutls-cli.exe status | save demo.pvv | open demo.pvv | render-frame 60 out.png").Style(
					theme.StyleMonoTabular,
					s.FontSize(theme.TextXS),
					s.TextColor(theme.ColorTextMuted),
				).Selectable()
				ui.Text("MCP:  pvvviutls-mcp.exe (stdio JSON-RPC 2.0 · 29 tools)").Style(
					theme.StyleMonoTabular,
					s.FontSize(theme.TextXS),
					s.TextColor(theme.ColorTextMuted),
				).Selectable()
			})
		})
	})
}

func settingsSectionHeading(label func() string) {
	ui.Text(label).Style(
		s.Font(theme.FontSans),
		s.FontSize(theme.TextMD),
		s.FontWeight(theme.WeightSemi),
		s.TextColor(theme.ColorTextPrimary),
	)
}

func settingsRow(label func() string, control func()) {
	ui.Row().Style(
		s.Width(s.Fill),
		s.MinHeight(34),
		s.Align(s.Center),
		s.Justify(s.SpaceBetween),
		s.Gap(theme.Space3),
	).Children(func() {
		ui.Text(label).Style(
			s.Font(theme.FontSans),
			s.FontSize(theme.TextBase),
			s.TextColor(theme.ColorTextSecondary),
		)
		control()
	})
}
