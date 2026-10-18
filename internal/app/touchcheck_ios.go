//go:build ios && touchcheck

package app

import (
	"fmt"

	"github.com/ebitengine/purego/objc"
)

// A UIKit-thread fixture for the native forwarding shim. No user gestures,
// connection data or text are recorded. Enable with GOFLAGS=-tags=touchcheck.
func init() {
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(iosInputSel("new"))
	defer pool.Send(iosInputSel("drain"))
	newSet := func() objc.ID { return objc.ID(objc.GetClass("NSMutableSet")).Send(iosInputSel("set")) }
	var forward func(objc.ID, bool)
	var all objc.ID
	phases, owners := map[objc.ID]uintptr{}, map[objc.ID]objc.ID{}
	register := func(name string, methods []objc.MethodDef) objc.Class {
		class, err := objc.RegisterClass(name, objc.GetClass("NSObject"), nil, nil, methods)
		if err != nil {
			panic(err)
		}
		return class
	}
	viewClass := register("MirageTouchCheckView", []objc.MethodDef{
		{Cmd: iosInputSel("touchesMoved:withEvent:"), Fn: func(_ objc.ID, _ objc.SEL, touches, _ objc.ID) { forward(touches, false) }},
	})
	touchClass := register("MirageTouchCheckContact", []objc.MethodDef{
		{Cmd: iosInputSel("phase"), Fn: func(self objc.ID, _ objc.SEL) uintptr { return phases[self] }},
		{Cmd: iosInputSel("view"), Fn: func(self objc.ID, _ objc.SEL) objc.ID { return owners[self] }},
	})
	eventClass := register("MirageTouchCheckEvent", []objc.MethodDef{
		{Cmd: iosInputSel("allTouches"), Fn: func(_ objc.ID, _ objc.SEL) objc.ID { return all }},
	})
	newObject := func(class objc.Class) objc.ID {
		return objc.ID(class).Send(iosInputSel("new")).Send(iosInputSel("autorelease"))
	}
	view, event := newObject(viewClass), newObject(eventClass)
	for _, test := range []struct {
		name   string
		count  int
		groups [][]int
		cancel bool
	}{
		{"first finger first", 2, [][]int{{0}, {1}}, false},
		{"second finger first", 2, [][]int{{1}, {0}}, false},
		{"simultaneous", 2, [][]int{{0, 1}}, false},
		{"three fingers", 3, [][]int{{1}, {0}, {2}}, false},
		{"cancellation", 2, [][]int{{0}, {1}}, true},
	} {
		all = newSet()
		contacts := make([]objc.ID, test.count)
		var pointerMap []objc.ID
		for i := range contacts {
			contacts[i] = newObject(touchClass)
			phases[contacts[i]], owners[contacts[i]] = 2, view
			all.Send(iosInputSel("addObject:"), contacts[i])
			pointerMap = append(pointerMap, contacts[i])
		}
		originalIDs := append([]objc.ID(nil), pointerMap...)
		releases := 0
		forward = func(touches objc.ID, last bool) {
			objects := touches.Send(iosInputSel("allObjects"))
			for i, n := uintptr(0), uintptr(objects.Send(iosInputSel("count"))); i < n; i++ {
				contact := objects.Send(iosInputSel("objectAtIndex:"), i)
				id := len(pointerMap)
				for j, ref := range pointerMap {
					if ref == contact {
						id = j
						break
					}
				}
				if id == len(pointerMap) || originalIDs[id] != contact {
					panic("MIRAGE_TOUCH_CHECK: unstable contact ID: " + test.name)
				}
				releases++
			}
			if last {
				pointerMap = nil
			}
		}
		end := func(_ objc.ID, _ objc.SEL, touches, _ objc.ID) { forward(touches, true) }
		for _, group := range test.groups {
			batch := newSet()
			for _, i := range group {
				phase := uintptr(3)
				if test.cancel {
					phase = 4
				}
				phases[contacts[i]] = phase
				batch.Send(iosInputSel("addObject:"), contacts[i])
			}
			iosForwardTouchEnd(view, iosInputSel("touchesEnded:withEvent:"), batch, event, end)
		}
		if releases != test.count || len(pointerMap) != 0 {
			panic("MIRAGE_TOUCH_CHECK: missing release or stale contact: " + test.name)
		}
	}
	fmt.Println("MIRAGE_TOUCH_CHECK: PASS (staggered lifts in both orders, simultaneous lifts, three fingers, cancellation)")
}
