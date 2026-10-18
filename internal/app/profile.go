//go:build pprof

package app

import (
	"log"
	"net/http"
	_ "net/http/pprof"
	"os"
)

// Development: build with -tags pprof and run with
// MIRAGE_PPROF=127.0.0.1:6060 to profile memory and CPU in a session.
func init() {
	startProfiler = func() {
		if addr := os.Getenv("MIRAGE_PPROF"); addr != "" {
			go func() { log.Println(http.ListenAndServe(addr, nil)) }()
		}
	}
}
