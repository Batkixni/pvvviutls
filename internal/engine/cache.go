package engine

import (
	"container/list"
	"sync"
	"sync/atomic"
)

// ProxyScale controls preview resolution downscaling for real-time 60fps+ playback.
// Offline FFmpeg export ALWAYS renders at ProxyFull (1:1 native resolution).
type ProxyScale int

const (
	ProxyFull    ProxyScale = 1 // 1:1 full resolution
	ProxyHalf    ProxyScale = 2 // 1/2 width & height (4x faster)
	ProxyQuarter ProxyScale = 4 // 1/4 width & height (16x faster)
)

func (p ProxyScale) Label() string {
	switch p {
	case ProxyHalf:
		return "Half"
	case ProxyQuarter:
		return "Quarter"
	default:
		return "Full"
	}
}

type cacheKey struct {
	frame int
	proxy ProxyScale
	gen   uint64
}

type cacheEntry struct {
	key    cacheKey
	width  int
	height int
	pixels []byte
	bytes  int64
}

// FrameCache is a thread-safe bounded-memory LRU RAM Preview Cache (After Effects style).
// When the project is edited, Invalidate() bumps the generation atomically in O(1) and
// cached frames are queried by Timeline to draw the green RAM Preview bar.
type FrameCache struct {
	mu       sync.RWMutex
	maxBytes int64
	curBytes int64
	gen      atomic.Uint64
	entries  map[cacheKey]*list.Element
	lru      *list.List // front = most recently used
}

// NewFrameCache creates a RAM Preview Cache. Pass maxMB <= 0 for Unlimited RAM caching.
func NewFrameCache(maxMB int) *FrameCache {
	var maxBytes int64
	if maxMB > 0 {
		maxBytes = int64(maxMB) * 1024 * 1024
	}
	fc := &FrameCache{
		maxBytes: maxBytes,
		entries:  make(map[cacheKey]*list.Element, 320),
		lru:      list.New(),
	}
	fc.gen.Store(1)
	return fc
}

// Generation returns the current cache generation token.
func (fc *FrameCache) Generation() uint64 {
	return fc.gen.Load()
}

// SetLimitMB updates the RAM cache memory ceiling (mb <= 0 means Unlimited) and evicts excess entries immediately.
func (fc *FrameCache) SetLimitMB(mb int) {
	fc.mu.Lock()
	if mb <= 0 {
		fc.maxBytes = 0
	} else {
		fc.maxBytes = int64(mb) * 1024 * 1024
		fc.evictLocked()
	}
	fc.mu.Unlock()
}

// Invalidate bumps the generation and clears stale cached frames (called when parameters/graph change).
func (fc *FrameCache) Invalidate() uint64 {
	next := fc.gen.Add(1)
	fc.mu.Lock()
	fc.entries = make(map[cacheKey]*list.Element, 320)
	fc.lru.Init()
	fc.curBytes = 0
	fc.mu.Unlock()
	return next
}

// Get copies a cached frame into dst (if exact generation & proxy match) and returns (w, h, true).
func (fc *FrameCache) Get(frame int, proxy ProxyScale, gen uint64) (int, int, []byte, bool) {
	key := cacheKey{frame: frame, proxy: proxy, gen: gen}
	fc.mu.RLock()
	elem, ok := fc.entries[key]
	if !ok {
		fc.mu.RUnlock()
		return 0, 0, nil, false
	}
	ent := elem.Value.(*cacheEntry)
	w, h, px := ent.width, ent.height, ent.pixels
	fc.mu.RUnlock()
	return w, h, px, true
}

// Has reports whether frame is currently cached for (proxy, gen) without touching pixel data.
func (fc *FrameCache) Has(frame int, proxy ProxyScale, gen uint64) bool {
	key := cacheKey{frame: frame, proxy: proxy, gen: gen}
	fc.mu.RLock()
	_, ok := fc.entries[key]
	fc.mu.RUnlock()
	return ok
}

// Put stores a copy of pixels into the RAM Preview Cache (ignored if gen is already stale).
func (fc *FrameCache) Put(frame int, proxy ProxyScale, gen uint64, w, h int, srcPixels []byte) {
	if gen != fc.gen.Load() || w <= 0 || h <= 0 {
		return
	}
	need := w * h * 4
	if len(srcPixels) < need {
		return
	}
	cp := make([]byte, need)
	copy(cp, srcPixels[:need])

	key := cacheKey{frame: frame, proxy: proxy, gen: gen}
	fc.mu.Lock()
	defer fc.mu.Unlock()
	if gen != fc.gen.Load() {
		return
	}
	if old, ok := fc.entries[key]; ok {
		ent := old.Value.(*cacheEntry)
		fc.curBytes -= ent.bytes
		ent.width = w
		ent.height = h
		ent.pixels = cp
		ent.bytes = int64(need)
		fc.curBytes += ent.bytes
		fc.lru.MoveToFront(old)
		fc.evictLocked()
		return
	}
	ent := &cacheEntry{
		key:    key,
		width:  w,
		height: h,
		pixels: cp,
		bytes:  int64(need),
	}
	elem := fc.lru.PushFront(ent)
	fc.entries[key] = elem
	fc.curBytes += ent.bytes
	fc.evictLocked()
}

func (fc *FrameCache) evictLocked() {
	if fc.maxBytes <= 0 {
		return
	}
	for fc.curBytes > fc.maxBytes && fc.lru.Len() > 1 {
		back := fc.lru.Back()
		if back == nil {
			break
		}
		ent := back.Value.(*cacheEntry)
		delete(fc.entries, ent.key)
		fc.lru.Remove(back)
		fc.curBytes -= ent.bytes
	}
}

// Stats returns (cachedFrames, usedMB, limitMB) for HUD / Timeline display.
func (fc *FrameCache) Stats() (int, float64, float64) {
	fc.mu.RLock()
	defer fc.mu.RUnlock()
	return len(fc.entries), float64(fc.curBytes) / (1024 * 1024), float64(fc.maxBytes) / (1024 * 1024)
}

// TrimWindow evicts all cached frames farther than radius frames from centerFrame
// (or from stale generations/proxies) so idle RAM drops automatically after playback.
func (fc *FrameCache) TrimWindow(centerFrame, radius int, proxy ProxyScale) int {
	if radius < 0 {
		radius = 0
	}
	gen := fc.gen.Load()
	fc.mu.Lock()
	defer fc.mu.Unlock()
	evicted := 0
	for elem := fc.lru.Back(); elem != nil; {
		prev := elem.Prev()
		ent := elem.Value.(*cacheEntry)
		dist := ent.key.frame - centerFrame
		if dist < 0 {
			dist = -dist
		}
		if ent.key.gen != gen || ent.key.proxy != proxy || dist > radius {
			delete(fc.entries, ent.key)
			fc.lru.Remove(elem)
			fc.curBytes -= ent.bytes
			ent.pixels = nil
			evicted++
		}
		elem = prev
	}
	if fc.curBytes < 0 {
		fc.curBytes = 0
	}
	return evicted
}

// CachedFramesSnapshot returns a compact map of cached frame indices for the current (proxy, gen)
// so Timeline can paint the After Effects green RAM cache bar cleanly without locking per frame.
func (fc *FrameCache) CachedFramesSnapshot(proxy ProxyScale) map[int]bool {
	gen := fc.gen.Load()
	fc.mu.RLock()
	defer fc.mu.RUnlock()
	out := make(map[int]bool, len(fc.entries))
	for k := range fc.entries {
		if k.gen == gen && k.proxy == proxy {
			out[k.frame] = true
		}
	}
	return out
}
