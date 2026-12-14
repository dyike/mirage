package session

import (
	"context"
	"errors"

	"github.com/dyike/mirage/pkg/media/audio"
	"github.com/dyike/mirage/internal/mobilebackground"
	"github.com/dyike/mirage/pkg/protocol/rfb"
)

func streamMicrophone(parent context.Context, peer *rfb.Client) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	background := mobilebackground.ForegroundDone()
	select {
	case <-background:
		return nil
	default:
	}
	go func() {
		select {
		case <-background:
			cancel()
		case <-ctx.Done():
		}
	}()
	source, err := audio.OpenMicrophone(ctx)
	if err == nil {
		// A congested socket must not keep the hardware recording after Stop.
		stop := context.AfterFunc(ctx, source.Close)
		defer stop()
		defer source.Close()
		err = forwardMicrophone(ctx, peer, source)
	}
	if errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}
