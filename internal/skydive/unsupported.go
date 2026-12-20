//go:build !linux || android

package skydive

import (
	"context"
	"errors"
	"image"
)

func Run(context.Context, Config, func() image.Image, func(State)) error {
	return errors.New("Skydive requires Linux desktop")
}
