package ui

import (
	"testing"
	"time"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/session"
)

func TestIOSActivationReconnectsOnlyAfterReturning(t *testing.T) {
	calls := 0
	w := &appWindow{reconnectOnActivation: true, onActivation: func() { calls++ }}
	for _, focused := range []bool{true, true, false, false, true, true} {
		w.activationChanged(focused)
	}
	if calls != 1 || w.inactive {
		t.Fatalf("activation calls=%d inactive=%v", calls, w.inactive)
	}

	w = &appWindow{onActivation: func() { calls++ }}
	w.activationChanged(false)
	w.activationChanged(true)
	if calls != 1 {
		t.Fatal("desktop focus change restarted the session")
	}
}

func TestResumeSessionClosesOnceAndPreservesConnection(t *testing.T) {
	a := testApp(t)
	client := &session.Client{}
	profile := connection.Profile{Name: "Studio", Host: "studio.local", Proto: connection.ProtocolMac}
	s := &sessionView{a: a, conn: profile, password: "secret", client: client, screen: newScreen()}
	a.sess = s
	closed := make(chan *session.Client, 1)
	a.resumeSessionWith(func(got *session.Client) { closed <- got })
	select {
	case got := <-closed:
		if got != client {
			t.Fatal("closed a different client")
		}
	case <-time.After(time.Second):
		t.Fatal("active session was not closed")
	}
	if s.next == nil || *s.next != profile || s.notice == "" {
		t.Fatalf("resume state: next=%+v notice=%q", s.next, s.notice)
	}
	a.resumeSessionWith(func(*session.Client) { t.Fatal("second activation closed twice") })
}
