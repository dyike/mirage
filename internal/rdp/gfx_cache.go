package rdp

import "image"

var errGFXCache = &ProtocolError{"invalid graphics bitmap cache slot or memory budget"}

type cacheBitmap struct {
	key        uint64
	w, h       int
	alpha      bool
	at, size   int
	prev, next uint16
}

// gfxCache uses one bounded arena. Live slots are linked in physical order;
// compaction moves their pixels, never evicts a protocol-visible entry.
// This avoids retaining oversized per-slot slice capacities indefinitely
// after repeated large-to-small overwrites. Reads are borrowed until put.
type gfxCache struct {
	slots      []cacheBitmap
	arena      []byte
	used, bump int
	head, tail uint16
}

func newGFXCache(flags uint32) *gfxCache {
	bytes, slots := gfxCacheLimits(flags)
	return &gfxCache{slots: make([]cacheBitmap, slots+1), arena: make([]byte, bytes)}
}

func gfxCacheLimits(flags uint32) (int, int) {
	bytes, slots := 100<<20, 25600
	if flags&(gfxSmallCache|1) != 0 {
		bytes, slots = 16<<20, 4096
	}
	return bytes, slots
}

func (c *gfxCache) validSlot(slot uint16) bool { return slot != 0 && int(slot) < len(c.slots) }

func (c *gfxCache) unlink(slot uint16) {
	e := &c.slots[slot]
	if e.prev != 0 {
		c.slots[e.prev].next = e.next
	} else {
		c.head = e.next
	}
	if e.next != 0 {
		c.slots[e.next].prev = e.prev
	} else {
		c.tail = e.prev
	}
	c.used -= e.size
	*e = cacheBitmap{}
}

func (c *gfxCache) compact() {
	at := 0
	for slot := c.head; slot != 0; slot = c.slots[slot].next {
		e := &c.slots[slot]
		copy(c.arena[at:at+e.size], c.arena[e.at:e.at+e.size])
		e.at = at
		at += e.size
	}
	c.bump = at
}

// put copies the source rectangle; source pixels must not alias the arena.
// A failed budget/rectangle check leaves the old slot intact.
func (c *gfxCache) put(slot uint16, key uint64, src *gfxBitmap, r image.Rectangle) error {
	if !c.validSlot(slot) || !src.contains(r) {
		return errGFXCache
	}
	n := r.Dx() * r.Dy() * 4
	e := &c.slots[slot]
	if n > len(c.arena)-(c.used-e.size) {
		return &ProtocolError{"server exceeded the negotiated bitmap cache byte limit"}
	}
	if e.size >= n {
		c.used += n - e.size
		e.key, e.w, e.h, e.alpha, e.size = key, r.Dx(), r.Dy(), src.alpha, n
	} else {
		if e.size != 0 {
			c.unlink(slot)
		}
		if n > len(c.arena)-c.bump {
			c.compact()
		}
		*e = cacheBitmap{key: key, w: r.Dx(), h: r.Dy(), alpha: src.alpha, at: c.bump, size: n, prev: c.tail}
		if c.tail != 0 {
			c.slots[c.tail].next = slot
		} else {
			c.head = slot
		}
		c.tail = slot
		c.bump += n
		c.used += n
	}
	rowBytes := r.Dx() * 4
	dst := c.arena[e.at : e.at+e.size]
	for y := r.Min.Y; y < r.Max.Y; y++ {
		copy(dst[:rowBytes], src.pix[(y*src.w+r.Min.X)*4:][:rowBytes])
		dst = dst[rowBytes:]
	}
	return nil
}

func (c *gfxCache) get(slot uint16) (gfxBitmap, error) {
	if !c.validSlot(slot) || c.slots[slot].size == 0 {
		return gfxBitmap{}, errGFXCache
	}
	e := &c.slots[slot]
	return gfxBitmap{w: e.w, h: e.h, pix: c.arena[e.at : e.at+e.size], alpha: e.alpha}, nil
}

func (c *gfxCache) evict(slot uint16) error {
	if !c.validSlot(slot) || c.slots[slot].size == 0 {
		return errGFXCache
	}
	c.unlink(slot)
	return nil
}

// close releases channel-owned state. MS-RDPEGFX 3.3.5.14 only resizes the
// output on ResetGraphics; that event must not call close/clear on the cache
// or offscreen surfaces. Explicit eviction/deletion and channel end do.
func (c *gfxCache) close() {
	c.slots = nil
	c.arena = nil
	c.used, c.bump = 0, 0
	c.head, c.tail = 0, 0
}
