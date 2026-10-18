package app

import "testing"

func TestSoftwareKeyboardPreservesOnlyActiveRemoteComposition(t *testing.T) {
	var policy softwareKeyboardPolicy
	if policy.preserveComposition(true) {
		t.Fatal("library input composition was retained across field changes")
	}
	policy.active.Store(true)
	if !policy.preserveComposition(true) {
		t.Fatal("remote refocus would clear unconfirmed Pinyin")
	}
	if policy.preserveComposition(false) {
		t.Fatal("a new responder must start with a clean composition")
	}
	policy.active.Store(false)
	if policy.preserveComposition(true) {
		t.Fatal("retention survived explicit keyboard close")
	}
}
