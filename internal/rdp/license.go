package rdp

import (
	"bytes"
	"crypto/md5"
	"crypto/rand"
	"crypto/rc4"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/subtle"
	"crypto/x509"
	"encoding/binary"
	"math/big"
	"os"
)

var errLicense = &ProtocolError{"invalid RDS licensing message, certificate or integrity check"}

// licenseExchange implements a new-license flow over the already trusted
// TLS connection. Legacy RSA/RC4/MD5/SHA1 here are mandated by MS-RDPELE;
// they are never selected as transport or credential protection.
type licenseExchange struct {
	state     byte
	key, salt [16]byte
	hwid      [20]byte
	license   []byte // opaque issued CAL, scoped to this connection for now
}

func licenseBlob(r *wireReader, typ uint16) []byte {
	p := r.take(4)
	if p == nil {
		return nil
	}
	if typ != 0 && binary.LittleEndian.Uint16(p) != typ {
		r.err = errLicense
		return nil
	}
	return r.take(int(binary.LittleEndian.Uint16(p[2:])))
}
func appendLicenseBlob(dst []byte, typ uint16, data []byte) []byte {
	dst = binary.LittleEndian.AppendUint16(dst, typ)
	dst = binary.LittleEndian.AppendUint16(dst, uint16(len(data)))
	return append(dst, data...)
}
func licensePacket(typ byte, body []byte) []byte {
	b := []byte{0x80, 0, 0, 0, typ, 0x83, 0, 0}
	binary.LittleEndian.PutUint16(b[6:], uint16(len(body)+4))
	return append(b, body...)
}
func littleBig(data []byte) *big.Int {
	b := bytes.Clone(data)
	for i, j := 0, len(b)-1; i < j; i, j = i+1, j-1 {
		b[i], b[j] = b[j], b[i]
	}
	v := new(big.Int).SetBytes(b)
	clear(b)
	return v
}

func licensePublicKey(data []byte) (*rsa.PublicKey, error) {
	if len(data) < 8 {
		return nil, errLicense
	}
	le := binary.LittleEndian
	var key *rsa.PublicKey
	switch le.Uint32(data) & 0x7fffffff {
	case 1:
		if len(data) < 16 || le.Uint32(data[4:]) != 1 || le.Uint32(data[8:]) != 1 {
			return nil, errLicense
		}
		r := wireReader{b: data[12:]}
		b := licenseBlob(&r, 6)
		licenseBlob(&r, 8)
		if r.err != nil || len(r.b) != 0 || len(b) < 28 || le.Uint32(b) != 0x31415352 {
			return nil, errLicense
		}
		n, bits := le.Uint32(b[4:]), le.Uint32(b[8:])
		if bits < 512 || bits > 4096 || bits%8 != 0 || n != bits/8+8 || uint64(n)+20 != uint64(len(b)) || le.Uint32(b[12:]) != bits/8-1 {
			return nil, errLicense
		}
		if !bytes.Equal(b[len(b)-8:], make([]byte, 8)) {
			return nil, errLicense
		}
		key = &rsa.PublicKey{N: littleBig(b[20 : len(b)-8]), E: int(le.Uint32(b[16:]))}
	case 2:
		r := wireReader{b: data[4:]}
		h := r.take(4)
		if h == nil {
			return nil, errLicense
		}
		n := le.Uint32(h)
		if n < 2 || n > 200 {
			return nil, errLicense
		}
		var leaf []byte
		for range n {
			p := r.take(4)
			if p == nil {
				return nil, errLicense
			}
			length := le.Uint32(p)
			if length == 0 || uint64(length) > uint64(len(r.b)) {
				return nil, errLicense
			}
			leaf = r.take(int(length))
		}
		if r.err != nil || len(r.b) != 8+4*int(n) {
			return nil, errLicense
		}
		cert, err := x509.ParseCertificate(leaf)
		if err != nil {
			return nil, errLicense
		}
		key, _ = cert.PublicKey.(*rsa.PublicKey)
	default:
		return nil, errLicense
	}
	if key == nil || key.N.BitLen() < 512 || key.N.BitLen() > 4096 || key.E < 3 || key.E > 0x7fffffff || key.E%2 == 0 {
		return nil, errLicense
	}
	return key, nil
}

func licenseKeys(secret, client, server []byte) (key, salt [16]byte) {
	var master, session [48]byte
	for i, label := range []string{"A", "BB", "CCC"} {
		s := sha1.New()
		s.Write([]byte(label))
		s.Write(secret)
		s.Write(client)
		s.Write(server)
		m := md5.New()
		m.Write(secret)
		m.Write(s.Sum(nil))
		copy(master[i*16:], m.Sum(nil))
	}
	for i, label := range []string{"A", "BB", "CCC"} {
		s := sha1.New()
		s.Write([]byte(label))
		s.Write(master[:])
		s.Write(server)
		s.Write(client)
		m := md5.New()
		m.Write(master[:])
		m.Write(s.Sum(nil))
		copy(session[i*16:], m.Sum(nil))
	}
	copy(salt[:], session[:16])
	m := md5.New()
	m.Write(session[16:32])
	m.Write(client)
	m.Write(server)
	copy(key[:], m.Sum(nil))
	clear(master[:])
	clear(session[:])
	return
}

func (l *licenseExchange) mac(data []byte) [16]byte {
	var pad1 [40]byte
	var pad2 [48]byte
	for i := range pad1 {
		pad1[i] = 0x36
	}
	for i := range pad2 {
		pad2[i] = 0x5c
	}
	var length [4]byte
	binary.LittleEndian.PutUint32(length[:], uint32(len(data)))
	s := sha1.New()
	s.Write(l.salt[:])
	s.Write(pad1[:])
	s.Write(length[:])
	s.Write(data)
	m := md5.New()
	m.Write(l.salt[:])
	m.Write(pad2[:])
	m.Write(s.Sum(nil))
	var result [16]byte
	copy(result[:], m.Sum(nil))
	return result
}
func (l *licenseExchange) crypt(data []byte) []byte {
	c, _ := rc4.NewCipher(l.key[:])
	out := make([]byte, len(data))
	c.XORKeyStream(out, data)
	c.Reset()
	return out
}

func licenseSized(r *wireReader) []byte {
	b := r.take(4)
	if b == nil {
		return nil
	}
	n := binary.LittleEndian.Uint32(b)
	if uint64(n) > uint64(len(r.b)) {
		r.err = errLicense
		return nil
	}
	return r.take(int(n))
}

func (l *licenseExchange) request(body []byte, username string) ([]byte, error) {
	if l.state != 0 {
		return nil, errLicense
	}
	r := wireReader{b: body}
	server := r.take(32)
	r.take(4)
	company, product := licenseSized(&r), licenseSized(&r)
	alg, certificate := licenseBlob(&r, 0xd), licenseBlob(&r, 3)
	h := r.take(4)
	if h == nil {
		return nil, errLicense
	}
	count := binary.LittleEndian.Uint32(h)
	if count > 256 {
		return nil, errLicense
	}
	for range count {
		licenseBlob(&r, 0xe)
	}
	if r.err != nil || len(r.b) != 0 || len(company) < 2 || len(company)%2 != 0 || len(product) < 2 || len(product)%2 != 0 || len(alg) != 4 || binary.LittleEndian.Uint32(alg) != 1 {
		return nil, errLicense
	}
	key, err := licensePublicKey(certificate)
	if err != nil {
		return nil, err
	}
	var client [32]byte
	var secret [48]byte
	if _, err = rand.Read(client[:]); err != nil {
		return nil, err
	}
	if _, err = rand.Read(secret[:]); err != nil {
		return nil, err
	}
	defer clear(secret[:])
	l.key, l.salt = licenseKeys(secret[:], client[:], server)
	plain := littleBig(secret[:])
	defer func() { clear(plain.Bits()); plain.SetInt64(0) }()
	cipher := new(big.Int).Exp(plain, big.NewInt(int64(key.E)), key.N)
	encrypted := make([]byte, key.Size()+8)
	b := cipher.Bytes()
	for i := range b {
		encrypted[i] = b[len(b)-1-i]
	}
	machine, _ := os.Hostname()
	if machine == "" {
		machine = "MIRAGE"
	}
	identity := md5.Sum([]byte(machine))
	binary.LittleEndian.PutUint32(l.hwid[:], 0xff000000)
	copy(l.hwid[4:], identity[:])
	ansi := func(s string) []byte {
		b := make([]byte, 0, len(s)+1)
		for _, c := range s {
			if c < 1 || c > 255 {
				c = '?'
			}
			b = append(b, byte(c))
		}
		return append(b, 0)
	}
	out := binary.LittleEndian.AppendUint32(nil, 1)
	out = binary.LittleEndian.AppendUint32(out, 0xff000000)
	out = append(out, client[:]...)
	out = appendLicenseBlob(out, 2, encrypted)
	out = appendLicenseBlob(out, 0xf, ansi(username))
	out = appendLicenseBlob(out, 0x10, ansi(machine))
	l.state = 1
	return licensePacket(0x13, out), nil
}

func (l *licenseExchange) challenge(body []byte) ([]byte, error) {
	if l.state != 1 || len(body) < 8 {
		return nil, errLicense
	}
	r := wireReader{b: body[4:]}
	encrypted := licenseBlob(&r, 0)
	if r.err != nil || len(encrypted) == 0 || len(encrypted) > 4096 || len(r.b) != 16 {
		return nil, errLicense
	}
	challenge := l.crypt(encrypted)
	defer clear(challenge)
	mac := l.mac(challenge)
	if subtle.ConstantTimeCompare(mac[:], r.b) != 1 {
		return nil, errLicense
	}
	response := []byte{0, 1, 0, 0xff, 3, 0}
	response = binary.LittleEndian.AppendUint16(response, uint16(len(challenge)))
	response = append(response, challenge...)
	combined := append(bytes.Clone(response), l.hwid[:]...)
	mac = l.mac(combined)
	clear(combined)
	out := appendLicenseBlob(nil, 9, l.crypt(response))
	out = appendLicenseBlob(out, 9, l.crypt(l.hwid[:]))
	out = append(out, mac[:]...)
	clear(response)
	l.state = 2
	return licensePacket(0x15, out), nil
}

func (l *licenseExchange) issued(body []byte) error {
	if l.state != 2 {
		return errLicense
	}
	r := wireReader{b: body}
	encrypted := licenseBlob(&r, 9)
	if r.err != nil || len(encrypted) == 0 || len(r.b) != 16 {
		return errLicense
	}
	plain := l.crypt(encrypted)
	defer clear(plain)
	mac := l.mac(plain)
	if subtle.ConstantTimeCompare(mac[:], r.b) != 1 {
		return errLicense
	}
	v := wireReader{b: plain}
	v.take(4)
	licenseSized(&v)
	licenseSized(&v)
	licenseSized(&v)
	license := licenseSized(&v)
	if v.err != nil || len(v.b) != 0 || len(license) == 0 {
		return errLicense
	}
	l.license = bytes.Clone(license)
	l.state = 3
	clear(l.key[:])
	clear(l.salt[:])
	return nil
}

func (l *licenseExchange) accept(data []byte, username string) (response []byte, done bool, err error) {
	if len(data) < 8 || binary.LittleEndian.Uint16(data)&0x80 == 0 || binary.LittleEndian.Uint16(data)&^uint16(0x2b0) != 0 {
		return nil, false, errLicense
	}
	b := data[4:]
	if b[1]&15 != 3 || int(binary.LittleEndian.Uint16(b[2:])) != len(b) || l.state == 3 {
		return nil, false, errLicense
	}
	switch b[0] {
	case 0xff:
		err = validClientLicense(data)
		if err == nil {
			l.state = 3
			clear(l.key[:])
			clear(l.salt[:])
			return nil, true, nil
		}
		return nil, false, err
	case 1:
		response, err = l.request(b[4:], username)
	case 2:
		response, err = l.challenge(b[4:])
	case 3, 4:
		err = l.issued(b[4:])
		done = err == nil
	default:
		err = errLicense
	}
	return
}
