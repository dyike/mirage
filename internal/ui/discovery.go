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
					a.status = "无法发现局域网设备，请检查本地网络权限或网络连接。仍可手动新建连接。"
				}
				return
			}
			a.found = found
		})
	}()
}
