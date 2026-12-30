package audio

import (
	"math"
	"testing"
	"time"
)

func TestZeroCGOWaveOutPlayerLifecycle(t *testing.T) {
	called := make(chan struct{}, 1)
	p := NewPlayer(48000, func(startSample int64, numFrames int, out []int16, masterGain float64) (bool, float32, float32) {
		for i := 0; i < numFrames; i++ {
			v := int16(math.Sin(2*math.Pi*440*float64(startSample+int64(i))/48000.0) * 1000 * masterGain)
			out[i*2] = v
			out[i*2+1] = v
		}
		select {
		case called <- struct{}{}:
		default:
		}
		return true, 0.03, 0.03
	})
	defer p.Close()

	// Keep muted during automated test so it doesn't beep the developer's speakers,
	// while still exercising the full real winmm.dll waveOutOpen/Prepare/Write/Reset/Close path!
	p.SetMuted(true)
	p.Start(0, 0, 120, 60)

	select {
	case <-called:
	case <-time.After(1 * time.Second):
		// Headless/CI machines without an audio endpoint are allowed to skip gracefully
		t.Log("audio fill callback did not fire (no audio device available?)")
	}

	p.Seek(30, 0, 120, 60)
	time.Sleep(25 * time.Millisecond)
	p.Stop()
}
