package app

import (
	"image/color"
	"log"
	"reflect"

	gioapp "github.com/dyike/keel/gio/app"
	"github.com/dyike/keel/ui/core"
)

func setSystemBars(background color.NRGBA) {
	// Keel v0.3.6 exposes these native options on Gio's Window but not on
	// ui/window.Window. Resolve its native pointer by name and exact type;
	// avoid depending on the wrapper's memory layout. Remove this adapter
	// when ui/window provides a public system-bar appearance API.
	owner := reflect.ValueOf(core.CurrentWindow())
	if !owner.IsValid() || owner.Kind() != reflect.Pointer || owner.IsNil() {
		return
	}
	field := owner.Elem().FieldByName("win")
	if !field.IsValid() || field.Type() != reflect.TypeFor[*gioapp.Window]() {
		log.Print("mirage: system bar appearance unavailable: incompatible Keel window")
		return
	}
	if field.IsNil() {
		return // offscreen/automation window
	}
	native := (*gioapp.Window)(field.UnsafePointer())
	// Gio schedules native updates on Android's UI thread and chooses light
	// or dark system icons from the supplied background's luminance.
	native.Option(gioapp.StatusColor(background), gioapp.NavigationColor(background))
}
