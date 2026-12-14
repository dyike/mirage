package rdp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"strings"
	"syscall"
	"time"

	"github.com/dyike/mirage/pkg/protocol/rdp/nla"
)

type HandshakeError struct {
	Stage   string
	Elapsed time.Duration
	Err     error
}

func (e *HandshakeError) Error() string {
	return fmt.Sprintf("rdp: %s after %s: %v", e.Stage, e.Elapsed.Round(time.Millisecond), e.Err)
}
func (e *HandshakeError) Unwrap() error { return e.Err }

type connectionProgress struct {
	enabled bool
	stage   string
	started time.Time
}

func newConnectionProgress(cfg Config, stage string) *connectionProgress {
	p := &connectionProgress{enabled: cfg.ConnectionDiagnostics, stage: stage, started: time.Now()}
	p.log("begin", nil)
	return p
}
func connectionErrorClass(err error) string {
	var auth *AuthError
	var cert *CertificateError
	var network net.Error
	switch {
	case err == nil:
		return "none"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.As(err, &auth):
		return "authentication_rejected"
	case errors.As(err, &cert):
		return "certificate_confirmation"
	case errors.Is(err, io.EOF):
		return "eof"
	case errors.Is(err, io.ErrUnexpectedEOF):
		return "unexpected_eof"
	case errors.Is(err, net.ErrClosed):
		return "closed"
	case errors.Is(err, syscall.ECONNRESET):
		return "connection_reset"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connection_refused"
	case errors.Is(err, syscall.EPIPE):
		return "broken_pipe"
	case errors.As(err, &network):
		if network.Timeout() {
			return "timeout"
		}
		return "network"
	default:
		return "protocol_or_internal"
	}
}
func (p *connectionProgress) log(status string, err error) {
	// Fixed stage/classification only. Never log a peer-supplied reason,
	// host, account, password, certificate DER or license/credential bytes.
	if p.enabled {
		op := "none"
		alertCode := -1
		var network *net.OpError
		if errors.As(err, &network) {
			switch network.Op {
			case "read", "write", "dial":
				op = network.Op
			case "local error":
				op = "local_tls_alert"
			case "remote error":
				op = "remote_tls_alert"
			default:
				op = "other"
			}
			// Map only Go's fixed TLS alert strings, never peer text.
			if op == "local_tls_alert" || op == "remote_tls_alert" {
				switch network.Err.Error() {
				case "tls: unexpected message":
					alertCode = 10
				case "tls: bad record MAC":
					alertCode = 20
				case "tls: handshake failure":
					alertCode = 40
				case "tls: decode error":
					alertCode = 50
				case "tls: decrypt error":
					alertCode = 51
				case "tls: internal error":
					alertCode = 80
				}
			}
		}
		var errno syscall.Errno
		errors.As(err, &errno)
		// Client-side reasons and server error codes are fixed values,
		// formatted by this package rather than copied from the peer.
		detail := "none"
		var protocol *ProtocolError
		var server *ServerError
		if errors.As(err, &protocol) {
			detail = fmt.Sprintf("%q", protocol.Reason)
		} else if errors.As(err, &server) {
			detail = fmt.Sprintf("server_error=%#x", server.Code)
		} else if err != nil {
			// Only this client's own fixed messages (rdp:, video:) are
			// logged verbatim; anything else may carry account names,
			// addresses or peer text and is reduced to its type.
			inner := innermost(err)
			detail = fmt.Sprintf("type=%T", inner)
			if text := inner.Error(); network == nil && (strings.HasPrefix(text, "rdp: ") || strings.HasPrefix(text, "video: ")) {
				detail += fmt.Sprintf(" %q", text)
			}
		}
		log.Printf("MIRAGE_CONNECTION protocol=rdp stage=%s status=%s stage_ms=%d error=%s network_op=%s errno=%d tls_alert=%d detail=%s", p.stage, status, time.Since(p.started).Milliseconds(), connectionErrorClass(err), op, uint64(errno), alertCode, detail)
	}
}

// innermost follows single-error wrapping to the concrete cause.
func innermost(err error) error {
	for {
		next := errors.Unwrap(err)
		if next == nil {
			return err
		}
		err = next
	}
}

func (p *connectionProgress) next(stage string) {
	p.log("ok", nil)
	p.stage, p.started = stage, time.Now()
	p.log("begin", nil)
}
func (p *connectionProgress) finish(err error) error {
	if err == nil {
		p.log("ok", nil)
		return nil
	}
	var authStage *nla.HandshakeError
	if p.stage == "credssp" && errors.As(err, &authStage) {
		p.stage += "." + authStage.Stage
	}
	p.log("failed", err)
	return &HandshakeError{p.stage, time.Since(p.started), err}
}
