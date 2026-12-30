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
