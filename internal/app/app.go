// Mirage is a remote desktop client for macOS Screen Sharing and VNC.
package app

import (
	"context"
	"encoding/json"
	"flag"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	gioapp "github.com/dyike/keel/gio/app"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/locale"
	"github.com/dyike/keel/ui/window"

	"github.com/dyike/mirage/internal/mobilebackground"
	"github.com/dyike/mirage/internal/probe"
	"github.com/dyike/mirage/internal/skydive"
	"github.com/dyike/mirage/internal/store"
	"github.com/dyike/mirage/internal/ui"
	"github.com/dyike/mirage/pkg/credentials"
)

var hardwareKeyboardConnected func() bool
var unobscuredCanvas func() image.Point

// Omarchy supplies titlebar gestures and window buttons through Hyprbars.
// Check once at launch so a missing or disabled plugin keeps the app controls.
func omarchyTitlebar() bool {
	if runtime.GOOS != "linux" || os.Getenv("OMARCHY_PATH") == "" || os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") == "" {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	data, err := exec.CommandContext(ctx, "hyprctl", "-j", "getoption", "plugin:hyprbars:enabled").Output()
	var option struct {
		Enabled bool `json:"bool"`
	}
	return err == nil && json.Unmarshal(data, &option) == nil && option.Enabled
}

func Run() {
	locale.Apply(locale.English())
	if runtime.GOOS == "android" || runtime.GOOS == "ios" {
		el.SetScrollbarDefault(el.ScrollbarHidden)
	}
	if len(os.Args) > 1 && os.Args[1] == "-skydive-commands" {
		skydive.PrintCommands(os.Stdout, os.Args[2:])
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "-rdp-check" {
		if err := probe.RunRDPSecurity(os.Args[2:], os.Stdout); err != nil {
			os.Exit(1)
		}
		return
	}
	// Probe mode runs inside the app bundle so it has the app's local
	// network permission (see internal/probe).
	// Development: -exec runs a freshly built tool (cmd/probe) as a child,
	// under the permission granted to this app once, instead of
	// re-signing the app (which resets the permission) for every build.
	if len(os.Args) > 2 && os.Args[1] == "-exec" {
		cmd := exec.Command(os.Args[2], os.Args[3:]...)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "-probe" {
		if err := probe.Run(os.Args[2:], os.Stdout); err != nil {
			os.Exit(1)
		}
		return
	}
	releaseInstance, ok := acquireSingleInstance()
	if !ok {
		return
	}
	defer releaseInstance()
	startProfiler()
	tuneGC()
	host := flag.String("host", "", "prefill the host field")
	user := flag.String("user", "", "prefill the username field")
	proto := flag.String("proto", "", "prefill the protocol: vnc, mac, rdp or ssh")
	rdpCert := flag.String("rdp-cert", "", "trusted RDP certificate SHA-256 for -host")
	connect := flag.Bool("connect", false, "connect to -host on startup without saving (development)")
	rdpCheckUI := flag.Bool("rdp-check-ui", false, "run credential-free RDP checks after UI startup")
	rdpCheckCert := flag.String("rdp-check-cert", "", "trusted SHA-256 pin for -rdp-check-ui")
	flag.Parse()
	keyboardCapture := newKeyboardCapture()
	prefillHost := *host
	if *rdpCheckUI {
		prefillHost = ""
	}
	options := ui.Options{Host: prefillHost, User: *user, Proto: *proto, RDPCert: *rdpCert, Connect: *connect, Password: os.Getenv("MIRAGE_PASSWORD"), KeyboardCapture: keyboardCapture.setActive, Appearance: setAppearance, SystemBars: setSystemBars, SoftwareKeyboard: setSoftwareKeyboard, HardwareKeyboard: hardwareKeyboardConnected, UnobscuredCanvas: unobscuredCanvas, SwitchInputSource: switchInputSource, Haptic: haptic, ScanQR: scanQR}
	options.ExternalTitlebar = omarchyTitlebar()
	if runtime.GOOS == "android" || runtime.GOOS == "ios" {
		options.KeepAlive = mobilebackground.SetActive
		options.BackgroundState = mobilebackground.State
		options.ConfigurePiP = mobilebackground.ConfigurePictureInPicture
		options.EnterPiP = mobilebackground.EnterPictureInPicture
		options.InPiP = mobilebackground.InPictureInPicture
	}
	a := ui.New(options, store.Open(), credentials.New())
	if runtime.GOOS == "android" || runtime.GOOS == "ios" {
		mobilebackground.SetOnChange(func(background, expired bool) {
			core.Update(func() { a.BackgroundStateChanged(background, expired) })
		})
	}
	composition := newAsyncCompositionDispatcher(func(text string, caret int, active bool) {
		core.Update(func() { a.SetNativeComposition(text, caret, active) })
	})
	setNativeCompositionHandler(composition.push)
	if keyboardCapture.start != nil {
		keyboardCapture.start(a.RemoteHardwareKey)
	}
	a.Start()
	minWidth := 0
	minHeight := 0
	if runtime.GOOS != "ios" && runtime.GOOS != "android" {
		// Leave room to cross the library's 700 dp sidebar breakpoint.
		minWidth = 600
		minHeight = 400
	}
	width, height := initialWindowSize(1280, 840)
	minWidth = min(minWidth, width)
	minHeight = min(minHeight, height)
	if runtime.GOOS == "linux" && (gioapp.ID == "" || gioapp.ID == filepath.Base(os.Args[0])) {
		gioapp.ID = "com.dyike.mirage"
	}
	winOpts := window.Options{
		// Desktop navigation shares the titlebar. macOS keeps AppKit's
		// standard traffic lights above the custom chrome.
		Frameless:           runtime.GOOS != "ios" && runtime.GOOS != "android",
		EdgeToEdge:          runtime.GOOS == "ios" || runtime.GOOS == "android",
		NativeTrafficLights: runtime.GOOS == "darwin",
		TrafficLightLayout:  &window.TrafficLightLayout{Height: kit.AppShellTitleBarHeight, Left: 16, Spacing: 20},
		Title:               "Mirage",
		Width:               width,
		Height:              height,
		MinWidth:            minWidth,
		MinHeight:           minHeight,
		Content:             a.WindowContent(),
		OnClose:             a.Close,
	}
	// Drain lifecycle events under Keel's frame lock even when the OS
	// stops drawing. Preserve normal exit when the mobile window closes.
	mobile := runtime.GOOS == "ios" || runtime.GOOS == "android"
	if mobile {
		winOpts.OnClose = func() { a.Close(); window.Quit() }
	}
	window.Open(winOpts)
	if *rdpCheckUI {
		core.Update(func() {
			go func() {
				if err := probe.RunRDPSecurity([]string{"-host", *host, "-cert", *rdpCheckCert}, os.Stdout); err != nil {
					os.Stderr.WriteString("RDP_CHECK invalid diagnostic configuration\n")
				}
			}()
		})
	}
	window.MainWithOptions(window.MainOptions{KeepAlive: mobile})
}
