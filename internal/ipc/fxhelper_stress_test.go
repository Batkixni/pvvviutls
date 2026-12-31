package ipc

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// TestFXHelperRealPIDKillIsolation verifies that forcibly killing the real child worker PID
// never crashes the host, transitions the worker cleanly to StateCrashed (so the UI marks
// the node red), and allows clean Reload recovery with a fresh PID.
func TestFXHelperRealPIDKillIsolation(t *testing.T) {
	aexBin := ResolveHelperBinary(HelperAEX)
	if aexBin == "" {
		aexBin = filepath.Join("..", "..", "bin", "aex-helper.exe")
	}
	if _, err := os.Stat(aexBin); err != nil {
		t.Skipf("aex-helper binary not found at %s", aexBin)
	}

	w := NewFXWorker("node-kill-test", HelperAEX, aexBin)
	defer w.Close()

	if err := w.Start(context.Background()); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	pid1 := w.PID()
	if pid1 <= 0 {
		t.Fatalf("expected valid child PID, got %d", pid1)
	}

	// Forcibly kill the child process via OS signal to simulate an uncontrolled native crash.
	proc, err := os.FindProcess(pid1)
	if err != nil {
		t.Fatalf("FindProcess(%d): %v", pid1, err)
	}
	if err := proc.Kill(); err != nil {
		t.Fatalf("Kill(%d): %v", pid1, err)
	}

	// Subsequent IPC call must return an error without panicking and mark the worker CRASHED.
	_, callErr := w.Load("nonexistent.aex")
	if callErr == nil {
		t.Fatalf("expected error after child PID was killed")
	}
	st, lastErr, _ := w.State()
	if st != StateCrashed || lastErr == "" {
		t.Fatalf("expected StateCrashed with reason after PID kill, got state=%s err=%q", st, lastErr)
	}

	// One-click Reload must recover cleanly with a new OS process.
	if err := w.Reload(context.Background()); err != nil {
		t.Fatalf("Reload after kill failed: %v", err)
	}
	st, _, restarts := w.State()
	pid2 := w.PID()
	if st != StateRunning || restarts != 1 || pid2 <= 0 {
		t.Fatalf("unexpected state after reload: state=%s restarts=%d pid2=%d", st, restarts, pid2)
	}
}

// TestFXHelperStress1000Frames validates long-lived IPC stability across 1,000 consecutive
// render frames with bounded memory growth and zero leftover zombie processes.
func TestFXHelperStress1000Frames(t *testing.T) {
	aexBin := ResolveHelperBinary(HelperAEX)
	if aexBin == "" {
		aexBin = filepath.Join("..", "..", "bin", "aex-helper.exe")
	}
	pluginPath, err := filepath.Abs(filepath.Join("..", "..", "plugins", "AEPixelSorter2.aex"))
	if err != nil {
		t.Fatalf("abs plugin path: %v", err)
	}
	if _, err := os.Stat(aexBin); err != nil {
		t.Skipf("aex-helper binary not found at %s", aexBin)
	}
	if _, err := os.Stat(pluginPath); err != nil {
		t.Skipf("test plugin not found at %s", pluginPath)
	}

	w := NewFXWorker("node-stress-1000", HelperAEX, aexBin)
	if err := w.Start(context.Background()); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	defer w.Close()

	manifests, err := w.Load(pluginPath)
	if err != nil || len(manifests) == 0 {
		t.Fatalf("Load(%s) failed: manifests=%d err=%v", pluginPath, len(manifests), err)
	}
	w.EffectID = manifests[0].ID

	const width, height = 64, 64
	src := make([]byte, width*height*4)
	dst := make([]byte, width*height*4)
	for i := 0; i < len(src); i += 4 {
		src[i] = byte((i / 4) % 256)
		src[i+1] = 128
		src[i+2] = 200
		src[i+3] = 255
	}

	// Warm up 10 frames before taking memory baseline.
	for f := 0; f < 10; f++ {
		if err := w.RenderFrame(width, height, float64(f)/60.0, 60.0, nil, src, dst); err != nil {
			t.Fatalf("warmup frame %d failed: %v", f, err)
		}
	}
	runtime.GC()
	var mBefore runtime.MemStats
	runtime.ReadMemStats(&mBefore)

	const totalFrames = 1000
	for f := 0; f < totalFrames; f++ {
		if err := w.RenderFrame(width, height, float64(f)/60.0, 60.0, nil, src, dst); err != nil {
			t.Fatalf("stress frame %d failed: %v", f, err)
		}
	}

	runtime.GC()
	var mAfter runtime.MemStats
	runtime.ReadMemStats(&mAfter)

	var heapDeltaMB float64
	if mAfter.HeapInuse > mBefore.HeapInuse {
		heapDeltaMB = float64(mAfter.HeapInuse-mBefore.HeapInuse) / (1024 * 1024)
	}
	t.Logf("1000-frame aex-helper stress complete: heapDelta=%.2f MB", heapDeltaMB)
	if heapDeltaMB > 64 {
		t.Fatalf("excessive heap growth over 1000 frames: %.2f MB", heapDeltaMB)
	}

	pid := w.PID()
	w.Close()
	if w.PID() != 0 {
		t.Fatalf("expected PID 0 after Close, got %d", w.PID())
	}
	st, _, _ := w.State()
	if st != StateStopped {
		t.Fatalf("expected StateStopped after Close (pid %d), got %s", pid, st)
	}
}
