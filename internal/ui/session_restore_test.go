package ui

import (
	"strings"
	"testing"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/pkg/protocol/rfb"
	"github.com/dyike/mirage/internal/session"
)

func TestReplacementSessionCollapsesKeyboardAndRestoresChrome(t *testing.T) {
	for _, textEvents := range []bool{false, true} {
		previous, _ := retentionHarness(t, 1)
		previous.showNumbers, previous.showFn, previous.showInfo = true, true, true
		previous.hideBar, previous.barPlaced = true, true
		previous.barEdge, previous.barPosition = toolbarLeft, f32.Pt(fabEdgeInset+fabSize/2, 90)
		previous.screen.latch = map[uint32]bool{rfb.XKControlL: true}
		previous.panel = "display"
		s, h := toolbarHarness(t, 1)
		s.screen.textEvents = textEvents
		s.restoreControls(previous)
		h.frame()
		for _, name := range []string{"Keyboard", "Show toolbar"} {
			h.control(t, name, semantic.Button)
		}
		if hasSessionControl(h, "Connection information") || hasSessionControl(h, "Hide connection information") {
			t.Fatal("replacement left information outside the collapsed toolbar")
		}
		tapToolbarControl(t, h, "Show toolbar")
		h.control(t, "Back to controls", semantic.Button)
		if s.screen.keyboard || !s.keyboardCollapsed || s.showNumbers || s.showFn || s.barEdge != toolbarLeft || s.barPosition != previous.barPosition || !s.barPlaced {
			t.Fatal("replacement reopened keyboard rows or lost toolbar placement")
		}
		if s.screen.latched(rfb.XKControlL) || s.panel != "" {
			t.Fatal("replacement retained held modifiers or a stale popover")
		}
		tapToolbarControl(t, h, "Keyboard")
		tapToolbarControl(t, h, "Collapse key bar")
		next := &sessionView{screen: newScreen()}
		next.restoreControls(s)
		if next.screen.keyboard {
			t.Fatal("replacement reopened an explicitly closed keyboard")
		}
	}
}

func TestRefreshRetriesOnlyFailedAutoMacStream(t *testing.T) {
	s := &sessionView{conn: connection.Profile{Proto: connection.ProtocolMac, Quality: connection.QualityAuto}, client: &session.Client{}, media: rfb.MediaDiagnostics{Fallback: "busy"}}
	if !s.canRetryMedia() {
		t.Fatal("failed Auto stream cannot be retried")
	}
	s.media.Fallback = ""
	if s.canRetryMedia() {
		t.Fatal("refresh would disconnect active streaming")
	}
	s.media.Fallback = "busy"
	for _, quality := range []string{connection.QualitySmooth, connection.QualityClear} {
		s.conn.Quality = quality
		if s.canRetryMedia() {
			t.Fatal("refresh overrides selected quality")
		}
	}
	s.conn.Quality = connection.QualityAuto
	s.conn.Proto = connection.ProtocolVNC
	if s.canRetryMedia() {
		t.Fatal("VNC refresh starts Apple media negotiation")
	}
	message := mediaFallbackNotice("refused: type 1 sub-code 1 (busy: another viewer has the media stream)")
	if !strings.Contains(message, "another viewer") || !strings.Contains(message, "Refresh to retry") {
		t.Fatalf("busy notice omits the recovery action: %q", message)
	}
}
