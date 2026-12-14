package rdp

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/netip"
	"strings"
	"time"

	"github.com/dyike/mirage/pkg/protocol/rdp/nla"
)

// AuthError wraps a server authentication rejection for session's common
// authentication error API. Certificate/integrity/protocol errors are not
// credential failures and must not be turned into password retry prompts.
type AuthError struct{ Err error }

func (e *AuthError) Error() string {
	if e.Err == nil {
		return "rdp: authentication failed"
	}
	return "rdp: authentication failed: " + e.Err.Error()
}
func (e *AuthError) Unwrap() error { return e.Err }

type transport struct {
	conn        *tls.Conn
	reader      *packetReader
	negotiation negotiationResponse
	writer      transportWriter
}

// A socket deadline can expire just before the context's timer goroutine
// publishes ctx.Err(). Preserve the caller's cancellation contract in that race.
func handshakeError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		if errors.Is(err, ctx.Err()) {
			return err // Preserve the nested authentication step.
		}
		return errors.Join(err, ctx.Err())
	}
	if deadline, ok := ctx.Deadline(); ok && !time.Now().Before(deadline) {
		if errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		var timeout net.Error
		if errors.As(err, &timeout) && timeout.Timeout() {
			return context.DeadlineExceeded
		}
	}
	return err
}

func serverAddress(address string) (host, endpoint string, err error) {
	if address == "" || strings.TrimSpace(address) != address || strings.ContainsAny(address, "/\r\n\x00") {
		return "", "", errors.New("rdp: invalid server address")
	}
	if h, port, splitErr := net.SplitHostPort(address); splitErr == nil {
		if h == "" || port == "" {
			return "", "", errors.New("rdp: server address requires a host and port")
		}
		return h, address, nil
	}
	host = address
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = host[1 : len(host)-1]
	}
	if strings.ContainsAny(host, ":[]") {
		if _, err := netip.ParseAddr(host); err != nil {
			return "", "", errors.New("rdp: invalid server address; bracket IPv6 addresses when specifying a port")
		}
	}
	return host, net.JoinHostPort(host, "3389"), nil
}

// dialTransport performs TCP, X.224, TLS and optional CredSSP. It owns and
// closes every failed connection. No trace/record writer sees authentication
// data. The returned transport is ready for MCS, not for desktop input.
func dialTransport(ctx context.Context, address string, cfg Config) (result *transport, resultErr error) {
	// Windows Schannel can complete TLS 1.3 then reject the first CredSSP
	// message with internal_error. Reproduced on an iPad8,3 with the UI
	// running; the identical TLS 1.2 path succeeds. Keep one TLS 1.2
	// connection, with the same pin/NLA checks, rather than retrying login.
	return dialSecurity(ctx, address, cfg, tls.VersionTLS12, nil)
}

func dialSecurity(ctx context.Context, address string, cfg Config, maxTLS uint16, challengeVersion *int) (result *transport, resultErr error) {
	progress := newConnectionProgress(cfg, "tcp")
	defer func() { resultErr = progress.finish(resultErr) }()
	host, endpoint, err := serverAddress(address)
	if err != nil {
		return nil, err
	}
	dial := cfg.Dial
	if dial == nil {
		var dialer net.Dialer
		dial = dialer.DialContext
	}
	raw, err := dial(ctx, "tcp", endpoint)
	if err != nil {
		return nil, err
	}
	finished := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { raw.Close(); close(finished) })
	defer func() {
		if !stop() {
			<-finished
		}
		resultErr = handshakeError(ctx, resultErr)
		if resultErr != nil {
			raw.Close()
			result = nil
		}
	}()
	progress.next("x224")
	if tcp, ok := raw.(*net.TCPConn); ok {
		if err := tcp.SetNoDelay(true); err != nil {
			return nil, err
		}
		if err := tcp.SetReadBuffer(256 << 10); err != nil {
			return nil, err
		}
	}
	if deadline, ok := ctx.Deadline(); ok {
		if err := raw.SetDeadline(deadline); err != nil {
			return nil, err
		}
	}
	request := appendConnectionRequest(nil)
	for len(request) > 0 {
		n, err := raw.Write(request)
		if err != nil {
			return nil, err
		}
		if n <= 0 || n > len(request) {
			return nil, io.ErrShortWrite
		}
		request = request[n:]
	}
	reader := &packetReader{r: raw}
	confirm, err := reader.next()
	if err != nil {
		return nil, err
	}
	if confirm.fastPath {
		return nil, errNegotiation
	}
	negotiation, err := parseConnectionConfirm(confirm.payload)
	if err != nil {
		return nil, err
	}
	progress.next("tls")
	secured, err := upgradeTLSBound(ctx, raw, host, cfg, maxTLS)
	if err != nil {
		return nil, err
	}
	if negotiation.protocol == securityHybrid {
		progress.next("credssp")
		var err error
		if challengeVersion != nil {
			*challengeVersion, err = nla.ProbeChallenge(ctx, secured)
		} else {
			err = nla.Authenticate(ctx, secured, nla.Credentials{Username: cfg.Username, Domain: cfg.Domain, Password: cfg.Password})
		}
		if err != nil {
			var rejection *nla.AuthError
			if errors.As(err, &rejection) {
				return nil, &AuthError{Err: err}
			}
			return nil, err
		}
	}
	if err := raw.SetDeadline(time.Time{}); err != nil {
		return nil, err
	}
	reader.r = secured
	return &transport{conn: secured, reader: reader, negotiation: negotiation}, nil
}
