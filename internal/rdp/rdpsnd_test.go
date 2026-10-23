package rdp

import (
	"bytes"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"testing"
)

func audioFormatEntry(tag, channels uint16, rate uint32, bits uint16, extra []byte) []byte {
	le := binary.LittleEndian
	align := channels * bits / 8
	b := le.AppendUint16(nil, tag)
	b = le.AppendUint16(b, channels)
	b = le.AppendUint32(b, rate)
	b = le.AppendUint32(b, rate*uint32(align))
	b = le.AppendUint16(b, align)
	b = le.AppendUint16(b, bits)
	b = le.AppendUint16(b, uint16(len(extra)))
	return append(b, extra...)
}

// serverSoundFormats offers AAC, 8-bit PCM, then 44.1 kHz stereo and
// 22.05 kHz mono 16-bit PCM.
func serverSoundFormats(version uint16) []byte {
	le := binary.LittleEndian
	b := make([]byte, 14)
	b = le.AppendUint16(b, 4)
	b = append(b, 0)
	b = le.AppendUint16(b, version)
	b = append(b, 0)
	b = append(b, audioFormatEntry(0xa106, 2, 48000, 16, []byte{1, 2, 3})...)
	b = append(b, audioFormatEntry(waveFormatPCM, 2, 44100, 8, nil)...)
	b = append(b, audioFormatEntry(waveFormatPCM, 2, 44100, 16, nil)...)
	return append(b, audioFormatEntry(waveFormatPCM, 1, 22050, 16, nil)...)
}

func TestSoundFormatNegotiation(t *testing.T) {
	formats, encoded, version, err := parseSoundFormats(serverSoundFormats(8))
	if err != nil || version != 8 || len(formats) != 2 || formats[0] != (audioFormat{44100, 2}) || formats[1] != (audioFormat{22050, 1}) {
		t.Fatal(formats, version, err)
	}
	want := append(audioFormatEntry(waveFormatPCM, 2, 44100, 16, nil), audioFormatEntry(waveFormatPCM, 1, 22050, 16, nil)...)
	if !bytes.Equal(encoded, want) {
		t.Fatalf("client formats %x, want %x", encoded, want)
	}
	reply := clientSoundFormats(encoded, 2, 10)
	if reply[0] != sndFormats || binary.LittleEndian.Uint16(reply[2:]) != uint16(len(reply)-4) ||
		binary.LittleEndian.Uint16(reply[18:]) != 2 || binary.LittleEndian.Uint16(reply[21:]) != sndVersion {
		t.Fatalf("reply %x", reply)
	}
	for _, bad := range [][]byte{nil, serverSoundFormats(8)[:30], append(serverSoundFormats(8), 0)} {
		if _, _, _, err := parseSoundFormats(bad); err == nil {
			t.Fatalf("accepted %x", bad)
		}
	}
}

func TestRunAudioAndDeviceRedirection(t *testing.T) {
	channels := mcsChannels{user: 1008, io: 1003, drdynvc: 1004, rdpsnd: 1005, rdpdr: 1006}
	type played struct {
		rate, channels int
		pcm            string
	}
	got := make(chan played, 4)
	tr := scriptedTransport(t, func(conn *tls.Conn) error {
		r := &packetReader{r: conn}
		le := binary.LittleEndian
		static := func(channel uint16, b []byte) error {
			return peerWriteData(conn, channel, channelPacket(uint32(len(b)), 3, b))
		}
		expectStatic := func(channel uint16, want []byte) error {
			m, err := peerReadData(r)
			if err != nil || m.channel != channel || len(m.payload) < 8 || !bytes.Equal(m.payload[8:], want) {
				return fmt.Errorf("static %d: %x, want %x (%v)", channel, m.payload, want, err)
			}
			return nil
		}
		// rdpdr: announce, capabilities, then an empty device list.
		if err := static(1006, rdpdrPDU(rdpdrServerAnnounce, []byte{1, 0, 13, 0, 7, 0, 0, 0})); err != nil {
			return err
		}
		if err := expectStatic(1006, rdpdrPDU(rdpdrClientIDConfirm, []byte{1, 0, 13, 0, 7, 0, 0, 0})); err != nil {
			return err
		}
		name := utf16LE("MIRAGE\x00")
		if err := expectStatic(1006, rdpdrPDU(rdpdrClientName, append(gfxDwords(1, 0, uint32(len(name))), name...))); err != nil {
			return err
		}
		caps := append([]byte{1, 0, 0, 0}, append([]byte{1, 0, 44, 0, 2, 0, 0, 0}, make([]byte, 36)...)...)
		if err := static(1006, rdpdrPDU(rdpdrServerCapability, caps)); err != nil {
			return err
		}
		if err := expectStatic(1006, rdpdrCapabilities(2, 13)); err != nil {
			return err
		}
		if err := static(1006, rdpdrPDU(rdpdrClientIDConfirm, []byte{1, 0, 13, 0, 7, 0, 0, 0})); err != nil {
			return err
		}
		if err := expectStatic(1006, rdpdrPDU(rdpdrDeviceListAnnounce, []byte{0, 0, 0, 0})); err != nil {
			return err
		}
		// AUDIO_PLAYBACK_DVC: formats, training and a Wave2 block.
		if err := peerSendDVC(conn, []byte{0x50, 0, 1, 0}); err != nil {
			return err
		}
		if _, err := peerReadDVC(r); err != nil {
			return err
		}
		if err := peerSendDVC(conn, append([]byte{0x10, 15}, append([]byte(audioChannelName), 0)...)); err != nil {
			return err
		}
		if response, err := peerReadDVC(r); err != nil || !bytes.Equal(response, []byte{0x10, 15, 0, 0, 0, 0}) {
			return fmt.Errorf("CREATE response %x %v", response, err)
		}
		expectDVC := func(want []byte) error {
			b, err := peerReadDVC(r)
			if err != nil || !bytes.Equal(b, append([]byte{0x30, 15}, want...)) {
				return fmt.Errorf("audio DVC %x, want %x (%v)", b, want, err)
			}
			return nil
		}
		if err := peerSendDVC(conn, append([]byte{0x30, 15}, soundPDU(sndFormats, serverSoundFormats(8))...)); err != nil {
			return err
		}
		_, encoded, _, _ := parseSoundFormats(serverSoundFormats(8))
		if err := expectDVC(clientSoundFormats(encoded, 2, 8)); err != nil {
			return err
		}
		if err := expectDVC(soundPDU(sndQualityMode, []byte{2, 0, 0, 0})); err != nil {
			return err
		}
		if err := peerSendDVC(conn, append([]byte{0x30, 15}, soundPDU(sndTraining, []byte{9, 0, 0, 0})...)); err != nil {
			return err
		}
		if err := expectDVC(soundPDU(sndTraining, []byte{9, 0, 0, 0})); err != nil {
			return err
		}
		wave2 := append([]byte{0x20, 0, 1, 0, 5, 0, 0, 0}, le.AppendUint32(nil, 1234)...)
		wave2 = append(wave2, "PCMDATA!"...) // two stereo frames
		if err := peerSendDVC(conn, append([]byte{0x30, 15}, soundPDU(sndWave2, wave2)...)); err != nil {
			return err
		}
		b, err := peerReadDVC(r)
		if err != nil || len(b) != 2+8 || b[2] != sndWaveConfirm || b[8] != 5 {
			return fmt.Errorf("wave confirm %x %v", b, err)
		}
		// rdpsnd static: Wave Info, then the Wave PDU whose first four
		// bytes are padding standing in for the Wave Info's prefix.
		if err := static(1005, soundPDU(sndFormats, serverSoundFormats(5))); err != nil {
			return err
		}
		if err := expectStatic(1005, clientSoundFormats(encoded, 2, 5)); err != nil {
			return err
		}
		info := soundPDU(sndWave, []byte{0x40, 0, 0, 0, 6, 0, 0, 0, 'W', 'A', 'V', 'E'})
		binary.LittleEndian.PutUint16(info[2:], 12+8-4) // the audio is 8 bytes
		if err := static(1005, info); err != nil {
			return err
		}
		if err := static(1005, []byte{0, 0, 0, 0, 'D', 'A', 'T', 'A'}); err != nil {
			return err
		}
		m, err := peerReadData(r)
		if err != nil || m.channel != 1005 || m.payload[8] != sndWaveConfirm || m.payload[14] != 6 {
			return fmt.Errorf("static wave confirm %x %v", m.payload, err)
		}
		return peerWriteData(conn, 1003, appendShareData(nil, 1, 1002, 0x2f, gfxDwords(5)))
	})
	c := newClient(tr, Config{Audio: true, OnAudio: func(rate, ch int, pcm []byte) { got <- played{rate, ch, string(pcm)} }},
		channels, &activation{demand: demandActive{shareID: 1, size: image.Pt(64, 64), inputFlags: 0x13d}})
	defer c.Close()
	if err := c.classic.resize(64, 64); err != nil {
		t.Fatal(err)
	}
	var server *ServerError
	if err := c.Run(); !errors.As(err, &server) || server.Code != 5 {
		t.Fatal(err)
	}
	for _, want := range []played{{22050, 1, "PCMDATA!"}, {44100, 2, "WAVEDATA"}} {
		if p := <-got; p != want {
			t.Fatalf("played %+v, want %+v", p, want)
		}
	}
}

func TestRDPDRRejectsMalformedAnnounce(t *testing.T) {
	if _, err := rdpdrGeneralVersion([]byte{1, 0, 0, 0, 1, 0, 40, 0, 3, 0, 0, 0}); err == nil {
		t.Fatal("accepted a truncated general capability")
	}
	if v, err := rdpdrGeneralVersion(append([]byte{1, 0, 0, 0, 1, 0, 40, 0, 1, 0, 0, 0}, make([]byte, 32)...)); err != nil || v != 1 {
		t.Fatal(v, err)
	}
}
