//go:build !android

package ui

import (
	"image"
	"testing"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/skydive"
	"github.com/dyike/mirage/internal/store"
	"github.com/dyike/mirage/pkg/protocol/rfb"
)

func TestSkydiveTitleAndViewLock(t *testing.T) {
	s, h := toolbarHarness(t, 1)
	s.a.desktop = true
	s.sidebarCollapsed = true
	h.root = s.a.WindowContent()
	for _, proto := range []string{connection.ProtocolMac, connection.ProtocolVNC, connection.ProtocolRDP} {
		s.conn.Proto = proto
		for _, width := range []int{600, 1280} {
			h.size = image.Pt(width, 500)
			h.frame()
			if proto == connection.ProtocolRDP {
				if hasSessionControl(h, "Start Skydive") {
					t.Fatal("available in RDP")
				}
				continue
			}
			tabs := h.control(t, "Session tabs", semantic.Unknown)
			voice := h.control(t, "Start Skydive", semantic.Button)
			more := h.control(t, "Session tools", semantic.Button)
			if tabs.Max.X > voice.Min.X || voice.Max.X > more.Min.X || voice.Dy() != more.Dy() {
				t.Fatal(tabs, voice, more)
			}
		}
	}
	s.conn.Proto = connection.ProtocolMac
	scr := s.screen
	scr.onCanvas = s.remoteCanvas
	scr.zoom = 2
	stopped := false
	s.skydive = &skydiveSession{cancel: func() { stopped = true }, size: image.Pt(scr.uiW, scr.uiH), crop: scr.displayBounds(), zoom: scr.zoom}
	scr.viewLocked = true
	scr.setZoom(3)
	scr.setDisplayMode(displayFill)
	scr.pan = f32.Pt(120, 60)
	h.size = image.Pt(700, 420)
	h.frame()
	h.click(t, "Session tools", semantic.Button)
	if hasSessionControl(h, "Zoom") || hasSessionControl(h, "Display settings") || scr.zoom != 1 || scr.viewMode != displayFit || scr.pan != (f32.Point{}) || s.resizeTimer != nil {
		t.Fatal("locked view could be changed")
	}
	h.click(t, "Stop Skydive", semantic.Button)
	if !stopped || s.skydive != nil || scr.viewLocked || scr.zoom != 2 {
		t.Fatal("view not restored")
	}
	if s.resizeTimer != nil {
		s.resizeTimer.Stop()
	}
	if len(scr.input.(*recordedInput).q) != 0 {
		t.Fatal("local controls sent remote input")
	}
}

func TestSkydiveSettingsPersistOnlyOnValidSave(t *testing.T) {
	a := testApp(t)
	a.desktop = true
	a.openSettings()
	s := a.settings
	s.openSkydive()
	s.sky.Endpoint = "wss://name:secret@server"
	s.saveSkydive()
	if s.skyError == "" || a.store.PreferencesSnapshot().SkydiveEndpoint != "" {
		t.Fatal("invalid URL saved")
	}
	s.sky.Endpoint = "ws://127.0.0.1:9999/v1"
	s.sky.Model = "demo"

	s.saveSkydive()
	got := store.OpenAt(a.store.Directory()).PreferencesSnapshot()
	if got.SkydiveEndpoint != "ws://127.0.0.1:9999/v1/realtime" || got.SkydiveModel != "demo" {
		t.Fatalf("wrong settings %+v", got)
	}
}

func TestSkydiveStopsOnSwitchAndDisconnect(t *testing.T) {
	for _, disconnect := range []bool{false, true} {
		s, _ := toolbarHarness(t, 1)
		s.a.desktop = true
		stopped := 0
		s.screen.viewLocked = true
		s.skydive = &skydiveSession{cancel: func() { stopped++ }, zoom: 1}
		if disconnect {
			s.a.closeSession(s)
		} else {
			s.a.selectSession(&sessionView{a: s.a, screen: touchScreen()})
		}
		if stopped != 1 || s.skydive != nil || s.screen.viewLocked {
			t.Fatalf("disconnect=%t, session retained", disconnect)
		}
	}
}

func TestSkydiveCaptionSurvivesInterruption(t *testing.T) {
	s, h := toolbarHarness(t, 1)
	s.a.desktop = true
	s.sidebarCollapsed = true
	h.root = s.a.WindowContent()
	h.size = image.Pt(700, 420)
	v := &skydiveSession{cancel: func() {}, host: "127.0.0.1:8080", size: image.Pt(s.screen.uiW, s.screen.uiH), crop: s.screen.displayBounds()}
	s.skydive = v
	v.update(skydive.State{Question: "一", Answer: "答"})
	v.update(skydive.State{Question: "一", Answer: "答案一"})
	for _, state := range []skydive.State{{Status: "Listening"}, {Status: "Listening", Question: "二"}, {Status: "Thinking…", Question: "二", Answer: " "}} {
		v.update(state)
		if len(v.replies) != 1 || v.replies[0].Answer != "答案一" {
			t.Fatal(v.replies)
		}
	}
	v.update(skydive.State{Status: "Speaking", Question: "二", Answer: "答案二"})
	h.frame()
	h.click(t, "Previous answer", semantic.Button)
	v.update(skydive.State{Status: "Listening"})
	v.update(skydive.State{Status: "Speaking", Question: "三", Answer: "答案三"})
	if v.offset != 2 || v.replies[len(v.replies)-1-v.offset].Answer != "答案一" {
		t.Fatal(v.offset, v.replies)
	}
	h.frame()
	h.click(t, "Next answer", semantic.Button)
	if v.offset != 1 {
		t.Fatal(v.offset)
	}
	for range 10 {
		v.update(skydive.State{})
		v.update(skydive.State{Answer: "新答案"})
	}
	if len(v.replies) != 8 || v.offset != 7 {
		t.Fatal(v.offset, len(v.replies))
	}
}

func TestSkydiveUsesRemoteInput(t *testing.T) {
	s, _ := toolbarHarness(t, 1)
	s.a.desktop = true
	s.conn.Proto = connection.ProtocolMac
	scr := s.screen
	scr.viewLocked = true
	in := scr.input.(*recordedInput)
	v := &skydiveSession{crop: scr.displayBounds()}
	s.skydive = v
	pos := v.crop.Min.Add(v.crop.Size().Div(2))
	send := func(c skydive.Command) { in.q = nil; s.sendSkydive(v, &c, pos) }
	send(skydive.Command{Kind: "click", Button: rfb.ButtonRight, Count: 2})
	if len(in.q) != 5 || in.q[1].buttons != rfb.ButtonRight || in.q[3].buttons != rfb.ButtonRight || in.q[4].buttons != 0 {
		t.Fatal(in.q)
	}
	send(skydive.Command{Kind: "move"})
	if len(in.q) != 1 || in.q[0].buttons != 0 || in.q[0].pos != pos {
		t.Fatal(in.q)
	}
	end := v.crop.Min
	send(skydive.Command{Kind: "drag", End: end})
	if len(in.q) < 4 || in.q[1].buttons != rfb.ButtonLeft || in.q[len(in.q)-2].pos != end || in.q[len(in.q)-1].buttons != 0 {
		t.Fatal(in.q)
	}
	send(skydive.Command{Kind: "scroll", Delta: image.Pt(-100, 500)})
	if len(in.q) != 12 || in.q[0].buttons != rfb.ButtonWheelLeft || in.q[2].buttons != rfb.ButtonWheelDown || in.q[2].pos != end {
		t.Fatal(in.q)
	}
	key := skydive.Command{Kind: "key", Keys: []rfb.Key{{Keysym: rfb.XKReturn, Down: true}, {Keysym: rfb.XKReturn}}}
	send(key)
	if len(in.q) != 2 || in.q[0].sym != rfb.XKReturn || !in.q[0].down || in.q[1].down {
		t.Fatal(in.q)
	}
	scr.buttons = rfb.ButtonLeft
	send(key)
	if len(in.q) != 0 {
		t.Fatal(in.q)
	}
	scr.buttons = 0
	s.skydive = nil
	send(key)
	if len(in.q) != 0 {
		t.Fatal(in.q)
	}
}

type stepInput struct{ recordedInput }

func (in *stepInput) EditRevision() uint64 { return uint64(len(in.q)) }
func (*stepInput) Written() <-chan bool    { ch := make(chan bool, 1); ch <- true; return ch }

func TestSkydiveStepStopsAfterManualInput(t *testing.T) {
	s, _ := toolbarHarness(t, 1)
	s.a.desktop = true
	s.conn.Proto = connection.ProtocolMac
	s.screen.viewLocked = true
	in := &stepInput{}
	s.screen.input = in
	v := &skydiveSession{crop: s.screen.displayBounds()}
	s.skydive = v
	run := func(kind string) bool {
		step := &skydive.Step{Target: v.crop.Min.Add(v.crop.Size().Div(2)), Complete: make(chan bool, 1)}
		s.skydiveControl(t.Context(), v, nil, &skydive.Command{Kind: kind, Text: "sky dy", Keys: []rfb.Key{{Keysym: rfb.XKReturn, Down: true}, {Keysym: rfb.XKReturn}}}, step)
		select {
		case ok := <-step.Complete:
			return ok
		case <-time.After(time.Second):
			t.Fatal("step timed out")
			return false
		}
	}
	if !run("observe") || !run("type") || len(in.q) != 12 {
		t.Fatal(in.q)
	}
	in.Key('x', true)
	if run("key") || len(in.q) != 13 {
		t.Fatal("submitted despite intervening input", in.q)
	}
	if !run("observe") || !run("key") || len(in.q) != 15 || in.q[13].sym != rfb.XKReturn || !in.q[13].down || in.q[14].down {
		t.Fatal(in.q)
	}
}
