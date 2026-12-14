package rfb

import "errors"

const microphoneEncoding = 0x4d4d4931
const microphoneMessage = 247

func (c *Client) SupportsMicrophone() bool { return c.micSupported.Load() }

func (c *Client) StartMicrophone() error {
	c.micFailed.Store(false)
	return c.microphonePacket(1, nil)
}
func (c *Client) StopMicrophone() error { return c.microphonePacket(0, nil) }
func (c *Client) SendMicrophone(pcm []byte) error {
	if len(pcm) != 640 {
		return errors.New("expected 20 ms mono 16 kHz S16LE")
	}
	if c.micFailed.Load() {
		return errors.New("remote virtual microphone unavailable; check mirage-server logs")
	}
	return c.microphonePacket(2, pcm)
}

func (c *Client) microphonePacket(op byte, pcm []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if !c.SupportsMicrophone() || c.closing.Load() || c.inputBlocked() {
		return errors.New("microphone channel unavailable")
	}
	var msg [644]byte
	msg[0], msg[1] = microphoneMessage, op
	be.PutUint16(msg[2:], uint16(len(pcm)))
	copy(msg[4:], pcm)
	return c.send(msg[:4+len(pcm)])
}
