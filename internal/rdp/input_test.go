package rdp

import (
	"bytes"
	"encoding/hex"
	"slices"
	"testing"
)

func TestFastInputGolden(t *testing.T) {
	for _, tt := range []struct {
		sym  uint32
		down bool
		want string
	}{
		{'a', true, "0404001e"}, {'A', false, "0404011e"},
		{0xffe4, true, "0404021d"}, {0xff54, false, "04040350"},
		{0xff13, true, "100a041d0045051d0145"},
		{0x1004e2d, true, "0405802d4e"},
		{0x101f600, false, "0808813dd88100de"},
	} {
		var ev [15]inputEvent
		var buf [128]byte
		events, err := keyEvents(ev[:0], tt.sym, tt.down, true, true)
		if err != nil {
			t.Fatal(err)
		}
		got, err := appendFastInput(buf[:0], events)
		if err != nil {
			t.Fatal(err)
		}
		want, _ := hex.DecodeString(tt.want)
		if !bytes.Equal(got, want) {
			t.Fatalf("keysym %x: %x want %x", tt.sym, got, want)
		}
	}
	if ev, err := keyEvents(nil, 0xff13, false, true, false); err != nil || len(ev) != 0 {
		t.Fatal(ev, err)
	}
	for _, sym := range []uint32{0x100d800, 0x1110000, 0x2004e2d, 0x1008ff12} {
		if _, err := keyEvents(nil, sym, true, true, false); err == nil {
			t.Fatalf("unsupported keysym %x", sym)
		}
	}
	if _, err := keyEvents(nil, 0x1004e2d, true, false, false); err == nil {
		t.Fatal("unnegotiated Unicode")
	}
}

func TestSlowInputGolden(t *testing.T) {
	var ev [4]inputEvent
	events, _ := keyEvents(ev[:0], 0xffe4, false, true, false)
	got, err := appendSlowInput(nil, 0x11223344, 1005, events)
	want, _ := hex.DecodeString("22001700ed0344332211000114001c0000000100000000000000040000811d000000")
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("%x, %v want %x", got, err, want)
	}
}

func TestPointerEdgesAndWheelDirections(t *testing.T) {
	var ev [15]inputEvent
	events, err := pointerEvents(ev[:0], 0, 7|8|64, 12, 34, true)
	if err != nil || len(events) != 6 {
		t.Fatal(events, err)
	}
	for i, flag := range []uint16{0x800, 0x9000, 0xc000, 0xa000, 0x278, 0x478} {
		if events[i].flags != flag || events[i].a != 12 || events[i].b != 34 {
			t.Fatal(events[i])
		}
	}
	events, err = pointerEvents(ev[:0], 7|8|64, 0, -1, 100000, true)
	if err != nil || len(events) != 4 || events[0].a != 0 || events[0].b != 65535 {
		t.Fatal(events, err)
	}
	for i, flag := range []uint16{0x1000, 0x4000, 0x2000} {
		if events[i+1].flags != flag {
			t.Fatal(events)
		}
	}
	events, err = pointerEvents(ev[:0], 16|32, 16|32, 0, 0, true)
	if err != nil || len(events) != 1 {
		t.Fatal("repeated wheel edge", events, err)
	}
	events, err = pointerEvents(ev[:0], 0, 16|32, 0, 0, true)
	if err != nil || events[1].flags != 0x388 || events[2].flags != 0x588 {
		t.Fatal("negative wheel", events, err)
	}
	if _, err := pointerEvents(ev[:0], 0, 32, 0, 0, false); err == nil {
		t.Fatal("unnegotiated horizontal wheel")
	}
}

func BenchmarkInputEncoding(b *testing.B) {
	var ev [15]inputEvent
	var buf [256]byte
	b.ReportAllocs()
	for b.Loop() {
		events, err := keyEvents(ev[:0], 0x101f600, true, true, false)
		if err != nil {
			b.Fatal(err)
		}
		if _, err = appendFastInput(buf[:0], events); err != nil {
			b.Fatal(err)
		}
		if _, err = appendSlowInput(buf[:0], 0x11223344, 1005, events); err != nil {
			b.Fatal(err)
		}
	}
}

// A software keyboard sends "A" or "(" without Shift: those become Unicode
// so Windows does not type "a" or "9". With Shift held, or for characters
// that need none, scancodes keep shortcuts such as Ctrl+V working.
func TestKeyEventsWithoutShift(t *testing.T) {
	for _, tt := range []struct {
		sym     uint32
		shifted bool
		kind    uint16
		code    uint16
	}{{'A', false, 5, 'A'}, {'(', false, 5, '('}, {'"', false, 5, '"'}, {'A', true, 4, 0x1e}, {'(', true, 4, 0x0a}, {'v', false, 4, 0x2f}, {'9', false, 4, 0x0a}} {
		events, err := keyEvents(nil, tt.sym, true, true, tt.shifted)
		if err != nil || len(events) != 1 || events[0].kind != tt.kind || events[0].a != tt.code {
			t.Fatalf("%q shifted=%v: %+v %v", rune(tt.sym), tt.shifted, events, err)
		}
	}
}

func TestWheelUnitsFollowTheFinger(t *testing.T) {
	var rest [2]float64
	// At 100%, 100 pixels down is one notch down: 100 CSS pixels in Chrome.
	if u := wheelUnits(&rest, 0, 100, 100); u != [2]int{-120, 0} {
		t.Fatal(u)
	}
	// Fractions accumulate instead of being lost or rounded up.
	for i := 0; i < 3; i++ {
		if u := wheelUnits(&rest, 0.25, 0, 100); u[1] != 0 {
			t.Fatal("early unit", i, u)
		}
	}
	if u := wheelUnits(&rest, 0.25, 0, 100); u != [2]int{0, 1} {
		t.Fatal(u, rest)
	}
	// At 200% a notch spans 200 pixels; scrolling up is positive.
	if u := wheelUnits(&[2]float64{}, 0, -200, 200); u != [2]int{120, 0} {
		t.Fatal(u)
	}
}

func TestWheelEventsSplitRotation(t *testing.T) {
	events := wheelEvents(nil, 10, 20, -300, false)
	want := []inputEvent{{0x8001, 0x800, 10, 20}, {0x8001, 0x200 | 0x101, 10, 20}, {0x8001, 0x200 | 0x1d3, 10, 20}}
	if !slices.Equal(events, want) {
		t.Fatalf("%x", events)
	}
	if e := wheelEvents(nil, 0, 0, 120, true); len(e) != 2 || e[1].flags != 0x400|120 {
		t.Fatalf("%x", e)
	}
}
