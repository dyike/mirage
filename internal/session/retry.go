package session

import (
	"context"
	"errors"
	"io"
	"net"
	"syscall"

	"github.com/dyike/mirage/pkg/protocol/rdp"
)

// Retryable reports whether a session ended for a network reason that a
// fresh connection may cure: a reset or timed-out socket, an unreachable
// host, or a server that vanished. It is false for anything the user or
// server meant (a local close, cancellation, rejected credentials, a
// changed certificate, a server-side disconnect) and for protocol errors,
// which a reconnect would only repeat.
func Retryable(err error) bool {
	var auth *AuthError
	var rdpAuth *rdp.AuthError
	var cert *rdp.CertificateError
	var protocol *rdp.ProtocolError
	var server *rdp.ServerError
	switch {
	case err == nil, errors.Is(err, context.Canceled), errors.Is(err, net.ErrClosed),
		errors.As(err, &auth), errors.As(err, &rdpAuth), errors.As(err, &cert),
		errors.As(err, &protocol), errors.As(err, &server):
		return false
	}
	for _, e := range []error{io.EOF, io.ErrUnexpectedEOF, context.DeadlineExceeded, syscall.ECONNRESET, syscall.ECONNABORTED,
		syscall.ECONNREFUSED, syscall.EPIPE, syscall.ETIMEDOUT, syscall.ENETDOWN, syscall.ENETUNREACH, syscall.EHOSTUNREACH, syscall.EHOSTDOWN} {
		if errors.Is(err, e) {
			return true
		}
	}
	var op *net.OpError
	var dns *net.DNSError
	return errors.As(err, &op) || errors.As(err, &dns)
}
