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

func TestClipboardWire(t *testing.T) {
	if got := clipboardText("a\nb\r\nc"); !bytes.Equal(got, []byte{'a', 0, '\r', 0, '\n', 0, 'b', 0, '\r', 0, '\n', 0, 'c', 0, 0, 0}) {
		t.Fatalf("UTF-16 CRLF text %x", got)
	}
	if got := decodeClipboardText(clipboardText("剪贴板\n😀"), cfUnicodeText); got != "剪贴板\n😀" {
		t.Fatalf("round trip %q", got)
	}
	if got := decodeClipboardText([]byte("ab\r\nc\x00junk"), cfText); got != "ab\nc" {
		t.Fatalf("CF_TEXT %q", got)
	}
	if long, err := parseClipboardCaps(unhex("0100000001000c00020000003e000000")); err != nil || !long {
		t.Fatal("Windows caps", long, err)
	}
	for _, bad := range []string{"", "01000000", "0100000001000200"} {
		if _, err := parseClipboardCaps(unhex(bad)); err == nil {
			t.Fatalf("accepted caps %s", bad)
		}
	}
	// Windows' long-name list: two unnamed formats and a named one.
	long := unhex("01000000" + "0000" + "0d000000" + "0000" + "79c00000" + "45006e0074000000")
	if ids, err := parseFormatIDs(long, true); err != nil || len(ids) != 3 || ids[1] != cfUnicodeText || ids[2] != 0xc079 {
		t.Fatal(ids, err)
	}
	short := append(binary.LittleEndian.AppendUint32(nil, cfUnicodeText), make([]byte, 32)...)
	if ids, err := parseFormatIDs(short, false); err != nil || len(ids) != 1 || ids[0] != cfUnicodeText {
		t.Fatal(ids, err)
	}
	for _, bad := range []struct {
		data []byte
		long bool
	}{{[]byte{1, 0, 0}, true}, {unhex("0d0000004500"), true}, {short[:20], false}} {
		if _, err := parseFormatIDs(bad.data, bad.long); err == nil {
			t.Fatalf("accepted format list %x", bad.data)
		}
	}
	if got := clipboardFormats(true, true); !bytes.Equal(got, unhex("02000000060000000d0000000000")) {
		t.Fatalf("format list %x", got)
	}
	if got := clipboardFormats(false, true); !bytes.Equal(got, unhex("0200000000000000")) {
		t.Fatalf("empty format list %x", got)
	}
}

func TestRunClipboardBothDirections(t *testing.T) {
	channels := mcsChannels{user: 1007, io: 1003, drdynvc: 1004, cliprdr: 1005}
	ready, copied := make(chan struct{}), make(chan error, 1)
	received := make(chan string, 1)
	var c *Client
	tr := scriptedTransport(t, func(conn *tls.Conn) error {
		r := &packetReader{r: conn}
		send := func(typ, flags uint16, data []byte) error {
			pdu := clipboardPDU(nil, typ, flags, data)
			return peerWriteData(conn, 1005, channelPacket(uint32(len(pdu)), 0x13, pdu))
		}
		expect := func(want []byte) error {
			m, err := peerReadData(r)
			if err != nil {
				return err
			}
			if m.channel != 1005 || len(m.payload) < 8 || binary.LittleEndian.Uint32(m.payload[4:]) != 0x13 || !bytes.Equal(m.payload[8:], want) {
				return fmt.Errorf("clipboard PDU %x on %d, want %x", m.payload, m.channel, want)
			}
			return nil
		}
		if err := send(cbClipCaps, 0, unhex("0100000001000c00020000003e000000")); err != nil {
			return err
		}
		if err := send(cbMonitorReady, 0, nil); err != nil {
			return err
		}
		if err := expect(clipboardCaps()); err != nil {
			return err
		}
		// Text copied before Monitor Ready is offered once it arrives.
		if err := expect(clipboardFormats(true, true)); err != nil {
			return err
		}
		ready <- struct{}{}
		if err := <-copied; err != nil {
			return err
		}
		if err := expect(clipboardFormats(true, true)); err != nil {
			return err
		}
		if err := send(cbFormatListResponse, cbResponseOK, nil); err != nil {
			return err
		}
		// Windows pastes: it requests the text it was offered.
		if err := send(cbFormatDataRequest, 0, binary.LittleEndian.AppendUint32(nil, cfUnicodeText)); err != nil {
			return err
		}
		if err := expect(clipboardPDU(nil, cbFormatDataResponse, cbResponseOK, clipboardText("local\ntext"))); err != nil {
			return err
		}
		// Windows copies: the client acknowledges and fetches the text.
		if err := send(cbFormatList, 0, unhex("01000000"+"0000"+"0d000000"+"0000")); err != nil {
			return err
		}
		if err := expect(clipboardPDU(nil, cbFormatListResponse, cbResponseOK, nil)); err != nil {
			return err
		}
		if err := expect(clipboardPDU(nil, cbFormatDataRequest, 0, binary.LittleEndian.AppendUint32(nil, cfUnicodeText))); err != nil {
			return err
		}
		if err := send(cbFormatDataResponse, cbResponseOK, clipboardText("remote\ntext")); err != nil {
			return err
		}
		// The local text was replaced by Windows' copy: a paste now fails.
		if err := send(cbFormatDataRequest, 0, binary.LittleEndian.AppendUint32(nil, cfUnicodeText)); err != nil {
			return err
		}
		if err := expect(clipboardPDU(nil, cbFormatDataResponse, cbResponseFail, nil)); err != nil {
			return err
		}
		return peerWriteData(conn, 1003, appendShareData(nil, 1, 1002, 0x2f, gfxDwords(5)))
	})
	c = newClient(tr, Config{Clipboard: true, OnCutText: func(s string) { received <- s }}, channels, &activation{demand: demandActive{shareID: 1, size: image.Pt(64, 64), inputFlags: 0x13d}})
	defer c.Close()
	if err := c.classic.resize(64, 64); err != nil {
		t.Fatal(err)
	}
	if err := c.CutText("early"); !errors.Is(err, ErrClipboardUnavailable) {
		t.Fatal("text before Monitor Ready", err)
	}
	go func() {
		<-ready
		copied <- c.CutText("local\ntext")
	}()
	var server *ServerError
	if err := c.Run(); !errors.As(err, &server) || server.Code != 5 {
		t.Fatal(err)
	}
	if got := <-received; got != "remote\ntext" {
		t.Fatalf("remote text %q", got)
	}
}

func TestClipboardOffWithoutChannel(t *testing.T) {
	c := &Client{}
	if err := c.CutText("x"); !errors.Is(err, ErrClipboardUnavailable) {
		t.Fatal(err)
	}
}
