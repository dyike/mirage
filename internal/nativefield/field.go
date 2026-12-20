// Package nativefield places platform text controls over the form's laid-out
// fields. Gio remains responsible for the form, including validation and Save.
package nativefield

import (
	"image"
	"image/color"
	"reflect"
	"slices"
	"strings"
	"sync"

	gio "github.com/dyike/keel/gio/app"
	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/gio/op/clip"
	"github.com/dyike/keel/ui/core"
)

type Style struct {
	Label, Hint                     string
	Password, Multiline, Mono, Dark bool
	Disabled, Transparent           bool
	ScrollableForm                  bool // Let the form distinguish a swipe from a tap before editing.
	Size, Padding                   int
	Background                      color.NRGBA
}
type field struct {
	Style
	Token      int
	X, Y, W, H int
	Text       string
	Focus      bool
}
type binding struct {
	field  field
	value  *string
	submit func()
}

var fields struct {
	sync.Mutex
	win      *gio.Window
	next     int
	focused  int
	bindings map[string]binding
	previous []field
}

const prefix = "mirage-native-field/"

func Mark(g core.C, id string, value *string, style Style, focused bool, submit func()) {
	if !g.Enabled() {
		return
	}
	owner := reflect.ValueOf(core.CurrentWindow())
	if !owner.IsValid() || owner.Kind() != reflect.Pointer || owner.IsNil() {
		return
	}
	native := owner.Elem().FieldByName("win")
	if !native.IsValid() || native.Type() != reflect.TypeFor[*gio.Window]() || native.IsNil() {
		return
	}
	win := (*gio.Window)(native.UnsafePointer())
	fields.Lock()
	if fields.bindings == nil {
		fields.bindings = make(map[string]binding)
	}
	b := fields.bindings[id]
	if b.value != value {
		fields.next++
		b.field.Token = fields.next
	}
	b.value, b.submit = value, submit
	b.field.Style, b.field.Text, b.field.Focus = style, *value, focused
	fields.bindings[id] = b
	changed := fields.win != win
	fields.win = win
	fields.Unlock()
	if changed {
		win.ObserveSemantics(frame)
	}
	area := clip.Rect{Max: g.Constraints.Max}.Push(g.Ops)
	semantic.DescriptionOp(prefix + id).Add(g.Ops)
	area.Pop()
}

func frame(nodes []input.SemanticNode, size image.Point) {
	fields.Lock()
	defer fields.Unlock()
	var visible []field
	var visit func(input.SemanticNode, image.Rectangle)
	visit = func(n input.SemanticNode, viewport image.Rectangle) {
		if n.Desc.Disabled || n.Desc.Description == "el-inert" {
			return
		}
		if b := n.Desc.Bounds; !b.Empty() {
			viewport = viewport.Intersect(b)
		}
		if viewport.Empty() {
			return
		}
		if id, ok := strings.CutPrefix(n.Desc.Description, prefix); ok {
			if entry, found := fields.bindings[id]; found {
				f := entry.field
				f.X, f.Y, f.W, f.H = viewport.Min.X, viewport.Min.Y, viewport.Dx(), viewport.Dy()
				visible = append(visible, f)
			}
		}
		for _, child := range n.Children {
			visit(child, viewport)
		}
	}
	if len(nodes) > 0 {
		visit(nodes[0], image.Rectangle{Max: size})
	}
	if slices.Equal(visible, fields.previous) {
		return
	}
	fields.previous = visible
	// Only clear bindings when the entire form closes (no visible fields),
	// not when an individual field scrolls out of the viewport; otherwise
	// scrolling back in allocates a new token and recreates native views mid-scroll.
	if len(visible) == 0 {
		clear(fields.bindings)
		visible = []field{}
	}
	// Each frame owns a fresh slice. The platform can retain it until layout.
	presentFields(visible)
}

// Native controls notify on every edit and on the keyboard's submit action.
// Ignore callbacks from a control belonging to an already closed form.
func edited(token int, text string, submit bool) {
	postNativeUpdate(func() {
		fields.Lock()
		var target binding
		for _, b := range fields.bindings {
			if b.field.Token == token {
				target = b
				break
			}
		}
		fields.Unlock()
		if target.value == nil {
			return
		}
		*target.value = text
		if submit && target.submit != nil {
			target.submit()
		}
	})
}

// Focused lets the form keep the active system control visible as the keyboard resizes it.
func Focused(id string) bool {
	fields.Lock()
	defer fields.Unlock()
	return fields.focused != 0 && fields.bindings[id].field.Token == fields.focused
}

func focusChanged(token int, focused bool) {
	postNativeUpdate(func() {
		fields.Lock()
		defer fields.Unlock()
		if focused {
			fields.focused = token
		} else if token == 0 || fields.focused == token {
			fields.focused = 0
		}
	})
}

// Dismiss resigns focus from any active native text control and hides the soft keyboard.
func Dismiss() {
	fields.Lock()
	fields.focused = 0
	fields.Unlock()
	dismissPlatform()
}
