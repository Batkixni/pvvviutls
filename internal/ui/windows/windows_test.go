package windows

import (
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"avvvi/internal/i18n"
	"avvvi/internal/ui/theme"
)

func TestAllFiveWindowViewsAndSingleWindowPalette(t *testing.T) {
	st := NewStudioState()
	defer st.Supervisor.ShutdownAll()
	_ = NewWindowManager(st)
	myTheme := theme.BuildMyGoTheme()

	// Verify Palette only opens in the single targeted window (never all 4 simultaneously).
	st.TogglePaletteFor(WinTimeline)
	if st.PaletteWinSig.Peek() != WinTimeline {
		t.Fatalf("expected palette only on timeline, got %q", st.PaletteWinSig.Peek())
	}
	st.ClosePalette()

	cases := []struct {
		name string
		w, h float32
		view func()
	}{
		{"Preview", 640, 360, func() {
			ui.Current().SetTheme(myTheme)
			renderPreviewWindow(st, func() *mygo.Window { return nil })
		}},
		{"Timeline", 1020, 380, func() {
			ui.Current().SetTheme(myTheme)
			renderTimelineWindow(st, func() *mygo.Window { return nil })
		}},
		{"Patch", 820, 380, func() {
			ui.Current().SetTheme(myTheme)
			renderPatchWindow(st, func() *mygo.Window { return nil })
		}},
		{"Inspector", 364, 472, func() {
			ui.Current().SetTheme(myTheme)
			renderInspectorWindow(st, func() *mygo.Window { return nil })
		}},
		{"Settings", 540, 520, func() {
			ui.Current().SetTheme(myTheme)
			renderSettingsWindow(st, func() *mygo.Window { return nil })
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tester := ui.NewTester(tc.view, tc.w, tc.h)
			defer tester.Close()
			tester.Frame()

			st.SeekFrame(24)
			tester.Frame()
			st.SetLang(i18n.LangEn)
			tester.Frame()
			st.SetLang(i18n.LangZhTW)
			tester.Frame()
			st.SimulatePluginCrash("node-aexlo")
			tester.Frame()
			st.ReloadPluginWorker("node-aexlo")
			tester.Frame()
		})
	}
}
