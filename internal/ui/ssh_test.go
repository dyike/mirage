package ui

import (
	"context"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/vt"
	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/session"
)

func TestSSHFormAndHostTrust(t *testing.T) {
	a := testApp(t)
	a.openEditor(connection.Profile{Proto: connection.ProtocolSSH, Host: "server.test", User: "tester", SSHKeyFile: "~/.ssh/id_ed25519"})
	h := &appHarness{root: el.Root(a)}
	h.frame()
	h.control(t, "Private key file", semantic.Editor)
	a.editor.save(false)
	if a.editor != nil {
		t.Fatal(a.editor.err)
	}
	c := a.store.List()[0]
	s := &sessionView{conn: c}
	a.sess = s
	p := &rdpCertificatePrompt{a: a, s: s, ctx: context.Background(), fingerprint: "SHA256:server-key", result: make(chan bool, 1)}
	a.certificate = p
	p.resolve(true)
	if !<-p.result {
		t.Fatal("trust rejected")
	}
	saved, _ := a.store.Get(c.ID)
	if saved.SSHHostKey != p.fingerprint || saved.RDPCert != "" {
		t.Fatal("SSH pin stored in wrong field")
	}
	a.sess = nil
	a.openEditor(saved)
	a.editor.c.Host = "another.test"
	a.editor.save(false)
	saved, _ = a.store.Get(c.ID)
	if saved.SSHHostKey != "" {
		t.Fatal("host edit retained old trust")
	}
}
func TestTerminalKeys(t *testing.T) {
	for _, tc := range []struct {
		event key.Event
		code  rune
		mod   uv.KeyMod
	}{
		{key.Event{Name: "C", State: key.Press, Modifiers: key.ModCtrl}, 'c', uv.ModCtrl},
		{key.Event{Name: key.NameUpArrow, State: key.Press}, uv.KeyUp, 0},
		{key.Event{Name: key.NameTab, State: key.Press, Modifiers: key.ModShift}, uv.KeyTab, uv.ModShift},
		{key.Event{Name: key.NameF12, State: key.Press}, uv.KeyF12, 0},
	} {
		got, ok := terminalKey(tc.event)
		if !ok || got.Code != tc.code || got.Mod != tc.mod {
			t.Fatalf("%+v -> %+v, %v", tc.event, got, ok)
		}
	}
	if _, ok := terminalKey(key.Event{Name: "A", State: key.Press}); ok {
		t.Fatal("plain text would be sent twice")
	}
	if _, ok := terminalKey(key.Event{Name: key.NameReturn, State: key.Release}); ok {
		t.Fatal("key release sent")
	}
}
func TestSSHTerminalRendering(t *testing.T) {
	em := vt.NewEmulator(100, 36)
	defer em.Close()
	em.Write([]byte("\x1b[1;32mtester@server\x1b[0m:~$ uname -a\r\nLinux server 6.8.0 x86_64 GNU/Linux\r\n\r\n\x1b[36mSSH terminal · 中文输入\x1b[0m\r\n\x1b[31mred \x1b[32mgreen \x1b[34mblue\x1b[0m\r\n\r\ntester@server:~$ "))
	a := testApp(t)
	a.desktop = true
	s := &sessionView{a: a, conn: connection.Profile{Proto: connection.ProtocolSSH, Host: "server.example.com", User: "tester"}, screen: newScreen(), terminal: &session.Terminal{Emulator: em}}
	s.terminalView = &terminalView{session: s, terminal: s.terminal}
	a.sess = s
	prefs := a.store.Preferences()
	prefs.SidebarCollapsed = true
	a.store.SetPreferences(prefs)
	h := &appHarness{root: a.WindowContent()}
	h.frame()
	if a.unifiedNavigation() {
		h.control(t, "Close SSH tab: 1 · "+s.conn.Title(), semantic.Button)
	} else {
		h.control(t, "Disconnect", semantic.Button)
	}
	if hasSessionControl(h, "Special keys") {
		t.Fatal("SSH titlebar still contains the on-screen keyboard")
	}
	img := snapshotHarness(t, h)
	if dir := os.Getenv("MIRAGE_TEST_SCREENSHOTS"); dir != "" {
		os.MkdirAll(dir, 0755)
		f, err := os.Create(filepath.Join(dir, "ssh-terminal.png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, img); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSSHCompactDisconnectRemainsVisible(t *testing.T) {
	a := testApp(t)
	em := vt.NewEmulator(80, 24)
	defer em.Close()
	s := &sessionView{a: a, conn: connection.Profile{Proto: connection.ProtocolSSH, Host: "server.example.com", User: "tester"}, screen: newScreen(), terminal: &session.Terminal{Emulator: em}}
	s.terminalView = &terminalView{session: s, terminal: s.terminal}
	a.sess = s
	prefs := a.store.Preferences()
	prefs.SidebarCollapsed = false
	a.store.SetPreferences(prefs)
	for _, size := range []image.Point{{320, 480}, {390, 600}, {1024, 768}} {
		h := &appHarness{root: el.Root(a), size: size}
		h.frame()
		bounds := h.control(t, "Disconnect", semantic.Button)
		if !bounds.In(image.Rectangle{Max: size}) {
			t.Fatalf("Disconnect clipped at %v: %v", size, bounds)
		}
		var baseline int
		for i, label := range []string{"Escape", "Tab", "Control", "Keyboard extensions toggle"} {
			keyBounds := h.control(t, label, semantic.Button)
			if !keyBounds.In(image.Rectangle{Max: size}) {
				t.Fatalf("%s clipped at %v: %v", label, size, keyBounds)
			}
			if i == 0 {
				baseline = keyBounds.Min.Y
			} else if keyBounds.Min.Y != baseline {
				t.Fatalf("%s is not in common key row", label)
			}
		}
		scrollDockRow(t, h, "Common keys", 1000)
		for _, label := range []string{"Shift", "Input source"} {
			b := h.control(t, label, semantic.Button)
			if !b.In(image.Rectangle{Max: size}) || b.Min.Y != baseline {
				t.Fatalf("%s inaccessible after horizontal scroll: %v", label, b)
			}
		}
		var check func(input.SemanticNode)
		check = func(node input.SemanticNode) {
			switch node.Desc.Label {
			case "Show connections", "Hide connections", "Session connections sidebar":
				t.Fatalf("mobile SSH exposes sidebar: %s", node.Desc.Label)
			}
			for _, child := range node.Children {
				check(child)
			}
		}
		for _, node := range h.router.AppendSemantics(nil) {
			check(node)
		}
	}
}

func TestSSHPersistentSessionConfiguration(t *testing.T) {
	a := testApp(t)
	a.openEditor(connection.Profile{Proto: connection.ProtocolSSH, Host: "server.test", User: "tester"})
	h := &appHarness{root: el.Root(a), size: image.Pt(1024, 1024)}
	h.frame()
	h.click(t, "Persistent session", semantic.Button)
	if !a.editor.c.SSHKeepSession || a.editor.c.SSHSession == "" {
		t.Fatal("persistent session not initialized")
	}
	revealControl(t, h, "Connection form", "New independent session", semantic.Button)
	h.click(t, "New independent session", semantic.Button)
	name := a.editor.c.SSHSession
	a.editor.save(false)
	if a.editor != nil {
		t.Fatal(a.editor.err)
	}
	saved := a.store.List()[0]
	if !saved.SSHKeepSession || !saved.SSHNewSession || saved.SSHSession != name {
		t.Fatal("session identity not saved")
	}
	a.openEditor(saved)
	h.frame()
	h.click(t, "Standard SSH", semantic.Button)
	a.editor.save(false)
	saved = a.store.List()[0]
	if saved.SSHKeepSession || saved.SSHSession != name {
		t.Fatal("disabling persistence discarded identity")
	}
	a.openEditor(saved)
	a.editor.c.SSHKeepSession = true
	a.editor.c.SSHSession = "unsafe; command"
	a.editor.save(false)
	if a.editor == nil || a.editor.err == "" {
		t.Fatal("invalid name saved")
	}
}

func TestSSHNewTabPolicyAndReconnectIdentity(t *testing.T) {
	profile := connection.Profile{Proto: connection.ProtocolSSH, SSHKeepSession: true, SSHSession: "work"}
	if got := sshConnectionForNewTab(profile); got.SSHSession != "work" {
		t.Fatal("resume changed session")
	}
	profile.SSHNewSession = true
	first, second := sshConnectionForNewTab(profile), sshConnectionForNewTab(profile)
	if first.SSHSession == second.SSHSession || first.SSHSession == "work" || first.SSHNewSession {
		t.Fatal("new tab identity not independent")
	}
	if got := sshConnectionForNewTab(first); got.SSHSession != first.SSHSession {
		t.Fatal("reconnect changed identity")
	}
	profile.SSHKeepSession = false
	if got := sshConnectionForNewTab(profile); got.SSHSession != profile.SSHSession {
		t.Fatal("ordinary SSH changed identity")
	}
}
