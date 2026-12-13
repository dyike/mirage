//go:build !ios

package ui

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/mirage/internal/connection"
)

func TestMacLibraryHeaderBlend(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		a := testApp(t)
		a.desktop = true
		prefs := a.store.Preferences()
		prefs.Appearance = appearance
		prefs.SidebarCollapsed = false
		if err := a.store.SetPreferences(prefs); err != nil {
			t.Fatal(err)
		}
		for _, c := range []connection.Profile{
			{Name: "mac", Proto: connection.ProtocolSSH, User: "dev", Host: "127.0.0.1", SSHSession: "mirage-workspace", LastUsed: time.Now().Add(-time.Minute)},
			{Name: "macmini", Proto: connection.ProtocolMac, User: "dev", Host: "127.0.0.1:5900", LastUsed: time.Now().Add(-2 * time.Minute)},
			{Name: "PC", Proto: connection.ProtocolRDP, User: "dev", Host: "192.0.2.54", LastUsed: time.Now().Add(-41 * 24 * time.Hour)},
		} {
			if _, err := a.store.Put(c); err != nil {
				t.Fatal(err)
			}
		}
		h := &appHarness{root: a.WindowContent(), size: image.Pt(1116, 826)}
		h.frame()
		pixels := snapshotHarness(t, h)
		if dir := os.Getenv("MIRAGE_DESKTOP_PREVIEW"); dir != "" {
			f, err := os.Create(filepath.Join(dir, "home-"+appearance+".png"))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err := png.Encode(f, pixels); err != nil {
				t.Fatal(err)
			}
		}
		title := h.control(t, "Connection section title", semantic.Unknown)
		if title.Min.Y > macTitleBarHeight+36 {
			t.Fatalf("excess title padding: %v", title)
		}
		for _, y := range []int{macTitleBarHeight - 2, macTitleBarHeight - 1, macTitleBarHeight} {
			got := color.NRGBAModel.Convert(pixels.At(sidebarWidth+12, y)).(color.NRGBA)
			if !sameFill(got, colEditor) {
				t.Fatalf("%s header seam at %d: %v, want %v", appearance, y, got, colEditor)
			}
		}
	}
}
