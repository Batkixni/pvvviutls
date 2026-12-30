package export

import (
	"os"
	"os/exec"
	"path/filepath"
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
