//go:build !android

package skydive

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestComputerStepBounds(t *testing.T) {
	crop := image.Rect(100, 200, 2148, 1482)
	prefix := `{"id":1,"width":896,"height":576,`
	for _, f := range []string{
		`"action":"click","x":895,"y":575,"button":"right","count":2`,
		`"action":"move","x":0,"y":0`,
		`"action":"drag","from":[0,0],"to":[895,575]`,
		`"action":"scroll","dx":-448,"dy":288`,
		`"action":"key","keys":["cmd","shift","l"]`,
		`"action":"type","text":"  Hello, world!  "`,
		`"action":"wait","ms":500`,
	} {
		step, c, err := decodeStep(prefix+f+"}", crop)
		if err != nil {
			t.Fatal(f, err)
		}
		switch c.Kind {
		case "click":
			if step.Target != image.Pt(2147, 1481) || c.Button != 4 || c.Count != 2 {
				t.Fatal(step, c)
			}
		case "move":
			if step.Target != crop.Min {
				t.Fatal(step)
			}
		case "drag":
			if step.Target != crop.Min || c.End != image.Pt(2147, 1481) {
				t.Fatal(step, c)
			}
		case "scroll":
			if c.Delta != image.Pt(-1024, 641) {
				t.Fatal(c)
			}
		case "key":
			if len(c.Keys) != 6 || c.Keys[0].Keysym != 0xffeb || c.Keys[2].Keysym != 'l' || c.Keys[5].Down || c.Keys[5].Keysym != 0xffeb {
				t.Fatal(c)
			}
		case "type":
			if c.Text != "  Hello, world!  " {
				t.Fatal(c)
			}
		case "wait":
			if c.Wait != 500*time.Millisecond {
				t.Fatal(c)
			}
		}
	}
	for _, f := range []string{
		`"action":"address"`, `"action":"browser"`, `"action":"key","key":"address"`, `"action":"type","text":"x","submit":true`,
		`"action":"key","keys":["cmd","cmd","l"]`, `"action":"key","keys":["cmd"]`, `"action":"key","keys":["enter","l"]`,
		`"action":"click","x":896,"y":2`, `"action":"click","x":4,"y":3,"count":3`,
		`"action":"drag","from":[null,0],"to":[12,1]`, `"action":"drag","from":[0,0],"to":[12,576]`, `"action":"move","x":-1,"y":0`,
		`"action":"scroll","dx":0,"dy":-4097`, `"action":"wait","ms":5001`, `"action":"type","text":"bad\n"`,
		`"action":"done"`, `"action":"type","text":"hi","keys":["enter"]`,
	} {
		if _, _, err := decodeStep(prefix+f+"}", crop); err == nil {
			t.Error(f)
		}
	}
}

func TestMacFocusGuards(t *testing.T) {
	var obs observation
	shortcut := &Command{Kind: "key", Chord: "cmd+l"}
	paste := &Command{Kind: "type", Text: "https://example.org"}
	enter := &Command{Kind: "key", Chord: "enter"}
	if obs.permits(shortcut) || obs.permits(paste) {
		t.Fatal("accepted URL or shortcut on background browser")
	}
	blocked := observation{blocked: true, frame: image.NewRGBA(image.Rect(10, 20, 100, 90))}
	blocked = blocked.inspect(t.Context(), blocked.frame, &Command{Kind: "wait"})
	if blocked.permits(enter) || blocked.permits(&Command{Kind: "type", Text: "x"}) {
		t.Fatal("continued typing after rejected focus")
	}
	obs.browser = true
	if !obs.permits(shortcut) || obs.permits(paste) {
		t.Fatal("shortcut is not focus evidence")
	}
	obs.locationChanged = true
	if !obs.permits(paste) {
		t.Fatal("blocked new URL")
	}
	obs.pendingURL = paste.Text
	if obs.permits(enter) {
		t.Fatal("submitted unverified URL")
	}
	obs.url = "example.org"
	if !obs.permits(enter) {
		t.Fatal("correct URL blocked")
	}
	obs.browser = false
	if obs.permits(enter) {
		t.Fatal("submitted after focus loss")
	}
}

func TestComputerNeedsFinalLocalTurn(t *testing.T) {
	const observe = `{"id":1,"action":"observe"}`
	for _, tc := range []struct {
		name   string
		local  bool
		events []event
		want   int
	}{
		{"remote", false, []event{{"start", ""}, {"final", "帮我查一下"}, {"step", observe}}, 0},
		{"no start", true, []event{{"final", "输入内容"}, {"step", observe}}, 0},
		{"partial", true, []event{{"start", ""}, {"partial", "输入内容"}, {"step", observe}}, 0},
		{"no literal matching", true, []event{{"start", ""}, {"final", "输入内容"}, {"delta", "输入内容"}, {"done", ""}}, 0},
		{"stale", true, []event{{"start", ""}, {"final", "操作"}, {"step", observe}, {"start", ""}, {"step", observe}}, 1},
		{"duplicate", true, []event{{"start", ""}, {"final", "操作"}, {"step", observe}, {"step", observe}}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				u := websocket.Upgrader{}
				ws, e := u.Upgrade(w, r, nil)
				if e != nil {
					return
				}
				defer ws.Close()
				for _, ev := range tc.events {
					ws.WriteJSON(ev)
				}
			}))
			defer srv.Close()
			conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			var c *controlStream
			if tc.local {
				c = &controlStream{crop: image.Rect(0, 0, 40, 40)}
			}
			var steps []*Step
			receive(t.Context(), conn, func(s State) {
				if s.Command != nil {
					steps = append(steps, s.Step)
				}
			}, c)
			if len(steps) != tc.want {
				t.Fatal(steps)
			}
			for _, step := range steps {
				if step.Context.Err() == nil {
					t.Fatal("old step active")
				}
			}
		})
	}
}

func TestComputerFrameAfterCompletion(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	frame := image.NewRGBA(image.Rect(40, 80, 104, 112))
	c := &controlStream{capture: func() image.Image { return frame }, crop: frame.Bounds(), results: make(chan []byte, 1)}
	defer c.stop()
	state := State{Status: "Thinking…", Question: "我想看看现在屏幕上有什么"}
	var step *Step
	notify := func(s State) { step = s.Step }
	if err := c.dispatch(ctx, `{"id":5,"action":"observe"}`, state, notify); err != nil {
		t.Fatal(err)
	}
	const click = `{"id":6,"width":64,"height":32,"action":"click","x":10,"y":20}`
	if c.dispatch(ctx, click, state, notify) == nil {
		t.Fatal("overlap")
	}
	step.Complete <- true
	select {
	case b := <-c.results:
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(b[9:]))
		if err != nil || b[0] != 6 || binary.BigEndian.Uint64(b[1:]) != 5 || cfg.Width != 64 || cfg.Height != 32 {
			t.Fatal(cfg, err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := c.dispatch(ctx, click, state, notify); err != nil || step.Before != frame {
		t.Fatal(step, err)
	}
	step.Complete <- false
	select {
	case b := <-c.results:
		if len(b) != 9 {
			t.Fatal("failed step produced screenshot")
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}
