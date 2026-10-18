package rfb

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestBinaryPlist checks the encoder against macOS's plutil.
func TestBinaryPlist(t *testing.T) {
	if _, err := exec.LookPath("plutil"); err != nil {
		t.Skip("plutil not available")
	}
	long := strings.Repeat("x", 300)
	b := binaryPlist([]plistEntry{
		{"data", bytes.Repeat([]byte{1}, 20)},
		{"small", int64(7)},
		{"big", int64(70000)},
		{"name", long},
	})
	path := filepath.Join(t.TempDir(), "p.plist")
	os.WriteFile(path, b, 0o600)
	out, err := exec.Command("plutil", "-convert", "xml1", "-o", "-", path).CombinedOutput()
	if err != nil {
		t.Fatalf("plutil: %v\n%s", err, out)
	}
	for _, want := range []string{"<key>data</key>", "<integer>7</integer>", "<integer>70000</integer>", long} {
		if !strings.Contains(string(out), want) {
			t.Errorf("plutil output lacks %q:\n%s", want, out)
		}
	}
}

func TestMediaOfferMessage(t *testing.T) {
	m := newMediaOffer(negotiatorNearby, []int{payloadHEVC}, true).message()
	if m[0] != msgAppleMediaStream || int(be.Uint16(m[2:])) != len(m)-4 {
		t.Fatalf("header % x", m[:8])
	}
	audio, video := int(be.Uint16(m[0x0a:])), int(be.Uint16(m[0x0c:]))
	if len(m) != 0x80+audio+2*mediaKeyLen+video {
		t.Errorf("length %d, want %d", len(m), 0x80+audio+2*mediaKeyLen+video)
	}
	if !bytes.HasPrefix(m[0x80:], []byte("bplist00")) || !bytes.HasPrefix(m[0x80+audio+2*mediaKeyLen:], []byte("bplist00")) {
		t.Error("offers are not binary plists")
	}
}
