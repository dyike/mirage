package ui

import (
	"image"
	"image/color"
	"runtime"

	"github.com/dyike/keel/gio/io/event"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/op/clip"
	"github.com/dyike/keel/gio/op/paint"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"
)

// WindowContent paints outside el.Root's safe-area clip as well as inside it.
// Controls keep their safe insets; the status/home-indicator regions use the
// current page background instead of the window framework's default colour.
func (a *App) WindowContent() core.Widget {
	return &appWindow{
		app:                   a,
		content:               el.Root(a),
		reconnectOnActivation: runtime.GOOS == "ios",
		onActivation:          a.resumeSession,
	}
}

type appWindow struct {
	app                   *App
	content               core.Widget
	reconnectOnActivation bool
	inactive              bool
	onActivation          func()
	appearanceSet         bool
	dark                  bool
	barBackground         color.NRGBA
	remoteKeyboardActive  bool
	keyboardViewport      image.Point
	keyboardPress         struct{}
	backGesture           backGesture
}

func (*appWindow) FillsWindow() bool { return true }

func (w *appWindow) Layout(gtx core.C) core.D {
	// Routing can change while processing input inside el.Root. Record its
	// drawing first so the backdrop uses the destination page in this frame.
	w.app.viewPx, w.app.pxPerDp = gtx.Constraints.Max, gtx.Metric.PxPerDp
	focused := true
	if window := core.CurrentWindow(); window != nil {
		focused = window.Focused()
	}
	w.activationChanged(focused)
	w.handleBack(gtx)
	recording := op.Record(gtx.Ops)
	inputArea := clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops)
	event.Op(gtx.Ops, &w.keyboardPress)
	dims := w.content.Layout(gtx)
	inputArea.Pop()
	content := recording.Stop()
	w.keepRemoteKeyboard(gtx)
	dark := w.app.sess != nil
	width := float32(gtx.Metric.PxToDp(gtx.Constraints.Max.X))
	fullForm := width < 600 && (w.app.editor != nil || w.app.settings != nil)
	bg := colGround
	if dark {
		bg = black
	}
	if fullForm {
		bg = colGround
		if w.app.settings == nil {
			bg = colEditor
		}
	}
	paint.Fill(gtx.Ops, bg)
	if !dark && w.app.lib.sidebarVisible(width) {
		// The drawing origin is already shifted into the safe area. Extend
		// this background strip beyond it on the left, top and bottom; the
		// framebuffer clips it to the physical screen. Its right edge uses
		// exactly the same width/rounding as the sidebar's actual layout.
		const extent = 1 << 20
		strip := clip.Rect(image.Rect(-extent, -extent, gtx.Dp(unit.Dp(sidebarWidth)), extent)).Push(gtx.Ops)
		paint.Fill(gtx.Ops, colSidebar)
		strip.Pop()
	}
	// el.Modal dims only the safe content rectangle. Paint the same scrims
	// behind that content too, so the exposed status/home-indicator regions
	// match it. The opaque page then replaces this underlay inside el.Root;
	// it is not dimmed twice and the dialog itself keeps its normal colour.
	// These correspond to the modal layers declared by App.Render.
	for _, open := range [...]bool{w.app.editor != nil && !fullForm, w.app.prompt != nil, w.app.settings != nil && !fullForm, w.app.deleting != nil, w.app.certificate != nil} {
		if open {
			paint.Fill(gtx.Ops, theme.Scrim)
			// Older Android versions paint their own system-bar backgrounds.
			// Match the scrim as well as the undimmed page behind it.
			a := uint32(theme.Scrim.A)
			blend := func(fg, base uint8) uint8 { return uint8((uint32(fg)*a + uint32(base)*(255-a) + 127) / 255) }
			bg = color.NRGBA{R: blend(theme.Scrim.R, bg.R), G: blend(theme.Scrim.G, bg.G), B: blend(theme.Scrim.B, bg.B), A: 255}
		}
	}
	content.Add(gtx.Ops)
	w.addBackGesture(gtx)
	if !w.appearanceSet || w.barBackground != bg {
		w.barBackground = bg
		if w.app.systemBars != nil {
			w.app.systemBars(bg)
		}
	}
	if !w.appearanceSet || w.dark != dark {
		w.appearanceSet, w.dark = true, dark
		if w.app.appearance != nil {
			w.app.appearance(dark)
		}
	}
	return dims
}

// activationChanged turns an iOS foreground transition into a fresh network
// session. UIKit freezes the process in the background, and the suspended TCP
// connection can look open after returning even though it no longer carries
// pictures or input. Desktop focus changes do not use this policy.
func (w *appWindow) activationChanged(focused bool) {
	if !w.reconnectOnActivation {
		return
	}
	if !focused {
		w.inactive = true
		return
	}
	if !w.inactive {
		return
	}
	w.inactive = false
	if w.onActivation != nil {
		w.onActivation()
	}
}

// el.Root clears focus on background presses and local buttons can take it.
// Reclaim only the remote keyboard, after all root/overlay focus commands have
// been applied. A parent hit area observes presses without grabbing gestures.
func (w *appWindow) keepRemoteKeyboard(gtx core.C) {
	if !gtx.Enabled() {
		return
	}
	pressed := false
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &w.keyboardPress, Kinds: pointer.Press | pointer.Release})
		if !ok {
			break
		}
		if ev, ok := ev.(pointer.Event); ok && ev.Kind == pointer.Press {
			pressed = true
		}
	}
	a := w.app
	s := a.sess
	keep := s != nil && !s.connecting && s.screen.keyboard &&
		!(s.panel == "input" && s.inputSwitchEdit.open) &&
		a.editor == nil && a.prompt == nil && a.settings == nil && a.deleting == nil && a.certificate == nil
	if window := core.CurrentWindow(); window != nil && !window.Focused() {
		keep = false
	}
	// Focus belongs to the expanded key dock on every platform. The native
	// composition policy is only needed for software text input.
	software := keep && s.screen.textEvents
	if a.softwareKeyboardActive != software {
		a.softwareKeyboardActive = software
		if a.softwareKeyboard != nil {
			a.softwareKeyboard(software)
		}
	}
	// The OS may dismiss its keyboard while the app is inactive without
	// changing Gio's focused tag. Restore the expanded dock on activation too.
	restore := keep && !w.remoteKeyboardActive
	// Native keyboard dismissal and rotation can resize the content while
	// leaving Gio's focus tag intact. Reassert the expanded dock's intent on
	// that transition, without repeatedly restarting the IME on video frames.
	resized := keep && w.keyboardViewport != gtx.Constraints.Max
	w.keyboardViewport = gtx.Constraints.Max
	w.remoteKeyboardActive = keep
	if keep && (restore || pressed || !gtx.Source.Focused(s.screen)) {
		s.screen.focusKeyboard()
		s.screen.applyKeyboard(gtx)
	} else if resized {
		gtx.Execute(key.SoftKeyboardCmd{Show: true})
	}
}
