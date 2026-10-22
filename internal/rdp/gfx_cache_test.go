package rdp

import (
	"bytes"
	"image"
	"testing"
)

func tinyCache() *gfxCache { return &gfxCache{slots: make([]cacheBitmap, 5), arena: make([]byte, 64)} }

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
	if c.used != 0 || c.arena != nil || c.slots != nil {
		t.Fatal("closed cache retained its arena")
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

func TestCacheCompactionPreservesAllLiveSlots(t *testing.T) {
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
	c.evict(2)
	if err := c.put(4, 4, src, image.Rect(0, 0, 4, 2)); err != nil {
		t.Fatal(err)
	}
	for _, slot := range []uint16{1, 3} {
		b, err := c.get(slot)
		if err != nil || !bytes.Equal(b.pix, want[slot]) {
			t.Fatalf("compaction damaged slot %d", slot)
		}
	}
	if c.used != 64 || c.bump != 64 || c.slots[3].at != 16 {
		t.Fatal("arena did not reclaim its hole")
	}
	// Shrink one slot, then force compaction again; retained capacities must
	// not keep the old 16-byte allocation charged or pin an extra arena.
	if err := c.put(1, 5, src, image.Rect(0, 0, 1, 1)); err != nil {
		t.Fatal(err)
	}
	if err := c.put(2, 6, src, image.Rect(0, 0, 3, 1)); err != nil || c.used != 64 || len(c.arena) != 64 {
		t.Fatalf("shrunk cache arena accounting: %v", err)
	}
	if c.slots[1].key != 5 || c.slots[3].key != 3 || c.slots[4].key != 4 {
		t.Fatal("compaction changed slot identities")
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
			if c.slots[slot].size != 0 {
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
			if c.used < 0 || c.used > len(c.arena) || c.bump > len(c.arena) {
				t.Fatal("cache arena escaped its budget")
			}
			for slot := uint16(1); slot <= 4; slot++ {
				if c.slots[slot].size != 0 {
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
