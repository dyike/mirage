package app

import (
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf16"

	"github.com/dyike/mirage/internal/inputtrace"
)

type softwareKeyboardPolicy struct{ active atomic.Bool }

var remoteSoftwareKeyboard softwareKeyboardPolicy

var nativeComposition struct {
	mu      sync.RWMutex
	handler func(text string, caret int, active bool)
}

func setNativeCompositionHandler(fn func(text string, caret int, active bool)) {
	nativeComposition.mu.Lock()
	nativeComposition.handler = fn
	nativeComposition.mu.Unlock()
}

func reportNativeComposition(text string, caret int, active bool) {
	nativeComposition.mu.RLock()
	fn := nativeComposition.handler
	nativeComposition.mu.RUnlock()
	if fn != nil {
		fn(text, caret, active)
	}
}

// asyncCompositionDispatcher delivers native composition updates off the UIKit
// main thread in strict order. Calling core.Update synchronously from a UIKit
// delegate callback deadlocks on iOS because loop.InvalidateAll holds loop.mu
// while runOnMain synchronously flushes events to Window.run (which needs loop.mu).
type asyncCompositionDispatcher struct {
	mu      sync.Mutex
	deliver func(text string, caret int, active bool)
	text    string
	caret   int
	active  bool
	dirty   bool
	running bool
}

func newAsyncCompositionDispatcher(deliver func(text string, caret int, active bool)) *asyncCompositionDispatcher {
	return &asyncCompositionDispatcher{deliver: deliver}
}

func (d *asyncCompositionDispatcher) push(text string, caret int, active bool) {
	d.mu.Lock()
	d.text, d.caret, d.active = text, caret, active
	d.dirty = true
	if d.running {
		d.mu.Unlock()
		return
	}
	d.running = true
	d.mu.Unlock()
	go d.drain()
}

func (d *asyncCompositionDispatcher) drain() {
	for {
		d.mu.Lock()
		if !d.dirty {
			d.running = false
			d.mu.Unlock()
			return
		}
		text, caret, active := d.text, d.caret, d.active
		d.dirty = false
		d.mu.Unlock()
		d.deliver(text, caret, active)
	}
}

func utf16OffsetToRune(text string, offset int) int {
	if offset <= 0 {
		return 0
	}
	units, runes := 0, 0
	for _, r := range text {
		if units >= offset {
			break
		}
		n := utf16.RuneLen(r)
		if n < 0 {
			n = 1
		}
		units += n
		runes++
	}
	return runes
}

func nativeCompositionFromBuffer(raw, sentinel string, selLocation, selLength uintptr, hasMarked bool) (string, int, bool) {
	if !hasMarked {
		return "", 0, false
	}
	trimmed := raw
	sentinelUnits := 0
	if sentinel != "" && strings.HasPrefix(trimmed, sentinel) {
		trimmed = strings.TrimPrefix(trimmed, sentinel)
		for _, r := range sentinel {
			n := utf16.RuneLen(r)
			if n < 0 {
				n = 1
			}
			sentinelUnits += n
		}
	}
	if trimmed == "" {
		return "", 0, false
	}
	utf16End := int(selLocation + selLength)
	if utf16End < sentinelUnits {
		utf16End = 0
	} else {
		utf16End -= sentinelUnits
	}
	return trimmed, utf16OffsetToRune(trimmed, utf16End), true
}

func setSoftwareKeyboard(keepOpen bool) {
	inputtrace.Keyboard("remote policy keepOpen=%v", keepOpen)
	remoteSoftwareKeyboard.active.Store(keepOpen)
}

func (p *softwareKeyboardPolicy) preserveComposition(alreadyFirstResponder, hardwareFocus bool) bool {
	return alreadyFirstResponder && (p.active.Load() || hardwareFocus)
}

type keyboardRecoveryAction uint8

const (
	keyboardRecoveryNone keyboardRecoveryAction = iota
	keyboardRecoveryFocus
	keyboardRecoveryReload
	keyboardRecoveryRestart
)

// A show request can fail during window activation or keyboard dismissal.
// Recover only that request, with a bounded budget; video frames do not retry.
type keyboardPresentation struct {
	pending   bool
	requested bool
	tries     int
	waits     int
}

func (p *keyboardPresentation) request(visible bool) bool {
	if visible {
		p.cancel()
		return false
	}
	if p.requested {
		return false
	}
	p.requested, p.pending, p.tries = true, true, 0
	return true
}

func (p *keyboardPresentation) cancel() { *p = keyboardPresentation{} }

func (p *keyboardPresentation) retry(enabled, visible, ready, focused, composing, opening bool) (keyboardRecoveryAction, bool) {
	if !p.pending {
		return keyboardRecoveryNone, false
	}
	if !enabled || visible {
		p.cancel()
		return keyboardRecoveryNone, false
	}
	// Allow UIKit time to finish opening, but do not let a missing did-show
	// notification permanently suppress recovery. An inactive window must
	// never be refocused, even after the wait budget expires.
	if !ready || opening && p.waits < 12 {
		// Waiting for UIKit is not a failed presentation attempt. Bound the wait
		// separately so slow activation cannot spend all actual recovery attempts.
		p.waits++
		p.pending = ready || p.waits < 12
		return keyboardRecoveryNone, p.pending
	}
	p.tries++
	p.pending = p.tries < 3
	if !focused {
		return keyboardRecoveryFocus, p.pending
	}
	if composing {
		return keyboardRecoveryNone, p.pending
	}
	if p.tries > 1 {
		return keyboardRecoveryRestart, p.pending
	}
	return keyboardRecoveryReload, p.pending
}
