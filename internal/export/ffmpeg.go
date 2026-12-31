package export

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"avvvi/internal/engine"
	"avvvi/internal/procjob"
)

var (
	hwEncOnce sync.Once
	hwEncName string // "h264_nvenc" | "h264_amf" | "h264_qsv" | ""
)

// DetectHardwareH264Encoder probes ffmpeg once for an available GPU H.264 hardware encoder
// (NVIDIA NVENC, AMD AMF, or Intel Quick Sync) to offload export encoding from CPU.
func DetectHardwareH264Encoder() string {
	hwEncOnce.Do(func() {
		ffmpegPath, err := exec.LookPath("ffmpeg")
		if err != nil {
			return
		}
		cmd := exec.Command(ffmpegPath, "-hide_banner", "-encoders")
		hideCmdWindow(cmd)
		var out bytes.Buffer
		cmd.Stdout = &out
		if cmd.Start() == nil {
			_ = procjob.AssignProcess(cmd)
			_ = cmd.Wait()
		}
		txt := strings.ToLower(out.String())
		for _, enc := range []string{"h264_nvenc", "h264_amf", "h264_qsv"} {
			if strings.Contains(txt, enc) {
				hwEncName = enc
				return
			}
		}
	})
	return hwEncName
}

// Options configures a deterministic offline FFmpeg export job.
type Options struct {
	OutputPath  string
	Codec       string // "h264" (default), "vp9", "prores", "gif", "png_seq"
	Width       int
	Height      int
	FPS         float64
	StartFrame  int
	EndFrame    int // exclusive
	CRF         int
	BitrateKbps int
	Preset      string
	MotionBlur  bool
	ChannelCap  int // bounded channel capacity for backpressure (prevents OOM)
}

// Progress reports real-time offline export status to the UI.
type Progress struct {
	Running     bool
	Done        bool
	FramesDone  int
	TotalFrames int
	Elapsed     time.Duration
	OutputPath  string
	Error       string
	FFmpegLog   string
}

// Pipeline executes a pull-model deterministic render loop piped into FFmpeg
// with bounded Go channel backpressure and full stderr capture.
type Pipeline struct {
	mu       sync.RWMutex
	progress Progress
	cancel   context.CancelFunc
}

// NewPipeline creates a reusable offline export controller.
func NewPipeline() *Pipeline {
	return &Pipeline{}
}

// Progress returns a thread-safe snapshot of the current export job.
func (p *Pipeline) Progress() Progress {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.progress
}

// Cancel aborts an in-flight export job cleanly.
func (p *Pipeline) Cancel() {
	p.mu.Lock()
	cancel := p.cancel
	p.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// Start launches an asynchronous deterministic export into FFmpeg.
func (p *Pipeline) Start(project *engine.Project, eval *engine.Evaluator, opts Options, onUpdate func(Progress)) error {
	p.mu.Lock()
	if p.progress.Running {
		p.mu.Unlock()
		return fmt.Errorf("export already running")
	}

	if opts.Width <= 0 {
		opts.Width = project.Width
	}
	if opts.Height <= 0 {
		opts.Height = project.Height
	}
	// libx264 yuv420p requires even dimensions.
	opts.Width -= opts.Width % 2
	opts.Height -= opts.Height % 2
	if opts.FPS <= 0 {
		opts.FPS = project.FPS
	}
	if opts.EndFrame <= opts.StartFrame {
		opts.StartFrame = 0
		opts.EndFrame = project.DurationFrames
	}
	if opts.CRF <= 0 {
		opts.CRF = 18
	}
	if opts.Preset == "" {
		opts.Preset = "veryfast"
	}
	if opts.ChannelCap <= 0 {
		opts.ChannelCap = 4
	}
	if opts.OutputPath == "" {
		opts.OutputPath = "avvvi_export.mp4"
	}

	ffmpegPath, err := exec.LookPath("ffmpeg")
	if err != nil {
		p.mu.Unlock()
		return fmt.Errorf("ffmpeg not found in PATH: %w", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	total := opts.EndFrame - opts.StartFrame
	p.progress = Progress{
		Running:     true,
		TotalFrames: total,
		OutputPath:  opts.OutputPath,
	}
	p.mu.Unlock()

	go p.run(ctx, ffmpegPath, project, eval, opts, onUpdate)
	return nil
}

func (p *Pipeline) run(ctx context.Context, ffmpegPath string, project *engine.Project, eval *engine.Evaluator, opts Options, onUpdate func(Progress)) {
	startTime := time.Now()
	total := opts.EndFrame - opts.StartFrame

	codec := strings.ToLower(opts.Codec)
	var tmpAudioWAV string
	hasAudio := false
	if codec != "gif" && codec != "png_seq" {
		tmpPath := filepath.Join(os.TempDir(), fmt.Sprintf("pvvviutls_export_audio_%d.wav", time.Now().UnixNano()))
		if ok, err := engine.RenderAudioWAV(project, opts.StartFrame, opts.EndFrame, opts.FPS, tmpPath); err == nil && ok {
			tmpAudioWAV = tmpPath
			hasAudio = true
			defer os.Remove(tmpAudioWAV)
		}
	}

	// Write single-file outputs to a temporary sibling path first, then rename atomically on success.
	// On cancel or error, the partial staging file is deleted after ffmpeg exits so zero residual files remain.
	actualOutPath := opts.OutputPath
	var stagingPath string
	if codec != "png_seq" {
		ext := filepath.Ext(opts.OutputPath)
		base := strings.TrimSuffix(opts.OutputPath, ext)
		stagingPath = fmt.Sprintf("%s.pvvtmp_%d%s", base, time.Now().UnixNano(), ext)
		actualOutPath = stagingPath
	}

	args := []string{
		"-y",
		"-f", "rawvideo",
		"-pix_fmt", "rgba",
		"-s", fmt.Sprintf("%dx%d", opts.Width, opts.Height),
		"-r", strconv.FormatFloat(opts.FPS, 'f', -1, 64),
		"-i", "pipe:0",
	}
	if hasAudio {
		args = append(args, "-i", tmpAudioWAV, "-map", "0:v:0", "-map", "1:a:0")
	}
	switch codec {
	case "vp9":
		args = append(args, "-c:v", "libvpx-vp9", "-crf", strconv.Itoa(opts.CRF), "-b:v", "0", "-pix_fmt", "yuva420p")
		if hasAudio {
			args = append(args, "-c:a", "libopus", "-b:a", "160k", "-shortest")
		}
		args = append(args, actualOutPath)
	case "prores":
		args = append(args, "-c:v", "prores_ks", "-profile:v", "3", "-pix_fmt", "yuva444p10le")
		if hasAudio {
			args = append(args, "-c:a", "pcm_s16le", "-shortest")
		}
		args = append(args, actualOutPath)
	case "gif":
		args = append(args, "-vf", "split[s0][s1];[s0]palettegen[p];[s1][p]paletteuse", actualOutPath)
	case "png_seq":
		args = append(args, "-c:v", "png", actualOutPath)
	case "h264_hw":
		enc := DetectHardwareH264Encoder()
		if enc == "" {
			enc = "libx264"
		}
		args = append(args, "-c:v", enc)
		if enc == "libx264" {
			args = append(args, "-preset", opts.Preset, "-crf", strconv.Itoa(opts.CRF))
		} else if opts.BitrateKbps > 0 {
			args = append(args, "-b:v", fmt.Sprintf("%dk", opts.BitrateKbps))
		} else {
			args = append(args, "-b:v", "12000k")
		}
		args = append(args, "-pix_fmt", "yuv420p")
		if hasAudio {
			args = append(args, "-c:a", "aac", "-b:a", "192k", "-shortest")
		}
		args = append(args, "-movflags", "+faststart", actualOutPath)
	default: // h264 mp4
		args = append(args, "-c:v", "libx264", "-preset", opts.Preset)
		if opts.BitrateKbps > 0 {
			args = append(args, "-b:v", fmt.Sprintf("%dk", opts.BitrateKbps))
		} else {
			args = append(args, "-crf", strconv.Itoa(opts.CRF))
		}
		args = append(args, "-pix_fmt", "yuv420p")
		if hasAudio {
			args = append(args, "-c:a", "aac", "-b:a", "192k", "-shortest")
		}
		args = append(args, "-movflags", "+faststart", actualOutPath)
	}

	cmd := exec.CommandContext(ctx, ffmpegPath, args...)
	hideCmdWindow(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		p.finish("", fmt.Errorf("ffmpeg stdin pipe: %w", err), total, startTime, onUpdate)
		return
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		p.finish("", fmt.Errorf("ffmpeg start: %w", err), total, startTime, onUpdate)
		return
	}
	_ = procjob.AssignProcess(cmd)

	// Bounded channel enforces strict backpressure: producer pauses when FFmpeg is slower,
	// preventing unbounded RAM growth / OOM on long exports.
	frameCh := make(chan *engine.FrameBuffer, opts.ChannelCap)
	var writeErr error
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer stdin.Close()
		done := 0
		for fb := range frameCh {
			if writeErr == nil {
				_, err := stdin.Write(fb.Pixels[:opts.Width*opts.Height*4])
				if err != nil {
					writeErr = err
				}
			}
			eval.Pool.Release(fb)
			done++
			if done%4 == 0 || done == total {
				p.update(done, total, time.Since(startTime), onUpdate)
			}
		}
	}()

	// Deterministic pull-model frame generator.
	var state engine.SceneState
	for f := opts.StartFrame; f < opts.EndFrame; f++ {
		if ctx.Err() != nil {
			break
		}
		state = eval.Evaluate(project, f, &state)
		fb := eval.Pool.Acquire(opts.Width, opts.Height)
		eval.RenderInto(&state, fb)
		select {
		case frameCh <- fb:
		case <-ctx.Done():
			eval.Pool.Release(fb)
		}
	}
	close(frameCh)
	wg.Wait()

	waitErr := cmd.Wait()
	logTail := tailLines(stderr.String(), 8)
	cleanupPartial := func() {
		if stagingPath != "" {
			_ = os.Remove(stagingPath)
		}
	}
	switch {
	case ctx.Err() != nil:
		cleanupPartial()
		p.finish(logTail, fmt.Errorf("export canceled"), total, startTime, onUpdate)
	case writeErr != nil:
		cleanupPartial()
		p.finish(logTail, fmt.Errorf("pipe write failed: %w", writeErr), total, startTime, onUpdate)
	case waitErr != nil:
		cleanupPartial()
		p.finish(logTail, fmt.Errorf("ffmpeg exited with error: %w", waitErr), total, startTime, onUpdate)
	default:
		if stagingPath != "" {
			_ = os.Remove(opts.OutputPath)
			if err := os.Rename(stagingPath, opts.OutputPath); err != nil {
				cleanupPartial()
				p.finish(logTail, fmt.Errorf("finalize output failed: %w", err), total, startTime, onUpdate)
				return
			}
		}
		p.finish(logTail, nil, total, startTime, onUpdate)
	}
}

func (p *Pipeline) update(done, total int, elapsed time.Duration, onUpdate func(Progress)) {
	p.mu.Lock()
	p.progress.FramesDone = done
	p.progress.TotalFrames = total
	p.progress.Elapsed = elapsed
	snap := p.progress
	p.mu.Unlock()
	if onUpdate != nil {
		onUpdate(snap)
	}
}

func (p *Pipeline) finish(ffmpegLog string, err error, total int, startTime time.Time, onUpdate func(Progress)) {
	p.mu.Lock()
	p.progress.Running = false
	p.progress.Done = err == nil
	p.progress.TotalFrames = total
	p.progress.Elapsed = time.Since(startTime)
	p.progress.FFmpegLog = ffmpegLog
	if err != nil {
		p.progress.Error = err.Error()
	} else {
		p.progress.FramesDone = total
		p.progress.Error = ""
	}
	p.cancel = nil
	snap := p.progress
	p.mu.Unlock()
	if onUpdate != nil {
		onUpdate(snap)
	}
}

func tailLines(s string, maxLines int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) <= maxLines {
		return strings.Join(lines, "\n")
	}
	return strings.Join(lines[len(lines)-maxLines:], "\n")
}
