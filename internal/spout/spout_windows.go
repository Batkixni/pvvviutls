//go:build windows

package spout

import (
	"encoding/binary"
	"fmt"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	headerMagic   = 0x50565350 // "PVSP"
	headerBytes   = 32         // magic(4), version(4), width(4), height(4), seq(8), flags(4), reserved(4)
	flagHasAlpha  = 1 << 0
)

func mappingName(senderName string) string {
	clean := strings.NewReplacer("\\", "_", "/", "_", " ", "_").Replace(strings.TrimSpace(senderName))
	if clean == "" {
		clean = "PVVVIUTLS"
	}
	return "Local\\PVV_Spout2_" + clean
}

// Sender publishes zero-latency RGBA8+Alpha frames into a Windows Shared Memory mapping
// for consumption by Spout2 receivers, OBS/vMix bridges, or local Live Graph SpoutInput nodes.
type Sender struct {
	mu       sync.Mutex
	name     string
	width    int
	height   int
	size     uintptr
	handle   windows.Handle
	viewAddr uintptr
	seq      uint64
}

// NewSender creates a named Spout2 shared-memory sender sized for width x height RGBA8 frames.
func NewSender(name string, width, height int) (*Sender, error) {
	if width <= 0 || height <= 0 {
		return nil, fmt.Errorf("invalid spout dimensions %dx%d", width, height)
	}
	s := &Sender{name: name}
	if err := s.resizeLocked(width, height); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Sender) resizeLocked(width, height int) error {
	s.closeLocked()
	totalSize := uint64(headerBytes) + uint64(width)*uint64(height)*4
	namePtr, err := windows.UTF16PtrFromString(mappingName(s.name))
	if err != nil {
		return err
	}
	h, err := windows.CreateFileMapping(
		windows.InvalidHandle,
		nil,
		windows.PAGE_READWRITE,
		uint32(totalSize>>32),
		uint32(totalSize&0xFFFFFFFF),
		namePtr,
	)
	if err != nil {
		return fmt.Errorf("CreateFileMapping(%s): %w", s.name, err)
	}
	addr, err := windows.MapViewOfFile(h, windows.FILE_MAP_WRITE|windows.FILE_MAP_READ, 0, 0, uintptr(totalSize))
	if err != nil {
		_ = windows.CloseHandle(h)
		return fmt.Errorf("MapViewOfFile(%s): %w", s.name, err)
	}
	s.handle = h
	s.viewAddr = addr
	s.width = width
	s.height = height
	s.size = uintptr(totalSize)
	return nil
}

// viewSlice returns a byte slice backed by an OS-mapped shared memory view outside Go's heap.
func viewSlice(addr, length uintptr) []byte {
	p := *(*unsafe.Pointer)(unsafe.Pointer(&addr))
	return unsafe.Slice((*byte)(p), length)
}

// SendRGBA publishes an RGBA8 frame (preserving full Alpha) into shared memory.
func (s *Sender) SendRGBA(width, height int, pixels []byte) error {
	if width <= 0 || height <= 0 || len(pixels) < width*height*4 {
		return fmt.Errorf("invalid frame buffer for spout send")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.viewAddr == 0 || s.width != width || s.height != height {
		if err := s.resizeLocked(width, height); err != nil {
			return err
		}
	}
	buf := viewSlice(s.viewAddr, s.size)
	n := width * height * 4
	copy(buf[headerBytes:headerBytes+n], pixels[:n])

	s.seq++
	binary.LittleEndian.PutUint32(buf[0:4], headerMagic)
	binary.LittleEndian.PutUint32(buf[4:8], 2) // Spout2 protocol
	binary.LittleEndian.PutUint32(buf[8:12], uint32(width))
	binary.LittleEndian.PutUint32(buf[12:16], uint32(height))
	binary.LittleEndian.PutUint64(buf[16:24], s.seq)
	binary.LittleEndian.PutUint32(buf[24:28], flagHasAlpha)
	return nil
}

// Name returns the sender's published channel name.
func (s *Sender) Name() string { return s.name }

// Close unmaps and releases the shared memory handle cleanly.
func (s *Sender) Close() {
	s.mu.Lock()
	s.closeLocked()
	s.mu.Unlock()
}

func (s *Sender) closeLocked() {
	if s.viewAddr != 0 {
		_ = windows.UnmapViewOfFile(s.viewAddr)
		s.viewAddr = 0
	}
	if s.handle != 0 {
		_ = windows.CloseHandle(s.handle)
		s.handle = 0
	}
	s.size = 0
}

// Receiver attaches to an existing named Spout2 shared-memory sender and reads RGBA8+Alpha frames.
type Receiver struct {
	mu       sync.Mutex
	name     string
	handle   windows.Handle
	viewAddr uintptr
	size     uintptr
}

// OpenReceiver connects to a running named Sender.
func OpenReceiver(name string, maxWidth, maxHeight int) (*Receiver, error) {
	if maxWidth <= 0 {
		maxWidth = 1920
	}
	if maxHeight <= 0 {
		maxHeight = 1080
	}
	totalSize := uintptr(headerBytes + maxWidth*maxHeight*4)
	namePtr, err := windows.UTF16PtrFromString(mappingName(name))
	if err != nil {
		return nil, err
	}
	k32 := windows.NewLazySystemDLL("kernel32.dll")
	openMap := k32.NewProc("OpenFileMappingW")
	h, _, callErr := openMap.Call(
		uintptr(windows.FILE_MAP_READ),
		0,
		uintptr(unsafe.Pointer(namePtr)),
	)
	if h == 0 {
		return nil, fmt.Errorf("OpenFileMappingW(%s): %w", name, callErr)
	}
	// Map header first to discover exact sender dimensions!
	hdrAddr, err := windows.MapViewOfFile(windows.Handle(h), windows.FILE_MAP_READ, 0, 0, headerBytes)
	if err != nil {
		_ = windows.CloseHandle(windows.Handle(h))
		return nil, err
	}
	hdr := viewSlice(hdrAddr, headerBytes)
	w := int(binary.LittleEndian.Uint32(hdr[8:12]))
	ht := int(binary.LittleEndian.Uint32(hdr[12:16]))
	_ = windows.UnmapViewOfFile(hdrAddr)
	if w > 0 && ht > 0 {
		totalSize = uintptr(headerBytes + w*ht*4)
	}
	addr, err := windows.MapViewOfFile(windows.Handle(h), windows.FILE_MAP_READ, 0, 0, totalSize)
	if err != nil {
		_ = windows.CloseHandle(windows.Handle(h))
		return nil, err
	}
	return &Receiver{
		name:     name,
		handle:   windows.Handle(h),
		viewAddr: addr,
		size:     totalSize,
	}, nil
}

// ReceiveRGBA reads the latest RGBA8+Alpha frame into dst, returning (width, height, seq, err).
func (r *Receiver) ReceiveRGBA(dst []byte) (int, int, uint64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.viewAddr == 0 || r.size < headerBytes {
		return 0, 0, 0, fmt.Errorf("spout receiver closed")
	}
	buf := viewSlice(r.viewAddr, r.size)
	if binary.LittleEndian.Uint32(buf[0:4]) != headerMagic {
		return 0, 0, 0, fmt.Errorf("invalid spout header magic")
	}
	w := int(binary.LittleEndian.Uint32(buf[8:12]))
	h := int(binary.LittleEndian.Uint32(buf[12:16]))
	seq := binary.LittleEndian.Uint64(buf[16:24])
	need := w * h * 4
	if uintptr(headerBytes+need) > r.size {
		return w, h, seq, fmt.Errorf("spout frame exceeds mapped view")
	}
	if len(dst) < need {
		return w, h, seq, fmt.Errorf("dst too small: %d < %d", len(dst), need)
	}
	copy(dst[:need], buf[headerBytes:headerBytes+need])
	return w, h, seq, nil
}

// Close detaches from the shared memory sender cleanly.
func (r *Receiver) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.viewAddr != 0 {
		_ = windows.UnmapViewOfFile(r.viewAddr)
		r.viewAddr = 0
	}
	if r.handle != 0 {
		_ = windows.CloseHandle(r.handle)
		r.handle = 0
	}
}
