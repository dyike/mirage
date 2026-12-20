//go:build ios

package app

import (
	"fmt"
	"strings"
	"sync"

	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/mirage/internal/inputtrace"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// Keel v0.3.6's GioView implements UIKeyInput, which cannot compose Chinese
// text. Let UIKit's UITextView own the input method and forward only committed
// text to GioView's existing insertText: callback. No native text is logged.
// The native view holds only the current composition, not the field's contents.
var iosInputViews sync.Map // native UITextView -> *iosInputView; UIKit thread only

type iosInputView struct {
	owner, editor     objc.ID
	language          string
	lastMode          objc.ID
	switchingLanguage bool
	resetting         bool
	keyboardShown     bool
	keyboardOpening   bool
	wantsKeyboard     bool
	resigning         bool
	restoring         bool
	presentation      keyboardPresentation
	compText          string
	compCaret         int
	composing         bool
}

type iosInputRect struct{ X, Y, W, H float64 }

func (v *iosInputView) traceKeyboard(event string) {
	if !inputtrace.KeyboardEnabled {
		return
	}
	inputtrace.Keyboard("native %s editor=%x wants=%v shown=%v opening=%v focused=%v ready=%v restoring=%v pending=%v requested=%v tries=%d waits=%d", event, uintptr(v.editor), v.wantsKeyboard, v.keyboardShown, v.keyboardOpening,
		byte(v.editor.Send(iosInputSel("isFirstResponder"))) != 0, v.keyboardWindowReady(), v.restoring,
		v.presentation.pending, v.presentation.requested, v.presentation.tries, v.presentation.waits)
}

func iosInputSel(name string) objc.SEL { return objc.RegisterName(name) }

func iosInputString(text string) objc.ID {
	b := append([]byte(text), 0)
	return objc.ID(objc.GetClass("NSString")).Send(iosInputSel("stringWithUTF8String:"), &b[0])
}

func iosInputGoString(text objc.ID) string {
	if text == 0 {
		return ""
	}
	return objc.Send[string](text, iosInputSel("UTF8String"))
}

// UIKit switches from single characters to larger ranges during a sustained
// Backspace. If that range reaches the start of the hidden editor, it stops
// repeating, even though the remote cursor can still move left. Leave spare
// boundaries before the seven UTF-16 units requested by iPadOS. The editor
// keeps this prefix intact while deleteBackward forwards each tap to Gio.
const iosInputSentinel = "\u2060 \u2060 \u2060 \u2060 \u2060 \u2060 \u2060 \u2060"

func (v *iosInputView) setComposition(text string, caret int, active bool) {
	if !active || text == "" {
		text, caret, active = "", 0, false
	}
	if v.compText == text && v.compCaret == caret && v.composing == active {
		return
	}
	v.compText, v.compCaret, v.composing = text, caret, active
	reportNativeComposition(text, caret, active)
}

func (v *iosInputView) clearComposition() {
	v.setComposition("", 0, false)
}

func (v *iosInputView) syncComposition() {
	if v.resetting {
		return
	}
	hasMarked := v.editor.Send(iosInputSel("markedTextRange")) != 0
	if !hasMarked {
		v.clearComposition()
		return
	}
	raw := iosInputGoString(v.editor.Send(iosInputSel("text")))
	var utf16End uintptr
	if sel := v.editor.Send(iosInputSel("selectedTextRange")); sel != 0 {
		docStart := v.editor.Send(iosInputSel("beginningOfDocument"))
		selEnd := sel.Send(iosInputSel("end"))
		if docStart != 0 && selEnd != 0 {
			if offset := int(v.editor.Send(iosInputSel("offsetFromPosition:toPosition:"), docStart, selEnd)); offset > 0 {
				utf16End = uintptr(offset)
			}
		}
	}
	text, caret, active := nativeCompositionFromBuffer(raw, iosInputSentinel, utf16End, 0, true)
	v.setComposition(text, caret, active)
}

func (v *iosInputView) reset() {
	v.clearComposition()
	v.resetting = true
	v.editor.Send(iosInputSel("setText:"), iosInputString(iosInputSentinel))
	end := v.editor.Send(iosInputSel("endOfDocument"))
	r := v.editor.Send(iosInputSel("textRangeFromPosition:toPosition:"), end, end)
	v.editor.Send(iosInputSel("setSelectedTextRange:"), r)
	v.resetting = false
}

func (v *iosInputView) commit() {
	if v.resetting {
		return
	}
	if v.editor.Send(iosInputSel("markedTextRange")) != 0 {
		v.syncComposition()
		return // Pinyin belongs to the IME until the user confirms a candidate.
	}
	v.clearComposition()
	text := v.editor.Send(iosInputSel("text"))
	prefix := iosInputString(iosInputSentinel)
	if byte(text.Send(iosInputSel("hasPrefix:"), prefix)) != 0 {
		text = text.Send(iosInputSel("substringFromIndex:"), prefix.Send(iosInputSel("length")))
	}
	if text.Send(iosInputSel("length")) == 0 {
		return
	}
	// Clear before calling Go: the callback can synchronously change focus.
	text.Send(iosInputSel("retain"))
	v.reset()
	v.owner.Send(iosInputSel("insertText:"), text)
	text.Send(iosInputSel("release"))
}

// UIKit software commands are complete taps, unlike physical key presses.
// Keel's onKeyCommand emits only Press, leaving Backspace held on VNC servers.
func (v *iosInputView) command(selector objc.SEL, name key.Name) {
	if byte(v.owner.Send(iosInputSel("respondsToSelector:"), iosInputSel("handle"))) != 0 {
		if iosInjectEvent(v.owner, key.Event{Name: name, State: key.Press}) {
			iosInjectEvent(v.owner, key.Event{Name: name, State: key.Release})
			return
		}
	}
	v.owner.Send(selector)
}

func iosInputState(editor objc.ID) *iosInputView {
	if v, ok := iosInputViews.Load(editor); ok {
		return v.(*iosInputView)
	}
	return nil
}

// Returns true when an already-active remote responder needs no composition
// reset. First responder status alone does not mean the keyboard is visible.
func (v *iosInputView) preserveOnShow(alreadyFirstResponder bool) bool {
	capture := iosRemoteKeyboard.Load()
	hardwareFocus := capture != nil && capture.isActive()
	if remoteSoftwareKeyboard.preserveComposition(alreadyFirstResponder, hardwareFocus) {
		return true
	}
	v.reset()
	return false
}

func (v *iosInputView) cancelKeyboardRecovery() {
	v.presentation.cancel()
	v.restoring = false
	objc.ID(objc.GetClass("NSObject")).Send(iosInputSel("cancelPreviousPerformRequestsWithTarget:selector:object:"),
		v.editor, iosInputSel("mirageRetryKeyboard"), objc.ID(0))
	objc.ID(objc.GetClass("NSObject")).Send(iosInputSel("cancelPreviousPerformRequestsWithTarget:selector:object:"),
		v.editor, iosInputSel("mirageRestoreKeyboard"), objc.ID(0))
}

// Presentation recovery applies to every text field. The remote policy only
// controls composition retention and input language, not UIKit focus recovery.
func (v *iosInputView) scheduleKeyboardRecovery() {
	v.traceKeyboard("schedule")
	if !v.wantsKeyboard || !v.presentation.request(v.keyboardShown) {
		return
	}
	v.editor.Send(iosInputSel("performSelector:withObject:afterDelay:"), iosInputSel("mirageRetryKeyboard"), objc.ID(0), float64(.35))
}

func (v *iosInputView) retryKeyboard() {
	ready := v.keyboardWindowReady()
	focused := byte(v.editor.Send(iosInputSel("isFirstResponder"))) != 0
	composing := v.editor.Send(iosInputSel("markedTextRange")) != 0
	action, again := v.presentation.retry(v.wantsKeyboard, v.keyboardShown, ready, focused, composing, v.keyboardOpening)
	v.traceKeyboard("retry")
	inputtrace.Keyboard("native retry action=%d again=%v composing=%v", action, again, composing)
	switch action {
	case keyboardRecoveryFocus:
		v.editor.Send(iosInputSel("becomeFirstResponder"))
	case keyboardRecoveryReload:
		v.editor.Send(iosInputSel("reloadInputViews"))
	case keyboardRecoveryRestart:
		// A responder may remain active after iPadOS dismissed its input
		// view. Recreate that session only when no Pinyin is being composed.
		v.editor.Send(iosInputSel("resignFirstResponder"))
		// UIKit must finish the dismissal transaction before reopening.
		// Resigning and becoming in the same call can leave the input hidden.
		v.restoring = true
		v.editor.Send(iosInputSel("performSelector:withObject:afterDelay:"), iosInputSel("mirageRestoreKeyboard"), objc.ID(0), float64(.05))
	}
	if again && v.presentation.pending {
		v.editor.Send(iosInputSel("performSelector:withObject:afterDelay:"), iosInputSel("mirageRetryKeyboard"), objc.ID(0), float64(.35))
	}
}

func (v *iosInputView) keyboardWindowReady() bool {
	window := v.editor.Send(iosInputSel("window"))
	application := objc.ID(objc.GetClass("UIApplication")).Send(iosInputSel("sharedApplication"))
	return window != 0 && byte(window.Send(iosInputSel("isKeyWindow"))) != 0 && application.Send(iosInputSel("applicationState")) == 0
}

func isActiveInputMode(target objc.ID) bool {
	if target == 0 {
		return false
	}
	modes := objc.ID(objc.GetClass("UITextInputMode")).Send(iosInputSel("activeInputModes"))
	for i, count := uintptr(0), uintptr(modes.Send(iosInputSel("count"))); i < count; i++ {
		if modes.Send(iosInputSel("objectAtIndex:"), i) == target {
			return true
		}
	}
	return false
}

func (v *iosInputView) rememberInputMode(self, note objc.ID) {
	if v.switchingLanguage {
		return
	}
	mode := self.SendSuper(iosInputSel("textInputMode"))
	if mode == 0 && note != 0 {
		obj := note.Send(iosInputSel("object"))
		if obj != 0 && byte(obj.Send(iosInputSel("respondsToSelector:"), iosInputSel("primaryLanguage"))) != 0 {
			mode = obj
		}
	}
	if mode == 0 {
		return
	}
	lang := mode.Send(iosInputSel("primaryLanguage"))
	if lang == 0 {
		return
	}
	name := objc.Send[string](lang, iosInputSel("UTF8String"))
	if name == "" || name == "dictation" || name == "emoji" {
		return
	}
	v.language = name
	v.lastMode = mode
}

// UIResponder's public textInputMode override selects the initial keyboard;
// UIKit still lets the user switch languages while this responder is active.
// Once the user switches languages (e.g. to Chinese), remember that mode across
// keyboard hide/show cycles instead of forcing English back.
// Keep UIKeyboardTypeDefault so Chinese composition is never ASCII-restricted.
func preferredEnglishInputMode() objc.ID { return preferredInputMode("en") }
func preferredInputMode(prefix string) objc.ID {
	modes := objc.ID(objc.GetClass("UITextInputMode")).Send(iosInputSel("activeInputModes"))
	for i, count := uintptr(0), uintptr(modes.Send(iosInputSel("count"))); i < count; i++ {
		mode := modes.Send(iosInputSel("objectAtIndex:"), i)
		language := mode.Send(iosInputSel("primaryLanguage"))
		if language == 0 {
			continue
		}
		name := objc.Send[string](language, iosInputSel("UTF8String"))
		if name == prefix || strings.HasPrefix(name, prefix+"-") {
			return mode
		}
	}
	return 0 // English isn't installed: respect the available system keyboards.
}

func init() {
	gio := objc.GetClass("GioView")
	if gio == 0 {
		panic("mirage: Keel iOS text input view is unavailable")
	}
	methods := []objc.MethodDef{
		{Cmd: iosInputSel("resignFirstResponder"), Fn: func(self objc.ID, cmd objc.SEL) bool {
			v := iosInputState(self)
			if v == nil {
				return byte(self.SendSuper(cmd)) != 0
			}
			// UIKit may ask the parent to become first responder while this
			// editor resigns. The parent's override is our keyboard-show entry
			// point, so accepting that fallback would reopen a closing session.
			previous := v.resigning
			v.resigning = true
			defer func() { v.resigning = previous }()
			v.rememberInputMode(self, 0)
			v.clearComposition()
			return byte(self.SendSuper(cmd)) != 0
		}},
		{Cmd: iosInputSel("insertText:"), Fn: func(self objc.ID, cmd objc.SEL, text objc.ID) {
			// Ordinary typing is already committed. Forward it without
			// inserting into UITextView and resetting its text/selection on
			// every character. Marked text still follows UIKit's IME path.
			if v := iosInputState(self); v != nil && !v.resetting && self.Send(iosInputSel("markedTextRange")) == 0 {
				v.owner.Send(cmd, text)
				return
			}
			self.SendSuper(cmd, text)
		}},
		{Cmd: iosInputSel("textInputMode"), Fn: func(self objc.ID, cmd objc.SEL) objc.ID {
			if remoteSoftwareKeyboard.active.Load() {
				if v := iosInputState(self); v != nil {
					if v.lastMode != 0 && isActiveInputMode(v.lastMode) {
						return v.lastMode
					}
					if v.language != "" {
						if mode := preferredInputMode(v.language); mode != 0 {
							return mode
						}
					}
				}
				if mode := preferredInputMode("en"); mode != 0 {
					return mode
				}
			}
			return self.SendSuper(cmd)
		}},
		{Cmd: iosInputSel("mirageInputModeChanged:"), Fn: func(self objc.ID, _ objc.SEL, note objc.ID) {
			if v := iosInputState(self); v != nil && byte(self.Send(iosInputSel("isFirstResponder"))) != 0 {
				v.rememberInputMode(self, note)
			}
		}},
		{Cmd: iosInputSel("textViewDidChange:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) {
			if v := iosInputState(self); v != nil {
				v.commit()
			}
		}},
		{Cmd: iosInputSel("textViewDidChangeSelection:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) {
			if v := iosInputState(self); v != nil && !v.resetting && self.Send(iosInputSel("markedTextRange")) != 0 {
				v.syncComposition()
			}
		}},
		{Cmd: iosInputSel("unmarkText"), Fn: func(self objc.ID, cmd objc.SEL) {
			self.SendSuper(cmd)
			if v := iosInputState(self); v != nil {
				v.commit()
			}
		}},
		{Cmd: iosInputSel("deleteBackward"), Fn: func(self objc.ID, cmd objc.SEL) {
			if self.Send(iosInputSel("markedTextRange")) != 0 {
				self.SendSuper(cmd) // Backspace edits the unconfirmed Pinyin first.
			} else if v := iosInputState(self); v != nil {
				v.command(cmd, key.NameDeleteBackward)
			}
		}},
		{Cmd: iosInputSel("keyCommands"), Fn: func(self objc.ID, cmd objc.SEL) objc.ID {
			if capture := iosRemoteKeyboard.Load(); capture != nil && capture.isActive() {
				return 0 // raw key presses include both arrow down and arrow up
			}
			if v := iosInputState(self); v != nil {
				return v.owner.Send(cmd)
			}
			return 0
		}},
		{Cmd: iosInputSel("dealloc"), Fn: func(self objc.ID, cmd objc.SEL) {
			if v := iosInputState(self); v != nil {
				v.clearComposition()
			}
			objc.ID(objc.GetClass("NSNotificationCenter")).Send(iosInputSel("defaultCenter")).Send(iosInputSel("removeObserver:"), self)
			iosInputViews.Delete(self)
			self.SendSuper(cmd)
		}},
		{Cmd: iosInputSel("mirageRetryKeyboard"), Fn: func(self objc.ID, _ objc.SEL) {
			if v := iosInputState(self); v != nil {
				v.retryKeyboard()
			}
		}},
		{Cmd: iosInputSel("mirageRestoreKeyboard"), Fn: func(self objc.ID, _ objc.SEL) {
			if v := iosInputState(self); v != nil && v.restoring {
				v.traceKeyboard("restore")
				v.restoring = false
				if v.wantsKeyboard && !v.keyboardShown && v.keyboardWindowReady() {
					self.Send(iosInputSel("becomeFirstResponder"))
				}
			}
		}},
		{Cmd: iosInputSel("mirageKeyboardShown:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) {
			if v := iosInputState(self); v != nil && byte(self.Send(iosInputSel("isFirstResponder"))) != 0 {
				v.traceKeyboard("did-show")
				v.keyboardOpening = false
				v.keyboardShown = true
				v.cancelKeyboardRecovery()
			}
		}},
		{Cmd: iosInputSel("mirageKeyboardOpening:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) {
			if v := iosInputState(self); v != nil && v.wantsKeyboard {
				v.traceKeyboard("will-show")
				v.keyboardOpening = true
			}
		}},
		{Cmd: iosInputSel("mirageKeyboardClosing:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) {
			if v := iosInputState(self); v != nil {
				v.traceKeyboard("will-hide")
				v.keyboardOpening = false
			}
		}},
		{Cmd: iosInputSel("mirageKeyboardHidden:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) {
			if v := iosInputState(self); v != nil {
				v.traceKeyboard("did-hide")
				v.keyboardOpening = false
				v.keyboardShown = false
			}
		}},
		{Cmd: iosInputSel("mirageKeyboardSuspended:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) {
			if v := iosInputState(self); v != nil {
				v.traceKeyboard("suspend")
				v.keyboardOpening = false
				v.keyboardShown = false
				v.cancelKeyboardRecovery()
			}
		}},
		{Cmd: iosInputSel("mirageKeyboardWindowReady:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) {
			if v := iosInputState(self); v != nil {
				v.traceKeyboard("window-ready")
				v.scheduleKeyboardRecovery()
			}
		}},
	}
	for selector, name := range map[string]key.Name{
		"onUpArrow": key.NameUpArrow, "onDownArrow": key.NameDownArrow,
		"onLeftArrow": key.NameLeftArrow, "onRightArrow": key.NameRightArrow,
	} {
		methods = append(methods, objc.MethodDef{Cmd: iosInputSel(selector), Fn: func(self objc.ID, cmd objc.SEL) {
			if v := iosInputState(self); v != nil {
				v.command(cmd, name)
			}
		}})
	}
	class, err := objc.RegisterClass("MirageTextInput", objc.GetClass("UITextView"), []*objc.Protocol{objc.GetProtocol("UITextViewDelegate")}, nil, methods)
	if err != nil {
		panic(fmt.Errorf("mirage: register iOS text input: %w", err))
	}
	iosInstallHardwareKeys(class)
	var getAssociated func(objc.ID, uintptr) objc.ID
	var setAssociated func(objc.ID, uintptr, objc.ID, uintptr)
	var addMethod func(objc.Class, objc.SEL, objc.IMP, string) bool
	purego.RegisterLibFunc(&getAssociated, purego.RTLD_DEFAULT, "objc_getAssociatedObject")
	purego.RegisterLibFunc(&setAssociated, purego.RTLD_DEFAULT, "objc_setAssociatedObject")
	purego.RegisterLibFunc(&addMethod, purego.RTLD_DEFAULT, "class_addMethod")
	association := uintptr(iosInputSel("mirageCompositionInput"))
	lookup := func(owner objc.ID) *iosInputView {
		return iosInputState(getAssociated(owner, association))
	}
	show := objc.NewIMP(func(owner objc.ID, _ objc.SEL) bool {
		v := lookup(owner)
		if v != nil && v.resigning {
			v.traceKeyboard("reject-parent-fallback-during-resign")
			return false
		}
		if v == nil {
			editor := objc.ID(class).Send(iosInputSel("new"))
			v = &iosInputView{owner: owner, editor: editor}
			iosInputViews.Store(editor, v)
			center := objc.ID(objc.GetClass("NSNotificationCenter")).Send(iosInputSel("defaultCenter"))
			for _, notice := range []struct{ name, selector string }{
				{"UIKeyboardWillShowNotification", "mirageKeyboardOpening:"},
				{"UIKeyboardWillHideNotification", "mirageKeyboardClosing:"},
				{"UIKeyboardDidShowNotification", "mirageKeyboardShown:"},
				{"UIKeyboardDidHideNotification", "mirageKeyboardHidden:"},
				{"UIWindowDidBecomeKeyNotification", "mirageKeyboardWindowReady:"},
				{"UIApplicationDidBecomeActiveNotification", "mirageKeyboardWindowReady:"},
				{"UIApplicationWillResignActiveNotification", "mirageKeyboardSuspended:"},
				{"UITextInputCurrentInputModeDidChangeNotification", "mirageInputModeChanged:"},
			} {
				center.Send(iosInputSel("addObserver:selector:name:object:"), editor, iosInputSel(notice.selector), iosInputString(notice.name), objc.ID(0))
			}
			editor.Send(iosInputSel("setFrame:"), iosInputRect{W: 1, H: 1})
			editor.Send(iosInputSel("setClipsToBounds:"), true)
			clear := objc.ID(objc.GetClass("UIColor")).Send(iosInputSel("clearColor"))
			editor.Send(iosInputSel("setBackgroundColor:"), clear)
			editor.Send(iosInputSel("setTextColor:"), clear)
			editor.Send(iosInputSel("setTintColor:"), clear)
			editor.Send(iosInputSel("setAccessibilityElementsHidden:"), true)
			editor.Send(iosInputSel("setAutocorrectionType:"), uintptr(1)) // UITextAutocorrectionTypeNo
			editor.Send(iosInputSel("setSpellCheckingType:"), uintptr(1))
			editor.Send(iosInputSel("setAutocapitalizationType:"), uintptr(0))
			editor.Send(iosInputSel("setSmartQuotesType:"), uintptr(1))
			editor.Send(iosInputSel("setSmartDashesType:"), uintptr(1))
			editor.Send(iosInputSel("setDelegate:"), editor)
			owner.Send(iosInputSel("addSubview:"), editor)
			setAssociated(owner, association, editor, 1) // OBJC_ASSOCIATION_RETAIN_NONATOMIC
			editor.Send(iosInputSel("release"))
		}
		// Focus may have moved to another Gio field while UIKit's responder
		// stayed the same. Clear configuration-field composition, but not
		// Pinyin being composed while the remote keyboard regains focus.
		v.traceKeyboard("show-request")
		v.preserveOnShow(byte(v.editor.Send(iosInputSel("isFirstResponder"))) != 0)
		v.wantsKeyboard = true
		ok := byte(v.editor.Send(iosInputSel("becomeFirstResponder"))) != 0
		inputtrace.Keyboard("native becomeFirstResponder accepted=%v", ok)
		v.scheduleKeyboardRecovery()
		return ok
	})
	hide := objc.NewIMP(func(owner objc.ID, _ objc.SEL) bool {
		v := lookup(owner)
		if v == nil {
			return true
		}
		v.wantsKeyboard = false
		v.traceKeyboard("hide-request")
		v.keyboardOpening = false
		v.keyboardShown = false
		v.cancelKeyboardRecovery()
		v.resetting = true
		ok := byte(v.editor.Send(iosInputSel("resignFirstResponder"))) != 0
		v.reset()
		return ok
	})
	// Keep UIView's real isFirstResponder implementation: native focus belongs
	// to the editor, and must not also be reported as belonging to its parent.
	for _, method := range []struct {
		name string
		imp  objc.IMP
	}{{"becomeFirstResponder", show}, {"resignFirstResponder", hide}} {
		if !addMethod(gio, iosInputSel(method.name), method.imp, "B@:") {
			panic("mirage: incompatible Keel iOS responder: " + method.name)
		}
	}
}
