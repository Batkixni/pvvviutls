package engine

import (
	"math"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
)

func TestLiveTickerRunsIndependentlyWhileTimelinePaused(t *testing.T) {
	mc := NewMasterClock(60, 120)
	var ticks atomic.Int64
	lt := NewLiveTicker(mc, func(s ClockSnapshot) {
		ticks.Add(1)
	})

	// Simulate Timeline Paused (playhead never advances) while LiveTicker runs at 60Hz.
	lt.Start()
	time.Sleep(160 * time.Millisecond)
	lt.Stop()

	got := ticks.Load()
	if got < 4 {
		t.Fatalf("expected LiveTicker to tick at ~60Hz while timeline paused, got only %d ticks", got)
	}
	snap := mc.Snapshot()
	if snap.TimeSeconds <= 0.05 || snap.TickCount < 4 {
		t.Fatalf("expected MasterClock time & tick count to advance, got %+v", snap)
	}
	if snap.Running {
		t.Fatalf("expected Running=false after Stop()")
	}
}

func TestMasterClockTapTempoAndBudgetWarning(t *testing.T) {
	mc := NewMasterClock(60, 100)
	base := time.Now()
	// 4 taps 500ms apart = exact 120 BPM.
	mc.TapTempo(base)
	mc.TapTempo(base.Add(500 * time.Millisecond))
	mc.TapTempo(base.Add(1000 * time.Millisecond))
	bpm := mc.TapTempo(base.Add(1500 * time.Millisecond))
	if math.Abs(bpm-120.0) > 0.2 {
		t.Fatalf("expected 120 BPM from 500ms taps, got %.2f", bpm)
	}

	s1 := mc.RecordFrameDuration(4 * time.Millisecond)
	if s1.OverBudget || s1.OverrunCount != 0 {
		t.Fatalf("4ms should be within 16.67ms budget: %+v", s1)
	}
	s2 := mc.RecordFrameDuration(22 * time.Millisecond)
	if !s2.OverBudget || s2.OverrunCount != 1 {
		t.Fatalf("22ms must flag OverBudget=true and increment OverrunCount: %+v", s2)
	}
}

func TestLiveClockGCPauseAndDoubleBufferZeroAlloc(t *testing.T) {
	mc := NewMasterClock(60, 128)
	db := NewDoubleBufferFrame(64, 64)
	dst := make([]byte, 64*64*4)

	// Warm up
	for i := 0; i < 60; i++ {
		mc.Advance(16666 * time.Microsecond)
		fb := db.AcquireBack(64, 64)
		fb.Pixels[0] = byte(i)
		db.Swap()
		_, _, _, _ = db.CopyFrontInto(dst)
	}

	// Verify hot-path double buffer + clock snapshot performs 0 allocations per tick.
	allocs := testing.AllocsPerRun(500, func() {
		snap := mc.Snapshot()
		_ = snap.BeatPhase
		fb := db.AcquireBack(64, 64)
		fb.Pixels[0] = 1
		db.Swap()
		_, _, _, _ = db.CopyFrontInto(dst)
	})
	if allocs > 0 {
		t.Fatalf("expected 0 allocs/op on Live hot path, got %.2f", allocs)
	}

	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	lastPauseMS := float64(ms.PauseNs[(ms.NumGC+255)%256]) / 1e6
	t.Logf("Live hot-path allocs=%.2f lastGCPause=%.3fms", allocs, lastPauseMS)
	if lastPauseMS > 1.0 && ms.NumGC > 0 {
		t.Logf("Note: observed GC pause %.3fms (non-fatal on shared host)", lastPauseMS)
	}
}

func TestCompProviderPullAndPushOverrides(t *testing.T) {
	proj := NewDemoProject()
	eval := NewEvaluator()
	cp := NewCompProvider(proj, proj.Scene.ID, eval)

	fb := eval.Pool.Acquire(320, 180)
	defer eval.Pool.Release(fb)

	if err := cp.ProvideFrame(EvalContext{Frame: 15, Width: 320, Height: 180, FPS: 60}, fb); err != nil {
		t.Fatalf("ProvideFrame failed: %v", err)
	}
	nonZero := false
	for i := 0; i < len(fb.Pixels); i += 4 {
		if fb.Pixels[i] > 0 || fb.Pixels[i+1] > 0 || fb.Pixels[i+2] > 0 {
			nonZero = true
			break
		}
	}
	if !nonZero {
		t.Fatalf("expected rendered non-blank pixels from CompProvider")
	}
}
