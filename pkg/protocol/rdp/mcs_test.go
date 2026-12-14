package rdp

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"image"
	"os"
	"strings"
	"testing"
	"time"
)

func TestBERPERLengths(t *testing.T) {
	for _, n := range []int{0, 1, 127, 128, 255, 256, 32767} {
		encoded := appendPERLength(nil, n)
		r := wireReader{b: encoded}
		if got := r.perLength(); got != n || r.err != nil || len(r.b) != 0 {
			t.Fatalf("PER %d = %x -> %d, %v", n, encoded, got, r.err)
		}
		payload := bytes.Repeat([]byte{0x55}, n)
		encoded = appendBER(nil, 4, payload)
		r = wireReader{b: encoded}
		if got := r.ber(4); !bytes.Equal(got, payload) || r.err != nil || len(r.b) != 0 {
			t.Fatalf("BER length %d failed", n)
		}
	}
	for _, invalid := range [][]byte{{4, 0x80}, {4, 0x83, 1, 2, 3}, {4, 2, 0}, {0x7f}, {4, 0xff}} {
		r := wireReader{b: invalid}
		r.ber(4)
		if r.err == nil {
			t.Fatalf("accepted malformed BER %x", invalid)
		}
	}
	// MS-RDPBCGR 4.1.3: targetParameters from the annotated Connect-Initial.
	want, _ := hex.DecodeString("30190201220201020201000201010201000201010202ffff020102")
	var parameters []byte
	for _, value := range []uint32{34, 2, 0, 1, 0, 1, 65535, 2} {
		parameters = appendBERInteger(parameters, value)
	}
	if got := appendBER(nil, 0x30, parameters); !bytes.Equal(got, want) {
		t.Fatalf("MCS domain parameters = %x, want %x", got, want)
	}
}

func TestClientGCCCoreAndChannels(t *testing.T) {
	gcc, err := clientGCC(Config{DesktopSize: image.Pt(3840, 2160)}, securityHybrid, true)
	if err != nil {
		t.Fatal(err)
	}
	r := wireReader{b: gcc}
	if !bytes.Equal(r.take(7), []byte{0, 5, 0, 20, 124, 0, 1}) {
		t.Fatal("wrong T.124 identifier")
	}
	length := r.perLength()
	if length != len(r.b) {
		t.Fatal("GCC conference length mismatch")
	}
	if !bytes.Equal(r.take(12), []byte{0, 8, 0, 16, 0, 1, 0xc0, 0, 'D', 'u', 'c', 'a'}) {
		t.Fatal("wrong conference request")
	}
	length = r.perLength()
	if length != len(r.b) {
		t.Fatal("GCC user-data length mismatch")
	}
	core := r.take(234)
	if binary.LittleEndian.Uint16(core) != 0xc001 || binary.LittleEndian.Uint16(core[2:]) != 234 ||
		binary.LittleEndian.Uint16(core[8:]) != 3840 || binary.LittleEndian.Uint16(core[10:]) != 2160 ||
		binary.LittleEndian.Uint32(core[212:]) != uint32(securityHybrid) {
		t.Fatalf("invalid core block %x", core)
	}
	security := r.take(12)
	if binary.LittleEndian.Uint16(security) != 0xc002 || !bytes.Equal(security[4:], make([]byte, 8)) {
		t.Fatal("requested Standard RDP encryption over TLS")
	}
	network := r.take(20)
	if binary.LittleEndian.Uint16(network) != 0xc003 || binary.LittleEndian.Uint32(network[4:]) != 1 ||
		!bytes.Equal(network[8:16], []byte("drdynvc\x00")) || binary.LittleEndian.Uint32(network[16:]) != 0x80000000 {
		t.Fatal("wrong static-channel negotiation")
	}
	message := r.take(8)
	if binary.LittleEndian.Uint16(message) != 0xc006 || r.err != nil || len(r.b) != 0 {
		t.Fatal("missing auto-detect message channel")
	}
	for _, size := range []image.Point{{1, 1000}, {1000, 0}, {-1, 1000}, {8192, 8192}} {
		if _, err := clientGCC(Config{DesktopSize: size}, securityTLS, false); err == nil {
			t.Fatalf("accepted desktop size %v", size)
		}
	}
}

func TestClientGCCRequestsClipboardChannel(t *testing.T) {
	gcc, err := clientGCC(Config{Clipboard: true}, securityHybrid, false)
	if err != nil {
		t.Fatal(err)
	}
	want := []byte{0x03, 0xc0, 32, 0, 2, 0, 0, 0}
	want = append(want, "drdynvc\x00"...)
	want = binary.LittleEndian.AppendUint32(want, 0x80000000)
	want = append(want, "cliprdr\x00"...)
	want = binary.LittleEndian.AppendUint32(want, 0x80a00000)
	if !bytes.HasSuffix(gcc, want) {
		t.Fatalf("network block %x", gcc[len(gcc)-32:])
	}
}

const serverGCCGolden = "000500147c00012a14760a01010001c0004d63446e24010c0c000400080003000000020c0c000000000000000000030c0c00eb030100ec030000"

const connectResponseGolden = "7f665d0a010002010030190201220201030201000201010201000201010202ffff020102043a" + serverGCCGolden

func TestConnectResponseGoldenAndPDUSize(t *testing.T) {
	wire := unhex(connectResponseGolden)
	channels, err := parseConnectResponse(wire, false)
	if err != nil || channels.io != 1003 || channels.drdynvc != 1004 || channels.maxPDU != maxPacketSize-7 {
		t.Fatalf("ConnectResponse = %+v, %v", channels, err)
	}
	for n := 0; n < len(wire); n++ {
		if _, err := parseConnectResponse(wire[:n], false); err == nil {
			t.Fatalf("accepted truncated ConnectResponse at %d", n)
		}
	}
	// Domain maxMCSPDUSize is negotiated, not assumed to be 65535.
	const sizeAt = 31
	if wire[sizeAt] != 0xff || wire[sizeAt+1] != 0xff {
		t.Fatal("wrong golden size offset")
	}
	binary.BigEndian.PutUint16(wire[sizeAt:], 1056)
	channels, err = parseConnectResponse(wire, false)
	if err != nil || channels.maxPDU != 1056 {
		t.Fatalf("small MCS budget: %+v %v", channels, err)
	}
	binary.BigEndian.PutUint16(wire[sizeAt:], 1055)
	if _, err := parseConnectResponse(wire, false); err == nil {
		t.Fatal("accepted MCS budget below advertised minimum")
	}
}

func TestServerGCC(t *testing.T) {
	// GCC header from MS-RDPBCGR 4.1.4, followed by a TLS response with
	// our one requested static channel. No key material is expected under TLS.
	wire, _ := hex.DecodeString(serverGCCGolden)
	channels, err := serverGCC(wire, false)
	if err != nil || channels.io != 1003 || channels.drdynvc != 1004 {
		t.Fatalf("channels %+v, %v", channels, err)
	}
	for n := 0; n < len(wire); n++ {
		if _, err := serverGCC(wire[:n], false); err == nil {
			t.Fatalf("accepted truncated GCC at %d", n)
		}
	}
	bad := bytes.Clone(wire)
	bad[21]++
	if _, err := serverGCC(bad, false); err == nil {
		t.Fatal("accepted wrong GCC block length")
	}
	// Two requested channels: drdynvc then cliprdr, with no padding.
	two := unhex(strings.Replace(serverGCCGolden, "eb030100ec030000", "eb030200ec03ed03", 1))
	if channels, err = serverGCC(two, false); err != nil || channels.drdynvc != 1004 || channels.staticCount != 2 {
		t.Fatalf("two channels %+v, %v", channels, err)
	}
	if err = channels.assign(staticChannels(Config{Clipboard: true})); err != nil || channels.cliprdr != 1005 || channels.rdpsnd != 0 {
		t.Fatalf("assigned %+v, %v", channels, err)
	}
	if err = channels.assign(staticChannels(Config{Clipboard: true, Audio: true})); err == nil {
		t.Fatal("accepted fewer channels than requested")
	}
	// Four channels: clipboard and audio, with rdpsnd and rdpdr last.
	four := unhex(strings.Replace(strings.Replace(serverGCCGolden, "030c0c00eb030100ec030000", "030c1000eb030400ec03ed03ee03ef03", 1), "4d63446e24", "4d63446e28", 1))
	if channels, err = serverGCC(four, false); err != nil {
		t.Fatalf("four channels: %v", err)
	}
	if err = channels.assign(staticChannels(Config{Clipboard: true, Audio: true})); err != nil || channels.cliprdr != 1005 || channels.rdpsnd != 1006 || channels.rdpdr != 1007 {
		t.Fatalf("assigned %+v, %v", channels, err)
	}
	if _, err = serverGCC(unhex(strings.Replace(serverGCCGolden, "eb030100ec030000", "eb030200ec03eb03", 1)), false); err == nil {
		t.Fatal("accepted cliprdr on the I/O channel")
	}
}

func TestRealServerMCS(t *testing.T) {
	address, pin := os.Getenv("MIRAGE_RDP_TEST_HOST"), os.Getenv("MIRAGE_RDP_TEST_CERT")
	if address == "" {
		t.Skip("set MIRAGE_RDP_TEST_HOST and MIRAGE_RDP_TEST_CERT for real-server MCS testing")
	}
	if pin == "" {
		t.Fatal("a trusted certificate pin is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cfg := Config{CertFingerprint: pin, Username: os.Getenv("MIRAGE_RDP_TEST_USER"), Domain: os.Getenv("MIRAGE_RDP_TEST_DOMAIN"), Password: os.Getenv("MIRAGE_RDP_TEST_PASS")}
	transport, err := dialTransport(ctx, address, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer transport.conn.NetConn().Close()
	channels, err := transport.connectMCS(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("MCS user=%d IO=%d drdynvc=%d message=%d", channels.user, channels.io, channels.drdynvc, channels.message)
}

func FuzzServerGCC(f *testing.F) {
	seed, _ := hex.DecodeString(serverGCCGolden)
	f.Add(seed)
	f.Add(unhex(connectResponseGolden))
	f.Fuzz(func(t *testing.T, data []byte) {
		serverGCC(data, true)
		parseConnectResponse(data, true)
	})
}
