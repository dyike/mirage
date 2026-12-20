package session

import (
	"context"
	"errors"
	"runtime"
	"time"

	"github.com/dyike/mirage/internal/inputtrace"
	"github.com/dyike/mirage/pkg/clip"
	"github.com/dyike/mirage/pkg/protocol/rfb"
	"github.com/dyike/mirage/pkg/systemclipboard"
)

type richClipboardTarget interface {
	RichClipboard() bool
	SetClipboard(clip.Content) error
}

type clipboardEvent struct {
	dictation  context.Context
	complete   func(error)
	paste      chan error // explicit paste barrier, ordered after earlier clipboard events
	content    clip.Content
	ignore     bool
	retry      uint64
	receivedAt time.Time
}

type clipboardState struct {
	last           [32]byte
	known          bool
	modifiers      uint8
	observed       [32]byte
	observedKnown  bool
	read           func() (clip.Content, error)
	readForSync    func() (clip.Content, error)
	write          func(clip.Content) error
	pending        *clip.Content
	deferred       *clip.Content // remote update waiting for native clipboard access
	generation     uint64
	retries        int
	retryQueued    bool
	synchronizedAt time.Time
}

func (s *Input) RichClipboard() bool {
	if s == nil {
		return false
	}
	target, ok := s.c.(richClipboardTarget)
	return ok && target.RichClipboard()
}

// SyncClipboard schedules background synchronization. Only an explicit paste
// waits for the current clipboard; clicks and ordinary keys never wait for it.
func (s *Input) SyncClipboard() {
	// Android announces clipboard reads. Focus changes and canvas taps are
	// not paste requests; PasteLocal and paste shortcuts read explicitly.
	// Remote clipboard events still run through their conflict handling.
	if runtime.GOOS == "android" {
		return
	}
	if s.RichClipboard() {
		s.push(inputEvent{clip: &clipboardEvent{}})
	}
}

func (s *Input) queueClipboard(event *clipboardEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.done {
		return
	}
	if n := len(s.clipboardQueue); n > 0 && clipboardReadEvent(inputEvent{clip: event}) && clipboardReadEvent(inputEvent{clip: s.clipboardQueue[n-1]}) {
		return // One pending read is enough while a slow native read is running.
	}
	s.clipboardQueue = append(s.clipboardQueue, event)
	s.clipboardCond.Signal()
}

func (s *Input) runClipboard() {
	for {
		s.mu.Lock()
		for len(s.clipboardQueue) == 0 && !s.done {
			s.clipboardCond.Wait()
		}
		if s.done {
			s.clipboardQueue = nil
			s.mu.Unlock()
			return
		}
		event := s.clipboardQueue[0]
		s.clipboardQueue[0] = nil
		s.clipboardQueue = s.clipboardQueue[1:]
		s.mu.Unlock()
		if event.dictation != nil {
			event.paste <- s.pasteDictation(event)
		} else if event.paste != nil {
			event.paste <- s.syncClipboardForInput(true)
		} else {
			s.handleClipboard(event)
		}
	}
}

func (s *Input) RemoteClipboard(content clip.Content) {
	s.RemoteClipboardAt(content, time.Now())
}

// RemoteClipboardAt keeps the receive time across a delayed UI callback.
func (s *Input) RemoteClipboardAt(content clip.Content, receivedAt time.Time) {
	if s.RichClipboard() {
		s.push(inputEvent{clip: &clipboardEvent{content: content.Clone(), receivedAt: receivedAt}})
	}
}

// Local diagnostics are copied for the user, not offered to the remote Mac.
func (s *Input) IgnoreClipboardText(text string) {
	if s.RichClipboard() {
		s.push(inputEvent{clip: &clipboardEvent{ignore: true, content: clip.Content{MIME: clip.Text, Data: []byte(text)}}})
	}
}

func (s *Input) handleClipboard(event *clipboardEvent) {
	if !s.RichClipboard() {
		return
	}
	if event.retry != 0 {
		if event.retry != s.clipboard.generation || s.clipboard.pending == nil {
			return
		}
		s.clipboard.retryQueued = false
		s.clipboard.retries++
		_ = s.offerClipboard(*s.clipboard.pending)
		return
	}
	if event.ignore {
		s.clearPendingClipboard()
		s.clipboard.deferred = nil
		s.clipboard.last, s.clipboard.known = event.content.Hash(), true
		s.clipboard.observedKnown = false
		return
	}
	if event.content.MIME == "" {
		s.syncClipboard()
		return
	}
	if !event.receivedAt.IsZero() && event.receivedAt.Before(s.clipboard.synchronizedAt) {
		return
	}
	content, err := event.content.Normalize()
	if err != nil {
		return
	}
	hash := content.Hash()
	if pending := s.clipboard.pending; pending != nil {
		// A failed local offer still belongs to the user. In particular,
		// the Mac's startup reply must not erase it while video starts.
		if hash == pending.Hash() {
			s.clipboard.last, s.clipboard.known = hash, true
			s.clipboard.synchronizedAt = time.Now()
			s.clearPendingClipboard()
		}
		return
	}
	if s.clipboard.known && hash == s.clipboard.last {
		s.clipboard.deferred = nil
		return
	}
	local, err := s.readClipboard()
	if err != nil && !errors.Is(err, clip.ErrEmpty) {
		// Android denies reads while unfocused. Writing then would erase a
		// copy made in another app before we can inspect it on return.
		owned := content.Clone()
		s.clipboard.deferred = &owned
		return
	}
	if err == nil && (!s.clipboard.known || local.Hash() != s.clipboard.last) {
		// This also applies to the first Mac reply after reconnecting: no
		// baseline yet does not mean the phone clipboard can be discarded.
		s.clipboard.deferred = nil
		if local.Hash() == hash {
			s.clipboard.last, s.clipboard.known = hash, true
		} else {
			_ = s.offerClipboard(local)
		}
		return
	}
	s.applyRemoteClipboard(content)
}

func (s *Input) applyRemoteClipboard(content clip.Content) error {
	write := s.clipboard.write
	if write == nil {
		write = systemclipboard.Write
	}
	if err := write(content); err != nil {
		owned := content.Clone()
		s.clipboard.deferred = &owned
		return err
	}
	s.clipboard.last, s.clipboard.known = content.Hash(), true
	s.clipboard.observedKnown = false
	s.clipboard.deferred = nil
	return nil
}

func (s *Input) readClipboard() (clip.Content, error) {
	content, err := s.readNativeClipboard(false)
	if err != nil {
		return clip.Content{}, err
	}
	return content.Normalize()
}

func (s *Input) readNativeClipboard(explicitPaste bool) (clip.Content, error) {
	read := s.clipboard.read
	if !explicitPaste {
		if s.clipboard.readForSync != nil {
			read = s.clipboard.readForSync
		} else if read == nil {
			read = systemclipboard.ReadForSync
		}
	}
	if read == nil {
		read = systemclipboard.Read
	}
	return read()
}

func (s *Input) syncClipboard() error {
	return s.syncClipboardForInput(false)
}

// Only a paste needs to wait for remote acceptance. Ordinary synchronization
// runs on the clipboard worker, separate from mouse motion and key delivery.
func (s *Input) syncClipboardForInput(confirm bool) error {
	started := time.Now()
	defer func() { inputtrace.Printf("clipboard sync confirm=%v elapsed=%v", confirm, time.Since(started)) }()
	if !s.RichClipboard() {
		return clip.ErrUnsupported
	}
	content, err := s.readNativeClipboard(confirm)
	if err != nil {
		if errors.Is(err, clip.ErrEmpty) && s.clipboard.deferred != nil {
			return s.applyRemoteClipboard(*s.clipboard.deferred)
		}
		return err
	}
	if len(content.Data) > clip.MaxBytes {
		return errors.New("clipboard is too large")
	}
	rawHash := content.Hash()
	if !confirm && s.clipboard.deferred == nil && s.clipboard.observedKnown && rawHash == s.clipboard.observed {
		s.clearPendingClipboard()
		return nil
	}
	content, err = content.Normalize()
	if err != nil {
		return err
	}
	hash := content.Hash()
	if s.clipboard.deferred != nil {
		if s.clipboard.known && hash == s.clipboard.last {
			return s.applyRemoteClipboard(*s.clipboard.deferred)
		}
		// The user copied locally while we could not read. It takes priority
		// over the Mac update retained while the app was in the background.
		s.clipboard.deferred = nil
	}
	if !confirm && s.clipboard.known && hash == s.clipboard.last {
		s.clearPendingClipboard()
		s.clipboard.observed, s.clipboard.observedKnown = rawHash, true
		return nil
	}
	if err = s.offerClipboard(content, confirm); err == nil {
		s.clipboard.observed, s.clipboard.observedKnown = rawHash, true
	}
	return err
}

func (s *Input) clearPendingClipboard() {
	s.clipboard.pending = nil
	s.clipboard.generation++
	s.clipboard.retryQueued = false
	s.clipboard.retries = 0
}

func (s *Input) offerClipboard(content clip.Content, waitForAcceptance ...bool) error {
	send := s.c.(richClipboardTarget).SetClipboard
	if confirmed, ok := s.c.(interface{ SetClipboardConfirmed(clip.Content) error }); ok && len(waitForAcceptance) > 0 && waitForAcceptance[0] {
		send = confirmed.SetClipboardConfirmed
	}
	if err := send(content); err != nil {
		if s.clipboard.pending == nil || s.clipboard.pending.Hash() != content.Hash() {
			s.clearPendingClipboard()
			owned := content.Clone()
			s.clipboard.pending = &owned
		}
		// Retries run on the clipboard worker. The timer only queues an event,
		// so closing the session or replacing a copy safely invalidates it.
		if s.cond != nil && !s.clipboard.retryQueued && s.clipboard.retries < 3 {
			s.clipboard.retryQueued = true
			generation := s.clipboard.generation
			time.AfterFunc(150*time.Millisecond, func() {
				s.push(inputEvent{clip: &clipboardEvent{retry: generation}})
			})
		}
		return err
	}
	s.clearPendingClipboard()
	s.clipboard.last, s.clipboard.known = content.Hash(), true
	s.clipboard.synchronizedAt = time.Now()
	s.clipboard.observedKnown = false
	s.clipboard.deferred = nil
	return nil
}

func (s *Input) isPaste(e inputEvent) bool {
	return e.isKey && e.down && (e.sym == 'v' || e.sym == 'V') && s.clipboard.modifiers != 0 && s.RichClipboard()
}

func (s *Input) trackClipboardModifier(e inputEvent) {
	var mask uint8
	switch e.sym {
	case rfb.XKControlL:
		mask = 1
	case rfb.XKControlL + 1: // Control_R
		mask = 2
	case rfb.XKSuperL:
		mask = 4
	case rfb.XKSuperL + 1: // Super_R
		mask = 8
	}
	if e.down {
		s.clipboard.modifiers |= mask
	} else {
		s.clipboard.modifiers &^= mask
	}
}

// A Command-C/X followed by Command-V on the Mac should use the Mac's
// pasteboard even when iPadOS hasn't allowed passive synchronization.
func (s *Input) trackRemoteCopy(e inputEvent) {
	if !e.down || s.clipboardRevision == nil || s.clipboard.modifiers&12 == 0 {
		return
	}
	switch e.sym {
	case 'c', 'C', 'x', 'X':
		if s.RichClipboard() {
			s.remoteCopyRevision, s.remoteCopy = s.clipboardRevision()
		}
	}
}

func (s *Input) pasteRemoteCopy(e inputEvent) bool {
	if !s.remoteCopy || e.localPaste {
		s.remoteCopy = false
		return false
	}
	revision, ok := s.clipboardRevision()
	s.remoteCopy = ok && revision == s.remoteCopyRevision
	return s.remoteCopy
}

// PasteText queues a Mac text commit in input order without reading or
// modifying the Linux clipboard. A failed offer must never paste old data.
func (s *Input) PasteText(ctx context.Context, text string, complete func(error)) {
	s.push(inputEvent{clip: &clipboardEvent{
		dictation: ctx, complete: complete, paste: make(chan error, 1),
		content: clip.Content{MIME: clip.Text, Data: []byte(text)},
	}})
}

// Both queues are held at this event. A background clipboard sync cannot
// replace the text between the Mac's confirmation and Command-V.
func (s *Input) pasteDictation(event *clipboardEvent) error {
	target, ok := s.c.(interface {
		SetClipboardConfirmed(clip.Content) error
		KeyEvents([]rfb.Key) error
	})
	if !ok || !s.RichClipboard() {
		return clip.ErrUnsupported
	}
	if err := event.dictation.Err(); err != nil {
		return err
	}
	if err := target.SetClipboardConfirmed(event.content); err != nil {
		return err
	}
	s.clearPendingClipboard()
	s.clipboard.synchronizedAt = time.Now()
	s.clipboard.last, s.clipboard.known = event.content.Hash(), true
	select {
	case <-s.stopped:
		return context.Canceled
	case <-event.dictation.Done():
		return event.dictation.Err()
	default:
	}
	return target.KeyEvents([]rfb.Key{
		{Keysym: rfb.XKSuperL, Down: true}, {Keysym: 'v', Down: true},
		{Keysym: 'v'}, {Keysym: rfb.XKSuperL},
	})
}
