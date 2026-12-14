package rdp

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"testing"
	"time"
)

// scriptedTransport tests the activation state machine over a real TLS
// socket. The scripted peer is a unit-test fixture, not RDP interop evidence.
func scriptedTransport(t *testing.T, script func(*tls.Conn) error) *transport {
	t.Helper()
	cert := tlsTestCertificate(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		peer, err := listener.Accept()
		if err != nil {
			done <- err
			return
		}
		defer peer.Close()
		peer.SetDeadline(time.Now().Add(4 * time.Second))
		server := tls.Server(peer, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12})
		if err := server.Handshake(); err != nil {
			done <- err
			return
		}
		done <- script(server)
	}()
	raw, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		listener.Close()
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	client, err := upgradeTLS(ctx, raw, "rdp.test", Config{OnCertificate: func(context.Context, string) bool { return true }})
	if err != nil {
		raw.Close()
		listener.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		raw.Close()
		listener.Close()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("scripted TLS peer: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Error("scripted TLS peer did not stop")
		}
	})
	return &transport{conn: client, reader: &packetReader{r: client}, negotiation: negotiationResponse{protocol: securityTLS}}
}

func peerReadData(reader *packetReader) (mcsData, error) {
	p, err := reader.next()
	if err != nil {
		return mcsData{}, err
	}
	if p.fastPath || len(p.payload) < 10 || !bytes.Equal(p.payload[:3], []byte{2, 0xf0, 0x80}) || p.payload[3] != 0x64 {
		return mcsData{}, fmt.Errorf("invalid client data envelope")
	}
	p.payload[3] = 0x68
	return parseMCSData(p.payload[3:])
}

func peerWriteData(conn *tls.Conn, channel uint16, data []byte) error {
	packet, err := appendMCSData(nil, 1002, channel, data)
	if err != nil {
		return err
	}
	packet[7] = 0x68
	_, err = conn.Write(packet)
	return err
}

func TestActivationSequenceAndEarlyDataOwnership(t *testing.T) {
	channels := mcsChannels{user: 1007, io: 1003, drdynvc: 1004, message: 1005}
	tr := scriptedTransport(t, func(conn *tls.Conn) error {
		reader := &packetReader{r: conn}
		info, err := peerReadData(reader)
		if err != nil {
			return err
		}
		if info.channel != channels.io || binary.LittleEndian.Uint16(info.payload) != 0x40 {
			return fmt.Errorf("missing Client Info")
		}
		if err := peerWriteData(conn, channels.message, unhex("00100000060034120110")); err != nil {
			return err
		}
		rtt, err := peerReadData(reader)
		if err != nil || rtt.channel != channels.message || !bytes.Equal(rtt.payload, unhex("00200000060134120000")) {
			return fmt.Errorf("missing immediate RTT response: %v", err)
		}
		if err := peerWriteData(conn, channels.io, unhex("80000000ff031000070000000200000004000000")); err != nil {
			return err
		}
		if err := peerWriteData(conn, channels.io, appendShareControl(nil, 1, 1002, unhex(demandGolden))); err != nil {
			return err
		}
		for i, typ := range []byte{0, 0x1f, 0x14, 0x14, 0x27} {
			data, err := peerReadData(reader)
			if err != nil {
				return err
			}
			p, rest, err := nextShare(data.payload)
			if err != nil || len(rest) != 0 || p.source != channels.user {
				return fmt.Errorf("bad activation PDU %d: %v", i, err)
			}
			if i == 0 {
				if p.typ != 3 {
					return fmt.Errorf("expected Confirm Active")
				}
				continue
			}
			got, body, err := parseShareData(p, 0x103ea)
			if err != nil || got != typ {
				return fmt.Errorf("activation PDU %d type = %x: %v", i, got, err)
			}
			if i == 2 && binary.LittleEndian.Uint16(body) != 4 || i == 3 && binary.LittleEndian.Uint16(body) != 1 {
				return fmt.Errorf("incorrect control sequence")
			}
		}
		if err := peerWriteData(conn, channels.drdynvc, []byte{0x50, 0, 1, 0}); err != nil {
			return err
		}
		early := appendShareData(nil, 0x103ea, 1002, 0x37, []byte{1, 2, 3})
		if err := peerWriteData(conn, channels.io, early); err != nil {
			return err
		}
		var final []byte
		final = appendShareData(final, 0x103ea, 1002, 0x1f, []byte{1, 0, 0xea, 3}) // xrdp targetUser=1002, ignored
		final = appendShareData(final, 0x103ea, 1002, 0x14, []byte{4, 0, 0, 0, 0, 0, 0, 0})
		final = appendShareData(final, 0x103ea, 1002, 0x14, []byte{2, 0, 0xef, 3, 0xea, 3, 0, 0})
		final = appendShareData(final, 0x103ea, 1002, 0x28, []byte{0, 0, 0, 0, 3, 0, 4, 0})
		final = appendShareData(final, 0x103ea, 1002, 0x2f, make([]byte, 4))
		return peerWriteData(conn, channels.io, final)
	})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	a, err := tr.activate(ctx, Config{}, channels)
	if err != nil {
		t.Fatal(err)
	}
	if a.demand.shareID != 0x103ea || len(a.early) != 3 || a.early[0].channel != channels.drdynvc ||
		!bytes.Equal(a.early[0].data, []byte{0x50, 0, 1, 0}) {
		t.Fatalf("incorrect activation/early data: %+v", a)
	}
	// Borrowed transport storage has been overwritten many times already.
	for i, typ := range []byte{0x37, 0x2f} {
		p, _, err := nextShare(a.early[i+1].data)
		if err != nil {
			t.Fatal(err)
		}
		got, _, err := parseShareData(p, 0x103ea)
		if err != nil || got != typ {
			t.Fatalf("early data lifetime/order %d: %x, %v", i, got, err)
		}
	}
	if !bytes.Equal(tr.writer.buf[:22], make([]byte, 22)) {
		t.Fatal("write scratch retained plaintext data")
	}
}

func TestActivationCancellation(t *testing.T) {
	for _, duration := range []time.Duration{0, 20 * time.Millisecond} {
		t.Run(duration.String(), func(t *testing.T) {
			tr := scriptedTransport(t, func(conn *tls.Conn) error {
				_, err := io.Copy(io.Discard, conn)
				if errors.Is(err, net.ErrClosed) {
					return nil
				}
				return err
			})
			ctx, cancel := context.WithTimeout(context.Background(), duration)
			defer cancel()
			if result, err := tr.activate(ctx, Config{}, mcsChannels{user: 1007, io: 1003, drdynvc: 1004}); result != nil || !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("canceled activation = %v, %v", result, err)
			}
		})
	}
}

func TestActivationRejectsPrematureFontMapAndReportsERRINFO(t *testing.T) {
	for _, typ := range []byte{0x28, 0x2f} {
		t.Run(fmt.Sprintf("%x", typ), func(t *testing.T) {
			tr := scriptedTransport(t, func(conn *tls.Conn) error {
				reader := &packetReader{r: conn}
				if _, err := peerReadData(reader); err != nil {
					return err
				}
				if err := peerWriteData(conn, 1003, unhex("80000000ff031000070000000200000004000000")); err != nil {
					return err
				}
				if err := peerWriteData(conn, 1003, appendShareControl(nil, 1, 1002, unhex(demandGolden))); err != nil {
					return err
				}
				for range 5 {
					if _, err := peerReadData(reader); err != nil {
						return err
					}
				}
				body := []byte{5, 0, 0, 0}
				if typ == 0x28 {
					body = make([]byte, 8)
				}
				return peerWriteData(conn, 1003, appendShareData(nil, 0x103ea, 1002, typ, body))
			})
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			a, err := tr.activate(ctx, Config{}, mcsChannels{user: 1007, io: 1003, drdynvc: 1004})
			if a != nil || err == nil {
				t.Fatal("invalid activation succeeded")
			}
			if typ == 0x2f {
				var server *ServerError
				if !errors.As(err, &server) || server.Code != 5 {
					t.Fatalf("lost ERRINFO: %v", err)
				}
			}
		})
	}
}

func TestActivationEarlyDataLimits(t *testing.T) {
	a := activation{earlyBytes: 16 << 20}
	if err := a.retain(1004, []byte{1}); err == nil {
		t.Fatal("unbounded early data bytes")
	}
	a = activation{early: make([]earlyData, 8192)}
	if err := a.retain(1004, nil); err == nil {
		t.Fatal("unbounded early data count")
	}
}

func TestRealServerActivation(t *testing.T) {
	address, pin := os.Getenv("MIRAGE_RDP_TEST_HOST"), os.Getenv("MIRAGE_RDP_TEST_CERT")
	if address == "" {
		t.Skip("set MIRAGE_RDP_TEST_HOST and MIRAGE_RDP_TEST_CERT for real-server activation")
	}
	if pin == "" {
		t.Fatal("a trusted certificate pin is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cfg := Config{CertFingerprint: pin, Username: os.Getenv("MIRAGE_RDP_TEST_USER"), Domain: os.Getenv("MIRAGE_RDP_TEST_DOMAIN"), Password: os.Getenv("MIRAGE_RDP_TEST_PASS")}
	tr, err := dialTransport(ctx, address, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer tr.conn.NetConn().Close()
	channels, err := tr.connectMCS(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	a, err := tr.activate(ctx, cfg, channels)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("base RDP active: desktop=%dx%d depth=%d inputFlags=%#x earlyData=%d", a.demand.size.X, a.demand.size.Y, a.demand.depth, a.demand.inputFlags, len(a.early))
}
