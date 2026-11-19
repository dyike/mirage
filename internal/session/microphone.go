package session

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"sync"

	"github.com/dyike/mirage/internal/rfb"
)

const desktopMicrophone = runtime.GOOS == "linux" || runtime.GOOS == "darwin"

type microphone struct {
	sync.Mutex
	cancel context.CancelFunc
	closed bool
	// SSH is available only for direct Mac screen sharing connections.
	host, user string
}

type MicrophoneRoute uint8

const (
	MicrophoneUnavailable MicrophoneRoute = iota
	MicrophoneRFB
	MicrophoneSSH
)

func (c *Client) MicrophoneStatus() (route MicrophoneRoute, active bool) {
	if c == nil || !desktopMicrophone {
		return MicrophoneUnavailable, false
	}
	m := &c.mic
	m.Lock()
	defer m.Unlock()
	if m.closed {
		return MicrophoneUnavailable, false
	}
	if peer, ok := c.client.(*rfb.Client); ok && peer.SupportsMicrophone() {
		return MicrophoneRFB, m.cancel != nil
	}
	if m.host != "" {
		return MicrophoneSSH, m.cancel != nil
	}
	return MicrophoneUnavailable, false
}

func (c *Client) StartMicrophone(route MicrophoneRoute, report func(error)) {
	m := &c.mic
	m.Lock()
	defer m.Unlock()
	if m.cancel != nil {
		return
	}
	peer, ok := c.client.(*rfb.Client)
	if !desktopMicrophone || m.closed || !ok {
		return
	}
	if !(route == MicrophoneRFB && peer.SupportsMicrophone() || route == MicrophoneSSH && m.host != "") {
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	go func() {
		var err error
		if route == MicrophoneRFB {
			err = streamMicrophone(ctx, peer)
		} else {
			err = streamMacMicrophone(ctx, m.host, m.user)
		}
		m.Lock()
		stopped := ctx.Err() != nil
		cancel()
		m.cancel = nil
		m.Unlock()
		if !stopped && err != nil && report != nil {
			report(err)
		}
	}()
}

func (c *Client) StopMicrophone() {
	m := &c.mic
	m.Lock()
	defer m.Unlock()
	if m.cancel != nil {
		m.cancel()
	}
}

func (m *microphone) close() {
	m.Lock()
	defer m.Unlock()
	m.closed = true
	if m.cancel != nil {
		m.cancel()
	}
}

func captureCommand(ctx context.Context) *exec.Cmd {
	if runtime.GOOS == "linux" {
		return exec.CommandContext(ctx, "parec", "--raw", "--format=s16le", "--channels=1", "--rate=16000", "--latency-msec=20")
	}
	path, err := exec.LookPath("sox")
	if err != nil {
		for _, p := range []string{"/opt/homebrew/bin/sox", "/usr/local/bin/sox"} {
			if _, e := exec.LookPath(p); e == nil {
				path = p
				break
			}
		}
	}
	if path == "" {
		path = "sox"
	}
	return exec.CommandContext(ctx, path, "-q", "--buffer", "640", "-t", "coreaudio", "default", "-t", "raw", "-L", "-e", "signed-integer", "-b", "16", "-c", "1", "-r", "16000", "-")
}

// Retain only a diagnostic excerpt even for a long-running helper.
type micLog struct{ strings.Builder }

func (l *micLog) Write(p []byte) (int, error) {
	n := min(len(p), 2048-l.Len())
	l.Builder.Write(p[:n])
	return len(p), nil
}
func micCommandError(cmd *exec.Cmd, err error, log *micLog) error {
	if err == nil {
		err = io.EOF
	}
	return fmt.Errorf("%s: %w %s", cmd.Args[0], err, strings.TrimSpace(log.String()))
}

func streamMicrophone(ctx context.Context, peer *rfb.Client) error {
	cmd := captureCommand(ctx)
	var log micLog
	cmd.Stderr = &log
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	err = forwardMicrophone(ctx, peer, pipe)
	if err != io.EOF && err != io.ErrUnexpectedEOF {
		cmd.Process.Kill()
	}
	waitErr := cmd.Wait()
	if err == io.EOF || err == io.ErrUnexpectedEOF {
		return micCommandError(cmd, waitErr, &log)
	}
	return err
}

func forwardMicrophone(ctx context.Context, peer *rfb.Client, pipe io.Reader) error {
	if err := peer.StartMicrophone(); err != nil {
		return err
	}
	defer peer.StopMicrophone()
	var pcm [640]byte
	for ctx.Err() == nil {
		if _, err := io.ReadFull(pipe, pcm[:]); err != nil {
			return err
		}
		if ctx.Err() != nil {
			break
		}
		if err := peer.SendMicrophone(pcm[:]); err != nil {
			return err
		}
	}
	return ctx.Err()
}

// The remote shell receives a constant command. Host and login are separate
// validated SSH arguments, including when a profile contains an explicit RFB port.
var sshMicHost = regexp.MustCompile(`^[a-zA-Z0-9_:][a-zA-Z0-9_.:%-]*$`)
var sshMicUser = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]*$`)

func macMicrophoneHost(addr, user string) string {
	if h, _, err := net.SplitHostPort(addr); err == nil {
		addr = h
	}
	if !sshMicHost.MatchString(addr) || (user != "" && !sshMicUser.MatchString(user)) {
		return ""
	}
	return addr
}

func streamMacMicrophone(ctx context.Context, host, user string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	args := []string{"-T", "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes", "-o", "ConnectTimeout=8", "-o", "ClearAllForwardings=yes", "-o", "ForwardAgent=no", "-o", "ForwardX11=no"}
	if user != "" {
		args = append(args, "-l", user)
	}
	const receiver = "exec /usr/bin/env PATH=/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin sox -q --buffer 640 -t raw -L -e signed-integer -b 16 -c 1 -r 16000 - -t coreaudio 'BlackHole 2ch'"
	remote := exec.CommandContext(ctx, "ssh", append(args, "--", host, receiver)...)
	local := captureCommand(ctx)
	r, w, err := os.Pipe()
	if err != nil {
		return err
	}
	defer r.Close()
	defer w.Close()
	var localLog, remoteLog micLog
	remote.Stdin, remote.Stderr = r, &remoteLog
	// Keep Mirage in the PCM path. Passing the pipe FD directly to both
	// children would let them keep transmitting after the GUI process exits.
	local.Stdout, local.Stderr = struct{ io.Writer }{w}, &localLog
	if err = remote.Start(); err != nil {
		return err
	}
	r.Close()
	if err = local.Start(); err != nil {
		cancel()
		remote.Wait()
		return err
	}
	done := make(chan error, 2)
	for _, child := range []struct {
		cmd *exec.Cmd
		log *micLog
	}{{remote, &remoteLog}, {local, &localLog}} {
		go func() { done <- micCommandError(child.cmd, child.cmd.Wait(), child.log) }()
	}
	first := <-done
	cancel()
	<-done
	return first
}
