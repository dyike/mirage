package rdp

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math/big"
	"testing"
	"time"
)

func TestLicenseKeyAndMACVectors(t *testing.T) {
	var secret [48]byte
	var client, server [32]byte
	for i := range secret {
		secret[i] = byte(i)
	}
	for i := range client {
		client[i] = byte(i)
		server[i] = byte(i + 32)
	}
	key, salt := licenseKeys(secret[:], client[:], server[:])
	// Independently evaluated with Python hashlib from MS-RDPELE 5.1.2/5.
	if hex.EncodeToString(key[:]) != "7a266e6aca52fc5c5f852b8a60b35b77" || hex.EncodeToString(salt[:]) != "f0f802b3405df47717f9b208b684524d" {
		t.Fatal(key, salt)
	}
	l := licenseExchange{key: key, salt: salt}
	mac := l.mac([]byte("RDP license test"))
	if hex.EncodeToString(mac[:]) != "b774056f1ee7d37b3ef7efebf377664d" {
		t.Fatal(mac)
	}
}

func licenseRequestFixture(t *testing.T) (*rsa.PrivateKey, []byte) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatal(err)
	}
	cert := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	chain := gfxDwords(2, 2)
	for range 2 {
		chain = append(chain, gfxDwords(uint32(len(der)))...)
		chain = append(chain, der...)
	}
	chain = append(chain, make([]byte, 16)...)
	body := bytes.Repeat([]byte{0x34}, 32)
	body = append(body, gfxDwords(0x60000, 4)...)
	body = append(body, 'M', 0, 0, 0)
	body = append(body, gfxDwords(4)...)
	body = append(body, 'A', 0, 0, 0)
	body = appendLicenseBlob(body, 0xd, gfxDwords(1))
	body = appendLicenseBlob(body, 3, chain)
	body = append(body, gfxDwords(1)...)
	body = appendLicenseBlob(body, 0xe, []byte("microsoft.com\x00"))
	return key, licensePacket(1, body)
}

func testLicenseExchange(t *testing.T, l *licenseExchange) {
	t.Helper()
	key, request := licenseRequestFixture(t)
	response, done, err := l.accept(request, "tester")
	if err != nil || done || response[4] != 0x13 {
		t.Fatal(done, err)
	}
	r := wireReader{b: response[8:]}
	r.take(8)
	client := r.take(32)
	encrypted := licenseBlob(&r, 2)
	user, machine := licenseBlob(&r, 0xf), licenseBlob(&r, 0x10)
	if r.err != nil || len(r.b) != 0 || !bytes.Equal(user, []byte("tester\x00")) || len(machine) < 2 || len(encrypted) != key.Size()+8 {
		t.Fatal("new license request fields", r.err)
	}
	plain := new(big.Int).Exp(littleBig(encrypted[:key.Size()]), key.D, key.N).Bytes()
	secret := make([]byte, 48)
	for i := range plain {
		secret[i] = plain[len(plain)-1-i]
	}
	server := licenseExchange{}
	server.key, server.salt = licenseKeys(secret, client, bytes.Repeat([]byte{0x34}, 32))
	clear(secret)
	if server.key != l.key || server.salt != l.salt {
		t.Fatal("RSA premaster endian or key derivation")
	}
	challenge := []byte{'T', 0, 'E', 0, 'S', 0, 'T', 0, 0, 0}
	mac := server.mac(challenge)
	body := appendLicenseBlob(gfxDwords(0xffffffff), 0xf750, server.crypt(challenge))
	body = append(body, mac[:]...)
	bad := bytes.Clone(body)
	bad[len(bad)-1] ^= 1
	if _, _, err = l.accept(licensePacket(2, bad), "tester"); err == nil || l.state != 1 {
		t.Fatal("bad platform MAC accepted")
	}
	response, done, err = l.accept(licensePacket(2, body), "tester")
	if err != nil || done || response[4] != 0x15 {
		t.Fatal(done, err)
	}
	r = wireReader{b: response[8:]}
	challengeResponse := server.crypt(licenseBlob(&r, 9))
	hwid := server.crypt(licenseBlob(&r, 9))
	if len(challengeResponse) != 18 || !bytes.Equal(challengeResponse[8:], challenge) || len(hwid) != 20 {
		t.Fatal("challenge response data")
	}
	mac = server.mac(append(bytes.Clone(challengeResponse), hwid...))
	if !bytes.Equal(mac[:], r.b) {
		t.Fatal("challenge response MAC")
	}
	info := gfxDwords(0x60000)
	for _, field := range [][]byte{[]byte("microsoft.com\x00"), {'M', 0, 0, 0}, {'A', 0, 0, 0}, {1, 2, 3, 4}} {
		info = append(info, gfxDwords(uint32(len(field)))...)
		info = append(info, field...)
	}
	mac = server.mac(info)
	body = appendLicenseBlob(nil, 9, server.crypt(info))
	body = append(body, mac[:]...)
	response, done, err = l.accept(licensePacket(3, body), "tester")
	if err != nil || !done || response != nil || !bytes.Equal(l.license, []byte{1, 2, 3, 4}) {
		t.Fatal(done, err)
	}
	if l.key != ([16]byte{}) || l.salt != ([16]byte{}) {
		t.Fatal("licensing keys retained after completion")
	}
	if _, _, err = l.accept(request, "tester"); err == nil {
		t.Fatal("completed licensing exchange restarted")
	}
}

func TestLicenseNewRequestChallengeAndIssued(t *testing.T) {
	var l licenseExchange
	testLicenseExchange(t, &l)
}

func TestLicenseProprietaryCertificateAndLimits(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 1024)
	modulus := key.N.Bytes()
	for i, j := 0, len(modulus)-1; i < j; i, j = i+1, j-1 {
		modulus[i], modulus[j] = modulus[j], modulus[i]
	}
	pub := gfxDwords(0x31415352, 136, 1024, 127, uint32(key.E))
	pub = append(pub, modulus...)
	pub = append(pub, make([]byte, 8)...)
	cert := appendLicenseBlob(gfxDwords(1, 1, 1), 6, pub)
	cert = appendLicenseBlob(cert, 8, make([]byte, 72))
	got, err := licensePublicKey(cert)
	if err != nil || got.N.Cmp(key.N) != 0 || got.E != key.E {
		t.Fatal(got, err)
	}
	for _, bad := range [][]byte{nil, cert[:16], append(cert, 0), gfxDwords(2, 201)} {
		if _, err := licensePublicKey(bad); err == nil {
			t.Fatal("invalid licensing certificate accepted")
		}
	}
	var l licenseExchange
	if _, _, err := l.accept(licensePacket(2, nil), "user"); err == nil {
		t.Fatal("out of order challenge")
	}
	valid := unhex("80000000ff031000070000000200000004000000")
	if _, done, err := l.accept(valid, ""); err != nil || !done {
		t.Fatal(done, err)
	}
}

func FuzzLicenseExchange(f *testing.F) {
	f.Add(unhex("80000000ff031000070000000200000004000000"))
	f.Fuzz(func(t *testing.T, data []byte) { var l licenseExchange; _, _, _ = l.accept(data, "user") })
}

func FuzzLicenseCertificate(f *testing.F) {
	f.Add(gfxDwords(2, 200))
	f.Fuzz(func(t *testing.T, data []byte) { _, _ = licensePublicKey(data) })
}

// Guard the fixture's preamble as well as the body: licensing length is
// independent of the outer MCS and Basic Security headers.
func TestLicensePreambleLength(t *testing.T) {
	var l licenseExchange
	packet := licensePacket(0xff, gfxDwords(7, 2))
	binary.LittleEndian.PutUint16(packet[6:], 3)
	if _, _, err := l.accept(packet, ""); err == nil {
		t.Fatal("wrong preamble length")
	}
}

func TestActivationTLSNewLicenseFlow(t *testing.T) {
	key, request := licenseRequestFixture(t)
	tr := scriptedTransport(t, func(conn *tls.Conn) error {
		r := &packetReader{r: conn}
		if _, err := peerReadData(r); err != nil {
			return err
		} // Client Info
		if err := peerWriteData(conn, 1003, request); err != nil {
			return err
		}
		m, err := peerReadData(r)
		if err != nil {
			return err
		}
		if len(m.payload) < 48 || m.payload[4] != 0x13 {
			return fmt.Errorf("missing new license request")
		}
		fields := wireReader{b: m.payload[8:]}
		fields.take(8)
		client := fields.take(32)
		encrypted := licenseBlob(&fields, 2)
		if fields.err != nil || len(encrypted) != key.Size()+8 {
			return fmt.Errorf("new license RSA blob")
		}
		v := new(big.Int).Exp(littleBig(encrypted[:key.Size()]), key.D, key.N).Bytes()
		secret := make([]byte, 48)
		for i := range v {
			secret[i] = v[len(v)-1-i]
		}
		server := licenseExchange{}
		server.key, server.salt = licenseKeys(secret, client, bytes.Repeat([]byte{0x34}, 32))
		clear(secret)
		challenge := []byte{'T', 0, 'E', 0, 'S', 0, 'T', 0, 0, 0}
		mac := server.mac(challenge)
		body := appendLicenseBlob(gfxDwords(0xffffffff), 0, server.crypt(challenge))
		body = append(body, mac[:]...)
		if err := peerWriteData(conn, 1003, licensePacket(2, body)); err != nil {
			return err
		}
		m, err = peerReadData(r)
		if err != nil {
			return err
		}
		if len(m.payload) < 8 || m.payload[4] != 0x15 {
			return fmt.Errorf("missing platform challenge response")
		}
		fields = wireReader{b: m.payload[8:]}
		response := server.crypt(licenseBlob(&fields, 9))
		hwid := server.crypt(licenseBlob(&fields, 9))
		mac = server.mac(append(bytes.Clone(response), hwid...))
		if fields.err != nil || len(response) != 18 || !bytes.Equal(response[8:], challenge) || !bytes.Equal(mac[:], fields.b) {
			return fmt.Errorf("platform challenge response integrity")
		}
		info := gfxDwords(0x60000)
		for _, b := range [][]byte{[]byte("microsoft.com\x00"), {'M', 0, 0, 0}, {'A', 0, 0, 0}, {1, 2, 3, 4}} {
			info = append(info, gfxDwords(uint32(len(b)))...)
			info = append(info, b...)
		}
		mac = server.mac(info)
		body = appendLicenseBlob(nil, 9, server.crypt(info))
		body = append(body, mac[:]...)
		if err := peerWriteData(conn, 1003, licensePacket(3, body)); err != nil {
			return err
		}
		if err := peerWriteData(conn, 1003, appendShareControl(nil, 1, 1002, unhex(demandGolden))); err != nil {
			return err
		}
		for range 5 {
			if _, err := peerReadData(r); err != nil {
				return err
			}
		}
		var final []byte
		final = appendShareData(final, 0x103ea, 1002, 0x1f, []byte{1, 0, 0xea, 3})
		final = appendShareData(final, 0x103ea, 1002, 0x14, []byte{4, 0, 0, 0, 0, 0, 0, 0})
		final = appendShareData(final, 0x103ea, 1002, 0x14, []byte{2, 0, 0xef, 3, 0xea, 3, 0, 0})
		final = appendShareData(final, 0x103ea, 1002, 0x28, make([]byte, 8))
		return peerWriteData(conn, 1003, final)
	})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	a, err := tr.activate(ctx, Config{Username: "tester", Password: "private-password"}, mcsChannels{user: 1007, io: 1003, drdynvc: 1004})
	if err != nil || a == nil || a.license.state != 3 || !bytes.Equal(a.license.license, []byte{1, 2, 3, 4}) {
		t.Fatal(a, err)
	}
}
