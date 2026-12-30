//go:build windows

package audio

import (
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

const (
	waveMapper     = 0xFFFFFFFF
	waveFormatPCM  = 1
	whdrDone       = 0x00000001
	whdrPrepared   = 0x00000002
	ringBufCount   = 4
	ringBufFrames  = 1024 // ~21.3ms @ 48 kHz -> ultra-low latency & glitch-free!
	stereoChannels = 2
)

var (
	winmm                 = syscall.NewLazyDLL("winmm.dll")
	procWaveOutOpen       = winmm.NewProc("waveOutOpen")
	procWaveOutClose      = winmm.NewProc("waveOutClose")
	procWaveOutPrepare    = winmm.NewProc("waveOutPrepareHeader")
	procWaveOutUnprepare  = winmm.NewProc("waveOutUnprepareHeader")
	procWaveOutWrite      = winmm.NewProc("waveOutWrite")
	procWaveOutReset      = winmm.NewProc("waveOutReset")
)

type waveFormatEx struct {
	FormatTag      uint16
	Channels       uint16
	SamplesPerSec  uint32
	AvgBytesPerSec uint32
	BlockAlign     uint16
	BitsPerSample  uint16
	Size           uint16
}

type waveHdr struct {
	Data          uintptr
	BufferLength  uint32
	BytesRecorded uint32
	User          uintptr
	Flags         uint32
	Loops         uint32
	Next          uintptr
	Reserved      uintptr
}

// FillFunc fills `out` (length = numFrames*2 interleaved stereo int16) starting at `startSample`.
// Returns (hasAudio, peakL, peakR).
type FillFunc func(startSample int64, numFrames int, out []int16, masterGain float64) (bool, float32, float32)

// Player streams real-time stereo 48 kHz PCM directly to the Windows audio device via winmm.dll (Zero-CGO).
type Player struct {
	sampleRate int
	fill       FillFunc

	mu          sync.Mutex
	hWaveOut    uintptr
	hdrs        [ringBufCount]waveHdr
	pcmBufs     [ringBufCount][ringBufFrames * stereoChannels]int16
	opened      bool
	playing     bool
	closed      bool
	cursor      int64
	loopStart   int64
	loopEnd     int64
	masterVol   float64
	muted       bool
	needsReset  bool
	wakeCh      chan struct{}
	stopCh      chan struct{}
	doneCh      chan struct{}
	peakLBits   atomic.Uint32
	peakRBits   atomic.Uint32
}

// NewPlayer creates a Zero-CGO Windows real-time audio player. The OS device is opened lazily on first Play.
func NewPlayer(sampleRate int, fill FillFunc) *Player {
	if sampleRate <= 0 {
		sampleRate = 48000
	}
	p := &Player{
		sampleRate: sampleRate,
		fill:       fill,
		masterVol:  1.0,
		wakeCh:     make(chan struct{}, 1),
		stopCh:     make(chan struct{}),
		doneCh:     make(chan struct{}),
	}
	go p.loop()
	return p
}

// SetMasterVolume sets master playback volume (0.0 .. 1.0).
func (p *Player) SetMasterVolume(v float64) {
	if v < 0 {
		v = 0
	}
	if v > 1.5 {
		v = 1.5
	}
	p.mu.Lock()
	p.masterVol = v
	p.mu.Unlock()
}

// SetMuted mutes or unmutes master audio output immediately.
func (p *Player) SetMuted(m bool) {
	p.mu.Lock()
	p.muted = m
	p.mu.Unlock()
}

// Peaks returns the most recent stereo output peak levels [0..1].
func (p *Player) Peaks() (float32, float32) {
	return math.Float32frombits(p.peakLBits.Load()), math.Float32frombits(p.peakRBits.Load())
}

// Start begins streaming audio from the given timeline frame, looping within [workStart, workEnd).
func (p *Player) Start(frame, workStart, workEnd int, fps float64) {
	if fps <= 0 {
		fps = 60
	}
	spf := float64(p.sampleRate) / fps
	cur := int64(math.Round(float64(frame) * spf))
	ls := int64(math.Round(float64(workStart) * spf))
	le := int64(math.Round(float64(workEnd) * spf))
	if le <= ls {
		ls = 0
		le = 0
	}

	p.mu.Lock()
	p.cursor = cur
	p.loopStart = ls
	p.loopEnd = le
	p.playing = true
	p.needsReset = true
	p.mu.Unlock()
	p.wake()
}

// Seek updates the playback audio cursor immediately (flushing queued buffers cleanly).
func (p *Player) Seek(frame, workStart, workEnd int, fps float64) {
	if fps <= 0 {
		fps = 60
	}
	spf := float64(p.sampleRate) / fps
	cur := int64(math.Round(float64(frame) * spf))
	ls := int64(math.Round(float64(workStart) * spf))
	le := int64(math.Round(float64(workEnd) * spf))
	if le <= ls {
		ls = 0
		le = 0
	}

	p.mu.Lock()
	p.cursor = cur
	p.loopStart = ls
	p.loopEnd = le
	if p.playing {
		p.needsReset = true
	}
	p.mu.Unlock()
	p.wake()
}

// Stop halts audio playback immediately and flushes queued WaveOut buffers.
func (p *Player) Stop() {
	p.mu.Lock()
	wasPlaying := p.playing
	p.playing = false
	h := p.hWaveOut
	opened := p.opened
	p.mu.Unlock()

	p.peakLBits.Store(0)
	p.peakRBits.Store(0)
	if wasPlaying && opened && h != 0 {
		_, _, _ = procWaveOutReset.Call(h)
	}
	p.wake()
}

// Close shuts down the audio thread and releases the Windows audio device cleanly.
func (p *Player) Close() {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	p.closed = true
	p.playing = false
	p.mu.Unlock()

	close(p.stopCh)
	p.wake()
	<-p.doneCh
}

func (p *Player) wake() {
	select {
	case p.wakeCh <- struct{}{}:
	default:
	}
}

func (p *Player) openDeviceLocked() bool {
	if p.opened {
		return true
	}
	wfx := waveFormatEx{
		FormatTag:      waveFormatPCM,
		Channels:       stereoChannels,
		SamplesPerSec:  uint32(p.sampleRate),
		BitsPerSample:  16,
		BlockAlign:     stereoChannels * 2,
		AvgBytesPerSec: uint32(p.sampleRate * stereoChannels * 2),
		Size:           0,
	}
	var h uintptr
	ret, _, _ := procWaveOutOpen.Call(
		uintptr(unsafe.Pointer(&h)),
		uintptr(waveMapper),
		uintptr(unsafe.Pointer(&wfx)),
		0, 0, 0,
	)
	if ret != 0 || h == 0 {
		return false
	}
	p.hWaveOut = h
	for i := 0; i < ringBufCount; i++ {
		p.hdrs[i] = waveHdr{
			Data:         uintptr(unsafe.Pointer(&p.pcmBufs[i][0])),
			BufferLength: uint32(len(p.pcmBufs[i]) * 2),
			Flags:        whdrDone,
		}
		_, _, _ = procWaveOutPrepare.Call(h, uintptr(unsafe.Pointer(&p.hdrs[i])), unsafe.Sizeof(p.hdrs[i]))
		p.hdrs[i].Flags |= whdrDone
	}
	p.opened = true
	return true
}

func (p *Player) closeDeviceLocked() {
	if !p.opened {
		return
	}
	h := p.hWaveOut
	_, _, _ = procWaveOutReset.Call(h)
	for i := 0; i < ringBufCount; i++ {
		_, _, _ = procWaveOutUnprepare.Call(h, uintptr(unsafe.Pointer(&p.hdrs[i])), unsafe.Sizeof(p.hdrs[i]))
	}
	_, _, _ = procWaveOutClose.Call(h)
	p.hWaveOut = 0
	p.opened = false
}

func (p *Player) loop() {
	defer close(p.doneCh)
	// Pin this goroutine to an OS thread for crisp winmm audio scheduling
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	for {
		p.mu.Lock()
		closed := p.closed
		playing := p.playing
		if closed {
			p.closeDeviceLocked()
			p.mu.Unlock()
			return
		}
		if !playing {
			p.mu.Unlock()
			select {
			case <-p.stopCh:
			case <-p.wakeCh:
			}
			continue
		}

		if !p.openDeviceLocked() {
			p.playing = false
			p.mu.Unlock()
			time.Sleep(50 * time.Millisecond)
			continue
		}

		if p.needsReset {
			p.needsReset = false
			h := p.hWaveOut
			p.mu.Unlock()
			_, _, _ = procWaveOutReset.Call(h)
			p.mu.Lock()
			for i := 0; i < ringBufCount; i++ {
				p.hdrs[i].Flags |= whdrDone
			}
		}

		h := p.hWaveOut
		fedAny := false
		for i := 0; i < ringBufCount; i++ {
			if !p.playing || p.closed {
				break
			}
			if p.hdrs[i].Flags&whdrDone == 0 {
				continue
			}

			gain := p.masterVol
			if p.muted {
				gain = 0
			}
			cur := p.cursor
			ls := p.loopStart
			le := p.loopEnd
			p.mu.Unlock()

			// Fill buffer honoring work-area loop boundaries cleanly!
			buf := p.pcmBufs[i][:]
			var pkL, pkR float32
			if p.fill != nil {
				rem := ringBufFrames
				off := 0
				pos := cur
				for rem > 0 {
					chunk := rem
					if le > ls {
						if pos < ls || pos >= le {
							pos = ls
						}
						if pos+int64(chunk) > le {
							chunk = int(le - pos)
						}
						if chunk <= 0 {
							pos = ls
							chunk = rem
						}
					}
					_, l, r := p.fill(pos, chunk, buf[off*2:(off+chunk)*2], gain)
					if l > pkL {
						pkL = l
					}
					if r > pkR {
						pkR = r
					}
					pos += int64(chunk)
					off += chunk
					rem -= chunk
					if le > ls && pos >= le {
						pos = ls
					}
				}
				cur = pos
			} else {
				for k := range buf {
					buf[k] = 0
				}
				cur += ringBufFrames
			}

			p.peakLBits.Store(math.Float32bits(pkL))
			p.peakRBits.Store(math.Float32bits(pkR))

			p.mu.Lock()
			if !p.playing || p.closed || p.needsReset {
				break
			}
			p.cursor = cur
			p.hdrs[i].Flags &^= whdrDone
			_, _, _ = procWaveOutWrite.Call(h, uintptr(unsafe.Pointer(&p.hdrs[i])), unsafe.Sizeof(p.hdrs[i]))
			fedAny = true
		}
		p.mu.Unlock()

		if !fedAny {
			select {
			case <-p.stopCh:
			case <-p.wakeCh:
			case <-time.After(4 * time.Millisecond):
			}
		}
		runtime.KeepAlive(&p.pcmBufs)
	}
}
