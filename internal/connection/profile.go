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
	ProtocolRDP = "rdp" // Windows Remote Desktop (not yet supported)
)

// Picture qualities.
const (
	QualityAuto   = "auto"   // macOS: high-performance mode when available, else smooth
	QualitySmooth = "smooth" // 15-bit adaptive pictures
	QualityClear  = "clear"  // lossless pictures
)

// Profile is one saved remote computer. Passwords are not stored.
type Profile struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Host     string    `json:"host"`
	User     string    `json:"user,omitempty"`
	Proto    string    `json:"proto"`
	Quality  string    `json:"quality"`
	Group    string    `json:"group,omitempty"`
	Clip     bool      `json:"clipboard"`
	Favorite bool      `json:"favorite,omitempty"`
	Remember bool      `json:"remember,omitempty"`
	LastUsed time.Time `json:"lastUsed,omitzero"`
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
