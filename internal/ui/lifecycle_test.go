package ui

import (
	"testing"
	"time"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/session"
)

func TestMobileActivationChecksOnlyAfterReturning(t *testing.T) {
	calls := 0
	w := &appWindow{checkOnActivation: true, onActivation: func() { calls++ }}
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

func TestShortBackgroundSwitchKeepsSessionAndExpiryParksIt(t *testing.T) {
	a := testApp(t)
	var leases []bool
	a.keepAlive = func(active bool) error { leases = append(leases, active); return nil }
	cancelled := false
	s := &sessionView{a: a, conn: connection.Profile{Host: "studio.local"}, password: "in-memory", screen: newScreen(), connecting: true, cancel: func() { cancelled = true }}
	a.sess = s
	a.updateKeepAlive()
	a.backgroundChanged(true, false)
	a.backgroundChanged(false, false)
	if a.sess != s || cancelled || a.parked != nil || len(leases) != 1 || !leases[0] {
		t.Fatal("a short app switch replaced the session or released its lease")
	}
	a.backgroundChanged(true, true)
	if a.sess != nil || a.parked != s || !cancelled || len(leases) != 2 || leases[1] {
		t.Fatal("expired lease did not release the connection and preserve its controls")
	}
	a.disconnect()
	if a.parked != nil {
		t.Fatal("explicit disconnect left an automatic resume pending")
	}
}

func TestBackgroundExpiryCancelsPendingReconnect(t *testing.T) {
	a := testApp(t)
	previous := &sessionView{conn: connection.Profile{Host: "studio.local"}, screen: newScreen()}
	a.pending = &reconnect{previous: previous, timer: time.AfterFunc(time.Hour, func() { t.Error("expired background session redialled") })}
	a.keepAlive = func(bool) error { return nil }
	a.keepAliveActive = true
	a.backgroundChanged(true, true)
	if a.pending != nil || a.parked != previous || a.keepAliveActive {
		t.Fatal("background reconnect outlived its lease")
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

func TestBackgroundExpiryClosesHiddenDesktopSessions(t *testing.T) {
	a := testApp(t)
	a.keepAlive = func(bool) error { return nil }
	sshTab, _, sshClosed := sshTabModel(t, a, "Shell", "ssh.example")
	desktopCancelled := false
	desktop := &sessionView{a: a, conn: connection.Profile{Name: "Mac", Host: "mac.local", Proto: connection.ProtocolMac}, screen: newScreen(), connecting: true, cancel: func() { desktopCancelled = true }}
	a.sessions = append(a.sessions, desktop)
	a.sess = sshTab
	a.updateKeepAlive()

	a.backgroundChanged(true, true)
	if !desktopCancelled {
		t.Fatal("expired lease did not stop hidden desktop session")
	}
	for _, s := range a.sessions {
		if s == desktop {
			t.Fatal("expired hidden desktop session remained in session list")
		}
	}
	if a.sess != sshTab || *sshClosed != 1 || sshTab.sshEnded == "" || a.keepAliveActive {
		t.Fatalf("background expiry did not disconnect active SSH tab: closed=%d ended=%q keepAlive=%v", *sshClosed, sshTab.sshEnded, a.keepAliveActive)
	}
}
