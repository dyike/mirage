package ui

import (
	"fmt"
	"image"
	"testing"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/semantic"
)

func TestKeyboardButtonStaysOutsideToolbarAcrossViewportChanges(t *testing.T) {
	for _, density := range []int{1, 2} {
		for _, size := range []image.Point{{1194, 834}, {834, 1194}, {600, 400}, {390, 600}, {600, 280}} {
			t.Run(fmt.Sprintf("%v@%dx", size, density), func(t *testing.T) {
				s, h := toolbarHarness(t, density)
				h.size = size.Mul(density)
				for _, hidden := range []bool{false, true} {
					s.hideBar = hidden
					h.frame()
					button := h.control(t, "Keyboard", semantic.Button)
					want := image.Rect(size.X-fabEdgeInset-fabSize, size.Y-keyboardFabBottom-fabSize, size.X-fabEdgeInset, size.Y-keyboardFabBottom)
					want.Min, want.Max = want.Min.Mul(density), want.Max.Mul(density)
					if button != want {
						t.Fatalf("hidden=%v: keyboard button moved: got=%v want=%v", hidden, button, want)
					}
					face := h.control(t, "Keyboard button face", semantic.Unknown)
					if face.Size() != image.Pt(fabFaceWidth, fabFaceHeight).Mul(density) || !face.In(button) {
						t.Fatalf("keyboard face is not compact inside its touch target: %v in %v", face, button)
					}
					name, class := "Session toolbar", semantic.Unknown
					if hidden || s.autoHideBar {
						name, class = "Show toolbar", semantic.Button
					}
					bar := h.control(t, name, class)
					if button.Overlaps(bar) {
						t.Fatalf("keyboard button overlaps default chrome: button=%v bar=%v", button, bar)
					}
					if hidden || s.autoHideBar {
						if hasSessionControl(h, "Show connection information") {
							t.Fatal("collapsed toolbar left a fixed information launcher")
						}
					} else if info := h.control(t, "Show connection information", semantic.Button); !info.In(bar) {
						t.Fatal("information launcher escaped toolbar")
					}
				}
			})
		}
	}
}

func TestIndependentKeyboardButtonTogglesWhileToolbarHidden(t *testing.T) {
	for _, density := range []int{1, 2} {
		t.Run(fmt.Sprint(density), func(t *testing.T) {
			s, h := retentionHarness(t, density)
			if hasSessionControl(h, "Hide toolbar") {
				tapToolbarControl(t, h, "Hide toolbar")
			}
			assertRemoteKeyboardOpen(t, s, h)
			if hasSessionControl(h, "Keyboard") {
				t.Fatal("expanded keyboard still has a duplicate floating collapse button")
			}
			tapToolbarControl(t, h, "Hide keyboard")
			if s.screen.keyboard || !s.hideBar || s.a.softwareKeyboardActive {
				t.Fatal("collapse button did not hide keyboard without expanding toolbar")
			}
			before := h.control(t, "Keyboard", semantic.Button)
			face := h.control(t, "Keyboard button face", semantic.Unknown)
			// Moving the hidden toolbar must not move the keyboard shortcut.
			s.barPlaced, s.barPosition = true, f32.Pt(200, 120)
			h.frame()
			if after := h.control(t, "Keyboard", semantic.Button); after != before {
				t.Fatalf("keyboard button followed the toolbar: %v != %v", after, before)
			}
			tapToolbarControl(t, h, "Keyboard")
			assertRemoteKeyboardOpen(t, s, h)
			if expanded := h.control(t, "Keyboard button face", semantic.Unknown); expanded.Size() != image.Pt(38, dockTouchSize).Mul(density) {
				t.Fatalf("expanded keyboard button face has unexpected size: %v (collapsed was %v)", expanded, face)
			}
			if !s.hideBar || !s.a.softwareKeyboardActive {
				t.Fatal("independent button did not restore keyboard while toolbar remained hidden")
			}
			if q := s.screen.input.(*recordedInput).q; len(q) != 0 {
				t.Fatalf("keyboard button sent remote input: %+v", q)
			}
			h.router.Queue(key.EditEvent{Text: "中文abc123"})
			h.frame()
			if len(s.screen.input.(*recordedInput).q) == 0 {
				t.Fatal("independent keyboard button lost text input")
			}
			tapToolbarControl(t, h, "Hide keyboard")
			if s.screen.keyboard || !s.hideBar {
				t.Fatal("special-key bar hide button changed toolbar visibility or failed to close keyboard")
			}
			if hasSessionControl(h, "Hide keyboard") || !hasSessionControl(h, "Common keys") || !hasSessionControl(h, "Keyboard") {
				t.Fatal("hiding the system keyboard did not preserve the function keys")
			}
			tapToolbarControl(t, h, "Collapse key bar")
			if hasSessionControl(h, "Common keys") || !hasSessionControl(h, "Keyboard") {
				t.Fatal("collapse did not leave just the keyboard launcher")
			}
		})
	}
}

func TestExpandedKeyboardDockKeepsSingleHideControlVisible(t *testing.T) {
	for _, density := range []int{1, 2} {
		for _, size := range []image.Point{{1194, 430}, {834, 600}, {390, 400}, {600, 280}} {
			for _, fn := range []bool{false, true} {
				t.Run(fmt.Sprintf("%v@%dx/fn=%v", size, density, fn), func(t *testing.T) {
					s, h := retentionHarness(t, density)
					h.size = size.Mul(density)
					s.showFn = fn
					h.frame()
					if hasSessionControl(h, "Keyboard") {
						t.Fatal("expanded keyboard still shows its collapsed launcher")
					}
					hide := h.control(t, "Hide keyboard", semantic.Button)
					buttonSize, rowHeight := keyboardDockMetrics(float32(size.X))
					row := image.Rect(0, size.Y-int(rowHeight), size.X, size.Y)
					row.Min, row.Max = row.Min.Mul(density), row.Max.Mul(density)
					if !hide.In(row) || hide.Dy() != int(buttonSize)*density || hide.Dx() < 24*density || hide.Max.X < (size.X-12)*density {
						t.Fatalf("collapse button scrolled off the right edge: hide=%v row=%v", hide, row)
					}
					tapToolbarControl(t, h, "Hide keyboard")
					if s.screen.keyboard || !hasSessionControl(h, "Keyboard") || hasSessionControl(h, "Hide keyboard") || !hasSessionControl(h, "Common keys") || s.showFn != fn {
						t.Fatal("hiding the system keyboard lost the chosen function keys")
					}
					if q := s.screen.input.(*recordedInput).q; len(q) != 0 {
						t.Fatalf("collapsing keyboard sent remote input: %+v", q)
					}
				})
			}
		}
	}
}

func TestKeyboardLauncherCanBeDraggedOutOfTheWay(t *testing.T) {
	s, h := toolbarHarness(t, 1)
	h.size = image.Pt(390, 600)
	h.frame()
	before := h.control(t, "Keyboard", semantic.Button)
	start := f32.Pt(float32(before.Min.X+before.Dx()/2), float32(before.Min.Y+before.Dy()/2))
	end := f32.Pt(80, 260)
	h.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 1, Position: start})
	h.frame()
	h.router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Touch, PointerID: 1, Position: end})
	h.frame()
	h.router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 1, Position: end})
	h.frame()
	after := h.control(t, "Keyboard", semantic.Button)
	if after == before || !s.kbdFab.placed {
		t.Fatalf("keyboard launcher did not move on drag: before=%v after=%v", before, after)
	}
	if s.screen.keyboard {
		t.Fatal("dragging the keyboard launcher should not open the keyboard")
	}
	// Drag all the way into the bottom gesture strip with the session pager active.
	s.a.safeBottom, s.a.safeLeft = 34, 12
	s.a.sessions = []*sessionView{s, {a: s.a, screen: touchScreen()}}
	h.frame()
	dragTo := func(from, to f32.Point) {
		h.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 2, Position: from})
		h.frame()
		h.router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Touch, PointerID: 2, Position: to})
		h.frame()
		h.router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 2, Position: to})
		h.frame()
	}
	cur := f32.Pt(float32(after.Min.X+after.Dx()/2), float32(after.Min.Y+after.Dy()/2))
	dragTo(cur, f32.Pt(4, float32(h.size.Y-1)))
	tucked := h.control(t, "Keyboard", semantic.Button)
	if s.kbdFab.tucked != -1 || tucked.Min.X != int(s.a.safeLeft)+fabEdgeInset || tucked.Size() != image.Pt(fabSize, fabSize) {
		t.Fatalf("keyboard launcher did not tuck to left edge: tucked=%d bounds=%v", s.kbdFab.tucked, tucked)
	}
	if tucked.Max.Y != h.size.Y-int(s.a.safeBottom)-sessionPagerInset-sessionPagerHeight-fabEdgeInset {
		t.Fatalf("drag entered the bottom gesture strip: %v", tucked)
	}
	// Tapping a tucked handle opens the keyboard in one tap.
	tapToolbarControl(t, h, "Keyboard")
	if !s.screen.keyboard {
		t.Fatal("tapping tucked keyboard handle did not open keyboard")
	}
	tapToolbarControl(t, h, "Collapse key bar")
	// Rotating/shrinking viewport clamps the dragged launcher inside bounds.
	h.size = image.Pt(300, 200)
	h.frame()
	clamped := h.control(t, "Keyboard", semantic.Button)
	if !clamped.In(image.Rect(0, 0, h.size.X, h.size.Y-int(s.a.safeBottom)-sessionPagerInset-sessionPagerHeight)) {
		t.Fatalf("dragged launcher escaped resized viewport: %v in %v", clamped, h.size)
	}
}
