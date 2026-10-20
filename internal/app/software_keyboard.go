package app

import "sync/atomic"

type softwareKeyboardPolicy struct{ active atomic.Bool }

var remoteSoftwareKeyboard softwareKeyboardPolicy

func setSoftwareKeyboard(keepOpen bool) { remoteSoftwareKeyboard.active.Store(keepOpen) }

func (p *softwareKeyboardPolicy) preserveComposition(alreadyFirstResponder, hardwareFocus bool) bool {
	return alreadyFirstResponder && (p.active.Load() || hardwareFocus)
}
