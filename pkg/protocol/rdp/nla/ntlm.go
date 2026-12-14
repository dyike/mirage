// Package nla implements CredSSP with NTLMv2, message integrity, sealing,
// TLS channel binding and public-key binding. It never falls back to NTLMv1.
package nla

import (
	"bytes"
	"crypto/hmac"
	"crypto/md5"
	"crypto/rc4"
	"encoding/binary"
	"errors"
	"io"
	"strings"
	"unicode/utf16"

	"golang.org/x/crypto/md4"
)

const (
	flagUnicode    uint32 = 0x00000001
	flagSign       uint32 = 0x00000010
	flagSeal       uint32 = 0x00000020
	flagNTLM       uint32 = 0x00000200
	flagAlwaysSign uint32 = 0x00008000
	flagESS        uint32 = 0x00080000
	flagTargetInfo uint32 = 0x00800000
	flagVersion    uint32 = 0x02000000
	flag128        uint32 = 0x20000000
	flagKeyExch    uint32 = 0x40000000
	flag56         uint32 = 0x80000000
	negotiateFlags        = flagUnicode | 4 | flagSign | flagSeal | flagNTLM | flagAlwaysSign |
		flagESS | flagTargetInfo | flagVersion | flag128 | flagKeyExch | flag56
	requiredFlags = flagUnicode | flagSign | flagSeal | flagNTLM | flagESS | flagTargetInfo | flag128
)

var (
	errNTLM      = errors.New("nla: malformed NTLM challenge")
	errIntegrity = errors.New("nla: message integrity or sequence check failed")
	errSecurity  = errors.New("nla: server does not support NTLMv2 with 128-bit signing and sealing")
)

type Credentials struct{ Username, Domain, Password string }

func unicodeBytes(s string) []byte {
	u := utf16.Encode([]rune(s))
	b := make([]byte, len(u)*2)
	for i, v := range u {
		binary.LittleEndian.PutUint16(b[i*2:], v)
	}
	return b
}

func hmacMD5(key []byte, data ...[]byte) []byte {
	h := hmac.New(md5.New, key)
	for _, p := range data {
		h.Write(p)
	}
	return h.Sum(nil)
}

func responseKey(c Credentials) []byte {
	h := md4.New()
	password := unicodeBytes(c.Password)
	h.Write(password)
	clear(password)
	ntHash := h.Sum(nil)
	defer clear(ntHash)
	return hmacMD5(ntHash, unicodeBytes(strings.ToUpper(c.Username)+c.Domain))
}

func negotiate() []byte {
	b := make([]byte, 40)
	copy(b, "NTLMSSP\x00")
	binary.LittleEndian.PutUint32(b[8:], 1)
	binary.LittleEndian.PutUint32(b[12:], negotiateFlags)
	// Empty domain/workstation fields, followed by the client version.
	binary.LittleEndian.PutUint32(b[20:], 40)
	binary.LittleEndian.PutUint32(b[28:], 40)
	copy(b[32:], []byte{10, 0, 0, 0, 0, 0, 0, 15})
	return b
}

func securityBuffer(message []byte, at, headerSize int) ([]byte, error) {
	if at < 0 || at+8 > len(message) {
		return nil, errNTLM
	}
	n := uint64(binary.LittleEndian.Uint16(message[at:]))
	offset := uint64(binary.LittleEndian.Uint32(message[at+4:]))
	if n == 0 {
		return nil, nil
	}
	if offset < uint64(headerSize) || offset+n > uint64(len(message)) {
		return nil, errNTLM
	}
	return message[offset : offset+n], nil
}

// targetInfo preserves server AV pairs while adding MIC and TLS channel
// binding. Duplicates, missing terminators and invalid fixed sizes are fatal.
func targetInfo(raw, binding []byte, now uint64) ([]byte, uint64, bool, error) {
	var result []byte
	seen := make(map[uint16]bool)
	stamp, hasStamp := now, false
	flags := uint32(2) // MIC_PRESENT
	for {
		if len(raw) < 4 {
			return nil, 0, false, errNTLM
		}
		id, n := binary.LittleEndian.Uint16(raw), int(binary.LittleEndian.Uint16(raw[2:]))
		if n > len(raw)-4 || seen[id] {
			return nil, 0, false, errNTLM
		}
		seen[id] = true
		value := raw[4 : 4+n]
		if id == 0 {
			if n != 0 || len(raw) != 4 {
				return nil, 0, false, errNTLM
			}
			break
		}
		switch id {
		case 6: // MsvAvFlags
			if n != 4 {
				return nil, 0, false, errNTLM
			}
			flags |= binary.LittleEndian.Uint32(value)
		case 7: // MsvAvTimestamp
			if n != 8 {
				return nil, 0, false, errNTLM
			}
			stamp, hasStamp = binary.LittleEndian.Uint64(value), true
			result = append(result, raw[:4+n]...)
		case 10: // MsvAvChannelBindings: replaced with the actual TLS binding
			if n != 16 {
				return nil, 0, false, errNTLM
			}
		default:
			result = append(result, raw[:4+n]...)
		}
		raw = raw[4+n:]
	}
	result = append(result, 6, 0, 4, 0)
	result = binary.LittleEndian.AppendUint32(result, flags)
	if len(binding) != 16 {
		return nil, 0, false, errors.New("nla: missing TLS channel binding")
	}
	result = append(result, 10, 0, 16, 0)
	result = append(result, binding...)
	result = append(result, 0, 0, 0, 0)
	return result, stamp, hasStamp, nil
}

func ntlmResponse(key, serverChallenge, clientChallenge, avPairs []byte, timestamp uint64) (nt, lm, sessionKey []byte) {
	blob := make([]byte, 28)
	blob[0], blob[1] = 1, 1
	binary.LittleEndian.PutUint64(blob[8:], timestamp)
	copy(blob[16:24], clientChallenge)
	blob = append(blob, avPairs...)
	blob = append(blob, 0, 0, 0, 0)
	proof := hmacMD5(key, serverChallenge, blob)
	nt = append(proof[:len(proof):len(proof)], blob...)
	lm = append(hmacMD5(key, serverChallenge, clientChallenge), clientChallenge...)
	sessionKey = hmacMD5(key, proof)
	return
}

func authenticate(hello, challenge []byte, credentials Credentials, binding []byte, random io.Reader, timestamp uint64) ([]byte, *sealer, *sealer, error) {
	if len(hello) != 40 || !bytes.Equal(hello[:8], []byte("NTLMSSP\x00")) || binary.LittleEndian.Uint32(hello[8:]) != 1 ||
		len(challenge) < 48 || !bytes.Equal(challenge[:8], []byte("NTLMSSP\x00")) ||
		binary.LittleEndian.Uint32(challenge[8:]) != 2 {
		return nil, nil, nil, errNTLM
	}
	flags := binary.LittleEndian.Uint32(challenge[20:]) & negotiateFlags
	if flags&requiredFlags != requiredFlags {
		return nil, nil, nil, errSecurity
	}
	headerSize := 48
	if flags&flagVersion != 0 {
		headerSize = 56
	}
	if len(challenge) < headerSize {
		return nil, nil, nil, errNTLM
	}
	if _, err := securityBuffer(challenge, 12, headerSize); err != nil {
		return nil, nil, nil, err
	}
	av, err := securityBuffer(challenge, 40, headerSize)
	if err != nil {
		return nil, nil, nil, err
	}
	av, stamp, hasStamp, err := targetInfo(av, binding, timestamp)
	if err != nil {
		return nil, nil, nil, err
	}
	var nonce [8]byte
	if _, err := io.ReadFull(random, nonce[:]); err != nil {
		return nil, nil, nil, err
	}
	key := responseKey(credentials)
	defer clear(key)
	nt, lm, sessionKey := ntlmResponse(key, challenge[24:32], nonce[:], av, stamp)
	defer clear(sessionKey)
	if hasStamp {
		clear(lm)
	}
	exportedKey := bytes.Clone(sessionKey)
	defer clear(exportedKey)
	var encryptedKey []byte
	if flags&flagKeyExch != 0 {
		if _, err := io.ReadFull(random, exportedKey); err != nil {
			return nil, nil, nil, err
		}
		cipher, _ := rc4.NewCipher(sessionKey)
		encryptedKey = make([]byte, 16)
		cipher.XORKeyStream(encryptedKey, exportedKey)
		cipher.Reset()
	}
	micAt := 64
	if flags&flagVersion != 0 {
		micAt += 8
	}
	message := make([]byte, micAt+16)
	copy(message, "NTLMSSP\x00")
	binary.LittleEndian.PutUint32(message[8:], 3)
	binary.LittleEndian.PutUint32(message[60:], flags)
	if flags&flagVersion != 0 {
		copy(message[64:], hello[32:40])
	}
	for i, field := range [][]byte{lm, nt, unicodeBytes(credentials.Domain), unicodeBytes(credentials.Username), unicodeBytes("MIRAGE"), encryptedKey} {
		if len(field) > 65535 {
			return nil, nil, nil, errors.New("nla: credential field exceeds NTLM limit")
		}
		at := 12 + 8*i
		binary.LittleEndian.PutUint16(message[at:], uint16(len(field)))
		binary.LittleEndian.PutUint16(message[at+2:], uint16(len(field)))
		binary.LittleEndian.PutUint32(message[at+4:], uint32(len(message)))
		message = append(message, field...)
	}
	copy(message[micAt:micAt+16], hmacMD5(exportedKey, hello, challenge, message))
	return message, newSealer(exportedKey, "client-to-server", flags&flagKeyExch != 0),
		newSealer(exportedKey, "server-to-client", flags&flagKeyExch != 0), nil
}

type sealer struct {
	signing  []byte
	cipher   *rc4.Cipher
	sequence uint32
	keyExch  bool
	failed   bool
}

func newSealer(key []byte, direction string, keyExch bool) *sealer {
	signKey := md5.Sum(append(bytes.Clone(key), []byte("session key to "+direction+" signing key magic constant\x00")...))
	sealKey := md5.Sum(append(bytes.Clone(key), []byte("session key to "+direction+" sealing key magic constant\x00")...))
	cipher, _ := rc4.NewCipher(sealKey[:])
	return &sealer{signing: signKey[:], cipher: cipher, keyExch: keyExch}
}

func (s *sealer) seal(plain []byte) []byte {
	var seq [4]byte
	binary.LittleEndian.PutUint32(seq[:], s.sequence)
	checksum := hmacMD5(s.signing, seq[:], plain)[:8]
	out := make([]byte, 16+len(plain))
	binary.LittleEndian.PutUint32(out, 1)
	s.cipher.XORKeyStream(out[16:], plain)
	if s.keyExch {
		s.cipher.XORKeyStream(checksum, checksum)
	}
	copy(out[4:12], checksum)
	copy(out[12:16], seq[:])
	s.sequence++
	return out
}

func (s *sealer) unseal(message []byte) ([]byte, error) {
	if s.failed || len(message) < 16 || binary.LittleEndian.Uint32(message) != 1 ||
		binary.LittleEndian.Uint32(message[12:]) != s.sequence {
		s.failed = true
		return nil, errIntegrity
	}
	plain := make([]byte, len(message)-16)
	s.cipher.XORKeyStream(plain, message[16:])
	checksum := bytes.Clone(message[4:12])
	if s.keyExch {
		s.cipher.XORKeyStream(checksum, checksum)
	}
	if !hmac.Equal(checksum, hmacMD5(s.signing, message[12:16], plain)[:8]) {
		clear(plain)
		s.failed = true
		return nil, errIntegrity
	}
	s.sequence++
	return plain, nil
}

func (s *sealer) close() {
	clear(s.signing)
	s.cipher.Reset()
}
