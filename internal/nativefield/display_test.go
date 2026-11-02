package nativefield

import "testing"

func TestPopulatedFieldKeepsNativeTextAcrossFocus(t *testing.T) {
	for _, focused := range []bool{false, true, false} {
		if !nativeFieldShowsText(focused, true) {
			t.Fatal("populated field switched text renderers")
		}
	}
	if nativeFieldShowsText(false, false) {
		t.Fatal("empty inactive field covers placeholder")
	}
	if !nativeFieldShowsText(true, false) {
		t.Fatal("active empty field must show native input")
	}
}
