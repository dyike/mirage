package app

import "testing"

func TestSoftwareKeyboardPreservesOnlyActiveRemoteComposition(t *testing.T) {
	var policy softwareKeyboardPolicy
	if policy.preserveComposition(true, false) {
		t.Fatal("library input composition was retained across field changes")
	}
	policy.active.Store(true)
	if !policy.preserveComposition(true, false) {
		t.Fatal("remote refocus would clear unconfirmed Pinyin")
	}
	if policy.preserveComposition(false, false) {
		t.Fatal("a new responder must start with a clean composition")
	}
	policy.active.Store(false)
	if policy.preserveComposition(true, false) {
		t.Fatal("retention survived explicit keyboard close")
	}
	if !policy.preserveComposition(true, true) {
		t.Fatal("mouse refocus cleared hardware keyboard composition with the key dock hidden")
	}
	if policy.preserveComposition(false, true) {
		t.Fatal("hardware focus retained composition from a different native responder")
	}
}

func TestKeyboardPresentationRecoversFailedFocusAndStaleResponder(t *testing.T) {
	var p keyboardPresentation
	if !p.request(false) {
		t.Fatal("new keyboard request was not scheduled")
	}
	// A first request made before the window is key must not steal focus.
	if action, again := p.retry(true, false, false, false, false, false); action != keyboardRecoveryNone || !again {
		t.Fatal("activation race was not deferred")
	}
	if action, again := p.retry(true, false, true, false, false, false); action != keyboardRecoveryFocus || !again {
		t.Fatal("failed initial becomeFirstResponder was not retried")
	}
	// A focused UITextView can still have no keyboard. Router/native focus
	// must not count as proof that UIKit presented its input view.
	if action, again := p.retry(true, false, true, true, false, false); action != keyboardRecoveryRestart || !again {
		t.Fatal("stale responder was not recovered within the bounded budget")
	}
	p.retry(true, false, true, true, false, false)
	if action, again := p.retry(true, false, true, true, false, false); action != keyboardRecoveryNone || again {
		t.Fatal("exhausted recovery continued polling")
	}
	if p.request(false) {
		t.Fatal("focus refresh restarted an exhausted request")
	}
	p.cancel()
	if !p.request(false) {
		t.Fatal("hide followed by an explicit show could not recover")
	}
}

func TestKeyboardPresentationPreservesPinyinAndDoesNotExtendPendingBudget(t *testing.T) {
	var p keyboardPresentation
	p.request(false)
	for attempt := range 3 {
		if p.request(false) {
			t.Fatal("repeated focus refresh replaced an outstanding request")
		}
		action, again := p.retry(true, false, true, true, true, false)
		if action != keyboardRecoveryNone || again != (attempt < 2) {
			t.Fatal("recovery restarted a responder with marked Pinyin or extended its budget")
		}
	}
}

func TestKeyboardPresentationStopsWhenShownHiddenOrOwnershipChanges(t *testing.T) {
	for _, stop := range []string{"shown", "explicit hide", "dialog or background"} {
		t.Run(stop, func(t *testing.T) {
			var p keyboardPresentation
			p.request(false)
			visible, enabled := false, true
			switch stop {
			case "shown":
				visible = true
			case "explicit hide":
				p.cancel()
			case "dialog or background":
				enabled = false
			}
			if action, again := p.retry(enabled, visible, true, true, false, false); action != keyboardRecoveryNone || again || p.pending {
				t.Fatal("stale retry could reopen a hidden or unrelated keyboard")
			}
			if !p.request(false) {
				t.Fatal("subsequent explicit keyboard request could not be retried")
			}
		})
	}
}

func TestKeyboardPresentationDoesNotRestartAnOpeningKeyboard(t *testing.T) {
	var p keyboardPresentation
	p.request(false)
	for range 12 {
		action, again := p.retry(true, false, true, true, false, true)
		if action != keyboardRecoveryNone || !again {
			t.Fatal("recovery interrupted UIKit presentation and moved the key dock")
		}
	}
	if p.request(false) {
		t.Fatal("focus refresh replenished retries during the same opening")
	}
	if action, again := p.retry(true, false, true, true, false, true); action != keyboardRecoveryReload || !again {
		t.Fatal("missing did-show notification permanently blocked recovery")
	}
	if action, again := p.retry(true, false, true, true, false, true); action != keyboardRecoveryRestart || !again {
		t.Fatal("stalled presentation did not recover its responder")
	}
}

func TestKeyboardRecoveryAfterSlowActivation(t *testing.T) {
	var p keyboardPresentation
	p.request(false)
	for range 6 {
		if action, again := p.retry(true, false, false, false, false, false); action != keyboardRecoveryNone || !again {
			t.Fatal("activation spent focus budget")
		}
	}
	if action, again := p.retry(true, false, true, false, false, false); action != keyboardRecoveryFocus || !again {
		t.Fatal("ready window did not retry focus")
	}
}

func TestKeyboardOpeningTimeoutDoesNotStealInactiveWindowFocus(t *testing.T) {
	var p keyboardPresentation
	p.request(false)
	for range 13 {
		if action, _ := p.retry(true, false, false, true, false, true); action != keyboardRecoveryNone {
			t.Fatal("recovery stole focus from an inactive window")
		}
	}
}

func TestNativeCompositionFromBuffer(t *testing.T) {
	const sentinel = "\u2060"
	text, caret, active := nativeCompositionFromBuffer(sentinel+"ni'hao", sentinel, 7, 0, true)
	if !active || text != "ni'hao" || caret != 6 {
		t.Fatalf("got (%q, %d, %v), want (%q, 6, true)", text, caret, active, "ni'hao")
	}
	// Partial Chinese candidate plus remaining Pinyin, caret inside.
	text, caret, active = nativeCompositionFromBuffer(sentinel+"你hao", sentinel, 3, 0, true)
	if !active || text != "你hao" || caret != 2 {
		t.Fatalf("got (%q, %d, %v), want (%q, 2, true)", text, caret, active, "你hao")
	}
	// Surrogate-pair emoji takes 2 UTF-16 code units but 1 rune.
	text, caret, active = nativeCompositionFromBuffer(sentinel+"😀a", sentinel, 4, 0, true)
	if !active || text != "😀a" || caret != 2 {
		t.Fatalf("got (%q, %d, %v), want (%q, 2, true)", text, caret, active, "😀a")
	}
	if text, caret, active = nativeCompositionFromBuffer(sentinel+"ni", sentinel, 3, 0, false); active || text != "" || caret != 0 {
		t.Fatalf("unmarked text stayed active: (%q, %d, %v)", text, caret, active)
	}
	if text, caret, active = nativeCompositionFromBuffer(sentinel, sentinel, 1, 0, true); active || text != "" || caret != 0 {
		t.Fatalf("sentinel-only buffer stayed active: (%q, %d, %v)", text, caret, active)
	}
}

func TestAsyncCompositionDispatcherDeliversOffCallerAndInOrder(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan string, 4)
	first := true
	d := newAsyncCompositionDispatcher(func(text string, caret int, active bool) {
		if first {
			first = false
			close(started)
			<-release
		}
		done <- text
	})
	d.push("n", 1, true)
	<-started
	// Coalesce intermediate updates while the first delivery is blocked,
	// proving push never blocks the UIKit main thread.
	d.push("ni", 2, true)
	d.push("nihao", 5, true)
	close(release)
	if got := <-done; got != "n" {
		t.Fatalf("first delivery = %q, want %q", got, "n")
	}
	if got := <-done; got != "nihao" {
		t.Fatalf("coalesced delivery = %q, want %q", got, "nihao")
	}
}
