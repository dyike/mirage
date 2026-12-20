//go:build !android

package skydive

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// PipeWire keeps the microphone and the speaker reference on the same
// clock. Monitor mode also covers audio from the remote desktop. Only the
// filtered microphone goes to Perch, never the playback reference.
func echoSource(ctx context.Context) string {
	name := fmt.Sprintf("mirage_skydive_%d_%d", os.Getpid(), time.Now().UnixNano())
	// Respect explicit PulseAudio routing, including isolated test devices.
	target := func(key string) string {
		if device := os.Getenv(key); device != "" {
			return fmt.Sprintf("{ target.object = %q node.dont-fallback = true }", device)
		}
		return "{}"
	}
	args := fmt.Sprintf(`{
		library.name = aec/libspa-aec-webrtc
		audio.channels = 1 audio.position = [ MONO ]
		monitor.mode = true
		aec.args = { webrtc.noise_suppression = false webrtc.gain_control = false }
		capture.props = %s
		sink.props = %s
		source.props = { node.name = %s priority.session = 1 node.description = "Mirage Skydive" }
	}`, target("PULSE_SOURCE"), target("PULSE_SINK"), name)
	// The module belongs to this process, not to the system daemon. It
	// disappears when the voice session ends, even if Mirage crashes.
	filter, stop := context.WithCancel(ctx)
	cmd := exec.CommandContext(filter, "pw-cli", "-m", "load-module", "libpipewire-module-echo-cancel", args)
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	if cmd.Start() != nil {
		stop()
		return ""
	}
	go func() {
		cmd.Wait()
		stop()
	}()
	// Registration in PipeWire-Pulse is asynchronous. Fall back to the
	// normal input on PulseAudio hosts without a compatible module.
	wait, cancel := context.WithTimeout(filter, 1200*time.Millisecond)
	defer cancel()
	for {
		out, err := exec.CommandContext(wait, "pactl", "list", "short", "sources").Output()
		if err != nil {
			stop()
			return ""
		}
		for _, line := range strings.Split(string(out), "\n") {
			if fields := strings.Fields(line); len(fields) > 1 && fields[1] == name {
				return name
			}
		}
		select {
		case <-wait.Done():
			stop()
			return ""
		case <-time.After(30 * time.Millisecond):
		}
	}
}
