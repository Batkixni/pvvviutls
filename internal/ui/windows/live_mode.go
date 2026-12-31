package windows

import (
	"fmt"
	"image"
	"sync/atomic"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"avvvi/internal/engine"
	"avvvi/internal/graph"
	"avvvi/internal/live"
	"avvvi/internal/ui/theme"
)

const (
	ProfileStudio = "studio"
	ProfileLive   = "live"
)

// initLiveRuntime initializes MasterClock, LiveTicker, and DoubleBufferFrame on StudioState.
// LiveTicker runs independently of Timeline Playhead and swaps frames via DoubleBufferFrame
// so MyGo's UI thread never blocks on live rendering.
func (st *StudioState) initLiveRuntime() {
	if st.MasterClock == nil {
		st.MasterClock = engine.NewMasterClock(60, 120)
	}
	if st.CueMachine == nil {
		st.CueMachine = live.NewCueMachine(live.CuePoints{InFrame: 0, LoopStart: 30, LoopEnd: 90, OutEnd: 120})
	}
	if st.OBSClient == nil {
		st.OBSClient = live.NewOBSClient()
	}
	if len(st.WarpSlices) == 0 {
		st.WarpSlices = []live.WarpSlice{live.DefaultWarpSlice("slice-1", "Main Output")}
	}
	if st.LiveBuffer == nil {
		w, h := st.Project.Width, st.Project.Height
		if w <= 0 || h <= 0 {
			w, h = 640, 360
		}
		st.LiveBuffer = engine.NewDoubleBufferFrame(w, h)
	}
	if st.WorkspaceProfileSig == nil {
		st.WorkspaceProfileSig = ui.NewSignal(ProfileStudio)
	}
	if st.LiveClockSnapSig == nil {
		st.LiveClockSnapSig = ui.NewSignal(st.MasterClock.Snapshot())
	}

	var uiPending atomic.Bool
	var lastHUDPush int64

	st.LiveTicker = engine.NewLiveTicker(st.MasterClock, func(snap engine.ClockSnapshot) {
		if st.WorkspaceProfileSig.Peek() != ProfileLive {
			return
		}
		proxy := st.ProxyScaleSig.Peek()
		pw, ph := st.proxyDims(proxy)
		back := st.LiveBuffer.AcquireBack(pw, ph)

		// Evaluate unified LiveGraph (publishing CHOP snapshots for goja `chop()`) and present
		// the OutTOP composited output directly into Preview's double buffer!
		evalCtx := engine.EvalContext{
			Frame:       st.FrameSig.Peek(),
			TimeSeconds: snap.TimeSeconds,
			FPS:         snap.TargetFPS,
			Width:       pw,
			Height:      ph,
			Clock:       &snap,
		}
		usedGraphOut := false
		if st.LiveRuntime != nil && st.LiveGraph != nil && len(st.LiveGraph.Nodes) > 0 {
			st.LiveRuntime.Project = st.Project
			if err := st.LiveRuntime.EvaluateAll(st.LiveGraph, evalCtx); err == nil {
				for _, n := range st.LiveGraph.Nodes {
					if n.Kind == graph.KindOutTOP && len(st.LiveGraph.UpstreamEdges(n.ID)) > 0 {
						if res, ok := st.LiveGraph.CachedResult(n.ID); ok && res.TOP != nil && len(res.TOP.Pixels) >= pw*ph*4 {
							copy(back.Pixels[:pw*ph*4], res.TOP.Pixels[:pw*ph*4])
							usedGraphOut = true
						}
						break
					}
				}
			}
		}
		if !usedGraphOut {
			compProvider := engine.NewCompProvider(st.Project, "", st.Evaluator)
			_ = compProvider.ProvideFrame(evalCtx, back)
		}
		st.LiveBuffer.Swap()

		// Non-blocking UI thread handoff: coalesce updates cleanly without stalling the 60Hz loop.
		nowNS := time.Now().UnixNano()
		if st.Manager != nil && uiPending.CompareAndSwap(false, true) {
			pushHUD := nowNS-atomic.LoadInt64(&lastHUDPush) >= int64(66*time.Millisecond)
			if pushHUD {
				atomic.StoreInt64(&lastHUDPush, nowNS)
			}
			st.Manager.RunOnMainAsync(func() {
				defer uiPending.Store(false)
				if st.WorkspaceProfileSig.Peek() != ProfileLive {
					return
				}
				w, h, _, ok := st.LiveBuffer.CopyFrontInto(st.ensurePreviewRGBA(pw, ph))
				if ok && w > 0 && h > 0 {
					st.previewBitmap.Update(st.previewRGBA)
					st.RefreshProjectionOutput()
					st.PreviewRevSig.Update(func(v int) int { return v + 1 })
				}
				if pushHUD {
					st.LiveClockSnapSig.Set(st.MasterClock.Snapshot())
				}
			})
		}
	})
}

func (st *StudioState) ensurePreviewRGBA(w, h int) []byte {
	if st.previewRGBA == nil || st.previewRGBA.Bounds().Dx() != w || st.previewRGBA.Bounds().Dy() != h {
		st.previewRGBA = image.NewRGBA(image.Rect(0, 0, w, h))
		st.previewBitmap = ui.NewBitmap(st.previewRGBA)
	}
	return st.previewRGBA.Pix
}

// SetWorkspaceProfile switches cleanly between Studio (Pull) and Live (Push) execution paths
// without unloading or resetting any project assets, clips, or plugins.
func (st *StudioState) SetWorkspaceProfile(profile string) {
	if profile != ProfileLive {
		profile = ProfileStudio
	}
	prev := st.WorkspaceProfileSig.Peek()
	if prev == profile {
		return
	}

	if st.Manager != nil {
		st.Manager.SaveProfileSnapshot(prev)
	}
	st.WorkspaceProfileSig.Set(profile)

	if profile == ProfileLive {
		if st.LiveTicker != nil {
			st.LiveTicker.Start()
		}
		if st.MasterClock != nil {
			st.LiveClockSnapSig.Set(st.MasterClock.Snapshot())
		}
		st.StatusSig.Set("Live mode active · 60Hz Master Clock")
	} else {
		if st.LiveTicker != nil {
			st.LiveTicker.Stop()
		}
		st.StatusSig.Set("Studio mode active · Timeline pull")
	}

	if st.Manager != nil {
		st.Manager.ApplyProfileSnapshot(profile)
	}
}

// TapLiveTempo records a tap on MasterClock and updates the Live HUD snapshot.
func (st *StudioState) TapLiveTempo() float64 {
	if st.MasterClock == nil {
		return 120
	}
	bpm := st.MasterClock.TapTempo(time.Now())
	if st.LiveClockSnapSig != nil {
		st.LiveClockSnapSig.Set(st.MasterClock.Snapshot())
	}
	return bpm
}

// SetLiveBPM sets MasterClock BPM directly and refreshes the Live HUD snapshot.
func (st *StudioState) SetLiveBPM(bpm float64) {
	if st.MasterClock == nil {
		return
	}
	st.MasterClock.SetBPM(bpm)
	if st.LiveClockSnapSig != nil {
		st.LiveClockSnapSig.Set(st.MasterClock.Snapshot())
	}
}

// renderWorkspaceProfileSwitcher renders the minimal Studio | Live dual-mode segmented control.
func renderWorkspaceProfileSwitcher(st *StudioState) {
	pill := func(profile, label string) {
		ui.ButtonBase().Style(
			s.Height(22),
			s.PaddingX(theme.Space2),
			s.Radius(theme.RadiusXS),
			s.Background(func() s.Color {
				if st.WorkspaceProfileSig.Get() == profile {
					if profile == ProfileLive {
						return theme.ColorDanger.Alpha(0.22)
					}
					return theme.ColorAccentMuted
				}
				return s.Transparent
			}),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Cursor(s.CursorPointer),
			s.Hover(s.Background(theme.ColorControlHover)),
		).OnClick(func() {
			st.SetWorkspaceProfile(profile)
		}).Children(func() {
			ui.Text(label).Style(
				s.Font(theme.FontSans),
				s.FontSize(theme.TextXS),
				s.FontWeight(theme.WeightSemi),
				s.TextColor(func() s.Color {
					if st.WorkspaceProfileSig.Get() == profile {
						if profile == ProfileLive {
							return theme.ColorDanger
						}
						return theme.ColorAccent
					}
					return theme.ColorTextMuted
				}),
				s.NoWrap(true),
			)
		})
	}

	ui.Row().Style(
		s.Height(24),
		s.Padding(1),
		s.Radius(theme.RadiusSM),
		s.Background(theme.ColorControl),
		s.BorderWidth(theme.BorderHairline),
		s.BorderColor(theme.ColorBorder),
		s.Align(s.Center),
		s.Gap(1),
		s.Shrink(0),
	).Children(func() {
		pill(ProfileStudio, "Studio")
		pill(ProfileLive, "Live")
	})
}

// renderLiveBudgetHUD renders the Live-mode-only real-time frame budget monitor (e.g. `4.2ms / 16.6ms`)
// plus BPM & Tap Tempo in Tabular Monospace. Completely hidden in Studio mode.
func renderLiveBudgetHUD(st *StudioState) {
	ui.Dynamic(func() {
		if st.WorkspaceProfileSig.Get() != ProfileLive {
			return
		}
		snap := st.LiveClockSnapSig.Get()
		budgetCol := theme.ColorAccent
		if snap.OverBudget {
			budgetCol = theme.ColorDanger
		}
		beatAlpha := float32(0.35 + (1.0-snap.BeatPhase)*0.65)
		ui.Row().Style(
			s.Position(s.Absolute),
			s.Top(theme.Space2),
			s.Right(theme.Space2),
			s.Height(26),
			s.PaddingX(theme.Space2),
			s.Background(s.RGBA(17, 17, 19, 0.90)),
			s.BorderWidth(theme.BorderHairline),
			s.BorderColor(func() s.Color {
				if snap.OverBudget {
					return theme.ColorDanger
				}
				return theme.ColorBorder
			}),
			s.Radius(theme.RadiusSM),
			s.Align(s.Center),
			s.Gap(theme.Space2),
		).Children(func() {
			// Beat pulse LED
			ui.Box().Style(
				s.Size(6, 6),
				s.Radius(3),
				s.Background(theme.ColorAccent.Alpha(beatAlpha)),
			)
			// Real-time Frame Time / 16.6ms Budget
			ui.Text(fmt.Sprintf("%.1fms / %.1fms", snap.LastFrameMS, snap.BudgetMS)).Style(
				theme.StyleMonoTabular,
				s.FontSize(theme.TextXS),
				s.FontWeight(theme.WeightSemi),
				s.TextColor(budgetCol),
				s.NoWrap(true),
			)
			ui.Box().Style(s.Width(1), s.Height(12), s.Background(theme.ColorBorder))
			// BPM readout
			ui.Text(fmt.Sprintf("%.1f BPM", snap.BPM)).Style(
				theme.StyleMonoTabular,
				s.FontSize(theme.TextXS),
				s.TextColor(theme.ColorTextSecondary),
				s.NoWrap(true),
			)
			// Tap Tempo button
			ui.ButtonBase().Style(
				s.Height(18),
				s.PaddingX(theme.Space1+2),
				s.Radius(theme.RadiusXS),
				s.Background(theme.ColorControl),
				s.Align(s.Center),
				s.Cursor(s.CursorPointer),
				s.Hover(s.Background(theme.ColorControlHover)),
			).OnClick(func() {
				st.TapLiveTempo()
			}).Children(func() {
				ui.Text("Tap").Style(
					s.Font(theme.FontSans),
					s.FontSize(10),
					s.FontWeight(theme.WeightSemi),
					s.TextColor(theme.ColorTextPrimary),
					s.NoWrap(true),
				)
			})
		})
	})
}
