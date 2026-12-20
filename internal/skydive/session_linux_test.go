//go:build !android

package skydive

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestEndpoint(t *testing.T) {
	for raw, want := range map[string]string{"": DefaultEndpoint, " ws://localhost:9090/v1/ ": "ws://localhost:9090/v1/realtime", "wss://host": "wss://host/v1/realtime", "wss://host/perch": "wss://host/perch"} {
		cfg, err := (Config{Endpoint: raw}).Resolve()
		if err != nil || cfg.Endpoint != want || cfg.Model != DefaultModel {
			t.Fatalf("%q resolved to %+v, %v", raw, cfg, err)
		}
	}
	for _, raw := range []string{"http://host/v1/chat/completions", "file:///tmp", "ws://", "ws://name:pass@host", "ws://host?secret", "ws://host:65536"} {
		if _, err := (Config{Endpoint: raw}).Resolve(); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
}

func TestFramePayload(t *testing.T) {
	data, err := encodeFrame(image.NewRGBA(image.Rect(5, 10, 3845, 2170)))
	if err != nil || data[0] != 2 {
		t.Fatal(err)
	}
	info, err := jpeg.DecodeConfig(bytes.NewReader(data[1:]))
	if err != nil || info.Width != 1920 || info.Height != 1080 {
		t.Fatal(info, err)
	}
}

// A single connection must still carry both inputs while speech is playing.
func TestDuplex(t *testing.T) {
	bin := t.TempDir()
	for name, script := range map[string]string{
		"pw-cli":   "exit 1",
		"parecord": "while :; do head -c640 /dev/zero; sleep .02; done",
		"pacat":    "exec cat >/dev/null",
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+script+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		up := websocket.Upgrader{Subprotocols: []string{protocol}}
		conn, err := up.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		conn.SetReadDeadline(time.Now().Add(4 * time.Second))
		var hello struct {
			Model  string
			Source struct{ X, Y, Width, Height int }
		}
		if conn.ReadJSON(&hello) != nil || hello.Model != "demo" || hello.Source.X != 5 || hello.Source.Y != 10 || hello.Source.Width != 16 || hello.Source.Height != 16 {
			t.Error("bad hello")
			return
		}
		conn.WriteJSON(event{Kind: "ready"})
		for round := range 2 {
			var frames, mic int
			for frames == 0 || mic < 2 {
				kind, data, err := conn.ReadMessage()
				if err != nil || kind != websocket.BinaryMessage || len(data) < 2 {
					t.Error(err)
					return
				}
				switch data[0] {
				case 1:
					if len(data) != 641 {
						t.Error("PCM size")
					}
					mic++
				case 2:
					frames++
				default:
					t.Error("unknown packet")
				}
			}
			if round == 0 {
				conn.WriteJSON(event{"final", "问题"})
				conn.WriteJSON(event{"delta", "回答"})
				conn.WriteMessage(websocket.BinaryMessage, make([]byte, 882))
			} else {
				conn.WriteJSON(event{Kind: "start"})
				conn.WriteJSON(event{"partial", "打断"})
				<-ctx.Done()
			}
		}
	}))
	defer server.Close()
	cfg := Config{Endpoint: "ws" + strings.TrimPrefix(server.URL, "http"), Model: "demo", Crop: image.Rect(5, 10, 21, 26)}
	var spoke, interrupted bool
	err := Run(ctx, cfg, func() image.Image { return image.NewRGBA(cfg.Crop) }, func(s State) {
		if s.Status == "Speaking" && s.Answer == "回答" {
			spoke = true
		}
		if s.Question == "打断" && s.Answer == "" {
			interrupted = true
			cancel()
		}
	})
	if !spoke || !interrupted {
		t.Fatal(spoke, interrupted, err)
	}
}

func TestEchoSource(t *testing.T) {
	// Simulate PipeWire-Pulse registering its source after the first poll.
	bin := t.TempDir()
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("SKY_TEST", bin)
	for name, script := range map[string]string{
		"pw-cli": `echo "$*" >"$SKY_TEST/args"
exec sleep 10`,
		"pactl": `if test -f "$SKY_TEST/seen" && test -s "$SKY_TEST/args"; then
  device=$(sed -n 's/.*node.name = \([^ ]*\) .*/\1/p' "$SKY_TEST/args")
  printf '2\t%s\tPipeWire\n' "$device"
else
  touch "$SKY_TEST/seen"
  printf '1\tdefault_mic\tPipeWire\n'
fi`,
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+script+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	t.Setenv("PULSE_SOURCE", "my_mic")
	t.Setenv("PULSE_SINK", "my_out")
	source := echoSource(ctx)
	if !strings.HasPrefix(source, "mirage_skydive_") {
		t.Fatalf("unexpected input %q", source)
	}
	args, err := os.ReadFile(filepath.Join(bin, "args"))
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"aec/libspa-aec-webrtc", "monitor.mode = true", `target.object = "my_mic"`, `target.object = "my_out"`} {
		if !strings.Contains(string(args), part) {
			t.Errorf("missing %s in %s", part, args)
		}
	}
}

func TestBrowserAddress(t *testing.T) {
	const menu = "5\t1\t1\t1\t1\t2\t74\t33\t99\t19\t88\tChrome\n"
	const address = "5\t1\t1\t3\t1\t6\t423\t191\t159\t26\t82\texample.com\n"
	crop := image.Rect(100, 200, 2108, 385)
	if ok, box, _, ambiguous := browserAddress(menu+address, crop, 2); ambiguous || !ok || box != image.Rect(311, 295, 390, 308) {
		t.Fatal(ok, box)
	}
	if ok, box, _, ambiguous := browserAddress(address, crop, 2); ambiguous || ok || !box.Empty() {
		t.Fatal(ok, box)
	}
	if ok, box, _, ambiguous := browserAddress(menu+address+address, crop, 2); !ambiguous || !ok || !box.Empty() {
		t.Fatal(ok, box)
	}
}

func TestTextSessionNoMicrophone(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // No parecord or pacat.
	const q = "在百度搜索 sky dy"
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		up := websocket.Upgrader{Subprotocols: []string{protocol}}
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer c.Close()
		var hello struct{ TextOnly, ComputerUse bool }
		if c.ReadJSON(&hello) != nil || !hello.TextOnly || !hello.ComputerUse {
			t.Error("missing mode")
			return
		}
		c.WriteJSON(map[string]any{"kind": "ready", "textOnly": true, "computerUse": true, "actionSchema": 2})
		kind, data, err := c.ReadMessage()
		if err != nil || kind != websocket.BinaryMessage || string(data) != "\x07"+q {
			t.Error(data, err)
			return
		}
		c.WriteJSON(event{Kind: "start"})
		c.WriteJSON(event{Kind: "final", Text: q})
		c.WriteJSON(event{Kind: "step", Text: `{"id":1,"action":"observe"}`})
		_, data, err = c.ReadMessage()
		if err != nil || len(data) < 10 || data[0] != 6 {
			t.Error("missing screenshot", err)
			return
		}
		c.WriteJSON(event{Kind: "delta", Text: "已收到截图"})
		c.WriteJSON(event{Kind: "done"})
		<-ctx.Done()
	}))
	defer server.Close()
	in := make(chan string, 1)
	in <- q
	img := image.NewRGBA(image.Rect(0, 0, 32, 32))
	got := make(chan State, 1)
	cfg := Config{Text: in, Model: DefaultModel, Endpoint: "ws" + strings.TrimPrefix(server.URL, "http"), Crop: img.Bounds()}
	err := Run(ctx, cfg, func() image.Image { return img }, func(s State) {
		if s.Step != nil {
			s.Step.Complete <- true
		}
		if s.Status == "Text" && s.Answer != "" {
			got <- s
			cancel()
		}
	})
	select {
	case s := <-got:
		if s.Question != q || s.Answer != "已收到截图" {
			t.Error(s)
		}
	default:
		t.Fatal("text turn did not complete", err)
	}
}

// A focused address can be invisible to Tesseract's sparse-text pass.
// A second segmentation mode may fill a gap but must never override a
// different or ambiguous reading.
func TestBrowserAddressRetry(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("XDG_CACHE_HOME", dir)
	const ocr = `#!/bin/sh
/bin/cat >/dev/null
printf '5\t1\t1\t1\t1\t2\t74\t33\t99\t19\t88\tChrome\n'
address() { printf '5\t1\t1\t3\t1\t6\t423\t191\t159\t26\t82\t%s\n' "$1"; }
if [ "$8" = "6" ]; then address example.com
elif [ "$SPARSE" = "conflict" ]; then address other.org
elif [ "$SPARSE" = "ambiguous" ]; then address other.org; address example.com
fi
`
	if err := os.WriteFile(filepath.Join(dir, "tesseract"), []byte(ocr), 0700); err != nil {
		t.Fatal(err)
	}
	frame := image.NewRGBA(image.Rect(0, 0, 2008, 1299))
	for _, tc := range []struct {
		mode   string
		verify bool
		want   string
	}{
		{"missing", false, ""}, {"missing", true, "example.com"}, {"conflict", true, "other.org"}, {"ambiguous", true, ""},
	} {
		t.Setenv("SPARSE", tc.mode)
		active, _, got, err := browserInfo(t.Context(), frame, tc.verify)
		if err != nil || !active || got != tc.want {
			t.Fatalf("%+v: active=%v url=%q err=%v", tc, active, got, err)
		}
	}
}
