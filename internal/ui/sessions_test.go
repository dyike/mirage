package ui

import (
	"image"
	"net"
	"testing"
	"time"

	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/mirage/internal/connection"
)

func TestMixedSessionSwitcherPreservesConnections(t *testing.T) {
	a := testApp(t)
	remote := &sessionView{a: a, conn: connection.Profile{ID: "desktop", Name: "Desktop", Proto: connection.ProtocolVNC, Host: "desktop.test"}, screen: newScreen()}
	a.sess = remote
	terminal, _, cancelled := sshTabModel(t, a, "Shell", "ssh.test")
	terminal.sshTitle = "Codex · mirage"
	terminal.sshDirectory = "/home/me/projects/mirage"
	title, dir := terminal.terminalTabDetails()
	if title != "Codex · mirage" || dir != "/home/me/projects/mirage" {
		t.Fatal("tab metadata lost")
	}
	if !a.hasSession(remote) {
		t.Fatal("SSH replaced desktop ownership")
	}
	h := &appHarness{root: el.Root(a), size: image.Pt(390, 844)}
	h.frame()
	h.click(t, "Switch sessions", semantic.Button)
	h.click(t, "Activate session: Desktop", semantic.Button)
	if a.sess != remote || *cancelled != 0 || !a.hasSSHTab(terminal) {
		t.Fatal("switch closed SSH")
	}
	// Session navigation stays reachable without opening protocol tools.
	h.click(t, "Switch sessions", semantic.Button)
	h.click(t, "Activate session: Shell", semantic.Button)
	if a.sess != terminal || !a.hasSession(remote) {
		t.Fatal("switch lost desktop")
	}
	a.disconnect()
	if a.sess != remote || *cancelled != 1 {
		t.Fatal("closing SSH did not return to desktop")
	}
	a.Close()
	if len(a.allSessions()) != 0 {
		t.Fatal("app close retained sessions")
	}
}

func TestMixedProtocolDialsAreIndependent(t *testing.T) {
	a := testApp(t)
	var sessions []*sessionView
	for _, proto := range []string{connection.ProtocolVNC, connection.ProtocolSSH, connection.ProtocolVNC} {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		a.dial(connection.Profile{Proto: proto, Host: l.Addr().String(), User: "tester"}, "secret")
		sessions = append(sessions, a.sess)
	}
	if len(a.allSessions()) != 3 || sessions[0] == sessions[1] || sessions[1] == sessions[2] {
		t.Fatal("cross-protocol dial replaced an existing session")
	}
	a.selectSession(sessions[0])
	a.disconnect()
	select {
	case <-sessions[0].ended:
	case <-time.After(2 * time.Second):
		t.Fatal("closed dial leaked")
	}
	for _, s := range sessions[1:] {
		select {
		case <-s.ended:
			t.Fatal("closing VNC canceled another session")
		default:
		}
	}
	a.Close()
	for _, s := range sessions[1:] {
		select {
		case <-s.ended:
		case <-time.After(2 * time.Second):
			t.Fatal("app close leaked background session")
		}
	}
}

func TestOnlyForegroundSessionRenders(t *testing.T) {
	a := testApp(t)
	first, _, _ := sshTabModel(t, a, "One", "one.test")
	second, _, _ := sshTabModel(t, a, "Two", "two.test")
	if !first.screen.renderSuspended.Load() || second.screen.renderSuspended.Load() {
		t.Fatal("background session still rendering")
	}
	a.backgroundChanged(true, false)
	if !first.screen.renderSuspended.Load() || !second.screen.renderSuspended.Load() {
		t.Fatal("app background did not suspend rendering")
	}
	a.backgroundChanged(false, false)
	if !first.screen.renderSuspended.Load() || second.screen.renderSuspended.Load() {
		t.Fatal("foreground restored wrong session")
	}
	a.selectSession(first)
	if first.screen.renderSuspended.Load() || !second.screen.renderSuspended.Load() {
		t.Fatal("switch did not transfer rendering")
	}
}
