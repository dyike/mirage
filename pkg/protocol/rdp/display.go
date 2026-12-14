package rdp

import (
	"encoding/binary"
	"errors"
	"sync"
)

// MS-RDPEDISP PDU types.
const (
	displayMonitorLayout uint32 = 2
	displayCaps          uint32 = 5
)

var errDisplay = &ProtocolError{"invalid display control PDU"}

// ErrDisplayUnavailable means the server has not offered display control
// (yet); the requested size is kept and sent once the channel is ready.
var ErrDisplayUnavailable = errors.New("rdp: display control is not available yet")

type displayLayout struct {
	w, h  int
	scale uint32
}

// displayControl is shared by the reader, which owns the channel lifecycle,
// and the UI, which requests sizes. Requests made before the server's caps
// or while DRDYNVC is suspended are sent by the reader when it can.
type displayControl struct {
	mu          sync.Mutex
	id          uint32
	open, ready bool
	suspended   bool
	maxArea     uint64 // MaxMonitorAreaFactorA * MaxMonitorAreaFactorB
	pending     bool
	want, sent  displayLayout
}

// normalizeDisplay applies MS-RDPEDISP 2.2.2.2.1: an even width and both
// sides within 200..8192, with desktop scaling within 100..500 percent.
func normalizeDisplay(w, h int, scale uint32) displayLayout {
	w = min(8192, max(200, w)) &^ 1
	h = min(8192, max(200, h))
	return displayLayout{w, h, min(500, max(100, scale))}
}

func appendMonitorLayout(dst []byte, l displayLayout) []byte {
	le := binary.LittleEndian
	dst = le.AppendUint32(dst, displayMonitorLayout)
	dst = le.AppendUint32(dst, 16+40)
	dst = le.AppendUint32(dst, 40) // MonitorLayoutSize
	dst = le.AppendUint32(dst, 1)  // NumMonitors
	dst = le.AppendUint32(dst, 1)  // DISPLAYCONTROL_MONITOR_PRIMARY
	dst = le.AppendUint32(dst, 0)  // Left
	dst = le.AppendUint32(dst, 0)  // Top
	dst = le.AppendUint32(dst, uint32(l.w))
	dst = le.AppendUint32(dst, uint32(l.h))
	// Physical size in millimetres at the requested logical DPI, matching
	// the GCC core data sent at connection time.
	dst = le.AppendUint32(dst, uint32(l.w)*2540/(96*l.scale))
	dst = le.AppendUint32(dst, uint32(l.h)*2540/(96*l.scale))
	dst = le.AppendUint32(dst, 0) // ORIENTATION_LANDSCAPE
	dst = le.AppendUint32(dst, l.scale)
	return le.AppendUint32(dst, 100) // DeviceScaleFactor
}

// parseDisplayCaps returns the largest permitted monitor area. Unknown PDU
// types from a newer server are ignored.
func parseDisplayCaps(b []byte) (area uint64, ok bool, err error) {
	le := binary.LittleEndian
	if len(b) < 8 || int(le.Uint32(b[4:])) != len(b) {
		return 0, false, errDisplay
	}
	if le.Uint32(b) != displayCaps {
		return 0, false, nil
	}
	if len(b) != 20 || le.Uint32(b[8:]) == 0 {
		return 0, false, errDisplay
	}
	return uint64(le.Uint32(b[12:])) * uint64(le.Uint32(b[16:])), true, nil
}

// Resize asks the server to change the desktop to w×h pixels at scale
// percent. The server answers with a graphics reset (OnResize). A request
// that cannot be sent yet is kept, and only the latest one is sent.
func (c *Client) Resize(w, h int, scale uint32) error {
	d := &c.display
	d.mu.Lock()
	defer d.mu.Unlock()
	d.want, d.pending = normalizeDisplay(w, h, scale), true
	if !d.open || !d.ready || d.suspended {
		return ErrDisplayUnavailable
	}
	return c.sendDisplayLocked()
}

// sendDisplayLocked writes the pending layout. Callers hold display.mu.
func (c *Client) sendDisplayLocked() error {
	d := &c.display
	if !d.pending || !d.open || !d.ready || d.suspended {
		return nil
	}
	d.pending = false
	if d.want == d.sent {
		return nil
	}
	if d.maxArea != 0 && uint64(d.want.w)*uint64(d.want.h) > d.maxArea {
		return &ProtocolError{"requested desktop exceeds the server's display control area"}
	}
	var buf [56]byte
	if err := c.sender.send(d.id, appendMonitorLayout(buf[:0], d.want), c.writeDVC); err != nil {
		return err
	}
	d.sent = d.want
	c.wheelScale.Store(d.want.scale)
	return nil
}

// displayEvent runs on the reader for display control channel events.
func (c *Client) displayEvent(e dvcEvent) error {
	d := &c.display
	d.mu.Lock()
	defer d.mu.Unlock()
	switch e.kind {
	case dvcDisplayOpened:
		d.id, d.open, d.ready = e.id, true, false
	case dvcDisplayClosed:
		d.open, d.ready = false, false
	case dvcDisplayMessage:
		area, ok, err := parseDisplayCaps(e.data)
		if err != nil || !ok {
			return err
		}
		d.maxArea, d.ready = area, true
		return c.sendDisplayLocked()
	}
	return nil
}

// displaySuspend mirrors DRDYNVC suspension for UI-thread writes.
func (c *Client) displaySuspend(suspended bool) error {
	d := &c.display
	d.mu.Lock()
	defer d.mu.Unlock()
	d.suspended = suspended
	return c.sendDisplayLocked()
}
