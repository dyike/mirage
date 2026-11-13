//go:build linux

package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/dyike/mirage/internal/server"
	"github.com/dyike/mirage/internal/server/auth"
	"github.com/dyike/mirage/internal/server/capture"
	"github.com/dyike/mirage/internal/server/input"
	"github.com/dyike/mirage/internal/server/portal"
)

func main() {
	ard := flag.Bool("ard", false, "enable the existing Mirage Mac/ARD client and SRTP video")
	ardPort := flag.Int("ard-udp-port", 5902, "first ARD video UDP port (one per client); 0 selects ephemeral ports")
	output := flag.String("output", "", "capture this Wayland output directly, without a Portal picker")
	test := flag.Bool("test-source", false, "use synthetic source instead of desktop")
	codec := flag.String("codec", "hevc", "hevc or h264")
	width := flag.Int("width", 1920, "encoded width")
	height := flag.Int("height", 1080, "encoded height")
	fps := flag.Int("fps", 30, "maximum frames per second")
	bitrate := flag.Int("bitrate", 8000, "maximum video bitrate in kbit/s (connections start at up to 2000)")
	frames := flag.Int("probe-frames", 60, "frames to encode for capture verification")
	listen := flag.String("listen", "", "RFB/VNC listener; empty runs capture verification")
	cert := flag.String("cert", "", "TLS certificate PEM")
	key := flag.String("key", "", "TLS private key PEM")
	pamService := flag.String("pam-service", "", "system PAM service for account authentication")
	username := flag.String("username", "", "VeNCrypt account; empty uses classic VNC password authentication")
	passwordPath := flag.String("password-file", "", "password file: 1–8 bytes for VNC, up to 256 with username")
	restorePath := flag.String("restore-token-file", "", "persist Portal screen selection for service restarts")
	cursorMode := flag.String("cursor-mode", "auto", "auto, local or embedded cursor")
	multiple := flag.Bool("multiple", false, "select multiple screens in the desktop portal")
	resizeOutputMode := flag.Bool("resize-output-mode", false, "apply client desktop resize to compositor output modes (requires allow-resize)")
	allowResize := flag.Bool("allow-resize", false, "allow RFB clients to resize/rearrange the captured framebuffer")
	inputOutput := flag.String("input-output", "", "captured Wayland output name; empty disables remote input")
	maxClients := flag.Int("max-clients", 4, "maximum authenticated clients")
	noClipboard := flag.Bool("no-clipboard", false, "disable desktop clipboard sharing")
	noAudio := flag.Bool("no-audio", false, "disable desktop output audio")
	inputSeat := flag.String("input-seat", "", "Wayland seat name; empty selects the first seat")
	keyboardRules := flag.String("keyboard-rules", "", "XKB rules")
	keyboardModel := flag.String("keyboard-model", "", "XKB model")
	keyboardOptions := flag.String("keyboard-options", "", "XKB options, e.g. grp:alt_shift_toggle")
	keyboardLayout := flag.String("keyboard-layout", "us", "XKB keyboard layout(s)")
	keyboardVariant := flag.String("keyboard-variant", "", "XKB keyboard variant(s)")
	inputTransform := flag.Uint("input-transform", 0, "captured image rotation/flip (Wayland 0..7)")
	flag.Parse()
	if *ardPort < 0 || *ardPort > 65471 {
		log.Fatal("ard-udp-port must be 0..65471")
	}
	if *output != "" {
		if *test || *multiple || strings.Contains(*output, ",") {
			log.Fatal("output selects one native screen and cannot be combined with test-source or multiple")
		}
		if *inputOutput != "" && *inputOutput != *output {
			log.Fatal("input-output must match output for native capture")
		}
		*inputOutput = *output
	}

	if *resizeOutputMode && !*allowResize {
		log.Fatal("resize-output-mode requires allow-resize")
	}
	if *codec != "hevc" && *codec != "h264" {
		log.Fatal("codec must be hevc or h264")
	}
	if *inputTransform > 7 {
		log.Fatal("input-transform must be 0..7")
	}
	if *frames < 1 {
		log.Fatal("probe-frames must be positive")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *listen == "" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
	}
	localCursor := false
	if *cursorMode != "auto" && *cursorMode != "local" && *cursorMode != "embedded" {
		log.Fatal("invalid cursor-mode")
	}
	if !*test && *cursorMode != "embedded" && *inputOutput != "" {
		probe, err := input.OpenCursors(strings.Split(*inputOutput, ","), *inputSeat)
		if err == nil {
			probe.Close()
			localCursor = true
		} else if *cursorMode == "local" {
			log.Fatal(err)
		} else {
			log.Printf("local cursor unavailable: %v; embedding cursor", err)
		}
	} else if !*test && *cursorMode == "local" {
		log.Fatal("local cursor requires output names via input-output")
	}
	var streams []portal.Stream
	var screens []server.DesktopScreen
	options := capture.Options{Test: *test, Codec: *codec, Width: *width, Height: *height, FPS: *fps, Bitrate: *bitrate}
	if *output != "" {
		screen, err := input.OpenScreen(ctx, *output, !localCursor)
		if err != nil {
			log.Fatal(err)
		}
		log.Printf("Native output %s: %dx%d (no Portal)", *output, screen.Width, screen.Height)
		screen.Close()
		options.Output = *output
		options.EmbeddedCursor = !localCursor
		screens, err = portalLayout([]portal.Stream{{}}, *width, *height)
		if err != nil {
			log.Fatal(err)
		}
	} else if !*test {
		log.Print("Select a screen in the desktop sharing dialog")
		var restoreToken string
		if *restorePath != "" {
			b, err := os.ReadFile(*restorePath)
			if err == nil {
				restoreToken = string(b)
			} else if !os.IsNotExist(err) {
				log.Fatal(err)
			}
		}
		session, err := portal.OpenWithRestore(ctx, *multiple, !localCursor, restoreToken)
		if err != nil {
			log.Fatal(err)
		}
		defer session.Close()
		for i, stream := range session.Streams {
			log.Printf("Portal stream %d: size=%v source_type=%v", i+1, stream.Properties["size"].Value(), stream.Properties["source_type"].Value())
		}
		if *restorePath != "" && session.RestoreToken != "" {
			if err := os.MkdirAll(filepath.Dir(*restorePath), 0700); err != nil {
				log.Fatal(err)
			}
			tmp, err := os.CreateTemp(filepath.Dir(*restorePath), ".portal-token-*")
			if err != nil {
				log.Fatal(err)
			}
			_, err = tmp.WriteString(session.RestoreToken)
			closeErr := tmp.Close()
			if err == nil {
				err = closeErr
			}
			if err == nil {
				err = os.Rename(tmp.Name(), *restorePath)
			}
			if err != nil {
				os.Remove(tmp.Name())
				log.Fatal(err)
			}
		}
		options.FD = int(session.Remote.Fd())
		options.Node = session.Node
		streams = session.Streams
		screens, err = portalLayout(streams, *width, *height)
		if err != nil {
			log.Fatal(err)
		}
		if len(streams) > 1 {
			for _, screen := range screens {
				st := streams[screen.ID-1]
				options.Layers = append(options.Layers, capture.Layer{Node: st.Node, FD: options.FD, X: screen.Bounds.Min.X, Y: screen.Bounds.Min.Y, Width: screen.Bounds.Dx(), Height: screen.Bounds.Dy()})
			}
		}
	}
	if *listen != "" {
		pair, err := tls.LoadX509KeyPair(*cert, *key)
		if err != nil {
			log.Fatal(err)
		}
		var password []byte
		var authenticate func(context.Context, string, string) error
		if *pamService != "" {
			authenticate, err = auth.PAM(*pamService)
		} else {
			password, err = os.ReadFile(*passwordPath)
		}
		if err != nil {
			log.Fatal(err)
		}
		listener, err := net.Listen("tcp", *listen)
		if err != nil {
			log.Fatal(err)
		}
		srv := server.RFBServer{
			ARD: *ard, ARDUDPPort: *ardPort,
			TLS: &tls.Config{Certificates: []tls.Certificate{pair}}, Password: strings.TrimRight(string(password), "\r\n"), Username: *username,
			Width: *width, Height: *height, PreferHEVC: *codec == "hevc", VideoBitrate: *bitrate, VideoFPS: *fps,
			OnError: func(err error) { log.Printf("session ended: %v", err) },
			Source: func(ctx context.Context, codec string, send func([]byte) error) error {
				selected := options
				selected.Codec = codec
				log.Printf("RFB negotiated codec: %s", codec)
				return capture.Run(ctx, selected, func(f capture.Frame) error { return send(f.Data) })
			},
		}
		clear(password)

		srv.Authenticate = authenticate
		srv.MaxClients = *maxClients
		srv.RefreshInputOnResize = *resizeOutputMode
		srv.Screens = screens
		srv.DesktopSource = func(ctx context.Context, request server.CaptureRequest, send func([]byte) error) error {
			selected := options
			selected.Codec = request.Codec
			selected.BindBitrate = request.BindBitrate
			selected.BindKeyframe = request.BindKeyframe
			selected.RepeatIdle = request.RepeatIdle
			selected.MinQP = request.MinQP
			if request.Bitrate > 0 {
				selected.Bitrate = request.Bitrate
			}
			if request.FPS > 0 {
				selected.FPS = request.FPS
			}
			if selected.Output != "" && request.BindFPS != nil {
				var fps atomic.Int32
				fps.Store(int32(selected.FPS))
				selected.FPSNow = func() int { return int(fps.Load()) }
				request.BindFPS(func(value int) { fps.Store(int32(max(1, min(value, selected.FPS)))) })
				defer request.BindFPS(nil)
			}
			selected.Width, selected.Height = request.Desktop.Size.X, request.Desktop.Size.Y
			selected.Layers = nil
			if len(streams) > 1 {
				for _, screen := range request.Desktop.Screens {
					if screen.ID < 1 || int(screen.ID) > len(streams) {
						return fmt.Errorf("unknown portal stream")
					}
					st := streams[screen.ID-1]
					selected.Layers = append(selected.Layers, capture.Layer{Node: st.Node, FD: options.FD, X: screen.Bounds.Min.X, Y: screen.Bounds.Min.Y, Width: screen.Bounds.Dx(), Height: screen.Bounds.Dy()})
				}
			}
			log.Printf("RFB codec=%s dimensions=%dx%d screens=%d bitrate=%d fps=%d", request.Codec, selected.Width, selected.Height, len(request.Desktop.Screens), selected.Bitrate, selected.FPS)
			return capture.Run(ctx, selected, func(f capture.Frame) error { return send(f.Data) })
		}
		if *allowResize {
			srv.SetDesktop = func(ctx context.Context, d server.DesktopLayout) error {
				if !*resizeOutputMode {
					return nil
				}
				names := strings.Split(*inputOutput, ",")
				var changes []input.OutputMode
				for _, screen := range d.Screens {
					if screen.ID < 1 || int(screen.ID) > len(names) || names[screen.ID-1] == "" {
						return fmt.Errorf("output-mode resize requires named outputs")
					}
					changes = append(changes, input.OutputMode{Name: names[screen.ID-1], Width: screen.Bounds.Dx(), Height: screen.Bounds.Dy(), X: screen.Bounds.Min.X, Y: screen.Bounds.Min.Y})
				}
				return input.ConfigureOutputs(ctx, changes)
			}
		}
		srv.EmbeddedCursor = !*test && !localCursor
		if localCursor {
			srv.OpenCursor = func() (server.Cursor, error) { return input.OpenCursors(strings.Split(*inputOutput, ","), *inputSeat) }
		}
		if !*noAudio {
			if err := capture.AudioELDAvailable(); err != nil {
				log.Printf("ARD audio unavailable: %v", err)
			} else {
				srv.ARDAudio = func(ctx context.Context, send func([]byte) error) error { return capture.AudioELD(ctx, *test, send) }
			}
			srv.Audio = func(ctx context.Context, f server.AudioFormat, send func([]byte) error) error {
				return capture.Audio(ctx, f.Format, f.Channels, f.Rate, *test, send)
			}
		}
		if !*noClipboard && !*test {
			srv.OpenClipboard = func() (server.Clipboard, error) { return input.OpenClipboard(*inputSeat) }
		}
		if *inputOutput != "" {
			srv.OpenInput = func() (server.InputSession, error) {
				names := strings.Split(*inputOutput, ",")
				if len(streams) > 0 && len(names) != len(streams) {
					return nil, fmt.Errorf("input-output requires one name per portal stream, in selection order")
				}
				return input.OpenOutputs(names, input.Options{Seat: *inputSeat, Rules: *keyboardRules, Model: *keyboardModel, XKBOptions: *keyboardOptions, Layout: *keyboardLayout, Variant: *keyboardVariant, Transform: uint32(*inputTransform)})
			}
		}
		log.Printf("Mirage RFB listener: %s", listener.Addr())
		if err := srv.Serve(ctx, listener); err != nil && !errors.Is(err, context.Canceled) {
			log.Fatal(err)
		}
		return
	}
	count, bytes := 0, 0
	done := errors.New("probe complete")
	start := time.Now()
	err := capture.Run(ctx, options, func(f capture.Frame) error {
		count++
		bytes += len(f.Data)
		if count >= *frames {
			return done
		}
		return nil
	})
	if !errors.Is(err, done) {
		log.Fatal(err)
	}
	fmt.Printf("codec=%s frames=%d bytes=%d dimensions=%dx%d elapsed=%s hardware_encoder=VA-API\n", *codec, count, bytes, *width, *height, time.Since(start))
}
