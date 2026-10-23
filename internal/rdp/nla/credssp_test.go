package nla

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rc4"
	"crypto/tls"
	"crypto/x509"
	"encoding/asn1"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"testing"
	"testing/iotest"
	"time"
)

func TestCredSSPDERVectorsAndBoundaries(t *testing.T) {
	for _, tc := range []struct {
		request tsRequest
		wire    string
	}{
		{tsRequest{Version: 6}, "3005a003020106"},
		{tsRequest{Version: 6, NegoTokens: []negoToken{{[]byte{1, 2}}}}, "3011a003020106a10a30083006a00404020102"},
		{tsRequest{Version: 6, PubKeyAuth: []byte{1, 2, 3, 4}}, "300da003020106a306040401020304"},
	} {
		var output bytes.Buffer
		if err := writeRequest(&output, tc.request); err != nil || !bytes.Equal(output.Bytes(), unhex(t, tc.wire)) {
			t.Fatalf("CredSSP DER = %x, %v; want %s", output.Bytes(), err, tc.wire)
		}
		// One-byte reads must work, and a following MCS PDU must be left alone.
		stream := bytes.NewReader(append(output.Bytes(), []byte{3, 0, 0, 7}...))
		got, err := readRequest(iotest.OneByteReader(stream))
		if err != nil || got.Version != tc.request.Version || stream.Len() != 4 {
			t.Fatalf("DER framing consumed the next PDU: %+v, %v, %d remaining", got, err, stream.Len())
		}
	}
	for _, wire := range []string{
		"3000", "3080", "30ff", "30820080", "308400100001", "3105a003020106",
		"300aa003020106a003020106",   // repeated version
		"3007a003020106a600",         // unknown field
		"300ba003020106a4040202ffff", // negative errorCode
	} {
		if _, err := readRequest(bytes.NewReader(unhex(t, wire))); err == nil {
			t.Fatalf("accepted invalid DER %s", wire)
		}
	}
	_, err := readRequest(bytes.NewReader(unhex(t, "300ea003020106a407020500c000006d")))
	var authErr *AuthError
	if !errors.As(err, &authErr) || authErr.Status != 0xc000006d {
		t.Fatalf("NTSTATUS was not reported: %v", err)
	}
}

var oidSPNEGO = asn1.ObjectIdentifier{1, 3, 6, 1, 5, 5, 2}

// spnegoResponse wraps a server token, which Windows may still send.
func spnegoResponse(token []byte) []byte {
	return constructed(2, 1, constructed(0, 16, constructed(2, 2, marshal(token))))
}

func TestSPNEGOResponse(t *testing.T) {
	challenge := microsoftChallenge(t)
	for _, wire := range [][]byte{challenge, spnegoResponse(challenge)} {
		if got, err := spnegoToken(wire); err != nil || !bytes.Equal(got, challenge) {
			t.Fatalf("SPNEGO response = %x, %v", got, err)
		}
	}
	for _, wire := range [][]byte{
		nil, {0xa1, 0},
		constructed(2, 1, constructed(0, 16, constructed(2, 0, marshal(asn1.Enumerated(2))))),
		constructed(2, 1, constructed(0, 16, constructed(2, 1, marshal(oidSPNEGO)))),
		constructed(2, 1, constructed(0, 16, constructed(2, 3, marshal([]byte{1})))),
	} {
		if _, err := spnegoToken(wire); err == nil {
			t.Fatalf("accepted invalid/unsupported SPNEGO %x", wire)
		}
	}
}

func nlaTestCertificate(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(42), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

// A TLS/NTLM test peer exercises only CredSSP, not an invented RDP server.
// Independent Microsoft known answers above cover the cryptographic primitives.
func nlaTestPair(t *testing.T, cert tls.Certificate, serve func(*tls.Conn) error) (*tls.Conn, <-chan error) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		defer listener.Close()
		peer, err := listener.Accept()
		if err != nil {
			done <- err
			return
		}
		defer peer.Close()
		peer.SetDeadline(time.Now().Add(5 * time.Second))
		server := tls.Server(peer, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12})
		if err := server.Handshake(); err != nil {
			done <- err
			return
		}
		done <- serve(server)
	}()
	raw, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		listener.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { raw.Close(); listener.Close() })
	// Pin/TOFU behavior is tested by package rdp before this layer is called.
	client := tls.Client(raw, &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: true})
	if err := client.Handshake(); err != nil {
		t.Fatal(err)
	}
	return client, done
}

func testCredSSPPeer(conn *tls.Conn, cert tls.Certificate, credentials Credentials, validBinding bool) error {
	initial, err := readRequest(conn)
	if err != nil || initial.Version != 6 || len(initial.NegoTokens) != 1 || len(initial.AuthInfo) != 0 {
		return fmt.Errorf("invalid initial request: %v", err)
	}
	hello := negotiate()
	if !bytes.Equal(initial.NegoTokens[0].Token, hello) {
		return errors.New("negotiation must be a raw NTLM token")
	}
	// Build an independent challenge with version, no timestamp and empty AV list.
	challenge := make([]byte, 60)
	copy(challenge, "NTLMSSP\x00")
	binary.LittleEndian.PutUint32(challenge[8:], 2)
	binary.LittleEndian.PutUint32(challenge[20:], negotiateFlags)
	copy(challenge[24:32], []byte{1, 2, 3, 4, 5, 6, 7, 8})
	binary.LittleEndian.PutUint16(challenge[40:], 4)
	binary.LittleEndian.PutUint16(challenge[42:], 4)
	binary.LittleEndian.PutUint32(challenge[44:], 56)
	if err := writeRequest(conn, tsRequest{Version: 6, NegoTokens: []negoToken{{spnegoResponse(challenge)}}}); err != nil {
		return err
	}
	auth, err := readRequest(conn)
	if err != nil || len(auth.NegoTokens) != 1 || len(auth.ClientNonce) != 32 || len(auth.AuthInfo) != 0 {
		return fmt.Errorf("credentials delegated before binding: %v", err)
	}
	message := auth.NegoTokens[0].Token
	if !bytes.HasPrefix(message, []byte("NTLMSSP\x00")) || len(message) < 88 {
		return errRequest
	}
	nt, err := securityBuffer(message, 20, 88)
	if err != nil || len(nt) < 48 {
		return errRequest
	}
	key := responseKey(credentials)
	if !hmac.Equal(nt[:16], hmacMD5(key, challenge[24:32], nt[16:])) {
		return errors.New("wrong NTLMv2 proof")
	}
	exported := hmacMD5(key, nt[:16])
	encrypted, err := securityBuffer(message, 52, 88)
	if err != nil || len(encrypted) != 16 {
		return errRequest
	}
	cipher, _ := rc4.NewCipher(exported)
	cipher.XORKeyStream(exported, encrypted)
	mic := bytes.Clone(message[72:88])
	clear(message[72:88])
	if !hmac.Equal(mic, hmacMD5(exported, hello, challenge, message)) {
		return errors.New("wrong NTLM MIC")
	}
	receiver := newSealer(exported, "client-to-server", true)
	sender := newSealer(exported, "server-to-client", true)
	defer receiver.close()
	defer sender.close()
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		return err
	}
	pub, err := publicKey(leaf)
	if err != nil {
		return err
	}
	bound, err := receiver.unseal(auth.PubKeyAuth)
	if err != nil || !hmac.Equal(bound, bindingHash("Client-To-Server", auth.ClientNonce, pub)) {
		return errBinding
	}
	if !bytes.Contains(nt[44:], append([]byte{10, 0, 16, 0}, channelBinding(leaf)...)) {
		return errors.New("TLS channel binding missing")
	}
	serverBinding := bindingHash("Server-To-Client", auth.ClientNonce, pub)
	if !validBinding {
		serverBinding[0] ^= 1
	}
	if err := writeRequest(conn, tsRequest{Version: 6, PubKeyAuth: sender.seal(serverBinding)}); err != nil {
		return err
	}
	if !validBinding {
		// The client must not delegate credentials after a bad server binding.
		conn.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
		var one [1]byte
		if n, _ := conn.Read(one[:]); n != 0 {
			return errors.New("client delegated credentials after invalid server binding")
		}
		return nil
	}
	delegated, err := readRequest(conn)
	if err != nil || len(delegated.PubKeyAuth) != 0 || len(delegated.NegoTokens) != 0 {
		return errRequest
	}
	plain, err := receiver.unseal(delegated.AuthInfo)
	if err != nil || !bytes.Equal(plain, passwordCredentials(credentials)) {
		return errors.New("credential delegation failed or used the wrong sealing sequence")
	}
	return nil
}

func TestCredSSPBindingBeforeCredentialDelegation(t *testing.T) {
	for _, valid := range []bool{true, false} {
		t.Run(fmt.Sprint(valid), func(t *testing.T) {
			cert := nlaTestCertificate(t)
			credentials := Credentials{"User", "Domain", "Password"}
			client, done := nlaTestPair(t, cert, func(conn *tls.Conn) error {
				return testCredSSPPeer(conn, cert, credentials, valid)
			})
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			err := Authenticate(ctx, client, credentials)
			if (valid && err != nil) || (!valid && !errors.Is(err, errBinding)) {
				t.Fatalf("binding valid=%v, authentication=%v", valid, err)
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestCredSSPServerRejectionAndCancellation(t *testing.T) {
	for _, reject := range []bool{true, false} {
		client, done := nlaTestPair(t, nlaTestCertificate(t), func(conn *tls.Conn) error {
			if _, err := readRequest(conn); err != nil {
				return err
			}
			if reject {
				return writeRequest(conn, tsRequest{Version: 6, ErrorCode: 0xc0000234})
			}
			var one [1]byte
			_, err := conn.Read(one[:])
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		})
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		err := Authenticate(ctx, client, Credentials{"User", "Domain", "Password"})
		cancel()
		var step *HandshakeError
		if !errors.As(err, &step) || step.Stage != "receive-challenge" {
			t.Fatalf("lost authentication step: %v", err)
		}
		if reject {
			var authErr *AuthError
			if !errors.As(err, &authErr) || authErr.Status != 0xc0000234 {
				t.Fatalf("lost server authentication status: %v", err)
			}
		} else if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("authentication did not honor cancellation: %v", err)
		}
		// Close the transport to release a peer waiting for credentials.
		client.NetConn().Close()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
}

func FuzzCredSSPRequest(f *testing.F) {
	f.Add(unhex(f, "3005a003020106"))
	f.Add(unhex(f, "300ea003020106a407020500c000006d"))
	f.Add([]byte{0x30, 0x80})
	f.Fuzz(func(t *testing.T, data []byte) { readRequest(bytes.NewReader(data)) })
}
