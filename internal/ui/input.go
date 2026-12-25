package ui

import (
	"image"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/dyike/keel/gio/io/key"

	"github.com/dyike/mirage/pkg/protocol/rfb"
)

type inputSink interface {
	Pointer(buttons uint8, pos image.Point, move bool)
	Scroll(pos image.Point, deltaX, deltaY float32)
	Key(sym uint32, down bool)
	Keys([]rfb.Key)
	CutText(text string)
	SmoothScroll() bool
	Close()
}

// keyState maps Gio key events to keysyms and remembers what each pressed
// key sent, so the release matches even if Shift changed in between
// (Shift+1 presses "!", but the key may come up as "1").
type keyState struct {
	down map[key.Name]uint32
}

// Focus changes and IMEs can hide a standalone modifier event on Windows.
// Reconcile the snapshot on each ordinary key before forwarding its keysym;
// a keysym alone cannot carry Ctrl (and would type "c" instead of interrupting).
func (s *screen) mapKeyName(name key.Name) key.Name {
	if !s.swapAltCommand {
		return name
	}
	switch name {
	case key.NameAlt:
		return key.NameCommand
	case key.NameSuper, key.NameCommand:
		return key.NameAlt
	}
	return name
}

func (s *screen) syncWindowsModifiers(ev key.Event) {
	switch ev.Name {
	case key.NameCtrl, key.NameShift, key.NameAlt, key.NameSuper, key.NameCommand:
		return // The explicit down/up owns its own transition.
	}
	for _, modifier := range [...]struct {
		name key.Name
		mods key.Modifiers
	}{
		{key.NameCtrl, key.ModCtrl},
		{key.NameShift, key.ModShift},
		{key.NameAlt, key.ModAlt},
		{key.NameSuper, key.ModSuper | key.ModCommand},
	} {
		name := modifier.name
		if name == key.NameSuper {
			_, commandHeld := s.keys.down[key.NameCommand]
			_, superHeld := s.keys.down[key.NameSuper]
			if commandHeld || !superHeld && ev.Modifiers.Contain(key.ModCommand) {
				name = key.NameCommand
			}
		}
		mapped := s.mapKeyName(name)
		_, held := s.keys.down[mapped]
		down := ev.Modifiers&modifier.mods != 0
		// Hyprland can deliver a delayed synthetic key-up with the old
		// modifier mask after the physical Super key was released. A key-up
		// can clear a held modifier, but must never synthesize a new press.
		if held == down || (down && ev.State == key.Release) {
			continue
		}
		state := key.Release
		if down {
			state = key.Press
		}
		if sym, ok := s.keys.keysym(key.Event{Name: mapped, State: state}, down); ok {
			s.input.Key(sym, down)
		}
	}
}

var namedKeys = map[key.Name]uint32{
	key.NameReturn:         rfb.XKReturn,
	key.NameEnter:          rfb.XKKPEnter,
	key.NameEscape:         rfb.XKEscape,
	key.NameTab:            rfb.XKTab,
	key.NameSpace:          ' ',
	key.NameDeleteBackward: rfb.XKBackSpace,
	key.NameDeleteForward:  rfb.XKDelete,
	key.NameLeftArrow:      rfb.XKLeft,
	key.NameRightArrow:     rfb.XKRight,
	key.NameUpArrow:        rfb.XKUp,
	key.NameDownArrow:      rfb.XKDown,
	key.NameHome:           rfb.XKHome,
	key.NameEnd:            rfb.XKEnd,
	key.NamePageUp:         rfb.XKPageUp,
	key.NamePageDown:       rfb.XKPageDown,
	key.Name("Insert"):     rfb.XKInsert,
	key.NameShift:          rfb.XKShiftL,
	key.NameCtrl:           rfb.XKControlL,
	key.NameAlt:            rfb.XKAltL,
	// Command and the Windows key are both Super; macOS Screen Sharing
	// maps Super to ⌘, as noVNC relies on.
	key.NameCommand:      rfb.XKSuperL,
	key.NameSuper:        rfb.XKSuperL,
	key.Name("CapsLock"): rfb.XKCapsLock,
}

func (k *keyState) keysym(ev key.Event, down bool) (uint32, bool) {
	if k.down == nil {
		k.down = map[key.Name]uint32{}
	}
	if !down {
		if sym, ok := k.down[ev.Name]; ok {
			delete(k.down, ev.Name)
			return sym, true
		}
	}
	sym, ok := namedKeys[ev.Name]
	if !ok {
		if n := string(ev.Name); strings.HasPrefix(n, "F") && len(n) > 1 {
			var f int
			for _, c := range n[1:] {
				if c < '0' || c > '9' {
					f = 0
					break
				}
				f = f*10 + int(c-'0')
			}
			if f >= 1 && f <= 24 {
				sym, ok = rfb.XKF1+uint32(f-1), true
			}
		}
	}
	if !ok {
		r, size := utf8.DecodeRuneInString(string(ev.Name))
		if r == utf8.RuneError || size != len(ev.Name) {
			return 0, false
		}
		// Gio names letter keys in upper case; the keysym follows Shift.
		if !ev.Modifiers.Contain(key.ModShift) {
			r = unicode.ToLower(r)
		}
		sym, ok = rfb.RuneKeysym(r), true
	}
	if down {
		k.down[ev.Name] = sym
	}
	return sym, ok
}

func (k *keyState) releaseAll() []uint32 {
	var syms []uint32
	for name, sym := range k.down {
		syms = append(syms, sym)
		delete(k.down, name)
	}
	return syms
}

func (k *keyState) pressed(sym uint32) bool {
	for _, down := range k.down {
		if down == sym {
			return true
		}
	}
	return false
}
