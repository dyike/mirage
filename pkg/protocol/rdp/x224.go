package rdp

import "encoding/binary"

type securityProtocol uint32

const (
	securityTLS    securityProtocol = 1
	securityHybrid securityProtocol = 2 // TLS followed by CredSSP
)

type negotiationResponse struct {
	protocol securityProtocol
	flags    byte
}

var (
	errNegotiation      = &ProtocolError{"invalid X.224 connection confirm or RDP negotiation response"}
	errStandardSecurity = &ProtocolError{"standard RDP security is unsupported; enable TLS or NLA on the server"}
)

// appendConnectionRequest advertises TLS and CredSSP only. It does not
// include credentials, a username cookie, or a Standard RDP Security fallback.
func appendConnectionRequest(dst []byte) []byte {
	return append(dst,
		3, 0, 0, 19, // TPKT
		14, 0xe0, 0, 0, 0, 0, 0, // X.224 CR, class 0
		1, 0, 8, 0, 3, 0, 0, 0, // RDP_NEG_REQ: PROTOCOL_SSL | PROTOCOL_HYBRID
	)
}

// parseConnectionConfirm takes the X.224 TPDU, without its TPKT header.
// Negotiation failure is terminal: callers must not retry a weaker protocol.
func parseConnectionConfirm(tpdu []byte) (negotiationResponse, error) {
	if len(tpdu) < 7 || int(tpdu[0])+1 != len(tpdu) || tpdu[1] != 0xd0 ||
		tpdu[2] != 0 || tpdu[3] != 0 || tpdu[6] != 0 {
		return negotiationResponse{}, errNegotiation
	}
	if len(tpdu) == 7 { // Legacy servers omit RDP_NEG_RSP altogether.
		return negotiationResponse{}, errStandardSecurity
	}
	if len(tpdu) != 15 || binary.LittleEndian.Uint16(tpdu[9:11]) != 8 {
		return negotiationResponse{}, errNegotiation
	}
	value := binary.LittleEndian.Uint32(tpdu[11:15])
	switch tpdu[7] {
	case 2: // TYPE_RDP_NEG_RSP
		protocol := securityProtocol(value)
		switch protocol {
		case securityTLS, securityHybrid:
			return negotiationResponse{protocol: protocol, flags: tpdu[8]}, nil
		case 0:
			return negotiationResponse{}, errStandardSecurity
		default:
			return negotiationResponse{}, &ProtocolError{"server selected a security protocol that was not requested"}
		}
	case 3: // TYPE_RDP_NEG_FAILURE
		reason := "server rejected RDP security negotiation"
		switch value {
		case 1:
			reason = "server requires TLS"
		case 2:
			reason = "server does not allow TLS"
		case 3:
			reason = "server has no TLS certificate"
		case 4:
			reason = "server rejected the requested security protocols"
		case 5:
			reason = "server requires NLA"
		case 6:
			reason = "server requires TLS with user authentication"
		}
		return negotiationResponse{}, &ProtocolError{reason}
	default:
		return negotiationResponse{}, errNegotiation
	}
}
