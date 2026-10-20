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
