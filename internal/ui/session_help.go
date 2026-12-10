package ui

import (
	"runtime"
	"time"

	"github.com/dyike/keel/ui/el"
)

func (s *sessionView) introVisible(now time.Time) bool {
	return !s.started.IsZero() && now.Before(s.started.Add(8*time.Second)) &&
		!s.introDismissed && !s.screen.keyboard && !s.showInfo && !s.showHelp && s.panel == "" && !s.barDrag.active
}

func (s *sessionView) helpButton(cx *el.Context) el.Element {
	return s.tool(cx, "tb-help", "Controls and gestures", "help", s.showHelp, func() {
		s.showHelp = !s.showHelp
		s.panel, s.showInfo, s.introDismissed = "", false, true
		if s.screen.keyboard {
			s.screen.focusKeyboard()
		}
	})
}

func (s *sessionView) connectionIntro(cx *el.Context) el.Element {
	width, _ := cx.ViewportSize()
	card := sessionPanelSurface("Connection quick tips").W(el.Dp(min(sessionPanelWidth, width-152))).P(12).Gap(8).Child(
		el.Div().Row().Gap(8).Child(
			el.Div().Grow().Gap(4).Child(
				el.Text("Connected · "+s.conn.Title()).TextSize(14).Medium(),
				el.Text("Tools and gesture help (?): upper right. Keyboard: lower right.").TextSize(11).TextColor(colChromeDim),
			),
			control().Name("Dismiss connection tips").Size(el.Dp(sessionControlSize)).NoShrink().Center().CursorPointer().
				OnClick(func() { s.introDismissed = true }).Child(icon(cx, "close", 18, colOnChrome)),
		),
	)
	return el.Div().Absolute().Top(12).Left(76).Right(76).Row().Justify(el.Center).Child(card)
}

func (s *sessionView) sessionHelp(cx *el.Context, bar toolbarBox) el.Element {
	space := s.toolbarSpace(cx)
	left, top, right, bottom := float32(12), float32(76), space.X+12, space.Y+12
	if space.Y < 180 {
		top = 12
	}
	if !bar.collapsed {
		if bar.columns == 1 {
			top = 12
			if bar.at.X < (space.X+24)/2 {
				left = bar.at.X + bar.size.X + 12
			} else {
				right = bar.at.X - 12
			}
		} else if bar.at.Y < (space.Y+24)/2 {
			top = bar.at.Y + bar.size.Y + 12
		} else {
			top, bottom = 12, bar.at.Y-12
		}
	}
	// A landscape IME can leave just one row above the keyboard. Keep the
	// guide's close control reachable even when it must cover the toolbar.
	if bottom-top < 48 {
		left, top, right, bottom = 12, 12, space.X+12, space.Y+12
	}
	height := bottom - top
	// Pin the close control outside the scrollable text, including when an
	// IME leaves room for only the header. Use the dock's actual visible size.
	card := sessionPanelSurface("Session controls guide").W(el.Dp(min(sessionPanelWidth, right-left))).MaxH(el.Dp(height))
	card.Child(el.Div().Row().NoShrink().H(el.Dp(44)).Px(12).Gap(8).Child(
		el.Text("Controls & gestures").TextSize(14).Bold().Grow(),
		control().Name("Close controls guide").Size(el.Dp(sessionControlSize)).NoShrink().Center().CursorPointer().OnClick(func() {
			s.showHelp = false
			if s.screen.keyboard {
				s.screen.focusKeyboard()
			}
		}).Child(icon(cx, "close", 18, colOnChrome)),
	))
	body := el.Div().MaxH(el.Dp(max(0, height-46))).ScrollY().P(12).Gap(10)
	section := func(title, text string) {
		body.Child(el.Div().Gap(4).Child(el.Text(title).TextSize(12).Medium(), el.Text(text).TextSize(11).TextColor(colChromeDim).LineHeight(1.4)))
	}
	section("Toolbar", "Tap the four-dot button to expand or collapse. Drag the same button to any edge: vertical on the sides, horizontal at the top or bottom. Connection information is inside the toolbar and moves with it.")
	section("Keyboard", "Tap the lower-right keyboard button. The extra keys start as one row: 123 opens digits, #+= opens symbols, and fn opens function keys. Tap the pin to keep the key bar visible when the system keyboard is hidden; this choice is remembered. The keyboard button opens or hides the system keyboard.")
	if s.screen.mode == modeTouch {
		section("Touch mode", "Tap to click where you touch. Two-finger tap opens the remote context menu. Pinch to zoom; two fingers pan or scroll.")
	} else {
		section("On-screen trackpad mode", "On the touchscreen, one finger moves the pointer; a tap clicks. Two-finger tap opens the remote context menu; two fingers scroll. Move three fingers on the screen to drag or select.")
	}
	editHelp := "Touch and hold, then drag to select in touch mode. In trackpad mode, drag with three fingers. Tap Copy in the editing menu."
	if s.screen.onThreeFingerEdit != nil {
		editHelp += " Pinch three fingers together to copy, spread them apart to paste, or tap with three fingers to open the editing menu."
	}
	section("Select, copy & paste", editHelp+" Choose Command or Ctrl in Input mode settings.")
	if runtime.GOOS == "ios" {
		section("Input devices", "In Input mode, turn On-screen keyboard & touch on to request the system keyboard and use direct touch, or off for an external keyboard and trackpad. External devices remain available in both modes. If the iPad keyboard menu's Show Keyboard command does not work with hardware connected, enable Show Onscreen Keyboard in Settings > Accessibility > Touch > AssistiveTouch.")
		section("External trackpad", "Click and hold, then move to drag or select on the remote computer. iPadOS reserves external trackpad three-finger gestures for system actions.")
		section("External keyboard", "iPadOS handles some Command shortcuts locally, including Command-Tab and Command-Space. If Command-Q or Command-W leaves Mirage, use the extra key bar instead: tap the remote Command key, then press Q or W without holding the physical Command key. You can also tap Command, then Tab on the key bar, to switch remote apps. Pin the bar to keep it available with the system keyboard hidden. Control-Space switches the iPad input language.")
	}
	section("While typing", "The picture keeps its scale. Use two fingers or the right-hand scroll handle to reveal an obscured area. Change English / Chinese with the system keyboard's language switch.")
	section("Disconnect", "The leave icon ends the remote connection and returns to your connections. It does not quit the remote computer's apps.")
	if height > 48 {
		card.Child(body)
	}
	return el.Div().Absolute().Left(left).Top(top).Child(card)
}
