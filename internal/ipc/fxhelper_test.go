package ipc

import (
	"context"
	"path/filepath"
	"testing"
)

func TestFXHelperPingAndCrashRecovery(t *testing.T) {
	aexBin := ResolveHelperBinary(HelperAEX)
	if aexBin == "" {
		// Also try relative to repo root when running `go test ./internal/ipc`.
		aexBin = filepath.Join("..", "..", "bin", "aex-helper.exe")
	}

	w := NewFXWorker("node-test-aex", HelperAEX, aexBin)
	defer w.Close()

	if err := w.Start(context.Background()); err != nil {
		t.Fatalf("failed to start aex-helper (%s): %v", aexBin, err)
	}
	st, errMsg, _ := w.State()
	if st != StateRunning && st != StateMockHealthy {
		t.Fatalf("unexpected state %s (%s)", st, errMsg)
	}

	// Verify crash isolation & clean worker reload.
	w.SimulateCrash("test fault")
	st, _, _ = w.State()
	if st != StateCrashed {
		t.Fatalf("expected StateCrashed, got %s", st)
	}
	if err := w.Reload(context.Background()); err != nil {
		t.Fatalf("failed to reload aex-helper: %v", err)
	}
	st, _, restarts := w.State()
	if st != StateRunning && st != StateMockHealthy {
		t.Fatalf("expected running after reload, got %s", st)
	}
	if restarts != 1 {
		t.Fatalf("expected 1 restart, got %d", restarts)
	}
}

func TestFrameRingBuffer(t *testing.T) {
	rb, err := NewFrameRingBuffer(3, 16, 16)
	if err != nil {
		t.Fatalf("NewFrameRingBuffer failed: %v", err)
	}
	slot, buf, ok := rb.AcquireWriteSlot()
	if !ok || len(buf) != 16*16*4 {
		t.Fatalf("AcquireWriteSlot failed: ok=%v len=%d", ok, len(buf))
	}
	buf[0] = 0xAB
	rb.CommitWrite(slot, 7, 16, 16)

	rslot, rbuf, frame, ok := rb.AcquireReadSlot()
	if !ok || frame != 7 || rbuf[0] != 0xAB {
		t.Fatalf("AcquireReadSlot mismatch: ok=%v frame=%d b0=%x", ok, frame, rbuf[0])
	}
	rb.ReleaseRead(rslot)
}
