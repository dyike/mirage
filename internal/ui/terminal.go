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
	mclip "github.com/dyike/mirage/pkg/clip"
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
	readClipboard                     func() ([]mclip.Content, error)
	auxiliaryMods                     uv.KeyMod
	lockedMods                        uv.KeyMod
	modLastTap                        map[uv.KeyMod]time.Time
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
	menuAtCursor                      bool
	pasteOnly                         bool // long press on blank space for pasting
	menuAtEnd                         bool // the trailing selection handle was dragged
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
	pressedImage                      string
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
	fontSize := t.fontSize()
	t.measureGrid(gtx, fontSize)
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
			t.selectAll()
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
			if ev.Focus && !t.focused {
				t.caretEpoch = gtx.Now
				// Wayland also gates hardware-keyboard IMEs on text input.
				// Leave the terminal's on-screen keyboard controls unchanged.
				if runtime.GOOS == "linux" && t.session.a != nil && t.session.a.desktop {
					gtx.Execute(key.SoftKeyboardCmd{Show: true})
				}
			}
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
			// iPad's system keyboard can insert a whole clipboard as one edit.
			// Leave individual Return events and composition ranges alone.
			if t.session.a != nil && !t.session.a.desktop && !t.ime.composing && len(t.ime.text) == 0 &&
				len(ev.Text) > 1 && strings.ContainsAny(ev.Text, pasteLineBreaks) {
				t.acceptPaste([]byte(ev.Text))
				continue
			}
			t.ime.edit(ev)
		case key.CompositionEvent:
			t.ime.composing = ev.Start >= 0 && ev.End > ev.Start
		case key.SelectionEvent:
			t.ime.selection = key.Range(ev)
		case key.Event:
			if ev.State != key.Press {
				continue
			}
			localCommand := ev.Modifiers.Contain(key.ModCommand) || ev.Modifiers.Contain(key.ModSuper)
			if t.ime.composing && !localCommand {
				continue
			}
			t.flushIME()
			if len(t.ime.text) > 0 {
				continue
			} // Keep control keys behind an unsent IME commit.
			t.caretEpoch = time.Time{}
			if localCommand || ev.Modifiers.Contain(key.ModCtrl|key.ModShift) {
				if ev.Name == "A" {
					t.selectAll()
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
			if ev.Name == key.NameInsert {
				if ev.Modifiers == key.ModShift {
					t.paste = true
					continue
				}
				if ev.Modifiers == key.ModCtrl {
					t.copySelected = true
					continue
				}
			}
			if localCommand {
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
		t.requestNativePaste()
		gtx.Execute(key.FocusCmd{Tag: t})
	}
	oldColumns, oldRows, oldScroll, oldAlt := t.frame.Columns, t.frame.Rows, t.frame.Scroll, t.frame.Alt
	// Freeze the displayed snapshot while a selection is active so live server
	// output (spinners, logs, streaming agents) never wipes out long-press copy.
	freezeSelection := t.selected && !t.pasteOnly && len(t.frame.Cells) > 0 && oldColumns == cols && oldRows == rows && oldScroll == t.scroll
	changed := false
	if !freezeSelection {
		oldCursor, visible := t.frame.Cursor, t.frame.CursorVisible
		changed = t.terminal.SyncScreen(t.scroll, cols, rows, &t.frame)
		if t.selected && t.pasteOnly && oldCursor != t.frame.Cursor {
			gtx.Execute(op.InvalidateCmd{})
		}
		// The floating row is laid out before the terminal syncs its frame.
		if t.session != nil && t.session.a != nil && t.session.keyBarVisible() && t.session.overlayKeys() && (oldCursor.Y != t.frame.Cursor.Y || visible != t.frame.CursorVisible || oldRows != rows || oldScroll != t.frame.Scroll) {
			gtx.Execute(op.InvalidateCmd{})
		}
		t.scroll = t.frame.Scroll
		// A selection belongs to the displayed cells, never to resized/scrolled output.
		if oldColumns != cols || oldRows != rows || oldScroll != t.scroll || oldAlt != t.frame.Alt {
			t.selected = false
			t.selecting = false
		}
	}
	t.updateTouchSelection(gtx, cw, ch)
	t.paintTerminalRows(gtx, fontSize, t.palette())
	t.paintSelectionHandles(gtx, cw, ch)
	_, _, composing := t.activePreedit()
	if t.scroll == 0 && t.frame.CursorVisible && !composing {
		t.paintCursor(gtx, t.preferences())
	}
	t.layoutIME(gtx, cw, ch)
	if t.copyScreen || t.copySelected {
		if t.copyScreen || (t.selected && !t.pasteOnly) {
			lo, hi := 0, len(t.frame.Cells)-1
			if !t.copyScreen {
				lo, hi = min(t.anchor, t.caret), max(t.anchor, t.caret)
			}
			value := terminalSelectionLines(t.frame.Cells, cols, lo, hi, t.frame.Continued)
			gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(value))})
		}
		if t.copySelected {
			t.selected, t.selecting = false, false
			gtx.Execute(op.InvalidateCmd{})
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

func (t *terminalView) measureGrid(gtx core.C, fontSize int) {
	typeface := terminalTypeface(runtime.GOOS)
	mk := terminalMetricsKey{fontSize: fontSize, typeface: typeface, metric: gtx.Metric, shaper: theme.Material.Shaper}
	if !t.metricsValid || t.metricsKey != mk {
		t.cellW, t.cellH, t.cellBaseline = terminalGridMetrics(gtx, fontSize, typeface)
		t.metricsKey, t.metricsValid = mk, true
	}
}

func terminalTypeface(platform string) font.Typeface {
	switch platform {
	case "linux":
		return theme.SystemMonoFace()
	case "ios":
		return "Mirage Mono, " + theme.MonoFace
	case "android":
		return "Mirage Mono, Android System Monospace, Droid Sans Mono, Noto Sans Mono, Roboto Mono, Go Mono, Noto Sans CJK SC, Noto Sans SC, NotoSansSymbols-Regular-Subsetted, NotoSansSymbols-Regular, NotoSansSymbols2-Regular, NotoColorEmoji, " + theme.MonoFace
	default:
		return "Mirage Mono, JetBrainsMono Nerd Font, JetBrains Mono, " + theme.MonoFace
	}
}
