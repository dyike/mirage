package mobilebackground

import "testing"

func TestForegroundDoneSurvivesRapidAppSwitch(t *testing.T) {
	setIOSBackground(false)
	first := ForegroundDone()
	setIOSBackground(true)
	setIOSBackground(true)
	alreadyBackground := ForegroundDone()
	setIOSBackground(false)
	for _, done := range []<-chan struct{}{first, alreadyBackground} {
		select {
		case <-done:
		default:
			t.Fatal("lost cancellation on return to foreground")
		}
	}
	select {
	case <-ForegroundDone():
		t.Fatal("new foreground session already cancelled")
	default:
	}
}
