// Package rdp implements a pure Go RDP client with native H.264 decoding.
// The UI entry remains gated pending Windows graphics/performance acceptance.
package rdp

// ProtocolError reports an invalid or unsupported RDP wire message.
type ProtocolError struct{ Reason string }

func (e *ProtocolError) Error() string { return "rdp: " + e.Reason }
