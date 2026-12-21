//go:build !android

package skydive

import (
	"context"
	"encoding/binary"
	"image"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// Use the real codec with synthetic PCM and changing pixels. Nothing from
// the host desktop, microphone or speakers participates in this test.
func TestLiveDuplex(t *testing.T) {
	if err := exec.Command("pkg-config", "--exists", "libavcodec", "libavutil", "libswscale").Run(); err != nil {
		t.Skip("FFmpeg headers unavailable")
	}
	bin := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", bin)
	if out, err := exec.Command("../../scripts/setup-skydive", "--video-only").CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	for name, script := range map[string]string{"pw-cli": "exit 1", "parecord": "while :; do head -c640 /dev/zero; sleep .02; done", "pacat": "exec cat >/dev/null"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+script+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	spoke, interrupted := make(chan struct{}, 1), make(chan struct{}, 1)
	stepCtx := make(chan context.Context, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		up := websocket.Upgrader{Subprotocols: []string{protocol}}
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer c.Close()
		c.SetReadDeadline(time.Now().Add(5 * time.Second))
		var hello struct {
			ScreenStream string
			ComputerUse  bool
		}
		if c.ReadJSON(&hello) != nil || !hello.ComputerUse || hello.ScreenStream != liveCodec {
			t.Error("no HEVC offer")
			return
		}
		c.WriteJSON(map[string]any{"kind": "ready", "actionSchema": 2, "computerUse": true, "screenStream": liveCodec, "screenWidth": 128, "screenHeight": 96})
		readUntil := func(wantID uint64) bool {
			var mic, frames int
			var marker, ack bool
			for mic < 4 || frames < 2 || wantID != 0 && !ack {
				typ, msg, err := c.ReadMessage()
				if err != nil || typ != websocket.BinaryMessage || len(msg) < 9 {
					t.Error("read", err)
					return false
				}
				switch msg[0] {
				case 1:
					mic++
				case 9:
					if len(msg) > 9 {
						frames++
					}
					if id := binary.BigEndian.Uint64(msg[1:]); id != 0 {
						if id != wantID || marker {
							t.Error("bad marker", id)
							return false
						}
						marker = true
					}
				case 10:
					if !marker || binary.BigEndian.Uint64(msg[1:]) != wantID || len(msg) != 10 {
						t.Error("ack before marker")
						return false
					}
					ack = true
				default:
					t.Error("unexpected video/step format", msg[0])
					return false
				}
			}
			return true
		}
		if !readUntil(0) {
			return
		}
		c.WriteJSON(event{"start", ""})
		c.WriteJSON(event{"final", "test"})
		c.WriteJSON(event{"step", `{"id":1,"action":"observe"}`})
		if !readUntil(1) {
			return
		}
		c.WriteJSON(event{"step", `{"id":2,"action":"wait","ms":3000,"width":128,"height":96}`})
		if !readUntil(0) {
			return
		}
		// A new turn must cancel the still pending action even though video continues.
		c.WriteJSON(event{"start", ""})
		c.WriteJSON(event{"final", "question"})
		c.WriteJSON(event{"delta", "reply"})
		c.WriteMessage(websocket.BinaryMessage, make([]byte, 882))
		if !readUntil(0) {
			return
		}
		c.WriteJSON(event{"start", ""})
		c.WriteJSON(event{"partial", "interrupt"})
		<-ctx.Done()
	}))
	defer server.Close()
	cfg := Config{Endpoint: "ws" + strings.TrimPrefix(server.URL, "http"), Model: DefaultModel, Crop: image.Rect(10, 15, 138, 111)}
	var shade byte
	err := Run(ctx, cfg, func() image.Image {
		img := image.NewRGBA(cfg.Crop)
		shade += 32
		for i := range img.Pix {
			img.Pix[i] = shade
		}
		return img
	}, func(s State) {
		if s.Step != nil {
			if s.Command.Kind == "wait" {
				stepCtx <- s.Step.Context
			}
			s.Step.Complete <- true
		}
		if s.Status == "Speaking" {
			if len(stepCtx) != 1 || (<-stepCtx).Err() == nil {
				t.Error("previous operation survived interruption")
			}
			spoke <- struct{}{}
		}
		if s.Question == "interrupt" {
			interrupted <- struct{}{}
			cancel()
		}
	})
	cancel()
	if len(spoke) != 1 || len(interrupted) != 1 {
		t.Fatalf("incomplete duplex exchange: %v", err)
	}
}
