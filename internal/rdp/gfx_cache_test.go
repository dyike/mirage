package rdp

import (
	"bytes"
	"image"
	"testing"
)

func tinyCache() *gfxCache {
	return &gfxCache{slots: make([]cacheBitmap, 5), limit: 64, free: make(map[int][][]byte)}
}

func TestCacheNegotiatedLimitsAndSlotBounds(t *testing.T) {
	for _, tc := range []struct {
		flags        uint32
		bytes, slots int
	}{{0, 100 << 20, 25600}, {1, 16 << 20, 4096}, {2, 16 << 20, 4096}, {0x12, 16 << 20, 4096}} {
		b, n := gfxCacheLimits(tc.flags)
		if b != tc.bytes || n != tc.slots {
			t.Fatalf("cache limits %#x: %d %d", tc.flags, b, n)
		}
	}
	c := newGFXCache(gfxSmallCache)
	src := testBitmap(1, 1)
	for _, slot := range []uint16{0, 4097, 65535} {
		if err := c.put(slot, 1, src, src.bounds()); err == nil {
			t.Fatalf("accepted slot %d", slot)
		}
	}
	if err := c.put(4096, 1, src, src.bounds()); err != nil {
		t.Fatal(err)
	}
	c.close()
	if c.used != 0 || c.idle != 0 || c.free != nil || c.slots != nil {
		t.Fatal("closed cache retained its buffers")
	}
	if _, err := c.get(4096); err == nil {
		t.Fatal("closed cache entry was usable")
	}
}

func TestCacheOverwriteBudgetAndNoLocalEviction(t *testing.T) {
	c := tinyCache()
	src := testBitmap(4, 4)
	r := image.Rect(1, 1, 3, 3)
	for slot := uint16(1); slot <= 3; slot++ {
		if err := c.put(slot, uint64(slot), src, r); err != nil {
			t.Fatal(err)
		}
	}
	before, err := c.get(1)
	if err != nil {
		t.Fatal(err)
	}
	want := bytes.Clone(before.pix)
	if err := c.put(1, 999, src, src.bounds()); err == nil {
		t.Fatal("cache silently evicted other entries to accommodate an over-budget write")
	}
	if c.used != 48 || c.slots[1].key != 1 {
		t.Fatal("failed write changed slot accounting")
	}
	after, _ := c.get(1)
	if !bytes.Equal(after.pix, want) {
		t.Fatal("failed cache write damaged old pixels")
	}
	// 48-16+32 fits exactly. Counting the old bitmap twice would reject it.
	if err := c.put(1, 888, src, image.Rect(0, 0, 4, 2)); err != nil || c.used != 64 {
		t.Fatalf("overwrite did not deduct old bytes: %v", err)
	}
	for _, slot := range []uint16{2, 3} {
		if _, err := c.get(slot); err != nil {
			t.Fatal("valid entry disappeared during overwrite")
		}
	}
	if err := c.evict(2); err != nil || c.used != 48 {
		t.Fatal("eviction did not release its bytes")
	}
	if err := c.evict(2); err == nil {
		t.Fatal("evicting an empty slot ignored")
	}
	if _, err := c.get(2); err == nil {
		t.Fatal("reference to empty slot accepted")
	}
}

func TestCacheReusesAndBoundsIdleBuffers(t *testing.T) {
	c := tinyCache()
	src := testBitmap(4, 4)
	r := image.Rect(0, 0, 2, 2)
	for slot := uint16(1); slot <= 3; slot++ {
		if err := c.put(slot, uint64(slot), src, r); err != nil {
			t.Fatal(err)
		}
	}
	want := make(map[uint16][]byte)
	for _, slot := range []uint16{1, 3} {
		b, _ := c.get(slot)
		want[slot] = bytes.Clone(b.pix)
	}
	freed := c.slots[2].pix
	c.evict(2)
	if c.used != 32 || c.idle != 16 {
		t.Fatal("eviction accounting", c.used, c.idle)
	}
	// A same-sized put reuses the idle buffer.
	if err := c.put(4, 4, src, r); err != nil || &c.slots[4].pix[0] != &freed[0] || c.idle != 0 {
		t.Fatalf("idle buffer not reused: %v", err)
	}
	// A larger put that would exceed live+idle drops idle buffers first.
	c.evict(4)
	if err := c.put(2, 5, src, image.Rect(0, 0, 4, 2)); err != nil || c.used != 64 || c.idle != 0 || c.used+c.idle > c.limit {
		t.Fatalf("budget with idle buffers: %v used=%d idle=%d", err, c.used, c.idle)
	}
	for _, slot := range []uint16{1, 3} {
		b, err := c.get(slot)
		if err != nil || !bytes.Equal(b.pix, want[slot]) {
			t.Fatalf("live slot %d damaged", slot)
		}
	}
	// Shrinking a slot releases its old buffer instead of keeping it charged.
	if err := c.put(2, 6, src, image.Rect(0, 0, 1, 1)); err != nil || c.used != 36 || len(c.slots[2].pix) != 4 {
		t.Fatalf("shrunk slot accounting: %v used=%d", err, c.used)
	}
}

func TestCacheCopiesSourceAndSteadyStateDoesNotAllocate(t *testing.T) {
	c := tinyCache()
	src := testBitmap(4, 4)
	r := image.Rect(1, 1, 3, 3)
	if err := c.put(1, 1, src, r); err != nil {
		t.Fatal(err)
	}
	b, _ := c.get(1)
	old := b.pix[0]
	src.pix[(1*4+1)*4]++
	if b.pix[0] != old {
		t.Fatal("cache aliases surface memory")
	}
	allocs := testing.AllocsPerRun(100, func() {
		for _, slot := range []uint16{1, 2, 3, 4} {
			if c.slots[slot].pix != nil {
				if err := c.evict(slot); err != nil {
					panic(err)
				}
			}
			if err := c.put(slot, 1, src, r); err != nil {
				panic(err)
			}
		}
	})
	if allocs != 0 {
		t.Fatalf("cache churn: %g allocations/op", allocs)
	}
}

func FuzzBitmapCache(f *testing.F) {
	f.Add([]byte{1, 0, 2, 1, 3, 2, 4, 3, 1, 4})
	f.Fuzz(func(t *testing.T, data []byte) {
		c := tinyCache()
		src := testBitmap(4, 4)
		for i := 0; i+1 < len(data) && i < 1024; i += 2 {
			slot := uint16(data[i] % 7)
			if data[i+1]&1 != 0 {
				c.evict(slot)
			} else {
				n := int(data[i+1]%4) + 1
				c.put(slot, uint64(i), src, image.Rect(0, 0, n, n))
			}
			if c.used < 0 || c.idle < 0 || c.used+c.idle > c.limit {
				t.Fatal("cache escaped its budget")
			}
			for slot := uint16(1); slot <= 4; slot++ {
				if c.slots[slot].pix != nil {
					b, err := c.get(slot)
					if err != nil || len(b.pix) != b.w*b.h*4 {
						t.Fatal("corrupt cache slot")
					}
				}
			}
		}
	})
}

func BenchmarkGFXCache(b *testing.B) {
	c := newGFXCache(gfxSmallCache)
	src := testBitmap(64, 64)
	r := src.bounds()
	b.SetBytes(int64(4 * len(src.pix)))
	b.ReportAllocs()
	for b.Loop() {
		for slot := uint16(1); slot <= 4; slot++ {
			if err := c.put(slot, 1, src, r); err != nil {
				b.Fatal(err)
			}
		}
	}
}

// BenchmarkCacheFullChurn models Windows keeping the 16 MiB cache full:
// each operation evicts a scattered old tile and caches a new one.
func BenchmarkCacheFullChurn(b *testing.B) {
	c := newGFXCache(gfxSmallCache)
	src := &gfxBitmap{w: 64, h: 64, pix: make([]byte, 64*64*4)}
	tile := image.Rect(0, 0, 64, 64)
	slots := 16 << 20 / (64 * 64 * 4) // fill the budget with 64×64 tiles
	for s := 1; s < slots; s++ {
		if err := c.put(uint16(s), uint64(s), src, tile); err != nil {
			b.Fatal(err)
		}
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s := uint16(1 + (i*7919)%(slots-1))
		if err := c.evict(s); err != nil {
			b.Fatal(err)
		}
		if err := c.put(s, uint64(i), src, tile); err != nil {
			b.Fatal(err)
		}
	}
}
