package app

import "sync/atomic"

type softwareKeyboardPolicy struct{ active atomic.Bool }

var remoteSoftwareKeyboard softwareKeyboardPolicy

func setSoftwareKeyboard(keepOpen bool) { remoteSoftwareKeyboard.active.Store(keepOpen) }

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
	// Do not restart UIKit while its presentation is still in flight.
	if !ready || opening {
		// Waiting for UIKit is not a failed presentation attempt. Bound the wait
		// separately so slow activation cannot spend all actual recovery attempts.
		p.waits++
		p.pending = p.waits < 12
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
