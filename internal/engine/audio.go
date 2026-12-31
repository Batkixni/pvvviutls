package engine

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"

	"avvvi/internal/procjob"
)

const (
	// AudioSampleRate is the studio's unified internal stereo mixing sample rate (48 kHz).
	AudioSampleRate = 48000
	// AudioChannels is always interleaved 2-channel stereo (L, R).
	AudioChannels = 2
	// AudioPeaksPerSec stores compact waveform peak bars for Timeline rendering.
	AudioPeaksPerSec = 25
	// maxDecodedAudioSec caps a single file decode at 30 minutes (~345 MB max) to prevent OOM.
	maxDecodedAudioSec = 1800
)

// AudioTrack holds a decoded 48 kHz stereo 16-bit PCM audio track and its Timeline waveform envelope.
type AudioTrack struct {
	Path        string
	SampleRate  int
	Channels    int
	DurationSec float64
	Samples     []int16   // interleaved stereo [L0, R0, L1, R1, ...]
	Peaks       []float32 // peak amplitude [0..1] at AudioPeaksPerSec resolution
	HasAudio    bool
}

// NumFrames returns the number of stereo sample frames in the track.
func (t *AudioTrack) NumFrames() int {
	if t == nil || len(t.Samples) < 2 {
		return 0
	}
	return len(t.Samples) / 2
}

type audioCacheStore struct {
	mu       sync.RWMutex
	tracks   map[string]*AudioTrack
	inflight map[string]*sync.Mutex
	loading  map[string]bool
}

var globalAudioCache = &audioCacheStore{
	tracks:   make(map[string]*AudioTrack, 16),
	inflight: make(map[string]*sync.Mutex, 16),
	loading:  make(map[string]bool, 16),
}

// ClearAudioCache evicts all decoded PCM audio tracks from memory.
func ClearAudioCache() {
	globalAudioCache.mu.Lock()
	globalAudioCache.tracks = make(map[string]*AudioTrack, 16)
	globalAudioCache.loading = make(map[string]bool, 16)
	globalAudioCache.mu.Unlock()
}

func (c *audioCacheStore) pathLock(path string) *sync.Mutex {
	c.mu.Lock()
	defer c.mu.Unlock()
	m, ok := c.inflight[path]
	if !ok {
		m = &sync.Mutex{}
		c.inflight[path] = m
	}
	return m
}

// PeekAudioTrack returns a cached decoded audio track without blocking (for UI waveform painting).
func PeekAudioTrack(path string) *AudioTrack {
	if path == "" {
		return nil
	}
	globalAudioCache.mu.RLock()
	tr := globalAudioCache.tracks[path]
	globalAudioCache.mu.RUnlock()
	return tr
}

// PreloadAudioAsync decodes the audio track of path in a background goroutine if not yet cached.
func PreloadAudioAsync(path string, onReady func()) {
	if path == "" {
		return
	}
	globalAudioCache.mu.Lock()
	if _, ok := globalAudioCache.tracks[path]; ok {
		globalAudioCache.mu.Unlock()
		return
	}
	if globalAudioCache.loading[path] {
		globalAudioCache.mu.Unlock()
		return
	}
	globalAudioCache.loading[path] = true
	globalAudioCache.mu.Unlock()

	go func() {
		defer func() {
			globalAudioCache.mu.Lock()
			delete(globalAudioCache.loading, path)
			globalAudioCache.mu.Unlock()
		}()
		tr := DecodeAudioTrack(path)
		if tr != nil && tr.HasAudio && onReady != nil {
			onReady()
		}
	}()
}

// DecodeAudioTrack decodes any audio file or video file's audio stream into 48 kHz Stereo int16 PCM.
// Uses pure-Go WAV decoding when possible and falls back to hidden-console ffmpeg for MP3/MP4/MOV/FLAC/OGG/AAC.
func DecodeAudioTrack(path string) *AudioTrack {
	if path == "" {
		return nil
	}
	if tr := PeekAudioTrack(path); tr != nil {
		return tr
	}

	pl := globalAudioCache.pathLock(path)
	pl.Lock()
	defer pl.Unlock()

	if tr := PeekAudioTrack(path); tr != nil {
		return tr
	}

	var samples []int16
	// 1. Try fast native pure-Go WAV decoder first for .wav files (works even without ffmpeg!)
	if strings.HasSuffix(strings.ToLower(path), ".wav") {
		if s, ok := decodeWAVPureGo(path); ok && len(s) > 0 {
			samples = s
		}
	}
	// 2. Universal hidden-console ffmpeg PCM decoder (MP4, MOV, MKV, MP3, FLAC, OGG, M4A, WAV)
	if len(samples) == 0 {
		if s, err := decodeAudioViaFFmpeg(path); err == nil && len(s) > 0 {
			samples = s
		}
	}

	tr := &AudioTrack{
		Path:       path,
		SampleRate: AudioSampleRate,
		Channels:   AudioChannels,
		Samples:    samples,
		HasAudio:   len(samples) >= 2,
	}
	if tr.HasAudio {
		tr.DurationSec = float64(len(samples)/2) / float64(AudioSampleRate)
		tr.Peaks = computeAudioPeaks(samples, AudioSampleRate, AudioPeaksPerSec)
	}

	globalAudioCache.mu.Lock()
	globalAudioCache.tracks[path] = tr
	globalAudioCache.mu.Unlock()
	return tr
}

func decodeAudioViaFFmpeg(path string) ([]int16, error) {
	ffmpegPath, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(ffmpegPath,
		"-v", "error",
		"-i", path,
		"-vn",
		"-ac", strconv.Itoa(AudioChannels),
		"-ar", strconv.Itoa(AudioSampleRate),
		"-t", strconv.Itoa(maxDecodedAudioSec),
		"-f", "s16le",
		"pipe:1",
	)
	hideEngineCmd(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	_ = procjob.AssignProcess(cmd)
	raw, readErr := io.ReadAll(stdout)
	_ = cmd.Wait()
	if readErr != nil || len(raw) < 4 {
		return nil, fmt.Errorf("no audio stream")
	}
	n := len(raw) / 2
	n -= n % 2 // ensure even stereo pairs
	out := make([]int16, n)
	for i := 0; i < n; i++ {
		out[i] = int16(binary.LittleEndian.Uint16(raw[i*2 : i*2+2]))
	}
	return out, nil
}

// decodeWAVPureGo decodes standard uncompressed PCM RIFF/WAV files (16-bit mono/stereo) in pure Go,
// resampling linearly to 48 kHz stereo when needed.
func decodeWAVPureGo(path string) ([]int16, bool) {
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) < 44 {
		return nil, false
	}
	if string(raw[0:4]) != "RIFF" || string(raw[8:12]) != "WAVE" {
		return nil, false
	}
	var audioFmt, numCh, bitsPerSample uint16
	var sampleRate uint32
	var data []byte
	pos := 12
	for pos+8 <= len(raw) {
		id := string(raw[pos : pos+4])
		sz := int(binary.LittleEndian.Uint32(raw[pos+4 : pos+8]))
		pos += 8
		if sz < 0 || pos+sz > len(raw) {
			break
		}
		switch id {
		case "fmt ":
			if sz >= 16 {
				audioFmt = binary.LittleEndian.Uint16(raw[pos : pos+2])
				numCh = binary.LittleEndian.Uint16(raw[pos+2 : pos+4])
				sampleRate = binary.LittleEndian.Uint32(raw[pos+4 : pos+8])
				bitsPerSample = binary.LittleEndian.Uint16(raw[pos+14 : pos+16])
			}
		case "data":
			data = raw[pos : pos+sz]
		}
		pos += sz
		if sz%2 == 1 {
			pos++
		}
	}
	if audioFmt != 1 || bitsPerSample != 16 || (numCh != 1 && numCh != 2) || sampleRate == 0 || len(data) < int(numCh)*2 {
		return nil, false
	}

	srcFrames := len(data) / (int(numCh) * 2)
	srcStereo := make([]int16, srcFrames*2)
	if numCh == 2 {
		for i := 0; i < srcFrames*2; i++ {
			srcStereo[i] = int16(binary.LittleEndian.Uint16(data[i*2 : i*2+2]))
		}
	} else {
		for i := 0; i < srcFrames; i++ {
			v := int16(binary.LittleEndian.Uint16(data[i*2 : i*2+2]))
			srcStereo[i*2] = v
			srcStereo[i*2+1] = v
		}
	}

	if sampleRate == AudioSampleRate {
		return srcStereo, true
	}

	// Linear resample to 48 kHz
	ratio := float64(sampleRate) / float64(AudioSampleRate)
	dstFrames := int(math.Round(float64(srcFrames) / ratio))
	if dstFrames <= 0 {
		return nil, false
	}
	dst := make([]int16, dstFrames*2)
	for i := 0; i < dstFrames; i++ {
		sf := float64(i) * ratio
		idx0 := int(sf)
		if idx0 >= srcFrames-1 {
			idx0 = srcFrames - 1
			dst[i*2] = srcStereo[idx0*2]
			dst[i*2+1] = srcStereo[idx0*2+1]
			continue
		}
		frac := sf - float64(idx0)
		idx1 := idx0 + 1
		l := float64(srcStereo[idx0*2])*(1-frac) + float64(srcStereo[idx1*2])*frac
		r := float64(srcStereo[idx0*2+1])*(1-frac) + float64(srcStereo[idx1*2+1])*frac
		dst[i*2] = clampInt16(l)
		dst[i*2+1] = clampInt16(r)
	}
	return dst, true
}

func computeAudioPeaks(samples []int16, sampleRate, peaksPerSec int) []float32 {
	frames := len(samples) / 2
	if frames <= 0 || sampleRate <= 0 || peaksPerSec <= 0 {
		return nil
	}
	binFrames := sampleRate / peaksPerSec
	if binFrames < 1 {
		binFrames = 1
	}
	nBins := (frames + binFrames - 1) / binFrames
	peaks := make([]float32, nBins)
	for b := 0; b < nBins; b++ {
		start := b * binFrames
		end := start + binFrames
		if end > frames {
			end = frames
		}
		var maxAbs int32
		for f := start; f < end; f++ {
			l := int32(samples[f*2])
			if l < 0 {
				l = -l
			}
			r := int32(samples[f*2+1])
			if r < 0 {
				r = -r
			}
			if l > maxAbs {
				maxAbs = l
			}
			if r > maxAbs {
				maxAbs = r
			}
		}
		peaks[b] = float32(maxAbs) / 32767.0
	}
	return peaks
}

// ProbeAudioDurationSec probes an audio file's duration in seconds using ffprobe (or WAV header fallback).
func ProbeAudioDurationSec(path string) float64 {
	if strings.HasSuffix(strings.ToLower(path), ".wav") {
		if tr := DecodeAudioTrack(path); tr != nil && tr.DurationSec > 0 {
			return tr.DurationSec
		}
	}
	ffprobePath, err := exec.LookPath("ffprobe")
	if err != nil {
		return 0
	}
	cmd := exec.Command(ffprobePath,
		"-v", "error",
		"-show_entries", "format=duration",
		"-of", "json",
		path,
	)
	hideEngineCmd(cmd)
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Start(); err != nil {
		return 0
	}
	_ = procjob.AssignProcess(cmd)
	if err := cmd.Wait(); err != nil {
		return 0
	}
	var parsed struct {
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if json.Unmarshal(out.Bytes(), &parsed) == nil && parsed.Format.Duration != "" {
		if d, err := strconv.ParseFloat(parsed.Format.Duration, 64); err == nil && d > 0 {
			return d
		}
	}
	return 0
}

func clampInt16(v float64) int16 {
	if v > 32767 {
		return 32767
	}
	if v < -32767 {
		return -32767
	}
	return int16(math.Round(v))
}

func softLimitSample(v float64) int16 {
	// Normalize to [-1, 1], apply gentle soft clipping above 0.92 so multi-track sums never crackle
	norm := v / 32767.0
	if norm > 0.92 {
		norm = 0.92 + 0.08*math.Tanh((norm-0.92)/0.08)
	} else if norm < -0.92 {
		norm = -0.92 + 0.08*math.Tanh((norm+0.92)/0.08)
	}
	return clampInt16(norm * 32767.0)
}

// MixAudioWindow mixes all audible layers/clips in proj.Scene for [startSample, startSample+numFrames)
// into interleaved stereo int16 slice `out` (length >= numFrames*2) at AudioSampleRate (48 kHz).
// When decodeBlocking is true (offline export), uncached audio tracks are decoded synchronously;
// when false (real-time playback), uncached tracks trigger background decode so audio never stalls!
func MixAudioWindow(proj *Project, startSample int64, numFrames int, out []int16, masterGain float64, decodeBlocking bool) (bool, float32, float32) {
	if numFrames <= 0 || len(out) < numFrames*2 {
		return false, 0, 0
	}
	for i := 0; i < numFrames*2; i++ {
		out[i] = 0
	}
	if proj == nil || masterGain <= 0.0001 {
		return false, 0, 0
	}

	mixBuf := make([]float64, numFrames*2)
	proj.RLock()
	fps := proj.FPS
	if fps <= 0 {
		fps = 60
	}
	hasAudio := mixSceneAudioLocked(proj, proj.Scene, startSample, numFrames, fps, masterGain, decodeBlocking, 0, mixBuf)
	proj.RUnlock()

	if !hasAudio {
		return false, 0, 0
	}
	var pkL, pkR float64
	for i := 0; i < numFrames; i++ {
		l := mixBuf[i*2]
		r := mixBuf[i*2+1]
		sl := softLimitSample(l)
		sr := softLimitSample(r)
		out[i*2] = sl
		out[i*2+1] = sr
		al := math.Abs(float64(sl)) / 32767.0
		ar := math.Abs(float64(sr)) / 32767.0
		if al > pkL {
			pkL = al
		}
		if ar > pkR {
			pkR = ar
		}
	}
	return true, float32(pkL), float32(pkR)
}

func mixSceneAudioLocked(proj *Project, sc *Scene, startSample int64, numFrames int, fps float64, gain float64, decodeBlocking bool, depth int, mixBuf []float64) bool {
	if sc == nil || depth > 3 || gain <= 0.0001 {
		return false
	}
	anySolo := false
	for _, l := range sc.Layers {
		if l.Solo {
			anySolo = true
			break
		}
	}

	samplesPerFrame := float64(AudioSampleRate) / fps
	anyMixed := false

	for _, cl := range sc.Clips {
		if cl == nil || !cl.Enabled {
			continue
		}
		if cl.LayerIndex >= 0 && cl.LayerIndex < len(sc.Layers) {
			ly := sc.Layers[cl.LayerIndex]
			if ly.Muted || (anySolo && !ly.Solo) {
				continue
			}
		}

		clipStartSample := int64(math.Round(float64(cl.StartFrame) * samplesPerFrame))
		clipEndSample := int64(math.Round(float64(cl.EndFrame()) * samplesPerFrame))
		winEnd := startSample + int64(numFrames)
		if winEnd <= clipStartSample || startSample >= clipEndSample {
			continue
		}

		// Evaluate clip volume (supports keyframed & expression-driven Volume parameter!)
		midFrame := int(math.Floor(float64(startSample+int64(numFrames/2)) / samplesPerFrame))
		localFrame := midFrame - cl.StartFrame
		if localFrame < 0 {
			localFrame = 0
		}
		vol := 1.0
		if vp := cl.Param("volume"); vp != nil {
			vol = EvalParam(vp, localFrame)
			if vol < 0 {
				vol = 0
			}
		}
		if vol <= 0.0001 {
			continue
		}
		effGain := gain * vol

		// Nested Pre-Composition audio recursion
		if cl.Kind == ClipKindComp && cl.CompID != "" {
			if sub := proj.CompByID(cl.CompID); sub != nil {
				subFPS := sub.FPS
				if subFPS <= 0 {
					subFPS = fps
				}
				// Shift window relative to clip start
				subStart := startSample - clipStartSample
				if subStart < 0 {
					// Partial overlap at start of clip
					skip := int(-subStart)
					if skip < numFrames {
						if mixSceneAudioLocked(proj, sub, 0, numFrames-skip, subFPS, effGain, decodeBlocking, depth+1, mixBuf[skip*2:]) {
							anyMixed = true
						}
					}
				} else {
					avail := int(clipEndSample - startSample)
					n := numFrames
					if avail < n {
						n = avail
					}
					if n > 0 && mixSceneAudioLocked(proj, sub, subStart, n, subFPS, effGain, decodeBlocking, depth+1, mixBuf[:n*2]) {
						anyMixed = true
					}
				}
			}
			continue
		}

		if cl.Kind != ClipKindMedia || cl.AssetID == "" {
			continue
		}
		asset := proj.MediaByID(cl.AssetID)
		if asset == nil || (asset.Kind != MediaAudio && asset.Kind != MediaVideo) || asset.Path == "" {
			continue
		}

		var tr *AudioTrack
		if decodeBlocking {
			tr = DecodeAudioTrack(asset.Path)
		} else {
			tr = PeekAudioTrack(asset.Path)
			if tr == nil {
				PreloadAudioAsync(asset.Path, nil)
				continue
			}
		}
		if tr == nil || !tr.HasAudio {
			continue
		}

		trFrames := tr.NumFrames()
		for i := 0; i < numFrames; i++ {
			gSample := startSample + int64(i)
			if gSample < clipStartSample || gSample >= clipEndSample {
				continue
			}
			srcIdx := int(gSample - clipStartSample)
			if srcIdx < 0 || srcIdx >= trFrames {
				continue
			}
			mixBuf[i*2] += float64(tr.Samples[srcIdx*2]) * effGain
			mixBuf[i*2+1] += float64(tr.Samples[srcIdx*2+1]) * effGain
			anyMixed = true
		}
	}
	return anyMixed
}

// RenderAudioWAV renders the mixed stereo 48 kHz 16-bit audio for [startFrame, endFrame) to a WAV file.
// Returns (false, nil) if there is zero audible audio in the requested range.
func RenderAudioWAV(proj *Project, startFrame, endFrame int, fps float64, outPath string) (bool, error) {
	if proj == nil || endFrame <= startFrame {
		return false, nil
	}
	if fps <= 0 {
		fps = proj.FPS
	}
	if fps <= 0 {
		fps = 60
	}
	samplesPerFrame := float64(AudioSampleRate) / fps
	startSample := int64(math.Round(float64(startFrame) * samplesPerFrame))
	totalFrames := int(math.Round(float64(endFrame-startFrame) * samplesPerFrame))
	if totalFrames <= 0 {
		return false, nil
	}

	pcm := make([]int16, totalFrames*2)
	const chunk = 4096
	anyAudio := false
	for off := 0; off < totalFrames; off += chunk {
		n := chunk
		if off+n > totalFrames {
			n = totalFrames - off
		}
		has, _, _ := MixAudioWindow(proj, startSample+int64(off), n, pcm[off*2:(off+n)*2], 1.0, true)
		if has {
			anyAudio = true
		}
	}
	if !anyAudio {
		return false, nil
	}

	if err := writeWAVFile(outPath, pcm, AudioSampleRate, AudioChannels); err != nil {
		return false, err
	}
	return true, nil
}

func writeWAVFile(path string, samples []int16, sampleRate, channels int) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	dataBytes := uint32(len(samples) * 2)
	byteRate := uint32(sampleRate * channels * 2)
	blockAlign := uint16(channels * 2)

	var hdr [44]byte
	copy(hdr[0:4], "RIFF")
	binary.LittleEndian.PutUint32(hdr[4:8], 36+dataBytes)
	copy(hdr[8:12], "WAVE")
	copy(hdr[12:16], "fmt ")
	binary.LittleEndian.PutUint32(hdr[16:20], 16)
	binary.LittleEndian.PutUint16(hdr[20:22], 1) // PCM
	binary.LittleEndian.PutUint16(hdr[22:24], uint16(channels))
	binary.LittleEndian.PutUint32(hdr[24:28], uint32(sampleRate))
	binary.LittleEndian.PutUint32(hdr[28:32], byteRate)
	binary.LittleEndian.PutUint16(hdr[32:34], blockAlign)
	binary.LittleEndian.PutUint16(hdr[34:36], 16) // bits per sample
	copy(hdr[36:40], "data")
	binary.LittleEndian.PutUint32(hdr[40:44], dataBytes)

	if _, err := f.Write(hdr[:]); err != nil {
		return err
	}
	raw := make([]byte, len(samples)*2)
	for i, s := range samples {
		binary.LittleEndian.PutUint16(raw[i*2:i*2+2], uint16(s))
	}
	_, err = f.Write(raw)
	return err
}
