//go:build (linux && !android) || (darwin && !ios)

package sessionagent

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/charmbracelet/x/vt"
)

func TestSnapshotRestoresScreenHistoryAndInputModes(t *testing.T) {
	s := newScreen(40, 6)
	defer drainTestEmulator(s.em)()
	for i := 0; i < 20; i++ {
		s.write([]byte(fmt.Sprintf("line-%02d 中文\r\n", i)))
	}
	s.write([]byte("\x1b[31mred\x1b[0m\x1b[?2004h\x1b[?1h\x1b[?1002h\x1b[?1006h"))
	assert := func() {
		t.Helper()
		m := s.snapshot()
		em := vt.NewEmulator(m.Columns, m.Rows)
		defer drainTestEmulator(em)()
		if _, err := em.Write(m.Data); err != nil {
			t.Fatal(err)
		}
		if em.String() != s.em.String() {
			t.Fatalf("snapshot screen mismatch:\ngot %q\nwant %q", em.String(), s.em.String())
		}
		if em.ScrollbackLen() != s.em.ScrollbackLen() {
			t.Fatalf("history length %d != %d", em.ScrollbackLen(), s.em.ScrollbackLen())
		}
		for y := 0; y < em.ScrollbackLen(); y++ {
			for x := 0; x < em.Width(); x++ {
				a, b := em.ScrollbackCellAt(x, y), s.em.ScrollbackCellAt(x, y)
				if a != nil && b != nil && a.Content != b.Content {
					t.Fatalf("history mismatch at %d,%d: %q %q", x, y, a.Content, b.Content)
				}
			}
		}
		if em.CursorPosition() != s.em.CursorPosition() {
			t.Fatal("cursor lost")
		}
		for _, seq := range []string{"\x1b[?2004h", "\x1b[?1h", "\x1b[?1002h", "\x1b[?1006h"} {
			if !strings.Contains(string(m.Data), seq) {
				t.Fatalf("missing mode %q", seq)
			}
		}
	}
	assert()
	s.write([]byte("\x1b[?1049h\x1b[2J\x1b[3;7H全屏 editor\x1b[?25l"))
	m := s.snapshot()
	em := vt.NewEmulator(40, 6)
	defer drainTestEmulator(em)()
	em.Write(m.Data)
	if !em.IsAltScreen() || !em.CursorHidden() || em.String() != s.em.String() {
		t.Fatal("alternate screen not restored")
	}
	s.write([]byte("\x1b[?1049l"))
	assert()
}

func drainTestEmulator(em *vt.Emulator) func() {
	done := make(chan struct{})
	go func() { defer close(done); io.Copy(io.Discard, em) }()
	return func() { em.InputPipe().(io.Closer).Close(); <-done; em.Close() }
}

func TestSnapshotKeepsUnicodeTitleOutOfPrompt(t *testing.T) {
	s := newScreen(40, 6)
	defer drainTestEmulator(s.em)()
	s.write([]byte("› 草稿"))
	before := s.snapshot()
	title := "检查键盘是否还需修改 | mirage"
	s.write([]byte("\x1b]0;" + title + "\x07"))
	after := s.snapshot()
	if after.Title != title || !bytes.Equal(after.Data, before.Data) {
		t.Fatalf("title %q, screen %q", after.Title, s.em.String())
	}
}
