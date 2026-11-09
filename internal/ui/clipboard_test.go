package ui

import (
	"image"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/gio/io/transfer"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"

	"github.com/dyike/mirage/internal/clip"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/rfb"
)

func TestAndroidRemoteClipboardStaysInSession(t *testing.T) {
	s := touchScreen()
	s.manualClipboard = true
	for _, text := range []string{"first", "typing", "typing again"} {
		s.remoteClipboard(text)
		if s.clipOut != nil || s.remoteClip == nil || string(s.remoteClip.Data) != text {
			t.Fatal("remote update queued a system write or lost the latest copy")
		}
	}
	content := clip.Content{MIME: clip.PNG, Data: []byte{1, 2, 3}}
	if !s.cacheRemoteClipboard(content) {
		t.Fatal("rich clipboard was not intercepted")
	}
	content.Data[0] = 9
	if s.remoteClip.Data[0] != 1 {
		t.Fatal("cached content aliases network buffer")
	}
	s.clipboard = false
	s.remoteClipboard("disabled")
	if s.remoteClip.MIME != clip.PNG || s.clipOut != nil {
		t.Fatal("disabled sharing changed clipboard")
	}
	s.manualClipboard, s.clipboard = false, true
	s.remoteClipboard("desktop")
	if s.clipOut == nil || *s.clipOut != "desktop" {
		t.Fatal("desktop automatic synchronization changed")
	}
}

func TestAndroidCopyToPhoneControl(t *testing.T) {
	a := testApp(t)
	s := touchScreen()
	s.manualClipboard = true
	s.keyboard = true
	a.sess = &sessionView{a: a, screen: s, rateAt: time.Now()}
	h := &appHarness{root: el.Root(a), size: image.Pt(390, 400)}
	h.frame()
	openDockMore(t, h)
	revealDockKey(t, h, "Copy to phone")
	h.click(t, "Copy to phone", semantic.Button)
	if a.sess.notice != "Copy something on the remote desktop first." {
		t.Fatal("empty remote clipboard was not handled")
	}
}

type nativeClipboardInput struct {
	recordedInput
	syncs   int
	enabled bool
}

func TestFocusedTouchStillReadsNewNativeClipboard(t *testing.T) {
	s := touchScreen()
	s.focused = true
	input := &nativeClipboardInput{enabled: true}
	s.input = input
	sendTouch(s, pointer.Press, 1, 100, 100, time.Second)
	sendTouch(s, pointer.Press, 2, 150, 100, time.Second+time.Millisecond)
	if input.syncs != 1 {
		t.Fatal("first touch must sync even when Gio retained keyboard focus")
	}
	sendTouch(s, pointer.Cancel, 1, 100, 100, time.Second+2*time.Millisecond)
	sendTouch(s, pointer.Cancel, 2, 150, 100, time.Second+3*time.Millisecond)
	s.clipboard = false
	sendTouch(s, pointer.Press, 1, 100, 100, 2*time.Second)
	if input.syncs != 1 {
		t.Fatal("disabled sharing read the clipboard")
	}
}

func TestClipboardPasteControlFitsMobileAndSendsCommandV(t *testing.T) {
	a := testApp(t)
	s := touchScreen()
	input := &nativeClipboardInput{enabled: true}
	s.input, s.keyboard = input, true
	a.sess = &sessionView{a: a, conn: connection.Profile{Proto: connection.ProtocolMac}, screen: s, rateAt: time.Now()}
	h := &appHarness{root: el.Root(a), size: image.Pt(390, 400)}
	h.frame()
	openDockMore(t, h)
	revealDockKey(t, h, "Paste")
	bounds := h.control(t, "Paste", semantic.Button)
	if !bounds.In(image.Rectangle{Max: h.size}) {
		t.Fatalf("paste is outside mobile viewport: %v size=%v", bounds, h.size)
	}
	h.click(t, "Paste", semantic.Button)
	want := []inputEvent{{isKey: true, sym: rfb.XKSuperL, down: true}, {isKey: true, sym: 'v', down: true}, {isKey: true, sym: 'v'}, {isKey: true, sym: rfb.XKSuperL}}
	if !reflect.DeepEqual(input.q, want) {
		t.Fatalf("paste shortcut = %+v", input.q)
	}
	if !h.router.Source().Focused(s) {
		t.Fatal("paste control lost remote keyboard focus")
	}
}

func (i *nativeClipboardInput) RichClipboard() bool { return i.enabled }
func (i *nativeClipboardInput) SyncClipboard()      { i.syncs++ }

func TestRichClipboardReadsNativeFormatsAndIgnoresStaleGioText(t *testing.T) {
	s := touchScreen()
	input := &nativeClipboardInput{enabled: true}
	s.input = input
	s.requestClipboard(core.C{})
	if input.syncs != 1 {
		t.Fatal("rich clipboard did not use its native reader")
	}
	s.localClipboard(transfer.DataEvent{Open: func() io.ReadCloser { return io.NopCloser(strings.NewReader("stale Gio text")) }})
	if len(input.q) != 0 {
		t.Fatal("text-only Gio read overwrote rich clipboard content")
	}
	s.clipboard = false
	s.requestClipboard(core.C{})
	if input.syncs != 1 {
		t.Fatal("disabled sharing accessed the native clipboard")
	}
}
