package session

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/vt"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/pkg/protocol/sessionwire"
	sshclient "github.com/dyike/mirage/pkg/protocol/ssh"
)

// Terminal owns the emulator and serializes input without blocking UI frames.
type Terminal struct {
	title, directory string
	Mu               sync.Mutex
	Emulator         *vt.Emulator // protected by Mu, including snapshots
	client           *sshclient.Client
	commands         chan func()
	done             chan struct{}
	once             sync.Once
	readerDone       chan struct{}
	changed          func()
	mouseModes       map[ansi.Mode]bool
	wraps            terminalWraps
}

type TerminalOptions struct {
	Dialer         sshclient.Dialer
	ConfirmHostKey func(context.Context, string) bool
	Changed        func()
}

func DialTerminal(ctx context.Context, p connection.Profile, password string, opts TerminalOptions) (*Terminal, error) {
	persistentSession := ""
	if p.SSHKeepSession {
		persistentSession = p.SSHSession
		if err := sshclient.ValidateSessionName(persistentSession); err != nil {
			return nil, err
		}
	}
	t := &Terminal{Emulator: vt.NewEmulator(80, 24), commands: make(chan func(), 128), done: make(chan struct{}), changed: opts.Changed}
	t.initCallbacks()
	t.Emulator.SetScrollbackSize(5000)
	// Readable ANSI colors against the terminal's dark canvas.
	for i, rgb := range []uint32{0x1D2028, 0xE87979, 0x8BCF91, 0xE8CE82, 0x82AAE8, 0xC59AE8, 0x7BC7D1, 0xD8DEE9, 0x667085, 0xF39B9B, 0xAFE1AC, 0xF2DEA0, 0xA9C8FF, 0xDFB6FF, 0xA4E5ED, 0xFFFFFF} {
		t.Emulator.SetIndexedColor(i, color.NRGBA{R: uint8(rgb >> 16), G: uint8(rgb >> 8), B: uint8(rgb), A: 255})
	}
	var privateKey []byte
	var err error
	if p.SSHAuthMethod() == connection.SSHAuthPrivateKey {
		path := p.SSHKeyFile
		if strings.HasPrefix(path, "~/") {
			if home, e := os.UserHomeDir(); e == nil {
				path = filepath.Join(home, path[2:])
			}
		}
		var f *os.File
		f, err = os.Open(path)
		if err == nil {
			privateKey, err = io.ReadAll(io.LimitReader(f, 1<<20+1))
			f.Close()
			if len(privateKey) == 0 {
				err = fmt.Errorf("SSH private key file is empty")
			}
			if len(privateKey) > 1<<20 {
				err = fmt.Errorf("SSH private key exceeds 1 MiB")
			}
		}
		if err != nil {
			t.Emulator.Close()
			return nil, err
		}
	}
	// Keep consuming emulator replies independently of the network. Backpressure
	// is bounded; a stalled peer closes the session instead of blocking painting.
	output := make(chan []byte, 256)
	overflow := make(chan struct{})
	t.readerDone = make(chan struct{})
	go func() {
		defer close(t.readerDone)
		defer close(output)
		buf := make([]byte, 32768)
		for {
			n, err := t.Emulator.Read(buf)
			if n > 0 {
				data := append([]byte(nil), buf[:n]...)
				select {
				case output <- data:
				default:
					close(overflow)
					t.Emulator.InputPipe().(io.Closer).Close()
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	t.client, err = sshclient.Dial(ctx, p.Host, sshclient.Config{PersistentSession: persistentSession, Snapshot: t.applySnapshot, User: p.User, Password: password, AuthMethod: p.SSHAuthMethod(), KerberosPrincipal: p.KerberosPrincipal, KerberosConfig: p.KerberosConfig, KerberosHost: p.KerberosHost, PrivateKey: privateKey, HostKey: p.SSHHostKey, ConfirmHostKey: opts.ConfirmHostKey, Dialer: opts.Dialer, Output: t, Columns: 80, Rows: 24})
	if err != nil {
		t.closeEmulator()
		return nil, err
	}
	go func() {
		select {
		case <-overflow:
			t.Close()
		case <-t.done:
		}
	}()
	go func() {
		for data := range output {
			if _, err := t.client.Input.Write(data); err != nil {
				break
			}
		}
		t.Close()
	}()
	go func() {
		for {
			select {
			case <-t.done:
				return
			case fn := <-t.commands:
				fn()
			}
		}
	}()
	return t, nil
}
func (t *Terminal) initCallbacks() {
	t.mouseModes = make(map[ansi.Mode]bool)
	t.Emulator.SetCallbacks(vt.Callbacks{
		CursorPosition: t.trackWrap,
		Title:          func(v string) { t.title = v }, WorkingDirectory: func(v string) { t.directory = v },
		EnableMode: func(mode ansi.Mode) {
			if terminalMouseMode(mode) {
				t.mouseModes[mode] = true
			}
		},
		DisableMode: func(mode ansi.Mode) { delete(t.mouseModes, mode) },
	})
}
func (t *Terminal) Write(data []byte) (int, error) {
	t.Mu.Lock()
	if t.mouseModes == nil {
		t.initCallbacks()
	}
	n, err := t.Emulator.Write(data)
	t.Mu.Unlock()
	if t.changed != nil {
		t.changed()
	}
	return n, err
}
func (t *Terminal) enqueue(fn func()) bool {
	select {
	case <-t.done:
		return false
	default:
	}
	select {
	case t.commands <- fn:
		return true
	default:
		return false
	}
}
func (t *Terminal) Key(k uv.KeyPressEvent) bool {
	return t.enqueue(func() { t.Mu.Lock(); defer t.Mu.Unlock(); t.Emulator.SendKey(k) })
}
func (t *Terminal) Text(text string, paste bool) bool {
	return t.enqueue(func() {
		t.Mu.Lock()
		defer t.Mu.Unlock()
		if paste {
			t.Emulator.Paste(text)
		} else {
			sendTerminalText(t.Emulator, text)
		}
	})
}

// Software keyboards may commit a newline as text instead of a key event.
// Use the emulator's Enter encoding on every platform; paste is kept separate.
func sendTerminalText(em *vt.Emulator, text string) {
	for len(text) > 0 {
		i := strings.IndexAny(text, "\r\n")
		if i < 0 {
			em.SendText(text)
			return
		}
		if i > 0 {
			em.SendText(text[:i])
		}
		n := 1
		if text[i] == '\r' && i+1 < len(text) && text[i+1] == '\n' {
			n = 2
		}
		em.SendKey(uv.KeyPressEvent{Code: uv.KeyEnter})
		text = text[i+n:]
	}
}

func (t *Terminal) Resize(w, h int) bool {
	return t.enqueue(func() {
		t.Mu.Lock()
		t.Emulator.Resize(w, h)
		t.Mu.Unlock()
		_ = t.client.Resize(w, h)
		if t.changed != nil {
			t.changed()
		}
	})
}
func (t *Terminal) Wait() error { defer t.Close(); return t.client.Wait() }
func (t *Terminal) Close()      { t.once.Do(func() { close(t.done); t.client.Close(); t.closeEmulator() }) }

func (t *Terminal) closeEmulator() {
	t.Emulator.InputPipe().(io.Closer).Close()
	if t.readerDone != nil {
		<-t.readerDone
	}
	t.Mu.Lock()
	t.Emulator.Close()
	t.Mu.Unlock()
}

func (t *Terminal) PersistentSessions(ctx context.Context) ([]sshclient.SessionInfo, error) {
	if t.client == nil {
		return nil, fmt.Errorf("SSH connection is not ready")
	}
	return t.client.PersistentSessions(ctx)
}

func (t *Terminal) Details() (string, string) {
	t.Mu.Lock()
	defer t.Mu.Unlock()
	return t.title, t.directory
}

func (t *Terminal) applySnapshot(m sessionwire.Message) error {
	t.Mu.Lock()
	t.mouseModes = make(map[ansi.Mode]bool)
	t.wraps = terminalWraps{}
	t.Emulator.Resize(m.Columns, m.Rows)
	_, err := t.Emulator.Write(m.Data)
	t.title, t.directory = m.Title, m.Directory
	t.Mu.Unlock()
	if t.changed != nil {
		t.changed()
	}
	return err
}

func (t *Terminal) EndPersistentSession(ctx context.Context, name string) error {
	if t.client == nil {
		return fmt.Errorf("SSH connection is not ready")
	}
	return t.client.EndPersistentSession(ctx, name)
}

func (t *Terminal) UploadTempFile(ctx context.Context, ext string, data []byte) (string, error) {
	if t == nil || t.client == nil {
		return "", fmt.Errorf("SSH connection is not ready")
	}
	return t.client.UploadTempFile(ctx, ext, data)
}

func (t *Terminal) ReadImage(ctx context.Context, name string) (image.Image, error) {
	return t.client.ReadImage(ctx, name)
}
