package main

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"io"
	"log"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"

	"github.com/dyike/mirage/rfb"
)

var black = color.NRGBA{A: 255}

type phase int

const (
	phaseForm phase = iota
	phaseConnecting
	phaseConnected
)

type app struct {
	host, user, pass *kit.InputView
	smooth           *kit.CheckboxView
	connect          *kit.ButtonView

	phase  phase
	status string // error or progress shown under the form
	cancel context.CancelFunc

	client *rfb.Client
	screen *screen
	name   string
	size   image.Point

	// Update rate shown in the toolbar.
	rateFrames int
	rateAt     time.Time
	rate       float64
}

func newApp(host, user string) *app {
	a := &app{
		host: kit.Input("主机").Placeholder("mac.local 或 192.168.1.10:5900"),
		user: kit.Input("用户名").Placeholder("macOS 账户；VNC 密码登录时留空"),
		pass: kit.Input("密码").Password(),
		// macOS sends its 15-bit adaptive encoding much faster than
		// lossless ZRLE; other servers ignore it and use ZRLE.
		smooth: kit.Checkbox("流畅模式（15 位色，滚动和拖动更快）", true),
	}
	a.host.SetValue(host)
	a.user.SetValue(user)
	a.pass.OnSubmit(func(string) { a.dial() })
	a.host.OnSubmit(func(string) { a.dial() })
	a.connect = kit.Button("连接", a.dial)
	return a
}

func (a *app) dial() {
	if a.phase != phaseForm {
		return
	}
	addr := strings.TrimSpace(a.host.Value())
	if addr == "" {
		a.status = "请输入主机地址。"
		return
	}
	a.phase, a.status = phaseConnecting, "正在连接 "+addr+"…"
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	a.cancel = cancel

	scr := newScreen()
	cfg := rfb.Config{
		FramebufferLock: &scr.fbLock,
		Trace:           traceWriter(),
		Record:          recordWriter(),
		Encodings:       a.encodings(),
		InFlight:        envInt("MIRAGE_INFLIGHT"),
		AppleScale:      envFloat("MIRAGE_SCALE"),
		// Experimental: macOS's high-performance mode, HEVC over SRTP
		// decoded by VideoToolbox.
		MediaStream: os.Getenv("MIRAGE_MEDIA") == "1",
		// macOS's extended protocol: encryption, display layout and
		// server-pushed updates. MIRAGE_APPLE=0 falls back to plain RFB.
		Apple:    os.Getenv("MIRAGE_APPLE") != "0",
		Username: strings.TrimSpace(a.user.Value()),
		Password: a.pass.Value(),
		// Runs on the reader goroutine.
		OnUpdate: func(fb *rfb.Framebuffer, dirty []image.Rectangle) { scr.commit(fb, dirty) },
		// Media pictures are drawn from the decoder's IOSurface, which
		// keel's Metal renderer samples without a copy.
		OnVideoFrame: scr.videoFrame,
		OnResize:     func(w, h int) { core.Update(func() { a.size = image.Pt(w, h) }) },
		OnCursor: func(img *image.RGBA, hot image.Point) {
			core.Update(func() { scr.setCursor(img, hot) })
		},
		OnCutText: func(text string) {
			core.Update(func() { scr.remoteClipboard(text) })
		},
	}
	go func() {
		defer cancel()
		c, err := rfb.Dial(ctx, addr, cfg)
		if err != nil {
			core.Update(func() { a.fail(err) })
			return
		}
		scr.attach(c)
		core.Update(func() {
			if a.phase != phaseConnecting { // cancelled meanwhile
				c.Close()
				return
			}
			a.phase, a.client, a.screen, a.name = phaseConnected, c, scr, c.Name
			a.rateAt, a.rateFrames, a.rate = time.Now(), 0, 0
			a.status = ""
		})
		err = c.Run()
		scr.close()
		core.Update(func() {
			if a.client != c {
				return
			}
			a.client, a.screen = nil, nil
			a.phase = phaseForm
			if err != nil {
				a.status = "连接已断开：" + err.Error()
			} else {
				a.status = "已断开。"
			}
		})
	}()
}

func (a *app) fail(err error) {
	a.phase = phaseForm
	var ae *rfb.AuthError
	switch {
	case errors.As(err, &ae):
		a.status = "认证失败：" + ae.Error()
	case errors.Is(err, context.Canceled):
		a.status = "已取消。"
	case errors.Is(err, context.DeadlineExceeded):
		a.status = "连接超时。"
	default:
		a.status = "连接失败：" + err.Error()
	}
}

func (a *app) disconnect() {
	switch a.phase {
	case phaseConnecting:
		a.cancel()
		a.phase, a.status = phaseForm, "已取消。"
	case phaseConnected:
		a.client.Close() // Run returns; its goroutine resets the state
	}
}

func (a *app) Render(cx *el.Context) el.Element {
	if a.phase == phaseConnected {
		return a.renderSession(cx)
	}
	busy := a.phase == phaseConnecting
	a.connect.SetLoading(busy)
	a.connect.SetDisabled(busy)
	actions := el.Div().Row().Gap(8).Child(a.connect.Render(cx))
	if busy {
		actions.Child(kit.Button("取消", a.disconnect).Variant(kit.ButtonSecondary).Render(cx))
	}
	return el.Div().Grow().Center().P(24).Child(
		el.Div().W(el.Dp(420)).P(24).Gap(14).Rounded(theme.RadiusLg).
			Bg(theme.Surface).Border(1, theme.Border).Child(
			el.Text("Mirage").TextSize(22).Bold(),
			el.Text("连接 macOS 屏幕共享或任意 VNC 服务器。").TextSize(13).TextColor(theme.Muted),
			a.host.Render(cx),
			a.user.Render(cx),
			a.pass.Render(cx),
			a.smooth.Render(cx),
			actions,
			el.Text(a.status).TextSize(13).TextColor(theme.Muted),
		),
	)
}

func (a *app) renderSession(cx *el.Context) el.Element {
	if now := time.Now(); now.Sub(a.rateAt) >= time.Second {
		n := a.screen.stats()
		a.rate = float64(n-a.rateFrames) / now.Sub(a.rateAt).Seconds()
		a.rateFrames, a.rateAt = n, now
	}
	info := fmt.Sprintf("%s · %d×%d · %.0f 更新/秒", a.name, a.size.X, a.size.Y, a.rate)
	return el.Div().Grow().Child(
		el.Div().Row().Items(el.Center).Gap(12).P(8).Bg(theme.Surface).Child(
			el.Text(info).TextSize(13).TextColor(theme.Muted).Grow(),
			kit.Button("刷新", a.refresh).Variant(kit.ButtonSecondary).Compact(true).Render(cx),
			kit.Button("断开", a.disconnect).Variant(kit.ButtonSecondary).Compact(true).Render(cx),
		),
		el.Widget(a.screen).Grow(),
	)
}

// refresh asks the server to resend the whole screen, recovering from any
// missed update.
func (a *app) refresh() {
	if c := a.client; c != nil {
		go c.Refresh() // a failed write surfaces through Run
	}
}

var (
	traceOnce sync.Once
	traceFile *os.File
)

// traceWriter returns the file named by MIRAGE_TRACE, which then receives
// every update rectangle the server sends; nil when unset.
func traceWriter() io.Writer {
	path := os.Getenv("MIRAGE_TRACE")
	if path == "" {
		return nil
	}
	traceOnce.Do(func() {
		f, err := os.Create(path)
		if err != nil {
			log.Printf("MIRAGE_TRACE: %v", err)
			return
		}
		traceFile = f
	})
	if traceFile == nil {
		return nil
	}
	return traceFile
}

// recordWriter returns a new file named by MIRAGE_RECORD, which then
// receives the server's raw byte stream for offline replay (cmd/replay).
func recordWriter() io.Writer {
	path := os.Getenv("MIRAGE_RECORD")
	if path == "" {
		return nil
	}
	f, err := os.Create(path)
	if err != nil {
		log.Printf("MIRAGE_RECORD: %v", err)
		return nil
	}
	return f
}

// encodings is the preference list sent to the server: MIRAGE_ENCODINGS if
// set, otherwise lossless ZRLE, preceded by Apple's RGB555 in smooth mode.
func (a *app) encodings() []int32 {
	if e := encodingsOverride(); e != nil {
		return e
	}
	if a.smooth.Value() {
		return append([]int32{rfb.EncAppleRGB555}, rfb.DefaultEncodings...)
	}
	return nil
}

// encodingsOverride reads MIRAGE_ENCODINGS, a comma-separated list of
// encoding numbers (decimal or 0x hex) replacing the default preference
// list, for probing which encodings a server offers.
func encodingsOverride() []int32 {
	v := os.Getenv("MIRAGE_ENCODINGS")
	if v == "" {
		return nil
	}
	var encs []int32
	for _, f := range strings.Split(v, ",") {
		n, err := strconv.ParseInt(strings.TrimSpace(f), 0, 32)
		if err != nil {
			log.Printf("MIRAGE_ENCODINGS: %q: %v", f, err)
			return nil
		}
		encs = append(encs, int32(n))
	}
	return encs
}

// envInt and envFloat read numeric experiment switches; unset or invalid
// values are zero.
func envInt(name string) int {
	v, _ := strconv.Atoi(os.Getenv(name))
	return v
}

func envFloat(name string) float64 {
	v, _ := strconv.ParseFloat(os.Getenv(name), 64)
	return v
}
