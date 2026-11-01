package session

import (
	"github.com/charmbracelet/x/vt"
	"testing"
)

func TestTerminalSnapshotDetachedAndRowVersions(t *testing.T) {
	em := vt.NewEmulator(8, 3)
	defer em.Close()
	term := &Terminal{Emulator: em}
	term.Write([]byte("one\r\ntwo"))
	var f TerminalFrame
	if !term.SyncScreen(0, 8, 3, &f) {
		t.Fatal("initial frame unchanged")
	}
	first, second := f.Versions[0], f.Versions[1]
	if term.SyncScreen(0, 8, 3, &f) {
		t.Fatal("idle frame changed")
	}
	term.Write([]byte("\x1b[1;1HX"))
	if f.Cells[0].Content != "o" {
		t.Fatal("snapshot aliases emulator")
	}
	term.SyncScreen(0, 8, 3, &f)
	if f.Versions[0] == first || f.Versions[1] != second || f.Cells[0].Content != "X" {
		t.Fatal("incorrect dirty rows")
	}
	term.Write([]byte("\x1b[?1049h"))
	term.SyncScreen(99, 8, 3, &f)
	if !f.Alt || f.Scroll != 0 {
		t.Fatal("alternate screen retained history offset")
	}
}
