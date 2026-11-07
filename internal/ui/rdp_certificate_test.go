package ui

import (
	"context"
	"strings"
	"testing"

	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/mirage/internal/connection"
)

func testCertificatePrompt(t *testing.T) (*App, *rdpCertificatePrompt) {
	t.Helper()
	a := testApp(t)
	c, err := a.store.Put(connection.Profile{Host: "windows.test", Proto: connection.ProtocolRDP, RDPCert: strings.Repeat("11", 32)})
	if err != nil {
		t.Fatal(err)
	}
	s := &sessionView{conn: c}
	a.sess = s
	p := &rdpCertificatePrompt{a: a, s: s, ctx: context.Background(), fingerprint: strings.Repeat("ab", 32), result: make(chan bool, 1)}
	a.certificate = p
	return a, p
}

func TestRDPCertificateExplicitTrustPersistsOnlyPin(t *testing.T) {
	a, p := testCertificatePrompt(t)
	h := &appHarness{root: el.Root(p)}
	h.frame()
	if len(p.result) != 0 {
		t.Fatal("certificate trusted without user choice")
	}
	h.click(t, "Trust certificate", semantic.Button)
	if accepted := <-p.result; !accepted || a.certificate != nil {
		t.Fatal("trust was not delivered")
	}
	c, _ := a.store.Get(p.s.conn.ID)
	if c.RDPCert != p.fingerprint || c.Host != "windows.test" || c.User != "" || p.s.conn.RDPCert != p.fingerprint {
		t.Fatal(c)
	}
	p.resolve(true)
	if len(p.result) != 0 {
		t.Fatal("duplicate decision")
	}
}

func TestRDPCertificateRejectCancelAndStaleConnection(t *testing.T) {
	for _, mode := range []string{"reject", "canceled", "stale"} {
		t.Run(mode, func(t *testing.T) {
			a, p := testCertificatePrompt(t)
			switch mode {
			case "reject":
				h := &appHarness{root: el.Root(p)}
				h.frame()
				h.click(t, "Reject certificate", semantic.Button)
			case "canceled":
				ctx, cancel := context.WithCancel(context.Background())
				p.ctx = ctx
				cancel()
				p.resolve(true)
			case "stale":
				a.sess = &sessionView{}
				p.resolve(true)
			}
			if accepted := <-p.result; accepted {
				t.Fatal("rejected/canceled/stale certificate accepted")
			}
			c, _ := a.store.Get(p.s.conn.ID)
			if c.RDPCert != strings.Repeat("11", 32) {
				t.Fatal("saved pin changed")
			}
		})
	}
}

func TestRDPCertificateDoesNotOverwriteEditedProfile(t *testing.T) {
	a, p := testCertificatePrompt(t)
	c, _ := a.store.Get(p.s.conn.ID)
	c.Host = "another.test"
	if _, err := a.store.Put(c); err != nil {
		t.Fatal(err)
	}
	p.resolve(true)
	if p.finished || p.err == "" || len(p.result) != 0 {
		t.Fatal("stale certificate persisted")
	}
	p.resolve(false)
	if accepted := <-p.result; accepted {
		t.Fatal("cancel ignored")
	}
}

func TestVNCIdentityTrustUsesSeparatePin(t *testing.T) {
	a := testApp(t)
	c, err := a.store.Put(connection.Profile{Host: "vnc.test", Proto: connection.ProtocolVNC, VNCFingerprint: strings.Repeat("11", 32)})
	if err != nil {
		t.Fatal(err)
	}
	s := &sessionView{conn: c}
	a.sess = s
	p := &rdpCertificatePrompt{a: a, s: s, ctx: context.Background(), fingerprint: strings.Repeat("ab", 32), result: make(chan bool, 1)}
	a.certificate = p
	h := &appHarness{root: el.Root(p)}
	h.frame()
	h.click(t, "Trust certificate", semantic.Button)
	if !<-p.result {
		t.Fatal("VNC identity trust rejected")
	}
	saved, _ := a.store.Get(c.ID)
	if saved.VNCFingerprint != p.fingerprint || s.trustedFingerprint() != p.fingerprint || saved.RDPCert != "" || saved.SSHHostKey != "" {
		t.Fatal("VNC pin not isolated from other protocols")
	}
	a.openEditor(saved)
	a.editor.c.Host = "different.test"
	a.editor.save(false)
	saved, _ = a.store.Get(c.ID)
	if saved.VNCFingerprint != "" {
		t.Fatal("host change preserved old VNC identity")
	}
}
