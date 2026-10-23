package session

import (
	"errors"
	"image"
	"testing"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/rdp"
	"github.com/dyike/mirage/internal/rfb"
)

func TestRDPConfigUserQualityAndPin(t *testing.T) {
	for _, tt := range []struct{ in, user, domain string }{{"user", "user", ""}, {"ACME\\user", "user", "ACME"}, {"user@example.test", "user@example.test", ""}} {
		cfg, err := rdpConfig(connection.Profile{User: tt.in, Quality: connection.QualityClear, RDPCert: "pin"}, "secret", Callbacks{})
		if err != nil || cfg.Username != tt.user || cfg.Domain != tt.domain || cfg.Password != "secret" || cfg.CertFingerprint != "pin" || cfg.AVC {
			t.Fatal(cfg, err)
		}
	}
	for _, user := range []string{"\\user", "ACME\\", "A\\B\\C"} {
		if _, err := rdpConfig(connection.Profile{User: user}, "", Callbacks{}); err == nil {
			t.Fatal(user)
		}
	}
	cfg, _ := rdpConfig(connection.Profile{Quality: connection.QualityAuto}, "", Callbacks{})
	if !cfg.AVC {
		t.Fatal("auto disabled AVC")
	}
	if cfg, _ = rdpConfig(connection.Profile{Clip: true}, "", Callbacks{OnCutText: func(string) {}}); !cfg.Clipboard || cfg.OnCutText == nil {
		t.Fatal("clipboard sharing not passed to RDP")
	}
	if cfg, _ = rdpConfig(connection.Profile{}, "", Callbacks{}); !cfg.Audio {
		t.Fatal("RDP audio must play here by default")
	}
	if cfg, _ = rdpConfig(connection.Profile{NoAudio: true}, "", Callbacks{}); cfg.Audio {
		t.Fatal("NoAudio still redirected audio")
	}
}

func TestRDPDesktopFollowsDisplay(t *testing.T) {
	cfg, _ := rdpConfig(connection.Profile{}, "", Callbacks{DisplaySize: image.Pt(2389, 1668), DisplayScale: 2})
	if cfg.DesktopSize != image.Pt(2388, 1668) || cfg.DesktopScale != 200 {
		t.Fatal(cfg.DesktopSize, cfg.DesktopScale)
	}
	for _, tt := range []struct {
		view  image.Point
		scale float32
		want  image.Point
		pct   uint32
	}{{image.Point{}, 2, image.Point{}, 0}, {image.Pt(150, 800), 2, image.Point{}, 0}, {image.Pt(9000, 800), 1, image.Point{}, 0},
		{image.Pt(1280, 800), 0, image.Pt(1280, 800), 100}, {image.Pt(1280, 800), 9, image.Pt(1280, 800), 500}} {
		if size, pct := rdpDesktop(tt.view, tt.scale); size != tt.want || pct != tt.pct {
			t.Fatal(tt.view, tt.scale, size, pct)
		}
	}
}

type resizeRemote struct {
	remote
	w, h  int
	scale uint32
}

func (r *resizeRemote) Resize(w, h int, scale uint32) error {
	r.w, r.h, r.scale = w, h, scale
	return nil
}

func TestClientResizeFollowsView(t *testing.T) {
	r := &resizeRemote{}
	c := &Client{client: r}
	if err := c.Resize(image.Pt(1669, 2388), 2); err != nil || r.w != 1668 || r.h != 2388 || r.scale != 200 {
		t.Fatal(err, r)
	}
	r.w = 0
	if err := c.Resize(image.Pt(100, 100), 2); err != nil || r.w != 0 {
		t.Fatal("tiny view resized", err, r)
	}
	if err := (&Client{client: struct{ remote }{}}).Resize(image.Pt(1280, 800), 1); err != nil {
		t.Fatal("protocol without resize", err)
	}
}

func TestProtocolIndependentAuthRejection(t *testing.T) {
	for _, err := range []error{&rdp.AuthError{Err: errors.New("credentials")}, &rfb.AuthError{Reason: "credentials"}} {
		var auth *AuthError
		got := authenticationError(err)
		if !errors.As(got, &auth) || !errors.Is(got, err) || got.Error() != err.Error() {
			t.Fatal(got)
		}
	}
	cert := &rdp.CertificateError{Fingerprint: "pin"}
	if got := authenticationError(cert); got != cert {
		t.Fatal("certificate error became credential failure")
	}
}

// Audio arriving after the session ends is dropped, and a format change
// replaces the player; neither may panic on platforms without audio.
func TestPCMOutputLifecycle(t *testing.T) {
	o := &pcmOutput{}
	o.push(48000, 2, make([]byte, 3840))
	o.push(44100, 1, make([]byte, 1764))
	if o.player != nil && (o.rate != 44100 || o.chs != 1) {
		t.Fatal("player kept the old format", o.rate, o.chs)
	}
	o.close()
	o.push(48000, 2, make([]byte, 3840))
	if o.player != nil {
		t.Fatal("audio played after close")
	}
}
