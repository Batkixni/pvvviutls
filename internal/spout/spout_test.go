//go:build windows

package spout

import (
	"bytes"
	"testing"
)

func TestSpout2ZeroCopySharedMemoryAlphaRoundTrip(t *testing.T) {
	const w, h = 128, 72
	sender, err := NewSender("PVV_Test_Alpha_Stream", w, h)
	if err != nil {
		t.Fatalf("NewSender failed: %v", err)
	}
	defer sender.Close()

	src := make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := (y*w + x) * 4
			src[i] = byte(x * 2)
			src[i+1] = byte(y * 3)
			src[i+2] = 255
			src[i+3] = byte((x + y) % 256) // Full varying alpha channel
		}
	}
	if err := sender.SendRGBA(w, h, src); err != nil {
		t.Fatalf("SendRGBA failed: %v", err)
	}

	recv, err := OpenReceiver("PVV_Test_Alpha_Stream", w, h)
	if err != nil {
		t.Fatalf("OpenReceiver failed: %v", err)
	}
	defer recv.Close()

	dst := make([]byte, w*h*4)
	rw, rh, seq, err := recv.ReceiveRGBA(dst)
	if err != nil {
		t.Fatalf("ReceiveRGBA failed: %v", err)
	}
	if rw != w || rh != h || seq != 1 {
		t.Fatalf("unexpected spout frame meta: %dx%d seq=%d", rw, rh, seq)
	}
	if !bytes.Equal(src, dst) {
		t.Fatalf("spout RGBA+Alpha pixels did not match byte-for-byte")
	}
}
