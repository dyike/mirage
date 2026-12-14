package rdp

import (
	"bytes"
	"encoding/hex"
	"errors"
	"testing"
)

func TestX224Negotiation(t *testing.T) {
	want, _ := hex.DecodeString("030000130ee000000000000100080003000000")
	if got := appendConnectionRequest(nil); !bytes.Equal(got, want) {
		t.Fatalf("connection request = %x, want %x", got, want)
	}
	for _, tc := range []struct {
		wire     string
		protocol securityProtocol
		flags    byte
	}{
		{"0ed000000000000200080001000000", securityTLS, 0},
		{"0ed000001234000203080002000000", securityHybrid, 3},
	} {
		wire, _ := hex.DecodeString(tc.wire)
		got, err := parseConnectionConfirm(wire)
		if err != nil || got.protocol != tc.protocol || got.flags != tc.flags {
			t.Fatalf("connection confirm %s = %+v, %v", tc.wire, got, err)
		}
	}
}

func TestX224RejectsMalformedAndUnrequestedSecurity(t *testing.T) {
	for _, wire := range []string{
		"", "0ed0", "0dd000000000000200080002000000", // incomplete/mismatched length
		"0ee000000000000200080002000000", // connection request in place of confirm
		"0ed000010000000200080002000000", // wrong destination reference
		"0ed000000000010200080002000000", // unsupported X.224 class
		"0ed000000000000200070002000000", // invalid negotiation length
		"0ed000000000000100080002000000", // wrong negotiation type
		"0ed000000000000200080003000000", // server selected multiple protocols
		"0ed000000000000200080004000000", // RDSTLS was not requested
		"0ed000000000000200080008000000", // HYBRID_EX was not requested
	} {
		data, _ := hex.DecodeString(wire)
		var protocolErr *ProtocolError
		if _, err := parseConnectionConfirm(data); !errors.As(err, &protocolErr) {
			t.Fatalf("accepted malformed or unsupported confirm %s: %v", wire, err)
		}
	}
	for _, wire := range []string{"06d00000000000", "0ed000000000000200080000000000"} {
		data, _ := hex.DecodeString(wire)
		if _, err := parseConnectionConfirm(data); !errors.Is(err, errStandardSecurity) {
			t.Fatalf("accepted standard RDP security: %v", err)
		}
	}
	for _, code := range []byte{1, 2, 3, 4, 5, 6, 0xff} {
		wire := []byte{14, 0xd0, 0, 0, 0, 0, 0, 3, 0, 8, 0, code, 0, 0, 0}
		if _, err := parseConnectionConfirm(wire); err == nil {
			t.Fatalf("negotiation failure %d was ignored", code)
		}
	}
}
