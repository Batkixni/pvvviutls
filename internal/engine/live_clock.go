package engine

import (
	"math"
	"sync"
	"sync/atomic"
	"time"
)

// DefaultLiveBudgetMS is the strict 60Hz frame budget (16.6667ms) for Live mode.
const DefaultLiveBudgetMS = 1000.0 / 60.0

// ClockSnapshot is an immutable, allocation-free snapshot of MasterClock state
// read by Live nodes, expressions, and the Live Frame Budget HUD.
type ClockSnapshot struct {
	Running       bool
	TimeSeconds   float64
	DeltaSeconds  float64
	TickCount     uint64
	BPM           float64
	Beat          float64
	BeatPhase     float64 // 0..1 within current quarter note
	Bar           int
	TargetFPS     float64
	BudgetMS      float64
	LastFrameMS   float64
	AvgFrameMS    float64
	OverBudget    bool
	OverrunCount  uint64
}

// MasterClock drives Live mode independently of the Studio Timeline playhead.
// It supports BPM sync, Tap Tempo, and frame budget telemetry with lock-free snapshots.
type MasterClock struct {
	mu          sync.Mutex
	snap        atomic.Value // stores ClockSnapshot
	timeSec     float64
	deltaSec    float64
	tickCount   uint64
	bpm         float64
	targetFPS   float64
	budgetMS    float64
	lastFrameMS float64
	avgFrameMS  float64
	overruns    uint64
	running     bool

	tapTimes [4]time.Time
	tapCount int
}

// NewMasterClock creates a Live MasterClock defaulting to 120 BPM @ 60Hz (16.67ms budget).
func NewMasterClock(targetFPS, bpm float64) *MasterClock {
	if targetFPS <= 0 {
		targetFPS = 60
	}
	if bpm <= 0 {
		bpm = 120
	}
	mc := &MasterClock{
		bpm:       bpm,
		targetFPS: targetFPS,
		budgetMS:  1000.0 / targetFPS,
	}
	mc.publishLocked()
	return mc
}

func (mc *MasterClock) publishLocked() {
	beatsPerSec := mc.bpm / 60.0
	beat := mc.timeSec * beatsPerSec
	beatPhase := beat - math.Floor(beat)
	bar := int(math.Floor(beat / 4.0))
	mc.snap.Store(ClockSnapshot{
		Running:      mc.running,
		TimeSeconds:  mc.timeSec,
		DeltaSeconds: mc.deltaSec,
		TickCount:    mc.tickCount,
		BPM:          mc.bpm,
		Beat:         beat,
		BeatPhase:    beatPhase,
		Bar:          bar,
		TargetFPS:    mc.targetFPS,
		BudgetMS:     mc.budgetMS,
		LastFrameMS:  mc.lastFrameMS,
		AvgFrameMS:   mc.avgFrameMS,
		OverBudget:   mc.lastFrameMS > mc.budgetMS,
		OverrunCount: mc.overruns,
	})
}

// Snapshot returns the latest lock-free MasterClock state (zero allocations).
func (mc *MasterClock) Snapshot() ClockSnapshot {
	if v := mc.snap.Load(); v != nil {
		return v.(ClockSnapshot)
	}
	return ClockSnapshot{BPM: 120, TargetFPS: 60, BudgetMS: DefaultLiveBudgetMS}
}

// SetBPM updates the live tempo (clamped 20..300 BPM).
func (mc *MasterClock) SetBPM(bpm float64) {
	if bpm < 20 {
		bpm = 20
	} else if bpm > 300 {
		bpm = 300
	}
	mc.mu.Lock()
	mc.bpm = bpm
	mc.publishLocked()
	mc.mu.Unlock()
}

// TapTempo records a tap timestamp and updates BPM from the rolling interval average.
func (mc *MasterClock) TapTempo(now time.Time) float64 {
	mc.mu.Lock()
	defer mc.mu.Unlock()
	if mc.tapCount > 0 && now.Sub(mc.tapTimes[mc.tapCount-1]) > 2*time.Second {
		mc.tapCount = 0
	}
	if mc.tapCount < len(mc.tapTimes) {
		mc.tapTimes[mc.tapCount] = now
		mc.tapCount++
	} else {
		copy(mc.tapTimes[:], mc.tapTimes[1:])
		mc.tapTimes[len(mc.tapTimes)-1] = now
	}
	if mc.tapCount >= 2 {
		total := mc.tapTimes[mc.tapCount-1].Sub(mc.tapTimes[0]).Seconds()
		avg := total / float64(mc.tapCount-1)
		if avg > 0.15 {
			bpm := 60.0 / avg
			if bpm < 20 {
				bpm = 20
			} else if bpm > 300 {
				bpm = 300
			}
			mc.bpm = math.Round(bpm*10) / 10
			mc.publishLocked()
		}
	}
	return mc.bpm
}

// Advance advances the clock deterministically by dt and returns the updated snapshot.
func (mc *MasterClock) Advance(dt time.Duration) ClockSnapshot {
	mc.mu.Lock()
	dtSec := dt.Seconds()
	if dtSec < 0 {
		dtSec = 0
	}
	mc.deltaSec = dtSec
	mc.timeSec += dtSec
	mc.tickCount++
	mc.publishLocked()
	snap := mc.snap.Load().(ClockSnapshot)
	mc.mu.Unlock()
	return snap
}

// RecordFrameDuration updates frame timing telemetry and overrun counters.
func (mc *MasterClock) RecordFrameDuration(d time.Duration) ClockSnapshot {
	ms := float64(d.Nanoseconds()) / 1e6
	mc.mu.Lock()
	mc.lastFrameMS = ms
	if mc.avgFrameMS == 0 {
		mc.avgFrameMS = ms
	} else {
		mc.avgFrameMS = mc.avgFrameMS*0.85 + ms*0.15
	}
	if ms > mc.budgetMS {
		mc.overruns++
	}
	mc.publishLocked()
	snap := mc.snap.Load().(ClockSnapshot)
	mc.mu.Unlock()
	return snap
}

// Reset zeroes elapsed time and tick counters while preserving BPM.
func (mc *MasterClock) Reset() {
	mc.mu.Lock()
	mc.timeSec = 0
	mc.deltaSec = 0
	mc.tickCount = 0
	mc.overruns = 0
	mc.lastFrameMS = 0
	mc.avgFrameMS = 0
	mc.publishLocked()
	mc.mu.Unlock()
}

// DoubleBufferFrame enables lock-free/non-blocking frame exchange between the LiveTicker
// render goroutine and the MyGo UI main thread with zero per-frame allocations.
type DoubleBufferFrame struct {
	mu    sync.Mutex
	front *FrameBuffer
	back  *FrameBuffer
	seq   atomic.Uint64
}

// NewDoubleBufferFrame pre-allocates two reusable RGBA FrameBuffers.
func NewDoubleBufferFrame(w, h int) *DoubleBufferFrame {
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	return &DoubleBufferFrame{
		front: &FrameBuffer{Width: w, Height: h, Pixels: make([]byte, w*h*4)},
		back:  &FrameBuffer{Width: w, Height: h, Pixels: make([]byte, w*h*4)},
	}
}

// AcquireBack returns the writable back buffer resized if needed (reusing backing slice).
func (db *DoubleBufferFrame) AcquireBack(w, h int) *FrameBuffer {
	db.mu.Lock()
	defer db.mu.Unlock()
	need := w * h * 4
	if cap(db.back.Pixels) < need {
		db.back.Pixels = make([]byte, need)
	}
	db.back.Pixels = db.back.Pixels[:need]
	db.back.Width = w
	db.back.Height = h
	return db.back
}

// Swap atomically publishes the back buffer as the new front buffer.
func (db *DoubleBufferFrame) Swap() uint64 {
	db.mu.Lock()
	db.front, db.back = db.back, db.front
	db.mu.Unlock()
	return db.seq.Add(1)
}

// CopyFrontInto copies the current published front frame into dst without stalling the producer.
func (db *DoubleBufferFrame) CopyFrontInto(dst []byte) (w, h int, seq uint64, ok bool) {
	db.mu.Lock()
	defer db.mu.Unlock()
	if db.front == nil || len(db.front.Pixels) == 0 {
		return 0, 0, db.seq.Load(), false
	}
	n := len(db.front.Pixels)
	if len(dst) < n {
		return db.front.Width, db.front.Height, db.seq.Load(), false
	}
	copy(dst[:n], db.front.Pixels)
	return db.front.Width, db.front.Height, db.seq.Load(), true
}

// LiveTicker runs an independent 60Hz push-model loop driven by MasterClock.
// It operates completely independently of Timeline playback (can run while Timeline is paused).
type LiveTicker struct {
	mu      sync.Mutex
	clock   *MasterClock
	onTick  func(ClockSnapshot)
	stopCh  chan struct{}
	doneCh  chan struct{}
	running atomic.Bool
}

// NewLiveTicker binds a push-model ticker to clock and calls onTick on each frame interval.
func NewLiveTicker(clock *MasterClock, onTick func(ClockSnapshot)) *LiveTicker {
	if clock == nil {
		clock = NewMasterClock(60, 120)
	}
	return &LiveTicker{
		clock:  clock,
		onTick: onTick,
	}
}

// Clock returns the underlying MasterClock.
func (lt *LiveTicker) Clock() *MasterClock {
	return lt.clock
}

// IsRunning reports whether the LiveTicker goroutine is active.
func (lt *LiveTicker) IsRunning() bool {
	return lt.running.Load()
}

// Start launches the 60Hz LiveTicker loop if not already running.
func (lt *LiveTicker) Start() {
	lt.mu.Lock()
	if lt.running.Load() {
		lt.mu.Unlock()
		return
	}
	stopCh := make(chan struct{})
	doneCh := make(chan struct{})
	lt.stopCh = stopCh
	lt.doneCh = doneCh
	lt.running.Store(true)
	lt.clock.mu.Lock()
	lt.clock.running = true
	lt.clock.publishLocked()
	targetFPS := lt.clock.targetFPS
	lt.clock.mu.Unlock()
	onTick := lt.onTick
	lt.mu.Unlock()

	if targetFPS <= 0 {
		targetFPS = 60
	}
	interval := time.Duration(float64(time.Second) / targetFPS)
	if interval < time.Millisecond {
		interval = time.Millisecond
	}

	go func() {
		defer close(doneCh)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		last := time.Now()
		for {
			select {
			case <-stopCh:
				return
			case now := <-ticker.C:
				dt := now.Sub(last)
				last = now
				snap := lt.clock.Advance(dt)
				if onTick != nil {
					t0 := time.Now()
					onTick(snap)
					lt.clock.RecordFrameDuration(time.Since(t0))
				}
			}
		}
	}()
}

// Stop halts the LiveTicker goroutine cleanly without resetting clock state.
func (lt *LiveTicker) Stop() {
	lt.mu.Lock()
	if !lt.running.Load() {
		lt.mu.Unlock()
		return
	}
	stopCh := lt.stopCh
	doneCh := lt.doneCh
	lt.running.Store(false)
	lt.clock.mu.Lock()
	lt.clock.running = false
	lt.clock.publishLocked()
	lt.clock.mu.Unlock()
	lt.mu.Unlock()

	close(stopCh)
	<-doneCh
}
