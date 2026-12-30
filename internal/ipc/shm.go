package ipc

import (
	"errors"
	"sync/atomic"
)

// RingSlotHeader describes a single frame slot in the Shared Memory Ring Buffer
// designed for zero-copy high-throughput pixel exchange with native workers.
type RingSlotHeader struct {
	FrameIndex uint64
	Width      uint32
	Height     uint32
	ByteLength uint32
	Ready      atomic.Uint32
}

// FrameRingBuffer provides a pre-allocated lock-free ring buffer of RGBA pixel slots.
// In-process memory backing is used by default (zero-CGO); OS file-mapping/shm_open
// regions bind to the exact same slot layout for cross-process zero-copy transfer.
type FrameRingBuffer struct {
	SlotCount int
	SlotBytes int
	Slots     []RingSlotHeader
	Data      []byte

	writeIdx atomic.Uint64
	readIdx  atomic.Uint64
}

// NewFrameRingBuffer pre-allocates slotCount frame buffers of width*height*4 bytes.
func NewFrameRingBuffer(slotCount, width, height int) (*FrameRingBuffer, error) {
	if slotCount < 2 || width <= 0 || height <= 0 {
		return nil, errors.New("invalid ring buffer dimensions")
	}
	slotBytes := width * height * 4
	return &FrameRingBuffer{
		SlotCount: slotCount,
		SlotBytes: slotBytes,
		Slots:     make([]RingSlotHeader, slotCount),
		Data:      make([]byte, slotCount*slotBytes),
	}, nil
}

// AcquireWriteSlot returns a direct byte slice into the next writable ring slot.
func (r *FrameRingBuffer) AcquireWriteSlot() (slot int, buf []byte, ok bool) {
	w := r.writeIdx.Load()
	rd := r.readIdx.Load()
	if w-rd >= uint64(r.SlotCount) {
		return -1, nil, false
	}
	idx := int(w % uint64(r.SlotCount))
	off := idx * r.SlotBytes
	return idx, r.Data[off : off+r.SlotBytes], true
}

// CommitWrite publishes a filled slot to the consumer.
func (r *FrameRingBuffer) CommitWrite(slot int, frame uint64, w, h int) {
	hdr := &r.Slots[slot]
	hdr.FrameIndex = frame
	hdr.Width = uint32(w)
	hdr.Height = uint32(h)
	hdr.ByteLength = uint32(w * h * 4)
	hdr.Ready.Store(1)
	r.writeIdx.Add(1)
}

// AcquireReadSlot returns the oldest published slot if available.
func (r *FrameRingBuffer) AcquireReadSlot() (slot int, buf []byte, frame uint64, ok bool) {
	rd := r.readIdx.Load()
	w := r.writeIdx.Load()
	if rd >= w {
		return -1, nil, 0, false
	}
	idx := int(rd % uint64(r.SlotCount))
	if r.Slots[idx].Ready.Load() == 0 {
		return -1, nil, 0, false
	}
	off := idx * r.SlotBytes
	return idx, r.Data[off : off+int(r.Slots[idx].ByteLength)], r.Slots[idx].FrameIndex, true
}

// ReleaseRead marks a consumed slot free for reuse.
func (r *FrameRingBuffer) ReleaseRead(slot int) {
	r.Slots[slot].Ready.Store(0)
	r.readIdx.Add(1)
}
