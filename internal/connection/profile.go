package connection

import (
	"crypto/rand"
	"encoding/hex"
	"time"
)

// Protocols a saved connection can use.
const (
	ProtocolMac = "mac" // macOS Screen Sharing (Apple dialect, account login)
	ProtocolVNC = "vnc" // any VNC server (VNC password)
	ProtocolSSH = "ssh" // Secure Shell terminal
	ProtocolRDP = "rdp" // Windows Remote Desktop
)

// Picture qualities.
const (
	QualityAuto   = "auto"   // macOS: high-performance mode when available, else smooth
	QualitySmooth = "smooth" // 15-bit adaptive pictures
	QualityClear  = "clear"  // lossless pictures
)

// Video presets tune high-performance Mac streaming independently of the
// picture encoding selected by Quality. Empty/unknown values retain Auto.
const (
	VideoAuto     = "auto"
	VideoHigh     = "high"
	VideoBalanced = "balanced"
	VideoLowData  = "low_data"
)

// Modifiers for the Copy and Paste shortcuts sent to the remote computer.
// An empty Profile.Shortcut means Command for a Mac and Control otherwise.
const (
	ShortcutCommand = "command"
	ShortcutControl = "control"
)

// Keys used to switch the remote computer's input source.
const (
	InputSwitchCtrlSpace       = "ctrl_space"
	InputSwitchSuperSpace      = "super_space"
	InputSwitchCapsLock        = "caps_lock"
	InputSwitchShift           = "shift"
	InputSwitchAltShift        = "alt_shift"
	InputSwitchCtrlShift       = "ctrl_shift"
	InputSwitchCtrlAltSpace    = "ctrl_alt_space"
	InputSwitchSuperShiftSpace = "super_shift_space"
)

// TunnelDirect in Profile.Tunnel connects without a WireGuard tunnel,
// whatever the default.
const TunnelDirect = "direct"

// Profile is one saved remote computer. Passwords are not stored.
type Profile struct {
	ID                string  `json:"id"`
	SSHNewSession     bool    `json:"ssh_new_session,omitempty"`
	SSHKeepSession    bool    `json:"ssh_keep_session,omitempty"`
	SSHSession        string  `json:"ssh_session,omitempty"`
	SSHHostKey        string  `json:"ssh_host_key,omitempty"`
	SSHKeyFile        string  `json:"ssh_key_file,omitempty"`
	SSHAuth           string  `json:"ssh_auth,omitempty"`
	KerberosPrincipal string  `json:"kerberos_principal,omitempty"`
	KerberosConfig    string  `json:"kerberos_config,omitempty"`
	KerberosHost      string  `json:"kerberos_host,omitempty"`
	Name              string  `json:"name"`
	Host              string  `json:"host"`
	User              string  `json:"user,omitempty"`
	VNCDisplayID      *uint32 `json:"vnc_display_id,omitempty"`  // nil shows the complete desktop
	VNCFingerprint    string  `json:"vnc_fingerprint,omitempty"` // explicitly trusted TLS certificate or RSA server key
	RDPCert           string  `json:"rdp_cert,omitempty"`        // explicitly trusted SHA-256 leaf certificate
	RDPScale          uint32  `json:"rdp_scale,omitempty"`       // Windows desktop percentage; 0 chooses automatically
	Proto             string  `json:"proto"`
	Quality           string  `json:"quality"`
	VideoPreset       string  `json:"video_preset,omitempty"`
	Group             string  `json:"group,omitempty"`
	Clip              bool    `json:"clipboard"`
	AdaptiveDisplay   bool    `json:"adaptive_display,omitempty"` // Mac/VNC: request dynamic server resolution matching client view
	NoAudio           bool    `json:"no_audio,omitempty"`         // RDP/VNC: disable remote sound playback
	Shortcut          string  `json:"shortcut,omitempty"`         // ShortcutCommand, ShortcutControl or "" for the protocol's
	VoiceShortcut     string  `json:"voice_shortcut,omitempty"`   // Mac input method shortcut; empty uses microphone sharing.
	InputSwitch       string  `json:"input_switch,omitempty"`
	// Tunnel selects the WireGuard configuration: "" the default one,
	// TunnelDirect none, otherwise a configuration's ID.
	Tunnel   string    `json:"tunnel,omitempty"`
	Favorite bool      `json:"favorite,omitempty"`
	Remember bool      `json:"remember,omitempty"`
	LastUsed time.Time `json:"lastUsed,omitzero"`
}

func (p Profile) SupportsAdaptiveDisplay() bool {
	return p.Proto == ProtocolMac || p.Proto == ProtocolVNC
}

func (c Profile) RDPScalePercent() uint32 {
	if c.RDPScale >= 100 && c.RDPScale <= 500 {
		return c.RDPScale
	}
	return 0
}

func (c Profile) VideoPresetKey() string {
	switch c.VideoPreset {
	case VideoHigh, VideoBalanced, VideoLowData:
		return c.VideoPreset
	default:
		return VideoAuto
	}
}

// VideoBitrateLimit is a ceiling, not a target. Remote links can use less.
// Auto applies no additional limit to local streaming.
func (c Profile) VideoBitrateLimit() uint64 {
	switch c.VideoPresetKey() {
	case VideoHigh:
		return 20_000_000
	case VideoBalanced:
		return 8_000_000
	case VideoLowData:
		return 3_000_000
	default:
		return 0
	}
}

// ShortcutKey is the modifier Copy and Paste use on the remote computer.
func (c Profile) ShortcutKey() string {
	if c.Shortcut == ShortcutCommand || c.Shortcut == ShortcutControl {
		return c.Shortcut
	}
	if c.Proto == ProtocolMac {
		return ShortcutCommand
	}
	return ShortcutControl
}

// InputSwitchKey is the shortcut used to switch the remote input source.
func (c Profile) InputSwitchKey() string {
	switch c.InputSwitch {
	case InputSwitchCtrlSpace, InputSwitchSuperSpace, InputSwitchCapsLock, InputSwitchShift, InputSwitchAltShift, InputSwitchCtrlShift, InputSwitchCtrlAltSpace, InputSwitchSuperShiftSpace:
		return c.InputSwitch
	}
	if len(InputSwitchChord(c.InputSwitch)) > 0 {
		return c.InputSwitch
	}
	if c.Proto == ProtocolMac {
		return InputSwitchCtrlSpace
	}
	return InputSwitchSuperSpace
}

// Title is the name shown for the connection.
func (c Profile) Title() string {
	if c.Name != "" {
		return c.Name
	}
	return c.Host
}

func NewID() string {
	var bytes [8]byte
	rand.Read(bytes[:])
	return hex.EncodeToString(bytes[:])
}

const (
	SSHAuthPassword   = "password"
	SSHAuthPrivateKey = "private_key"
	SSHAuthKerberos   = "kerberos"
)

// Preserve authentication for profiles saved before explicit method selection.
func (p Profile) SSHAuthMethod() string {
	if p.SSHAuth != "" {
		return p.SSHAuth
	}
	if p.SSHKeyFile != "" {
		return SSHAuthPrivateKey
	}
	return SSHAuthPassword
}
