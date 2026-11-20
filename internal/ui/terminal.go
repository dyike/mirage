package ui

import (
	"image"
	"io"
	"runtime"
	"strings"
	"time"
	"unicode"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/font"
	"github.com/dyike/keel/gio/io/clipboard"
	"github.com/dyike/keel/gio/io/event"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/gio/io/transfer"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/op/clip"
	"github.com/dyike/keel/gio/op/paint"
	"github.com/dyike/keel/gio/text"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/gio/widget/material"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/theme"
	"github.com/dyike/mirage/internal/session"
)

type terminalSession interface {
	Key(uv.KeyPressEvent) bool
	Text(string, bool) bool
	Mouse(uv.MouseEvent) bool
	Resize(int, int) bool
	SyncScreen(int, int, int, *session.TerminalFrame) bool
}

type terminalMetricsKey struct {
	fontSize int
	typeface font.Typeface
	metric   unit.Metric
	shaper   *text.Shaper
}

type terminalView struct {
	pastePending                      bool
	auxiliaryMods                     uv.KeyMod
	focusRequested                    bool
	keyboard, hideKeyboard, ctrl      bool
	session                           *sessionView
	terminal                          terminalSession
	cellBaseline                      int
	metricsKey                        terminalMetricsKey
	metricsValid                      bool
	cellW, cellH                      int
	semanticText                      string
	semanticValid                     bool
	semanticCols, semanticRows        int
	semanticScroll                    int
	semanticAlt                       bool
	columns, rows                     int
	scroll                            int
	paste, copyScreen, showKeyboard   bool
	ime                               terminalIME
	frame                             session.TerminalFrame
	rowPaints                         []terminalRowPaint
	focused                           bool
	touchScrollY                      float32
	touchOrigin                       f32.Point
	selectionMenu                     f32.Point
	touchDeadline                     time.Time
	touchPending                      bool
	touchHandle                       int
	touchID                           pointer.ID
	touchScrolling                    bool
	scrollRemainder                   float32
	anchor, caret                     int
	selecting, selected, copySelected bool
	caretEpoch                        time.Time
	caretPosition                     image.Point
	mouseButton                       uv.MouseButton
}

func terminalKey(ev key.Event) (uv.KeyPressEvent, bool) {
	if ev.State != key.Press {
		return uv.KeyPressEvent{}, false
	}
	k := uv.KeyPressEvent{}
	switch ev.Name {
	case key.NameSpace:
		if ev.Modifiers&(key.ModCtrl|key.ModAlt) == 0 {
			return k, false
		}
		k.Code = uv.KeySpace
	case key.Name("Insert"):
		k.Code = uv.KeyInsert
	case key.NameReturn, key.NameEnter:
		k.Code = uv.KeyEnter
	case key.NameEscape:
		k.Code = uv.KeyEscape
	case key.NameTab:
		k.Code = uv.KeyTab
	case key.NameDeleteBackward:
		k.Code = uv.KeyBackspace
	case key.NameDeleteForward:
		k.Code = uv.KeyDelete
	case key.NameLeftArrow:
		k.Code = uv.KeyLeft
	case key.NameRightArrow:
		k.Code = uv.KeyRight
	case key.NameUpArrow:
		k.Code = uv.KeyUp
	case key.NameDownArrow:
		k.Code = uv.KeyDown
	case key.NameHome:
		k.Code = uv.KeyHome
	case key.NameEnd:
		k.Code = uv.KeyEnd
	case key.NamePageUp:
		k.Code = uv.KeyPgUp
	case key.NamePageDown:
		k.Code = uv.KeyPgDown
	default:
		names := []key.Name{key.NameF1, key.NameF2, key.NameF3, key.NameF4, key.NameF5, key.NameF6, key.NameF7, key.NameF8, key.NameF9, key.NameF10, key.NameF11, key.NameF12}
		for i, name := range names {
			if ev.Name == name {
				k.Code = uv.KeyF1 + rune(i)
			}
		}
		if k.Code == 0 {
			if ev.Modifiers&(key.ModCtrl|key.ModAlt) == 0 {
				return k, false
			} // Printable text comes from the platform's text/IME events.
			r := []rune(string(ev.Name))
			if len(r) != 1 {
				return k, false
			}
			k.Code = unicode.ToLower(r[0])
		}
	}
	if ev.Modifiers.Contain(key.ModCtrl) {
		k.Mod |= uv.ModCtrl
	}
	if ev.Modifiers.Contain(key.ModAlt) {
		k.Mod |= uv.ModAlt
	}
	if ev.Modifiers.Contain(key.ModShift) {
		k.Mod |= uv.ModShift
	}
	return k, true
}

func (t *terminalView) send(ok bool) {
	if !ok {
		t.session.notice = "Terminal input is busy. Please try again."
	} else if t.session.notice == "Terminal input is busy. Please try again." {
		t.session.notice = ""
	}
}
func (t *terminalView) Layout(gtx core.C) core.D {
	size := gtx.Constraints.Max
	area := clip.Rect(image.Rectangle{Max: size}).Push(gtx.Ops)
	defer area.Pop()
	paint.Fill(gtx.Ops, t.palette().background)
	event.Op(gtx.Ops, t)
	key.InputHintOp{Tag: t, Hint: key.HintAny}.Add(gtx.Ops)
	if t.focusRequested && gtx.Enabled() {
		t.focusRequested = false
		gtx.Execute(key.FocusCmd{Tag: t})
	}
	// Measure the actual monospace face so CJK glyphs occupy two columns,
	// caching cell metrics until font size, typeface, DPI or shaper changes.
	fontSize := t.fontSize()
	typeface := terminalTypeface(runtime.GOOS)
	mk := terminalMetricsKey{fontSize: fontSize, typeface: typeface, metric: gtx.Metric, shaper: theme.Material.Shaper}
	if !t.metricsValid || t.metricsKey != mk {
		if runtime.GOOS == "android" || runtime.GOOS == "ios" {
			t.cellW, t.cellH, t.cellBaseline = terminalGridMetrics(gtx, fontSize, typeface)
		} else {
			label := terminalLabel("M", fontSize)
			measure := gtx
			measure.Constraints.Min = image.Point{}
			measure.Constraints.Max = image.Pt(1000, 1000)
			recording := op.Record(gtx.Ops)
			dim := label.Layout(measure)
			recording.Stop()
			t.cellW = max(1, dim.Size.X)
			t.cellH = max(gtx.Sp(unit.Sp(float32(fontSize)*1.4)), dim.Size.Y)
			t.cellBaseline = 0
		}
		t.metricsKey = mk
		t.metricsValid = true
	}
	cw, ch := t.cellW, t.cellH
	cols, rows := max(1, size.X/cw), max(1, size.Y/ch)
	if cols != t.columns || rows != t.rows {
		if t.terminal.Resize(cols, rows) {
			t.columns, t.rows = cols, rows
		}
	}
	pointer.CursorText.Add(gtx.Ops)
	for {
		action, ok := core.NextEditAction(gtx, t)
		if !ok {
			break
		}
		switch action {
		case core.EditCopy:
			t.copySelected = true
		case core.EditPaste:
			t.paste = true
		case core.EditSelectAll:
			t.anchor = 0
			t.caret = len(t.frame.Cells) - 1
			t.selected = true
		}
	}
	const mods = key.ModCtrl | key.ModAlt | key.ModShift | key.ModCommand | key.ModSuper
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: t, Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel | pointer.Scroll, ScrollY: pointer.ScrollRange{Min: -1e6, Max: 1e6}}, key.FocusFilter{Target: t}, key.Filter{Focus: t, Optional: mods}, key.Filter{Focus: t, Name: key.NameTab, Optional: mods}, key.Filter{Focus: t, Name: key.NameLeftArrow, Optional: mods}, key.Filter{Focus: t, Name: key.NameRightArrow, Optional: mods}, key.Filter{Focus: t, Name: key.NameUpArrow, Optional: mods}, key.Filter{Focus: t, Name: key.NameDownArrow, Optional: mods}, transfer.TargetFilter{Target: t, Type: "application/text"})
		if !ok {
			break
		}
		switch ev := ev.(type) {
		case pointer.Event:
			t.handleTerminalPointer(gtx, ev, cw, ch)
		case key.FocusEvent:
			t.focused = ev.Focus
			if !ev.Focus {
				t.ime = terminalIME{}
			}
		case key.EditEvent:
			if t.session.sshEnded != "" {
				continue
			}
			t.scroll = 0
			t.selected = false
			t.ime.edit(ev)
		case key.CompositionEvent:
			t.ime.composing = ev.Start >= 0
		case key.SelectionEvent:
			t.ime.selection = key.Range(ev)
		case key.Event:
			if ev.State != key.Press {
				continue
			}
			if t.ime.composing && !ev.Modifiers.Contain(key.ModCommand) {
				continue
			}
			t.flushIME()
			if len(t.ime.text) > 0 {
				continue
			} // Keep control keys behind an unsent IME commit.
			t.caretEpoch = time.Time{}
			if ev.State == key.Press && (ev.Modifiers.Contain(key.ModCommand) || ev.Modifiers.Contain(key.ModCtrl|key.ModShift)) {
				if ev.Name == "A" {
					t.anchor = 0
					t.caret = len(t.frame.Cells) - 1
					t.selected = true
					continue
				}
				if ev.Name == "V" {
					t.paste = true
					continue
				}
				if ev.Name == "C" {
					t.copySelected = true
					continue
				}
			}
			if ev.Modifiers.Contain(key.ModCommand) {
				continue
			}
			if k, ok := terminalKey(ev); ok && t.session.sshEnded == "" {
				t.scroll = 0
				t.selected = false
				k.Mod |= t.dockModifiers()
				ok := t.terminal.Key(k)
				if ok {
					t.ctrl, t.auxiliaryMods = false, 0
				}
				t.send(ok)
			}
		case transfer.DataEvent:
			t.readPasteEvent(ev)
		}
	}
	t.flushIME()
	if t.showKeyboard && gtx.Enabled() {
		t.showKeyboard = false
		t.keyboard = true
		gtx.Execute(key.FocusCmd{Tag: t})
		gtx.Execute(key.SoftKeyboardCmd{Show: true})
	}
	if t.hideKeyboard && gtx.Enabled() {
		t.hideKeyboard = false
		t.keyboard, t.ctrl, t.auxiliaryMods = false, false, 0
		gtx.Execute(key.SoftKeyboardCmd{Show: false})
	}
	if t.paste {
		t.paste = false
		if runtime.GOOS == "ios" {
			t.requestNativePaste()
		} else {
			gtx.Execute(clipboard.ReadCmd{Tag: t})
		}
		gtx.Execute(key.FocusCmd{Tag: t})
	}
	oldColumns, oldScroll, oldAlt := t.frame.Columns, t.frame.Scroll, t.frame.Alt
	changed := t.terminal.SyncScreen(t.scroll, cols, rows, &t.frame)
	t.scroll = t.frame.Scroll
	// A selection belongs to the displayed cells, never to shifted server output.
	if oldColumns != cols || oldScroll != t.scroll || oldAlt != t.frame.Alt {
		t.selected = false
		t.selecting = false
	}
	if t.selected && changed {
		t.selected = false
		t.selecting = false
	}
	t.updateTouchSelection(gtx, cw, ch)
	t.paintTerminalRows(gtx, cw, ch)
	t.paintSelectionHandles(gtx, cw, ch)
	if t.selected {
		lo, hi := min(t.anchor, t.caret), max(t.anchor, t.caret)
		scale := gtx.Metric.PxPerDp
		if scale <= 0 {
			scale = 1
		}
		x := float32((lo%cols)*cw)/scale - 100
		y := float32((lo/cols)*ch)/scale - 48
		if y < 0 {
			y = float32((hi/cols+1)*ch)/scale + 12
		}
		t.selectionMenu = f32.Pt(max(0, min(x, float32(size.X)/scale-208)), max(0, min(y, float32(size.Y)/scale-40)))
	}
	if t.scroll == 0 && t.frame.CursorVisible && !t.ime.composing {
		p := t.frame.Cursor
		if t.caretEpoch.IsZero() || p != t.caretPosition {
			t.caretEpoch = gtx.Now
			t.caretPosition = p
		}
		phase := gtx.Now.Sub(t.caretEpoch) / (500 * time.Millisecond)
		if !t.focused || phase%2 == 0 {
			paint.FillShape(gtx.Ops, t.palette().caret, clip.Rect(image.Rect(p.X*cw, p.Y*ch+ch-2, (p.X+1)*cw, p.Y*ch+ch)).Op())
		}
		if t.focused {
			gtx.Execute(op.InvalidateCmd{At: t.caretEpoch.Add((phase + 1) * 500 * time.Millisecond)})
		}
	}
	t.layoutIME(gtx, cw, ch)
	if t.copyScreen || t.copySelected {
		if t.copyScreen || t.selected {
			lo, hi := 0, len(t.frame.Cells)-1
			if !t.copyScreen {
				lo, hi = min(t.anchor, t.caret), max(t.anchor, t.caret)
			}
			value := terminalSelectionText(t.frame.Cells, cols, lo, hi)
			gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(value))})
		}
		if t.copySelected {
			t.selected, t.selecting = false, false
		}
		t.copyScreen, t.copySelected = false, false
	}
	if !t.semanticValid || changed || t.semanticCols != cols || t.semanticRows != rows || t.semanticScroll != t.scroll || t.semanticAlt != t.frame.Alt {
		t.semanticText = terminalSelectionText(t.frame.Cells, cols, 0, len(t.frame.Cells)-1)
		t.semanticValid = true
		t.semanticCols, t.semanticRows, t.semanticScroll, t.semanticAlt = cols, rows, t.scroll, t.frame.Alt
	}
	semantic.LabelOp(t.semanticText).Add(gtx.Ops)
	core.Role("text").Add(gtx.Ops)
	return core.D{Size: size}
}

func terminalLabel(value string, size int) material.LabelStyle {
	l := material.Label(theme.Material, unit.Sp(size), value)
	l.Font = font.Font{Typeface: terminalTypeface(runtime.GOOS)}
	l.MaxLines = 1
	return l
}

func terminalTypeface(platform string) font.Typeface {
	switch platform {
	case "ios":
		return "Mirage Mono, " + theme.MonoFace
	case "android":
		return "Mirage Mono, Android System Monospace, Droid Sans Mono, Noto Sans Mono, Roboto Mono, Go Mono, Noto Sans CJK SC, Noto Sans SC, NotoSansSymbols-Regular-Subsetted, NotoSansSymbols-Regular, NotoSansSymbols2-Regular, NotoColorEmoji, " + theme.MonoFace
	default:
		return "JetBrainsMono Nerd Font, JetBrains Mono, " + theme.MonoFace
	}
}
