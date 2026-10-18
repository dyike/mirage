package ui

import (
	"context"
	"log"

	"github.com/dyike/keel/ui/core"

	"github.com/dyike/mirage/internal/discovery"
)

func (a *App) scan() {
	if a.scanning {
		return
	}
	a.scanning = true
	ctx, cancel := context.WithCancel(context.Background())
	a.scanCancel = cancel
	go func() {
		defer cancel()
		found, err := discovery.Browse(ctx)
		canceled := ctx.Err() != nil
		core.Update(func() {
			a.scanning, a.scanCancel = false, nil
			if err != nil {
				if !canceled {
					log.Printf("discovery: %v", err)
					a.status = "Couldn't find nearby computers. Check your network connection and allow local network access in System Settings. You can still add a connection manually."
				}
				return
			}
			a.found = found
		})
	}()
}
