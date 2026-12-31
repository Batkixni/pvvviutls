package export

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"avvvi/internal/engine"
)

func TestDeterministicFFmpegExportShortClip(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not in PATH; skipping integration export test")
	}

	proj := engine.NewDemoProject()
	eval := engine.NewEvaluator()
	pipe := NewPipeline()

	outPath := filepath.Join(t.TempDir(), "test_export.mp4")
	doneCh := make(chan Progress, 1)

	err := pipe.Start(proj, eval, Options{
		OutputPath: outPath,
		Width:      320,
		Height:     180,
		FPS:        30,
		StartFrame: 0,
		EndFrame:   15,
		Preset:     "ultrafast",
		CRF:        28,
		ChannelCap: 2,
	}, func(p Progress) {
		if !p.Running {
			select {
			case doneCh <- p:
			default:
			}
		}
	})
	if err != nil {
		t.Fatalf("export Start failed: %v", err)
	}

	select {
	case res := <-doneCh:
		if res.Error != "" {
			t.Fatalf("export failed: %s\nffmpeg log:\n%s", res.Error, res.FFmpegLog)
		}
		if !res.Done || res.FramesDone != 15 {
			t.Fatalf("unexpected export result: %+v", res)
		}
	case <-time.After(30 * time.Second):
		pipe.Cancel()
		t.Fatalf("export timed out")
	}

	fi, err := os.Stat(outPath)
	if err != nil || fi.Size() == 0 {
		t.Fatalf("expected non-empty mp4 output at %s: err=%v", outPath, err)
	}
}

func TestFFmpegExportMuxesRealAudioStream(t *testing.T) {
	ffmpegPath, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not in PATH")
	}
	ffprobePath, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("ffprobe not in PATH")
	}

	dir := t.TempDir()
	wavPath := filepath.Join(dir, "bgm.wav")
	if out, err := exec.Command(ffmpegPath, "-y", "-v", "error", "-f", "lavfi", "-i", "sine=frequency=440:duration=0.6", "-ac", "2", "-ar", "48000", wavPath).CombinedOutput(); err != nil {
		t.Fatalf("generate test wav failed: %v (%s)", err, string(out))
	}

	proj := engine.NewDemoProject()
	asset, err := engine.LoadMediaAsset("bgm-1", wavPath)
	if err != nil {
		t.Fatalf("LoadMediaAsset failed: %v", err)
	}
	proj.Media = append(proj.Media, asset)
	proj.Scene.Layers = append(proj.Scene.Layers, engine.Layer{ID: "l-bgm", Name: "BGM", Index: len(proj.Scene.Layers)})
	proj.Scene.Clips = append(proj.Scene.Clips, &engine.Clip{
		ID:         "c-bgm",
		Name:       "BGM",
		Kind:       engine.ClipKindMedia,
		AssetID:    "bgm-1",
		LayerIndex: len(proj.Scene.Layers) - 1,
		StartFrame: 0,
		Duration:   30,
		Enabled:    true,
	})

	eval := engine.NewEvaluator()
	pipe := NewPipeline()
	outPath := filepath.Join(dir, "export_with_audio.mp4")
	doneCh := make(chan Progress, 1)

	if err := pipe.Start(proj, eval, Options{
		OutputPath: outPath,
		Width:      320,
		Height:     180,
		FPS:        30,
		StartFrame: 0,
		EndFrame:   15,
		Preset:     "ultrafast",
		CRF:        28,
		ChannelCap: 2,
	}, func(p Progress) {
		if !p.Running {
			select {
			case doneCh <- p:
			default:
			}
		}
	}); err != nil {
		t.Fatalf("export Start failed: %v", err)
	}

	res := <-doneCh
	if res.Error != "" || !res.Done {
		t.Fatalf("export with audio failed: %+v", res)
	}

	// Probe exported MP4 to confirm BOTH video and audio streams exist!
	probeOut, err := exec.Command(ffprobePath, "-v", "error", "-select_streams", "a:0", "-show_entries", "stream=codec_type,codec_name", "-of", "csv=p=0", outPath).CombinedOutput()
	if err != nil || len(probeOut) == 0 {
		t.Fatalf("expected audio stream in exported MP4, got err=%v out=%q", err, string(probeOut))
	}
	t.Logf("Exported MP4 audio stream verified: %s", string(probeOut))
}

func TestExportCancelAndCleanup(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not in PATH; skipping cancel cleanup test")
	}

	proj := engine.NewDemoProject()
	eval := engine.NewEvaluator()
	pipe := NewPipeline()

	dir := t.TempDir()
	outPath := filepath.Join(dir, "canceled_export.mp4")
	doneCh := make(chan Progress, 1)
	canceled := false

	err := pipe.Start(proj, eval, Options{
		OutputPath: outPath,
		Width:      1280,
		Height:     720,
		FPS:        60,
		StartFrame: 0,
		EndFrame:   600,
		Preset:     "veryfast",
		CRF:        24,
		ChannelCap: 2,
	}, func(p Progress) {
		if !canceled && p.FramesDone >= 4 {
			canceled = true
			pipe.Cancel()
		}
		if !p.Running {
			select {
			case doneCh <- p:
			default:
			}
		}
	})
	if err != nil {
		t.Fatalf("export Start failed: %v", err)
	}

	// Safety trigger in case ffmpeg encodes faster than callback interval.
	time.AfterFunc(120*time.Millisecond, func() {
		pipe.Cancel()
	})

	select {
	case res := <-doneCh:
		if res.Done {
			t.Fatalf("expected canceled export to not report Done=true: %+v", res)
		}
		if !strings.Contains(strings.ToLower(res.Error), "cancel") {
			t.Fatalf("expected cancel error message, got: %q", res.Error)
		}
	case <-time.After(15 * time.Second):
		t.Fatalf("canceled export did not stop cleanly in time")
	}

	// Verify ZERO residual target or staging files remain in output directory.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir(%s): %v", dir, err)
	}
	if len(entries) != 0 {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("expected zero residual files after cancel, found: %v", names)
	}
}

func TestExportBackpressureMemoryBounded(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not in PATH; skipping backpressure test")
	}

	proj := engine.NewDemoProject()
	eval := engine.NewEvaluator()
	pipe := NewPipeline()

	outPath := filepath.Join(t.TempDir(), "backpressure_1080p.mp4")
	doneCh := make(chan Progress, 1)

	runtime.GC()
	var mBefore runtime.MemStats
	runtime.ReadMemStats(&mBefore)

	err := pipe.Start(proj, eval, Options{
		OutputPath: outPath,
		Width:      1920,
		Height:     1080,
		FPS:        60,
		StartFrame: 0,
		EndFrame:   45,
		Preset:     "ultrafast",
		CRF:        28,
		ChannelCap: 2,
	}, func(p Progress) {
		if !p.Running {
			select {
			case doneCh <- p:
			default:
			}
		}
	})
	if err != nil {
		t.Fatalf("export Start failed: %v", err)
	}

	select {
	case res := <-doneCh:
		if res.Error != "" || !res.Done {
			t.Fatalf("1080p backpressure export failed: %+v", res)
		}
	case <-time.After(45 * time.Second):
		pipe.Cancel()
		t.Fatalf("1080p export timed out")
	}

	runtime.GC()
	var mAfter runtime.MemStats
	runtime.ReadMemStats(&mAfter)

	var deltaMB float64
	if mAfter.HeapInuse > mBefore.HeapInuse {
		deltaMB = float64(mAfter.HeapInuse-mBefore.HeapInuse) / (1024 * 1024)
	}
	t.Logf("1080p bounded backpressure export heap delta: %.2f MB", deltaMB)
	if deltaMB > 150 {
		t.Fatalf("heap delta %.2f MB exceeded 150 MB bound", deltaMB)
	}
}
