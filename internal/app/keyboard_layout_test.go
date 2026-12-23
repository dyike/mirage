package app

import "testing"

func TestKeyboardLayoutOnlyClearsInsetAfterCompletedHide(t *testing.T) {
	var state keyboardLayoutState
	state.willShow()
	state.willHide()
	if state.takeHidden() {
		t.Fatal("layout reset the inset before the hide animation completed")
	}
	if !state.didHide() || !state.takeHidden() {
		t.Fatal("completed hide did not restore full-height layout")
	}
	if state.takeHidden() {
		t.Fatal("layout repeated a consumed hide")
	}
}

func TestKeyboardLayoutReopeningInvalidatesOlderHide(t *testing.T) {
	for _, order := range []string{"show before did-hide", "show before queued restore"} {
		t.Run(order, func(t *testing.T) {
			var state keyboardLayoutState
			state.willShow()
			state.willHide()
			if order == "show before did-hide" {
				state.willShow()
				if state.didHide() {
					t.Fatal("old did-hide scheduled a full-height layout over a newly opening keyboard")
				}
			} else {
				state.didHide()
				state.willShow()
			}
			if state.takeHidden() {
				t.Fatal("queued restore removed the new keyboard inset and lowered the key dock")
			}
			// Foreground/layout notifications while showing must also preserve
			// the inset, and the next genuine hide must still restore it.
			if state.takeHidden() {
				t.Fatal("active keyboard lost its inset during another layout")
			}
			state.willHide()
			if !state.didHide() || !state.takeHidden() {
				t.Fatal("stale hide protection suppressed a subsequent genuine hide")
			}
		})
	}
}

func TestKeyboardLayoutDidShowAndVisibleFrameClearStaleHide(t *testing.T) {
	t.Run("did-show clears queued hide", func(t *testing.T) {
		var state keyboardLayoutState
		state.willHide()
		if !state.didHide() {
			t.Fatal("expected hide to queue restore")
		}
		state.didShow()
		if state.takeHidden() {
			t.Fatal("did-show did not cancel stale hide reset")
		}
	})

	t.Run("visible frame change clears queued hide", func(t *testing.T) {
		var state keyboardLayoutState
		state.willHide()
		if !state.didHide() {
			t.Fatal("expected hide to queue restore")
		}
		state.frameChanged(true)
		if state.takeHidden() {
			t.Fatal("visible frame change did not cancel stale hide reset")
		}
	})

	t.Run("off-screen frame change preserves genuine hide", func(t *testing.T) {
		var state keyboardLayoutState
		state.willShow()
		state.willHide()
		state.frameChanged(false)
		if state.takeHidden() {
			t.Fatal("off-screen will-change-frame cleared inset before did-hide")
		}
		if !state.didHide() || !state.takeHidden() {
			t.Fatal("off-screen frame change suppressed genuine hide")
		}
	})
}
