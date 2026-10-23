package rdp

import "image"

var errGFXCache = &ProtocolError{"invalid graphics bitmap cache slot or memory budget"}

type cacheBitmap struct {
	key   uint64
	w, h  int
	alpha bool
	pix   []byte
}

// gfxCache gives each slot its own exactly sized pixel buffer. Windows keeps
// the cache full and evicts scattered entries, so a single compacting arena
// moved the whole cache on nearly every put. Released buffers wait in exact
// size lists for reuse (cached tiles share a few sizes, so steady state does
// not allocate); live plus idle bytes never exceed the negotiated budget.
// Reads are borrowed until the slot is next written or evicted.
type gfxCache struct {
	slots             []cacheBitmap
	limit, used, idle int
	free              map[int][][]byte
}

func newGFXCache(flags uint32) *gfxCache {
	bytes, slots := gfxCacheLimits(flags)
	return &gfxCache{slots: make([]cacheBitmap, slots+1), limit: bytes, free: make(map[int][][]byte)}
}

func gfxCacheLimits(flags uint32) (int, int) {
	bytes, slots := 100<<20, 25600
	if flags&(gfxSmallCache|1) != 0 {
		bytes, slots = 16<<20, 4096
	}
	return bytes, slots
}

func (c *gfxCache) validSlot(slot uint16) bool { return slot != 0 && int(slot) < len(c.slots) }

// release moves a slot's buffer to the idle lists; live+idle is unchanged.
func (c *gfxCache) release(p []byte) {
	if p == nil {
		return
	}
	c.used -= len(p)
	c.idle += len(p)
	c.free[len(p)] = append(c.free[len(p)], p)
}

// alloc returns an n-byte buffer, reusing an idle one of the same size or
// dropping idle buffers until a new one fits in the budget.
func (c *gfxCache) alloc(n int) []byte {
	if list := c.free[n]; len(list) > 0 {
		p := list[len(list)-1]
		list[len(list)-1] = nil
		c.free[n] = list[:len(list)-1]
		c.idle -= n
		return p
	}
	for size, list := range c.free {
		if c.used+c.idle+n <= c.limit {
			break
		}
		c.idle -= size * len(list)
		delete(c.free, size)
	}
	return make([]byte, n)
}

// put copies the source rectangle; source pixels must not alias the cache.
// A failed budget/rectangle check leaves the old slot intact.
func (c *gfxCache) put(slot uint16, key uint64, src *gfxBitmap, r image.Rectangle) error {
	if !c.validSlot(slot) || !src.contains(r) {
		return errGFXCache
	}
	n := r.Dx() * r.Dy() * 4
	e := &c.slots[slot]
	if n > c.limit-(c.used-len(e.pix)) {
		return &ProtocolError{"server exceeded the negotiated bitmap cache byte limit"}
	}
	if len(e.pix) != n {
		c.release(e.pix)
		e.pix = c.alloc(n)
		c.used += n
	}
	e.key, e.w, e.h, e.alpha = key, r.Dx(), r.Dy(), src.alpha
	rowBytes := r.Dx() * 4
	dst := e.pix
	for y := r.Min.Y; y < r.Max.Y; y++ {
		copy(dst[:rowBytes], src.pix[(y*src.w+r.Min.X)*4:][:rowBytes])
		dst = dst[rowBytes:]
	}
	return nil
}

func (c *gfxCache) get(slot uint16) (gfxBitmap, error) {
	if !c.validSlot(slot) || c.slots[slot].pix == nil {
		return gfxBitmap{}, errGFXCache
	}
	e := &c.slots[slot]
	return gfxBitmap{w: e.w, h: e.h, pix: e.pix, alpha: e.alpha}, nil
}

func (c *gfxCache) evict(slot uint16) error {
	if !c.validSlot(slot) || c.slots[slot].pix == nil {
		return errGFXCache
	}
	c.release(c.slots[slot].pix)
	c.slots[slot] = cacheBitmap{}
	return nil
}

// close releases channel-owned state. MS-RDPEGFX 3.3.5.14 only resizes the
// output on ResetGraphics; that event must not call close/clear on the cache
// or offscreen surfaces. Explicit eviction/deletion and channel end do.
func (c *gfxCache) close() {
	c.slots, c.free = nil, nil
	c.used, c.idle = 0, 0
}
