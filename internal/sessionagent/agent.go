//go:build (linux && !android) || (darwin && !ios)

// Package sessionagent owns detached PTYs. It never listens on a network port.
package sessionagent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"
	"github.com/dyike/mirage/pkg/protocol/sessionwire"
	"golang.org/x/sys/unix"
)

const DetachedLifetime = 24 * time.Hour

func rootDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	// Keep Unix socket paths short even with long session names.
	root := filepath.Join(home, ".mirage", "sessions-v1")
	if err := os.MkdirAll(root, 0700); err != nil {
		return "", err
	}
	st, err := os.Lstat(root)
	if err != nil {
		return "", err
	}
	if !st.IsDir() || st.Mode().Perm()&0077 != 0 {
		return "", errors.New("session directory must be private (0700)")
	}
	if stat, ok := st.Sys().(*syscall.Stat_t); !ok || stat.Uid != uint32(os.Getuid()) {
		return "", errors.New("session directory has another owner")
	}
	return root, nil
}
func sessionPath(name string) (string, error) {
	if !sessionwire.ValidName(name) {
		return "", errors.New("invalid session name")
	}
	root, err := rootDir()
	if err != nil {
		return "", err
	}
	hash := sha256.Sum256([]byte(name))
	p := filepath.Join(root, hex.EncodeToString(hash[:12]))
	if len(p)+5 >= 104 {
		return "", errors.New("home path is too long for a private session socket")
	}
	return p, nil
}

func Run(args []string) error {
	if len(args) == 1 && args[0] == "version" {
		fmt.Println(sessionwire.Version)
		return nil
	}
	if len(args) == 1 && args[0] == "list" {
		return list()
	}
	if len(args) == 2 && args[0] == "kill" {
		return kill(args[1])
	}
	if len(args) != 4 {
		return errors.New("usage: mirage-session attach|serve NAME COLS ROWS; list; kill NAME")
	}
	cols, e := strconv.Atoi(args[2])
	if e != nil {
		return e
	}
	rows, e := strconv.Atoi(args[3])
	if e != nil {
		return e
	}
	if !sessionwire.ValidSize(cols, rows) {
		return errors.New("invalid terminal size")
	}
	path, e := sessionPath(args[1])
	if e != nil {
		return e
	}
	switch args[0] {
	case "attach":
		return attach(path, args[1], cols, rows)
	case "serve":
		return serve(path, args[1], cols, rows)
	}
	return errors.New("unknown session operation")
}
func dial(path string) (net.Conn, error) { return net.DialTimeout("unix", path+".sock", time.Second) }
func attach(path, name string, cols, rows int) error {
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	// Do not follow an attacker-supplied lock outside our private directory.
	if err = unix.Flock(int(lock.Fd()), unix.LOCK_EX); err != nil {
		return err
	}
	conn, err := dial(path)
	if err != nil {
		exe, e := os.Executable()
		if e != nil {
			return e
		}
		log, e := os.OpenFile(path+".log", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
		if e != nil {
			return e
		}
		cmd := exec.Command(exe, "serve", name, strconv.Itoa(cols), strconv.Itoa(rows))
		cmd.Stdout, cmd.Stderr = log, log
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		e = cmd.Start()
		log.Close()
		if e != nil {
			return e
		}
		_ = cmd.Process.Release()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			conn, err = dial(path)
			if err == nil {
				break
			}
			time.Sleep(25 * time.Millisecond)
		}
	}
	_ = unix.Flock(int(lock.Fd()), unix.LOCK_UN)
	if err != nil {
		return fmt.Errorf("could not start remote session: %w", err)
	}
	defer conn.Close()
	if err = sessionwire.Write(conn, sessionwire.Message{Type: "attach", Columns: cols, Rows: rows}); err != nil {
		return err
	}
	// EOF from SSH means detach, not terminate. Either copy ending closes both.
	done := make(chan error, 2)
	go func() { _, e := io.Copy(conn, os.Stdin); done <- e }()
	go func() { _, e := io.Copy(os.Stdout, conn); done <- e }()
	return <-done
}
func query(path, kind string) (sessionwire.Message, error) {
	conn, err := dial(path)
	if err != nil {
		return sessionwire.Message{}, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	if err = sessionwire.Write(conn, sessionwire.Message{Type: kind}); err != nil {
		return sessionwire.Message{}, err
	}
	return sessionwire.Read(conn)
}
func list() error {
	root, err := rootDir()
	if err != nil {
		return err
	}
	entries, err := filepath.Glob(filepath.Join(root, "*.sock"))
	if err != nil {
		return err
	}
	result := []sessionwire.Message{}
	for _, p := range entries {
		m, e := query(strings.TrimSuffix(p, ".sock"), "info")
		if e == nil && m.Type == "info" {
			result = append(result, m)
		}
	}
	return json.NewEncoder(os.Stdout).Encode(result)
}
func kill(name string) error {
	path, err := sessionPath(name)
	if err != nil {
		return err
	}
	m, err := query(path, "kill")
	if err != nil {
		return err
	}
	if m.Type != "ended" {
		return errors.New("remote session did not acknowledge termination")
	}
	return nil
}

type daemon struct {
	mu       sync.Mutex
	terminal *screen
	pty      *os.File
	command  *exec.Cmd
	name     string
	current  net.Conn
	updates  chan sessionwire.Message
	detached time.Time
	done     chan struct{}
	once     sync.Once
}

func serve(path, name string, cols, rows int) error {
	// The launcher serializes starts; the lifetime lock prevents a second daemon
	// from unlinking an active listener if a delayed start races a retry.
	lock, err := os.OpenFile(path+".owner", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err = unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return errors.New("session is already running")
	}
	_ = os.Remove(path + ".sock")
	listener, err := net.Listen("unix", path+".sock")
	if err != nil {
		return err
	}
	defer listener.Close()
	defer os.Remove(path + ".log")
	if err = os.Chmod(path+".sock", 0600); err != nil {
		return err
	}
	shell := os.Getenv("SHELL")
	if shell == "" || !filepath.IsAbs(shell) {
		shell = "/bin/sh"
	}
	cmd := exec.Command(shell, "-l")
	cmd.Env = append(os.Environ(), "TERM=xterm-256color", "COLORTERM=truecolor", "MIRAGE_SESSION="+name)
	// Start in the account's home instead of the launcher's transient directory.
	cmd.Dir, _ = os.UserHomeDir()
	pt, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
	if err != nil {
		return err
	}
	d := &daemon{pty: pt, command: cmd, name: name, detached: time.Now(), done: make(chan struct{})}
	d.terminal = newScreen(cols, rows)
	d.terminal.directory = cmd.Dir
	readerDone := make(chan struct{})
	repliesDone := make(chan struct{})
	defer func() {
		d.stop()
		_ = d.terminal.em.InputPipe().(io.Closer).Close()
		<-readerDone
		<-repliesDone
		d.mu.Lock()
		d.terminal.close()
		d.mu.Unlock()
	}()
	go func() { defer close(repliesDone); _, _ = io.Copy(pt, d.terminal.em) }() // only the host emulator answers terminal queries
	go func() {
		defer close(readerDone)
		buf := make([]byte, 32768)
		for {
			n, e := pt.Read(buf)
			if n > 0 {
				d.mu.Lock()
				d.terminal.write(buf[:n])
				d.mu.Unlock()
			}
			if e != nil {
				return
			}
		}
	}()
	go func() { _ = cmd.Wait(); d.stop() }()
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	defer cancel()
	go func() {
		select {
		case <-ctx.Done():
			d.stop()
		case <-d.done:
		}
		listener.Close()
	}()
	go d.publish()
	for {
		conn, e := listener.Accept()
		if e != nil {
			select {
			case <-d.done:
				return nil
			default:
				return e
			}
		}
		go d.handle(conn)
	}
}
func (d *daemon) stop() {
	d.once.Do(func() {
		close(d.done)
		// Unblock an emulator query even if the PTY response writer already stopped.
		_ = d.terminal.em.InputPipe().(io.Closer).Close()
		// Closing the PTY hangs up its foreground process group as well as the shell.
		_ = d.pty.Close()
		_ = syscall.Kill(-d.command.Process.Pid, syscall.SIGHUP)
		d.mu.Lock()
		if d.current != nil {
			_ = d.current.Close()
		}
		d.mu.Unlock()
	})
}
func (d *daemon) info() sessionwire.Message {
	return sessionwire.Message{Type: "info", Name: d.name, Title: d.terminal.title, Directory: d.terminal.directory, Attached: d.current != nil, PID: d.command.Process.Pid}
}
func (d *daemon) publish() {
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-d.done:
			return
		case <-tick.C:
		}
		d.mu.Lock()
		expired := d.current == nil && time.Since(d.detached) > DetachedLifetime
		if d.current != nil && d.terminal.dirty {
			frame := d.terminal.snapshot()
			d.terminal.dirty = false
			select {
			case d.updates <- frame:
			default:
				select {
				case <-d.updates:
				default:
				}
				select {
				case d.updates <- frame:
				default:
				}
			}
		}
		d.mu.Unlock()
		if expired {
			d.stop()
			return
		}
	}
}
func (d *daemon) handle(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	m, err := sessionwire.Read(conn)
	if err != nil {
		return
	}
	_ = conn.SetReadDeadline(time.Time{})
	switch m.Type {
	case "info":
		d.mu.Lock()
		info := d.info()
		d.mu.Unlock()
		_ = sessionwire.Write(conn, info)
		return
	case "kill":
		_ = sessionwire.Write(conn, sessionwire.Message{Type: "ended"})
		d.stop()
		return
	case "attach":
		if !sessionwire.ValidSize(m.Columns, m.Rows) {
			return
		}
	default:
		return
	}
	d.mu.Lock()
	if d.current != nil {
		_ = d.current.Close()
	}
	d.current = conn
	updates := make(chan sessionwire.Message, 1)
	d.updates = updates
	d.terminal.resize(m.Columns, m.Rows)
	_ = pty.Setsize(d.pty, &pty.Winsize{Cols: uint16(m.Columns), Rows: uint16(m.Rows)})
	updates <- d.terminal.snapshot()
	d.terminal.dirty = false
	d.mu.Unlock()
	defer func() {
		d.mu.Lock()
		if d.current == conn {
			d.current = nil
			d.detached = time.Now()
		}
		d.mu.Unlock()
	}()
	writerDone := make(chan struct{})
	defer close(writerDone)
	go func() {
		defer conn.Close()
		for {
			select {
			case <-d.done:
				return
			case <-writerDone:
				return
			case frame := <-updates:
				_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
				if sessionwire.Write(conn, frame) != nil {
					return
				}
			}
		}
	}()
	// Closing conn also releases a writer waiting on its queue after detach.
	defer func() {
		select {
		case updates <- sessionwire.Message{Type: "detached"}:
		default:
		}
		conn.Close()
	}()
	for {
		m, err = sessionwire.Read(conn)
		if err != nil {
			return
		}
		d.mu.Lock()
		active := d.current == conn
		d.mu.Unlock()
		if !active {
			return
		}
		switch m.Type {
		case "input":
			if len(m.Data) > 64<<10 {
				return
			}
			if _, err = d.pty.Write(m.Data); err != nil {
				return
			}
		case "resize":
			if !sessionwire.ValidSize(m.Columns, m.Rows) {
				return
			}
			d.mu.Lock()
			d.terminal.resize(m.Columns, m.Rows)
			_ = pty.Setsize(d.pty, &pty.Winsize{Cols: uint16(m.Columns), Rows: uint16(m.Rows)})
			d.mu.Unlock()
		default:
			return
		}
	}
}
