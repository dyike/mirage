package session

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"sync"
	"testing"
	"time"

	"github.com/dyike/mirage/pkg/clip"
	"github.com/dyike/mirage/pkg/protocol/rfb"
	"github.com/dyike/mirage/pkg/systemclipboard"
)

func TestBackgroundClipboardDoesNotRequestPastePermission(t *testing.T) {
	r := &clipboardRemote{enabled: true}
	s := &Input{c: r}
	reads, writes := 0, 0
	local := clip.Content{MIME: clip.Text, Data: []byte("new copy on iPad")}
	s.clipboard.readForSync = func() (clip.Content, error) {
		return clip.Content{}, systemclipboard.ErrPasteRequired
	}
	s.clipboard.read = func() (clip.Content, error) {
		reads++
		return local.Clone(), nil
	}
	s.clipboard.write = func(clip.Content) error { writes++; return nil }
	for range 5 {
		if err := s.syncClipboard(); !errors.Is(err, systemclipboard.ErrPasteRequired) {
			t.Fatal("background synchronization bypassed the passive reader")
		}
	}
	s.handleClipboard(&clipboardEvent{content: clip.Content{MIME: clip.Text, Data: []byte("remote update")}})
	if reads != 0 || writes != 0 || s.clipboard.deferred == nil {
		t.Fatal("remote update prompted for permission or erased an uninspected local copy")
	}
	if err := s.syncClipboardForInput(true); err != nil {
		t.Fatal(err)
	}
	if reads != 1 || len(r.clips) != 1 || r.clips[0].Hash() != local.Hash() || s.clipboard.deferred != nil {
		t.Fatal("explicit paste did not publish the latest local copy")
	}
	// Once an explicit paste or native write establishes a known revision,
	// remote-to-local updates can still sync without another content read.
	s.clipboard.readForSync = func() (clip.Content, error) { return local.Clone(), nil }
	s.handleClipboard(&clipboardEvent{content: clip.Content{MIME: clip.Text, Data: []byte("next remote copy")}})
	if reads != 1 || writes != 1 {
		t.Fatal("known clipboard could not receive remote content without prompting")
	}
}

type clipboardRemote struct {
	testRemote
	enabled bool
	clips   []clip.Content
	fail    bool
}

type confirmingClipboardRemote struct {
	clipboardRemote
	confirmations int
}

func (r *confirmingClipboardRemote) SetClipboardConfirmed(c clip.Content) error {
	r.confirmations++
	return errors.New("remote confirmation pending")
}

func TestPointerClipboardSyncDoesNotWaitForConfirmation(t *testing.T) {
	r := &confirmingClipboardRemote{clipboardRemote: clipboardRemote{enabled: true}}
	s := &Input{c: r}
	s.clipboard.read = func() (clip.Content, error) {
		return clip.Content{MIME: clip.Text, Data: []byte("local copy")}, nil
	}
	if err := s.syncClipboard(); err != nil {
		t.Fatal(err)
	}
	if r.confirmations != 0 || len(r.clips) != 1 {
		t.Fatal("ordinary pointer/focus sync waited for confirmation")
	}
	// A cached background offer must still be confirmed before a paste.
	if err := s.syncClipboardForInput(true); err == nil || r.confirmations != 1 {
		t.Fatal("paste bypassed remote clipboard confirmation")
	}
}

func (r *clipboardRemote) RichClipboard() bool { return r.enabled }
func (r *clipboardRemote) SetClipboard(c clip.Content) error {
	if r.fail {
		return errors.New("not ready")
	}
	r.clips = append(r.clips, c.Clone())
	return nil
}

func TestClipboardTextAndImageDoNotEcho(t *testing.T) {
	var pngBytes bytes.Buffer
	png.Encode(&pngBytes, image.NewNRGBA(image.Rect(0, 0, 2, 2)))
	for _, content := range []clip.Content{{MIME: clip.Text, Data: []byte("中文 👋")}, {MIME: clip.PNG, Data: pngBytes.Bytes()}} {
		t.Run(content.MIME, func(t *testing.T) {
			remote := &clipboardRemote{enabled: true}
			s := &Input{c: remote}
			local, _ := content.Normalize()
			writes := 0
			s.clipboard.read = func() (clip.Content, error) { return local.Clone(), nil }
			s.clipboard.write = func(c clip.Content) error { writes++; local = c.Clone(); return nil }
			s.syncClipboard()
			s.syncClipboard()
			if len(remote.clips) != 1 {
				t.Fatal("unchanged local clipboard was re-sent")
			}
			s.handleClipboard(&clipboardEvent{content: remote.clips[0]})
			if writes != 0 {
				t.Fatal("our own clipboard echo rewrote local clipboard")
			}
			s.handleClipboard(&clipboardEvent{content: clip.Content{MIME: clip.Text, Data: []byte("from Mac")}})
			s.syncClipboard()
			if writes != 1 || len(remote.clips) != 1 {
				t.Fatal("remote clipboard echoed back")
			}
			local, _ = content.Normalize()
			s.syncClipboard()
			if len(remote.clips) != 2 {
				t.Fatal("copying an earlier value after a remote copy was lost")
			}
			remote.enabled = false
			s.handleClipboard(&clipboardEvent{content: clip.Content{MIME: clip.Text, Data: []byte("disabled")}})
			if writes != 1 {
				t.Fatal("disabled clipboard wrote local data")
			}
		})
	}
}

func TestClipboardFailedSendRetriesAndDiagnosticsStayLocal(t *testing.T) {
	remote := &clipboardRemote{enabled: true, fail: true}
	s := &Input{c: remote}
	local := clip.Content{MIME: clip.Text, Data: []byte("copy")}
	s.clipboard.read = func() (clip.Content, error) { return local.Clone(), nil }
	s.syncClipboard()
	remote.fail = false
	s.syncClipboard()
	if len(remote.clips) != 1 {
		t.Fatal("failed send was marked as synchronized")
	}
	local.Data = []byte("local diagnostics")
	s.handleClipboard(&clipboardEvent{ignore: true, content: local})
	s.syncClipboard()
	if len(remote.clips) != 1 {
		t.Fatal("diagnostics were sent to the remote Mac")
	}
}

func TestFirstMacReplyPreservesLocalTextAndImage(t *testing.T) {
	var picture bytes.Buffer
	_ = png.Encode(&picture, image.NewNRGBA(image.Rect(0, 0, 2, 3)))
	for _, sample := range []clip.Content{{MIME: clip.Text, Data: []byte("手机刚复制的内容 👋")}, {MIME: clip.PNG, Data: picture.Bytes()}} {
		t.Run(sample.MIME, func(t *testing.T) {
			local, _ := sample.Normalize()
			want := local.Hash()
			remote := &clipboardRemote{enabled: true}
			s := &Input{c: remote}
			writes := 0
			s.clipboard.read = func() (clip.Content, error) { return local.Clone(), nil }
			s.clipboard.write = func(value clip.Content) error { writes++; local = value.Clone(); return nil }
			// The initial server clipboard can arrive before the focus read.
			s.handleClipboard(&clipboardEvent{content: clip.Content{MIME: clip.Text, Data: []byte("old Mac clipboard")}})
			if writes != 0 || local.Hash() != want || len(remote.clips) != 1 || remote.clips[0].Hash() != want {
				t.Fatal("first Mac reply replaced the copy made before connecting")
			}
		})
	}
}

func TestUnfocusedClipboardUpdateWaitsForReturn(t *testing.T) {
	for _, copiedWhileAway := range []bool{false, true} {
		t.Run(map[bool]string{false: "Mac copy", true: "phone copy"}[copiedWhileAway], func(t *testing.T) {
			remote := &clipboardRemote{enabled: true}
			s := &Input{c: remote}
			local := clip.Content{MIME: clip.Text, Data: []byte("previous synchronized copy")}
			s.clipboard.last, s.clipboard.known = local.Hash(), true
			focused, writes := false, 0
			s.clipboard.read = func() (clip.Content, error) {
				if !focused {
					return clip.Content{}, errors.New("clipboard requires window focus")
				}
				return local.Clone(), nil
			}
			s.clipboard.write = func(value clip.Content) error { writes++; local = value.Clone(); return nil }
			mac := clip.Content{MIME: clip.Text, Data: []byte("new Mac copy")}
			s.handleClipboard(&clipboardEvent{content: mac})
			if writes != 0 {
				t.Fatal("Mac clipboard was written while local reads were denied")
			}
			if copiedWhileAway {
				local.Data = []byte("new phone copy")
			}
			want := local.Hash()
			focused = true
			if err := s.syncClipboard(); err != nil {
				t.Fatal(err)
			}
			if copiedWhileAway {
				if writes != 0 || local.Hash() != want || len(remote.clips) != 1 || remote.clips[0].Hash() != want {
					t.Fatal("copy made in another phone app was lost on return")
				}
			} else if writes != 1 || local.Hash() != mac.Hash() || len(remote.clips) != 0 {
				t.Fatal("deferred Mac copy did not reach the phone on return")
			}
		})
	}
}

func TestFirstMacReplyWithEmptyPhoneClipboard(t *testing.T) {
	remote := &clipboardRemote{enabled: true}
	s := &Input{c: remote}
	s.clipboard.read = func() (clip.Content, error) { return clip.Content{}, clip.ErrEmpty }
	var local clip.Content
	s.clipboard.write = func(value clip.Content) error { local = value.Clone(); return nil }
	mac := clip.Content{MIME: clip.Text, Data: []byte("Mac copy")}
	s.handleClipboard(&clipboardEvent{content: mac})
	if local.Hash() != mac.Hash() || len(remote.clips) != 0 {
		t.Fatal("empty phone clipboard did not accept the Mac copy")
	}
}

func TestPendingClipboardSurvivesOldMacReplyAndRetriesLatestCopy(t *testing.T) {
	remote := &clipboardRemote{enabled: true, fail: true}
	s := &Input{c: remote}
	local := clip.Content{MIME: clip.Text, Data: []byte("Android fresh copy")}
	s.clipboard.read = func() (clip.Content, error) { return local.Clone(), nil }
	s.clipboard.write = func(value clip.Content) error { local = value.Clone(); return nil }
	if s.syncClipboard() == nil {
		t.Fatal("expected startup offer to fail")
	}
	oldRetry := s.clipboard.generation
	s.handleClipboard(&clipboardEvent{content: clip.Content{MIME: clip.Text, Data: []byte("old Mac clipboard")}})
	if string(local.Data) != "Android fresh copy" {
		t.Fatal("old Mac reply erased the unsent Android copy")
	}
	local.Data = []byte("Android newer copy")
	_ = s.syncClipboard()
	remote.fail = false
	s.handleClipboard(&clipboardEvent{retry: oldRetry})
	if len(remote.clips) != 0 {
		t.Fatal("obsolete retry sent the previous copy")
	}
	s.handleClipboard(&clipboardEvent{retry: s.clipboard.generation})
	if len(remote.clips) != 1 || string(remote.clips[0].Data) != "Android newer copy" || s.clipboard.pending != nil {
		t.Fatal("newest unsent copy was not retried")
	}
}

func TestClipboardReadFailureDoesNotPasteStaleMacValue(t *testing.T) {
	remote := &clipboardRemote{enabled: true, testRemote: testRemote{events: make(chan inputEvent, 4)}}
	s := &Input{c: remote}
	s.cond = sync.NewCond(&s.mu)
	failures := make(chan error, 1)
	s.onClipboardError = func(err error) { failures <- err }
	s.clipboard.read = func() (clip.Content, error) { return clip.Content{}, clip.ErrEmpty }
	s.Keys([]rfb.Key{{Keysym: rfb.XKSuperL, Down: true}, {Keysym: 'v', Down: true}, {Keysym: 'v'}, {Keysym: rfb.XKSuperL}})
	done := make(chan struct{})
	go func() { defer close(done); s.run() }()
	defer func() { s.Close(); <-done }()
	select {
	case <-failures:
	case <-time.After(time.Second):
		t.Fatal("paste failure was silent")
	}
	for range 3 {
		select {
		case event := <-remote.events:
			if event.sym == 'v' && event.down {
				t.Fatal("failed local read pasted old remote data")
			}
		case <-time.After(time.Second):
			t.Fatal("paste failure lost a modifier release")
		}
	}
}

func TestDelayedMacNotificationDoesNotReplaceConfirmedLocalCopy(t *testing.T) {
	remote := &clipboardRemote{enabled: true}
	s := &Input{c: remote}
	local := clip.Content{MIME: clip.Text, Data: []byte("new Android copy")}
	s.clipboard.read = func() (clip.Content, error) { return local.Clone(), nil }
	s.clipboard.write = func(value clip.Content) error { local = value.Clone(); return nil }
	// Windows clocks can give successive time.Now calls the same timestamp.
	// Make the intended ordering explicit instead of depending on clock resolution.
	receivedBeforeSend := time.Now().Add(-time.Second)
	if err := s.syncClipboard(); err != nil {
		t.Fatal(err)
	}
	s.handleClipboard(&clipboardEvent{content: clip.Content{MIME: clip.Text, Data: []byte("old queued Mac copy")}, receivedAt: receivedBeforeSend})
	if string(local.Data) != "new Android copy" {
		t.Fatal("delayed UI callback erased the confirmed local copy")
	}
	s.handleClipboard(&clipboardEvent{content: clip.Content{MIME: clip.Text, Data: []byte("new Mac copy")}, receivedAt: s.clipboard.synchronizedAt.Add(time.Second)})
	if string(local.Data) != "new Mac copy" {
		t.Fatal("new Mac copy was suppressed along with stale notifications")
	}
}

func TestClipboardReadCompletesBeforePasteAndDoesNotBlockUI(t *testing.T) {
	remote := &clipboardRemote{enabled: true, testRemote: testRemote{events: make(chan inputEvent, 4)}}
	s := &Input{c: remote}
	s.cond = sync.NewCond(&s.mu)
	ready, release := make(chan struct{}), make(chan struct{})
	s.clipboard.read = func() (clip.Content, error) {
		close(ready)
		<-release
		return clip.Content{MIME: clip.Text, Data: []byte("fresh before paste")}, nil
	}
	s.Keys([]rfb.Key{{Keysym: rfb.XKSuperL, Down: true}, {Keysym: 'v', Down: true}, {Keysym: 'v'}, {Keysym: rfb.XKSuperL}})
	done := make(chan struct{})
	go func() { defer close(done); s.run() }()
	defer func() { s.Close(); <-done }()
	select {
	case <-ready:
	case <-time.After(time.Second):
		t.Fatal("paste did not read current clipboard")
	}
	if event := <-remote.events; event.sym != rfb.XKSuperL {
		t.Fatal("modifier ordering changed")
	}
	select {
	case <-remote.events:
		t.Fatal("paste key overtook clipboard")
	default:
	}
	close(release)
	select {
	case event := <-remote.events:
		if event.sym != 'v' || !event.down || len(remote.clips) != 1 {
			t.Fatal("paste did not follow clipboard send")
		}
	case <-time.After(time.Second):
		t.Fatal("paste remained blocked")
	}
}

func TestMacCopyThenPasteUsesRemoteUntilLocalClipboardChanges(t *testing.T) {
	remote := &clipboardRemote{enabled: true, testRemote: testRemote{events: make(chan inputEvent, 16)}}
	s := &Input{c: remote}
	s.cond = sync.NewCond(&s.mu)
	revision := 7
	s.clipboardRevision = func() (int, bool) { return revision, true }
	reads := 0
	s.clipboard.read = func() (clip.Content, error) {
		reads++
		return clip.Content{MIME: clip.Text, Data: []byte("local")}, nil
	}
	done := make(chan struct{})
	go func() { defer close(done); s.run() }()
	defer func() { s.Close(); <-done }()
	chord := func(letter uint32) {
		t.Helper()
		keys := []rfb.Key{{Keysym: rfb.XKSuperL, Down: true}, {Keysym: letter, Down: true}, {Keysym: letter}, {Keysym: rfb.XKSuperL}}
		s.Keys(keys)
		for _, k := range keys {
			select {
			case got := <-remote.events:
				if got.sym != k.Keysym || got.down != k.Down {
					t.Fatalf("lost remote shortcut: %+v", got)
				}
			case <-time.After(time.Second):
				t.Fatal("shortcut timed out")
			}
		}
	}
	chord('c')
	chord('v')
	if reads != 0 {
		t.Fatal("remote paste read local clipboard")
	}
	revision++
	chord('v')
	if reads != 1 {
		t.Fatal("local copy was not offered")
	}
}

type dictationRemote struct {
	clipboardRemote
	offered chan string
	accept  chan error
}

func (r *dictationRemote) SetClipboardConfirmed(c clip.Content) error {
	r.offered <- string(c.Data)
	return <-r.accept
}
func (r *dictationRemote) KeyEvents(keys []rfb.Key) error {
	for _, k := range keys {
		r.KeyEvent(k.Keysym, k.Down)
	}
	return nil
}
func TestMacDictationOnlyPastesConfirmedText(t *testing.T) {
	for _, scenario := range []string{"accept", "reject", "cancel"} {
		t.Run(scenario, func(t *testing.T) {
			r := &dictationRemote{offered: make(chan string, 1), accept: make(chan error, 1)}
			r.enabled = true
			r.events = make(chan inputEvent, 10)
			s := newInput(r)
			defer s.Close()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			done := make(chan error, 1)
			s.PasteText(ctx, "百度", func(err error) { done <- err })
			select {
			case text := <-r.offered:
				if text != "百度" {
					t.Fatal(text)
				}
			case <-time.After(time.Second):
				t.Fatal("missing offer")
			}
			if len(r.events) > 0 {
				t.Fatal("early paste")
			}
			if scenario == "cancel" {
				cancel()
			}
			if scenario == "reject" {
				r.accept <- clip.ErrUnsupported
			} else {
				r.accept <- nil
			}
			select {
			case err := <-done:
				if (err == nil) != (scenario == "accept") {
					t.Fatal(err)
				}
			case <-time.After(time.Second):
				t.Fatal("no result")
			}
			if scenario == "accept" {
				for i, sym := range []uint32{rfb.XKSuperL, 'v', 'v', rfb.XKSuperL} {
					select {
					case k := <-r.events:
						if k.sym != sym || k.down != (i < 2) {
							t.Fatal(k)
						}
					default:
						t.Fatal("missing key")
					}
				}
			}
			if len(r.events) > 0 {
				t.Fatal("unwanted input")
			}
		})
	}
}
