package discovery

import "testing"

func TestBonjourBindings(t *testing.T) {
	if err := loadBonjour(); err != nil {
		t.Fatal(err)
	}
}
