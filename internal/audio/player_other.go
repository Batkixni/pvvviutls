//go:build !windows

package audio

// FillFunc fills stereo int16 PCM frames.
type FillFunc func(startSample int64, numFrames int, out []int16, masterGain float64) (bool, float32, float32)

// Player is a no-op stub on non-Windows platforms.
type Player struct{}

func NewPlayer(sampleRate int, fill FillFunc) *Player                  { return &Player{} }
func (p *Player) SetMasterVolume(v float64)                            {}
func (p *Player) SetMuted(m bool)                                      {}
func (p *Player) Peaks() (float32, float32)                            { return 0, 0 }
func (p *Player) Start(frame, workStart, workEnd int, fps float64)     {}
func (p *Player) Seek(frame, workStart, workEnd int, fps float64)      {}
func (p *Player) Stop()                                                {}
func (p *Player) Close()                                               {}
