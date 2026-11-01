package ui

import (
	"context"
	"errors"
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

func sshTabModel(t *testing.T, a *App, name, host string) (*sessionView, *terminalModel, *int) {
	t.Helper()
	m := newTerminalModel(t)
	cancelled := new(int)
	s := &sessionView{a: a, conn: connection.Profile{Name: name, Host: host, User: "tester", Proto: connection.ProtocolSSH}, screen: newScreen(), password: "secret", cancel: func() { *cancelled++ }}
	s.terminalView = &terminalView{session: s, terminal: m}
	a.addSSHTab(s)
	return s, m, cancelled
}
func TestSSHTabsSwitchAndCloseIndependently(t *testing.T) {
	a := testApp(t)
	a.desktop = true
	first, m1, c1 := sshTabModel(t, a, "Build", "build.example")
	second, m2, c2 := sshTabModel(t, a, "Production", "prod.example")
	third, _, c3 := sshTabModel(t, a, "Build", "build.example")
	if len(a.sshTabs) != 3 || first.sshTabID == third.sshTabID {
		t.Fatal("same host was not a separate tab")
	}
	m1.engine.Write([]byte("build output"))
	m2.engine.Write([]byte("production output"))
	a.activateSSHTab(first)
	if a.sess != first || *c1 != 0 || *c2 != 0 || *c3 != 0 {
		t.Fatal("switch disconnected a session")
	}
	prefs := a.store.Preferences()
	prefs.SidebarCollapsed = true
	a.store.SetPreferences(prefs)
	h := &appHarness{root: el.Root(a)}
	h.frame()
	if got := first.terminalView.frame.Cells[0].Content; got != "b" {
		t.Fatal("wrong terminal output")
	}
	h.click(t, "SSH tab: 2 · Production", semantic.Button)
	if a.sess != second || second.terminalView.frame.Cells[0].Content != "p" {
		t.Fatal("tab activation mixed hosts")
	}
	h.click(t, "Close SSH tab: 1 · Build", semantic.Button)
	if a.sess != second || *c1 != 1 || *c2 != 0 || len(a.sshTabs) != 2 {
		t.Fatal("closing inactive tab affected active tab")
	}
	a.disconnect()
	if *c2 != 1 || a.sess != third || *c3 != 0 {
		t.Fatal("Disconnect did not close only the active tab")
	}
	a.closeSSHTabs()
	if a.sess != nil || len(a.sshTabs) != 0 || *c3 != 1 {
		t.Fatal("tabs leaked")
	}
}
func TestSSHBackgroundFailureKeepsActiveHost(t *testing.T) {
	a := testApp(t)
	one, _, _ := sshTabModel(t, a, "One", "one.example")
	two, _, _ := sshTabModel(t, a, "Two", "two.example")
	a.fail(one, errors.New("authentication failed"))
	if a.sess != two || one.sshEnded == "" || len(a.sshTabs) != 2 {
		t.Fatal("background failure changed active host")
	}
	a.closeSSHTab(one)
	a.finishSSHTab(one, "late completion")
	if a.sess != two || len(a.sshTabs) != 1 {
		t.Fatal("closed tab was resurrected")
	}
}
func TestSSHNewTabChooserRetainsCurrentSession(t *testing.T) {
	a := testApp(t)
	a.desktop = true
	one, _, c := sshTabModel(t, a, "One", "one.example")
	profile, err := a.store.Put(connection.Profile{Name: "Two", Host: "two.example", Proto: connection.ProtocolSSH, User: "tester"})
	if err != nil {
		t.Fatal(err)
	}
	prefs := a.store.Preferences()
	prefs.SidebarCollapsed = true
	a.store.SetPreferences(prefs)
	h := &appHarness{root: el.Root(a), size: image.Pt(390, 600)}
	h.frame()
	h.click(t, "New SSH tab", semantic.Button)
	h.click(t, "Open SSH host: Two", semantic.Button)
	if a.sess != one || *c != 0 || a.prompt == nil || a.prompt.c.ID != profile.ID {
		t.Fatal("new host chooser replaced current host before authentication")
	}
	a.prompt = nil
	a.sshNewTab = true
	h.frame()
	h.click(t, "Add SSH connection", semantic.Button)
	if a.editor == nil || a.editor.c.Proto != connection.ProtocolSSH {
		t.Fatal("new tab did not preselect SSH")
	}
	h.control(t, "Save & Connect", semantic.Button)
}
func TestSSHBackgroundExpiryPreservesShells(t *testing.T) {
	a := testApp(t)
	a.keepAlive = func(bool) error { return nil }
	one, _, c1 := sshTabModel(t, a, "One", "one.example")
	two, _, c2 := sshTabModel(t, a, "Two", "two.example")
	a.updateKeepAlive()
	if !a.keepAliveActive {
		t.Fatal("background lease missing")
	}
	for _, expired := range []bool{false, true, true} {
		a.backgroundChanged(true, expired)
		if *c1 != 0 || *c2 != 0 || one.sshEnded != "" || two.sshEnded != "" || !a.keepAliveActive || a.sess != two {
			t.Fatal("background transition closed SSH transports or changed the active tab")
		}
	}
	a.backgroundChanged(false, false)
	if a.sess != two || len(a.sshTabs) != 2 {
		t.Fatal("return restarted shells")
	}
}
func TestSSHIdentityIsScopedToTab(t *testing.T) {
	a := testApp(t)
	one, _, _ := sshTabModel(t, a, "One", "one.example")
	two, _, _ := sshTabModel(t, a, "Two", "two.example")
	p := &rdpCertificatePrompt{a: a, s: one, ctx: context.Background(), fingerprint: "SHA256:one", result: make(chan bool, 1)}
	one.sshIdentity = p
	a.activateSSHTab(one)
	if a.certificate != p {
		t.Fatal("tab did not restore its identity prompt")
	}
	a.activateSSHTab(two)
	p.resolve(true)
	if !<-p.result || one.conn.SSHHostKey != "SHA256:one" || two.conn.SSHHostKey != "" || a.sess != two {
		t.Fatal("identity applied to wrong tab")
	}
}
func TestSSHDialMultipleHostsCanBeCancelledSeparately(t *testing.T) {
	a := testApp(t)
	listen := func() net.Listener {
		l, e := net.Listen("tcp", "127.0.0.1:0")
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { l.Close() })
		return l
	}
	l1, l2 := listen(), listen()
	a.dial(connection.Profile{Host: l1.Addr().String(), User: "one", Proto: connection.ProtocolSSH}, "secret")
	one := a.sess
	a.dial(connection.Profile{Host: l2.Addr().String(), User: "two", Proto: connection.ProtocolSSH}, "secret")
	two := a.sess
	if one == two || len(a.sshTabs) != 2 {
		t.Fatal("second dial ignored")
	}
	a.closeSSHTab(one)
	select {
	case <-one.ended:
	case <-time.After(2 * time.Second):
		t.Fatal("first dial leaked")
	}
	if a.sess != two || two.sshEnded != "" {
		t.Fatal("first cancellation affected second dial")
	}
	a.Close()
	select {
	case <-two.ended:
	case <-time.After(2 * time.Second):
		t.Fatal("app close leaked second dial")
	}
}
func TestSSHTabScreenshot(t *testing.T) {
	dir := os.Getenv("MIRAGE_TEST_SCREENSHOTS")
	if dir == "" {
		t.Skip("set MIRAGE_TEST_SCREENSHOTS")
	}
	a := testApp(t)
	a.desktop = true
	one, m1, _ := sshTabModel(t, a, "Build server", "build.example.com")
	_, _, _ = sshTabModel(t, a, "Production", "prod.example.com")
	_, _, _ = sshTabModel(t, a, "Database", "db.example.com")
	m1.engine.Write([]byte("tester@build:~$ hostname\r\nbuild.example.com\r\n\r\nIndependent SSH session\r\n"))
	a.activateSSHTab(one)
	prefs := a.store.Preferences()
	prefs.SidebarCollapsed = true
	a.store.SetPreferences(prefs)
	h := &appHarness{root: el.Root(a)}
	h.frame()
	img := snapshotHarness(t, h)
	f, e := os.Create(filepath.Join(dir, "ssh-tabs.png"))
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	if e = png.Encode(f, img); e != nil {
		t.Fatal(e)
	}
}
