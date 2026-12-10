package ui

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/store"
)

func TestTerminalReadableColors(t *testing.T) {
	for _, name := range []string{"dark", "light"} {
		p := terminalColors(name)
		for _, fg := range []uint32{0x000080, 0x800000, 0x008000, 0x666666, 0x171B22, 0xF5F6F8, 0xFFFF00, 0xFFFFFF} {
			for _, bg := range []uint32{0x171B22, 0xF5F6F8, 0xFFFFFF, 0x777777, fg} {
				for _, selected := range []bool{false, true} {
					for _, reverse := range []bool{false, true} {
						c := uv.Cell{Content: "text", Width: 1, Style: uv.Style{Fg: theme.RGB(fg), Bg: theme.RGB(bg)}}
						if reverse {
							c.Style.Attrs = uv.AttrReverse
						}
						ink, background := terminalCellColors(c, p, selected)
						if ratio := terminalContrast(ink, background); ratio < 4.5 {
							t.Fatalf("%s %06x on %06x selected=%v reverse=%v: %f", name, fg, bg, selected, reverse, ratio)
						}
					}
				}
			}
		}
		if got := readableTerminalInk(p.foreground, p.background); got != p.foreground {
			t.Fatal("readable default changed")
		}
	}
}

func TestTerminalAppearanceControlsPersistAndResize(t *testing.T) {
	a := testApp(t)
	a.desktop = true
	model := newTerminalModel(t)
	s := &sessionView{a: a, conn: connection.Profile{Proto: connection.ProtocolSSH, Host: "server.example.com", User: "tester"}, screen: newScreen(), terminal: model.engine}
	term := &terminalView{session: s, terminal: model}
	s.terminalView = term
	a.sess = s
	prefs := a.store.Preferences()
	prefs.SidebarCollapsed = true
	a.store.SetPreferences(prefs)
	h := &appHarness{root: el.Root(a)}
	h.frame()
	if term.fontSize() != 16 {
		t.Fatal("default font size")
	}
	cols := term.frame.Columns
	key := term.rowPaints[0].key
	h.click(t, "Show connections", semantic.Button)
	h.click(t, "Settings", semantic.Button)
	h.click(t, "SSH Terminal", semantic.Button)
	h.click(t, "Increase terminal font size", semantic.Button)
	h.click(t, "Light terminal theme", semantic.Button)
	h.click(t, "Block cursor", semantic.Button)
	h.click(t, "Blue cursor color", semantic.Button)
	h.click(t, "", semantic.Switch)
	// Terminal appearance applies and persists on tap.
	if term.fontSize() != 17 || a.store.Preferences().TerminalTheme != "light" {
		t.Fatal("appearance change was not applied")
	}
	h.click(t, "Back to Settings", semantic.Button)
	h.click(t, "Close settings", semantic.Button)
	if term.fontSize() != 17 || term.frame.Columns >= cols || term.rowPaints[0].key == key {
		t.Fatal("font change did not resize/invalidate terminal")
	}
	loaded := store.OpenAt(a.store.Directory()).Preferences()
	if loaded.TerminalCursorShape != "block" || loaded.TerminalCursorColor != "blue" || !loaded.TerminalCursorSteady {
		t.Fatalf("cursor settings were not saved: %+v", loaded)
	}
	if loaded.TerminalFontSize != 17 || loaded.TerminalTheme != "light" || loaded.SidebarCollapsed {
		t.Fatal("appearance not persisted or unrelated preference lost")
	}
	if term.rowPaints[0].key.palette != terminalColors("light") {
		t.Fatal("theme cache stale")
	}
	a.openSettings()
	h.frame()
	h.click(t, "SSH Terminal", semantic.Button)
	h.click(t, "Reset terminal font size", semantic.Button)
	if term.fontSize() != 16 {
		t.Fatal("reset was not applied")
	}
	h.click(t, "Back to Settings", semantic.Button)
	h.click(t, "Close settings", semantic.Button)
	a.openSettings()
	h.frame()
	h.click(t, "SSH Terminal", semantic.Button)

	for _, size := range []image.Point{{320, 480}, {390, 600}} {
		h.size = size
		h.frame()
		for _, name := range []string{"Increase terminal font size", "Decrease terminal font size", "Light terminal theme", "Dark terminal theme"} {
			if b := h.control(t, name, semantic.Button); !b.In(image.Rectangle{Max: size}) {
				t.Fatalf("%s clipped at %v: %v", name, size, b)
			}
		}
	}
}

func TestTerminalAppearanceScreenshots(t *testing.T) {
	if os.Getenv("MIRAGE_TEST_SCREENSHOTS") == "" {
		t.Skip("set MIRAGE_TEST_SCREENSHOTS to export previews")
	}
	a := testApp(t)
	a.desktop = true
	model := newTerminalModel(t)
	s := &sessionView{a: a, conn: connection.Profile{Proto: connection.ProtocolSSH, Host: "server.example.com", User: "tester"}, screen: newScreen(), terminal: model.engine}
	term := &terminalView{session: s, terminal: model}
	s.terminalView = term
	a.sess = s
	prefs := a.store.Preferences()
	prefs.SidebarCollapsed = true
	a.store.SetPreferences(prefs)
	h := &appHarness{root: el.Root(a)}
	h.frame()
	model.engine.Write([]byte("tester@server:~$ ls\r\n\x1b[34mdirectories\x1b[0m  \x1b[31merrors\x1b[0m  \x1b[32msuccess\x1b[0m\r\n\x1b[90mComments and secondary text\x1b[0m\r\n\x1b[37;47mLight text on light background\x1b[0m\r\n\x1b[30;40mDark text on dark background\x1b[0m\r\n中文输入 · Terminal appearance\r\n"))
	for _, name := range []string{"dark", "light"} {
		prefs := a.store.Preferences()
		prefs.TerminalFontSize = 18
		prefs.TerminalTheme = name
		if err := a.store.SetPreferences(prefs); err != nil {
			t.Fatal(err)
		}
		h.frame()
		img := snapshotHarness(t, h)
		f, err := os.Create(filepath.Join(os.Getenv("MIRAGE_TEST_SCREENSHOTS"), "ssh-"+name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		err = png.Encode(f, img)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
}
