package nla

import (
	"bytes"
	"crypto/hmac"
	"crypto/rc4"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"testing"
)

func unhex(t testing.TB, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Known answers from MS-NLMP 4.2.4, not produced by the implementation.
func TestNTLMv2MicrosoftVectors(t *testing.T) {
	key := responseKey(Credentials{"User", "Domain", "Password"})
	if want := unhex(t, "0c868a403bfd7a93a3001ef22ef02e3f"); !bytes.Equal(key, want) {
		t.Fatalf("NTOWFv2 = %x", key)
	}
	av := unhex(t, "02000c0044006f006d00610069006e0001000c0053006500720076006500720000000000")
	nt, lm, sessionKey := ntlmResponse(key, unhex(t, "0123456789abcdef"), bytes.Repeat([]byte{0xaa}, 8), av, 0)
	if !bytes.Equal(nt[:16], unhex(t, "68cd0ab851e51c96aabc927bebef6a1c")) {
		t.Fatalf("NT proof = %x", nt[:16])
	}
	if !bytes.Equal(lm, unhex(t, "86c35097ac9cec102554764a57cccc19aaaaaaaaaaaaaaaa")) {
		t.Fatalf("LMv2 response = %x", lm)
	}
	if !bytes.Equal(sessionKey, unhex(t, "8de40ccadbc14a82f15cb0ad0de95ca3")) {
		t.Fatalf("session key = %x", sessionKey)
	}
	cipher, _ := rc4.NewCipher(sessionKey)
	exported := bytes.Repeat([]byte{0x55}, 16)
	encrypted := make([]byte, 16)
	cipher.XORKeyStream(encrypted, exported)
	if !bytes.Equal(encrypted, unhex(t, "c5dad2544fc9799094ce1ce90bc9d03e")) {
		t.Fatalf("encrypted session key = %x", encrypted)
	}
	sender := newSealer(exported, "client-to-server", true)
	defer sender.close()
	want := unhex(t, "010000007fb38ec5c55d49760000000054e50165bf1936dc996020c1811b0f06fb5f")
	if got := sender.seal(unicodeBytes("Plaintext")); !bytes.Equal(got, want) {
		t.Fatalf("sealed message = %x, want %x", got, want)
	}
	receiver := newSealer(exported, "client-to-server", true)
	defer receiver.close()
	if plain, err := receiver.unseal(want); err != nil || !bytes.Equal(plain, unicodeBytes("Plaintext")) {
		t.Fatalf("Microsoft sealed message: %x, %v", plain, err)
	}
}

func microsoftChallenge(t testing.TB) []byte {
	return unhex(t, "4e544c4d53535000020000000c000c003800000033828ae20123456789abcdef"+
		"00000000000000002400240044000000060070170000000f530065007200760065007200"+
		"02000c0044006f006d00610069006e0001000c0053006500720076006500720000000000")
}

func TestAuthenticateIncludesMICAndChannelBinding(t *testing.T) {
	for _, keyExch := range []bool{false, true} {
		hello, challenge := negotiate(), microsoftChallenge(t)
		if !keyExch {
			flags := binary.LittleEndian.Uint32(challenge[20:]) &^ flagKeyExch
			binary.LittleEndian.PutUint32(challenge[20:], flags)
		}
		binding := bytes.Repeat([]byte{0x42}, 16)
		credentials := Credentials{"User", "Domain", "Password"}
		random := bytes.NewReader(append(bytes.Repeat([]byte{0xaa}, 8), bytes.Repeat([]byte{0x55}, 16)...))
		message, sender, receiver, err := authenticate(hello, challenge, credentials, binding, random, 1234)
		if err != nil {
			t.Fatal(err)
		}
		sender.close()
		receiver.close()
		nt, err := securityBuffer(message, 20, 88)
		if err != nil || len(nt) < 48 {
			t.Fatalf("NTLMv2 response missing: %v", err)
		}
		if binary.LittleEndian.Uint64(nt[24:]) != 1234 || !bytes.Contains(nt[44:], append([]byte{10, 0, 16, 0}, binding...)) {
			t.Fatal("timestamp or TLS binding missing")
		}
		responseKey := responseKey(credentials)
		if !hmac.Equal(nt[:16], hmacMD5(responseKey, challenge[24:32], nt[16:])) {
			t.Fatal("invalid NTLMv2 proof")
		}
		exportedKey := hmacMD5(responseKey, nt[:16])
		if keyExch {
			encrypted, _ := securityBuffer(message, 52, 88)
			cipher, _ := rc4.NewCipher(exportedKey)
			cipher.XORKeyStream(exportedKey, encrypted)
		}
		mic := bytes.Clone(message[72:88])
		clear(message[72:88])
		if !hmac.Equal(mic, hmacMD5(exportedKey, hello, challenge, message)) {
			t.Fatal("message integrity code does not cover the complete exchange")
		}
	}
}

func TestSealerRejectsTamperingAndReplay(t *testing.T) {
	for _, keyExch := range []bool{false, true} {
		for _, mutation := range []string{"payload", "checksum", "sequence", "version", "replay"} {
			sender := newSealer(bytes.Repeat([]byte{0x55}, 16), "server-to-client", keyExch)
			receiver := newSealer(bytes.Repeat([]byte{0x55}, 16), "server-to-client", keyExch)
			wire := sender.seal([]byte("binding"))
			valid := bytes.Clone(wire)
			switch mutation {
			case "payload":
				wire[16] ^= 1
			case "checksum":
				wire[4] ^= 1
			case "sequence":
				wire[12] ^= 1
			case "version":
				wire[0] ^= 1
			case "replay":
				if _, err := receiver.unseal(valid); err != nil {
					t.Fatal(err)
				}
			}
			if plain, err := receiver.unseal(wire); !errors.Is(err, errIntegrity) || plain != nil {
				t.Fatalf("accepted %s with key exchange %v", mutation, keyExch)
			}
			if _, err := receiver.unseal(valid); !errors.Is(err, errIntegrity) {
				t.Fatal("continued a failed security context")
			}
			sender.close()
			receiver.close()
		}
	}
}

func TestTargetInfoBoundsAndTimestamp(t *testing.T) {
	binding := bytes.Repeat([]byte{0x42}, 16)
	for _, data := range [][]byte{nil, {0, 0, 1, 0, 0}, {0, 0, 0, 0, 0}, {7, 0, 8, 0, 1},
		{6, 0, 0, 0, 0, 0, 0, 0}, {10, 0, 0, 0, 0, 0, 0, 0},
		{1, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0}} {
		if _, _, _, err := targetInfo(data, binding, 0); err == nil {
			t.Fatalf("accepted malformed AV pairs %x", data)
		}
	}
	av := append([]byte{7, 0, 8, 0}, binary.LittleEndian.AppendUint64(nil, 42)...)
	av = append(av, 0, 0, 0, 0)
	if _, stamp, hasStamp, err := targetInfo(av, binding, 999); err != nil || stamp != 42 || !hasStamp {
		t.Fatalf("server timestamp not preserved: %d %v %v", stamp, hasStamp, err)
	}
}

func TestAuthenticateRejectsDowngradesAndBadOffsets(t *testing.T) {
	for _, flag := range []uint32{flag128, flagESS, flagSeal, flagSign, flagUnicode, flagTargetInfo} {
		challenge := microsoftChallenge(t)
		binary.LittleEndian.PutUint32(challenge[20:], binary.LittleEndian.Uint32(challenge[20:])&^flag)
		if _, _, _, err := authenticate(negotiate(), challenge, Credentials{}, make([]byte, 16), bytes.NewReader(nil), 0); !errors.Is(err, errSecurity) {
			t.Fatalf("accepted downgrade of flag %#x: %v", flag, err)
		}
	}
	challenge := microsoftChallenge(t)
	for _, offset := range []uint32{1, 40, 0xffffffff} {
		binary.LittleEndian.PutUint32(challenge[44:], offset)
		if _, _, _, err := authenticate(negotiate(), challenge, Credentials{}, make([]byte, 16), bytes.NewReader(nil), 0); !errors.Is(err, errNTLM) {
			t.Fatalf("accepted invalid offset %#x: %v", offset, err)
		}
	}
	if _, _, _, err := authenticate(negotiate(), microsoftChallenge(t), Credentials{}, make([]byte, 16), bytes.NewReader(nil), 0); !errors.Is(err, io.EOF) {
		t.Fatalf("random source failure was ignored: %v", err)
	}
}

func FuzzNTLMChallenge(f *testing.F) {
	f.Add(microsoftChallenge(f))
	f.Add([]byte("NTLMSSP\x00"))
	f.Fuzz(func(t *testing.T, challenge []byte) {
		_, sender, receiver, err := authenticate(negotiate(), challenge, Credentials{"User", "Domain", "Password"}, make([]byte, 16), bytes.NewReader(make([]byte, 24)), 0)
		if err == nil {
			sender.close()
			receiver.close()
		}
	})
}
