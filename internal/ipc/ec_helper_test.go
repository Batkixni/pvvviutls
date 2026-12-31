package ipc

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestECHelperScanRenderAndPIDKillIsolation(t *testing.T) {
	ecBin := ResolveHelperBinary(HelperEC)
	if ecBin == "" {
		ecBin = filepath.Join("..", "..", "bin", "ec-helper.exe")
	}
	if _, err := os.Stat(ecBin); err != nil {
		t.Skipf("ec-helper.exe not found at %s", ecBin)
	}

	w := NewFXWorker("node-ec-test", HelperEC, ecBin)
	defer w.Close()

	if err := w.Start(context.Background()); err != nil {
		t.Fatalf("ec-helper Start failed: %v", err)
	}
	effects, err := w.Scan()
	if err != nil {
		t.Fatalf("ec-helper Scan failed: %v", err)
	}
	t.Logf("ec-helper discovered %d pure-Rust CC effects", len(effects))
	if len(effects) < 250 {
		t.Fatalf("expected 250+ CC effects from ec-helper, got %d", len(effects))
	}

	// Render a real Gaussian Blur effect on a sharp white center square and confirm pixels blur!
	const width, height = 64, 64
	src := make([]byte, width*height*4)
	dst := make([]byte, width*height*4)
	for y := 20; y < 44; y++ {
		for x := 20; x < 44; x++ {
			i := (y*width + x) * 4
			src[i], src[i+1], src[i+2], src[i+3] = 255, 255, 255, 255
		}
	}

	w.PluginPath = "ec:ec.blur.gaussian"
	w.EffectID = "ec.blur.gaussian"
	err = w.RenderFrame(width, height, 0.5, 60.0, []ParamSet{
		{ID: "blurriness", Value: 16.0},
	}, src, dst)
	if err != nil {
		t.Fatalf("ec-helper RenderFrame(ec.blur.gaussian) failed: %v", err)
	}
	if bytes.Equal(src, dst) {
		t.Fatalf("expected ec.blur.gaussian to modify pixels, but output matched input identically")
	}
	// Pixel right outside the sharp square (18, 32) should now have non-zero blurred glow!
	edgeIdx := (32*width + 18) * 4
	if dst[edgeIdx+3] == 0 {
		t.Fatalf("expected blurred alpha bleed at (18,32), got 0")
	}

	// Simulate hard crash by killing real ec-helper.exe OS PID -> host must NOT crash & worker becomes StateCrashed!
	pid1 := w.PID()
	if pid1 <= 0 {
		t.Fatalf("expected valid ec-helper PID, got %d", pid1)
	}
	proc, err := os.FindProcess(pid1)
	if err != nil {
		t.Fatalf("FindProcess(%d): %v", pid1, err)
	}
	if err := proc.Kill(); err != nil {
		t.Fatalf("Kill(%d): %v", pid1, err)
	}
	if err := w.RenderFrame(width, height, 0.6, 60.0, nil, src, dst); err == nil {
		t.Fatalf("expected RenderFrame error after killing ec-helper PID")
	}
	st, lastErr, _ := w.State()
	if st != StateCrashed || lastErr == "" {
		t.Fatalf("expected StateCrashed after PID kill, got %s (%q)", st, lastErr)
	}
	// Verify clean Reload recovery!
	if err := w.Reload(context.Background()); err != nil {
		t.Fatalf("ec-helper Reload failed: %v", err)
	}
	st, _, restarts := w.State()
	if st != StateRunning || restarts != 1 {
		t.Fatalf("expected StateRunning with 1 restart after Reload, got %s (%d)", st, restarts)
	}
}
