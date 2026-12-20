package ui

import (
	"fmt"
	"image"
	"reflect"
	"testing"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/mirage/pkg/protocol/rfb"
)

func TestKeyboardSettingsFitPhoneAndTablet(t *testing.T) {
	for _, size := range []image.Point{{320, 568}, {390, 844}, {844, 390}, {834, 1194}, {1194, 834}, {375, 1024}} {
		for _, font := range []float32{1, 1.4} {
			t.Run(fmt.Sprintf("%v/text%.1f", size, font), func(t *testing.T) {
				a := testApp(t)
				a.openSettings()
				a.settings.keyboard = true
				h := &appHarness{root: el.Root(a), size: size.Mul(3), metric: unit.Metric{PxPerDp: 3, PxPerSp: 3 * font}}
				h.frame()
				panel := h.control(t, "Keyboard layout settings", semantic.Unknown)
				body := h.control(t, "Keyboard layout content", semantic.Unknown)
				if !panel.In(image.Rectangle{Max: h.size}) || body.Dy() < panel.Dy()/2 {
					t.Fatalf("editing space squeezed by fixed chrome: panel=%v body=%v", panel, body)
				}
				minimum := 44
				if size.X < 600 || size.Y < 500 {
					minimum = 36
				}
				// The sheet's back control is a 38dp icon button; the layer tabs
				// must stay full touch targets.
				if back := h.control(t, "Back to Settings", semantic.Button); !back.In(panel) {
					t.Fatalf("back control clipped: %v in %v", back, panel)
				}
				// Layer tabs are 42dp tall on tablets and 36dp on phones.
				tabMin := minimum
				if tabMin == 44 {
					tabMin = 40
				}
				h.click(t, "Edit key bar", semantic.Button)
				panel = h.control(t, "Keyboard layout settings", semantic.Unknown)
				body = h.control(t, "Keyboard layout content", semantic.Unknown)
				h.click(t, "Layout options", semantic.Button)
				if tab := h.control(t, "Edit keyboard layer main", semantic.Button); !tab.In(panel) || tab.Dx() < minimum*3 || tab.Dy() < tabMin*3 {
					t.Fatalf("layer tab clipped or too small: %v", tab)
				}
				main := h.control(t, "Edit keyboard layer main", semantic.Button)
				if label := h.control(t, "Main row", semantic.Unknown); !label.In(main) {
					t.Fatalf("large text escapes its category: %v in %v", label, main)
				}
				h.click(t, "Layout options", semantic.Button)
				if size.X < 600 && font == 1 {
					escape := h.control(t, "Layout key escape", semantic.Button)
					tab := h.control(t, "Layout key tab", semantic.Button)
					control := h.control(t, "Layout key ctrl", semantic.Button)
					if escape.Min.Y != tab.Min.Y || escape.Dy() > 44*3 || !control.In(body) {
						t.Fatalf("phone editor became oversized: escape=%v tab=%v control=%v", escape, tab, control)
					}
				}
				if size.Y < 500 && font == 1 {
					if first := h.control(t, "Layout key escape", semantic.Button); !first.In(body) {
						t.Fatalf("landscape cannot show even one complete key: %v in %v", first, body)
					}
				}
			})
		}
	}
}

func TestNumericDockFitsOneRowAndSendsDigits(t *testing.T) {
	for _, size := range []image.Point{{320, 480}, {390, 500}, {375, 600}, {834, 600}, {1194, 430}} {
		for _, density := range []int{1, 3} {
			t.Run(fmt.Sprintf("%v@%d", size, density), func(t *testing.T) {
				s, h := retentionHarness(t, density)
				h.size = size.Mul(density)
				h.frame()
				tapToolbarControl(t, h, "Numbers")
				row := h.control(t, "Keyboard layer numbers", semantic.Unknown)
				rowHeight, keyHeight, minWidth := 52, 44, 44
				if size.X < 600 {
					rowHeight, keyHeight, minWidth = 50, 42, 26
				}
				dock := h.control(t, "Keyboard extensions", semantic.Unknown)
				rows := 3
				if size.X > size.Y {
					rows = 2
				}
				if dock.Dy() != rows*rowHeight*density || row.Dy() != rowHeight*density {
					t.Fatalf("digits added unnecessary rows: dock=%v numbers=%v", dock, row)
				}
				if !row.In(image.Rectangle{Max: h.size}) {
					t.Fatalf("numeric row leaves the viewport: %v", row)
				}
				for _, digit := range "1234567890" {
					b := h.control(t, string(digit), semantic.Button)
					if !b.In(row) || b.Dx() < minWidth*density || b.Dy() != keyHeight*density {
						t.Fatalf("digit %c clipped or too small: %v in %v", digit, b, row)
					}
				}
				if size.X < 600 {
					// All digits fit one row and retain the height of the main keys.
					escape := h.control(t, "Escape", semantic.Button)
					one := h.control(t, "1", semantic.Button)
					two := h.control(t, "2", semantic.Button)
					if escape.Dy() != one.Dy() || two.Min.X-one.Max.X != 2*density {
						t.Fatalf("phone keys differ from the digit row: escape=%v one=%v two=%v", escape, one, two)
					}
				}
				tapToolbarControl(t, h, "0")
				assertRemoteKeyboardOpen(t, s, h)
				sent := false
				for _, event := range s.screen.input.(*recordedInput).q {
					sent = sent || event.isKey && event.down && event.sym == '0'
				}
				if !sent {
					t.Fatal("visible digit did not reach the remote")
				}
			})
		}
	}
}

func TestKeyboardPreviewPinsControlsWithoutSendingInput(t *testing.T) {
	s, h := toolbarHarness(t, 3)
	h.size = image.Pt(390, 844).Mul(3)
	s.a.openSettings()
	s.a.settings.keyboard = true
	h.frame()
	preview := h.control(t, "Keyboard layout preview", semantic.Unknown)
	for _, name := range []string{"Keyboard extensions toggle", "Collapse key bar", "Keyboard"} {
		button := h.control(t, "Preview "+name, semantic.Unknown)
		if !button.In(preview) || button.Size() != image.Pt(34, 42).Mul(3) {
			t.Fatalf("preview hid a pinned control: %s %v in %v", name, button, preview)
		}
		h.click(t, "Preview "+name, semantic.Unknown)
		h.click(t, "Finish editing", semantic.Button)
	}
	if s.screen.keyboard || s.a.settings == nil || len(s.screen.input.(*recordedInput).q) != 0 {
		t.Fatal("preview changed the live connection")
	}
}

func TestDockControlsStayPinnedAtKeyHeight(t *testing.T) {
	for _, width := range []int{320, 390, 834, 1194} {
		for _, density := range []int{1, 3} {
			t.Run(fmt.Sprintf("%d@%d", width, density), func(t *testing.T) {
				_, h := retentionHarness(t, density)
				h.size = image.Pt(width, 500).Mul(density)
				h.frame()
				row := h.control(t, "Common keys", semantic.Unknown)
				ordinary := h.control(t, "Escape", semantic.Button)
				for _, name := range []string{"Keyboard extensions toggle", "Collapse key bar", "Hide keyboard"} {
					button := h.control(t, name, semantic.Button)
					chromeWidth := 38
					if width < 600 {
						chromeWidth = 34
					}
					if button.Dy() != ordinary.Dy() || button.Dx() != chromeWidth*density || !button.In(row) {
						t.Fatalf("%s differs from ordinary keys or is clipped: %v vs %v", name, button, ordinary)
					}
				}
			})
		}
	}
}

func TestWideDockExposesUsefulKeysWithoutChangingCustomLayouts(t *testing.T) {
	s, h := retentionHarness(t, 2)
	useFixedKeyBar(t, s.a)
	before := s.a.store.PreferencesSnapshot()
	for _, width := range []int{834, 1194, 1366} {
		h.size = image.Pt(width, 600).Mul(2)
		h.frame()
		row := h.control(t, "Common keys", semantic.Unknown)
		labels := []string{"Enter", "Backspace", "Home"}
		if width >= 1194 {
			labels = append(labels, "Delete", "Page up", "Page down", "End", "Function keys", "Numbers")
		}
		if width == 1366 {
			labels = append(labels, "Symbols")
		}
		for _, label := range labels {
			button := h.control(t, label, semantic.Button)
			if !button.In(row) || button.Dx() < 44*2 {
				t.Fatalf("%s not visible at %d without expanding: %v in %v", label, width, button, row)
			}
		}
		if s.showExtra || s.showMore || s.showFn || s.showNumbers {
			t.Fatal("wide layout unnecessarily opened extra rows")
		}
	}
	s.screen.input.(*recordedInput).q = nil
	tapToolbarControl(t, h, "Enter")
	want := []inputEvent{{isKey: true, down: true, sym: rfb.XKReturn}, {isKey: true, sym: rfb.XKReturn}}
	if got := s.screen.input.(*recordedInput).q; !reflect.DeepEqual(got, want) {
		t.Fatalf("wide Enter did not send exactly one key: %+v", got)
	}
	assertRemoteKeyboardOpen(t, s, h)
	h.size = image.Pt(390, 600).Mul(2)
	h.frame()
	if hasSessionControl(h, "Enter") || !reflect.DeepEqual(before, s.a.store.PreferencesSnapshot()) {
		t.Fatal("wide additions leaked into phone layout or saved preferences")
	}
	prefs := s.a.store.Preferences()
	prefs.KeyboardCustom, prefs.KeyboardLayoutVersion = true, 1
	prefs.KeyboardKeys = []string{"escape", "tab", "extensions", "collapse", "keyboard"}
	if err := s.a.store.SetPreferences(prefs); err != nil {
		t.Fatal(err)
	}
	h.size = image.Pt(1194, 600).Mul(2)
	h.frame()
	if hasSessionControl(h, "Enter") || hasSessionControl(h, "Home") {
		t.Fatal("wide layout added keys to a custom layout")
	}
}

func TestPhoneLandscapeDockUsesCompactKeys(t *testing.T) {
	for _, size := range []image.Point{{844, 390}, {915, 412}, {844, 145}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			s, h := retentionHarness(t, 2)
			s.dockViewport = f32.Point{}
			h.size = image.Pt(size.X, 390).Mul(2)
			h.frame()
			h.size = size.Mul(2)
			h.frame()
			esc := h.control(t, "Escape", semantic.Button)
			if esc.Dx() != 38*2 {
				t.Fatalf("landscape phone key width stayed oversized at %v: esc=%v", size, esc)
			}
			// Tapping "..." must still show layer 2 even when a landscape IME leaves ~145 dp.
			tapToolbarControl(t, h, "Keyboard extensions toggle")
			if hasSessionControl(h, "Choose key group") {
				h.click(t, "Choose key group", semantic.Button)
			}
			if !hasSessionControl(h, "Keyboard layer extra") {
				revealControl(t, h, "Additional keyboard rows", "Shortcuts", semantic.Button)
			}
			extra := h.control(t, "Keyboard layer extra", semantic.Unknown)
			if !extra.In(image.Rectangle{Max: h.size}) {
				t.Fatalf("layer 2 hidden at %v: extra=%v", size, extra)
			}
			// Category tabs must remain reachable when only one extra row fits.
			shortcutsBtn := h.control(t, "Shortcuts", semantic.Button)
			if !shortcutsBtn.In(extra) || shortcutsBtn.Dy() < 32*2 {
				t.Fatalf("layer 2 misaligned with layer 1 at %v: esc=%v shortcuts=%v", size, esc, shortcutsBtn)
			}
			if size.Y >= 200 {
				tapToolbarControl(t, h, "Numbers")
				one := h.control(t, "1", semantic.Button)
				if one.Min.X < extra.Max.X || one.Dx() != esc.Dx() || one.Max.Y > esc.Min.Y {
					t.Fatalf("digits must follow the group selector above the common keys at %v: esc=%v one=%v", size, esc, one)
				}
			}
		})
	}
}

func TestWideDockOnlyShowsEachActionOnce(t *testing.T) {
	s, h := retentionHarness(t, 1)
	before := s.a.store.PreferencesSnapshot()
	s.showExtra, s.showMore = true, true
	for _, size := range []image.Point{{1194, 834}, {844, 390}, {1194, 834}} {
		h.size = size
		h.frame()
		counts := map[string]int{}
		for _, n := range h.router.AppendSemantics(nil) {
			if n.Desc.Class == semantic.Button {
				counts[n.Desc.Label]++
			}
		}
		for _, name := range []string{"Function keys", "Numbers", "Symbols", "Enter", "Backspace", "Home", "End", "Delete", "Page up", "Page down", "Option", "⌘", "Insert"} {
			if counts[name] != 1 {
				t.Errorf("%v: got %d copies of %s", size, counts[name], name)
			}
		}
		fn := h.control(t, "Function keys", semantic.Button)
		main := h.control(t, "Common keys", semantic.Unknown)
		if fn.In(main) != (size.X == 1194) {
			t.Errorf("%v: misplaced Fn %v, main %v", size, fn, main)
		}
	}
	if !reflect.DeepEqual(before, s.a.store.PreferencesSnapshot()) {
		t.Fatal("resizing changed preferences")
	}
}

func TestMobileDockCustomModifierAlias(t *testing.T) {
	s, h := retentionHarness(t, 2)
	p := s.a.store.PreferencesSnapshot()
	p.KeyboardCustom, p.KeyboardLayoutVersion = true, 2
	p.KeyboardKeys = []string{"primary-modifier", "command", "fn", "enter", "extensions", "keyboard"}
	if err := s.a.store.SetPreferences(p); err != nil {
		t.Fatal(err)
	}
	s.showExtra, s.showFn = true, true
	for _, size := range []image.Point{{1133, 744}, {1133, 405}, {540, 750}} {
		h.size = size.Mul(2)
		h.frame()
		count := map[string]int{}
		for _, n := range h.router.AppendSemantics(nil) {
			if n.Desc.Class == semantic.Button {
				count[n.Desc.Label]++
			}
		}
		for _, name := range []string{"⌘", "Enter", "Function keys", "F1"} {
			if count[name] != 1 {
				t.Errorf("%v: got %d copies of %s", size, count[name], name)
			}
		}
	}
}
