package ui

import (
	"image/color"
	"runtime"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/mirage/internal/store"
)

const (
	keyGripWidth        = 32
	overlayPressedAlpha = 232
)

// Keep contrast local to the labels so the space between keys stays clear.
// Even the idle state must be legible over an all-white remote desktop.
func (s *sessionView) keyCapFill(palette uiPalette) color.NRGBA {
	bg := palette.surface
	bg.A = 218
	if s.dockIdle {
		bg.A = 206
	}
	return bg
}

func (s *sessionView) overlayKeys() bool {
	return !s.a.desktop && s.a.store != nil && s.a.store.PreferencesSnapshot().KeyBarMode != "fixed"
}

// Use the full window height so a docked IME doesn't turn a portrait
// tablet into a landscape one. On iOS the native size survives rotation.
func (s *sessionView) landscapeKeyBar(cx *el.Context) bool {
	w, h := cx.ViewportSize()
	if w == s.dockViewport.X {
		h = max(h, s.dockViewport.Y)
	}
	if s.a.unobscuredCanvas != nil {
		native := s.a.unobscuredCanvas()
		scale := cx.PixelScale()
		if native.X == int((w-s.a.safeLeft-s.a.safeRight)*scale+0.5) {
			h = max(h, float32(native.Y)/scale)
		}
	}
	return w > h
}

// Constrain only the overlay. Changing its height never resizes the framebuffer
// or the PTY. Saved coordinates are relative to the safe, visible viewport.
func (s *sessionView) keyBarBounds(cx *el.Context) (at, lo, hi f32.Point, width float32) {
	prefs := s.a.store.PreferencesSnapshot()
	w, h := s.fabViewport(cx, false)
	width = min(float32(720), max(1, w-s.a.safeLeft-s.a.safeRight-16))
	height := s.keyboardDockHeight(cx)
	lo = f32.Pt(s.a.safeLeft+8, s.floatingChromeInset())
	hi = f32.Pt(max(lo.X, w-s.a.safeRight-width-8), max(0, h-height-8))
	// Use the full keyboard width on portrait tablets too. When the IME
	// is hidden, keep the narrower tablet bar free to move horizontally.
	if (w >= 600 && !s.functionKeysFloat()) || s.landscapeKeyBar(cx) {
		// Android's docked IME excludes the cutout. UIKit extends its
		// background across it and insets just the controls.
		lo.X = s.a.safeLeft
		width = max(1, w-s.a.safeLeft-s.a.safeRight)
		if runtime.GOOS == "ios" {
			lo.X, width = 0, w
		}
		hi.X = lo.X
	}
	if compactDockPages(w, h) {
		lo.Y = s.a.safeTop + 4
	}
	lo.Y = min(lo.Y, hi.Y)
	at = f32.Pt((lo.X+hi.X)/2, hi.Y)
	if p := prefs.KeyBarPosition; p.Placed {
		at = clampFab(f32.Pt(lo.X+p.X*(hi.X-lo.X), hi.Y-(1-p.Y)*s.keyBarTravel(cx)), lo, hi)
	}
	moving := &s.dockMove
	if moving.drag.active {
		at = clampFab(moving.pos, lo, hi)
	}
	return at, lo, hi, width
}

func (s *sessionView) placeKeyBar(cx *el.Context, bar *el.DivEl, prefs store.Preferences, palette uiPalette) (float32, el.Element) {
	at, lo, hi, width := s.keyBarBounds(cx)
	height := s.keyboardDockHeight(cx)
	moving := &s.dockMove
	active := moving.drag.active || s.dockPressedID != ""
	if active {
		s.dockIdle = false
	} else if !s.dockIdle {
		cx.After(&s.dockIdle, 2500*time.Millisecond, func() { s.dockIdle = true })
	}
	if prefs.KeyBarMode == "auto" && !active && !s.specialKeys && s.functionKeysFloat() && (isSSHSession(s) || !prefs.KeyBarPinned) {
		cx.After(&s.dockMove, 4*time.Second, func() {
			if s.keyBarVisible() && s.functionKeysFloat() && s.dockPressedID == "" && !s.dockMove.drag.active && s.a.store.PreferencesSnapshot().KeyBarMode == "auto" {
				s.collapseKeyboardDock()
			}
		})
	}
	bg := palette.surface
	bg.A = 76
	if s.dockIdle {
		bg.A = 54
	}
	line := palette.ink
	line.A = 42
	bar.Absolute().Top(at.Y).Left(at.X).W(el.Dp(width)).H(el.Dp(height)).Rounded(17).Bg(bg).Border(0.5, line)
	// Match the keyboard background edge to edge, keeping controls away
	// from cutouts and rounded screen edges.
	viewportWidth, _ := cx.ViewportSize()
	if width == viewportWidth {
		bar.Pl(s.a.safeLeft).Pr(s.a.safeRight)
		width = max(1, width-s.a.safeLeft-s.a.safeRight)
	}
	if s.specialKeys {
		return width, nil
	}
	travel := s.keyBarTravel(cx)
	drag := s.dragFloating(moving, at, lo, hi, false)
	_, row := s.dockMetrics(viewportWidth)
	grip := control().ID("key-bar-grip").Name("Move key bar").W(el.Dp(keyGripWidth)).H(el.Dp(row)).NoShrink().Center().Cursor(pointer.CursorGrab).
		DragAccept(acceptToolbarDrag).OnDrag(func(ev el.DragEvent) {
		if ev.Kind == el.DragStart {
			moving.pos = at
			s.dockIdle = false
		}
		drag(ev)
		if ev.Kind != el.DragEnd || ev.Canceled || !moving.drag.moved {
			return
		}
		prefs := s.a.store.Preferences()
		p := store.KeyBarPosition{X: 0.5, Y: 1, Placed: true}
		if prefs.KeyBarPosition.Placed {
			p = prefs.KeyBarPosition
		}
		if hi.X > lo.X {
			p.X = keyBarFraction(moving.pos.X, lo.X, hi.X)
		}
		if hi.Y > lo.Y {
			p.Y = keyBarFraction(moving.pos.Y, hi.Y-travel, hi.Y)
		}
		prefs.KeyBarPosition = p
		if err := s.a.store.SetPreferences(prefs); err != nil {
			s.report("Couldn't save key bar position: " + err.Error())
		}
	}).Child(el.Div().Disabled(true).Center().Size(el.Dp(24)).Rounded(8).Bg(s.keyCapFill(palette)).Child(icon(cx, "toolbar", 20, palette.ink)))
	return width, grip
}

func keyBarFraction(v, lo, hi float32) float32 {
	if v-lo <= 14 && v-lo <= hi-v {
		return 0
	}
	if hi-v <= 14 {
		return 1
	}
	return (v - lo) / (hi - lo)
}

// Store the distance from the bottom in units of the main row's travel.
// Additional rows grow upwards without moving that row.
func (s *sessionView) keyBarTravel(cx *el.Context) float32 {
	w, h := s.fabViewport(cx, false)
	_, row := s.dockMetrics(w)
	top := s.floatingChromeInset()
	if compactDockPages(w, h) {
		top = s.a.safeTop + 4
	}
	return max(0, h-8-row-top)
}

func (s *sessionView) terminalKeyBarShift(cx *el.Context) float32 {
	t := s.terminalView
	if !s.keyBarVisible() || !s.overlayKeys() || s.sshEnded != "" || t.scroll != 0 || !t.frame.CursorVisible || t.cellH <= 0 {
		return 0
	}
	at, _, _, _ := s.keyBarBounds(cx)
	row := float32(t.cellH) / cx.PixelScale()
	top := s.a.safeTop + 10
	y := top + float32(t.frame.Cursor.Y)*row
	if y >= at.Y+s.keyboardDockHeight(cx)+6 {
		return 0
	}
	return max(0, min(y-top, y+row+6-at.Y))
}
