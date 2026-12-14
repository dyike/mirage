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
	sshclient "github.com/dyike/mirage/pkg/protocol/ssh"
	cryptossh "golang.org/x/crypto/ssh"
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
	if a.prompt != nil || a.sshNewTabHost == nil {
		t.Fatal("host selection skipped session mode")
	}
	h.click(t, "Ordinary SSH tab", semantic.Button)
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
func TestSSHBackgroundExpiryDisconnectsShells(t *testing.T) {
	a := testApp(t)
	a.keepAlive = func(bool) error { return nil }
	one, _, c1 := sshTabModel(t, a, "One", "one.example")
	two, _, c2 := sshTabModel(t, a, "Two", "two.example")
	a.updateKeepAlive()
	if !a.keepAliveActive {
		t.Fatal("background lease missing")
	}
	// A short background switch keeps SSH transports open.
	a.backgroundChanged(true, false)
	if *c1 != 0 || *c2 != 0 || one.sshEnded != "" || two.sshEnded != "" || !a.keepAliveActive || a.sess != two {
		t.Fatal("short background switch closed SSH transports or changed the active tab")
	}
	// Expiring the 5-minute lease actively disconnects all SSH tabs and releases keep-alive.
	a.backgroundChanged(true, true)
	if *c1 != 1 || *c2 != 1 || one.sshEnded == "" || two.sshEnded == "" || a.keepAliveActive {
		t.Fatalf("background expiry did not disconnect SSH tabs: c1=%d c2=%d ended=(%q,%q) keepAlive=%v", *c1, *c2, one.sshEnded, two.sshEnded, a.keepAliveActive)
	}
	a.backgroundChanged(false, false)
	if a.sess != two || len(a.sshTabs) != 2 {
		t.Fatal("return dropped SSH tabs")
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
	one.sshTitle, one.sshDirectory = "Codex · Mirage", "/home/developer/projects/mirage"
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

func TestSSHNewTabInteractiveModes(t *testing.T) {
	for _, mode := range []string{"Ordinary SSH tab", "New persistent tab", "Resume: saved-work", "Resume: active-work"} {
		t.Run(mode, func(t *testing.T) {
			a := testApp(t)
			active, _, cancelled := sshTabModel(t, a, "Host", "host.test")
			active.conn.SSHKeepSession, active.conn.SSHSession = true, "active-work"
			profile, err := a.store.Put(connection.Profile{Name: "Host", Host: "host.test", User: "tester", Proto: connection.ProtocolSSH, SSHKeepSession: true, SSHNewSession: true, SSHSession: "saved-work"})
			if err != nil {
				t.Fatal(err)
			}
			h := &appHarness{root: el.Root(a), size: image.Pt(390, 844)}
			h.frame()
			h.click(t, "New SSH tab", semantic.Button)
			h.click(t, "Open SSH host: Host", semantic.Button)
			h.click(t, "Back to SSH hosts", semantic.Button)
			if a.sshNewTabHost != nil || !a.sshNewTab {
				t.Fatal("back closed chooser")
			}
			h.click(t, "Open SSH host: Host", semantic.Button)
			h.click(t, mode, semantic.Button)
			if mode == "Resume: active-work" {
				if a.prompt != nil || a.sshNewTab || a.sess != active || *cancelled != 0 {
					t.Fatal("selecting already-open tab should switch directly without prompting")
				}
				return
			}
			if a.prompt == nil || a.sshNewTab || a.sess != active || *cancelled != 0 {
				t.Fatal("mode selection disrupted active tab")
			}
			got := a.prompt.c
			switch mode {
			case "Ordinary SSH tab":
				if got.SSHKeepSession || got.SSHNewSession {
					t.Fatal("ordinary inherited persistence")
				}
			case "New persistent tab":
				if !got.SSHKeepSession || !got.SSHNewSession {
					t.Fatal("new mode lost")
				}
			case "Resume: saved-work":
				if !got.SSHKeepSession || got.SSHNewSession || got.SSHSession != "saved-work" {
					t.Fatal("saved identity lost")
				}
			case "Resume: active-work":
				if !got.SSHKeepSession || got.SSHNewSession || got.SSHSession != "active-work" {
					t.Fatal("active identity lost")
				}
			}
			saved, _ := a.store.Get(profile.ID)
			if saved != profile {
				t.Fatal("per-tab choice changed saved defaults")
			}
		})
	}
}

func TestSSHSessionDetailsCards(t *testing.T) {
	a := testApp(t)
	profile := connection.Profile{Name: "Studio", Host: "studio.local", User: "developer", Proto: connection.ProtocolSSH, SSHSession: "mirage-work"}
	a.sshNewTab = true
	a.sshNewTabHost = &profile
	a.sshSessionBrowser.items = []sshclient.SessionInfo{
		{Name: "mirage-work", Command: "codex", Directory: "/home/developer/mirage", Title: "Fix SSH reconnect", Attached: true},
		{Name: "mirage-docs", Command: "zsh", Directory: "/home/developer/docs", Title: "studio.local"},
	}
	h := &appHarness{root: el.Root(a), size: image.Pt(390, 844)}
	h.frame()
	h.control(t, "Resume: mirage-work", semantic.Button)
	h.control(t, "Resume: mirage-docs", semantic.Button)
	if got := sshSessionSubject(a.sshSessionBrowser.items[1]); got != "zsh · docs" {
		t.Fatalf("shell title hides project: %s", got)
	}
	if dir := os.Getenv("MIRAGE_TEST_SCREENSHOTS"); dir != "" {
		f, err := os.Create(filepath.Join(dir, "ssh-session-details.png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, snapshotHarness(t, h)); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	h.click(t, "End remote session: mirage-work", semantic.Button)
	h.control(t, "End remote session confirmation", semantic.Unknown)
	if dir := os.Getenv("MIRAGE_TEST_SCREENSHOTS"); dir != "" {
		f, err := os.Create(filepath.Join(dir, "ssh-session-end-confirm.png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, snapshotHarness(t, h)); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	if a.sshSessionBrowser.ending {
		t.Fatal("end action ran without confirmation")
	}
	h.click(t, "Cancel end remote session", semantic.Button)
	if a.sshSessionBrowser.pendingEnd != "" {
		t.Fatal("end confirmation did not cancel")
	}
	h.click(t, "Resume: mirage-work", semantic.Button)
	if a.prompt == nil || a.prompt.c.SSHSession != "mirage-work" {
		t.Fatal("card opened wrong session")
	}
}

func TestTerminalTabActivity(t *testing.T) {
	for _, prefix := range "⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏⠁⠂⠄⡀⢀⠠⠐⠈◐◓◑◒⏳⌛✻✢✦✧✨" {
		if title, busy := terminalTabActivity(string(prefix) + " Codex · 项目"); !busy || title != "Codex · 项目" {
			t.Fatalf("spinner %c: %q %v", prefix, title, busy)
		}
	}
	if title, busy := terminalTabActivity("✳ Claude Code · 修复输入法"); busy || title != "Claude Code · 修复输入法" {
		t.Fatalf("idle Claude Code prefix: %q %v", title, busy)
	}
	if title, busy := terminalTabActivity("🤖✨ 修复🛠️标题\ufe0f"); busy || title != "修复 标题" {
		t.Fatalf("emoji title not sanitized: %q %v", title, busy)
	}
	if title, busy := terminalTabActivity("✳️ \ufffd"); busy || title != "" {
		t.Fatalf("unrenderable-only title: %q %v", title, busy)
	}
	for _, original := range []string{"Codex · 项目", "", "work ⠋", "my-server"} {
		if title, busy := terminalTabActivity(original); busy || title != original {
			t.Fatalf("ordinary title %q changed to %q (busy=%v)", original, title, busy)
		}
	}
}

func TestDesktopSSHOverflowKeepsActiveTabAndAddVisible(t *testing.T) {
	a := testApp(t)
	a.desktop = true
	for range 10 {
		s, _, _ := sshTabModel(t, a, "Shell", "local")
		s.sidebarCollapsed = true
	}
	h := &appHarness{root: a.WindowContent(), size: image.Pt(640, 540)}
	h.frame()
	stripName, addName := "SSH tabs", "New SSH tab"
	if a.unifiedNavigation() {
		stripName, addName = "Session tabs", "New session"
	}
	strip := h.control(t, stripName, semantic.Unknown)
	add := h.control(t, addName, semantic.Button)
	active := h.control(t, "SSH tab: 10 · Shell", semantic.Button)
	if !add.In(strip) || !active.In(strip) || active.Overlaps(add) {
		t.Fatalf("strip=%v active=%v add=%v", strip, active, add)
	}
	h.click(t, addName, semantic.Button)
	if !a.sshNewTab {
		t.Fatal("new tab chooser did not open")
	}
}

func TestSSHExitClosesTabWhileDisconnectKeepsReconnectBanner(t *testing.T) {
	for _, desktop := range []bool{true, false} {
		a := testApp(t)
		a.desktop = desktop
		one, _, _ := sshTabModel(t, a, "One", "one.local")
		two, _, _ := sshTabModel(t, a, "Two", "two.local")
		three, _, _ := sshTabModel(t, a, "Three", "three.local")

		// Clean exit (err == nil) closes the tab and activates its neighbor.
		a.handleSSHWaitDone(three, nil)
		if a.hasSSHTab(three) || len(a.sshTabs) != 2 || a.sess != two {
			t.Fatalf("desktop=%v clean exit: has=%v len=%d active=%v", desktop, a.hasSSHTab(three), len(a.sshTabs), a.sess == two)
		}

		// Shell exit with non-zero exit status (e.g. `false; exit`) also closes the tab.
		a.handleSSHWaitDone(two, &cryptossh.ExitError{})
		if a.hasSSHTab(two) || len(a.sshTabs) != 1 || a.sess != one {
			t.Fatalf("desktop=%v exit-status exit: has=%v len=%d active=%v", desktop, a.hasSSHTab(two), len(a.sshTabs), a.sess == one)
		}

		// Abnormal transport disconnect keeps the tab open with a Reconnect banner.
		a.handleSSHWaitDone(one, errors.New("connection reset by peer"))
		if !a.hasSSHTab(one) || one.sshEnded == "" {
			t.Fatalf("desktop=%v abnormal disconnect: has=%v ended=%q", desktop, a.hasSSHTab(one), one.sshEnded)
		}

		// A late nil Wait() after an already-recorded pause/disconnect message does not close the tab.
		a.handleSSHWaitDone(one, nil)
		if !a.hasSSHTab(one) {
			t.Fatalf("desktop=%v late nil wait closed already-ended tab", desktop)
		}
	}
}
