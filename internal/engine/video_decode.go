package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"sync"

	"avvvi/internal/procjob"
)

// VideoMeta holds probed stream dimensions, frame rate, and duration from ffprobe.
type VideoMeta struct {
	Width          int
	Height         int
	FPS            float64
	DurationFrames int
}

type ffprobeOut struct {
	Streams []struct {
		Width        int    `json:"width"`
		Height       int    `json:"height"`
		RFrameRate   string `json:"r_frame_rate"`
		AvgFrameRate string `json:"avg_frame_rate"`
		Duration     string `json:"duration"`
		NbFrames     string `json:"nb_frames"`
	} `json:"streams"`
	Format struct {
		Duration string `json:"duration"`
	} `json:"format"`
}

func parseFFRate(s string) float64 {
	s = strings.TrimSpace(s)
	if s == "" || s == "0/0" {
		return 0
	}
	if idx := strings.IndexByte(s, '/'); idx >= 0 {
		num, err1 := strconv.ParseFloat(s[:idx], 64)
		den, err2 := strconv.ParseFloat(s[idx+1:], 64)
		if err1 == nil && err2 == nil && den > 0 {
			return num / den
		}
		return 0
	}
	v, _ := strconv.ParseFloat(s, 64)
	return v
}

// ProbeVideoMeta extracts real width, height, FPS, and frame count using ffprobe (Zero-CGO, hidden console).
func ProbeVideoMeta(path string) (VideoMeta, error) {
	meta := VideoMeta{Width: 1280, Height: 720, FPS: 30, DurationFrames: 180}
	ffprobePath, err := exec.LookPath("ffprobe")
	if err != nil {
		return meta, err
	}
	cmd := exec.Command(ffprobePath,
		"-v", "error",
		"-select_streams", "v:0",
		"-show_entries", "stream=width,height,r_frame_rate,avg_frame_rate,duration,nb_frames",
		"-show_entries", "format=duration",
		"-of", "json",
		path,
	)
	hideEngineCmd(cmd)
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Start(); err != nil {
		return meta, err
	}
	_ = procjob.AssignProcess(cmd)
	if err := cmd.Wait(); err != nil {
		return meta, err
	}
	var parsed ffprobeOut
	if err := json.Unmarshal(out.Bytes(), &parsed); err != nil {
		return meta, err
	}
	if len(parsed.Streams) > 0 {
		st := parsed.Streams[0]
		if st.Width > 0 && st.Height > 0 {
			meta.Width = st.Width
			meta.Height = st.Height
		}
		fps := parseFFRate(st.AvgFrameRate)
		if fps <= 0 || fps > 240 {
			fps = parseFFRate(st.RFrameRate)
		}
		if fps > 0 && fps <= 240 {
			meta.FPS = fps
		}
		durSec := 0.0
		if st.Duration != "" {
			durSec, _ = strconv.ParseFloat(st.Duration, 64)
		}
		if durSec <= 0 && parsed.Format.Duration != "" {
			durSec, _ = strconv.ParseFloat(parsed.Format.Duration, 64)
		}
		if st.NbFrames != "" {
			if nf, err := strconv.Atoi(st.NbFrames); err == nil && nf > 0 {
				meta.DurationFrames = nf
			}
		}
		if durSec > 0 && meta.FPS > 0 {
			computed := int(math.Round(durSec * meta.FPS))
			if computed > 0 && (meta.DurationFrames <= 0 || meta.DurationFrames == 180) {
				meta.DurationFrames = computed
			}
		}
	}
	return meta, nil
}

type videoCacheKey struct {
	path  string
	frame int
}

type videoFrameEntry struct {
	w      int
	h      int
	pixels []byte
	stamp  uint64
}

type videoDecodePool struct {
	mu       sync.Mutex
	entries  map[videoCacheKey]*videoFrameEntry
	failed   map[string]bool
	inflight map[string]*sync.Mutex // per-path decode lock so scrubbing doesn't spawn concurrent ffmpegs
	stamp    uint64
	maxBytes int64 // <= 0 means Unlimited
	curBytes int64
}

var globalVideoCache = &videoDecodePool{
	entries:  make(map[videoCacheKey]*videoFrameEntry, 64),
	failed:   make(map[string]bool),
	inflight: make(map[string]*sync.Mutex),
	maxBytes: 256 * 1024 * 1024, // Bounded 256 MB LRU by default to prevent runaway RAM usage
}

var (
	hwAccelOnce sync.Once
	hwAccelName string // "d3d11va" | "dxva2" | "cuda" | ""
	hwAccelFail sync.Map
)

// DetectVideoHWAccel probes ffmpeg once for the best Windows GPU hardware video decoder.
func DetectVideoHWAccel() string {
	hwAccelOnce.Do(func() {
		ffmpegPath, err := exec.LookPath("ffmpeg")
		if err != nil {
			return
		}
		cmd := exec.Command(ffmpegPath, "-hide_banner", "-hwaccels")
		hideEngineCmd(cmd)
		var out bytes.Buffer
		cmd.Stdout = &out
		if cmd.Start() == nil {
			_ = procjob.AssignProcess(cmd)
			_ = cmd.Wait()
		}
		txt := strings.ToLower(out.String())
		for _, cand := range []string{"d3d11va", "dxva2", "cuda", "qsv"} {
			if strings.Contains(txt, cand) {
				hwAccelName = cand
				return
			}
		}
	})
	return hwAccelName
}

// VideoCacheStatsMB returns (cachedFrames, usedMB, limitMB) for the decoded video LRU cache.
func VideoCacheStatsMB() (int, float64, float64) {
	globalVideoCache.mu.Lock()
	defer globalVideoCache.mu.Unlock()
	return len(globalVideoCache.entries),
		float64(globalVideoCache.curBytes) / (1024 * 1024),
		float64(globalVideoCache.maxBytes) / (1024 * 1024)
}

// TrimVideoCache shrinks the decoded video frame cache down to targetMB immediately.
func TrimVideoCache(targetMB int) {
	globalVideoCache.mu.Lock()
	prev := globalVideoCache.maxBytes
	if targetMB <= 0 {
		globalVideoCache.entries = make(map[videoCacheKey]*videoFrameEntry, 64)
		globalVideoCache.curBytes = 0
		globalVideoCache.mu.Unlock()
		return
	}
	globalVideoCache.maxBytes = int64(targetMB) * 1024 * 1024
	globalVideoCache.evictLocked()
	globalVideoCache.maxBytes = prev
	globalVideoCache.mu.Unlock()
}

// SetVideoCacheLimitMB configures the decoded video frame cache ceiling (mb <= 0 means Unlimited).
func SetVideoCacheLimitMB(mb int) {
	globalVideoCache.mu.Lock()
	if mb <= 0 {
		globalVideoCache.maxBytes = 0
	} else {
		globalVideoCache.maxBytes = int64(mb) * 1024 * 1024
		globalVideoCache.evictLocked()
	}
	globalVideoCache.mu.Unlock()
}

// ClearVideoCache evicts all decoded video frames from memory.
func ClearVideoCache() {
	globalVideoCache.mu.Lock()
	globalVideoCache.entries = make(map[videoCacheKey]*videoFrameEntry, 128)
	globalVideoCache.failed = make(map[string]bool)
	globalVideoCache.curBytes = 0
	globalVideoCache.mu.Unlock()
}

func (vp *videoDecodePool) pathLock(path string) *sync.Mutex {
	vp.mu.Lock()
	defer vp.mu.Unlock()
	m, ok := vp.inflight[path]
	if !ok {
		m = &sync.Mutex{}
		vp.inflight[path] = m
	}
	return m
}

func (vp *videoDecodePool) get(path string, frame int) (int, int, []byte, bool) {
	vp.mu.Lock()
	defer vp.mu.Unlock()
	e, ok := vp.entries[videoCacheKey{path: path, frame: frame}]
	if !ok {
		return 0, 0, nil, false
	}
	vp.stamp++
	e.stamp = vp.stamp
	return e.w, e.h, e.pixels, true
}

func (vp *videoDecodePool) put(path string, frame, w, h int, px []byte) {
	vp.mu.Lock()
	defer vp.mu.Unlock()
	k := videoCacheKey{path: path, frame: frame}
	if old, ok := vp.entries[k]; ok {
		vp.curBytes -= int64(len(old.pixels))
	}
	vp.stamp++
	vp.entries[k] = &videoFrameEntry{w: w, h: h, pixels: px, stamp: vp.stamp}
	vp.curBytes += int64(len(px))
	vp.evictLocked()
}

func (vp *videoDecodePool) evictLocked() {
	if vp.maxBytes <= 0 {
		return
	}
	for vp.curBytes > vp.maxBytes && len(vp.entries) > 8 {
		var oldestKey videoCacheKey
		var oldestStamp uint64 = ^uint64(0)
		for ek, ev := range vp.entries {
			if ev.stamp < oldestStamp {
				oldestStamp = ev.stamp
				oldestKey = ek
			}
		}
		if ev, ok := vp.entries[oldestKey]; ok {
			vp.curBytes -= int64(len(ev.pixels))
			delete(vp.entries, oldestKey)
		} else {
			break
		}
	}
}

// VideoFrameAt decodes and caches real RGBA frames from a video MediaAsset using ffmpeg
// in fast 20-frame chunks so playback and scrubbing are smooth without per-frame process spawns.
func VideoFrameAt(asset *MediaAsset, compLocalFrame int, compFPS float64) (int, int, []byte) {
	if asset == nil || asset.Kind != MediaVideo || asset.Path == "" {
		return 0, 0, nil
	}
	if compFPS <= 0 {
		compFPS = 60
	}
	vfps := asset.FPS
	if vfps <= 0 {
		vfps = 30
	}
	// Map composition local frame to source video frame index
	srcFrame := int(math.Floor(float64(maxInt(0, compLocalFrame)) * (vfps / compFPS)))
	if asset.DurationFrames > 0 && srcFrame >= asset.DurationFrames {
		srcFrame = asset.DurationFrames - 1
	}
	if srcFrame < 0 {
		srcFrame = 0
	}

	if w, h, px, ok := globalVideoCache.get(asset.Path, srcFrame); ok {
		return w, h, px
	}

	globalVideoCache.mu.Lock()
	if globalVideoCache.failed[asset.Path] {
		globalVideoCache.mu.Unlock()
		return 0, 0, nil
	}
	globalVideoCache.mu.Unlock()

	pl := globalVideoCache.pathLock(asset.Path)
	pl.Lock()
	defer pl.Unlock()

	// Re-check cache after acquiring per-path lock
	if w, h, px, ok := globalVideoCache.get(asset.Path, srcFrame); ok {
		return w, h, px
	}

	ffmpegPath, err := exec.LookPath("ffmpeg")
	if err != nil {
		globalVideoCache.mu.Lock()
		globalVideoCache.failed[asset.Path] = true
		globalVideoCache.mu.Unlock()
		return 0, 0, nil
	}

	// Compute decode dimensions capped at 960x540 (even dimensions) for crisp, fast real-time playback
	dw, dh := asset.Width, asset.Height
	if dw <= 0 || dh <= 0 {
		dw, dh = 960, 540
	}
	maxW, maxH := 960, 540
	if dw > maxW || dh > maxH {
		scale := math.Min(float64(maxW)/float64(dw), float64(maxH)/float64(dh))
		dw = maxInt(2, int(math.Round(float64(dw)*scale))&^1)
		dh = maxInt(2, int(math.Round(float64(dh)*scale))&^1)
	} else {
		dw = maxInt(2, dw&^1)
		dh = maxInt(2, dh&^1)
	}

	// Align chunk start so sequential playback decodes 12 frames in one fast pipe call
	// (using GPU hardware decoding when available, with transparent CPU fallback).
	const chunkSize = 12
	chunkStart := (srcFrame / chunkSize) * chunkSize
	seekSec := float64(chunkStart) / vfps
	decodeCount := chunkSize
	if asset.DurationFrames > 0 && chunkStart+decodeCount > asset.DurationFrames {
		decodeCount = maxInt(1, asset.DurationFrames-chunkStart)
	}

	decodeChunk := func(useHW bool) (int, []byte) {
		args := []string{"-v", "error"}
		if useHW {
			if accel := DetectVideoHWAccel(); accel != "" {
				args = append(args, "-hwaccel", accel)
			}
		}
		args = append(args,
			"-ss", fmt.Sprintf("%.4f", seekSec),
			"-i", asset.Path,
			"-frames:v", strconv.Itoa(decodeCount),
			"-vf", fmt.Sprintf("scale=%d:%d:flags=fast_bilinear", dw, dh),
			"-f", "rawvideo",
			"-pix_fmt", "rgba",
			"pipe:1",
		)
		cmd := exec.Command(ffmpegPath, args...)
		hideEngineCmd(cmd)
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			return 0, nil
		}
		if err := cmd.Start(); err != nil {
			return 0, nil
		}
		_ = procjob.AssignProcess(cmd)

		frameBytes := dw * dh * 4
		var lastPx []byte
		decoded := 0
		for i := 0; i < decodeCount; i++ {
			buf := make([]byte, frameBytes)
			if _, err := io.ReadFull(stdout, buf); err != nil {
				break
			}
			globalVideoCache.put(asset.Path, chunkStart+i, dw, dh, buf)
			lastPx = buf
			decoded++
		}
		_ = cmd.Wait()
		return decoded, lastPx
	}

	useHW := DetectVideoHWAccel() != ""
	if _, failedBefore := hwAccelFail.Load(asset.Path); failedBefore {
		useHW = false
	}
	decoded, lastPx := decodeChunk(useHW)
	if decoded == 0 && useHW {
		// Transparently fall back to CPU decoding if this codec/container rejects GPU hwaccel.
		hwAccelFail.Store(asset.Path, true)
		decoded, lastPx = decodeChunk(false)
	}

	if decoded == 0 {
		// Retry frame 0 if seek overshot near EOF
		if chunkStart > 0 {
			return VideoFrameAt(asset, 0, compFPS)
		}
		globalVideoCache.mu.Lock()
		globalVideoCache.failed[asset.Path] = true
		globalVideoCache.mu.Unlock()
		return 0, 0, nil
	}

	if w, h, px, ok := globalVideoCache.get(asset.Path, srcFrame); ok {
		return w, h, px
	}
	return dw, dh, lastPx
}
