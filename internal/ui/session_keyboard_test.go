package ui

import (
	"fmt"
	"image"
	"reflect"
	"strings"
	"testing"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/rfb"
)

func TestExpandedKeysAndInformationToolbarUseCompactSizes(t *testing.T) {
	for _, density := range []int{1, 2, 3} {
		for _, size := range []image.Point{{390, 600}, {600, 280}, {834, 600}} {
			t.Run(fmt.Sprintf("%v@%dx", size, density), func(t *testing.T) {
				s, h := retentionHarness(t, density)
				h.size = size.Mul(density)
				s.conn.Proto = connection.ProtocolMac
				s.showNumbers = true
				h.frame()
				if hasSessionControl(h, "Show toolbar") {
					tapToolbarControl(t, h, "Show toolbar")
				}
				buttonSize, rowHeight := keyboardDockMetrics(float32(size.X))
				check := func(height, maxWidth int, labels ...string) {
					t.Helper()
					for _, label := range labels {
						bounds := h.control(t, label, semantic.Button)
						if bounds.Dy() != height*density || bounds.Dx() < 24*density || bounds.Dx() > maxWidth*density {
							t.Fatalf("%s retained oversized geometry: %v", label, bounds)
						}
					}
				}
				check(int(buttonSize), 80, "Escape", "Tab", "Control", "Keyboard extensions toggle", "Hide keyboard")
				check(sessionControlSize, 44, "Hide toolbar", "Show connection information", "Controls and gestures", "Input mode", "Display settings", "Zoom", "Refresh screen")
				wantRows := 2
				if dock := h.control(t, "Keyboard extensions", semantic.Unknown); dock.Dy() != wantRows*int(rowHeight)*density {
					t.Fatalf("expanded dock kept the old row heights: %v", dock)
				}
				check(int(buttonSize), 100, "1", "2", "3")
				tapToolbarControl(t, h, "Function keys")
				check(int(buttonSize), 80, "F1", "F2", "F3")
				tapToolbarControl(t, h, "Symbols")
				revealDockKey(t, h, "(")
				for _, label := range []string{"(", ")", "["} {
					if label != "Symbols" {
						revealDockKey(t, h, label)
					}
					check(int(buttonSize), 80, label)
				}
				assertRemoteKeyboardOpen(t, s, h)
				if q := s.screen.input.(*recordedInput).q; len(q) != 0 {
					t.Fatalf("compact controls generated remote input: %+v", q)
				}
			})
		}
	}
}

func TestKeyboardRowsStayReachableInShortViewport(t *testing.T) {
	for _, density := range []int{1, 2} {
		s, h := retentionHarness(t, density)
		tapToolbarControl(t, h, "Numbers")
		tapToolbarControl(t, h, "Function keys")
		h.size = image.Pt(640, 170).Mul(density)
		h.frame()
		extra := h.control(t, "Additional keyboard rows", semantic.Unknown)
		if extra.Dy() != keyRowHeight*density {
			t.Fatalf("optional rows did not shrink to one scrollable row: %v", extra)
		}
		h.router.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse,
			Position: f32.Pt(float32(extra.Min.X+extra.Dx()/2), float32(extra.Min.Y+extra.Dy()/2)),
			Scroll:   f32.Pt(0, float32(keyRowHeight*density))})
		h.frame()
		if digit := h.control(t, "Numbers", semantic.Button); !digit.In(extra) {
			t.Fatalf("scrolling did not expose digits: %v in %v", digit, extra)
		}
		h.size = image.Pt(640, 100).Mul(density)
		h.frame()
		dock := h.control(t, "Keyboard extensions", semantic.Unknown)
		if !dock.In(image.Rectangle{Max: h.size}) || dock.Dy() != keyRowHeight*density {
			t.Fatalf("primary row escaped the viewport: %v", dock)
		}
		if hide := h.control(t, "Hide keyboard", semantic.Button); !hide.In(dock) {
			t.Fatalf("keyboard cannot be closed: %v", hide)
		}
		assertRemoteKeyboardOpen(t, s, h)
		h.size = image.Pt(640, 430).Mul(density)
		h.frame()
		if dock := h.control(t, "Keyboard extensions", semantic.Unknown); dock.Dy() != 3*keyRowHeight*density || s.showNumbers || !s.showFn {
			t.Fatalf("growing the viewport lost expanded rows: %v", dock)
		}
		tapToolbarControl(t, h, "Hide keyboard")
		if s.screen.keyboard {
			t.Fatal("explicit hide failed")
		}
	}
}

func TestExtensionSymbolsCoverASCIIPunctuationExactlyOnce(t *testing.T) {
	seen := map[rune]bool{}
	for _, ch := range commonKeyboardSymbols + moreKeyboardSymbols {
		if seen[ch] || ch < '!' || ch > '~' || ch >= '0' && ch <= '9' || ch >= 'A' && ch <= 'Z' || ch >= 'a' && ch <= 'z' {
			t.Fatalf("duplicate or non-punctuation extension key: %q", ch)
		}
		seen[ch] = true
	}
	for ch := '!'; ch <= '~'; ch++ {
		if ch >= '0' && ch <= '9' || ch >= 'A' && ch <= 'Z' || ch >= 'a' && ch <= 'z' {
			continue
		}
		if !seen[ch] {
			t.Errorf("missing ASCII symbol %q", ch)
		}
	}
}

func TestExtensionCharactersSendRemoteKeysExactlyOnceAndKeepKeyboard(t *testing.T) {
	s, h := retentionHarness(t, 1)
	tapToolbarControl(t, h, "Numbers")
	input := s.screen.input.(*recordedInput)
	for _, row := range []string{"1234567890", commonKeyboardSymbols + moreKeyboardSymbols} {
		if row == commonKeyboardSymbols+moreKeyboardSymbols {
			tapToolbarControl(t, h, "Symbols")
		}
		for _, ch := range row {
			input.q = nil
			revealDockKey(t, h, string(ch))
			tapToolbarControl(t, h, string(ch))
			want := []inputEvent{{isKey: true, sym: uint32(ch), down: true}, {isKey: true, sym: uint32(ch)}}
			if strings.ContainsRune("~!@#$%^&*()_+{}|:\"<>?", ch) {
				want = append([]inputEvent{{isKey: true, sym: rfb.XKShiftL, down: true}}, want...)
				want = append(want, inputEvent{isKey: true, sym: rfb.XKShiftL})
			}
			if !reflect.DeepEqual(input.q, want) {
				t.Fatalf("%q sent incorrect/duplicate keys or a remote click: got=%+v want=%+v", ch, input.q, want)
			}
			assertRemoteKeyboardOpen(t, s, h)
		}
	}
	input.q = nil
	h.router.Queue(key.EditEvent{Text: "中文"})
	h.frame()
	if len(input.q) != 4 || input.q[0].sym != rfb.RuneKeysym('中') || input.q[2].sym != rfb.RuneKeysym('文') {
		t.Fatalf("extension controls prevented subsequent Chinese text: %+v", input.q)
	}
}

func TestExtensionDigitConsumesCommandModifier(t *testing.T) {
	s, h := retentionHarness(t, 1)
	s.conn.Proto = connection.ProtocolMac
	h.frame()
	tapToolbarControl(t, h, "Numbers")
	input := s.screen.input.(*recordedInput)
	input.q = nil
	tapToolbarControl(t, h, "⌘")
	tapToolbarControl(t, h, "1")
	want := []inputEvent{
		{isKey: true, sym: rfb.XKSuperL, down: true},
		{isKey: true, sym: '1', down: true}, {isKey: true, sym: '1'},
		{isKey: true, sym: rfb.XKSuperL},
	}
	if !reflect.DeepEqual(input.q, want) || s.screen.latched(rfb.XKSuperL) {
		t.Fatalf("Command+1 mapping or latch consumption changed: %+v", input.q)
	}
	assertRemoteKeyboardOpen(t, s, h)
}

func TestKeyboardExtensionRowsShareGeometryAndKeepDigitsReachable(t *testing.T) {
	for _, density := range []int{1, 2} {
		for _, size := range []image.Point{{1194, 430}, {834, 600}, {600, 280}} {
			t.Run(fmt.Sprintf("%v@%dx", size, density), func(t *testing.T) {
				s, h := retentionHarness(t, density)
				h.size = size.Mul(density)
				h.frame()
				scale := s.screen.scale
				buttonSize, rowHeight := keyboardDockMetrics(float32(size.X))
				minDigitWidth := int(buttonSize)
				if size.X >= 600 && size.Y < 420 {
					minDigitWidth = 36
				}
				check := func(rows int) {
					t.Helper()
					dock := h.control(t, "Keyboard extensions", semantic.Unknown)
					wantHeight := rows * int(rowHeight) * density
					if dock.Dy() != wantHeight || dock.Max.Y != h.size.Y || s.screen.keyboardInset != wantHeight+12*density || s.screen.scale != scale {
						t.Fatalf("dock/pan geometry diverged or remote image rescaled: dock=%v inset=%v scale=%v", dock, s.screen.keyboardInset, s.screen.scale)
					}
					if s.showNumbers {
						numbers := h.control(t, "Keyboard layer numbers", semantic.Unknown)
						for _, ch := range "1234567890" {
							if button := h.control(t, string(ch), semantic.Button); !button.In(numbers) || button.Dx() < minDigitWidth*density || button.Dy() != int(buttonSize)*density {
								t.Fatalf("digit %c is unreachable or too small: button=%v row=%v", ch, button, numbers)
							}
						}
					}
					for _, label := range []string{"Keyboard extensions toggle", "Hide keyboard"} {
						if button := h.control(t, label, semantic.Button); !button.In(dock) {
							t.Fatalf("pinned control %s outside dock: %v in %v", label, button, dock)
						}
					}
					assertRemoteKeyboardOpen(t, s, h)
				}
				check(1)
				tapToolbarControl(t, h, "Numbers")
				check(3)
				tapToolbarControl(t, h, "Symbols")
				if !s.showSymbols || s.showFn {
					t.Fatal("symbol panel did not open exclusively")
				}
				check(3)
				tapToolbarControl(t, h, "Function keys")
				if s.showSymbols || !s.showFn {
					t.Fatal("Fn did not replace symbol panel")
				}
				check(3)
				tapToolbarControl(t, h, "Function keys")
				check(2)
				tapToolbarControl(t, h, "Numbers")
				tapToolbarControl(t, h, "Numbers")
				if s.showNumbers || s.showSymbols {
					t.Fatal("collapsing digits left their symbol panel open")
				}
				check(2)
				if q := s.screen.input.(*recordedInput).q; len(q) != 0 {
					t.Fatalf("local row toggles sent remote input: %+v", q)
				}
				// Explicit hide/show preserves the session's chosen key rows.
				tapToolbarControl(t, h, "Numbers")
				tapToolbarControl(t, h, "Symbols")
				tapToolbarControl(t, h, "Hide keyboard")
				if !hasSessionControl(h, "Keyboard") || !hasSessionControl(h, "Keyboard extensions") || s.screen.keyboard {
					t.Fatal("hiding the system keyboard did not preserve the function keys")
				}
				tapToolbarControl(t, h, "Keyboard")
				if s.showNumbers || !s.showSymbols || s.showFn {
					t.Fatal("reopening keyboard forgot the expanded rows")
				}
				scale = s.screen.scale // the keys-only dock resized the available canvas
				check(3)
			})
		}
	}
}
