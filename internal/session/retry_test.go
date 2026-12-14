package session

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"syscall"
	"testing"

	"github.com/dyike/mirage/pkg/protocol/rdp"
)

func TestRetryable(t *testing.T) {
	retry := []error{
		io.EOF,
		fmt.Errorf("read: %w", syscall.ECONNRESET),
		&net.OpError{Op: "read", Err: syscall.ETIMEDOUT},
		&rdp.HandshakeError{Stage: "tcp", Err: &net.OpError{Op: "dial", Err: syscall.EHOSTUNREACH}},
		&rdp.HandshakeError{Stage: "tls", Err: context.DeadlineExceeded},
	}
	for _, err := range retry {
		if !Retryable(err) {
			t.Errorf("not retryable: %v", err)
		}
	}
	stop := []error{
		nil,
		net.ErrClosed,
		context.Canceled,
		&AuthError{errors.New("bad password")},
		&rdp.AuthError{Err: io.EOF},
		&rdp.CertificateError{Fingerprint: "ab"},
		&rdp.ProtocolError{Reason: "invalid PDU"},
		&rdp.ServerError{Code: 5},
		errors.New("video: decode: -12903"),
	}
	for _, err := range stop {
		if Retryable(err) {
			t.Errorf("retryable: %v", err)
		}
	}
}
