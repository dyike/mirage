//go:build !android

package skydive

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/dyike/mirage/internal/inputtrace"
	"github.com/gorilla/websocket"
)

const protocol = "perch.realtime.v1"

func Run(ctx context.Context, cfg Config, capture func() image.Image, notify func(State)) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	dialer := websocket.Dialer{HandshakeTimeout: 12 * time.Second, Subprotocols: []string{protocol}}
	headers := http.Header{}
	if key := os.Getenv("MIRAGE_SKYDIVE_API_KEY"); key != "" {
		headers.Set("Authorization", "Bearer "+key)
	}
	ws, resp, err := dialer.DialContext(ctx, cfg.Endpoint, headers)
	// Switching input modes replaces a session. Give the previous projector
	// a moment to release the server's single session slot.
	for i := 0; i < 4 && err != nil && resp != nil && resp.StatusCode == http.StatusTooManyRequests; i++ {
		resp.Body.Close()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(150 * time.Millisecond):
		}
		ws, resp, err = dialer.DialContext(ctx, cfg.Endpoint, headers)
	}
	if err != nil {
		if resp != nil {
			return fmt.Errorf("Perch realtime · HTTP %d", resp.StatusCode)
		}
		return fmt.Errorf("无法连接 Perch 实时服务 %s · %w", cfg.Host(), err)
	}
	defer ws.Close()
	if ws.Subprotocol() != protocol {
		return errors.New("服务不支持 Perch 双向音视频协议")
	}
	stop := context.AfterFunc(ctx, func() { ws.Close() })
	defer stop()
	ws.SetReadLimit(64 << 10)
	ws.SetWriteDeadline(time.Now().Add(5 * time.Second))
	// Custom remote inference endpoints are never granted keyboard access.
	u, _ := url.Parse(cfg.Endpoint)
	remote, ok := ws.RemoteAddr().(*net.TCPAddr)
	local := ok && remote.IP.IsLoopback() && (u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback())
	request := map[string]any{"model": cfg.Model, "computerUse": local}
	if local {
		request["actionSchema"] = 2
		request["screenStream"] = liveCodec
		request["os"] = "unknown"
		if cfg.Mac {
			request["os"] = "macOS"
		}
	}
	if cfg.Text != nil {
		if !local {
			return errors.New("文字操作需要本机 Perch")
		}
		request["textOnly"] = true
	}
	if b := cfg.Crop; !b.Empty() {
		request["source"] = map[string]int{"x": b.Min.X, "y": b.Min.Y, "width": b.Dx(), "height": b.Dy()}
	}
	if err := ws.WriteJSON(request); err != nil {
		return err
	}
	var hello struct {
		Kind, Text                string
		ComputerUse               bool
		ActionSchema              int
		TextOnly                  bool
		PointerTrace              bool
		ScreenStream              string
		ScreenWidth, ScreenHeight int
	}
	ws.SetReadDeadline(time.Now().Add(15 * time.Second))
	if err := ws.ReadJSON(&hello); err != nil {
		return err
	}
	if hello.Kind != "ready" {
		return fmt.Errorf("Perch · %s", hello.Text)
	}
	if local && hello.ComputerUse && hello.ActionSchema != 2 {
		return errors.New("操作协议不匹配，请重启新版 Perch")
	}
	if cfg.Text != nil {
		if !hello.TextOnly || !hello.ComputerUse {
			return errors.New("当前 Perch 不支持文字操作，请重启新版服务")
		}
		notify(State{Status: "Text"})
	} else {
		notify(State{Status: "Listening"})
	}
	failures := make(chan error, 3)
	audio := make(chan []byte, 12)
	frames := make(chan []byte, 1)
	if cfg.Text == nil {
		go func() { failures <- record(ctx, audio) }()
	}
	var agent *controlStream
	var results <-chan []byte
	if local && hello.ComputerUse {
		agent = &controlStream{mac: cfg.Mac, capture: capture, crop: cfg.Crop, results: make(chan []byte, 1)}
		if hello.ScreenStream != "" {
			size := image.Pt(hello.ScreenWidth, hello.ScreenHeight)
			if hello.ScreenStream != liveCodec || size.X < 32 || size.Y < 32 || size.X > 896 || size.Y > 896 || size.X%32 != 0 || size.Y%32 != 0 {
				return errors.New("无效的实时画面参数")
			}
			agent.live = &liveScreen{size: size, markers: make(chan frameMarker)}
			inputtrace.Skydive("video.start codec=hevc size=%v fps=5", size)
			finished := make(chan struct{})
			go func() {
				defer close(finished)
				failures <- agent.live.run(ctx, capture, agent.results)
			}()
			defer func() { cancel(); <-finished }()
		} else {
			inputtrace.Skydive("video.start codec=jpeg mode=legacy_step")
		}
		results = agent.results
		if cfg.Text != nil {
			agent.typed = make(chan string, 1)
		}
	} else {
		go func() { failures <- sample(ctx, capture, frames) }()
	}
	var points <-chan image.Point
	if local && hello.PointerTrace {
		points = cfg.Points
	}
	inputtrace.Skydive("session.connected local=%t computer_use=%t pointer_trace=%t", local, agent != nil, points != nil)
	defer inputtrace.Skydive("session.closed")
	go func() { failures <- receive(ctx, ws, notify, agent) }()
	ping := time.NewTicker(5 * time.Second)
	defer ping.Stop()
	for {
		var data []byte
		kind := websocket.BinaryMessage
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-failures:
			return err
		case q, ok := <-cfg.Text:
			q = strings.TrimSpace(q)
			if !ok || q == "" || len(q) > 2048 || !utf8.ValidString(q) || strings.IndexFunc(q, unicode.IsControl) >= 0 {
				return errors.New("无效的文字请求")
			}
			select {
			case agent.typed <- q:
			default:
				return errors.New("上一条文字请求尚未确认")
			}
			data = append([]byte{7}, q...)
		case p := <-points:
			data = binary.BigEndian.AppendUint32([]byte{4}, uint32(p.X))
			data = binary.BigEndian.AppendUint32(data, uint32(p.Y))
		case data = <-results:
		case data = <-audio:
		case data = <-frames:
		case <-ping.C:
			kind = websocket.PingMessage
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		ws.SetWriteDeadline(time.Now().Add(3 * time.Second))
		if err := ws.WriteMessage(kind, data); err != nil {
			return err
		}
	}
}

func sample(ctx context.Context, capture func() image.Image, frames chan []byte) error {
	ticks := time.NewTicker(500 * time.Millisecond)
	defer ticks.Stop()
	for ctx.Err() == nil {
		data, err := encodeFrame(capture())
		if err != nil {
			return err
		}
		select {
		case <-frames:
		default:
		}
		frames <- data
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticks.C:
		}
	}
	return ctx.Err()
}

func record(ctx context.Context, ch chan<- []byte) error {
	ctx, cancel := context.WithCancel(ctx)
	args := []string{"--raw", "--rate=16000", "--channels=1", "--format=s16le", "--latency-msec=40"}
	if source := echoSource(ctx); source != "" {
		args = append(args, "--device="+source)
	}
	mic := exec.CommandContext(ctx, "parecord", args...)
	mic.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	out, err := mic.StdoutPipe()
	if err != nil {
		cancel()
		return err
	}
	if err = mic.Start(); err != nil {
		cancel()
		return err
	}
	defer mic.Wait()
	defer cancel()
	for {
		data := make([]byte, 641)
		data[0] = 1
		if _, err := io.ReadFull(out, data[1:]); err != nil {
			return fmt.Errorf("麦克风输入中断 · %w", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case ch <- data:
		}
	}
}

type event struct{ Kind, Text string }

type speaker struct {
	cmd  *exec.Cmd
	pipe io.WriteCloser
}

func (p *speaker) stop(interrupt bool) error {
	if p.cmd == nil {
		return nil
	}
	if interrupt {
		p.cmd.Process.Kill()
	}
	p.pipe.Close()
	err := p.cmd.Wait()
	*p = speaker{}
	return err
}

func (p *speaker) write(ctx context.Context, pcm []byte) error {
	if p.cmd == nil {
		cmd := exec.CommandContext(ctx, "pacat", "--playback", "--raw", "--format=s16le", "--rate=22050", "--channels=1", "--latency-msec=60")
		cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
		in, err := cmd.StdinPipe()
		if err != nil {
			return err
		}
		if err = cmd.Start(); err != nil {
			return err
		}
		p.cmd, p.pipe = cmd, in
	}
	_, err := p.pipe.Write(pcm)
	return err
}

func receive(ctx context.Context, ws *websocket.Conn, notify func(State), agent *controlStream) error {
	idle := "Listening"
	if agent != nil && agent.typed != nil {
		idle = "Text"
	}
	var listening, confirmed bool
	defer agent.stop()
	var player speaker
	defer player.stop(true)
	var state State
	refresh := func(string) error { return ws.SetReadDeadline(time.Now().Add(15 * time.Second)) }
	ws.SetPongHandler(refresh)
	for {
		refresh("")
		kind, data, err := ws.ReadMessage()
		if err != nil {
			return fmt.Errorf("Perch 实时连接中断 · %w", err)
		}
		if kind == websocket.BinaryMessage {
			if (agent != nil && agent.typed != nil) || len(data) == 0 || len(data)%2 != 0 {
				return errors.New("invalid Perch audio")
			}
			if err := player.write(ctx, data); err != nil {
				return err
			}
			if state.Status != "Speaking" {
				state.Status = "Speaking"
				notify(state)
			}
			continue
		}
		var e event
		if err := json.Unmarshal(data, &e); err != nil {
			return err
		}
		switch e.Kind {
		case "ready", "start":
			agent.stop()
			player.stop(true)
			listening, confirmed = e.Kind == "start", false
			state = State{Status: idle}
			if listening && agent != nil && agent.typed != nil {
				state.Status = "Thinking…"
			}
		case "partial":
			state.Question = e.Text
		case "final":
			if agent != nil && agent.typed != nil {
				select {
				case q := <-agent.typed:
					if q != e.Text {
						return errors.New("文字请求与回执不一致")
					}
				default:
					return errors.New("未发送文字请求")
				}
			}
			confirmed = listening && e.Text != ""
			listening = false
			state = State{Status: "Thinking…", Question: e.Text}
			if agent != nil {
				agent.count = 0
				agent.previous = nil
				if agent.typed != nil {
					inputtrace.Skydive("text.final route=vision")
				} else {
					inputtrace.Skydive("asr.final route=vision")
				}
			}
		case "step":
			if !confirmed {
				return errors.New("未确认本轮请求")
			}
			if err := agent.dispatch(ctx, e.Text, state, notify); err != nil {
				return err
			}
			continue
		case "delta":
			confirmed = false
			agent.stop()
			state.Answer += e.Text
		case "done":
			if confirmed && agent != nil && state.Answer == "" {
				state.Question = ""
			}
			confirmed = false
			agent.stop()
			if err := player.stop(false); err != nil {
				return err
			}
			state.Status = idle
		case "error":
			return errors.New(e.Text)
		default:
			return fmt.Errorf("unsupported Perch event %q", e.Kind)
		}
		notify(state)
	}
}
