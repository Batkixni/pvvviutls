package live

import (
	"math"
	"sync"
)

// CueState represents the broadcast In / Loop / Out state machine status.
type CueState string

const (
	CueIdle       CueState = "idle"
	CuePlayingIn  CueState = "in"
	CueLooping    CueState = "loop"
	CuePlayingOut CueState = "out"
)

// CuePoints marks broadcast In, Loop, Out, and Stinger CutPoint markers on a Timeline Comp.
type CuePoints struct {
	InFrame     int     `json:"in_frame"`
	LoopStart   int     `json:"loop_start"`
	LoopEnd     int     `json:"loop_end"`
	OutEnd      int     `json:"out_end"`
	CutPoint    int     `json:"cut_point,omitempty"`     // Stinger cut frame triggering OBS scene switch
	CutOffsetMS float64 `json:"cut_offset_ms,omitempty"` // Lead/lag compensation in ms (e.g. -33ms = 2 frames early at 60fps)
}

// CueMachine executes broadcast-grade Take / Off state transitions without frame jumps.
type CueMachine struct {
	mu       sync.Mutex
	points   CuePoints
	state    CueState
	frame    int
	cutFired bool
}

// NewCueMachine initializes a broadcast Cue state machine with the given markers.
func NewCueMachine(pts CuePoints) *CueMachine {
	if pts.LoopStart < pts.InFrame {
		pts.LoopStart = pts.InFrame
	}
	if pts.LoopEnd < pts.LoopStart {
		pts.LoopEnd = pts.LoopStart
	}
	if pts.OutEnd < pts.LoopEnd {
		pts.OutEnd = pts.LoopEnd
	}
	return &CueMachine{
		points: pts,
		state:  CueIdle,
		frame:  pts.InFrame,
	}
}

// SetPoints updates CuePoints safely.
func (cm *CueMachine) SetPoints(pts CuePoints) {
	cm.mu.Lock()
	cm.points = pts
	cm.mu.Unlock()
}

// Status returns the current state, frame, and cue points snapshot.
func (cm *CueMachine) Status() (CueState, int, CuePoints) {
	cm.mu.Lock()
	defer cm.mu.Unlock()
	return cm.state, cm.frame, cm.points
}

// Take triggers entrance playback from InFrame and automatically holds/loops at [LoopStart, LoopEnd).
func (cm *CueMachine) Take() {
	cm.mu.Lock()
	cm.state = CuePlayingIn
	cm.frame = cm.points.InFrame
	cm.cutFired = false
	cm.mu.Unlock()
}

// Off seamlessly exits from the current frame through LoopEnd..OutEnd and returns to CueIdle.
func (cm *CueMachine) Off() {
	cm.mu.Lock()
	if cm.state != CueIdle {
		cm.state = CuePlayingOut
		if cm.frame < cm.points.LoopEnd {
			cm.frame = cm.points.LoopEnd
		}
	}
	cm.mu.Unlock()
}

// Step advances the CueMachine by 1 frame at fps.
// Returns (currentFrame, cutTriggered) where cutTriggered fires strictly ONCE at CutPoint + CutOffsetMS.
func (cm *CueMachine) Step(fps float64) (int, bool) {
	cm.mu.Lock()
	defer cm.mu.Unlock()
	if fps <= 0 {
		fps = 60
	}
	if cm.state == CueIdle {
		return cm.frame, false
	}

	cur := cm.frame
	cutTriggered := false
	if cm.points.CutPoint > 0 && !cm.cutFired {
		offsetFrames := int(math.Round((cm.points.CutOffsetMS / 1000.0) * fps))
		effectiveCut := cm.points.CutPoint + offsetFrames
		if effectiveCut < cm.points.InFrame {
			effectiveCut = cm.points.InFrame
		}
		if cur >= effectiveCut {
			cm.cutFired = true
			cutTriggered = true
		}
	}

	switch cm.state {
	case CuePlayingIn:
		if cm.frame >= cm.points.LoopStart {
			cm.state = CueLooping
		} else {
			cm.frame++
		}
	case CueLooping:
		if cm.points.LoopEnd > cm.points.LoopStart {
			cm.frame++
			if cm.frame >= cm.points.LoopEnd {
				cm.frame = cm.points.LoopStart
			}
		} else {
			cm.frame = cm.points.LoopStart
		}
	case CuePlayingOut:
		if cm.frame >= cm.points.OutEnd {
			cm.state = CueIdle
		} else {
			cm.frame++
		}
	}
	return cur, cutTriggered
}
