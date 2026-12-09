package ui

import (
	"image"
	"image/png"
	"net"
	"os"
	"path/filepath"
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

func TestSessionPagerPillSwipeAndDots(t *testing.T) {
	a := testApp(t)
	first := &sessionView{a: a, conn: connection.Profile{ID: "mac", Name: "Studio Mac", Proto: connection.ProtocolMac, Host: "192.168.5.82"}, screen: newScreen(), hideBar: true, barEdge: toolbarRight}
	a.sess = first
	second, m, _ := sshTabModel(t, a, "Mac-mini", "192.168.5.82")
	second.sshTitle = "agy"
	second.sshDirectory = "/Users/ityike/Code/mirage"
	m.engine.Write([]byte("ityike@Mac-mini mirage % git status\r\nOn branch main\r\nnothing to commit, working tree clean\r\nityike@Mac-mini mirage % "))
	a.selectSession(first)

	h := &appHarness{root: el.Root(a), size: image.Pt(393, 852)}
	h.frame()
	if dir := os.Getenv("MIRAGE_TEST_SCREENSHOTS"); dir != "" {
		f, err := os.Create(filepath.Join(dir, "08-unified-vnc-session.png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, snapshotHarness(t, h)); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	h.control(t, "Session pager", semantic.Unknown)
	h.click(t, "Session page: Mac-mini", semantic.Button)
	if a.sess != second {
		t.Fatal("tapping pager dot did not switch session")
	}
	if dir := os.Getenv("MIRAGE_TEST_SCREENSHOTS"); dir != "" {
		h.frame()
		f, err := os.Create(filepath.Join(dir, "07-unified-ssh-session.png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, snapshotHarness(t, h)); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	h.click(t, "Session page: Studio Mac", semantic.Button)
	if a.sess != first {
		t.Fatal("tapping first pager dot did not switch back")
	}
	a.stepActiveSession(1)
	if a.sess != second {
		t.Fatal("stepActiveSession(1) did not advance session")
	}
}

func TestInactiveDesktopSessionIdleParksAndRetainsPagerSlot(t *testing.T) {
	a := testApp(t)
	desktop := &sessionView{a: a, conn: connection.Profile{ID: "mac", Name: "Studio Mac", Proto: connection.ProtocolMac, Host: "mac.test"}, screen: newScreen()}
	a.sess = desktop
	sshTab, _, _ := sshTabModel(t, a, "Build SSH", "ssh.test")
	if a.sess != sshTab {
		t.Fatal("expected SSH tab to be active")
	}
	if desktop.hiddenSince.IsZero() {
		t.Fatal("hidden desktop session did not record hiddenSince")
	}
	// Before timeout, desktop session stays live (not parked).
	if a.parkIdleDesktopSessions(desktop.hiddenSince.Add(inactiveDesktopParkTimeout - time.Second)) {
		t.Fatal("desktop session parked before timeout")
	}
	// Selecting desktop again clears hiddenSince.
	a.selectSession(desktop)
	if !desktop.hiddenSince.IsZero() {
		t.Fatal("active desktop session retained hiddenSince")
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
