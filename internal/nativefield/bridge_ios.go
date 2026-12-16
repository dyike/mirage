//go:build ios

package nativefield

import (
	"encoding/json"
	"log"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

type iosRect struct{ X, Y, W, H float64 }
type iosInsets struct{ Top, Left, Bottom, Right float64 }
type iosControl struct {
	view           objc.ID
	spec           field
	requestedFocus bool
}

var iosControls = map[int]*iosControl{} // UIKit main thread only
var iosDelegate objc.ID
var iosDismissTap objc.ID
var iosLayoutBlock objc.Block
var iosDismissBlock objc.Block
var iosPending struct {
	sync.Mutex
	fields    []field
	scheduled bool
}

func sel(s string) objc.SEL { return objc.RegisterName(s) }
func cls(s string) objc.ID  { return objc.ID(objc.GetClass(s)) }
func ns(s string) objc.ID   { return cls("NSString").Send(sel("stringWithUTF8String:"), s) }

type iosDispatcher struct {
	dispatch func(uintptr, objc.Block)
	queue    uintptr
}

var loadIOSFields = sync.OnceValues(func() (*iosDispatcher, error) {
	lib, err := purego.Dlopen("/usr/lib/system/libdispatch.dylib", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil, err
	}
	queue, err := purego.Dlsym(lib, "_dispatch_main_q")
	if err != nil {
		return nil, err
	}
	var dispatch func(uintptr, objc.Block)
	purego.RegisterLibFunc(&dispatch, lib, "dispatch_async")
	methods := []objc.MethodDef{
		{Cmd: sel("dismissFields:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) {
			iosDismissAll()
		}},
		{Cmd: sel("gestureRecognizer:shouldReceiveTouch:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID, touch objc.ID) bool {
			view := touch.Send(sel("view"))
			active := false
			for _, c := range iosControls {
				if view == c.view || objc.Send[bool](view, sel("isDescendantOfView:"), c.view) {
					return false
				}
				active = active || objc.Send[bool](c.view, sel("isFirstResponder"))
			}
			if !active {
				if host := iosHost(); host != 0 {
					active = iosHasFirstResponder(host)
				}
			}
			return active
		}},
		{Cmd: sel("changed:"), Fn: func(_ objc.ID, _ objc.SEL, v objc.ID) { iosEdited(v, false) }},
		{Cmd: sel("textViewDidChange:"), Fn: func(_ objc.ID, _ objc.SEL, v objc.ID) { iosEdited(v, false) }},
		{Cmd: sel("textFieldShouldReturn:"), Fn: func(_ objc.ID, _ objc.SEL, v objc.ID) bool {
			iosEdited(v, true)
			v.Send(sel("resignFirstResponder"))
			return false
		}},
	}
	for _, name := range []string{"textFieldDidBeginEditing:", "textViewDidBeginEditing:", "textFieldDidEndEditing:", "textViewDidEndEditing:"} {
		active := name == "textFieldDidBeginEditing:" || name == "textViewDidBeginEditing:"
		methods = append(methods, objc.MethodDef{Cmd: sel(name), Fn: func(_ objc.ID, _ objc.SEL, v objc.ID) {
			for token, c := range iosControls {
				if c.view == v {
					c.style(active)
					focusChanged(token, active)
					break
				}
			}
		}})
	}
	class, err := objc.RegisterClass("MirageNativeFieldDelegate", objc.GetClass("NSObject"), []*objc.Protocol{objc.GetProtocol("UITextFieldDelegate"), objc.GetProtocol("UITextViewDelegate"), objc.GetProtocol("UIGestureRecognizerDelegate")}, nil, methods)
	if err != nil {
		return nil, err
	}
	iosDelegate = objc.ID(class).Send(sel("new"))
	iosDismissTap = cls("UITapGestureRecognizer").Send(sel("alloc")).Send(sel("initWithTarget:action:"), iosDelegate, sel("dismissFields:"))
	iosDismissTap.Send(sel("setCancelsTouchesInView:"), false)
	iosDismissTap.Send(sel("setDelegate:"), iosDelegate)
	// Retained for the process lifetime; dispatch copies it for each invocation.
	iosLayoutBlock = objc.NewBlock(func(_ objc.Block) {
		iosPending.Lock()
		snapshot := iosPending.fields
		iosPending.scheduled = false
		iosPending.Unlock()
		pool := cls("NSAutoreleasePool").Send(sel("new"))
		defer pool.Send(sel("drain"))
		iosApply(snapshot)
	})
	iosDismissBlock = objc.NewBlock(func(_ objc.Block) {
		pool := cls("NSAutoreleasePool").Send(sel("new"))
		defer pool.Send(sel("drain"))
		iosDismissAll()
	})
	return &iosDispatcher{dispatch, queue}, nil
})

func iosHasFirstResponder(view objc.ID) bool {
	if view == 0 {
		return false
	}
	if objc.Send[bool](view, sel("isFirstResponder")) {
		return true
	}
	children := view.Send(sel("subviews"))
	n := objc.Send[uintptr](children, sel("count"))
	for i := uintptr(0); i < n; i++ {
		if iosHasFirstResponder(children.Send(sel("objectAtIndex:"), i)) {
			return true
		}
	}
	return false
}

func iosDismissAll() {
	for _, c := range iosControls {
		if objc.Send[bool](c.view, sel("isFirstResponder")) {
			c.view.Send(sel("resignFirstResponder"))
		}
	}
	if host := iosHost(); host != 0 {
		host.Send(sel("endEditing:"), true)
	}
	focusChanged(0, false)
}

func dismissPlatform() {
	bridge, err := loadIOSFields()
	if err != nil {
		return
	}
	bridge.dispatch(bridge.queue, iosDismissBlock)
}

func present(data []byte) {
	var snapshot []field
	if json.Unmarshal(data, &snapshot) != nil {
		return
	}
	bridge, err := loadIOSFields()
	if err != nil {
		log.Printf("native fields: %v", err)
		return
	}
	iosPending.Lock()
	iosPending.fields = snapshot
	scheduled := iosPending.scheduled
	iosPending.scheduled = true
	iosPending.Unlock()
	if !scheduled {
		bridge.dispatch(bridge.queue, iosLayoutBlock)
	}
}

func iosEdited(view objc.ID, submit bool) {
	for token, c := range iosControls {
		if c.view == view {
			data := view.Send(sel("text")).Send(sel("dataUsingEncoding:"), uintptr(4))
			length := objc.Send[uintptr](data, sel("length"))
			var text string
			if length > 0 {
				p := uintptr(data.Send(sel("bytes")))
				if p != 0 {
					text = string(unsafe.Slice((*byte)(unsafe.Pointer(p)), int(length)))
				}
			}
			edited(token, text, submit)
			return
		}
	}
}

func iosFindView(root objc.ID) objc.ID {
	if objc.Send[bool](root, sel("isKindOfClass:"), objc.GetClass("GioView")) {
		return root
	}
	children := root.Send(sel("subviews"))
	n := objc.Send[uintptr](children, sel("count"))
	for i := uintptr(0); i < n; i++ {
		if found := iosFindView(children.Send(sel("objectAtIndex:"), i)); found != 0 {
			return found
		}
	}
	return 0
}
func iosHost() objc.ID {
	scenes := cls("UIApplication").Send(sel("sharedApplication")).Send(sel("connectedScenes")).Send(sel("allObjects"))
	for i, n := uintptr(0), objc.Send[uintptr](scenes, sel("count")); i < n; i++ {
		scene := scenes.Send(sel("objectAtIndex:"), i)
		if !objc.Send[bool](scene, sel("isKindOfClass:"), objc.GetClass("UIWindowScene")) {
			continue
		}
		windows := scene.Send(sel("windows"))
		for j, m := uintptr(0), objc.Send[uintptr](windows, sel("count")); j < m; j++ {
			w := windows.Send(sel("objectAtIndex:"), j)
			if objc.Send[bool](w, sel("isKeyWindow")) {
				return iosFindView(w)
			}
		}
	}
	return 0
}
func (c *iosControl) style(active bool) {
	ink, paper := cls("UIColor").Send(sel("clearColor")), cls("UIColor").Send(sel("clearColor"))
	// Keep populated fields native even when unfocused. Switching between
	// Gio and UIKit text on focus changes the font metrics and visibly jumps.
	if nativeFieldShowsText(active, objc.Send[bool](c.view, sel("hasText"))) {
		ink = cls("UIColor").Send(sel("colorWithRed:green:blue:alpha:"), float64(0x1A)/255, float64(0x1B)/255, float64(0x1E)/255, float64(1))
		paper = cls("UIColor").Send(sel("whiteColor"))
		if c.spec.Dark {
			ink = cls("UIColor").Send(sel("colorWithRed:green:blue:alpha:"), float64(0xF5)/255, float64(0xF6)/255, float64(0xF8)/255, float64(1))
			paper = cls("UIColor").Send(sel("colorWithRed:green:blue:alpha:"), float64(0x1C)/255, float64(0x1E)/255, float64(0x24)/255, float64(1))
		}
		if c.spec.Transparent {
			paper = cls("UIColor").Send(sel("clearColor"))
		} else if bg := c.spec.Background; bg.A > 0 {
			paper = cls("UIColor").Send(sel("colorWithRed:green:blue:alpha:"), float64(bg.R)/255, float64(bg.G)/255, float64(bg.B)/255, float64(bg.A)/255)
		}
	}
	c.view.Send(sel("setTextColor:"), ink)
	c.view.Send(sel("setBackgroundColor:"), paper)
}
func iosApply(snapshot []field) {
	host := iosHost()
	if host == 0 {
		return
	}
	if iosDismissTap.Send(sel("view")) != host {
		host.Send(sel("addGestureRecognizer:"), iosDismissTap)
	}
	scale := objc.Send[float64](host, sel("contentScaleFactor"))
	if scale <= 0 {
		scale = 1
	}
	keep := map[int]bool{}
	for _, s := range snapshot {
		keep[s.Token] = true
		c := iosControls[s.Token]
		if c == nil {
			name := "UITextField"
			if s.Multiline {
				name = "UITextView"
			}
			v := cls(name).Send(sel("alloc")).Send(sel("initWithFrame:"), iosRect{})
			c = &iosControl{view: v, spec: s}
			iosControls[s.Token] = c
			font := cls("UIFont").Send(sel("systemFontOfSize:"), float64(s.Size))
			if s.Mono {
				font = cls("UIFont").Send(sel("monospacedSystemFontOfSize:weight:"), float64(s.Size), float64(0))
			}
			v.Send(sel("setFont:"), font)
			v.Send(sel("setText:"), ns(s.Text))
			v.Send(sel("setDelegate:"), iosDelegate)
			if s.Multiline {
				v.Send(sel("textContainer")).Send(sel("setLineFragmentPadding:"), float64(0))
				p := float64(s.Padding)
				v.Send(sel("setTextContainerInset:"), iosInsets{p, p, p, p})
			} else {
				v.Send(sel("setContentVerticalAlignment:"), int64(0)) // center in both states
				v.Send(sel("setSecureTextEntry:"), s.Password)
				padding := cls("UIView").Send(sel("alloc")).Send(sel("initWithFrame:"), iosRect{W: float64(s.Padding), H: 1})
				v.Send(sel("setLeftView:"), padding)
				padding.Send(sel("release"))
				v.Send(sel("setLeftViewMode:"), int64(3))
				v.Send(sel("setReturnKeyType:"), int64(9))
				v.Send(sel("addTarget:action:forControlEvents:"), iosDelegate, sel("changed:"), uintptr(1<<17))
			}
			v.Send(sel("setAccessibilityLabel:"), ns(s.Label))
			v.Send(sel("setAccessibilityHint:"), ns(s.Hint))
			c.style(false)
		}
		c.spec = s
		c.view.Send(sel("setFrame:"), iosRect{float64(s.X) / scale, float64(s.Y) / scale, float64(s.W) / scale, float64(s.H) / scale})
		if c.view.Send(sel("superview")) != host {
			host.Send(sel("addSubview:"), c.view)
		}
		focused := objc.Send[bool](c.view, sel("isFirstResponder"))
		if !focused {
			c.view.Send(sel("setText:"), ns(s.Text))
		}
		c.style(focused)
		if s.Focus && !c.requestedFocus && !focused {
			c.view.Send(sel("becomeFirstResponder"))
		}
		c.requestedFocus = s.Focus
	}
	for token, c := range iosControls {
		if !keep[token] {
			c.view.Send(sel("resignFirstResponder"))
			c.view.Send(sel("setDelegate:"), objc.ID(0))
			c.view.Send(sel("removeFromSuperview"))
			c.view.Send(sel("release"))
			delete(iosControls, token)
		}
	}
}
