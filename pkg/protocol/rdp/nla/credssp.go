package nla

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"time"
)

const maxRequestSize = 1 << 20

var (
	errRequest = errors.New("nla: malformed CredSSP request")
	errBinding = errors.New("nla: server public-key binding verification failed")
	oidNTLM    = asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 311, 2, 2, 10}
)

// AuthError is a server rejection, distinct from wire/TLS/integrity errors.
type AuthError struct{ Status uint32 }

// HandshakeError identifies the authentication step without storing tokens
// or credentials. Unwrap preserves cancellation and server rejection checks.
type HandshakeError struct {
	Stage string
	Err   error
}

func (e *HandshakeError) Error() string { return fmt.Sprintf("nla: %s: %v", e.Stage, e.Err) }
func (e *HandshakeError) Unwrap() error { return e.Err }

func (e *AuthError) Error() string {
	reason := "server rejected the credentials"
	switch e.Status {
	case 0xc0000064, 0xc000006a, 0xc000006d:
		reason = "incorrect username or password"
	case 0xc000006e:
		reason = "account restrictions prevent sign-in"
	case 0xc0000071:
		reason = "password has expired"
	case 0xc0000072:
		reason = "account is disabled"
	case 0xc000015b:
		reason = "account is not allowed to sign in through Remote Desktop"
	case 0xc0000193:
		reason = "account has expired"
	case 0xc0000224:
		reason = "password must be changed before sign-in"
	case 0xc0000234:
		reason = "account is locked"
	}
	return fmt.Sprintf("nla: %s (0x%08x)", reason, e.Status)
}

type negoToken struct {
	Token []byte `asn1:"explicit,tag:0"`
}

type tsRequest struct {
	Version     int         `asn1:"explicit,tag:0"`
	NegoTokens  []negoToken `asn1:"optional,explicit,tag:1"`
	AuthInfo    []byte      `asn1:"optional,explicit,tag:2"`
	PubKeyAuth  []byte      `asn1:"optional,explicit,tag:3"`
	ErrorCode   int64       `asn1:"optional,explicit,tag:4"`
	ClientNonce []byte      `asn1:"optional,explicit,tag:5"`
}

func writeRequest(w io.Writer, request tsRequest) error {
	message, err := asn1.Marshal(request)
	if err != nil {
		return err
	}
	defer clear(message)
	for len(message) > 0 {
		n, err := w.Write(message)
		if err != nil {
			return err
		}
		if n <= 0 || n > len(message) {
			return io.ErrShortWrite
		}
		message = message[n:]
	}
	return nil
}

// readRequest reads exactly one DER value, leaving subsequent MCS bytes
// untouched. Indefinite/noncanonical lengths and oversized requests fail.
func readRequest(r io.Reader) (tsRequest, error) {
	var header [6]byte
	if _, err := io.ReadFull(r, header[:2]); err != nil {
		return tsRequest{}, err
	}
	if header[0] != 0x30 {
		return tsRequest{}, errRequest
	}
	headerSize, n := 2, int(header[1])
	if n&0x80 != 0 {
		count := n & 0x7f
		if count == 0 || count > 4 {
			return tsRequest{}, errRequest
		}
		if _, err := io.ReadFull(r, header[2:2+count]); err != nil {
			return tsRequest{}, err
		}
		if header[2] == 0 {
			return tsRequest{}, errRequest
		}
		length := uint64(0)
		for _, v := range header[2 : 2+count] {
			length = length<<8 | uint64(v)
		}
		if length < 128 || length > maxRequestSize {
			return tsRequest{}, errRequest
		}
		n, headerSize = int(length), 2+count
	}
	message := make([]byte, headerSize+n)
	copy(message, header[:headerSize])
	if _, err := io.ReadFull(r, message[headerSize:]); err != nil {
		return tsRequest{}, err
	}
	fields := message[headerSize:]
	lastTag := -1
	for len(fields) > 0 {
		var field asn1.RawValue
		var err error
		fields, err = asn1.Unmarshal(fields, &field)
		if err != nil || field.Class != 2 || !field.IsCompound || field.Tag <= lastTag || field.Tag > 5 ||
			(lastTag == -1 && field.Tag != 0) {
			return tsRequest{}, errRequest
		}
		lastTag = field.Tag
	}
	if lastTag == -1 {
		return tsRequest{}, errRequest
	}
	var request tsRequest
	rest, err := asn1.Unmarshal(message, &request)
	if err != nil || len(rest) != 0 || request.Version < 2 || request.ErrorCode < 0 || request.ErrorCode > 0xffffffff ||
		len(request.NegoTokens) > 1 {
		return tsRequest{}, errRequest
	}
	if request.ErrorCode != 0 {
		return tsRequest{}, &AuthError{Status: uint32(request.ErrorCode)}
	}
	return request, nil
}

func marshal(v any) []byte {
	b, err := asn1.Marshal(v)
	if err != nil {
		panic(err) // only fixed, internal ASN.1 types use this helper
	}
	return b
}

func constructed(class, tag int, b []byte) []byte {
	return marshal(asn1.RawValue{Class: class, Tag: tag, IsCompound: true, Bytes: b})
}

func unwrap(data []byte, class, tag int) ([]byte, error) {
	var raw asn1.RawValue
	rest, err := asn1.Unmarshal(data, &raw)
	if err != nil || len(rest) != 0 || raw.Class != class || raw.Tag != tag || !raw.IsCompound {
		return nil, errRequest
	}
	return raw.Bytes, nil
}

func spnegoToken(data []byte) ([]byte, error) {
	// CredSSP permits NTLM tokens directly as well as SPNEGO wrapping.
	if bytes.HasPrefix(data, []byte("NTLMSSP\x00")) {
		return data, nil
	}
	data, err := unwrap(data, 2, 1)
	if err != nil {
		return nil, err
	}
	data, err = unwrap(data, 0, 16)
	if err != nil {
		return nil, err
	}
	seen := uint32(0)
	var token []byte
	for len(data) > 0 {
		var field asn1.RawValue
		data, err = asn1.Unmarshal(data, &field)
		if err != nil || field.Class != 2 || !field.IsCompound || field.Tag < 0 || field.Tag > 3 || seen&(1<<field.Tag) != 0 {
			return nil, errRequest
		}
		seen |= 1 << field.Tag
		var rest []byte
		switch field.Tag {
		case 0:
			var state asn1.Enumerated
			rest, err = asn1.Unmarshal(field.Bytes, &state)
			if err == nil && state != 0 && state != 1 {
				return nil, errors.New("nla: SPNEGO rejected NTLM or requested an unsupported mechanism MIC")
			}
		case 1:
			var mech asn1.ObjectIdentifier
			rest, err = asn1.Unmarshal(field.Bytes, &mech)
			if err == nil && !mech.Equal(oidNTLM) {
				return nil, errors.New("nla: server selected an unsupported authentication mechanism")
			}
		case 2:
			rest, err = asn1.Unmarshal(field.Bytes, &token)
		case 3:
			return nil, errors.New("nla: unexpected SPNEGO mechanism MIC")
		}
		if err != nil || len(rest) != 0 {
			return nil, errRequest
		}
	}
	return token, nil
}

func publicKey(cert *x509.Certificate) ([]byte, error) {
	var spki struct {
		Algorithm pkix.AlgorithmIdentifier
		Key       asn1.BitString
	}
	rest, err := asn1.Unmarshal(cert.RawSubjectPublicKeyInfo, &spki)
	if err != nil || len(rest) != 0 || spki.Key.BitLength%8 != 0 || len(spki.Key.Bytes) == 0 {
		return nil, errors.New("nla: invalid certificate public key")
	}
	return spki.Key.Bytes, nil
}

// RFC 5929 tls-server-end-point, wrapped in SEC_CHANNEL_BINDINGS then
// MD5-hashed as required by MS-NLMP's MsvAvChannelBindings AV pair.
func channelBinding(cert *x509.Certificate) []byte {
	var digest []byte
	switch cert.SignatureAlgorithm {
	case x509.SHA384WithRSA, x509.SHA384WithRSAPSS, x509.ECDSAWithSHA384:
		h := sha512.Sum384(cert.Raw)
		digest = h[:]
	case x509.SHA512WithRSA, x509.SHA512WithRSAPSS, x509.ECDSAWithSHA512:
		h := sha512.Sum512(cert.Raw)
		digest = h[:]
	default: // SHA-256 also replaces MD5/SHA-1 and undefined signature hashes.
		h := sha256.Sum256(cert.Raw)
		digest = h[:]
	}
	application := append([]byte("tls-server-end-point:"), digest...)
	bindings := make([]byte, 20)
	binary.LittleEndian.PutUint32(bindings[16:], uint32(len(application)))
	bindings = append(bindings, application...)
	h := md5.Sum(bindings)
	return h[:]
}

func bindingHash(direction string, nonce, pubKey []byte) []byte {
	h := sha256.New()
	h.Write([]byte("CredSSP " + direction + " Binding Hash\x00"))
	h.Write(nonce)
	h.Write(pubKey)
	return h.Sum(nil)
}

func passwordCredentials(c Credentials) []byte {
	plain := marshal(struct {
		Domain   []byte `asn1:"explicit,tag:0"`
		Username []byte `asn1:"explicit,tag:1"`
		Password []byte `asn1:"explicit,tag:2"`
	}{unicodeBytes(c.Domain), unicodeBytes(c.Username), unicodeBytes(c.Password)})
	defer clear(plain)
	return marshal(struct {
		Type        int    `asn1:"explicit,tag:0"`
		Credentials []byte `asn1:"explicit,tag:1"`
	}{1, plain})
}

// Authenticate performs CredSSP 5/6 on an already authenticated TLS
// connection. The caller owns the connection; no credentials are delegated
// until the server's direction-specific public-key binding has been checked.
// It temporarily owns the connection deadlines, clearing them on return.
func Authenticate(ctx context.Context, conn *tls.Conn, credentials Credentials) (err error) {
	return authenticateConnection(ctx, conn, credentials, nil)
}

func authenticateConnection(ctx context.Context, conn *tls.Conn, credentials Credentials, challengeVersion *int) (err error) {
	stage := "prepare"
	defer func() {
		if err != nil {
			err = &HandshakeError{stage, err}
		}
	}()
	if err := ctx.Err(); err != nil {
		return err
	}
	if challengeVersion == nil && (credentials.Username == "" || len(credentials.Username) > 32767 || len(credentials.Domain) > 32767 || len(credentials.Password) > 65535) {
		return errors.New("nla: missing username or oversized credentials")
	}
	state := conn.ConnectionState()
	if !state.HandshakeComplete || len(state.PeerCertificates) == 0 {
		return errors.New("nla: TLS handshake must complete before authentication")
	}
	key, err := publicKey(state.PeerCertificates[0])
	if err != nil {
		return err
	}
	if deadline, ok := ctx.Deadline(); ok {
		if err := conn.SetDeadline(deadline); err != nil {
			return err
		}
	}
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { conn.SetDeadline(time.Now()); close(done) })
	defer func() {
		if !stop() {
			<-done
		}
		conn.SetDeadline(time.Time{})
		if ctx.Err() != nil {
			err = ctx.Err()
		} else if deadline, ok := ctx.Deadline(); ok && !time.Now().Before(deadline) {
			// A socket deadline can wake the reader before the context's
			// timer goroutine publishes DeadlineExceeded.
			var timeout net.Error
			if errors.As(err, &timeout) && timeout.Timeout() {
				err = context.DeadlineExceeded
			}
		}
	}()
	hello := negotiate()
	stage = "send-negotiate"
	// Send raw NTLM, as FreeRDP 2 does. Under SPNEGO, an NTLM token with a
	// MIC also requires mechListMIC; Windows rejects the AUTHENTICATE message
	// without it by aborting TLS with internal_error.
	if err := writeRequest(conn, tsRequest{Version: 6, NegoTokens: []negoToken{{hello}}}); err != nil {
		return err
	}
	stage = "receive-challenge"
	challenge, err := readRequest(conn)
	if err != nil {
		return err
	}
	if challenge.Version < 5 || len(challenge.NegoTokens) != 1 || len(challenge.PubKeyAuth) != 0 ||
		len(challenge.AuthInfo) != 0 || len(challenge.ClientNonce) != 0 {
		return errors.New("nla: server must support CredSSP 5 or later with SHA-256 public-key binding")
	}
	version := min(6, challenge.Version)
	token, err := spnegoToken(challenge.NegoTokens[0].Token)
	if err != nil {
		return err
	}
	if challengeVersion != nil {
		if len(token) < 48 || !bytes.Equal(token[:8], []byte("NTLMSSP\x00")) || binary.LittleEndian.Uint32(token[8:]) != 2 {
			return errNTLM
		}
		*challengeVersion = challenge.Version
		return nil // A probe never constructs or sends an authenticate token.
	}
	stage = "build-authenticate"
	stamp := uint64(time.Now().Unix()+11644473600) * 10000000
	auth, sender, receiver, err := authenticate(hello, token, credentials, channelBinding(state.PeerCertificates[0]), rand.Reader, stamp)
	if err != nil {
		return err
	}
	defer sender.close()
	defer receiver.close()
	var nonce [32]byte
	if _, err := io.ReadFull(rand.Reader, nonce[:]); err != nil {
		return err
	}
	request := tsRequest{Version: version, NegoTokens: []negoToken{{auth}},
		PubKeyAuth: sender.seal(bindingHash("Client-To-Server", nonce[:], key)), ClientNonce: nonce[:]}
	stage = "send-authenticate"
	if err := writeRequest(conn, request); err != nil {
		return err
	}
	stage = "receive-public-key"
	response, err := readRequest(conn)
	if err != nil {
		return err
	}
	if response.Version != challenge.Version || len(response.PubKeyAuth) == 0 || len(response.AuthInfo) != 0 || len(response.ClientNonce) != 0 {
		return errRequest
	}
	if len(response.NegoTokens) != 0 {
		if token, err := spnegoToken(response.NegoTokens[0].Token); err != nil || len(token) != 0 {
			return errRequest
		}
	}
	stage = "verify-public-key"
	bound, err := receiver.unseal(response.PubKeyAuth)
	if err != nil {
		return err
	}
	if !hmac.Equal(bound, bindingHash("Server-To-Client", nonce[:], key)) {
		return errBinding
	}
	plain := passwordCredentials(credentials)
	defer clear(plain)
	stage = "send-credentials"
	return writeRequest(conn, tsRequest{Version: version, AuthInfo: sender.seal(plain)})
}
