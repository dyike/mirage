//go:build !ios

package session

import (
	"context"
	"io"

	"github.com/dyike/mirage/pkg/protocol/rfb"
)

func streamMicrophone(ctx context.Context, peer *rfb.Client) error {
	cmd := captureCommand(ctx)
	var log micLog
	cmd.Stderr = &log
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	err = forwardMicrophone(ctx, peer, pipe)
	if err != io.EOF && err != io.ErrUnexpectedEOF {
		cmd.Process.Kill()
	}
	waitErr := cmd.Wait()
	if err == io.EOF || err == io.ErrUnexpectedEOF {
		return micCommandError(cmd, waitErr, &log)
	}
	return err
}
