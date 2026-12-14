package rdp

import (
	"encoding/binary"
	"time"
)

// MS-RDPEA message types.
const (
	sndClose       byte = 0x01
	sndWave        byte = 0x02
	sndWaveConfirm byte = 0x05
	sndTraining    byte = 0x06
	sndFormats     byte = 0x07
	sndQualityMode byte = 0x0c
	sndWave2       byte = 0x0d

	sndVersion         = 8
	sndQualityVersion  = 6 // Quality Mode PDU from this version on
	sndWaveHeader      = 12
	waveFormatPCM      = 1
	maxAudioSampleRate = 192000
)

var errAudio = &ProtocolError{"invalid audio output PDU"}

type audioFormat struct{ rate, channels int }

// audioOutput is one transport of MS-RDPEA: the rdpsnd static channel or
// the AUDIO_PLAYBACK_DVC dynamic channel. It is owned by the reader.
type audioOutput struct {
	static  staticChannel // rdpsnd reassembly; unused on the DVC
	formats []audioFormat // the client's list; waves index into it
	// A static Wave Info PDU's audio follows as the next channel message.
	pending  bool
	wave     audioWave
	waveSize int
	prefix   [4]byte
	scratch  []byte
}

type audioWave struct {
	timestamp uint16
	format    uint16
	block     byte
	arrival   time.Time
}

func soundPDU(typ byte, body []byte) []byte {
	b := binary.LittleEndian.AppendUint16([]byte{typ, 0}, uint16(len(body)))
	return append(b, body...)
}

// parseSoundFormats keeps the 16-bit PCM formats the server offers and
// returns the client's reply list with them.
func parseSoundFormats(b []byte) (formats []audioFormat, encoded []byte, version uint16, err error) {
	le := binary.LittleEndian
	if len(b) < 20 {
		return nil, nil, 0, errAudio
	}
	count, version := int(le.Uint16(b[14:])), le.Uint16(b[17:])
	b = b[20:]
	for range count {
		if len(b) < 18 || 18+int(le.Uint16(b[16:])) > len(b) {
			return nil, nil, 0, errAudio
		}
		tag, channels, rate := le.Uint16(b), int(le.Uint16(b[2:])), int(le.Uint32(b[4:]))
		bytesPerSec, align, bits := le.Uint32(b[8:]), int(le.Uint16(b[12:])), le.Uint16(b[14:])
		entry := b[:18]
		b = b[18+int(le.Uint16(b[16:])):]
		if tag != waveFormatPCM || bits != 16 || channels < 1 || channels > 2 || rate < 8000 || rate > maxAudioSampleRate ||
			align != 2*channels || bytesPerSec != uint32(rate*align) {
			continue
		}
		formats = append(formats, audioFormat{rate, channels})
		encoded = append(encoded, entry[:16]...)
		encoded = append(encoded, 0, 0) // cbSize
	}
	if len(b) != 0 {
		return nil, nil, 0, errAudio
	}
	return formats, encoded, version, nil
}

func clientSoundFormats(encoded []byte, count int, version uint16) []byte {
	le := binary.LittleEndian
	b := le.AppendUint32(nil, 1)          // TSSNDCAPS_ALIVE
	b = le.AppendUint32(b, 0xffffffff)    // dwVolume
	b = le.AppendUint32(b, 0)             // dwPitch
	b = le.AppendUint16(b, 0)             // wDGramPort: no UDP
	b = le.AppendUint16(b, uint16(count)) // wNumberOfFormats
	b = append(b, 0)                      // cLastBlockConfirmed
	b = le.AppendUint16(b, min(version, sndVersion))
	b = append(b, 0)
	return soundPDU(sndFormats, append(b, encoded...))
}

// audioMessage handles one complete MS-RDPEA message from either transport.
func (c *Client) audioMessage(a *audioOutput, msg []byte, send func([]byte) error) error {
	le := binary.LittleEndian
	if a.pending {
		// The Wave PDU: four pad bytes stand in for the Wave Info's prefix.
		a.pending = false
		if len(msg) != a.waveSize {
			return errAudio
		}
		a.scratch = append(append(a.scratch[:0], a.prefix[:]...), msg[4:]...)
		return c.playWave(a, a.wave, a.scratch, send)
	}
	if len(msg) < 4 {
		return errAudio
	}
	typ, size, body := msg[0], int(le.Uint16(msg[2:])), msg[4:]
	if typ == sndWave {
		// BodySize covers the Wave Info header and the following audio.
		if len(body) != sndWaveHeader || size < sndWaveHeader {
			return errAudio
		}
		a.wave = audioWave{le.Uint16(body), le.Uint16(body[2:]), body[4], time.Now()}
		a.waveSize, a.pending = size-sndWaveHeader+4, true
		copy(a.prefix[:], body[8:12])
		return c.checkWave(a, a.wave, a.waveSize)
	}
	if len(body) != size {
		return errAudio
	}
	switch typ {
	case sndFormats:
		formats, encoded, version, err := parseSoundFormats(body)
		if err != nil {
			return err
		}
		a.formats = formats
		if err := send(clientSoundFormats(encoded, len(formats), version)); err != nil {
			return err
		}
		if version >= sndQualityVersion {
			return send(soundPDU(sndQualityMode, []byte{2, 0, 0, 0})) // HIGH_QUALITY
		}
	case sndTraining:
		if len(body) < 4 {
			return errAudio
		}
		return send(soundPDU(sndTraining, body[:4])) // wTimeStamp, wPackSize
	case sndWave2:
		if len(body) < sndWaveHeader {
			return errAudio
		}
		wave := audioWave{le.Uint16(body), le.Uint16(body[2:]), body[4], time.Now()}
		if err := c.checkWave(a, wave, len(body)-sndWaveHeader); err != nil {
			return err
		}
		return c.playWave(a, wave, body[sndWaveHeader:], send)
	}
	// Close, volume and pitch need no reply; the local volume is the user's.
	return nil
}

func (c *Client) checkWave(a *audioOutput, w audioWave, size int) error {
	if int(w.format) >= len(a.formats) || size%(2*a.formats[w.format].channels) != 0 {
		return errAudio
	}
	return nil
}

// playWave hands PCM to the UI and confirms the block, adding the time it
// spent here as MS-RDPEA 3.2.5.2.1.5 asks.
func (c *Client) playWave(a *audioOutput, w audioWave, pcm []byte, send func([]byte) error) error {
	if len(pcm) > 0 && c.cfg.OnAudio != nil {
		f := a.formats[w.format]
		c.cfg.OnAudio(f.rate, f.channels, pcm)
	}
	body := binary.LittleEndian.AppendUint16(nil, w.timestamp+uint16(time.Since(w.arrival).Milliseconds()))
	return send(soundPDU(sndWaveConfirm, append(body, w.block, 0)))
}

func (c *Client) sendSoundStatic(pdu []byte) error {
	return c.transport.writeStaticChannel(c.channels, c.channels.rdpsnd, pdu)
}

func (c *Client) sendSoundDVC(pdu []byte) error {
	return c.sender.send(c.dvc.audio.id, pdu, c.emitDVC)
}

// rdpsndData runs on the reader for each rdpsnd channel packet.
func (c *Client) rdpsndData(packet []byte) error {
	msg, complete, err := c.soundStatic.static.accept(packet)
	if err != nil || !complete {
		return err
	}
	return c.audioMessage(&c.soundStatic, msg, c.sendSoundStatic)
}
